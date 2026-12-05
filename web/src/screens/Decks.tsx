import { useState } from 'react'
import { Link, useLocation } from 'wouter'
import { api } from '../api/client'
import { uuidv7 } from '../api/ids'
import { PlusIcon } from '../components/Icons'
import { Empty, ErrorState, Loading, Screen, Sheet } from '../components/ui'
import { hskLabel, plural } from '../lib/format'
import { useResource } from '../lib/useResource'
import './decks.css'

/** Decks (PRD L3): divided rows with today's counts. */
export function DecksScreen() {
  const res = useResource(() =>
    Promise.all([api.decks(), api.summary()]).then(([decks, summary]) => ({ decks, summary })),
  )
  const [creating, setCreating] = useState(false)

  return (
    <Screen>
      <header className="page-head">
        <h1>Decks</h1>
        <span className="label">词库</span>
      </header>
      {res.error && !res.data ? (
        <ErrorState error={res.error} retry={res.reload} />
      ) : !res.data ? (
        <Loading />
      ) : res.data.decks.length === 0 ? (
        <Empty glyph="册" title="No decks yet">
          <p>A deck holds the words you're learning, for a class, a book or an HSK level.</p>
        </Empty>
      ) : (
        <ul className="deck-rows">
          {res.data.decks.map((d) => {
            const c = res.data!.summary.decks.find((x) => x.deck_id === d.id)
            const due = c?.due ?? 0
            const fresh = c?.new ?? 0
            return (
              <li key={d.id}>
                <Link href={`/decks/${d.id}`} className={`deck-row deck-row-tall ${due + fresh === 0 ? 'is-idle' : ''}`}>
                  <span className="row-main">
                    <span className="deck-row-name">{d.name}</span>
                    <span className="meta num">{plural(d.note_count, 'word')}</span>
                  </span>
                  <span className="deck-row-count num">
                    {due > 0 && <span className="due">{due} due</span>}
                    {due > 0 && fresh > 0 && ' · '}
                    {fresh > 0 && `${fresh} new`}
                  </span>
                </Link>
              </li>
            )
          })}
        </ul>
      )}
      <div className="page-foot">
        <button className="btn btn-primary btn-block" onClick={() => setCreating(true)}>
          New deck <PlusIcon size={20} />
        </button>
      </div>
      <NewDeckSheet open={creating} onOpenChange={setCreating} />
    </Screen>
  )
}

// The HSK 3.0 levels and how many words each adds (one note per word; the
// 7–9 band is one level). The list is pinned (SYSTEM_DESIGN §5), so the
// counts only change with it; known words are left out when adding.
const LEVELS: { level: number; short: string; words: number }[] = [
  { level: 1, short: '1', words: 300 },
  { level: 2, short: '2', words: 197 },
  { level: 3, short: '3', words: 491 },
  { level: 4, short: '4', words: 990 },
  { level: 5, short: '5', words: 1579 },
  { level: 6, short: '6', words: 1777 },
  { level: 7, short: '7–9', words: 5560 },
]

const levelName = (level: number) => hskLabel(level) ?? ''

function NewDeckSheet({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const [, navigate] = useLocation()
  const [name, setName] = useState('')
  const [perDay, setPerDay] = useState(20)
  // 0: an empty deck; 1–6: that HSK level; 7: the 7–9 band (SYSTEM_DESIGN §6.8).
  const [level, setLevel] = useState(0)
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)

  function chooseLevel(next: number) {
    // Name the deck after the level, unless the user typed a name of their own.
    if (!name.trim() || name === levelName(level)) setName(next ? levelName(next) : '')
    setLevel(next)
  }

  async function create(e: React.FormEvent) {
    e.preventDefault()
    if (!name.trim()) {
      setError('Give the deck a name.')
      return
    }
    setBusy(true)
    setError(undefined)
    try {
      const deck = await api.createDeck(uuidv7(), name.trim(), { new_per_day: perDay })
      // The level's words are added in the background; the deck page follows the job.
      const adding = level ? (await api.addHSK(deck.id, uuidv7(), level)).job_id : undefined
      onOpenChange(false)
      setName('')
      setLevel(0)
      navigate(adding ? `/decks/${deck.id}?adding=${adding}` : `/decks/${deck.id}`)
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Sheet open={open} onOpenChange={onOpenChange} title="New deck">
      <form className="form" onSubmit={create}>
        <fieldset className="field level-field">
          <legend className="label">Start with</legend>
          <div className="level-grid">
            <label className="level-tile level-tile-empty">
              <input
                type="radio"
                name="start"
                className="visually-hidden"
                checked={level === 0}
                onChange={() => chooseLevel(0)}
                aria-label="No words yet"
              />
              <span className="level-big">Empty</span>
              <span className="level-sub">No words</span>
            </label>
            {LEVELS.map((l) => (
              <label key={l.level} className="level-tile">
                <input
                  type="radio"
                  name="start"
                  className="visually-hidden"
                  checked={level === l.level}
                  onChange={() => chooseLevel(l.level)}
                  aria-label={`${levelName(l.level)}, ${l.words.toLocaleString('en')} words`}
                />
                <span className="level-big num">
                  <span className="level-hsk">HSK</span>
                  {l.short}
                </span>
                <span className="level-sub num">{l.words.toLocaleString('en')} words</span>
              </label>
            ))}
          </div>
          <p className="meta level-hint">
            {level > 0
              ? 'Most common words first. Words you already know are left out.'
              : 'Add words yourself, or start from an HSK level.'}
          </p>
        </fieldset>
        <label className="field">
          <span className="label">Name</span>
          <input
            className="input"
            value={name}
            maxLength={100}
            placeholder="Class week 6"
            onChange={(e) => setName(e.target.value)}
            autoFocus
          />
        </label>
        <label className="field">
          <span className="label">New cards a day</span>
          <input
            className="input num"
            type="number"
            inputMode="numeric"
            min={0}
            max={500}
            value={perDay}
            onChange={(e) => setPerDay(Math.max(0, Math.min(500, Number(e.target.value) || 0)))}
          />
        </label>
        {error && (
          <p className="form-error" role="alert">
            {error}
          </p>
        )}
        <button className="btn btn-primary btn-block" disabled={busy}>
          {busy ? 'Creating…' : 'Create deck'}
        </button>
      </form>
    </Sheet>
  )
}
