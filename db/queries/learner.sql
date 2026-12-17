-- Queries owned by internal/learner (SYSTEM_DESIGN §4.6).

-- name: UpsertKnowledge :one
INSERT INTO word_knowledge (id, user_id, entry_id, status, source, confidence, field_hlc, updated_at)
VALUES (sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(entry_id), sqlc.arg(status), sqlc.arg(source),
        sqlc.arg(confidence), sqlc.arg(field_hlc), sqlc.arg(updated_at)::timestamptz)
ON CONFLICT (user_id, entry_id) DO UPDATE
SET status = EXCLUDED.status, source = EXCLUDED.source, confidence = EXCLUDED.confidence,
    field_hlc = word_knowledge.field_hlc || EXCLUDED.field_hlc, updated_at = EXCLUDED.updated_at
RETURNING *;

-- name: DeleteKnowledge :execrows
DELETE FROM word_knowledge WHERE user_id = $1 AND entry_id = $2;

-- name: ListKnowledge :many
SELECT * FROM word_knowledge
WHERE user_id = sqlc.arg(user_id) AND entry_id = ANY(sqlc.arg(entry_ids)::bigint[])
ORDER BY entry_id;

-- name: GetProfile :one
SELECT * FROM learner_profiles WHERE user_id = $1;

-- name: UpsertProfile :one
INSERT INTO learner_profiles (user_id, band_estimates, prior, assumed_known_bands, vocab_estimate, level, source, updated_at)
VALUES (sqlc.arg(user_id), sqlc.arg(band_estimates), sqlc.arg(prior), sqlc.arg(assumed_known_bands)::smallint[],
        sqlc.arg(vocab_estimate), sqlc.arg(level), sqlc.arg(source), sqlc.arg(updated_at)::timestamptz)
ON CONFLICT (user_id) DO UPDATE
SET band_estimates = EXCLUDED.band_estimates, prior = EXCLUDED.prior,
    assumed_known_bands = EXCLUDED.assumed_known_bands, vocab_estimate = EXCLUDED.vocab_estimate,
    level = EXCLUDED.level, source = EXCLUDED.source, updated_at = EXCLUDED.updated_at
RETURNING *;

-- name: ListProfileUsers :many
-- Every user with a level, for the nightly recompute (SYSTEM_DESIGN §9.7).
SELECT user_id FROM learner_profiles ORDER BY user_id;

-- name: ListEvidenceRows :many
-- The user's rows that are direct evidence for the recompute: "I already know
-- this" and review results. Placement rows are the prior itself.
SELECT entry_id, status FROM word_knowledge
WHERE user_id = $1 AND source IN ('manual', 'review');

-- name: FailKnown :execrows
-- A word marked known was rated Again (SYSTEM_DESIGN §9.7, PRD FR-V-7).
UPDATE word_knowledge
SET status = 'learning', source = 'review', confidence = 0.9,
    field_hlc = field_hlc || sqlc.arg(field_hlc)::jsonb, updated_at = sqlc.arg(updated_at)::timestamptz
WHERE user_id = sqlc.arg(user_id) AND entry_id = sqlc.arg(entry_id) AND status = 'known';
