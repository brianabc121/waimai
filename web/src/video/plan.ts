// The sums of a long video (docs/PLAZA_VIDEO_DESIGN.md §5–§6): the size and
// the rate it is made to, the pieces it goes in, which way it goes, and how
// far it is. Nothing here touches the page, so that it can be tried alone
// (tests/videoplan.test.mjs).

// Room is what the server says may be sent now (GET …/videos).
export interface Room {
  on: boolean; plain_secs: number; off: boolean; max_secs: number; side: number; fps: number; kbps: number
  raw_bytes: number; seg_secs: number; seg_bytes: number; slice_bytes: number
  day: number; left_day: number; day_secs: number; left_secs: number
  open?: Way | null
  // why this customer or store sends none now; how many of a customer's are
  // looked at before they go out, and from what length one is anyway
  why?: Why; until?: string | null; first?: number; unseen?: boolean; held_secs?: number
  // a chat's (docs/CHAT_VIDEO_DESIGN.md §6): no object store, a minute at
  // most; how many more this hour; the sender's own of this chat not in it yet
  plain?: boolean; hour_left?: number; mine?: Way[]
}
export type Why = '' | 'limited' | 'copied' | 'country'
export type Route = 'local' | 'copy' | 'raw'
export interface Source { name?: string; size: number; secs: number; w?: number; h?: number; codec?: string; audio?: string; fps?: number; hdr?: boolean; print: string }
// Way is a video as the server sees it, for the one who sends it.
export interface Way {
  id: number; state: 'uploading' | 'joining' | 'rendering' | 'checking' | 'sending' | 'ready' | 'failed'; error?: string; route: Route
  parts: number; got: number[]; ahead?: number; start: number; end: number; secs: number; held?: boolean
  url: string; poster?: string; w?: number; h?: number; size?: number; source: Source; mine: boolean; at: string; post?: number
  chat?: ChatPlace
}
// ChatPlace is where a chat's video goes: its message's id on the page that
// sent it, whether "send" was pressed, and the message it went in (why: what
// the conversation said no with, when it would not take it)
export interface ChatPlace { kind: string; peer?: string; order?: number; order_no?: string; client_id: string; asked: boolean; message?: string; why?: string }
// Info is the file picked, as this browser reads it. mp4: an MP4 or MOV;
// can: this browser can draw its frames.
export interface Info {
  secs: number; w: number; h: number; rot: number; codec: string; audio: string; fps: number; hdr: boolean; mp4: boolean; can: boolean; size: number; print: string
}
export interface Cut { start: number; end: number }
export interface Make { w: number; h: number; fps: number; kbps: number }

const AUDIO_KBPS = 128

// outSize: the short side at most side, the long one at most 16:9 of it,
// never made larger, both even (the server's fit, internal/media/long.go).
export function outSize(w: number, h: number, side: number): { w: number; h: number } {
  if (!(w > 0) || !(h > 0)) return { w: Math.round(side * 8 / 9) * 2, h: side }
  const k = Math.min(1, side / Math.min(w, h), side * 16 / 9 / Math.max(w, h))
  const even = (v: number) => Math.max(2, Math.round(v * k / 2) * 2)
  return { w: even(w), h: even(h) }
}

// outFps: one frame in two of 60, one in two of 50 and not three in five,
// which would stutter; a phone's 30.1 stays as it is.
export function outFps(fps: number, cap: number): number {
  if (!(fps > 0)) return cap
  if (fps <= cap * 1.2) return Math.min(fps, cap)
  const f = fps / Math.ceil(fps / (cap + 0.5))
  return f < 23 ? cap : f
}

// makeOf: a smaller picture gets less, in step with its size; and never much
// more than the file itself has.
export function makeOf(i: Info, room: Pick<Room, 'side' | 'fps' | 'kbps'>, side = room.side): Make {
  const { w, h } = outSize(i.w, i.h, side)
  let kbps = room.kbps * Math.min(1, w * h / (room.side * room.side * 16 / 9))
  if (i.secs > 0 && i.size > 0) kbps = Math.min(kbps, i.size * 8 / 1000 / i.secs * (i.codec === 'avc' ? 1.1 : 2))
  return { w, h, fps: outFps(i.fps, room.fps), kbps: Math.round(Math.max(300, kbps)) }
}

export const secsOf = (c: Cut) => Math.max(0, c.end - c.start)
export const bytesOf = (m: Pick<Make, 'kbps'>, secs: number) => Math.round((m.kbps + AUDIO_KBPS) * 125 * secs)

// partsOf is how many pieces it goes in; the server counts the same way.
export function partsOf(route: Route, size: number, secs: number, room: Pick<Room, 'seg_secs' | 'slice_bytes'>): number {
  if (route === 'local') return Math.max(1, Math.ceil(secs / room.seg_secs - 0.001))
  return Math.ceil(size / room.slice_bytes)
}
// segOf: piece n (from 1) of the part kept, in the file's own time.
export function segOf(n: number, cut: Cut, segSecs: number): Cut {
  const parts = Math.max(1, Math.ceil(secsOf(cut) / segSecs - 0.001))
  return { start: cut.start + (n - 1) * segSecs, end: n >= parts ? cut.end : cut.start + n * segSecs }
}

// tidy: a part to the hundredth of a second, and never less than one for the
// sake of it: 0.13 to 1.13 comes to 0.9999999999999999 (review d70f746 F22-29).
export function tidy(c: Cut, long: number): Cut {
  const two = (v: number) => Math.round(v * 100) / 100
  let start = two(c.start), end = two(c.end)
  if (end - start < 1 && c.end - c.start > 0.99) {
    end = Math.min(two(start + 1.01), long)
    if (end - start < 1) start = Math.max(0, two(end - 1.01))
  }
  return { start, end }
}

export const whole = (i: Info, c: Cut) => c.start < 0.01 && c.end >= i.secs - 0.1

// asIs: the file is to the standard already, so it goes as it is and the
// server only puts its index in front (§6.2 way 1).
export function asIs(i: Info, cut: Cut, room: Room): boolean {
  return i.mp4 && i.codec === 'avc' && (i.audio === 'aac' || !i.audio) && !i.rot && !i.hdr && whole(i, cut) && i.fps <= room.fps + 1.5 &&
    Math.min(i.w, i.h) <= room.side && Math.max(i.w, i.h) <= room.side * 16 / 9 + 16 && i.size <= room.raw_bytes &&
    i.secs > 0 && i.size * 8 / 1000 / i.secs <= room.kbps * 1.3
}

// The uplink a phone is taken to have before it has sent anything.
export const GUESS_MBPS = 8
export const rawSecs = (size: number, mbps = GUESS_MBPS) => size * 8 / 1e6 / mbps

// here: making it on this phone, x times as fast as it plays, is worth it:
// not much longer than sending the file would take, or the file may not be
// sent. Near enough counts as worth it, because it saves the data.
export function here(x: number, secs: number, size: number, room: Pick<Room, 'raw_bytes'>): boolean {
  if (!(x > 0)) return false
  return size > room.raw_bytes || secs / x <= Math.max(120, rawSecs(size) * 1.5)
}

// left: the seconds still to go, whichever of making and sending is slower;
// 0 when nothing is known yet.
export function left(todoMake: number, x: number, todoBytes: number, bps: number): number {
  const make = todoMake > 0 && x > 0 ? todoMake / x : 0, send = todoBytes > 0 && bps > 0 ? todoBytes / bps : 0
  return Math.max(make, send)
}

// best picks n of the frames looked at for the cover: not black, not white,
// not blurred, spread over the video, in its order.
export interface Still { at: number; light: number; sharp: number }
export function best<T extends Still>(list: T[], n: number): T[] {
  const okay = list.filter(s => s.light > 24 && s.light < 240)
  const from = okay.length >= Math.min(n, list.length) ? okay : [...okay, ...list.filter(s => !okay.includes(s)).sort((a, b) => b.light - a.light)].slice(0, Math.max(n, okay.length))
  const sorted = [...from].sort((a, b) => a.at - b.at)
  if (sorted.length <= n) return sorted
  // the sharpest of each stretch
  const out: T[] = []
  for (let k = 0; k < n; k++) {
    const part = sorted.slice(Math.floor(k * sorted.length / n), Math.floor((k + 1) * sorted.length / n))
    if (part.length) out.push(part.reduce((a, b) => b.sharp > a.sharp ? b : a))
  }
  return out
}

// ---- how it is written ----
export function clock(secs: number): string {
  const s = Math.max(0, Math.floor(secs + 0.0001)), h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60
  const two = (v: number) => String(v).padStart(2, '0')
  return h ? `${h}:${two(m)}:${two(s % 60)}` : `${m}:${two(s % 60)}`
}
export function bytesText(n: number): string {
  if (n >= 999.5e6) return (n / 1e9).toFixed(n >= 99.5e8 ? 0 : 1) + ' GB'
  if (n >= 1e6) return Math.round(n / 1e6) + ' MB'
  return n > 0 ? Math.max(1, Math.round(n / 1e3)) + ' KB' : '0 MB'
}
