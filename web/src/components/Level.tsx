import { Link } from 'wouter'
import { hskLabel } from '../lib/format'
import { CHECK_HREF, edgeBand } from '../lib/level'
import { clamp01 } from '../lib/placement'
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
 * One bar per band, on the check's result and on Progress (system.md): the
 * edge band, where the learner is working now, in ink; bands above it step back.
 */
export function BandBars({ bands, level }: { bands: { band: number; known: number }[]; level: number }) {
  const edge = edgeBand(level)
  return (
    <ol className="band-bars" aria-label="Words known per band">
      {[...bands]
        .sort((a, b) => a.band - b.band)
        .map((b, i) => {
          const known = clamp01(b.known)
          const where = b.band === edge ? 'is-edge' : b.band > edge ? 'is-above' : undefined
          return (
            <li key={b.band} className={where}>
              <span className="band-name">{hskLabel(b.band)}</span>
              <span className="band-bar" aria-hidden="true">
                <span style={{ transform: `scaleX(${known})`, animationDelay: `${i * 50}ms` }} />
              </span>
              <span className="band-pct num">{Math.round(known * 100)}%</span>
            </li>
          )
        })}
    </ol>
  )
}
