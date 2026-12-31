<script setup lang="ts">
// One of the store's meetups in the back office (docs/MEETUP_DESIGN.md
// HZ44–HZ53, 效果图 07): what it brought (HZ48), who goes and waits, let in,
// decline or remove (HZ17–HZ22), the check-in code and the four digits on the
// day (HZ34), "就这些人，去！", putting the deadline off, a new link, posting
// it in the feed, calling it off with a reason. A class's meetup is the
// class's: its people and check-in are at the desk (HZ51, HZ52).
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { intlTag, t } from '../../i18n'
import {
  cancelMeetup, catLook, classFeeText, countText, couponText, extendMeetup, feeText, goAnyway, meetupDecide, meetupPath, meetupPeople,
  newMeetupLink, ownMeetup, progressText, phaseText, setMeetupCheckin, spanText, type MeetupGroupPeople, type MeetupPage, type MeetupPerson,
} from '../../meetups'
import { meetupError } from '../../meetupError'
import { money } from '../../moneyFmt'
import { avatarOf } from '../../posts'
import { session } from '../../session'
import type { OwnRequest } from '../../ownGroups'
import {
  setStoreMeetupGroup, storeDecideMeetupGroupAsk, storeMeetupFeed, storeMeetupGroupAsks, storeMeetupGroupPeople, storeMeetupStats, type MeetupStats,
} from '../../storeMeetups'
import MeetupCheckin from './MeetupCheckin.vue'
import '../../officeStrings'

const props = defineProps<{ id: string }>()
const route = useRoute(), router = useRouter()
const bid = session.branchId!
const id = computed(() => Number(props.id))
const TABS = ['going', 'pending', 'wait', 'out'] as const
type Tab = typeof TABS[number]
const m = ref<MeetupPage | null>(null), people = ref<MeetupPerson[]>([]), stats = ref<MeetupStats | null>(null)
// its group (docs/MEETUP_GROUP_DESIGN.md HZ89): who is in it not signed up, who asks to come in
const group = ref<MeetupGroupPeople | null>(null), asks = ref<OwnRequest[]>([])
const tab = ref<Tab>('going'), error = ref(''), note = ref(''), bad = ref(false), busy = ref(false)
const cancelling = ref(false), why = ref(''), extending = ref(false), until = ref(''), checking = ref(false)

async function load() {
  error.value = ''
  try {
    const x = await ownMeetup(id.value, bid)
    m.value = x
    const [p, st] = await Promise.all([x.class ? Promise.resolve({ people: [] as MeetupPerson[] }) : meetupPeople(x.id, bid), storeMeetupStats(bid, x.id).catch(() => null)])
    people.value = p.people; stats.value = st
    if (x.group_on) {
      const [g, a] = await Promise.all([storeMeetupGroupPeople(bid, x.id).catch(() => null), storeMeetupGroupAsks(bid, x.id).catch(() => ({ asks: [] }))])
      group.value = g; asks.value = a.asks
    } else { group.value = null; asks.value = [] }
  } catch (e) { error.value = meetupError(e) }
}
onMounted(async () => {
  await load()
  const n = route.query.note
  if (n === 'saved') say(t('hz.sm.f.saved'))
  // out, and whether it went to the feed as asked (review d70f746 F20-18)
  if (n === 'published') say(route.query.feed === 'out' ? t('hz.sm.f.published_out') : route.query.feed === 'held' ? t('hz.sm.f.published_held') : t('hz.sm.f.published'), route.query.feed === 'out')
  if (n) void router.replace({ query: {} })
})

const inTab = (p: MeetupPerson, k: Tab) => k === 'out' ? ['left', 'declined', 'removed', 'missed'].includes(p.status) : p.status === k
const shown = computed(() => people.value.filter(p => inTab(p, tab.value)))
const count = (k: Tab) => people.value.filter(p => inTab(p, k)).length
const live = computed(() => !!m.value && ['signing', 'full', 'closed', 'review', 'folded'].includes(m.value.phase))
const over = computed(() => !!m.value && ['done', 'cancelled', 'removed'].includes(m.value.phase))
const beforeClose = computed(() => !!m.value && Date.parse(m.value.closes_at) > Date.now())
// the store is not one of those going, as a customer who hosts is: two are three
const canGo = computed(() => live.value && beforeClose.value && !m.value!.on && !m.value!.class && m.value!.going >= 2)
const canExtend = computed(() => live.value && !m.value!.class && !m.value!.on && !m.value!.extended && Date.parse(m.value!.starts_at) - Date.now() > 30 * 60e3)
const canFeed = computed(() => !!m.value && !over.value && m.value.audience === 'public' && !m.value.in_feed)
const pad = (n: number) => String(n).padStart(2, '0')
const localInput = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
const extendMax = computed(() => m.value ? localInput(new Date(Date.parse(m.value.starts_at) - 30 * 60e3)) : '')
const extendMin = computed(() => m.value ? localInput(new Date(Math.max(Date.parse(m.value.closes_at), Date.now()) + 60e3)) : '')

function say(s: string, wrong = false) { note.value = s; bad.value = wrong; window.setTimeout(() => { if (note.value === s) note.value = '' }, wrong ? 8000 : 3000) }
async function act(f: () => Promise<unknown>, done = '') {
  if (busy.value) return
  busy.value = true
  try { await f(); if (done) say(done); await load() } catch (e) { say(meetupError(e), true) }
  busy.value = false
}
const decide = (p: MeetupPerson, what: 'approve' | 'decline' | 'remove' | 'noshow' | 'clear') => {
  if (what === 'remove' && !confirm(t('hz.m.remove_ok', { name: p.name }))) return
  if (what === 'noshow' && !confirm(t('hz.ns.ok', { name: p.name }))) return
  void act(() => meetupDecide(m.value!.id, p.handle ?? '', what, bid))
}
// check-in turned on, or off while nobody checked in and no coupon wants it (HZ69, HZ73)
const ciLive = computed(() => !!m.value && !m.value.class && !['cancelled', 'removed'].includes(m.value.phase) &&
  Date.now() < Date.parse(m.value.ends_at) + 24 * 3600e3)
const anyHere = computed(() => people.value.some(p => !!p.arrived_at))
const checkin = (on: boolean) => {
  const x = m.value
  if (!x || (!on && !confirm(t('hz.m.ci_stop_ok')))) return
  void act(() => setMeetupCheckin(x.id, on, bid))
}
const go = () => { if (m.value && confirm(t('hz.m.go_ok', { n: m.value.going }))) void act(() => goAnyway(m.value!.id, bid), t('hz.pg.on')) }
// its group: on or off, asking or straight in; the asks one by one
const groupLive = computed(() => !!m.value && !over.value)
const groupOn = (on: boolean) => {
  if (!m.value || (!on && !confirm(t('hz.sm.g.off_ok')))) return
  void act(() => setStoreMeetupGroup(bid, m.value!.id, on), t(on ? 'hz.sm.g.on_done' : 'hz.sm.g.off_done'))
}
const groupAsk = (ask: boolean) => { if (m.value) void act(() => setStoreMeetupGroup(bid, m.value!.id, true, { ask })) }
const answer = (r: OwnRequest, approve: boolean) => { if (m.value) void act(() => storeDecideMeetupGroupAsk(bid, m.value!.id, r.id, approve)) }
const at = (iso: string) => new Date(iso).toLocaleString(intlTag(), { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })
const extend = () => { if (m.value && until.value) void act(async () => { await extendMeetup(m.value!.id, new Date(until.value).toISOString(), bid); extending.value = false }) }
const relink = () => { if (m.value && confirm(t('hz.m.link_ok'))) void act(() => newMeetupLink(m.value!.id, bid), t('hz.m.link_done')) }
const feed = () => {
  if (!m.value) return
  void act(async () => {
    const r = await storeMeetupFeed(bid, m.value!.id)
    say(t(r.feed === 'out' ? 'hz.sm.m.feed_out' : r.feed === 'held' ? 'hz.sm.m.feed_held' : 'hz.sm.m.feed_done'), r.feed === 'out')
  })
}
async function cancel() {
  if (!m.value || !why.value.trim() || busy.value) return
  busy.value = true
  try { await cancelMeetup(m.value.id, why.value.trim(), bid); cancelling.value = false; say(t('hz.ph.cancelled')); await load() } catch (e) { say(meetupError(e), true) }
  busy.value = false
}
const look = computed(() => catLook(m.value?.category ?? 'store'))
const initial = (p: MeetupPerson) => [...p.name][0] ?? ''
const about = (p: MeetupPerson) => [tab.value === 'out' ? t('hz.mine.' + p.status) : '', p.late_leave ? t('hz.m.late_leave') : '',
  p.status === 'going' && p.arrived_at ? '✓ ' + t('hz.ci.mark') : '', p.noshow_at ? t('hz.ns.marked') : ''].filter(Boolean).join(' · ')
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="store-meetup-page">
    <div class="ox-head">
      <div><h1>{{ m?.title ?? t('hz.sm.nav') }}</h1>
        <p class="ox-sub"><router-link to="/merchant/meetups">{{ t('hz.sm.crumb') }}</router-link><template v-if="m"> / {{ spanText(m) }}</template></p></div>
      <div v-if="m" class="ox-acts">
        <a :href="meetupPath(m)" target="_blank" rel="noopener" class="btn" data-testid="sm-look">{{ t('hz.sm.look') }}</a>
        <router-link v-if="!over && m.phase !== 'started'" :to="`/merchant/meetups/${m.id}/edit`" class="btn" data-testid="sm-edit">{{ t('ps.do_edit') }}</router-link>
        <router-link :to="`/merchant/meetups/new?copy=${m.id}`" class="btn" data-testid="sm-copy">{{ t('hz.sm.copy') }}</router-link>
      </div>
    </div>
    <div v-if="note" class="banner" :class="bad ? 'bad' : 'ok'" data-testid="sm-note">{{ note }}</div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-else-if="!m" class="muted">{{ t('loading') }}</div>

    <div v-if="m" class="ox-split wide">
      <div class="ox-stack">
        <section class="ox-panel sum" data-testid="sm-summary" :data-phase="m.phase">
          <span class="cv" :style="m.cover ? {} : { background: look.bg }"><img v-small="130" v-if="m.cover" :src="m.cover" alt="" /><i v-else>{{ look.icon }}</i></span>
          <div class="main">
            <b>{{ countText(m) }}<template v-if="!phaseText(m) && progressText(m)"> · {{ progressText(m) }}</template></b>
            <small class="muted">{{ feeText(m) }}<template v-if="m.coupon"> · {{ t('hz.coupon.at_checkin', { what: couponText(m.coupon) }) }}</template></small>
            <span class="sub"><span class="ox-pill plain" :class="{ ok: m.on, bad: over }">{{ t('hz.ph.' + m.phase) }}</span>
              <span v-if="m.in_feed" class="ox-tag gold" data-testid="sm-in-feed">{{ t('hz.sm.m.feed_in') }}</span></span>
          </div>
          <div class="tools">
            <button v-if="m.checkin && m.checkin_open && !m.class" type="button" class="btn primary" data-testid="sm-checkin" @click="checking = true">{{ t('hz.ci.open') }}</button>
            <button v-if="canGo" type="button" class="btn primary" :disabled="busy" data-testid="sm-go" @click="go">{{ t('hz.m.go') }}</button>
            <button v-if="canExtend" type="button" class="btn" data-testid="sm-extend" @click="extending = !extending; until = extendMax">{{ t('hz.m.extend') }}</button>
            <button v-if="live && m.audience === 'link'" type="button" class="btn" :disabled="busy" data-testid="sm-relink" @click="relink">{{ t('hz.m.link') }}</button>
            <button v-if="canFeed" type="button" class="btn" :disabled="busy" data-testid="sm-feed" @click="feed">{{ t('hz.sm.m.feed_put') }}</button>
            <button v-if="live && !m.class" type="button" class="btn danger" data-testid="sm-cancel" @click="cancelling = true">{{ t('hz.m.cancel') }}</button>
          </div>
          <div v-if="extending" class="ext"><label>{{ t('hz.m.extend_to') }} <input v-model="until" type="datetime-local" :min="extendMin" :max="extendMax" data-testid="sm-extend-at" /></label>
            <button type="button" class="btn small primary" :disabled="busy || !until" data-testid="sm-extend-go" @click="extend">{{ t('hz.m.done') }}</button>
            <small class="muted">{{ t('hz.m.extend_note') }}</small></div>
          <div v-if="!m.checkin && ciLive" class="ext" data-testid="sm-ci-off"><small class="muted">{{ t('hz.m.ci_off') }}</small>
            <button type="button" class="btn small" :disabled="busy" data-testid="sm-ci-on" @click="checkin(true)">{{ t('hz.m.ci_on') }}</button></div>
          <small v-else-if="m.checkin && ciLive && m.coupon" class="ext muted">{{ t('hz.m.ci_coupon') }}</small>
          <div v-else-if="m.checkin && ciLive && !anyHere" class="ext"><button type="button" class="btn small" :disabled="busy" data-testid="sm-ci-stop" @click="checkin(false)">{{ t('hz.m.ci_stop') }}</button></div>
          <p v-if="m.noshow_open && !m.class" class="ext muted" data-testid="sm-noshow-tip">{{ t(m.checkin ? 'hz.ns.tip' : 'hz.ns.tip_free') }}</p>
        </section>

        <section v-if="m.class" class="ox-panel" data-testid="sm-class">
          <div class="ox-panel-h"><h2>{{ t('hz.sm.m.class') }}</h2></div>
          <p>{{ m.class.name }} · {{ classFeeText(m.class) }}</p>
          <p class="ox-tip">{{ t('hz.sm.m.class_desk') }}</p>
        </section>
        <section v-else class="ox-panel">
          <div class="ox-tabs" role="tablist">
            <button v-for="k in TABS" :key="k" type="button" role="tab" :class="{ on: tab === k }" :data-tab="k" @click="tab = k">{{ t('hz.m.' + k) }} <span class="n">{{ count(k) }}</span></button>
          </div>
          <div class="list" data-testid="sm-people">
            <p v-if="!shown.length" class="ox-empty">{{ t('hz.m.none') }}</p>
            <div v-for="p in shown" :key="p.handle" class="person" :data-handle="p.handle" :data-status="p.status">
              <span class="av" :style="p.color && !avatarOf(p) ? { background: p.color } : {}"><img v-if="avatarOf(p)" :src="avatarOf(p)" alt="" /><template v-else>{{ initial(p) }}</template></span>
              <span class="bd"><b>{{ p.name }}<template v-if="p.plus"> {{ t('hz.plus_n', { n: p.plus }) }}</template></b>
                <small v-if="about(p)" class="muted">{{ about(p) }}</small></span>
              <span class="ops">
                <template v-if="p.status === 'pending'">
                  <button type="button" class="btn small primary" :disabled="busy" data-testid="sm-approve" @click="decide(p, 'approve')">{{ t('hz.m.approve') }}</button>
                  <button type="button" class="btn small" :disabled="busy" @click="decide(p, 'decline')">{{ t('hz.m.decline') }}</button>
                </template>
                <button v-else-if="p.status === 'going' && live" type="button" class="btn small" :disabled="busy" data-testid="sm-remove" @click="decide(p, 'remove')">{{ t('hz.m.remove') }}</button>
                <template v-else-if="p.status === 'going' && m.noshow_open && !p.arrived_at && !p.noshow_done">
                  <button v-if="p.noshow_at" type="button" class="btn small" :disabled="busy" @click="decide(p, 'clear')">{{ t('hz.ci.undo') }}</button>
                  <button v-else type="button" class="btn small" :disabled="busy" @click="decide(p, 'noshow')">{{ t('hz.ns.mark') }}</button>
                </template>
              </span>
            </div>
          </div>
        </section>
      </div>

      <aside class="ox-stack">
        <section v-if="stats" class="ox-panel" data-testid="sm-stats" :data-going="stats.going" :data-arrived="stats.arrived" :data-buyers="stats.buyers">
          <div class="ox-panel-h"><h2>{{ t('hz.sm.m.stats') }}</h2></div>
          <div class="ox-stats">
            <div class="ox-stat"><span class="l">{{ t('hz.sm.m.views') }}</span><span class="v">{{ stats.views }}</span><small class="muted">{{ t('hz.sm.m.opens') }} {{ stats.opens }}</small></div>
            <div class="ox-stat"><span class="l">{{ t('hz.sm.m.going') }}</span><span class="v">{{ stats.going }}</span><small class="muted">{{ t('hz.sm.m.interested') }} {{ stats.interested }}</small></div>
            <div class="ox-stat"><span class="l">{{ t('hz.sm.m.arrived') }}</span><span class="v">{{ stats.arrived }}</span>
              <small v-if="m.coupon_batch" class="muted" data-testid="sm-stats-coupons">{{ t('hz.sm.m.coupons', { got: stats.coupons, used: stats.used }) }}</small></div>
            <div class="ox-stat"><span class="l">{{ t('hz.sm.m.buyers_l') }}</span><span class="v" data-testid="sm-stats-buyers">{{ t('hz.sm.m.buyers', { n: stats.buyers }) }}</span>
              <small class="muted">{{ t('hz.sm.m.buyers_sub', { days: 7, orders: stats.orders, amount: money(stats.amount, stats.currency) }) }}</small></div>
          </div>
          <p class="muted small">{{ t('hz.sm.m.stats_note') }}</p>
        </section>
        <section v-if="m.group_on || groupLive" class="ox-panel" data-testid="sm-group" :data-on="m.group_on">
          <div class="ox-panel-h"><h2>{{ t('hz.sm.f.group') }}</h2>
            <router-link v-if="group" :to="`/merchant/groups?g=${group.group_id}`" class="btn small" data-testid="sm-group-chat">{{ t('hz.sm.g.chat') }}</router-link></div>
          <template v-if="m.group_on">
            <p class="muted small" data-testid="sm-group-count">{{ t('hz.sm.g.count', { signed: group?.signed ?? 0, pre: group?.pre.length ?? 0 }) }}
              · {{ t(m.group_ask ? 'hz.sm.g.ask_on' : 'hz.sm.g.ask_off', { h: m.group_hours ?? 24 }) }}</p>
            <div v-if="asks.length" class="list" data-testid="sm-group-asks">
              <div v-for="r in asks" :key="r.id" class="person" :data-handle="r.who.handle">
                <span class="av"><img v-if="r.who.avatar && r.who.handle" :src="`/api/v1/people/${r.who.handle}/avatar`" alt="" /><template v-else>{{ [...r.who.name][0] ?? '' }}</template></span>
                <span class="bd"><b>{{ r.who.name }}<small v-if="r.new" class="ox-tag">{{ t('hz.sm.g.new') }}</small></b>
                  <small class="muted">{{ r.note || t('hz.sm.g.no_note') }}</small></span>
                <span class="ops">
                  <button type="button" class="btn small primary" :disabled="busy" data-testid="sm-group-let" @click="answer(r, true)">{{ t('hz.m.approve') }}</button>
                  <button type="button" class="btn small" :disabled="busy" data-testid="sm-group-no" @click="answer(r, false)">{{ t('hz.m.decline') }}</button></span>
              </div>
            </div>
            <div v-if="group?.pre.length" class="list" data-testid="sm-group-pre">
              <small class="muted">{{ t('hz.sm.g.pre') }}</small>
              <div v-for="p in group.pre" :key="p.who.handle" class="person" :data-handle="p.who.handle">
                <span class="av"><img v-if="p.who.avatar && p.who.handle" :src="`/api/v1/people/${p.who.handle}/avatar`" alt="" /><template v-else>{{ [...p.who.name][0] ?? '' }}</template></span>
                <span class="bd"><b>{{ p.who.name }}</b><small v-if="p.until" class="muted">{{ t('hz.sm.g.until', { at: at(p.until) }) }}</small></span>
              </div>
            </div>
            <div v-if="groupLive" class="tools">
              <button v-if="m.group_ask" type="button" class="btn small" :disabled="busy" data-testid="sm-group-ask-off" @click="groupAsk(false)">{{ t('hz.sm.g.ask_to_off') }}</button>
              <button v-else type="button" class="btn small" :disabled="busy" data-testid="sm-group-ask-on" @click="groupAsk(true)">{{ t('hz.sm.g.ask_to_on') }}</button>
              <button type="button" class="btn small danger" :disabled="busy" data-testid="sm-group-off" @click="groupOn(false)">{{ t('hz.sm.g.off') }}</button></div>
          </template>
          <template v-else>
            <p class="muted small">{{ t('hz.sm.f.group_sub') }}</p>
            <div class="tools"><button type="button" class="btn small" :disabled="busy" data-testid="sm-group-on" @click="groupOn(true)">{{ t('hz.sm.g.on') }}</button></div>
          </template>
        </section>
        <section v-if="m.items?.length || m.go_code || m.fan_group" class="ox-panel">
          <div v-if="m.items?.length" class="kv"><span class="muted">{{ t('hz.sm.f.items') }}</span><span>{{ m.items.map(i => i.name).join('、') }}</span></div>
          <div v-if="m.go_code" class="kv"><span class="muted">{{ t('hz.sm.f.go') }}</span><span>/go/{{ m.go_code }}</span></div>
          <div v-if="m.fan_group" class="kv"><span class="muted">{{ t('hz.sm.f.fans') }}</span><span>✓</span></div>
        </section>
      </aside>
    </div>

    <div v-if="cancelling" class="sheet-mask" style="z-index:85" @click.self="cancelling = false">
      <form class="sheet" data-testid="sm-cancel-sheet" @submit.prevent="cancel">
        <div class="sheet-head"><b>{{ t('hz.m.cancel') }}</b></div>
        <div class="sheet-body"><textarea v-model="why" rows="3" maxlength="200" :placeholder="t('hz.m.cancel_note')" class="why" data-testid="sm-cancel-why"></textarea></div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="!why.trim() || busy" data-testid="sm-cancel-go">{{ t('hz.m.cancel_go') }}</button></div>
      </form>
    </div>
    <MeetupCheckin v-if="checking && m" :m="m" :people="people" :bid="bid" @close="checking = false; load()" @changed="load" />
  </div>
  </div>
</template>

<style scoped>
.sum { display: grid; grid-template-columns: 72px minmax(0, 1fr); gap: 12px; align-items: start; }
.cv { width: 72px; height: 72px; border-radius: 10px; overflow: hidden; display: grid; place-items: center; }
.cv img { width: 100%; height: 100%; object-fit: cover; }
.cv i { font-style: normal; font-size: 30px; }
.main { display: grid; gap: 4px; min-width: 0; }
.sub { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.tools { grid-column: 1 / -1; display: flex; flex-wrap: wrap; gap: 8px; }
.ext { grid-column: 1 / -1; display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.ext input, .why { font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 6px 10px; }
.why { width: 100%; box-sizing: border-box; }
.btn.danger { color: var(--brand, #9b1c1c); border-color: #e3b5a8; }
.list { display: grid; gap: 4px; margin-top: 8px; }
.person { display: flex; gap: 10px; align-items: center; padding: 8px 0; border-bottom: 1px solid var(--line); }
.person:last-child { border-bottom: 0; }
.av { flex: none; width: 34px; height: 34px; border-radius: 50%; background: #c8b39a; color: #fff; display: grid; place-items: center; overflow: hidden; }
.av img { width: 100%; height: 100%; object-fit: cover; }
.bd { flex: 1; min-width: 0; display: grid; gap: 2px; }
.bd small { font-size: 12px; }
.ops { display: flex; gap: 6px; flex: none; }
.kv { display: flex; gap: 10px; font-size: 14px; padding: 4px 0; }
.kv > span:first-child { flex: none; width: 96px; }
.small { font-size: 12.5px; margin: 8px 0 0; }
</style>
