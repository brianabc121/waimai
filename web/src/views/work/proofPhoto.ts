// A checklist photo (docs/CHECKLIST_DESIGN.md §7.3): taken on the phone,
// shrunk to 1280 px, with the store, the person, the time and the item
// burnt into a band at the bottom, so that a photo carries where it is from
// wherever it goes. Its perceptual hash (§10) is worked out from the picture
// before the band, so that the same picture sent again is known whatever
// time is printed on it.
export interface Proof { photo: Blob; hash: string }

export function watermark(file: Blob, lines: string[]): Promise<Proof> {
  return new Promise((resolve, reject) => {
    const img = new Image(), url = URL.createObjectURL(file)
    img.onload = () => {
      URL.revokeObjectURL(url)
      const k = Math.min(1, 1280 / Math.max(img.width, img.height))
      const c = document.createElement('canvas')
      c.width = Math.round(img.width * k); c.height = Math.round(img.height * k)
      const g = c.getContext('2d')!
      g.drawImage(img, 0, 0, c.width, c.height)
      const hash = dhash(c)
      const size = Math.max(14, Math.round(c.width / 34)), lh = Math.round(size * 1.35), pad = Math.round(size * .6)
      const band = lines.length * lh + pad * 2
      g.fillStyle = 'rgba(0, 0, 0, .5)'
      g.fillRect(0, c.height - band, c.width, band)
      g.fillStyle = '#fff'
      g.font = `600 ${size}px system-ui, -apple-system, "PingFang SC", "Noto Sans", sans-serif`
      g.textBaseline = 'top'
      lines.forEach((l, i) => g.fillText(l, pad, c.height - band + pad + i * lh, c.width - pad * 2))
      const out = (q: number) => c.toBlob(b => {
        if (!b) return reject(new Error('photo'))
        // the server takes up to 600 KB
        if (b.size > 590 * 1024 && q > .4) return out(q - .15)
        resolve({ photo: b, hash })
      }, 'image/jpeg', q)
      out(.72)
    }
    img.onerror = () => { URL.revokeObjectURL(url); reject(new Error('photo')) }
    img.src = url
  })
}

// dhash is a picture's difference hash: 9×8 grey pixels, a bit for each
// pixel brighter than the one on its right; 16 hex digits.
export function dhash(src: CanvasImageSource): string {
  const c = document.createElement('canvas')
  c.width = 9; c.height = 8
  const g = c.getContext('2d', { willReadFrequently: true })!
  g.drawImage(src, 0, 0, 9, 8)
  const d = g.getImageData(0, 0, 9, 8).data
  const grey = (x: number, y: number) => { const i = (y * 9 + x) * 4; return d[i] * .299 + d[i + 1] * .587 + d[i + 2] * .114 }
  return dbits((x, y) => grey(x, y))
}

// dbits turns 9×8 brightnesses into the hash (apart for its test).
export function dbits(at: (x: number, y: number) => number): string {
  let hex = ''
  for (let y = 0; y < 8; y++) {
    let byte = 0
    for (let x = 0; x < 8; x++) byte = (byte << 1) | (at(x, y) > at(x + 1, y) ? 1 : 0)
    hex += byte.toString(16).padStart(2, '0')
  }
  return hex
}
