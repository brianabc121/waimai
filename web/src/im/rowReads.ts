// A message changes one row of a list of conversations, and one row is read
// (docs/IM_PERF_DESIGN.md LT8, LT9): `want` gathers for a moment what the
// hints name, and reads those rows at once; without names, or with too many,
// the whole list. One read at a time, and none beside a read of the whole
// list: the later of two drops the earlier.

export interface RowReads {
  // the latest read of the whole list, however it was asked for
  whole: () => Promise<unknown>
  // whether rows can be put into the list now: it is there, and shows everything
  ready: () => boolean
  // reads the whole list
  all: () => Promise<unknown>
  // reads these rows into the list; false when the whole list has to be read instead
  some: (keys: string[]) => Promise<boolean>
  most: number // rows at once
  // what else a named row changes
  more?: (wanted: Set<string>) => void
}

export function rowReads(o: RowReads) {
  const wanted = new Set<string>()
  let everything = false, gather = 0, reading = false, over = false
  function want(keys?: string[], ms = 600) {
    if (over) return
    if (keys) for (const k of keys) wanted.add(k); else everything = true
    if (!gather && !reading) gather = window.setTimeout(read, ms)
  }
  async function read() {
    gather = 0; reading = true
    for (let w: unknown; w !== o.whole();) { w = o.whole(); await w }
    if (over) return
    o.more?.(wanted)
    const keys = [...wanted], all = everything || !o.ready() || keys.length > o.most
    wanted.clear(); everything = false
    try { if (all || keys.length && !(await o.some(keys))) await o.all() }
    finally { reading = false; if (!over && (wanted.size || everything)) gather = window.setTimeout(read, 600) }
  }
  // stop: the page is closed, also with a read on its way (review 1184f67 F06…-7)
  return { want, stop: () => { over = true; window.clearTimeout(gather) } }
}
