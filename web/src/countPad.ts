// 盘点键盘 (docs/INVENTORY_FORM_DESIGN.md §9, Q9): what each key does to the
// box; the box is worked out by gridCalc's calcQty
// the keys of the count's keypad
export const PAD = ['7', '8', '9', '+', '4', '5', '6', '×', '1', '2', '3', '−', 'none', '0', '.', 'back'] as const
export type PadKey = typeof PAD[number]
// what a key does to what is in the box
export function press(text: string, key: PadKey): string {
  if (key === 'back') return text.slice(0, -1)
  if (key === 'none') return '0'
  const op = key === '+' || key === '×' || key === '−'
  if (op && (!text || /[+×−]$/.test(text))) return text.replace(/[+×−]$/, '') + (text ? key : '')
  if (key === '.') {
    const n = text.split(/[+×−]/).pop() ?? ''
    if (n.includes('.')) return text
    // a point first is 0. and something: "." alone was no number, and the
    // row that had one became "not counted" with nothing said (review
    // d70f746 F05a+F05b-14)
    if (!n) return text + '0.'
  }
  return text + key
}
export const hasOp = (text: string) => /[+×x*−-]/.test(text.replace(/^-/, ''))

// inOrder: the keypad's presses one after another, each when the one before
// is done; with nothing before it a press goes in at once (a digit lands in
// the box before the next tap). 下一个 and 没有了 send the row in hand and
// then move to the next one, which on a slow line takes a while: the keys
// pressed meanwhile went into the row being left, its number grew by them
// and the next row missed them, with nothing said (2026-12-24). Held here,
// they go in their order into the row moved to. A press that fails does not
// stop the ones after it.
//
// moves: the presses that leave the row (下一个, 没有了). A second one right
// after one that is not done yet is not taken: 没有了 pressed twice on a slow
// line wrote 0 for the next row too, which nobody had looked at (review
// d70f746 F05a+F05b-1). With something typed in between it is of the next
// row, and waits like the rest. A move that did not leave the row (its run
// gives false) drops what waited: it was typed for the row moved to.
// answers(last, k): k right after last is no second press but the answer of
// the row moved to: 下一个 and then 没有了 is "that one done, none of the next
// one". It was dropped, and the number typed after it went into the row there
// was none of (brian 2026-12-28, review bea0966 F05a+F05b-4).
// busy: told when a move begins and when it is done, for the page to show.
export interface PadLine<K> {
  (k: K): Promise<void>
  // the presses waiting, taken off the line (the person went to another box)
  take(): K[]
  // when nothing is on the line any more
  idle(): Promise<void>
}
export function inOrder<K>(run: (k: K) => unknown, moves: (k: K) => boolean = () => false, busy: (on: boolean, k: K) => void = () => {},
  answers: (last: K, k: K) => boolean = () => false): PadLine<K> {
  const held: K[] = []
  let now: K | null = null
  let going: Promise<void> | null = null
  const line = (k: K): Promise<void> => {
    const last = held.length ? held[held.length - 1] : now
    if (going && last != null && moves(last) && moves(k) && !answers(last, k)) return going
    held.push(k)
    going ??= (async () => {
      try {
        while (held.length) {
          const k = now = held.shift()!
          const move = moves(k)
          if (move) busy(true, k)
          try {
            if (await run(k) === false && move) held.length = 0
          } catch (e) { console.error(e) } finally { if (move) busy(false, k) }
        }
      } finally { going = null; now = null }
    })()
    return going
  }
  return Object.assign(line, { take: () => held.splice(0), idle: () => going ?? Promise.resolve() })
}
