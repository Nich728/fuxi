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

-- The vocabulary check (SYSTEM_DESIGN §9.3, §9.8).

-- name: CreatePlacement :one
-- A retried start with the same id inserts nothing and returns no row.
INSERT INTO placement_sessions (id, user_id, self_report, word_cap, state, started_at, updated_at)
VALUES (sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(self_report), sqlc.arg(word_cap), sqlc.arg(state),
        sqlc.arg(now)::timestamptz, sqlc.arg(now)::timestamptz)
ON CONFLICT (id) DO NOTHING
RETURNING *;

-- name: LockPlacement :one
SELECT * FROM placement_sessions WHERE id = $1 AND user_id = $2 FOR UPDATE;

-- name: GetPlacement :one
SELECT * FROM placement_sessions WHERE id = $1 AND user_id = $2;

-- name: UpdatePlacement :exec
UPDATE placement_sessions
SET status = sqlc.arg(status), word_cap = sqlc.arg(word_cap), state = sqlc.arg(state),
    result = sqlc.arg(result), applied = sqlc.narg(applied),
    updated_at = sqlc.arg(updated_at)::timestamptz, finished_at = sqlc.narg(finished_at)::timestamptz
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);

-- name: ListPlacementItems :many
-- The caller has checked that the session is the user's.
SELECT * FROM placement_items WHERE session_id = $1 ORDER BY seq;

-- name: InsertPlacementItem :exec
INSERT INTO placement_items (session_id, seq, screen, slot, kind, entry_id, pseudo_id, band, text, options)
VALUES (sqlc.arg(session_id), sqlc.arg(seq), sqlc.arg(screen), sqlc.narg(slot), sqlc.arg(kind),
        sqlc.narg(entry_id), sqlc.narg(pseudo_id), sqlc.arg(band), sqlc.arg(text), sqlc.narg(options));

-- name: AnswerPlacementItem :exec
UPDATE placement_items SET answer = sqlc.arg(answer), answered_at = sqlc.arg(answered_at)::timestamptz
WHERE session_id = sqlc.arg(session_id) AND seq = sqlc.arg(seq);

-- name: UnseenPseudoWords :many
-- A band's made-up words this user hasn't been shown in any check, so a
-- retake can't be passed by remembering them.
SELECT p.id, p.text FROM pseudo_words p
WHERE p.band = sqlc.arg(band) AND NOT EXISTS (
    SELECT 1 FROM placement_items i JOIN placement_sessions s ON s.id = i.session_id
    WHERE s.user_id = sqlc.arg(user_id) AND i.pseudo_id = p.id)
ORDER BY p.id;

-- name: BandPseudoWords :many
-- Every made-up word of a band, once a user has seen them all.
SELECT id, text FROM pseudo_words WHERE band = $1 ORDER BY id;

-- name: IdlePlacements :many
-- Checks nobody has answered since before, for placement.abandon.
SELECT id, user_id FROM placement_sessions
WHERE status = 'in_progress' AND updated_at < sqlc.arg(before)::timestamptz
ORDER BY updated_at;

-- name: UpsertPlacementKnowledge :exec
-- A check's answer for one word (SYSTEM_DESIGN §9.5). It never overwrites
-- what the user said by hand or what reviews showed.
INSERT INTO word_knowledge (id, user_id, entry_id, status, source, confidence, field_hlc, updated_at)
VALUES (sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(entry_id), sqlc.arg(status), 'placement',
        sqlc.arg(confidence), sqlc.arg(field_hlc), sqlc.arg(updated_at)::timestamptz)
ON CONFLICT (user_id, entry_id) DO UPDATE
SET status = EXCLUDED.status, confidence = EXCLUDED.confidence,
    field_hlc = word_knowledge.field_hlc || EXCLUDED.field_hlc, updated_at = EXCLUDED.updated_at
WHERE word_knowledge.source = 'placement';
