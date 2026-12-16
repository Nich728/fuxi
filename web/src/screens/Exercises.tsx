/**
 * Exercise cards checked by the app (SYSTEM_DESIGN §6.7, PRD R9, FR-X-1,
 * FR-X-2, FR-X-4): the tone of each syllable, the missing word in a
 * sentence, and a sentence put back in order. Each answer component calls
 * onCheck with what was answered and whether it was right; Review turns the
 * card and suggests a rating.
 */
import { useState } from 'react'
import type { ExerciseContent } from '../api/types'
import { checkOrder, checkTones, toneSyllables, withTone } from '../lib/check'

export interface ExerciseAnswer {
  answer: string
  correct: boolean
}

const TONES = [1, 2, 3, 4, 0] as const

/** Pick a tone for each syllable, then check. */
export function ToneAnswer({
  pinyin,
  exercise,
  onCheck,
  onShow,
}: {
  pinyin: string
  exercise: ExerciseContent
  onCheck: (a: ExerciseAnswer) => void
  onShow: () => void
}) {
  const syllables = toneSyllables(pinyin)
  const [picked, setPicked] = useState<(number | undefined)[]>(() => syllables.map(() => undefined))
  const done = picked.every((t) => t !== undefined)

  function check() {
    const tones = picked as number[]
    onCheck({
      answer: syllables.map((s, i) => withTone(s.base, tones[i])).join(' '),
      correct: checkTones(tones, pinyin, exercise.readings ?? [exercise.answer]),
    })
  }

  return (
    <div className="exercise-answer">
      {syllables.map((s, i) => (
        <div key={i} className="tone-row" role="radiogroup" aria-label={`Tone of syllable ${i + 1}`}>
          {TONES.map((t) => (
            <button
              key={t}
              type="button"
              role="radio"
              aria-checked={picked[i] === t}
              aria-label={t === 0 ? `${s.base}, neutral tone` : `${withTone(s.base, t)}, tone ${t}`}
              className={`tone-choice ${picked[i] === t ? 'is-picked' : ''}`}
              onClick={() => setPicked((p) => p.map((v, j) => (j === i ? t : v)))}
            >
              {withTone(s.base, t)}
            </button>
          ))}
        </div>
      ))}
      <ExerciseButtons onShow={onShow} onCheck={check} ready={done} />
    </div>
  )
}

/** Pick the missing word: a choice checks at once. */
export function ClozeAnswer({
  exercise,
  onCheck,
  onShow,
}: {
  exercise: ExerciseContent
  onCheck: (a: ExerciseAnswer) => void
  onShow: () => void
}) {
  return (
    <div className="exercise-answer">
      <div className="cloze-choices" role="group" aria-label="Choices">
        {(exercise.choices ?? []).map((c) => (
          <button
            key={c}
            type="button"
            lang="zh"
            className="btn hanzi cloze-choice"
            onClick={() => onCheck({ answer: c, correct: c === exercise.answer })}
          >
            {c}
          </button>
        ))}
      </div>
      <button type="button" className="btn btn-quiet btn-block" onClick={onShow}>
        Show answer
      </button>
    </div>
  )
}

/**
 * Tap the words in order. A tapped word moves up to the sentence; tapping
 * it there puts it back.
 */
export function OrderAnswer({
  exercise,
  onCheck,
  onShow,
}: {
  exercise: ExerciseContent
  onCheck: (a: ExerciseAnswer) => void
  onShow: () => void
}) {
  const tokens = exercise.tokens ?? []
  const [chosen, setChosen] = useState<number[]>([]) // indexes into tokens
  const done = chosen.length === tokens.length

  function check() {
    const words = chosen.map((i) => tokens[i])
    onCheck({ answer: words.join(' '), correct: checkOrder(words, exercise.answer) })
  }

  return (
    <div className="exercise-answer">
      <div className="order-line" aria-label="Your sentence" lang="zh">
        {chosen.length === 0 && <span className="meta order-placeholder">Tap the words in order</span>}
        {chosen.map((i) => (
          <button
            key={i}
            type="button"
            className="order-token is-placed hanzi"
            aria-label={`Remove ${tokens[i]}`}
            onClick={() => setChosen((c) => c.filter((j) => j !== i))}
          >
            {tokens[i]}
          </button>
        ))}
      </div>
      <div className="order-pool" role="group" aria-label="Words" lang="zh">
        {tokens.map((t, i) => (
          <button
            key={i}
            type="button"
            className="order-token hanzi"
            disabled={chosen.includes(i)}
            onClick={() => setChosen((c) => [...c, i])}
          >
            {t}
          </button>
        ))}
      </div>
      <ExerciseButtons onShow={onShow} onCheck={check} ready={done} />
    </div>
  )
}

function ExerciseButtons({ onShow, onCheck, ready }: { onShow: () => void; onCheck: () => void; ready: boolean }) {
  return (
    <div className="answer-buttons">
      <button type="button" className="btn btn-quiet" onClick={onShow}>
        Show answer
      </button>
      <button type="button" className="btn btn-primary" disabled={!ready} onClick={onCheck}>
        Check
      </button>
    </div>
  )
}

/** The front of a cloze card: the sentence with a gap, and its translation. */
export function ClozePrompt({ exercise }: { exercise: ExerciseContent }) {
  return (
    <div className="exercise-prompt">
      <p className="hanzi cloze-sentence" lang="zh">
        {exercise.before}
        <span className="cloze-gap" aria-label="missing word" />
        {exercise.after}
      </p>
      {exercise.translation && <p className="serif exercise-translation">{exercise.translation}</p>}
    </div>
  )
}

/** The front of an order card: the sentence to build, in English. */
export function OrderPrompt({ exercise }: { exercise: ExerciseContent }) {
  return (
    <div className="exercise-prompt">
      <p className="serif recall-prompt">{exercise.translation}</p>
    </div>
  )
}
