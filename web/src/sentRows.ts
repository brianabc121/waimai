// A form sends only the rows that are filled in, and the server numbers
// what it was sent: its "line 2" is the third thing sent, which may be the
// fifth row of the page (rows left empty, a template's rows that did not
// come). rowShown gives the row as the page numbers it, from 1, so the
// message names the row the person sees (review 21f1e0c F05a+F05b-15: "第 3
// 行的金额太大了" pointed at an empty row, the slip was in row 5).
// No imports: the unit tests load it by itself.

// all: the page's rows; sent: the rows that went, the same objects in the
// order they went; line: the server's number, from 0. null when it names
// nothing that went.
export function rowShown<T>(all: T[], sent: T[], line: unknown): number | null {
  const i = typeof line === 'number' && Number.isInteger(line) && line >= 0 ? line : -1
  const at = i >= 0 && i < sent.length ? all.indexOf(sent[i]) : -1
  return at < 0 ? null : at + 1
}
