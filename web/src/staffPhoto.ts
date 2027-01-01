// The photos staff take: of a checklist, a stock document, a parcel, a
// receipt (docs/MERCHANT_PERF_DESIGN.md SD17). The server keeps a copy 480
// wide beside each; lists show that one (views/StaffPic.vue) and the photo
// itself comes down when it is opened. They need the session, which the
// browser sends with a picture; the platform's view of a store says so in the
// address, as a picture cannot send a header.
import { apiScope } from './api'

// staffPhoto is the address of one: its small copy, or (full) the photo.
export const staffPhoto = (path: string, full = false) => {
  const q = [full ? '' : 'small=1', apiScope.admin ? 'as=admin' : ''].filter(Boolean).join('&')
  return `/api/v1${path}${q && (path.includes('?') ? '&' : '?')}${q}`
}

// zoomPhoto shows a photo over the page till it is pressed.
export function zoomPhoto(path: string) {
  const over = document.createElement('div'), img = new Image()
  over.dataset.testid = 'photo-zoom'
  over.style.cssText = 'position:fixed;inset:0;z-index:200;background:rgba(0,0,0,.75);display:grid;place-items:center;cursor:zoom-out'
  img.style.cssText = 'max-width:92vw;max-height:92vh;border-radius:8px'
  img.alt = ''
  img.src = staffPhoto(path, true)
  // one that did not come (no signal, the server busy) is asked for again,
  // and meanwhile the small copy of the list stands there: a black page with
  // nothing on it read as the page stuck (review 1184f67 F33-10)
  let tries = 0, timer: ReturnType<typeof setTimeout> | undefined
  const again = () => { clearTimeout(timer); if (img.dataset.full !== '1') img.src = staffPhoto(path, true) }
  img.addEventListener('load', () => { if (!img.src.includes('small=1')) img.dataset.full = '1' })
  img.addEventListener('error', () => {
    if (!img.src.includes('small=1')) img.src = staffPhoto(path)
    clearTimeout(timer)
    if (tries < 3) timer = setTimeout(again, [2000, 6000, 15000][tries++])
  })
  addEventListener('online', again)
  over.append(img)
  const key = (e: KeyboardEvent) => { if (e.key === 'Escape') { e.stopPropagation(); close() } }
  const close = () => { clearTimeout(timer); removeEventListener('online', again); over.remove(); removeEventListener('keydown', key, true); removeEventListener('popstate', close) }
  over.addEventListener('click', close)
  addEventListener('keydown', key, true)
  addEventListener('popstate', close)
  document.body.append(over)
}
