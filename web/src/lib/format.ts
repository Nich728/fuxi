/**
 * The interval shown under a rating button: how long from `from` until `due`.
 * Short and unambiguous: "<1m", "10m", "3h", "4d", "3mo", "1.2y".
 */
export function formatInterval(due: Date, from: Date): string {
  const mins = (due.getTime() - from.getTime()) / 60_000
  // Rounded, not truncated: a 1-minute step shown a moment later is still "1m".
  if (mins < 0.5) return '<1m'
  if (mins < 59.5) return `${Math.round(mins)}m`
  const hours = mins / 60
  if (hours < 23.5) return `${Math.round(hours)}h`
  const days = hours / 24
  if (days < 30) return `${Math.round(days)}d`
  const months = days / 30.44
  if (months < 12) return `${Math.round(months)}mo`
  const years = days / 365.25
  return `${years < 10 ? years.toFixed(1).replace(/\.0$/, '') : Math.round(years)}y`
}

export interface Sense {
  /** A leading usage label, such as "bound form", "Daoism" or "old". */
  tag?: string
  text: string
}

export interface Senses {
  senses: Sense[]
  /** Measure words from CC-CEDICT's "CL:" notes, simplified only ("条"). */
  measureWords: string[]
}

// CC-CEDICT cross-references: "條|条[tiao2]" → "条", "知道[zhi1 dao5]" → "知道".
const XREF = /(?:[^\s|[\](),;]+\|)?([^\s|[\](),;]+)\[[^\]]*\]/gu
const CL = /\(?CL:([^)]*)\)?/u
const TAG = /^\(([^()]{1,30})\)\s+(?=\S)/u

/**
 * A card's meaning as separate senses (PRD L2), for a readable list.
 * CC-CEDICT keeps senses apart (`definitions`); a note copied from the
 * dictionary joins them with "; ", so when the meaning is still exactly that
 * join, the entry's own senses are used. Otherwise (an edited note, a CSV
 * import, or before the entry has loaded) the meaning splits on ";".
 */
export function meaningSenses(meaning: string | undefined, definitions?: string[]): Senses {
  if (!meaning) return { senses: [], measureWords: [] }
  const parts = definitions && definitions.join('; ') === meaning ? definitions : meaning.split(/;\s*/)
  const measureWords: string[] = []
  const senses: Sense[] = []
  for (const part of parts) {
    let text = part.trim()
    const cl = CL.exec(text)
    if (cl) {
      for (const m of cl[1].matchAll(XREF)) if (!measureWords.includes(m[1])) measureWords.push(m[1])
      text = text.replace(CL, '').trim()
    }
    text = text.replace(XREF, '$1').replace(/\s{2,}/g, ' ').trim()
    if (!text) continue
    const tag = TAG.exec(text)
    senses.push(tag ? { tag: tag[1], text: text.slice(tag[0].length) } : { text })
  }
  // A meaning that was only a classifier note still says something.
  if (senses.length === 0 && measureWords.length === 0) senses.push({ text: meaning })
  return { senses, measureWords }
}

/** A sentence split around each occurrence of a word, for highlighting it. */
export function splitOnWord(sentence: string, word: string): { text: string; word: boolean }[] {
  if (!word) return [{ text: sentence, word: false }]
  const out: { text: string; word: boolean }[] = []
  let at = 0
  for (let i = sentence.indexOf(word); i !== -1; i = sentence.indexOf(word, at)) {
    if (i > at) out.push({ text: sentence.slice(at, i), word: false })
    out.push({ text: word, word: true })
    at = i + word.length
  }
  if (at < sentence.length) out.push({ text: sentence.slice(at), word: false })
  return out
}

/**
 * Orders a session so two cards of the same note (recognition and recall of
 * one word) are never back to back: the second would give the first away.
 * Later siblings move after the cards of other notes, keeping relative order.
 */
export function spreadSiblings<T extends { note_id: string }>(cards: T[]): T[] {
  const seen = new Set<string>()
  const first: T[] = []
  const later: T[] = []
  for (const c of cards) {
    ;(seen.has(c.note_id) ? later : first).push(c)
    seen.add(c.note_id)
  }
  return [...first, ...later]
}

/**
 * Example sentences written in the same script as the word. Tatoeba mixes
 * simplified and traditional; a learner of 词典 shouldn't be shown 查詞典.
 */
export function simplifiedExamples<T extends { zh: string }>(examples: T[], simplified: string): T[] {
  return examples.filter((e) => e.zh.includes(simplified))
}

/**
 * The example shown on a review card: the first simplified-script sentence
 * that has an English translation, so the learner can check the meaning;
 * an untranslated one only if none has a translation.
 */
export function reviewExample<T extends { zh: string; en?: string | null }>(examples: T[], simplified: string): T | undefined {
  const usable = simplifiedExamples(examples, simplified)
  return usable.find((e) => e.en) ?? usable[0]
}

/** "HSK 3", or "HSK 7–9" for the combined band. */
export function hskLabel(level: number | null | undefined): string | null {
  if (level == null) return null
  return level >= 7 ? 'HSK 7–9' : `HSK ${level}`
}

/** Chinese weekday names for the seal week, Monday 一 to Sunday 日. */
export function weekdayGlyph(isoDate: string): string {
  const [y, m, d] = isoDate.split('-').map(Number)
  const dow = new Date(Date.UTC(y, m - 1, d)).getUTCDay() // 0 = Sunday
  return '日一二三四五六'[dow]
}

const DIGITS = '一二三四五六七八九'

/** 1–31 in Chinese numerals: 5 → 五, 11 → 十一, 25 → 二十五. */
function chineseNumber(n: number): string {
  if (n < 10) return DIGITS[n - 1]
  const tens = Math.floor(n / 10)
  const ones = n % 10
  return (tens > 1 ? DIGITS[tens - 1] : '') + '十' + (ones ? DIGITS[ones - 1] : '')
}

/** The home date line: "十一月二十五日 · 星期三" for 2026-11-25. */
export function chineseDate(isoDate: string): string {
  const [, m, d] = isoDate.split('-').map(Number)
  return `${chineseNumber(m)}月${chineseNumber(d)}日 · 星期${weekdayGlyph(isoDate)}`
}

/**
 * A rough session length for the home summary: about 8 seconds a review and
 * 20 a new word, rounded up to whole minutes.
 */
export function sessionMinutes(due: number, fresh: number): number {
  return Math.max(1, Math.ceil((due * 8 + fresh * 20) / 60))
}

/** Plural helper for plain English counts: plural(3, 'card') → "3 cards". */
export function plural(n: number, word: string, many = word + 's'): string {
  return `${n} ${n === 1 ? word : many}`
}
