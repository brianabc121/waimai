<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError, del, get, patch, post, put } from '../../api'
import { isPhoneCheck } from '../../phoneMsg'
import PhoneInput from '../PhoneInput.vue'
import { money, t } from '../../i18n'
import { prettyPhone } from '../../dial'
import '../../phoneText'
import { setAdminHQView, setAdminView } from '../../session'
import MerchantEdit from './MerchantEdit.vue'
import { deleteMerchant, restoreMerchant, resumeMerchant, suspendMerchant } from './merchantActions'
import type { AdminBranch, MerchantDetail, MerchantRow, MerchantUser } from './types'
import { ago, fmtDate, fmtDateTime } from './util'
import type { MembershipState } from '../../stickers'
import './stickerAdminStrings'
import './trainingAdminStrings'
import './stockAdminStrings'
import './chainAdminStrings'
import './featureAdminStrings'
import { featureName } from '../features/featureStrings'
import type { MerchantTraining } from './trainingAdminStrings'
import { sizeText } from '../../training'

const props = defineProps<{ id: string }>()
const router = useRouter()
const d = ref<MerchantDetail | null>(null)
const error = ref('')
const editing = ref(false)
const m = computed(() => d.value?.merchant)
const live = computed(() => m.value?.status !== 'deleted')

// each store's membership (docs/STICKER_DESIGN.md §9.6)
const members = ref<{ branch_id: number; branch_name: string; state: MembershipState; gifs_30: number }[]>([])
// its training manuals (docs/TRAINING_DESIGN.md §15): how many, the musts
// learned, the space; never what they say
const trn = ref<MerchantTraining | null>(null)
const trnRate = computed(() => trn.value?.must ? Math.round(trn.value.must_done * 100 / trn.value.must) : null)
const quota = reactive({ open: false, gb: 20 })
async function saveQuota(gb: number | null) {
  if (await run(() => put(`/admin/training/quota/${props.id}`, { gb }))) quota.open = false
}
async function load() {
  void get<{ items: typeof members.value }>(`/admin/memberships?merchant=${props.id}`).then(r => { members.value = r.items }, () => null)
  void get<MerchantTraining>(`/admin/training/merchants/${props.id}`).then(r => { trn.value = r }, () => null)
  try { d.value = await get<MerchantDetail>(`/admin/merchants/${props.id}`); error.value = '' } catch (e) { error.value = (e as Error).message }
}
onMounted(load)

async function run(fn: () => Promise<unknown>) {
  error.value = ''
  try { await fn(); await load(); return true } catch (e) { error.value = (e as Error).message; return false }
}
const act = (fn: (m: MerchantRow) => Promise<boolean>) => run(() => fn(m.value!))
async function remove() {
  error.value = ''
  try { if (await deleteMerchant(m.value!)) router.replace('/admin/merchants') } catch (e) { error.value = (e as Error).message }
}

const today = computed(() => { const o = d.value?.stats.orders_today ?? {}; return (o.delivery ?? 0) + (o.pickup ?? 0) + (o.dine_in ?? 0) })
const completion = computed(() => { const s = d.value?.stats; return s && s.orders_7d ? Math.round(s.completed_7d * 100 / s.orders_7d) : 0 })

// ---- stores ----
const blankBranch = () => ({ id: 0, name: '', name_en: '', slug: '', timezone: 'Asia/Manila', currency: 'PHP', country: '', address: '', phone: '', phone_ext: '', oldSlug: '', basic: true })
const br = reactive({ open: false, error: '', f: blankBranch() })
function editBranch(b: AdminBranch | null) {
  br.f = b ? { id: b.id, name: b.name, name_en: b.name_en, slug: b.slug, timezone: b.timezone, currency: b.currency, country: b.country_code, address: b.address, phone: b.phone, phone_ext: b.phone_ext ?? '', oldSlug: b.slug, basic: false } : blankBranch()
  br.error = ''; br.open = true
}
// the store's number, checked as the server does (PhoneInput)
const brPhone = ref<InstanceType<typeof PhoneInput> | null>(null)
async function saveBranch() {
  const { id, oldSlug, country, basic, ...body } = br.f
  br.error = ''
  if (body.phone && brPhone.value && !brPhone.value.check()) return
  try {
    await (id ? put(`/admin/branches/${id}`, body) : post(`/admin/merchants/${props.id}/branches`, { ...body, basic }))
    br.open = false; await load()
  } catch (e) {
    if (e instanceof ApiError && isPhoneCheck(e.code) && brPhone.value) brPhone.value.showError(e.code, e.details)
    else br.error = (e as Error).message
  }
}
// a store that closed: every customer's balance there is frozen (docs/REFUND_BALANCE_DESIGN.md §7.3)
function freezeCredits(b: AdminBranch, frozen: boolean) {
  if (!confirm(t(frozen ? 'ad.freeze_credits_confirm' : 'ad.unfreeze_credits_confirm', { name: b.name }))) return
  void run(() => post(`/admin/branches/${b.id}/freeze-credits`, { frozen, note: frozen ? t('ad.freeze_credits_note') : '' }))
}
function removeBranch(b: AdminBranch) { if (confirm(t('ad.delete_branch_confirm', { name: b.name }))) void run(() => del(`/admin/branches/${b.id}`)) }
function viewStore(b: AdminBranch) { setAdminView(b); location.href = '/merchant/orders' }
// 进阶功能：库存、配送调度、培训手册（3/40）(docs/MERCHANT_FEATURES_DESIGN.md §11)
function featuresLine(b: AdminBranch): string {
  const on = b.features_on ?? [], m = b.features?.total ?? 0
  return on.length ? t('ad.gj.row', { names: on.map(featureName).join('、'), n: on.length, m }) : t('ad.gj.none', { m })
}
const branchState = (b: AdminBranch) => b.paused ? ['warn', 'ad.b.paused'] : b.open_now ? ['ok', 'ad.b.open'] : ['', 'ad.b.closed']

// ---- the chain (docs/CHAIN_DESIGN.md §15, Q3) ----
const chain = reactive({ open: false, error: '', self: true, max: '' as string | number })
function editChain() {
  const c = d.value?.chain
  Object.assign(chain, { open: true, error: '', self: c?.self_open ?? true, max: c?.max_stores ?? '' })
}
async function saveChain() {
  chain.error = ''
  const max = chain.max === '' || chain.max === null ? null : Number(chain.max)
  try { await put(`/admin/merchants/${props.id}/chain`, { self_open: chain.self, max_stores: max }); chain.open = false; await load() } catch (e) { chain.error = (e as Error).message }
}
function viewHQ() {
  if (!d.value || !m.value) return
  setAdminHQView({ id: m.value.id, name: m.value.name, stores: d.value.branches.length, branches: d.value.branches.map(b => b.id) })
  location.href = '/hq'
}
const groupStores = (ids: number[]) => (d.value?.branches ?? []).filter(b => ids.includes(b.id)).map(b => b.name).join('、')

// ---- accounts ----
const acct = reactive({ open: false, error: '', f: { branch_id: 0, username: '', display_name: '', password: '', role: 'owner' } })
function newAccount() { Object.assign(acct, { open: true, error: '', f: { branch_id: d.value?.branches[0]?.id ?? 0, username: '', display_name: '', password: '', role: 'owner' } }) }
async function saveAccount() {
  const { branch_id, ...body } = acct.f
  acct.error = ''
  try { await post(`/admin/branches/${branch_id}/users`, body); acct.open = false; await load() } catch (e) { acct.error = (e as Error).message }
}
const fresh = ref<{ name: string; password: string } | null>(null)
async function resetPassword(u: MerchantUser) {
  if (!confirm(t('ad.reset_confirm', { name: u.username }))) return
  error.value = ''
  try {
    const out = await post<{ password: string }>(`/admin/users/${u.id}/reset-password`)
    fresh.value = { name: u.username, password: out.password }
  } catch (e) { error.value = (e as Error).message }
}
// someone who lost the phone with their authenticator and their backup codes (docs/SECURITY_DESIGN.md SEC-6)
async function resetTwoStep(u: MerchantUser) {
  if (!confirm(t('ad.two_step_reset_ask', { name: u.username }))) return
  await run(() => post(`/admin/users/${u.id}/two-step/reset`, {}))
}
const setActive = (u: MerchantUser, active: boolean) => run(() => patch(`/admin/users/${u.id}`, { active }))
function storesOf(u: MerchantUser) {
  const n = d.value?.branches.length ?? 0
  return n > 1 && u.roles.length === n ? t('ad.all_branches_n', { n }) : u.roles.map(r => r.branch_name).join('、')
}
const rolesOf = (u: MerchantUser) => [...new Set(u.roles.map(r => r.role))]
</script>

<template>
  <div class="adm-page">
    <div class="row">
      <router-link to="/admin/merchants">‹ {{ t('ad.back_merchants') }}</router-link><span class="grow"></span>
      <template v-if="m">
        <button v-if="m.status === 'active'" class="btn" data-testid="suspend" @click="act(suspendMerchant)">{{ t('ad.suspend_merchant') }}</button>
        <button v-if="m.status === 'suspended'" class="btn" data-testid="resume" @click="act(resumeMerchant)">{{ t('ad.resume_merchant') }}</button>
        <button v-if="m.status === 'suspended'" class="btn danger" data-testid="delete" @click="remove">{{ t('delete') }}</button>
        <button v-if="m.status === 'deleted'" class="btn" @click="act(restoreMerchant)">{{ t('ad.restore') }}</button>
      </template>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="fresh" class="banner ok" data-testid="new-password">
      {{ t('ad.new_password') }} · {{ fresh.name }}: <b class="mono" style="font-size:15px;user-select:all">{{ fresh.password }}</b>
      <span class="small"> · {{ t('ad.new_password_hint') }}</span>
      <button class="btn small" style="margin-inline-start:8px" @click="fresh = null">{{ t('back') }}</button>
    </div>

    <template v-if="d && m">
      <div class="adm-grid2 amd-split">
        <div class="card">
          <div class="head"><h2>{{ t('ad.basic') }}</h2><button v-if="live" class="btn small" @click="editing = true">{{ t('edit') }}</button></div>
          <dl class="kv">
            <dt>{{ t('merchant_name') }}</dt><dd class="bold" data-testid="merchant-name">{{ m.name }}</dd>
            <dt>{{ t('ad.status') }}</dt><dd><span class="tag" data-testid="merchant-status" :class="m.status === 'active' ? 'ok' : m.status === 'suspended' ? 'warn' : ''">{{ t('ad.st.' + m.status) }}</span>
              <span v-if="m.status === 'suspended'" class="small muted"> {{ fmtDateTime(m.suspended_at) }} {{ m.suspend_reason }}</span>
              <span v-if="m.status === 'deleted'" class="small muted"> {{ fmtDateTime(m.deleted_at) }}</span></dd>
            <dt>{{ t('ad.contact') }}</dt><dd>{{ m.contact_name || '—' }}</dd>
            <dt>{{ t('ad.contact_phone') }}</dt><dd class="num">{{ m.contact_phone ? prettyPhone(m.contact_phone) : '—' }}<template v-if="m.contact_phone_ext"> {{ t('ph.ext', { ext: m.contact_phone_ext }) }}</template></dd>
            <dt>{{ t('ad.joined') }}</dt><dd class="num">{{ fmtDate(m.created_at) }}</dd>
            <dt>{{ t('ad.note') }}</dt><dd class="muted">{{ m.note || '—' }}</dd>
          </dl>
        </div>
        <div class="adm-grid3 stat">
          <div class="card"><div class="muted small">{{ t('ad.orders_today') }}</div><div class="v">{{ today }}</div>
            <div class="small muted">{{ t('delivery') }} {{ d.stats.orders_today.delivery ?? 0 }} · {{ t('pickup') }} {{ d.stats.orders_today.pickup ?? 0 }} · {{ t('dine_in') }} {{ d.stats.orders_today.dine_in ?? 0 }}</div></div>
          <div class="card"><div class="muted small">{{ t('ad.orders_7d') }}</div><div class="v">{{ d.stats.orders_7d }}</div>
            <div class="small muted">{{ t('ad.completion', { p: completion }) }}</div></div>
          <div class="card"><div class="muted small">{{ t('ad.revenue_7d') }}</div>
            <div class="v"><template v-if="d.stats.revenue_7d.length"><div v-for="r in d.stats.revenue_7d" :key="r.currency">{{ money(r.amount, r.currency) }}</div></template><template v-else>—</template></div>
            <div class="small muted">{{ t('ad.revenue_hint') }}</div></div>
        </div>
      </div>

      <div class="card flush">
        <div class="head"><h2>{{ t('ad.branches') }}（{{ d.branches.length }}）</h2>
          <button v-if="live" class="btn small primary" data-testid="new-branch" @click="editBranch(null)">＋ {{ t('ad.new_branch') }}</button></div>
        <table class="data">
          <thead><tr><th>{{ t('ad.branch') }}</th><th>{{ t('ad.link') }}</th><th>{{ t('ad.tz_cur') }}</th><th>{{ t('ad.status') }}</th>
            <th class="right">{{ t('ad.orders_today') }}</th><th class="right">{{ t('ad.items_on_sale') }}</th>
            <th class="right">{{ t('ad.checklists') }}</th><th class="right">{{ t('ad.kc.col') }}</th><th></th></tr></thead>
          <tbody>
            <template v-for="b in d.branches" :key="b.id">
            <tr :data-branch="b.slug">
              <td class="bold">{{ b.name }}<div class="small muted" style="font-weight:400">{{ b.name_en }}</div></td>
              <td class="mono"><a :href="'/s/' + b.slug" target="_blank">/s/{{ b.slug }}</a></td>
              <td>{{ b.timezone }} · {{ b.currency }}</td>
              <td><span class="tag" :class="branchState(b)[0]">{{ t(branchState(b)[1]) }}</span></td>
              <td class="right num">{{ b.orders_today }}</td><td class="right num">{{ b.items_on_sale }}</td>
              <td class="right num" data-col="checklists">{{ b.checklists || '—' }}<div v-if="b.checklists" class="small muted">{{ b.checklist_rate === null || b.checklist_rate === undefined ? t('ad.ck_rate_none') : t('ad.ck_rate', { p: b.checklist_rate }) }}</div></td>
              <td class="right" data-col="stock" :data-on="b.stock_on ? '1' : '0'">{{ b.stock_on ? t('ad.kc.on') : '—' }}<div v-if="b.stock_items" class="small muted">{{ t('ad.kc.items_n', { n: b.stock_items }) }}</div></td>
              <td><div class="acts" v-if="live">
                <button class="btn small" @click="editBranch(b)">{{ t('edit') }}</button>
                <router-link class="btn small" :to="{ path: '/admin/items', query: { merchant_id: b.merchant_id, branch_id: b.id } }">{{ t('ad.items') }}</router-link>
                <router-link class="btn small" data-testid="branch-import" :to="{ path: '/admin/items', query: { merchant_id: b.merchant_id, branch_id: b.id, import: '1' } }">{{ t('ad.import_menu') }}</router-link>
                <button class="btn small" data-testid="view-store" @click="viewStore(b)">{{ t('ad.view_store') }} ↗</button>
                <button class="btn small" data-testid="freeze-credits" @click="freezeCredits(b, true)">{{ t('ad.freeze_credits') }}</button>
                <button class="btn small" @click="freezeCredits(b, false)">{{ t('ad.unfreeze_credits') }}</button>
                <button class="btn small danger" @click="removeBranch(b)">{{ t('delete') }}</button>
              </div></td>
            </tr>
            <tr v-if="b.features" class="sub" data-testid="branch-features" :data-of="b.slug">
              <td colspan="9" class="small muted">{{ featuresLine(b) }}</td>
            </tr>
            </template>
            <tr v-if="d.branches.length === 0"><td colspan="9" class="muted">{{ t('ad.empty') }}</td></tr>
          </tbody>
        </table>
      </div>

      <div v-if="d.chain" class="card" data-testid="merchant-chain">
        <div class="head"><h2>{{ t('ad.ch.title') }}</h2><span class="small muted grow" style="margin-inline-start:8px">{{ t('ad.ch.hint') }}</span>
          <button v-if="d.branches.length > 1" class="btn small" data-testid="view-hq" @click="viewHQ">{{ t('ad.ch.view') }} ↗</button>
          <button v-if="live" class="btn small" data-testid="chain-edit" @click="editChain">{{ t('ad.ch.edit') }}</button></div>
        <dl class="kv">
          <dt>{{ t('ad.ch.self') }}</dt><dd data-f="self"><span class="tag" :class="d.chain.self_open ? 'ok' : 'warn'">{{ d.chain.self_open ? t('ad.ch.self_on') : t('ad.ch.self_off') }}</span></dd>
          <dt>{{ t('ad.ch.max') }}</dt><dd data-f="max">{{ d.chain.max_stores == null ? t('ad.ch.nolimit_n', { m: d.chain.stores }) : t('ad.ch.max_n', { n: d.chain.max_stores, m: d.chain.stores }) }}</dd>
          <dt>{{ t('ad.ch.groups') }}</dt><dd><template v-if="d.chain.groups.length"><div v-for="g in d.chain.groups" :key="g.id">{{ g.name }}：<span class="small muted">{{ groupStores(g.branches) || '—' }}</span></div></template><template v-else>—</template></dd>
          <dt>{{ t('ad.ch.people') }}</dt><dd data-f="people"><template v-if="d.chain.people.length"><span v-for="p in d.chain.people" :key="p.user_id" class="tag" style="margin-inline-end:4px">{{ p.name }} · {{ t('ad.ch.role.' + p.role) }}</span></template><template v-else>—</template></dd>
          <dt>{{ t('ad.ch.closed') }}</dt><dd data-f="closed"><template v-if="d.chain.closed.length"><div v-for="c in d.chain.closed" :key="c.id">{{ c.name }} <span class="small muted">{{ c.city }} · {{ fmtDate(c.closed_at) }}</span></div></template><template v-else>—</template></dd>
        </dl>
        <form v-if="chain.open" class="row wrap" style="gap:10px;margin-top:10px" data-testid="chain-form" @submit.prevent="saveChain">
          <label class="row" style="gap:6px"><input v-model="chain.self" type="checkbox" data-f="self" />{{ t('ad.ch.self') }}</label>
          <label class="row" style="gap:6px">{{ t('ad.ch.max') }}<input v-model="chain.max" type="number" min="1" max="10000" style="width:100px" :placeholder="t('ad.ch.max_ph')" data-f="max" /></label>
          <button class="btn small primary" data-testid="chain-save">{{ t('save') }}</button>
          <button type="button" class="btn small link" @click="chain.open = false">{{ t('cancel') }}</button>
          <span v-if="chain.error" class="banner bad" style="flex-basis:100%">{{ chain.error }}</span>
        </form>
      </div>

      <div v-if="members.length" class="card flush" data-testid="merchant-memberships">
        <div class="head"><h2>{{ t('ad.mbs.merchant_title') }}</h2><router-link class="btn small" :to="{ path: '/admin/memberships', query: { merchant: props.id } }">{{ t('ad.mbs.manage') }}</router-link></div>
        <table class="data">
          <tbody>
            <tr v-for="r in members" :key="r.branch_id"><td>{{ r.branch_name }}</td>
              <td><span class="tag" :class="r.state.active ? (r.state.soon ? 'warn' : 'ok') : r.state.status === 'ended' ? 'bad' : ''">{{ t('mbr.s.' + r.state.status) }}</span></td>
              <td class="small muted">{{ r.state.ends_at ? fmtDate(r.state.ends_at) : '—' }}</td>
              <td class="num small">{{ t('ad.mbs.c_gifs') }} {{ r.gifs_30 }}</td></tr>
          </tbody>
        </table>
      </div>

      <div v-if="trn" class="card" data-testid="merchant-training">
        <div class="head"><h2>{{ t('ad.trn.merchant') }}</h2><router-link class="btn small" to="/admin/training">{{ t('ad.trn.nav') }}</router-link></div>
        <div class="adm-grid3 stat">
          <div class="card"><div class="muted small">{{ t('ad.trn.m_manuals') }}</div><div class="v" data-f="manuals">{{ trn.manuals }}</div>
            <div class="small muted">{{ t('ad.trn.m_manuals_s', { a: trn.published, b: trn.manuals - trn.published }) }}</div></div>
          <div class="card"><div class="muted small">{{ t('ad.trn.m_must') }}</div><div class="v" data-f="must">{{ trnRate === null ? '—' : trnRate + '%' }}</div>
            <div class="small muted">{{ t('ad.trn.m_must_s', { a: trn.must_done, b: trn.must }) }}</div></div>
          <div class="card"><div class="muted small">{{ t('ad.trn.m_space') }}</div>
            <div class="v" data-f="space">{{ sizeText(trn.usage.used) }} / {{ sizeText(trn.usage.quota) }}</div>
            <div class="small muted"><span v-if="trn.custom" class="tag info">{{ t('ad.trn.custom') }}</span>
              <button v-if="live && !quota.open" class="btn small link" data-act="more-space" @click="quota.open = true; quota.gb = Math.max(1, Math.round(trn.usage.quota / (1 << 30)) * 2)">{{ t('ad.trn.more_space') }}</button></div>
            <form v-if="quota.open" class="row wrap" style="gap:6px;margin-top:6px" data-testid="merchant-quota" @submit.prevent="saveQuota(quota.gb)">
              <input v-model.number="quota.gb" type="number" min="1" max="1000" style="width:80px" :aria-label="t('ad.trn.quota_gb')" /> GB
              <button class="btn small primary">{{ t('ad.trn.save') }}</button>
              <button v-if="trn.custom" type="button" class="btn small" @click="saveQuota(null)">{{ t('ad.trn.quota_default') }}</button>
              <button type="button" class="btn small link" @click="quota.open = false">{{ t('ad.trn.cancel') }}</button>
            </form></div>
        </div>
      </div>

      <div class="card flush">
        <div class="head"><h2>{{ t('ad.accounts') }}（{{ d.users.length }}）</h2>
          <button v-if="live && d.branches.length" class="btn small primary" data-testid="new-account" @click="newAccount">＋ {{ t('ad.new_account') }}</button></div>
        <table class="data">
          <thead><tr><th>{{ t('username') }}</th><th>{{ t('display_name') }}</th><th>{{ t('ad.branch') }}</th><th>{{ t('role') }}</th><th>{{ t('ad.status') }}</th><th>{{ t('ad.last_login') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="u in d.users" :key="u.id" :data-user="u.username">
              <td class="mono">{{ u.username }}</td><td>{{ u.display_name }}</td><td>{{ storesOf(u) }}</td>
              <td><span v-for="r in rolesOf(u)" :key="r" class="tag" :class="{ info: r === 'owner' }" style="margin-inline-end:4px">{{ t('role.' + r) }}</span></td>
              <td><span class="tag" :class="{ ok: u.active }">{{ u.active ? t('enabled') : t('disabled') }}</span></td>
              <td class="num">{{ u.last_login_at ? ago(u.last_login_at) : t('ad.never') }}<span v-if="u.two_step" class="tag ok" style="margin-inline-start:4px">{{ t('ad.two_step_on') }}</span></td>
              <td><div class="acts" v-if="live">
                <template v-if="u.active">
                  <button class="btn small" data-testid="reset-password" @click="resetPassword(u)">{{ t('ad.reset_password') }}</button>
                  <button v-if="u.two_step" class="btn small" data-testid="reset-two-step" @click="resetTwoStep(u)">{{ t('ad.two_step_reset') }}</button>
                  <button class="btn small danger" @click="setActive(u, false)">{{ t('disable') }}</button>
                </template>
                <button v-else class="btn small" @click="setActive(u, true)">{{ t('enable') }}</button>
              </div></td>
            </tr>
          </tbody>
        </table>
      </div>
      <div class="card flush" v-if="d.reports.length" data-testid="reports">
        <div class="head"><h2>{{ t('ad.reports') }}（{{ d.reports.length }}）</h2></div>
        <table class="data">
          <thead><tr><th>{{ t('ad.report_time') }}</th><th>{{ t('ad.branch') }}</th><th>{{ t('ad.report_reason') }}</th><th>{{ t('ad.report_detail') }}</th><th>{{ t('ad.report_contact') }}</th></tr></thead>
          <tbody>
            <tr v-for="r in d.reports" :key="r.id">
              <td class="num">{{ fmtDateTime(r.created_at) }}</td><td>{{ r.branch_name }}</td>
              <td><span class="tag warn">{{ t('rr.' + r.reason) }}</span></td><td style="white-space:pre-wrap">{{ r.detail || '—' }}</td><td>{{ r.contact || '—' }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <p class="small muted">{{ t('ad.detail_foot') }}</p>

      <MerchantEdit v-if="editing" :merchant="m" @close="editing = false" @saved="editing = false; load()" />

      <template v-if="br.open">
        <div class="adm-mask" @click="br.open = false"></div>
        <form class="adm-drawer" data-testid="branch-form" @submit.prevent="saveBranch">
          <div class="dh"><h2>{{ br.f.id ? t('ad.edit_branch') : t('ad.new_branch') }}</h2></div>
          <div class="db">
            <div v-if="br.error" class="banner bad" style="margin-bottom:12px">{{ br.error }}</div>
            <div class="f2">
              <label class="field"><span>{{ t('branch_name') }}</span><input v-model="br.f.name" name="name" required /></label>
              <label class="field"><span>{{ t('name_en') }}</span><input v-model="br.f.name_en" name="name_en" /></label>
            </div>
            <label class="field"><span>{{ t('ad.link') }} (a-z, 0-9, -)</span><input v-model="br.f.slug" name="slug" required pattern="[a-z0-9][a-z0-9\-]{1,40}" autocapitalize="none" /></label>
            <div v-if="br.f.id && br.f.slug !== br.f.oldSlug" class="banner warn" style="margin-bottom:12px">{{ t('ad.slug_change_warn') }}</div>
            <div class="f2">
              <label class="field"><span>{{ t('ad.timezone') }}</span><input v-model="br.f.timezone" name="timezone" required /></label>
              <label class="field"><span>{{ t('ad.currency') }}</span><input v-model="br.f.currency" name="currency" required maxlength="3" :disabled="!!br.f.country" />
                <div class="small muted" style="margin-top:3px" data-testid="currency-hint">{{ br.f.country ? t('ad.currency_follows', { cc: br.f.country }) : t('ad.currency_auto') }}</div></label>
            </div>
            <label class="field"><span>{{ t('address') }}</span><input v-model="br.f.address" name="address" /></label>
            <div class="pfield"><span>{{ t('phone') }}</span><PhoneInput ref="brPhone" v-model="br.f.phone" v-model:ext="br.f.phone_ext" use="business" :country="br.f.country || 'PH'"
              :label="t('phone')" :input-attrs="{ name: 'phone' }" testid="adm-branch-phone" /></div>
            <label v-if="!br.f.id" class="row" style="gap:8px;align-items:flex-start;margin-top:10px"><input v-model="br.f.basic" type="checkbox" name="basic" data-testid="branch-basic" style="margin-top:3px" />
              <span><b>{{ t('gjp.basic') }}</b><span class="small muted" style="display:block">{{ t('gjp.basic_branch') }}</span></span></label>
          </div>
          <div class="df"><button type="button" class="btn" @click="br.open = false">{{ t('cancel') }}</button><button class="btn primary">{{ t('save') }}</button></div>
        </form>
      </template>

      <template v-if="acct.open">
        <div class="adm-mask" @click="acct.open = false"></div>
        <form class="adm-drawer" data-testid="account-form" @submit.prevent="saveAccount">
          <div class="dh"><h2>{{ t('ad.new_account') }}</h2></div>
          <div class="db">
            <div v-if="acct.error" class="banner bad" style="margin-bottom:12px">{{ acct.error }}</div>
            <div class="f2">
              <label class="field"><span>{{ t('ad.branch') }}</span><select v-model="acct.f.branch_id" name="branch_id">
                <option v-for="b in d.branches" :key="b.id" :value="b.id">{{ b.name }}</option></select></label>
              <label class="field"><span>{{ t('role') }}</span><select v-model="acct.f.role" name="role">
                <option v-for="r in ['owner', 'manager', 'cashier', 'kitchen', 'rider']" :key="r" :value="r">{{ t('role.' + r) }}</option></select></label>
              <label class="field"><span>{{ t('username') }}</span><input v-model="acct.f.username" name="username" required autocapitalize="none" /></label>
              <label class="field"><span>{{ t('display_name') }}</span><input v-model="acct.f.display_name" name="display_name" required /></label>
            </div>
            <label class="field"><span>{{ t('ad.initial_password') }}</span><input v-model="acct.f.password" name="password" type="password" required minlength="8" autocomplete="new-password" /></label>
          </div>
          <div class="df"><button type="button" class="btn" @click="acct.open = false">{{ t('cancel') }}</button><button class="btn primary">{{ t('create') }}</button></div>
        </form>
      </template>
    </template>
  </div>
</template>

<style scoped>
/* side by side on a computer, one under the other on a phone */
@media (min-width: 768px) { .amd-split { grid-template-columns: minmax(0, 1fr) minmax(0, 1.4fr); } }
</style>
