// The location picture staff send the customer in WeChat to check the place
// (docs/MANUAL_ADDRESS_DESIGN.md §7): the map around the pin, with the
// place's name, the street, the unit and the point under it. Nothing is
// sent from here: it is copied (or saved, where the browser cannot copy a
// picture) and staff paste it into the chat with the customer.
import type { LatLng } from '../../geo'

export interface PicInfo {
  at: LatLng
  // Google's static map when there is a key; a sketch of streets otherwise
  mapKey: string
  title: string
  street: string
  unit: string
}

const W = 600, MAP_H = 360, S = 2
const FONT = '"PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans CJK SC", "Noto Sans", system-ui, sans-serif'

export function staticMapURL(at: LatLng, key: string): string {
  const p = `${at[0].toFixed(6)},${at[1].toFixed(6)}`
  return `https://maps.googleapis.com/maps/api/staticmap?center=${p}&zoom=17&size=${W}x${MAP_H}&scale=${S}` +
    `&markers=color:0x8f251b%7C${p}&key=${encodeURIComponent(key)}`
}

function loadImage(src: string): Promise<HTMLImageElement> {
  return new Promise((ok, fail) => {
    const img = new Image()
    // Google sends the static map with CORS open, so the canvas stays readable
    img.crossOrigin = 'anonymous'
    img.onload = () => ok(img)
    img.onerror = () => fail(new Error('map'))
    img.src = src
  })
}

// fit cuts a line to the width, with an ellipsis.
function fit(c: CanvasRenderingContext2D, s: string, w: number): string {
  if (c.measureText(s).width <= w) return s
  const cs = [...s]
  while (cs.length && c.measureText(cs.join('') + '…').width > w) cs.pop()
  return cs.join('') + '…'
}

function sketch(c: CanvasRenderingContext2D) {
  c.fillStyle = '#eee6d8'
  c.fillRect(0, 0, W, MAP_H)
  c.strokeStyle = '#fff'
  c.lineWidth = 14
  for (const y of [90, 250]) { c.beginPath(); c.moveTo(0, y); c.lineTo(W, y); c.stroke() }
  for (const x of [150, 430]) { c.beginPath(); c.moveTo(x, 0); c.lineTo(x, MAP_H); c.stroke() }
  // the pin, its tip on the middle
  const x = W / 2, y = MAP_H / 2
  c.fillStyle = '#8f251b'
  c.strokeStyle = '#fff'
  c.lineWidth = 3
  c.beginPath()
  c.moveTo(x, y)
  c.bezierCurveTo(x - 6, y - 16, x - 18, y - 22, x - 18, y - 36)
  c.arc(x, y - 36, 18, Math.PI, 0)
  c.bezierCurveTo(x + 18, y - 22, x + 6, y - 16, x, y)
  c.closePath()
  c.fill()
  c.stroke()
  c.fillStyle = '#fff'
  c.beginPath()
  c.arc(x, y - 36, 6.5, 0, Math.PI * 2)
  c.fill()
}

// placePic draws the picture.
export async function placePic(p: PicInfo): Promise<Blob> {
  // the name and the point; the street on a line of its own when there is one
  const TEXT_H = p.street ? 104 : 78
  const cv = document.createElement('canvas')
  cv.width = W * S
  cv.height = (MAP_H + TEXT_H) * S
  const c = cv.getContext('2d')!
  c.scale(S, S)
  let drawn = false
  if (p.mapKey && p.mapKey !== 'stub') {
    try {
      c.drawImage(await loadImage(staticMapURL(p.at, p.mapKey)), 0, 0, W, MAP_H)
      drawn = true
    } catch { /* no map from Google: the sketch still shows the point */ }
  }
  if (!drawn) sketch(c)
  c.fillStyle = '#fff'
  c.fillRect(0, MAP_H, W, TEXT_H)
  c.fillStyle = '#e8dccb'
  c.fillRect(0, MAP_H, W, 1)
  const pad = 20, tw = W - pad * 2
  c.textBaseline = 'alphabetic'
  c.fillStyle = '#2b1d14'
  c.font = `700 22px ${FONT}`
  c.fillText(fit(c, p.title + (p.unit ? ` · ${p.unit}` : ''), tw), pad, MAP_H + 36)
  c.fillStyle = '#6b5a4c'
  c.font = `400 16px ${FONT}`
  if (p.street) c.fillText(fit(c, p.street, tw), pad, MAP_H + 64)
  c.fillStyle = '#8a7a6c'
  c.font = `400 14px ${FONT}`
  c.fillText(`${p.at[0].toFixed(6)}, ${p.at[1].toFixed(6)}`, pad, MAP_H + (p.street ? 90 : 64))
  return new Promise((ok, fail) => cv.toBlob(b => (b ? ok(b) : fail(new Error('picture'))), 'image/png'))
}

// copyPic puts the picture on the clipboard, to paste into the chat; where
// the browser cannot copy a picture it is saved as a file instead.
export async function copyPic(p: PicInfo): Promise<'copied' | 'saved'> {
  // made once, at the click: Safari copies only what the click started
  const blob = placePic(p)
  try {
    if (typeof ClipboardItem !== 'undefined' && navigator.clipboard?.write) {
      await navigator.clipboard.write([new ClipboardItem({ 'image/png': blob })])
      return 'copied'
    }
  } catch { /* not allowed here: save it */ }
  const url = URL.createObjectURL(await blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `location-${p.at[0].toFixed(5)}-${p.at[1].toFixed(5)}.png`
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 10000)
  return 'saved'
}
