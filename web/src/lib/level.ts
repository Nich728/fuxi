import type { Profile } from '../api/types'

/** The vocabulary check's route (built with the check, SYSTEM_DESIGN §9.3). */
export const CHECK_HREF = '/check'

/** A level as it reads, one decimal: 2.6. */
export function levelText(level: number): string {
  return level.toFixed(1)
}

/**
 * The edge: the band just past the highest one known well, where the learner
 * is working now (SYSTEM_DESIGN §9.4). At 3.0 that's HSK 4, as at 3.6.
 */
export function edgeBand(level: number): number {
  return Math.min(7, Math.floor(level) + 1)
}

/** How reviews have moved the level since the check or the hand-set level. */
export function movedLine(p: Profile): string {
  const from = p.prior_source === 'placement' ? 'your check' : 'you set it by hand'
  const delta = Math.round((p.level - p.prior_level) * 10) / 10
  if (p.source !== 'recomputed' || delta === 0) {
    return p.source === 'recomputed'
      ? `Your reviews have kept it at ${levelText(p.prior_level)} since ${from}.`
      : `${p.prior_source === 'placement' ? 'From your check' : 'Set by hand'}. Your reviews will adjust it from here.`
  }
  return `Your reviews have moved it ${delta > 0 ? 'up' : 'down'} from ${levelText(p.prior_level)} since ${from}.`
}
