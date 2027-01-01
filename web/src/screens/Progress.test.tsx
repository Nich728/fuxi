import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Profile } from '../api/types'
import { fakeApi, renderAt } from '../test/fakeApi'
import { edgeBand, movedLine } from '../lib/level'
import { ProgressScreen } from './Progress'

const summary = { day_start: '', day_end: '', today: '2026-12-05', due_count: 0, new_count: 0, decks: [], days: [] }
const profile: Profile = {
  level: 2.6,
  vocab_estimate: 650,
  bands: [1, 2, 3, 4, 5, 6, 7].map((b) => ({ band: b, estimate: b <= 2 ? 0.95 : b === 3 ? 0.6 : 0, assumed_known: b <= 2 })),
  source: 'recomputed',
  prior_level: 2.4,
  prior_source: 'placement',
  prior_at: '2026-11-20T00:00:00Z',
  updated_at: '2026-12-05T00:00:00Z',
}

afterEach(() => vi.unstubAllGlobals())

const levelSection = async () => within((await screen.findByRole('heading', { name: 'Level' })).closest('section')!)

describe('edgeBand', () => {
  it.each([
    [0.3, 1],
    [2.6, 3],
    [3, 4], // HSK 3 is done: HSK 4 is next
    [7, 7],
  ])('%s is working on band %s', (level, band) => expect(edgeBand(level)).toBe(band))
})

describe('Level on Progress (SYSTEM_DESIGN §9.7)', () => {
  it('shows the level, its words, how reviews moved it and the bands', async () => {
    fakeApi({ 'GET /study/summary': () => summary, 'GET /learner/profile': () => ({ profile }) })
    renderAt('/progress', <ProgressScreen />)
    const s = await levelSection()
    expect(await s.findByText('2.6')).toBeInTheDocument()
    expect(s.getByText('· about 650 words')).toBeInTheDocument()
    expect(s.getByText('Your reviews have moved it up from 2.4 since your check.')).toBeInTheDocument()
    expect(s.getAllByRole('listitem')).toHaveLength(7)
    expect(s.getByText('60%')).toBeInTheDocument()
    expect(s.getByText('HSK 3').closest('li')).toHaveClass('is-edge')
    expect(s.getByRole('link', { name: 'Retake the check' })).toHaveAttribute('href', '/check')
  })

  it('invites a learner with no level to the check', async () => {
    fakeApi({ 'GET /study/summary': () => summary, 'GET /learner/profile': () => ({ profile: null }) })
    renderAt('/progress', <ProgressScreen />)
    const s = await levelSection()
    expect(await s.findByRole('link', { name: 'Find my level' })).toHaveAttribute('href', '/check')
    expect(s.queryByRole('button', { name: 'Set by hand' })).not.toBeInTheDocument()
  })

  it('Set by hand saves the band and refreshes the level', async () => {
    let current = profile
    const { calls } = fakeApi({
      'GET /study/summary': () => summary,
      'GET /learner/profile': () => ({ profile: current }),
      'PUT /learner/profile/level': () => {
        current = { ...profile, level: 5, source: 'manual', prior_level: 5, prior_source: 'manual' }
        return { profile: current }
      },
    })
    const user = userEvent.setup()
    renderAt('/progress', <ProgressScreen />)
    const s = await levelSection()
    await user.click(await s.findByRole('button', { name: 'Set by hand' }))
    const sheet = await screen.findByRole('dialog', { name: 'Set your level' })
    const radios = within(sheet).getAllByRole('radio')
    expect(radios.map((r) => r.closest('label')!.textContent)).toEqual(['HSK 1', 'HSK 2', 'HSK 3', 'HSK 4', 'HSK 5', 'HSK 6', 'HSK 7–9'])
    expect(within(sheet).getByRole('radio', { name: 'HSK 2' })).toBeChecked()
    await user.click(within(sheet).getByRole('radio', { name: 'HSK 5' }))
    await user.click(within(sheet).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(calls.find((c) => c.method === 'PUT')!.body).toEqual({ band: 5 })
    expect(await s.findByText('5.0')).toBeInTheDocument()
    expect(s.getByText('Set by hand. Your reviews will adjust it from here.')).toBeInTheDocument()
  })

  it('opens the sheet straight away at ?set=level, even before a level', async () => {
    fakeApi({ 'GET /study/summary': () => summary, 'GET /learner/profile': () => ({ profile: null }) })
    const user = userEvent.setup()
    const { history } = renderAt('/progress?set=level', <ProgressScreen />)
    const sheet = await screen.findByRole('dialog', { name: 'Set your level' })
    expect(within(sheet).getByRole('radio', { name: 'HSK 1' })).toBeChecked()
    await user.click(within(sheet).getByRole('button', { name: 'Close' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(history.at(-1)).toBe('/progress')
  })
})

describe('movedLine', () => {
  it('says how reviews moved the level, or that they will', () => {
    expect(movedLine({ ...profile, level: 2.2 })).toBe('Your reviews have moved it down from 2.4 since your check.')
    expect(movedLine({ ...profile, level: 2.4 })).toBe('Your reviews have kept it at 2.4 since your check.')
    expect(movedLine({ ...profile, source: 'placement', level: 2.4 })).toBe('From your check. Your reviews will adjust it from here.')
    expect(movedLine({ ...profile, prior_source: 'manual', level: 3.1, prior_level: 3 })).toBe(
      'Your reviews have moved it up from 3.0 since you set it by hand.',
    )
  })
})
