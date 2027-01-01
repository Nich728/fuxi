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

  // A server that, like the real one, lists the first two words not yet handled.
  const shelf = [...words.words, { entry_id: 13, simplified: '天气', pinyin: 'tiānqì', meaning: 'weather' }]
  function server() {
    const handled = new Set<number>()
    const idOf = (path: string) => Number(path.split('/').at(-1))
    return home(words, {
      'GET /learner/suggestions': () => ({ band: 3, words: shelf.filter((w) => !handled.has(w.entry_id)).slice(0, 2) }),
      'PUT /knowledge/:id': (c) => {
        handled.add(idOf(c.path))
        return { knowledge: { entry_id: idOf(c.path), status: 'known', source: 'manual' }, cards_suspended: 0 }
      },
      'DELETE /knowledge/:id': (c) => {
        handled.delete(idOf(c.path))
        return new Response(null, { status: 204 })
      },
      'POST /decks/:id/notes': (c) => {
        handled.add((c.body as { entry_id: number }).entry_id)
        return { ...(c.body as object), deck_id: 'd1', kind: 'word', fields: {}, tags: [], origin: 'search', created_at: '' }
      },
    })
  }
  const hanzi = (s: Awaited<ReturnType<typeof section>>) =>
    s.getAllByRole('listitem').map((li) => li.querySelector('.wfy-hanzi')!.textContent)

  it('Know marks the word known and the next word takes its place; Undo brings it back', async () => {
    const { calls } = server()
    const user = userEvent.setup()
    renderAt('/', <HomeScreen />)
    const s = await section()
    const before = hanzi(s)
    await user.click(s.getByRole('button', { name: 'I already know 猫' }))
    expect(await s.findByText('天气')).toBeInTheDocument()
    expect(calls.find((c) => c.method === 'PUT')).toMatchObject({ path: '/knowledge/12', body: { status: 'known' } })
    expect(hanzi(s)).toEqual(before.map((h) => (h === '猫' ? '天气' : h)))
    // Keyboard focus carries on to the word that took the place.
    expect(s.getByRole('button', { name: 'I already know 天气' })).toHaveFocus()

    await user.click(screen.getByRole('button', { name: 'Undo' }))
    await waitFor(() => expect(hanzi(s)).toEqual(before))
  })

  it('keeps the word when marking it fails', async () => {
    home(words, { 'PUT /knowledge/:id': () => new Response(JSON.stringify({ detail: 'No luck.' }), { status: 500 }) })
    const user = userEvent.setup()
    renderAt('/', <HomeScreen />)
    const s = await section()
    await user.click(s.getByRole('button', { name: 'I already know 猫' }))
    expect(await screen.findByText('No luck.')).toBeInTheDocument()
    expect(s.getByRole('button', { name: 'I already know 猫' })).toHaveAttribute('aria-disabled', 'false')
  })

  it('+ opens the deck sheet and adds the word from the dictionary', async () => {
    const { calls } = server()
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
    expect(await screen.findByText('Added 词典 to Class words.')).toBeInTheDocument()
    expect(await s.findByText('天气')).toBeInTheDocument()
    expect(s.queryByText('词典')).not.toBeInTheDocument()
  })
})
