// Which of a video's two files is watched (docs/PLAZA_VIDEO_DESIGN.md §9):
// what the reader picked, kept on this device, or "auto", by the network.
import { ref } from 'vue'
import { smallFor, type Net } from './watch'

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

// a video that stopped twice: the next ones begin small too, for ten minutes
let slowTill = 0
export const stalled = () => { slowTill = Date.now() + 600_000 }
export function autoSmall(bytes: number, secs: number): boolean {
  return Date.now() < slowTill || smallFor((navigator as Navigator & { connection?: Net }).connection, bytes, secs)
}
