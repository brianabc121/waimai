// What is done with a video off the page's own thread, so that writing the
// post and taking orders go on while it is made (docs/PLAZA_VIDEO_DESIGN.md
// §6.3): reading what it is, taking stills, trying how fast this phone makes
// it, and making it a minute at a time. Asked and answered through desk.ts.
import {
  ALL_FORMATS, AudioSampleSink, AudioSampleSource, BlobSource, BufferTarget, canEncodeAudio, canEncodeVideo, EncodedAudioPacketSource, EncodedPacketSink,
  Input, Mp4OutputFormat, Output, VideoSample, VideoSampleSink, VideoSampleSource, type InputAudioTrack, type InputVideoTrack,
} from 'mediabunny'
import type { Info, Make, Still } from './plan'

export interface SegAsk extends Make { start: number; end: number; keep?: string; limit?: number }
export interface SegDone { size: number; secs: number; frames: number; ms: number; blob?: Blob; kept?: boolean }
export interface StillDone extends Still { blob: Blob }
export interface TryDone { ok: boolean; x: number; frames: number; ms: number; why: string }
export type Ask =
  | { do: 'open'; file: File } | { do: 'stills'; times: number[]; wide: number } | { do: 'frame'; at: number; side: number }
  | ({ do: 'seg' } & SegAsk) | ({ do: 'try' } & Make & { at: number; secs: number }) | { do: 'hold'; on: boolean }

const port = self as unknown as { postMessage: (m: unknown) => void; onmessage: ((e: MessageEvent) => void) | null }
let v: InputVideoTrack | null = null, a: InputAudioTrack | null = null
let info: Info | null = null

// The same file is told again by its size and its two ends.
async function printOf(f: Blob): Promise<string> {
  const end = 256 << 10
  const bytes = await new Blob([String(f.size), f.slice(0, end), f.slice(Math.max(0, f.size - end))]).arrayBuffer()
  return [...new Uint8Array(await crypto.subtle.digest('SHA-256', bytes))].slice(0, 16).map(b => b.toString(16).padStart(2, '0')).join('')
}

async function open(file: File): Promise<Info> {
  const print = await printOf(file)
  info = { secs: 0, w: 0, h: 0, rot: 0, codec: '', audio: '', fps: 0, hdr: false, mp4: false, can: false, size: file.size, print }
  v = a = null
  try {
    const input = new Input({ source: new BlobSource(file), formats: ALL_FORMATS })
    const track = await input.getPrimaryVideoTrack()
    if (!track) return info
    const sound = await input.getPrimaryAudioTrack()
    const rate = await track.computeFrameRateMetrics({ targetPacketCount: 240 }).catch(() => null)
    const mime = await input.getMimeType()
    info = {
      ...info, secs: await track.computeDuration(), w: await track.getDisplayWidth(), h: await track.getDisplayHeight(), rot: await track.getRotation(),
      codec: await track.getCodec() ?? (await track.getCodecParameterString().catch(() => '')) ?? '', audio: sound ? await sound.getCodec() ?? '?' : '',
      fps: Math.round((rate?.bestGuessFrameRate ?? 0) * 100) / 100, hdr: await track.hasHighDynamicRange(), mp4: /mp4|quicktime/.test(mime),
      can: typeof VideoDecoder !== 'undefined' && await track.canDecode(),
    }
    v = track; a = sound
  } catch { /* not a kind of file read here: the server looks at it */ }
  return info
}

// ---- stills ----
const small = new OffscreenCanvas(64, 36)
function measure(s: VideoSample): { light: number; sharp: number } {
  const g = small.getContext('2d', { willReadFrequently: true })!
  s.draw(g, 0, 0, 64, 36)
  const d = g.getImageData(0, 0, 64, 36).data
  let light = 0, sharp = 0, last = 0
  for (let i = 0; i < d.length; i += 4) {
    const y = d[i] * 0.3 + d[i + 1] * 0.59 + d[i + 2] * 0.11
    light += y
    if ((i / 4) % 64) sharp += Math.abs(y - last)
    last = y
  }
  return { light: light / (64 * 36), sharp: sharp / (64 * 36) }
}
async function jpeg(s: VideoSample, side: number, q: number): Promise<Blob> {
  const k = Math.min(1, side / Math.min(s.displayWidth, s.displayHeight))
  const c = new OffscreenCanvas(Math.max(1, Math.round(s.displayWidth * k)), Math.max(1, Math.round(s.displayHeight * k)))
  s.draw(c.getContext('2d', { alpha: false })!, 0, 0, c.width, c.height)
  return c.convertToBlob({ type: 'image/jpeg', quality: q })
}
async function stills(times: number[], wide: number): Promise<StillDone[]> {
  const out: StillDone[] = []
  if (!v || !info?.can) return out
  let i = 0
  for await (const s of new VideoSampleSink(v).samplesAtTimestamps(times)) {
    const at = times[i++]
    if (!s) continue
    out.push({ at, ...measure(s), blob: await jpeg(s, wide, 0.7) })
    s.close()
  }
  return out
}
async function frame(at: number, side: number): Promise<Blob | null> {
  const s = v && info?.can ? await new VideoSampleSink(v).getSample(at) : null
  if (!s) return null
  const b = await jpeg(s, side, 0.85)
  s.close()
  return b
}

// ---- making a piece ----
let going: (() => void) | null = null, held: Promise<void> | null = null
function hold(on: boolean) {
  if (on && !held) held = new Promise(done => { going = done })
  if (!on) { going?.(); held = going = null }
}

// The sound goes along as it is, by its own packets, none twice and none left
// out between two pieces; only what an MP4 cannot hold, or holds at the size
// of the picture, is made again. The server does the rest (long.go sound).
const PLAIN = ['aac', 'opus', 'mp3', 'ac3', 'eac3']
async function sound(out: Output, start: number, end: number): Promise<(() => Promise<void>) | null> {
  if (!a) return null
  const codec = await a.getCodec()
  if (codec && PLAIN.includes(codec)) {
    const sink = new EncodedPacketSink(a)
    let p = await sink.getPacket(start) ?? await sink.getFirstPacket()
    while (p && p.timestamp < start - 1e-6) p = await sink.getNextPacket(p)
    if (!p || p.timestamp >= end - 1e-6) return null
    const src = new EncodedAudioPacketSource(codec), decoderConfig = await a.getDecoderConfig() ?? undefined
    out.addAudioTrack(src)
    // the few thousandths before the first packet are none; a silence is kept
    const off = p.timestamp - start < 0.1 ? p.timestamp : start
    return async () => {
      for (let first = true; p && p.timestamp < end - 1e-6; first = false) {
        await src.add(p.clone({ timestamp: p.timestamp - off }), first ? { decoderConfig } : undefined)
        p = await sink.getNextPacket(p)
      }
      src.close()
    }
  }
  if (!await a.canDecode()) throw new Error('sound: ' + codec)
  const to = await canEncodeAudio('aac', { numberOfChannels: 2, sampleRate: 48000 }) ? 'aac' : 'opus'
  const src = new AudioSampleSource({ codec: to, bitrate: 128000, transform: { numberOfChannels: 2, sampleRate: 48000 } })
  out.addAudioTrack(src)
  const sink = new AudioSampleSink(a)
  return async () => {
    for await (const s of sink.samples(start, end)) {
      const at = s.timestamp - start
      if (at >= 0) { s.setTimestamp(at); await src.add(s) }
      s.close()
    }
    src.close()
  }
}

// seg makes one piece: from 0, its last frame lasting to its end, so that the
// pieces put one after the other are the video. limit: stop after so many ms
// (the try); keep: write it to this browser's own storage under that name.
async function seg(q: SegAsk, tell: (secs: number) => void): Promise<SegDone & { data?: ArrayBuffer }> {
  if (!v || !info) throw new Error('no file')
  const t0 = performance.now(), long = q.end - q.start, thin = info.fps > q.fps + 0.5
  const out = new Output({ format: new Mp4OutputFormat({ fastStart: 'in-memory' }), target: new BufferTarget() })
  const src = new VideoSampleSource({ codec: 'avc', bitrate: q.kbps * 1000, keyFrameInterval: 2 })
  out.addVideoTrack(src)
  const audio = q.limit ? null : await sound(out, q.start, q.end)
  await out.start()
  const c = new OffscreenCanvas(q.w, q.h), g = c.getContext('2d', { alpha: false })!
  let last: VideoSample | null = null, at = 0, slot = -1, frames = 0, said = 0, upTo = long
  const video = async () => {
    for await (const s of new VideoSampleSink(v!).samples(q.start, q.end)) {
      if (held) await held
      let t = last ? s.timestamp - q.start : 0
      if (thin) {
        const n = Math.floor(t * q.fps + 0.05)
        if (n <= slot) { s.close(); continue }
        slot = n; t = n / q.fps
      } else if (last && t - at < 0.4 / q.fps) { s.close(); continue }
      if (t > long - 0.002 && last) { s.close(); break }
      s.draw(g, 0, 0, q.w, q.h)
      s.close()
      const next = new VideoSample(c, { timestamp: t, duration: 1 / q.fps })
      if (last) { last.setDuration(t - at); await src.add(last); last.close() }
      last = next; at = t; frames++
      const now = performance.now()
      if (now - said > 400) { said = now; tell(t) }
      if (q.limit && now - t0 > q.limit) { upTo = Math.min(long, t + 1 / q.fps); break }
    }
    if (!last) throw new Error('no picture there')
    last.setDuration(Math.max(0.001, upTo - at))
    await src.add(last)
    last.close()
    src.close()
  }
  try {
    await Promise.all([video(), audio?.()])
    await out.finalize()
  } catch (e) {
    await out.cancel().catch(() => {})
    throw e
  }
  const data = out.target.buffer!
  return { size: data.byteLength, secs: upTo, frames, ms: performance.now() - t0, data }
}

// Written from here, because Safari lets a page write there only from a worker.
async function keepAs(name: string, data: ArrayBuffer): Promise<boolean> {
  try {
    const dir = await (await navigator.storage.getDirectory()).getDirectoryHandle(DIR, { create: true })
    const h = await dir.getFileHandle(name, { create: true }) as FileSystemFileHandle & {
      createSyncAccessHandle(): Promise<{ truncate(n: number): void; write(b: ArrayBuffer): number; flush(): void; close(): void }>
    }
    const w = await h.createSyncAccessHandle()
    try { w.truncate(0); if (w.write(data) !== data.byteLength) return false; w.flush() } finally { w.close() }
    return true
  } catch { return false } // a private window, or no room: it stays in memory
}
const DIR = 'post-videos'

// attempt makes some seconds of the middle and looks at what came out: some
// phones say they can and give green or black (§6.2 way 2).
async function attempt(q: Make & { at: number; secs: number }): Promise<TryDone> {
  const none = (why: string) => ({ ok: false, x: 0, frames: 0, ms: 0, why })
  if (!v || !info?.can) return none('decode')
  if (typeof VideoEncoder === 'undefined' || !await canEncodeVideo('avc', { width: q.w, height: q.h, bitrate: q.kbps * 1000 })) return none('encode')
  const r = await seg({ ...q, start: q.at, end: q.at + q.secs, limit: 6000 }, () => {})
  const back = await new Input({ source: new BlobSource(new Blob([r.data!])), formats: ALL_FORMATS }).getPrimaryVideoTrack()
  const mid = r.secs / 2
  const mine = back && await new VideoSampleSink(back).getSample(mid), was = await new VideoSampleSink(v).getSample(q.at + mid)
  if (!mine || !was) { mine?.close(); was?.close(); return none('back') }
  const px = (s: VideoSample) => {
    const g = small.getContext('2d', { willReadFrequently: true })!
    s.draw(g, 0, 0, 64, 36)
    s.close()
    return g.getImageData(0, 0, 64, 36).data
  }
  const one = px(mine), two = px(was)
  let far = 0
  for (let i = 0; i < one.length; i++) far += Math.abs(one[i] - two[i])
  far /= one.length * 0.75
  return { ok: far < 30, x: r.secs / (r.ms / 1000), frames: r.frames, ms: r.ms, why: far < 30 ? '' : 'colours ' + Math.round(far) }
}

port.onmessage = async ({ data: m }: MessageEvent<{ id: number } & Ask>) => {
  const say = (r: unknown) => port.postMessage({ id: m.id, r })
  try {
    switch (m.do) {
      case 'open': return say(await open(m.file))
      case 'stills': return say(await stills(m.times, m.wide))
      case 'frame': return say(await frame(m.at, m.side))
      case 'hold': hold(m.on); return say(true)
      case 'try': return say(await attempt(m))
      case 'seg': {
        const { data, ...r } = await seg(m, secs => port.postMessage({ id: m.id, at: secs }))
        if (m.keep && await keepAs(m.keep, data!)) return say({ ...r, kept: true })
        return say({ ...r, blob: new Blob([data!], { type: 'video/mp4' }) })
      }
    }
  } catch (e) {
    port.postMessage({ id: m.id, bad: String((e as Error)?.message || e) })
  }
}
