import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { fakeApi, renderAt } from '../test/fakeApi'
import { DeckScreen } from './Deck'
import { DecksScreen } from './Decks'

const summary = { day_start: '', day_end: '', today: '2026-12-05', due_count: 0, new_count: 0, decks: [], days: [] }
const settings = { new_per_day: 20, card_types: ['recognition', 'recall'], desired_retention: 0.9 }

afterEach(() => vi.unstubAllGlobals())

describe('New deck from an HSK level (PRD L6)', () => {
  it('creates the deck, starts adding the level, and opens it', async () => {
    const { calls } = fakeApi({
      'GET /decks': () => ({ decks: [] }),
      'GET /study/summary': () => summary,
      'POST /decks': (c) => ({ ...(c.body as object), settings, note_count: 0, created_at: '' }),
      'POST /decks/:id/hsk': () => ({ job_id: 7 }),
    })
    const user = userEvent.setup()
    const { history } = renderAt('/decks', <DecksScreen />)

    await user.click(await screen.findByRole('button', { name: /New deck/ }))
    await user.click(screen.getByRole('radio', { name: /^HSK 2,/ }))
    // The name follows the level until the user types their own.
    expect(screen.getByLabelText('Name')).toHaveValue('HSK 2')
    await user.click(screen.getByRole('radio', { name: /^HSK 7–9,/ }))
    expect(screen.getByLabelText('Name')).toHaveValue('HSK 7–9')
    await user.click(screen.getByRole('button', { name: 'Create deck' }))

    await waitFor(() => expect(history.at(-1)).toMatch(/^\/decks\/[\w-]+\?adding=7$/))
    const created = calls.find((c) => c.method === 'POST' && c.path === '/decks')!.body as { id: string; name: string }
    expect(created.name).toBe('HSK 7–9')
    const hsk = calls.find((c) => c.path === `/decks/${created.id}/hsk`)!.body as { import_id: string; level: number }
    expect(hsk.level).toBe(7)
    expect(hsk.import_id).toMatch(/^[0-9a-f-]{36}$/)
  })

  it('keeps a name the user typed', async () => {
    fakeApi({ 'GET /decks': () => ({ decks: [] }), 'GET /study/summary': () => summary })
    const user = userEvent.setup()
    renderAt('/decks', <DecksScreen />)
    await user.click(await screen.findByRole('button', { name: /New deck/ }))
    await user.type(screen.getByLabelText('Name'), 'Class words')
    await user.click(screen.getByRole('radio', { name: /^HSK 1,/ }))
    expect(screen.getByLabelText('Name')).toHaveValue('Class words')
  })

  it('offers an empty deck and each level as one group, empty by default', async () => {
    fakeApi({ 'GET /decks': () => ({ decks: [] }), 'GET /study/summary': () => summary })
    const user = userEvent.setup()
    renderAt('/decks', <DecksScreen />)
    await user.click(await screen.findByRole('button', { name: /New deck/ }))
    const group = screen.getByRole('group', { name: 'Start with' })
    expect(group).toBeInTheDocument()
    expect(screen.getAllByRole('radio')).toHaveLength(8)
    expect(screen.getByRole('radio', { name: 'No words yet' })).toBeChecked()
    expect(screen.getByRole('radio', { name: 'HSK 7–9, 5,560 words' })).not.toBeChecked()
    // Choosing an empty deck again clears the level's name.
    await user.click(screen.getByRole('radio', { name: /^HSK 3,/ }))
    expect(screen.getByLabelText('Name')).toHaveValue('HSK 3')
    await user.click(screen.getByRole('radio', { name: 'No words yet' }))
    expect(screen.getByLabelText('Name')).toHaveValue('')
  })
})

describe('Deck page while HSK words are added', () => {
  it('says so, then how many were added and how many were known', async () => {
    let done = false
    const deck = { id: 'd1', name: 'HSK 1', settings, note_count: 0, created_at: '' }
    fakeApi({
      'GET /decks/d1': () => ({ ...deck, note_count: done ? 498 : 0 }),
      'GET /decks/d1/notes': () => ({ notes: [] }),
      'GET /study/summary': () => summary,
      'GET /jobs/7': () => {
        done = true
        return { id: 7, kind: 'deck.hsk', status: 'succeeded', attempts: 1, result: { imported: 498, skipped: 0, known: 2, failed: 0, errors: [] } }
      },
    })
    const { history } = renderAt('/decks/d1?adding=7', <DeckScreen id="d1" />)
    expect(await screen.findByText(/Adding the words/)).toBeInTheDocument()
    expect(await screen.findByText('498 words added. 2 words you already know were left out.')).toBeInTheDocument()
    // The job number leaves the address, so a reload doesn't follow it again.
    await waitFor(() => expect(history.at(-1)).toBe('/decks/d1'))
  })
})
