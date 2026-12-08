// A checklist photo (docs/CHECKLIST_DESIGN.md §7.3): taken on the phone,
// shrunk to 1280 px, with the store, the person, the time and the item
// burnt into a band at the bottom, so that a photo carries where it is from
// wherever it goes.
export function watermark(file: Blob, lines: string[]): Promise<Blob> {
  return new Promise((resolve, reject) => {
    const img = new Image(), url = URL.createObjectURL(file)
    img.onload = () => {
      URL.revokeObjectURL(url)
      const k = Math.min(1, 1280 / Math.max(img.width, img.height))
      const c = document.createElement('canvas')
      c.width = Math.round(img.width * k); c.height = Math.round(img.height * k)
      const g = c.getContext('2d')!
      g.drawImage(img, 0, 0, c.width, c.height)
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
        resolve(b)
      }, 'image/jpeg', q)
      out(.72)
    }
    img.onerror = () => { URL.revokeObjectURL(url); reject(new Error('photo')) }
    img.src = url
  })
}
