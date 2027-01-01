<script setup lang="ts">
// Starting a store's meetup, or changing one, in the back office
// (docs/MEETUP_DESIGN.md §9, HZ44–HZ53, 效果图 07): one page with the card
// customers see beside it. In the brand's name; at the store unless it is
// somewhere public; free, split, paid there, or a class's session whose
// places are its sign-ups; a coupon given at check-in, goods shown, a group
// order and the store's fans' group hung on it; its own group, the brand's,
// as a customer's meetup's (docs/MEETUP_GROUP_DESIGN.md HZ89). ?copy=<id>
// fills it in from one of the store's (a store's meetup is not held again
// or every week).
// The server checks it all again; what looks like an offer asks once more.
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, newKey } from '../../api'
import { brandsHere, multiBrand } from '../../brands'
import type { CardRef, CardView } from '../../cards'
import { deskGroups, type GroupDeskItem } from '../../groups'
import { intlTag, locale, t } from '../../i18n'
import { mall, shortPlace } from '../../mall'
import {
  MEETUP_GROUP_HOURS, MEETUP_ITEMS_MAX, MEETUP_PHOTOS_MAX, STORE_MEETUP_CATS, askedAgain, catLook, catName, couponText, ownMeetup, widerThan, type MeetupCard, type MeetupIn, type MeetupPhoto,
} from '../../meetups'
import { meetupError } from '../../meetupError'
import { clockOf, dayOf, minutesBetween } from '../../meetupWhen'
import { money } from '../../moneyFmt'
import type { Picked } from '../../picked'
import { currentRole, session } from '../../session'
import { storeCreateMeetup, storeEditMeetup, storeMeetupPicks, type MeetupPickBatch, type MeetupPickClass, type MeetupPicks } from '../../storeMeetups'
import CardPicker from '../chat/CardPicker.vue'
import { uploadPostImage } from '../feed/postUpload'
import PlacePicker from '../PlacePicker.vue'
import MeetupItem from './MeetupItem.vue'
import '../../officeStrings'

const props = defineProps<{ id?: string }>()
const route = useRoute(), router = useRouter()
const bid = session.branchId!
const editId = computed(() => Number(props.id) || 0)
// who sees the meetup being changed: it only gets wider
const seenBy = ref<MeetupIn['audience'] | ''>('')
const copyOf = computed(() => !editId.value ? Number(route.query.copy) || 0 : 0)
const brands = computed(() => brandsHere().filter(b => b.active))
const cur = computed(() => currentRole()?.currency || 'PHP')
const LONGS = [30, 60, 90, 120, 180, 240, 360, 1440]
const CLOSES = [30, 60, 120, 240, 720, 1440, 2880]

const picks = ref<MeetupPicks | null>(null), groups = ref<GroupDeskItem[] | null>(null)
const error = ref(''), busy = ref(false), uploading = ref(0), picking = ref(false), itemsOpen = ref(false), askAnyway = ref(false)
const taken = ref(false), copyTitle = ref(''), loaded = ref(!editId.value && !copyOf.value)
const shown = ref<CardView[]>([])
const f = reactive({
  brand: brands.value.find(b => b.is_main)?.id ?? brands.value[0]?.id ?? 0,
  category: 'store', photos: [] as MeetupPhoto[], title: '', intro: '',
  starts: '', minutes: 120, place_kind: 'store' as 'store' | 'public', place_name: '', at: null as [number, number] | null, area: '',
  max: 20, min_on: false, min: 3, plus_max: 1, close_minutes: 120,
  fee_kind: 'free' as MeetupIn['fee_kind'], fee_text: '', class_id: 0,
  coupon_on: false, coupon_batch: 0, items: [] as number[], go_code: '', fan_group: false,
  audience: 'public' as MeetupIn['audience'], groups: [] as number[], to_feed: true, words: '', checkin: false,
  group: false, group_ask: false, group_hours: 24,
})
const groupWas = ref(false)
// the groups the meetup being changed went to: they keep its card (HZ12)
const wasGroups = ref<number[]>([])
let key = newKey()

const pad = (n: number) => String(n).padStart(2, '0')
const localInput = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
const minStart = localInput(new Date(Date.now() + 65 * 60e3))
const maxStart = localInput(new Date(Date.now() + 89 * 86400e3))
const longName = (n: number) => n < 60 ? t('hz.f.mins', { n }) : n < 1440 ? t('hz.f.hours', { n: n % 60 ? (n / 60).toFixed(1) : n / 60 }) : t('hz.f.days', { n: n / 1440 })
const tz = Intl.DateTimeFormat().resolvedOptions().timeZone
const sessionText = (c: MeetupPickClass) => t('hz.sm.f.class_line', {
  when: `${dayOf(c.starts_at, tz, intlTag())} ${clockOf(c.starts_at, tz, intlTag())}`, price: money(c.price, c.currency), seats: c.online_seats })
const session_ = computed(() => picks.value?.classes.find(c => c.session_id === f.class_id) ?? null)
const isClass = computed(() => f.fee_kind === 'class')

async function loadPicks() {
  const brand = f.brand
  try { const p = await storeMeetupPicks(bid, brand); if (brand === f.brand) picks.value = p } catch (e) { if (brand === f.brand) error.value = meetupError(e) }
}
onMounted(async () => {
  // the brand's groups, not a meetup's (HZ89)
  void deskGroups(bid).then(d => { groups.value = d.groups.filter(g => g.status === 'active' && !g.meetup) }).catch(() => { groups.value = [] })
  const from = editId.value || copyOf.value
  if (from) {
    try {
      const x = await ownMeetup(from, bid)
      if (editId.value) { taken.value = !!x.taken; seenBy.value = x.audience; if (x.audience === 'groups') wasGroups.value = (x.groups ?? []).map(g => g.id) }
      else copyTitle.value = x.title
      Object.assign(f, {
        brand: x.brand_id || f.brand, category: x.category, photos: x.photos.map(p => ({ url: p.url, w: p.w ?? 0, h: p.h ?? 0 })), title: x.title, intro: x.intro,
        starts: editId.value ? localInput(new Date(x.starts_at)) : '', minutes: minutesBetween(x.starts_at, x.ends_at),
        place_kind: x.place_kind === 'public' ? 'public' : 'store', place_name: x.place_name, at: x.place_kind === 'public' ? x.at : null, area: x.area,
        max: x.max_people, min_on: !!(editId.value ? x.min_people : x.min_own ?? x.min_people), min: (editId.value ? x.min_people : x.min_own ?? x.min_people) ?? 3, plus_max: x.plus_max,
        // a class closes as it starts; its copy is none, and closes as the form has it (review d70f746 F20-17)
        close_minutes: x.fee_kind === 'class' && !editId.value ? 120 : minutesBetween(x.closes_at, x.starts_at),
        // a copy is a new meetup: a class's session is one meetup's alone
        fee_kind: x.fee_kind === 'class' && !editId.value ? 'free' : x.fee_kind, fee_text: x.fee_text ?? '', class_id: editId.value ? x.class_id ?? 0 : 0,
        coupon_on: !!x.coupon_batch, coupon_batch: x.coupon_batch ?? 0, items: [...(x.item_ids ?? [])], go_code: editId.value ? x.go_code ?? '' : '',
        fan_group: !!x.fan_group, audience: x.audience, groups: (x.groups ?? []).map(g => g.id), to_feed: !!x.in_feed, words: x.post?.body ?? '', checkin: x.checkin,
        group: editId.value ? x.group_on : !!x.group_on, group_ask: !!x.group_ask, group_hours: x.group_hours || 24,
      })
      if (editId.value) groupWas.value = x.group_on
      shown.value = [...(x.items ?? [])]
    } catch (e) { error.value = meetupError(e) }
    // the brand's watcher runs first, and leaves what was copied (review d70f746 F20-3)
    await nextTick()
    loaded.value = true
  }
  await loadPicks()
})
watch(() => f.brand, () => { if (loaded.value && !editId.value) { f.coupon_on = false; f.coupon_batch = 0; f.items = []; shown.value = []; f.fan_group = false; f.groups = []; void loadPicks() } })
// the fans' groups of the brand that holds it: the server takes no others (review d70f746 F20-13)
const brandGroups = computed(() => groups.value?.filter(g => g.brand_id === f.brand) ?? null)
const toGroups = computed(() => f.groups.filter(g => brandGroups.value?.some(x => x.id === g) ?? true))
watch(() => f.class_id, () => { const c = session_.value; if (c) f.starts = localInput(new Date(c.starts_at)) })
watch(() => f.coupon_on, on => { if (on && !f.coupon_batch) f.coupon_batch = picks.value?.batches[0]?.id ?? 0 })

async function addPhotos(e: Event) {
  const input = e.target as HTMLInputElement
  const files = [...(input.files ?? [])].slice(0, Math.max(0, MEETUP_PHOTOS_MAX - f.photos.length - uploading.value))
  input.value = ''
  uploading.value += files.length
  for (const file of files) {
    try {
      const p = await uploadPostImage(bid, file)
      if (f.photos.length < MEETUP_PHOTOS_MAX) f.photos.push({ url: p.url, w: p.w ?? 0, h: p.h ?? 0 })
    } catch { error.value = t('hz.f.photo_err') }
    uploading.value--
  }
}
const dropPhoto = (i: number) => { f.photos.splice(i, 1) }
// the name the map gave last goes with the place it was of (review d70f746 F20-16)
let named = ''
function picked(p: Picked) {
  f.at = [p.lat, p.lng]
  if (!f.place_name.trim() || f.place_name === named) f.place_name = named = shortPlace(p.name || '').slice(0, 60)
  f.area = shortPlace(p.name || '').slice(0, 60)
  picking.value = false
}
function addItems(refs: CardRef[], _note: string, views: CardView[]) {
  for (const [i, r] of refs.entries()) {
    if (r.k !== 'item' || f.items.includes(r.id) || f.items.length >= MEETUP_ITEMS_MAX) continue
    f.items.push(r.id)
    if (views[i]) shown.value.push(views[i])
  }
  itemsOpen.value = false
}
function dropItem(id: number) { f.items = f.items.filter(x => x !== id); shown.value = shown.value.filter(v => v.id !== id) }
const itemView = (id: number) => shown.value.find(v => v.id === id)
const toggleGroup = (g: number) => { f.groups = f.groups.includes(g) ? f.groups.filter(x => x !== g) : [...f.groups, g] }

const titleLen = computed(() => [...f.title.trim()].length)
const ok = computed(() => titleLen.value >= 4 && !uploading.value && (isClass.value ? !!f.class_id : !!f.starts) &&
  (f.place_kind === 'store' || (!!f.at && !!f.place_name.trim())) && (isClass.value || f.max >= 3) &&
  (isClass.value || !f.min_on || (f.min >= 3 && f.min <= f.max)) && (f.fee_kind === 'free' || isClass.value || !!f.fee_text.trim()) &&
  (f.audience !== 'groups' || toGroups.value.length > 0) && (!f.coupon_on || !!f.coupon_batch))

function body(anyway: boolean): MeetupIn {
  const c = session_.value
  return {
    title: f.title.trim(), intro: f.intro.trim(), category: f.category, photos: f.photos,
    starts_at: new Date(isClass.value && c ? c.starts_at : f.starts).toISOString(), minutes: isClass.value && c ? minutesBetween(c.starts_at, c.ends_at) : f.minutes,
    place_kind: f.place_kind, place_name: f.place_name.trim(), place_line: '', at: f.place_kind === 'public' ? f.at : null, store_brand: 0, store_slug: '',
    min_people: !isClass.value && f.min_on ? f.min : null, max_people: isClass.value && c ? Math.max(3, c.online_seats) : f.max,
    plus_max: isClass.value ? 0 : f.plus_max, close_minutes: f.close_minutes, approve: false, questions: [],
    fee_kind: f.fee_kind, fee_text: f.fee_kind === 'free' || isClass.value ? '' : f.fee_text.trim(),
    audience: f.audience, groups: f.audience === 'groups' ? toGroups.value : [], list_shown: true,
    to_feed: f.audience === 'public' && f.to_feed, words: f.words.trim(), lang: locale.value, notes_ok: true, anyway, checkin: f.checkin || f.coupon_on,
    brand_id: f.brand, class_id: isClass.value ? f.class_id : 0, coupon_batch: f.coupon_on ? f.coupon_batch : 0, items: f.items,
    fan_group: f.fan_group, go_code: f.go_code, group_ask: f.group_ask, group_hours: f.group_hours,
    // the group only when it changes, so one closed from the manage page stays closed on an edit
    ...(editId.value ? (f.group !== groupWas.value ? { group: f.group } : {}) : { group: f.group }),
  }
}
async function publish(anyway = false) {
  if (!ok.value || busy.value) return
  busy.value = true; error.value = ''; askAnyway.value = false
  try {
    if (editId.value) {
      await storeEditMeetup(bid, editId.value, body(anyway))
      void router.replace({ path: `/merchant/meetups/${editId.value}`, query: { note: 'saved' } })
    } else {
      const out = await storeCreateMeetup(bid, body(anyway), key)
      key = newKey()
      void router.replace({ path: `/merchant/meetups/${out.id}`, query: { note: 'published', feed: out.feed === 'out' || out.feed === 'held' ? out.feed : undefined } })
    }
  } catch (e) {
    askAnyway.value = askedAgain(e)
    error.value = e instanceof ApiError && e.code === 'MEETUP_PROMO' ? t('hz.sm.f.promo_ask') : meetupError(e)
  }
  busy.value = false
}

// the card as customers see it (效果图 07, right)
const brandRef = computed(() => brands.value.find(b => b.id === f.brand))
const preview = computed<MeetupCard>(() => {
  const c = session_.value
  const starts = isClass.value && c ? c.starts_at : f.starts ? new Date(f.starts).toISOString() : new Date(Date.now() + 86400e3).toISOString()
  return {
    id: 0, code: 'preview', title: f.title.trim() || t('hz.sm.f.title'), cover: f.photos[0]?.url, category: f.category, starts_at: starts,
    ends_at: new Date(Date.parse(starts) + f.minutes * 60e3).toISOString(), tz,
    place_kind: f.place_kind, place_name: f.place_kind === 'store' ? (f.place_name.trim() || brandRef.value?.name || '') : f.place_name.trim(), area: f.area,
    fee_kind: f.fee_kind, fee_text: f.fee_text, min_people: f.min_on ? f.min : undefined, max_people: isClass.value && c ? c.online_seats : f.max,
    going: 0, interested: 0, waiting: 0, phase: 'signing', on: false, closes_at: starts, approve: false, audience: f.audience, faces: [],
    host_kind: 'brand', host: { kind: 'brand', name: brandRef.value?.name ?? '', id: f.brand } as MeetupCard['host'], host_held: 0,
    class: isClass.value && c ? { session_id: c.session_id, name: c.name, price: c.price, currency: c.currency, left: c.online_seats - c.online, wait_open: true } : undefined,
  }
})
const look = computed(() => catLook(f.category))
const couponLine = (b: MeetupPickBatch) => `${b.name} · ${couponText(b)} · ${t('hz.coupon.days', { n: b.valid_days })}`
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="store-meetup-form">
    <div class="ox-head">
      <div><h1>{{ editId ? t('hz.sm.edit') : t('hz.sm.new') }}</h1>
        <p class="ox-sub"><router-link to="/merchant/meetups">{{ t('hz.sm.crumb') }}</router-link> / {{ editId ? t('hz.sm.edit') : t('hz.sm.new') }}</p></div>
    </div>
    <p v-if="copyTitle" class="ox-tip" data-testid="smf-copy-note">{{ t('hz.sm.f.copy_note', { title: copyTitle }) }}</p>
    <p v-if="taken" class="ox-tip" data-testid="smf-fixed">{{ t('hz.sm.f.fixed') }}</p>

    <div class="ox-split wide">
      <form class="ox-panel smf" @submit.prevent="publish()">
        <label v-if="multiBrand()" class="row"><span class="k">{{ t('hz.sm.f.brand') }}</span>
          <select v-model.number="f.brand" :disabled="!!editId" data-testid="smf-brand"><option v-for="b in brands" :key="b.id" :value="b.id">{{ b.name }}</option></select></label>
        <label class="row"><span class="k">{{ t('hz.sm.f.title') }} *</span>
          <span class="v"><input v-model="f.title" maxlength="40" data-testid="smf-title" /><small class="muted">{{ titleLen }}/40</small></span></label>
        <div class="row"><span class="k">{{ t('hz.sm.f.cat') }}</span>
          <div class="ox-chips cats"><button v-for="c in STORE_MEETUP_CATS" :key="c" type="button" :class="{ on: f.category === c }" :disabled="taken" :data-cat="c" @click="f.category = c">
            {{ catName(c) }}<small v-if="c === 'store'">{{ t('hz.sm.f.cat_store_sub') }}</small></button></div></div>
        <div class="row"><span class="k">{{ t('hz.sm.f.photos') }}</span>
          <div class="v col">
            <div class="photos">
              <div v-for="(p, i) in f.photos" :key="p.url" class="ph" :class="{ cover: i === 0 }"><img v-small="130" :src="p.url" alt="" /><button type="button" class="x" @click="dropPhoto(i)">×</button></div>
              <div v-if="!f.photos.length" class="ph look" :style="{ background: look.bg }"><i>{{ look.icon }}</i></div>
              <label v-if="f.photos.length + uploading < MEETUP_PHOTOS_MAX" class="ph add"><input type="file" accept="image/*" multiple hidden data-testid="smf-photo-input" @change="addPhotos" />
                <span>＋</span><small>{{ uploading ? t('loading') : t('hz.sm.f.photo_add') }}</small></label>
            </div>
            <small class="muted">{{ t('hz.sm.f.photos_note') }}</small></div></div>

        <div class="row"><span class="k">{{ t('hz.sm.f.fee') }}</span>
          <div class="v col">
            <div class="seg"><button v-for="k in (['free', 'aa', 'pay', 'class'] as const)" :key="k" type="button" :class="{ on: f.fee_kind === k }" :disabled="taken || (!!editId && (k === 'class') !== isClass)" :data-fee="k" @click="f.fee_kind = k">
              {{ t('hz.fee.' + k) }}<small v-if="k === 'class'">{{ t('hz.sm.f.fee_class_sub') }}</small></button></div>
            <input v-if="f.fee_kind === 'aa' || f.fee_kind === 'pay'" v-model="f.fee_text" maxlength="60" :placeholder="t('hz.sm.f.fee_ph')" data-testid="smf-fee-text" />
            <template v-if="isClass">
              <select v-model.number="f.class_id" :disabled="!!editId" data-testid="smf-class">
                <option :value="0" disabled>{{ t('hz.sm.f.class_pick') }}</option>
                <option v-if="editId && f.class_id && !session_" :value="f.class_id">#{{ f.class_id }}</option>
                <option v-for="c in picks?.classes ?? []" :key="c.session_id" :value="c.session_id">{{ c.name }} · {{ sessionText(c) }}</option></select>
              <small v-if="picks && !picks.classes.length && !editId" class="warn" data-testid="smf-class-none">{{ t('hz.sm.f.class_none') }}</small>
              <p class="ox-tip small">{{ t('hz.sm.f.class_note', { price: session_ ? money(session_.price, session_.currency) : '' }) }}</p>
            </template>
            <small v-else class="muted">{{ t('hz.sm.f.fee_note') }}</small></div></div>

        <div class="row"><span class="k">{{ t('hz.sm.f.when') }} *</span>
          <div class="v col">
            <template v-if="!isClass">
              <span class="inl"><input v-model="f.starts" type="datetime-local" :min="editId ? undefined : minStart" :max="maxStart" data-testid="smf-starts" />
                <select v-model.number="f.minutes" data-testid="smf-minutes"><option v-for="n in LONGS" :key="n" :value="n">{{ longName(n) }}</option>
                  <option v-if="!LONGS.includes(f.minutes)" :value="f.minutes">{{ longName(f.minutes) }}</option></select></span>
            </template>
            <small v-else class="muted">{{ session_ ? sessionText(session_) : t('hz.sm.f.class_pick') }} · {{ t('hz.sm.f.class_fixed') }}</small></div></div>

        <div class="row"><span class="k">{{ t('hz.sm.f.place') }}</span>
          <div class="v col">
            <div class="seg"><button v-for="k in (['store', 'public'] as const)" :key="k" type="button" :class="{ on: f.place_kind === k }" :disabled="taken" :data-pk="k" @click="f.place_kind = k">
              {{ t('hz.sm.f.pk.' + k) }}<small>{{ k === 'store' ? brandRef?.name : t('hz.sm.f.pk.public_sub') }}</small></button></div>
            <template v-if="f.place_kind === 'public'">
              <button type="button" class="btn small" data-testid="smf-map" @click="picking = true">{{ f.at ? '✓ ' + t('hz.f.picked') + (f.area ? ' · ' + f.area : '') : t('hz.f.pick_map') }}</button>
              <input v-model="f.place_name" maxlength="60" :placeholder="t('hz.sm.f.place_pub_ph')" data-testid="smf-place" />
            </template>
            <input v-else v-model="f.place_name" maxlength="60" :placeholder="t('hz.sm.f.place_name_ph')" data-testid="smf-place" /></div></div>

        <div v-if="!isClass" class="row"><span class="k">{{ t('hz.sm.f.people') }}</span>
          <div class="v inl wrap">
            <label>{{ t('hz.sm.f.max') }} <input v-model.number="f.max" type="number" min="3" max="500" class="num" data-testid="smf-max" /></label>
            <label class="ck"><input v-model="f.min_on" type="checkbox" data-testid="smf-min-on" />{{ t('hz.sm.f.min') }}</label>
            <input v-if="f.min_on" v-model.number="f.min" type="number" min="3" :max="f.max" class="num" data-testid="smf-min" />
            <label>{{ t('hz.sm.f.plus') }} <select v-model.number="f.plus_max" :disabled="taken" data-testid="smf-plus"><option v-for="n in 6" :key="n" :value="n - 1">{{ n - 1 }}</option></select></label>
            <label>{{ t('hz.sm.f.close') }} <select v-model.number="f.close_minutes" data-testid="smf-close"><option v-for="n in CLOSES" :key="n" :value="n">{{ t('hz.sm.f.close_at', { n: longName(n) }) }}</option>
              <option v-if="!CLOSES.includes(f.close_minutes)" :value="f.close_minutes">{{ t('hz.sm.f.close_at', { n: longName(f.close_minutes) }) }}</option></select></label></div></div>

        <div class="row"><span class="k">{{ t('hz.sm.f.coupon') }}</span>
          <div class="v col">
            <span class="inl"><label class="ck"><input v-model="f.coupon_on" type="checkbox" :disabled="!picks?.batches.length && !f.coupon_batch" data-testid="smf-coupon-on" />{{ t('hz.sm.f.coupon_on') }}</label>
              <select v-if="f.coupon_on" v-model.number="f.coupon_batch" data-testid="smf-coupon">
                <option v-for="b in picks?.batches ?? []" :key="b.id" :value="b.id">{{ couponLine(b) }}</option>
                <option v-if="f.coupon_batch && !picks?.batches.some(b => b.id === f.coupon_batch)" :value="f.coupon_batch">#{{ f.coupon_batch }}</option></select></span>
            <small v-if="picks && !picks.batches.length" class="muted" data-testid="smf-coupon-none">{{ t('hz.sm.f.coupon_none') }}</small>
            <small v-else class="muted">{{ t('hz.sm.f.coupon_note') }}</small></div></div>

        <div class="row"><span class="k">{{ t('hz.sm.f.items') }}</span>
          <div class="v col">
            <div class="items">
              <span v-for="id in f.items" :key="id" class="it" data-testid="smf-item" :data-id="id">
                <img v-small="80" v-if="itemView(id)?.pic" :src="itemView(id)?.pic" alt="" /><i v-else>{{ [...(itemView(id)?.name ?? '#')][0] }}</i>
                <small>{{ itemView(id)?.name ?? '#' + id }}</small><button type="button" class="x" @click="dropItem(id)">×</button></span>
              <button v-if="f.items.length < MEETUP_ITEMS_MAX" type="button" class="it add" data-testid="smf-items-add" @click="itemsOpen = true">＋</button>
            </div>
            <small class="muted">{{ t('hz.sm.f.items_note', { n: MEETUP_ITEMS_MAX }) }}</small></div></div>

        <div v-if="picks?.runs.length || f.go_code" class="row"><span class="k">{{ t('hz.sm.f.go') }}</span>
          <div class="v col">
            <select v-model="f.go_code" data-testid="smf-go"><option value="">{{ t('hz.sm.f.go_none') }}</option>
              <option v-for="r in picks?.runs ?? []" :key="r.code" :value="r.code">{{ r.place_name || r.code }} · {{ dayOf(r.serve_at, tz, intlTag()) }} {{ clockOf(r.serve_at, tz, intlTag()) }}</option>
              <option v-if="f.go_code && !picks?.runs.some(r => r.code === f.go_code)" :value="f.go_code">{{ f.go_code }}</option></select>
            <small class="muted">{{ t('hz.sm.f.go_note') }}</small></div></div>

        <div class="row"><span class="k">{{ t('hz.sm.f.audience') }}</span>
          <div class="v col">
            <div class="seg"><button v-for="k in (['public', 'groups', 'link'] as const)" :key="k" type="button" :class="{ on: f.audience === k }" :disabled="!widerThan(seenBy, k)" :data-au="k" @click="f.audience = k">{{ t('hz.sm.f.au.' + k) }}</button></div>
            <div v-if="f.audience === 'groups'" class="ox-chips">
              <button v-for="g in brandGroups ?? []" :key="g.id" type="button" :class="{ on: f.groups.includes(g.id) }" :disabled="wasGroups.includes(g.id)" :data-group="g.id" @click="toggleGroup(g.id)">{{ g.name }}</button>
              <small v-if="brandGroups && !brandGroups.length" class="muted">{{ t('hz.sm.f.groups_none') }}</small></div>
            <label v-if="f.audience === 'public'" class="ck"><input v-model="f.to_feed" type="checkbox" data-testid="smf-feed" />{{ t('hz.sm.f.to_feed') }} <small class="muted">{{ t('hz.sm.f.to_feed_sub') }}</small></label>
            <input v-if="f.audience === 'public' && f.to_feed" v-model="f.words" maxlength="300" :placeholder="t('hz.sm.f.words')" data-testid="smf-words" />
            <label class="ck"><input v-model="f.fan_group" type="checkbox" :disabled="!picks?.fans && !f.fan_group" data-testid="smf-fans" />{{ t('hz.sm.f.fans') }}
              <small v-if="picks && !picks.fans" class="muted">{{ t('hz.sm.f.fans_none') }}</small></label>
            <label v-if="!isClass" class="ck"><input :checked="f.checkin || f.coupon_on" type="checkbox" :disabled="f.coupon_on" data-testid="smf-checkin" @change="f.checkin = ($event.target as HTMLInputElement).checked" />{{ t('hz.sm.f.checkin') }}
              <small class="muted">{{ t(f.coupon_on ? 'hz.sm.f.checkin_coupon' : 'hz.sm.f.checkin_sub') }}</small></label></div></div>

        <div class="row" data-testid="smf-group-card"><span class="k">{{ t('hz.sm.f.group') }}</span>
          <div class="v col">
            <label class="ck"><input v-model="f.group" type="checkbox" data-testid="smf-group" />{{ t('hz.sm.f.group_on') }}
              <small class="muted">{{ t('hz.sm.f.group_sub') }}</small></label>
            <template v-if="f.group">
              <label class="ck"><input v-model="f.group_ask" type="checkbox" data-testid="smf-group-ask" />{{ t('hz.sm.f.group_ask') }}
                <small class="muted">{{ t('hz.f.group_ask_sub') }}</small></label>
              <small class="muted">{{ t('hz.f.group_hours') }}</small>
              <div class="ox-chips"><button v-for="h in MEETUP_GROUP_HOURS" :key="h" type="button" :class="{ on: f.group_hours === h }" :data-hours="h"
                @click="f.group_hours = h">{{ f.group_hours === h ? t('hz.f.group_hour', { n: h }) : h }}</button></div>
              <small class="muted" data-testid="smf-group-note">ⓘ {{ t('hz.sm.f.group_note') }}</small>
            </template></div></div>

        <label class="row"><span class="k">{{ t('hz.sm.f.intro') }}</span>
          <textarea v-model="f.intro" rows="4" maxlength="1000" :placeholder="t('hz.sm.f.intro_ph')" data-testid="smf-intro"></textarea></label>

        <div v-if="error" class="banner bad" data-testid="smf-error">⚠ {{ error }}
          <button v-if="askAnyway" type="button" class="btn small" data-testid="smf-anyway" @click="publish(true)">{{ t('hz.sm.f.anyway') }}</button></div>
        <div class="foot">
          <router-link :to="editId ? `/merchant/meetups/${editId}` : '/merchant/meetups'" class="btn">{{ t('hz.sm.f.cancel') }}</router-link>
          <button class="btn primary" :disabled="!ok || busy" data-testid="smf-publish">{{ editId ? t('hz.sm.f.save') : t('hz.sm.f.publish') }}</button>
        </div>
      </form>

      <aside class="ox-stack side">
        <section class="ox-panel">
          <div class="ox-panel-h"><h2>{{ t('hz.sm.f.preview') }} <span class="n">{{ t('hz.sm.f.preview_sub') }}</span></h2></div>
          <MeetupItem :m="preview" still data-testid="smf-preview" />
        </section>
      </aside>
    </div>

    <div v-if="picking" class="sheet-mask" style="z-index:90" @click.self="picking = false">
      <div class="sheet tall"><PlacePicker :start="f.at ? { lat: f.at[0], lng: f.at[1] } : mall.loc?.lat != null && mall.loc?.lng != null ? { lat: mall.loc.lat, lng: mall.loc.lng } : null" keepable @done="picked" @close="picking = false" /></div>
    </div>
    <CardPicker v-if="itemsOpen" mode="desk" :bid="bid" :brand="f.brand" tab="item" post @send="addItems" @close="itemsOpen = false" />
  </div>
  </div>
</template>

<style scoped>
.smf { display: grid; gap: 14px; }
.side { position: sticky; top: 16px; }
.row { display: grid; grid-template-columns: 96px minmax(0, 1fr); gap: 12px; align-items: start; }
.row .k { color: #5b4636; font-size: 14px; padding-top: 8px; }
.v { display: flex; gap: 8px; align-items: center; min-width: 0; }
.v.col { flex-direction: column; align-items: stretch; }
.v.wrap { flex-wrap: wrap; }
.inl { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.smf input:not([type=checkbox]), .smf select, .smf textarea { font: inherit; font-size: 14px; border: 1px solid var(--line); border-radius: 8px; padding: 7px 10px; background: #fff; box-sizing: border-box; }
.smf .v > input:not([type=checkbox]), .smf textarea { width: 100%; }
.num { width: 76px; text-align: center; }
.cats > button { display: grid; text-align: start; }
.cats small { font-size: 11px; color: var(--muted); font-weight: 400; }
.seg { display: inline-grid; grid-auto-flow: column; border: 1px solid var(--line); border-radius: 10px; overflow: hidden; justify-self: start; align-self: flex-start; }
.seg button { border: 0; background: #fff; padding: 7px 14px; font: inherit; font-size: 14px; cursor: pointer; color: #5b4636; display: grid; gap: 1px; text-align: start; }
.seg button + button { border-inline-start: 1px solid var(--line); }
.seg button.on { background: var(--pink, #fdeae4); color: var(--brand, #9b1c1c); font-weight: 600; }
.seg button small { font-size: 11px; color: var(--muted); font-weight: 400; }
.seg button:disabled:not(.on) { opacity: .45; cursor: default; }
.ck { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; font-size: 14px; }
.ck input { width: 16px; height: 16px; accent-color: var(--brand, #9b1c1c); }
.photos, .items { display: flex; flex-wrap: wrap; gap: 8px; }
.ph, .it { position: relative; width: 64px; height: 64px; border-radius: 8px; overflow: hidden; background: #efe6d8; display: grid; place-items: center; }
.ph img, .it img { width: 100%; height: 100%; object-fit: cover; }
.ph.cover { box-shadow: 0 0 0 2px var(--gold, #d8a64a); }
.ph.look i { font-style: normal; font-size: 26px; }
.ph.add, .it.add { border: 1.5px dashed #d9c6a8; background: #fffaf2; cursor: pointer; color: var(--muted); font-size: 22px; }
.ph.add { display: grid; place-content: center; justify-items: center; font-size: 13px; }
.it i { font-style: normal; font-size: 22px; color: #8a6d52; }
.it small { position: absolute; left: 0; right: 0; bottom: 0; background: rgba(40, 28, 20, .6); color: #fff; font-size: 10.5px; padding: 1px 3px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.x { position: absolute; top: 2px; right: 2px; width: 18px; height: 18px; border-radius: 50%; border: 0; background: rgba(40, 28, 20, .65); color: #fff; cursor: pointer; line-height: 1; font-size: 12px; }
.warn { color: #a15c07; }
.small { font-size: 13px; margin: 0; }
.foot { display: flex; justify-content: flex-end; gap: 10px; }
.sheet.tall { height: min(90vh, 720px); display: flex; flex-direction: column; }
@media (max-width: 720px) { .row { grid-template-columns: minmax(0, 1fr); gap: 4px; } .row .k { padding-top: 0; font-weight: 600; } }
</style>
