<script setup lang="ts">
// "Choose where to work" (docs/STAFF_ACCESS_DESIGN.md §5.2): each store where
// the person has a back-office role, and the staff workbench. Coming from the
// workbench, the back office asks for the password again (§5.4).
import LangButton from './LangButton.vue'
import './loginStrings'
import { computed, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '../api'
import { t } from '../i18n'
import { HQ_KEY, hqRoles, landing, logout, officeRoles, session, setBranch, switchEntry } from '../session'
import type { BranchRole, HQRole } from '../types'
import '../hq'

const router = useRouter()
const route = useRoute()
const next = typeof route.query.next === 'string' && /^\/merchant(\/|$)/.test(route.query.next) ? route.query.next : ''
const last = Number(localStorage.getItem('branch_id')) || 0
// the head office first (docs/CHAIN_DESIGN.md §5.2), then the stores; the
// one used last says so
const pickLast = localStorage.getItem('pick_last') || ''
const rows = computed(() => [...officeRoles()].sort((a, b) => Number(b.branch_id === last) - Number(a.branch_id === last)))
const hqs = computed(() => hqRoles())
const lastHQ = (h: HQRole) => pickLast === 'hq:' + h.merchant_id
const lastStore = (r: BranchRole) => r.branch_id === last && !pickLast.startsWith('hq:')
const fromWork = computed(() => session.user?.entry === 'work')
const chosen = ref<BranchRole | null>(null)
const chosenHQ = ref<HQRole | null>(null)
const password = ref('')
const error = ref('')
const busy = ref(false)

async function open(r: BranchRole) {
  error.value = ''
  if (fromWork.value && chosen.value?.branch_id !== r.branch_id) { chosen.value = r; chosenHQ.value = null; password.value = ''; return }
  busy.value = true
  try {
    if (fromWork.value) await switchEntry('office', password.value)
    setBranch(r.branch_id)
    localStorage.setItem('pick_last', 'store:' + r.branch_id)
    // a full load, so that every page of the back office starts on this store
    location.href = next || landing(r)
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'BAD_PASSWORD' ? t('lg.bad_password') : (e as Error).message
  } finally { busy.value = false }
}
async function openHQ(h: HQRole) {
  error.value = ''
  if (fromWork.value && chosenHQ.value?.merchant_id !== h.merchant_id) { chosenHQ.value = h; chosen.value = null; password.value = ''; return }
  busy.value = true
  try {
    if (fromWork.value) await switchEntry('office', password.value)
    localStorage.setItem(HQ_KEY, String(h.merchant_id))
    localStorage.setItem('pick_last', 'hq:' + h.merchant_id)
    location.href = '/hq'
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'BAD_PASSWORD' ? t('lg.bad_password') : (e as Error).message
  } finally { busy.value = false }
}
const hqWho = (h: HQRole) => h.role === 'area' && h.groups.length ? `${t('ls.role.area')}（${h.groups.join('、')}）` : t('ls.role.' + h.role)
async function work() {
  busy.value = true; error.value = ''
  try {
    if (!fromWork.value) await switchEntry('work')
    router.replace('/work')
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
async function out() { if (!(await logout())) return; session.loaded = true; router.replace('/login') }
</script>

<template>
  <div class="phone login">
    <div class="section stack pickbox">
      <div class="row between"><h1>{{ t('lg.pick') }}</h1><LangButton class="lang" /></div>
      <p class="muted small" style="margin:0">{{ session.user?.display_name }} · {{ t('lg.pick_hint') }}</p>
      <div v-if="!rows.length && !hqs.length" class="banner warn" data-testid="login-staff-only">{{ t('lg.staff_only') }}</div>
      <div v-if="error" class="banner bad">{{ error }}</div>
      <div class="picklist">
        <template v-for="h in hqs" :key="'hq' + h.merchant_id">
          <button class="pickrow hqrow" :class="{ on: chosenHQ?.merchant_id === h.merchant_id }" data-testid="pick-hq" :data-merchant="h.merchant_id"
            :disabled="busy" @click="openHQ(h)">
            <span class="hqmark">{{ t('ls.hq') }}</span>
            <span class="grow"><b>{{ h.merchant_name }} · {{ t('ls.hq') }}</b><small class="muted"> · {{ t('ls.n_stores', { n: h.role === 'area' || h.branches.length < h.stores ? h.branches.length : h.stores }) }}</small>
              <small v-if="lastHQ(h)" class="muted"> · {{ t('lg.last') }}</small></span>
            <span class="rtag hqtag">{{ hqWho(h) }}</span><span class="rtl-flip muted">›</span>
          </button>
          <form v-if="fromWork && chosenHQ?.merchant_id === h.merchant_id" class="pickpw stack" @submit.prevent="openHQ(h)">
            <span class="small muted">{{ t('lg.again') }}</span>
            <div class="row" style="gap:8px">
              <input v-model="password" class="grow" type="password" autocomplete="current-password" required data-testid="pick-password" :aria-label="t('password')" />
              <button class="btn primary" :disabled="busy || !password" data-testid="pick-enter">{{ t('lg.enter') }}</button>
            </div>
          </form>
        </template>
        <template v-for="r in rows" :key="r.branch_id">
          <button class="pickrow" :class="{ on: chosen?.branch_id === r.branch_id }" data-testid="pick-row" :data-branch="r.branch_id" :disabled="busy" @click="open(r)">
            <span class="grow"><b>{{ r.branch_name }}</b><small v-if="lastStore(r)" class="muted"> · {{ t('lg.last') }}</small></span>
            <span class="rtag" :class="r.role">{{ t('role.' + r.role) }}</span><span class="rtl-flip muted">›</span>
          </button>
          <form v-if="fromWork && chosen?.branch_id === r.branch_id" class="pickpw stack" @submit.prevent="open(r)">
            <span class="small muted">{{ t('lg.again') }}</span>
            <div class="row" style="gap:8px">
              <input v-model="password" class="grow" type="password" autocomplete="current-password" required data-testid="pick-password" :aria-label="t('password')" />
              <button class="btn primary" :disabled="busy || !password" data-testid="pick-enter">{{ t('lg.enter') }}</button>
            </div>
          </form>
        </template>
        <button class="pickrow" data-testid="pick-work" :disabled="busy" @click="work">
          <span class="grow"><b>{{ t('lg.work') }}</b><small class="muted"> · {{ t('lg.work_hint') }}</small></span><span class="rtl-flip muted">›</span>
        </button>
      </div>
      <button class="btn link" @click="out">{{ t('sign_out') }}</button>
    </div>
  </div>
</template>

<style scoped>
.picklist { display: flex; flex-direction: column; border: 1px solid var(--line); border-radius: 12px; overflow: hidden; background: #fff; }
.pickrow { display: flex; align-items: center; gap: 10px; padding: 14px; border: 0; border-bottom: 1px solid var(--line); background: #fff; text-align: start; cursor: pointer; font-size: 14.5px; color: inherit; }
.pickrow:last-child { border-bottom: 0; }
.pickrow:hover, .pickrow.on { background: #fafafa; }
.hqrow { background: #fffaf0; }
.hqrow:hover, .hqrow.on { background: #fdf3df; }
.hqmark { flex: none; display: grid; place-items: center; width: 34px; height: 34px; border-radius: 9px; background: #2a1f1a; color: #f3c969; font-size: 12px; font-weight: 700; }
.rtag.hqtag { background: #2a1f1a; color: #f3c969; }
.pickpw { padding: 10px 14px 14px; border-bottom: 1px solid var(--line); background: #fafafa; }
.pickpw input { min-width: 0; padding: 9px 10px; border: 1px solid var(--line); border-radius: 8px; font-size: 14px; }
@media (min-width: 768px) { .pickbox { background: #fff; border: 1px solid var(--line); border-radius: 14px; padding: 28px; box-shadow: 0 6px 24px rgba(0,0,0,.06); } }
</style>
