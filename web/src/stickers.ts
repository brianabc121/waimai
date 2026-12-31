// Stickers and GIFs in conversations (docs/STICKER_DESIGN.md): the panel's
// data, search, typing suggestions, favourites, the stickers that messages
// name, emoji, and the store membership's state that locks the GIFs.
import { reactive } from 'vue'
import { ApiError, del, get, once, post } from './api'
import { extend, intlTag, t } from './i18n'

export interface StickerView {
  id: number; kind: 'static' | 'gif'; name: string; meaning: string
  url?: string; panel?: string; still?: string; gif?: string // the message's file, the panel's, a GIF's still frame, a GIF for old phones
  w: number; h: number; ms?: number
  gone?: boolean // taken away for good: old messages say so
  off?: boolean // still shown in old messages, cannot be sent now
  lock?: boolean // this side may not send it (a store without the membership)
}
export interface StickerPack { id: number; name: string; icon: number; items: number[]; builtin?: boolean }
export interface StickerCat { id: number; name: string; cover: number; festival?: boolean; count: number }
export interface MembershipState {
  status: 'none' | 'active' | 'trial' | 'ended'; active: boolean; kind?: string; ends_at?: string; days_left?: number; soon?: boolean
}
export interface StickerPanelData {
  version: number; gifs: boolean; member?: MembershipState
  packs: StickerPack[]; cats: StickerCat[]; recent: number[]; recent_gif: number[]; favs: number[]; hot: number[]
  items: Record<string, StickerView>
}
export interface StickerList { items: StickerView[]; more: boolean; tags?: string[] }
export interface StickerSearch { static: StickerView[]; gif: StickerView[]; more: boolean; related: string[]; try?: string[] }

// StickerSide is whose panel it is: a customer's, a store's (the whole
// store's, Q13), the platform support's, or a rider's (the conversations of
// their orders, stickers only: Q9).
export type StickerSide = { kind: 'customer' } | { kind: 'store'; bid: number } | { kind: 'platform' } | { kind: 'rider' }
export const sideBase = (s: StickerSide) => s.kind === 'customer' ? '/customer/stickers' : s.kind === 'store' ? `/merchant/branches/${s.bid}/stickers`
  : s.kind === 'rider' ? '/rider/stickers' : '/admin/chat-stickers'

// ---- the stickers messages name, asked for together (§12.3) ----
const views = reactive<Record<string, StickerView>>({})
const asking = new Map<string, Set<number>>()
const inFlight = new Set<string>()
let flushTimer = 0
const vkey = (base: string, id: number) => base + '#' + id

export function stickerOf(side: StickerSide, id: number): StickerView | undefined { return views[vkey(sideBase(side), id)] }
function seed(base: string, vs: Iterable<StickerView>) { for (const v of vs) views[vkey(base, v.id)] = v }
export function seedStickers(side: StickerSide, vs: Iterable<StickerView>) { seed(sideBase(side), vs) }

// wantStickers asks for the stickers not known yet, fifty at a time.
export function wantStickers(side: StickerSide, ids: number[]) {
  const base = sideBase(side)
  const set = asking.get(base) ?? new Set<number>()
  for (const id of ids) if (id > 0 && !views[vkey(base, id)] && !inFlight.has(vkey(base, id))) set.add(id)
  if (!set.size) return
  asking.set(base, set)
  if (!flushTimer) flushTimer = window.setTimeout(flush, 0)
}
function flush() {
  flushTimer = 0
  for (const [base, set] of asking) {
    asking.delete(base)
    const ids = [...set]
    for (let i = 0; i < ids.length; i += 50) {
      const part = ids.slice(i, i + 50)
      part.forEach(id => inFlight.add(vkey(base, id)))
      get<{ items: StickerView[] }>(`${base}?ids=${part.join(',')}`).then(r => {
        seed(base, r.items)
        // one the server does not know is shown as gone
        for (const id of part) if (!views[vkey(base, id)]) views[vkey(base, id)] = { id, kind: 'static', name: '', meaning: '', w: 0, h: 0, gone: true }
      }).catch(() => null).finally(() => part.forEach(id => inFlight.delete(vkey(base, id))))
    }
  }
}

// ---- the panel ----
// The panel opens with what it had last time, and is read again each time it
// opens (its numbers change as the side sends).
const panels = reactive<Record<string, StickerPanelData>>({})
export const favSets = reactive<Record<string, number[]>>({})
export function panelOf(side: StickerSide): StickerPanelData | undefined { return panels[sideBase(side)] }
export async function loadPanel(side: StickerSide): Promise<StickerPanelData> {
  const base = sideBase(side)
  const p = await get<StickerPanelData>(base + '/panel')
  seed(base, Object.values(p.items ?? {}))
  panels[base] = p
  favSets[base] = p.favs
  return p
}
export const isFav = (side: StickerSide, id: number) => (favSets[sideBase(side)] ?? []).includes(id)
export async function setFav(side: StickerSide, id: number, on: boolean) {
  const base = sideBase(side)
  await (on ? post(`${base}/${id}/fav`) : del(`${base}/${id}/fav`))
  const now = (favSets[base] ?? []).filter(x => x !== id)
  favSets[base] = on ? [id, ...now] : now
  const p = panels[base]
  if (p) p.favs = favSets[base]
}

// noteSent puts what was just sent first in the side's own row, as the
// server will next time
export function noteSent(side: StickerSide, v: StickerView) {
  const p = panels[sideBase(side)]
  if (!p) return
  if (v.kind === 'gif') p.recent_gif = [v.id, ...p.recent_gif.filter(x => x !== v.id)].slice(0, 10)
  else p.recent = [v.id, ...p.recent.filter(x => x !== v.id)].slice(0, 10)
}

export async function searchStickers(side: StickerSide, q: string, page = 1, kind: 'all' | 'static' | 'gif' = 'all'): Promise<StickerSearch> {
  const base = sideBase(side)
  const r = await get<StickerSearch>(`${base}/search?q=${encodeURIComponent(q)}&kind=${kind}&page=${page}`)
  seed(base, [...r.static, ...r.gif])
  return r
}
export async function categoryOf(side: StickerSide, id: number, tag = '', page = 1): Promise<StickerList> {
  const base = sideBase(side)
  const r = await get<StickerList>(`${base}/categories/${id}?tag=${encodeURIComponent(tag)}&page=${page}`)
  seed(base, r.items)
  return r
}
export async function browseStickers(side: StickerSide, page: number): Promise<StickerList> {
  const base = sideBase(side)
  const r = await get<StickerList>(`${base}/browse?page=${page}`)
  seed(base, r.items)
  return r
}
// suggestions over the box: the same words are asked once per page
const suggested = new Map<string, StickerView[]>()
export async function suggestStickers(side: StickerSide, q: string): Promise<StickerView[]> {
  const base = sideBase(side), key = base + '|' + q
  const had = suggested.get(key)
  if (had) return had
  const r = await get<{ items: StickerView[] }>(`${base}/suggest?q=${encodeURIComponent(q)}`)
  seed(base, r.items)
  if (suggested.size > 200) suggested.clear()
  suggested.set(key, r.items)
  return r.items
}
// picked says a sticker was sent from a search or a suggestion: counted for
// how well the search does, nothing about who (§9.5)
export const stickerPicked = (side: StickerSide, q: string) => { void post(sideBase(side) + '/picked', { q }).catch(() => null) }

// ---- what this device remembers ----
function stored<T>(key: string, fallback: T): T { try { const v = localStorage.getItem(key); return v === null ? fallback : JSON.parse(v) } catch { return fallback } }
function store(key: string, v: unknown) { try { localStorage.setItem(key, JSON.stringify(v)) } catch { /* private mode */ } }
export const stickerPrefs = reactive({
  tab: stored<'emoji' | 'static' | 'gif'>('st-tab', 'static'),
  suggest: stored<boolean>('st-suggest', true), // typing suggestions (Q12), off for this device
  emoji: stored<string[]>('st-emoji', []), // emoji used lately (§6.6), kept on the phone only
})
export function setStickerTab(tab: 'emoji' | 'static' | 'gif') { stickerPrefs.tab = tab; store('st-tab', tab) }
export function setSuggest(on: boolean) { stickerPrefs.suggest = on; store('st-suggest', on) }
export function usedEmoji(e: string) { stickerPrefs.emoji = [e, ...stickerPrefs.emoji.filter(x => x !== e)].slice(0, 24); store('st-emoji', stickerPrefs.emoji) }

// Emoji the system's font draws (§6.6): faces, hands, hearts, food, and
// what goes with ordering and delivery. About two hundred.
export const emojiGroups: { key: string; list: string[] }[] = [
  { key: 'face', list: [...'😀😃😄😁😆😅🤣😂🙂😉😊😇🥰😍🤩😘😋😛😜🤪😝🤗🤭🤫🤔😐😑😶😏😒🙄😬😌😔😪🤤😴😷🤒🤕🥵🥶😵🤯🥳😎🤓🧐😕😟🙁😮😯😲😳🥺😦😧😨😰😥😢😭😱😖😣😞😓😩😫🥱😤😡😠🤬😈💀🤡👻👽🤖'] },
  { key: 'hand', list: [...'👍👎👌🤌✌🤞🤟🤘🤙👈👉👆👇☝✋🤚🖐🖖👋🙌👏🤝🙏💪✍🫶🫡'] },
  { key: 'heart', list: [...'❤🧡💛💚💙💜🤎🖤🤍💔❣💕💞💓💗💖💘💝💯💢💥💫💦💨🔥✨⭐🌟🎉🎊🎁🎈'] },
  { key: 'food', list: [...'🍚🍛🍜🍝🍲🥘🍱🍣🍤🍙🍘🍥🥟🥠🥡🍢🍡🍧🍨🍦🥧🧁🍰🎂🍮🍭🍬🍫🍿🍩🍪🌰🥜🍞🥐🥖🥨🥯🥞🧇🧀🍖🍗🥩🥓🍔🍟🍕🌭🥪🌮🌯🥗🥙🥚🍳🥣🍎🍊🍋🍌🍉🍇🍓🫐🍈🍒🍑🥭🍍🥥🥝🍅🥑🥦🌶🌽🥕🥔🍠🧄🧅🍄☕🍵🧋🥤🧃🍺🍻🥂🍷🥃🍸🍹🧉🍶🥢🍴🥄'] },
  { key: 'go', list: [...'🛵🏍🚲🚗🚕🚚🏃⏰⌛⏳📍🗺🏠🏢🏪📦🛍💰💳🧾📱📞💬🔔✅❌⚠❓❗🆗🆕🆓'] },
]

// ---- the store membership's state (§7.1, Q25) ----
export const memberBrief = reactive<{ bid: number; state: MembershipState | null; at: number }>({ bid: 0, state: null, at: 0 })
export async function loadMemberBrief(bid: number, fresh = false): Promise<MembershipState | null> {
  if (!fresh && memberBrief.bid === bid && memberBrief.state && Date.now() - memberBrief.at < 300000) return memberBrief.state
  const s = await once<MembershipState>(`/merchant/branches/${bid}/membership/brief`).catch(() => null)
  if (s) Object.assign(memberBrief, { bid, state: s, at: Date.now() })
  return s
}
export const memberDay = (s?: string) => s ? new Date(s).toLocaleDateString(intlTag(), { year: 'numeric', month: '2-digit', day: '2-digit' }) : ''

// stickerLine is a sticker message in one line: "[表情] 谢谢", "[动图] 催单中"
export function stickerLine(kind: string, text: string): string {
  const label = t(kind === 'sticker:gif' ? 'stk.kind_gif' : 'stk.kind_static')
  return text ? `${label} ${text}` : label
}
export function stickerError(e: unknown): string {
  if (e instanceof ApiError) {
    const key = 'stk.e_' + e.code, s = t(key)
    if (s !== key) return s
  }
  return (e as Error)?.message ?? ''
}

extend({
  'stk.kind_static': ['[表情]', '[Sticker]'], 'stk.kind_gif': ['[动图]', '[GIF]'],
  'stk.open': ['表情', 'Stickers'], 'stk.tab_emoji': ['表情符号', 'Emoji'], 'stk.tab_static': ['表情', 'Stickers'], 'stk.tab_gif': ['动图', 'GIFs'],
  'stk.search': ['搜索表情和动图', 'Search stickers and GIFs'], 'stk.search_static': ['搜索表情', 'Search stickers'], 'stk.recent': ['常用', 'Recent'], 'stk.favs': ['收藏', 'Favourites'],
  'stk.recent_emoji': ['最近使用', 'Recently used'], 'stk.no_recent': ['发过的会出现在这里', 'What you send shows here'],
  'stk.no_favs': ['长按表情或动图，点“收藏”，就会出现在这里', 'Press and hold a sticker and tap "Favourite" to keep it here'],
  'stk.cats': ['分类', 'Categories'], 'stk.hot': ['大家都在发', 'Popular now'], 'stk.all': ['全部', 'All'], 'stk.back': ['返回', 'Back'],
  'stk.loading': ['加载中…', 'Loading…'], 'stk.none_here': ['这里还没有', 'Nothing here yet'],
  'stk.related': ['相关：', 'Related:'], 'stk.not_found': ['没找到“{q}”，试试：', 'Nothing for "{q}". Try:'],
  'stk.found_static': ['表情', 'Stickers'], 'stk.found_gif': ['动图', 'GIFs'],
  'stk.emoji_face': ['笑脸', 'Faces'], 'stk.emoji_hand': ['手势', 'Hands'], 'stk.emoji_heart': ['心和庆祝', 'Hearts'],
  'stk.emoji_food': ['美食', 'Food'], 'stk.emoji_go': ['外卖和出行', 'Delivery'],
  'stk.fav': ['收藏', 'Favourite'], 'stk.unfav': ['取消收藏', 'Unfavourite'], 'stk.send': ['发送', 'Send'], 'stk.send_same': ['发送同款', 'Send this too'],
  'stk.gone': ['[这个表情已失效]', '[This sticker is no longer available]'], 'stk.off_note': ['这个表情已下架，不能再发', 'This sticker was taken down and cannot be sent'],
  'stk.play': ['播放', 'Play'],
  'stk.suggest_x': ['这次不用', 'Not now'], 'stk.suggest_on': ['打字时推荐表情', 'Suggest stickers as I type'],
  'stk.lock_bar': ['动图是商家会员功能，可以先看看', 'GIFs come with the store membership. Have a look first.'], 'stk.lock_more': ['了解商家会员', 'About the membership'],
  'stk.lock_title': ['发动图要开通商家会员', 'Sending GIFs needs the store membership'],
  'stk.lock_can': ['开通后全店都能发全部动图；顾客发来的动图照常能看；表情和表情符号一直免费。', 'With it, everyone at the store can send every GIF. GIFs from customers always show, and stickers and emoji stay free.'],
  'stk.lock_owner_go': ['联系平台开通', 'Ask the platform'], 'stk.lock_later': ['先不用', 'Not now'],
  'stk.lock_staff': ['开通要店主来操作，可以告诉店主在“商家会员”里联系平台。', 'The owner opens it: ask them to contact the platform under "Store membership".'],
  'stk.lock_ok': ['知道了', 'OK'], 'stk.lock_price': ['价格和开通方式', 'Price and how to open it'],
  'stk.e_STICKER_FAVS_FULL': ['收藏最多 100 个，先取消几个再收藏', 'At most 100 favourites. Remove some first.'],
  'stk.e_NOT_FOUND': ['这个表情找不到了', 'This sticker was not found'],
  'ch.err_CHAT_NEED_MEMBER': ['发动图要开通商家会员', 'Sending GIFs needs the store membership'],
  'ch.err_STICKER_GONE': ['这个表情不能用了', 'This sticker can no longer be sent'],
  'ch.err_STICKER_NOT_ALLOWED': ['这个表情不能在这里发', 'This sticker cannot be sent here'],
  // the membership's label and its banner (§7.1, Q25)
  'mbr.nav': ['商家会员', 'Store membership'], 'mbr.banner_x': ['今天不再提醒', 'Not again today'],
  'mbr.s.none': ['未开通', 'Not a member'], 'mbr.s.active': ['会员中', 'Member'], 'mbr.s.trial': ['试用中', 'Trial'], 'mbr.s.ended': ['已过期', 'Ended'],
  'mbr.records': ['开通记录', 'Records'], 'mbr.no_records': ['还没有开通过', 'Never opened yet'],
  'mbr.k.paid': ['付费', 'Paid'], 'mbr.k.trial': ['试用', 'Trial'], 'mbr.k.gift': ['赠送', 'Gift'],
  'mbr.stopped': ['{day} 提前结束：{r}', 'Ended early on {day}: {r}'],
  'mbr.label_on': ['商家会员 · 到 {day}', 'Store member · until {day}'], 'mbr.label_trial': ['商家会员试用 · 到 {day}', 'Membership trial · until {day}'],
  'mbr.label_none': ['未开通商家会员', 'No store membership'],
  'mbr.banner': ['商家会员 {day} 到期，还剩 {n} 天。到期后不能发动图。', 'The store membership ends on {day}, in {n} days. GIFs cannot be sent after that.'],
  'mbr.banner_go': ['去续期', 'Renew'],
  'mbr.ask_text': ['我想开通商家会员（{store}）', 'I would like the store membership ({store})'],
  'mbr.price_ask': ['请联系平台客服', 'Please contact platform support'],
  'stk.lock_customer': ['这个动图现在不能发', 'This GIF cannot be sent now'],
})
