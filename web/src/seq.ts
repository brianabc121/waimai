// The store's number of the day (docs/ORDER_SEQ_DESIGN.md §3.4): one count
// for every brand and type of the store, taken when the store takes the
// order on, from #1 again at the store's reset time. Written #23 in every
// language; another day's number carries its date ("12-18 #2").
export interface SeqOrder { day_seq?: number | null; seq_day?: string; seq_today?: boolean }

// seqText is the number as staff read it: '' for none yet.
export function seqText(o: SeqOrder | null | undefined): string {
  if (!o?.day_seq) return ''
  const day = seqDay(o)
  return `${day ? day + ' ' : ''}#${o.day_seq}`
}

// seqDay is the date ("12-18") of a number taken on another day: '' for
// today's or none. The orders list writes it on a line of its own under the
// number, small and grey (brian 2026-12-21).
export function seqDay(o: SeqOrder | null | undefined): string {
  return o?.day_seq && !o.seq_today && o.seq_day ? o.seq_day.slice(5) : ''
}

// seqMatch says whether a search for "23" or "#23" means this order's number:
// today's numbers, whichever way it is typed.
export function seqMatch(o: SeqOrder, q: string): boolean {
  const m = /^#?\s*(\d{1,5})$/.exec(q.trim())
  return !!m && !!o.day_seq && o.day_seq === Number(m[1]) && !!o.seq_today
}

// bySeq puts orders in the order of their numbers: today's in number order,
// another day's after them by day, orders without a number last.
export function bySeq(a: SeqOrder, b: SeqOrder): number {
  const ka = a.day_seq ? (a.seq_today ? '0' : '1' + (a.seq_day ?? '')) : '2'
  const kb = b.day_seq ? (b.seq_today ? '0' : '1' + (b.seq_day ?? '')) : '2'
  if (ka !== kb) return ka < kb ? -1 : 1
  return (a.day_seq ?? 0) - (b.day_seq ?? 0)
}
