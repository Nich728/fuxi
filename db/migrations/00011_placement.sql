-- The vocabulary check (SYSTEM_DESIGN §4.6, §9.3, §9.8). Owned by
-- internal/learner. A session's state holds the current band, the RNG seed
-- and the stopping rule; the items are every word, made-up word and meaning
-- question shown, with the learner's answers. Tallies are derived from them.

-- +goose Up
CREATE TABLE placement_sessions (
    id           uuid PRIMARY KEY,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    self_report  text NOT NULL CHECK (self_report IN ('never', 'lt_6m', '6_12m', '1_2y', 'gt_2y')),
    status       text NOT NULL DEFAULT 'in_progress' CHECK (status IN ('in_progress', 'completed', 'abandoned')),
    word_cap     smallint NOT NULL DEFAULT 30,
    state        jsonb NOT NULL,
    result       jsonb,
    applied      text CHECK (applied IN ('mark_known', 'verify_later')),
    started_at   timestamptz NOT NULL,
    updated_at   timestamptz NOT NULL,   -- last answer, for abandoning idle checks
    finished_at  timestamptz
);
CREATE INDEX placement_sessions_user_idx ON placement_sessions (user_id, started_at DESC);
CREATE INDEX placement_sessions_idle_idx ON placement_sessions (updated_at) WHERE status = 'in_progress';

CREATE TABLE placement_items (
    session_id   uuid NOT NULL REFERENCES placement_sessions(id) ON DELETE CASCADE,
    seq          smallint NOT NULL,
    screen       smallint NOT NULL,
    slot         smallint,               -- position on the screen; null for meaning questions
    kind         text NOT NULL CHECK (kind IN ('word', 'pseudo', 'meaning_check')),
    entry_id     bigint REFERENCES dict_entries(id),
    pseudo_id    integer REFERENCES pseudo_words(id),
    band         smallint NOT NULL CHECK (band BETWEEN 1 AND 7),
    text         text NOT NULL,          -- what was shown
    options      jsonb,                  -- meaning questions: {"about": seq, "options": [...], "key": n}; key -1 for a made-up word
    answer       text CHECK (answer IN ('tapped', 'not_tapped', 'correct', 'wrong')),
    answered_at  timestamptz,
    PRIMARY KEY (session_id, seq)
);
CREATE INDEX placement_items_pseudo_idx ON placement_items (pseudo_id) WHERE pseudo_id IS NOT NULL;

-- +goose Down
DROP TABLE placement_items;
DROP TABLE placement_sessions;
