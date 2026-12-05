// A cell of a CSV file for a spreadsheet. Text that starts with = + - @ or a
// tab would be taken for a formula (docs/SECURITY_REVIEW_NEW_MODULES.md R38:
// a note a member of staff wrote can be one): it gets an apostrophe in
// front; numbers stay numbers. Commas, quotes and new lines are quoted.
export function csvCell(v: string | number): string {
  let s = String(v)
  if (/^[=+\-@\t\r]/.test(s) && !/^[+-]?\d+(\.\d+)?$/.test(s)) s = "'" + s
  return /[",\n\r]/.test(s) ? '"' + s.replace(/"/g, '""') + '"' : s
}
