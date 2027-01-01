import { describe, expect, it } from 'vitest'
import { refill, type Slot } from './suggestions'

const word = (id: number) => ({ entry_id: id, simplified: `w${id}`, pinyin: '', meaning: '' })
const slots = (...ids: number[]): Slot[] => ids.map((id) => ({ word: word(id), fresh: false }))
const ids = (s: Slot[]) => s.map((x) => x.word.entry_id)

describe('refill', () => {
  it('puts the next word in the same place', () => {
    const out = refill(slots(1, 2, 3, 4, 5), [1, 3, 4, 5, 6].map(word), new Set([2]), new Set([2]))
    expect(ids(out)).toEqual([1, 6, 3, 4, 5])
    expect(out.map((s) => s.fresh)).toEqual([false, true, false, false, false])
  })

  it('never brings back a word handled while the list was on its way', () => {
    const out = refill(slots(1, 2, 3, 4, 5), [2, 3, 4, 5, 6].map(word), new Set([1]), new Set([1, 2]))
    expect(ids(out)).toEqual([6, 2, 3, 4, 5]) // 2 is still leaving: its own refill replaces it
  })

  it('closes up a place with nothing to fill it', () => {
    expect(ids(refill(slots(1, 2, 3), [1, 3].map(word), new Set([2]), new Set([2])))).toEqual([1, 3])
  })

  it('fills a short list back up', () => {
    expect(ids(refill(slots(1, 3), [1, 2, 3].map(word), new Set(), new Set()))).toEqual([1, 3, 2])
  })
})
