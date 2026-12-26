<script setup lang="ts">
// The head office's people (docs/CHAIN_DESIGN.md §11.1, Q21, mockup 12):
// everyone of the stores in reach in one list, with the stores they are at
// and their role and posts there; "加到别的店" puts a person into another
// store without a new account, and can take them off the old one (调店);
// "新建员工" makes an account in one store.
import { computed, onMounted, ref } from 'vue'
import { ApiError, get, post } from '../../api'
import { t } from '../../i18n'
import { currentHQ, hqCan, session, storeCountry } from '../../session'
import { isPhoneCheck } from '../../phoneMsg'
import PhoneInput from '../PhoneInput.vue'
import { hqError, mark, markColor } from '../../hq'
import { maskPhone, type HQStaffList, type HQStaffPerson, type HQStaffPlace } from '../../hqStaff'

const hq = computed(() => currentHQ()!)
const data = ref<HQStaffList | null>(null)
const error = ref('')
const notice = ref('')
const mayAdd = computed(() => hqCan('hq.staff') && !session.user?.is_platform_admin)
// a fresh load that works takes an old error away (review 5b80f72 F06-15)
async function load() {
  try { data.value = await get<HQStaffList>(`/hq/${hq.value.merchant_id}/staff`); error.value = '' } catch (e) { error.value = hqError(e) }
}
onMounted(load)

// filters: all / in several stores / with an HQ role, a store, a search
const filter = ref<'all' | 'multi' | 'hq'>('all')
const store = ref(0)
const q = ref('')
const own = (p: HQStaffPerson) => p.where.filter(w => !w.via)
const multi = (p: HQStaffPerson) => p.where.length > 1
const counts = computed(() => {
  const ps = data.value?.people ?? []
  return { all: ps.length, multi: ps.filter(multi).length, hq: ps.filter(p => p.hq_role).length }
})
const shown = computed(() => {
  const s = q.value.trim().toLowerCase()
  return (data.value?.people ?? []).filter(p =>
    (filter.value === 'all' || filter.value === 'multi' && multi(p) || filter.value === 'hq' && !!p.hq_role) &&
    (!store.value || p.where.some(w => w.branch_id === store.value)) &&
    (!s || p.display_name.toLowerCase().includes(s) || p.username.toLowerCase().includes(s) || p.phone.includes(s)))
})
// the head office's rows in one line: "全部 6 家 · 店主", "4 家 · 经理（总部给的）"
function viaLine(p: HQStaffPerson): string {
  const v = p.where.filter(w => w.via)
  if (!v.length) return ''
  const role = t('role.' + v[0].role)
  return v.length === (data.value?.stores.length ?? 0) && (p.hq_role === 'boss' || p.hq_role === 'admin')
    ? t('ls.pp.all_n', { n: v.length, role }) : t('ls.pp.some_n', { n: v.length, role })
}
const postName = (k: string) => t('ls.pp.post.' + k)
const place = (w: HQStaffPlace) => [w.branch_name, t('role.' + w.role), ...w.posts.map(postName)].join(' · ')
const hqLine = (p: HQStaffPerson) => p.hq_role === 'area' && p.hq_groups.length
  ? `${t('ls.role.area')} · ${p.hq_groups.join('、')}` : t('ls.role.' + p.hq_role)

// the drawer: add to a store, maybe moving; or a new person
interface Form { person: HQStaffPerson | null; branch: number; role: 'manager' | 'cashier' | 'staff'; posts: string[]; from: number
  name: string; username: string; password: string; phone: string }
const form = ref<Form | null>(null)
const busy = ref(false)
const formErr = ref('')
function add(p: HQStaffPerson) {
  formErr.value = ''; notice.value = ''
  const there = new Set(p.where.map(w => w.branch_id))
  const first = data.value?.stores.find(s => !there.has(s.id))
  form.value = { person: p, branch: first?.id ?? 0, role: 'cashier', posts: [], from: 0, name: '', username: '', password: '', phone: '' }
}
function fresh() {
  formErr.value = ''; notice.value = ''
  form.value = { person: null, branch: store.value || data.value?.stores[0]?.id || 0, role: 'staff', posts: [], from: 0,
    name: '', username: '', password: '', phone: '' }
}
const targets = computed(() => {
  const p = form.value?.person
  const there = new Set(p?.where.map(w => w.branch_id) ?? [])
  return (data.value?.stores ?? []).filter(s => !there.has(s.id))
})
const storeName = (id: number) => data.value?.stores.find(s => s.id === id)?.name ?? ''
// stores the person may be taken off: their own role there, in reach
const leaving = computed(() => form.value?.person ? own(form.value.person).filter(w => w.reach) : [])
function togglePost(k: string) {
  const f = form.value
  if (!f) return
  f.posts = f.posts.includes(k) ? f.posts.filter(x => x !== k) : [...f.posts, k]
}
const ready = computed(() => {
  const f = form.value
  if (!f?.branch) return false
  return f.person ? true : !!(f.name.trim() && f.username.trim() && f.password.length >= 8)
})
// the new person's number, checked as the server does (PhoneInput)
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null)
async function save() {
  const f = form.value
  if (!f || !ready.value) return
  if (!f.person && f.phone && phoneBox.value && !phoneBox.value.check()) return
  busy.value = true; formErr.value = ''
  try {
    const body: Record<string, unknown> = { branch_id: f.branch, role: f.role, posts: f.posts }
    if (f.person) {
      body.move_from = f.from
      await post(`/hq/${hq.value.merchant_id}/staff/${f.person.user_id}/stores`, body)
    } else {
      body.new = { display_name: f.name.trim(), username: f.username.trim(), password: f.password, phone: f.phone }
      await post(`/hq/${hq.value.merchant_id}/staff`, body)
    }
    const name = f.person?.display_name ?? f.name.trim()
    notice.value = t(f.from ? 'ls.pp.moved' : 'ls.pp.done', { name, store: storeName(f.branch) })
    form.value = null
    await load()
  } catch (e) {
    if (e instanceof ApiError && isPhoneCheck(e.code) && phoneBox.value) phoneBox.value.showError(e.code, e.details)
    else formErr.value = hqError(e)
  }
  busy.value = false
}
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="hq-people">
    <div class="ox-head">
      <div><h1>{{ t('ls.nav.people') }}</h1><p class="ox-sub">{{ t('ls.pp.sub', { n: counts.all }) }}</p></div>
      <div class="ox-acts"><button data-help="hq-people-new" v-if="mayAdd && data?.stores.length" class="btn primary" data-testid="hq-people-new" @click="fresh">＋ {{ t('ls.pp.new') }}</button></div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="hq-people-notice">{{ notice }}</div>
    <div class="ox-tools">
      <div class="ox-chips">
        <button :class="{ on: filter === 'all' }" data-f="all" @click="filter = 'all'">{{ t('ls.pp.f.all') }}<span class="n">{{ counts.all }}</span></button>
        <button :class="{ on: filter === 'multi' }" data-f="multi" @click="filter = 'multi'">{{ t('ls.pp.f.multi') }}<span class="n">{{ counts.multi }}</span></button>
        <button :class="{ on: filter === 'hq' }" data-f="hq" @click="filter = 'hq'">{{ t('ls.pp.f.hq') }}<span class="n">{{ counts.hq }}</span></button>
      </div>
      <select v-model.number="store" data-testid="hq-people-store" :aria-label="t('ls.fn.stores')">
        <option :value="0">{{ t('ls.pp.f.store') }}</option>
        <option v-for="s in data?.stores ?? []" :key="s.id" :value="s.id">{{ s.name }}</option>
      </select>
      <span class="grow"></span>
      <div class="ox-search"><input v-model="q" type="search" :placeholder="t('ls.pp.search')" :aria-label="t('ls.pp.search')" data-testid="hq-people-search" /></div>
    </div>
    <section class="ox-panel flush">
      <div class="ox-scroll">
        <table class="data hq-people" data-testid="hq-people-list">
          <thead><tr><th>{{ t('ls.pp.col.who') }}</th><th>{{ t('ls.pp.col.where') }}</th><th>{{ t('ls.pp.col.hq') }}</th>
            <th class="num">{{ t('ls.pp.col.shifts') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-if="data && !shown.length"><td colspan="5" class="ox-empty">{{ t('ls.pp.none') }}</td></tr>
            <tr v-for="p in shown" :key="p.user_id" :data-user="p.user_id">
              <td><b>{{ p.display_name }}</b><div class="small muted">{{ p.phone ? maskPhone(p.phone) : p.username }}</div></td>
              <td>
                <span v-if="viaLine(p)" class="small hq-via">{{ viaLine(p) }}</span>
                <span v-for="w in own(p)" :key="w.branch_id" class="hq-at" :data-store="w.branch_id"><i :style="{ background: markColor(w.branch_id) }"></i>{{ place(w) }}</span>
                <span v-if="!p.where.length" class="small muted">{{ t('ls.pp.nowhere') }}</span>
              </td>
              <td><span v-if="p.hq_role" class="rtag hqtag" :class="p.hq_role">{{ hqLine(p) }}</span><span v-else class="muted">—</span></td>
              <td class="num">{{ p.shifts ? t('ls.pp.shifts_n', { n: p.shifts }) : '—' }}</td>
              <td class="right"><button v-if="mayAdd && p.user_id !== session.user?.id && p.where.length && p.where.length < (data?.stores.length ?? 0) && p.hq_role !== 'boss'"
                class="btn small" data-testid="hq-people-add" @click="add(p)">{{ t('ls.pp.add') }}</button></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <div v-if="form" class="ckdesk-mask" data-testid="hq-people-form" @click.self="form = null">
      <aside class="ckdesk hq-drawer">
        <div class="row between ckdesk-h"><b>{{ form.person ? t('ls.pp.add') : t('ls.pp.new') }}</b><button class="btn link" :aria-label="t('close')" @click="form = null">×</button></div>
        <form class="stack hq-form" @submit.prevent="save">
          <div v-if="form.person" class="hq-who">
            <span class="mk" :style="{ background: '#8a4b2a' }">{{ mark(form.person.display_name) }}</span>
            <span><b>{{ form.person.display_name }}</b><small class="muted">{{ t('ls.pp.d.now', { where: own(form.person).map(w => `${w.branch_name} · ${t('role.' + w.role)}`).join('、') || viaLine(form.person) }) }}</small></span>
          </div>
          <p v-else class="small muted">{{ t('ls.pp.d.new_hint') }}</p>
          <label class="stack">{{ t('ls.pp.d.store') }}
            <select v-model.number="form.branch" data-testid="hq-people-to">
              <option :value="0" disabled>{{ t('ls.pp.d.pick_store') }}</option>
              <option v-for="s in form.person ? targets : data?.stores ?? []" :key="s.id" :value="s.id">{{ s.name }}{{ s.city ? ' · ' + s.city : '' }}</option>
            </select></label>
          <template v-if="!form.person">
            <label class="stack">{{ t('ls.pp.d.name') }}<input v-model="form.name" required data-testid="hq-people-name" /></label>
            <label class="stack">{{ t('ls.pp.d.username') }}<input v-model="form.username" required autocomplete="off" data-testid="hq-people-username" /></label>
            <label class="stack">{{ t('ls.pp.d.password') }}<input v-model="form.password" type="password" required minlength="8" autocomplete="new-password" data-testid="hq-people-password" /></label>
            <div class="stack">{{ t('ls.pp.d.phone') }}<PhoneInput ref="phoneBox" v-model="form.phone" :country="storeCountry()" :label="t('ls.pp.d.phone')" testid="hq-people-phone" /></div>
          </template>
          <div class="stack">{{ t('ls.pp.d.role') }}
            <label v-for="r in (['manager', 'cashier', 'staff'] as const)" :key="r" class="opt"><input v-model="form.role" type="radio" :value="r" :data-role="r"
              :disabled="r === 'manager' && !data?.managers" />{{ t('ls.pp.d.role.' + r) }}</label>
            <small v-if="!data?.managers" class="muted">{{ t('ls.pp.d.manager_off') }}</small>
          </div>
          <div class="stack">{{ t('ls.pp.d.posts') }}
            <div class="hq-posts">
              <button v-for="k in ['packing', 'rider']" :key="k" type="button" class="hq-post" :class="{ on: form.posts.includes(k) }" :data-post="k" @click="togglePost(k)">{{ postName(k) }}</button>
            </div>
            <small class="muted">{{ t('ls.pp.d.posts_hint') }}</small>
          </div>
          <label v-if="form.person && leaving.length" class="stack">{{ t('ls.pp.d.move_from') }}
            <select v-model.number="form.from" data-testid="hq-people-from">
              <option :value="0">{{ t('ls.pp.d.move_none') }}</option>
              <option v-for="w in leaving" :key="w.branch_id" :value="w.branch_id">{{ t('ls.pp.d.move', { store: w.branch_name }) }}</option>
            </select>
            <small class="muted">{{ t('ls.pp.d.move_hint') }}</small></label>
          <div v-if="form.person && form.branch" class="banner info small">{{ t('ls.pp.d.info', { name: form.person.display_name, store: storeName(form.branch), role: t('role.' + form.role) }) }}</div>
          <p class="small muted">{{ t('ls.pp.d.who_can') }}</p>
          <div v-if="formErr" class="banner bad" data-testid="hq-people-error">{{ formErr }}</div>
          <div class="row between">
            <button type="button" class="btn" @click="form = null">{{ t('cancel') }}</button>
            <button class="btn primary" :disabled="busy || !ready" data-testid="hq-people-save">{{
              form.person ? t(form.from ? 'ls.pp.d.go_move' : 'ls.pp.d.go', { store: storeName(form.branch) }) : t('ls.pp.d.create', { store: storeName(form.branch) }) }}</button>
          </div>
        </form>
      </aside>
    </div>
  </div>
  </div>
</template>

<style>
.hq-people td { vertical-align: middle; }
.hq-at { display: inline-flex; align-items: center; gap: 6px; border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 2px 10px; margin: 2px 6px 2px 0; font-size: 12.5px; white-space: nowrap; }
.hq-at i { width: 7px; height: 7px; border-radius: 50%; display: inline-block; }
.hq-via { display: block; color: #5b4636; margin: 2px 0; }
.hq-who { display: flex; align-items: center; gap: 10px; border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; background: #fff; }
.hq-who > span:last-child { display: grid; gap: 2px; min-width: 0; font-weight: 400; }
.hq-posts { display: flex; flex-wrap: wrap; gap: 6px; }
.hq-post { border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 5px 14px; font: inherit; font-weight: 400; cursor: pointer; }
.hq-post.on { background: #2a1f1a; border-color: #2a1f1a; color: #fff; }
.data .num { text-align: end; white-space: nowrap; }
</style>
