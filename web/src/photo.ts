// unreadable: the browser could not open the picture (a HEIC, a broken
// file), which is not one that is too large (review d70f746 F19-30)
export const unreadable = (e: unknown) => e instanceof Error && e.message === 'photo'

// A photo taken on a phone is several megabytes; it is shrunk to about
// 1280 px on the device before it is sent (side: another longest side,
// quality the JPEG's).
export function shrink(file: File | Blob, side = 1280, quality = 0.7): Promise<Blob> {
  return new Promise((resolve, reject) => {
    const img = new Image(), url = URL.createObjectURL(file)
    img.onload = () => {
      const k = Math.min(1, side / Math.max(img.width, img.height))
      const c = document.createElement('canvas')
      c.width = Math.round(img.width * k); c.height = Math.round(img.height * k)
      // a JPEG has no see-through: what is see-through in the picture turned
      // black, and a QR code with it (review d70f746 F18-26)
      const g = c.getContext('2d')!
      g.fillStyle = '#fff'; g.fillRect(0, 0, c.width, c.height)
      g.drawImage(img, 0, 0, c.width, c.height)
      URL.revokeObjectURL(url)
      c.toBlob(b => b ? resolve(b) : reject(new Error('photo')), 'image/jpeg', quality)
    }
    img.onerror = () => { URL.revokeObjectURL(url); reject(new Error('photo')) }
    img.src = url
  })
}

// shrinkTo keeps as much of a photo as fits in so many bytes: a supplier's
// note is read off it, so it starts at the longest side given (2,576 px,
// docs/INVOICE_SCAN_DESIGN.md §5) and gives up quality, then size.
export async function shrinkTo(file: File, side: number, bytes: number): Promise<Blob> {
  const tries: [number, number][] = [[side, 0.8], [side, 0.65], [Math.round(side * 0.8), 0.65], [Math.round(side * 0.62), 0.6], [1280, 0.6]]
  for (const [s, q] of tries) {
    const b = await shrink(file, s, q)
    if (b.size <= bytes) return b
  }
  return shrink(file, 1024, 0.5)
}
