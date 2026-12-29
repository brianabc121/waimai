<script setup lang="ts">
// 开放平台 → 额度规则 (docs/OPEN_API_DESIGN.md §8.2, Q17): the defaults every
// key and merchant gets, and the rules of one merchant or one key. A change
// applies at once on this server, within a minute on the others.
import './openAdminStrings'
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { del, get, put } from '../../api'
import { t } from '../../i18n'
import { count, fmtDateTime, qs } from './util'

interface Limit { rate: number; burst: number }
interface Rule { scope: string; scope_id: number; layer: string; rate: number; burst: number; note: string; updated_by: string; updated_at: string; name: string }
interface Page { layers: string[]; design: Record<string, Limit>; defaults: Record<string, Limit>; rules: Rule[]; sandbox: boolean
  partner_layers: string[]; partner_design: Record<string, Limit>; partner_defaults: Record<string, Limit> }

const route = useRoute()
const page = ref<Page | null>(null), error = ref(''), busy = ref(false), saved = ref('')
// the layers whose bucket is a burst (the others count, or run at once)
const BUCKETS = ['read', 'write', 'heavy', 'merchant', 'merchant_heavy', 'push', 'push_store', 'calls', 'catalog']
// a delivery platform's own layers (§7.9): the defaults of these are set here
// too; its 15 minutes and at-a-time are a key's unless set for it alone
const PARTNER_ONLY = ['push', 'push_store', 'calls', 'catalog']
async function load() {
  try { page.value = await get<Page>('/admin/open-limits'); error.value = '' } catch (e) { error.value = (e as Error).message }
}
onMounted(async () => {
  await load()
  // from a caller's "调额度": a rule of that key, ready to fill in
  if (route.query.scope === 'key' || route.query.scope === 'merchant' || route.query.scope === 'partner') {
    Object.assign(f, { scope: route.query.scope, scope_id: String(route.query.id ?? ''), layer: route.query.scope === 'partner' ? 'push' : 'read', rate: '', burst: '', note: '' })
    editing.value = true
  }
})

const f = reactive({ scope: 'default', scope_id: '', layer: 'read', rate: '', burst: '', note: '' })
const editing = ref(false)
// what the form could not do is the form's: gone when it opens or closes (review d70f746 F13-7)
// (not when the page's own reading failed before it opened: nothing said why it was empty, review bea0966 F20…F13-14)
watch(editing, on => { if (!on || page.value) error.value = '' })
const overrides = computed(() => (page.value?.rules ?? []).filter(r => r.scope !== 'default'))
const defaultRule = (layer: string) => page.value?.rules.find(r => r.scope === 'default' && r.layer === layer)
// the layers a rule of this scope may set
const layersOf = (scope: string) => scope === 'partner' ? page.value?.partner_layers ?? []
  : scope === 'default' ? [...page.value?.layers ?? [], ...PARTNER_ONLY] : page.value?.layers ?? []
watch(() => f.scope, sc => { if (!layersOf(sc).includes(f.layer)) f.layer = layersOf(sc)[0] ?? 'read' })
function edit(scope: string, scopeId: number, layer: string) {
  const r = page.value?.rules.find(x => x.scope === scope && x.scope_id === scopeId && x.layer === layer)
  const now = scope === 'default' ? (PARTNER_ONLY.includes(layer) ? page.value?.partner_defaults[layer] : page.value?.defaults[layer]) : undefined
  Object.assign(f, { scope, scope_id: scopeId ? String(scopeId) : '', layer, rate: String(r?.rate ?? now?.rate ?? ''),
    burst: BUCKETS.includes(layer) ? String(r?.burst ?? now?.burst ?? '') : '', note: r?.note ?? '' })
  editing.value = true; saved.value = ''; error.value = ''
}
// whole numbers only: "5,000" or "5k" read with Number() is NaN, sent as null
// and kept as 0, which is "no limit" on two of the layers (review 21f1e0c F13-1)
const whole = (s: string) => /^\d+$/.test(s.trim())
async function save() {
  saved.value = ''
  if (!whole(f.rate) || BUCKETS.includes(f.layer) && f.burst.trim() !== '' && !whole(f.burst)) { error.value = t('ad.ol.bad_number'); return }
  busy.value = true; error.value = ''
  try {
    page.value = await put<Page>('/admin/open-limits', { scope: f.scope, scope_id: Number(f.scope_id) || 0, layer: f.layer,
      rate: Number(f.rate.trim()), burst: BUCKETS.includes(f.layer) ? Number(f.burst.trim()) || 0 : 0, note: f.note })
    editing.value = false; saved.value = t('saved')
  } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
async function remove(r: { scope: string; scope_id: number; layer: string }) {
  if (!confirm(t('ad.ol.remove_confirm'))) return
  busy.value = true; error.value = ''
  try { page.value = await del<Page>('/admin/open-limits' + qs({ scope: r.scope, scope_id: r.scope_id, layer: r.layer })) } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
// (0 on the two counted layers is "no limit", not "none allowed": review 21f1e0c F13-3)
const NO_LIMIT_AT_0 = ['quarter', 'merchant_daily']
const show = (l?: Limit, layer = '') => !l ? '—' : BUCKETS.includes(layer) ? `${count(l.rate)} / ${count(l.burst)}`
  : !l.rate && NO_LIMIT_AT_0.includes(layer) ? t('ad.ol.nolimit') : count(l.rate)
</script>

<template>
  <div class="adm-page">
    <div class="banner info">{{ t('ad.ol.intro') }}</div>
    <div v-if="page?.sandbox" class="banner warn">{{ t('ad.ol.sandbox') }}</div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="saved" class="banner ok" data-testid="ol-saved">{{ saved }}</div>
    <template v-if="page">
      <div class="card flush">
        <div class="head"><h2>{{ t('ad.ol.defaults') }}</h2></div>
        <table class="data" data-testid="ol-defaults">
          <thead><tr><th></th><th class="right">{{ t('ad.ol.design') }}</th><th class="right">{{ t('ad.ol.now') }}</th><th>{{ t('ad.ol.note') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="l in page.layers" :key="l" :data-layer="l">
              <td>{{ t('ad.ol.layer.' + l) }}</td>
              <td class="right num muted">{{ show(page.design[l], l) }}</td>
              <td class="right num"><b v-if="defaultRule(l)">{{ show(page.defaults[l], l) }}</b><template v-else>{{ show(page.defaults[l], l) }}</template></td>
              <td class="small muted">{{ defaultRule(l)?.note }}<span v-if="defaultRule(l)"> · {{ t('ad.ol.by', { who: defaultRule(l)!.updated_by || '—', at: fmtDateTime(defaultRule(l)!.updated_at) }) }}</span></td>
              <td class="acts"><button class="btn small" :data-testid="'ol-edit-' + l" @click="edit('default', 0, l)">{{ t('ad.ol.edit') }}</button>
                <button v-if="defaultRule(l)" class="btn small" :disabled="busy" @click="remove({ scope: 'default', scope_id: 0, layer: l })">{{ t('ad.ol.remove') }}</button></td>
            </tr>
          </tbody>
        </table>
      </div>

      <div class="card flush">
        <div class="head"><h2>{{ t('ad.ol.partner_defaults') }}</h2><span class="muted small">{{ t('ad.ol.partner_hint') }}</span></div>
        <table class="data" data-testid="ol-partner-defaults">
          <thead><tr><th></th><th class="right">{{ t('ad.ol.design') }}</th><th class="right">{{ t('ad.ol.now') }}</th><th>{{ t('ad.ol.note') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="l in page.partner_layers" :key="l" :data-layer="l">
              <td>{{ t('ad.ol.layer.' + l) }}</td>
              <td class="right num muted">{{ show(page.partner_design[l], l) }}</td>
              <td class="right num"><b v-if="PARTNER_ONLY.includes(l) && defaultRule(l)">{{ show(page.partner_defaults[l], l) }}</b><template v-else>{{ show(page.partner_defaults[l], l) }}</template></td>
              <td class="small muted"><template v-if="PARTNER_ONLY.includes(l) && defaultRule(l)">{{ defaultRule(l)?.note }} · {{ t('ad.ol.by', { who: defaultRule(l)!.updated_by || '—', at: fmtDateTime(defaultRule(l)!.updated_at) }) }}</template>
                <template v-else-if="!PARTNER_ONLY.includes(l)">{{ t('ad.ol.partner_own') }}</template></td>
              <td class="acts"><button v-if="PARTNER_ONLY.includes(l)" class="btn small" :data-testid="'ol-edit-' + l" @click="edit('default', 0, l)">{{ t('ad.ol.edit') }}</button>
                <button v-if="PARTNER_ONLY.includes(l) && defaultRule(l)" class="btn small" :disabled="busy" @click="remove({ scope: 'default', scope_id: 0, layer: l })">{{ t('ad.ol.remove') }}</button></td>
            </tr>
          </tbody>
        </table>
      </div>

      <div class="card flush">
        <div class="head"><h2>{{ t('ad.ol.overrides') }}</h2>
          <button class="btn small" data-testid="ol-add" @click="Object.assign(f, { scope: 'key', scope_id: '', layer: 'read', rate: '', burst: '', note: '' }); editing = true">{{ t('ad.ol.add') }}</button></div>
        <table class="data" data-testid="ol-rules">
          <thead><tr><th>{{ t('ad.ol.scope') }}</th><th></th><th>{{ t('ad.ol.which') }}</th><th class="right">{{ t('ad.ol.rate') }}</th><th>{{ t('ad.ol.note') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="r in overrides" :key="r.scope + r.scope_id + r.layer" :data-rule="`${r.scope}:${r.scope_id}:${r.layer}`">
              <td>{{ t('ad.ol.scope.' + r.scope) }} <span class="muted">#{{ r.scope_id }}</span></td>
              <td>{{ r.name || '—' }}</td>
              <td>{{ t('ad.ol.layer.' + r.layer) }}</td>
              <td class="right num">{{ show(r, r.layer) }}</td>
              <td class="small muted">{{ r.note }} · {{ t('ad.ol.by', { who: r.updated_by || '—', at: fmtDateTime(r.updated_at) }) }}</td>
              <td class="acts"><button class="btn small" @click="edit(r.scope, r.scope_id, r.layer)">{{ t('ad.ol.edit') }}</button>
                <button class="btn small" :disabled="busy" :data-testid="`ol-remove-${r.scope}-${r.scope_id}-${r.layer}`" @click="remove(r)">{{ t('ad.ol.remove') }}</button></td>
            </tr>
            <tr v-if="!overrides.length"><td colspan="6" class="muted">{{ t('ad.ol.none') }}</td></tr>
          </tbody>
        </table>
      </div>
    </template>

    <template v-if="editing">
      <div class="adm-mask" @click="!busy && (editing = false)"></div>
      <aside class="adm-drawer" role="dialog" aria-modal="true" data-testid="ol-form">
        <div class="dh row"><b class="grow">{{ t(f.scope === 'default' ? 'ad.ol.defaults' : 'ad.ol.add') }}</b><button class="btn small" @click="editing = false">×</button></div>
        <form class="db olf" @submit.prevent="save">
          <label v-if="f.scope !== 'default'">{{ t('ad.ol.scope') }}
            <select v-model="f.scope" data-testid="ol-scope"><option value="merchant">{{ t('ad.ol.scope.merchant') }}</option><option value="key">{{ t('ad.ol.scope.key') }}</option>
              <option value="partner">{{ t('ad.ol.scope.partner') }}</option></select></label>
          <label v-if="f.scope !== 'default'">{{ t('ad.ol.scope_id') }}<input v-model="f.scope_id" inputmode="numeric" required data-testid="ol-scope-id" /></label>
          <label>{{ t('ad.ol.which') }}
            <select v-model="f.layer" data-testid="ol-layer"><option v-for="l in layersOf(f.scope)" :key="l" :value="l">{{ t('ad.ol.layer.' + l) }}</option></select></label>
          <label>{{ t('ad.ol.rate') }}<input v-model="f.rate" inputmode="numeric" required data-testid="ol-rate" /></label>
          <p v-if="f.layer === 'quarter' || f.layer === 'merchant_daily'" class="small muted" data-testid="ol-zero-hint">{{ t('ad.ol.zero_hint') }}</p>
          <p v-else-if="f.layer === 'concurrent'" class="small muted" data-testid="ol-zero-hint">{{ t('ad.ol.conc_hint') }}</p>
          <label v-if="BUCKETS.includes(f.layer)">{{ t('ad.ol.burst') }}<input v-model="f.burst" inputmode="numeric" data-testid="ol-burst" /></label>
          <p v-if="BUCKETS.includes(f.layer)" class="small muted" data-testid="ol-burst-hint">{{ t('ad.ol.burst_hint') }}</p>
          <label>{{ t('ad.ol.note') }}<input v-model="f.note" maxlength="200" data-testid="ol-note" /></label>
          <div v-if="error" class="banner bad small">{{ error }}</div>
          <div class="row" style="gap:8px"><button class="btn primary" :disabled="busy" data-testid="ol-save">{{ t('ad.ol.save') }}</button></div>
        </form>
      </aside>
    </template>
  </div>
</template>

<style scoped>
.olf { display: grid; gap: 10px; align-content: start; }
.olf label { display: grid; gap: 4px; font-size: 13px; font-weight: 600; }
</style>
