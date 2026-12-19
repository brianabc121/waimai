// A cell of a CSV file for a spreadsheet. Text that starts with = + - @ or a
// tab would be taken for a formula (docs/SECURITY_REVIEW_NEW_MODULES.md R38:
// a note a member of staff wrote can be one): it gets an apostrophe in
// front; numbers stay numbers. Commas, quotes and new lines are quoted.
export function csvCell(v: string | number): string {
  let s = String(v)
  if (/^[=+\-@\t\r]/.test(s) && !/^[+-]?\d+(\.\d+)?$/.test(s)) s = "'" + s
  return /[",\n\r]/.test(s) ? '"' + s.replace(/"/g, '""') + '"' : s
}

// A phone number kept whole (+639171234567) as text: a spreadsheet would take
// it for a number and drop the + (docs/PHONE_CHECK_DESIGN.md §9). Only a
// whole number gets the ="…" (nothing in it can be a formula); anything else
// is an ordinary cell.
export function csvPhone(p: string): string {
  return /^\+\d{6,15}$/.test(p) ? '"=""' + p + '"""' : csvCell(p)
}
