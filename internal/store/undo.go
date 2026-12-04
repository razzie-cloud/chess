package store

import (
	"context"
	"database/sql"
	"strings"
)

// Undo returns to the position before the requester's last move, including a reply.
func (m Snapshot) UndoTarget() int {
	if m.Color == "" || m.Status == "pending" {
		return -1
	}
	for i := len(m.Moves) - 1; i >= 0; i-- {
		fen := m.InitialFEN
		if i > 0 {
			fen = m.Moves[i-1].FEN
		}
		if strings.SplitN(fen, " ", 3)[1] == m.Color {
			return i
		}
	}
	return -1
}

func mutateUndo(ctx context.Context, tx *sql.Tx, m Snapshot, action string) error {
	target := m.UndoPly
	status := "pending"
	if action == "undo" {
		target = m.UndoTarget()
		if target < 0 || m.UndoStatus == "pending" {
			return ErrConflict
		}
		m.UndoColor = m.Color
		if m.BotLevel > 0 {
			status = "approved"
		}
	} else {
		if m.UndoStatus != "pending" {
			return ErrConflict
		}
		if m.Color == m.UndoColor {
			return ErrDenied
		}
		status = "approved"
		if action == "undo-reject" {
			status = "rejected"
		}
	}
	if status == "approved" {
		if target < 0 || target >= len(m.Moves) {
			return ErrConflict
		}
		m.Moves = m.Moves[:target]
		g, err := replayMatch(m)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM match_moves WHERE match_id=$1 AND ply>$2`, m.ID, target); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE matches SET current_fen=$2,result='*',reason='',status='active',completed_at=NULL WHERE id=$1`, m.ID, g.Board.Fen()); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE matches SET undo_color=$2,undo_status=$3,undo_ply=$4,undo_approved_at=CASE WHEN $3='approved' THEN clock_timestamp() ELSE NULL END,revision=revision+1,updated_at=now() WHERE id=$1`, m.ID, m.UndoColor, status, target)
	return err
}
