<script setup lang="ts">
// The desk (排钟板, docs/SERVICE_DESIGN.md §5.7, §6.3–§6.5): the guests
// waiting, booked or with a number, each with who and which room the board
// would give them; the people in the order of the rotation (轮钟) and what
// they are on; the rooms and beds. Staff decide: start a guest with the
// person suggested or another, skip someone with the reason, send someone
// on a break, mark a room tidied. Nothing here works out money: a guest who
// asks for someone now pays that person's price because the server says so.
import { computed, onMounted, ref } from 'vue'
import { useLive } from '../../live'
import { get, post } from '../../api'
import { t } from '../../i18n'
import { session } from '../../session'
import { hm, type DeskStaff, type DeskWait, type ServiceDesk, type SkipCount } from '../../service'
import { useDesk } from './desk'
import StaffBookSheet from './StaffBookSheet.vue'
import './svcStrings2'

const desk = useDesk()
const base = computed(() => `/merchant/branches/${session.branchId}`)
const data = ref<ServiceDesk | null>(null), error = ref(''), busy = ref(false), done = ref<{ no: string; id: number } | null>(null)
const tz = computed(() => data.value?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone)
const word = computed(() => data.value?.staff_word || t('bk.staff_word'))
async function load() {
  if (!session.branchId) return
  try { data.value = await get<ServiceDesk>(`${base.value}/service-desk`); error.value = '' } catch (e) { error.value = (e as Error).message }
}
onMounted(() => void desk.load())
// what changes at the desk is told of; how long somebody is still on goes by the clock
useLive(() => `${base.value}/events`, load, { quiet: true })

async function run(fn: () => Promise<unknown>) {
  busy.value = true; error.value = ''
  try { await fn() } catch (e) { error.value = (e as Error).message }
  busy.value = false
  void load()
}
const at = (iso?: string) => hm(iso, tz.value)
const staffById = computed(() => new Map((data.value?.staff ?? []).map(s => [s.id, s])))
const itemOf = (w: DeskWait) => data.value?.items.find(i => i.id === w.item_id)
const roomsFree = computed(() => (data.value?.rooms ?? []).filter(r => r.state === 'free' || r.state === 'soon'))

// ---- starting a guest (上钟) ----
const starting = ref<DeskWait | null>(null), startStaff = ref(0), startRoom = ref(0), reprice = ref(false)
function openStart(w: DeskWait) {
  starting.value = w
  startStaff.value = w.suggest?.staff_id ?? w.staff_id ?? 0
  startRoom.value = w.suggest?.resource_id ?? 0
  reprice.value = false
}
// who can take the guest: free now, and able to do the service
const canTake = computed(() => {
  const w = starting.value
  if (!w || !data.value) return []
  const it = itemOf(w)
  return data.value.staff.filter(s => s.state !== 'off' && (!it?.staff_ids.length || it.staff_ids.includes(s.id)))
})
// a guest who did not ask for anyone, given someone other than the rotation's: did they ask for them now?
const askedNow = computed(() => !!starting.value && !starting.value.chosen && !!startStaff.value && startStaff.value !== starting.value.suggest?.staff_id)
function start() {
  const w = starting.value
  if (!w) return
  void run(async () => {
    const r = await post<{ order_id: number }>(`${base.value}/service-desk/start`, {
      order_id: w.order_id ?? 0, line_id: w.line_id ?? 0, ticket_id: w.ticket_id ?? 0,
      staff_id: startStaff.value, resource_id: startRoom.value, reprice: askedNow.value && reprice.value,
    })
    done.value = { no: w.number, id: r.order_id }
    starting.value = null
  })
}
const arrive = (w: DeskWait) => run(() => post(`/merchant/service-orders/${w.order_id}/arrive`))
const call = (w: DeskWait) => run(() => post(`${base.value}/queue/tickets/${w.ticket_id}/call`, { staff_id: w.suggest?.staff_id ?? w.staff_id ?? 0 }))
const miss = (w: DeskWait) => run(() => post(`${base.value}/queue/tickets/${w.ticket_id}/skip`))

// ---- skipping someone (跳过要写原因) ----
const REASONS = ['break', 'guest', 'skill', 'busy']
const skipping = ref<{ w: DeskWait; staff: number } | null>(null), reason = ref('')
function openSkip(w: DeskWait) { skipping.value = { w, staff: w.suggest?.staff_id ?? 0 }; reason.value = '' }
function skip() {
  const s = skipping.value
  if (!s || !s.staff || !reason.value.trim()) return
  void run(async () => {
    await post(`${base.value}/service-desk/skip`, { staff_id: s.staff, reason: reason.value.trim(), ticket_id: s.w.ticket_id ?? 0, line_id: s.w.line_id ?? 0 })
    skipping.value = null
  })
}
const skips = ref<SkipCount[] | null>(null)
async function openSkips() {
  try { skips.value = (await get<{ staff: SkipCount[] }>(`${base.value}/service-desk/skips`)).staff } catch (e) { error.value = (e as Error).message }
}

// ---- a person's break, a room tidied ----
const breaking = ref<DeskStaff | null>(null), breakMin = ref(30)
function takeBreak() {
  const s = breaking.value
  if (!s) return
  void run(async () => { await post(`${base.value}/service-desk/break`, { staff_id: s.id, minutes: breakMin.value }); breaking.value = null })
}
const ready = (id: number) => run(() => post(`${base.value}/service-desk/rooms/${id}/ready`))

const walkin = ref(false)
function booked(id: number) { walkin.value = false; done.value = { no: '', id }; void load() }

const waitTone = (s: string) => ({ arrived: 'ok', due: 'info', waiting: 'warn', called: 'brand' } as Record<string, string>)[s] ?? ''
const staffTone = (s: string) => ({ free: 'ok', serving: 'brand', held: 'info', break: 'warn', later: '', off: '' } as Record<string, string>)[s] ?? ''
const roomTone = (s: string) => ({ free: 'ok', serving: 'brand', held: 'info', tidy: 'warn', soon: 'info', off: '' } as Record<string, string>)[s] ?? ''
function whoWanted(w: DeskWait) {
  if (w.chosen && w.staff_name) return t('bk.dk.asked_for', { name: w.staff_name })
  if (w.staff_name) return t('bk.dk.given', { name: w.staff_name })
  if (w.gender) return t('bk.dk.gender_' + w.gender, { word: word.value })
  return t('bk.dk.anyone')
}
function waitState(w: DeskWait) {
  if (w.status === 'arrived') return t('bk.dk.ws.arrived', { time: at(w.since) })
  if (w.status === 'due') return t('bk.dk.ws.due', { time: at(w.due) })
  if (w.status === 'called') return t('bk.dk.ws.called', { name: w.called_to || '' })
  return t('bk.dk.ws.waiting', { time: at(w.since) })
}
function staffState(s: DeskStaff) {
  if (s.state === 'serving' || s.state === 'held' || s.state === 'break') return t('bk.dk.ss.' + s.state, { time: at(s.until) })
  if (s.state === 'later') return t('bk.dk.ss.later', { time: at(s.since) })
  return t('bk.dk.ss.' + s.state)
}
</script>

<template>
  <div class="ox warm">
    <div class="page ox-page" data-testid="svc-desk">
      <div class="ox-head">
        <div><h1>{{ t('bk.dk.title') }}</h1><p class="ox-sub">{{ t('bk.dk.sub', { word }) }}</p></div>
        <div class="ox-acts">
          <span v-if="data" class="ox-pill plain" data-testid="desk-rotation">{{ t('bk.dk.rot.' + (data.rotation || 'free_longest')) }}</span>
          <button class="btn" data-testid="desk-skips" @click="openSkips">{{ t('bk.dk.skips') }}</button>
          <router-link v-if="data?.queue" class="btn" to="/merchant/queue">{{ t('bk.dk.queue') }}</router-link>
          <router-link class="btn" to="/merchant/booking">{{ t('bk.cal.nav') }}</router-link>
          <button class="btn primary" data-testid="desk-walkin" @click="walkin = true">{{ t('bk.walkin') }}</button>
        </div>
      </div>
      <div v-if="error" class="banner bad" data-testid="desk-error" @click="error = ''">{{ error }}</div>
      <div v-if="done" class="ox-tip" data-testid="desk-done">{{ done.no ? t('bk.dk.started', { no: done.no }) : t('bk.dk.opened') }}
        <router-link :to="{ path: '/merchant/service-orders', query: { o: done.id } }">{{ t('bk.see') }}</router-link>
        <button class="btn link small" @click="done = null">✕</button></div>

      <div v-if="data" class="dk">
        <section class="ox-panel col">
          <h2>{{ t('bk.dk.waiting') }} <span class="muted">{{ data.waiting.length }}</span></h2>
          <div v-if="!data.waiting.length" class="ox-empty">{{ t('bk.dk.no_wait') }}</div>
          <div v-for="w in data.waiting" :key="w.kind + (w.line_id || w.ticket_id)" class="w" data-testid="desk-wait" :data-number="w.number" :data-kind="w.kind" :data-status="w.status">
            <div class="row1"><b class="ox-code">{{ w.number }}</b><span>{{ w.guest || t('bk.walkin_guest') }}</span><span v-if="w.phone4" class="muted small">·{{ w.phone4 }}</span>
              <span v-if="w.people > 1" class="muted small">· {{ t('bk.guests_n', { n: w.people }) }}</span>
              <span class="grow"></span><span class="ox-pill" :class="waitTone(w.status)">{{ waitState(w) }}</span></div>
            <div class="small">{{ w.service }} · {{ t('bk.dk.mins', { n: w.minutes }) }} · <span :class="{ chosen: w.chosen }">{{ whoWanted(w) }}</span></div>
            <div v-for="a in w.alerts ?? []" :key="a" class="alert" data-testid="desk-alert">⚠ {{ a }}</div>
            <div v-if="w.suggest" class="sug" data-testid="desk-suggest">{{ t('bk.dk.suggest') }} <b>{{ w.suggest.staff_name }}</b><template v-if="w.suggest.room_name"> · {{ w.suggest.room_name }}</template>
              <span v-if="w.suggest.rotation" class="ox-tag">{{ t('bk.dk.by_rotation') }}</span>
              <span v-if="w.suggest.free_at" class="muted"> · {{ t('bk.dk.free_at', { time: at(w.suggest.free_at) }) }}</span></div>
            <div v-else class="muted small">{{ t('bk.dk.no_one') }}</div>
            <div v-if="w.est_minutes > 0" class="muted small">{{ t('bk.dk.est', { n: w.est_minutes }) }}</div>
            <div class="acts">
              <button v-if="w.status === 'due'" class="btn small" :disabled="busy" data-testid="desk-arrive" @click="arrive(w)">{{ t('bk.arrive') }}</button>
              <button v-if="w.kind === 'ticket'" class="btn small" :disabled="busy" data-testid="desk-call" @click="call(w)">{{ w.status === 'called' ? t('bk.dk.recall') : t('bk.dk.call') }}</button>
              <button v-if="w.kind === 'ticket' && w.status === 'called'" class="btn small" :disabled="busy" data-testid="desk-miss" @click="miss(w)">{{ t('bk.dk.miss') }}</button>
              <button v-if="w.suggest" class="btn small" :disabled="busy" data-testid="desk-skip" @click="openSkip(w)">{{ t('bk.dk.skip') }}</button>
              <button v-if="w.status !== 'due'" class="btn small primary" :disabled="busy" data-testid="desk-start" @click="openStart(w)">{{ t('bk.dk.start') }}</button>
            </div>
          </div>
        </section>

        <section class="ox-panel col">
          <h2>{{ t('bk.dk.people', { word }) }}</h2>
          <div v-for="s in data.staff" :key="s.id" class="p" :class="s.state" data-testid="desk-staff" :data-name="s.name" :data-state="s.state" :data-turn="s.turn">
            <span class="turn" :title="t('bk.dk.turn')">{{ s.turn || '–' }}</span>
            <span class="dot" :style="{ background: s.color || '#c9b7a3' }"></span>
            <div class="pm"><div><b>{{ s.name }}</b><span v-if="s.level_name" class="muted small"> · {{ s.level_name }}</span></div>
              <div class="small"><span class="ox-pill" :class="staffTone(s.state)">{{ staffState(s) }}</span>
                <template v-if="s.guest"> {{ s.guest }}</template><template v-if="s.room"> · {{ s.room }}</template></div>
              <div class="muted small">{{ t('bk.dk.counts', { any: s.any, chosen: s.chosen, ext: s.ext }) }}<template v-if="s.skips"> · {{ t('bk.dk.skipped_n', { n: s.skips }) }}</template></div>
              <div v-if="s.next" class="muted small">{{ t('bk.dk.next', { time: at(s.next.at), guest: s.next.guest, service: s.next.service }) }}</div></div>
            <button v-if="s.state === 'free' || s.state === 'serving'" class="btn small" data-testid="desk-break" @click="breaking = s; breakMin = 30">{{ t('bk.dk.break') }}</button>
          </div>
        </section>

        <section v-if="data.rooms.length" class="ox-panel col">
          <h2>{{ t('bk.dk.rooms') }}</h2>
          <div class="rooms">
            <div v-for="r in data.rooms" :key="r.id" class="r" :class="r.state" data-testid="desk-room" :data-name="r.name" :data-state="r.state">
              <div><b>{{ r.name }}</b> <span class="muted small">{{ r.kind_name }}</span></div>
              <span class="ox-pill" :class="roomTone(r.state)">{{ t('bk.dk.rs.' + r.state) + (r.until ? ' · ' + at(r.until) : '') }}</span>
              <div v-if="r.staff || r.guest" class="small">{{ [r.staff, r.guest].filter(Boolean).join(' · ') }}</div>
              <div v-if="r.next" class="muted small">{{ t('bk.dk.next_short', { time: at(r.next.at), guest: r.next.guest }) }}</div>
              <button v-if="r.state === 'tidy'" class="btn small" :disabled="busy" data-testid="desk-ready" @click="ready(r.id)">{{ t('bk.dk.tidied') }}</button>
            </div>
          </div>
        </section>
      </div>
      <div v-else-if="!error" class="muted">{{ t('loading') }}</div>
    </div>

    <div v-if="starting" class="sheet-mask" @click.self="starting = null">
      <div class="sheet" data-testid="desk-start-sheet">
        <div class="sheet-head row between"><h2>{{ t('bk.dk.start_title', { no: starting.number }) }}</h2><button class="btn link" @click="starting = null">✕</button></div>
        <div class="sheet-body grid">
          <div class="small">{{ starting.service }} · {{ whoWanted(starting) }}</div>
          <label>{{ word }}
            <select v-model.number="startStaff" data-testid="desk-start-staff">
              <option v-for="s in canTake" :key="s.id" :value="s.id">{{ s.name }} · {{ staffState(s) }}{{ s.id === starting.suggest?.staff_id ? ' ★' : '' }}</option></select></label>
          <label v-if="itemOf(starting)?.rooms || starting.suggest?.room_name">{{ t('bk.dk.room') }}
            <select v-model.number="startRoom" data-testid="desk-start-room"><option :value="0">{{ t('bk.dk.room_auto') }}</option>
              <option v-for="r in roomsFree" :key="r.id" :value="r.id">{{ r.name }} · {{ r.kind_name }}</option></select></label>
          <label v-if="askedNow" class="chk"><input v-model="reprice" type="checkbox" data-testid="desk-reprice" /> {{ t('bk.dk.asked_now') }}</label>
          <div v-if="askedNow && !reprice" class="muted small">{{ t('bk.dk.not_asked') }}</div>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="busy || !startStaff" data-testid="desk-start-go" @click="start">{{ t('bk.dk.start_go', { name: staffById.get(startStaff)?.name ?? '' }) }}</button></div>
      </div>
    </div>

    <div v-if="skipping" class="sheet-mask" @click.self="skipping = null">
      <div class="sheet" data-testid="desk-skip-sheet">
        <div class="sheet-head row between"><h2>{{ t('bk.dk.skip_title', { name: staffById.get(skipping.staff)?.name ?? '' }) }}</h2><button class="btn link" @click="skipping = null">✕</button></div>
        <div class="sheet-body grid">
          <div class="chips"><button v-for="r in REASONS" :key="r" class="btn small" :class="{ primary: reason === t('bk.dk.reason.' + r) }" @click="reason = t('bk.dk.reason.' + r)">{{ t('bk.dk.reason.' + r) }}</button></div>
          <input v-model="reason" maxlength="60" :placeholder="t('bk.dk.reason_ph')" data-testid="desk-skip-reason" />
          <div class="muted small">{{ t('bk.dk.skip_hint') }}</div>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="busy || !reason.trim()" data-testid="desk-skip-go" @click="skip">{{ t('bk.dk.skip') }}</button></div>
      </div>
    </div>

    <div v-if="breaking" class="sheet-mask" @click.self="breaking = null">
      <div class="sheet" data-testid="desk-break-sheet">
        <div class="sheet-head row between"><h2>{{ t('bk.dk.break_title', { name: breaking.name }) }}</h2><button class="btn link" @click="breaking = null">✕</button></div>
        <div class="sheet-body chips"><button v-for="n in [15, 30, 45, 60]" :key="n" class="btn" :class="{ primary: breakMin === n }" @click="breakMin = n">{{ t('bk.dk.mins', { n }) }}</button></div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="busy" data-testid="desk-break-go" @click="takeBreak">{{ t('bk.ok') }}</button></div>
      </div>
    </div>

    <div v-if="skips" class="sheet-mask" @click.self="skips = null">
      <div class="sheet" data-testid="desk-skips-sheet">
        <div class="sheet-head row between"><h2>{{ t('bk.dk.skips') }}</h2><button class="btn link" @click="skips = null">✕</button></div>
        <div class="sheet-body">
          <div v-if="!skips.length" class="muted">{{ t('bk.dk.no_skips') }}</div>
          <div v-for="s in skips" :key="s.staff_id" class="sk"><b>{{ s.name }}</b> {{ t('bk.dk.skipped_n', { n: s.count }) }}
            <div class="muted small">{{ Object.entries(s.reasons).map(([r, n]) => `${r} × ${n}`).join('、') }}</div></div>
        </div>
      </div>
    </div>

    <StaffBookSheet v-if="walkin" :desk="desk" mode="walkin" :tz="tz" :currency="desk.store.value?.branch.currency ?? 'PHP'" @close="walkin = false" @done="booked" />
  </div>
</template>

<style scoped>
.dk { display: grid; grid-template-columns: minmax(0, 1.3fr) minmax(0, 1fr) minmax(0, 1fr); gap: 14px; align-items: start; }
.col { display: grid; gap: 10px; align-content: start; }
.col h2 { font-size: 15px; margin: 0; }
.w { border: 1px solid var(--line); border-radius: 10px; padding: 10px; background: #fff; display: grid; gap: 5px; }
.w[data-status="arrived"], .w[data-status="called"] { border-color: #e3c98f; background: #fffaf0; }
.row1 { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.grow { flex: 1; }
.chosen { color: var(--brand); font-weight: 600; }
.alert { background: #fff4cc; color: #7a5a00; border-radius: 6px; padding: 3px 8px; font-size: 13px; }
.sug { font-size: 13px; }
.acts { display: flex; gap: 6px; flex-wrap: wrap; justify-content: flex-end; }
.p { display: flex; gap: 8px; align-items: center; border-bottom: 1px solid var(--line); padding-bottom: 8px; }
.p.off, .p.later { opacity: .6; }
.turn { width: 24px; height: 24px; border-radius: 50%; background: #f3ece2; display: grid; place-items: center; font-weight: 700; font-size: 13px; flex: none; }
.p.free .turn { background: var(--brand); color: #fff; }
.dot { width: 8px; height: 8px; border-radius: 50%; flex: none; }
.pm { flex: 1; display: grid; gap: 2px; min-width: 0; }
.rooms { display: grid; grid-template-columns: repeat(auto-fill, minmax(130px, 1fr)); gap: 8px; }
.r { border: 1px solid var(--line); border-radius: 10px; padding: 8px; display: grid; gap: 4px; background: #fff; }
.r.tidy { background: #fff8e6; }
.r.serving, .r.held { background: #fbf3f1; }
.grid { display: grid; gap: 10px; }
.chips { display: flex; gap: 6px; flex-wrap: wrap; }
.chk { display: flex; gap: 6px; align-items: center; }
.chk input { width: auto; }
.sk { padding: 6px 0; border-bottom: 1px solid var(--line); }
@media (max-width: 1100px) { .dk { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); } }
@media (max-width: 760px) { .dk { grid-template-columns: minmax(0, 1fr); } }
</style>
