// A door photo taken without signal (docs/DELIVERY_FAIL_DESIGN.md §4.1, Q3):
// kept on the phone and sent once there is signal again, after the steps
// that waited with it. A photo the server will not take any more (the
// delivery moved on, another rider) is dropped.
import { reactive } from 'vue'
import { ApiError } from '../../api'
import { sendFile } from '../../directUpload'

const PREFIX = 'work-photo:'
const stored = () => Object.keys(localStorage).filter(k => k.startsWith(PREFIX)).map(k => Number(k.slice(PREFIX.length)))

// the deliveries (task ids) whose photo waits on this phone
export const later = reactive<{ ids: number[] }>({ ids: (() => { try { return stored() } catch { return [] } })() })

// keepPhoto keeps a photo for a delivery; false when the phone has no room.
export function keepPhoto(task: number, photo: Blob): Promise<boolean> {
  return new Promise(done => {
    const r = new FileReader()
    r.onload = () => {
      try { localStorage.setItem(PREFIX + task, String(r.result)) } catch { done(false); return }
      if (!later.ids.includes(task)) later.ids.push(task)
      done(true)
    }
    r.onerror = () => done(false)
    r.readAsDataURL(photo)
  })
}

const drop = (task: number) => {
  try { localStorage.removeItem(PREFIX + task) } catch { /* gone already */ }
  later.ids = later.ids.filter(id => id !== task)
}

// sendLater sends the photos kept; it stops at the first network failure.
export async function sendLater(): Promise<void> {
  for (const task of [...later.ids]) {
    const url = localStorage.getItem(PREFIX + task)
    if (!url) { drop(task); continue }
    try {
      const photo = await (await fetch(url)).blob()
      await sendFile(`/rider/tasks/${task}/proof`, 'proof', new File([photo], 'proof.jpg', { type: 'image/jpeg' }))
    } catch (e) {
      if (e instanceof ApiError && e.code === 'NETWORK') return
    }
    drop(task)
  }
}
