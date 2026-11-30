// This device's chat preferences (docs/IM_UX_DESIGN.md §7.5): whether Enter
// sends, and whether a new message makes a sound while the page is open.
// They stay on the device, not the account: a laptop and a phone can differ.
import { ref } from 'vue'

function read(k: string, d: boolean): boolean {
  try { const v = localStorage.getItem(k); return v === null ? d : v === '1' } catch { return d }
}
function write(k: string, on: boolean) { try { localStorage.setItem(k, on ? '1' : '0') } catch { /* only a preference */ } }

export const enterSends = ref(read('ix-enter', true))
export const sounds = ref(read('ix-sound', true))
export function setEnterSends(on: boolean) { enterSends.value = on; write('ix-enter', on) }
export function setSounds(on: boolean) { sounds.value = on; write('ix-sound', on) }

// sendKey says whether a key in a message box sends: Enter, without Shift,
// not the Enter that picks a word in a Chinese input method (isComposing, or
// Safari's 229), and not when this device made Enter a new line
export function sendKey(e: KeyboardEvent): boolean {
  return e.key === 'Enter' && !e.shiftKey && !e.isComposing && e.keyCode !== 229 && enterSends.value
}

// ding is a soft two-note sound for a message that came while the page is
// in view (a hidden page has the push for that), at most every 2 seconds.
// Browsers play it only after the customer touched the page once.
let audio: AudioContext | null = null, last = 0
export function ding() {
  if (!sounds.value || document.visibilityState !== 'visible' || Date.now() - last < 2000) return
  last = Date.now()
  const w = window as Window & { __ixDings?: number; webkitAudioContext?: typeof AudioContext }
  w.__ixDings = (w.__ixDings ?? 0) + 1 // the browser tests count them
  try {
    const AC = window.AudioContext ?? w.webkitAudioContext
    if (!AC) return
    audio ??= new AC()
    if (audio.state === 'suspended') void audio.resume().catch(() => {})
    const t0 = audio.currentTime
    for (const [f, at] of [[880, 0], [1320, 0.09]]) {
      const o = audio.createOscillator(), g = audio.createGain()
      o.type = 'sine'; o.frequency.value = f
      g.gain.setValueAtTime(0.0001, t0 + at)
      g.gain.exponentialRampToValueAtTime(0.12, t0 + at + 0.015)
      g.gain.exponentialRampToValueAtTime(0.0001, t0 + at + 0.18)
      o.connect(g).connect(audio.destination)
      o.start(t0 + at); o.stop(t0 + at + 0.2)
    }
  } catch { /* no sound on this device */ }
}
