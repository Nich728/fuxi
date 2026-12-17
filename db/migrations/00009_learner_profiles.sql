-- The learner level (SYSTEM_DESIGN §4.6, §9.4, §9.7). Owned by internal/learner.
-- band_estimates is the current estimate per HSK band ("1" … "7", where 7 is
-- the 7–9 band); prior is what the check or a hand-set level said, kept so the
-- nightly recompute can blend it with real evidence:
-- {"estimates": {"1": 0.95, …}, "weights": {"1": 6, …}, "level": 2.6, "source": "manual", "at": "…"}.

-- +goose Up
CREATE TABLE learner_profiles (
    user_id              uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    band_scheme          text NOT NULL DEFAULT 'hsk3' CHECK (band_scheme IN ('hsk3')),
    band_estimates       jsonb NOT NULL,
    prior                jsonb NOT NULL,
    assumed_known_bands  smallint[] NOT NULL DEFAULT '{}',
    vocab_estimate       integer NOT NULL,
    level                numeric(3,1) NOT NULL,
    source               text NOT NULL CHECK (source IN ('placement', 'manual', 'recomputed')),
    updated_at           timestamptz NOT NULL
);

-- +goose Down
DROP TABLE learner_profiles;
