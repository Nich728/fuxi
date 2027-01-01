import type { SuggestedWord } from '../api/types'

/** The most words Words for you shows (SYSTEM_DESIGN §9.10). */
export const MAX_WORDS = 5

/** One place in the list; `fresh` if its word arrived after the list was first shown. */
export interface Slot {
  word: SuggestedWord
  fresh: boolean
}

/**
 * Takes the words in `out` off the list and puts the next ones from `list`
 * (the server's current list) in their places, so the other rows don't move.
 * Words in `gone` were just handled: a list fetched before that may still
 * have them. A place with nothing to fill it closes up.
 */
export function refill(slots: Slot[], list: SuggestedWord[], out: Set<number>, gone: Set<number>): Slot[] {
  const shown = new Set(slots.map((s) => s.word.entry_id))
  const next = list
    .filter((w) => !shown.has(w.entry_id) && !gone.has(w.entry_id))
    .map((word): Slot => ({ word, fresh: true }))
  const filled = slots.flatMap((s) => (out.has(s.word.entry_id) ? next.splice(0, 1) : [s]))
  return [...filled, ...next.slice(0, Math.max(0, MAX_WORDS - filled.length))]
}
