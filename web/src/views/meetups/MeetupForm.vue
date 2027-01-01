<script setup lang="ts">
// Starting a meetup, or changing one (docs/MEETUP_DESIGN.md §5, HZ1–HZ14,
// 效果图 01): three steps. ① its kind, pictures, title and words; ② when,
// where (a public place on the map with its name, a store from the mall, or
// a private place whose address only those let in see), how many and the
// deadline; ③ the cost (words only: the platform takes no money), how one
// signs up and the host's questions, who sees it and its post in the feed.
// The first time the community's profile comes first, and "发起人须知" once.
// The server checks it all again. Once people signed up, what was promised
// stays (HZ14): the page says so and the server refuses the rest.
// ?again=<code>, from the host's page of one that is over (HZ38): filled in
// from it but its time, and sent as held again. Starting one it may be held
// every week (HZ39) and have its group (HZ40). Check-in is off unless the
// host says (docs/MEETUP_GROUP_DESIGN.md HZ69); its group lets those who
// only want to come in first, straight or asking the host, for so many hours
// (HZ76): asking is on for a private place or one the host approves, until
// the host says otherwise.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, newKey } from '../../api'
import { myGroups, type MyGroup } from '../../groups'
import { locale, t } from '../../i18n'
import { mall, mallCountry, mallStores, shortPlace, type MallStore } from '../../mall'
import {
  MEETUP_CATS, MEETUP_GROUP_HOURS, MEETUP_PHOTOS_MAX, MEETUP_QUESTIONS_MAX, MEETUP_WEEKS, askedAgain, blockedText, catLook, catName, createMeetup, editMeetup, meetupPage, meetupQuota,
  ownMeetup, widerThan, type MeetupIn, type MeetupPhoto, type MeetupQuota,
} from '../../meetups'
import { meetupError } from '../../meetupError'
import { minutesBetween } from '../../meetupWhen'
import { postPhoto } from '../../plaza'
import type { Picked } from '../../picked'
import PlacePicker from '../PlacePicker.vue'
import PlazaPage from '../plaza/PlazaPage.vue'
import MeetupGate from './MeetupGate.vue'
import { levelsShown, needLook } from '../../level/look'

const props = defineProps<{ code?: string }>()
const route = useRoute(), router = useRouter()
const editing = computed(() => !!props.code)
// who sees the meetup being changed: it only gets wider
const seenBy = ref<MeetupIn['audience'] | ''>('')
const again = computed(() => !props.code && typeof route.query.again === 'string' ? route.query.again : '')
const LONGS = [30, 60, 90, 120, 180, 240, 360, 1440, 2880, 4320]
const CLOSES = [30, 60, 120, 240, 720, 1440, 2880, 4320, 10080]

const quota = ref<MeetupQuota | null>(null)
const step = ref(1), error = ref(''), busy = ref(false), uploading = ref(0), picking = ref(false), notes = ref(false), askAnyway = ref(false)
const id = ref(0), taken = ref(false), code = ref(''), againOf = ref(0), groupWas = ref(false)
const groups = ref<MyGroup[] | null>(null)
// the groups the meetup being changed went to: they keep its card (HZ12)
const wasGroups = ref<number[]>([])
const storeQ = ref(''), stores = ref<MallStore[] | null>(null), storeName = ref('')
const f = reactive({
  category: '', photos: [] as MeetupPhoto[], title: '', intro: '',
  starts: '', minutes: 120, place_kind: 'public' as MeetupIn['place_kind'], place_name: '', place_line: '', at: null as [number, number] | null,
  area: '', store_brand: 0, store_slug: '',
  max: 10, min_on: false, min: 3, plus_max: 0, close_minutes: 120,
  fee_kind: 'free' as MeetupIn['fee_kind'], fee_text: '', approve: false, questions: [] as string[],
  audience: 'public' as MeetupIn['audience'], groups: [] as number[], to_feed: true, words: '', list_shown: true, lang: '',
  checkin: false, group: false, group_ask: false, group_hours: 24, weeks: 0, go: '',
})
// asking follows the place and signing up until the host picks (HZ76)
const askPicked = ref(false)
watch(() => [f.place_kind, f.approve], () => { if (!askPicked.value) f.group_ask = f.place_kind === 'private' || f.approve })
const pickAsk = (on: boolean) => { askPicked.value = true; f.group_ask = on }
// a group order of one's own hung on it (HZ53): its link pasted, /go/<code>, or the code
const goCode = computed(() => { const v = f.go.trim(); const m = v.match(/\/go\/([A-Za-z0-9]+)/); return (m ? m[1] : /^[A-Za-z0-9]{4,16}$/.test(v) ? v : '') })
let key = newKey()

// datetime-local is the device's clock; the meetup keeps an instant
const pad = (n: number) => String(n).padStart(2, '0')
const localInput = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
const minStart = localInput(new Date(Date.now() + 65 * 60e3))
const maxStart = localInput(new Date(Date.now() + 89 * 86400e3))
const maxPeople = computed(() => quota.value?.max_people ?? 200)
const longName = (n: number) => n < 60 ? t('hz.f.mins', { n }) : n < 1440 ? t('hz.f.hours', { n: n % 60 ? (n / 60).toFixed(1) : n / 60 }) : t('hz.f.days', { n: n / 1440 })

const ok1 = computed(() => !!f.category && [...f.title.trim()].length >= 4 && !uploading.value)
const ok2 = computed(() => !!f.starts && (f.place_kind === 'store' ? !!(f.store_brand || f.store_slug) : !!f.at) &&
  (f.place_kind !== 'public' || !!f.place_name.trim()) && (f.place_kind !== 'private' || !!f.place_line.trim()) &&
  f.max >= 3 && (!f.min_on || (f.min >= 3 && f.min <= f.max)))
// a group closed since, or left, is no longer one to send it to
const toGroups = computed(() => f.groups.filter(g => groups.value?.some(x => x.id === g) ?? true))
const ok3 = computed(() => (f.fee_kind === 'free' || !!f.fee_text.trim()) && (f.audience !== 'groups' || toGroups.value.length > 0) && (!f.go.trim() || !!goCode.value))
// one set already goes on, and is changed: kept from starting new ones, at
// their most, or the country for stores now, its host still may; the server
// says so of words written anew while muted. Only the community paused stops
// it all (review d70f746 F20-5)
const blocked = computed(() => {
  const why = quota.value?.why ?? ''
  return editing.value ? (why === 'paused' ? why : '') : why === 'gate' ? '' : why
})

async function loadQuota() {
  try { quota.value = await meetupQuota(mallCountry()) } catch (e) { error.value = meetupError(e) }
}
onMounted(async () => {
  needLook()
  await loadQuota()
  void myGroups().then(r => { groups.value = r.groups.filter(g => g.kind === 'own' && g.status === 'active') }).catch(() => { groups.value = [] })
  const from = props.code || again.value
  if (!from) return
  try {
    const pg = await meetupPage(from)
    const x = await ownMeetup(pg.id)
    if (props.code) { id.value = x.id; seenBy.value = x.audience; taken.value = !!x.taken; code.value = x.code; if (x.audience === 'groups') wasGroups.value = (x.groups ?? []).map(g => g.id) } else againOf.value = x.id
    groupWas.value = x.group_on
    const s = new Date(x.starts_at)
    Object.assign(f, {
      category: x.category, photos: x.photos.map(p => ({ url: p.url, w: p.w ?? 0, h: p.h ?? 0 })), title: x.title, intro: x.intro,
      // held again: all but its time
      starts: props.code ? localInput(s) : '', minutes: minutesBetween(x.starts_at, x.ends_at), place_kind: x.place_kind, place_name: x.place_name,
      place_line: x.place_line ?? '', at: x.place_kind === 'store' ? null : x.at, area: x.area, store_brand: x.store?.brand_id ?? 0,
      max: x.max_people, min_on: !!(props.code ? x.min_people : x.min_own ?? x.min_people), min: (props.code ? x.min_people : x.min_own ?? x.min_people) ?? 3, plus_max: x.plus_max, close_minutes: minutesBetween(x.closes_at, x.starts_at),
      fee_kind: x.fee_kind === 'class' ? 'pay' : x.fee_kind, fee_text: x.fee_text ?? '', approve: x.approve, questions: [...x.questions],
      audience: x.audience, groups: (x.groups ?? []).map(g => g.id), to_feed: !!x.in_feed, words: x.post?.body ?? '', list_shown: x.list_shown, lang: x.lang ?? '',
      checkin: x.checkin, group: x.group_on, weeks: 0, go: props.code ? x.go_code ?? '' : '',
    })
    if (x.group_hours) { f.group_ask = !!x.group_ask; f.group_hours = x.group_hours; askPicked.value = true }
    storeName.value = x.store?.name ?? ''
  } catch (e) { error.value = meetupError(e) }
})

async function addPhotos(e: Event) {
  const input = e.target as HTMLInputElement
  const files = [...(input.files ?? [])].slice(0, Math.max(0, MEETUP_PHOTOS_MAX - f.photos.length - uploading.value))
  input.value = ''
  uploading.value += files.length
  for (const file of files) {
    try {
      const p = await postPhoto(file)
      if (f.photos.length < MEETUP_PHOTOS_MAX) f.photos.push(p)
    } catch { error.value = t('hz.f.photo_err') }
    uploading.value--
  }
}
const dropPhoto = (i: number) => { f.photos.splice(i, 1) }
const first = (i: number) => { if (i > 0) f.photos.unshift(...f.photos.splice(i, 1)) }
// the name the map gave last: picked again, it goes with its place, and what
// the host typed stays (review d70f746 F20-16)
let named = ''
function picked(p: Picked) {
  f.at = [p.lat, p.lng]
  if (f.place_kind === 'public' && (!f.place_name.trim() || f.place_name === named)) f.place_name = named = shortPlace(p.name || '').slice(0, 60)
  f.area = shortPlace(p.name || '').slice(0, 60)
  picking.value = false
}
let storeSeq = 0
async function findStores() {
  const l = mall.loc, n = ++storeSeq
  if (!l) { stores.value = []; return }
  try {
    const r = await mallStores(l, { q: storeQ.value.trim() })
    if (n === storeSeq) stores.value = r.stores.slice(0, 20)
  } catch { if (n === storeSeq) stores.value = [] }
}
function pickStore(s: MallStore) { f.store_slug = s.slug; f.store_brand = 0; storeName.value = s.name; stores.value = null }
const addQuestion = () => { if (f.questions.length < MEETUP_QUESTIONS_MAX) f.questions.push('') }
function toggleGroup(g: number) { f.groups = f.groups.includes(g) ? f.groups.filter(x => x !== g) : [...f.groups, g] }

function body(notesOK = false, anyway = false): MeetupIn {
  return {
    title: f.title.trim(), intro: f.intro.trim(), category: f.category, photos: f.photos, starts_at: new Date(f.starts).toISOString(), minutes: f.minutes,
    place_kind: f.place_kind, place_name: f.place_name.trim(), place_line: f.place_kind === 'private' ? f.place_line.trim() : '',
    at: f.place_kind === 'store' ? null : f.at, store_brand: f.place_kind === 'store' ? f.store_brand : 0, store_slug: f.place_kind === 'store' ? f.store_slug : '',
    min_people: f.min_on ? f.min : null, max_people: f.max, plus_max: f.plus_max, close_minutes: f.close_minutes, approve: f.approve,
    questions: f.questions.map(q => q.trim()).filter(Boolean), fee_kind: f.fee_kind, fee_text: f.fee_kind === 'free' ? '' : f.fee_text.trim(),
    audience: f.audience, groups: f.audience === 'groups' ? toGroups.value : [], list_shown: f.list_shown,
    to_feed: f.audience === 'public' && f.to_feed, words: f.words.trim(), lang: f.lang || locale.value, notes_ok: notesOK, anyway,
    checkin: f.checkin, go_code: goCode.value, group_ask: f.group_ask, group_hours: f.group_hours,
    // the group only when it changes, so a group closed from its page stays closed on an edit
    ...(editing.value ? (f.group !== groupWas.value ? { group: f.group } : {}) : { group: f.group, again_of: againOf.value || undefined, weeks: f.weeks || undefined }),
  }
}
async function publish(anyway = false) {
  if (!ok1.value || !ok2.value || !ok3.value || busy.value) return
  if (!editing.value && quota.value?.need_notes && !notes.value) { notes.value = true; return }
  busy.value = true; error.value = ''; askAnyway.value = false
  try {
    if (editing.value) {
      await editMeetup(id.value, body(false, anyway))
      void router.replace(`/events/${code.value}`)
    } else {
      const out = await createMeetup(body(!!quota.value?.need_notes, anyway), key)
      key = newKey()
      void router.replace(`/events/${out.code}`)
    }
  } catch (e) {
    error.value = meetupError(e)
    askAnyway.value = askedAgain(e)
    if (e instanceof ApiError && e.code === 'MEETUP_NOTES') notes.value = true
  }
  busy.value = false
}
function notesDone() { notes.value = false; if (quota.value) quota.value.need_notes = false; void publishNoted() }
// the notes were read: the next press sends notes_ok, once
async function publishNoted() {
  if (busy.value) return
  busy.value = true; error.value = ''
  try {
    const out = await createMeetup(body(true, false), key)
    key = newKey()
    void router.replace(`/events/${out.code}`)
  } catch (e) { error.value = meetupError(e); askAnyway.value = askedAgain(e) }
  busy.value = false
}
const look = computed(() => catLook(f.category || 'other'))
</script>

<template>
  <PlazaPage channel="events" :title="editing ? t('hz.f.title_edit') : again ? t('hz.f.title_again') : t('hz.f.title_new')" back="/events" :open="false" narrow tab="me">
    <div v-if="!quota && !error" class="muted">{{ t('loading') }}</div>
    <div v-if="error && !quota" class="banner bad">{{ error }}</div>
    <template v-if="quota">
      <div v-if="quota.why === 'gate' && !editing" class="card"><MeetupGate :age-min="quota.age_min" @done="loadQuota" /></div>
      <div v-else-if="blocked" class="card empty" data-testid="meetup-form-blocked" :data-why="blocked">
        {{ blocked === 'limit' ? t('hz.why.limit', { n: quota.open }) : blocked === 'blocked' ? blockedText(quota.blocked_until) : t('hz.why.' + blocked) }}
      </div>

      <form v-else class="mf" data-testid="meetup-form" @submit.prevent="step < 3 ? step++ : publish()">
        <div class="steps"><span v-for="n in 3" :key="n" :class="{ on: step >= n }" /></div>
        <p class="small muted sttl">{{ t('hz.f.step' + step) }}</p>
        <p v-if="taken" class="note small" data-testid="meetup-form-fixed">{{ t('hz.f.fixed') }}</p>
        <!-- once the earlier one is filled in: until then the form is empty -->
        <p v-if="again && againOf && step === 1" class="note small" data-testid="meetup-form-again">{{ t('hz.f.again_note') }}</p>

        <template v-if="step === 1">
          <div class="fld col"><span>{{ t('hz.f.category') }}</span>
            <div class="chips"><button v-for="c in MEETUP_CATS" :key="c" type="button" :class="{ on: f.category === c }" :disabled="taken" :data-cat="c" @click="f.category = c">{{ catName(c) }}</button></div>
            <small class="muted">{{ t('hz.f.cat_note') }}</small></div>
          <div class="fld col"><span>{{ t('hz.f.cover') }}</span>
            <div class="photos">
              <div v-for="(p, i) in f.photos" :key="p.url" class="ph" :class="{ cover: i === 0 }" data-testid="meetup-photo">
                <img :src="p.url" alt="" @click="first(i)" /><button type="button" class="x" :aria-label="t('xz.delete')" @click="dropPhoto(i)">×</button></div>
              <div v-if="!f.photos.length" class="ph look" :style="{ background: look.bg }"><i>{{ look.icon }}</i></div>
              <label v-if="f.photos.length + uploading < MEETUP_PHOTOS_MAX" class="ph add" data-testid="meetup-photo-add">
                <input type="file" accept="image/*" multiple hidden data-testid="meetup-photo-input" @change="addPhotos" />
                <span>📷</span><small>{{ uploading ? t('loading') : t('hz.f.photo_add') }}</small></label>
            </div>
            <small class="muted">{{ t('hz.f.cover_note') }}</small></div>
          <label class="fld col"><span>{{ t('hz.f.title') }} <small class="muted">{{ [...f.title].length }}/40</small></span>
            <input v-model="f.title" maxlength="40" :placeholder="t('hz.f.title_ph')" data-testid="meetup-f-title" /></label>
          <label class="fld col"><span>{{ t('hz.f.intro') }}</span>
            <textarea v-model="f.intro" rows="5" maxlength="1000" :placeholder="t('hz.f.intro_ph')" data-testid="meetup-f-intro"></textarea></label>
        </template>

        <template v-else-if="step === 2">
          <div class="fld col"><span>{{ t('hz.f.when') }}</span>
            <input v-model="f.starts" type="datetime-local" :min="editing ? undefined : minStart" :max="maxStart" data-testid="meetup-f-starts" />
            <small class="muted">{{ t('hz.f.when_note') }}</small>
            <span>{{ t('hz.f.long') }}</span>
            <select v-model.number="f.minutes" data-testid="meetup-f-minutes"><option v-for="n in LONGS" :key="n" :value="n">{{ longName(n) }}</option>
              <option v-if="!LONGS.includes(f.minutes)" :value="f.minutes">{{ longName(f.minutes) }}</option></select>
            <template v-if="!editing">
              <span>{{ t('hz.f.weeks') }}</span>
              <select v-model.number="f.weeks" data-testid="meetup-f-weeks"><option v-for="n in MEETUP_WEEKS" :key="n" :value="n">{{ n ? t('hz.f.weeks_n', { n }) : t('hz.f.weeks_none') }}</option></select>
              <small v-if="f.weeks" class="muted">{{ t('hz.f.weeks_note') }}</small>
            </template></div>
          <div class="fld col"><span>{{ t('hz.f.place') }}</span>
            <div class="seg3"><button v-for="k in (['public', 'store', 'private'] as const)" :key="k" type="button" :class="{ on: f.place_kind === k }" :disabled="taken" :data-pk="k" @click="f.place_kind = k">
              {{ t('hz.f.pk.' + k) }}<small v-if="k === 'private'">{{ t('hz.f.pk.private_sub') }}</small></button></div>
            <template v-if="f.place_kind !== 'store'">
              <button type="button" class="btn small" data-testid="meetup-f-map" @click="picking = true">{{ f.at ? '✓ ' + t('hz.f.picked') + (f.area ? ' · ' + f.area : '') : t('hz.f.pick_map') }}</button>
              <input v-model="f.place_name" maxlength="60" :placeholder="t(f.place_kind === 'private' ? 'hz.f.place_name_in' : 'hz.f.place_name_ph')" data-testid="meetup-f-place" />
              <input v-if="f.place_kind === 'private'" v-model="f.place_line" maxlength="200" :placeholder="t('hz.f.place_line_ph')" data-testid="meetup-f-line" />
            </template>
            <template v-else>
              <p v-if="storeName" class="picked">🏪 <b data-testid="meetup-f-store-name">{{ storeName }}</b> <button type="button" class="linkish" @click="storeName = ''; f.store_slug = ''; f.store_brand = 0">{{ t('hz.f.store_change') }}</button></p>
              <template v-else>
                <div class="row"><input v-model="storeQ" :placeholder="t('hz.f.store_q')" data-testid="meetup-f-store-q" @keydown.enter.prevent="findStores" />
                  <button type="button" class="btn small" data-testid="meetup-f-store-find" @click="findStores">{{ t('pz.search') }}</button></div>
                <div v-if="stores" class="stores">
                  <button v-for="s in stores" :key="s.slug" type="button" :data-slug="s.slug" @click="pickStore(s)"><b>{{ s.name }}</b><small>{{ [s.district, s.city].filter(Boolean).join(' · ') }}</small></button>
                  <small v-if="!stores.length" class="muted">{{ t('hz.f.store_none') }}</small></div>
              </template>
              <input v-model="f.place_name" maxlength="60" :placeholder="t('hz.f.place_name_ph')" />
            </template></div>
          <div class="fld col"><span>{{ t('hz.f.people') }}</span>
            <div class="step2"><span>{{ t('hz.f.max') }}<small>{{ t('hz.f.max_note', { n: maxPeople }) }}</small></span>
              <input v-model.number="f.max" type="number" min="3" :max="maxPeople" data-testid="meetup-f-max" /></div>
            <div class="step2"><label class="ck"><input v-model="f.min_on" type="checkbox" data-testid="meetup-f-min-on" />{{ t('hz.f.min') }}</label>
              <input v-if="f.min_on" v-model.number="f.min" type="number" min="3" :max="f.max" data-testid="meetup-f-min" /></div>
            <small class="muted">{{ t('hz.f.min_note') }}</small>
            <div class="step2"><span>{{ t('hz.f.plus') }}<small>{{ t('hz.f.plus_note') }}</small></span>
              <select v-model.number="f.plus_max" :disabled="taken" data-testid="meetup-f-plus"><option v-for="n in 6" :key="n" :value="n - 1">{{ n - 1 }}</option></select></div>
            <small v-if="quota.newbie" class="note small">{{ t('hz.f.newbie', { n: quota.max_people }) }}</small></div>
          <div class="fld col"><span>{{ t('hz.f.close') }}</span>
            <div class="chips"><button v-for="n in CLOSES" :key="n" type="button" :class="{ on: f.close_minutes === n }" :data-close="n" @click="f.close_minutes = n">{{ t('hz.f.close_at', { n: longName(n) }) }}</button></div></div>
        </template>

        <template v-else>
          <div class="fld col"><span>{{ t('hz.f.fee') }}</span>
            <div class="seg3"><button v-for="k in (['free', 'aa', 'pay'] as const)" :key="k" type="button" :class="{ on: f.fee_kind === k }" :data-fee="k" @click="f.fee_kind = k">{{ t('hz.fee.' + k) }}</button></div>
            <input v-if="f.fee_kind !== 'free'" v-model="f.fee_text" maxlength="60" :placeholder="t('hz.f.fee_ph.' + f.fee_kind)" data-testid="meetup-f-fee" />
            <p class="warn small">ⓘ {{ t('hz.f.fee_note') }}</p></div>
          <div class="fld col"><span>{{ t('hz.f.approve') }}</span>
            <div class="seg3"><button type="button" :class="{ on: !f.approve }" @click="f.approve = false">{{ t('hz.f.direct') }}</button>
              <button type="button" :class="{ on: f.approve }" data-testid="meetup-f-approve" @click="f.approve = true">{{ t('hz.f.ask') }}</button></div>
            <span class="sub">{{ t('hz.f.questions') }}</span>
            <div v-for="(q, i) in f.questions" :key="i" class="row"><input v-model="f.questions[i]" maxlength="60" :placeholder="t('hz.f.question_ph')" :data-testid="'meetup-f-q-' + i" />
              <button type="button" class="linkish" @click="f.questions.splice(i, 1)">×</button></div>
            <button v-if="f.questions.length < MEETUP_QUESTIONS_MAX" type="button" class="btn small" data-testid="meetup-f-q-add" @click="addQuestion">+ {{ t('hz.f.q_add') }}</button>
            <small class="muted">{{ t('hz.f.q_note') }}</small></div>
          <div class="fld col"><span>{{ t('hz.f.audience') }}</span>
            <div class="seg3"><button v-for="k in (['public', 'groups', 'link'] as const)" :key="k" type="button" :class="{ on: f.audience === k }" :disabled="!widerThan(seenBy, k)" :data-au="k" @click="f.audience = k">
              {{ t('hz.f.au.' + k) }}<small v-if="k === 'public'">{{ t('hz.f.au.public_sub') }}</small></button></div>
            <div v-if="f.audience === 'groups'" class="chips">
              <button v-for="g in groups ?? []" :key="g.id" type="button" :class="{ on: f.groups.includes(g.id) }" :disabled="wasGroups.includes(g.id)" :data-group="g.id" @click="toggleGroup(g.id)">{{ g.name }}</button>
              <small v-if="groups && !groups.length" class="muted">{{ t('hz.f.groups_none') }}</small></div>
            <label v-if="f.audience === 'public'" class="ck sw"><span>{{ t('hz.f.to_feed') }}<small>{{ t('hz.f.to_feed_sub') }}</small></span><input v-model="f.to_feed" type="checkbox" data-testid="meetup-f-feed" /></label>
            <input v-if="f.audience === 'public' && f.to_feed" v-model="f.words" maxlength="300" :placeholder="t('hz.f.words')" data-testid="meetup-f-words" />
            <label class="ck sw"><span>{{ t('hz.f.list_shown') }}<small>{{ t('hz.f.list_shown_sub') }}</small></span><input v-model="f.list_shown" type="checkbox" /></label>
            <label class="ck sw"><span>{{ t('hz.f.checkin') }}<small>{{ t(levelsShown() ? 'hz.f.checkin_sub_lv' : 'hz.f.checkin_sub') }}</small></span><input v-model="f.checkin" type="checkbox" data-testid="meetup-f-checkin" /></label>
            <small class="muted">{{ t('hz.f.au_note') }}</small></div>
          <div class="fld col" data-testid="meetup-f-group-card"><span>{{ t('hz.f.group_card') }} <small class="muted">{{ t('hz.f.optional') }}</small></span>
            <label class="ck sw"><span>{{ t('hz.f.group') }}<small>{{ t('hz.f.group_sub') }}</small></span><input v-model="f.group" type="checkbox" data-testid="meetup-f-group" /></label>
            <div v-if="f.group" class="grp-sub">
              <label class="ck sw"><span>{{ t('hz.f.group_ask') }}<small>{{ t('hz.f.group_ask_sub') }}</small></span>
                <input :checked="f.group_ask" type="checkbox" data-testid="meetup-f-group-ask" @change="pickAsk(($event.target as HTMLInputElement).checked)" /></label>
              <span class="sub">{{ t('hz.f.group_hours') }}</span>
              <div class="chips"><button v-for="h in MEETUP_GROUP_HOURS" :key="h" type="button" :class="{ on: f.group_hours === h }" :data-hours="h"
                @click="f.group_hours = h">{{ f.group_hours === h ? t('hz.f.group_hour', { n: h }) : h }}</button></div>
              <p class="note small">ⓘ {{ t('hz.f.group_note') }}</p>
            </div></div>
          <div class="fld col"><span>{{ t('hz.f.go') }}</span>
            <input v-model="f.go" maxlength="120" :placeholder="t('hz.f.go_ph')" data-testid="meetup-f-go" />
            <small :class="f.go.trim() && !goCode ? 'bad' : 'muted'">{{ f.go.trim() && !goCode ? t('hz.f.go_bad') : t('hz.f.go_note') }}</small></div>
          <p v-if="!editing" class="small muted">{{ t('hz.f.quota', { open: quota.open, max: quota.max }) }}</p>
        </template>

        <div v-if="error" class="banner bad" data-testid="meetup-form-error">⚠ {{ error }}
          <button v-if="askAnyway" type="button" class="btn small" data-testid="meetup-f-anyway" @click="publish(true)">{{ t('hz.f.ask_anyway') }}</button></div>
        <div class="foot">
          <button v-if="step > 1" type="button" class="btn" @click="step--">{{ t('hz.f.back') }}</button>
          <button v-if="step === 1" class="btn primary" :disabled="!ok1" data-testid="meetup-f-next">{{ t('hz.f.next') }}</button>
          <button v-else-if="step === 2" class="btn primary" :disabled="!ok2" data-testid="meetup-f-next">{{ t('hz.f.next') }}</button>
          <button v-else class="btn primary" :disabled="!ok1 || !ok2 || !ok3 || busy" data-testid="meetup-f-publish">{{ editing ? t('hz.f.save') : t('hz.f.publish') }}</button>
        </div>
      </form>
    </template>

    <div v-if="picking" class="sheet-mask pickm" @click.self="picking = false">
      <div class="sheet tall"><PlacePicker :start="f.at ? { lat: f.at[0], lng: f.at[1] } : mall.loc?.lat != null && mall.loc?.lng != null ? { lat: mall.loc.lat, lng: mall.loc.lng } : null" keepable @done="picked" @close="picking = false" /></div>
    </div>
    <div v-if="notes" class="sheet-mask pickm" @click.self="notes = false">
      <div class="sheet" data-testid="meetup-notes">
        <div class="sheet-head"><b>{{ t('hz.notes.title') }}</b></div>
        <div class="sheet-body"><ol class="notes"><li v-for="n in 4" :key="n">{{ t('hz.notes.' + n) }}</li></ol></div>
        <div class="sheet-foot"><button type="button" class="btn primary block" data-testid="meetup-notes-ok" @click="notesDone">{{ t('hz.notes.ok') }}</button></div>
      </div>
    </div>
  </PlazaPage>
</template>

<style scoped>
.mf { display: grid; gap: 12px; }
.steps { display: grid; grid-template-columns: repeat(3, 1fr); gap: 6px; }
.steps span { height: 4px; border-radius: 2px; background: #e8dccb; }
.steps span.on { background: var(--red); }
.sttl { margin: 0; }
.note { background: #fff8e8; border: 1px solid #f0d49a; border-radius: 10px; padding: 8px 10px; color: #7a4c00; margin: 0; }
.warn { background: #fff8e8; border: 1px solid #f0d49a; border-radius: 10px; padding: 8px 10px; color: #7a4c00; margin: 0; line-height: 1.6; }
.fld { display: grid; gap: 8px; background: var(--paper, #fff); border-radius: 12px; padding: 12px; }
.fld > span { color: var(--ink); font-size: 14px; font-weight: 600; }
.fld .sub { font-size: 14px; color: var(--muted); }
.fld input:not([type=checkbox]), .fld textarea, .fld select { width: 100%; box-sizing: border-box; font: inherit; font-size: 15px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; background: #fff; }
.fld textarea { resize: vertical; }
.chips { display: flex; flex-wrap: wrap; gap: 8px; }
.chips button { border: 1px solid #e3d5c0; background: #fff; color: #5b4636; border-radius: 999px; padding: 5px 12px; font-size: 14px; cursor: pointer; }
.chips button.on { border-color: var(--red, #9b1c1c); color: var(--red, #9b1c1c); background: #fff3ee; }
.chips button:disabled { opacity: .5; }
.seg3 { display: grid; grid-auto-flow: column; grid-auto-columns: 1fr; border: 1px solid #e3d5c0; border-radius: 10px; overflow: hidden; }
.seg3 button { border: 0; background: #fff; padding: 8px 4px; font-size: 14px; cursor: pointer; color: #5b4636; display: grid; gap: 1px; }
.seg3 button + button { border-inline-start: 1px solid #e3d5c0; }
.seg3 button.on { background: #fdeae4; color: var(--red); font-weight: 600; }
.seg3 button small { font-size: 11px; color: var(--muted); font-weight: 400; }
.seg3 button:disabled:not(.on) { opacity: .5; }
.photos { display: grid; grid-template-columns: repeat(4, 1fr); gap: 8px; }
.ph { position: relative; aspect-ratio: 1; border-radius: 10px; overflow: hidden; background: #efe6d8; }
.ph img { width: 100%; height: 100%; object-fit: cover; display: block; cursor: pointer; }
.ph.cover::after { content: ''; position: absolute; inset: 0; box-shadow: inset 0 0 0 3px var(--gold, #d8a64a); border-radius: 10px; pointer-events: none; }
.ph.look { display: grid; place-items: center; }
.ph.look i { font-style: normal; font-size: 34px; }
.ph .x { position: absolute; top: 4px; right: 4px; width: 22px; height: 22px; border-radius: 50%; border: 0; background: rgba(40, 28, 20, .65); color: #fff; cursor: pointer; line-height: 1; }
.ph.add { display: grid; place-content: center; justify-items: center; gap: 4px; border: 1.5px dashed #d9c6a8; background: #fffaf2; cursor: pointer; color: var(--muted); }
.step2 { display: flex; align-items: center; justify-content: space-between; gap: 10px; }
.step2 > span { display: grid; font-size: 14px; }
.step2 small { color: var(--muted); font-size: 12px; }
.step2 input, .step2 select { width: 96px !important; text-align: center; }
.ck { display: flex; align-items: center; gap: 8px; font-size: 14px; }
.ck input { width: 18px; height: 18px; accent-color: var(--red, #9b1c1c); flex: none; }
.ck.sw { justify-content: space-between; }
.ck.sw > span { display: grid; }
.ck.sw small { color: var(--muted); font-size: 12px; }
.grp-sub { display: grid; gap: 8px; border-inline-start: 2px solid #eadbc6; padding-inline-start: 12px; }
.row { display: flex; gap: 8px; align-items: center; }
.picked { margin: 0; }
.stores { display: grid; gap: 4px; max-height: 260px; overflow-y: auto; }
.stores button { display: grid; text-align: start; border: 1px solid #eee2d0; background: #fff; border-radius: 10px; padding: 8px 10px; cursor: pointer; }
.stores small { color: var(--muted); }
.linkish { border: 0; background: none; color: var(--red, #9b1c1c); cursor: pointer; font: inherit; padding: 0 4px; }
.foot { display: flex; gap: 10px; }
.foot .btn { flex: 1; min-height: 44px; }
.bad { color: var(--red, #9b1c1c); }
.empty { text-align: center; color: var(--muted); padding: 28px 12px; line-height: 1.8; }
.pickm { z-index: 90; }
.sheet.tall { height: min(90vh, 720px); display: flex; flex-direction: column; }
.notes { margin: 0; padding-inline-start: 20px; display: grid; gap: 8px; line-height: 1.6; }
</style>
