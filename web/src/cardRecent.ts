// The products a customer looked at lately on a store's page, kept in this
// browser only (docs/CARD_MESSAGE_DESIGN.md §6.1: "最近看过的", never sent anywhere).
const KEY = (slug: string) => 'cm-recent:' + slug
const KEEP = 12

export function recentItems(slug: string): number[] {
  try { return (JSON.parse(localStorage.getItem(KEY(slug)) || '[]') as unknown[]).map(Number).filter(n => n > 0).slice(0, KEEP) } catch { return [] }
}
export function sawItem(slug: string, id: number) {
  if (!slug || !(id > 0)) return
  try { localStorage.setItem(KEY(slug), JSON.stringify([id, ...recentItems(slug).filter(x => x !== id)].slice(0, KEEP))) } catch { /* a private window */ }
}
