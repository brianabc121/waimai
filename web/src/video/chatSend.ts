// Videos sent into chats (docs/CHAT_VIDEO_DESIGN.md §6): the same making
// and sending as a post's (sender.ts), each with its own chat. One is made
// at a time, as a phone can make only one; the others wait their turn, three
// at most. While one goes, a post's video waits (§6.3). Each goes on when
// its chat's page is left, and the pill at the bottom says how far it is.
import { computed, markRaw, reactive, watch } from 'vue'
import { get } from '../api'
import { awake, leaving, net, newSender, onCellular, onItsWay, watchJob, type Job, type Sender } from './sender'
import { job as postJob, pause as pausePost } from './send'
import { chatVideoOn } from './shown'
import { ofWho, onSignedOut } from '../signedOut'
import type { Room, Way } from './plan'

// To is a chat a video goes to, as its page knows it.
export interface To {
  base: string // the chat's address: /customer/im/b_7, /rider/chat/12…
  title: string // who it goes to, for the pill: "给 一品湘 发视频"
  back: string // the page of the chat
  ping?: () => unknown // "正在发送视频…" on the other side (typing.go)
  brand?: number // the brand a store writes as
}
export interface Item { cid: string; to: To; s: Sender; job: Job; reply: string }

export const items = reactive<Item[]>([])
// the chat whose page is open: its pill is its bubbles
export const shownChat = reactive({ base: '' })

// how many may wait behind the one that is made (Q9)
export const QUEUE_MOST = 3
const done = (j: Job) => ['sent', 'ready', 'failed'].includes(j.step)
const live = () => items.filter(i => i.job.step && !done(i.job))
export const full = () => live().length > QUEUE_MOST
export const of = (base: string) => items.filter(i => i.to.base === base)
// ahead: how many are before it still
export const ahead = (it: Item) => { const k = items.indexOf(it); return items.slice(0, Math.max(0, k)).filter(i => i.job.step && !done(i.job)).length }

const until = (ok: () => boolean) => new Promise<void>(go => {
  if (ok()) return go()
  const stop = watch(ok, v => { if (v) { stop(); go() } })
})

const cidOf = () => 'v' + Date.now().toString(36) + Math.random().toString(36).slice(2, 8)

function newItem(to: To, reply = '', cid = cidOf()): Item {
  let it: Item = null as unknown as Item
  const s = markRaw(newSender({ chat: {
    more: () => ({ client_id: it.cid, reply: it.reply || undefined, brand: it.to.brand || undefined }),
    // begun once those before it are all sent, or gone
    turn: () => until(() => !items.includes(it) || items.slice(0, items.indexOf(it)).every(i => !i.job.step || done(i.job))),
    // one that was picked and never sent, which this page does not show
    replaces: (w: Way) => !w.chat?.asked && !items.some(i => i.job.id === w.id),
  } }))
  it = reactive({ cid, to: markRaw(to), s, job: s.job, reply }) as unknown as Item
  watchJob(s.job)
  return it
}

// pick puts a video in a chat's queue and begins it: it is read, tried and
// sent ahead while it is looked at (§6.2), and goes in once it is sent (send).
export function pick(to: To, f: File, room: Room, reply = ''): Item {
  const it = newItem(to, reply)
  items.push(it)
  void it.s.pick(to.base, f, room)
  return it
}
export function send(it: Item) { it.s.send() }
// drop gives it up, and what was sent of it; a put away one that did not go
// is taken off the chat
export async function drop(it: Item) {
  remove(it)
  await it.s.drop()
}
function remove(it: Item) { const k = items.indexOf(it); if (k >= 0) items.splice(k, 1) }

// roomOf: what may be sent in this chat now, and the sender's own videos of
// it that are not in it yet: half sent, made by the server, or refused.
export const roomOf = (base: string) => get<Room>(`${base}/videos`)
export function adopt(to: To, room: Room) {
  for (const w of room.mine ?? []) {
    if (items.some(i => i.job.id === w.id)) continue
    const it = newItem(to, '', w.chat?.client_id || cidOf())
    items.push(it)
    void it.s.adopt(to.base, room, 0, w)
  }
}

// signed out: whom it went to and its picture are not for whoever signs in next
onSignedOut(who => { for (const it of items.filter(i => ofWho(i.to.base) === who)) { it.s.clear(); remove(it) } })

// out ones leave the chat's bubbles: their message is in it by now
watch(() => items.filter(i => i.job.step === 'ready').map(i => i.cid), cids => {
  for (const cid of cids) { const it = items.find(i => i.cid === cid); if (it) { it.s.clear(); remove(it) } }
})

// "正在发送视频…": every five seconds, while one that was sent is made and sent (§6.6)
const pinging = computed(() => items.filter(i => i.job.asked && ['try', 'run', 'sent'].includes(i.job.step)))
let pinger = 0
watch(() => pinging.value.length > 0, on => {
  clearInterval(pinger)
  if (!on) return
  const ping = () => { for (const i of pinging.value) void Promise.resolve(i.to.ping?.()).catch(() => { /* only a hint */ }) }
  ping()
  pinger = window.setInterval(ping, 5000)
})

// a post's video waits while a chat's is made and sent; it goes on after
let heldPost = false
const chatGoing = computed(() => items.some(i => i.job.asked && ['try', 'run'].includes(i.job.step)))
watch(chatGoing, on => {
  if (on && postJob.step === 'run' && !postJob.paused) { heldPost = true; pausePost(true) } else if (!on && heldPost) { heldPost = false; if (postJob.paused) pausePost(false) }
})

// the one the pill shows: the first still going, of a chat not on screen
export const pillItem = computed(() => items.find(i => i.job.asked && onItsWay(i.job) && i.to.base !== shownChat.base)
  ?? items.find(i => i.job.step === 'failed' && i.job.asked && i.to.base !== shownChat.base))

if (typeof window !== 'undefined') {
  watch(() => items.length > 0, on => { chatVideoOn.value = on })
  watch(() => items.map(i => `${i.job.step}${i.job.paused}`).join(), () => { void awake(); leaving() })
  document.addEventListener('visibilitychange', () => { void awake() })
  net()?.addEventListener?.('change', () => { if (!onCellular()) for (const i of items) if (i.job.hold) i.s.holdForWifi(false) })
}
