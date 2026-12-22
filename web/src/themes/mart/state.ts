// What the page and its blocks share: the words searched for in the head,
// and the goods this customer adds most on this device (their usual buys,
// kept with the SDK's remember: up to 24, by how often).
import { reactive } from 'vue'
import { oftenBump, oftenRead, oftenText, remember } from '@hm/theme'

export const shop = reactive({ q: '', counts: new Map<number, number>() })

const MOST = 24
export function readUsual() { shop.counts = oftenRead(remember('usual')) }
// one more of a good: when 24 are kept, the one bought least and longest
// ago makes room for a new one
export function bump(id: number) {
  shop.counts = oftenBump(shop.counts, id, MOST)
  remember('usual', oftenText(shop.counts))
}
// to a category's goods on the page
export function toCategory(id: number) {
  shop.q = ''
  requestAnimationFrame(() => document.getElementById('mt-cat-' + id)?.scrollIntoView({ behavior: 'smooth', block: 'start' }))
}
