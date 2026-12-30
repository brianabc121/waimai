// Watching a post's video (docs/PLAZA_VIDEO_DESIGN.md §9): which of its two
// files a network carries, and the times written in what people say of it.
// Nothing here touches the page, so that it can be tried alone
// (tests/videowatch.test.mjs).

// Net is what a browser says of the connection; Safari and Firefox say nothing.
export interface Net { saveData?: boolean; effectiveType?: string; downlink?: number }

// startFor: what "auto" starts with. small: the copy at 480p, when the reader
// asks to save data or the network is not half as fast again as the video.
// try: the copy as well, where the browser does not say how fast the network
// is (every iPhone): once it has played well for a while it changes to the
// full one (rises). full: the full one, and two stops lower it.
// (docs/PLAZA_PERF_DESIGN.md PF12)
export type Start = 'full' | 'small' | 'try'
export function startFor(net: Net | undefined, bytes: number, secs: number): Start {
  if (net?.saveData || ['slow-2g', '2g', '3g'].includes(net?.effectiveType ?? '')) return 'small'
  if (!net?.downlink) return 'try'
  const mbps = secs > 0 ? bytes * 8 / 1e6 / secs : 0
  return net.downlink < mbps * 1.5 ? 'small' : 'full'
}

// rises: a video begun small for nothing being known of the network goes on
// with the full one. smooth: the seconds it played since it last stopped;
// ahead: what is loaded past where it is; left: what is left of it.
export const rises = (smooth: number, ahead: number, left: number) => smooth >= 20 && left > 20 && ahead >= 10

// Stalls counts the stops of a video while it plays: each short one is one,
// each that lasts is two. Two of them, and the network is too slow for it.
export const STALLS = 2

// wideVideo: a post's video wider than tall is shown wide, with what the post
// says under it; one filmed upright beside it all.
export function wideVideo(media: { t: string; w?: number; h?: number }[]): boolean {
  const m = media[0]
  return m?.t === 'video' && (m.w ?? 0) > (m.h ?? 0) * 1.1
}

// Timed is a time in a text, and the second it means.
export interface Timed { s: string; at: number }
const TIME = /(\d{1,2})[:：](\d{2})(?:[:：](\d{2}))?/g
const HOUR_BEFORE = /(上午|下午|中午|晚上|早上|凌晨|傍晚|今晚|明天|今天|每天|营业|\d\s*[-–—~～至到])\s*$/
const HOUR_AFTER = /^\s*([ap]\.?m\b|[-–—~～至到]\s*\d|开门|关门|开始营业|打烊)/i

// timesIn takes a text apart where it names a time of the video ("08:20"):
// one past its end, or that reads as an hour of the day, stays text.
export function timesIn(text: string, secs: number): (string | Timed)[] {
  const out: (string | Timed)[] = []
  let from = 0
  if (secs > 0) for (const m of text.matchAll(TIME)) {
    const i = m.index ?? 0, end = i + m[0].length
    // no lookbehind: an iPhone before 16.4 does not know it
    if (/[\d:：.]/.test(text[i - 1] ?? '') || /^[:：]?\d|^\.\d/.test(text.slice(end))) continue
    const [a, b, c] = [Number(m[1]), Number(m[2]), m[3] === undefined ? -1 : Number(m[3])]
    const at = c < 0 ? a * 60 + b : a * 3600 + b * 60 + c
    if (b > 59 || c > 59 || at >= secs || HOUR_BEFORE.test(text.slice(0, i)) || HOUR_AFTER.test(text.slice(end))) continue
    if (i > from) out.push(text.slice(from, i))
    out.push({ s: m[0], at })
    from = end
  }
  if (from < text.length || !out.length) out.push(text.slice(from))
  return out
}
