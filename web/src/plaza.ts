// The plaza (docs/FEED_PLAZA_DESIGN.md §7–§10): the cities and their posts,
// what customers write there, people's pages, privacy, blocking, closing an
// account; what the pages read and send, and their texts.
import type { OpsProfile } from './ops'
import { reactive, ref } from 'vue'
import { ApiError, del, get, newKey, post, put } from './api'
import { sendFile } from './directUpload'
import { extend, intlTag, locale, t } from './i18n'
import { mall } from './mall'
import type { CardView } from './cards'
import type { PersonFollow } from './follows'
import { communityError, type FeedPost, type PostFace, type PostMedia } from './posts'
import { reading, readingCity } from './postStats'

// radius_km: the city is read with what is this far from its middle (docs/PLAZA_RADIUS_DESIGN.md §5.2)
// places: the cities of the addresses merged into it, when more than one (§5.5)
export interface PlazaCity { id: number; name: string; country: string; stores: number; open: boolean; mode: 'open' | 'stores' | 'closed'; state: string; age_min: number; phone?: string; slug: string; radius_km: number; places?: string[]; center?: [number, number]
  // spots: the cities of the addresses its stores are in, the busiest first, each with its province
  // (§14.4); spot: the one of them it is looked at by, whose name is then the city's
  spots?: PlazaSpot[]; spot?: PlazaSpot }
export interface PlazaSpot { province: string; city: string; name: string; stores: number }
export interface PlazaCountry { code: string; cities: PlazaCity[] }
// here: the city of the addresses the customer is in, when their position says it
export interface PlazaCityList { countries: PlazaCountry[]; current: PlazaCity | null; by: '' | 'position' | 'order' | 'last'; here?: PlazaSpot; paused?: boolean }
// hot_tab: the city has the tab "热门" (docs/PLAZA_HEAT_DESIGN.md §7.2), and
// hot_scopes its lists: the city's, the country's, everywhere's
// (docs/PLAZA_RECO_DESIGN.md RC33). Of "推荐": cursor, what the next ten are
// asked for with (RC65). Where the city's own ran out is not told: the list
// goes on with what is from further away, nothing between them (brian 2026-12-27)
export type HotScope = 'city' | 'country' | 'world'
export interface PlazaPage { posts: FeedPost[]; more: boolean; city: PlazaCity; paused?: boolean; hot_tab?: boolean; hot_scopes?: HotScope[]
  cursor?: string
  // pick: the reader is to be asked what they like, once (recoMine.ts)
  pick?: boolean }
export interface PostPhoto { url: string; w: number; h: number }
export interface TagOrderItem { id: number; name: string; name_en?: string }
// open: its city's plaza takes posts now, for "晒一晒" on the order (§15)
export interface TagOrder { order_no: string; store: PostFace; brand_id: number; plaza_id: number; at: string; items: TagOrderItem[]; open?: boolean }
export interface CustomerPostIn {
  // photos, or a video of theirs (docs/PLAZA_VIDEO_DESIGN.md)
  body: string; photos: PostPhoto[]; video?: PostMedia; topic: string; order_no: string; items: number[]
  at?: [number, number] | null; plaza_id: number; anyway?: boolean; lang?: string
  // "只给附近的人看": it never leaves its city (docs/PLAZA_RECO_DESIGN.md RC6)
  near_only?: boolean
  // a news passed on (docs/NEWS_DESIGN.md §5.5)
  news_id?: number
}
export interface PersonPage {
  handle: string; name: string; avatar: boolean; city?: string; posts: number; likes: number; hidden: boolean
  // their level as others see it (docs/USER_LEVEL_DESIGN.md §9.4); none shows nothing
  lv?: number
  // the line about themselves and the cover of the page (docs/PROFILE_MOMENTS_DESIGN.md §6.2)
  bio?: string; cover?: string
  visibility: 'all' | 'month' | 'self'; stores: PostFace[]; grid: FeedPost[]; more: boolean; mine?: boolean; blocked?: boolean
  // whether the reader may write to them in private (dm.ts): they follow each other, or are in a group together
  dm?: { can: boolean; why?: string }
  // what they have up in the second-hand channel
  selling?: number
  // whom they follow and who follows them, and how the reader stands to them (docs/FOLLOW_DESIGN.md §6, §10)
  follow?: PersonFollow
  // an account of the platform: said at the top of its page whatever its label (docs/OPS_API_DESIGN.md YY13)
  ops?: OpsProfile
}
// search: search engines may show what they write (docs/SEO_DESIGN.md §8.5)
// shops_see: stores they deal with see their posts when they tap their picture (docs/PROFILE_MOMENTS_DESIGN.md §6.3)
export interface Privacy { visibility: 'all' | 'month' | 'self'; show_city: boolean; show_stores: boolean; search: boolean; shops_see: boolean
  dm_who: 'mates' | 'contacts' | 'none' // who may begin a private chat (dm.ts)
  strangers_tell: boolean // whether new 陌生消息 are told of (docs/CONTACTS_DESIGN.md)
  far: boolean // their hot posts are read in cities further away (docs/PLAZA_HEAT_DESIGN.md §8)
  // following (docs/FOLLOW_DESIGN.md GS66): others may follow them; others may open their lists of
  // following and followers; they may be suggested to others; they are told of new followers
  follow_ok?: boolean; lists_public?: boolean; suggest_ok?: boolean; fans_notify?: boolean; tell_posted?: boolean
  // the platform's accounts may comment on their posts, follow and write to them (docs/OPS_API_DESIGN.md YY18)
  ops_ok?: boolean
}
export interface BlockList { people: { handle: string; name: string; avatar: boolean; at: string }[]; brands: { id: number; store: PostFace; at: string }[] }

// the topics of the plaza (§7.2): "" is all of them, "store" the stores' posts
export const PLAZA_TOPICS = ['', 'video', 'show', 'ask', 'new', 'deal', 'store'] as const
// the topic a link asks for; one the plaza has no more ("run", 拼单, till 2027-01) is 全部
export const topicAsked = (k: unknown) => (PLAZA_TOPICS as readonly unknown[]).includes(k) ? String(k) : ''
// what a customer picks when writing
export const WRITE_TOPICS = ['show', 'ask', 'new', 'deal'] as const
export const PHOTOS_MAX = 9
export const TAG_ITEMS_MAX = 6
export const EDIT_MINUTES = 15

// where the customer is: the marketplace's place (§10.3), never asked again here
export function here(): [number, number] | null {
  const l = mall.loc
  return l && l.source !== 'region' && typeof l.lat === 'number' && typeof l.lng === 'number' ? [l.lat, l.lng] : null
}
const at = () => { const h = here(); return h ? `lat=${h[0]}&lng=${h[1]}` : '' }
const lang = () => `lang=${encodeURIComponent(locale.value)}`

// ---- the city the customer looks at: chosen here, kept on this device ----
const KEY = 'plaza_city', SPOT = 'plaza_spot'
// Several cities of the addresses are one city of the plaza (Makati, Pasay):
// which of them was chosen is kept too, for its name alone (§14.4). name: as
// every language writes it, "" when it goes by the plaza's own name
interface ChosenSpot { id: number; province: string; city: string; name: string }
function keptSpot(): ChosenSpot | null {
  try {
    const s = JSON.parse(localStorage.getItem(SPOT) || 'null')
    return s && typeof s.id === 'number' && typeof s.city === 'string' ? { id: s.id, province: String(s.province ?? ''), city: s.city, name: String(s.name ?? '') } : null
  } catch { return null }
}
export const plaza = reactive<{ city: number; spot: ChosenSpot | null }>({ city: (() => { try { return Number(localStorage.getItem(KEY)) || 0 } catch { return 0 } })(), spot: keptSpot() })
readingCity(plaza.city)
export function chooseCity(c: PlazaCity) {
  // opened by its address or the like, with none of its cities said: the one chosen before stays
  if (c.spot) plaza.spot = { id: c.id, province: c.spot.province, city: c.spot.city, name: c.spot.name === c.spot.city ? c.spot.name : '' }
  else if (plaza.spot?.id !== c.id) plaza.spot = null
  plaza.city = c.id
  readingCity(c.id, here())
  try {
    localStorage.setItem(KEY, String(c.id))
    if (plaza.spot) localStorage.setItem(SPOT, JSON.stringify(plaza.spot)); else localStorage.removeItem(SPOT)
  } catch { /* a private window */ }
}
// a city of the plaza under the name it is looked at by: the city of the
// addresses chosen here, else the one the customer is in, else its own name
export function seenAs(c: PlazaCity, l: PlazaCityList | null): PlazaCity {
  const k = plaza.spot
  const s = (k?.id === c.id && c.spots?.find(x => x.province === k.province && x.city === k.city)) || (l?.by === 'position' && l.current?.id === c.id ? l.here : undefined)
  return s ? { ...c, name: s.name, spot: s } : c
}
// the city read: the one chosen on this device, else where the customer is
function readCity(l: PlazaCityList): PlazaCity | null {
  const c = l.countries.flatMap(x => x.cities).find(x => x.open && x.id === plaza.city) ?? (l.current?.open ? l.current : null)
  return c && seenAs(c, l)
}

// a city's own address (docs/SEO_DESIGN.md §8.7)
export const plazaPath = (c: PlazaCity) => c.slug ? `/plaza/${c.country.toLowerCase()}/${c.slug}` : '/plaza'

export const plazaCities = () => get<PlazaCityList>(`/plaza/cities?${at()}&${lang()}`)
// the city chosen here, for the left column of a page in the plaza on a
// computer (docs/PLAZA_PC_DESIGN.md §5); the list is read once a visit
let citiesOnce: Promise<PlazaCityList> | null = null
export async function chosenCity(): Promise<PlazaCity | null> {
  citiesOnce ??= plazaCities().catch(e => { citiesOnce = null; throw e })
  return readCity(await citiesOnce)
}
// far: what is past the city's circle, in its country (PLAZA_RADIUS_DESIGN §6.4).
// cursor: of "推荐", the reading the next ten belong to; of "附近", where the
// page before ended (then not by offset); scope: of "热门",
// which list; sort: of "附近", near for the nearest first
export function plazaFeed(id: number, q: { tab: string; topic: string; q: string; offset: number; far?: boolean; cursor?: string; scope?: string; sort?: string }) {
  // the city read now: what is seen and opened is counted for it (postStats.ts)
  readingCity(id, here())
  const cursor = q.far ? '' : q.cursor ?? ''
  const p = new URLSearchParams({ tab: q.tab, topic: q.topic, q: q.q, offset: cursor ? '0' : String(q.offset), lang: locale.value })
  if (q.far) p.set('far', '1')
  if (cursor) p.set('cursor', cursor)
  // two of its batches of ten at a time: a phone shows ten in a screen and a half
  if (q.tab === 'rec' && !q.far) p.set('sets', '2')
  if (q.scope && q.scope !== 'city' && q.tab === 'hot') p.set('scope', q.scope)
  if (q.sort && q.tab === 'new' && !q.far) p.set('sort', q.sort)
  const h = here()
  if (h) { p.set('lat', String(h[0])); p.set('lng', String(h[1])) }
  return get<PlazaPage>(`/plaza/${id}/feed?${p}`).then(page => {
    // another city was chosen meanwhile: this one is not read any more (review d70f746 F12-4)
    if (reading.city === id) readingCity(id, here(), page.city.name)
    return page
  })
}
// where a post would go (PLAZA_RADIUS_DESIGN §7): about the store of an order,
// or from a point of the customer's, or the city they look at
export interface PostWhere { city: PlazaCity | null; area: string; by: 'store' | 'position' | 'address' | 'order' | 'city' }
export function postWhere(q: { at?: [number, number] | null; city?: number; order?: string }) {
  const p = new URLSearchParams({ lang: locale.value })
  if (q.at) { p.set('lat', String(q.at[0])); p.set('lng', String(q.at[1])) }
  if (q.city) p.set('city', String(q.city))
  if (q.order) p.set('order', q.order)
  return get<PostWhere>(`/customer/posts/where?${p}`)
}

// the city the plaza's three channels are read in (PLAZA_RADIUS_DESIGN
// §6.5): the one chosen on this device, else where the customer is
export function channelCity() {
  const list = ref<PlazaCityList | null>(null)
  const city = ref<PlazaCity | null>(null)
  const choosing = ref(false)
  async function init() {
    try {
      const l = await plazaCities()
      list.value = l
      city.value = readCity(l)
    } catch { /* the channel reads around the reader then */ }
    return city.value
  }
  function pick(c: PlazaCity) { chooseCity(c); city.value = seenAs(c, list.value); choosing.value = false }
  return { list, city, choosing, init, pick }
}

// how far a card says it is: whole km, 0 for "within one" (§6.3)
export const kmName = (km: number) => km < 1 ? t('pz.km_in1') : t('pz.km', { km })

export const personPage = (handle: string, offset = 0) => get<PersonPage>(`/people/${encodeURIComponent(handle)}?offset=${offset}&${lang()}`)
export const createPost = (p: CustomerPostIn, key = newKey()) => post<{ id: number; status: string }>('/customer/posts', p, { 'Idempotency-Key': key })
export const editMyPost = (id: number, p: CustomerPostIn) => put<{ id: number; status: string }>(`/customer/posts/${id}`, p)
export const deleteMyPost = (id: number) => del(`/customer/posts/${id}`)
export const deleteCommentOnMine = (postID: number, id: number) => del(`/customer/posts/${postID}/comments/${id}`)
export const tagOrders = () => get<{ orders: TagOrder[] }>('/customer/posts/tag-orders').then(r => r.orders)
export const myPrivacy = () => get<Privacy>('/customer/community/privacy')
export const savePrivacy = (p: Privacy) => put<Privacy>('/customer/community/privacy', p)
export const myBlocks = () => get<BlockList>('/customer/community/blocks')
export const blockPerson = (handle: string, on: boolean) => put(`/people/${encodeURIComponent(handle)}/block`, { on })
export const hideBrand = (id: number, on: boolean) => put(`/customer/community/hidden-brands/${id}`, { on })
export const closeAccount = (confirm: string) => post('/customer/close', { confirm })
export const reportPerson = (handle: string, reason: string, note: string) => post('/community/reports', { kind: 'person', handle, reason, note })

// ---- a picture of a post: drawn again (no EXIF, no place), a JPEG of at most 1 MB (§8.2, §18.3) ----
const EDGE = 1600, MAX = 1 << 20
function load(file: Blob): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const img = new Image(), url = URL.createObjectURL(file)
    img.onload = () => { URL.revokeObjectURL(url); resolve(img) }
    img.onerror = () => { URL.revokeObjectURL(url); reject(new Error('bad picture')) }
    img.src = url
  })
}
export async function postPhoto(file: File): Promise<PostPhoto> {
  const img = await load(file)
  let edge = EDGE
  for (let i = 0; ; i++) {
    const k = Math.min(1, edge / Math.max(img.naturalWidth, img.naturalHeight))
    const w = Math.max(1, Math.round(img.naturalWidth * k)), h = Math.max(1, Math.round(img.naturalHeight * k))
    const c = document.createElement('canvas')
    c.width = w; c.height = h
    const g = c.getContext('2d')!
    g.fillStyle = '#fff'; g.fillRect(0, 0, w, h)
    g.drawImage(img, 0, 0, w, h)
    const blob = await new Promise<Blob | null>(done => c.toBlob(done, 'image/jpeg', i < 2 ? 0.85 : 0.75))
    if (!blob) throw new Error('bad picture')
    if (blob.size <= MAX || i >= 4) {
      return sendFile<PostPhoto>(`/customer/post-photos?w=${w}&h=${h}`, 'post_photo', new File([blob], 'p.jpg', { type: 'image/jpeg' }))
    }
    edge = Math.round(edge * 0.8)
  }
}

// ---- what a post shows in the plaza ----
// cover: the first picture (or a video's poster), at most 4:5 tall
export function coverOf(p: FeedPost): { url: string; ratio: number } | null {
  const m = p.media[0]
  if (!m) return null
  // a video on its way has no still of its own yet, only a cover they chose
  const url = m.t !== 'video' ? m.url : m.way && m.way.state !== 'ready' && m.poster === m.url + '/poster' ? '' : m.poster ?? ''
  if (!url) return null
  const r = m.w && m.h ? m.w / m.h : 1
  return { url, ratio: Math.max(r, 0.8) }
}
export const topicName = (k: string) => t('pz.topic.' + (k || 'all'))
export const canEdit = (p: FeedPost) => !!p.mine && !!p.edit_until && new Date(p.edit_until).getTime() > Date.now()
export const personPath = (handle: string) => `/u/${encodeURIComponent(handle)}`
export const itemName = (v: CardView | TagOrderItem) => (locale.value.startsWith('zh') ? v.name : ('name_en' in v && v.name_en) || v.name) ?? ''

// plazaError says plainly what stopped it (§12.6), on top of what posts.ts says
export function plazaError(e: unknown): string {
  if (e instanceof ApiError) {
    const d = e.details ?? {}
    switch (e.code) {
      case 'PLAZA_STORES_ONLY': return t('pz.e_stores_only')
      case 'PLAZA_NOT_HERE': return t('pz.e_not_here')
      case 'PLAZA_UNKNOWN': return t('pz.e_unknown')
      case 'PLAZA_CLOSED': case 'PLAZA_NOT_FOUND': return t('pz.e_closed')
      case 'PLAZA_READONLY': return t('pz.e_readonly', { city: String(d.city ?? '') })
      case 'PLAZA_PHONE': return t('pz.e_phone', { prefix: String(d.prefix ?? '') })
      case 'COMMUNITY_PAUSED': return t('pz.e_paused')
      case 'TOO_SOON': if (d.slow) return t('pz.e_slow', { city: String(d.city ?? ''), n: Math.ceil(Number(d.wait_secs ?? 60) / 60) }); break
      case 'TAG_NOT_YOURS': return t('pz.e_tag')
      case 'EDIT_LATE': return t('pz.e_edit_late')
      case 'NAME_TOO_SOON': return t('pz.e_name_soon', { day: d.next ? new Date(d.next).toLocaleDateString(intlTag()) : '' })
      case 'PERSON_NOT_FOUND': return t('pz.e_person')
      case 'ACCOUNT_HAS_BALANCE': return t('pz.e_close_balance')
      case 'ACCOUNT_HAS_ORDERS': return t('pz.e_close_orders')
      case 'ACCOUNT_STOPPED': return t('pz.e_close_stopped')
      case 'PHOTO_SAME': return t('pz.e_photo_same')
    }
  }
  return communityError(e)
}

extend({
  'pz.title': ['附近广场', 'Plaza nearby'],
  // the plaza's "我的" menu on a computer (docs/PLAZA_PC_DESIGN.md §21); the page itself is personHire.ts
  'hp.nav': ['我的招聘', 'My hiring'],
  // the top (§7.2)
  'pz.t.rec': ['推荐', 'For you'], 'pz.t.new': ['附近', 'Nearby'],
  'pz.sort.new': ['最新', 'Newest'], 'pz.sort.near': ['离我最近', 'Nearest'],
  'pz.hs.city': ['本城', 'This city'], 'pz.hs.country': ['全国', 'Nationwide'], 'pz.hs.world': ['各地', 'Everywhere'],
  // hot posts read in cities further away (docs/PLAZA_HEAT_DESIGN.md §7)
  'pz.t.hot': ['热门', 'Hot'],
  'pz.hot': ['热门', 'Hot'], 'pz.hot_n': ['热门 {n}', 'Hot {n}'],
  'pz.from': ['来自{city}', 'From {city}'],
  'pz.none_hot': ['这里最近还没有热门动态', 'No hot posts here lately'],
  'pz.topic.all': ['全部', 'All'], 'pz.topic.video': ['视频', 'Videos'], 'pz.topic.show': ['晒单', 'Show & tell'], 'pz.topic.ask': ['求推荐', 'Ask'],
  'pz.topic.new': ['新店', 'New places'], 'pz.topic.deal': ['优惠', 'Deals'], 'pz.topic.store': ['商家动态', 'From stores'],
  // a meetup's post (docs/MEETUP_DESIGN.md HZ13)
  'pz.topic.meetup': ['活动', 'Events'],
  'pz.search': ['搜索', 'Search'], 'pz.search_ph': ['搜店名、商品、话题', 'Stores, items or topics'],
  'pz.choose_city': ['选择城市', 'Choose a city'],
  'pz.write': ['发言', 'Post'],
  'pz.none': ['这里还没有内容', 'Nothing here yet'],
  'pz.empty_t': ['这里还很安静', 'It is quiet here so far'],
  'pz.empty_s': ['店铺的新品、优惠和大家的晒单会出现在这里', 'New items and offers from stores, and what people share, show up here'],
  'pz.go_mall': ['去首页逛逛', 'Browse stores'],
  'pz.none_q': ['没有找到相关内容', 'Nothing found'],
  'pz.end': ['没有更多了', 'That is all'],
  'pz.store_tag': ['商家', 'Store'],
  'pz.coupon': ['券', 'Coupon'],
  'pz.ordered': ['已下单 · {name}', 'Ordered · {name}'],
  'pz.ordered_tag': ['已下单', 'Ordered'],
  'pz.paused': ['社区暂时只能看，不能发言和评论', 'For now the community can be read but not written in'],
  'pz.stores_only': ['这里暂时只有商家动态', 'Only the stores post here for now'],
  'pz.readonly': ['{city} 广场暂时只能看', 'The {city} plaza is read-only for now'],
  'pz.slow': ['{city} 广场发言变慢了，请慢慢聊', 'The {city} plaza is slowed down for now'],
  // the cities (§10.3)
  'pz.cities': ['切换城市', 'Choose a city'],
  'pz.stores_n': ['{n} 家店', '{n} stores'],
  'pz.soon': ['即将开放', 'Coming soon'],
  'pz.only_stores': ['只开放商家动态', 'Stores only'],
  'pz.phone_only': ['{prefix} 号码才能发言', '{prefix} numbers can write'],
  'pz.no_cities': ['还没有开放的城市', 'No city is open yet'],
  'pz.pick_hint': ['选一个城市，看看附近的人在吃什么', 'Pick a city and see what people eat nearby'],
  // the post's page (§7.4)
  'pz.same_title': ['TA 点的同款', 'What they had'],
  'pz.same': ['同款', 'Order this'],
  'pz.enter': ['进店', 'Open'],
  'pz.order_now': ['进店点单', 'Order from this store'],
  'pz.report_block': ['顺便拉黑 TA', 'Block them too'],
  'pz.share': ['分享', 'Share'], 'pz.copied': ['链接已复制', 'Link copied'], 'pz.copy_link': ['复制链接', 'Copy the link'],
  'pz.copy_failed': ['没能复制，请手动复制：{url}', 'Could not copy. Copy it yourself: {url}'],
  'pz.block': ['拉黑 TA', 'Block'], 'pz.unblock': ['移出黑名单', 'Unblock'],
  'pz.block_confirm': ['拉黑后你们互相看不到对方的发言，对方不会收到通知。确定拉黑？', 'You will not see each other\'s posts and comments; they are not told. Block?'],
  'pz.blocked': ['已拉黑', 'Blocked'], 'pz.unblocked': ['已移出黑名单', 'Unblocked'],
  'pz.hide_store': ['不看这家店', 'Hide this store'], 'pz.hide_store_confirm': ['广场里不再显示这家店的动态，店铺页照常能看。确定？', 'Its posts no longer show in the plaza; its page still does. Hide?'],
  'pz.hidden_store': ['已不看这家店', 'Store hidden'],
  'pz.edit': ['编辑', 'Edit'], 'pz.delete': ['删除', 'Delete'],
  'pz.delete_confirm': ['删除后大家都看不到了，确定删除？', 'Nobody will see it any more. Delete?'],
  'pz.deleted': ['已删除', 'Deleted'],
  'pz.cm_delete': ['删除这条评论', 'Delete this comment'],
  'pz.cm_delete_confirm': ['删除你动态下的这条评论？', 'Delete this comment under your post?'],
  'pz.in_city': ['{city}', '{city}'],
  'pz.plaza_held': ['审核中，通过后进入广场', 'Being checked; it joins the plaza once checked'],
  // writing (§8)
  'pz.write_title': ['发言', 'New post'], 'pz.edit_title': ['编辑发言', 'Edit post'],
  'pz.cancel': ['取消', 'Cancel'], 'pz.publish': ['发布', 'Post'], 'pz.save': ['保存', 'Save'],
  'pz.body_ph': ['分享你吃到的好东西，或者问问大家…', 'Share something good you had, or ask around…'],
  'pz.add_photo': ['加图片', 'Add pictures'], 'pz.photos_left': ['还能加 {n} 张', '{n} more'],
  'pz.topic': ['话题', 'Topic'],
  'pz.tag': ['标店铺', 'Tag a store'], 'pz.tag_none': ['不标', 'None'], 'pz.tag_hint': ['只能选 90 天内下过单的店', 'Stores you ordered from in the last 90 days'],
  'pz.tag_title': ['选你点过的店', 'A store you ordered from'],
  'pz.tag_sub': ['只列 90 天内完成的订单', 'Orders finished in the last 90 days'],
  'pz.tag_items': ['{n} 件', '{n} items'],
  'pz.tag_private': ['别人只看到“已下单”，看不到订单号、金额、地址和时间', 'Others see "Ordered" only: never the order number, total, address or time'],
  'pz.tag_ok': ['确定', 'Done'],
  'pz.tag_empty': ['90 天内没有完成的订单', 'No order finished in the last 90 days'],
  'pz.same_pick': ['同款', 'What you had'], 'pz.same_hint': ['最多选 6 件', '6 at most'],
  'pz.to': ['发到', 'Posts to'], 'pz.to_store_city': ['店铺所在城市', 'The store\'s city'], 'pz.to_here': ['你所在的城市', 'Where you are'],
  'pz.write_note': ['不能留手机号、微信号、链接。照片里的拍摄位置会自动去掉', 'No phone numbers, WeChat or links. Where a photo was taken is removed.'],
  // a video (docs/PLAZA_VIDEO_DESIGN.md §6, 效果图 02)
  'pz.pick_photo': ['照片', 'Pictures'], 'pz.pick_photo_n': ['最多 {n} 张', 'Up to {n}'],
  'pz.pick_video': ['视频', 'Video'], 'pz.pick_video_n': ['1 条，最长 {n} 分钟', 'One, up to {n} minutes'],
  'pz.posted_video': ['写好了，视频好了就自动发出去', 'Saved: it goes out once the video is ready'],
  'pz.need_body': ['写点什么，或者加一张图片', 'Write something or add a picture'],
  'pz.need_topic': ['选一个话题', 'Pick a topic'],
  'pz.posted': ['已发布', 'Posted'],
  'pz.posted_check': ['已发出，审核通过后大家就能看到', 'Sent. Everyone sees it once it is checked.'],
  'pz.uploading': ['正在上传…', 'Uploading…'],
  'pz.photo_failed': ['这张图片传不上去，换一张试试', 'This picture did not upload; try another'],
  'pz.edit_until': ['{time} 前可以修改', 'Can be changed until {time}'],
  'pz.need_order': ['要先有一张完成的订单才能发言和评论', 'You can post and comment once you have had an order'],
  'pz.discard': ['放弃这次编辑？', 'Discard this post?'],
  // a city and 100 km around it (docs/PLAZA_RADIUS_DESIGN.md)
  'pz.km': ['{km} 公里', '{km} km'], 'pz.km_in1': ['1 公里内', 'Within 1 km'],
  'pz.radius': ['附近 {km} 公里', 'Within {km} km'],
  'pz.places': ['含 {list} 等 {n} 个市', 'Includes {list} · {n} cities'], 'pz.sep': ['、', ', '],
  'pz.far_line': ['附近 {km} 公里就这些了 · 下面是更远的', 'That is all within {km} km · farther away below'],
  'pz.w_title': ['会出现在', 'Shows in'],
  'pz.w_city': ['{city} · 附近 {km} 公里', '{city} · within {km} km'],
  'pz.w_at': ['位置：{area} 附近（不显示准确地址）', 'Near {area} (the exact place is never shown)'],
  'pz.w_store': ['位置：标记的店铺所在地', 'Where the tagged store is'],
  'pz.w_by.position': ['用的是你现在的位置', 'From where you are now'],
  'pz.w_by.address': ['没有定位，用的是你的收货地址', 'No position: from your address'],
  'pz.w_by.order': ['没有定位和收货地址，用的是最近一单的店', 'No position or address: from the store of your last order'],
  'pz.w_by.city': ['没有你的位置，用的是正在看的城市', 'No place of yours: from the city you are looking at'],
  'pz.w_change': ['换位置', 'Change'],
  'pz.w_sheet': ['这条发在哪', 'Where this goes'],
  'pz.w_here': ['现在的位置', 'Where you are now'],
  'pz.w_addr': ['收货地址', 'Address'],
  'pz.w_note': ['只能用你自己的位置或收货地址，不能选别的城市。标了店的发言，位置就是那家店', 'Only your own position or addresses, never another city. A post that tags a store is where the store is.'],
  // a person's page (§9.1)
  'pz.posts_n': ['发言', 'Posts'], 'pz.likes_n': ['获赞', 'Likes'], 'pz.stores_eaten': ['吃过的店', 'Stores'],
  'pz.no_page': ['TA 没有公开主页', 'This page is not public'],
  'pz.no_page_sub': ['你在广场里看到的 TA 的单条发言照常可以看', 'Their posts in the plaza can still be seen'],
  'pz.month_only': ['只显示最近 30 天', 'The last 30 days only'],
  'pz.no_posts': ['还没有发言', 'No posts yet'],
  'pz.report_page': ['举报这个主页', 'Report this page'],
  'pz.edit_profile': ['编辑资料', 'Edit profile'], 'pz.privacy': ['隐私设置', 'Privacy'],
  'pz.you_blocked': ['你已拉黑 TA', 'You blocked them'],
  // docs/PERSON_PAGE_DESIGN.md §3, §4
  'pz.page_more': ['更多', 'More'],
  'pz.cover_add': ['加封面', 'Add a cover'], 'pz.cover_change': ['换封面', 'Change cover'],
  'pz.seen.all': ['主页：所有人可见', 'Page: everyone can see it'],
  'pz.seen.month': ['主页：公开最近 30 天', 'Page: the last 30 days are public'],
  'pz.seen.self': ['主页：仅自己可见', 'Page: only you can see it'],
  'pz.none_mine': ['你还没有发过言', 'You have not posted yet'],
  'pz.none_mine_sub': ['发一条附近的人能看到的动态，晒单、求推荐都可以', 'Share an order you liked or ask for a tip: people nearby will see it'],
  'pz.none_mine_go': ['去发言', 'Write a post'],
  'pz.none_follow': ['关注 TA，发了新动态会出现在你的“关注”里', 'Follow them: their new posts will show under “Following”'],
  // privacy (§9.2)
  'pz.who_sees': ['谁能看我的主页', 'Who sees my page'],
  'pz.v.all': ['所有人', 'Everyone'], 'pz.v.all_sub': ['点你头像的人能翻你发过的全部内容', 'Anyone who taps your picture sees everything you posted'],
  'pz.v.month': ['只看最近 30 天', 'The last 30 days'], 'pz.v.month_sub': ['更早的只有你自己看得到', 'Older posts only you see'],
  'pz.v.self': ['仅自己', 'Only me'], 'pz.v.self_sub': ['别人只看到头像和昵称', 'Others see your picture and name only'],
  'pz.show_city': ['主页显示城市', 'Show my city'],
  'pz.show_stores': ['主页显示“吃过的店”', 'Show the stores I ordered from'],
  'pz.show_stores_sub': ['只显示店名，不显示订单', 'Their names only, never the orders'],
  // docs/SEO_DESIGN.md §8.5 point 3 (Q11)
  'pz.far_ok': ['让更远的地方看到我的动态', 'Let people farther away see my posts'],
  'pz.far_ok_sub': ['你的动态大家喜欢，或者内容在别处也用得上，附近的城市、全国甚至别的国家的广场也能看到。关掉后你所有的动态只在所在的城市附近显示，已经传到外地的马上收回；热度照样算，照样能进本城的“热门”',
    'When people like a post of yours, or it is useful elsewhere too, the plazas of cities nearby, of the whole country and even of other countries show it. Once off, all your posts show around your own city only, and what went further comes back at once; heat is still counted and a post can still be in your city\'s "Hot"'],
  // "只给附近的人看" on the page a post is written on (docs/PLAZA_RECO_DESIGN.md RC6, RC72)
  'pz.near_t': ['只给附近的人看', 'Only for people nearby'],
  'pz.near_s': ['先给附近的人看；大家喜欢的话，会给更远的人看', 'People nearby see it first; if they like it, people farther away will too'],
  'pz.near_on': ['这条动态只在所在城市附近显示', 'This post shows around its own city only'],
  'pz.search_ok': ['让搜索引擎（如 Google）显示我发的内容', 'Let search engines (such as Google) show what I post'],
  'pz.search_ok_sub': ['包括广场动态、二手闲置和个人主页。关掉后不再给搜索引擎，已被收录的要等它们重新抓取才消失，通常几天到几周', 'Your plaza posts, second-hand listings and page. Once off, they are no longer given to search engines; what they already have goes when they look again, usually in days to weeks'],
  'pz.blocklist': ['黑名单', 'Blocked'], 'pz.people_n': ['{n} 人', '{n}'],
  'pz.my_record': ['社区记录', 'Community record'],
  'pz.rules': ['社区规范', 'Community rules'],
  'pz.close': ['注销账号', 'Close my account'],
  'pz.privacy_note': ['广场不会显示你的位置、手机号和订单信息。只有同一个群的群友和互相关注的人能私聊你，可以在上面改', 'The plaza never shows your location, phone number or orders. Only people in a group with you, or whom you follow and who follow you, can message you privately, and you can change that above.'],
  'pz.privacy_unread': ['隐私设置没有读出来，先不显示开关，免得把你原来的设置改掉。', 'Your privacy settings could not be read. The switches are hidden so that nothing you chose is changed.'],
  'pz.saved': ['已保存', 'Saved'],
  // the block list
  'pz.blocked_people': ['拉黑的人', 'People'], 'pz.hidden_stores': ['不看的店', 'Stores'],
  'pz.blocks_none': ['没有拉黑任何人', 'Nobody blocked'], 'pz.hidden_none': ['没有隐藏的店', 'No store hidden'],
  'pz.show_again': ['恢复显示', 'Show again'],
  // the rules, in full (§8.3)
  'pz.rules_intro': ['广场是大家分享吃喝的地方。请遵守下面几条，违反的内容会被删除，严重的会被禁言。', 'The plaza is for sharing food and drink. Please keep to these; what breaks them is taken down, serious cases are muted.'],
  'pz.rules_hot_t': ['“热门”是怎么来的', 'How a post gets to "Hot"'],
  'pz.rules_hot': ['动态的热度看最近几天有多少人点开、认真看、点赞、收藏、评论、分享和关注作者，每人每种只算一次，越新越值钱；看到的人里愿意互动的比例越高，热度越高。热度高的会标“热门”，周边城市、全国，甚至各地读得懂的人也能看到。热度不能花钱买，也没有付费上热门。找人互相点赞、用多个账号给自己刷、用“点赞抽奖”换互动，都算刷热度：平台认定后这条动态的热度清零，一段时间内你的动态只在本城显示，可以申诉一次。',
    'A post\'s heat counts the people who opened, read, liked, saved, commented on or shared it, or followed its writer from it, in the last days, each once for each; the more recent, the more it counts, and the larger the share of its readers who did something, the higher the heat. Hot posts are marked "Hot" and shown in cities nearby, across the country, and even to readers of their language everywhere. Heat cannot be bought, and there is no paying to be "Hot". Trading likes, using several accounts on your own post, or giving prizes for likes and comments counts as pushing heat up: once the platform finds this, the post\'s heat is set to zero and for a time your posts are shown in your own city only. You can appeal once.'],
  'pz.rules_appeal': ['觉得处理错了，可以在“我的 → 社区记录”里申诉一次。', 'If a decision was wrong, appeal once under My > Community record.'],
  'pz.rules_report': ['看到违规内容，点“…”举报。举报是匿名的，结果会发到“我的 → 消息”。', 'Seen something wrong? Tap "…" to report it. Reports are anonymous; the outcome comes to My > Messages.'],
  // closing an account (§9.4)
  'pz.close_title': ['注销账号', 'Close my account'],
  'pz.close_what': ['注销后：', 'Once closed:'],
  'pz.close_1': ['你的发言、评论和点赞全部删除，主页不再显示', 'Your posts, comments and likes are deleted and your page is gone'],
  'pz.close_2': ['昵称、头像、收货地址、关注和粉丝、登录都会清除', 'Your name, picture, addresses, follows, followers and sign-ins are removed'],
  'pz.close_3': ['已经完成的订单留在店铺那里，用于对账和售后', 'Finished orders stay with the stores for their accounts and after-sales'],
  'pz.close_4': ['正在处理的举报涉及的内容，平台保留 90 天后彻底删除', 'What an open report is about is kept by the platform for 90 days, then deleted'],
  'pz.close_5': ['这个手机号以后可以重新注册，但看不到以前的内容', 'The number can sign up again, without what was here before'],
  'pz.close_6': ['账号如果被平台永久禁言或永久停用，注销后这个手机号再注册，限制仍然有效', 'If the platform has muted or stopped this account for good, that stays with the number when it signs up again'],
  'pz.close_need': ['还有余额或正在进行的订单时不能注销', 'An account with a balance or an order under way cannot be closed'],
  'pz.close_type': ['输入“{word}”确认', 'Type "{word}" to confirm'],
  'pz.close_word': ['注销', 'CLOSE'],
  'pz.close_go': ['注销账号', 'Close my account'],
  'pz.closed': ['账号已注销', 'Your account is closed'],
  // errors (§12.6)
  'pz.e_stores_only': ['这个国家暂时只开放商家动态，顾客还不能发言', 'Customers cannot post in this country yet: only the stores post'],
  'pz.e_not_here': ['只能发到你所在的城市，或者你下过单的店所在的城市', 'You can post in the city you are in, or about a store you ordered from'],
  'pz.e_unknown': ['先选一个城市', 'Choose a city first'],
  'pz.e_closed': ['这里的广场还没开放', 'The plaza is not open here'],
  'pz.e_readonly': ['{city} 广场暂时只能看，不能发言', 'The {city} plaza is read-only for now'],
  'pz.e_phone': ['这里只有 {prefix} 开头的号码能发言', 'Only numbers starting with {prefix} can write here'],
  'pz.e_paused': ['社区暂时只能看，不能发言和评论', 'For now the community can be read but not written in'],
  'pz.e_slow': ['{city} 广场发言变慢了，请 {n} 分钟后再发', 'The {city} plaza is slowed down: try again in {n} minutes'],
  'pz.e_tag': ['只能标 90 天内下过单的店，同款也要是那一单里的', 'Tag a store you ordered from in the last 90 days, and items of that order'],
  'pz.e_edit_late': ['发出超过 15 分钟不能修改了，可以删除', 'It can only be changed in its first 15 minutes; it can still be deleted'],
  'pz.e_name_soon': ['昵称 7 天只能改一次，{day} 以后再改', 'The name can be changed once in 7 days: after {day}'],
  'pz.e_person': ['找不到这个人', 'Nobody here'],
  'pz.e_close_balance': ['账号里还有余额，用完或退出后才能注销', 'Spend or take out your balance first'],
  'pz.e_close_orders': ['还有正在进行的订单，完成后再注销', 'Wait for the orders under way to finish'],
  'pz.e_close_stopped': ['你的账号还在平台的禁言或停用期内，到期后再注销', 'Your account is muted or stopped by the platform: close it once that ends'],
  'pz.e_photo_same': ['这张图片别人刚发过', 'Someone posted this picture just now'],
  // "晒一晒" on a finished order (§15)
  'pz.share_order': ['晒到附近广场，别人看了可以点“同款”', 'Show this order in the plaza nearby, where others can order the same'],
  'pz.share_go': ['晒一晒', 'Show it'],
  // on a computer (docs/PLAZA_PC_DESIGN.md)
  'pz.switch': ['切换', 'Change'],
  'pz.open_hint': ['点开看详情', 'Open'],
  'pz.ov_prev': ['上一条', 'Previous'], 'pz.ov_next': ['下一条', 'Next'],
  'pz.zoom': ['看大图', 'View larger'],
  'pz.fresh': ['有 {n} 条新动态，点这里看', '{n} new posts · show them'],
})
