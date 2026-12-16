import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { QueueCard } from '../api/types'
import { fakeApi, renderAt } from '../test/fakeApi'
import { ReviewScreen } from './Review'

const deck = {
  id: 'd1',
  name: 'HSK 1',
  settings: { new_per_day: 20, card_types: ['recognition', 'recall'], desired_retention: 0.9, type_answers: true },
  note_count: 2,
  created_at: '',
}

function card(id: string, hanzi: string, type: QueueCard['type'] = 'recognition'): QueueCard {
  const now = Date.now()
  const at = (ms: number) => new Date(now + ms).toISOString()
  return {
    card_id: id,
    type,
    state: 'new',
    due_at: at(-1000),
    reps: 0,
    lapses: 0,
    deck_id: 'd1',
    note_id: 'n-' + id,
    kind: 'word',
    entry_id: null,
    fields: { hanzi, pinyin: 'cídiǎn', meaning: 'dictionary' },
    preview: { again: at(60_000), hard: at(6 * 60_000), good: at(10 * 60_000), easy: at(8 * 86_400_000) },
  }
}

const queueOf = (...cards: QueueCard[]) => ({ day_start: '', day_end: '', due: [], new: cards, due_count: 0, new_count: cards.length })
const reviewed = (cardId: string) => ({ card: { card_id: cardId, state: 'learning', due_at: '' }, duplicate: false, replayed: false })

afterEach(() => {
  vi.unstubAllGlobals()
  localStorage.clear()
})

describe('ReviewScreen', () => {
  it('reveals, rates, sends the review and moves on', async () => {
    const { calls } = fakeApi({
      'GET /study/queue': () => queueOf(card('c1', '词典'), card('c2', '你好', 'recall')),
      'GET /decks': () => ({ decks: [deck] }),
      'POST /reviews': (c) => reviewed((c.body as { card_id: string }).card_id),
    })
    const posts = () => calls.filter((c) => c.method === 'POST')
    const user = userEvent.setup()
    renderAt('/review', <ReviewScreen />)

    expect(await screen.findByText('词典')).toBeInTheDocument()
    expect(screen.getByText('HSK 1')).toBeInTheDocument()
    expect(screen.queryByText('dictionary')).not.toBeInTheDocument()
    expect(screen.getByLabelText('2 cards left')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Show answer' }))
    expect(screen.getByText('dictionary')).toBeInTheDocument()
    // Each rating shows its interval from the server's preview.
    expect(screen.getByRole('button', { name: /Again\s*1m/ })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Good\s*10m/ })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Easy\s*8d/ })).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: /Good/ }))

    // The recall card asks with the meaning and hides the hanzi until revealed.
    expect(await screen.findByLabelText('1 card left')).toBeInTheDocument()
    expect(screen.getByText('dictionary')).toBeInTheDocument()
    expect(screen.queryByText('你好')).not.toBeInTheDocument()

    await waitFor(() => expect(posts()).toHaveLength(1))
    const sent = posts()[0].body as Record<string, unknown>
    expect(sent).toMatchObject({ card_id: 'c1', rating: 3, device_id: localStorage.getItem('fuxi.device') })
    expect(sent.id).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-7/)
    expect(Date.parse(sent.reviewed_at as string)).not.toBeNaN()

    // Keyboard: space reveals, 1 is Again.
    await user.keyboard(' ')
    expect(screen.getByText('你好')).toBeInTheDocument()
    await user.keyboard('1')

    // Both ratings were learning steps due within the session, so they come back.
    expect(await screen.findByText(/2 cards are still being learned/)).toBeInTheDocument()
    expect(screen.getByText(/50% remembered/)).toBeInTheDocument() // one Again out of two
    await waitFor(() => expect(posts()).toHaveLength(2))
  })

  it('retries a failed send with the same id', async () => {
    let attempts = 0
    const ids = new Set<string>()
    fakeApi({
      'GET /study/queue': () => queueOf(card('c1', '词典')),
      'GET /decks': () => ({ decks: [deck] }),
      'POST /reviews': (c) => {
        ids.add((c.body as { id: string }).id)
        attempts++
        if (attempts === 1) return new Response('{}', { status: 503 })
        return reviewed('c1')
      },
    })
    const user = userEvent.setup()
    renderAt('/review', <ReviewScreen />)
    await user.click(await screen.findByRole('button', { name: 'Show answer' }))
    await user.click(screen.getByRole('button', { name: /Easy/ }))
    expect(await screen.findByText('Session done')).toBeInTheDocument()
    await waitFor(() => expect(attempts).toBe(2), { timeout: 3000 })
    expect(ids.size).toBe(1)
  })

  it('lists the senses, tucks long entries away, and marks the word in its example', async () => {
    const definitions = [
      'road; path',
      'CL:條|条[tiao2],股[gu3]',
      '(bound form) way; reason; principle',
      '(Daoism) the Way; the Dao',
      'to say',
      '(old) circuit (administrative division)',
    ]
    const dao = { ...card('c1', '道'), entry_id: 5, fields: { hanzi: '道', pinyin: 'dào', meaning: definitions.join('; ') } }
    fakeApi({
      'GET /study/queue': () => queueOf(dao),
      'GET /decks': () => ({ decks: [deck] }),
      'GET /dict/entries/5': () => ({
        id: 5,
        simplified: '道',
        traditional: '道',
        pinyin: 'dào',
        pinyin_numbered: 'dao4',
        definitions,
        hsk_level: 4,
        examples: [{ id: 1, source: 'tatoeba', zh: '他们分道而行。', en: 'They went their separate ways.', max_hsk: 4 }],
      }),
    })
    const user = userEvent.setup()
    renderAt('/review', <ReviewScreen />)
    await user.click(await screen.findByRole('button', { name: 'Show answer' }))

    // Five senses: the first three, then a button for the other two.
    const items = await screen.findAllByRole('listitem')
    expect(items.map((li) => li.textContent)).toEqual(['road; path', 'bound formway; reason; principle', 'Daoismthe Way; the Dao'])
    await user.click(screen.getByRole('button', { name: '2 more meanings' }))
    expect(screen.getAllByRole('listitem')).toHaveLength(5)
    expect(screen.getByText('Measure words')).toBeInTheDocument()
    expect(screen.getByText('条、股')).toBeInTheDocument()

    const word = screen.getByText('道', { selector: 'mark' })
    expect(word.closest('blockquote')).toHaveTextContent('他们分道而行。')
  })

  it('turns the card over when it is tapped, with the front hidden from screen readers', async () => {
    fakeApi({
      'GET /study/queue': () => queueOf(card('c1', '词典')),
      'GET /decks': () => ({ decks: [deck] }),
    })
    const user = userEvent.setup()
    renderAt('/review', <ReviewScreen />)

    const front = (await screen.findByText('词典')).closest('.flip-face')!
    const flip = front.closest('.flip')!
    expect(flip).not.toHaveClass('is-flipped')
    expect(front).not.toHaveAttribute('aria-hidden')

    await user.click(screen.getByText('词典'))
    expect(flip).toHaveClass('is-flipped')
    expect(front).toHaveAttribute('aria-hidden', 'true')
    // The back has the answer, and its hanzi is the one a screen reader finds.
    expect(screen.getByText('dictionary')).toBeInTheDocument()
    expect(screen.getAllByText('词典').filter((el) => !el.closest('[aria-hidden="true"]'))).toHaveLength(1)
    expect(screen.getByRole('button', { name: /Good/ })).toBeInTheDocument()
  })

  it("doesn't turn a recall card when its prompt's own button is tapped", async () => {
    const long = { ...card('c1', '道', 'recall'), fields: { hanzi: '道', pinyin: 'dào', meaning: 'road; to say; principle; a measure word; method' } }
    fakeApi({
      'GET /study/queue': () => queueOf(long),
      'GET /decks': () => ({ decks: [deck] }),
    })
    const user = userEvent.setup()
    renderAt('/review', <ReviewScreen />)

    await user.click(await screen.findByRole('button', { name: /more meanings/ }))
    expect(screen.queryByText('道')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Show answer' })).toBeInTheDocument()
  })

  it('checks a typed answer, suggests a rating and sends what was chosen', async () => {
    const { calls } = fakeApi({
      'GET /study/queue': () => queueOf(card('c1', '词典', 'recall'), card('c2', '词典', 'recall')),
      'GET /decks': () => ({ decks: [deck] }),
      'POST /reviews': (c) => reviewed((c.body as { card_id: string }).card_id),
    })
    const posts = () => calls.filter((c) => c.method === 'POST').map((c) => c.body as Record<string, unknown>)
    const user = userEvent.setup()
    renderAt('/review', <ReviewScreen />)

    // A wrong tone: Again is suggested (filled), the learner picks Hard.
    expect(await screen.findByText('Type it in hanzi or pinyin')).toBeInTheDocument()
    await user.type(screen.getByLabelText('Your answer'), 'ci2 dian4{Enter}')
    expect(screen.getByText('Not quite')).toBeInTheDocument()
    expect(screen.getByText('ci2 dian4')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Again.*suggested/ })).toHaveClass('is-primary')
    expect(screen.getByRole('button', { name: /Good/ })).not.toHaveClass('is-primary')
    await user.click(screen.getByRole('button', { name: /Hard/ }))
    await waitFor(() => expect(posts()).toHaveLength(1))
    expect(posts()[0]).toMatchObject({
      card_id: 'c1',
      rating: 2,
      exercise: { kind: 'recall', answer: 'ci2 dian4', correct: false, suggested_rating: 1, checker: 'app' },
    })

    // Right in hanzi: Good is suggested and Enter takes it.
    await user.type(await screen.findByLabelText('Your answer'), '词典')
    await user.click(screen.getByRole('button', { name: 'Check' }))
    expect(screen.getByText('Right')).toBeInTheDocument()
    await user.keyboard('{Enter}')
    await waitFor(() => expect(posts()).toHaveLength(2))
    expect(posts()[1]).toMatchObject({ card_id: 'c2', rating: 3, exercise: { correct: true, suggested_rating: 3 } })
  })

  it('rates by hand when the answer is skipped or the deck has typing off', async () => {
    const { calls } = fakeApi({
      'GET /study/queue': () => queueOf(card('c1', '词典', 'recall'), { ...card('c2', '你好', 'recall'), deck_id: 'd2' }),
      'GET /decks': () => ({ decks: [deck, { ...deck, id: 'd2', settings: { ...deck.settings, type_answers: false } }] }),
      'POST /reviews': (c) => reviewed((c.body as { card_id: string }).card_id),
    })
    const user = userEvent.setup()
    renderAt('/review', <ReviewScreen />)

    // Show answer skips typing: no verdict, Good is filled, no exercise sent.
    await user.click(await screen.findByRole('button', { name: 'Show answer' }))
    expect(screen.queryByText('Right')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Good/ })).toHaveClass('is-primary')
    await user.click(screen.getByRole('button', { name: /Easy/ }))

    // The second deck doesn't type answers.
    expect(await screen.findByText('Say or write it, then check')).toBeInTheDocument()
    expect(screen.queryByLabelText('Your answer')).not.toBeInTheDocument()
    await waitFor(() => expect(calls.filter((c) => c.method === 'POST')).toHaveLength(1))
    expect(calls.find((c) => c.method === 'POST')!.body).not.toHaveProperty('exercise')
  })

  it('checks tones, cloze and order cards and sends what was answered', async () => {
    const tones = { ...card('t1', '词典', 'tones'), exercise: { kind: 'tones' as const, readings: ['cídiǎn'], answer: 'cídiǎn' } }
    const cloze = {
      ...card('c1', '词典', 'cloze'),
      exercise: {
        kind: 'cloze' as const,
        sentence_id: 7,
        sentence: '我有一本词典。',
        translation: 'I have a dictionary.',
        before: '我有一本',
        after: '。',
        choices: ['字典', '词典', '老师', '学生'],
        answer: '词典',
      },
    }
    const order = {
      ...card('o1', '词典', 'order'),
      exercise: {
        kind: 'order' as const,
        sentence_id: 8,
        sentence: '我有一本词典。',
        translation: 'I have a dictionary.',
        tokens: ['词典', '一', '我', '本', '有'],
        answer: '我有一本词典',
      },
    }
    const { calls } = fakeApi({
      'GET /study/queue': () => queueOf(tones, cloze, order),
      'GET /decks': () => ({ decks: [deck] }),
      'POST /reviews': (c) => reviewed((c.body as { card_id: string }).card_id),
    })
    const posts = () => calls.filter((c) => c.method === 'POST').map((c) => c.body as Record<string, unknown>)
    const user = userEvent.setup()
    renderAt('/review', <ReviewScreen />)

    // Tones: cí diǎn is right; Check waits until every syllable has a tone.
    expect(await screen.findByText('Pick the tone of each syllable')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Check' })).toBeDisabled()
    await user.click(screen.getByRole('radio', { name: 'cí, tone 2' }))
    await user.click(screen.getByRole('radio', { name: 'diǎn, tone 3' }))
    await user.click(screen.getByRole('button', { name: 'Check' }))
    expect(screen.getByText('Right')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: /Good/ }))
    await waitFor(() => expect(posts()).toHaveLength(1))
    expect(posts()[0]).toMatchObject({ card_id: 't1', exercise: { kind: 'tones', answer: 'cí diǎn', correct: true } })

    // Cloze: the gap, the translation, and a wrong pick suggests Again.
    expect(await screen.findByText('Pick the missing word')).toBeInTheDocument()
    expect(screen.getByText('I have a dictionary.')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: '字典' }))
    expect(screen.getByText('Not quite')).toBeInTheDocument()
    expect(screen.getByText('You picked')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Again.*suggested/ })).toHaveClass('is-primary')
    await user.click(screen.getByRole('button', { name: /Again/ }))
    await waitFor(() => expect(posts()).toHaveLength(2))
    expect(posts()[1]).toMatchObject({ card_id: 'c1', rating: 1, exercise: { kind: 'cloze', sentence_id: 7, answer: '字典', correct: false } })

    // Order: tap the words in order; a placed word can be taken back.
    expect(await screen.findByText('Put the words in order')).toBeInTheDocument()
    const words = screen.getByRole('group', { name: 'Words' })
    for (const w of ['我', '本']) await user.click(within(words).getByRole('button', { name: w }))
    await user.click(screen.getByRole('button', { name: 'Remove 本' }))
    for (const w of ['有', '一', '本', '词典']) await user.click(within(words).getByRole('button', { name: w }))
    await user.click(screen.getByRole('button', { name: 'Check' }))
    expect(screen.getByText('Right')).toBeInTheDocument()
    await user.keyboard('{Enter}')
    await waitFor(() => expect(posts()).toHaveLength(3))
    expect(posts()[2]).toMatchObject({ card_id: 'o1', rating: 3, exercise: { kind: 'order', sentence_id: 8, answer: '我 有 一 本 词典', correct: true } })
  })

  it('shows an exercise card without its content as a recognition card', async () => {
    fakeApi({
      'GET /study/queue': () => queueOf(card('c1', '词典', 'cloze')),
      'GET /decks': () => ({ decks: [deck] }),
    })
    renderAt('/review', <ReviewScreen />)
    expect(await screen.findByText('词典')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Show answer' })).toBeInTheDocument()
    expect(screen.queryByText('Pick the missing word')).not.toBeInTheDocument()
  })

  it('says when nothing is due', async () => {
    fakeApi({
      'GET /study/queue': () => queueOf(),
      'GET /decks': () => ({ decks: [deck] }),
    })
    renderAt('/review', <ReviewScreen />)
    expect(await screen.findByText('Nothing to review')).toBeInTheDocument()
  })
})
