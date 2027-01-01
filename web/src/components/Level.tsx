import { Link } from 'wouter'
import type { BandEstimate } from '../api/types'
import { hskLabel } from '../lib/format'
import { CHECK_HREF } from '../lib/level'
import './level.css'

/**
 * Before a level exists (no check, nothing set by hand): one serif line and a
 * secondary button to the check. Home and Progress show the same one.
 */
export function LevelInvite() {
  return (
    <div className="level-invite">
      <p className="serif">Take a one-minute check and Fuxi will suggest words at your level.</p>
      <Link href={CHECK_HREF} className="btn">
        Find my level
      </Link>
    </div>
  )
}

/**
 * One bar per band, as on the check's result (system.md): the edge band,
 * where the level sits, in ink; bands above it step back.
 */
export function BandBars({ bands, level }: { bands: BandEstimate[]; level: number }) {
  const edge = Math.min(7, Math.max(1, Math.ceil(level)))
  return (
    <ol className="band-bars">
      {bands.map((b, i) => {
        const pct = Math.round(Math.min(1, Math.max(0, b.estimate)) * 100)
        const where = b.band === edge ? 'is-edge' : b.band > edge ? 'is-above' : undefined
        return (
          <li key={b.band} className={where}>
            <span className="band-name">{hskLabel(b.band)}</span>
            <span className="band-bar" aria-hidden="true">
              <span style={{ transform: `scaleX(${pct / 100})`, animationDelay: `${i * 50}ms` }} />
            </span>
            <span className="band-pct num">{pct}%</span>
          </li>
        )
      })}
    </ol>
  )
}
