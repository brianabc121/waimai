// The page's side of worker.ts: a question, its answer. A worker that says
// nothing for a while has died without a word, as an iPhone's do once the
// browser was put away: quiet() ends the wait, and another one is started.
import type { Ask, SegDone, StillDone, TryDone } from './worker'
import type { Info } from './plan'

type Answer = { open: Info; stills: StillDone[]; frame: Blob | null; seg: SegDone; try: TryDone; hold: true }
type Of<K extends Ask['do']> = Omit<Extract<Ask, { do: K }>, 'do'>

export interface Desk {
  ask: <K extends Ask['do']>(what: K, q: Of<K>, at?: (secs: number) => void) => Promise<Answer[K]>
  heard: () => number
  end: (why?: string) => void
}

export function openDesk(): Desk {
  const w = new Worker(new URL('./worker.ts', import.meta.url), { type: 'module' })
  const waiting = new Map<number, { yes: (r: any) => void; no: (e: Error) => void; at?: (secs: number) => void }>()
  let n = 0, heard = Date.now()
  const end = (why = 'stopped') => {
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
    ask: (what, q, at) => new Promise((yes, no) => { waiting.set(++n, { yes, no, at }); heard = Date.now(); w.postMessage({ id: n, do: what, ...q }) }),
    heard: () => heard, end,
  }
}

// ---- the pieces kept in this browser until they are sent (§6.3) ----
const DIR = 'post-videos'
export const keptName = (id: number, n: number) => `${id}-${n}.mp4`
async function dir(): Promise<FileSystemDirectoryHandle | null> {
  try { return await (await navigator.storage.getDirectory()).getDirectoryHandle(DIR) } catch { return null }
}
export async function kept(id: number, n: number): Promise<File | null> {
  try { return await (await (await dir())!.getFileHandle(keptName(id, n))).getFile() } catch { return null }
}
export async function dropKept(id: number, n: number) {
  try { await (await dir())!.removeEntry(keptName(id, n)) } catch { /* never kept */ }
}
// sweep takes away what other videos left: those still on their way here
// (a post's, and a chat's) keep theirs.
export async function sweep(...but: number[]) {
  const d = await dir() as (FileSystemDirectoryHandle & { keys?: () => AsyncIterable<string> }) | null
  if (!d?.keys) return
  const old: string[] = []
  try {
    for await (const name of d.keys()) if (!but.some(id => name.startsWith(id + '-'))) old.push(name)
    for (const name of old) await d.removeEntry(name)
  } catch { /* another tab has it open */ }
}
