import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Suggestions } from '../api/types'
import { fakeApi, renderAt } from '../test/fakeApi'
import { HomeScreen } from './Home'

const settings = { new_per_day: 20, card_types: ['recognition', 'recall'], desired_retention: 0.9, type_answers: true }
const deck = { id: 'd1', name: 'Class words', settings, note_count: 4, created_at: '' }
const summary = {
  day_start: '',
  day_end: '',
  today: '2026-12-05',
  due_count: 0,
  new_count: 0,
  decks: [{ deck_id: 'd1', due: 0, new: 0 }],
  days: [],
}
const queue = { day_start: '', day_end: '', due: [], new: [], due_count: 0, new_count: 0 }
const words: Suggestions = {
  band: 3,
  words: [
    { entry_id: 11, simplified: '词典', pinyin: 'cídiǎn', meaning: 'dictionary' },
    { entry_id: 12, simplified: '猫', pinyin: 'māo', meaning: 'cat' },
  ],
}

function home(suggestions: Suggestions, extra: Parameters<typeof fakeApi>[0] = {}) {
  return fakeApi({
    'GET /study/summary': () => summary,
    'GET /decks': () => ({ decks: [deck] }),
    'GET /study/queue': () => queue,
    'GET /learner/suggestions': () => suggestions,
    ...extra,
  })
}

const section = async () => within((await screen.findByRole('heading', { name: 'Words for you' })).closest('section')!)

beforeEach(() => localStorage.clear())
afterEach(() => vi.unstubAllGlobals())

describe('Words for you (SYSTEM_DESIGN §9.10)', () => {
  it('lists the words with the band in gold', async () => {
    home(words)
    renderAt('/', <HomeScreen />)
    const s = await section()
    expect(s.getByText('HSK 3')).toHaveClass('gold')
    expect(s.getByText('词典')).toBeInTheDocument()
    expect(s.getByText('dictionary')).toBeInTheDocument()
    expect(s.getAllByRole('listitem')).toHaveLength(2)
  })

  it('invites a learner with no level to the check', async () => {
    home({ band: null, words: [] })
    renderAt('/', <HomeScreen />)
    const s = await section()
    expect(s.getByText(/one-minute check/)).toBeInTheDocument()
    expect(s.getByRole('link', { name: 'Find my level' })).toHaveAttribute('href', '/check')
    expect(s.queryByRole('listitem')).not.toBeInTheDocument()
  })

  it('Know marks the word known, then says Known', async () => {
    const { calls } = home(words, {
      'PUT /knowledge/:id': () => ({ knowledge: { entry_id: 12, status: 'known', source: 'manual' }, cards_suspended: 0 }),
    })
    const user = userEvent.setup()
    renderAt('/', <HomeScreen />)
    const s = await section()
    await user.click(s.getByRole('button', { name: 'I already know 猫' }))
    await s.findByText('Known')
    expect(calls.find((c) => c.method === 'PUT')).toMatchObject({ path: '/knowledge/12', body: { status: 'known' } })
    expect(s.queryByRole('button', { name: 'I already know 猫' })).not.toBeInTheDocument()
    expect(s.getByRole('button', { name: 'I already know 词典' })).toBeInTheDocument()
  })

  it('+ opens the deck sheet and adds the word from the dictionary', async () => {
    const { calls } = home(words, {
      'POST /decks/:id/notes': (c) => ({ ...(c.body as object), deck_id: 'd1', kind: 'word', fields: {}, tags: [], origin: 'search', created_at: '' }),
    })
    const user = userEvent.setup()
    renderAt('/', <HomeScreen />)
    const s = await section()
    await user.click(s.getByRole('button', { name: 'Add 词典 to a deck' }))
    const sheet = await screen.findByRole('dialog', { name: 'Add 词典 to a deck' })
    expect(within(sheet).getByRole('radio', { name: /Class words/ })).toBeChecked()
    await user.click(within(sheet).getByRole('button', { name: 'Add' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    const add = calls.find((c) => c.method === 'POST')!
    expect(add.path).toBe('/decks/d1/notes')
    expect(add.body).toMatchObject({ entry_id: 11 })
    expect(await s.findByRole('button', { name: '词典 added' })).toBeDisabled()
    expect(await screen.findByText('Added 词典 to Class words.')).toBeInTheDocument()
  })
})
