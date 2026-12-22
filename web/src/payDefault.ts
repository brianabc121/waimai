// The way of paying a desk's box starts on: the one it has, when the store
// takes money that way, else the first the store does take (cash, card, an
// online channel). A store that takes no cash had its box on "cash" all the
// same, with the list showing nothing chosen, and the first press was refused
// in English (review 5b80f72 F08-10).
// Only the three ways a desk takes money now are the store's to allow: a box
// on anything else (a parcel's "cod", paid when it is picked up) is left as it
// is. It was taken for a way the store does not take, so choosing 到付 jumped
// back to cash and the next press wrote the parcel paid in cash (review
// 21f1e0c F01-1).
export interface PayWays { cash?: boolean; card?: boolean; channels: { id: number }[] }
const TAKEN_NOW = ['cash', 'card', 'online']

export function allowedPay<T extends { type: string; channel_id: number }>(o: PayWays | null | undefined, cur: T): T {
  if (!o || !TAKEN_NOW.includes(cur.type)) return cur
  const ok = (k: string) => k === 'cash' ? o.cash !== false : k === 'card' ? !!o.card : k === 'online' && o.channels.length > 0
  const type = ok(cur.type) ? cur.type : TAKEN_NOW.find(ok) ?? cur.type
  const channel_id = type !== 'online' ? cur.channel_id : o.channels.some(c => c.id === cur.channel_id) ? cur.channel_id : o.channels[0]?.id ?? 0
  return type === cur.type && channel_id === cur.channel_id ? cur : { ...cur, type, channel_id }
}
