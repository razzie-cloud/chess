-- +goose Up
ALTER TABLE matches DROP CONSTRAINT matches_bot_engine_check;
ALTER TABLE matches ADD CONSTRAINT matches_bot_engine_check
    CHECK (bot_engine IN ('stockfish','patricia','maia'));
ALTER TABLE match_bot_jobs DROP CONSTRAINT match_bot_jobs_engine_check;
ALTER TABLE match_bot_jobs ADD CONSTRAINT match_bot_jobs_engine_check
    CHECK (engine IN ('stockfish','patricia','maia'));

-- +goose Down
-- Refuse rollback while Maia records exist rather than changing opponents.
ALTER TABLE matches DROP CONSTRAINT matches_bot_engine_check;
ALTER TABLE matches ADD CONSTRAINT matches_bot_engine_check
    CHECK (bot_engine IN ('stockfish','patricia'));
ALTER TABLE match_bot_jobs DROP CONSTRAINT match_bot_jobs_engine_check;
ALTER TABLE match_bot_jobs ADD CONSTRAINT match_bot_jobs_engine_check
    CHECK (engine IN ('stockfish','patricia'));
