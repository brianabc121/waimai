// The back office's lists that grow at the top while they are read (冷启动's
// batches, posts, entries, news and chats): the next page goes on from the
// last one read, never from how many were read (im/pageMerge.ts puts it after
// them, no row twice), and the first page is read again as it changes.
// Nothing is imported here, so that the tests run it as it is.

export interface Row { id: number }

// before: what the next page is asked with, its rows newest (highest id) first
export const before = (rows: Row[]): string => rows.length ? String(rows[rows.length - 1].id) : '0'

// firstAgain is the list with its first page read again: those of it in
// their new place, and after them what was read further down. older says
// whether a row comes after the page's last one; without more after the page
// it is the whole list. When nothing of the list is on the page, more came on
// top than a page holds (the tab was left for a while): what lies between is
// not here, so the list starts again at the page (review 1184f67 F26a-3).
export function firstAgain<T extends Row>(have: T[], page: T[], more: boolean, older: (x: T, last: T) => boolean = (x, last) => x.id < last.id): T[] {
  if (!more || !page.length) return page
  const seen = new Set(page.map(x => x.id)), last = page[page.length - 1]
  if (!have.some(x => seen.has(x.id))) return page
  return [...page, ...have.filter(x => !seen.has(x.id) && older(x, last))]
}
