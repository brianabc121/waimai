// A long video on its way (docs/PLAZA_VIDEO_DESIGN.md §6): it belongs to the
// site rather than to the page it was picked on, so that a store goes on
// taking orders while it is made and sent. What the server has is the truth:
// the pieces it says it has are never made or sent again.
//
// newSender makes one: the post's video (send.ts) is one, and each video
// sent into a chat is another (chatSend.ts, docs/CHAT_VIDEO_DESIGN.md §6).
// Only one of them is made at a time on a phone; the chat's queue sees to it.
import { reactive } from 'vue'
import { ApiError, apiScope, del, get, post } from '../api'
import { sendFile, uploadImage } from '../directUpload'
import type { PostMedia } from '../posts'
import { knownSecs } from '../mediaTime'
import { dropKept, kept, keptName, openDesk, sweep, type Desk } from './desk'
import { asIs, best, bytesOf, here, left, makeOf, outSize, partsOf, rawSecs, secsOf, segOf, whole, type Cut, type Info, type Make, type Room, type Route, type Way } from './plan'

// look: reading the file; cut: longer than may be sent, a part has to be
// chosen; try: trying this phone; ask: the file itself has to be sent, which
// costs data (or another one is still on its way: busy); wait: a chat's, its
// turn has not come yet; run: made and sent; left: begun earlier, the file
// is needed again; sent: all there, the server makes it; ready; failed.
export type Step = '' | 'look' | 'cut' | 'try' | 'ask' | 'busy' | 'wait' | 'run' | 'left' | 'sent' | 'ready' | 'failed'
export interface Cover { at: number; url: string; saved: string }
export interface Candidate { at: number; url: string }

const blank = () => ({
  // plaza: the city a customer writes in, whose country may take no videos
  step: '' as Step, base: '', plaza: 0, room: null as Room | null, name: '', size: 0, info: null as Info | null, cut: { start: 0, end: 0 } as Cut,
  make: null as Make | null, route: 'local' as Route, id: 0, parts: 0, got: [] as number[], error: '', details: null as any, why: '',
  // the seconds made and sent, how fast, and what is known of the net
  made: 0, sent: 0, x: 0, bps: 0, paused: false, hold: false, off: false,
  covers: null as Candidate[] | null, cover: null as Cover | null,
  way: null as Way | null, plain: null as PostMedia | null, used: false, wrong: false, at: '',
  // a chat's: "send" was pressed; before it, only what is sure to be wanted happens
  asked: false,
})
// where a customer's videos go; a store's go to /merchant/branches/7
export const PERSON = '/customer'
export type Job = ReturnType<typeof blank>

export const working = (j: Job) => ['look', 'try', 'run'].includes(j.step)
export const onItsWay = (j: Job) => !!j.step && !['ready', 'failed'].includes(j.step)
export const outOf = (j: Job) => j.make ? { w: j.make.w, h: j.make.h } : outSize(j.info?.w ?? 0, j.info?.h ?? 0, j.room?.side ?? 720)
// what goes over the net: the file itself, or what is made of it
export const toSend = (j: Job) => j.route === 'local' && j.make ? bytesOf(j.make, secsOf(j.cut)) : j.size
export const mediaOf = (j: Job): PostMedia => j.plain ? { ...j.plain, poster: j.cover?.saved || j.plain.poster }
  : { t: 'video', url: '', video: j.id, poster: j.cover?.saved || undefined, ...outOf(j), secs: Math.round(secsOf(j.cut)) }
export const askedSecs = (j: Job) => rawSecs(j.size)
export function toGo(j: Job): number {
  const all = secsOf(j.cut), rate = all ? toSend(j) / all : 0
  return left(j.route === 'local' ? all - j.made : 0, j.x, (all - j.sent) * rate, j.bps || 1e6)
}

const wait = (ms: number) => new Promise<void>(done => setTimeout(done, ms))
class Over extends Error {}
class CannotMake extends Error {}
const WAITING_MOST = 3 // pieces kept in memory when the browser keeps no files
const AGAIN = [1, 3, 10, 30]
const PLAIN_MAX = 20 * 1024 * 1024
const bareInfo: Info = { secs: 0, w: 0, h: 0, rot: 0, codec: '', audio: '', fps: 0, hdr: false, mp4: false, can: false, size: 0, print: '' }
const sourceOf = (i: Info, name: string) => ({ name, size: i.size, secs: i.secs, w: i.w, h: i.h, codec: i.codec, audio: i.audio, fps: i.fps, hdr: i.hdr, print: i.print })

// The phone's own word for the net it is on; an iPhone does not tell.
type Net = EventTarget & { type?: string }
export const net = () => (navigator as unknown as { connection?: Net }).connection
export const onCellular = () => net()?.type === 'cellular'

// some networks cannot reach the store's own address: after two misses
// there, through our server, for every video of this page
let around = false
let reached = false
// the videos on their way here, whose pieces this browser keeps
const alive = new Set<number>()

export interface SenderOpts {
  // a chat's video (docs/CHAT_VIDEO_DESIGN.md §6): more of what it is begun
  // with (its message's id, what it quotes); its turn, which comes once the
  // one before it is all sent; whether the one the server says is on its
  // way may be given up for it (picked and never sent)
  chat?: { more: () => Record<string, unknown>; turn: () => Promise<void>; replaces: (w: Way) => boolean }
}
export type Sender = ReturnType<typeof newSender>

export function newSender(o: SenderOpts = {}) {
  const job = reactive(blank())
  const chat = !!o.chat
  let file: File | null = null, look: Desk | null = null, maker: Desk | null = null
  let run = 0 // the number of this go; an older one that wakes up stops
  let flying = new Map<number, { n: number; at: number; stop: () => void }>()
  const ready = new Map<number, Blob>()
  let bells: (() => void)[] = []
  const bell = () => { const b = bells; bells = []; b.forEach(f => f()) }
  const nextBell = (ms = 1000) => new Promise<void>(done => { bells.push(done); setTimeout(done, ms) })
  const mine = (me: number) => { if (me !== run) throw new Over() }
  // back in front: what waits looks again at once
  if (typeof document !== 'undefined') document.addEventListener('visibilitychange', bell)

  // ---- beginning and ending ----
  function stopAll() {
    run++
    look?.end(); maker?.end(); look = maker = null
    for (const f of flying.values()) f.stop()
    flying = new Map(); ready.clear(); speed = []
    bell()
  }
  function clear() {
    stopAll()
    for (const c of job.covers ?? []) URL.revokeObjectURL(c.url)
    if (job.cover?.url.startsWith('blob:')) URL.revokeObjectURL(job.cover.url)
    alive.delete(job.id)
    file = null
    Object.assign(job, blank())
  }
  async function drop() {
    const { base, id, parts, plain } = job
    clear()
    if (!id || plain) return
    await del(`${base}/videos/${id}`).catch(() => {})
    for (let n = 1; n <= parts; n++) await dropKept(id, n)
  }
  function fail(code: string, details: any = null) {
    stopAll()
    Object.assign(job, { step: 'failed', error: code, details })
  }
  const failBy = (e: unknown) => e instanceof ApiError ? fail(e.code, e.details) : fail('OTHER')

  // pick begins with a file; base is /merchant/branches/7, or /customer, or
  // a chat's own address.
  async function pick(base: string, f: File, room: Room, plaza = 0) {
    clear()
    const me = run
    file = f
    Object.assign(job, { base, plaza, room, name: f.name, size: f.size, step: 'look' })
    let i: Info
    try {
      look = openDesk()
      i = await look.ask('open', { file: f })
    } catch {
      i = { ...bareInfo, size: f.size }
    }
    if (me !== run) return
    if (!i.secs) Object.assign(i, await bare(f)) // what the browser's own player says of it
    if (me !== run) return
    job.info = i
    if (!i.secs || !i.print) return fail('BAD')
    if (i.secs < 1) return fail('VIDEO_SHORT')
    const most = room.on ? Math.min(room.max_secs, room.left_secs) : room.plain_secs
    if (room.on && (room.left_day <= 0 || room.left_secs < 1)) return fail('VIDEO_DAY', { what: room.left_day <= 0 ? 'count' : 'mins', limit: room.left_day <= 0 ? room.day : room.day_secs / 60 })
    job.cut = { start: 0, end: Math.min(i.secs, most) }
    if (i.secs > most + 0.5) { job.step = 'cut'; void looks(me); return }
    await choose(me)
  }

  // oncemore: what the server did not take before the first piece, asked again
  // (the community rules agreed to meanwhile).
  const oncemore = () => { if (job.step === 'failed' && !job.id) void cutTo(job.cut) }

  // cutTo keeps a part of the file; what was sent of another part is given up.
  async function cutTo(c: Cut) {
    if (!file || !job.info) return
    const again = !!job.id
    stopAll()
    const me = run
    const { base, plaza, room, name, size, info, cover, covers, asked } = job
    Object.assign(job, blank(), { base, plaza, room, name, size, info, covers, cover, cut: c, step: 'try', asked })
    look = openDesk()
    await look.ask('open', { file }).catch(() => null)
    if (me !== run) return
    if (cover && (cover.at < c.start || cover.at > c.end)) { job.cover = null; job.covers = null }
    await choose(me, again)
  }

  // choose the way it goes (§6.2).
  async function choose(me: number, replace = false) {
    const i = job.info!, room = job.room!
    job.make = makeOf(i, room)
    if (!room.on) return plainly(me)
    if (asIs(i, job.cut, room)) { void looks(me); return begin(me, 'copy', replace) }
    job.step = 'try'
    const secs = secsOf(job.cut)
    const r = await look!.ask('try', { ...job.make, at: job.cut.start + Math.max(0, secs / 2 - 1.5), secs: Math.min(3, secs) }).catch(e => ({ ok: false, x: 0, frames: 0, ms: 0, why: String(e?.message ?? e) }))
    if (me !== run) return
    void looks(me)
    job.x = r.x; job.why = r.why
    if (r.ok && here(r.x, secs, i.size, room)) return begin(me, 'local', replace)
    if (i.size > room.raw_bytes) return fail('CANNOT', { gb: Math.round(room.raw_bytes / 2 ** 30) })
    // the file itself: only once the person says so, because of what it costs
    Object.assign(job, { route: 'raw', step: 'ask', details: { replace } })
  }
  const sendRaw = () => { if (job.step === 'ask') void begin(run, 'raw', !!job.details?.replace) }

  async function begin(me: number, route: Route, replace: boolean) {
    const i = job.info!, room = job.room!
    try {
      if (job.id) { // begun already: the file after all, with the same number
        const w = await post<Way>(`${job.base}/videos/${job.id}/raw`)
        if (me === run) take(w)
      } else {
        if (o.chat) {
          // a chat's waits for the one before it to be all sent
          const step = job.step
          job.step = 'wait'
          await o.chat.turn()
          mine(me)
          job.step = step
          if (room.open && o.chat.replaces(room.open)) replace = true
        }
        const w = await post<Way>(`${job.base}/videos`, { route, source: sourceOf(i, job.name), ...job.cut, parts: partsOf(route, i.size, secsOf(job.cut), room), replace, plaza_id: job.plaza || undefined, ...o.chat?.more() })
        if (me !== run) return
        take(w)
      }
    } catch (e) {
      if (e instanceof Over || me !== run) return
      if (e instanceof ApiError && e.code === 'VIDEO_BUSY') { Object.assign(job, { step: 'busy', route, details: e.details }); return }
      return failBy(e)
    }
    if (me === run) void go(me)
  }
  // the one still on its way gives way to this one
  const takeOver = () => { if (job.step === 'busy') void begin(run, job.route, true) }

  function take(w: Way) {
    Object.assign(job, { id: w.id, route: w.route, parts: w.parts, got: [...w.got], at: w.at, details: null, error: '' })
    alive.add(w.id)
    count()
    void sweep(...alive)
    // "send" pressed before the server knew of it
    if (chat && job.asked && !w.chat?.asked) asked()
  }

  // ---- made and sent ----
  const lengthOf = (n: number) => {
    if (job.route === 'local') return secsOf(segOf(n, job.cut, job.room!.seg_secs))
    const b = n === job.parts ? job.size - (n - 1) * job.room!.slice_bytes : job.room!.slice_bytes
    return b / job.size * secsOf(job.cut)
  }
  const madeOnes = new Set<number>()
  function count(now = 0) {
    let sent = 0, made = now
    for (let n = 1; n <= job.parts; n++) {
      const long = lengthOf(n), f = flying.get(n)
      if (job.got.includes(n)) { sent += long; made += long } else {
        if (f) sent += long * f.at / f.n
        if (madeOnes.has(n)) made += long
      }
    }
    job.sent = sent
    job.made = job.route === 'local' ? Math.max(sent, made) : sent
  }
  // how fast it goes over the net, over the last ten seconds
  let speed: { at: number; n: number }[] = []
  function ran(n: number) {
    const now = Date.now()
    speed.push({ at: now, n })
    while (speed.length && now - speed[0].at > 10000) speed.shift()
    const over = now - speed[0].at
    if (over > 1500) job.bps = speed.reduce((s, x) => s + x.n, 0) * 1000 / over
  }

  async function go(me: number) {
    job.step = 'run'; job.error = ''; madeOnes.clear(); speed = []
    const missing = () => Array.from({ length: job.parts }, (_, i) => i + 1).filter(n => !job.got.includes(n))
    try {
      if (job.route === 'local') {
        // pieces made before the page was closed
        for (const n of missing()) {
          const f = await kept(job.id, n)
          mine(me)
          if (f?.size) { ready.set(n, f); madeOnes.add(n) }
        }
        count()
      }
      let broken: unknown = null
      const making = job.route === 'local' ? makeAll(me, missing().filter(n => !ready.has(n))).catch(e => { broken = e; bell() }) : Promise.resolve()
      const todo = missing(), taken = new Set<number>()
      const next = async (): Promise<[number, Blob] | null> => {
        for (;;) {
          mine(me)
          if (broken) throw broken
          const n = todo.find(x => !taken.has(x) && (job.route !== 'local' || ready.has(x)))
          if (n) {
            taken.add(n)
            return [n, job.route === 'local' ? ready.get(n)! : file!.slice((n - 1) * job.room!.slice_bytes, Math.min(job.size, n * job.room!.slice_bytes))]
          }
          if (taken.size === todo.length) return null
          await nextBell()
        }
      }
      const lane = async () => {
        for (let p = await next(); p; p = await next()) {
          await sendPart(me, p[0], p[1])
          ready.delete(p[0]); void dropKept(job.id, p[0])
          bell()
        }
      }
      await Promise.all([lane(), lane()])
      await making
      mine(me)
      // a chat's goes once "send" is pressed
      while (chat && !job.asked) { await nextBell(60000); mine(me) }
      await finish(me)
    } catch (e) {
      if (e instanceof Over || me !== run) return
      if (e instanceof CannotMake) {
        // this phone gave up on it half way: the file itself, from its start
        if (job.size <= job.room!.raw_bytes) { stopAll(); Object.assign(job, { step: 'ask', route: 'raw', why: e.message, details: null, got: [], made: 0, sent: 0 }); return }
        return fail('CANNOT', { gb: Math.round(job.room!.raw_bytes / 2 ** 30) })
      }
      failBy(e)
    }
  }

  async function makeAll(me: number, list: number[]) {
    let side = job.room!.side, make = job.make!, lost = 0
    for (const n of list) {
      for (let tries = 0; ;) {
        await gate(me, false)
        while ([...ready.values()].filter(b => !(b instanceof File)).length >= WAITING_MOST) { await nextBell(); mine(me) }
        const c = segOf(n, job.cut, job.room!.seg_secs), before = Date.now()
        try {
          if (!maker) { maker = openDesk(); await maker.ask('open', { file: file! }) }
          const desk = maker
          // an iPhone stops the worker while the browser is away, and may not wake it
          const dog = setInterval(() => { if (document.visibilityState === 'visible' && !job.paused && Date.now() - desk.heard() > 45000) desk.end('quiet') }, 5000)
          const r = await desk.ask('seg', { ...make, ...c, keep: keptName(job.id, n) }, at => { count(at); bell() }).finally(() => clearInterval(dog))
          mine(me)
          const blob = r.blob ?? await kept(job.id, n)
          if (!blob) throw new Error('kept nowhere')
          if (blob.size > job.room!.seg_bytes) { make = { ...make, kbps: Math.round(make.kbps * 0.6) }; throw new Error('too large') }
          ready.set(n, blob); madeOnes.add(n)
          const x = secsOf(c) / Math.max(0.001, (Date.now() - before) / 1000)
          job.x = job.x ? job.x * 0.6 + x * 0.4 : x
          count(); bell()
          break
        } catch (e) {
          mine(me)
          maker?.end(); maker = null
          lost++
          // once more as it was, then smaller, then not on this phone
          if (++tries >= 3 || lost > 12) throw new CannotMake(String((e as Error)?.message ?? e))
          if (tries === 2 && side > 540) { side = 540; make = makeOf(job.info!, job.room!, 540) }
          await wait(500)
        }
      }
    }
    maker?.end(); maker = null
  }

  // gate waits while it is paused or (for sending) kept for the Wi-Fi.
  async function gate(me: number, sending = true) {
    while (job.paused || (sending && job.hold)) { mine(me); await nextBell(60000) }
    mine(me)
  }
  function pause(on: boolean) {
    job.paused = on
    void maker?.ask('hold', { on }).catch(() => {})
    if (on) for (const f of flying.values()) f.stop()
    bell()
  }
  function holdForWifi(on: boolean) {
    job.hold = on
    if (on) for (const f of flying.values()) f.stop()
    bell()
  }

  async function sendPart(me: number, n: number, blob: Blob) {
    const at = `${job.base}/videos/${job.id}/parts`
    for (let i = 0, missed = 0; ; i++) {
      await gate(me)
      let direct = false
      try {
        const tk = (await post<{ parts: { n: number; done?: boolean; mode: string; url?: string; headers?: Record<string, string> }[] }>(at, { parts: [{ n, size: blob.size }] })).parts[0]
        mine(me)
        if (!tk.done) {
          direct = tk.mode === 'direct' && !!tk.url && !around
          if (direct) {
            await fly(n, tk.url!, tk.headers ?? {}, blob)
            reached = true
            mine(me)
            await post(`${at}/${n}/done`)
          } else await fly(n, `/api/v1${at}/${n}`, { 'X-Requested-With': 'waimai-web', 'X-Session': apiScope.admin ? 'admin' : 'staff', 'Content-Type': 'application/octet-stream' }, blob)
        }
        mine(me)
        job.off = false
        if (!job.got.includes(n)) job.got.push(n)
        flying.delete(n); count()
        return
      } catch (e) {
        flying.delete(n)
        mine(me)
        if (job.paused || job.hold) { i = -1; count(); continue }
        if (e instanceof ApiError && e.status >= 400 && e.status < 500 && ![408, 429].includes(e.status) && e.code !== 'UPLOAD_MISSING') throw e
        if (direct && !reached && navigator.onLine !== false && ++missed >= 2) around = true
        if (i >= 1 || navigator.onLine === false) job.off = true
        count()
        await nextTry(AGAIN[Math.min(i, AGAIN.length - 1)] * 1000)
      }
    }
  }

  // fly sends the bytes and says how far they are; nothing moving for a minute
  // is a lost connection.
  function fly(n: number, url: string, headers: Record<string, string>, blob: Blob): Promise<void> {
    return new Promise((yes, no) => {
      const x = new XMLHttpRequest()
      const f = { n: blob.size, at: 0, stop: () => x.abort() }
      let moved = Date.now()
      const dog = setInterval(() => { if (Date.now() - moved > 60000) x.abort() }, 5000)
      const end = (e?: Error) => { clearInterval(dog); if (e) no(e); else yes() }
      flying.set(n, f)
      x.open('PUT', url)
      for (const [k, v] of Object.entries(headers)) x.setRequestHeader(k, v)
      x.upload.onprogress = e => { moved = Date.now(); ran(e.loaded - f.at); f.at = e.loaded; count() }
      x.onload = () => {
        if (x.status >= 200 && x.status < 300) return end()
        let err: any = null
        try { err = JSON.parse(x.responseText).error } catch { /* the store answers in XML */ }
        // a refusal of the store is about the address (too old) or its own
        // trouble: asked for again. Ours are said.
        end(err?.code ? new ApiError(x.status, err.code, err.message, err.details) : new Error('store ' + x.status))
      }
      x.onerror = () => end(new Error('net'))
      x.onabort = () => end(new Error('stopped'))
      x.send(blob)
    })
  }

  async function finish(me: number) {
    for (let i = 0; ; i++) {
      try {
        const w = await post<Way>(`${job.base}/videos/${job.id}/finish`, { client: { x: Math.round(job.x * 100) / 100, mbps: Math.round(job.bps * 8 / 1e4) / 100, around } })
        if (me !== run) return
        if (!looking) lookedAll() // a short one is sent before its cover is found
        Object.assign(job, { step: 'sent', way: w, off: false })
        void follow(me)
        return
      } catch (e) {
        mine(me)
        if (e instanceof ApiError && e.code === 'VIDEO_MISSING') {
          // the server counts fewer than we do: those again
          const gone = (e.details?.missing ?? []) as number[]
          if (i < 3 && gone.length) { job.got = job.got.filter(n => !gone.includes(n)); count(); void go(me); return }
        }
        if (e instanceof ApiError && e.status >= 400 && e.status < 500) throw e
        job.off = true
        await nextTry(AGAIN[Math.min(i, AGAIN.length - 1)] * 1000)
        mine(me)
      }
    }
  }

  // send: a chat's "send" pressed. The server hears it at once, so that it
  // goes into the chat by itself once the last piece is there, even if this
  // page is closed by then; the file itself, when that was what was asked.
  function send() {
    if (!chat || job.asked) return
    job.asked = true
    bell()
    if (job.step === 'ask') sendRaw()
    else if (job.id) asked()
  }
  const asked = () => void post(`${job.base}/videos/${job.id}/finish`, {}).catch(() => { /* the end of go says it again */ })

  // follow asks how far the server is, less and less often.
  async function follow(me: number) {
    for (let ms = 2000; me === run; ms = Math.min(ms * 1.4, 20000)) {
      await wait(ms)
      if (me !== run) return
      if (document.visibilityState === 'hidden') continue
      const w = await get<Way>(`${job.base}/videos/${job.id}`).catch(() => null)
      if (me !== run || !w) continue
      job.way = w
      if (w.state === 'ready') { job.step = 'ready'; alive.delete(job.id); return }
      if (w.state === 'failed') { Object.assign(job, { step: 'failed', error: 'WAY_' + (w.error || 'server') }); alive.delete(job.id); return }
    }
  }

  // ---- where files do not go to an object store: a minute at most, through
  // the server as before (§7.4), made to the same standard first. A chat's
  // goes the same way as the others, in one piece ----
  async function plainly(me: number) {
    const f = file!, i = job.info!, at = `${job.base}/post-videos`
    try {
      let body: Blob = f
      if (!(i.mp4 && i.codec === 'avc' && i.size <= PLAIN_MAX && whole(i, job.cut))) {
        job.step = 'try'
        const r = await look!.ask('try', { ...job.make!, at: job.cut.start, secs: Math.min(1, secsOf(job.cut)) }).catch(() => null)
        mine(me)
        if (r?.ok) {
          job.step = 'run'; job.route = 'local'; job.x = r.x
          const all = secsOf(job.cut), make = { ...job.make!, kbps: Math.min(job.make!.kbps, Math.floor(PLAIN_MAX * 8 / 1000 / all * 0.85) - 128) }
          body = (await look!.ask('seg', { ...make, ...job.cut }, s => { job.made = s })).blob!
          mine(me)
          job.made = all
        } else if (i.size > PLAIN_MAX || !whole(i, job.cut)) return fail('CANNOT', { gb: 0 })
      }
      if (body.size > PLAIN_MAX) return fail('CANNOT', { gb: 0 })
      const looked = looks(me)
      job.step = 'run'
      const m = await sendFile<{ id: number; url: string; poster_url?: string }>(at, 'media', body)
      mine(me)
      job.plain = { t: 'video', url: m.url, poster: m.poster_url || undefined, media: m.id, ...outOf(job), secs: Math.round(secsOf(job.cut)) }
      job.sent = job.made = secsOf(job.cut)
      // its cover with it: nothing on the server draws one for it later
      await Promise.race([looked.then(() => saveCover(me)), wait(8000)])
      mine(me)
      job.step = 'ready'
    } catch (e) { if (!(e instanceof Over) && me === run) failBy(e) }
  }

  // ---- the cover ----
  // a chat's is the server's, from a clear frame: this one only shows it on
  // its way (docs/CHAT_VIDEO_DESIGN.md §5)
  let lookingAt = 0, looking = 0
  const lookedAll = () => { look?.end(); look = null }
  async function looks(me: number) {
    looking++
    try { await (chat ? firstFrame(me) : findCover(me)) } finally {
      looking--
      if (me === run && !looking && ['sent', 'ready'].includes(job.step)) lookedAll()
    }
  }
  async function firstFrame(me: number) {
    if (job.cover) return
    if (!job.info?.can || !look) { void fromPlayer(me); return }
    const b = await look.ask('frame', { at: job.cut.start + Math.min(1, secsOf(job.cut) / 2), side: 240 }).catch(() => null)
    if (b && me === run && !job.cover) job.cover = { at: -1, url: URL.createObjectURL(b), saved: '' }
  }
  async function findCover(me: number) {
    if (job.covers || !job.info?.can || !look) { if (!job.cover) void fromPlayer(me); return }
    const n = ++lookingAt, long = secsOf(job.cut), many = 16
    const list = await look.ask('stills', { times: Array.from({ length: many }, (_, i) => job.cut.start + long * (i + 0.5) / many), wide: 200 }).catch(() => [])
    if (me !== run || n !== lookingAt || !list.length) return
    job.covers = best(list, 8).map(s => ({ at: s.at, url: URL.createObjectURL(s.blob) }))
    if (!job.cover && job.covers.length) await coverAt(job.covers.reduce((a, b) => sharp(list, b.at) > sharp(list, a.at) ? b : a).at)
  }
  const sharp = (l: { at: number; sharp: number }[], at: number) => l.find(s => s.at === at)?.sharp ?? 0
  // a browser without what worker.ts needs still draws a frame off its player
  async function fromPlayer(me: number) {
    const b = file && await bare(file, job.cut.start + Math.min(0.5, secsOf(job.cut) / 2))
    if (me === run && b?.cover && !job.cover) await coverOf(b.cover, -1)
  }
  // strip is some small stills of the whole file, for choosing a part of it.
  async function strip(many: number): Promise<string[]> {
    const long = job.info?.secs ?? 0
    if (!file || !look || !job.info?.can) return []
    const list = await look.ask('stills', { times: Array.from({ length: many }, (_, i) => long * (i + 0.5) / many), wide: 96 }).catch(() => [])
    return list.map(s => URL.createObjectURL(s.blob))
  }
  const fileUrl = () => file ? URL.createObjectURL(file) : ''
  async function frameAt(at: number, side: number): Promise<Blob | null> {
    if (!file || !job.info?.can) return null
    if (!look) { look = openDesk(); await look.ask('open', { file }).catch(() => null) }
    return look.ask('frame', { at, side }).catch(() => null)
  }
  async function coverAt(at: number) {
    const me = run, b = await frameAt(at, 720)
    if (b && me === run) await coverOf(b, at)
  }
  async function coverOf(b: Blob, at: number) {
    if (job.cover?.url.startsWith('blob:')) URL.revokeObjectURL(job.cover.url)
    job.cover = { at, url: URL.createObjectURL(b), saved: '' }
    covering = b
    await saveCover(run)
  }
  let covering: Blob | null = null
  async function saveCover(me: number) {
    const b = covering, c = job.cover
    if (chat || !b || !c || (!job.room?.on && !job.plain)) return
    // without one the server takes a still of its own
    const url = job.plain
      ? await sendFile<{ poster_url?: string }>(`${job.base}/post-videos/${job.plain.media}/poster`, 'poster', b).then(m => m.poster_url ?? '').catch(() => '')
      : job.base === PERSON ? await sendFile<{ url: string }>(`${PERSON}/post-photos?${await sizeOf(b)}`, 'post_photo', b).then(p => p.url).catch(() => '')
        : await uploadImage(job.base, b).catch(() => '')
    if (me === run && job.cover?.url === c.url) job.cover.saved = url
  }

  // ---- going on with one begun earlier (§6.4) ----
  // adopt shows what the server says is still on its way, and sends what this
  // browser still has of it; the rest needs the file again. A chat's says
  // which of its videos: those of that chat that are not in it.
  async function adopt(base: string, room: Room, plaza = 0, w: Way | null | undefined = room.open) {
    if (job.step || !w || !w.mine) return
    Object.assign(job, blank(), { base, plaza, room, name: w.source.name ?? '', size: w.source.size, cut: { start: w.start, end: w.end }, step: 'left', used: !!w.post, asked: !!w.chat?.asked,
      make: makeOf({ ...bareInfo, ...w.source, w: w.source.w ?? 0, h: w.source.h ?? 0, fps: w.source.fps ?? 0, codec: w.source.codec ?? '', audio: w.source.audio ?? '', hdr: !!w.source.hdr }, room) })
    take(w)
    const me = run
    // a chat's that is all sent: the server makes it, or it did not go in
    if (w.state === 'failed') { Object.assign(job, { step: 'failed', error: 'WAY_' + (w.error || 'server'), way: w }); alive.delete(w.id); return }
    if (w.state !== 'uploading') { Object.assign(job, { step: 'sent', way: w }); void follow(me); return }
    if (w.route !== 'local') return
    try {
      for (let n = 1; n <= w.parts; n++) {
        if (job.got.includes(n)) continue
        const f = await kept(w.id, n)
        if (me !== run) return
        if (f?.size) { await sendPart(me, n, f); void dropKept(w.id, n) }
      }
      if (me === run && job.got.length === job.parts && (!chat || job.asked)) await finish(me)
    } catch { /* the file again brings it on */ }
  }

  // again: the same file picked once more goes on from the piece that is missing.
  async function again(f: File, print: string) {
    if (job.step !== 'left') return
    job.wrong = false
    stopAll()
    const me = run
    look = openDesk()
    const i = await look.ask('open', { file: f }).catch(() => null)
    if (me !== run) return
    if (!i || i.print !== print) { job.wrong = true; look?.end(); look = null; return }
    file = f
    job.info = i
    const room = job.room!
    job.make = makeOf(i, room)
    if (job.route === 'local') {
      job.step = 'try'
      const r = await look.ask('try', { ...job.make, at: job.cut.start, secs: 1 }).catch(() => null)
      if (me !== run) return
      if (!r?.ok) { // begun on another phone: this one sends the file
        if (i.size > room.raw_bytes) return fail('CANNOT', { gb: Math.round(room.raw_bytes / 2 ** 30) })
        Object.assign(job, { step: 'ask', route: 'raw', why: r?.why ?? '', details: null }); return
      }
      job.x = r.x
    }
    void looks(me)
    void go(me)
  }

  return {
    job, pick, oncemore, cutTo, sendRaw, takeOver, pause, holdForWifi, send, drop, clear, adopt, again,
    strip, fileUrl, frameAt, coverAt, coverOf,
  }
}

const nextTry = (ms: number) => new Promise<void>(done => {
  const on = () => { clearTimeout(timer); window.removeEventListener('online', on); done() }
  const timer = setTimeout(on, ms)
  window.addEventListener('online', on)
})

async function sizeOf(b: Blob) {
  const p = await createImageBitmap(b).catch(() => null)
  return `w=${p?.width ?? 0}&h=${p?.height ?? 0}`
}

// bare is what the browser's own player says of a file.
function bare(f: File, at = 0.5, ms = 8000): Promise<{ secs: number; w: number; h: number; cover: Blob | null }> {
  return new Promise(done => {
    const v = document.createElement('video'), url = URL.createObjectURL(f)
    let over = false
    const end = (cover: Blob | null) => {
      if (over) return
      over = true; clearTimeout(timer); URL.revokeObjectURL(url)
      done({ secs: knownSecs(v.duration), w: v.videoWidth, h: v.videoHeight, cover })
    }
    const timer = setTimeout(() => end(null), ms)
    v.muted = true; v.playsInline = true; v.preload = 'auto'
    v.onloadedmetadata = () => { v.currentTime = Math.min(at, (knownSecs(v.duration) || 1) / 2) }
    v.onseeked = () => {
      const c = document.createElement('canvas'), k = Math.min(1, 720 / Math.min(v.videoWidth || 1, v.videoHeight || 1))
      c.width = Math.round(v.videoWidth * k) || 1; c.height = Math.round(v.videoHeight * k) || 1
      try { c.getContext('2d')!.drawImage(v, 0, 0, c.width, c.height); c.toBlob(end, 'image/jpeg', 0.85) } catch { end(null) }
    }
    v.onerror = () => end(null)
    v.src = url
  })
}

// ---- while one goes on: the screen stays on, and leaving asks first ----
const jobs = new Set<Job>()
export const watchJob = (j: Job) => { jobs.add(j); return () => { jobs.delete(j) } }
let lock: { release: () => Promise<void> } | null = null
export async function awake() {
  const on = [...jobs].some(j => j.step === 'run' && !j.paused) && document.visibilityState === 'visible'
  if (!on) { void lock?.release().catch(() => {}); lock = null; return }
  if (lock) return
  try {
    const l = await (navigator as unknown as { wakeLock?: { request: (k: 'screen') => Promise<typeof lock & EventTarget> } }).wakeLock?.request('screen')
    lock = l ?? null
    l?.addEventListener('release', () => { lock = null })
  } catch { /* low battery, or not to be had */ }
}
const asks = (e: BeforeUnloadEvent) => { e.preventDefault(); e.returnValue = '' }
export function leaving() {
  if ([...jobs].some(j => j.step === 'run' || j.step === 'try')) window.addEventListener('beforeunload', asks); else window.removeEventListener('beforeunload', asks)
}
