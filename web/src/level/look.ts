// How a level looks beside a name (docs/USER_LEVEL_DESIGN.md §9.4, DJ37):
// each level's colour and which levels put a ring around the picture
// (头像框), as the platform set them. Read once a page load, when the first
// badge shows; until then the platform's defaults. It names nobody: a
// person's level comes with the person (`lv`, 0: nothing to show).
import { reactive } from 'vue'
import { get } from '../api'

// the platform's defaults (internal/levels Default)
const COLORS = ['#8a8f98', '#3f8f5a', '#2a8584', '#3b6fb6', '#d79a2c', '#b0700e', '#c0392b', '#6d3a8c', '#2b2118']
const FRAMES = [6, 7, 8, 9]

interface Look { on: boolean; colors: string[]; frames: number[] }
const look = reactive<Look>({ on: false, colors: [], frames: FRAMES })
let asked = false

// needLook reads the look once; a page that failed to read it asks again
// with its next badge.
export function needLook() {
  if (asked) return
  asked = true
  get<Look>('/levels/look').then(v => {
    if (v.on) Object.assign(look, v)
  }).catch(() => { asked = false })
}

// levelsShown: the platform shows levels (its look said so); false until read
export const levelsShown = () => look.on

export const lvColor = (lv: number) => look.colors[lv - 1] || COLORS[Math.min(Math.max(lv, 1), COLORS.length) - 1]

// lvRing is the ring (头像框) around the round picture of someone whose
// level gives one: bind it as (one of) the picture's styles.
export function lvRing(lv?: number): Record<string, string> | undefined {
  if (!lv || lv < 1) return undefined
  needLook()
  return look.frames.includes(lv) ? { boxShadow: `0 0 0 1.5px #fff, 0 0 0 3.5px ${lvColor(lv)}` } : undefined
}
