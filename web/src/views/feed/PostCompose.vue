<script setup lang="ts">
// Writing a store post (docs/FEED_PLAZA_DESIGN.md §5.2): the brand, a
// template that fills in a text, the text, pictures or a video, cards, when
// it goes out, pinning and comments; the customer's view beside it.
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { ApiError } from '../../api'
import { cardKey, type CardRef, type CardView } from '../../cards'
import { t } from '../../i18n'
import { communityError, createPosts, editPost, POST_IMAGES_MAX, POST_TEXT_MAX, TEMPLATES, writeForMe, type FeedPost, type PlazaReach, type PostIn, type PostMedia } from '../../posts'
import { newKey } from '../../api'
import type { BrandRef } from '../../types'
import { deskGroups, groupError, type GroupDeskItem } from '../../groups'
import CardPicker from '../chat/CardPicker.vue'
import PostItem from './PostItem.vue'
import { uploadPostImage } from './postUpload'
import { adopt, clear, job, mediaOf, onItsWay, pick, roomOf } from '../../video/send'
import { clock, secsOf, type Room } from '../../video/plan'
import '../../video/strings'
import VideoCard from '../../video/VideoCard.vue'

// aiWrite: "帮我写" is set up (Q20); reach: where its posts show in the
// plaza, or that the store is not on the map (docs/PLAZA_RADIUS_DESIGN.md §12)
// group: start as a post to this fans' group only (docs/PROFILE_MOMENTS_DESIGN.md §9)
const props = defineProps<{ bid: number; brands: BrandRef[]; brand: number; post?: FeedPost | null; aiWrite?: boolean; reach?: PlazaReach | null; group?: number }>()
const emit = defineEmits<{ done: [note: string]; cancel: [] }>()

const editing = !!props.post
const f = reactive({
  brand: props.post?.brand_id || props.brand || props.brands[0]?.id || 0,
  also: false,
  template: props.post?.template ?? 'new',
  body: props.post?.body ?? '',
  media: [...(props.post?.media ?? [])] as PostMedia[],
  cards: [...(props.post?.card_refs ?? [])] as CardRef[],
  later: false,
  at: '',
  pin: !!props.post?.pinned,
  comments: props.post ? props.post.comments_on : true,
  // also to the plaza of the store's city (§7.5): once a day a branch
  plaza: props.post ? !!props.post.plaza && props.post.plaza !== 'out' : true,
  // where it goes (docs/PROFILE_MOMENTS_DESIGN.md §7.4, mockup 08): public, or some fans' groups of the brand only
  audience: (props.post?.audience ?? (props.group ? 'groups' : 'public')) as 'public' | 'groups',
  groups: props.group ? [props.group] : [] as number[],
  ping: true,
})
const views = reactive<Record<string, CardView>>(Object.fromEntries((props.post?.cards ?? []).map(v => [cardKey(v), v])))
const error = ref(''), busy = ref(false), uploading = ref(0)
const key = newKey() // one press, one post, even when the answer is lost

// ---- templates: a text to start from, with the first product's name in it ----
const itemName = computed(() => {
  const c = f.cards.find(x => x.k === 'item')
  return c ? views[cardKey(c)]?.name ?? '' : ''
})
let filled = ''
function fill() {
  if (!f.template) return
  filled = t('ps.tx.' + f.template, { item: itemName.value || t('ps.item_ph') })
  f.body = filled
}
function useTemplate(x: string) {
  if (f.body.trim() && f.body !== filled && !confirm(t('ps.tpl_replace'))) return
  f.template = x
  if (!x) { if (f.body === filled) f.body = ''; filled = ''; return }
  fill()
  if ((x === 'new' || x === 'special') && !f.cards.length) picker.value = 'item'
  if (x === 'event' && !f.cards.length) picker.value = 'offer'
}
if (!editing && !f.body) fill()

// ---- "帮我写" (Q20): a few words, and the model writes the text to change before posting ----
const ai = reactive({ open: false, hint: '', busy: false, error: '' })
async function write() {
  if (ai.busy || (!ai.hint.trim() && !f.template)) return
  if (f.body.trim() && f.body !== filled && !confirm(t('ps.ai_replace'))) return
  ai.busy = true; ai.error = ''
  const hint = [ai.hint.trim(), itemName.value].filter(Boolean).join(' · ').slice(0, 200)
  try {
    f.body = filled = (await writeForMe(props.bid, { brand_id: f.brand, template: f.template, hint })).text
    ai.open = false
  } catch (e) { ai.error = communityError(e) } finally { ai.busy = false }
}

// ---- pictures or a video ----
const pics = computed(() => f.media.filter(m => m.t === 'image'))
const hasVideo = computed(() => f.media.some(m => m.t === 'video'))
const picInput = ref<HTMLInputElement | null>(null), videoInput = ref<HTMLInputElement | null>(null)
async function addPics(e: Event) {
  const input = e.target as HTMLInputElement
  const files = [...(input.files ?? [])].slice(0, POST_IMAGES_MAX - pics.value.length)
  input.value = ''
  error.value = ''
  for (const file of files) {
    if (!/^image\/(jpeg|png|webp|gif|heic|heif)$/.test(file.type)) { error.value = t('ps.e_type'); continue }
    uploading.value++
    try {
      const m = await uploadPostImage(props.bid, file)
      // one video or some pictures, never both, and no more than the most (F11a-9)
      if (!hasVideo.value && pics.value.length < POST_IMAGES_MAX) f.media.push(m)
    } catch (err) { error.value = (err as Error).message } finally { uploading.value-- }
  }
}

// ---- a video of up to half an hour (docs/PLAZA_VIDEO_DESIGN.md §6): it is
// sent while the rest is written, and goes on when this page is left ----
const at = `/merchant/branches/${props.bid}`
const room = ref<Room | null>(null)
const own = ref(false) // the video on its way is this post's
const waits = computed(() => editing && ['scheduled', 'preparing', 'pending'].includes(props.post!.status))
const canVideo = computed(() => !f.media.length && !own.value && uploading.value === 0)
onMounted(async () => {
  room.value = await roomOf(at).catch(() => null)
  if (editing || !room.value) return
  // written and not posted: the one on its way, or one half sent before the browser was closed
  if (job.step && job.base === at && !job.used) own.value = true
  else if (room.value.open && !room.value.open.post) { void adopt(at, room.value); own.value = !!job.step }
  if (own.value) restore()
})
function addVideo(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || !room.value) return
  own.value = true; f.media = []; error.value = ''
  void pick(at, file, room.value)
}
async function askVideo() {
  error.value = ''
  if (onItsWay() && !own.value) { error.value = t('vdo.other', { p: Math.floor(job.sent * 100 / (secsOf(job.cut) || 1)) }); return }
  // what is left of the day may have changed since
  room.value = await roomOf(at).catch(() => room.value)
  if (!room.value) { error.value = t('vdo.e.OTHER'); return }
  if (room.value.off) { error.value = t('vdo.off'); return }
  videoInput.value?.click()
}
const dropped = () => { own.value = false; forget() }
// a post that is out changes to a video once that one is ready, not before
const videoOk = computed(() => !own.value || (job.plain ? true : job.id > 0 && ['run', 'sent', 'ready'].includes(job.step) && (!editing || waits.value || (job.step === 'ready' && !job.way?.held))))

// what is written is kept on this device while its video is on its way
const DRAFT = 'post-draft:' + props.bid
const forget = () => { try { localStorage.removeItem(DRAFT) } catch { /* not allowed */ } }
function store() {
  if (editing || !own.value || !job.step) return
  try { localStorage.setItem(DRAFT, JSON.stringify({ f, views, video: job.id })) } catch { /* no room */ }
}
function restore() {
  try {
    const d = JSON.parse(localStorage.getItem(DRAFT) ?? 'null')
    if (!d?.f || (d.video && job.id && d.video !== job.id)) return
    Object.assign(views, d.views); Object.assign(f, d.f, { media: [] })
    if (!props.brands.some(b => b.id === f.brand)) f.brand = props.brands[0]?.id ?? 0
  } catch { /* nothing kept */ }
}
watch([f, () => job.id], store, { deep: true })
onBeforeUnmount(() => { if (own.value && !job.used && ['failed', 'cut', 'ask', 'busy', 'look', 'try'].includes(job.step) && !job.id) { clear(); forget() } })
const removeMedia = (m: PostMedia) => { f.media = f.media.filter(x => x !== m) }
function move(m: PostMedia, by: number) {
  const i = f.media.indexOf(m), j = i + by
  if (j < 0 || j >= f.media.length) return
  const list = [...f.media];[list[i], list[j]] = [list[j], list[i]]; f.media = list
}

// ---- cards ----
const picker = ref<'' | 'item' | 'offer'>('')
function picked(refs: CardRef[], _note: string, vs: CardView[]) {
  picker.value = ''
  for (const v of vs) views[cardKey(v)] = v
  // one kind to a post, six at most
  const kind = refs[0]?.k
  const keep = f.cards.filter(c => c.k === kind && !refs.some(r => cardKey(r) === cardKey(c)))
  f.cards = [...keep, ...refs].slice(0, 6)
  if (f.template && f.body === filled) fill()
}
const removeCard = (c: CardRef) => { f.cards = f.cards.filter(x => cardKey(x) !== cardKey(c)) }
const cardName = (c: CardRef) => { const v = views[cardKey(c)]; return v?.name || v?.text || t('cm.kind_' + c.k) }

// ---- when ----
const pad = (n: number) => String(n).padStart(2, '0')
const local = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
const minAt = local(new Date(Date.now() + 5 * 60000)), maxAt = local(new Date(Date.now() + 7 * 86400000 - 60000))
if (props.post?.status === 'scheduled') { f.later = true; f.at = local(new Date(props.post.at)) }

// ---- the customer's view ----
const brandRef = computed(() => props.brands.find(b => b.id === f.brand) ?? props.brands[0])
const preview = computed<FeedPost>(() => ({
  id: 0, author: { kind: 'brand', name: brandRef.value?.name ?? '', color: brandRef.value?.color }, body: f.body, lang: '',
  media: own.value ? [{ ...mediaOf(job), poster: job.cover?.url }] : f.media, cards: f.cards.map(c => views[cardKey(c)]).filter(Boolean), status: 'published', pinned: f.pin,
  comments_on: f.comments, at: new Date().toISOString(), likes: 0, comment_count: 0, likers: [], comments: [], folded: 0,
  audience: f.audience === 'groups' ? 'groups' : undefined,
}))

// ---- where it goes: the brand's groups, with what each may still get today ----
const allGroups = ref<GroupDeskItem[] | null>(null)
onMounted(async () => {
  try {
    const d = await deskGroups(props.bid)
    allGroups.value = d.groups.filter(g => g.status === 'active')
    if (props.group) { const g = allGroups.value.find(x => x.id === props.group); if (g) f.brand = g.brand_id }
  } catch { allGroups.value = [] } // one who may not open the groups writes public posts only
})
const brandGroups = computed(() => (allGroups.value ?? []).filter(g => g.brand_id === f.brand))
watch(() => f.brand, () => { f.groups = f.groups.filter(id => brandGroups.value.some(g => g.id === id)) })
const toGroups = computed(() => f.audience === 'groups')
const pickedGroups = computed(() => brandGroups.value.filter(g => f.groups.includes(g.id)))
function pickGroup(id: number, on: boolean) { f.groups = on ? [...f.groups.filter(x => x !== id), id] : f.groups.filter(x => x !== id) }
const roomLine = computed(() => pickedGroups.value.map(g => t('gh.room_one', { name: g.name, n: g.posts?.left ?? 3, p: g.posts?.pings ?? 1 })).join('；'))

const can = computed(() => !busy.value && !uploading.value && (f.body.trim() || f.media.length || own.value) && videoOk.value && (!f.later || !!f.at) && (editing || !toGroups.value || f.groups.length > 0))
async function save() {
  if (!can.value) return
  busy.value = true; error.value = ''
  const others = f.also && !toGroups.value ? props.brands.filter(b => b.id !== f.brand && b.active).map(b => b.id) : []
  const media = own.value ? [mediaOf(job)] : f.media.map(({ way: _, ...m }) => m)
  const body: PostIn = {
    brand_ids: [f.brand, ...others], template: f.template, body: f.body.trim(), media, cards: f.cards,
    publish_at: f.later && f.at ? new Date(f.at).toISOString() : null, pin: f.pin && !toGroups.value, comments_on: f.comments, plaza: f.plaza && !toGroups.value,
    audience: f.audience, groups: toGroups.value ? f.groups : [], ping: f.ping,
  }
  try {
    if (editing) {
      await editPost(props.bid, props.post!.id, body)
    } else await createPosts(props.bid, body, key)
    const later = own.value && !job.plain && job.step !== 'ready'
    if (own.value) { forget(); job.used = true; if (job.step === 'ready') clear() }
    emit('done', editing ? t('ps.saved') : f.later ? t('ps.scheduled_ok') : later ? t('ps.posted_video') : t('ps.posted'))
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'CARD_NOT_HERE' ? t('ps.e_card')
      : e instanceof ApiError && (e.code === 'GROUP_POSTS_DAY' || e.code === 'GROUP_GONE') ? t('gh.e.' + e.code, { group: String(e.details?.group ?? '') })
        : e instanceof ApiError && e.code?.startsWith('GROUP_') ? (e.details?.group ? `${e.details.group}：` : '') + groupError(e) : communityError(e)
  } finally { busy.value = false }
}
</script>

<template>
  <div class="pc" data-testid="post-compose">
    <div class="pc-form">
      <section class="ox-panel pc-sec">
        <div v-if="brands.length > 1 && !editing" class="fld">
          <span class="lb">{{ t('ps.brand') }}</span>
          <div class="seg">
            <button v-for="b in brands" :key="b.id" type="button" :class="{ on: f.brand === b.id }" :data-testid="'pc-brand-' + b.id" @click="f.brand = b.id">
              <i :style="{ background: b.color }"></i>{{ b.name }}</button>
          </div>
          <label v-if="!toGroups" class="chk"><input v-model="f.also" type="checkbox" data-testid="pc-also" /> {{ t('ps.also') }}</label>
        </div>
        <div class="fld">
          <span class="lb">{{ t('ps.template') }} <small class="muted">{{ t('ps.template_hint') }}</small></span>
          <div class="chips">
            <button v-for="x in TEMPLATES" :key="x" type="button" :class="{ on: f.template === x }" :data-template="x" @click="useTemplate(x)">{{ t('ps.tpl.' + x) }}</button>
          </div>
        </div>
      </section>

      <section class="ox-panel pc-sec">
        <label class="fld">
          <span class="lb">{{ t('ps.text') }} <small class="muted">{{ t('ps.text_hint') }}</small></span>
          <textarea v-model="f.body" rows="5" :maxlength="POST_TEXT_MAX" :placeholder="t('ps.text_ph')" data-testid="pc-text"></textarea>
          <small class="muted count">{{ f.body.length }} / {{ POST_TEXT_MAX }}</small>
        </label>
        <div v-if="aiWrite" class="ai" data-testid="pc-ai">
          <button v-if="!ai.open" type="button" class="btn small" data-testid="pc-ai-open" @click="ai.open = true">✦ {{ t('ps.ai') }}</button>
          <template v-else>
            <div class="ai-row">
              <input v-model="ai.hint" maxlength="200" :placeholder="t('ps.ai_ph')" data-testid="pc-ai-hint" @keydown.enter.prevent="write" />
              <button type="button" class="btn primary small" :disabled="ai.busy || (!ai.hint.trim() && !f.template)" data-testid="pc-ai-write" @click="write">{{ ai.busy ? t('ps.ai_busy') : t('ps.ai_go') }}</button>
              <button type="button" class="btn small" @click="ai.open = false">{{ t('ps.cancel') }}</button>
            </div>
            <small class="muted">{{ t('ps.ai_note') }}</small>
          </template>
          <small v-if="ai.error" class="bad" data-testid="pc-ai-error">{{ ai.error }}</small>
        </div>
        <div class="fld">
          <span class="lb">{{ t('ps.media') }} <small class="muted">{{ room?.on ? t('ps.media_hint', { n: Math.round(room.max_secs / 60) }) : t('ps.media_hint0') }}</small></span>
          <VideoCard v-if="own" test-url="/merchant/video-test" @another="askVideo" @dropped="dropped" />
          <div v-else class="media">
            <div v-for="(m, i) in f.media" :key="m.url" class="thumb" data-testid="pc-media">
              <img v-if="m.t === 'image'" :src="m.url" alt="" />
              <img v-else-if="m.poster" :src="m.poster" alt="" /><span v-if="m.t === 'video'" class="vtag">▶ {{ m.secs ? clock(m.secs) : t('fd.video') }}</span>
              <button type="button" class="rm" :aria-label="t('ps.remove')" @click="removeMedia(m)">✕</button>
              <span v-if="m.t === 'image' && pics.length > 1" class="mv">
                <button type="button" :disabled="i === 0" @click="move(m, -1)">‹</button><button type="button" :disabled="i === f.media.length - 1" @click="move(m, 1)">›</button></span>
            </div>
            <!-- nothing more while something is still going up (F11a-9) -->
            <button v-if="!hasVideo && pics.length < POST_IMAGES_MAX" type="button" class="add" data-testid="pc-add-pic" :disabled="uploading > 0" @click="picInput?.click()">＋<small>{{ t('ps.add_pic') }}</small></button>
            <button v-if="canVideo" type="button" class="add" data-testid="pc-add-video" @click="askVideo">▶<small>{{ t('ps.add_video') }}</small></button>
            <span v-if="uploading" class="muted small up">{{ t('ps.uploading') }}</span>
          </div>
          <input ref="picInput" type="file" accept="image/*" multiple hidden data-testid="pc-pic-input" @change="addPics" />
          <input ref="videoInput" type="file" accept="video/*,.mov,.mkv,.m4v" hidden data-testid="pc-video-input" @change="addVideo" />
          <small v-if="canVideo && room && !room.on" class="muted" data-testid="pc-video-short">{{ t('vdo.short_only', { n: room.plain_secs }) }}</small>
          <small v-else-if="own || canVideo" class="muted">{{ own ? t('vdo.own') : t('vdo.any') }}</small>
        </div>
        <div class="fld">
          <span class="lb">{{ t('ps.cards') }} <small class="muted">{{ t('ps.cards_hint') }}</small></span>
          <div class="cards">
            <span v-for="c in f.cards" :key="cardKey(c)" class="cd" data-testid="pc-card"><i>{{ t('cm.kind_' + c.k) }}</i>{{ cardName(c) }}
              <button type="button" :aria-label="t('ps.remove')" @click="removeCard(c)">✕</button></span>
            <button v-if="f.cards.length < 6" type="button" class="btn small" data-testid="pc-add-cards" @click="picker = 'item'">＋ {{ t('ps.add_cards') }}</button>
          </div>
        </div>
      </section>

      <section v-if="editing && post?.audience === 'groups'" class="ox-panel pc-sec" data-testid="pc-to-fixed">
        <div class="fld"><span class="lb">{{ t('gh.to') }}</span>
          <span><i class="gtag">{{ t('gh.to_groups_tag') }}</i> {{ t('gh.edit_groups', { names: (post.groups ?? []).map(g => g.name).join('、') }) }}</span></div>
      </section>
      <section v-else-if="!editing && allGroups && allGroups.length" class="ox-panel pc-sec pc-to" data-testid="pc-to">
        <div class="fld">
          <span class="lb">{{ t('gh.to') }}</span>
          <label class="to-opt" :class="{ on: !toGroups }"><input v-model="f.audience" type="radio" value="public" data-testid="pc-to-public" />
            <span><b>{{ t('gh.to_public') }}</b><small>{{ t('gh.to_public_h') }}</small></span></label>
          <label class="to-opt" :class="{ on: toGroups }"><input v-model="f.audience" type="radio" value="groups" data-testid="pc-to-groups" />
            <span><b>{{ t('gh.to_groups') }}</b><small>{{ t('gh.to_groups_h') }}</small></span></label>
          <div v-if="toGroups" class="to-groups" data-testid="pc-groups">
            <p v-if="!brandGroups.length" class="muted small">{{ t('gh.no_groups') }}</p>
            <label v-for="g in brandGroups" :key="g.id" class="to-g" data-testid="pc-group" :data-id="g.id">
              <input type="checkbox" :checked="f.groups.includes(g.id)" :disabled="(g.posts?.left ?? 3) === 0" @change="pickGroup(g.id, ($event.target as HTMLInputElement).checked)" />
              <span class="gname">{{ g.name }}</span><small class="muted">{{ t('grp.members', { n: g.members }) }}</small></label>
            <small class="muted">{{ t('gh.to_brand_only', { brand: brandRef?.name ?? '' }) }}</small>
          </div>
          <template v-if="toGroups">
            <label class="chk"><input v-model="f.ping" type="checkbox" data-testid="pc-ping" /> {{ t('gh.ping') }}</label>
            <p v-if="pickedGroups.length" class="to-room small" data-testid="pc-room">{{ t('gh.room', { lines: roomLine }) }}</p>
          </template>
        </div>
      </section>

      <section class="ox-panel pc-sec pc-row">
        <div class="fld">
          <span class="lb">{{ t('ps.when') }}</span>
          <div class="seg">
            <button type="button" :class="{ on: !f.later }" :disabled="editing && post?.status !== 'scheduled'" @click="f.later = false">{{ t('ps.now') }}</button>
            <button type="button" :class="{ on: f.later }" :disabled="editing && post?.status !== 'scheduled'" data-testid="pc-later" @click="f.later = true">{{ t('ps.later') }}</button>
          </div>
          <input v-if="f.later" v-model="f.at" type="datetime-local" :min="minAt" :max="maxAt" data-testid="pc-at" />
        </div>
        <div class="fld">
          <label v-if="!editing && !toGroups" class="chk"><input v-model="f.pin" type="checkbox" data-testid="pc-pin" /> {{ t('ps.pin') }}</label>
          <label class="chk"><input v-model="f.comments" type="checkbox" data-testid="pc-comments" /> {{ t('ps.comments_on') }}</label>
          <label v-if="(!editing || props.post?.status === 'scheduled') && !toGroups" class="chk"><input v-model="f.plaza" type="checkbox" data-testid="pc-plaza" /> {{ t('ps.to_plaza') }}</label>
          <template v-if="(!editing || props.post?.status === 'scheduled') && f.plaza && !toGroups">
            <div v-if="reach && !reach.located" class="banner warn small pz-nomap" data-testid="pc-no-map">{{ t('ps.no_map') }}
              <router-link to="/merchant/delivery-map">{{ t('ps.no_map_go') }} ›</router-link></div>
            <p v-else-if="reach && reach.city" class="small pz-reach" data-testid="pc-reach">✓ {{ t('ps.reach', { city: reach.city, km: reach.radius_km }) }}</p>
            <p class="muted small pz-hint">{{ t('ps.to_plaza_hint') }}</p>
          </template>
        </div>
      </section>

      <div v-if="error" class="banner bad" data-testid="pc-error">{{ error }}</div>
      <div class="pc-foot">
        <button type="button" class="btn" @click="emit('cancel')">{{ t('ps.cancel') }}</button>
        <button type="button" class="btn primary" :disabled="!can" data-testid="pc-publish" @click="save">{{ own && !editing && !f.later && !toGroups && ['run', 'sent'].includes(job.step) && !job.plain ? t('ps.publish_video') : editing ? t('ps.save') : toGroups && f.groups.length ? t('gh.send_n', { n: f.groups.length }) : t('ps.publish') }}</button>
      </div>
    </div>

    <aside class="pc-preview">
      <b>{{ t('ps.preview') }}</b>
      <div class="phone-frame"><PostItem :post="preview" slug="" /></div>
      <p class="muted small">{{ t('ps.check_note') }}</p>
    </aside>

    <CardPicker v-if="picker" mode="desk" :bid="bid" :brand="f.brand" :tab="picker" post @send="picked" @close="picker = ''" />
  </div>
</template>

<style scoped>
.pc { display: grid; gap: 16px; grid-template-columns: minmax(0, 1fr); }
.pc-form { display: grid; gap: 12px; align-content: start; min-width: 0; }
.pc-sec { padding: 14px 16px; display: grid; gap: 14px; }
.pc-row { grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); }
.fld { display: grid; gap: 8px; min-width: 0; }
.lb { font-weight: 700; color: #2f1810; }
.lb small { font-weight: 400; }
textarea { font: inherit; font-size: 15px; border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; resize: vertical; min-height: 110px; }
.count { justify-self: end; }
.ai { display: grid; gap: 6px; margin-top: -6px; }
.ai > .btn { justify-self: start; }
.ai-row { display: flex; gap: 8px; flex-wrap: wrap; }
.ai-row input { flex: 1; min-width: 180px; font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 6px 10px; }
.ai .bad { color: var(--bad); }
.seg { display: inline-flex; flex-wrap: wrap; border: 1px solid var(--line); border-radius: 10px; overflow: hidden; background: #fff; justify-self: start; }
.seg button { border: 0; border-inline-end: 1px solid var(--line); background: none; color: var(--ink); padding: 6px 14px; font: inherit; cursor: pointer; display: inline-flex; gap: 6px; align-items: center; }
.seg button:last-child { border-inline-end: 0; }
.seg button.on { background: var(--brand); color: #fff; }
.seg button:disabled { opacity: .5; cursor: default; }
.seg i { width: 9px; height: 9px; border-radius: 50%; }
.chips { display: flex; flex-wrap: wrap; gap: 8px; }
.chips button { border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 5px 14px; font: inherit; font-size: 14px; cursor: pointer; }
.chips button.on { border-color: var(--brand); color: var(--brand); background: var(--pink); font-weight: 600; }
.chk { display: flex; gap: 8px; align-items: center; }
.pz-hint { margin: -4px 0 0 26px; }
.pz-reach { margin: -4px 0 0 26px; color: var(--green, #2f7d4f); }
.pz-nomap { margin: 0 0 0 26px; }
.pz-nomap a { white-space: nowrap; }
.media { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.thumb { position: relative; width: 92px; height: 92px; border-radius: 8px; overflow: hidden; background: #3b2a20; }
.thumb img { width: 100%; height: 100%; object-fit: cover; }
.vtag { position: absolute; left: 6px; bottom: 6px; color: #fff; font-size: 12px; }
.rm { position: absolute; top: 4px; inset-inline-end: 4px; width: 22px; height: 22px; border-radius: 50%; border: 0; background: rgba(0, 0, 0, .55); color: #fff; font-size: 11px; cursor: pointer; }
.mv { position: absolute; bottom: 4px; inset-inline-end: 4px; display: flex; gap: 2px; }
.mv button { width: 22px; height: 22px; border: 0; border-radius: 4px; background: rgba(0, 0, 0, .55); color: #fff; cursor: pointer; }
.mv button:disabled { opacity: .3; }
.add { width: 92px; height: 92px; border: 1.5px dashed #d8c6ad; border-radius: 8px; background: #fffaf2; color: #8b7563; display: grid; place-content: center; gap: 4px; font-size: 22px; cursor: pointer; }
.add small { font-size: 12px; }
.up { align-self: center; }
.cards { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.cd { display: inline-flex; align-items: center; gap: 6px; border: 1px solid var(--line); background: #fff; border-radius: 10px; padding: 5px 8px 5px 10px; font-size: 14px; max-width: 100%; }
.cd i { font-style: normal; font-size: 12px; color: var(--brand); background: var(--pink); border-radius: 4px; padding: 0 5px; }
.cd button { border: 0; background: none; color: var(--muted); cursor: pointer; }
input[type=datetime-local] { font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 6px 10px; justify-self: start; }
.pc-foot { display: flex; gap: 10px; justify-content: flex-end; }
.pc-to { border: 1px solid #f0c9bd; }
.to-opt { display: flex; gap: 10px; align-items: flex-start; border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; background: #fff; cursor: pointer; }
.to-opt.on { border-color: var(--brand); background: #fff7f3; }
.to-opt span { display: grid; gap: 2px; } .to-opt small { color: var(--muted); }
.to-opt input { margin-top: 3px; }
.to-groups { display: grid; gap: 6px; padding-inline-start: 26px; }
.to-g { display: flex; gap: 8px; align-items: center; border: 1px solid var(--line); border-radius: 8px; padding: 7px 10px; background: #fff; }
.to-g .gname { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.to-room { margin: 0; background: #fff7dd; border: 1px solid #f1d58a; border-radius: 8px; padding: 6px 10px; color: #7a5300; }
.gtag { font-style: normal; font-size: 12px; background: #fbe7b3; color: #8a5a00; border-radius: 4px; padding: 0 6px; }
.pc-preview { display: grid; gap: 10px; align-content: start; }
.phone-frame { border: 10px solid #2f2622; border-radius: 28px; overflow: hidden; background: #fff; max-width: 360px; pointer-events: none; }
@media (min-width: 1100px) {
  .pc { grid-template-columns: minmax(0, 1fr) 380px; align-items: start; }
  .pc-preview { position: sticky; top: 16px; }
}
@media (max-width: 767px) {
  .pc-foot { position: sticky; bottom: 0; background: var(--bg); padding: 10px 0 calc(10px + env(safe-area-inset-bottom)); }
  .pc-foot .btn { flex: 1; }
}
</style>
