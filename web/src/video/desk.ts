// The page's side of worker.ts: a question, its answer. A worker that says
// nothing for a while has died without a word, as an iPhone's do once the
// browser was put away: quiet() ends the wait, and another one is started.
import type { Ask, SegDone, StillDone, TryDone } from './worker'
import type { Info } from './plan'
import { KEPT_FOR, readName } from './rules'

type Answer = { open: Info; stills: StillDone[]; frame: Blob | null; seg: SegDone; try: TryDone; hold: true }
type Of<K extends Ask['do']> = Omit<Extract<Ask, { do: K }>, 'do'>

export interface Desk {
  ask: <K extends Ask['do']>(what: K, q: Of<K>, at?: (secs: number) => void) => Promise<Answer[K]>
  heard: () => number
  end: (why?: string) => void
  over: () => boolean
}

export function openDesk(): Desk {
  const w = new Worker(new URL('./worker.ts', import.meta.url), { type: 'module' })
  const waiting = new Map<number, { yes: (r: any) => void; no: (e: Error) => void; at?: (secs: number) => void }>()
  let n = 0, heard = Date.now(), over = ''
  const end = (why = 'stopped') => {
    over ||= why
    w.terminate()
    for (const x of waiting.values()) x.no(new Error(why))
    waiting.clear()
  }
  w.onmessage = ({ data }) => {
    heard = Date.now()
    const x = waiting.get(data.id)
    if (!x) return
    if ('at' in data) { x.at?.(data.at); return }
    waiting.delete(data.id)
    if ('bad' in data) x.no(new Error(data.bad)); else x.yes(data.r)
  }
  w.onerror = e => { e.preventDefault(); end(e.message || 'worker') }
  return {
    ask: (what, q, at) => over ? Promise.reject(new Error(over)) : new Promise((yes, no) => { waiting.set(++n, { yes, no, at }); heard = Date.now(); w.postMessage({ id: n, do: what, ...q }) }),
    heard: () => heard, end, over: () => !!over,
  }
}

// ---- the pieces kept in this browser until they are sent (§6.3) ----
const DIR = 'post-videos'
type Dir = FileSystemDirectoryHandle & { keys?: () => AsyncIterable<string> }
async function dir(): Promise<Dir | null> {
  try { return await (await navigator.storage.getDirectory()).getDirectoryHandle(DIR) as Dir } catch { return null }
}
async function names(d: Dir | null): Promise<string[]> {
  const out: string[] = []
  try { if (d?.keys) for await (const name of d.keys()) out.push(name) } catch { /* as far as it was read */ }
  return out
}
// keptAs is the piece the worker wrote under that name, all of it there.
export async function keptAs(name: string): Promise<File | null> {
  try {
    const f = await (await (await dir())!.getFileHandle(name)).getFile()
    return f.size > 0 && f.size === readName(name)?.size ? f : null
  } catch { return null }
}
// kept is a piece made before, of at most most bytes: one larger was made
// again smaller, and the server takes the smaller only.
export async function kept(id: number, n: number, most = Infinity): Promise<File | null> {
  for (const name of await names(await dir())) {
    const x = readName(name)
    const f = x?.id === id && x.n === n && x.size <= most ? await keptAs(name) : null
    if (f) return f
  }
  return null
}
export async function dropKept(id: number, n: number) {
  const d = await dir()
  for (const name of await names(d)) {
    const x = readName(name)
    if (x?.id === id && x.n === n) await d!.removeEntry(name).catch(() => { /* another tab has it open */ })
  }
}
// sweep takes away what nobody can send any more: what is a day old. Another
// tab's, and those of a video this page has not come to yet, are neither
// here nor there to it, and stay (review d70f746 F22-4).
export async function sweep() {
  const d = await dir()
  for (const name of await names(d)) {
    try {
      const f = await (await d!.getFileHandle(name)).getFile()
      if (Date.now() - f.lastModified > KEPT_FOR) await d!.removeEntry(name)
    } catch { /* another tab has it open */ }
  }
}
