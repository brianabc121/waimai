<script setup lang="ts">
// Writing in the plaza (docs/FEED_PLAZA_DESIGN.md §8, 效果图 04): words, up
// to nine pictures (drawn again in the browser, so where they were taken is
// left out), one topic, and if they like a store they ordered from in the
// last 90 days with what they had ("同款"). It goes to the city they are in,
// or the tagged store's. Within 15 minutes their post can be changed.
// Above the button it says where it shows: "会出现在：大马尼拉 · 附近 100 公里 ·
// 位置 Makati 附近"; "换位置" picks among their own place and addresses only
// (docs/PLAZA_RADIUS_DESIGN.md §7, screen 02).
// Pictures or one video of up to half an hour, which is sent while the rest
// is written (docs/PLAZA_VIDEO_DESIGN.md §6, 效果图 02).
// From a news (docs/NEWS_DESIGN.md §5.5) the news's card is in it already and
// the words may be none; so from a group order (?go=<its link's code>,
// docs/MERCHANT_GROUP_ORDER_DESIGN.md GC3, GC4), whose post goes to its
// store's city under the topic 拼单, with no store of an order tagged.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, newKey } from '../../api'
import { has, intlTag, pick, t } from '../../i18n'
import { canEdit, createPost, editMyPost, here, itemName, PHOTOS_MAX, plazaCities, plazaError, postPhoto, postWhere, TAG_ITEMS_MAX, tagOrders, topicName, WRITE_TOPICS,
  type PlazaCity, type PostPhoto, type PostWhere, type TagOrder } from '../../plaza'
import { listAddresses, type Address } from '../../addresses'
import { mall } from '../../mall'
import { POST_TEXT_MAX, postToEdit, type PostMedia } from '../../posts'
import { useOwnVideo } from '../../video/ours'
import { clock } from '../../video/plan'
import { job, mediaOf, oncemore, PERSON } from '../../video/send'
import { videoError, wayText } from '../../video/strings'
import VideoCard from '../../video/VideoCard.vue'
import FeedDialogs from '../feed/FeedDialogs.vue'
import { fx, gateOr, note } from '../feed/feed'
import PlazaPage from './PlazaPage.vue'
import { newsDetail, type NewsView } from '../../news'
import { goLink, groupOrder } from '../../groupOrders'
import { goPlazaError, goPostedId } from '../../plazaRuns'
import { runTitle } from '../../runs'

const props = defineProps<{ id?: string }>()
const route = useRoute(), router = useRouter()
const editing = computed(() => !!props.id)
const form = reactive({ body: '', topic: 'show', photos: [] as (PostPhoto & { busy?: boolean; key: number })[], order: '', items: [] as number[], near: false })
const state = reactive({ busy: false, error: '', ready: false, kind: false })
// "去广场问问" from the directory when nothing was found (docs/YELLOW_PAGES_DESIGN.md HY8): what was searched, under 求推荐
if (!editing.value && typeof route.query.ask === 'string') { form.body = route.query.ask.slice(0, 300); form.topic = 'ask' }
const cities = ref<PlazaCity[]>([])
const orders = ref<TagOrder[]>([])
const picking = ref(false), pickOrder = ref(''), pickItems = ref<number[]>([])
// a post being changed keeps its store: only the words, pictures and topic change (Q31)
// …and the story or the group order it passes on: such a post needs no words (review d70f746 F12-11)
const carries = ref(false)
const fixedTag = ref<{ name: string; items: string[] } | null>(null)
const key = newKey()
let photoKey = 0
const newsID = editing.value ? 0 : Number(route.query.news) || 0
const news = ref<NewsView | null>(null)
// a group order passed on: what its card will say
const goCode = editing.value || newsID ? '' : String(route.query.go || '').trim()
const goView = ref<{ gorder: boolean; title: string; sub: string; pic: string } | null>(null)
async function loadGo() {
  try {
    const v = await goLink(goCode)
    if (v.run) {
      goView.value = { gorder: false, title: runTitle(v.run, v.run.timezone), sub: `${v.run.store} · ${t('gc.by_store')}`, pic: v.run.logo }
      return
    }
    const o = v.seat === 'in' && v.id ? await groupOrder(v.id) : v.order
    if (o) goView.value = { gorder: true, title: `${o.store} · ${o.service_type === 'pickup' ? t('cm.pickup') : t('cm.delivery')}`,
      sub: o.treat ? t('gc.by_treat') : t('gc.by_customer'), pic: o.logo ?? '' }
  } catch (e) { state.error = goPlazaError(e) }
}

const cityID = computed(() => {
  const o = orders.value.find(x => x.order_no === form.order)
  return o ? o.plaza_id : Number(route.query.city) || 0
})
const cityName = computed(() => cities.value.find(c => c.id === cityID.value)?.name ?? '')
const chosen = computed(() => orders.value.find(x => x.order_no === form.order) ?? null)
const storeName = (o: TagOrder) => pick(o.store.name, o.store.name_en || o.store.name)
const uploading = computed(() => form.photos.some(p => p.busy))

// ---- where it shows (§7): from the mall's place, or an address of theirs they pick ----
const where = ref<PostWhere | null>(null)
const mine = here()
const spot = ref<[number, number] | null>(mine)
const spotKey = ref(mine ? 'here' : '')
const addrs = ref<Address[]>([])
const moving = ref(false)
async function locate() {
  if (editing.value) return
  try { where.value = await postWhere({ at: spot.value, city: Number(route.query.city) || 0, order: form.order }) } catch { where.value = null }
}
watch(() => [form.order, spotKey.value].join('|'), () => void locate())

// ---- a video (docs/PLAZA_VIDEO_DESIGN.md §6): theirs on its way, or the one
// the post being changed has; one that is out keeps it ----
const had = ref<PostMedia | null>(null), waits = ref(false)
const { room, own, input: videoInput, ask: askVideo, picked, dropped, ok: videoOk, later, posted } = useOwnVideo({
  base: PERSON, draft: 'plaza-draft', editing: editing.value, waits: () => waits.value, had: () => had.value?.video ?? 0,
  plaza: () => cityID.value || where.value?.city?.id || 0,
  taken: () => form.photos.length > 0, alone: !!newsID || !!goCode,
  words: () => ({ body: form.body, topic: form.topic, order: form.order, items: form.items, near: form.near }),
  put: d => { if (!form.body.trim()) Object.assign(form, d, form.order ? { order: form.order, items: form.items } : {}) },
  say: e => { state.error = e },
})
const canVideo = computed(() => !!room.value?.on && room.value.why !== 'country' && !news.value && (!editing.value || waits.value))
async function addVideo(e: Event) { if (await picked(e)) form.photos = [] }
// the first time somebody writes, the server asks for their age and the
// rules before the first piece: then the video goes on
function gate() { fx.gate = { age_min: Number(job.details?.age_min ?? 0), then: oncemore } }
watch(() => own.value && job.step === 'failed' && job.error === 'COMMUNITY_GATE', v => { if (v) gate() })
const another = () => { if (job.error === 'COMMUNITY_GATE') gate(); else askVideo() }
const canSend = computed(() => !state.busy && !uploading.value && videoOk.value && had.value?.way?.state !== 'failed'
  && (!!form.body.trim() || form.photos.length > 0 || own.value || !!had.value || !!news.value || !!goView.value || carries.value))
async function openMove() {
  if (!addrs.value.length) addrs.value = (await listAddresses().catch(() => null))?.addresses.filter(a => a.lat != null && a.lng != null) ?? []
  moving.value = true
}
function moveTo(key: string, at: [number, number]) { spotKey.value = key; spot.value = at }
const addrName = (a: Address) => a.label ? t('ad.label_' + a.label) : t('pz.w_addr')

onMounted(async () => {
  const [cl, os] = await Promise.all([plazaCities().catch(() => null), editing.value ? Promise.resolve([]) : tagOrders().catch(() => [])])
  if (newsID) { try { news.value = await newsDetail(newsID) } catch (e) { state.error = plazaError(e) } }
  if (goCode) await loadGo()
  cities.value = cl?.countries.flatMap(c => c.cities) ?? []
  // a store a customer ordered from more than once: the latest order, or the
  // one "晒一晒" on an order came from, with all it had (§15)
  const want = typeof route.query.order === 'string' ? route.query.order : ''
  const list = want ? [...os.filter(o => o.order_no === want), ...os.filter(o => o.order_no !== want)] : os
  orders.value = list.filter((o, i) => list.findIndex(x => x.brand_id === o.brand_id) === i)
  const from = want ? orders.value.find(o => o.order_no === want) : undefined
  if (from) { form.order = from.order_no; form.items = from.items.slice(0, TAG_ITEMS_MAX).map(it => it.id) }
  else if (form.order && !orders.value.some(o => o.order_no === form.order)) { form.order = ''; form.items = [] } // from what was kept
  void locate()
  if (editing.value) {
    try {
      const p = await postToEdit(Number(props.id))
      if (!canEdit(p)) { state.error = plazaError(new ApiError(409, 'EDIT_LATE', '')) }
      form.body = p.body
      form.topic = p.topic || 'show'
      form.near = !!p.near_only
      waits.value = p.status === 'preparing'
      had.value = p.media.find(m => !!m.video) ?? null
      carries.value = p.cards.length > 0
      form.photos = p.media.filter(m => m.t === 'image').map(m => ({ url: m.url, w: m.w ?? 0, h: m.h ?? 0, key: ++photoKey }))
      if (p.tag) fixedTag.value = { name: p.tag.store.name ?? '', items: p.tag.items.map(itemName) }
    } catch (e) { state.error = plazaError(e) }
  }
  state.ready = true
})

// ---- pictures ----
const fileInput = ref<HTMLInputElement | null>(null)
async function addPhotos(e: Event) {
  const input = e.target as HTMLInputElement
  const files = [...(input.files ?? [])].filter(f => f.type.startsWith('image/')).slice(0, PHOTOS_MAX - form.photos.length)
  input.value = ''
  await Promise.all(files.map(async f => {
    const slot = reactive({ url: URL.createObjectURL(f), w: 0, h: 0, busy: true, key: ++photoKey })
    form.photos.push(slot)
    try {
      const ph = await postPhoto(f)
      URL.revokeObjectURL(slot.url)
      Object.assign(slot, ph, { busy: false })
    } catch {
      form.photos = form.photos.filter(p => p.key !== slot.key)
      note(t('pz.photo_failed'))
    }
  }))
}
const removePhoto = (k: number) => { form.photos = form.photos.filter(p => p.key !== k) }

// ---- the store ----
function openTag() {
  pickOrder.value = form.order; pickItems.value = [...form.items]; picking.value = true
}
function pickIt(o: string) {
  if (pickOrder.value !== o) { pickOrder.value = o; pickItems.value = [] }
}
function toggleItem(id: number) {
  const i = pickItems.value.indexOf(id)
  if (i >= 0) pickItems.value.splice(i, 1)
  else if (pickItems.value.length < TAG_ITEMS_MAX) pickItems.value.push(id)
}
function tagDone() { form.order = pickOrder.value; form.items = [...pickItems.value]; picking.value = false }
function toggleSame(id: number) {
  const i = form.items.indexOf(id)
  if (i >= 0) form.items.splice(i, 1)
  else if (form.items.length < TAG_ITEMS_MAX) form.items.push(id)
}

// ---- sending ----
async function publish(anyway = false) {
  if (!canSend.value) { if (!form.body.trim() && !form.photos.length && !own.value && !had.value && !news.value && !goView.value && !carries.value) state.error = t('pz.need_body'); return }
  state.busy = true; state.error = ''; state.kind = false
  const body = {
    body: form.body.trim(), photos: own.value ? [] : form.photos.map(p => ({ url: p.url, w: p.w, h: p.h })), video: own.value ? mediaOf(job) : had.value ? { ...had.value, way: undefined } : undefined, topic: news.value || goCode ? '' : form.topic, news_id: news.value?.id,
    go_code: goCode || undefined, order_no: goCode ? '' : form.order, items: form.items, at: spot.value, plaza_id: Number(route.query.city) || 0, anyway, lang: document.documentElement.lang || '',
    near_only: form.near,
  }
  try {
    const r = editing.value ? await editMyPost(Number(props.id), body) : await createPost(body, key)
    note(r.status === 'preparing' ? t('pz.posted_video') : r.status === 'published' || r.status === 'checking' ? t('pz.posted') : t(own.value ? 'vdo.held' : 'pz.posted_check'))
    posted()
    await router.replace(`/p/${r.id || props.id}`)
  } catch (e) {
    if (gateOr(e, () => void publish(anyway))) return
    if (e instanceof ApiError && e.code === 'KINDNESS') { state.kind = true; return }
    // posted it already (GC5): that one
    const was = goPostedId(e)
    if (was) { note(t('gc.e.GO_POSTED')); await router.replace(`/p/${was}`); return }
    state.error = e instanceof ApiError && e.code.startsWith('VIDEO_') ? videoError(e.code, e.details)
      : e instanceof ApiError && has('gc.e.' + e.code) ? goPlazaError(e) : plazaError(e)
  } finally { state.busy = false }
}
const day = (iso: string) => new Date(iso).toLocaleDateString(intlTag(), { month: '2-digit', day: '2-digit' })
</script>

<template>
  <PlazaPage channel="feed" :title="editing ? t('pz.edit_title') : t('pz.write_title')" back="/plaza" :open="false" narrow tab="me">
    <template #right><button type="button" class="pub" :disabled="!canSend" data-testid="compose-publish" @click="publish()">{{ editing ? t('pz.save') : t('pz.publish') }}</button></template>
    <div v-if="state.error" class="banner bad" data-testid="compose-error">{{ state.error }}</div>
    <template v-if="state.ready">
      <div class="card txt">
        <textarea v-model="form.body" rows="6" :maxlength="POST_TEXT_MAX" :placeholder="t('pz.body_ph')" data-testid="compose-body"></textarea>
        <span class="count">{{ [...form.body].length }} / {{ POST_TEXT_MAX }}</span>
      </div>
      <div v-if="news" class="card nwc" data-testid="compose-news">
        <img v-if="news.cover" :src="news.cover.small || news.cover.url" alt="" />
        <span><i>{{ t('nw.title') }}</i><b>{{ news.title }}</b><small v-if="news.dek">{{ news.dek }}</small></span>
      </div>
      <template v-if="goView">
        <div class="card nwc" data-testid="compose-go" :data-gorder="goView.gorder ? 1 : 0">
          <img v-small="100" v-if="goView.pic" :src="goView.pic" alt="" />
          <span><i>{{ t('gc.kind') }} · {{ t('gc.w.topic') }}</i><b>{{ goView.title }}</b><small>{{ goView.sub }}</small></span>
        </div>
        <p v-if="goView.gorder" class="note" data-testid="compose-go-note">👁 {{ t('gc.w.gorder_note') }}</p>
      </template>
      <VideoCard v-if="own" @another="another" @dropped="dropped" />
      <div v-else-if="had" class="card had" data-testid="compose-had-video">
        <span class="th"><img v-if="had.poster" :src="had.poster" alt="" @error="($event.target as HTMLElement).hidden = true" /><b v-if="had.secs">{{ clock(had.secs) }}</b></span>
        <span class="tx"><b>{{ t('pz.pick_video') }}</b><small :class="{ bad: had.way?.state === 'failed' }">{{ had.way ? wayText(had.way) : waits ? '' : t('vdo.e.STAYS') }}</small></span>
        <button v-if="waits" type="button" class="btn small" data-testid="compose-video-out" @click="had = null">{{ t('ps.remove') }}</button>
      </div>
      <div v-else-if="canVideo && !form.photos.length" class="two">
        <button type="button" class="kind" data-testid="compose-add-photo" @click="fileInput?.click()">
          <svg viewBox="0 0 24 24" width="26" height="26" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round"><path d="M4 8h3l1.5-2h7L17 8h3v11H4z" /><circle cx="12" cy="13" r="3.5" /></svg>
          <b>{{ t('pz.pick_photo') }}</b><small>{{ t('pz.pick_photo_n', { n: PHOTOS_MAX }) }}</small></button>
        <button type="button" class="kind" data-testid="compose-add-video" @click="askVideo">
          <svg viewBox="0 0 24 24" width="26" height="26" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round"><rect x="3.5" y="6.5" width="11.5" height="11" rx="2.2" /><path d="m15 10.8 5.5-3v8.4l-5.5-3" /></svg>
          <b>{{ t('pz.pick_video') }}</b><small>{{ t('pz.pick_video_n', { n: Math.round((room?.max_secs ?? 0) / 60) }) }}</small></button>
      </div>
      <div v-else class="pics">
        <div v-for="p in form.photos" :key="p.key" class="pic" data-testid="compose-photo" :data-busy="p.busy || null">
          <img v-small="130" :src="p.url" alt="" />
          <span v-if="p.busy" class="up">{{ t('pz.uploading') }}</span>
          <button type="button" class="x" :aria-label="t('ps.remove')" @click="removePhoto(p.key)">✕</button>
        </div>
        <button v-if="form.photos.length < PHOTOS_MAX" type="button" class="pic add" data-testid="compose-add-photo" @click="fileInput?.click()">
          <svg viewBox="0 0 24 24" width="26" height="26" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round"><path d="M4 8h3l1.5-2h7L17 8h3v11H4z" /><circle cx="12" cy="13" r="3.5" /></svg>
          <small>{{ form.photos.length ? t('pz.photos_left', { n: PHOTOS_MAX - form.photos.length }) : t('pz.add_photo') }}</small>
        </button>
      </div>
      <input ref="fileInput" type="file" accept="image/*" multiple hidden data-testid="compose-file" @change="addPhotos" />
      <input ref="videoInput" type="file" accept="video/*,.mov,.mkv,.m4v" hidden data-testid="compose-video-file" @change="addVideo" />
      <p v-if="own || canVideo && !had && !form.photos.length" class="note" data-testid="compose-video-note">{{ t(own ? 'vdo.own' : 'vdo.any') }}</p>
      <div v-if="!news && !goCode" class="topics">
        <button v-for="k in WRITE_TOPICS" :key="k" type="button" :class="{ on: form.topic === k }" :data-topic="k" @click="form.topic = k">#{{ topicName(k) }}</button>
      </div>
      <div v-if="!goCode" class="card me-rows">
        <button v-if="!editing" type="button" data-testid="compose-tag" @click="openTag">
          <span class="lbl">{{ t('pz.tag') }}</span>
          <span class="v"><template v-if="chosen"><b>{{ storeName(chosen) }}</b><i class="ok">✓ {{ t('pz.ordered_tag') }}</i></template>
            <template v-else>{{ t('pz.tag_hint') }}</template></span>
          <svg class="chev" viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="m9 5 7 7-7 7" /></svg>
        </button>
        <div v-else-if="fixedTag" class="row"><span class="lbl">{{ t('pz.tag') }}</span><span class="v"><b>{{ fixedTag.name }}</b><i class="ok">✓ {{ t('pz.ordered_tag') }}</i></span></div>
        <div v-if="chosen && chosen.items.length" class="row same" data-testid="compose-same">
          <span class="lbl">{{ t('pz.same_pick') }}</span>
          <span class="chips"><button v-for="it in chosen.items" :key="it.id" type="button" :class="{ on: form.items.includes(it.id) }" :data-item="it.id" @click="toggleSame(it.id)">{{ itemName(it) }}</button></span>
        </div>
        <div v-else-if="fixedTag && fixedTag.items.length" class="row"><span class="lbl">{{ t('pz.same_pick') }}</span><span class="v">{{ fixedTag.items.join('、') }}</span></div>
      </div>
      <div v-if="!editing && !goCode" class="where" data-testid="compose-to">
        <div class="w1"><svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><circle cx="12" cy="12" r="7.5" /><circle cx="12" cy="12" r="2.5" fill="currentColor" /><path d="M12 2v3M12 19v3M2 12h3M19 12h3" stroke-linecap="round" /></svg>
          {{ t('pz.w_title') }} <b>{{ where?.city ? t('pz.w_city', { city: where.city.name, km: where.city.radius_km }) : cityName || '—' }}</b></div>
        <div class="w2"><span>{{ where?.by === 'store' ? t('pz.w_store') : where?.area ? t('pz.w_at', { area: where.area }) : '' }}</span>
          <button v-if="!chosen" type="button" class="chg" data-testid="compose-move" @click="openMove">{{ t('pz.w_change') }} ›</button></div>
        <div v-if="where && where.by !== 'store'" class="w3" data-testid="compose-by">{{ t('pz.w_by.' + where.by) }}</div>
      </div>
      <!-- how far it goes is the platform's to work out; its writer may keep it near (RC6, RC72) -->
      <label v-if="!goCode && !news" class="near" data-testid="compose-near">
        <span><b>{{ t('pz.near_t') }}</b><small data-testid="compose-near-note">{{ t(form.near ? 'pz.near_on' : 'pz.near_s') }}</small></span>
        <input v-model="form.near" type="checkbox" role="switch" data-testid="compose-near-only" />
      </label>
      <p class="note">🔒 {{ t('pz.write_note') }}</p>
    </template>

    <!-- a store they ordered from (§8.2) -->
    <div v-if="picking" class="sheet-mask cdlg" @click.self="picking = false">
      <div class="sheet" data-testid="tag-sheet">
        <div class="sheet-head"><b>{{ t('pz.tag_title') }}</b><small class="muted"> · {{ t('pz.tag_sub') }}</small></div>
        <div class="sheet-body">
          <label class="ord" :class="{ on: !pickOrder }"><input type="radio" :checked="!pickOrder" @change="pickIt('')" /> {{ t('pz.tag_none') }}</label>
          <p v-if="!orders.length" class="muted">{{ t('pz.tag_empty') }}</p>
          <div v-for="o in orders" :key="o.order_no" class="ord" :class="{ on: pickOrder === o.order_no }" data-testid="tag-order" :data-order="o.order_no">
            <label class="oh"><input type="radio" :checked="pickOrder === o.order_no" @change="pickIt(o.order_no)" />
              <span class="lg" :style="o.store.color && !o.store.logo ? { background: o.store.color } : {}"><img v-small="60" v-if="o.store.logo" :src="o.store.logo" alt="" /><template v-else>{{ [...storeName(o)][0] }}</template></span>
              <b>{{ storeName(o) }}</b><small>{{ day(o.at) }} · {{ t('pz.tag_items', { n: o.items.length }) }}</small></label>
            <div v-if="pickOrder === o.order_no && o.items.length" class="its">
              <label v-for="it in o.items" :key="it.id"><input type="checkbox" :checked="pickItems.includes(it.id)" :data-item="it.id" @change="toggleItem(it.id)" /> {{ itemName(it) }}</label>
              <small class="muted">{{ t('pz.same_hint') }}</small>
            </div>
          </div>
          <p class="note">👁 {{ t('pz.tag_private') }}</p>
        </div>
        <div class="sheet-foot"><button type="button" class="btn primary block" data-testid="tag-ok" @click="tagDone">{{ t('pz.tag_ok') }}</button></div>
      </div>
    </div>

    <!-- where it shows: their own place or an address of theirs, never another city (§7) -->
    <div v-if="moving" class="sheet-mask cdlg" @click.self="moving = false">
      <div class="sheet" data-testid="move-sheet">
        <div class="sheet-head"><b>{{ t('pz.w_sheet') }}</b></div>
        <div class="sheet-body">
          <label v-if="mine" class="ord opt" :class="{ on: spotKey === 'here' }"><input type="radio" :checked="spotKey === 'here'" @change="moveTo('here', mine)" />
            <span><b>{{ t('pz.w_here') }}</b><small>{{ mall.loc?.name }}</small></span></label>
          <label v-for="a in addrs" :key="a.id" class="ord opt" :class="{ on: spotKey === 'a' + a.id }" data-testid="move-addr">
            <input type="radio" :checked="spotKey === 'a' + a.id" @change="moveTo('a' + a.id, [a.lat!, a.lng!])" />
            <span><b>{{ addrName(a) }}</b><small>{{ a.place_name }}</small></span></label>
          <p class="note">{{ t('pz.w_note') }}</p>
        </div>
        <div class="sheet-foot"><button type="button" class="btn primary block" data-testid="move-ok" @click="moving = false">{{ t('pz.tag_ok') }}</button></div>
      </div>
    </div>

    <!-- before something unkind goes out (§8.4) -->
    <div v-if="state.kind" class="sheet-mask cdlg" @click.self="state.kind = false">
      <div class="sheet" data-testid="kindness">
        <div class="sheet-head"><b>{{ t('fd.kind_title') }}</b></div>
        <div class="sheet-body"><p>{{ t('fd.kind_body') }}</p></div>
        <div class="sheet-foot krow">
          <button type="button" class="btn" data-testid="kind-send" :disabled="state.busy" @click="publish(true)">{{ t('fd.kind_send') }}</button>
          <button type="button" class="btn primary" data-testid="kind-edit" @click="state.kind = false">{{ t('fd.kind_edit') }}</button>
        </div>
      </div>
    </div>
    <FeedDialogs />
  </PlazaPage>
</template>

<style scoped>
.nwc { display: flex; gap: 10px; align-items: center; padding: 10px; }
.nwc img { flex: none; width: 96px; height: 54px; border-radius: 6px; object-fit: cover; background: #efe3d0; }
.nwc span { display: grid; gap: 2px; min-width: 0; }
.nwc i { font-style: normal; font-size: 11px; color: var(--red); font-weight: 600; }
.nwc b { font-size: 14px; line-height: 1.4; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.nwc small { color: var(--muted); font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pub { border: 0; border-radius: 999px; background: var(--gold); color: var(--red-deep); font-weight: 700; padding: 6px 16px; cursor: pointer; font-size: 14px; }
.pub:disabled { opacity: .5; cursor: default; }
.txt { display: grid; gap: 6px; }
.txt textarea { border: 0 !important; background: none !important; resize: vertical; min-height: 120px; font: inherit; font-size: 15px; line-height: 1.6; padding: 0; outline: none; }
.count { justify-self: end; font-size: 12px; color: var(--muted); }
.pics { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; }
.pic { position: relative; aspect-ratio: 1; border-radius: 10px; overflow: hidden; background: #efe3d1; }
.pic img { width: 100%; height: 100%; object-fit: cover; display: block; }
.pic .x { position: absolute; top: 5px; inset-inline-end: 5px; width: 24px; height: 24px; border-radius: 50%; border: 0; background: rgba(0, 0, 0, .55); color: #fff; font-size: 12px; cursor: pointer; display: grid; place-items: center; padding: 0; }
.pic .up { position: absolute; inset: 0; display: grid; place-items: center; background: rgba(255, 255, 255, .55); font-size: 12px; color: var(--ink); }
.pic.add { display: grid; place-content: center; justify-items: center; gap: 6px; border: 1.5px dashed #d9c3a4; background: var(--paper); color: var(--muted); cursor: pointer; text-align: center; padding: 6px; }
.two { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.kind { display: grid; justify-items: center; gap: 4px; border: 1.5px dashed #d9c3a4; border-radius: 12px; background: var(--paper); color: var(--ink); padding: 16px 8px; cursor: pointer; font: inherit; text-align: center; }
.kind svg { color: var(--red); }
.kind b { font-size: 15px; font-weight: 600; }
.kind small { color: var(--muted); font-size: 12.5px; }
.had { display: flex; align-items: center; gap: 12px; padding: 10px; }
.had .th { position: relative; flex: none; width: 96px; height: 60px; border-radius: 8px; overflow: hidden; background: #3b2a20; }
.had .th img { width: 100%; height: 100%; object-fit: cover; }
.had .th b { position: absolute; inset-inline-end: 4px; bottom: 4px; font-size: 12px; color: #fff; background: rgba(0, 0, 0, .65); border-radius: 4px; padding: 0 5px; }
.had .tx { flex: 1; min-width: 0; display: grid; gap: 2px; }
.had small { color: var(--muted); font-size: 12.5px; line-height: 1.5; }
.had small.bad { color: var(--bad); }
.topics { display: flex; flex-wrap: wrap; gap: 8px; }
.topics button { border: 1px solid #ddc9ad; background: var(--paper); color: var(--ink); border-radius: 999px; padding: 5px 14px; cursor: pointer; font-size: 14px; }
.topics button.on { border-color: var(--red); color: var(--red); background: #fff3ea; font-weight: 600; }
.me-rows .row { display: flex; align-items: center; gap: 10px; min-height: 48px; padding: 6px 0; border-bottom: 1px solid var(--line); }
.me-rows .row:last-child { border-bottom: 0; }
.lbl { flex: none; width: 64px; color: var(--muted); }
.v { flex: 1; min-width: 0; display: flex; flex-wrap: wrap; align-items: center; gap: 4px 8px; text-align: start !important; margin-inline-start: 0 !important; }
.v small { color: var(--muted); font-size: 12px; margin-inline-start: auto; }
.ok { font-style: normal; font-size: 11px; color: #2f7d4f; background: #e3f3e8; border-radius: 4px; padding: 0 5px; line-height: 18px; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; }
.chips button { border: 1px solid #ddc9ad; background: #fff; border-radius: 999px; padding: 3px 12px; cursor: pointer; font-size: 13px; color: var(--ink); }
.chips button.on { border-color: var(--red); color: var(--red); background: #fff3ea; }
.cdlg { z-index: 80; }
.where { background: #fff; border-radius: 12px; padding: 12px; display: grid; gap: 7px; box-shadow: 0 2px 10px rgba(90, 40, 15, .07); border: 1px solid #efd29a; }
.where .w1 { display: flex; align-items: center; flex-wrap: wrap; gap: 6px; font-size: 13px; color: var(--muted); }
.where .w1 svg { color: var(--red); flex: none; }
.where .w1 b { color: var(--red); font-size: 14.5px; }
.where .w2 { display: flex; justify-content: space-between; align-items: center; gap: 6px; font-size: 13px; color: var(--ink); }
.where .chg { flex: none; border: 0; background: none; color: var(--red); font-weight: 600; cursor: pointer; padding: 2px 0; font-size: 13px; white-space: nowrap; }
.where .w3 { font-size: 11.5px; color: var(--muted); line-height: 1.5; }
.near { display: flex; align-items: center; justify-content: space-between; gap: 12px; background: #fff; border-radius: 12px; padding: 11px 12px; box-shadow: 0 2px 10px rgba(90, 40, 15, .07); cursor: pointer; }
.near span { display: grid; gap: 3px; min-width: 0; }
.near b { font-size: 14px; color: var(--ink); font-weight: 600; }
.near small { font-size: 12px; color: var(--muted); line-height: 1.5; }
.near input { appearance: none; -webkit-appearance: none; width: 46px; height: 28px; border-radius: 14px; background: #e3d6c4; position: relative; cursor: pointer; flex: none; border: 0; margin: 0; transition: background .15s; }
.near input::after { content: ""; position: absolute; top: 3px; inset-inline-start: 3px; width: 22px; height: 22px; border-radius: 50%; background: #fff; box-shadow: 0 1px 3px rgba(0, 0, 0, .25); transition: inset-inline-start .15s; }
.near input:checked { background: var(--red); }
.near input:checked::after { inset-inline-start: 21px; }
.opt { display: flex; align-items: center; gap: 10px; }
.opt span { display: grid; min-width: 0; }
.opt small { color: var(--muted); font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ord { display: block; border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; margin-bottom: 8px; cursor: pointer; }
.ord.on { border-color: var(--red); }
.oh { display: grid; grid-template-columns: auto auto minmax(0, 1fr) auto; align-items: center; gap: 8px; cursor: pointer; }
.oh b { font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.oh small { color: var(--muted); font-size: 12px; }
.lg { width: 30px; height: 30px; border-radius: 8px; background: var(--red); color: #fff; display: grid; place-items: center; overflow: hidden; font-size: 13px; font-weight: 700; }
.lg img { width: 100%; height: 100%; object-fit: cover; }
.its { display: grid; gap: 6px; margin: 10px 0 2px 28px; }
.its label { display: flex; align-items: center; gap: 8px; cursor: pointer; }
.krow { display: flex; justify-content: flex-end; gap: 10px; }
</style>
