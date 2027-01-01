import { useState, type ReactNode } from 'react'
import { Link, useSearchParams } from 'wouter'
import { api } from '../api/client'
import type { Summary } from '../api/types'
import { useApp } from '../app/state'
import { BandBars, LevelInvite } from '../components/Level'
import { CHECK_HREF, levelText, movedLine } from '../lib/level'
import { ErrorState, Loading, Screen, Sheet, WeekDots } from '../components/ui'
import { useCountUp } from '../lib/useCountUp'
import { hskLabel, plural, weekdayGlyph } from '../lib/format'
import { useResource } from '../lib/useResource'
import './progress.css'

/**
 * Progress: the week, then the learner level (SYSTEM_DESIGN §9.7). Retention,
 * the review forecast and personalised FSRS arrive with stats in M6 (PRD
 * T1–T3). /progress?set=level opens the Set by hand sheet at once.
 */
export function ProgressScreen() {
  const res = useResource(() => api.summary())

  return (
    <Screen>
      <header className="page-head">
        <h1>Progress</h1>
      </header>
      {res.error && !res.data ? (
        <ErrorState error={res.error} retry={res.reload} />
      ) : !res.data ? (
        <Loading />
      ) : (
        <Week summary={res.data} level={<Level />} />
      )}
    </Screen>
  )
}

function Week({ summary, level }: { summary: Summary; level: ReactNode }) {
  const total = summary.days.reduce((n, d) => n + d.reviews, 0)
  const shown = useCountUp(total, true)
  // Days in a row with reviews, ending today (or yesterday, if today isn't done yet).
  let streak = 0
  for (let i = summary.days.length - 1; i >= 0; i--) {
    if (summary.days[i].reviews > 0) streak++
    else if (i === summary.days.length - 1) continue
    else break
  }
  const max = Math.max(1, ...summary.days.map((d) => d.reviews))

  return (
    <>
      <section className="progress-hero">
        <p className="label">Reviews · last 7 days</p>
        <p className="progress-figure display num">{shown}</p>
        <p className="serif num">{streak > 0 ? `${plural(streak, 'day')} in a row` : 'Review today to start a streak'}</p>
      </section>

      {level}

      <h2 className="label section-label">This week</h2>
      <WeekDots days={summary.days} today={summary.today} />

      <h2 className="label section-label">Reviews per day</h2>
      {/* Each day's bar grows from the left in turn (system.md motion). */}
      <ol className="day-bars">
        {summary.days.map((d, i) => (
          <li key={d.date} className={d.date === summary.today ? 'is-today' : undefined}>
            <span className="day-label hanzi" aria-hidden="true">
              {weekdayGlyph(d.date)}
            </span>
            <span className="visually-hidden">
              {new Date(d.date + 'T12:00:00').toLocaleDateString(undefined, { weekday: 'long', day: 'numeric', month: 'long' })}
            </span>
            <span className="day-bar" aria-hidden="true">
              <span style={{ transform: `scaleX(${d.reviews / max})`, animationDelay: `${i * 50}ms` }} />
            </span>
            <span className="day-n num">{d.reviews}</span>
          </li>
        ))}
      </ol>
    </>
  )
}

/** The level section: the level, its bands, Retake the check and Set by hand. */
function Level() {
  const res = useResource(() => api.profile())
  const { toast } = useApp()
  const [params, setParams] = useSearchParams()
  const [setting, setSetting] = useState(() => params.get('set') === 'level')

  function openChange(open: boolean) {
    setSetting(open)
    if (!open && params.has('set')) setParams({}, { replace: true })
  }

  if (res.error && res.data === undefined) return null
  const p = res.data
  return (
    <section aria-labelledby="level-title">
      <h2 id="level-title" className="label section-label">
        Level
      </h2>
      {p === undefined ? null : p === null ? (
        <LevelInvite />
      ) : (
        <>
          <p className="level-line">
            <span className="level-figure num">{levelText(p.level)}</span>{' '}
            <span className="serif num">· about {plural(p.vocab_estimate, 'word')}</span>
          </p>
          <p className="serif level-moved">{movedLine(p)}</p>
          <BandBars bands={p.bands.map((b) => ({ band: b.band, known: b.estimate }))} level={p.level} />
          <p className="level-actions">
            <Link href={CHECK_HREF} className="link-btn">
              Retake the check
            </Link>
            <button className="link-btn" onClick={() => openChange(true)}>
              Set by hand
            </button>
          </p>
        </>
      )}
      <SetLevel
        open={setting}
        onOpenChange={openChange}
        current={p ? Math.min(7, Math.max(1, Math.floor(p.level))) : undefined}
        onSaved={(band) => {
          openChange(false)
          res.reload()
          toast(`Level set to ${hskLabel(band)}.`)
        }}
      />
    </section>
  )
}

const BANDS = [1, 2, 3, 4, 5, 6, 7]

/** Set by hand (PRD V6): one radio row per band, then Save. */
function SetLevel({
  open,
  onOpenChange,
  current,
  onSaved,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  current?: number
  onSaved: (band: number) => void
}) {
  const [choice, setChoice] = useState<number>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const selected = choice ?? current ?? 1

  async function save() {
    setBusy(true)
    setError(undefined)
    try {
      await api.setLevel(selected)
      setChoice(undefined)
      onSaved(selected)
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Sheet
      open={open}
      onOpenChange={onOpenChange}
      title="Set your level"
      description="The highest band you know most of. Your reviews keep adjusting it"
    >
      <fieldset className="deck-choices">
        <legend className="visually-hidden">Level</legend>
        {BANDS.map((b) => (
          <label key={b} className="deck-choice">
            <input type="radio" name="level" value={b} checked={selected === b} onChange={() => setChoice(b)} />
            <span className="row-main">
              <span className="row-title">{hskLabel(b)}</span>
            </span>
          </label>
        ))}
      </fieldset>
      {error && (
        <p className="form-error" role="alert">
          {error}
        </p>
      )}
      <button className="btn btn-primary btn-block" onClick={save} disabled={busy}>
        {busy ? 'Saving…' : 'Save'}
      </button>
    </Sheet>
  )
}
