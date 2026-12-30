// Which of a video's two files is watched (docs/PLAZA_VIDEO_DESIGN.md §9):
// what the reader picked, kept on this device, or "auto", by the network.
import { ref } from 'vue'
import { startFor, type Net, type Start } from './watch'

export type Quality = 'auto' | 'full' | 'small'
const KEY = 'video-quality'
const read = (): Quality => {
  try { const q = localStorage.getItem(KEY); return q === 'full' || q === 'small' ? q : 'auto' } catch { return 'auto' }
}
export const quality = ref<Quality>(read())
export function pickQuality(q: Quality) {
  quality.value = q
  try { localStorage.setItem(KEY, q) } catch { /* not allowed: for this visit */ }
}

// a video that stopped twice: the next ones begin small too, for ten minutes;
// one begun small that played well: the next ones begin full, as long
let slowTill = 0, fastTill = 0
export const stalled = () => { slowTill = Date.now() + 600_000; fastTill = 0 }
export const carried = () => { fastTill = Date.now() + 600_000 }
export function autoStart(bytes: number, secs: number): Start {
  if (Date.now() < slowTill) return 'small'
  const s = startFor((navigator as Navigator & { connection?: Net }).connection, bytes, secs)
  return s === 'try' && Date.now() < fastTill ? 'full' : s
}
