// What the page and its blocks share: the words searched for in the head,
// and the goods this customer adds most on this device (their usual buys,
// kept with the SDK's remember: up to 24, by how often).
import { reactive } from 'vue'
import { remember } from '@hm/theme'

export const shop = reactive({ q: '', counts: new Map<number, number>() })

const MOST = 24
export function readUsual() {
  const out = new Map<number, number>()
  for (const part of remember('usual').split(',')) {
    const [id, n] = part.split(':').map(Number)
    if (id > 0 && n > 0) out.set(id, n)
  }
  shop.counts = out
}
export function bump(id: number) {
  const m = new Map(shop.counts)
  m.set(id, (m.get(id) ?? 0) + 1)
  const top = [...m].sort((a, b) => b[1] - a[1]).slice(0, MOST)
  shop.counts = new Map(top)
  remember('usual', top.map(([i, n]) => `${i}:${n}`).join(','))
}
// to a category's goods on the page
export function toCategory(id: number) {
  shop.q = ''
  requestAnimationFrame(() => document.getElementById('mt-cat-' + id)?.scrollIntoView({ behavior: 'smooth', block: 'start' }))
}
