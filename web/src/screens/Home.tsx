import { useEffect, useState, type CSSProperties } from 'react'
import { Link } from 'wouter'
import { api } from '../api/client'
import type { Deck, Queue, SuggestedWord, Summary } from '../api/types'
import { rememberDeck, useApp } from '../app/state'
import { AddToDeck } from '../components/AddToDeck'
import { ArrowIcon, CheckIcon, PlusIcon, SearchIcon, SettingsIcon } from '../components/Icons'
import { LevelInvite } from '../components/Level'
import { Empty, ErrorState, Loading, Pinyin, Screen, SlideLink, WeekDots } from '../components/ui'
import { useCountUp } from '../lib/useCountUp'
import { chineseDate, hskLabel, plural, sessionMinutes } from '../lib/format'
import { celebrated, celebrationPending, homeIntroPending, homeIntroPlayed } from '../lib/motion'
import { laterToday } from '../lib/queue'
import { useResource } from '../lib/useResource'
import './home.css'

export function HomeScreen() {
  const res = useResource(() =>
    Promise.all([api.summary(), api.decks(), api.queue()]).then(([summary, decks, queue]) => ({ summary, decks, queue })),
  )

  return (
    <Screen>
      {res.error && !res.data ? (
        <>
          <HomeHead />
          <ErrorState error={res.error} retry={res.reload} />
        </>
      ) : !res.data ? (
        <>
          <HomeHead />
          <Loading />
        </>
      ) : (
        <HomeBody {...res.data} decksChanged={res.reload} />
      )}
    </Screen>
  )
}

function HomeHead({ date, intro }: { date?: string; intro?: boolean }) {
  return (
    <header className="home-head">
      <p className={`label ${intro ? 'fade-up' : ''}`}>{date}</p>
      <SlideLink href="/settings" className="icon-btn" aria-label="Settings">
        <SettingsIcon />
      </SlideLink>
    </header>
  )
}

/** The summary line under the count, e.g. "18 reviews and 6 new words, about 5 minutes." */
function todayLine(due: number, fresh: number): string {
  const parts = [due > 0 && plural(due, 'review'), fresh > 0 && plural(fresh, 'new word')].filter(Boolean)
  return `${parts.join(' and ')}, about ${plural(sessionMinutes(due, fresh), 'minute')}.`
}

function HomeBody({
  summary,
  decks,
  queue,
  decksChanged,
}: {
  summary: Summary
  decks: Deck[]
  queue: Queue
  decksChanged: () => void
}) {
  // One-shot moments (system.md motion): read while rendering, marked done after.
  const [intro] = useState(homeIntroPending)
  const [celebrate] = useState(celebrationPending)
  useEffect(() => {
    homeIntroPlayed()
    celebrated()
  }, [])

  // Cards still on a learning step later today aren't due *now*: count them
  // apart, so the number matches what Start review shows (SYSTEM_DESIGN §6.3).
  const [now] = useState(() => Date.now())
  const later = laterToday(queue.due, now)
  const laterTotal = [...later.values()].reduce((a, b) => a + b, 0)
  const dueNow = Math.max(0, summary.due_count - laterTotal)
  const total = dueNow + summary.new_count
  const count = useCountUp(total, intro)
  const counts = new Map(summary.decks.map((d) => [d.deck_id, d]))
  const laterLine = laterTotal > 0 && `${plural(laterTotal, 'card')} you're learning ${laterTotal === 1 ? 'comes' : 'come'} back later today.`
  // Entrance: a line rises from its mask after `ms`.
  const rise = (ms: number) => (intro ? { className: 'rise', style: { '--d': `${ms}ms` } as CSSProperties } : {})
  const fade = (ms: number) => (intro ? { style: { '--d': `${ms}ms` } as CSSProperties } : {})

  if (decks.length === 0) {
    return (
      <>
        <HomeHead date={chineseDate(summary.today)} />
        <Empty glyph="学" title="No decks yet">
          <p className="serif">Look up a word and add it to a deck, or make a deck and import your class list.</p>
          <div className="empty-actions">
            <Link href="/search" className="btn btn-primary">
              Look up a word <ArrowIcon />
            </Link>
            <Link href="/decks" className="btn">
              Make a deck
            </Link>
          </div>
        </Empty>
      </>
    )
  }

  return (
    <>
      <HomeHead date={chineseDate(summary.today)} intro={intro} />

      <section className="today" aria-labelledby="today-title">
        <p id="today-title" className={`label ${intro ? 'fade-up' : ''}`} {...fade(60)}>
          Due today
        </p>
        <p className={`today-count display num ${total === 0 ? 'is-zero' : ''}`}>
          <span className="mask">
            <span {...rise(100)}>{count}</span>
          </span>
        </p>
        <p className="serif today-line">
          <span className="mask">
            <span {...rise(180)}>
              {total > 0 ? todayLine(dueNow, summary.new_count) : laterLine || 'Nothing else is due today.'}
            </span>
          </span>
        </p>
        {total > 0 && laterLine && (
          <p className={`meta today-later ${intro ? 'fade-up' : ''}`} {...fade(220)}>
            {laterLine}
          </p>
        )}
        {total > 0 && (
          <Link href="/review" className={`btn btn-primary btn-block today-start ${intro ? 'fade-up' : ''}`} {...fade(260)}>
            Start review <ArrowIcon />
          </Link>
        )}
      </section>

      {/* The tutor's prompt bar takes this place in M4; until then it looks words up. */}
      <Link href="/search" className={`lookup ${intro ? 'fade-up' : ''}`} {...fade(320)}>
        <SearchIcon size={18} />
        <span>Look up a word</span>
      </Link>

      <WordsForYou decks={decks} decksChanged={decksChanged} className={intro ? 'fade-up' : ''} style={intro ? ({ '--d': '340ms' } as CSSProperties) : undefined} />

      <h2 className={`label section-label ${intro ? 'fade-up' : ''}`} {...fade(360)}>
        This week
      </h2>
      <WeekDots days={summary.days} today={summary.today} intro={intro} celebrate={celebrate} />

      <h2 className={`label section-label ${intro ? 'fade-up' : ''}`} {...fade(420)}>
        Decks
      </h2>
      <ul className="deck-rows">
        {decks.map((d, i) => {
          const c = counts.get(d.id)
          const due = Math.max(0, (c?.due ?? 0) - (later.get(d.id) ?? 0))
          const fresh = c?.new ?? 0
          return (
            <li key={d.id} className="mask">
              <span {...rise(460 + i * 50)}>
                <Link href={`/decks/${d.id}`} className={`deck-row ${due + fresh === 0 ? 'is-idle' : ''}`}>
                  <span className="deck-row-name">{d.name}</span>
                  <span className="deck-row-count num">
                    {due > 0 && <span className="due">{due} due</span>}
                    {due > 0 && fresh > 0 && ' · '}
                    {fresh > 0 && `${fresh} new`}
                  </span>
                </Link>
              </span>
            </li>
          )
        })}
      </ul>
    </>
  )
}

const pause = (ms: number) => new Promise((r) => setTimeout(r, ms))

/**
 * Words for you (SYSTEM_DESIGN §9.10, PRD V11): up to five words worth
 * learning next, the same all study day. + adds one to a deck; Know is
 * "I already know this". Before a level exists, an invitation to the check.
 * If the list can't load, the section stays out of the way.
 */
function WordsForYou({
  decks,
  decksChanged,
  className,
  style,
}: {
  decks: Deck[]
  decksChanged: () => void
  className: string
  style?: CSSProperties
}) {
  const res = useResource(() => api.suggestions())
  const { toast } = useApp()
  const [adding, setAdding] = useState<SuggestedWord>()
  const [known, setKnown] = useState<Set<number>>(() => new Set())
  const [striking, setStriking] = useState<number>()
  const [added, setAdded] = useState<Set<number>>(() => new Set())
  if (!res.data) return null
  const { band, words } = res.data
  if (band !== null && words.length === 0) return null
  const toggled = (set: Set<number>, id: number, on: boolean) => {
    const next = new Set(set)
    if (on) next.add(id)
    else next.delete(id)
    return next
  }

  async function know(w: SuggestedWord) {
    setStriking(w.entry_id)
    try {
      await Promise.all([api.markKnown(w.entry_id), pause(320)])
      setKnown((k) => toggled(k, w.entry_id, true))
      toast('Marked as known.', { label: 'Undo', run: () => undo(w) })
    } catch (e) {
      toast((e as Error).message)
    } finally {
      setStriking(undefined)
    }
  }

  async function undo(w: SuggestedWord) {
    try {
      await api.unmarkKnown(w.entry_id)
      setKnown((k) => toggled(k, w.entry_id, false))
    } catch (e) {
      toast((e as Error).message)
    }
  }

  return (
    <section className={`wfy ${className}`} style={style} aria-labelledby="wfy-title">
      <div className="wfy-head section-label">
        <h2 id="wfy-title" className="label">
          Words for you
        </h2>
        {band !== null && <span className="label gold">{hskLabel(band)}</span>}
      </div>
      {band === null ? (
        <LevelInvite />
      ) : (
        <ul className="wfy-rows">
          {words.map((w) => {
            const isKnown = known.has(w.entry_id)
            const isAdded = added.has(w.entry_id)
            return (
              <li key={w.entry_id} className="wfy-row">
                <Link href={`/word/${w.entry_id}`} className="wfy-word">
                  <span className="hanzi wfy-hanzi" lang="zh-Hans">
                    {w.simplified}
                  </span>
                  <span className="wfy-text">
                    <Pinyin text={w.pinyin} className="wfy-pinyin" />
                    <span className="serif wfy-meaning">{w.meaning}</span>
                  </span>
                </Link>
                {isKnown ? (
                  <span className="known-state wfy-known">
                    <CheckIcon size={14} /> Known
                  </span>
                ) : (
                  <button
                    className={`link-btn know-link wfy-know ${striking === w.entry_id ? 'is-striking' : ''}`}
                    onClick={() => know(w)}
                    disabled={striking !== undefined || isAdded}
                    aria-label={`I already know ${w.simplified}`}
                  >
                    Know
                  </button>
                )}
                <button
                  className="btn wfy-add"
                  onClick={() => setAdding(w)}
                  disabled={isKnown || isAdded}
                  aria-label={isAdded ? `${w.simplified} added` : `Add ${w.simplified} to a deck`}
                >
                  {isAdded ? <CheckIcon size={16} /> : <PlusIcon size={18} />}
                </button>
              </li>
            )
          })}
        </ul>
      )}
      {adding && (
        <AddToDeck
          open
          onOpenChange={(o) => !o && setAdding(undefined)}
          entry={{ id: adding.entry_id, simplified: adding.simplified }}
          decks={decks}
          inDecks={new Set()}
          onAdded={(_, deck) => {
            rememberDeck(deck.id)
            setAdded((a) => toggled(a, adding.entry_id, true))
            setAdding(undefined)
            toast(`Added ${adding.simplified} to ${deck.name}.`)
            decksChanged()
          }}
        />
      )}
    </section>
  )
}
