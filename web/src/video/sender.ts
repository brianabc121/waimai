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
import { dropKept, kept, keptAs, openDesk, sweep, type Desk } from './desk'
import { asIs, best, bytesOf, here, left, makeOf, outSize, partsOf, rawSecs, secsOf, segOf, whole, type Cut, type Info, type Make, type Room, type Route, type Way } from './plan'
import { printOf } from './print'
import { newAwake, noUse, silent, type Lock } from './rules'
import type { TryDone } from './worker'

// look: reading the file; cut: longer than may be sent, a part has to be
// chosen; try: trying this phone; ask: the file itself has to be sent, which
// costs data (or another one is still on its way: busy); wait: a chat's, its
// turn has not come yet; run: made and sent; left: begun earlier, the file
// is needed again; sent: all there, the server makes it; ready; failed.
export type Step = '' | 'look' | 'cut' | 'try' | 'ask' | 'busy' | 'wait' | 'run' | 'left' | 'sent' | 'ready' | 'failed'
// mine: chosen rather than found; saving: on its way; bad: it did not get there
export interface Cover { at: number; url: string; saved: string; mine?: boolean; saving?: boolean; bad?: boolean }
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
  // a piece of it is being made on this phone now
  making: false,
  // pieces of it are still to be made here, and may be: also between two
  unmade: false,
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
export const SENT = 'CHAT_VIDEO_SENT' // it is in the chat: the server gives it up no more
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
// when the page was last seen again, for a worker the phone stopped meanwhile
let seenAt = 0
if (typeof document !== 'undefined') document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'visible') seenAt = Date.now() })

export interface SenderOpts {
  // a chat's video (docs/CHAT_VIDEO_DESIGN.md §6): more of what it is begun
  // with (its message's id, what it quotes); its turn, which comes once the
  // one before it is all sent; whether the one the server says is on its
  // way may be given up for it (picked and never sent); the one that was
  chat?: { more: () => Record<string, unknown>; turn: () => Promise<void>; replaces: (w: Way) => boolean; replaced: (id: number) => void
    // another chat's is being made on this phone now
    busy?: () => boolean }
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
  let lacked = 0 // how often the server counted fewer pieces than this page
  let stilled = false // not made for a moment: another one is tried
  let gaveUp: Promise<unknown> = Promise.resolve() // the one before, taken off the server
  // back in front: what waits looks again at once
  if (typeof document !== 'undefined') document.addEventListener('visibilitychange', bell)

  // ---- beginning and ending ----
  function stopAll() {
    run++
    // one that failed half way was "being made" for good, and every other
    // chat's video waited for it (review 1184f67 F20…-1)
    job.making = job.unmade = false
    look?.end(); maker?.end(); look = maker = null
    for (const f of flying.values()) f.stop()
    flying = new Map(); ready.clear(); speed = []
    lacked = 0
    bell()
  }
  function clear() {
    stopAll()
    for (const c of job.covers ?? []) URL.revokeObjectURL(c.url)
    if (job.cover?.url.startsWith('blob:')) URL.revokeObjectURL(job.cover.url)
    file = null
    Object.assign(job, blank())
  }
  // giveUp takes one off the server and its pieces out of this browser. It
  // answers what the server refuses it with; not reached, it is told again.
  async function giveUp(base: string, id: number, parts: number): Promise<string> {
    const once = async (): Promise<string | null> => {
      try { await del(`${base}/videos/${id}`); return '' } catch (e) { return e instanceof ApiError && noUse(e.status, e.code) ? e.code : null }
    }
    const no = await once()
    void (async () => {
      if (no === null) for (const s of AGAIN) { await wait(s * 1000); if (await once() !== null) break }
      if (no !== SENT) for (let n = 1; n <= parts; n++) await dropKept(id, n)
    })()
    return no ?? ''
  }
  // drop gives it up. A chat's that went into the chat meanwhile stays, and
  // the code says so (review d70f746 B49-11).
  async function drop(): Promise<string> {
    const { base, id, parts, plain } = job
    if (!id || plain) { clear(); return '' }
    if (!chat) {
      clear()
      gaveUp = giveUp(base, id, parts)
      await gaveUp
      return ''
    }
    stopAll()
    const me = run, no = await (gaveUp = giveUp(base, id, parts))
    if (me !== run) return ''
    if (no !== SENT) { clear(); return '' }
    job.step = 'sent'
    void follow(me)
    return SENT
  }
  function fail(code: string, details: any = null) {
    stopAll()
    Object.assign(job, { step: 'failed', error: code, details })
  }
  const failBy = (e: unknown) => e instanceof ApiError ? fail(e.code, e.details) : fail('OTHER')

  // ---- asking the worker ----
  // heed ends a worker that went silent under the page's eyes: what was
  // asked of it is refused with "quiet", and asked of another.
  function heed<T>(d: Desk, p: Promise<T>, still = () => false): Promise<T> {
    const dog = setInterval(() => { if (document.visibilityState === 'visible' && !still() && silent(Date.now(), d.heard(), seenAt)) d.end('quiet') }, 3000)
    return p.finally(() => clearInterval(dog))
  }
  const said = (e: unknown) => String((e as Error)?.message ?? e)
  // openLook reads a file in a new worker; null: this browser has none that
  // starts (the look asked after answers with a refusal, not with nothing).
  async function openLook(f: File): Promise<Info | null> {
    for (let i = 0; i < 3; i++) {
      look?.end()
      let d: Desk
      try { d = look = openDesk() } catch { look = null; return null }
      try { return await heed(d, d.ask('open', { file: f })) } catch (e) { if (look !== d || said(e) !== 'quiet') return null }
    }
    return null
  }
  // tryOut tries how this phone makes it (docs/PLAZA_VIDEO_DESIGN.md §6.2).
  async function tryOut(q: Make & { at: number; secs: number }): Promise<TryDone> {
    for (let i = 0; ; i++) {
      const d = look
      try {
        if (!d) throw new Error('no worker')
        return await heed(d, d.ask('try', q))
      } catch (e) {
        if (i || said(e) !== 'quiet' || look !== d || !file) return { ok: false, x: 0, frames: 0, ms: 0, why: said(e) }
        await openLook(file)
      }
    }
  }

  // pick begins with a file; base is /merchant/branches/7, or /customer, or
  // a chat's own address.
  async function pick(base: string, f: File, room: Room, plaza = 0) {
    clear()
    const me = run
    file = f
    Object.assign(job, { base, plaza, room, name: f.name, size: f.size, step: 'look' })
    const i = await openLook(f) ?? { ...bareInfo, size: f.size }
    if (me !== run) return
    if (!i.secs) { const { secs, w, h } = await bare(f); Object.assign(i, { secs, w, h }) } // what the browser's own player says of it
    if (me !== run) return
    if (!i.print) i.print = await printOf(f).catch(() => '')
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
    const { base, plaza, room, name, size, info, cover, covers, asked, hold, paused, id, parts, plain } = job
    stopAll()
    const me = run
    // the frames to choose from are of the part kept; a picture of one's own
    // (at -1) goes with any part (review d70f746 F22-15). One found off the
    // player says -1 too, and may be of what was cut away (review bea0966
    // F20…F13-2).
    for (const x of covers ?? []) URL.revokeObjectURL(x.url)
    const stays = !!cover && (cover.at < 0 ? !!cover.mine : cover.at >= c.start && cover.at <= c.end)
    if (cover && !stays) URL.revokeObjectURL(cover.url)
    // kept for the Wi-Fi or paused, so is this part of it (F22-6)
    Object.assign(job, blank(), { base, plaza, room, name, size, info, cover: stays ? cover : null, cut: c, step: 'try', asked, hold, paused })
    // it may be all there already, and is one of the day's: taken off the
    // server before the next is begun (F22-8)
    if (id && !plain) gaveUp = giveUp(base, id, parts)
    await openLook(file)
    if (me !== run) return
    await choose(me, !!id)
  }

  // choose the way it goes (§6.2).
  async function choose(me: number, replace = false) {
    const i = job.info!, room = job.room!
    job.make = makeOf(i, room)
    if (!room.on) return plainly(me)
    if (asIs(i, job.cut, room)) { void looks(me); return begin(me, 'copy', replace) }
    job.step = 'try'
    const secs = secsOf(job.cut)
    const r = await tryOut({ ...job.make, at: job.cut.start + Math.max(0, secs / 2 - 1.5), secs: Math.min(3, secs) })
    if (me !== run) return
    void looks(me)
    job.x = r.x; job.why = r.why
    if (r.ok && here(r.x, secs, i.size, room)) return begin(me, 'local', replace)
    if (i.size > room.raw_bytes) return fail('CANNOT', { gb: Math.round(room.raw_bytes / 2 ** 30) })
    // the file itself: only once the person says so, because of what it costs
    Object.assign(job, { route: 'raw', step: 'ask', details: { replace } })
  }
  // pressed twice, it is begun once: the button's step is over at once
  // (review d70f746 F22-7)
  function sendRaw() {
    if (job.step !== 'ask') return
    job.step = 'try'
    void begin(run, 'raw', !!job.details?.replace)
  }

  async function begin(me: number, route: Route, replace: boolean) {
    const i = job.info!, room = job.room!
    let old = replace ? job.details?.open?.id ?? 0 : 0
    try {
      await gaveUp
      mine(me)
      if (job.id) { // begun already: the file after all, with the same number
        const w = await post<Way>(`${job.base}/videos/${job.id}/raw`)
        if (me === run) take(w)
      } else {
        if (o.chat) {
          // a chat's waits for the one before it to be all sent
          job.step = 'wait'
          await o.chat.turn()
          mine(me)
          job.step = 'try'
          if (room.open && o.chat.replaces(room.open)) { replace = true; old ||= room.open.id }
        }
        const w = await post<Way>(`${job.base}/videos`, { route, source: sourceOf(i, job.name), ...job.cut, parts: partsOf(route, i.size, secsOf(job.cut), room), replace, plaza_id: job.plaza || undefined, ...o.chat?.more() })
        if (me !== run) return
        take(w)
        if (old && old !== w.id) o.chat?.replaced(old)
      }
    } catch (e) {
      if (e instanceof Over || me !== run) return
      if (e instanceof ApiError && e.code === 'VIDEO_BUSY') { Object.assign(job, { step: 'busy', route, details: e.details }); return }
      return failBy(e)
    }
    if (me === run) void go(me)
  }
  // the one still on its way gives way to this one
  function takeOver() {
    if (job.step !== 'busy') return
    job.step = 'try'
    void begin(run, job.route, true)
  }

  function take(w: Way) {
    Object.assign(job, { id: w.id, route: w.route, parts: w.parts, got: [...w.got], at: w.at, details: null, error: '' })
    count()
    void sweep()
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
          const f = await kept(job.id, n, job.room!.seg_bytes)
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
    job.unmade = list.length > 0
    for (const n of list) {
      for (let tries = 0; ;) {
        await gate(me, false)
        // as many as the phone keeps: no more until some are sent
        while ([...ready.values()].filter(b => !(b instanceof File)).length >= WAITING_MOST) { job.unmade = false; await nextBell(); mine(me) }
        job.unmade = true
        // a phone makes one at a time: one that went on after a pause or for
        // the Wi-Fi takes turns with the one begun meanwhile (F20…F13-7)
        while (o.chat?.busy?.()) { await nextBell(); await gate(me, false) }
        const c = segOf(n, job.cut, job.room!.seg_secs), before = Date.now()
        job.making = true
        try {
          if (!maker) { maker = openDesk(); await heed(maker, maker.ask('open', { file: file! })) }
          const desk = maker
          const r = await heed(desk, desk.ask('seg', { ...make, ...c, keep: { id: job.id, n } }, at => { count(at); bell() }), () => job.paused || stilled)
          mine(me)
          const blob = r.blob ?? (r.kept ? await keptAs(r.kept) : null)
          if (!blob) throw new Error('kept nowhere')
          if (blob.size > job.room!.seg_bytes) {
            // not left beside the smaller one: the page closed before that
            // went, this one was sent and refused (F20…F13-6)
            if (r.kept) await dropKept(job.id, n)
            mine(me)
            make = { ...make, kbps: Math.round(make.kbps * 0.6) }
            throw new Error('too large')
          }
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
        } finally { if (me === run) job.making = false }
      }
    }
    job.unmade = false
    maker?.end(); maker = null
  }

  // gate waits while it is paused or (for sending) kept for the Wi-Fi.
  async function gate(me: number, sending = true) {
    while (job.paused || (sending ? job.hold : stilled)) { mine(me); await nextBell(60000) }
    mine(me)
  }
  function pause(on: boolean) {
    job.paused = on
    void maker?.ask('hold', { on: on || stilled }).catch(() => {})
    if (on) for (const f of flying.values()) f.stop()
    bell()
  }
  // still: not made while another one is tried, so that the try says how fast
  // this phone is (review d70f746 F22-13); what is made goes on being sent
  function still(on: boolean) {
    stilled = on
    void maker?.ask('hold', { on: on || job.paused }).catch(() => {})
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
        if (e instanceof ApiError && e.code === 'VIDEO_STATE') {
          // it takes no more pieces: a chat's goes in by itself once the last
          // one is there, and the answer to that one may have been lost
          // (review d70f746 F22-1)
          const w = await get<Way>(`${job.base}/videos/${job.id}`).catch(() => null)
          mine(me)
          if (w && settled(w)) throw new Over()
          if (w) throw e
        } else if (e instanceof ApiError && noUse(e.status, e.code)) throw e
        if (direct && !reached && navigator.onLine !== false && ++missed >= 2) around = true
        if (i >= 1 || navigator.onLine === false) job.off = true
        count()
        await nextTry(AGAIN[Math.min(i, AGAIN.length - 1)] * 1000)
      }
    }
  }

  // settled shows one that the server says is all there, or over; false: it
  // is still being sent.
  function settled(w: Way): boolean {
    if (w.state === 'uploading') return false
    stopAll()
    Object.assign(job, { way: w, off: false })
    if (w.state === 'failed') Object.assign(job, { step: 'failed', error: 'WAY_' + (w.error || 'server') })
    else if (w.state === 'ready') job.step = 'ready'
    else { job.step = 'sent'; void follow(run) }
    return true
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
          // (three times at most: F22-28)
          if (lacked < 3 && gone.length) { lacked++; job.got = job.got.filter(n => !gone.includes(n)); count(); void go(me); return }
        }
        if (e instanceof ApiError && noUse(e.status, e.code)) throw e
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
      if (w.state === 'ready') { job.step = 'ready'; return }
      if (w.state === 'failed') { Object.assign(job, { step: 'failed', error: 'WAY_' + (w.error || 'server') }); return }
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
        const r = await tryOut({ ...job.make!, at: job.cut.start, secs: Math.min(1, secsOf(job.cut)) })
        mine(me)
        if (r.ok) {
          job.step = 'run'; job.route = 'local'; job.x = r.x
          const all = secsOf(job.cut), make = { ...job.make!, kbps: Math.min(job.make!.kbps, Math.floor(PLAIN_MAX * 8 / 1000 / all * 0.85) - 128) }
          const d = look!
          body = (await heed(d, d.ask('seg', { ...make, ...job.cut }, s => { job.made = s }))).blob!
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
    const b = await heed(look, look.ask('frame', { at: job.cut.start + Math.min(1, secsOf(job.cut) / 2), side: 240 })).catch(() => null)
    if (b && me === run && !job.cover) job.cover = { at: -1, url: URL.createObjectURL(b), saved: '' }
  }
  async function findCover(me: number) {
    if (job.covers || !job.info?.can || !look) { if (!job.cover) void fromPlayer(me); return }
    const n = ++lookingAt, long = secsOf(job.cut), many = 16
    const list = await heed(look, look.ask('stills', { times: Array.from({ length: many }, (_, i) => job.cut.start + long * (i + 0.5) / many), wide: 200 })).catch(() => [])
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
    const d = await looker()
    if (!d) return []
    const list = await heed(d, d.ask('stills', { times: Array.from({ length: many }, (_, i) => long * (i + 0.5) / many), wide: 96 })).catch(() => [])
    return list.map(s => URL.createObjectURL(s.blob))
  }
  const fileUrl = () => file ? URL.createObjectURL(file) : ''
  // looker is the worker that reads the file, opened again once it was let go
  // (all sent, the part was chosen on an empty strip: review d70f746 F22-25)
  let reading: Promise<unknown> | null = null
  async function looker(): Promise<Desk | null> {
    if (!file || !job.info?.can) return null
    if (!look || look.over()) reading ??= openLook(file).finally(() => { reading = null })
    await reading
    return look
  }
  async function frameAt(at: number, side: number): Promise<Blob | null> {
    const d = await looker()
    return d ? heed(d, d.ask('frame', { at, side })).catch(() => null) : null
  }
  // the last one asked for is the cover: a slider goes over many, and an
  // earlier frame may come after a later one (F22-27)
  let covers = 0
  async function coverAt(at: number, own = false) {
    const me = run, n = ++covers, b = await frameAt(at, 720)
    if (b && me === run && n === covers) await coverOf(b, at, own)
  }
  async function coverOf(b: Blob, at: number, own = false) {
    covers++
    if (job.cover?.url.startsWith('blob:')) URL.revokeObjectURL(job.cover.url)
    job.cover = { at, url: URL.createObjectURL(b), saved: '', mine: own }
    covering = b
    await saveCover(run)
  }
  // one chosen that did not get to the server, sent once more
  const coverAgain = () => saveCover(run)
  let covering: Blob | null = null
  async function saveCover(me: number) {
    const b = covering, c = job.cover
    if (chat || !b || !c || (!job.room?.on && !job.plain)) return
    // without one the server takes a still of its own; one that was chosen is
    // waited for before the post goes, and said when it does not get there
    // (review d70f746 F22-16)
    const plain = job.plain
    Object.assign(c, { saving: true, bad: false })
    const sending = job.plain
      ? sendFile<{ poster_url?: string }>(`${job.base}/post-videos/${job.plain.media}/poster`, 'poster', b).then(m => m.poster_url ?? '')
      : job.base === PERSON ? sendFile<{ url: string }>(`${PERSON}/post-photos?${await sizeOf(b)}`, 'post_photo', b).then(p => p.url)
        : uploadImage(job.base, b)
    const url = await Promise.race([sending.catch(() => ''), wait(60000).then(() => '')])
    // It is the cover's whatever became of the video meanwhile: cut, or all
    // sent, while its cover was on its way, it said "uploading" for ever
    // (review bea0966 F20…F13-1). Sent for a video put away since, it is not
    // at the new one's.
    if (job.cover?.url !== c.url) return
    if (plain && job.plain?.media !== plain.media) Object.assign(job.cover, { saving: false })
    else Object.assign(job.cover, { saved: url, saving: false, bad: !url })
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
    if (w.state === 'failed') { Object.assign(job, { step: 'failed', error: 'WAY_' + (w.error || 'server'), way: w }); return }
    if (w.state !== 'uploading') { Object.assign(job, { step: 'sent', way: w }); void follow(me); return }
    if (w.route !== 'local') return
    try {
      for (let n = 1; n <= w.parts; n++) {
        if (job.got.includes(n)) continue
        const f = await kept(w.id, n, room.seg_bytes)
        if (me !== run) return
        if (f?.size) { await sendPart(me, n, f); void dropKept(w.id, n) }
      }
      if (me === run && job.got.length === job.parts && (!chat || job.asked)) await finish(me)
    } catch { /* the file again brings it on */ }
  }

  // again: the same file picked once more goes on from the piece that is
  // missing. It answers whether it is that file.
  async function again(f: File, print: string): Promise<boolean> {
    if (job.step !== 'left') return false
    job.wrong = false
    stopAll()
    const me = run
    const i = await openLook(f) ?? { ...bareInfo, size: f.size, secs: job.cut.end, print: await printOf(f).catch(() => '') }
    if (me !== run) return false
    if (!i.print || i.print !== print) { job.wrong = true; look?.end(); look = null; return false }
    file = f
    job.info = i
    void goOn(me, i)
    return true
  }
  async function goOn(me: number, i: Info) {
    const room = job.room!
    job.make = makeOf(i, room)
    if (o.chat) {
      // its turn again: another went on while this one had no file (F20…F13-12)
      job.step = 'wait'
      await o.chat.turn()
      if (me !== run) return
    }
    if (job.route === 'local') {
      job.step = 'try'
      const r = await tryOut({ ...job.make, at: job.cut.start, secs: 1 })
      if (me !== run) return
      if (!r.ok) { // begun on another phone: this one sends the file
        if (i.size > room.raw_bytes) return fail('CANNOT', { gb: Math.round(room.raw_bytes / 2 ** 30) })
        Object.assign(job, { step: 'ask', route: 'raw', why: r.why, details: null }); return
      }
      job.x = r.x
    }
    void looks(me)
    void go(me)
  }

  return {
    job, pick, oncemore, cutTo, sendRaw, takeOver, pause, holdForWifi, still, send, drop, clear, adopt, again,
    strip, fileUrl, frameAt, coverAt, coverOf, coverAgain,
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
export const awake = newAwake(
  () => [...jobs].some(j => j.step === 'run' && !j.paused) && document.visibilityState === 'visible',
  () => (navigator as unknown as { wakeLock?: { request: (k: 'screen') => Promise<Lock> } }).wakeLock?.request('screen'))
const asks = (e: BeforeUnloadEvent) => { e.preventDefault(); e.returnValue = '' }
export function leaving() {
  if ([...jobs].some(j => j.step === 'run' || j.step === 'try')) window.addEventListener('beforeunload', asks); else window.removeEventListener('beforeunload', asks)
}
