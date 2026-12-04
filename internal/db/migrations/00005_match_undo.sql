-- +goose Up
ALTER TABLE matches
    ADD COLUMN undo_color text NOT NULL DEFAULT '' CHECK (undo_color IN ('','w','b')),
    ADD COLUMN undo_status text NOT NULL DEFAULT '' CHECK (undo_status IN ('','pending','approved','rejected')),
    ADD COLUMN undo_ply integer NOT NULL DEFAULT 0 CHECK (undo_ply >= 0);

-- +goose Down
ALTER TABLE matches DROP COLUMN undo_ply, DROP COLUMN undo_status, DROP COLUMN undo_color;
