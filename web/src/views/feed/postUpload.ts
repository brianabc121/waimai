// Pictures for a store post (docs/FEED_PLAZA_DESIGN.md §5.2): a photo is
// drawn again in the browser before it goes, which leaves out where and with
// what it was taken (EXIF), and brings it to 2048 px at most. Its video goes
// by src/video (docs/PLAZA_VIDEO_DESIGN.md).
import { uploadImage } from '../../directUpload'
import type { PostMedia } from '../../posts'

const EDGE = 2048

function load(file: Blob): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const img = new Image(), url = URL.createObjectURL(file)
    img.onload = () => { URL.revokeObjectURL(url); resolve(img) }
    img.onerror = () => { URL.revokeObjectURL(url); reject(new Error('bad picture')) }
    img.src = url
  })
}

// clean draws a photo again: no EXIF, no more than 2048 px on the long side.
export async function clean(file: File): Promise<{ blob: Blob; w: number; h: number }> {
  const img = await load(file)
  const k = Math.min(1, EDGE / Math.max(img.naturalWidth, img.naturalHeight))
  const w = Math.round(img.naturalWidth * k), h = Math.round(img.naturalHeight * k)
  // a GIF would lose its motion; it holds no place either
  if (file.type === 'image/gif') return { blob: file, w: img.naturalWidth, h: img.naturalHeight }
  const c = document.createElement('canvas')
  c.width = w; c.height = h
  const g = c.getContext('2d')!
  g.fillStyle = '#fff'; g.fillRect(0, 0, w, h)
  g.drawImage(img, 0, 0, w, h)
  const blob = await new Promise<Blob | null>(done => c.toBlob(done, 'image/jpeg', 0.86))
  if (!blob) throw new Error('bad picture')
  return { blob, w, h }
}

export async function uploadPostImage(bid: number, file: File): Promise<PostMedia> {
  const { blob, w, h } = await clean(file)
  const url = await uploadImage(`/merchant/branches/${bid}`, blob)
  return { t: 'image', url, w, h }
}
