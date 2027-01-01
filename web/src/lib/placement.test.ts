import { describe, expect, it } from 'vitest'
import { summary } from './placement'

describe('summary', () => {
  const bands = (...known: number[]) => known.map((k, i) => ({ band: i + 1, known: k, tested: true }))
  it.each([
    [bands(0.4, 0, 0, 0, 0, 0, 0), 120, false, 'You know about 40% of HSK 1. Around 100 words.'],
    [bands(0.9, 0.1, 0, 0, 0, 0, 0), 520, true, 'You know almost all of HSK 1 and about 10% of HSK 2. Around 500 words, as a rough estimate.'],
    [bands(1, 1, 1, 1, 0.9, 0, 0), 4321, false, 'You know almost all of HSK 1 to 5. Around 4,300 words.'],
    [bands(0, 0, 0, 0, 0, 0, 0), 3, false, 'HSK 1 is the place to start.'],
  ])('%#', (b, vocab_estimate, rough, want) => {
    expect(summary({ bands: b, vocab_estimate, rough })).toBe(want)
  })
})
