<script setup lang="ts">
// A meetup's page, /events/<code> (docs/MEETUP_DESIGN.md §6, HZ15–HZ23,
// HZ60, 效果图 02): the plaza's cards, the cards in posts and chats, links
// and QR codes all come here. Anyone may look; signing up and "感兴趣" want
// one signed in. When, on its place's clock; where and how far (a private
// place's address only for those let in); the cost, said only, with "平台
// 不经手钱"; how far it got; who goes; its host and what the system kept of
// them; its talk, which is its post's comments. Last on the page, not
// floating over it (§20.11), what the one looking can do: sign up, ask to
// join or wait, interested; going: leave; its host: manage and edit. A
// store's (§9): a class's price and places,
// signing up being booking a place (HZ51); its goods, the coupon of checking
// in, its fans' group (HZ43, HZ46, HZ47); a group order hung on it (HZ53).
// Its group takes those who only want to come first (docs/MEETUP_GROUP_DESIGN.md
// HZ78–HZ84): "先进群聊聊" or "申请进群" with a page saying how long they
// stay unless they sign up; asking, they may take it back or sign up; let go,
// they come back by signing up.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '../../api'
import { cardLink, type CardView } from '../../cards'
import { customer, loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { tick } from '../../tick'
import { mall } from '../../mall'
import {
  answerMove, catLook, catName, closesText, countText, couponText, feeText, gateAge, joinMeetup, joinMeetupGroup, leaveMeetup, leftText, meetupHidden,
  meetupInterest, meetupPage, phaseText, preUntilOf, progressText, seriesText, setAgainOff, soonText, spanText, whenText, withdrawMeetupGroupAsk, type MeetupPage,
} from '../../meetups'
import { meetupError } from '../../meetupError'
import { money } from '../../moneyFmt'
import { avatarOf, type PostFace } from '../../posts'
import { storePath } from '../../site'
import PlazaPage from '../plaza/PlazaPage.vue'
import MeetupCalendar from './MeetupCalendar.vue'
import MeetupDay from './MeetupDay.vue'
import MeetupGate from './MeetupGate.vue'
import MeetupShare from './MeetupShare.vue'
import MeetupShots from './MeetupShots.vue'
import LevelBadge from '../../level/LevelBadge.vue'

const props = defineProps<{ code: string }>()
const route = useRoute(), router = useRouter()
const m = ref<MeetupPage | null>(null)
const error = ref(''), gone = ref(''), busy = ref(false), note = ref('')
const sharing = ref(false), joining = ref(false), gating = ref(false), calOpen = ref(false), ageMin = ref(16)
// opened from the host's check-in code (HZ34): /events/<code>?ci=<token>
const token = computed(() => typeof route.query.ci === 'string' ? route.query.ci : '')
const j = reactive({ plus: 0, answers: [] as string[], hidden: false, promise: false, group: true, error: '', name: '', wait: false })
// a class's seat just booked: its order (HZ51)
const orderTo = ref('')
// the group before signing up (HZ78, HZ79): its page, a line to its host where it asks
const grouping = ref(false), gGating = ref(false), gNote = ref(''), gError = ref('')

async function load() {
  error.value = ''
  try {
    const l = mall.loc
    m.value = await meetupPage(props.code, l?.lat ?? undefined, l?.lng ?? undefined)
    document.title = m.value.title
  } catch (e) {
    if (e instanceof ApiError && (e.status === 404 || e.code === 'MEETUP_GROUPS_ONLY')) gone.value = meetupError(e)
    else error.value = meetupError(e)
  }
}
onMounted(async () => {
  await loadCustomer(); await load()
  if (!customer.verified) return
  // back from signing in to say "感兴趣": it is said, once (review d70f746 F20-24)
  if (route.query.interest === '1') {
    void router.replace({ query: { ...route.query, interest: undefined } })
    if (m.value && !over.value && (!mine.value || mine.value === 'left')) await act(() => meetupInterest(m.value!.id, true, props.code.toUpperCase()))
    return
  }
  if (!canJoin.value) return
  // back from signing in: the sheet one was opening (?join=1 signing up, ?group=1 its group first)
  if (route.query.join === '1') openJoin()
  else if (route.query.group === '1' && preShown.value && !m.value?.my_group && !m.value?.group_full) openGroup()
})
watch(() => props.code, () => { m.value = null; gone.value = ''; void load() })

const look = computed(() => m.value ? catLook(m.value.category) : { bg: '', icon: '' })
const mine = computed(() => m.value?.mine ?? '')
const host = computed(() => mine.value === 'host')
const inIt = computed(() => ['going', 'pending', 'wait'].includes(mine.value))
const over = computed(() => !!m.value && ['done', 'cancelled', 'removed'].includes(m.value.phase))
const canJoin = computed(() => !!m.value && (m.value.phase === 'signing' || m.value.phase === 'full') && !host.value && !inIt.value &&
  !['declined', 'removed'].includes(mine.value))
const cls = computed(() => m.value?.class ?? null)
const classFull = computed(() => !!cls.value && cls.value.left <= 0)
const joinWord = computed(() => !m.value ? '' : cls.value ? (classFull.value ? t('hz.class.wait') : t('hz.class.join', { price: money(cls.value.price, cls.value.currency) }))
  : m.value.phase === 'full' ? t('hz.wait_join') : m.value.approve ? t('hz.ask_join') : t('hz.join'))
const items = computed(() => (m.value?.items ?? []).filter(v => v.state === 'ok' || v.state === 'sold_out' || v.state === 'paused'))
const itemTo = (v: CardView) => cardLink(v)
const bar = computed(() => {
  const x = m.value
  if (!x) return 0
  return Math.min(100, Math.round(x.going / x.max_people * 100))
})
const minMark = computed(() => m.value?.min_people ? Math.round(m.value.min_people / m.value.max_people * 100) : 0)
const navLink = computed(() => {
  const x = m.value
  if (!x || (x.place_kind === 'private' && !x.place_line)) return ''
  return `https://www.google.com/maps/dir/?api=1&destination=${x.at[0]},${x.at[1]}`
})
const why = computed(() => {
  const x = m.value
  if (!x?.end_why) return ''
  return x.end_why === 'host' ? t('hz.why.host', { note: x.end_note ?? '' }) : t('hz.why.' + x.end_why)
})
const asked = computed(() => mine.value === 'going' && !!m.value && m.value.moves > 0 && m.value.moved_ok == null && !over.value)
const faceName = (f: PostFace) => f.name
const initial = (f: PostFace) => [...f.name][0] ?? ''
const faceTo = (f: PostFace) => f.kind === 'brand' ? (f.slug ? storePath(f.slug) : '') : f.handle ? `/u/${f.handle}` : ''
const comments = computed(() => (m.value?.post?.comments ?? []).slice(0, 3))
// the day and after for one going: their code, checked in, 没来 (HZ34, HZ35)
const dayFirst = computed(() => m.value?.checkin_open === true && m.value.phase !== 'done')
const dayShown = computed(() => {
  const x = m.value
  if (!x) return false
  if (token.value) return true
  return mine.value === 'going' && (!!x.arrived_at || !!x.noshow || x.checkin && !!x.pass && !over.value)
})
const shotsShown = computed(() => !!m.value && (m.value.phase === 'done' || m.value.shots.length > 0))
// its group's line for one not going (HZ78): who talks in it, and what the one looking may do there
const preShown = computed(() => !!m.value?.group_on && !!m.value.group_live && !host.value && !inIt.value && !over.value &&
  (canJoin.value || !!m.value.my_group))
const signedIn = computed(() => (m.value?.group_members ?? 0) - (m.value?.group_pre ?? 0))
const until = computed(() => m.value ? preUntilOf(m.value) : { at: '', close: false })
const clock = (iso: string) => m.value ? whenText({ starts_at: iso, tz: m.value.tz }) : ''
function openGroup() {
  if (!customer.verified) { void router.push(loginRoute(route.path + '?group=1')); return }
  gNote.value = ''; gError.value = ''; gGating.value = false; grouping.value = true
}
async function joinGroup() {
  const x = m.value
  if (!x || busy.value) return
  busy.value = true; gError.value = ''
  try {
    const r = await joinMeetupGroup(x.id, props.code.toUpperCase(), gNote.value.trim())
    grouping.value = false
    if (r.asked) { say(t('hz.gs.asked')); await load() } else if (r.group_id) await router.push(`/groups/${r.group_id}`)
  } catch (e) {
    if (e instanceof ApiError && e.code === 'COMMUNITY_GATE') { ageMin.value = gateAge(e); gGating.value = true }
    else gError.value = meetupError(e)
  }
  busy.value = false
}
const withdrawAsk = () => { const x = m.value; if (x) void act(() => withdrawMeetupGroupAsk(x.id)) }
async function changed(s: string) { if (s) say(s); await load() }

function say(s: string) { note.value = s; window.setTimeout(() => { if (note.value === s) note.value = '' }, 2600) }
const signIn = (to = 'join') => router.push(loginRoute(`${route.path}?${to}=1`))
function openJoin() {
  const x = m.value
  if (!x) return
  if (!customer.verified) { void signIn(); return }
  Object.assign(j, { plus: 0, answers: x.questions.map(() => ''), hidden: false, promise: false, group: true, error: '', name: '', wait: false })
  joining.value = true
}
const ready = computed(() => j.promise && (m.value?.questions ?? []).every((_, i) => (j.answers[i] ?? '').trim()) && (!classFull.value || j.wait))
async function join() {
  const x = m.value
  if (!x || !ready.value || busy.value) return
  busy.value = true; j.error = ''
  try {
    const r = await joinMeetup(x.id, { code: props.code.toUpperCase(), plus: j.plus, answers: j.answers.map(a => a.trim()), hidden: j.hidden, no_group: x.group_on && !j.group,
      ...(x.class ? { name: j.name.trim(), wait: j.wait } : {}) })
    joining.value = false
    orderTo.value = r.seat?.order?.access_token ? `/o/${r.seat.order.access_token}` : ''
    say(t(x.class ? (r.status === 'wait' ? 'hz.class.waiting' : 'hz.class.booked') : 'hz.j.done.' + r.status))
    await load()
  } catch (e) {
    if (e instanceof ApiError && e.code === 'COMMUNITY_GATE') { ageMin.value = gateAge(e); gating.value = true }
    else j.error = meetupError(e)
  }
  busy.value = false
}
async function act(f: () => Promise<unknown>) {
  if (busy.value) return
  busy.value = true
  try { await f(); await load() } catch (e) { say(meetupError(e)) }
  busy.value = false
}
async function interest() {
  if (!customer.verified) { void signIn('interest'); return }
  const x = m.value
  if (x) await act(() => meetupInterest(x.id, mine.value !== 'interested', props.code.toUpperCase()))
}
function leave() {
  const x = m.value
  if (!x) return
  const late = Date.parse(x.closes_at) <= Date.now() || Date.parse(x.starts_at) - Date.now() <= 2 * 3600e3
  if (!confirm(t(x.class ? 'hz.class.leave_ok' : late && !asked.value ? 'hz.leave_late' : 'hz.leave_ok'))) return
  void act(() => leaveMeetup(x.id))
}
const move = (stay: boolean) => { const x = m.value; if (x) void act(() => answerMove(x.id, stay)) }
const hideMe = async (on: boolean) => { const x = m.value; if (x) await act(() => meetupHidden(x.id, on)) }
// held again: "tell me when they hold one again" (HZ38)
const againTell = async (on: boolean) => { const x = m.value; if (x) await act(() => setAgainOff(x.id, !on)) }
</script>

<template>
  <PlazaPage channel="events" :title="m?.title ?? t('hz.page')" back="/events" backed>
    <template v-if="m && !gone" #right>
      <button type="button" class="ic" :aria-label="t('hz.share')" data-testid="meetup-share-open" @click="sharing = true">
        <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"><circle cx="18" cy="5.5" r="2.5" /><circle cx="6" cy="12" r="2.5" /><circle cx="18" cy="18.5" r="2.5" /><path d="m8.2 10.8 7.6-4.1M8.2 13.2l7.6 4.1" /></svg></button>
    </template>
    <div v-if="gone" class="card empty" data-testid="meetup-gone">{{ gone }}<br /><router-link to="/events" class="linkish">{{ t('hz.title') }} ›</router-link></div>
    <div v-else-if="error" class="banner bad">{{ error }}</div>
    <div v-else-if="!m" class="muted">{{ t('loading') }}</div>
    <div v-else class="mp" data-testid="meetup-page" :data-code="m.code" :data-phase="m.phase" :data-mine="m.mine || null">
      <!-- mt-side, mt-main: two columns on a computer (docs/PAGE_WIDTH.md); a phone has
           one, the picture first, as if the two were not there -->
      <div class="mt-side">
      <section class="card head">
        <div class="tags"><span class="tg">{{ catName(m.category) }}</span>
          <span v-if="phaseText(m)" class="tg st" data-testid="meetup-phase">{{ phaseText(m) }}</span>
          <span v-else-if="progressText(m)" class="tg pg" :class="{ on: m.on }" data-testid="meetup-progress">{{ progressText(m) }}</span>
          <span v-if="m.host_kind === 'brand'" class="tg store">{{ t('hz.store_mark') }}</span>
          <span v-if="seriesText(m)" class="tg" data-testid="meetup-series">{{ seriesText(m) }}</span></div>
        <h1 data-testid="meetup-title">{{ m.title }}</h1>
        <div class="row"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8"><rect x="4" y="5.5" width="16" height="14.5" rx="2" /><path d="M4 10h16M8.5 3.5v4M15.5 3.5v4" /></svg>
          <span><b data-testid="meetup-when">{{ spanText(m) }}</b><small>{{ over ? '' : soonText(m) + ' · ' + closesText(m) }}</small></span>
          <button v-if="!over" type="button" class="side" data-testid="meetup-cal-open" @click="calOpen = true">{{ t('hz.cal') }}</button></div>
        <div class="row"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><path d="M12 21.5s7-6.2 7-11.5a7 7 0 1 0-14 0c0 5.3 7 11.5 7 11.5z" /><circle cx="12" cy="10" r="2.6" /></svg>
          <span><b>{{ m.place_kind === 'private' ? t('hz.private') : m.place_name }}</b>
            <small>{{ [m.area, m.distance_km != null ? t('hz.km', { n: m.distance_km.toFixed(1) }) : ''].filter(Boolean).join(' · ') }}</small>
            <small v-if="m.place_kind === 'private'" data-testid="meetup-address">{{ m.place_line ? t('hz.address') + '：' + m.place_line : t('hz.address_later') }}</small>
            <router-link v-if="m.store" :to="storePath(m.store.slug)" class="linkish small">{{ t('hz.store_page') }} ›</router-link></span>
          <a v-if="navLink" :href="navLink" target="_blank" rel="noopener" class="side">{{ t('hz.navigate') }}</a></div>
        <div class="row"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8"><circle cx="12" cy="12" r="8.5" /><path d="M9.5 9.5h4a1.8 1.8 0 0 1 0 3.6h-3a1.8 1.8 0 0 0 0 3.6h4M12 7.5v1.8M12 16.7v1.8" /></svg>
          <span><b data-testid="meetup-fee">{{ feeText(m) }}</b><small>{{ cls ? t('hz.class.note') : t('hz.no_money') }}</small>
            <small v-if="m.coupon" class="gift" data-testid="meetup-coupon" :data-given="!!m.coupon.given">🎁 {{ t('hz.coupon.at_checkin', { what: couponText(m.coupon) }) }}
              <template v-if="m.coupon.given"> · <router-link to="/me/coupons" class="linkish">{{ t('hz.coupon.given') }} ›</router-link></template></small></span></div>
        <div class="bar"><span :style="{ width: bar + '%' }" /><i v-if="minMark" :style="{ insetInlineStart: minMark + '%' }" /></div>
        <div class="cnt"><span data-testid="meetup-count">{{ countText(m) }}<template v-if="m.min_people"> · {{ t('hz.at_least', { n: m.min_people }) }}</template></span>
          <span v-if="m.waiting" class="muted">{{ t('hz.pg.full', { n: m.waiting }) }}</span></div>
        <div class="faces"><span v-for="f in m.faces" :key="f.handle ?? f.name" class="av" :style="f.color && !avatarOf(f) ? { background: f.color } : {}">
          <img v-if="avatarOf(f)" :src="avatarOf(f)" alt="" /><template v-else>{{ initial(f) }}</template></span>
          <small>{{ t('hz.going_n', { n: m.going }) }} · {{ t('hz.interested_n', { n: m.interested }) }}</small></div>
        <small v-if="m.group_on && !m.group_id && !host && !inIt && !over && !preShown" class="muted" data-testid="meetup-group-note">💬 {{ t('hz.group_note') }}</small>
      </section>

      <!-- on the day, before it ends, check-in comes first -->
      <section v-if="dayShown && dayFirst" class="card">
        <button v-if="token && !customer.verified" type="button" class="btn primary block" data-testid="meetup-ci-sign-in"
          @click="router.push(loginRoute(route.fullPath))">{{ t('hz.ci.sign_in') }}</button>
        <MeetupDay v-else :m="m" :token="token" @changed="changed" />
      </section>
      <!-- where the one looking stands -->
      <section v-if="m.phase === 'cancelled' || m.phase === 'removed'" class="card state bad" data-testid="meetup-ended"><b>{{ t('hz.cancelled') }}</b><small v-if="why">{{ why }}</small></section>
      <section v-else-if="m.phase === 'done'" class="card state" data-testid="meetup-ended"><b>{{ t('hz.ended') }}<template v-if="m.went"> · {{ t('hz.went', { n: m.went }) }}</template></b></section>
      <section v-else-if="host" class="card state" data-testid="meetup-host-note"><b>{{ t('hz.you_host') }}</b>
        <small v-if="m.phase === 'review'">{{ t('hz.you_review') }}</small></section>
      <section v-else-if="inIt" class="card state ok" data-testid="meetup-mine">
        <b>{{ mine === 'going' ? (m.plus ? t('hz.you_going_plus', { n: m.plus }) : t('hz.you_going')) : t('hz.you_' + mine) }}</b>
        <small v-if="m.place_kind === 'private' && m.place_line">{{ t('hz.address') }}：{{ m.place_line }}</small>
        <div v-if="asked" class="moved" data-testid="meetup-moved"><span>{{ t('hz.moved', { when: whenText(m) }) }}</span>
          <button type="button" class="btn small primary" :disabled="busy" data-testid="meetup-stay" @click="move(true)">{{ t('hz.still_go') }}</button>
          <button type="button" class="btn small" :disabled="busy" data-testid="meetup-go-away" @click="move(false)">{{ t('hz.not_go') }}</button></div>
        <router-link v-if="orderTo" :to="orderTo" class="linkish small" data-testid="meetup-class-order">{{ t('hz.class.order') }} ›</router-link>
        <router-link v-if="m.fan_code" :to="`/g/${m.fan_code}?from=meetup`" class="btn small fan" data-testid="meetup-fans">💬 {{ t('hz.fans_go') }}</router-link>
        <div v-if="mine === 'going'" class="next">
          <h4>{{ t('hz.next') }}</h4>
          <ol>
            <li v-if="!m.on"><span>{{ t('hz.next.close') }}<small v-if="m.min_people">{{ t('hz.next.close_sub', { n: m.min_people }) }}</small></span><time>{{ whenText({ starts_at: m.closes_at, tz: m.tz }) }}</time></li>
            <li><span>{{ t('hz.next.eve') }}</span></li>
            <li><span>{{ t('hz.next.soon') }}</span><time>{{ whenText({ starts_at: new Date(Date.parse(m.starts_at) - 2 * 3600e3).toISOString(), tz: m.tz }) }}</time></li>
          </ol>
          <label class="ck"><input type="checkbox" :checked="m.hidden" :disabled="busy" data-testid="meetup-hide-me" @change="tick($event, hideMe, () => !!m?.hidden)" />{{ t('hz.hide_me') }}</label>
        </div>
      </section>
      <section v-else-if="mine === 'declined' || mine === 'removed' || mine === 'missed'" class="card state" data-testid="meetup-mine"><b>{{ t('hz.mine.' + mine) }}</b></section>
      <section v-if="dayShown && !dayFirst" class="card">
        <button v-if="token && !customer.verified" type="button" class="btn primary block" data-testid="meetup-ci-sign-in"
          @click="router.push(loginRoute(route.fullPath))">{{ t('hz.ci.sign_in') }}</button>
        <MeetupDay v-else :m="m" :token="token" @changed="changed" />
      </section>

      <router-link v-if="m.group_id && m.my_group !== 'pre'" :to="`/groups/${m.group_id}`" class="card grp" data-testid="meetup-group">
        <span>💬 <b>{{ t('hz.group_go') }}</b></span><b class="rtl-flip" aria-hidden="true">›</b></router-link>
      <section v-if="preShown" class="card pre" data-testid="meetup-pre" :data-state="m.my_group || (m.group_full ? 'full' : 'open')">
        <i aria-hidden="true">💬</i>
        <span class="bd"><b>{{ t('hz.pg.group', { n: m.group_members ?? 0 }) }}</b>
          <small v-if="m.my_group === 'pre'" data-testid="meetup-pre-left">{{ t('hz.pg.group_pre', { left: leftText(m.group_until) }) }}</small>
          <small v-else-if="m.my_group === 'asked'">{{ t('hz.pg.group_asked', { name: m.host.name }) }}</small>
          <small v-else-if="m.my_group === 'out'">{{ t('hz.pg.group_out') }}</small>
          <small v-else-if="m.group_full">{{ t('hz.pg.group_full') }}</small>
          <small v-else>{{ t('hz.pg.group_sub', { signed: signedIn, hours: m.group_hours ?? 24 }) }}</small></span>
        <router-link v-if="m.my_group === 'pre' && m.group_id" :to="`/groups/${m.group_id}`" class="btn small" data-testid="meetup-pre-open">{{ t('hz.pg.group_pre_go') }}</router-link>
        <button v-else-if="m.my_group === 'asked'" type="button" class="btn small" :disabled="busy" data-testid="meetup-pre-withdraw" @click="withdrawAsk">{{ t('hz.pg.group_withdraw') }}</button>
        <button v-else-if="!m.my_group && !m.group_full && canJoin" type="button" class="btn small" :disabled="busy" data-testid="meetup-pre-join" @click="openGroup">
          {{ m.group_ask ? t('hz.pg.group_ask') : t('hz.pg.group_join') }}</button>
      </section>

      <router-link v-if="m.go_code && !over" :to="`/go/${m.go_code}`" class="card grp" data-testid="meetup-go-order">
        <span>🛒 <b>{{ t('hz.go_order') }}</b><small class="muted">{{ t('hz.go_order_sub') }}</small></span><b class="rtl-flip" aria-hidden="true">›</b></router-link>
      <section v-if="items.length" class="card" data-testid="meetup-items">
        <h3>{{ t('hz.items') }}</h3>
        <div class="goods"><router-link v-for="v in items" :key="v.id" :to="itemTo(v) || ''" class="good" :data-id="v.id">
          <span class="gp"><img v-if="v.pic" :src="v.pic" alt="" loading="lazy" /><i v-else>{{ [...(v.name ?? '·')][0] }}</i></span>
          <small>{{ v.name }}</small><b v-if="v.price != null">{{ money(v.price, v.currency || '') }}</b></router-link></div>
      </section>

      <section v-if="m.host_kind === 'customer' || m.host" class="card hostc">
        <router-link :to="faceTo(m.host) || ''" class="who" data-testid="meetup-host">
          <span class="av big" :style="m.host.color && !avatarOf(m.host) ? { background: m.host.color } : {}"><img v-if="avatarOf(m.host)" :src="avatarOf(m.host)" alt="" /><template v-else>{{ initial(m.host) }}</template></span>
          <span><b>{{ faceName(m.host) }}</b>
            <small v-if="m.host_stats && !m.host_stats.held && !m.host_stats.late_cancels" data-testid="meetup-first-host">{{ t('hz.first_host') }}</small>
            <small v-else-if="m.host_stats">{{ t('hz.stats', { held: m.host_stats.held, people: m.host_stats.people, late: m.host_stats.late_cancels }) }}</small>
            <small v-else>{{ t('hz.host_store') }}</small></span>
        </router-link>
        <label v-if="m.again_off != null" class="ck small" data-testid="meetup-again-tell"><input type="checkbox" :checked="!m.again_off" :disabled="busy"
          @change="tick($event, againTell, () => !m?.again_off)" />{{ t('hz.again_tell', { name: m.host.name }) }}</label>
      </section>

      </div>

      <div class="mt-main">
      <div class="hero" :style="m.cover ? {} : { background: look.bg }">
        <img v-if="m.cover" :src="m.cover" alt="" /><i v-else aria-hidden="true">{{ look.icon }}</i>
      </div>
      <section v-if="m.intro || m.photos.length > 1" class="card">
        <h3>{{ t('hz.about') }}</h3>
        <p class="intro" data-testid="meetup-intro">{{ m.intro }}</p>
        <div v-if="m.photos.length > 1" class="pics"><img v-for="p in m.photos.slice(1)" :key="p.url" v-small="230" :src="p.url" alt="" loading="lazy" /></div>
      </section>

      <section class="card">
        <h3>{{ t('hz.people') }} <small>{{ countText(m) }}</small></h3>
        <div v-if="m.people.length" class="people" data-testid="meetup-people">
          <router-link v-for="f in m.people" :key="f.handle ?? f.name" :to="faceTo(f) || ''" class="pp" :class="{ hid: f.hidden }">
            <span class="av" :style="f.color && !avatarOf(f) ? { background: f.color } : {}"><img v-if="avatarOf(f)" :src="avatarOf(f)" alt="" /><template v-else>{{ initial(f) }}</template></span>
            <small>{{ f.name }}<template v-if="f.plus"> {{ t('hz.plus_n', { n: f.plus }) }}</template></small><LevelBadge :lv="f.lv" /></router-link>
        </div>
        <p v-else-if="!m.list_shown" class="muted small">{{ t('hz.people_hidden') }}</p>
      </section>

      <MeetupShots v-if="shotsShown" :m="m" @changed="changed" />

      <section v-if="m.post" class="card talk">
        <h3>{{ t('hz.talk') }} <small>{{ m.post.comment_count }}</small>
          <router-link :to="`/p/${m.post.id}`" class="all" data-testid="meetup-talk">{{ t('hz.talk_all') }} ›</router-link></h3>
        <div v-for="c in comments" :key="c.id" class="cm">
          <span class="av sm" :style="c.author.color && !avatarOf(c.author) ? { background: c.author.color } : {}"><img v-if="avatarOf(c.author)" :src="avatarOf(c.author)" alt="" /><template v-else>{{ initial(c.author) }}</template></span>
          <span><small>{{ c.author.name }}</small><p>{{ c.body }}</p></span>
        </div>
        <router-link v-if="!comments.length" :to="`/p/${m.post.id}`" class="muted small">{{ t('hz.talk_none') }} ›</router-link>
      </section>
      <p class="safe small muted">{{ t('hz.no_money') }}</p>
      </div>

      <div class="acts" data-testid="meetup-acts">
        <template v-if="host">
          <router-link :to="`/events/${m.code}/manage`" class="btn" data-testid="meetup-manage">{{ t('hz.manage') }}</router-link>
          <router-link v-if="!over && m.phase !== 'started'" :to="`/events/${m.code}/edit`" class="btn" data-testid="meetup-edit">{{ t('hz.edit') }}</router-link>
          <button type="button" class="btn primary grow" @click="sharing = true">{{ t('hz.share') }}</button>
        </template>
        <template v-else-if="inIt && !over">
          <button type="button" class="btn" :disabled="busy || m.phase === 'started'" data-testid="meetup-leave" @click="leave">{{ t('hz.leave') }}</button>
          <button type="button" class="btn primary grow" @click="sharing = true">{{ t('hz.share') }}</button>
        </template>
        <template v-else-if="!over">
          <button type="button" class="btn" :class="{ on: mine === 'interested' }" :disabled="busy" data-testid="meetup-interest" @click="interest">
            {{ mine === 'interested' ? '★ ' + t('hz.interest_on') : '☆ ' + t('hz.interest') }}</button>
          <button v-if="canJoin" type="button" class="btn primary grow" :disabled="busy" data-testid="meetup-join" @click="openJoin">{{ customer.verified ? joinWord : t('hz.sign_in') }}</button>
          <button v-else type="button" class="btn grow" disabled data-testid="meetup-join-off">{{ phaseText(m) || t('hz.mine.' + (mine || 'declined')) }}</button>
        </template>
      </div>
      <p v-if="note" class="toast" data-testid="meetup-note">{{ note }}</p>
    </div>

    <!-- signing up (HZ16) -->
    <div v-if="joining && m" class="sheet-mask mj" @click.self="joining = false">
      <form class="sheet" data-testid="meetup-join-sheet" @submit.prevent="join">
        <div class="sheet-head"><b>{{ t('hz.j.title', { title: m.title }) }}</b></div>
        <div class="sheet-body">
          <MeetupGate v-if="gating" :age-min="ageMin" @done="gating = false; join()" />
          <template v-else>
            <label v-for="(q, i) in m.questions" :key="i" class="q"><span>{{ t('hz.j.asks', { name: m.host.name, q }) }}</span>
              <input v-model="j.answers[i]" maxlength="200" :placeholder="t('hz.j.answer_ph')" :data-testid="'meetup-answer-' + i" /></label>
            <small v-if="m.questions.length" class="muted">{{ t('hz.j.answers_note') }}</small>
            <template v-if="cls">
              <label class="q"><span>{{ t('hz.class.name') }}</span><input v-model="j.name" maxlength="30" :placeholder="t('hz.class.name_ph')" data-testid="meetup-class-name" /></label>
              <label v-if="classFull" class="ck"><input v-model="j.wait" type="checkbox" data-testid="meetup-class-wait" />{{ t('hz.class.wait_ok') }}</label>
            </template>
            <div v-if="m.plus_max" class="step"><span>{{ t('hz.j.plus') }}<small>{{ t('hz.j.plus_note', { n: m.plus_max }) }}</small></span>
              <span class="pm"><button type="button" :disabled="j.plus <= 0" @click="j.plus--">−</button><b data-testid="meetup-plus">{{ j.plus }}</b>
                <button type="button" :disabled="j.plus >= m.plus_max" data-testid="meetup-plus-add" @click="j.plus++">+</button></span></div>
            <p class="fee small">{{ t('hz.j.fee', { fee: feeText(m) }) }}</p>
            <label class="ck"><input v-model="j.promise" type="checkbox" data-testid="meetup-promise" />{{ t('hz.j.promise') }}</label>
            <label v-if="m.list_shown" class="ck"><input v-model="j.hidden" type="checkbox" />{{ t('hz.hide_me') }}</label>
            <label v-if="m.group_on" class="ck"><input v-model="j.group" type="checkbox" data-testid="meetup-join-group" /><span>{{ t('hz.j.group') }}<small class="muted"> · {{ t('hz.j.group_note') }}</small></span></label>
            <div v-if="j.error" class="banner bad small" data-testid="meetup-join-error">{{ j.error }}</div>
          </template>
        </div>
        <div v-if="!gating" class="sheet-foot">
          <button class="btn primary block" :disabled="!ready || busy" data-testid="meetup-join-go">
            {{ cls ? joinWord : m.phase === 'full' ? t('hz.j.wait') : m.approve ? t('hz.j.ask') : j.plus ? t('hz.j.go_plus', { n: j.plus }) : t('hz.j.go') }}</button>
        </div>
      </form>
    </div>
    <!-- before signing up, its group (HZ78, HZ79) -->
    <div v-if="grouping && m" class="sheet-mask mj" @click.self="grouping = false">
      <form class="sheet" data-testid="meetup-pre-sheet" :data-ask="!!m.group_ask" @submit.prevent="joinGroup">
        <div class="sheet-head"><b>{{ m.title }}</b><small class="muted">{{ t('hz.gs.who', { n: m.group_members ?? 0, signed: signedIn, name: m.host.name }) }}</small></div>
        <div class="sheet-body gs">
          <MeetupGate v-if="gGating" :age-min="ageMin" @done="gGating = false; joinGroup()" />
          <template v-else-if="m.group_ask">
            <p class="ln">🔒 {{ t('hz.gs.ask', { name: m.host.name, hours: m.group_hours ?? 24 }) }}</p>
            <label class="q"><span class="small muted">{{ t('hz.gs.note', { name: m.host.name }) }}</span>
              <textarea v-model="gNote" rows="2" maxlength="50" data-testid="meetup-pre-note"></textarea></label>
          </template>
          <template v-else>
            <p class="ln" data-testid="meetup-pre-time">🕒 {{ until.close ? t('hz.gs.time_close', { closes: clock(m.closes_at) })
              : t('hz.gs.time', { hours: m.group_hours ?? 24, until: clock(until.at), closes: clock(m.closes_at) }) }}</p>
            <p class="ln">💬 {{ t('hz.gs.talk') }}</p>
            <p class="ln">👥 {{ t('hz.gs.seen') }}</p>
            <p class="fee small">{{ t('hz.gs.safe') }}</p>
          </template>
          <div v-if="gError" class="banner bad small" data-testid="meetup-pre-error">{{ gError }}</div>
        </div>
        <div v-if="!gGating" class="sheet-foot">
          <button class="btn primary block" :disabled="busy" data-testid="meetup-pre-go">{{ m.group_ask ? t('hz.gs.ask_go') : t('hz.gs.go') }}</button>
          <button v-if="m.group_ask" type="button" class="direct" data-testid="meetup-pre-direct" @click="grouping = false; openJoin()">
            <b>{{ t('hz.gs.direct') }}</b><small>{{ t('hz.gs.direct_sub') }}</small></button>
        </div>
      </form>
    </div>
    <MeetupShare v-if="sharing && m" :m="m" @close="sharing = false" />
    <MeetupCalendar v-if="calOpen && m" :m="m" @close="calOpen = false" />
  </PlazaPage>
</template>

<style scoped>
/* the sign-up is at the foot of the page, not floating: the room under it is the phone's own bar */
.mp { display: grid; gap: 10px; padding-bottom: env(safe-area-inset-bottom); }
.mt-side, .mt-main { display: contents; }
.hero { order: -1; }
.gift { color: #8a5a00 !important; }
.fan { justify-self: start; }
.grp small { display: block; font-size: 12px; }
.goods { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; }
.good { display: grid; gap: 2px; color: var(--ink); text-decoration: none; min-width: 0; }
.good small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 12.5px; }
.good b { font-size: 13px; color: var(--red); }
.gp { aspect-ratio: 1; border-radius: 10px; overflow: hidden; background: #f1e3cf; display: grid; place-items: center; }
.gp img { width: 100%; height: 100%; object-fit: cover; }
.gp i { font-style: normal; font-size: 24px; color: #8a6d52; }
.ic { border: 0; background: none; color: inherit; width: 36px; height: 36px; display: grid; place-items: center; cursor: pointer; border-radius: 50%; }
.hero { position: relative; aspect-ratio: 16 / 9; max-height: 360px; border-radius: 14px; overflow: hidden; display: grid; place-items: center; background: #f1e3cf; }
.hero img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
.hero i { font-style: normal; font-size: 84px; filter: drop-shadow(0 4px 6px rgba(0, 0, 0, .25)); }
.head { display: grid; gap: 10px; }
.tags { display: flex; flex-wrap: wrap; gap: 6px; }
.tg { font-size: 12px; padding: 1px 8px; border-radius: 6px; background: #f3ebe0; color: #6f5a4b; }
.tg.pg { background: #fdeae4; color: var(--red); }
.tg.pg.on { background: #e6f3ea; color: #23784b; }
.tg.st { background: #eee; color: #555; }
.tg.store { background: var(--gold); color: var(--red-deep); font-weight: 700; }
h1 { margin: 0; font-size: 21px; line-height: 1.35; overflow-wrap: anywhere; }
.row { display: flex; gap: 10px; align-items: flex-start; }
.row > svg { flex: none; margin-top: 2px; color: var(--red); }
.row > span { flex: 1; display: grid; gap: 2px; min-width: 0; }
.row b { font-weight: 600; font-size: 15px; }
.row small { color: var(--muted); font-size: 12.5px; }
.side { flex: none; color: var(--red); font-size: 13px; text-decoration: none; border: 0; background: none; padding: 0; cursor: pointer; font-family: inherit; }
.bar { position: relative; height: 6px; border-radius: 3px; background: #efe3d0; margin-top: 4px; }
.bar span { position: absolute; inset-block: 0; inset-inline-start: 0; border-radius: 3px; background: var(--red); }
.bar i { position: absolute; top: -4px; width: 2px; height: 14px; background: var(--ink); }
.cnt { display: flex; justify-content: space-between; gap: 8px; font-size: 13px; }
.faces { display: flex; align-items: center; }
.faces small { margin-inline-start: 8px; color: var(--muted); font-size: 12.5px; }
.av { flex: none; width: 28px; height: 28px; border-radius: 50%; background: #c8b39a; color: #fff; display: grid; place-items: center; font-size: 12px; overflow: hidden; border: 2px solid var(--paper); }
.faces .av + .av { margin-inline-start: -8px; }
.av img { width: 100%; height: 100%; object-fit: cover; }
.av.big { width: 44px; height: 44px; font-size: 18px; }
.av.sm { width: 26px; height: 26px; }
.state { display: grid; gap: 6px; }
.state.ok { box-shadow: inset 4px 0 0 #23784b, 0 3px 12px rgba(90, 40, 15, .08); }
.state.bad { box-shadow: inset 4px 0 0 var(--red), 0 3px 12px rgba(90, 40, 15, .08); }
.state small { color: var(--muted); }
.moved { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; background: #fff8e8; border-radius: 10px; padding: 8px 10px; font-size: 14px; }
.next h4 { margin: 6px 0; font-size: 14px; }
.next ol { margin: 0; padding: 0; list-style: none; display: grid; gap: 8px; }
.next li { display: flex; justify-content: space-between; gap: 10px; font-size: 13.5px; padding-inline-start: 14px; position: relative; }
.next li::before { content: ''; position: absolute; inset-inline-start: 0; top: 6px; width: 7px; height: 7px; border-radius: 50%; background: #d9c6a8; }
.next li span { display: grid; }
.next li small, .next time { color: var(--muted); font-size: 12px; }
.ck { display: flex; align-items: center; gap: 8px; font-size: 14px; }
.ck input { width: 18px; height: 18px; accent-color: var(--red, #9b1c1c); }
.hostc .who { display: flex; gap: 10px; align-items: center; color: var(--ink); text-decoration: none; }
.hostc .who > span:last-child { display: grid; }
.hostc small { color: var(--muted); font-size: 12.5px; }
.hostc .ck { margin-top: 10px; font-size: 13px; color: var(--muted); }
.grp { display: flex; align-items: center; justify-content: space-between; gap: 8px; color: var(--ink); text-decoration: none; }
.grp b { font-weight: 600; }
h3 { margin: 0 0 8px; font-size: 15px; display: flex; align-items: baseline; gap: 6px; }
h3 small { color: var(--muted); font-weight: 400; font-size: 12.5px; }
h3 .all { margin-inline-start: auto; font-size: 13px; color: var(--muted); font-weight: 400; text-decoration: none; }
.intro { margin: 0; white-space: pre-wrap; line-height: 1.65; overflow-wrap: anywhere; }
.pics { display: grid; grid-template-columns: repeat(3, 1fr); gap: 6px; margin-top: 10px; }
.pics img { width: 100%; aspect-ratio: 1; object-fit: cover; border-radius: 8px; }
.people { display: flex; flex-wrap: wrap; gap: 12px; }
.pp { display: grid; justify-items: center; gap: 2px; width: 56px; color: var(--ink); text-decoration: none; }
.pp .av { width: 40px; height: 40px; }
.pp small { font-size: 11.5px; max-width: 56px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pp.hid { opacity: .5; }
.talk .cm { display: flex; gap: 8px; padding: 6px 0; }
.talk .cm small { color: var(--muted); font-size: 12px; }
.talk .cm p { margin: 2px 0 0; font-size: 14px; overflow-wrap: anywhere; }
.safe { text-align: center; }
/* at the end of the page, not floating over it (brian 2027-01-02, docs/MEETUP_DESIGN.md §20.11) */
.acts { display: flex; gap: 10px; width: 100%; max-width: 520px; justify-self: center; }
.acts .btn { min-height: 42px; display: inline-flex; align-items: center; justify-content: center; text-decoration: none; }
.acts .grow { flex: 1; }
.acts .btn.on { color: var(--red); border-color: var(--red); }
.toast { position: fixed; left: 50%; bottom: 120px; transform: translateX(-50%); background: rgba(40, 28, 20, .88); color: #fff; padding: 8px 14px; border-radius: 10px; font-size: 14px; z-index: 90; }
.empty { text-align: center; color: var(--muted); padding: 28px 12px; line-height: 1.8; }
.linkish { color: var(--red, #9b1c1c); }
.mj { z-index: 85; }
.q { display: grid; gap: 6px; margin-bottom: 10px; font-size: 14px; }
.q input { font: inherit; font-size: 15px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; }
.step { display: flex; align-items: center; justify-content: space-between; gap: 10px; margin: 12px 0; }
.step > span:first-child { display: grid; font-size: 14px; }
.step small { color: var(--muted); font-size: 12px; }
.pm { display: inline-flex; align-items: center; gap: 12px; border: 1px solid var(--line); border-radius: 10px; padding: 4px 8px; }
.pm button { border: 0; background: none; font-size: 20px; color: var(--red); cursor: pointer; width: 24px; }
.pm button:disabled { opacity: .3; }
.fee { background: #fff8e8; border: 1px solid #f0d49a; border-radius: 10px; padding: 8px 10px; color: #7a4c00; line-height: 1.6; }
.sheet-foot { padding-top: 8px; display: grid; gap: 10px; }
.pre { display: flex; align-items: center; gap: 10px; }
.pre > i { font-style: normal; font-size: 20px; width: 36px; height: 36px; border-radius: 10px; background: #fdeee8; display: grid; place-items: center; flex: none; }
.pre .bd { flex: 1; min-width: 0; display: grid; gap: 2px; }
.pre .bd b { font-weight: 600; font-size: 14.5px; }
.pre .bd small { color: var(--muted); font-size: 12.5px; line-height: 1.5; }
.pre .btn { flex: none; color: var(--red); border-color: var(--red); text-decoration: none; }
.sheet-head small { display: block; font-weight: 400; font-size: 12.5px; margin-top: 2px; }
.gs { display: grid; gap: 10px; }
.gs .ln { margin: 0; font-size: 14px; line-height: 1.6; }
.gs textarea { font: inherit; font-size: 15px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; resize: none; }
.direct { display: grid; gap: 2px; text-align: start; border: 1px solid var(--line); border-radius: 12px; background: #fff; padding: 10px 12px; cursor: pointer; font: inherit; color: var(--ink); }
.direct small { color: var(--muted); font-size: 12px; }
/* a computer: the picture, the words and who comes on the left, when, where,
   how much and signing up on the right (docs/PAGE_WIDTH.md) */
@media (min-width: 1280px) {
  .mp { grid-template-columns: minmax(0, 1fr) 380px; gap: 16px 20px; align-items: start; padding-bottom: 0; }
  .mt-side, .mt-main { display: grid; gap: 12px; align-content: start; min-width: 0; }
  .mt-main { grid-column: 1; grid-row: 1; }
  .mt-side { grid-column: 2; grid-row: 1; }
  .hero { order: 0; width: 100%; aspect-ratio: auto; max-height: none; height: 400px; }
  .acts { grid-column: 1 / -1; }
  .pics { grid-template-columns: repeat(auto-fill, minmax(190px, 1fr)); }
  .toast { bottom: 40px; }
}
@media (min-width: 1600px) {
  .mp { grid-template-columns: minmax(0, 1fr) 440px; column-gap: 24px; }
  .hero { height: 460px; }
}
</style>
