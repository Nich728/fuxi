-- Exercises checked by the app (SYSTEM_DESIGN §6.7, ADR-0019). Owned by
-- internal/study.
--
-- review_logs.exercise records what was answered and how the check went,
-- next to the rating the learner chose. It is informational: Replay never
-- reads it, so ratings stay the only input to FSRS. Adding a column keeps
-- the log append-only (ADR-0003): existing rows are not rewritten.
--
-- cards gain the 'order' type (rebuild a sentence from its shuffled words).

-- +goose Up
ALTER TABLE review_logs ADD COLUMN exercise jsonb;

ALTER TABLE cards DROP CONSTRAINT cards_card_type_check;
ALTER TABLE cards ADD CONSTRAINT cards_card_type_check
    CHECK (card_type IN ('recognition', 'recall', 'tones', 'cloze', 'order'));

-- +goose Down
-- The old check comes back NOT VALID, so rolling back never deletes cards
-- or their review history; it only stops new 'order' cards.
ALTER TABLE cards DROP CONSTRAINT cards_card_type_check;
ALTER TABLE cards ADD CONSTRAINT cards_card_type_check
    CHECK (card_type IN ('recognition', 'recall', 'tones', 'cloze')) NOT VALID;

ALTER TABLE review_logs DROP COLUMN exercise;
