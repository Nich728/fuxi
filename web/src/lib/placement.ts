/** The vocabulary check's result in words (SYSTEM_DESIGN §9.4, system.md "Check result"). */
import type { PlacementResult } from '../api/types'
import { hskLabel } from './format'

export const clamp01 = (x: number) => Math.max(0, Math.min(1, x))

/** "HSK 1", "HSK 1 and 2", "HSK 1 to 4" (bands counted from 1). */
function bandRun(last: number): string {
  if (last === 1) return 'HSK 1'
  if (last === 2) return 'HSK 1 and 2'
  return `HSK 1 to ${last >= 7 ? '7–9' : last}`
}

/** A word count people can read at a glance: 650, not 647. */
function roundWords(n: number): number {
  if (n < 100) return Math.round(n / 10) * 10
  if (n < 1000) return Math.round(n / 50) * 50
  return Math.round(n / 100) * 100
}

/**
 * The one sentence under the level, e.g. "You know almost all of HSK 1 and 2
 * and about 60% of HSK 3. Around 650 words."
 */
export function summary(r: Pick<PlacementResult, 'bands' | 'vocab_estimate' | 'rough'>): string {
  const known = new Map(r.bands.map((b) => [b.band, clamp01(b.known)]))
  let solid = 0
  while (solid < 7 && (known.get(solid + 1) ?? 0) >= 0.85) solid++
  const next = solid < 7 ? solid + 1 : 0
  const pct = next ? Math.round(((known.get(next) ?? 0) * 100) / 10) * 10 : 0
  const part = pct > 0 ? `about ${pct}% of ${hskLabel(next)}` : ''
  let first: string
  if (solid && part) first = `You know almost all of ${bandRun(solid)} and ${part}.`
  else if (solid) first = `You know almost all of ${bandRun(solid)}.`
  else if (part) first = `You know ${part}.`
  else first = 'HSK 1 is the place to start.'
  const rounded = roundWords(r.vocab_estimate)
  if (rounded === 0) return first
  const words = rounded.toLocaleString('en')
  return r.rough ? `${first} Around ${words} words, as a rough estimate.` : `${first} Around ${words} words.`
}
