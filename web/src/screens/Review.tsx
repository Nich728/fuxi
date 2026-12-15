import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties, type FormEvent, type MouseEvent } from 'react'
import { Link, useLocation, useSearchParams } from 'wouter'
import { api, ApiError } from '../api/client'
import { deviceId, uuidv7 } from '../api/ids'
import type { DictEntryDetail, Exercise, QueueCard, Rating } from '../api/types'
import { useApp } from '../app/state'
import { ArrowIcon, CloseIcon } from '../components/Icons'
import { DotSeal } from '../components/DotSeal'
import { Empty, ErrorState, Loading, Pinyin, Roll } from '../components/ui'
import { formatInterval, hskLabel, meaningSenses, plural, reviewExample, splitOnWord, spreadSiblings } from '../lib/format'
import { checkRecall, recordTime, suggestRating, usualTime } from '../lib/check'
import { celebrateToday } from '../lib/motion'
import { isReady } from '../lib/queue'
import './review.css'

const RATINGS: { rating: Rating; key: keyof QueueCard['preview']; label: string }[] = [
  { rating: 1, key: 'again', label: 'Again' },
  { rating: 2, key: 'hard', label: 'Hard' },
  { rating: 3, key: 'good', label: 'Good' },
  { rating: 4, key: 'easy', label: 'Easy' },
]

/** A learning card due again within this long comes back in the same session. */
const SAME_SESSION = 30 * 60_000

interface Pending {
  card: QueueCard
  dueAt: number
}

/** A typed answer, checked when the card turned over. */
interface Checked {
  answer: string
  correct: boolean
  suggested: Rating
}

interface Stats {
  reviewed: number
  again: number
  startedAt: number
}

/**
 * The review session (PRD flow 7.5): show a card, reveal, rate, next.
 * Reviews are sent in the background; the next card never waits for the
 * network. A failed send is retried with the same id, so it counts once.
 */
export function ReviewScreen() {
  const [params] = useSearchParams()
  const deck = params.get('deck') ?? undefined
  const [, navigate] = useLocation()
  const { toast } = useApp()

  const [cards, setCards] = useState<QueueCard[]>()
  const [error, setError] = useState<Error>()
  const [index, setIndex] = useState(0)
  const [revealed, setRevealed] = useState(false)
  const [later, setLater] = useState<Pending[]>([])
  const [stats, setStats] = useState<Stats>(() => ({ reviewed: 0, again: 0, startedAt: Date.now() }))
  const [now, setNow] = useState(() => Date.now())
  const [deckNames, setDeckNames] = useState(new Map<string, string>())
  const [typeAnswers, setTypeAnswers] = useState(new Map<string, boolean>())
  const [checked, setChecked] = useState<Checked>()
  const shownAt = useRef(0)
  const outbox = useRef<Promise<unknown>>(Promise.resolve())

  // all: include learning cards that aren't due yet ("review them now anyway").
  const load = useCallback(async (all = false) => {
    try {
      const [q, decks] = await Promise.all([api.queue(deck), api.decks()])
      setError(undefined)
      setDeckNames(new Map(decks.map((d) => [d.id, d.name])))
      setTypeAnswers(new Map(decks.map((d) => [d.id, d.settings.type_answers !== false])))
      const t = Date.now()
      // Learning cards rated a moment ago are "due today" but not due yet (lib/queue).
      const ready = [...q.due, ...q.new].filter((c) => all || isReady(c, t))
      setLater(
        q.due
          .filter((c) => !ready.includes(c) && Date.parse(c.due_at) - t < SAME_SESSION)
          .map((c) => ({ card: c, dueAt: Date.parse(c.due_at) })),
      )
      setCards(spreadSiblings(ready))
      setIndex(0)
      setRevealed(false)
      setChecked(undefined)
      shownAt.current = Date.now()
    } catch (e) {
      setError(e as Error)
    }
  }, [deck])

  useEffect(() => {
    // load sets state only after awaiting the network, never synchronously.
    // oxlint-disable-next-line react/set-state-in-effect
    load()
  }, [load])

  const card = cards?.[index]
  const finished = cards !== undefined && !card
  // Recall cards are typed and checked unless the deck turned that off (PRD R8).
  const typed = card?.type === 'recall' && typeAnswers.get(card.deck_id) !== false

  // Waiting on learning cards: tick so the countdown and "ready" state update.
  useEffect(() => {
    if (!finished || later.length === 0) return
    const t = setInterval(() => setNow(Date.now()), 15_000)
    return () => clearInterval(t)
  }, [finished, later.length])

  const reveal = useCallback(() => setRevealed(true), [])

  // Check a typed answer and turn the card. An empty answer just turns it,
  // and the card is rated by hand as before.
  const check = useCallback(
    (answer: string) => {
      if (!card || revealed) return
      if (answer.trim()) {
        const ms = Date.now() - shownAt.current
        const { correct } = checkRecall(answer, card.fields)
        const suggested = suggestRating(correct, ms, usualTime(card.type))
        if (correct) recordTime(card.type, ms)
        setChecked({ answer: answer.trim(), correct, suggested })
      }
      setRevealed(true)
    },
    [card, revealed],
  )

  const rate = useCallback(
    (rating: Rating) => {
      if (!card || !revealed) return
      const reviewedAt = new Date()
      const exercise: Exercise | undefined = checked && {
        kind: 'recall',
        answer: checked.answer,
        correct: checked.correct,
        suggested_rating: checked.suggested,
        checker: 'app',
      }
      const review = {
        id: uuidv7(reviewedAt.getTime()),
        card_id: card.card_id,
        rating,
        reviewed_at: reviewedAt.toISOString(),
        duration_ms: Math.min(Date.now() - shownAt.current, 3_600_000),
        device_id: deviceId(),
        exercise,
      }
      // Send in order, in the background; retry a failed send a few times
      // with the same id (the server records it once, PRD FR-R-3).
      outbox.current = outbox.current.then(() => send(review, 4)).catch((e: Error) => {
        toast(`A review couldn't be saved: ${e.message}`)
      })

      const nextDue = Date.parse(card.preview[RATINGS[rating - 1].key])
      if (nextDue - reviewedAt.getTime() < SAME_SESSION) {
        setLater((l) => [...l, { card: { ...card, state: card.state === 'new' ? 'learning' : card.state }, dueAt: nextDue }])
      }
      setStats((s) => ({ ...s, reviewed: s.reviewed + 1, again: s.again + (rating === 1 ? 1 : 0) }))
      setIndex((i) => i + 1)
      setRevealed(false)
      setChecked(undefined)
      shownAt.current = Date.now()
    },
    [card, revealed, checked, toast],
  )

  // Keyboard: space or enter reveals; 1–4 rate (laptop sessions); after a
  // check, enter takes the suggested rating.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.target instanceof HTMLInputElement || e.metaKey || e.ctrlKey || e.altKey) return
      if (!revealed && (e.key === ' ' || e.key === 'Enter')) {
        e.preventDefault()
        reveal()
      } else if (revealed && checked && e.key === 'Enter') {
        e.preventDefault()
        rate(checked.suggested)
      } else if (revealed && ['1', '2', '3', '4'].includes(e.key)) {
        rate(Number(e.key) as Rating)
      } else if (e.key === 'Escape') {
        navigate('/')
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [revealed, checked, reveal, rate, navigate])

  const continueLater = useCallback(async () => {
    await outbox.current // the server must have every review before the queue is read again
    await load(true)
  }, [load])

  if (error) {
    return (
      <main className="review">
        <ReviewBar onClose="/" />
        <ErrorState
          error={error}
          retry={() => {
            setError(undefined)
            setCards(undefined)
            load()
          }}
        />
      </main>
    )
  }
  if (!cards) {
    return (
      <main className="review">
        <ReviewBar onClose="/" />
        <Loading label="Loading your cards" />
      </main>
    )
  }
  if (finished) {
    return (
      <main className="review">
        <ReviewBar onClose="/" />
        <SessionEnd stats={stats} later={later} now={now} onContinue={continueLater} />
      </main>
    )
  }

  const total = cards.length
  return (
    <main className="review">
      <ReviewBar onClose="/" done={index} total={total} label={deckNames.get(card!.deck_id)} />
      <CardView
        key={card!.card_id + index}
        card={card!}
        deckName={deckNames.get(card!.deck_id)}
        revealed={revealed}
        typed={typed}
        onReveal={reveal}
      />
      <div className="review-actions">
        {!revealed ? (
          typed ? (
            <AnswerForm key={card!.card_id + index} onCheck={check} onShow={reveal} />
          ) : (
            <button className="btn btn-primary btn-block" onClick={reveal}>
              Show answer
            </button>
          )
        ) : (
          <>
            {checked && <Verdict checked={checked} />}
            <div className="ratings" role="group" aria-label="How well did you remember it?">
              {RATINGS.map((r) => {
                const primary = r.rating === (checked?.suggested ?? 3)
                return (
                  <button
                    key={r.rating}
                    className={`rating rating-${r.key}${primary ? ' is-primary' : ''}`}
                    onClick={() => rate(r.rating)}
                  >
                    <span className="rating-label">{r.label}</span>
                    <span className="rating-interval num">
                      {formatInterval(new Date(card!.preview[r.key]), new Date())}
                    </span>
                    {checked && primary && <span className="visually-hidden">, suggested</span>}
                  </button>
                )
              })}
            </div>
          </>
        )}
      </div>
    </main>
  )
}

/**
 * The typed answer for a recall card: hanzi, or pinyin with tone marks or
 * numbers (PRD FR-X-3). Check turns the card; Show answer skips typing.
 */
function AnswerForm({ onCheck, onShow }: { onCheck: (answer: string) => void; onShow: () => void }) {
  const [answer, setAnswer] = useState('')
  const input = useRef<HTMLInputElement>(null)

  // On a laptop the field is ready to type in; on a phone the keyboard
  // would cover the card, so it waits for a tap.
  useEffect(() => {
    if (typeof matchMedia === 'function' && matchMedia('(pointer: fine)').matches) input.current?.focus()
  }, [])

  function submit(e: FormEvent) {
    e.preventDefault()
    onCheck(answer)
  }

  return (
    <form className="answer-form" onSubmit={submit}>
      <input
        ref={input}
        className="input answer-input"
        lang="zh"
        aria-label="Your answer"
        placeholder="Hanzi or pinyin"
        autoComplete="off"
        autoCapitalize="off"
        autoCorrect="off"
        spellCheck={false}
        enterKeyHint="done"
        value={answer}
        onChange={(e) => setAnswer(e.target.value)}
      />
      <div className="answer-buttons">
        <button type="button" className="btn btn-quiet" onClick={onShow}>
          Show answer
        </button>
        <button type="submit" className="btn btn-primary" disabled={!answer.trim()}>
          Check
        </button>
      </div>
    </form>
  )
}

/** Whether the typed answer was right; the suggested rating is the filled one. */
function Verdict({ checked }: { checked: Checked }) {
  return (
    <p className={`verdict ${checked.correct ? 'is-right' : 'is-wrong'}`} role="status">
      <span className="verdict-label">{checked.correct ? 'Right' : 'Not quite'}</span>
      {!checked.correct && (
        <span className="meta verdict-answer">
          You wrote <span lang="zh">{checked.answer}</span>
        </span>
      )}
    </p>
  )
}

async function send(review: Parameters<typeof api.review>[0], tries: number): Promise<void> {
  for (let i = 0; ; i++) {
    try {
      await api.review(review)
      return
    } catch (e) {
      // 4xx other than a timeout won't get better by retrying.
      const status = e instanceof ApiError ? e.status : 0
      if (i + 1 >= tries || (status >= 400 && status < 500 && status !== 408 && status !== 429)) throw e
      await new Promise((r) => setTimeout(r, 1000 * 2 ** i))
    }
  }
}

function ReviewBar({ onClose, done, total, label }: { onClose: string; done?: number; total?: number; label?: string }) {
  const pct = total ? (done! / total) * 100 : 0
  return (
    <header className="review-bar">
      <div className="review-bar-row">
        <Link href={onClose} className="icon-btn" aria-label="End review">
          <CloseIcon />
        </Link>
        <span className="label review-deck">{label}</span>
        {total !== undefined && (
          <span className="label review-count" aria-label={`${plural(total - done!, 'card')} left`}>
            <Roll value={Math.min(done! + 1, total)} /> / {total}
          </span>
        )}
      </div>
      {total !== undefined && (
        <div className="progress" role="progressbar" aria-valuemin={0} aria-valuemax={total} aria-valuenow={done} aria-label="Cards reviewed">
          <div className="progress-fill" style={{ transform: `scaleX(${pct / 100})` }} />
        </div>
      )}
    </header>
  )
}

/**
 * The card. The hanzi is the hero (system.md); nothing competes with it.
 * Revealing turns the card over in 3D: the answer is on its back, and is only
 * rendered once revealed so a recall card never has its hanzi on the page early.
 */
function CardView({
  card,
  deckName,
  revealed,
  typed,
  onReveal,
}: {
  card: QueueCard
  deckName?: string
  revealed: boolean
  typed: boolean
  onReveal: () => void
}) {
  const [entry, setEntry] = useState<DictEntryDetail>()
  useEffect(() => {
    if (card.entry_id == null) return
    let live = true
    api.entry(card.entry_id).then((e) => live && setEntry(e), () => {})
    return () => {
      live = false
    }
  }, [card.entry_id])

  const f = card.fields
  const recall = card.type === 'recall'
  const example = entry && reviewExample(entry.examples, entry.simplified)
  const hsk = hskLabel(entry?.hsk_level)

  // A tap on the card turns it, as the Show answer button does, except on
  // the card's own buttons (a recall prompt's "N more meanings").
  function tap(e: MouseEvent) {
    if (!revealed && !(e.target as HTMLElement).closest('button')) onReveal()
  }

  return (
    <article className="card" aria-live="polite" aria-label={deckName}>
      {hsk && <p className="label gold card-meta">{hsk}</p>}

      {/* oxlint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-static-element-interactions -- Space and Enter reveal (Review's key handler); the tap is a shortcut for the Show answer button */}
      <div className={`flip ${revealed ? 'is-flipped' : ''}`} onClick={tap}>
        <div className="flip-inner">
          <div className="flip-face flip-front card-face" aria-hidden={revealed || undefined}>
            {recall ? (
              <>
                <Senses meaning={f.meaning} definitions={entry?.definitions} prompt />
                <p className="meta card-hint">{typed ? 'Type it in hanzi or pinyin' : 'Say or write it, then check'}</p>
              </>
            ) : (
              <span className="hanzi card-hanzi">{f.hanzi}</span>
            )}
          </div>

          <div className="flip-face flip-back card-answer" aria-hidden={!revealed}>
            {revealed && (
              <>
                <span className="hanzi card-hanzi card-hanzi-answer">{f.hanzi}</span>
                <Pinyin text={f.pinyin} className="card-pinyin" />
                {!recall && <Senses meaning={f.meaning} definitions={entry?.definitions} />}
                {f.notes && <p className="meta card-notes">{f.notes}</p>}
                {example && (
                  <figure className="example">
                    <blockquote className="example-zh hanzi">
                      {splitOnWord(example.zh, entry!.simplified).map((p, i) =>
                        p.word ? (
                          <mark key={i} className="example-word">
                            {p.text}
                          </mark>
                        ) : (
                          p.text
                        ),
                      )}
                    </blockquote>
                    {example.en && <figcaption className="serif example-en">{example.en}</figcaption>}
                  </figure>
                )}
              </>
            )}
          </div>
        </div>
      </div>
    </article>
  )
}

// A long entry shows its first senses and a button for the rest; hiding
// only one sense would save nothing.
const SENSES_SHOWN = 3

/**
 * A card's meaning, one sense per line (PRD L2): usage labels as small tags,
 * classifier notes as a "Measure words" line. On a recall card it's the
 * prompt, so the measure words (a hint) stay hidden there.
 */
function Senses({ meaning, definitions, prompt }: { meaning?: string; definitions?: string[]; prompt?: boolean }) {
  const [open, setOpen] = useState(false)
  const { senses, measureWords } = useMemo(() => meaningSenses(meaning, definitions), [meaning, definitions])
  const cut = !open && senses.length > SENSES_SHOWN + 1
  const shown = cut ? senses.slice(0, SENSES_SHOWN) : senses
  const cls = `serif ${prompt ? 'recall-prompt' : 'card-meaning'}`

  return (
    <div className="senses-block">
      {senses.length === 1 ? (
        <p className={cls}>
          <SenseText sense={senses[0]} />
        </p>
      ) : (
        senses.length > 1 && (
          <ol className={`${cls} senses`}>
            {shown.map((s, i) => (
              <li key={i}>
                <SenseText sense={s} />
              </li>
            ))}
          </ol>
        )
      )}
      {cut && (
        <button type="button" className="link-btn senses-more" onClick={() => setOpen(true)}>
          {plural(senses.length - SENSES_SHOWN, 'more meaning')}
        </button>
      )}
      {!prompt && measureWords.length > 0 && (
        <p className="meta senses-mw">
          {measureWords.length === 1 ? 'Measure word' : 'Measure words'}{' '}
          <span className="hanzi">{measureWords.join('、')}</span>
        </p>
      )}
    </div>
  )
}

function SenseText({ sense }: { sense: { tag?: string; text: string } }) {
  return (
    <>
      {sense.tag && <span className="sense-tag">{sense.tag}</span>}
      {sense.text}
    </>
  )
}

function SessionEnd({ stats, later, now, onContinue }: { stats: Stats; later: Pending[]; now: number; onContinue: () => void }) {
  const minutes = Math.max(1, Math.round((now - stats.startedAt) / 60_000))
  const accuracy = stats.reviewed ? Math.round(((stats.reviewed - stats.again) / stats.reviewed) * 100) : 0
  const soonest = useMemo(() => Math.min(...later.map((p) => p.dueAt)), [later])
  const ready = later.length > 0 && soonest <= now + 60_000
  // Home fills today's dot when you get back (system.md motion).
  useEffect(() => {
    if (stats.reviewed > 0) celebrateToday()
  }, [stats.reviewed])

  if (stats.reviewed === 0 && later.length === 0) {
    return (
      <Empty glyph="毕" title="Nothing to review">
        <p>No cards are due right now.</p>
        <Link href="/" className="btn">
          Back to home
        </Link>
      </Empty>
    )
  }

  return (
    <section className="session-end">
      <DotSeal glyph="毕" />
      <p className="label">{stats.reviewed === 0 ? 'Still learning' : 'Session done'}</p>
      {stats.reviewed > 0 && (
        <>
          <h1 className="display session-cards num">
            <span className="mask">
              <span className="rise" style={{ '--d': '900ms' } as CSSProperties}>
                {plural(stats.reviewed, 'card')}
              </span>
            </span>
          </h1>
          <p className="serif session-line num">
            <span className="mask">
              <span className="rise" style={{ '--d': '980ms' } as CSSProperties}>
                {accuracy}% remembered · {minutes} min
              </span>
            </span>
          </p>
        </>
      )}
      {later.length > 0 ? (
        <div className="session-later fade-up" style={{ '--d': '1100ms' } as CSSProperties}>
          <p className="meta">
            {plural(later.length, 'card')} {later.length === 1 ? 'is' : 'are'} still being learned
            {ready ? ' and ready now.' : `; the next is ready in ${formatInterval(new Date(soonest), new Date(now))}.`}
          </p>
          <button className={`btn btn-block ${ready ? 'btn-primary' : ''}`} onClick={onContinue}>
            {ready ? 'Continue' : 'Review them now anyway'}
          </button>
          <Link href="/" className="btn btn-quiet btn-block">
            Back to home
          </Link>
        </div>
      ) : (
        <Link href="/" className="btn btn-primary btn-block session-home fade-up" style={{ '--d': '1100ms' } as CSSProperties}>
          Back to home <ArrowIcon />
        </Link>
      )}
    </section>
  )
}
