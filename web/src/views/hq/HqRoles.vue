<script setup lang="ts">
// The head office's roles (docs/CHAIN_DESIGN.md §5.1, §11.2, mockup 12
// bottom left): the bosses, the administrators with what the boss ticked,
// the area managers with their groups, finance. Only the boss gives them.
import { computed, onMounted, ref, watch } from 'vue'
import { latest } from '../../retry'
import { ApiError, del, get, post } from '../../api'
import { t } from '../../i18n'
import { shopPhone } from '../../phoneText'
import { currentHQ, session, storeCountry } from '../../session'
import { isPhoneCheck } from '../../phoneMsg'
import PhoneInput from '../PhoneInput.vue'
import { hqError, type HQCandidate, type HQGroup, type HQPerson, type HQRoles } from '../../hq'
import type { HQRoleName } from '../../types'

const hq = computed(() => currentHQ()!)
const boss = computed(() => hq.value.role === 'boss' && !session.user?.is_platform_admin)
const data = ref<HQRoles | null>(null)
const groups = ref<HQGroup[]>([])
const error = ref('')
async function load() {
  try {
    data.value = await get<HQRoles>(`/hq/${hq.value.merchant_id}/roles`)
    groups.value = (await get<{ groups: HQGroup[] }>(`/hq/${hq.value.merchant_id}/stores`)).groups
    error.value = '' // (review 5b80f72 F06-15)
  } catch (e) { error.value = hqError(e) }
}
onMounted(load)
const ROLES: HQRoleName[] = ['boss', 'admin', 'area', 'finance']
const groupName = (id: number) => groups.value.find(g => g.id === id)?.name ?? ''
function reach(p: HQPerson) {
  if (p.role === 'boss' || p.role === 'admin' || p.role === 'finance' && !p.group_ids.length) return t('ls.r.all', { n: p.stores })
  return t('ls.r.groups', { names: p.group_ids.map(groupName).filter(Boolean).join('、'), n: p.stores })
}
function can(p: HQPerson) {
  switch (p.role) {
    case 'boss': return t('ls.r.d.boss')
    case 'area': return t('ls.r.d.area')
    case 'finance': return t('ls.r.d.finance')
  }
  return p.perms.map(x => t('ls.perm.' + x)).join('、') || '—'
}

// the drawer: give or change a role
interface Form { user_id: number; name: string; role: HQRoleName; group_ids: number[]; perms: string[]; fresh: boolean
  username: string; password: string; display_name: string; phone: string }
const form = ref<Form | null>(null)
const busy = ref(false)
const formErr = ref('')
const q = ref('')
const cands = ref<HQCandidate[]>([])
function add() {
  formErr.value = ''; q.value = ''
  form.value = { user_id: 0, name: '', role: 'admin', group_ids: [], perms: [...(data.value?.default ?? [])], fresh: false,
    username: '', password: '', display_name: '', phone: '' }
  void search()
}
function edit(p: HQPerson) {
  formErr.value = ''
  form.value = { user_id: p.user_id, name: p.display_name, role: p.role as HQRoleName, group_ids: [...p.group_ids],
    perms: p.role === 'admin' ? [...p.perms] : [...(data.value?.default ?? [])], fresh: false, username: '', password: '', display_name: '', phone: '' }
}
let timer = 0
watch(q, () => { clearTimeout(timer); timer = window.setTimeout(search, 250) })
// (review 5b80f72 F06-5: an older answer that comes last is dropped)
const searchTurn = latest()
async function search() {
  const mine = searchTurn.next()
  try {
    const r = (await get<{ people: HQCandidate[] }>(`/hq/${hq.value.merchant_id}/roles/candidates?q=${encodeURIComponent(q.value)}`)).people
    if (mine()) cands.value = r
  } catch { if (mine()) cands.value = [] }
}
const where = (c: HQCandidate) => c.where.filter(w => !w.via).map(w => `${w.branch_name} · ${t('role.' + w.role)}`).join('、') || t('ls.r.nowhere')
function choose(c: HQCandidate) { if (form.value) { form.value.user_id = c.user_id; form.value.name = c.display_name; form.value.fresh = false } }
// the new person's number, checked as the server does (PhoneInput)
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null)
async function save() {
  const f = form.value
  if (!f) return
  if (f.fresh && f.phone && phoneBox.value && !phoneBox.value.check()) return
  busy.value = true; formErr.value = ''
  try {
    const body: Record<string, unknown> = { role: f.role, group_ids: f.role === 'area' || f.role === 'finance' ? f.group_ids : [], perms: f.role === 'admin' ? f.perms : [] }
    if (f.fresh) body.new = { username: f.username, password: f.password, display_name: f.display_name, phone: f.phone }
    else body.user_id = f.user_id
    await post(`/hq/${hq.value.merchant_id}/roles`, body)
    form.value = null
    await load()
  } catch (e) {
    if (e instanceof ApiError && isPhoneCheck(e.code) && phoneBox.value) phoneBox.value.showError(e.code, e.details)
    else formErr.value = hqError(e)
  }
  busy.value = false
}
async function remove() {
  const f = form.value
  if (!f?.user_id || !window.confirm(t('ls.r.remove_q', { name: f.name }))) return
  busy.value = true; formErr.value = ''
  try { await del(`/hq/${hq.value.merchant_id}/roles/${f.user_id}`); form.value = null; await load() } catch (e) { formErr.value = hqError(e) }
  busy.value = false
}
const isExisting = computed(() => !!form.value && !!data.value?.people.some(p => p.user_id === form.value!.user_id))
const ready = computed(() => {
  const f = form.value
  if (!f) return false
  if (f.fresh ? !(f.username && f.password && f.display_name) : !f.user_id) return false
  return f.role !== 'area' || f.group_ids.length > 0
})
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="hq-roles">
    <div class="ox-head">
      <div><h1>{{ t('ls.nav.roles') }}</h1><p class="ox-sub">{{ t('ls.r.sub') }}</p></div>
      <div class="ox-acts"><button v-if="boss" class="btn primary" data-testid="hq-role-add" @click="add">＋ {{ t('ls.r.add') }}</button></div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <section class="ox-panel flush">
      <div class="ox-scroll">
        <table class="data" data-testid="hq-role-list">
          <thead><tr><th>{{ t('ls.r.who') }}</th><th>{{ t('ls.r.role_pick') }}</th><th>{{ t('ls.r.reach') }}</th><th>{{ t('ls.r.can') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="p in data?.people ?? []" :key="p.user_id" :data-user="p.user_id" :data-role="p.role">
              <td><b>{{ p.display_name }}</b><span v-if="p.user_id === session.user?.id" class="small muted"> · {{ t('ls.r.you') }}</span>
                <div class="small muted">{{ p.username }}<template v-if="p.phone"> · {{ shopPhone(p.phone) }}</template></div></td>
              <td><span class="rtag hqtag" :class="p.role">{{ t('ls.role.' + p.role) }}</span></td>
              <td class="small">{{ reach(p) }}</td>
              <td class="small">{{ can(p) }}</td>
              <td class="right"><button v-if="boss && p.user_id !== session.user?.id" class="btn small" data-testid="hq-role-edit" @click="edit(p)">{{ t('edit') }}</button></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <div v-if="form" class="ckdesk-mask" data-testid="hq-role-form" @click.self="form = null">
      <aside class="ckdesk hq-drawer">
        <div class="row between ckdesk-h"><b>{{ isExisting ? form.name : t('ls.r.add') }}</b><button class="btn link" :aria-label="t('close')" @click="form = null">×</button></div>
        <form class="stack hq-form" @submit.prevent="save">
          <template v-if="!isExisting">
            <div class="stack">{{ t('ls.r.pick') }}<small class="muted">{{ t('ls.r.pick_hint') }}</small>
              <input v-model="q" type="search" :placeholder="t('ls.r.search')" data-testid="hq-role-search" />
              <div class="hq-cands">
                <button v-for="c in cands" :key="c.user_id" type="button" class="hq-cand" :class="{ on: !form.fresh && form.user_id === c.user_id }" :data-user="c.user_id" @click="choose(c)">
                  <b>{{ c.display_name }}</b><small class="muted">{{ c.username }} · {{ where(c) }}</small></button>
              </div>
            </div>
            <label class="opt"><input v-model="form.fresh" type="checkbox" data-testid="hq-role-fresh" />{{ t('ls.r.or_new') }}</label>
            <template v-if="form.fresh">
              <label class="stack">{{ t('ls.r.name') }}<input v-model="form.display_name" required data-testid="hq-new-name" /></label>
              <label class="stack">{{ t('ls.r.username') }}<input v-model="form.username" required autocomplete="off" data-testid="hq-new-username" /></label>
              <label class="stack">{{ t('ls.r.password') }}<input v-model="form.password" type="password" required minlength="8" autocomplete="new-password" data-testid="hq-new-password" /></label>
              <div class="stack">{{ t('ls.r.phone') }}<PhoneInput ref="phoneBox" v-model="form.phone" :country="storeCountry()" :label="t('ls.r.phone')" testid="hq-role-phone" /></div>
            </template>
          </template>
          <div class="stack">{{ t('ls.r.role_pick') }}
            <label v-for="r in ROLES" :key="r" class="opt"><input v-model="form.role" type="radio" :value="r" :data-role="r" />{{ t('ls.role.' + r) }}</label>
          </div>
          <div v-if="form.role === 'area' || form.role === 'finance'" class="stack">{{ t(form.role === 'area' ? 'ls.r.area_groups' : 'ls.r.finance_groups') }}
            <small v-if="!groups.length" class="muted">{{ t('ls.r.no_groups') }}</small>
            <label v-for="g in groups" :key="g.id" class="opt"><input v-model="form.group_ids" type="checkbox" :value="g.id" :data-group="g.id" />{{ g.name }}
              <small class="muted">{{ t('ls.g.n', { n: g.branches.length }) }}</small></label>
          </div>
          <div v-if="form.role === 'admin'" class="stack">{{ t('ls.r.perms_pick') }}
            <label v-for="p in data?.catalog ?? []" :key="p" class="opt"><input v-model="form.perms" type="checkbox" :value="p" :data-perm="p" />{{ t('ls.perm.' + p) }}</label>
          </div>
          <div v-if="formErr" class="banner bad">{{ formErr }}</div>
          <div class="row between">
            <button v-if="isExisting" type="button" class="btn link bad" :disabled="busy" data-testid="hq-role-remove" @click="remove">{{ t('ls.r.remove') }}</button><span v-else></span>
            <button class="btn primary" :disabled="busy || !ready" data-testid="hq-role-save">{{ t('save') }}</button>
          </div>
        </form>
      </aside>
    </div>
  </div>
  </div>
</template>

<style>
.hq-cands { display: grid; gap: 4px; max-height: 260px; overflow-y: auto; }
.hq-cand { display: grid; text-align: start; border: 1px solid var(--line); background: #fff; border-radius: 8px; padding: 6px 10px; cursor: pointer; font: inherit; font-weight: 400; }
.hq-cand.on { border-color: var(--brand); background: #fdf1ec; }
</style>
