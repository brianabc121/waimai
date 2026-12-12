<script setup lang="ts">
// The head office's store role permissions (docs/CHAIN_DESIGN.md §11.3,
// Q22, mockup 12 bottom right): one table of what managers and order takers
// may do, sent down to every store; the boss picks whether a store's owner
// may change theirs afterwards (default no).
import { computed, onMounted, reactive, ref } from 'vue'
import { get, put } from '../../api'
import { t, whenText } from '../../i18n'
import { currentHQ, hqCan, session } from '../../session'
import { hqError } from '../../hq'
import { type HQPerms } from '../../hqStaff'
import PermGrid, { type PermTable } from '../staff/PermGrid.vue'

const hq = computed(() => currentHQ()!)
const data = ref<HQPerms | null>(null)
const cur = reactive<PermTable>({ cashier: [], manager: [] })
const own = ref(false)
const from = ref(0)
const error = ref(''), notice = ref(''), busy = ref(false)
const readOnly = computed(() => !hqCan('hq.perms') || !!session.user?.is_platform_admin)

function set(d: HQPerms) { data.value = d; cur.cashier = [...d.cashier]; cur.manager = [...d.manager]; own.value = d.store_own; from.value = d.from }
async function load() {
  error.value = ''
  try { set(await get<HQPerms>(`/hq/${hq.value.merchant_id}/perms${from.value ? `?from=${from.value}` : ''}`)) } catch (e) { error.value = hqError(e) }
}
onMounted(load)
const base = computed<PermTable | null>(() => data.value ? { cashier: data.value.cashier, manager: data.value.manager } : null)
function update(v: PermTable) { cur.cashier = v.cashier; cur.manager = v.manager }
const fromName = computed(() => data.value?.stores.find(s => s.branch_id === data.value?.from)?.name ?? '')

async function push() {
  const n = data.value?.stores.length ?? 0
  if (!window.confirm(t('ls.pm.push_q', { n }))) return
  busy.value = true; error.value = ''; notice.value = ''
  try {
    set(await put<HQPerms>(`/hq/${hq.value.merchant_id}/perms`, { cashier: cur.cashier, manager: cur.manager, store_own: own.value }))
    notice.value = t('ls.pm.pushed', { n })
  } catch (e) { error.value = hqError(e) }
  busy.value = false
}
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="hq-perms">
    <div class="ox-head">
      <div><h1>{{ t('ls.nav.perms') }}</h1><p class="ox-sub">{{ t('ls.pm.sub') }}</p></div>
      <div class="ox-acts"><span v-if="data?.pushed_at" class="small muted" data-testid="hq-perms-last">{{ t('ls.pm.last', { at: whenText(data.pushed_at), who: data.updated_by ?? '' }) }}</span></div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="hq-perms-notice">{{ notice }}</div>
    <div v-if="data && !data.set" class="banner info hq-perms-first" data-testid="hq-perms-first">
      <span>{{ t('ls.pm.first', { store: fromName }) }}</span>
      <label class="row" style="gap:8px">{{ t('ls.pm.from') }}
        <select v-model.number="from" data-testid="hq-perms-from" @change="load">
          <option v-for="s in data.stores" :key="s.branch_id" :value="s.branch_id">{{ s.name }}</option>
        </select></label>
    </div>

    <div v-if="data" class="hq-perms-grid">
      <section class="ox-panel flush">
        <PermGrid :catalog="data.catalog" :model-value="cur" :base="base" :read-only="readOnly" @update:model-value="update" />
      </section>
      <aside class="stack hq-perms-side">
        <section class="ox-panel">
          <h3>{{ t('ls.pm.own') }}</h3>
          <div class="hq-seg" role="radiogroup">
            <button type="button" :class="{ on: !own }" :disabled="readOnly" data-own="no" @click="own = false">{{ t('ls.pm.own_no') }}</button>
            <button type="button" :class="{ on: own }" :disabled="readOnly" data-own="yes" @click="own = true">{{ t('ls.pm.own_yes') }}</button>
          </div>
          <p class="small muted">{{ t(own ? 'ls.pm.own_yes_hint' : 'ls.pm.own_no_hint') }}</p>
          <p class="small">{{ t('ls.pm.counts', { m: cur.manager.length, c: cur.cashier.length }) }}</p>
          <div class="banner info small">{{ t('ls.pm.area_note') }}</div>
          <button v-if="!readOnly" class="btn primary" style="width:100%;margin-top:10px" :disabled="busy" data-testid="hq-perms-push" @click="push">{{ t('ls.pm.push') }}</button>
        </section>
        <section class="ox-panel" data-testid="hq-perms-stores">
          <h3>{{ t('ls.pm.stores') }}</h3>
          <div v-for="s in data.stores" :key="s.branch_id" class="row between hq-perms-store" :data-store="s.branch_id" :data-same="s.same">
            <span>{{ s.name }}</span><span class="small" :class="s.same ? 'ok' : 'warn'">{{ s.same ? t('ls.pm.same') : t('ls.pm.diff', { n: s.diff }) }}</span>
          </div>
        </section>
      </aside>
    </div>
  </div>
  </div>
</template>

<style>
.hq-perms-grid { display: grid; grid-template-columns: minmax(0, 1fr) 300px; gap: 14px; align-items: start; }
@media (max-width: 1000px) { .hq-perms-grid { grid-template-columns: 1fr; } }
.hq-perms-side { gap: 14px; }
.hq-perms-side .ox-panel { margin: 0; }
.hq-perms-first { display: flex; flex-wrap: wrap; gap: 8px 16px; align-items: center; justify-content: space-between; }
.hq-perms-first select { width: auto; background: #fff; }
.hq-perms-store { padding: 6px 0; border-top: 1px solid var(--line); }
.hq-perms-store .ok { color: #1a7f37; } .hq-perms-store .warn { color: #b45309; }
</style>
