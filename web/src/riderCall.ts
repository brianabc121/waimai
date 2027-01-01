// Voice calls between a customer and the rider of their order
// (docs/RIDER_CHAT_DESIGN.md §8). The call lives outside the pages: this
// module holds it, views/chat/CallLayer.vue shows it over whatever page is
// open, full screen or as a small floating button, so that either side can
// keep using the site while they talk.
import { reactive } from 'vue'
import { ApiError, get, post } from './api'
import { extend, t } from './i18n'
import { chatsTold, type LiveHint } from './live'
import { mmss, riderChatLive, type RiderSide } from './riderChat'
import { native, platform, plugin } from './views/work/native'

export interface Call {
  id: number; order_id?: number; token?: string; public_no: string; store: string // order_id: the rider's side only
  peer: string; peer_role: 'customer' | 'rider'; mine: boolean
  state: 'ringing' | 'active' | 'ended'; result: '' | 'ok' | 'missed' | 'cancelled' | 'declined' | 'busy' | 'dropped'
  started_at: string; answered_at: string | null; sec: number; now: string; ring_sec: number; max_sec: number
  url?: string; pass?: string
}
interface Calls { enabled: boolean; watch: boolean; call: Call | null; last?: Call }

export const calls = reactive({
  side: '' as '' | 'customer' | 'rider',
  enabled: false,
  call: null as Call | null,
  // small: the call is the floating button, the page under it is usable
  small: false,
  muted: false,
  // media: how the sound is doing. '' before it is needed.
  media: '' as '' | 'connecting' | 'on' | 'weak' | 'no_mic' | 'failed',
  // seconds spoken so far, counted on the server's clock
  spoken: 0,
  busy: false,
})

const prefix = () => calls.side === 'customer' ? '/customer/rider-call' : '/rider/call'

// ---- what the call says in words ----
export function callResult(result: string, mine: boolean, sec: number): string {
  if (result === 'ok') return t('rc.cr.ok', { t: mmss(sec) })
  if (result === 'dropped') return t('rc.cr.dropped', { t: mmss(sec) })
  if (result === 'declined') return t(mine ? 'rc.cr.declined_mine' : 'rc.cr.declined')
  if (result === 'busy' && mine) return t('rc.cr.busy_mine')
  if (result === 'cancelled' && mine) return t('rc.cr.cancelled_mine')
  if (result === 'missed' && mine) return t('rc.cr.missed_mine')
  return t('rc.cr.missed')
}
export function callError(e: unknown): string {
  const code = e instanceof ApiError ? e.code : ''
  if (code === 'RIDER_CALL_BUSY' || code === 'RIDER_CALL_OFF' || code === 'RIDER_CALL_OVER') return t('rc.err_' + code)
  if (code === 'RIDER_CHAT_BLOCKED' || code === 'CHAT_MUTED') return t('rc.err_CALL_BLOCKED')
  if (code === 'RIDER_CHAT_WAITING') return t('rc.waiting')
  if (code === 'RIDER_CHAT_CLOSED') return t('rc.closed')
  if (code === 'RIDER_CHAT_REPLACED') return t('rc.replaced')
  return t('rc.err_CALL_FAILED')
}

// ---- the sound: a LiveKit room, loaded only when a call needs it ----
type Room = import('livekit-client').Room
let room: Room | null = null, roomFor = 0
const sink = () => {
  let el = document.getElementById('rc-call-audio')
  if (!el) { el = document.createElement('div'); el.id = 'rc-call-audio'; el.hidden = true; document.body.appendChild(el) }
  return el
}
async function join(c: Call) {
  if (!c.url || !c.pass || roomFor === c.id) return
  roomFor = c.id
  calls.media = 'connecting'
  try {
    const lk = await import('livekit-client')
    if (roomFor !== c.id) return
    const r = new lk.Room({ audioCaptureDefaults: { echoCancellation: true, noiseSuppression: true, autoGainControl: true } })
    room = r
    r.on(lk.RoomEvent.TrackSubscribed, track => { if (track.kind === lk.Track.Kind.Audio) sink().appendChild(track.attach()) })
    r.on(lk.RoomEvent.TrackUnsubscribed, track => { track.detach().forEach(el => el.remove()) })
    r.on(lk.RoomEvent.Reconnecting, () => { if (room === r) calls.media = 'weak' })
    r.on(lk.RoomEvent.Reconnected, () => { if (room === r && calls.media === 'weak') calls.media = 'on' })
    // gone while it still rang: joined again on the next look or on the
    // answer, not taken for "already in the room" (review 5b80f72 F10a-4);
    // gone in the call: "try again"
    r.on(lk.RoomEvent.Disconnected, () => {
      if (room !== r) return
      room = null
      if (calls.call?.state === 'active') calls.media = 'failed'
      else { roomFor = 0; calls.media = '' }
      void ask()
    })
    await r.connect(c.url, c.pass)
    if (room !== r) { void r.disconnect(); return }
    void r.startAudio().catch(() => null)
    try { await r.localParticipant.setMicrophoneEnabled(!calls.muted); calls.media = 'on' }
    catch { calls.media = 'no_mic' }
    if (calls.media === 'on') hold(true, c)
  } catch {
    if (roomFor === c.id) { calls.media = 'failed'; room = null }
  }
}
// In the riders' Android app the microphone stops when another app comes to
// the front, unless the app shows a "call in progress" notice for as long as
// the call lasts (mobile/…/CallService.java). An older build of the app has
// no such notice and just fails here.
// Android starts no service for an app that is behind another (8 to 11
// refuse it; the call may get its microphone after the rider has switched to
// the map): the start is refused, and the notice is then put up when the app
// is in front again (holdAgain). `held` used to stay true after a refusal, so
// nothing tried again and the microphone stayed cut for the rest of the call
// (review 21f1e0c X1-4).
let held = false, heldFor: Call | undefined, holdSeq = 0
function hold(on: boolean, c?: Call) {
  if (!native || platform !== 'android' || on === held) return
  held = on
  if (on) heldFor = c
  const n = ++holdSeq
  void plugin('Call').then(p => on ? p.start({ title: `${t('rc.call')} · ${c?.peer ?? ''}` }) : p.stop())
    .catch(() => { if (on && n === holdSeq) held = false })
}
const holdAgain = () => { if (document.visibilityState === 'visible' && calls.media === 'on' && !held) hold(true, heldFor) }
function leave() {
  hold(false)
  const r = room
  room = null; roomFor = 0
  calls.media = ''; calls.muted = false
  if (r) void r.disconnect()
  document.getElementById('rc-call-audio')?.replaceChildren()
}
export async function setMuted(on: boolean) {
  calls.muted = on
  try { await room?.localParticipant.setMicrophoneEnabled(!on) } catch { calls.media = 'no_mic' }
}
// retryMedia is the button under "the sound did not connect".
export function retryMedia() {
  const c = calls.call
  if (!c || c.state === 'ended') return
  leave()
  void ask().then(() => { if (calls.call) void join(calls.call) })
}

// ---- ringing: a tone made here, no sound file ----
let tone: { stop: () => void } | null = null
function ring(kind: 'out' | 'in') {
  quiet()
  let ctx: AudioContext
  try { ctx = new AudioContext() } catch { return }
  const gain = ctx.createGain()
  gain.gain.value = 0
  gain.connect(ctx.destination)
  const osc = ctx.createOscillator()
  osc.frequency.value = kind === 'in' ? 880 : 440
  osc.connect(gain); osc.start()
  // out: one long tone every three seconds; in: two short ones every two
  const beat = () => {
    const now = ctx.currentTime
    if (kind === 'out') { gain.gain.setValueAtTime(0.08, now); gain.gain.setValueAtTime(0, now + 1) }
    else {
      gain.gain.setValueAtTime(0.15, now); gain.gain.setValueAtTime(0, now + 0.35)
      gain.gain.setValueAtTime(0.15, now + 0.5); gain.gain.setValueAtTime(0, now + 0.85)
      navigator.vibrate?.([350, 150, 350])
    }
  }
  beat()
  const timer = window.setInterval(beat, kind === 'out' ? 3000 : 2000)
  tone = { stop: () => { clearInterval(timer); try { osc.stop() } catch { /* stopped */ } void ctx.close().catch(() => null); navigator.vibrate?.(0) } }
}
function quiet() { tone?.stop(); tone = null }

// ---- keeping up with the server ----
let offset = 0 // the server's clock minus this one's, ms
let clearTimer = 0, tick = 0
function count() {
  const c = calls.call
  calls.spoken = c?.state === 'active' && c.answered_at ? Math.max(0, Math.floor((Date.now() + offset - Date.parse(c.answered_at)) / 1000)) : 0
}
function take(c: Call | null, last?: Call) {
  const before = calls.call
  if (!c && last && before?.id === last.id) c = last // the call this page had is over: how it went
  if (c) offset = Date.parse(c.now) - Date.now()
  if (c?.state === 'ended') {
    quiet(); leave()
    if (before?.id === c.id && before.state === 'ended') { schedule(); return }
    // shown for a moment, then the layer goes away
    const id = c.id
    calls.call = c
    window.clearTimeout(clearTimer)
    clearTimer = window.setTimeout(() => { if (calls.call?.id === id) { calls.call = null; calls.small = false } }, 2500)
  } else if (c) {
    window.clearTimeout(clearTimer)
    if (before?.id !== c.id) {
      calls.small = false // a new call opens full screen
      if (c.state === 'ringing') ring(c.mine ? 'out' : 'in')
    }
    if (c.state === 'active') quiet()
    calls.call = c
    // the caller is in the room while it rings: the sound is there when the other side answers
    if (c.pass) void join(c)
  } else {
    if (before?.state === 'ended') { schedule(); return } // its own timer takes it away
    quiet(); leave()
    calls.call = null; calls.small = false
  }
  count()
  window.clearInterval(tick)
  if (calls.call?.state === 'active') tick = window.setInterval(count, 500)
  schedule()
}

let timer = 0, watch = false, asking = false, askedAt = 0
async function ask() {
  if (!calls.side || asking) return
  asking = true; askedAt = Date.now()
  try {
    const known = calls.call?.id ?? 0
    const r = await get<Calls>(`${prefix()}${known ? `?id=${known}` : ''}`)
    calls.enabled = r.enabled; watch = r.watch
    take(r.call, r.last)
  } catch { /* asked again soon */ } finally { asking = false; schedule() }
}
// when to ask again. A call in progress is asked about every few seconds
// (which also tells the server this page is still here); otherwise often only
// while one may come and the page's stream, which tells of a call at once, is
// not well (docs/IM_PERF_DESIGN.md LT10)
const due = () => askedAt + (calls.call && calls.call.state !== 'ended' ? 3000 : !calls.enabled ? 30 * 60000 : chatsTold(riderChatLive(calls.side as RiderSide)) ? 10 * 60000
  : watch && document.visibilityState === 'visible' ? 6000 : 60000)
function schedule() {
  window.clearTimeout(timer)
  if (!calls.side) return
  // the stream may have got well since: then it is not time yet
  timer = window.setTimeout(() => { if (Date.now() < due()) schedule(); else void ask() }, Math.max(0, due() - Date.now()))
}
// the stream may have missed one: asked at once while one may come
const behind = () => { if (watch) void ask(); else schedule() }
// A call is told without a name, its order's conversation with one: a hint
// that names only other conversations, or comes by a group's stream, says
// nothing of calls (docs/IM_PERF_DESIGN.md LT10). In a group of 500 every
// message had each member's page ask for calls.
const hint = (e: Event) => {
  holdAgain()
  const h = (e as CustomEvent<LiveHint | undefined>).detail
  if (!calls.side || h?.from?.includes('/groups/') || h?.convs && !h.convs.some(k => k.startsWith('rider:'))) return
  void ask()
}

// watchCalls starts (or, with '', stops) looking for calls for whoever is signed in.
export function watchCalls(side: RiderSide | '') {
  const s = side === 'customer' || side === 'rider' ? side : ''
  if (s === calls.side) return
  calls.side = s
  window.removeEventListener('live-refresh', hint)
  window.removeEventListener('live-behind', behind)
  document.removeEventListener('visibilitychange', hint)
  window.clearTimeout(timer)
  if (!s) { if (calls.call) { quiet(); leave(); calls.call = null }; return }
  window.addEventListener('live-refresh', hint)
  window.addEventListener('live-behind', behind)
  document.addEventListener('visibilitychange', hint)
  void ask()
}

// ---- what the buttons do ----
export async function startCall(side: RiderSide, base: string): Promise<string> {
  if (calls.busy) return ''
  if (calls.call && calls.call.state !== 'ended') { calls.small = false; return '' }
  watchCalls(side)
  calls.busy = true
  try { take(await post<Call>(`${base}/call`)); return '' }
  catch (e) { return callError(e) } finally { calls.busy = false }
}
async function act(what: 'answer' | 'end') {
  const c = calls.call
  if (!c || c.state === 'ended' || calls.busy) return
  calls.busy = true
  try { take(await post<Call>(`${prefix()}/${c.id}/${what}`)) }
  catch { await ask() } finally { calls.busy = false }
}
export const answerCall = () => act('answer')
export const endCall = () => act('end')
// where the conversation of the call is
export const callChat = (c: Call) => calls.side === 'customer' ? `/chat/rider/${c.token}` : `/work/chat/${c.order_id}`

extend({
  'rc.call': ['语音通话', 'Voice call'], 'rc.call_calling': ['正在呼叫…', 'Calling…'], 'rc.call_incoming': ['邀请你语音通话', 'Incoming voice call'],
  'rc.call_connecting': ['连接中…', 'Connecting…'], 'rc.call_accept': ['接听', 'Answer'], 'rc.call_decline': ['拒绝', 'Decline'], 'rc.call_hangup': ['挂断', 'Hang up'],
  'rc.call_mute': ['静音', 'Mute'], 'rc.call_unmute': ['取消静音', 'Unmute'], 'rc.call_min': ['缩小', 'Minimise'], 'rc.call_open': ['回到通话', 'Back to the call'],
  'rc.call_no_mic': ['用不了麦克风，对方听不到你。请在浏览器设置里允许这个网站使用。', 'The microphone cannot be used, so the other side cannot hear you. Allow it for this site in the browser settings.'],
  'rc.call_weak': ['网络不稳定，正在重新连接…', 'The connection is unstable. Reconnecting…'],
  'rc.call_failed': ['声音没有连上', 'The sound did not connect'], 'rc.call_retry': ['重试', 'Try again'],
  'rc.call_again': ['点击回拨', 'Tap to call back'],
  'rc.cr.ok': ['通话时长 {t}', 'Call lasted {t}'], 'rc.cr.dropped': ['通话中断 {t}', 'Call dropped after {t}'],
  'rc.cr.missed': ['未接来电', 'Missed call'], 'rc.cr.missed_mine': ['对方未接听', 'No answer'], 'rc.cr.cancelled_mine': ['已取消', 'Cancelled'],
  'rc.cr.declined': ['已拒绝', 'Declined'], 'rc.cr.declined_mine': ['对方已拒绝', 'The call was declined'], 'rc.cr.busy_mine': ['对方正在通话中', 'The other side is in another call'],
  'rc.err_RIDER_CALL_BUSY': ['你正在另一个通话中', 'You are in another call'], 'rc.err_RIDER_CALL_OFF': ['现在不能语音通话', 'Voice calls are not available right now'],
  'rc.err_RIDER_CALL_OVER': ['通话已结束', 'The call has ended'], 'rc.err_CALL_BLOCKED': ['对方暂时无法接听', 'The other side cannot take calls right now'],
  'rc.err_CALL_FAILED': ['呼叫失败，请稍后再试', 'The call could not be made. Try again in a moment.'],
})
