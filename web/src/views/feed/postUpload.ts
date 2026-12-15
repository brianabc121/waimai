// Pictures and a video for a store post (docs/FEED_PLAZA_DESIGN.md §5.2):
// a photo is drawn again in the browser before it goes, which leaves out
// where and with what it was taken (EXIF), and brings it to 2048 px at most;
// a video goes as it is, 30 seconds and 20 MB at most, with a cover taken
// from its first moments.
import { uploadImage, sendFile } from '../../directUpload'
import type { PostMedia } from '../../posts'
import { knownSecs } from '../../mediaTime'

export const VIDEO_MAX_MB = 20
export const VIDEO_MAX_SECS = 30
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

// videoInfo reads how long a video is and takes its cover at half a second.
// A browser that never seeks a video not yet played gives no cover: after a
// while it goes on without one. A length the browser cannot tell (Infinity,
// NaN) is 0, unknown, and the server has the last word (F11a-10).
export const VIDEO_INFO_WAIT_MS = 8000
export function videoInfo(file: File, wait = VIDEO_INFO_WAIT_MS): Promise<{ secs: number; w: number; h: number; cover: Blob | null }> {
  return new Promise((resolve, reject) => {
    const v = document.createElement('video'), url = URL.createObjectURL(file)
    let secs = 0, over = false
    const timer = window.setTimeout(() => done(null), wait)
    const done = (cover: Blob | null) => {
      if (over) return
      over = true; clearTimeout(timer)
      URL.revokeObjectURL(url); resolve({ secs, w: v.videoWidth, h: v.videoHeight, cover })
    }
    v.muted = true; v.playsInline = true; v.preload = 'auto'
    v.onloadedmetadata = () => { secs = knownSecs(v.duration); v.currentTime = Math.min(0.5, (secs || 1) / 2) }
    v.onseeked = () => {
      const k = Math.min(1, 720 / Math.max(v.videoWidth || 1, v.videoHeight || 1))
      const c = document.createElement('canvas')
      c.width = Math.round(v.videoWidth * k) || 1; c.height = Math.round(v.videoHeight * k) || 1
      try {
        c.getContext('2d')!.drawImage(v, 0, 0, c.width, c.height)
        c.toBlob(b => done(b), 'image/jpeg', 0.8)
      } catch { done(null) }
    }
    v.onerror = () => {
      if (over) return
      over = true; clearTimeout(timer)
      URL.revokeObjectURL(url); reject(new Error('bad video'))
    }
    v.src = url
  })
}

export async function uploadPostVideo(bid: number, file: File, info: { w: number; h: number; cover: Blob | null }): Promise<PostMedia> {
  const base = `/merchant/branches/${bid}/post-videos`
  const m = await sendFile<{ id: number; url: string; poster_url?: string }>(base, 'media', file)
  let poster = m.poster_url || ''
  if (info.cover) {
    const p = await sendFile<{ poster_url?: string }>(`${base}/${m.id}/poster`, 'poster', info.cover).catch(() => null)
    poster = p?.poster_url || poster
  }
  return { t: 'video', url: m.url, poster: poster || undefined, media: m.id, w: info.w, h: info.h }
}
