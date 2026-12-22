// A door photo taken without signal (docs/DELIVERY_FAIL_DESIGN.md §4.1, Q3):
// kept on the phone and sent once there is signal again, after the steps
// that waited with it. A photo the server will not take any more (the
// delivery moved on, another rider) is dropped.
//
// The photos are the signed-in rider's own, kept under their account
// (photoKeys.ts), and gone from the phone when they sign out: session.ts
// sends what it can, then deletes them. They were kept by the delivery
// alone: on a shared phone the next rider's sign-in sent the one before's
// photo as their own, the server refused it, and it was deleted unsent;
// signed out, a customer's door was still in the phone's storage (review
// 21f1e0c F03-3).
import { reactive, watch } from 'vue'
import { ApiError } from '../../api'
import { sendFile } from '../../directUpload'
import { session } from '../../session'
import { photoKey, photoTasks } from './photoKeys'

const me = () => session.user?.id ?? 0
function stored(): number[] {
  try { return photoTasks(Object.keys(localStorage), me()) } catch { return [] }
}

// the deliveries (task ids) whose photo waits on this phone, of the rider signed in
export const later = reactive<{ ids: number[] }>({ ids: [] })
watch(() => session.user?.id, () => { later.ids = stored() }, { immediate: true, flush: 'sync' })

// keepPhoto keeps a photo for a delivery; false when the phone has no room.
export function keepPhoto(task: number, photo: Blob): Promise<boolean> {
  return new Promise(done => {
    if (!session.user) { done(false); return }
    const key = photoKey(me(), task)
    const r = new FileReader()
    r.onload = () => {
      try { localStorage.setItem(key, String(r.result)) } catch { done(false); return }
      if (!later.ids.includes(task)) later.ids.push(task)
      done(true)
    }
    r.onerror = () => done(false)
    r.readAsDataURL(photo)
  })
}

const drop = (key: string, task: number) => {
  try { localStorage.removeItem(key) } catch { /* gone already */ }
  later.ids = later.ids.filter(id => id !== task)
}

// sendLater sends the photos kept; it stops at the first network failure.
export async function sendLater(): Promise<void> {
  const user = me()
  if (!user) return
  for (const task of [...later.ids]) {
    const key = photoKey(user, task)
    const url = localStorage.getItem(key)
    if (!url) { drop(key, task); continue }
    try {
      const photo = await (await fetch(url)).blob()
      await sendFile(`/rider/tasks/${task}/proof`, 'proof', new File([photo], 'proof.jpg', { type: 'image/jpeg' }))
    } catch (e) {
      if (e instanceof ApiError && e.code === 'NETWORK') return
    }
    drop(key, task)
  }
}
