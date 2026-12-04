-- +goose Up
ALTER TABLE matches ADD COLUMN undo_approved_at timestamptz;

-- +goose Down
ALTER TABLE matches DROP COLUMN undo_approved_at;
