<script setup lang="ts">
// The host's page of a meetup (docs/MEETUP_DESIGN.md HZ17–HZ22, 效果图 06):
// who goes, who waits for the host, who waits for a place, who left; their
// answers, only here; let in, decline, remove. Before the deadline "就这些人，
// 去！" makes it on with those going, the deadline can be put off once; a
// meetup for those with its link gets a new link; calling it off wants a
// reason, told to everyone. Its group may be opened or closed (HZ40); one
// held every week skips a week or stops (HZ39); one over is held again (HZ38).
// Check-in is turned on here when it was not (docs/MEETUP_GROUP_DESIGN.md
// HZ70); without it 没来 is marked all the same (HZ72). The group's card
// counts those going, those not signed up and those asking, lists the ones
// not signed up with their time and the asking, and sets asking and hours
// (HZ76, HZ77, HZ79).
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { t } from '../../i18n'
import { tick } from '../../tick'
import {
  MEETUP_GROUP_HOURS, cancelMeetup, countText, decideMeetupGroupAsk, extendMeetup, goAnyway, leftText, meetupDecide, meetupGroupAsks,
  meetupGroupPeople, meetupPage, meetupPeople, meetupSeriesDo, newMeetupLink, ownMeetup, phaseText, progressText, setMeetupCheckin, setMeetupGroup, spanText,
  whenText, type MeetupGroupPeople, type MeetupGroupPerson, type MeetupPage, type MeetupPerson,
} from '../../meetups'
import { meetupError } from '../../meetupError'
import { removeOwnMember, type OwnRequest } from '../../ownGroups'
import { whenShort } from '../../groups'
import { avatarOf } from '../../posts'
import PlazaPage from '../plaza/PlazaPage.vue'
import MeetupCheckin from './MeetupCheckin.vue'
import LevelBadge from '../../level/LevelBadge.vue'

const props = defineProps<{ code: string }>()
const router = useRouter()
const TABS = ['going', 'pending', 'wait', 'out'] as const
type Tab = typeof TABS[number]
const m = ref<MeetupPage | null>(null), people = ref<MeetupPerson[]>([])
const tab = ref<Tab>('going'), error = ref(''), note = ref(''), busy = ref(false)
const cancelling = ref(false), why = ref(''), extending = ref(false), until = ref('')
const open = ref<string>(''), checking = ref(false)
// its group (HZ77, HZ79): those in it not signed up, and those asking
const pre = ref<MeetupGroupPeople | null>(null), asks = ref<OwnRequest[]>([])

async function load() {
  error.value = ''
  try {
    const pg = await meetupPage(props.code)
    if (pg.mine !== 'host') { error.value = t('hz.e.not_host'); return }
    const [x, p] = await Promise.all([ownMeetup(pg.id), meetupPeople(pg.id)])
    m.value = x; people.value = p.people
    if (x.group_on && x.group_id) {
      const [g, a] = await Promise.all([meetupGroupPeople(x.id).catch(() => null), meetupGroupAsks(x.id).catch(() => ({ asks: [] as OwnRequest[] }))])
      pre.value = g; asks.value = a.asks
    } else { pre.value = null; asks.value = [] }
    if (tab.value === 'going' && !p.people.some(q => q.status === 'going') && p.people.some(q => q.status === 'pending')) tab.value = 'pending'
  } catch (e) { error.value = meetupError(e) }
}
onMounted(load)
// a new link is a new address, and the page stays (review d70f746 F20-1)
watch(() => props.code, () => void load())

const inTab = (p: MeetupPerson, k: Tab) => k === 'out' ? ['left', 'declined', 'removed', 'missed'].includes(p.status) : p.status === k
const shown = computed(() => people.value.filter(p => inTab(p, tab.value)))
const count = (k: Tab) => people.value.filter(p => inTab(p, k)).length
const live = computed(() => !!m.value && ['signing', 'full', 'closed', 'review', 'folded'].includes(m.value.phase))
const beforeClose = computed(() => !!m.value && Date.parse(m.value.closes_at) > Date.now())
const canGo = computed(() => live.value && beforeClose.value && !m.value!.on && m.value!.going >= 3)
const canExtend = computed(() => live.value && !m.value!.on && !m.value!.extended && Date.parse(m.value!.starts_at) - Date.now() > 30 * 60e3)
const late = computed(() => !!m.value && Date.parse(m.value.starts_at) - Date.now() < 24 * 3600e3)
const over = computed(() => !!m.value && ['done', 'cancelled'].includes(m.value.phase))
const mayGroup = computed(() => !!m.value && m.value.host_kind === 'customer' && (live.value || m.value.phase === 'started'))
const pad = (n: number) => String(n).padStart(2, '0')
const localInput = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
const extendMax = computed(() => m.value ? localInput(new Date(Date.parse(m.value.starts_at) - 30 * 60e3)) : '')
const extendMin = computed(() => m.value ? localInput(new Date(Math.max(Date.parse(m.value.closes_at), Date.now()) + 60e3)) : '')

function say(s: string) { note.value = s; window.setTimeout(() => { if (note.value === s) note.value = '' }, 2600) }
async function act(f: () => Promise<unknown>, done = '') {
  if (busy.value) return
  busy.value = true
  try { await f(); if (done) say(done); await load() } catch (e) { say(meetupError(e)) }
  busy.value = false
}
const decide = (p: MeetupPerson, what: 'approve' | 'decline' | 'remove' | 'noshow' | 'clear') => {
  if (what === 'remove' && !confirm(t('hz.m.remove_ok', { name: p.name }))) return
  if (what === 'noshow' && !confirm(t('hz.ns.ok', { name: p.name }))) return
  void act(() => meetupDecide(m.value!.id, p.handle ?? '', what))
}
const go = () => { if (m.value && confirm(t('hz.m.go_ok', { n: m.value.going }))) void act(() => goAnyway(m.value!.id), t('hz.pg.on')) }
const extend = () => { if (m.value && until.value) void act(async () => { await extendMeetup(m.value!.id, new Date(until.value).toISOString()); extending.value = false }) }
// the old code is no more: it is read again at its new address, not here
async function relink() {
  if (!m.value || busy.value || !confirm(t('hz.m.link_ok'))) return
  busy.value = true
  try { const r = await newMeetupLink(m.value.id); say(t('hz.m.link_done')); await router.replace(`/events/${r.code}/manage`) } catch (e) { say(meetupError(e)) }
  busy.value = false
}
const group = (on: boolean) => {
  if (!m.value || (!on && !confirm(t('hz.m.group_off_ok')))) return
  void act(() => setMeetupGroup(m.value!.id, on, { ask: m.value!.group_ask, hours: m.value!.group_hours }))
}
const groupSet = async (how: { ask?: boolean; hours?: number }) => {
  const x = m.value
  if (x) await act(() => setMeetupGroup(x.id, true, { ask: how.ask ?? !!x.group_ask, hours: how.hours ?? x.group_hours }), t('saved'))
}
const letGo = (p: MeetupGroupPerson) => {
  const x = m.value
  if (!x?.group_id || !p.who.handle || !confirm(t('hz.m.g.remove_ok', { name: p.who.name }))) return
  void act(() => removeOwnMember(x.group_id!, p.who.handle!, false))
}
const answer = (r: OwnRequest, yes: boolean) => { const x = m.value; if (x) void act(() => decideMeetupGroupAsk(x.id, r.id, yes)) }
// check-in turned on, or off while nobody checked in and no coupon wants it (HZ69, HZ73)
const ciLive = computed(() => !!m.value && !m.value.class && !['cancelled', 'removed'].includes(m.value.phase) &&
  Date.now() < Date.parse(m.value.ends_at) + 24 * 3600e3)
const anyHere = computed(() => people.value.some(p => !!p.arrived_at))
const checkin = (on: boolean) => {
  const x = m.value
  if (!x || (!on && !confirm(t('hz.m.ci_stop_ok')))) return
  void act(() => setMeetupCheckin(x.id, on))
}
const series = (what: 'skip' | 'unskip' | 'stop') => {
  if (!m.value || (what === 'stop' && !confirm(t('hz.m.stop_ok')))) return
  void act(() => meetupSeriesDo(m.value!.id, what))
}
async function cancel() {
  if (!m.value || !why.value.trim() || busy.value) return
  busy.value = true
  try { await cancelMeetup(m.value.id, why.value.trim()); cancelling.value = false; void router.replace(`/events/${props.code}`) } catch (e) { say(meetupError(e)) }
  busy.value = false
}
const initial = (p: MeetupPerson) => [...p.name][0] ?? ''
</script>

<template>
  <PlazaPage channel="events" :title="t('hz.m.title')" :back="`/events/${code}`" :open="false" narrow tab="me">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-else-if="!m" class="muted">{{ t('loading') }}</div>
    <div v-else class="mm" data-testid="meetup-manage-page">
      <section class="card sum">
        <router-link :to="`/events/${m.code}`" class="tt"><b>{{ m.title }}</b> ›</router-link>
        <small>{{ spanText(m) }}</small>
        <span>{{ countText(m) }}<template v-if="phaseText(m) || progressText(m)"> · {{ phaseText(m) || progressText(m) }}</template></span>
        <button v-if="m.checkin && m.checkin_open" type="button" class="btn primary" data-testid="meetup-checkin-open" @click="checking = true">
          {{ t('hz.ci.open') }}</button>
        <small v-else-if="m.checkin && !['done', 'cancelled', 'removed'].includes(m.phase)" class="muted">{{ t('hz.ci.shut') }}</small>
        <div v-if="!m.checkin && ciLive" class="ci-off" data-testid="meetup-ci-off"><small>{{ t('hz.m.ci_off') }}</small>
          <button type="button" class="btn small" :disabled="busy" data-testid="meetup-ci-on" @click="checkin(true)">{{ t('hz.m.ci_on') }}</button></div>
        <small v-else-if="m.checkin && ciLive && m.coupon" class="muted">{{ t('hz.m.ci_coupon') }}</small>
        <button v-else-if="m.checkin && ciLive && !anyHere" type="button" class="linkish small" :disabled="busy" data-testid="meetup-ci-stop" @click="checkin(false)">{{ t('hz.m.ci_stop') }}</button>
        <p v-if="m.noshow_open" class="warn small" data-testid="meetup-noshow-tip">{{ t(m.checkin ? 'hz.ns.tip' : 'hz.ns.tip_free') }}</p>
      </section>
      <section v-if="live" class="card tools">
        <button v-if="canGo" type="button" class="btn primary" :disabled="busy" data-testid="meetup-go" @click="go">{{ t('hz.m.go') }}</button>
        <button v-if="canExtend" type="button" class="btn" data-testid="meetup-extend" @click="extending = !extending; until = extendMax">{{ t('hz.m.extend') }}</button>
        <button v-if="m.audience === 'link'" type="button" class="btn" :disabled="busy" data-testid="meetup-relink" @click="relink">{{ t('hz.m.link') }}</button>
        <button type="button" class="btn danger" data-testid="meetup-cancel" @click="cancelling = true">{{ t('hz.m.cancel') }}</button>
        <div v-if="extending" class="ext"><label>{{ t('hz.m.extend_to') }} <input v-model="until" type="datetime-local" :min="extendMin" :max="extendMax" data-testid="meetup-extend-at" /></label>
          <button type="button" class="btn small primary" :disabled="busy || !until" data-testid="meetup-extend-go" @click="extend">{{ t('hz.m.done') }}</button>
          <small class="muted">{{ t('hz.m.extend_note') }}</small></div>
      </section>
      <section v-if="over && m.host_kind === 'customer'" class="card tools">
        <router-link :to="`/events/new?again=${m.code}`" class="btn primary" data-testid="meetup-again">{{ t('hz.m.again') }}</router-link>
      </section>
      <section v-if="mayGroup || m.group_id" class="card side" data-testid="meetup-group-card" :data-on="m.group_on">
        <div class="sh"><b>{{ t('hz.m.group') }}</b>
          <router-link v-if="m.group_id" :to="`/groups/${m.group_id}`" class="linkish" data-testid="meetup-group-open">{{ t('hz.m.group_open') }} ›</router-link></div>
        <small class="muted">{{ t('hz.m.group_note') }}</small>
        <template v-if="m.group_on && m.group_id">
          <div class="nums" data-testid="meetup-group-nums"><span><b>{{ pre?.signed ?? 0 }}</b><small>{{ t('hz.m.g.signed') }}</small></span>
            <span><b>{{ pre?.pre.length ?? 0 }}</b><small>{{ t('hz.m.g.pre') }}</small></span>
            <span><b>{{ asks.length }}</b><small>{{ t('hz.m.g.asks') }}</small></span></div>
          <template v-if="mayGroup">
            <label class="ck sw"><span>{{ t('hz.m.g.ask') }}</span>
              <input type="checkbox" :checked="!!m.group_ask" :disabled="busy" data-testid="meetup-group-ask" @change="tick($event, on => groupSet({ ask: on }), () => !!m?.group_ask)" /></label>
            <label class="ck sw"><span>{{ t('hz.m.g.hours') }}<small>{{ t('hz.m.g.hours_sub') }}</small></span>
              <select :value="m.group_hours" :disabled="busy" data-testid="meetup-group-hours" @change="groupSet({ hours: Number(($event.target as HTMLSelectElement).value) })">
                <option v-for="h in MEETUP_GROUP_HOURS" :key="h" :value="h">{{ t('hz.f.group_hour', { n: h }) }}</option></select></label>
          </template>
          <div class="sub"><b>{{ t('hz.m.g.pre') }}</b> <small class="muted">{{ t('hz.m.g.pre_sub') }}</small></div>
          <p v-if="!pre?.pre.length" class="muted small">{{ t('hz.m.g.none') }}</p>
          <div v-for="p in pre?.pre ?? []" :key="p.who.handle" class="gp" data-testid="meetup-group-pre" :data-handle="p.who.handle">
            <span class="av">{{ [...p.who.name][0] }}</span>
            <span class="bd"><b>{{ p.who.name }}</b><small>{{ t('hz.m.g.joined', { when: whenShort(p.joined_at) }) }}</small></span>
            <small class="left">{{ leftText(p.until) }}</small>
            <button type="button" class="btn small" :disabled="busy" data-testid="meetup-group-let-go" @click="letGo(p)">{{ t('hz.m.g.remove') }}</button>
          </div>
          <template v-if="asks.length">
            <div class="sub"><b>{{ t('hz.m.g.asks') }} {{ asks.length }}</b> <small class="muted">{{ t('hz.m.g.asks_sub') }}</small></div>
            <div v-for="r in asks" :key="r.id" class="gp ask" data-testid="meetup-group-ask-row" :data-id="r.id">
              <span class="av">{{ [...r.who.name][0] }}</span>
              <span class="bd"><b>{{ r.who.name }} <i v-if="r.new" class="new">{{ t('ug.newbie') }}</i></b><small v-if="r.note" class="nt">{{ r.note }}</small></span>
              <span class="ops"><button type="button" class="btn small primary" :disabled="busy" data-testid="meetup-group-let-in" @click="answer(r, true)">{{ t('hz.m.g.approve') }}</button>
                <button type="button" class="btn small" :disabled="busy" data-testid="meetup-group-no" @click="answer(r, false)">{{ t('hz.m.g.decline') }}</button></span>
            </div>
            <p class="warn small">{{ t('hz.m.g.ask_note', { hours: m.group_hours ?? 24 }) }}</p>
          </template>
        </template>
        <div v-if="mayGroup" class="row">
          <button v-if="!m.group_on" type="button" class="btn small primary" :disabled="busy" data-testid="meetup-group-on" @click="group(true)">{{ t('hz.m.group_on') }}</button>
          <button v-else type="button" class="btn small" :disabled="busy" data-testid="meetup-group-off" @click="group(false)">{{ t('hz.m.group_off') }}</button></div>
      </section>
      <section v-if="m.series" class="card side" data-testid="meetup-series-card">
        <div class="sh"><b>{{ t('hz.m.series', { no: m.series.no, weeks: m.series.weeks }) }}</b></div>
        <small v-if="m.series.stopped" class="muted">{{ t('hz.m.stopped') }}</small>
        <template v-else-if="m.series.next">
          <small data-testid="meetup-series-next" :data-skipped="!!m.series.skipped">{{ t(m.series.skipped ? 'hz.m.series_skipped' : 'hz.m.series_next',
            { no: m.series.next_no ?? 0, when: whenText({ starts_at: m.series.next, tz: m.tz }) }) }}</small>
          <div class="row">
            <button v-if="m.series.skipped" type="button" class="btn small" :disabled="busy" data-testid="meetup-unskip" @click="series('unskip')">{{ t('hz.m.unskip') }}</button>
            <button v-else type="button" class="btn small" :disabled="busy" data-testid="meetup-skip" @click="series('skip')">{{ t('hz.m.skip') }}</button>
            <button type="button" class="btn small danger" :disabled="busy" data-testid="meetup-stop" @click="series('stop')">{{ t('hz.m.stop') }}</button></div>
        </template>
        <small v-else class="muted">{{ t('hz.m.series_done') }}</small>
      </section>

      <nav class="tabs" role="tablist">
        <button v-for="k in TABS" :key="k" type="button" role="tab" :aria-selected="tab === k" :class="{ on: tab === k }" :data-tab="k" @click="tab = k">{{ t('hz.m.' + k) }} {{ count(k) }}</button>
      </nav>
      <div class="list" data-testid="meetup-people-list">
        <p v-if="!shown.length" class="muted small empty">{{ t('hz.m.none') }}</p>
        <div v-for="p in shown" :key="p.handle" class="person" :data-handle="p.handle" :data-status="p.status">
          <span class="av" :style="p.color && !avatarOf(p) ? { background: p.color } : {}"><img v-if="avatarOf(p)" :src="avatarOf(p)" alt="" /><template v-else>{{ initial(p) }}</template></span>
          <span class="bd">
            <b>{{ p.name }}<template v-if="p.plus"> {{ t('hz.plus_n', { n: p.plus }) }}</template> <LevelBadge :lv="p.lv" /></b>
            <small>
              <template v-if="tab === 'out'">{{ t('hz.mine.' + p.status) }}</template>
              <template v-if="p.late_leave"> · {{ t('hz.m.late_leave') }}</template>
              <template v-if="p.moved_ok === false"> · {{ t('hz.m.said_no') }}</template>
              <template v-if="p.hidden"> · {{ t('hz.m.hidden') }}</template>
              <template v-if="p.status === 'going' && p.arrived_at"> · ✓ {{ t('hz.ci.mark') }}</template>
              <template v-if="p.noshow_at"> · {{ t('hz.ns.marked') }}</template></small>
            <small v-if="p.status === 'pending' && p.noshows" class="noshows" data-testid="meetup-noshows">{{ t('hz.ns.noshows', { n: p.noshows }) }}</small>
            <button v-if="p.answers.length" type="button" class="linkish small" @click="open = open === p.handle ? '' : (p.handle ?? '')">{{ t('hz.m.answers') }} ▾</button>
            <ol v-if="open === p.handle" class="ans"><li v-for="(a, i) in p.answers" :key="i"><small>{{ p.asked?.[i] ?? m.questions[i] }}</small><span>{{ a }}</span></li></ol>
          </span>
          <span class="ops">
            <template v-if="p.status === 'pending'">
              <button type="button" class="btn small primary" :disabled="busy" data-testid="meetup-approve" @click="decide(p, 'approve')">{{ t('hz.m.approve') }}</button>
              <button type="button" class="btn small" :disabled="busy" data-testid="meetup-decline" @click="decide(p, 'decline')">{{ t('hz.m.decline') }}</button>
            </template>
            <button v-else-if="p.status === 'going' && live" type="button" class="btn small" :disabled="busy" data-testid="meetup-remove" @click="decide(p, 'remove')">{{ t('hz.m.remove') }}</button>
            <template v-else-if="p.status === 'going' && m.noshow_open && !p.arrived_at && !p.noshow_done">
              <button v-if="p.noshow_at" type="button" class="btn small" :disabled="busy" @click="decide(p, 'clear')">{{ t('hz.ci.undo') }}</button>
              <button v-else type="button" class="btn small" :disabled="busy" data-testid="meetup-mark-noshow" @click="decide(p, 'noshow')">{{ t('hz.ns.mark') }}</button>
            </template>
          </span>
        </div>
      </div>
      <p v-if="note" class="toast" data-testid="meetup-note">{{ note }}</p>
    </div>

    <div v-if="cancelling" class="sheet-mask mc" @click.self="cancelling = false">
      <form class="sheet" data-testid="meetup-cancel-sheet" @submit.prevent="cancel">
        <div class="sheet-head"><b>{{ t('hz.m.cancel') }}</b></div>
        <div class="sheet-body">
          <textarea v-model="why" rows="3" maxlength="200" :placeholder="t('hz.m.cancel_note')" data-testid="meetup-cancel-why"></textarea>
          <p v-if="late" class="warn small">{{ t('hz.m.cancel_late') }}</p>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="!why.trim() || busy" data-testid="meetup-cancel-go">{{ t('hz.m.cancel_go') }}</button></div>
      </form>
    </div>
    <MeetupCheckin v-if="checking && m" :m="m" :people="people" @close="checking = false; load()" @changed="load" />
  </PlazaPage>
</template>

<style scoped>
.mm { display: grid; gap: 10px; }
.sum { display: grid; gap: 4px; }
.sum .tt { color: var(--ink); text-decoration: none; font-size: 16px; }
.sum small { color: var(--muted); }
.tools { display: flex; flex-wrap: wrap; gap: 8px; }
.btn.danger { color: var(--red); border-color: #e3b5a8; }
.ext { flex-basis: 100%; display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.ext input { font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 4px 8px; }
.tabs { display: flex; gap: 4px; overflow-x: auto; }
.tabs button { flex: none; border: 0; background: none; padding: 8px 12px; font-size: 14px; color: var(--muted); border-bottom: 2px solid transparent; cursor: pointer; }
.tabs button.on { color: var(--red); border-color: var(--red); font-weight: 600; }
.list { display: grid; gap: 8px; }
.person { display: flex; gap: 10px; align-items: flex-start; background: var(--paper); border-radius: 12px; padding: 10px 12px; }
.av { flex: none; width: 36px; height: 36px; border-radius: 50%; background: #c8b39a; color: #fff; display: grid; place-items: center; overflow: hidden; }
.av img { width: 100%; height: 100%; object-fit: cover; }
.bd { flex: 1; min-width: 0; display: grid; gap: 2px; }
.bd small { color: var(--muted); font-size: 12px; }
.ans { margin: 4px 0 0; padding-inline-start: 18px; display: grid; gap: 4px; font-size: 13.5px; }
.ans li { display: grid; }
.ops { display: flex; gap: 6px; flex: none; }
.linkish { border: 0; background: none; color: var(--red, #9b1c1c); cursor: pointer; padding: 0; text-align: start; }
.empty { text-align: center; padding: 18px; }
.toast { position: fixed; left: 50%; bottom: 100px; transform: translateX(-50%); background: rgba(40, 28, 20, .88); color: #fff; padding: 8px 14px; border-radius: 10px; font-size: 14px; z-index: 90; }
.mc { z-index: 85; }
.mc textarea { width: 100%; box-sizing: border-box; font: inherit; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; }
.noshows { color: #a14a2a !important; font-weight: 600; }
.sum .btn { justify-self: start; margin-top: 4px; }
.warn { background: #fff8e8; border: 1px solid #f0d49a; border-radius: 10px; padding: 8px 10px; color: #7a4c00; }
.side { display: grid; gap: 6px; }
.side .sh { display: flex; justify-content: space-between; align-items: center; gap: 8px; }
.side .row { display: flex; flex-wrap: wrap; gap: 8px; }
.side .linkish { text-decoration: none; }
.ci-off { display: flex; align-items: center; gap: 10px; margin-top: 4px; }
.sum .ci-off .btn { margin-top: 0; }
.nums { display: grid; grid-template-columns: repeat(3, 1fr); gap: 8px; }
.nums span { display: grid; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; }
.nums b { font-size: 18px; font-weight: 600; }
.nums small { color: var(--muted); font-size: 12px; }
.side .sub { margin-top: 6px; font-size: 14px; }
.gp { display: flex; align-items: center; gap: 10px; padding: 6px 0; border-top: 1px solid var(--line); }
.gp .bd small.nt { color: var(--ink); background: #fbf6ee; border-radius: 8px; padding: 4px 8px; font-size: 13px; }
.gp .left { color: var(--red); font-size: 12.5px; flex: none; }
.gp .new { font-style: normal; font-size: 11px; background: var(--gold, #f3c96b); color: var(--red-deep, #6b1010); border-radius: 4px; padding: 0 4px; }
.ck { display: flex; align-items: center; gap: 8px; font-size: 14px; }
.ck.sw { justify-content: space-between; }
.ck.sw > span { display: grid; }
.ck.sw small { color: var(--muted); font-size: 12px; }
.ck input { width: 18px; height: 18px; accent-color: var(--red, #9b1c1c); }
.ck select { font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 4px 8px; background: #fff; }
</style>
