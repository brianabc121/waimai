<script setup lang="ts">
// 排班 (docs/BOOKING_DESIGN.md §6, §7.3, docs/SERVICE_DESIGN.md §5.2–5.3):
// each person's week and their own days, the people who serve, their
// levels, the rooms and beds, and the booking rules, on one page of tabs.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { del, get, post, put } from '../../api'
import { money, pick, t, toMinor } from '../../i18n'
import { can, currentRole, reloadUser, sellsHome, session } from '../../session'
import { addDays, parseSpans, spanText, todayIn, type BookingSetup, type ResourceKind, type ServiceStaff, type Span, type StaffLevel, type TimedPlan } from '../../service'
import type { StaffMember } from '../../types'
import FormsEditor from './FormsEditor.vue'
import LicenceForm from './LicenceForm.vue'
import TimedPlanForm from './TimedPlanForm.vue'
import { planLine } from './venue'
import './svcStrings2'
import './homeStrings'
import './classStrings'
import '../../packs'
import '../rota/strings'

const route = useRoute(), router = useRouter()
const TABS = ['week', 'people', 'levels', 'rooms', 'rules', 'forms', 'licences'] as const
type Tab = typeof TABS[number]
const tab = ref<Tab>((TABS as readonly string[]).includes(String(route.query.tab)) ? route.query.tab as Tab : 'week')
watch(tab, v => { void router.replace({ query: { tab: v } }) })
const base = computed(() => `/merchant/branches/${session.branchId}`)
const cur = computed(() => currentRole()?.currency ?? 'PHP')
const m = (v: number) => money(v, cur.value)
const error = ref(''), saved = ref('')
const mayRules = computed(() => can('settings'))

const staff = ref<ServiceStaff[]>([]), levels = ref<StaffLevel[]>([]), kinds = ref<ResourceKind[]>([]), setup = ref<BookingSetup | null>(null)
const accounts = ref<StaffMember[]>([])
async function load() {
  try {
    const [s, l, k, st] = await Promise.all([
      get<{ staff: ServiceStaff[] }>(`${base.value}/service-staff?all=1`), get<{ levels: StaffLevel[] }>(`${base.value}/staff-levels`),
      get<{ kinds: ResourceKind[] }>(`${base.value}/rooms`), get<BookingSetup>(`${base.value}/booking-setup`)])
    staff.value = s.staff; levels.value = l.levels; kinds.value = k.kinds; setup.value = st
    rules.value = { ...st.settings }; serviceFee.value = st.service_fee
  } catch (e) { error.value = (e as Error).message }
  accounts.value = await get<{ staff: StaffMember[] }>(`${base.value}/staff`).then(r => r.staff).catch(() => [])
}
onMounted(load)
function done(msg = t('bk.saved')) { saved.value = msg; error.value = ''; setTimeout(() => { saved.value = '' }, 2500); void load() }
const fail = (e: unknown) => { error.value = (e as Error).message }
const word = computed(() => setup.value?.settings.staff_word || setup.value?.industry?.staff_word || t('bk.staff_word'))

// ---- the week ----
const WD = [1, 2, 3, 4, 5, 6, 0]
const wdName = (d: number) => new Date(Date.UTC(2026, 10, 29 + d)).toLocaleDateString(undefined, { weekday: 'short', timeZone: 'UTC' })
const editing = ref<{ id: number; wd: number; text: string } | null>(null)
function editDay(s: ServiceStaff, wd: number) { editing.value = { id: s.id, wd, text: (s.week[wd] ?? []).map(spanText).join(', ') } }
async function saveDay() {
  const e = editing.value
  if (!e) return
  const spans = parseSpans(e.text)
  if (!spans) { error.value = t('bk.sch.bad_hours'); return }
  const s = staff.value.find(x => x.id === e.id)!
  const week = s.week.map((d, i) => i === e.wd ? spans : d) as Span[][]
  try { await put(`${base.value}/service-staff/${s.id}`, { ...personInput(s), week }); editing.value = null; done() } catch (x) { fail(x) }
}
function copyWeek(s: ServiceStaff, wd: number) {
  const week = s.week.map((d, i) => i === 0 || i === 6 ? d : s.week[wd]) as Span[][]
  void put(`${base.value}/service-staff/${s.id}`, { ...personInput(s), week }).then(() => done()).catch(fail)
}
// one day of a person's own (a day off, other hours)
const own = reactive({ staffId: 0, day: addDays(todayIn(Intl.DateTimeFormat().resolvedOptions().timeZone), 1), text: '', note: '', off: false })
async function saveOwn(clear = false) {
  if (!own.staffId) return
  const hours = clear ? null : own.off ? [] : parseSpans(own.text)
  if (!clear && hours === null) { error.value = t('bk.sch.bad_hours'); return }
  try { await put(`${base.value}/service-staff/${own.staffId}/days/${own.day}`, { hours, note: own.note }); done() } catch (x) { fail(x) }
}

// ---- people ----
const blank = () => ({ id: 0, user_id: null as number | null, name: '', photo: '', level_id: null as number | null, bio: '', tags: [] as string[], gender: '' as '' | 'f' | 'm',
  online: true, color: '#9a3b2e', active: true, tagText: '', certs: [] as string[], certText: '', home_ok: false })
const person = ref<ReturnType<typeof blank> | null>(null)
function personInput(s: ServiceStaff | ReturnType<typeof blank>) {
  return { user_id: s.user_id, name: s.name, photo: s.photo, level_id: s.level_id, bio: s.bio, tags: s.tags, gender: s.gender, online: s.online, color: s.color, active: s.active,
    certs: s.certs ?? [], home_ok: !!s.home_ok && s.user_id != null }
}
function editPerson(s?: ServiceStaff) { person.value = s ? { ...blank(), ...s, tagText: s.tags.join(', '), certText: (s.certs ?? []).join('\n') } : blank() }
async function savePerson() {
  const p = person.value
  if (!p || !p.name.trim()) return
  p.tags = p.tagText.split(/[,，]/).map(x => x.trim()).filter(Boolean)
  p.certs = p.certText.split('\n').map(x => x.trim()).filter(Boolean)
  try {
    if (p.id) await put(`${base.value}/service-staff/${p.id}`, personInput(p))
    else await post(`${base.value}/service-staff`, personInput(p))
    person.value = null; done()
  } catch (x) { fail(x) }
}
async function move(s: ServiceStaff, d: number) {
  const ids = staff.value.filter(x => x.active).map(x => x.id), i = ids.indexOf(s.id), j = i + d
  if (j < 0 || j >= ids.length) return
  ;[ids[i], ids[j]] = [ids[j], ids[i]]
  try { await put(`${base.value}/service-staff-order`, { ids }); done() } catch (x) { fail(x) }
}

// ---- levels ----
const levelRows = ref<StaffLevel[]>([])
watch(levels, l => { levelRows.value = l.map(x => ({ ...x })) }, { immediate: true })
async function saveLevels() {
  try { await put(`${base.value}/staff-levels`, { levels: levelRows.value.filter(l => l.name.trim()).map((l, i) => ({ ...l, sort: i })) }); done() } catch (x) { fail(x) }
}
async function examples(what: 'levels' | 'rooms' | 'services') {
  try { const r = await post<{ added: number }>(`${base.value}/service-examples`, { what }); done(t('bk.sch.added', { n: r.added })) } catch (x) { fail(x) }
}

// ---- rooms ----
const kind = ref<(ResourceKind & { feeText: string }) | null>(null)
function editKind(k?: ResourceKind) {
  kind.value = k ? { ...k, resources: k.resources.map(r => ({ ...r })), feeText: String(k.fee / 100), timed: k.timed ? JSON.parse(JSON.stringify(k.timed)) : null }
    : { id: 0, name: '', name_en: '', capacity: 1, tidy_min: 10, fee: 0, sort: kinds.value.length, resources: [], feeText: '0', timed: null }
}
// a kind of table charged by the time used (台球、KTV、球场, G6)
const NEW_PLAN: TimedPlan = { block_min: 30, price: 0, peak_price: 0, peaks: [], grace_min: 5, min_blocks: 1, label: '', label_en: '' }
function toggleTimed(on: boolean) {
  if (!kind.value) return
  kind.value.timed = on ? JSON.parse(JSON.stringify(NEW_PLAN)) : null
  if (on) { kind.value.feeText = '0'; kind.value.tidy_min = 0; kind.value.resources.forEach(r => { r.fee = null }) }
}
function addRoom() { kind.value?.resources.push({ id: 0, kind_id: kind.value.id, name: '', fee: null, online: true, active: true, color: '', sort: kind.value.resources.length }) }
async function saveKind() {
  const k = kind.value
  if (!k || !k.name.trim()) return
  const body = { ...k, fee: toMinor(k.feeText), resources: k.resources.filter(r => r.name.trim()).map((r, i) => ({ ...r, sort: i })) }
  try {
    if (k.id) await put(`${base.value}/rooms/${k.id}`, body)
    else await post(`${base.value}/rooms`, body)
    kind.value = null; done()
    // the tables page shows once there are tables charged by the time
    if (body.timed) void reloadUser()
  } catch (x) { fail(x) }
}
async function dropKind(k: ResourceKind) {
  if (!confirm(t('bk.sch.drop_kind', { name: k.name }))) return
  try { await del(`${base.value}/rooms/${k.id}`); done() } catch (x) { fail(x) }
}
const roomFee = (k: ResourceKind, fee: number | null) => fee === null ? m(k.fee) : m(fee)

// ---- rules ----
const rules = ref<BookingSetup['settings'] | null>(null), serviceFee = ref(false)
const chosenText = computed({ get: () => rules.value ? String(rules.value.chosen_fee / 100) : '', set: v => { if (rules.value) rules.value.chosen_fee = toMinor(v) } })
async function saveRules() {
  if (!rules.value) return
  try { await put(`${base.value}/booking-setup`, { settings: rules.value, service_fee: serviceFee.value }); done() } catch (x) { fail(x) }
}
const STEPS = [10, 15, 20, 30, 60]
// who gets a guest nobody asked for (轮钟, docs/SERVICE_DESIGN.md §5.7)
const ROTATIONS = ['', 'free_longest', 'fewest_any', 'fixed', 'off']
</script>

<template>
  <div class="ox warm">
    <div class="page ox-page" data-testid="svc-setup">
      <div class="ox-head"><div><h1>{{ t('bk.sch.nav') }}</h1><p class="ox-sub">{{ t('bk.sch.sub', { word }) }}</p></div></div>
      <nav class="ox-tabs">
        <button v-for="x in TABS" :key="x" :class="{ on: tab === x }" :data-testid="'sch-tab-' + x" @click="tab = x">{{ t('bk.sch.tab.' + x, { word }) }}</button>
      </nav>
      <div v-if="error" class="banner bad" @click="error = ''">{{ error }}</div>
      <div v-if="saved" class="banner ok" data-testid="sch-saved">{{ saved }}</div>

      <!-- the week -->
      <template v-if="tab === 'week'">
        <p class="small muted" data-testid="sch-rota-link">{{ t('ro.svc_link') }} <router-link to="/merchant/rota">{{ t('ro.nav') }} ›</router-link></p>
        <div class="ox-panel flush ox-scroll">
          <table class="data week">
            <thead><tr><th>{{ word }}</th><th v-for="d in WD" :key="d">{{ wdName(d) }}</th></tr></thead>
            <tbody>
              <tr v-for="s in staff.filter(x => x.active)" :key="s.id" data-testid="sch-row">
                <td><b>{{ s.name }}</b> <span v-if="s.level_name" class="ox-tag gold">{{ s.level_name }}</span></td>
                <td v-for="d in WD" :key="d">
                  <template v-if="editing?.id === s.id && editing.wd === d">
                    <input v-model="editing.text" class="hrs" placeholder="10:00-19:00" data-testid="sch-hours" @keyup.enter="saveDay" />
                    <div class="mini"><button class="btn small primary" data-testid="sch-hours-save" @click="saveDay">{{ t('bk.ok') }}</button>
                      <button class="btn small link" @click="copyWeek(s, d); editing = null">{{ t('bk.sch.copy_weekdays') }}</button></div>
                  </template>
                  <button v-else class="cell" :class="{ off: !s.week[d]?.length }" data-testid="sch-cell" @click="editDay(s, d)">
                    {{ s.week[d]?.length ? s.week[d].map(spanText).join(' ') : t('bk.day_off') }}</button>
                </td>
              </tr>
              <tr v-if="!staff.length"><td colspan="8" class="ox-empty">{{ t('bk.sch.no_people', { word }) }}</td></tr>
            </tbody>
          </table>
        </div>
        <div class="ox-panel own">
          <h3>{{ t('bk.sch.own') }}</h3>
          <div class="ox-tools">
            <select v-model.number="own.staffId" data-testid="sch-own-staff"><option :value="0">{{ word }}</option><option v-for="s in staff.filter(x => x.active)" :key="s.id" :value="s.id">{{ s.name }}</option></select>
            <input v-model="own.day" type="date" />
            <label><input v-model="own.off" type="checkbox" data-testid="sch-own-off" /> {{ t('bk.day_off') }}</label>
            <input v-if="!own.off" v-model="own.text" placeholder="12:00-20:00" />
            <input v-model="own.note" maxlength="50" :placeholder="t('bk.sch.own_note')" data-testid="sch-own-note" />
            <button class="btn primary" :disabled="!own.staffId" data-testid="sch-own-save" @click="saveOwn()">{{ t('bk.save') }}</button>
            <button class="btn" :disabled="!own.staffId" @click="saveOwn(true)">{{ t('bk.sch.own_clear') }}</button>
          </div>
          <p class="muted small">{{ t('bk.sch.own_hint') }}</p>
        </div>
      </template>

      <!-- people -->
      <template v-if="tab === 'people'">
        <div class="ox-tools"><span class="grow"></span><button class="btn primary" data-testid="sch-add-person" @click="editPerson()">+ {{ t('bk.sch.add_person', { word }) }}</button></div>
        <div class="ox-grid">
          <div v-for="s in staff" :key="s.id" class="ox-card" :class="{ gone: !s.active }" data-testid="sch-person">
            <div class="pr"><i class="av" :style="{ background: s.color || '#9a3b2e' }">{{ s.name.slice(0, 1) }}</i><b>{{ s.name }}</b>
              <span v-if="s.level_name" class="ox-tag gold">{{ s.level_name }}</span><span v-if="s.gender" class="ox-tag">{{ t('bk.gender.' + s.gender) }}</span>
              <span v-if="s.certs?.length" class="ox-tag" :title="s.certs.join('\n')">{{ t('bk.lc.certified') }}</span>
              <span v-if="s.home_ok && sellsHome()" class="ox-tag" data-testid="sch-home-ok">{{ t('hv.s.goes_home') }}</span></div>
            <div class="muted small">{{ s.online ? t('bk.sch.online') : t('bk.sch.desk_only') }}<template v-if="s.user_name"> · {{ t('bk.sch.account', { name: s.user_name }) }}</template><template v-if="!s.active"> · {{ t('bk.sch.left') }}</template></div>
            <div v-if="s.tags.length" class="small">{{ s.tags.join(' · ') }}</div>
            <div class="ox-ops"><button class="op" @click="move(s, -1)">↑</button><button class="op" @click="move(s, 1)">↓</button>
              <button class="op red" data-testid="sch-edit-person" @click="editPerson(s)">{{ t('bk.edit') }}</button></div>
          </div>
        </div>
      </template>

      <!-- levels -->
      <!-- the whole list is sent: not before it is read, or the levels were deleted -->
      <template v-if="tab === 'levels' && setup">
        <div class="ox-panel">
          <p class="muted small">{{ t('bk.sch.levels_hint') }}</p>
          <div v-for="(l, i) in levelRows" :key="i" class="lv"><span class="muted">{{ i + 1 }}</span><input v-model="l.name" :placeholder="t('bk.sch.level_name')" data-testid="sch-level" />
            <input v-model="l.name_en" placeholder="English" /><button class="btn link" @click="levelRows.splice(i, 1)">✕</button></div>
          <div class="ox-acts"><button class="btn" data-testid="sch-level-add" @click="levelRows.push({ id: 0, name: '', name_en: '', sort: levelRows.length })">+ {{ t('bk.sch.add_level') }}</button>
            <button v-if="setup?.industry?.levels.length && !levels.length" class="btn" @click="examples('levels')">{{ t('bk.sch.use_examples', { list: setup.industry.levels.join(' / ') }) }}</button>
            <span class="grow"></span><button class="btn primary" data-testid="sch-levels-save" @click="saveLevels">{{ t('bk.save') }}</button></div>
        </div>
      </template>

      <!-- rooms -->
      <template v-if="tab === 'rooms'">
        <div class="ox-tools"><p class="muted small grow">{{ t('bk.sch.rooms_hint') }}</p>
          <button v-if="setup?.industry?.room_kinds.length && !kinds.length && mayRules" class="btn" @click="examples('rooms')">{{ t('bk.sch.use_examples', { list: setup.industry.room_kinds.join(' / ') }) }}</button>
          <button v-if="mayRules" class="btn primary" data-testid="sch-add-kind" @click="editKind()">+ {{ t('bk.sch.add_kind') }}</button></div>
        <div class="ox-grid">
          <div v-for="k in kinds" :key="k.id" class="ox-card" data-testid="sch-kind">
            <b>{{ pick(k.name, k.name_en) }}</b>
            <div v-if="k.timed" class="muted small" data-testid="sch-kind-timed">{{ planLine(k.timed, cur) }}</div>
            <div v-else class="muted small">{{ t('bk.sch.kind_line', { cap: k.capacity, tidy: k.tidy_min, fee: m(k.fee) }) }}</div>
            <div class="small">{{ k.resources.map(r => r.name + (r.fee !== null ? ' ' + roomFee(k, r.fee) : '') + (r.online ? '' : ' (' + t('bk.sch.desk_only') + ')') + (r.active ? '' : ' (' + t('bk.sch.paused') + ')')).join(' · ') }}</div>
            <div v-if="mayRules" class="ox-ops"><button class="op red" @click="editKind(k)">{{ t('bk.edit') }}</button><button class="op bad" @click="dropKind(k)">{{ t('bk.remove') }}</button></div>
          </div>
        </div>
      </template>

      <!-- the questions about guests, pets and cars -->
      <FormsEditor v-if="tab === 'forms'" :base="base" :may="mayRules" @saved="done()" />
      <!-- licences -->
      <LicenceForm v-if="tab === 'licences'" :base="base" :may="mayRules" />

      <!-- rules -->
      <template v-if="tab === 'rules' && rules">
        <div class="ox-panel rules" data-testid="sch-rules">
          <label class="chk"><input v-model="rules.confirm" type="checkbox" data-testid="sch-confirm" /> {{ t('bk.r.confirm') }}</label>
          <label>{{ t('bk.r.slot') }}<select v-model.number="rules.slot_min"><option v-for="x in STEPS" :key="x" :value="x">{{ t('bk.minutes', { n: x }) }}</option></select></label>
          <label>{{ t('bk.r.lead') }}<input v-model.number="rules.lead_min" type="number" min="0" /></label>
          <label>{{ t('bk.r.ahead') }}<input v-model.number="rules.ahead_days" type="number" min="1" max="180" /></label>
          <label>{{ t('bk.r.change') }}<input v-model.number="rules.change_min" type="number" min="0" /></label>
          <label>{{ t('bk.r.max_future') }}<input v-model.number="rules.max_future" type="number" min="1" max="20" /></label>
          <label>{{ t('bk.r.no_shows') }}<input v-model.number="rules.no_shows" type="number" min="1" max="10" /></label>
          <label>{{ t('bk.r.word') }}<input v-model="rules.staff_word" :placeholder="setup?.industry?.staff_word" maxlength="10" /></label>
          <label>{{ t('bk.r.chosen_fee') }}<input v-model="chosenText" inputmode="decimal" data-testid="sch-chosen-fee" /></label>
          <label class="chk"><input v-model="rules.gender_pick" type="checkbox" /> {{ t('bk.r.gender') }}</label>
          <label class="chk"><input v-model="rules.room_pick" type="checkbox" /> {{ t('bk.r.room') }}</label>
          <label class="chk"><input v-model="rules.remind_off" type="checkbox" /> {{ t('bk.r.remind_off') }}</label>
          <label :title="t('bk.cb.hint')">{{ t('bk.cb.title') }} · {{ t('bk.cb.weeks') }}<input v-model.number="rules.comeback_weeks" type="number" min="0" max="52" data-testid="sch-comeback" /></label>
          <label class="chk"><input v-model="serviceFee" type="checkbox" /> {{ t('bk.r.service_fee') }}</label>
          <label>{{ t('bk.dk.rule') }}<select v-model="rules.rotation" data-testid="sch-rotation">
            <option v-for="x in ROTATIONS" :key="x" :value="x">{{ x ? t('bk.dk.rot.' + x) : t('bk.dk.rot_default') }}</option></select></label>
          <label class="chk"><input v-model="rules.chosen_counts" type="checkbox" /> {{ t('bk.dk.chosen_counts') }}</label>
          <label class="chk"><input v-model="rules.minors_parent" type="checkbox" data-testid="sch-minors" /> {{ t('bk.r.minors') }}</label>
          <label>{{ t('bk.r.expired_card') }}<select v-model="rules.expired_card"><option value="">{{ t('bk.r.expired_tell') }}</option><option value="block">{{ t('bk.r.expired_block') }}</option></select></label>
          <template v-if="sellsHome()">
            <label>{{ t('hv.s.trip') }}<input v-model.number="rules.home_trip" type="number" min="0" max="240" data-testid="sch-home-trip" /></label>
            <label>{{ t('hv.s.lead') }}<input v-model.number="rules.home_lead_min" type="number" min="0" data-testid="sch-home-lead" /></label>
          </template>
          <template v-if="currentRole()?.classes">
            <label :title="t('cl.s.wait_hint')">{{ t('cl.s.wait') }}<input v-model.number="rules.class_wait_min" type="number" min="0" max="10080" data-testid="sch-class-wait" /></label>
            <label :title="t('cl.s.late_hint')">{{ t('cl.s.late') }}<input v-model.number="rules.class_late_min" type="number" min="0" max="10080" data-testid="sch-class-late" /></label>
            <label class="chk wide" :title="t('cl.s.deduct_hint')"><input v-model="rules.class_deduct" type="checkbox" data-testid="sch-class-deduct" /> {{ t('cl.s.deduct') }}</label>
          </template>
          <label v-if="kinds.some(k => k.timed)">{{ t('vn.late') }}<select v-model="rules.timed_late" data-testid="sch-timed-late"><option value="">{{ t('vn.late_booked') }}</option><option value="arrival">{{ t('vn.late_arrival') }}</option></select></label>
          <label class="wide">{{ t('bk.r.notice') }}<textarea v-model="rules.notice" rows="3" maxlength="500" :placeholder="t('bk.r.notice_ph')"></textarea></label>
          <div class="wide ox-acts"><span class="grow"></span><button class="btn primary" :disabled="!mayRules" data-testid="sch-rules-save" @click="saveRules">{{ t('bk.save') }}</button></div>
        </div>
      </template>
    </div>

    <div v-if="person" class="sheet-mask" @click.self="person = null">
      <div class="sheet" data-testid="sch-person-sheet">
        <div class="sheet-head row between"><h2>{{ person.id ? person.name : t('bk.sch.add_person', { word }) }}</h2><button class="btn link" @click="person = null">✕</button></div>
        <div class="form">
          <label>{{ t('bk.name') }}<input v-model="person.name" maxlength="30" data-testid="sch-person-name" /></label>
          <label>{{ t('bk.sch.level') }}<select v-model="person.level_id"><option :value="null">—</option><option v-for="l in levels" :key="l.id" :value="l.id">{{ pick(l.name, l.name_en) }}</option></select></label>
          <label>{{ t('bk.sch.gender') }}<select v-model="person.gender"><option value="">—</option><option value="f">{{ t('bk.gender.f') }}</option><option value="m">{{ t('bk.gender.m') }}</option></select></label>
          <label>{{ t('bk.sch.account_pick') }}<select v-model="person.user_id"><option :value="null">{{ t('bk.sch.no_account') }}</option>
            <option v-for="a in accounts" :key="a.id" :value="a.id">{{ a.display_name }} ({{ a.username }})</option></select></label>
          <label>{{ t('bk.sch.tags') }}<input v-model="person.tagText" :placeholder="t('bk.sch.tags_ph')" /></label>
          <label>{{ t('bk.sch.bio') }}<textarea v-model="person.bio" rows="2" maxlength="300"></textarea></label>
          <label>{{ t('bk.lc.certs') }}<textarea v-model="person.certText" rows="2" maxlength="300" :placeholder="t('bk.lc.certs_ph')" data-testid="sch-person-certs"></textarea></label>
          <label>{{ t('bk.sch.color') }}<input v-model="person.color" type="color" /></label>
          <label class="chk"><input v-model="person.online" type="checkbox" /> {{ t('bk.sch.online_hint') }}</label>
          <label v-if="sellsHome()" class="chk" :title="t('hv.s.home_ok_hint')"><input v-model="person.home_ok" type="checkbox" :disabled="person.user_id == null" data-testid="sch-person-home" />
            {{ t('hv.s.home_ok') }}<small v-if="person.user_id == null" class="muted"> {{ t('hv.s.needs_account') }}</small></label>
          <label v-if="person.id" class="chk"><input v-model="person.active" type="checkbox" /> {{ t('bk.sch.active') }}</label>
        </div>
        <button class="btn primary block" :disabled="!person.name.trim()" data-testid="sch-person-save" @click="savePerson">{{ t('bk.save') }}</button>
      </div>
    </div>

    <div v-if="kind" class="sheet-mask" @click.self="kind = null">
      <div class="sheet" data-testid="sch-kind-sheet">
        <div class="sheet-head row between"><h2>{{ kind.id ? kind.name : t('bk.sch.add_kind') }}</h2><button class="btn link" @click="kind = null">✕</button></div>
        <div class="form">
          <label>{{ t('bk.sch.kind_name') }}<input v-model="kind.name" data-testid="sch-kind-name" /></label>
          <label>English<input v-model="kind.name_en" /></label>
          <label>{{ t('bk.sch.capacity') }}<input v-model.number="kind.capacity" type="number" min="1" max="9" /></label>
          <label>{{ t('bk.sch.tidy') }}<input v-model.number="kind.tidy_min" type="number" min="0" max="120" /></label>
          <label class="chk"><input :checked="!!kind.timed" type="checkbox" data-testid="sch-kind-timed-on" @change="toggleTimed(($event.target as HTMLInputElement).checked)" /> {{ t('vn.timed_on') }}</label>
          <label v-if="!kind.timed">{{ t('bk.sch.fee') }}<input v-model="kind.feeText" inputmode="decimal" data-testid="sch-kind-fee" /></label>
        </div>
        <TimedPlanForm v-if="kind.timed" :plan="kind.timed" :currency="cur" />
        <h3>{{ t('bk.sch.rooms') }}</h3>
        <div v-for="(r, i) in kind.resources" :key="i" class="room">
          <input v-model="r.name" :placeholder="t('bk.sch.room_name')" data-testid="sch-room-name" />
          <input v-if="!kind.timed" :value="r.fee === null ? '' : r.fee / 100" :placeholder="t('bk.sch.room_fee')" inputmode="decimal" @input="r.fee = ($event.target as HTMLInputElement).value === '' ? null : toMinor(($event.target as HTMLInputElement).value)" />
          <span v-else></span>
          <label class="small"><input v-model="r.online" type="checkbox" /> {{ t('bk.sch.online_short') }}</label>
          <label class="small"><input v-model="r.active" type="checkbox" /> {{ t('bk.sch.in_use') }}</label>
        </div>
        <button class="btn" data-testid="sch-room-add" @click="addRoom">+ {{ t('bk.sch.add_room') }}</button>
        <button class="btn primary block" :disabled="!kind.name.trim()" data-testid="sch-kind-save" @click="saveKind">{{ t('bk.save') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.week td { vertical-align: top; }
.cell { border: 0; background: #fbf4ea; border-radius: 6px; padding: 6px 8px; font: inherit; font-size: 13px; cursor: pointer; width: 100%; text-align: start; }
.cell.off { background: repeating-linear-gradient(45deg, #f4efe6 0 6px, #ece4d6 6px 8px); color: var(--muted); }
.hrs { width: 130px; }
.mini { display: flex; gap: 4px; margin-top: 4px; }
.own h3 { margin-top: 0; }
.pr { display: flex; gap: 8px; align-items: center; }
.av { width: 30px; height: 30px; border-radius: 50%; color: #fff; font-style: normal; display: grid; place-items: center; font-weight: 700; flex: none; }
.gone { opacity: .55; }
.lv { display: grid; grid-template-columns: 24px 1fr 1fr auto; gap: 8px; align-items: center; margin-bottom: 8px; }
.grow { flex: 1; }
.rules { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 12px 18px; }
.rules label { display: grid; gap: 4px; font-size: 14px; }
.rules .chk, .form .chk { display: flex; gap: 8px; align-items: center; }
.rules .wide { grid-column: 1 / -1; }
.form { display: grid; gap: 10px; margin-bottom: 12px; }
.form label { display: grid; gap: 4px; }
.room { display: grid; grid-template-columns: 1fr 110px auto auto; gap: 6px; align-items: center; margin-bottom: 6px; }
</style>
