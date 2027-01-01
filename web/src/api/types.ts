// JSON shapes of the Fuxi API (SYSTEM_DESIGN §10). Times are RFC 3339 strings.

export type Rating = 1 | 2 | 3 | 4 // again, hard, good, easy

export interface Me {
  id: string
  email: string
  role: 'member' | 'owner'
  timezone: string
  day_starts_at: number
  settings: { explanation_language: 'en' | 'id'; tone_colours: boolean }
  created_at: string
}

export interface DictEntry {
  id: number
  simplified: string
  traditional: string
  pinyin: string
  definitions: string[]
  hsk_level: number | null // 7 means the combined 7–9 band
}

export interface Example {
  id: number
  source: 'tatoeba' | 'user' | 'ai'
  zh: string
  en: string | null
  max_hsk: number | null
}

export interface DictEntryDetail extends DictEntry {
  pinyin_numbered: string
  examples: Example[]
}

export interface SearchResult {
  results: DictEntry[]
  segmented: boolean
}

export interface DeckSettings {
  new_per_day: number
  card_types: string[]
  desired_retention: number
  /** Recall cards are answered by typing, and the app checks (PRD R8). */
  type_answers: boolean
  /** Days the word's interval must reach before tones, cloze or order cards start (§6.7). */
  unlock_days?: Partial<Record<'tones' | 'cloze' | 'order', number>>
}

export interface Deck {
  id: string
  name: string
  settings: DeckSettings
  note_count: number
  created_at: string
}

export interface Fields {
  hanzi?: string
  pinyin?: string
  meaning?: string
  sentence?: string
  cloze?: string
  notes?: string
}

export type CardState = 'new' | 'learning' | 'review' | 'relearning'

export interface Card {
  id: string
  type: string
  suspended: boolean
  state: CardState
  due_at: string
  reps: number
  lapses: number
  last_review_at: string | null
}

export interface Note {
  id: string
  deck_id: string
  entry_id: number | null
  kind: 'word' | 'sentence'
  fields: Fields
  tags: string[]
  origin: string
  created_at: string
  cards?: Card[]
}

export interface RatingPreview {
  again: string
  hard: string
  good: string
  easy: string
}

export interface QueueCard {
  card_id: string
  type: 'recognition' | 'recall' | 'tones' | 'cloze' | 'order'
  state: CardState
  due_at: string
  reps: number
  lapses: number
  deck_id: string
  note_id: string
  kind: 'word' | 'sentence'
  entry_id: number | null
  fields: Fields
  preview: RatingPreview
  /** Content of a tones, cloze or order card; missing means show it as recognition. */
  exercise?: ExerciseContent
}

export interface Queue {
  day_start: string
  day_end: string
  due: QueueCard[]
  new: QueueCard[]
  due_count: number
  new_count: number
}

export interface Summary {
  day_start: string
  day_end: string
  today: string
  due_count: number
  new_count: number
  decks: { deck_id: string; due: number; new: number }[]
  days: { date: string; reviews: number }[]
}

export interface ReviewResult {
  card: { card_id: string; state: CardState; due_at: string }
  duplicate: boolean
  replayed: boolean
}

/** A device's daily reminder (GET /v1/push/subscriptions/{id}). */
export interface PushReminder {
  id: string
  remind_at: string // HH:MM, local time
  last_sent_at: string | null
  created_at: string
}

export interface Knowledge {
  entry_id: number
  status: 'known' | 'learning' | 'unknown'
  source: 'placement' | 'manual' | 'review'
}

/** One HSK band's estimate; band 7 is HSK 7–9. */
export interface BandEstimate {
  band: number
  estimate: number
  assumed_known: boolean
}

/** The learner level (GET /v1/learner/profile, SYSTEM_DESIGN §9.7). */
export interface Profile {
  level: number
  vocab_estimate: number
  bands: BandEstimate[]
  source: 'placement' | 'manual' | 'recomputed'
  /** What the check or the hand-set level said, before reviews moved it. */
  prior_level: number
  prior_source: 'placement' | 'manual'
  prior_at: string
  updated_at: string
}

/** A word for you on the home screen (SYSTEM_DESIGN §9.10). */
export interface SuggestedWord {
  entry_id: number
  simplified: string
  pinyin: string
  meaning: string
}

export interface Suggestions {
  /** The learner's band (7 is HSK 7–9), or null before a level exists. */
  band: number | null
  words: SuggestedWord[]
}

export interface ImportResult {
  imported: number
  skipped: number // the deck already had that hanzi
  known?: number // HSK decks: words the user already knows, left out
  failed: number
  errors: { line: number; message: string }[]
}

export interface Job {
  id: number
  kind: string
  status: 'queued' | 'running' | 'succeeded' | 'failed' | 'dead'
  attempts: number
  error?: string
  result?: ImportResult
}

/** A checked answer, stored with its review (SYSTEM_DESIGN §6.7, FR-X-6). */
export interface Exercise {
  kind: 'recall' | 'tones' | 'cloze' | 'order'
  sentence_id?: number
  answer: string
  correct: boolean
  suggested_rating: Rating
  checker: 'app' | 'ai' | 'self'
}

/** What the queue sends to show and check an exercise card (SYSTEM_DESIGN §6.7). */
export interface ExerciseContent {
  kind: 'tones' | 'cloze' | 'order'
  /** Tones: accepted readings, the note's own first. */
  readings?: string[]
  sentence_id?: number
  sentence?: string
  translation?: string
  /** Cloze: the sentence around the gap, and four choices. */
  before?: string
  after?: string
  choices?: string[]
  /** Order: the sentence's words, shuffled. */
  tokens?: string[]
  answer: string
}

/** How long the learner has studied, from the check's first screen (SYSTEM_DESIGN §9.3). */
export type SelfReport = 'never' | 'lt_6m' | '6_12m' | '1_2y' | 'gt_2y'

/**
 * The vocabulary check (SYSTEM_DESIGN §9.8). Every endpoint returns this
 * view, so the client only renders `step`.
 */
export interface PlacementView {
  session: {
    id: string
    status: 'in_progress' | 'completed' | 'abandoned'
    word_cap: number // 30, or 60 after sharpen
    screens_total: number // word_cap / 5: the counter's "of N"
    words_shown: number
  }
  step: PlacementStep
}

export type PlacementStep =
  | { kind: 'screen'; screen: PlacementScreen }
  | { kind: 'question'; question: PlacementQuestion }
  | { kind: 'result'; result: PlacementResult }

/** Five words from one band. Nothing here says which are made up. */
export interface PlacementScreen {
  n: number // 1-based
  band: number // 1–7 (7 = HSK 7–9)
  words: { slot: number; text: string }[]
}

/** A meaning question. Nothing here says which option is right. */
export interface PlacementQuestion {
  seq: number
  text: string
  options: string[]
}

export type PlacementApply = 'mark_known' | 'verify_later'

export interface PlacementResult {
  level: number // one decimal, e.g. 2.6
  rough: boolean // fewer than 15 words answered
  vocab_estimate: number
  bands: { band: number; known: number; tested: boolean }[] // 7 rows, known 0–1
  known_words: number
  /** The made-up words, revealed once the check is over. */
  decoys: { shown: string[]; tapped: string[] }
  can_sharpen: boolean
  applied: PlacementApply | null
}
