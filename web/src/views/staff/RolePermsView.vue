<script setup lang="ts">
// Staff > Role permissions: the owner decides what order takers and managers
// may do in this store (docs/STAFF_ACCESS_DESIGN.md §6).
import { computed, onMounted, reactive, ref } from 'vue'
import { ApiError, get, post, put } from '../../api'
import { t, whenText } from '../../i18n'
import { isOwner, session } from '../../session'
import { permFeatureOn } from '../../features'
import StaffTabs from './StaffTabs.vue'
import PermGrid, { type PermDef, type PermRole, type PermTable } from './PermGrid.vue'
import '../../hqStaff'

interface Table { catalog: PermDef[]; cashier: string[]; manager: string[]; cashier_count: number; manager_count: number; updated_by?: string; updated_at?: string
  hq?: { locked: boolean; pushed_at?: string } }

const bid = session.branchId!
const table = ref<Table | null>(null)
const cur = reactive<PermTable>({ cashier: [], manager: [] })
const error = ref(''), notice = ref(''), busy = ref(false)
// the head office keeps the table (docs/CHAIN_DESIGN.md §11.3, Q22)
const hqLocked = computed(() => !!table.value?.hq?.locked)
const readOnly = computed(() => !!session.user?.is_platform_admin || hqLocked.value)

function set(tb: Table) { table.value = tb; cur.cashier = [...tb.cashier]; cur.manager = [...tb.manager] }
onMounted(() => get<Table>(`/merchant/branches/${bid}/role-perms`).then(set).catch(e => (error.value = (e as Error).message)))

// the permissions of the features on (docs/MERCHANT_FEATURES_DESIGN.md GJ11)
const shown = computed(() => table.value?.catalog.filter(d => permFeatureOn(d.code)) ?? [])
const base = computed<PermTable | null>(() => table.value ? { cashier: table.value.cashier, manager: table.value.manager } : null)
function update(v: PermTable) { cur.cashier = v.cashier; cur.manager = v.manager }
const changes = computed(() => (['cashier', 'manager'] as PermRole[]).reduce((n, r) =>
  n + (table.value?.catalog.filter(d => table.value![r].includes(d.code) !== cur[r].includes(d.code)).length ?? 0), 0))

function restoreDefaults() {
  if (!table.value) return
  cur.cashier = table.value.catalog.filter(d => d.cashier).map(d => d.code)
  cur.manager = table.value.catalog.filter(d => d.manager).map(d => d.code)
}
function discard() { if (table.value) set(table.value) }
async function save() {
  error.value = ''; notice.value = ''; busy.value = true
  try { set(await put<Table>(`/merchant/branches/${bid}/role-perms`, { cashier: cur.cashier, manager: cur.manager })); notice.value = t('rp.saved') }
  catch (e) { error.value = e instanceof ApiError ? e.message : String(e) }
  busy.value = false
}

// Copy to the other stores this person owns.
const others = computed(() => (session.user?.roles ?? []).filter(r => r.role === 'owner' && r.branch_id !== bid))
const copy = reactive({ open: false, to: [] as number[] })
async function doCopy() {
  error.value = ''; notice.value = ''
  try {
    await post(`/merchant/branches/${bid}/role-perms/copy`, { to: copy.to })
    notice.value = t('rp.copied', { n: copy.to.length }); copy.open = false
  } catch (e) { error.value = (e as Error).message }
}
</script>

<template>
  <div class="ox warm"><div class="page">
    <StaffTabs />
    <div class="row between wrap" style="margin-bottom:12px">
      <h1 style="font-size:20px">{{ t('rp.nav') }}</h1>
      <button data-help="perm-copy" v-if="others.length && !readOnly" class="btn small" data-testid="perm-copy" @click="copy.open = true; copy.to = []">{{ t('rp.copy') }}</button>
    </div>
    <div v-if="!isOwner()" class="banner warn">{{ t('rp.no_page') }}</div>
    <template v-else>
      <div class="banner info" style="margin-bottom:12px">{{ t('rp.intro') }}
        <span v-if="table?.updated_by" class="small"> {{ t('rp.last', { who: table.updated_by, at: whenText(table.updated_at!) }) }}</span></div>
      <div v-if="error" class="banner bad" style="margin-bottom:12px">{{ error }}</div>
      <div v-if="notice" class="banner ok" style="margin-bottom:12px" data-testid="perm-notice">{{ notice }}</div>

      <div v-if="table?.hq" class="banner" :class="hqLocked ? 'warn' : 'info'" style="margin-bottom:12px" data-testid="perm-hq">
        {{ t(hqLocked ? 'rp.hq_locked' : 'rp.hq_own', { at: table.hq.pushed_at ? whenText(table.hq.pushed_at) : '' }) }}</div>
      <div v-if="table" class="card perm-card">
        <PermGrid :catalog="shown" :model-value="cur" :base="base" :read-only="readOnly"
          :cashier-count="table.cashier_count" :manager-count="table.manager_count" @update:model-value="update" />
        <div v-if="!readOnly" class="perm-foot">
          <span class="grow small muted" data-testid="perm-changes"><template v-if="changes"><span class="chgdot" style="margin:0 6px 0 0"></span>{{ t('rp.changes', { n: changes }) }}</template></span>
          <button class="btn" data-testid="perm-reset" @click="restoreDefaults">{{ t('rp.reset') }}</button>
          <button class="btn" :disabled="!changes" @click="discard">{{ t('rp.discard') }}</button>
          <button data-help="perm-save" class="btn primary" :disabled="!changes || busy" data-testid="perm-save" @click="save">{{ t('rp.save') }}</button>
        </div>
      </div>
    </template>

    <template v-if="copy.open">
      <div class="drawer-mask" @click="copy.open = false"></div>
      <div class="copybox card stack" data-testid="perm-copy-box">
        <h2>{{ t('rp.copy_title') }}</h2>
        <p class="muted small">{{ t('rp.copy_hint') }}</p>
        <label v-for="r in others" :key="r.branch_id" class="check"><input v-model="copy.to" type="checkbox" :value="r.branch_id" />{{ r.branch_name }}</label>
        <div class="row" style="justify-content:flex-end">
          <button class="btn" @click="copy.open = false">{{ t('rp.cancel') }}</button>
          <button class="btn primary" :disabled="!copy.to.length" @click="doCopy">{{ t('rp.copy_go') }}</button>
        </div>
      </div>
    </template>
  </div>
  </div>
</template>

<style scoped>
.perm-card { padding: 0; overflow: hidden; }
.chgdot { display: inline-block; width: 6px; height: 6px; border-radius: 50%; background: var(--brand); margin-inline-start: 6px; vertical-align: middle; }
.perm-foot { position: sticky; bottom: 0; background: #fff; border-top: 1px solid var(--line); padding: 12px 16px; display: flex; gap: 10px; align-items: center; flex-wrap: wrap; }
.drawer-mask { position: fixed; inset: 0; background: rgba(0,0,0,.35); z-index: 40; }
.copybox { position: fixed; left: 50%; top: 20vh; transform: translateX(-50%); width: min(420px, calc(100vw - 32px)); z-index: 41; }
</style>
