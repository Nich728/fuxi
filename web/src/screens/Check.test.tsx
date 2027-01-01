import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { PlacementResult, PlacementStep, PlacementView } from '../api/types'
import { fakeApi, renderAt } from '../test/fakeApi'
import { CheckScreen } from './Check'

const ID = '0193a000-0000-7000-8000-0000000000c1'

function view(step: PlacementStep, words_shown = 0, id = ID): PlacementView {
  return {
    session: { id, status: step.kind === 'result' ? 'completed' : 'in_progress', word_cap: 30, screens_total: 6, words_shown },
    step,
  }
}

const screenStep = (n: number, band = 1, words = ['你好', '谢谢', '关天', '再见', '朋友']): PlacementStep => ({
  kind: 'screen',
  screen: { n, band, words: words.map((text, slot) => ({ slot, text })) },
})

const questionStep: PlacementStep = {
  kind: 'question',
  question: { seq: 1, text: '朋友', options: ['friend', 'teacher', 'water', 'to eat'] },
}

function result(over: Partial<PlacementResult> = {}): PlacementStep {
  return {
    kind: 'result',
    result: {
      level: 2.6,
      rough: false,
      vocab_estimate: 647,
      bands: [1, 2, 3, 4, 5, 6, 7].map((band) => ({
        band,
        known: band <= 2 ? 0.95 : band === 3 ? 0.6 : band === 4 ? 0.1 : 0,
        tested: band <= 4,
      })),
      known_words: 12,
      decoys: { shown: ['关天', '冷意'], tapped: [] },
      can_sharpen: true,
      applied: null,
      ...over,
    },
  }
}

afterEach(() => {
  vi.unstubAllGlobals()
  sessionStorage.clear()
})

describe('CheckScreen', () => {
  it('runs from the start through a screen and a question to the result, then applies', async () => {
    // The server echoes the id the client made.
    let sid = ''
    const { calls } = fakeApi({
      'POST /placement/sessions': (c) => {
        sid = (c.body as { id: string }).id
        return view(screenStep(1), 0, sid)
      },
      'POST /placement/sessions/:id/screens/1': () => view(questionStep, 5, sid),
      'POST /placement/sessions/:id/questions/1': () =>
        view(screenStep(2, 2, ['学习', '工作', '冷意', '电脑', '已经']), 5, sid),
      'POST /placement/sessions/:id/finish': () =>
        view(result({ decoys: { shown: ['关天', '冷意'], tapped: ['关天'] } }), 10, sid),
      'POST /placement/sessions/:id/apply': () => view(result({ applied: 'mark_known', can_sharpen: false }), 10, sid),
    })
    const posts = () => calls.filter((c) => c.method === 'POST')
    const user = userEvent.setup()
    const { history } = renderAt('/check', <CheckScreen />)

    expect(await screen.findByText('How long have you been studying Mandarin?')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Set my level by hand instead' })).toHaveAttribute('href', '/progress?set=level')
    const startBtn = screen.getByRole('button', { name: 'Start the check' })
    expect(startBtn).toBeDisabled()
    await user.click(screen.getByLabelText('Never, or under 6 months'))
    await user.click(startBtn)

    // The first screen.
    expect(await screen.findByText('Tap the words you recognise')).toBeInTheDocument()
    expect(screen.getByText('HSK 1')).toBeInTheDocument()
    expect(screen.getByText("Even if you're not 100% sure")).toBeInTheDocument()
    expect(screen.getByLabelText('Screen 1 of 6')).toBeInTheDocument()
    const start = posts()[0]
    expect(start.path).toBe('/placement/sessions')
    expect(start.body).toMatchObject({ self_report: 'never' })
    const id = (start.body as { id: string }).id
    expect(id).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-7/)
    expect(sessionStorage.getItem('fuxi.check')).toBe(id)

    await user.click(screen.getByRole('button', { name: '朋友' }))
    await user.click(screen.getByRole('button', { name: '你好' }))
    await user.click(screen.getByRole('button', { name: /Next/ }))
    expect(posts()[1]).toMatchObject({ path: `/placement/sessions/${id}/screens/1`, body: { tapped: [0, 4] } })

    // The meaning question: a tap submits and moves on, with nothing said about right or wrong.
    expect(await screen.findByText('Which meaning?')).toBeInTheDocument()
    expect(screen.getByText('朋友')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'friend' }))
    expect(posts()[2]).toMatchObject({ path: `/placement/sessions/${id}/questions/1`, body: { choice: 0 } })
    expect(await screen.findByText('HSK 2')).toBeInTheDocument()
    expect(screen.getByLabelText('Screen 2 of 6')).toBeInTheDocument()
    expect(screen.queryByText(/right|wrong|correct/i)).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Finish now' }))

    // The result.
    expect(await screen.findByText('Your level')).toBeInTheDocument()
    expect(screen.getByText('2.6')).toBeInTheDocument()
    expect(
      screen.getByText('You know almost all of HSK 1 and 2 and about 60% of HSK 3. Around 650 words.'),
    ).toBeInTheDocument()
    expect(screen.getAllByRole('listitem')).toHaveLength(7)
    expect(screen.getByText('HSK 3').closest('li')).toHaveClass('is-edge')
    expect(screen.getByText('HSK 7–9').closest('li')).toHaveClass('is-above')
    expect(
      screen.getByText(
        (_, el) =>
          el?.tagName === 'P' &&
          el.textContent === "1 of the words you tapped isn't a real word: 关天. Your level takes that into account.",
      ),
    ).toBeInTheDocument()
    expect(screen.getByText('The 12 words you knew will be marked as known')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Sharpen my estimate' })).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Done' }))
    await waitFor(() => expect(history.at(-1)).toBe('/'))
    expect(posts().at(-1)).toMatchObject({ path: `/placement/sessions/${id}/apply`, body: { mode: 'mark_known' } })
    expect(sessionStorage.getItem('fuxi.check')).toBeNull()
  })

  it('toggles a tile on and off', async () => {
    sessionStorage.setItem('fuxi.check', ID)
    const { calls } = fakeApi({
      'GET /placement/sessions/:id': () => view(screenStep(1)),
      'POST /placement/sessions/:id/screens/1': () => view(screenStep(2), 5),
    })
    const user = userEvent.setup()
    renderAt('/check', <CheckScreen />)
    const tile = await screen.findByRole('button', { name: '谢谢' })
    expect(tile).toHaveAttribute('aria-pressed', 'false')
    await user.click(tile)
    expect(tile).toHaveAttribute('aria-pressed', 'true')
    expect(tile).toHaveClass('is-tapped')
    await user.click(tile)
    expect(tile).toHaveAttribute('aria-pressed', 'false')
    await user.click(screen.getByRole('button', { name: /Next/ }))
    await waitFor(() => expect(calls.some((c) => c.method === 'POST')).toBe(true))
    expect(calls.find((c) => c.method === 'POST')!.body).toEqual({ tapped: [] })
  })

  it('sends null for Not sure', async () => {
    sessionStorage.setItem('fuxi.check', ID)
    const { calls } = fakeApi({
      'GET /placement/sessions/:id': () => view(questionStep, 5),
      'POST /placement/sessions/:id/questions/1': () => view(screenStep(2), 5),
    })
    const user = userEvent.setup()
    renderAt('/check', <CheckScreen />)
    await user.click(await screen.findByRole('button', { name: 'Not sure' }))
    expect(await screen.findByLabelText('Screen 2 of 6')).toBeInTheDocument()
    expect(calls.find((c) => c.method === 'POST')).toMatchObject({
      path: `/placement/sessions/${ID}/questions/1`,
      body: { choice: null },
    })
  })

  it("sends the open screen's taps before Finish now", async () => {
    sessionStorage.setItem('fuxi.check', ID)
    const { calls } = fakeApi({
      'GET /placement/sessions/:id': () => view(screenStep(2), 5),
      'POST /placement/sessions/:id/screens/2': () => view(questionStep, 10),
      'POST /placement/sessions/:id/finish': () => view(result(), 10),
    })
    const posts = () => calls.filter((c) => c.method === 'POST')
    const user = userEvent.setup()
    renderAt('/check', <CheckScreen />)
    await user.click(await screen.findByRole('button', { name: '谢谢' }))
    await user.click(screen.getByRole('button', { name: 'Finish now' }))
    expect(await screen.findByText('Your level')).toBeInTheDocument()
    expect(posts().map((c) => c.path)).toEqual([
      `/placement/sessions/${ID}/screens/2`,
      `/placement/sessions/${ID}/finish`,
    ])
    expect(posts()[0].body).toEqual({ tapped: [1] })
  })

  it.each([
    {
      name: 'names the made-up words that were tapped',
      decoys: { shown: ['关天', '冷意', '学电'], tapped: ['关天', '冷意'] },
      text: "2 of the words you tapped aren't real words: 关天, 冷意. Your level takes that into account.",
    },
    {
      name: 'says when every made-up word was skipped',
      decoys: { shown: ['关天', '冷意', '学电'], tapped: [] },
      text: 'You skipped all 3 made-up words.',
    },
    { name: 'says nothing when none were shown', decoys: { shown: [], tapped: [] }, text: null },
  ])('$name', async ({ decoys, text }) => {
    sessionStorage.setItem('fuxi.check', ID)
    fakeApi({ 'GET /placement/sessions/:id': () => view(result({ decoys }), 30) })
    renderAt('/check', <CheckScreen />)
    expect(await screen.findByText('Your level')).toBeInTheDocument()
    if (text) {
      const note = screen.getByText((_, el) => el?.tagName === 'P' && el.textContent === text)
      expect(note).toBeInTheDocument()
    } else {
      expect(screen.queryByText(/made-up|real word/)).not.toBeInTheDocument()
    }
  })

  it('resumes the check kept in sessionStorage', async () => {
    sessionStorage.setItem('fuxi.check', ID)
    const { calls } = fakeApi({ 'GET /placement/sessions/:id': () => view(screenStep(3, 2), 10) })
    renderAt('/check', <CheckScreen />)
    expect(await screen.findByLabelText('Screen 3 of 6')).toBeInTheDocument()
    expect(screen.getByText('HSK 2')).toBeInTheDocument()
    expect(calls[0]).toMatchObject({ method: 'GET', path: `/placement/sessions/${ID}` })
  })

  it('starts fresh when the kept check is gone', async () => {
    sessionStorage.setItem('fuxi.check', ID)
    fakeApi({}) // every route is a 404
    renderAt('/check', <CheckScreen />)
    expect(await screen.findByText('How long have you been studying Mandarin?')).toBeInTheDocument()
    expect(sessionStorage.getItem('fuxi.check')).toBeNull()
  })

  it('shows an error with a retry when resuming fails', async () => {
    sessionStorage.setItem('fuxi.check', ID)
    let fail = true
    fakeApi({
      'GET /placement/sessions/:id': () => (fail ? new Response('{}', { status: 503 }) : view(screenStep(1))),
    })
    const user = userEvent.setup()
    renderAt('/check', <CheckScreen />)
    expect(await screen.findByRole('alert')).toBeInTheDocument()
    fail = false
    await user.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByText('Tap the words you recognise')).toBeInTheDocument()
  })
})
