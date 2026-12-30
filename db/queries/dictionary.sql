-- Read queries for internal/dictionary (SYSTEM_DESIGN §10, "Search routing").
-- Ranking everywhere: exact match, then ordinary words before names and
-- pointer entries (dict_entries.secondary) that aren't on the HSK list (so
-- 中文 and 中国, which CC-CEDICT capitalises, aren't demoted), then HSK level,
-- then frequency.

-- name: SearchByHanzi :many
-- Prefix match on simplified or traditional characters.
SELECT id, simplified, traditional, pinyin_marked, definitions, hsk_level, frequency_rank,
       (simplified = sqlc.arg(q)::text OR traditional = sqlc.arg(q)::text)::bool AS exact
FROM dict_entries
WHERE simplified LIKE sqlc.arg(q)::text || '%' OR traditional LIKE sqlc.arg(q)::text || '%'
ORDER BY exact DESC, (secondary AND hsk_level IS NULL), hsk_level ASC NULLS LAST, frequency_rank ASC NULLS LAST, id
LIMIT sqlc.arg(lim);

-- name: SearchByNumbered :many
-- Numbered pinyin such as 'ma3' or 'ci2dian3'; the key has spaces removed and ü written u:.
SELECT id, simplified, traditional, pinyin_marked, definitions, hsk_level, frequency_rank,
       true::bool AS exact
FROM dict_entries
WHERE lower(replace(pinyin_numbered, ' ', '')) = sqlc.arg(q)::text
ORDER BY (secondary AND hsk_level IS NULL), hsk_level ASC NULLS LAST, frequency_rank ASC NULLS LAST, id
LIMIT sqlc.arg(lim);

-- name: SearchByToneless :many
-- Toneless pinyin: exact, then prefix, then trigram-similar ('zhidao' finds 知道).
SELECT id, simplified, traditional, pinyin_marked, definitions, hsk_level, frequency_rank,
       (pinyin_toneless = sqlc.arg(q)::text)::bool AS exact
FROM dict_entries
WHERE pinyin_toneless LIKE sqlc.arg(q)::text || '%' OR pinyin_toneless % sqlc.arg(q)::text
ORDER BY exact DESC,
         (pinyin_toneless LIKE sqlc.arg(q)::text || '%') DESC,
         (secondary AND hsk_level IS NULL),
         hsk_level ASC NULLS LAST, frequency_rank ASC NULLS LAST, id
LIMIT sqlc.arg(lim);

-- name: SearchEnglish :many
-- English full-text search over definitions. A sense equal to the query
-- (or to "to <query>" for verbs) counts as exact. CC-CEDICT packs several
-- senses into one definition with ";" ("to know; to become aware of").
SELECT id, simplified, traditional, pinyin_marked, definitions, hsk_level, frequency_rank,
       EXISTS (
           SELECT 1 FROM unnest(definitions) AS d(def), regexp_split_to_table(d.def, ';\s*') AS s(sense)
           WHERE lower(s.sense) IN (lower(sqlc.arg(q)::text), 'to ' || lower(sqlc.arg(q)::text))
       )::bool AS exact
FROM dict_entries
WHERE search_en @@ plainto_tsquery('english', sqlc.arg(q)::text)
ORDER BY exact DESC, (secondary AND hsk_level IS NULL), hsk_level ASC NULLS LAST, frequency_rank ASC NULLS LAST,
         ts_rank(search_en, plainto_tsquery('english', sqlc.arg(q)::text)) DESC, id
LIMIT sqlc.arg(lim);

-- name: GetEntry :one
SELECT id, simplified, traditional, pinyin_numbered, pinyin_marked, definitions, hsk_level, frequency_rank
FROM dict_entries
WHERE id = $1;

-- name: ListExamples :many
-- Example sentences containing an entry, easiest and shortest first.
-- Hidden sentences (trust < 0) are never shown.
SELECT s.id, s.source, s.zh, s.en, s.max_hsk
FROM sentence_words sw
JOIN sentences s ON s.id = sw.sentence_id
WHERE sw.entry_id = sqlc.arg(entry_id) AND s.trust >= 0
  AND (sqlc.narg(max_hsk)::smallint IS NULL OR s.max_hsk <= sqlc.narg(max_hsk)::smallint)
ORDER BY s.max_hsk ASC NULLS LAST, char_length(s.zh), s.id
LIMIT sqlc.arg(lim);

-- name: GetEntriesByIDs :many
-- Entries for the words found in a phrase; the caller restores phrase order.
SELECT id, simplified, traditional, pinyin_marked, definitions, hsk_level, frequency_rank,
       true::bool AS exact
FROM dict_entries
WHERE id = ANY(sqlc.arg(ids)::bigint[]);

-- name: DictionaryVersion :one
-- Changes whenever an import succeeds, so in-memory caches know to rebuild.
SELECT coalesce(max(finished_at), 'epoch')::timestamptz AS version
FROM import_runs
WHERE status = 'succeeded';

-- name: LevelWords :many
-- The words of one HSK level (SYSTEM_DESIGN §6.8), one entry per simplified
-- word: a word tagged under several readings keeps its most frequent one,
-- ordinary entries before pointer entries. Most frequent words first.
SELECT id, simplified, pinyin_marked, definitions, frequency_rank
FROM (
    SELECT DISTINCT ON (simplified) id, simplified, pinyin_marked, definitions, frequency_rank
    FROM dict_entries
    WHERE hsk_level = sqlc.arg(level)::smallint
    ORDER BY simplified, secondary, frequency_rank ASC NULLS LAST, id
) w
ORDER BY frequency_rank ASC NULLS LAST, id;

-- name: ListExerciseSentences :many
-- Candidate sentences for exercises (SYSTEM_DESIGN §6.7): for each entry,
-- up to 20 visible sentences with a translation, easiest and shortest first.
SELECT entry_id, id, zh, en
FROM (
    SELECT sw.entry_id, s.id, s.zh, s.en::text AS en,
           row_number() OVER (PARTITION BY sw.entry_id
                              ORDER BY s.max_hsk ASC NULLS LAST, char_length(s.zh), s.id) AS rn
    FROM sentence_words sw
    JOIN sentences s ON s.id = sw.sentence_id
    WHERE sw.entry_id = ANY(sqlc.arg(entry_ids)::bigint[]) AND s.trust >= 0 AND s.en IS NOT NULL
) ranked
WHERE rn <= 20
ORDER BY entry_id, rn;

-- name: EntryBands :many
-- The HSK band of each entry that has one (SYSTEM_DESIGN §9.6).
SELECT id, hsk_level::smallint AS band FROM dict_entries
WHERE id = ANY(sqlc.arg(ids)::bigint[]) AND hsk_level IS NOT NULL;

-- name: BandSizes :many
-- Words per HSK band, one per simplified word as in LevelWords (SYSTEM_DESIGN §9.4).
SELECT hsk_level::smallint AS band, count(DISTINCT simplified)::int AS words
FROM dict_entries WHERE hsk_level IS NOT NULL
GROUP BY hsk_level ORDER BY hsk_level;

-- name: BandWords :many
-- The words of some HSK bands for words for you (SYSTEM_DESIGN §9.10), one
-- entry per simplified word as in LevelWords, most frequent first.
SELECT id, simplified, pinyin_marked, definitions, hsk_level::smallint AS band
FROM (
    SELECT DISTINCT ON (simplified) id, simplified, pinyin_marked, definitions, hsk_level, frequency_rank
    FROM dict_entries
    WHERE hsk_level = ANY(sqlc.arg(bands)::smallint[])
    ORDER BY simplified, secondary, frequency_rank ASC NULLS LAST, id
) w
ORDER BY frequency_rank ASC NULLS LAST, id;
