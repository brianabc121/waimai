// 电子秤 (docs/PARCEL_DESIGN.md §5.3, §19, 快递集运第四批): a shop scale on
// the computer's serial port (most come with a USB-to-serial cable), read in
// Chrome or Edge on a computer with Web Serial. A scale sends a line for each
// reading, in one of a few shapes:
//   ST,GS,+  2.345kg     (ST steady, US moving; GS gross, NT net)
//   US,NT,+0001.20 kg
//   W:  1250 g
//     2.50 KG            (nothing about steady)
//   +002.345             (no unit: kilograms)
// A reading counts when the scale says it is steady, or, from a scale that
// does not say, when the same weight came three times in a row.

export interface ScaleReading { g: number; steady: boolean | null }

const UNITS: Record<string, number> = { KG: 1000, G: 1, LB: 453.59237, OZ: 28.349523125 }

// parseScale reads one line from a scale: grams (rounded) and whether the
// scale says it is steady (null: it does not say). Not a reading: null.
export function parseScale(line: string): ScaleReading | null {
  const s = line.toUpperCase().replace(/\u0000/g, '')
  const all = [...s.matchAll(/([+-]?)\s*(\d+(?:\.\d+)?)\s*(KG|LB|OZ|G)?(?![A-Z])/g)]
  if (!all.length) return null
  // the weight is the last number; a unit after any of them wins
  const m = all.find(x => x[3]) ?? all[all.length - 1]
  const v = Number(m[2]) * UNITS[m[3] ?? 'KG']
  if (!Number.isFinite(v)) return null
  const g = Math.round(m[1] === '-' ? -v : v)
  const steady = /(^|[^A-Z])ST([^A-Z]|$)/.test(s) ? true : /(^|[^A-Z])US([^A-Z]|$)/.test(s) ? false : null
  return { g, steady }
}

// steadyWeights turns readings into the weights to use: a steady one above
// zero, or, when the scale does not say, the third same one in a row; the
// same weight again is not new until it changes.
export function steadyWeights(): (r: ScaleReading) => number | null {
  let last = NaN, same = 0, given = NaN
  return (r) => {
    same = r.g === last ? same + 1 : 1
    last = r.g
    const ok = r.steady === true || (r.steady === null && same >= 3)
    if (!ok || r.g <= 0) {
      if (r.g <= 0) given = NaN
      return null
    }
    if (r.g === given) return null
    given = r.g
    return r.g
  }
}

// lines splits what comes in on the port into lines.
export function lineSplitter(): (chunk: string) => string[] {
  let buf = ''
  return (chunk) => {
    buf += chunk
    const parts = buf.split(/\r\n|\r|\n/)
    buf = parts.pop() ?? ''
    if (buf.length > 200) buf = ''
    return parts.filter(p => p.trim())
  }
}

// ---- the port (Chrome, Edge on a computer) ----

interface SerialPortLike {
  open(o: { baudRate: number }): Promise<void>
  close(): Promise<void>
  readable: ReadableStream<Uint8Array> | null
}
interface SerialLike { requestPort(): Promise<SerialPortLike> }

export const scaleSupported = () => typeof navigator !== 'undefined' && 'serial' in navigator

const BAUD_KEY = 'parcel.scale.baud'
export const BAUDS = [1200, 2400, 4800, 9600, 19200] as const
export function scaleBaud(): number {
  try { const v = Number(localStorage.getItem(BAUD_KEY)); return (BAUDS as readonly number[]).includes(v) ? v : 9600 } catch { return 9600 }
}
export function setScaleBaud(v: number) { try { localStorage.setItem(BAUD_KEY, String(v)) } catch { /* only a convenience */ } }

// Scale is one scale on a port: connect asks the person to pick the port,
// then every reading goes to onReading and every steady weight to onWeight.
export class Scale {
  private port: SerialPortLike | null = null
  private reader: ReadableStreamDefaultReader<Uint8Array> | null = null
  // set by disconnect: the loop takes no new reader and closes the port itself
  // once its reader is let go (review 5b80f72 F04-6)
  private stopping = false
  private loop: Promise<void> | null = null
  private onReading: (r: ScaleReading) => void
  private onWeight: (g: number) => void
  private onGone: () => void
  constructor(onReading: (r: ScaleReading) => void, onWeight: (g: number) => void, onGone: () => void) {
    this.onReading = onReading; this.onWeight = onWeight; this.onGone = onGone
  }

  get connected() { return !!this.port && !this.stopping }

  async connect(baud = scaleBaud()) {
    const serial = (navigator as unknown as { serial: SerialLike }).serial
    const port = await serial.requestPort()
    await port.open({ baudRate: baud })
    this.port = port
    this.stopping = false
    this.loop = this.read()
  }

  private async read() {
    const split = lineSplitter(), weigh = steadyWeights(), text = new TextDecoder()
    try {
      while (!this.stopping && this.port?.readable) {
        const reader = this.port.readable.getReader()
        this.reader = reader
        try {
          for (;;) {
            const { value, done } = await reader.read()
            if (done || this.stopping) break
            for (const line of split(text.decode(value, { stream: true }))) {
              const r = parseScale(line)
              if (!r) continue
              this.onReading(r)
              const g = weigh(r)
              if (g != null) this.onWeight(g)
            }
          }
        } finally { reader.releaseLock() }
      }
    } catch { /* unplugged */ }
    const port = this.port
    this.port = null; this.reader = null
    // disconnected: the port is closed only now its reader is let go, so
    // the same port can be connected again
    if (this.stopping) { try { await port?.close() } catch { /* already gone */ } }
    this.onGone()
  }

  async disconnect() {
    if (!this.port) return
    this.stopping = true
    try { await this.reader?.cancel() } catch { /* already gone */ }
    await this.loop
  }
}
