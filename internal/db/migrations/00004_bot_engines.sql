-- +goose Up
ALTER TABLE matches ADD COLUMN bot_engine text NOT NULL DEFAULT 'stockfish'
    CHECK (bot_engine IN ('stockfish','patricia'));
ALTER TABLE match_bot_jobs ADD COLUMN engine text NOT NULL DEFAULT 'stockfish'
    CHECK (engine IN ('stockfish','patricia'));

-- +goose Down
ALTER TABLE match_bot_jobs DROP COLUMN engine;
ALTER TABLE matches DROP COLUMN bot_engine;
