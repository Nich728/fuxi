import { beforeEach, describe, expect, it } from 'vitest'
import { checkRecall, numbersToMarks, pinyinKey, recordTime, suggestRating, usualTime } from './check'

describe('numbersToMarks', () => {
  it.each([
    ['ni3 hao3', 'nǐ hǎo'],
    ['ci2dian3', 'cídiǎn'],
    ['lv4', 'lǜ'],
    ['nu:3', 'nǚ'],
    ['zhou1', 'zhōu'],
    ['gui4', 'guì'],
    ['liu2', 'liú'],
    ['ma5', 'ma'],
    ['Zhong1guo2', 'Zhōngguó'],
    ['nǐ hǎo', 'nǐ hǎo'],
  ])('%s → %s', (input, want) => {
    expect(numbersToMarks(input)).toBe(want)
  })
})

describe('pinyinKey', () => {
  it('ignores spaces, case and how tones are written', () => {
    const want = pinyinKey('nǐ hǎo')
    expect(want).toBe('ni3hao3')
    for (const s of ['Nǐhǎo', 'ni3 hao3', 'NI3HAO3', 'nǐ  hǎo!']) expect(pinyinKey(s)).toBe(want)
  })
  it('keeps ü apart from u', () => {
    expect(pinyinKey('lǜ')).toBe('lü4')
    expect(pinyinKey('lv4')).toBe('lü4')
    expect(pinyinKey('lu4')).not.toBe(pinyinKey('lǜ'))
  })
  it('gives the neutral tone 0', () => {
    expect(pinyinKey('xièxie')).toBe('xie4xie0')
    expect(pinyinKey('xie4xie5')).toBe('xie4xie0')
  })
})

describe('checkRecall', () => {
  const card = { hanzi: '词典', pinyin: 'cídiǎn' }
  it.each([
    ['词典', true, 'hanzi'],
    [' 词 典。', true, 'hanzi'],
    ['字典', false, 'hanzi'],
    ['cídiǎn', true, 'pinyin'],
    ['ci2 dian3', true, 'pinyin'],
    ['ci2 dian4', false, 'pinyin'],
    ['cidian', false, 'pinyin'], // tones are part of the answer
    ['', false, 'pinyin'],
  ])('%j → %s', (answer, correct, by) => {
    expect(checkRecall(answer, card)).toEqual({ correct, by })
  })
})

describe('suggestRating', () => {
  it('suggests Again when wrong, Good when right, Hard when slow', () => {
    expect(suggestRating(false, 1000, 4000)).toBe(1)
    expect(suggestRating(true, 5000, 4000)).toBe(3)
    expect(suggestRating(true, 8001, 4000)).toBe(2)
    expect(suggestRating(true, 60_000, undefined)).toBe(3)
  })
})

describe('usualTime', () => {
  beforeEach(() => localStorage.clear())
  it('is the median of recent right answers once there are five', () => {
    for (const ms of [3000, 1000, 2000, 9000]) recordTime('recall', ms)
    expect(usualTime('recall')).toBeUndefined()
    recordTime('recall', 4000)
    expect(usualTime('recall')).toBe(3000)
    expect(usualTime('tones')).toBeUndefined()
  })
})
