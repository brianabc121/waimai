<script setup lang="ts">
import { featureOff, featureOn } from '../features'
import { computed, onMounted, reactive, ref } from 'vue'
import { ApiError, del, get, patch, post, put } from '../api'
import { brandsHere, multiBrand } from '../brands'
import { money, pick, t, toMinor } from '../i18n'
import { shopPhone } from '../phoneText'
import { can, currentRole, isOwner, sellsParcel, session, storeCountry } from '../session'
import { isPhoneCheck, phoneApiText } from '../phoneMsg'
import PhoneInput from './PhoneInput.vue'
import '../perms'
import type { Post, StaffMember, Station } from '../types'
import '../officeStrings'
import StaffTabs from './staff/StaffTabs.vue'
import StaffFile from './request/StaffFile.vue'
import './work/strings'
import type { ParcelPoint, ParcelWarehouse } from '../parcel'
import './parcel/parcelTools'
import type { PostName } from '../checklist'
import './checklist/strings'
import './request/strings'
import './request/moneyStrings'
import '../requests'
import '../stock'
import '../stockReceive'
import { STAFF_ACTS } from '../stockActs'
import { hqError } from '../hq'
import './loginStrings'
import './twoStepStrings'

const bid = session.branchId!
const staff = ref<StaffMember[]>([])
const stations = ref<Station[]>([])
const error = ref('')
const notice = ref('')
const q = ref('')
// Filter: 'all', 'packing', 'rider', 'office', 'off', or a station id.
const filter = ref<string | number>('all')
const myRole = computed(() => currentRole()?.role ?? '')

// a parcel store's warehouses and pickup points, to keep a post to one (合作仓账号)
const warehouses = ref<ParcelWarehouse[]>([]), points = ref<ParcelPoint[]>([])
// the store's other posts (保洁、前台…): no tasks, only daily checklists (docs/CHECKLIST_DESIGN.md §5.3)
const customs = ref<PostName[]>([])
async function load() {
  const [a, b, c] = await Promise.all([get<{ staff: StaffMember[] }>(`/merchant/branches/${bid}/staff`), get<{ stations: Station[] }>(`/merchant/branches/${bid}/stations`),
    get<{ posts: PostName[] }>(`/merchant/branches/${bid}/post-names`).catch(() => ({ posts: [] }))])
  staff.value = a.staff; stations.value = b.stations.filter(s => s.active); customs.value = c.posts
  if (sellsParcel() && !warehouses.value.length) {
    const [w, p] = await Promise.all([get<{ warehouses: ParcelWarehouse[] }>(`/merchant/branches/${bid}/parcel/warehouses`).catch(() => ({ warehouses: [] })),
      get<{ points: ParcelPoint[] }>(`/merchant/branches/${bid}/parcel/points`).catch(() => ({ points: [] }))])
    warehouses.value = w.warehouses; points.value = p.points
  }
}
onMounted(() => load().catch(e => (error.value = (e as Error).message)))

// the person's number, checked as the server does (PhoneInput)
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null)
const errText = (e: unknown) => {
  const code = e instanceof ApiError ? e.code : ''
  if (e instanceof ApiError && isPhoneCheck(code)) { phoneBox.value?.showError(code, e.details); return phoneApiText(e, 'contact', storeCountry()) }
  // one's own password is changed with the one had now, counted like a sign-in
  if (code === 'BAD_PASSWORD') return t('lg.bad_password')
  if (code === 'ACCOUNT_LOCKED') return t('ts.locked')
  const k = 'st.e.' + code
  return t(k) !== k ? t(k) : hqError(e)
}
const has = (m: StaffMember, kind: Post['kind'], station?: number) => m.posts.some(p => p.kind === kind && (station === undefined || p.station_id === station))
const hasCustom = (m: StaffMember, id: number) => m.posts.some(p => p.kind === 'custom' && p.custom_post_id === id)
const customCount = (id: number) => active.value.filter(m => hasCustom(m, id)).length
const active = computed(() => staff.value.filter(m => m.active))
const counts = computed(() => ({
  all: staff.value.length, packing: active.value.filter(m => has(m, 'packing')).length, rider: active.value.filter(m => has(m, 'rider')).length,
  office: active.value.filter(m => m.role !== 'staff').length, off: staff.value.length - active.value.length,
}))
const stationCount = (id: number) => active.value.filter(m => has(m, 'station', id)).length
const unstaffed = computed(() => stations.value.filter(s => stationCount(s.id) === 0))
const shown = computed(() => {
  const k = q.value.trim().toLowerCase(), f = filter.value
  return staff.value.filter(m => {
    if (k && !(m.display_name + ' ' + m.username + ' ' + m.phone).toLowerCase().includes(k)) return false
    if (f === 'all') return true
    if (f === 'off') return !m.active
    if (!m.active) return false
    if (f === 'office') return m.role !== 'staff'
    if (typeof f === 'string' && f.startsWith('custom:')) return hasCustom(m, Number(f.slice(7)))
    return typeof f === 'number' ? has(m, 'station', f) : has(m, f as Post['kind'])
  })
})
const postName = (p: Post) => p.kind === 'station' ? pick(p.station_name ?? '', p.station_name_en ?? '') : p.kind === 'packing' ? t('wk.packing') : p.kind === 'custom' ? p.custom_name ?? ''
  : p.kind === 'warehouse' || p.kind === 'pickup_point' ? [t('jy.post.' + p.kind), p.warehouse_name || p.point_name, p.partner ? t('jy.sp.partner_tag') : '']
    .filter(Boolean).join(' · ') : t('rider')
const nowText = (m: StaffMember) => {
  if (!m.active) return t('st.disabled')
  const parts = []
  if (m.open_tasks) parts.push(t('st.now.tasks', { n: m.open_tasks }))
  if (m.active_deliveries) parts.push(t('st.now.deliveries', { n: m.active_deliveries }))
  // Everyone clocks on now, not only riders. Someone with back-office access
  // and no post is not expected to.
  const clocks = m.posts.length > 0 || m.on_duty
  return (clocks ? t(m.on_duty ? 'st.now.on_duty' : 'st.now.off_duty') + ' · ' : '') + (parts.join(' / ') || t('st.now.idle'))
}
const colors = ['#a02c20', '#2556a8', '#2f7a2a', '#8a5a00', '#c8641e', '#0e7490', '#7b3f8c']
const busy = (m: StaffMember) => m.open_tasks > 0 || m.active_deliveries > 0 || m.on_duty
// Owners and managers are managed by owners only (docs/STAFF_ACCESS_DESIGN.md §6.3).
const editable = (m: StaffMember) => !['owner', 'manager'].includes(m.role) || myRole.value === 'owner' || m.id === session.user?.id

// a person's file (docs/STAFF_REQUEST_DESIGN.md §8.5), for who reads any part of it
const mayFile = computed(() => isOwner() || can('request.approve') || can('discipline.manage') || can('staff.money'))
const fileOf = ref<number | null>(null)

// ---- drawer ----
const f = reactive({ open: false, id: 0, username: '', display_name: '', phone: '', password: '', role: 'staff', stations: [] as number[], customs: [] as number[], packing: false, rider: false, warehouse: false, pickup_point: false,
  wh: 0, pt: 0, partner: false, active: true, error: '', busy: false, pw: false, newPw: '', curPw: '', brands: [] as number[], hired: '', acts: [] as string[], pays: false, payLimit: '' })
const postOf = (m: StaffMember | null, kind: Post['kind']) => m?.posts.find(p => p.kind === kind)
function edit(m: StaffMember | null) {
  Object.assign(f, { open: true, id: m?.id ?? 0, username: m?.username ?? '', display_name: m?.display_name ?? '', phone: m?.phone ?? '', password: '',
    role: m?.role ?? 'staff', stations: m ? m.posts.filter(p => p.kind === 'station').map(p => p.station_id!) : [],
    customs: m ? m.posts.filter(p => p.kind === 'custom').map(p => p.custom_post_id!) : [], packing: !!m && has(m, 'packing'), rider: !!m && has(m, 'rider'),
    warehouse: !!m && has(m, 'warehouse'), pickup_point: !!m && has(m, 'pickup_point'),
    wh: postOf(m, 'warehouse')?.warehouse_id ?? 0, pt: postOf(m, 'pickup_point')?.point_id ?? 0,
    partner: !!(postOf(m, 'warehouse')?.partner || postOf(m, 'pickup_point')?.partner),
    active: m?.active ?? true, error: '', busy: false, pw: false, newPw: '', curPw: '', brands: m?.brand_ids ? [...m.brand_ids] : [], hired: m?.hired_on ?? '',
    acts: [...(m?.stock_acts ?? [])], pays: !!m?.stock_pay_limit, payLimit: m?.stock_pay_limit ? String(m.stock_pay_limit / 100) : '2000' })
  notice.value = ''
  void loadPerms()
}
const self = computed(() => f.id === session.user?.id)
// Stations offered in the form: the active ones, plus a disabled one the person still holds.
const formStations = computed(() => {
  const held = staff.value.find(m => m.id === f.id)?.posts.filter(p => p.kind === 'station' && !stations.value.some(s => s.id === p.station_id)) ?? []
  return [...stations.value.map(s => ({ id: s.id, name: pick(s.name, s.name_en) })), ...held.map(p => ({ id: p.station_id!, name: postName(p) }))]
})
// Brands they work on (docs/MULTI_BRAND_DESIGN.md §10); none ticked = all.
// Only the owner sets them (docs/CODE_REVIEW_FIX_PLAN.md H03); nobody sets their own.
const showBrands = computed(() => multiBrand() && isOwner() && f.role !== 'owner' && !self.value)
const toggleBrand = (id: number) => { const i = f.brands.indexOf(id); i < 0 ? f.brands.push(id) : f.brands.splice(i, 1) }
const brandNames = (m: StaffMember) => m.brand_ids ? brandsHere().filter(b => m.brand_ids!.includes(b.id)).map(b => b.name).join('、') : ''
const toggleStation = (id: number) => { const i = f.stations.indexOf(id); i < 0 ? f.stations.push(id) : f.stations.splice(i, 1) }
const toggleCustom = (id: number) => { const i = f.customs.indexOf(id); i < 0 ? f.customs.push(id) : f.customs.splice(i, 1) }
// a new other post, named right here and ticked for this person
const newCustom = ref('')
const addingCustom = ref(false)
const mayName = computed(() => can('staff.manage') || can('checklist.manage'))
async function addCustom() {
  const name = newCustom.value.trim()
  if (!name) return
  try {
    const r = await post<{ posts: PostName[] }>(`/merchant/branches/${bid}/post-names`, { name })
    customs.value = r.posts
    const made = r.posts.find(p => p.name === name)
    if (made && !f.customs.includes(made.id)) f.customs.push(made.id)
    newCustom.value = ''; addingCustom.value = false
  } catch (e) { f.error = errText(e) }
}
const roles = computed(() => myRole.value === 'owner' || self.value ? ['staff', 'cashier', 'manager', 'owner'] : ['staff', 'cashier'])
const roleHint = (r: string) => r === 'staff' ? t('rp.role.staff_hint') : r === 'owner' ? t('rp.role.owner_hint') : r === 'manager' ? t('rp.manager_only_owner') : t('rp.role.cashier_hint')

// What the chosen role can do in this store, for the owner (who sees the table).
interface PermTable { catalog: { code: string }[]; cashier: string[]; manager: string[] }
const permTable = ref<PermTable | null>(null)
async function loadPerms() { if (isOwner() && !permTable.value) permTable.value = await get<PermTable>(`/merchant/branches/${bid}/role-perms`).catch(() => null) }
const summary = computed(() => {
  const tb = permTable.value
  if (!tb || (f.role !== 'cashier' && f.role !== 'manager')) return null
  const mine = f.role === 'cashier' ? tb.cashier : tb.manager
  return { yes: tb.catalog.filter(c => mine.includes(c.code)).map(c => t('rp.p.' + c.code)), no: tb.catalog.filter(c => !mine.includes(c.code)).map(c => t('rp.p.' + c.code)) }
})

async function act(fn: () => Promise<unknown>, done = t('st.saved')) {
  f.error = ''; f.busy = true
  try { await fn(); await load(); f.open = false; notice.value = done } catch (e) { f.error = errText(e) }
  f.busy = false
}
// a tick of the stock (Q15), kept in their order
function toggleAct(a: string) {
  f.acts = f.acts.includes(a) ? f.acts.filter(x => x !== a) : STAFF_ACTS.filter(x => x === a || f.acts.includes(x))
}
function save() {
  if (f.phone && phoneBox.value && !phoneBox.value.check()) return
  const posts = [...f.stations.map(id => ({ kind: 'station', station_id: id })), ...(f.packing ? [{ kind: 'packing' }] : []), ...(f.rider ? [{ kind: 'rider' }] : []),
    ...f.customs.map(id => ({ kind: 'custom', custom_post_id: id })),
    ...(f.warehouse ? [{ kind: 'warehouse', warehouse_id: f.wh || null, partner: f.partner }] : []),
    ...(f.pickup_point ? [{ kind: 'pickup_point', point_id: f.pt || null, partner: f.partner }] : [])]
  const body: Record<string, unknown> = { username: f.username, display_name: f.display_name, phone: f.phone, posts }
  if (!self.value) body.role = f.role
  return act(async () => {
    let id = f.id
    // what a workbench person may do with the stock (docs/INVENTORY_FORM_DESIGN.md §12, Q15)
    const acts = f.role === 'staff' ? f.acts : []
    // paying cash suppliers from the drawer goes with 收货; the owner hands it out (docs/INVENTORY_FORM_DESIGN.md §6)
    const pays = isOwner() && acts.includes('receive') ? { stock_pay_limit: f.pays ? toMinor(f.payLimit) : 0 } : {}
    if (id) await patch(`/merchant/branches/${bid}/staff/${id}`, { ...body, hired_on: f.hired, stock_acts: acts, ...pays })
    else {
      id = (await post<{ id: number }>(`/merchant/branches/${bid}/staff`, { ...body, role: f.role, password: f.password })).id
      // the account is there now: saving again after a failure below puts it
      // right and does not open it a second time (review 5b80f72 F03-12)
      f.id = id
      if (f.hired || acts.length) await patch(`/merchant/branches/${bid}/staff/${id}`, { hired_on: f.hired, stock_acts: acts, ...pays })
    }
    // the brands are only sent when the form showed them: a form without them must not lift a limit
    if (!showBrands.value) return
    const was = staff.value.find(m => m.id === id)?.brand_ids ?? []
    if ([...was].sort().join() !== [...f.brands].sort().join()) await put(`/merchant/branches/${bid}/staff/${id}/brands`, { brand_ids: f.brands })
  })
}
const setActive = (id: number, on: boolean) => act(() => patch(`/merchant/branches/${bid}/staff/${id}`, { active: on }))
const restore = async (m: StaffMember) => { f.id = m.id; await setActive(m.id, true); if (f.error) { error.value = f.error } }
// money still between the store and the person (docs/STAFF_REQUEST_DESIGN.md
// §7.7): said again, it is written down as their leaving, "离职未结"
function remove() {
  if (!confirm(t('st.delete_confirm', { name: f.display_name }))) return
  const url = `/merchant/branches/${bid}/staff/${f.id}`
  void act(async () => {
    try { await del(url) } catch (e) {
      if (!(e instanceof ApiError) || e.code !== 'STAFF_UNSETTLED' || !confirm(t('jc.z.remove_confirm', { name: f.display_name, due: unsettledText(e) }))) throw e
      await del(url + '?unsettled=1')
    }
  })
}
const unsettledText = (e: ApiError) => {
  const d = e.details as { due?: number; currency?: string } | undefined
  return !d?.due ? '' : d.due < 0 ? t('rq.rs.owes', { n: money(-d.due, d.currency) }) : t('rq.rs.owed', { n: money(d.due, d.currency) })
}
// one's own: with the password one has now; the other devices are signed out, this one stays
const resetPw = () => act(() => post(`/merchant/branches/${bid}/staff/${f.id}/password`,
  self.value ? { password: f.newPw, current: f.curPw } : { password: f.newPw }), t(self.value ? 'st.own_pw_done' : 'st.pw_done'))
</script>

<template>
  <div class="ox warm">
  <div class="page staffpage">
    <StaffTabs><button data-help="staff-new" class="btn primary" data-testid="staff-new" @click="edit(null)">＋ {{ t('st.new') }}</button></StaffTabs>
    <div v-if="error" class="banner bad" style="margin-bottom:12px">{{ error }}</div>
    <div v-if="notice" class="banner ok" style="margin-bottom:12px" data-testid="staff-notice">{{ notice }}</div>

    <div class="ox-body">
      <aside class="ox-rail">
        <div class="ox-rail-h">{{ t('st.col.posts') }}<span class="n">{{ t('st.count', { a: active.length, d: counts.off }) }}</span></div>
        <div class="ox-rail-list chips">
          <button class="ox-cat" :class="{ on: filter === 'all' }" @click="filter = 'all'"><span class="nm">{{ t('st.all') }}</span><span class="n">{{ counts.all }}</span></button>
          <button v-for="s in stations" :key="s.id" class="ox-cat" :class="{ on: filter === s.id }" @click="filter = s.id"><span class="nm">{{ pick(s.name, s.name_en) }}</span><span class="n">{{ stationCount(s.id) }}</span></button>
          <button v-if="featureOn('kitchen') || counts.packing" class="ox-cat" :class="{ on: filter === 'packing' }" @click="filter = 'packing'"><span class="nm">{{ t('wk.packing') }}</span><span class="n">{{ counts.packing }}</span></button>
          <button v-if="!featureOff('own_riders') || counts.rider" class="ox-cat" :class="{ on: filter === 'rider' }" data-testid="filter-rider" @click="filter = 'rider'"><span class="nm">{{ t('rider') }}</span><span class="n">{{ counts.rider }}</span></button>
          <button v-for="c in customs" :key="'c' + c.id" class="ox-cat" :class="{ on: filter === 'custom:' + c.id }" :data-custom="c.name" @click="filter = 'custom:' + c.id"><span class="nm">{{ c.name }}</span><span class="n">{{ customCount(c.id) }}</span></button>
          <button class="ox-cat" :class="{ on: filter === 'office' }" @click="filter = 'office'"><span class="nm">{{ t('st.backoffice') }}</span><span class="n">{{ counts.office }}</span></button>
          <button v-if="counts.off" class="ox-cat" :class="{ on: filter === 'off' }" @click="filter = 'off'"><span class="nm">{{ t('st.disabled') }}</span><span class="n">{{ counts.off }}</span></button>
        </div>
        <p class="ox-rail-tip">{{ t('st.hint') }}</p>
      </aside>

      <section class="ox-panel">
        <div class="ox-tools">
          <label class="ox-search"><input v-model="q" type="search" :placeholder="t('st.search')" data-testid="staff-search" /></label>
          <span class="grow"></span>
          <span class="muted small">{{ t('ox.st.shown', { n: shown.length }) }}</span>
        </div>
        <div v-if="unstaffed.length" class="ox-tip" style="margin-bottom:12px" data-testid="unstaffed">{{ t('st.unstaffed', { names: unstaffed.map(s => pick(s.name, s.name_en)).join('、') }) }}</div>
        <div class="ox-scroll">
          <table class="data stafftable">
            <thead><tr><th>{{ t('st.col.staff') }}</th><th>{{ t('phone') }}</th><th>{{ t('st.col.posts') }}</th><th>{{ t('st.col.role') }}</th><th>{{ t('st.col.now') }}</th><th class="right">{{ t('ox.ops') }}</th></tr></thead>
            <tbody>
              <tr v-for="m in shown" :key="m.id" :class="{ off: !m.active }" :data-staff="m.username">
                <td><span class="who"><span class="av" :style="{ background: m.active ? colors[m.id % colors.length] : '#b9aa9a' }">{{ m.display_name.slice(0, 1) }}</span>
                  <span><b class="ox-strong">{{ m.display_name }}</b><span class="muted small uname">{{ m.username }}<template v-if="m.id === session.user?.id"> · {{ t('st.you') }}</template></span></span></span></td>
                <td>{{ shopPhone(m.phone) || '—' }}</td>
                <td data-col="posts">
                  <span v-for="p in m.posts" :key="p.kind + (p.station_id ?? '') + (p.custom_post_id ?? '')" class="post" :class="p.kind">{{ postName(p) }}</span>
                  <span v-if="!m.posts.length" class="post none">{{ t('st.no_posts') }}</span></td>
                <td><span class="rtag" :class="m.role" :data-role="m.role">{{ m.role === 'staff' ? t('st.role.none') : t('role.' + m.role) }}</span>
                  <span v-if="m.via" class="ox-tag" :title="t('ls.via.hint')" data-testid="staff-via">{{ t('ls.via.tag') }}</span>
                  <div v-if="multiBrand() && m.brand_ids" class="muted small" data-testid="staff-brand-names">{{ brandNames(m) }}</div></td>
                <td><span class="ox-pill" :class="!m.active ? 'bad' : busy(m) ? 'ok' : ''">{{ nowText(m) }}</span></td>
                <td class="right"><span class="ox-ops">
                  <button v-if="!m.active && editable(m)" class="op red" @click="restore(m)">{{ t('st.restore') }}</button>
                  <button data-help="staff-edit" v-if="editable(m)" class="op" :class="{ red: m.active }" @click="edit(m)">{{ t('edit') }}</button>
                  <!-- after 编辑, which stays a row's first button -->
                  <button v-if="mayFile && m.role !== 'owner'" class="op" data-testid="staff-file-open" @click="fileOf = m.id">{{ t('jg.file.open') }}</button></span></td>
              </tr>
              <tr v-if="!shown.length"><td colspan="6" class="ox-empty">{{ t('st.empty') }}</td></tr>
            </tbody>
          </table>
        </div>
      </section>
    </div>

    <StaffFile v-if="fileOf" :user-id="fileOf" @close="fileOf = null" />
    <template v-if="f.open">
      <div class="drawer-mask" @click="f.open = false"></div>
      <form class="drawer" data-testid="staff-form" @submit.prevent="save">
        <div class="row between"><h2 style="font-size:18px">{{ f.id ? t('st.edit_title', { name: f.display_name }) : t('st.new_title') }}</h2>
          <button type="button" class="btn link" @click="f.open = false">✕</button></div>
        <div v-if="f.error" class="banner bad" data-testid="staff-error">{{ f.error }}</div>
        <div class="two">
          <label class="field"><span>{{ t('display_name') }}</span><input v-model="f.display_name" name="display_name" required /></label>
          <div class="pfield"><span>{{ t('phone') }}</span><PhoneInput ref="phoneBox" v-model="f.phone" :country="storeCountry()" :label="t('phone')" :input-attrs="{ name: 'phone' }" testid="staff-phone" /></div>
          <label v-if="f.role !== 'owner'" class="field" :title="t('rq.staff.hired_hint')"><span>{{ t('rq.staff.hired') }}</span><input v-model="f.hired" name="hired_on" type="date" data-testid="staff-hired" /></label>
          <label class="field"><span>{{ t('st.username') }}</span><input v-model="f.username" name="username" required autocapitalize="none" /></label>
          <label v-if="!f.id" class="field"><span>{{ t('st.password') }}</span><input v-model="f.password" name="password" type="password" required minlength="8" autocomplete="new-password" /></label>
          <label v-else class="field"><span>{{ t('password') }}</span><button data-help="staff-pw" type="button" class="btn block" @click="f.pw = !f.pw">{{ t('st.reset_pw') }}</button></label>
        </div>
        <div v-if="f.pw" class="row wrap">
          <input v-if="self" v-model="f.curPw" name="current_password" type="password" autocomplete="current-password" :placeholder="t('st.cur_pw')" data-testid="staff-cur-pw" />
          <input v-model="f.newPw" name="new_password" type="password" minlength="8" autocomplete="new-password" :placeholder="t('st.new_pw')" data-testid="staff-new-pw" />
          <button type="button" class="btn primary" :disabled="f.newPw.length < 8 || (self && !f.curPw) || f.busy" data-testid="staff-pw-save" @click="resetPw">{{ t('st.confirm') }}</button>
        </div>

        <!-- the kitchen's posts are 厨房's (§22); one already held stays to be taken off -->
        <div v-if="featureOn('kitchen') || f.stations.length || f.packing" class="grp" data-testid="kitchen-posts">
          <div class="gh"><b>{{ t('st.store_posts') }}</b> <span class="muted small">{{ t('st.store_posts_hint') }}</span></div>
          <div class="muted small">{{ t('st.stations') }}</div>
          <div class="opts">
            <button v-for="s in formStations" :key="s.id" type="button" class="opt" :class="{ on: f.stations.includes(s.id) }" :data-post="'station-' + s.name" @click="toggleStation(s.id)"><i></i>{{ s.name }}</button>
            <span v-if="!formStations.length" class="muted small">{{ t('st.no_stations') }}</span>
          </div>
          <div class="muted small">{{ t('st.other') }}</div>
          <div class="opts"><button type="button" class="opt" :class="{ on: f.packing }" data-post="packing" @click="f.packing = !f.packing"><i></i>{{ t('wk.packing') }}</button></div>
        </div>
        <div class="grp" data-testid="custom-posts">
          <div class="gh"><b>{{ t('dk.post.title') }}</b> <span class="muted small">{{ t('st.custom_hint') }}</span></div>
          <div class="opts">
            <button v-for="c in customs" :key="c.id" type="button" class="opt" :class="{ on: f.customs.includes(c.id) }" :data-post="'custom-' + c.name" @click="toggleCustom(c.id)"><i></i>{{ c.name }}</button>
            <button data-help="staff-post" v-if="mayName && !addingCustom" type="button" class="opt add" data-testid="custom-new" @click="addingCustom = true">＋ {{ t('st.custom_new') }}</button>
            <span v-if="addingCustom" class="row addc"><input v-model="newCustom" maxlength="20" :placeholder="t('dk.post.placeholder')" data-testid="custom-name" @keydown.enter.prevent="addCustom" />
              <button type="button" class="btn small" :disabled="!newCustom.trim()" data-testid="custom-add" @click="addCustom">{{ t('dk.post.add') }}</button></span>
            <span v-if="!customs.length && !mayName" class="muted small">{{ t('st.custom_none') }}</span>
          </div>
        </div>
        <div v-if="sellsParcel() || f.warehouse || f.pickup_point" class="grp" data-testid="parcel-posts">
          <div class="gh"><b>{{ t('jy.posts') }}</b> <span class="muted small">{{ t('jy.posts_hint') }}</span></div>
          <div class="opts">
            <button type="button" class="opt" :class="{ on: f.warehouse }" data-post="warehouse" @click="f.warehouse = !f.warehouse"><i></i>{{ t('jy.post.warehouse') }}</button>
            <button type="button" class="opt" :class="{ on: f.pickup_point }" data-post="pickup_point" @click="f.pickup_point = !f.pickup_point"><i></i>{{ t('jy.post.pickup_point') }}</button>
          </div>
          <template v-if="f.warehouse || f.pickup_point">
            <label v-if="f.warehouse && warehouses.length > 1" class="field"><span>{{ t('jy.sp.wh') }}</span>
              <select v-model.number="f.wh" data-testid="post-warehouse"><option :value="0">{{ t('jy.sp.all_wh') }}</option>
                <option v-for="w in warehouses" :key="w.id" :value="w.id">{{ w.name }}</option></select></label>
            <label v-if="f.pickup_point && points.length > 1" class="field"><span>{{ t('jy.sp.pt') }}</span>
              <select v-model.number="f.pt" data-testid="post-point"><option :value="0">{{ t('jy.sp.all_pt') }}</option>
                <option v-for="p in points" :key="p.id" :value="p.id">{{ p.name }}</option></select></label>
            <label class="pchk"><input v-model="f.partner" type="checkbox" data-testid="post-partner" /> {{ t('jy.sp.partner') }}</label>
            <div class="muted small">{{ t('jy.sp.hint') }}</div>
          </template>
        </div>
        <!-- the store's own riders are 配送's (§22.3); one already held stays to be taken off -->
        <div v-if="!featureOff('own_riders') || f.rider" class="grp" data-testid="rider-posts">
          <div class="gh"><b>{{ t('rider') }}</b> <span class="muted small">{{ t('st.rider_hint') }}</span></div>
          <div class="opts"><button type="button" class="opt" :class="{ on: f.rider }" data-post="rider" @click="f.rider = !f.rider"><i></i>{{ t('rider') }}</button></div>
        </div>
        <div class="grp" :class="{ locked: self }">
          <div class="gh"><b>{{ t('st.col.role') }}</b> <span class="muted small">{{ t('st.role_hint') }}</span></div>
          <div class="opts">
            <button v-for="r in roles" :key="r" type="button" class="opt radio" :class="{ on: f.role === r }" :data-role="r" :title="roleHint(r)" :disabled="self" @click="f.role = r"><i></i>{{ r === 'staff' ? t('st.role.none') : t('role.' + r) }}</button>
          </div>
          <div class="muted small">{{ roleHint(f.role) }}</div>
          <div v-if="summary" class="permsum" data-testid="role-summary">
            <div class="row between"><b>{{ t('rp.can', { role: t('role.' + f.role) }) }}</b>
              <router-link class="small" to="/merchant/staff/roles">{{ t('rp.edit_link') }} ›</router-link></div>
            <div class="y">✓ {{ summary.yes.join('、') }}</div>
            <div v-if="summary.no.length" class="n">✗ {{ summary.no.join('、') }}</div>
          </div>
        </div>

        <div v-if="f.role === 'staff'" class="grp" data-testid="staff-stock">
          <div class="gh"><b>{{ t('kc.sa.title') }}</b> <span class="muted small">{{ t('kc.sa.hint') }}</span>
            <button type="button" class="btn small link" data-testid="staff-stock-all" @click="f.acts = [...STAFF_ACTS]">{{ t('kc.sa.all') }}</button></div>
          <div class="opts"><button v-for="a in STAFF_ACTS" :key="a" type="button" class="opt" :class="{ on: f.acts.includes(a) }" data-testid="staff-stock-act"
              :data-act="a" @click="toggleAct(a)"><i></i>{{ t('kc.sa.' + a) }}</button>
            <button v-if="f.acts.includes('receive') && isOwner()" type="button" class="opt" :class="{ on: f.pays }" data-testid="staff-stock-pay" @click="f.pays = !f.pays"><i></i>{{ t('kc.rv.pay_tick') }}</button></div>
          <small v-if="isOwner() && f.acts.length && !f.acts.includes('receive')" class="muted">{{ t('kc.sa.pay_needs') }}</small>
          <label v-if="f.acts.includes('receive') && f.pays && isOwner()" class="field paylim"><span class="small">{{ t('kc.rv.pay_limit') }}</span>
            <input v-model="f.payLimit" type="number" min="1" step="1" data-testid="staff-stock-pay-limit" />
            <small class="muted">{{ t('kc.rv.pay_tick_hint') }}</small></label>
        </div>

        <div v-if="showBrands" class="grp" data-testid="staff-brands">
          <div class="gh"><b>{{ t('br.staff') }}</b> <span class="muted small">{{ t('br.staff_hint') }}</span></div>
          <div class="opts">
            <button type="button" class="opt radio" :class="{ on: !f.brands.length }" data-brand="all" @click="f.brands = []"><i></i>{{ t('br.staff_all') }}</button>
            <button v-for="b in brandsHere()" :key="b.id" type="button" class="opt" :class="{ on: f.brands.includes(b.id) }" :data-brand="b.id" @click="toggleBrand(b.id)"><i></i>{{ b.name }}</button>
          </div>
        </div>

        <div class="foot">
          <template v-if="f.id && !self">
            <button data-help="staff-off" type="button" class="btn danger" :disabled="f.busy" data-testid="staff-toggle" @click="setActive(f.id, !f.active)">{{ f.active ? t('disable') : t('enable') }}</button>
            <button type="button" class="btn link" style="color:var(--bad)" :disabled="f.busy" data-testid="staff-delete" @click="remove">{{ t('st.delete') }}</button>
          </template>
          <span class="grow"></span>
          <button type="button" class="btn" @click="f.open = false">{{ t('cancel') }}</button>
          <button class="btn primary" :disabled="f.busy" data-testid="staff-save">{{ t('save') }}</button>
        </div>
      </form>
    </template>
  </div>
  </div>
</template>

<style scoped>
.who { display: inline-flex; align-items: center; gap: 10px; }
.who > span:last-child { display: grid; }
.uname { font-weight: 400; }
.pchk { display: flex; gap: 6px; align-items: flex-start; margin: 8px 0 4px; font-size: 13px; } .pchk input { margin-top: 2px; }
.stafftable td { white-space: nowrap; } .stafftable td[data-col=posts] { white-space: normal; }
.stafftable tr.off td { color: var(--muted); }
.av { width: 36px; height: 36px; border-radius: 50%; display: inline-flex; align-items: center; justify-content: center; color: #fff; font-weight: 700; flex: none; }
.post { display: inline-block; padding: 2px 9px; border-radius: 6px; font-size: 12.5px; font-weight: 600; margin: 1px 4px 1px 0; }
.post.station { background: #e7eefb; color: #2556a8; } .post.packing { background: #fbecc8; color: #8a5a00; }
.post.rider { background: var(--pink, var(--brand-soft)); color: var(--brand); } .post.custom { background: #e6f2e2; color: #2f7a2a; }
.opt.add { border-style: dashed; } .addc { gap: 6px; } .addc input { width: 150px; } .post.none { background: #f3ebdf; color: var(--muted); font-weight: 500; }
.drawer-mask { position: fixed; inset: 0; background: rgba(0,0,0,.35); z-index: 40; }
.drawer { position: fixed; top: 0; inset-inline-end: 0; bottom: 0; width: min(460px, 100vw); background: var(--card, #fff); z-index: 41; box-shadow: -8px 0 24px rgba(0,0,0,.15);
  padding: 18px 20px; display: flex; flex-direction: column; gap: 12px; overflow-y: auto; }
.two { display: grid; grid-template-columns: 1fr 1fr; gap: 0 10px; } .two .field { margin-bottom: 8px; }
.grp { border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px 12px; display: grid; gap: 8px; }
.grp .gh b { margin-inline-end: 6px; } .grp.locked { opacity: .55; }
.paylim { margin: 0; } .paylim input { max-width: 160px; }
.opts { display: flex; flex-wrap: wrap; gap: 8px; }
.opt { border: 1.5px solid var(--line); border-radius: 10px; padding: 7px 12px; display: flex; gap: 7px; align-items: center; font-size: 14px; background: #fff; cursor: pointer; }
.opt i { width: 16px; height: 16px; border: 1.5px solid #9ca3af; border-radius: 4px; flex: none; position: relative; } .opt.radio i { border-radius: 50%; }
.opt.on { border-color: var(--brand); background: var(--brand-soft); font-weight: 600; } .opt.on i { background: var(--brand); border-color: var(--brand); }
.opt.on i::after { content: ""; position: absolute; inset-inline-start: 4.5px; top: 1.5px; width: 4px; height: 8px; border: solid #fff; border-width: 0 2px 2px 0; transform: rotate(45deg); }
.permsum { background: #f6f6f4; border-radius: 10px; padding: 10px 12px; font-size: 13px; display: grid; gap: 4px; }
.permsum .y { color: var(--ok); } .permsum .n { color: #8b949e; }
.foot { margin-top: auto; display: flex; gap: 8px; align-items: center; padding-top: 6px; }
</style>
