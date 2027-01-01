import { useEffect, useRef, useState, type CSSProperties } from 'react'
import { Link } from 'wouter'
import { api } from '../api/client'
import type { Deck, SuggestedWord } from '../api/types'
import { rememberDeck, useApp } from '../app/state'
import { hskLabel } from '../lib/format'
import { reducedMotion } from '../lib/motion'
import { refill, type Slot } from '../lib/suggestions'
import { useResource } from '../lib/useResource'
import { AddToDeck } from './AddToDeck'
import { CheckIcon, PlusIcon } from './Icons'
import { LevelInvite } from './Level'
import { Pinyin } from './ui'
import './wordsForYou.css'

/** A handled row: its strike or tick plays, then it leaves. */
interface Phase {
  done: 'known' | 'added'
  leaving?: boolean
}

const MARK_MS = 320 // the strike-through, or the tick on +
const LEAVE_MS = 200 // matches .wfy-row.is-leaving

const pause = (ms: number) => new Promise((r) => setTimeout(r, reducedMotion() ? 0 : ms))

/**
 * Words for you (SYSTEM_DESIGN §9.10, PRD V11): up to five words worth
 * learning next. + adds one to a deck; Know is "I already know this". Either
 * way the word leaves and the next one takes its place. Before a level
 * exists, an invitation to the check. If the list can't load, the section
 * stays out of the way.
 */
export function WordsForYou({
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
  const [changed, setChanged] = useState<Slot[]>() // the list once a word has left it
  const [phases, setPhases] = useState<ReadonlyMap<number, Phase>>(() => new Map())
  const gone = useRef(new Set<number>()) // words handled here
  const rows = useRef<HTMLUListElement>(null)
  const refocus = useRef(-1)

  // The focused button left with its word: carry focus to the one that took its place.
  useEffect(() => {
    const i = refocus.current
    refocus.current = -1
    if (i >= 0) rows.current?.children[i]?.querySelector('button')?.focus({ preventScroll: true })
  }, [changed])

  if (!res.data) return null
  const { band, words } = res.data
  const initial = words.map((word): Slot => ({ word, fresh: false }))
  const slots = changed ?? initial
  if (band !== null && slots.length === 0) return null

  const setPhase = (id: number, phase?: Phase) =>
    setPhases((m) => {
      const next = new Map(m)
      if (phase) next.set(id, phase)
      else next.delete(id)
      return next
    })

  /** The word leaves while the next one is fetched; if that fails its place closes up. */
  async function replace(id: number, done: Phase['done']) {
    setPhase(id, { done, leaving: true })
    const [list] = await Promise.all([
      api.suggestions().then(
        (s) => s.words,
        () => [],
      ),
      pause(LEAVE_MS),
    ])
    refocus.current = [...(rows.current?.children ?? [])].findIndex(
      (li) => li.getAttribute('data-entry') === String(id) && li.contains(document.activeElement),
    )
    setChanged((s) => refill(s ?? initial, list, new Set([id]), gone.current))
    setPhase(id)
  }

  async function know(w: SuggestedWord) {
    if (phases.has(w.entry_id)) return
    setPhase(w.entry_id, { done: 'known' })
    try {
      await Promise.all([api.markKnown(w.entry_id), pause(MARK_MS)])
    } catch (e) {
      setPhase(w.entry_id)
      toast((e as Error).message)
      return
    }
    gone.current.add(w.entry_id)
    toast(`Marked ${w.simplified} as known.`, { label: 'Undo', run: () => undo(w) })
    await replace(w.entry_id, 'known')
  }

  /** The word is back on the server's list, and the one that replaced it is off it. */
  async function undo(w: SuggestedWord) {
    try {
      await api.unmarkKnown(w.entry_id)
      gone.current.delete(w.entry_id)
      const list = (await api.suggestions()).words
      const listed = new Set(list.map((x) => x.entry_id))
      setChanged((s) => {
        const now = s ?? initial
        const off = now.map((x) => x.word.entry_id).filter((id) => !listed.has(id) && !gone.current.has(id))
        return refill(now, list, new Set(off), gone.current)
      })
    } catch (e) {
      toast((e as Error).message)
    }
  }

  async function added(w: SuggestedWord, deck: Deck) {
    rememberDeck(deck.id)
    setAdding(undefined)
    gone.current.add(w.entry_id)
    setPhase(w.entry_id, { done: 'added' })
    toast(`Added ${w.simplified} to ${deck.name}.`)
    decksChanged()
    await pause(MARK_MS)
    await replace(w.entry_id, 'added')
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
        <ul className="wfy-rows" ref={rows}>
          {slots.map(({ word: w, fresh }, i) => {
            const phase = phases.get(w.entry_id)
            // Keyed by place, so the rule under each row stays put while words come and go.
            return (
              <li key={i} className="wfy-slot" data-entry={w.entry_id}>
                <div
                  key={w.entry_id}
                  className={`wfy-row ${phase?.leaving ? 'is-leaving' : fresh ? 'is-arriving' : ''}`}
                >
                  <Link href={`/word/${w.entry_id}`} className="wfy-word">
                    <span className="hanzi wfy-hanzi" lang="zh-Hans">
                      {w.simplified}
                    </span>
                    <span className="wfy-text">
                      <Pinyin text={w.pinyin} className="wfy-pinyin" />
                      <span className="serif wfy-meaning">{w.meaning}</span>
                    </span>
                  </Link>
                  <button
                    className={`link-btn know-link wfy-know ${phase?.done === 'known' ? 'is-striking' : ''}`}
                    onClick={() => know(w)}
                    aria-disabled={phase !== undefined}
                    aria-label={`I already know ${w.simplified}`}
                  >
                    Know
                  </button>
                  <button
                    className="btn wfy-add"
                    onClick={() => phase === undefined && setAdding(w)}
                    aria-disabled={phase !== undefined}
                    aria-label={`Add ${w.simplified} to a deck`}
                  >
                    {phase?.done === 'added' ? <CheckIcon size={16} /> : <PlusIcon size={18} />}
                  </button>
                </div>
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
          onAdded={(_, deck) => added(adding, deck)}
        />
      )}
    </section>
  )
}
