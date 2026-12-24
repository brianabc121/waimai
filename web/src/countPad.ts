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
  if (key === '.' && /\d*\.\d*$/.test(text.split(/[+×−]/).pop() ?? '')) return text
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
export function inOrder<K>(run: (k: K) => unknown): (k: K) => Promise<void> {
  const held: K[] = []
  let going: Promise<void> | null = null
  return (k: K) => {
    held.push(k)
    going ??= (async () => {
      try {
        while (held.length) {
          try { await run(held.shift()!) } catch (e) { console.error(e) }
        }
      } finally { going = null }
    })()
    return going
  }
}
