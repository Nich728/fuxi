/**
 * Checking typed answers (SYSTEM_DESIGN §6.7, PRD R8, R10, FR-X-3, FR-X-5).
 * The app checks; the learner rates. A check only suggests a rating, and the
 * learner confirms it or picks another (ADR-0019).
 */
import type { Rating } from '../api/types'
import { syllables } from './pinyin'

const MARKS: Record<string, string[]> = {
  a: ['ā', 'á', 'ǎ', 'à'],
  e: ['ē', 'é', 'ě', 'è'],
  i: ['ī', 'í', 'ǐ', 'ì'],
  o: ['ō', 'ó', 'ǒ', 'ò'],
  u: ['ū', 'ú', 'ǔ', 'ù'],
  ü: ['ǖ', 'ǘ', 'ǚ', 'ǜ'],
}

/** Where a syllable's tone mark goes: a or e, the o of ou, else the last vowel. */
function markVowel(s: string): number {
  for (const v of ['a', 'e']) {
    const i = s.indexOf(v)
    if (i >= 0) return i
  }
  const ou = s.indexOf('ou')
  if (ou >= 0) return ou
  for (let i = s.length - 1; i >= 0; i--) {
    if ('iouü'.includes(s[i])) return i
  }
  return -1
}

/**
 * Turns numbered pinyin into marks: "ni3 hao3" → "nǐ hǎo", "lv4" → "lǜ".
 * 5 (or 0) is the neutral tone and gets no mark. Text without numbers is
 * returned as it is, apart from v and u: written as ü.
 */
export function numbersToMarks(text: string): string {
  return text
    .replace(/u:|v/gi, (m) => (m[0] === m[0].toUpperCase() ? 'Ü' : 'ü'))
    .replace(/([a-zü]+)([0-5])/gi, (_, syl: string, n: string) => {
      const tone = Number(n)
      if (tone < 1 || tone > 4) return syl
      const lower = syl.toLowerCase()
      const i = markVowel(lower)
      if (i < 0) return syl
      return syl.slice(0, i) + MARKS[lower[i]][tone - 1] + syl.slice(i + 1)
    })
}

/**
 * The canonical form used to compare pinyin: each syllable without its mark,
 * followed by its tone (0 for neutral), lowercase, with spaces and
 * punctuation gone. "Nǐ hǎo", "ni3hao3" and "nǐhǎo" are all "ni3hao3".
 */
export function pinyinKey(text: string): string {
  return syllables(numbersToMarks(text).toLowerCase())
    .filter((s) => /\p{L}/u.test(s.text))
    .map((s) => s.text.normalize('NFD').replace(/[̀́̄̌]/g, '').normalize('NFC') + s.tone)
    .join('')
}

/** Han characters only, so "词典。" and " 词 典 " both match 词典. */
function hanziKey(text: string): string {
  return Array.from(text.matchAll(/\p{Script=Han}/gu), (m) => m[0]).join('')
}

export interface CheckResult {
  correct: boolean
  /** What was compared: the hanzi or the pinyin. */
  by: 'hanzi' | 'pinyin'
}

/**
 * Checks a typed recall answer against a card: the hanzi, or the pinyin with
 * tone marks or numbers. Writing it in Chinese characters is checked as
 * hanzi; anything else as pinyin, so a missing tone counts as wrong.
 */
export function checkRecall(answer: string, card: { hanzi?: string; pinyin?: string }): CheckResult {
  const typed = hanziKey(answer)
  if (typed) return { correct: !!card.hanzi && typed === hanziKey(card.hanzi), by: 'hanzi' }
  const key = pinyinKey(answer)
  return { correct: !!card.pinyin && key !== '' && key === pinyinKey(card.pinyin), by: 'pinyin' }
}

/**
 * The rating a check suggests: Again when wrong; when right, Good, or Hard
 * if it took more than twice the usual time for this kind of card.
 */
export function suggestRating(correct: boolean, ms: number, usualMs: number | undefined): Rating {
  if (!correct) return 1
  return usualMs !== undefined && ms > 2 * usualMs ? 2 : 3
}

// How long right answers usually take, per card type, kept on this device.
const TIMES_KEY = 'fuxi.answerTimes'
const KEEP = 30
const MIN_SAMPLES = 5

function loadTimes(): Record<string, number[]> {
  try {
    return JSON.parse(localStorage.getItem(TIMES_KEY) ?? '{}') as Record<string, number[]>
  } catch {
    return {}
  }
}

/** The median time of recent right answers for a card type, once there are enough. */
export function usualTime(cardType: string): number | undefined {
  const times = loadTimes()[cardType] ?? []
  if (times.length < MIN_SAMPLES) return undefined
  const sorted = [...times].sort((a, b) => a - b)
  const mid = sorted.length >> 1
  return sorted.length % 2 ? sorted[mid] : (sorted[mid - 1] + sorted[mid]) / 2
}

/** Records the time a right answer took. */
export function recordTime(cardType: string, ms: number): void {
  const times = loadTimes()
  times[cardType] = [...(times[cardType] ?? []), Math.round(ms)].slice(-KEEP)
  try {
    localStorage.setItem(TIMES_KEY, JSON.stringify(times))
  } catch {
    // Private mode or a full store: suggestions just stay at Good.
  }
}

/** A syllable to give a tone to: its letters without a mark, and its tone (0 neutral). */
export interface ToneSyllable {
  base: string
  tone: 0 | 1 | 2 | 3 | 4
}

/** The syllables of a pinyin reading, for a tones card: "cídiǎn" → ci 2, dian 3. */
export function toneSyllables(pinyin: string): ToneSyllable[] {
  return syllables(numbersToMarks(pinyin))
    .filter((s) => /\p{L}/u.test(s.text))
    .map((s) => ({ base: s.text.normalize('NFD').replace(/[\u0300\u0301\u0304\u030c]/g, '').normalize('NFC'), tone: s.tone }))
}

/** A syllable written with a tone: ci, 2 → cí; 0 leaves it unmarked. */
export function withTone(base: string, tone: number): string {
  return tone === 0 ? base : numbersToMarks(base + tone)
}

/**
 * Checks the tones picked for the syllables shown against every accepted
 * reading of the word (a 多音字 has several, SYSTEM_DESIGN §6.7). Only
 * readings with the same syllables count: 的 is de or dì, so dè is wrong.
 */
export function checkTones(picked: number[], shown: string, readings: string[]): boolean {
  const bases = toneSyllables(shown).map((s) => s.base.toLowerCase())
  return readings.some((r) => {
    const syl = toneSyllables(r)
    return (
      syl.length === picked.length &&
      syl.every((s, i) => s.base.toLowerCase() === bases[i] && s.tone === picked[i])
    )
  })
}

/** Checks a sentence put back in order. Equal words may swap places. */
export function checkOrder(tokens: string[], answer: string): boolean {
  return tokens.join('') === answer
}
