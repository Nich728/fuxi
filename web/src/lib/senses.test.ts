import { describe, expect, it } from 'vitest'
import { meaningSenses, splitOnWord } from './format'

// 道 as CC-CEDICT stores it: nine senses, several with their own semicolons.
const dao = [
  'road; path',
  'CL:條|条[tiao2],股[gu3]',
  '(bound form) way; reason; principle',
  '(bound form) a skill; an art; a specialization',
  '(Daoism) the Way; the Dao',
  'to say (introducing a direct quotation, as in a novel)',
  '(bound form) to express; to extend (polite words)',
  'classifier for long thin things (rivers, cracks, shadows etc), barriers (walls, doors etc), questions (in an exam etc), commands, courses in a meal, steps in a process',
  '(old) circuit (administrative division)',
]

describe('meaningSenses', () => {
  it("uses the dictionary's own senses when the meaning is unchanged", () => {
    const { senses, measureWords } = meaningSenses(dao.join('; '), dao)
    expect(senses).toHaveLength(8)
    expect(senses[0]).toEqual({ text: 'road; path' })
    expect(senses[1]).toEqual({ tag: 'bound form', text: 'way; reason; principle' })
    expect(senses[3]).toEqual({ tag: 'Daoism', text: 'the Way; the Dao' })
    expect(senses[7]).toEqual({ tag: 'old', text: 'circuit (administrative division)' })
    expect(measureWords).toEqual(['条', '股'])
  })

  it('splits on semicolons for an edited or imported meaning', () => {
    expect(meaningSenses('to study; to learn', ['to study', 'other']).senses).toEqual([{ text: 'to study' }, { text: 'to learn' }])
    expect(meaningSenses('cat').senses).toEqual([{ text: 'cat' }])
  })

  it('takes classifier notes out of a sense and tidies cross-references', () => {
    const r = meaningSenses('dictionary (CL:本[ben3],部[bu4]); see 知道[zhi1 dao5]; variant of 個|个[ge4]')
    expect(r.senses.map((s) => s.text)).toEqual(['dictionary', 'see 知道', 'variant of 个'])
    expect(r.measureWords).toEqual(['本', '部'])
  })

  it('keeps a meaning that is only a classifier note', () => {
    expect(meaningSenses('CL:个[ge4]')).toEqual({ senses: [], measureWords: ['个'] })
    expect(meaningSenses(undefined)).toEqual({ senses: [], measureWords: [] })
  })

  it('reads a leading bracket as a usage tag only when text follows it', () => {
    expect(meaningSenses('(of a person) tall').senses).toEqual([{ tag: 'of a person', text: 'tall' }])
    expect(meaningSenses('(dated)').senses).toEqual([{ text: '(dated)' }])
  })
})

describe('splitOnWord', () => {
  it('marks every occurrence of the word', () => {
    expect(splitOnWord('他们分道而行。', '道')).toEqual([
      { text: '他们分', word: false },
      { text: '道', word: true },
      { text: '而行。', word: false },
    ])
    expect(splitOnWord('知道知道', '知道').filter((p) => p.word)).toHaveLength(2)
    expect(splitOnWord('你好', '')).toEqual([{ text: '你好', word: false }])
  })
})
