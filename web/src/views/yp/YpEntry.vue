<script setup lang="ts">
// An entry's page (docs/YELLOW_PAGES_DESIGN.md §6, HY10–HY16, 效果图 04): who,
// what, where, when open, what they speak and roughly what it costs, and the
// day its lister last said it is still there. Its numbers show once asked
// for, signed in, so many a day (HY12); an organisation's straight away. One
// who comes to you shows how far they go, never where they live (§15). Its
// recommendations are its post's likes and its talk the post's comments; the
// lister answers and folds them, never deletes (HY31). "…" copies its link
// and reports it (HY32); its lister edits, pauses or deletes it instead.
// Keeping it true (§22.4): the yellow bar three people hung (HY33); 报错 for
// its lister; the owner of one someone else listed claims it, or appeals
// one claimed by someone else (HY39–HY43); one whose private number it is
// has it hidden (HY34); its lister answers all that in YpKeep. 咨询 (§22.5)
// writes to its keeper here when it is kept by a person (HY13): the first
// message opens the conversation; 分享 hands on its link, QR or card.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '../../api'
import { customer, loadCustomer, loginRoute } from '../../customer'
import { prettyPhone, telHref, waHref } from '../../dial'
import { t } from '../../i18n'
import { mapsTo } from '../../riderSwap'
import { addComment, avatarOf, likePost, report, when } from '../../posts'
import { flush, postEvent } from '../../postStats'
import { storePath } from '../../site'
import { copyText } from '../../voids'
import { clientId } from '../../riderChat'
import {
  YP_MARKS, YP_REPORTS, catName, deleteYp, foldYpComment, hoursLines, langNameYp, openText, pauseYp, startYpChat, whereText, ypChatPath, ypDate, ypError, ypHit,
  hasNumbers, ypIcon, ypOpsFrom, ypPage, ypReveal, ypTone, type YpNumbers, type YpPage,
} from '../../yp'
import MeetupGate from '../meetups/MeetupGate.vue'
import PlazaPage from '../plaza/PlazaPage.vue'
import YpClaimSheet from './YpClaimSheet.vue'
import YpFlagSheet from './YpFlagSheet.vue'
import YpKeep from './YpKeep.vue'
import YpNumberSheet from './YpNumberSheet.vue'
import YpShare from './YpShare.vue'

const props = defineProps<{ code: string }>()
const route = useRoute(), router = useRouter()
const e = ref<YpPage | null>(null), error = ref(''), note = ref('')
const nums = ref<YpNumbers | null>(null), showNums = ref(false), revealing = ref(false), copied = ref('')
const menu = ref(false), reporting = ref(false), showMarks = ref(false), gate = ref(false)
const rp = reactive({ why: '', note: '', busy: false })
const talk = reactive({ body: '', busy: false, error: '' })
const photo = ref(0)
// 咨询: the first message, written here; 分享
const ask = reactive({ open: false, body: '', busy: false, error: '' })
const sharing = ref(false)
// the sheets of keeping it true: 报错, 认领 (or appeal), 这是我的私人号码
const sheet = ref<'' | 'flag' | 'claim' | 'appeal' | 'number'>('')
const mine = computed(() => !!e.value?.mine)
const hidden = computed(() => e.value?.state === 'folded' && !mine.value)
// health, visas, the law: check their papers (HY15)
const CERT = ['visa', 'lawyer', 'translation', 'accounting', 'insurance', 'remittance', 'company-setup', 'study-abroad', 'real-estate']
const cert = computed(() => !!e.value?.category && (e.value.category.top === 'health' || CERT.includes(e.value.category.slug)))
const hours = computed(() => e.value ? hoursLines(e.value.hours) : [])
const comments = computed(() => (e.value?.post?.comments ?? []).slice(0, 5))
// 看电话: only when there is a number or an account behind it
const showable = computed(() => {
  const v = e.value
  return !!v && v.phones_shown && (nums.value ? hasNumbers(nums.value) : v.phones || !!v.accounts)
})

// one opened: its post's numbers count it (what a store's brought, HY47)
let opened = ''
async function load() {
  const code = props.code
  error.value = ''
  try {
    const v = await ypPage(code)
    // another was opened meanwhile: this answer is not its
    if (props.code !== code) return
    e.value = v
    nums.value = v.numbers ?? null
    if (opened !== e.value.code && !e.value.mine && e.value.post_id) { opened = e.value.code; postEvent(e.value.post_id, 'open', 'detail') }
    // 咨询 on a list's line (HY5): the first message's sheet, or the conversation there is
    if (route.query.ask === '1') {
      const rest = { ...route.query }
      delete rest.ask
      void router.replace({ query: rest })
      if (e.value.ask && !e.value.mine) void chat()
    }
  } catch (err) {
    if (props.code !== code) return
    // made one with a store's own (HY41): its link leads there
    const to = err instanceof ApiError && err.code === 'YP_MERGED' ? String((err.details as { code?: string } | undefined)?.code ?? '') : ''
    if (to) { void router.replace({ path: `/directory/${to}`, query: route.query }); return }
    error.value = ypError(err)
  }
}
// a store's: 在线点单 (or its jobs) opens its page in the mall, counted as gone in from here (HY14, HY47)
function order() {
  const v = e.value
  if (!v?.store) return
  if (v.post_id) { postEvent(v.post_id, 'enter', 'detail'); flush() }
  void router.push(storePath(v.store))
}
// the link a store hands its regulars ends in ?rec=1: "推荐这家" at the bottom (HY46)
const recAsk = computed(() => route.query.rec === '1' && !!e.value && !mine.value && e.value.state === 'live')
// another entry in the same page: nothing of the one before stays, what was
// being written and the sheets open for it either
watch(() => props.code, () => {
  e.value = null; nums.value = null; photo.value = 0; note.value = ''; error.value = ''
  showNums.value = menu.value = reporting.value = showMarks.value = gate.value = sharing.value = revealing.value = false
  sheet.value = ''
  Object.assign(rp, { why: '', note: '', busy: false })
  Object.assign(talk, { body: '', busy: false, error: '' })
  Object.assign(ask, { open: false, body: '', busy: false, error: '' })
  void load()
})
onMounted(load)

async function reveal() {
  if (!e.value || revealing.value) return
  if (nums.value) { showNums.value = true; return }
  if (!customer.verified && !(await loadCustomer())) { void router.push(loginRoute(route.fullPath)); return }
  const code = e.value.code
  revealing.value = true; note.value = ''
  try {
    const n = await ypReveal(code)
    if (e.value?.code !== code) return
    nums.value = n; showNums.value = true
  } catch (err) { if (e.value?.code === code) note.value = ypError(err) }
  if (e.value?.code === code) revealing.value = false
}
async function copy(n: string) { await copyText(n); copied.value = n; setTimeout(() => { if (copied.value === n) copied.value = '' }, 1500) }
async function share() { menu.value = false; await copyText(location.origin + `/directory/${props.code}`); note.value = t('yp.copied') }

// 咨询: the conversation there is opens again; else the first message
async function chat() {
  const v = e.value
  if (!v) return
  if (v.ask_id) { void router.push(ypChatPath(v.ask_id)); return }
  if (!customer.verified && !(await loadCustomer())) { void router.push(loginRoute(route.fullPath)); return }
  ask.error = ''; ask.open = true
}
async function sendAsk() {
  const v = e.value, body = ask.body.trim()
  if (!v || !body || ask.busy) return
  ask.busy = true; ask.error = ''
  try {
    const r = await startYpChat(v.code, body, clientId())
    ask.open = false; ask.body = ''
    void router.push(ypChatPath(r.id))
  } catch (err) {
    if (err instanceof ApiError && err.code === 'COMMUNITY_GATE') { ask.open = false; gate.value = true } else {
      // the words of the chat may not come either, the line being down
      const m = await import('../../ypChat').catch(() => null)
      ask.error = m ? m.ypChatError(err) : ypError(err)
    }
  }
  ask.busy = false
}

async function recommend() {
  const v = e.value
  if (!v?.post_id) return
  if (!customer.verified && !(await loadCustomer())) { void router.push(loginRoute(route.fullPath)); return }
  note.value = ''
  try {
    const r = await likePost(v.post_id, !v.recommended)
    v.recommended = r.liked; v.recs = r.likes
  } catch (err) { if (err instanceof ApiError && err.code === 'COMMUNITY_GATE') gate.value = true; else note.value = ypError(err) }
}
async function send() {
  const v = e.value, body = talk.body.trim()
  if (!v?.post_id || !body || talk.busy) return
  if (!customer.verified && !(await loadCustomer())) { void router.push(loginRoute(route.fullPath)); return }
  talk.busy = true; talk.error = ''
  try {
    const r = await addComment(v.post_id, body)
    talk.body = ''
    if (r.status !== 'published') talk.error = t('yp.talk_held')
    await load()
  } catch (err) { if (err instanceof ApiError && err.code === 'COMMUNITY_GATE') gate.value = true; else talk.error = ypError(err) }
  talk.busy = false
}
async function fold(id: number, on: boolean) {
  try { await foldYpComment(id, on); await load() } catch (err) { note.value = ypError(err) }
}
async function sendReport() {
  const v = e.value
  if (!v?.post_id || !rp.why || rp.busy) return
  if (!customer.verified && !(await loadCustomer())) { void router.push(loginRoute(route.fullPath)); return }
  rp.busy = true
  try {
    await report('post', v.post_id, YP_REPORTS[rp.why], [t('yp.rp.' + rp.why), rp.note.trim()].filter(Boolean).join(' · '))
    reporting.value = false; rp.why = ''; rp.note = ''; note.value = t('yp.rp.done')
  } catch (err) { note.value = ypError(err) }
  rp.busy = false
}
async function open(s: 'flag' | 'claim' | 'appeal' | 'number') {
  menu.value = false
  if (!customer.verified && !(await loadCustomer())) { void router.push(loginRoute(route.fullPath)); return }
  sheet.value = s
}
async function done(n: string) {
  sheet.value = ''
  if (n) note.value = n
  await load()
}
async function kept(n: string) {
  await load()
  if (n) note.value = n
}
async function pause(on: boolean) {
  menu.value = false
  try { await pauseYp(props.code, on); await load() } catch (err) { note.value = ypError(err) }
}
async function remove() {
  menu.value = false
  if (!window.confirm(t('yp.del_confirm'))) return
  try { await deleteYp(props.code); void router.replace('/me/directory') } catch (err) { note.value = ypError(err) }
}
</script>

<template>
  <PlazaPage channel="yp" :title="e?.name ?? t('yp.page')" back="/directory" backed>
    <template #right>
      <button v-if="e && !hidden" type="button" class="yt-menu" :aria-label="t('yp.menu')" data-testid="yp-menu" @click="menu = !menu">⋯</button>
    </template>
    <div v-if="error" class="card empty" data-testid="yp-entry-error">{{ error }}</div>
    <div v-else-if="!e" class="muted">{{ t('loading') }}</div>
    <div v-else-if="hidden" class="card empty" data-testid="yp-entry-folded"><b>{{ e.name }}</b><br />{{ t('yp.st.folded') }}</div>
    <div v-else class="ye" data-testid="yp-entry" :data-code="e.code" :data-state="e.state">
      <div v-if="menu" class="ye-pop" data-testid="yp-menu-pop">
        <button type="button" data-testid="yp-share-open" @click="menu = false; sharing = true">{{ t('yp.share_open') }}</button>
        <button type="button" @click="share">{{ t('yp.share') }}</button>
        <template v-if="mine">
          <router-link :to="`/directory/${e.code}/edit`" data-testid="yp-edit">{{ t('yp.edit') }}</router-link>
          <button v-if="e.state === 'paused'" type="button" data-testid="yp-resume" @click="pause(false)">{{ t('yp.resume') }}</button>
          <button v-else-if="e.state === 'live'" type="button" data-testid="yp-pause" @click="pause(true)">{{ t('yp.pause') }}</button>
          <button type="button" class="bad" data-testid="yp-delete" @click="remove">{{ t('yp.delete') }}</button>
        </template>
        <template v-else>
          <button v-if="e.state === 'live'" type="button" data-testid="yp-flag" @click="open('flag')">{{ t('yp.flag') }}</button>
          <button v-if="e.appeal && !e.asked" type="button" data-testid="yp-appeal" @click="open('appeal')">{{ t('yp.appeal') }}</button>
          <button v-if="e.masked?.length && e.state === 'live'" type="button" data-testid="yp-my-number" @click="open('number')">{{ t('yp.my_number') }}</button>
          <button type="button" class="bad" data-testid="yp-report" @click="menu = false; reporting = true">{{ t('yp.report') }}</button>
        </template>
      </div>
      <div v-if="note" class="banner" data-testid="yp-note" @click="note = ''">{{ note }}</div>
      <div v-if="e.flag && !mine" class="ye-bar" data-testid="yp-bar" :data-bar="e.flag">⚠ <b>{{ t('yp.bar.' + e.flag) }}</b><small>{{ t('yp.bar_sub') }}</small></div>

      <div v-if="mine" class="card ye-mine" data-testid="yp-mine-bar">
        <span class="st" :class="e.state">{{ t('yp.st.' + e.state) }}<template v-if="e.state === 'folded' && e.mine?.fold_why"> · {{ t('yp.fold_why.' + e.mine.fold_why) }}</template></span>
        <small>{{ t('yp.mine_stats', { r: e.mine?.reveals ?? 0, v: e.mine?.views ?? 0 }) }}</small>
        <router-link :to="`/directory/${e.code}/edit`" class="btn small" data-testid="yp-mine-edit">{{ t('yp.edit') }}</router-link>
      </div>
      <YpKeep v-if="mine" :e="e" @changed="kept" />
      <div v-if="e.asked" class="card ye-asked" data-testid="yp-asked">⏳ {{ t('yp.asked.' + e.asked) }}</div>
      <section v-else-if="e.claim && !mine" class="card ye-claim" data-testid="yp-claim-card">
        <p><b>ⓘ {{ t('yp.claim_h') }}</b></p>
        <p class="muted small">{{ e.ops ? t('yp.ops_claim_d') : t('yp.claim_d') }}</p>
        <button type="button" class="btn primary small" data-testid="yp-claim" @click="open('claim')">{{ t('yp.claim_go') }}</button>
      </section>

      <!-- ye-side, ye-main: two columns on a computer (docs/PAGE_WIDTH.md); a phone has
           one, the picture first, as if the two were not there -->
      <div class="ye-side">
      <section class="card ye-head">
        <h1 data-testid="yp-entry-name">{{ e.name }}</h1>
        <div class="marks">
          <button v-for="m in e.marks" :key="m" type="button" class="ymk" :class="'m-' + m" :data-mark="m" @click="showMarks = !showMarks">{{ m === 'phone' ? '✓ ' : '' }}{{ t('yp.mark.' + m) }}</button>
          <span class="ymk kind">{{ t('yp.kind.' + e.kind) }}</span>
          <span v-if="e.ops && !e.marks.includes('platform')" class="ymk m-ops" data-testid="yp-entry-ops">{{ t('yp.ops') }}</span>
          <span v-if="e.unclaimed" class="ymk dim">{{ t('yp.unclaimed') }}</span>
        </div>
        <div v-if="showMarks" class="marks-d">
          <p v-for="m in YP_MARKS.filter(x => e!.marks.includes(x))" :key="m"><b>{{ t('yp.mark.' + m) }}</b> {{ t('yp.mark_d.' + m) }}</p>
          <small>{{ t('yp.mark_note') }}</small>
        </div>
        <p class="line1">{{ [catName(e.category), whereText(e)].filter(Boolean).join(' · ') }} · <b :class="'op-' + e.open.state">{{ openText(e.open) }}</b></p>
        <p v-if="e.tagline" class="ye-tagline">{{ e.tagline }}</p>
        <div class="acts">
          <a v-if="e.store && !mine" class="act main" :href="storePath(e.store)" data-testid="yp-order" @click.prevent="order"><span>{{ e.hire ? '💼' : e.homes ? '🏠' : '🛒' }}</span>{{ t(e.hire ? 'yp.jobs' : e.homes ? 'yp.homes' : 'yp.order') }}</a>
          <span v-if="!mine && e.numbers_held" class="act held" data-testid="yp-numbers-held"><span>📵</span>{{ t('yp.held') }}</span>
          <button v-else-if="!mine && showable" type="button" class="act" :class="{ main: !e.store }" :disabled="revealing" data-testid="yp-entry-reveal" @click="reveal">
            <span>📞</span>{{ !e.phones ? t('yp.reveal_acct') : customer.verified || e.kind === 'org' || nums ? t('yp.reveal') : t('yp.reveal_login') }}</button>
          <a v-if="e.lat != null && e.lng != null" class="act" :href="mapsTo(e.lat, e.lng)" target="_blank" rel="noopener" data-testid="yp-navigate" @click="!mine && ypHit(e.code, 'nav')"><span>🧭</span>{{ t('yp.navigate') }}</a>
          <router-link v-if="e.store && !e.hire && !mine" class="act" :to="`/chat/${e.store}`" data-testid="yp-ask" @click="ypHit(e.code, 'ask')"><span>💬</span>{{ t('yp.ask_store') }}</router-link>
          <button v-else-if="e.ask && !mine" type="button" class="act" :class="{ main: !e.phones_shown || !e.phones }" data-testid="yp-chat" @click="chat">
            <span>💬</span>{{ e.ask_id ? t('yp.chat_open') : t('yp.chat') }}</button>
          <a v-if="e.website" class="act" :href="e.website" target="_blank" rel="noopener nofollow ugc"><span>🌐</span>{{ t('yp.website') }}</a>
          <button v-if="!mine" type="button" class="act" :class="{ on: e.recommended }" data-testid="yp-recommend" @click="recommend"><span>👍</span>{{ e.recommended ? t('yp.recommended') : t('yp.recommend') }}</button>
        </div>
        <p v-if="!e.phones_shown" class="muted small">{{ t('yp.no_phones') }}</p>
        <p v-if="!mine && e.numbers_held" class="muted small">{{ t('yp.held_d') }}</p>
        <p v-if="e.open.state === 'paused'" class="warn small" data-testid="yp-store-paused">{{ t('yp.store_paused') }}</p>
        <div v-if="e.ops" class="ye-ops" data-testid="yp-entry-src">{{ ypOpsFrom(e.ops) }}<template v-if="e.ops.url"> ·
          <a :href="e.ops.url" target="_blank" rel="noopener nofollow">{{ t('yp.ops_link') }}</a></template>
          <small>{{ e.marks.includes('platform') ? t('yp.ops_checked') : t('yp.ops_unchecked') }}</small></div>
        <p class="safe">🛡 {{ t('yp.safe') }}<template v-if="cert">；{{ t('yp.safe_cert') }}</template></p>
      </section>

      <section class="card ye-info">
        <div v-if="e.place_mode === 'shop'" class="row"><span>📍</span><div><b>{{ e.address }}</b><small v-if="e.area">{{ e.area }}</small></div></div>
        <div v-else-if="e.place_mode === 'visit'" class="row"><span>🚐</span><div><b>{{ e.visit_km ? t('yp.visit_area', { n: e.visit_km }) : t('yp.visit_area_city') }}</b><small>{{ e.area }} · {{ t('yp.no_home') }}</small></div></div>
        <div v-else class="row"><span>💻</span><div><b>{{ t('yp.online_area') }}</b></div></div>
        <div class="row"><span>🕘</span><div>
          <template v-if="e.hours.mode === 'week'"><p v-for="h in hours" :key="h.day" class="hr"><span>{{ h.day }}</span>{{ h.text }}</p></template>
          <b v-else>{{ t('yp.hours.' + e.hours.mode) }}</b>
          <small v-if="e.rest_until" class="warn">{{ t('yp.rest_until', { d: e.rest_until }) }}</small></div></div>
        <div v-if="e.langs.length" class="row"><span>💬</span><p class="yls">{{ t('yp.langs') }}：<i v-for="l in e.langs" :key="l" class="yl">{{ langNameYp(l) }}</i></p></div>
        <div v-if="e.price_note" class="row"><span>ⓘ</span><div><b>{{ e.price_note }}</b><small>{{ t('yp.price_note') }}</small></div></div>
        <div v-if="e.extra.length" class="row"><span>🗂</span><div>{{ t('yp.also_in') }}：{{ e.extra.map(c => catName(c)).join('、') }}</div></div>
        <div v-if="hasNumbers(nums) && nums && (mine || e.kind === 'org' || e.by_platform)" class="row nums" data-testid="yp-entry-numbers"><span>📞</span><div>
          <p v-for="n in nums.phones" :key="n"><a :href="telHref(n)"><b>{{ prettyPhone(n) }}</b></a></p>
          <p v-for="(v, k) in nums.messengers" :key="k"><small>{{ t('yp.msg.' + k) }}</small> {{ v }}</p></div></div>
      </section>

      </div>

      <div class="ye-main">
      <div class="ye-hero" :style="e.photos.length ? {} : { background: ypTone(e.category) }">
        <img v-if="e.photos.length" :src="e.photos[photo]?.url" alt="" />
        <i v-else aria-hidden="true">{{ ypIcon(e.category) }}</i>
        <div v-if="e.photos.length > 1" class="thumbs">
          <button v-for="(p, i) in e.photos" :key="p.url" type="button" :class="{ on: i === photo }" @click="photo = i"><img v-small="48" :src="p.url" alt="" loading="lazy" /></button>
        </div>
      </div>

      <section v-if="e.intro" class="card ye-intro"><h3>{{ t('yp.intro') }}</h3><p>{{ e.intro }}</p></section>

      <p class="ye-confirm">✓ {{ t('yp.confirmed', { d: ypDate(e.confirmed_at) }) }}<template v-if="e.by_others"> · {{ t('yp.by_others') }}</template><template v-if="e.by_platform"> · {{ t('yp.by_platform') }}</template></p>

      <section class="card ye-talk" data-testid="yp-talk">
        <h3><span>{{ e.recs ? t('yp.recs_people', { n: e.recs }) : t('yp.recs_none') }}</span><span class="sep">·</span>{{ t('yp.talk') }} {{ e.post?.comment_count ?? e.comments }}
          <router-link v-if="e.post" :to="`/p/${e.post.id}`" class="all" data-testid="yp-talk-all">{{ t('yp.talk_all') }} ›</router-link></h3>
        <div v-for="c in comments" :key="c.id" class="cm" :class="{ folded: c.folded }" data-testid="yp-comment" :data-id="c.id">
          <img v-if="avatarOf(c.author)" :src="avatarOf(c.author)" alt="" class="av" loading="lazy" /><span v-else class="av" />
          <div><b>{{ c.author.name }}</b><small> · {{ when(c.at) }}</small>
            <p>{{ c.body }}</p>
            <button v-if="mine && !c.mine" type="button" class="lnk" :data-testid="c.folded ? 'yp-unfold' : 'yp-fold'" @click="fold(c.id, !c.folded)">{{ c.folded ? t('yp.unfold') : t('yp.fold') }}</button></div>
        </div>
        <p v-if="e.post?.folded" class="muted small">{{ t('yp.folded_n', { n: e.post.folded }) }}</p>
        <p v-if="!comments.length" class="muted small">{{ t('yp.talk_none') }}</p>
        <form v-if="e.post && e.state === 'live'" class="say" @submit.prevent="send">
          <input v-model="talk.body" maxlength="300" :placeholder="t('yp.talk_ph')" data-testid="yp-talk-input" />
          <button class="btn primary small" :disabled="!talk.body.trim() || talk.busy" data-testid="yp-talk-send">{{ t('yp.send') }}</button>
        </form>
        <small v-if="talk.error" class="bad" data-testid="yp-talk-error">{{ talk.error }}</small>
      </section>
      <p class="muted small ye-listed">{{ t('yp.listed_on', { d: ypDate(e.created_at) }) }} · {{ e.code }}</p>
      </div>
      <div v-if="recAsk" class="ye-rec" data-testid="yp-rec-bar">
        <span>{{ e.recommended ? t('yp.rec_bar_done') : t('yp.rec_bar') }}</span>
        <button v-if="!e.recommended" type="button" class="btn primary small" data-testid="yp-rec-go" @click="recommend">👍 {{ t('yp.rec_bar_go') }}</button>
      </div>
    </div>

    <div v-if="showNums && nums && e" class="sheet-mask ysheet" @click.self="showNums = false">
      <div class="sheet" data-testid="yp-numbers-sheet">
        <div class="sheet-head"><b>{{ t('yp.contact_h', { name: e.name }) }}</b></div>
        <div class="sheet-body">
          <div v-for="n in nums.phones" :key="n" class="pn">
            <b>{{ prettyPhone(n) }}</b>
            <div class="pn-acts"><a class="btn primary small" :href="telHref(n)" data-testid="yp-sheet-call">{{ t('yp.call') }}</a>
              <button type="button" class="btn small" @click="copy(n)">{{ copied === n ? t('yp.copied') : t('yp.copy') }}</button>
              <a v-if="nums.messengers.whatsapp === n" class="btn small" :href="waHref(n)" target="_blank" rel="noopener">WhatsApp</a></div>
          </div>
          <p v-for="(v, k) in nums.messengers" :key="k" class="msg"><small>{{ t('yp.msg.' + k) }}</small> <b>{{ v }}</b>
            <a v-if="k === 'whatsapp'" :href="waHref(v)" target="_blank" rel="noopener">↗</a></p>
          <p v-if="nums.day" class="muted small" data-testid="yp-reveal-note">{{ t('yp.reveal_note', { n: nums.day }) }}<template v-if="nums.left != null"> {{ t('yp.left', { n: nums.left }) }}</template></p>
          <p class="warn small">⚠ {{ t('yp.no_pay_ahead') }}</p>
        </div>
      </div>
    </div>
    <div v-if="reporting" class="sheet-mask ysheet" @click.self="reporting = false">
      <form class="sheet" data-testid="yp-report-sheet" @submit.prevent="sendReport">
        <div class="sheet-head"><b>{{ t('yp.report') }}</b></div>
        <div class="sheet-body">
          <h4>{{ t('yp.rp.h') }} <small class="muted">{{ t('yp.rp.sub') }}</small></h4>
          <div class="chips"><button v-for="(_, k) in YP_REPORTS" :key="k" type="button" :class="{ on: rp.why === k }" :data-why="k" @click="rp.why = String(k)">{{ t('yp.rp.' + k) }}</button></div>
          <textarea v-model="rp.note" rows="3" maxlength="300" :placeholder="t('yp.rp.note')" data-testid="yp-report-note"></textarea>
          <p class="muted small">{{ t('yp.rp.rule') }}</p>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="!rp.why || rp.busy" data-testid="yp-report-go">{{ t('yp.rp.go') }}</button></div>
      </form>
    </div>
    <YpFlagSheet v-if="sheet === 'flag' && e" :e="e" @close="sheet = ''" @done="done" />
    <YpClaimSheet v-if="(sheet === 'claim' || sheet === 'appeal') && e" :e="e" :appeal="sheet === 'appeal'" @close="sheet = ''" @done="done" />
    <YpNumberSheet v-if="sheet === 'number' && e" :e="e" @close="sheet = ''" @done="done" />
    <div v-if="ask.open && e" class="sheet-mask ysheet" @click.self="ask.open = false">
      <form class="sheet" data-testid="yp-chat-sheet" @submit.prevent="sendAsk">
        <div class="sheet-head"><b>{{ t('yp.chat_h', { name: e.name }) }}</b></div>
        <div class="sheet-body">
          <textarea v-model="ask.body" rows="4" maxlength="1000" :placeholder="t('yp.chat_ph')" data-testid="yp-chat-input"></textarea>
          <p class="warn small">⚠ {{ t('yp.chat_sub') }}</p>
          <p v-if="ask.error" class="bad small" data-testid="yp-chat-error">{{ ask.error }}</p>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="!ask.body.trim() || ask.busy" data-testid="yp-chat-send">{{ t('yp.chat_send') }}</button></div>
      </form>
    </div>
    <YpShare v-if="sharing && e" :e="e" :id="e.id" @close="sharing = false" />
    <div v-if="gate" class="sheet-mask ysheet" @click.self="gate = false">
      <div class="sheet"><div class="sheet-body"><MeetupGate @done="gate = false" /></div></div>
    </div>
  </PlazaPage>
</template>

<style scoped>
.empty { text-align: center; color: var(--muted); padding: 28px 12px; line-height: 1.8; }
.ye { display: grid; gap: 12px; position: relative; width: 100%; }
@media (max-width: 1279px) {
  .ye { max-width: 760px; margin: 0 auto; }
  .ye-side, .ye-main { display: contents; }
  .ye-hero { order: 1; }
  .ye-side > * { order: 2; }
  .ye-main > :not(.ye-hero) { order: 3; }
  .ye-rec { order: 4; }
}
.yt-menu { border: 0; background: none; color: inherit; font-size: 22px; line-height: 1; padding: 4px 8px; cursor: pointer; min-height: 0; }
.ye-pop { position: absolute; top: 0; inset-inline-end: 0; z-index: 30; display: grid; min-width: 160px; background: #fff; border-radius: 12px; box-shadow: 0 10px 30px rgba(60, 30, 10, .2); overflow: hidden; }
.ye-pop > * { border: 0; background: none; text-align: start; padding: 11px 16px; font: inherit; font-size: 14.5px; color: var(--ink); cursor: pointer; text-decoration: none; }
.ye-pop > *:hover { background: #fdf3ea; }
.ye-pop .bad { color: var(--red); }
.ye-mine { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; }
.ye-mine .st { font-weight: 700; color: #23784b; }
.ye-mine .st.review, .ye-mine .st.paused { color: #a15c07; }
.ye-mine .st.folded, .ye-mine .st.removed { color: var(--red); }
.ye-mine small { color: var(--muted); flex: 1 1 auto; }
.ye-hero { position: relative; aspect-ratio: 16 / 7; border-radius: 14px; overflow: hidden; display: grid; place-items: center; background: #efe6d8; }
.ye-hero > img { width: 100%; height: 100%; object-fit: cover; display: block; }
.ye-hero > i { font-style: normal; font-size: 64px; filter: drop-shadow(0 3px 4px rgba(0, 0, 0, .25)); }
.thumbs { position: absolute; inset-inline: 8px; bottom: 8px; display: flex; gap: 6px; overflow-x: auto; }
.thumbs button { flex: none; width: 48px; height: 48px; border: 2px solid transparent; border-radius: 8px; overflow: hidden; padding: 0; cursor: pointer; background: #fff; }
.thumbs button.on { border-color: #fff; }
.thumbs img { width: 100%; height: 100%; object-fit: cover; display: block; }
.ye-head { display: grid; gap: 8px; }
.ye-head h1 { margin: 0; font-size: 21px; line-height: 1.3; overflow-wrap: anywhere; }
.marks { display: flex; flex-wrap: wrap; gap: 6px; }
.ymk { border: 0; font: inherit; font-size: 12px; line-height: 1.6; padding: 0 7px; border-radius: 4px; background: #eef0f4; color: #4b5563; cursor: pointer; min-height: 0; }
.ymk.m-phone { background: #e6f4ec; color: #23784b; } .ymk.m-claimed { background: #e8eefc; color: #3554a5; }
.ymk.m-store { background: var(--gold-soft, #fbe7b3); color: var(--red-deep, #7a1d14); } .ymk.m-platform { background: var(--red); color: #fff; }
.ymk.m-ops { background: #f3eefa; color: #5b3a8c; cursor: default; }
.ye-ops { background: #f6f2ec; border-radius: 8px; padding: 6px 10px; font-size: 12.5px; color: #6b5a4a; overflow-wrap: anywhere; }
.ye-ops small { display: block; color: #8a7765; }
.ymk.kind, .ymk.dim { cursor: default; background: #f3eee6; color: #8a7765; }
.marks-d { background: #faf6ef; border-radius: 10px; padding: 8px 10px; font-size: 13px; }
.marks-d p { margin: 0 0 4px; }
.marks-d small { color: var(--muted); }
.line1 { margin: 0; color: var(--muted); font-size: 14px; }
.op-open { color: #23784b; } .op-closed, .op-rest { color: #8a7765; }
.ye-tagline { margin: 0; font-size: 15px; }
.acts { display: grid; grid-template-columns: repeat(auto-fit, minmax(90px, 1fr)); gap: 8px; }
.act { display: grid; justify-items: center; gap: 2px; padding: 9px 6px; border: 1px solid #ead9c4; border-radius: 12px; background: #fff; color: #5b4636; font: inherit; font-size: 13.5px; cursor: pointer; text-decoration: none; min-height: 0; }
.act span { font-size: 18px; }
.act.main { background: var(--red); border-color: var(--red); color: #fff; font-weight: 600; }
.act.on { border-color: var(--red); color: var(--red); background: #fff3ee; }
.act:disabled { opacity: .6; }
.safe { margin: 0; font-size: 12.5px; color: var(--muted); line-height: 1.6; }
.ye-info { display: grid; gap: 10px; }
.row { display: grid; grid-template-columns: 22px minmax(0, 1fr); gap: 8px; font-size: 14px; }
.row > div { display: grid; gap: 2px; min-width: 0; overflow-wrap: anywhere; }
.row small { color: var(--muted); font-size: 12.5px; }
.row .warn { color: #a15c07; }
.hr { margin: 0; display: flex; gap: 10px; }
.hr span { width: 48px; color: var(--muted); flex: none; }
.yls { margin: 0; line-height: 1.9; }
.yl { font-style: normal; background: #fbeee9; color: #a3412f; border-radius: 4px; padding: 0 6px; margin-inline-end: 4px; font-size: 12.5px; }
.nums p { margin: 0; }
.ye-intro h3, .ye-talk h3 { margin: 0 0 8px; font-size: 15px; display: flex; align-items: baseline; gap: 6px; flex-wrap: wrap; }
.ye-intro p { margin: 0; white-space: pre-wrap; line-height: 1.7; font-size: 14.5px; overflow-wrap: anywhere; }
.ye-confirm { margin: 0; font-size: 13px; color: #23784b; }
.sep { color: var(--muted); }
.all { margin-inline-start: auto; font-size: 13px; color: var(--red); font-weight: 400; text-decoration: none; }
.cm { display: grid; grid-template-columns: 32px minmax(0, 1fr); gap: 8px; padding: 8px 0; border-top: 1px solid #f2e8da; }
.cm.folded { opacity: .55; }
.cm .av { width: 32px; height: 32px; border-radius: 50%; background: #eadfce; object-fit: cover; }
.cm b { font-size: 13.5px; } .cm small { color: var(--muted); font-size: 12px; }
.cm p { margin: 2px 0 0; font-size: 14px; white-space: pre-wrap; overflow-wrap: anywhere; }
.lnk { border: 0; background: none; padding: 0; color: var(--muted); font: inherit; font-size: 12.5px; cursor: pointer; min-height: 0; text-decoration: underline; }
.say { display: flex; gap: 8px; margin-top: 8px; }
.say input { flex: 1; min-width: 0; font: inherit; border: 1px solid var(--line); border-radius: 999px; padding: 7px 14px; }
.bad { color: var(--red); }
.ye-listed { text-align: center; margin: 0; }
.ye-rec { position: sticky; bottom: calc(10px + env(safe-area-inset-bottom)); z-index: 5; display: flex; align-items: center; gap: 10px; padding: 10px 12px; border-radius: 14px; background: #fff7ef; border: 1px solid #f0cdb5; box-shadow: 0 6px 18px rgba(90, 40, 15, .16); font-size: 14px; }
.ye-rec span { flex: 1; min-width: 0; }
.op-paused { color: #a15c07; }
.ysheet { z-index: 90; }
.ye-bar { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 2px 8px; align-items: baseline; padding: 10px 12px; border-radius: 12px; background: #fff3c4; border: 1px solid #f0d27a; color: #6b4500; font-size: 14px; }
.ye-bar small { grid-column: 2; color: #8a6a1f; font-size: 12.5px; }
.ye-claim { display: grid; gap: 6px; justify-items: start; background: #f6f2ec; }
.ye-claim p { margin: 0; }
.ye-asked { color: #a15c07; font-size: 14px; }
.act.held { cursor: default; color: var(--muted); background: #f6f1ea; }
.pn { display: grid; gap: 6px; padding: 10px 0; border-bottom: 1px solid #f0e6d8; }
.pn b { font-size: 20px; letter-spacing: .02em; }
.pn-acts { display: flex; gap: 8px; flex-wrap: wrap; }
.msg { margin: 8px 0 0; }
.warn { background: #fff8e8; border: 1px solid #f0d49a; border-radius: 10px; padding: 8px 10px; color: #7a4c00; }
.chips { display: flex; flex-wrap: wrap; gap: 8px; margin-bottom: 10px; }
.chips button { border: 1px solid #e3d5c0; background: #fff; color: #5b4636; border-radius: 999px; padding: 5px 12px; font-size: 14px; cursor: pointer; }
.chips button.on { border-color: var(--red); color: var(--red); background: #fff3ee; }
.ysheet textarea { width: 100%; box-sizing: border-box; font: inherit; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; }
.ysheet h4 { margin: 0 0 8px; }
/* a computer: the pictures, the words and what people say on the left, who it
   is and how to reach it on the right (docs/PAGE_WIDTH.md) */
@media (min-width: 1280px) {
  .ye { grid-template-columns: minmax(0, 1fr) 400px; column-gap: 20px; grid-auto-flow: row dense; align-items: start; }
  .ye > :not(.ye-side):not(.ye-main) { grid-column: 1 / -1; }
  .ye-side, .ye-main { display: grid; gap: 12px; align-content: start; min-width: 0; }
  .ye-side { grid-column: 2; }
  .ye-main { grid-column: 1; }
  .ye-hero { aspect-ratio: auto; height: 400px; }
}
@media (min-width: 1600px) {
  .ye { grid-template-columns: minmax(0, 1fr) 460px; column-gap: 24px; }
  .ye-hero { height: 460px; }
}
</style>
