import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { Link, useLocation } from 'wouter'
import { api, ApiError } from '../api/client'
import { uuidv7 } from '../api/ids'
import type { PlacementQuestion, PlacementResult, PlacementScreen, PlacementView, SelfReport } from '../api/types'
import { useApp } from '../app/state'
import { ArrowIcon, CloseIcon } from '../components/Icons'
import { ErrorState, Loading, Roll } from '../components/ui'
import { hskLabel, plural } from '../lib/format'
import { clamp01, summary } from '../lib/placement'
import './check.css'

const SELF_REPORTS: { value: SelfReport; label: string }[] = [
  { value: 'never', label: 'Never, or under 6 months' },
  { value: '6_12m', label: '6 to 12 months' },
  { value: '1_2y', label: '1 to 2 years' },
  { value: 'gt_2y', label: 'Over 2 years' },
]

/** The check in progress, kept per tab so a reload resumes it (GET /placement/sessions/{id}). */
const SESSION_KEY = 'fuxi.check'

function savedSession(): string | null {
  try {
    return sessionStorage.getItem(SESSION_KEY)
  } catch {
    return null
  }
}

function saveSession(id: string | null) {
  try {
    if (id) sessionStorage.setItem(SESSION_KEY, id)
    else sessionStorage.removeItem(SESSION_KEY)
  } catch {
    // Storage blocked: the check still works, it just can't resume.
  }
}

/** A view worth resuming: a check still going, or a result not yet applied. */
function resumable(v: PlacementView): boolean {
  if (v.session.status === 'abandoned') return false
  return !(v.step.kind === 'result' && v.step.result.applied !== null)
}

/**
 * The vocabulary check (SYSTEM_DESIGN §9.3): screens of five words, a
 * meaning question now and then, then the level. The server keeps the key
 * (§9.8), so the client only renders the step it's given and never says
 * whether an answer was right.
 */
export function CheckScreen() {
  const [, navigate] = useLocation()
  const { toast } = useApp()
  // undefined: still looking for a check to resume; null: none, show the start.
  const [view, setView] = useState<PlacementView | null>()
  const [error, setError] = useState<Error>()
  const [busy, setBusy] = useState(false)
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const id = savedSession()
    let live = true
    const resume = id ? api.placement(id) : Promise.resolve(null)
    resume.then(
      (v) => {
        if (!live) return
        if (v && resumable(v)) {
          setView(v)
        } else {
          saveSession(null)
          setView(null)
        }
      },
      (e: Error) => {
        if (!live) return
        // Gone (or someone else's): start a new check.
        if (e instanceof ApiError && e.status === 404) {
          saveSession(null)
          setView(null)
        } else {
          setError(e)
        }
      },
    )
    return () => {
      live = false
    }
  }, [attempt])

  // Every action returns the whole view; a failed one leaves the step as it was.
  const act = useCallback(
    async (run: () => Promise<PlacementView>) => {
      if (busy) return
      setBusy(true)
      try {
        setView(await run())
      } catch (e) {
        toast((e as Error).message)
      } finally {
        setBusy(false)
      }
    },
    [busy, toast],
  )

  const start = (selfReport: SelfReport) => {
    const id = uuidv7()
    // Saved first: a reload while the start is in flight resumes this session.
    saveSession(id)
    act(() => api.startPlacement(id, selfReport))
  }

  if (error) {
    return (
      <main className="check">
        <CheckBar />
        <ErrorState
          error={error}
          retry={() => {
            setError(undefined)
            setAttempt((a) => a + 1)
          }}
        />
      </main>
    )
  }
  if (view === undefined) {
    return (
      <main className="check">
        <CheckBar />
        <Loading label="Loading the check" />
      </main>
    )
  }
  if (view === null) {
    return (
      <main className="check">
        <CheckBar />
        <Start busy={busy} onStart={start} />
      </main>
    )
  }

  const { session, step } = view
  const id = session.id
  const total = session.screens_total

  if (step.kind === 'result') {
    const done = async () => {
      if (busy) return
      setBusy(true)
      try {
        // Verify later waits on a design decision; for now every check marks its words known.
        if (step.result.applied === null) await api.applyPlacement(id, 'mark_known')
        saveSession(null)
        navigate('/')
      } catch (e) {
        toast((e as Error).message)
        setBusy(false)
      }
    }
    return (
      <main className="check">
        <CheckBar
          onClose={() => saveSession(null)}
          trailing={
            step.result.can_sharpen && (
              <button className="btn btn-quiet" disabled={busy} onClick={() => act(() => api.sharpenPlacement(id))}>
                Sharpen my estimate
              </button>
            )
          }
        />
        <Result result={step.result} busy={busy} onDone={done} />
      </main>
    )
  }

  if (step.kind === 'screen') {
    const n = step.screen.n
    return (
      <main className="check">
        <CheckBar n={n} total={total} done={n - 1} />
        <Grid
          key={n}
          screen={step.screen}
          busy={busy}
          onNext={(tapped) => act(() => api.submitScreen(id, n, tapped))}
          onFinish={(tapped) =>
            act(async () => {
              // Taps on the open screen still count: send them before finishing.
              if (tapped.length > 0) await api.submitScreen(id, n, tapped)
              return api.finishPlacement(id)
            })
          }
        />
      </main>
    )
  }

  // A question belongs to the screen just submitted.
  const n = Math.max(1, Math.ceil(session.words_shown / 5))
  const seq = step.question.seq
  return (
    <main className="check">
      <CheckBar n={n} total={total} done={n} />
      <Question
        key={seq}
        question={step.question}
        busy={busy}
        onAnswer={(choice) => act(() => api.answerQuestion(id, seq, choice))}
      />
    </main>
  )
}

/** Close, the "2 of 6" counter and the 2px progress line, as in review. */
function CheckBar({
  n,
  total,
  done,
  trailing,
  onClose,
}: {
  n?: number
  total?: number
  done?: number
  trailing?: ReactNode
  onClose?: () => void
}) {
  const counted = n !== undefined && total !== undefined
  return (
    <header className="check-bar">
      <div className="check-bar-row">
        <Link href="/" className="icon-btn" aria-label="Close the check" onClick={onClose}>
          <CloseIcon />
        </Link>
        {counted ? (
          <span className="label check-count" aria-label={`Screen ${n} of ${total}`}>
            <Roll value={n} /> of {total}
          </span>
        ) : (
          trailing
        )}
      </div>
      {counted && (
        <div
          className="check-progress"
          role="progressbar"
          aria-valuemin={0}
          aria-valuemax={total}
          aria-valuenow={done}
          aria-label="Screens done"
        >
          <div className="check-progress-fill" style={{ transform: `scaleX(${Math.min(1, done! / total)})` }} />
        </div>
      )}
    </header>
  )
}

function Start({ busy, onStart }: { busy: boolean; onStart: (r: SelfReport) => void }) {
  const [choice, setChoice] = useState<SelfReport>()
  return (
    <section className="check-body">
      <fieldset className="check-choices">
        <legend className="check-title">How long have you been studying Mandarin?</legend>
        {SELF_REPORTS.map((r) => (
          <label key={r.value} className="check-choice">
            <input
              type="radio"
              name="self-report"
              value={r.value}
              checked={choice === r.value}
              onChange={() => setChoice(r.value)}
            />
            <span className="row-title">{r.label}</span>
          </label>
        ))}
      </fieldset>
      <div className="check-actions">
        <button className="btn btn-primary btn-block" disabled={!choice || busy} onClick={() => choice && onStart(choice)}>
          Start the check
          <ArrowIcon />
        </button>
        <Link href="/progress?set=level" className="btn btn-quiet btn-block">
          Set my level by hand instead
        </Link>
      </div>
    </section>
  )
}

function Grid({
  screen,
  busy,
  onNext,
  onFinish,
}: {
  screen: PlacementScreen
  busy: boolean
  onNext: (tapped: number[]) => void
  onFinish: (tapped: number[]) => void
}) {
  const [tapped, setTapped] = useState<ReadonlySet<number>>(new Set())
  const toggle = (slot: number) =>
    setTapped((t) => {
      const next = new Set(t)
      if (next.has(slot)) next.delete(slot)
      else next.add(slot)
      return next
    })
  return (
    <section className="check-body">
      <div className="check-prompt">
        <span className="label">{hskLabel(screen.band)}</span>
        <h1 className="check-title">Tap the words you recognise</h1>
        <p className="serif check-hint">Even if you're not 100% sure</p>
      </div>
      <div className="check-tiles" role="group" aria-label="Words">
        {screen.words.map((w) => (
          <button
            key={w.slot}
            lang="zh-CN"
            className={`check-tile hanzi${tapped.has(w.slot) ? ' is-tapped' : ''}`}
            aria-pressed={tapped.has(w.slot)}
            onClick={() => toggle(w.slot)}
          >
            {w.text}
          </button>
        ))}
      </div>
      <div className="check-actions">
        <button
          className="btn btn-primary btn-block"
          disabled={busy}
          onClick={() => onNext([...tapped].sort((a, b) => a - b))}
        >
          Next
          <ArrowIcon />
        </button>
        <button className="btn btn-quiet btn-block" disabled={busy}
          onClick={() => onFinish([...tapped].sort((a, b) => a - b))}
        >
          Finish now
        </button>
      </div>
    </section>
  )
}

/** A tap moves on with no right or wrong shown: it would give the made-up words away (system.md). */
function Question({
  question,
  busy,
  onAnswer,
}: {
  question: PlacementQuestion
  busy: boolean
  onAnswer: (choice: number | null) => void
}) {
  return (
    <section className="check-body">
      <div className="check-prompt">
        <span className="label">Which meaning?</span>
        <span className="hanzi check-question-hanzi" lang="zh-CN">
          {question.text}
        </span>
      </div>
      <div className="check-options" role="group" aria-label="Meanings">
        {question.options.map((o, i) => (
          <button key={i} className="check-option serif" disabled={busy} onClick={() => onAnswer(i)}>
            {o}
          </button>
        ))}
      </div>
      <div className="check-actions">
        <button className="btn btn-quiet btn-block" disabled={busy} onClick={() => onAnswer(null)}>
          Not sure
        </button>
      </div>
    </section>
  )
}

function Result({ result, busy, onDone }: { result: PlacementResult; busy: boolean; onDone: () => void }) {
  const bands = [...result.bands].sort((a, b) => a.band - b.band)
  // The edge: the band just past the highest one known well (SYSTEM_DESIGN §9.4).
  const edge = Math.min(7, Math.floor(result.level) + 1)
  const decoys = decoyNote(result.decoys)
  return (
    <section className="check-body">
      <div className="check-level">
        <span className="label">Your level</span>
        <span className="display check-level-number num">{result.level.toFixed(1)}</span>
        <p className="serif check-summary">{summary(result)}</p>
      </div>
      <ul className="check-bands" aria-label="Words known per band">
        {bands.map((b) => (
          <li
            key={b.band}
            className={`check-band-row${b.band === edge ? ' is-edge' : ''}${b.band > edge ? ' is-above' : ''}`}
          >
            <span className="check-band-label">{hskLabel(b.band)}</span>
            <span className="check-band-track" aria-hidden="true">
              <span className="check-band-fill" style={{ transform: `scaleX(${clamp01(b.known)})` }} />
            </span>
            <span className="visually-hidden">{Math.round(clamp01(b.known) * 100)}% known</span>
          </li>
        ))}
      </ul>
      {decoys && <p className="serif check-note">{decoys}</p>}
      {result.known_words > 0 && (
        <p className="serif check-note">The {plural(result.known_words, 'word')} you knew will be marked as known</p>
      )}
      <div className="check-actions">
        <button className="btn btn-primary btn-block" disabled={busy} onClick={onDone}>
          Done
        </button>
      </div>
    </section>
  )
}

/**
 * Once the check is over, say which made-up words were tapped, so the
 * learner knows they fell for one (SYSTEM_DESIGN §9.8). Nothing when none
 * were shown.
 */
function decoyNote(d: PlacementResult['decoys']): ReactNode {
  const n = d.tapped.length
  if (n > 0) {
    return (
      <>
        {n === 1 ? "1 of the words you tapped isn't a real word: " : `${n} of the words you tapped aren't real words: `}
        <span lang="zh-CN">{d.tapped.join(', ')}</span>. Your level takes that into account.
      </>
    )
  }
  if (d.shown.length === 1) return 'You skipped the 1 made-up word.'
  if (d.shown.length > 1) return `You skipped all ${d.shown.length} made-up words.`
  return null
}
