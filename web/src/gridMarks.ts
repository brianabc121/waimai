// The marks a grid keeps on cells left with a sum that makes no number
// ("3×"): what was typed stays in the cell, marked, until it is put right,
// and the page does not send meanwhile (docs/INVENTORY_FORM_DESIGN.md §14.3).
// A mark belongs to its row and its column, not to where they stand: a row
// added, rows moved, or the list of rows taken anew leave it where it is,
// and only a row taken out (or a column put away) takes its own with it.
// They were kept by row number and all wiped whenever the list changed, so
// adding a row at the bottom turned a marked "3×" back into the 5 before it,
// unmarked, and that was sent (review 21f1e0c F05a+F05b-2).
// No imports, so tests/gridmarks.test.mjs runs it as it is.

export interface Left { row: string; col: string; text: string }

export const markKey = (row: string, col: string) => `${row}\u0000${col}`

// rowNamer gives each row object a name of its own the first time it is
// seen, the same one ever after (a page whose rows are made anew from what
// the server sends names them itself, by what they are).
export function rowNamer(): (row: object) => string {
  const names = new WeakMap<object, number>()
  let n = 0
  return row => {
    let id = names.get(row)
    if (id == null) { id = ++n; names.set(row, id) }
    return `o${id}`
  }
}

// staleMarks are the marks of rows no longer in the list and of columns no
// longer shown: nobody can put those right.
export function staleMarks(marks: Map<string, Left>, rows: string[], cols: string[]): string[] {
  const r = new Set(rows), c = new Set(cols)
  return [...marks].filter(([, l]) => !r.has(l.row) || !c.has(l.col)).map(([k]) => k)
}

// firstMark is where the first marked cell stands now (the topmost, the
// leftmost in its row), null when there is none.
export function firstMark(marks: Map<string, Left>, rows: string[], cols: string[]): { r: number; c: number } | null {
  let best: { r: number; c: number } | null = null
  for (const l of marks.values()) {
    const r = rows.indexOf(l.row), c = cols.indexOf(l.col)
    if (r < 0 || c < 0) continue
    if (!best || r < best.r || (r === best.r && c < best.c)) best = { r, c }
  }
  return best
}
