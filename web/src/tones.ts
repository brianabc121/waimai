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
    if (ctx.state === 'suspended') void ctx.resume()
    return ctx
  } catch { return null }
}

// A note: its frequency, when it starts and how long it lasts (seconds), and
// how loud it starts (it fades out over its length).
export type Note = [freq: number, at: number, len: number, vol: number]

export function tones(notes: Note[]) {
  const c = audio()
  if (!c) return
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
