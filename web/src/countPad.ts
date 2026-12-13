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
