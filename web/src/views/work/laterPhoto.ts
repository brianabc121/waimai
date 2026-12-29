// A door photo taken without signal (docs/DELIVERY_FAIL_DESIGN.md §4.1, Q3):
// kept on the phone and sent once there is signal again, after the steps
// that waited with it. A photo the server will not take any more (the
// delivery moved on, another rider) is dropped.
//
// The photos are the signed-in rider's own, kept under their account
// (photoKeys.ts), and gone from the phone when they sign out: leave.ts
// sends what it can first and asks before the rest is lost. They were kept
// by the delivery alone: on a shared phone the next rider's sign-in sent the
// one before's photo as their own, the server refused it, and it was deleted
// unsent; signed out, a customer's door was still in the phone's storage
// (review 21f1e0c F03-3). How they are sent is in photoSend.ts.
import { reactive, watch } from 'vue'
import { get } from '../../api'
import { sendFile } from '../../directUpload'
import { session } from '../../session'
import type { User } from '../../types'
import { queue } from './offline'
import { photoTasks } from './photoKeys'
import { photoSender, type Bare } from './photoSend'

const me = () => session.user?.id ?? 0
function stored(): number[] {
  try { return photoTasks(Object.keys(localStorage), me()) } catch { return [] }
}

// the deliveries (task ids) whose photo waits on this phone, of the rider signed in
export const later = reactive<{ ids: number[] }>({ ids: [] })
watch(() => session.user?.id, () => { later.ids = stored() }, { immediate: true, flush: 'sync' })

const read = (photo: Blob) => new Promise<string>((done, fail) => {
  const r = new FileReader()
  r.onload = () => done(String(r.result))
  r.onerror = () => fail(r.error)
  r.readAsDataURL(photo)
})
const post = (task: number, photo: Blob) =>
  sendFile(`/rider/tasks/${task}/proof`, 'proof', new File([photo], 'proof.jpg', { type: 'image/jpeg' })).then(() => {})

const sender = photoSender({
  keep: localStorage, me,
  waits: task => queue.ops.some(op => op.task === task),
  async send(task, url) {
    let photo: Blob
    // what is kept is no picture any more: nothing to send, ever
    try { photo = await (await fetch(url)).blob() } catch { throw { status: 422 } }
    await post(task, photo)
  },
  still: user => get<User>('/auth/me').then(u => u.id === user, () => false),
  changed(task, kept) {
    if (kept) { if (!later.ids.includes(task)) later.ids.push(task) } else later.ids = later.ids.filter(id => id !== task)
  },
})

// sendLater sends the photos kept, one run at a time (every live update and
// every "online" calls it: on a weak signal the same photo was being sent
// several times at once, review R11 F03-12). It stops at the first photo the
// server did not answer for or cannot take just now, which stays for the
// next run; a photo is dropped once sent, or once the server said it will
// never take it (photoRefused). One whose delivery has steps waiting on the
// phone goes after them.
let running: Promise<void> | null = null
export function sendLater(): Promise<void> {
  running ??= sender.all([...later.ids]).finally(() => { running = null })
  return running
}
// sendRest is for signing out: the run going on has only the photos there
// were when it began, and passed over those whose steps still waited. It is
// waited for, and what is kept now is sent (review bea0966 F02+F03+F04-2).
export async function sendRest(): Promise<void> {
  if (running) await running
  await sendLater()
}

// sendPhoto sends a photo just taken; the newest is the delivery's, whatever
// was kept or is on its way. later: the phone keeps it and sends it by
// itself; lost: no signal and no room on the phone.
export async function sendPhoto(task: number, photo: Blob): Promise<Bare> {
  const url = await read(photo).catch(() => '')
  const out = url ? await sender.fresh(task, url) : null
  // no room to keep it: sent as it is
  return out ?? sender.bare(task, () => post(task, photo))
}
