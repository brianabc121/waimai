// tones plays short notes on one shared AudioContext. A page open all day
// that made a new context for every chime ran into the browser's limit of
// live contexts and went silent until reloaded (review 5b80f72 F02-14).
// Browsers allow sound only after the first tap on the page.
let ctx: AudioContext | null = null

function audio(): AudioContext | null {
  try {
    const w = window as Window & { webkitAudioContext?: typeof AudioContext }
    const AC = window.AudioContext ?? w.webkitAudioContext
    if (!AC) return null
    ctx ??= new AC()
    return ctx
  } catch { return null }
}

// A note: its frequency, when it starts and how long it lasts (seconds), and
// how loud it starts (it fades out over its length).
export type Note = [freq: number, at: number, len: number, vol: number]

// A chime asked for while the context is still asleep (nobody has tapped the
// page yet) is not left scheduled on it: its clock stands still, so every
// chime of the morning would sound in one burst at the first tap (review
// 21f1e0c F12-4). The context is asked to wake, and the chime plays only if
// it wakes at once; later it is old news and is dropped.
const LATE_MS = 1500

// lastChime: when the page last asked for a chime (a new order, a message):
// the helper keeps quiet for a while after one (docs/HELPER_DESIGN.md ZS40)
export let lastChime = 0

export function tones(notes: Note[]) {
  lastChime = Date.now()
  const c = audio()
  if (!c) return
  if (c.state === 'running') { play(c, notes); return }
  const asked = Date.now()
  try {
    void c.resume().then(() => { if (c.state === 'running' && Date.now() - asked <= LATE_MS) play(c, notes) }, () => { /* still not allowed */ })
  } catch { /* no sound on this device */ }
}

function play(c: AudioContext, notes: Note[]) {
  try {
    const now = c.currentTime
    for (const [f, at, len, vol] of notes) {
      const o = c.createOscillator(), g = c.createGain()
      o.frequency.value = f; o.connect(g); g.connect(c.destination)
      g.gain.setValueAtTime(vol, now + at)
      g.gain.exponentialRampToValueAtTime(0.001, now + at + len - 0.05)
      o.start(now + at); o.stop(now + at + len)
    }
  } catch { /* no sound on this device */ }
}
