import { useState } from 'react'
import { api } from '../api/client'
import { uuidv7 } from '../api/ids'
import type { Deck, Note } from '../api/types'
import { lastDeck } from '../app/state'
import { plural } from '../lib/format'
import { Sheet } from './ui'
import './addToDeck.css'

/** The deck sheet (PRD flow 7.3): defaults to the deck used last. */
export function AddToDeck({
  open,
  onOpenChange,
  entry,
  decks,
  inDecks,
  onAdded,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  /** The dictionary word to add: its note fields come from the dictionary (ADR-0009). */
  entry: { id: number; simplified: string }
  decks: Deck[]
  inDecks: Set<string>
  onAdded: (note: Note, deck: Deck, newDeck: boolean) => void
}) {
  const available = decks.filter((d) => !inDecks.has(d.id))
  const preferred = available.find((d) => d.id === lastDeck())?.id ?? available[0]?.id ?? 'new'
  const [choice, setChoice] = useState<string>(preferred)
  const [name, setName] = useState('')
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const selected = available.some((d) => d.id === choice) ? choice : preferred

  async function add() {
    setBusy(true)
    setError(undefined)
    try {
      let deck = decks.find((d) => d.id === selected)
      const isNew = !deck
      if (!deck) {
        if (!name.trim()) {
          setError('Give the new deck a name.')
          return
        }
        deck = await api.createDeck(uuidv7(), name.trim())
      }
      const note = await api.createNote(deck.id, { id: uuidv7(), entry_id: entry.id })
      onAdded(note, deck, isNew)
      setName('')
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Sheet open={open} onOpenChange={onOpenChange} title={`Add ${entry.simplified} to a deck`}>
      <fieldset className="deck-choices">
        <legend className="visually-hidden">Deck</legend>
        {decks.map((d) => {
          const here = inDecks.has(d.id)
          return (
            <label key={d.id} className={`deck-choice ${here ? 'is-disabled' : ''}`}>
              <input
                type="radio"
                name="deck"
                value={d.id}
                checked={selected === d.id}
                disabled={here}
                onChange={() => setChoice(d.id)}
              />
              <span className="row-main">
                <span className="row-title">{d.name}</span>
                <span className="row-sub num">{here ? 'Already in this deck' : plural(d.note_count, 'word')}</span>
              </span>
            </label>
          )
        })}
        <label className="deck-choice">
          <input type="radio" name="deck" value="new" checked={selected === 'new'} onChange={() => setChoice('new')} />
          <span className="row-main">
            <span className="row-title">New deck</span>
          </span>
        </label>
        {selected === 'new' && (
          <input
            className="input new-deck-name"
            placeholder="Deck name, e.g. Class week 6"
            value={name}
            maxLength={100}
            onChange={(e) => setName(e.target.value)}
            aria-label="New deck name"
            autoFocus
          />
        )}
      </fieldset>
      {error && (
        <p className="form-error" role="alert">
          {error}
        </p>
      )}
      <button className="btn btn-primary btn-block" onClick={add} disabled={busy}>
        {busy ? 'Adding…' : 'Add'}
      </button>
      <p className="meta sheet-foot">Pinyin and meaning come from the dictionary</p>
    </Sheet>
  )
}
