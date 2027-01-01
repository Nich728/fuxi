# Fuxi design system

"Ink and signal": a dark, quiet page, very large type, and one bright jade signal. Decided on 25 November 2026, replacing the first "scholar's desk" direction (rounded silk cards, seals), which read as generic. Treat these as decided; change them here first, then in code.

## Intent

- **Who:** an adult learning Mandarin in a structured course. Short sessions on a phone, longer ones on a laptop at home, often late in the evening.
- **What they do:** clear today's reviews, look a word up, add words to decks.
- **Feel:** modern editorial. Confident, calm and sharp. One loud thing per screen, everything else steps back. Not a game, not a chatbot, not a dashboard.

## Colour

Tokens are named for materials. Ink is the default theme; Paper is the light theme (Settings → Theme: Ink, Paper or Match device, kept per device).

| Token | Ink (default) | Paper | Use |
|---|---|---|---|
| `--paper` | `#151615` | `#EEEAE1` | Page background |
| `--silk` | `#1D1F1C` | `#F7F4EE` | Raised surfaces: sheets, secondary buttons |
| `--stack` | `#262824` | `#DEDAD0` | Empty dots, wells, pressed rows |
| `--rule` | `#2C2E2B` | `#D6D1C4` | Hairlines, only where a list needs them |
| `--ink` | `#ECE8DF` | `#161715` | Primary text |
| `--ink-mid` | `#B9B5AB` | `#4A4842` | Serif reading text (meanings, summaries) |
| `--ink-soft` | `#8C8A83` | `#6B6860` | Labels and metadata (4.5:1 on paper) |
| `--jade` | `#3FD98A` | `#187A4A` | The signal: the one action, due counts, done days |
| `--on-jade` | `#0B2A1A` | `#F7F4EE` | Text on jade |
| `--gold` | `#C9A24A` | `#80631F` | HSK level only |
| `--cinnabar` | `#E4583E` | `#B23A26` | The Again rating only |
| `--tone-1` … `--tone-4` | `#F08A70` `#D9B45C` `#5FD99A` `#8DB4F0` | `#B23A26` `#8A6A1F` `#187A4A` `#3D5A8A` | Tone colours (Settings, off by default) |

Rules:
- **Jade is a signal, not a theme colour.** One filled jade button per screen; elsewhere jade marks only a day that's done (week dots), a focused field and a choice just made. Due counts, chart bars and the tab line are ink: they inform, the button acts. (Polish pass, 7 December 2026.)
- Cinnabar means Again and nothing else. Destructive confirms (delete) are ink-filled.
- No gradients, no glass, no glow, no shadows.

## Type

- **Display:** Plus Jakarta Sans 800, tight tracking (−0.05em), for the one loud number only: the due count on home and the total on progress (104px). Page titles (34px), deck titles and sheet titles are 700 at −0.02 to −0.03em; deck names in lists 22px at 700.
- **Hanzi:** Noto Serif SC 600. Review card 88–104px, word page 72px, list rows 26px. Example sentences 18px at 400.
- **Reading text:** Noto Serif 400 for meanings, summaries and example translations ("the voice").
- **Pinyin:** Noto Serif italic, in `--ink-mid` (tone colours when the setting is on).
- **Labels:** 13px, 500, sentence case, 0.01em tracking, `--ink-soft`. No uppercase tracked labels (they read as a template); Chinese labels have no extra tracking beyond 0.04em.
- **Interface:** Plus Jakarta Sans 400, 500, 600 and 700; 800 only for the display number. Body 15px, small 13px, minimum 11px.
- Numbers that change use tabular figures.
- Short captions and help lines end without a full stop; a full sentence of summary (the line under the due count) keeps it.

## Shape and depth

- Radius: 6px for buttons and small surfaces, 14px for the top of sheets. Dots are circles. Nothing else is rounded.
- No borders around content. Hierarchy comes from size, weight and space; hairlines (`--rule`) only separate rows in long lists.
- Inputs are underlined fields, not boxes.
- Touch targets at least 44px; primary buttons 52px tall.
- Spacing sits on a 4px grid (8, 12, 16, 20, 24…); 2px only for nudges inside small controls.

## Signature elements

- **One loud thing per screen:** the due count on home, the hanzi on a card, the hanzi on a word page, the total on progress.
- **The dot grid:** the brand motif. The review screen sits on a faint dot grid; the launch and the end of a session draw a character out of dots.
- **Week dots:** Monday to Sunday as seven dots with 一 to 日 under them. Done = jade, today = jade ring, missed = `--stack`, still to come = faint `--stack`.
- **Chinese tab bar:** 今日 · 词库 · 查 · 进度, with small English labels (sentence case) under them. Page titles don't repeat the Chinese name; the tab bar already says it.

## Motion

Motion follows how often you see it. Everything respects `prefers-reduced-motion`.

- **Launch (a fresh start: the first visit, or opening Fuxi after 30 minutes or more out of sight):** each dot starts a short way out from its place in 复 and drifts straight back in, top to bottom; the dotted character holds for a beat and melts into a solid jade 复, "Fuxi · 复习" fades in, then the splash dissolves (about 3.3s). A tap skips it. Skipped entirely with reduced motion.
- **Home (first view per launch):** lines rise from a mask with a short stagger (600ms, `cubic-bezier(.22,1,.36,1)`), the due count rolls up (700ms), week dots pop in one after another (ease-out, no overshoot).
- **Review (hundreds of times a day):** kept fast. Show answer turns the card over in 3D (480ms, ease-out): the answer is on its back. The card is only a hairline outline with no fill, so the dot grid still shows through and it doesn't read as a silk card. A new card slides in from the right in 220ms, front side up. No exit animation, so keyboard rating never waits. With reduced motion the turn is instant.
- **Rating:** the pressed button dips, the progress line grows (300ms) and the counter rolls to the next number.
- **Session end:** the dot grid gathers into 毕 (about 1.5s).
- **Today done:** back on home after a session, today's ring fills with jade and a ripple spreads once.
- **Tab bar:** a 2px ink line slides under the active tab (280ms).
- **Opening a word:** the word page slides in from the right over the page it came from (280ms); Back reverses it (View Transitions where the browser has them, nothing otherwise).
- **Add to a deck:** a tick draws on the button and the deck's word count rolls up.
- **I already know this:** a line strikes through the link, then "Known" rises in its place.
- **Search results:** the first eight rows fade up with a 30ms stagger, once per new query.
- **Progress:** the total rolls up and each day's bar grows from the left in turn (50ms stagger). Bars are `--ink-soft`; today's bar and count are `--ink`.
- **Undo toast:** slides up; a thin line under it shrinks for as long as Undo stays.
- **Presses:** `scale(0.97)`, 120ms. Sheets slide up in 260ms.
- **Later:** stroke-order drawing on the word page (needs stroke data and its licence).
- No scroll-triggered reveals: daily-use content is shown at once.

## Layout patterns

- Phone first, 390px wide with 20px side padding. Content is left-aligned.
- **Home:** date in Chinese (十一月二十五日 · 星期三) and settings → "Due today" label → the count → a serif line (reviews, new words, about how long) → Start review → look-up field (the tutor's prompt bar in M4) → "This week" week dots → "Decks" as big type rows with due counts in jade → tab bar.
- **Review:** close, deck label and count, 2px progress line → the card: the hanzi, left-aligned on the dot grid; tapping it or Show answer turns it to the hanzi, pinyin, meaning and an example → four ratings with their next intervals; only Good is filled, Again's label is cinnabar. A recall card in a deck with Type answers on has a field (hanzi or pinyin) and Check instead of Show answer; after the check a "Right" (jade) or "Not quite" (cinnabar) line sits above the ratings, and the suggested rating is the filled one: Again filled cinnabar, Hard or Good filled jade. Exercise cards answer under the card in the same place: tones as one row of five buttons per syllable (the syllable written with each tone, picked one filled jade); cloze as four hanzi choices in a 2×2 grid, where a tap checks; order as hairline word tiles that move up to a line when tapped and back when tapped there. Their back is the word, as on recognition cards, with the exercise's own sentence as the example.
- **Word:** back → hanzi → pinyin and HSK → numbered meanings in serif → Add to a deck (jade) and "I already know this" (a text link) → examples.
- **Vocabulary check (SYSTEM_DESIGN §9.3):** a full-screen flow like review, with the same close, "2 of 6" counter and 2px progress line. Offered from Home and Progress, never forced. Start: "How long have you been studying Mandarin?" as radio rows (never or under 6 months · 6 to 12 months · 1 to 2 years · over 2 years) → Start the check (jade), "Set my level by hand instead" as a quiet link. A screen: the band as a label ("HSK 3"), "Tap the words you recognise" with "Even if you're not 100% sure" in serif, five hanzi tiles (hairline, 6px radius, 28px hanzi) on the dot grid; a tapped tile gets a 1.5px jade outline, jade hanzi and a jade dot in its corner → Next (jade) and Finish now (quiet). A meaning question: "Which meaning?", the hanzi at 68px, four serif rows; a tap moves on with no right or wrong shown (it would give the made-up words away); "Not sure" is a quiet link and counts as wrong.
- **Check result:** close and "Sharpen my estimate" (quiet) on top → "Your level" → the level as the display number (2.6) → one serif sentence ("You know almost all of HSK 1 and 2 and about 60% of HSK 3. Around 650 words.") → one bar per band (6px, `--stack` track, `--ink-soft` fill; its percentage on the right; the edge band, just past the highest one known well, in `--ink`, so HSK 4 at 3.0 and at 3.6; bands above it in `--ink-soft` text) → "The N words you knew": Mark as known (default) or Verify later as radio rows (Verify later comes in a later PR; until then one quiet serif line, "The N words you knew will be marked as known") → a secondary "Start an HSK n deck" only when there's no deck for that band → Done (jade). Between the bars and the known words, a quiet serif note on the made-up words, so the learner knows when they fell for one: "2 of the words you tapped aren't real words: 关天, 冷意. Your level takes that into account." (singular for one); if none were tapped, "You skipped all 3 made-up words."; nothing if the check showed none.
- **Level on Progress:** a "Level" section under the month total: the level at 30px 700 with "· about N words" in serif, a line on how reviews moved it, the same band bars, then Retake the check and Set by hand as text buttons. Set by hand is a sheet with one radio row per band (HSK 1–4, then 5, 6 and 7–9) and Save.
- **Words for you (Home):** after the look-up field. Label "Words for you" with the band in gold on the right; up to five word rows (hanzi 24px, pinyin italic over the meaning in serif), each with a 34px `--silk` **+** (the add-to-deck sheet) and a "Know" text button ("I already know this"). Either way the strike-through or a tick on **+** plays (320ms), the word slides out to the right (200ms) and the next one rises into the same place (260ms), so the other rows never move; Undo in the toast brings a known word back. Before a level exists: one serif line and a secondary "Find my level" button.

## Component patterns

- **Buttons:** primary 52px, jade fill, 700; secondary 44px, `--silk` fill, no border; quiet buttons are text. Press: `scale(0.97)`, 120ms.
- **Rows:** in long lists, hairline-divided, 60px minimum, hanzi first at 26px when the row is a word. Deck rows are big type (20px, 700) with no chevrons.
- **Sheets:** Radix dialog, slide up from the bottom on phones, centred 440px panel from 640px wide. `--silk` surface.
- **Rating buttons:** four columns, 60px tall, label over the interval (11px, tabular); one is filled: Good, or the rating a checked answer suggests.
- **Example sentences** are shown only when written in the word's simplified form.

## Open items

- Focus states: 2px jade ring, 2px offset; never removed.
- Offline state, the tutor conversation.
- App icons still show the earlier cinnabar seal until they're redrawn for the ink theme.
- An installed iPhone app uses a translucent status bar with light text (right for Ink); with Paper the clock and battery are harder to read. Check on a real iPhone in the deploy PR.
