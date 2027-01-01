<script setup lang="ts">
// 进阶功能 of the platform (docs/MERCHANT_FEATURES_DESIGN.md §11, GJ18, §21.8,
// 图 08): what a new store of each kind opens with, the features not offered
// (kept by the stores that have them, or turned off for them as their
// owners would), and how many stores use each.
import { computed, onMounted, ref } from 'vue'
import { ApiError, get, put } from '../../api'
import { t } from '../../i18n'
import { featureName } from '../features/featureStrings'
import './featureAdminStrings'
import type { PlatformFeature, PlatformFeatures, StoreKind } from './types'
import { fmtDateTime } from './util'

type Open = 'open' | 'keep' | 'off'
interface Line { key: string; new_for: StoreKind[]; open: Open }

const p = ref<PlatformFeatures | null>(null), lines = ref<Record<string, Line>>({})
const error = ref(''), saving = ref(false), saved = ref(false)
const done = ref<Pick<PlatformFeatures, 'turned_off' | 'turned_on' | 'skipped'> | null>(null)

const openOf = (f: PlatformFeature): Open => (!f.closed ? 'open' : f.closed_off ? 'off' : 'keep')
function take(v: PlatformFeatures) {
  p.value = v
  lines.value = Object.fromEntries(v.features.map(f => [f.key, { key: f.key, new_for: [...f.new_for], open: openOf(f) }]))
}
onMounted(async () => {
  try { take(await get<PlatformFeatures>('/admin/features')) } catch (e) { error.value = (e as Error).message }
})

const groups = computed(() => (p.value?.groups ?? []).map(g => ({ g, list: (p.value?.features ?? []).filter(f => f.group === g) }))
  .filter(x => x.list.length > 0))
const changed = computed(() => (p.value?.features ?? []).filter(f => {
  const l = lines.value[f.key]
  return l && (l.open !== openOf(f) || [...l.new_for].sort().join() !== [...f.new_for].sort().join())
}))

function toggle(f: PlatformFeature, k: StoreKind) {
  const l = lines.value[f.key]
  l.new_for = l.new_for.includes(k) ? l.new_for.filter(x => x !== k) : [...l.new_for, k]
  saved.value = false
}

function errText(e: unknown): string {
  if (!(e instanceof ApiError)) return (e as Error).message
  const d = (e.details ?? {}) as { key?: string; kind?: string; needed_by?: string }
  if (d.needed_by && d.key) return t('gjp.err.needs', { a: featureName(d.needed_by), b: featureName(d.key) })
  if (d.kind && d.key) return `${featureName(d.key)}：${t('gjp.err.kind')}`
  if (d.key) return `${featureName(d.key)}：${t('gjp.err.closed_new')}`
  return e.message
}

async function save() {
  if (!p.value || saving.value || changed.value.length === 0) return
  saving.value = true; error.value = ''; saved.value = false
  try {
    const features = changed.value.map(f => {
      const l = lines.value[f.key]
      return { key: f.key, new_for: l.open === 'open' ? l.new_for : [], closed: l.open !== 'open', closed_off: l.open === 'off' }
    })
    const v = await put<PlatformFeatures>('/admin/features', { features })
    take(v); saved.value = true
    done.value = { turned_off: v.turned_off, turned_on: v.turned_on, skipped: v.skipped }
  } catch (e) { error.value = errText(e) } finally { saving.value = false }
}

const whyText = (s: PlatformFeatures['skipped'][number]) => s.why === 'needed'
  ? t('gjp.why.needed', { names: (s.check?.needed_by ?? []).map(featureName).join('、') }) : t('gjp.why.' + s.why)
</script>

<template>
  <div class="card gjp" data-testid="gjp">
    <div class="head"><h2>{{ t('gjp.title') }}</h2></div>
    <p class="small muted" style="margin:0 0 8px">{{ t('gjp.sub') }}</p>
    <div v-if="error" class="banner bad" data-testid="gjp-error">{{ error }}</div>
    <div v-if="done && (done.turned_off || done.turned_on || done.skipped.length)" class="banner" data-testid="gjp-done">
      <span v-if="done.turned_off">{{ t('gjp.done_off', { n: done.turned_off }) }}。</span>
      <span v-if="done.turned_on">{{ t('gjp.done_on', { n: done.turned_on }) }}。</span>
      <template v-if="done.skipped.length">
        <span>{{ t('gjp.skipped', { n: done.skipped.length }) }}</span>
        <ul class="gjp-skip">
          <li v-for="s in done.skipped" :key="s.key + s.branch_id" data-testid="gjp-skipped" :data-branch="s.branch_id">
            {{ featureName(s.key) }} · {{ s.merchant_name }} · {{ s.branch_name }}：{{ whyText(s) }}</li>
        </ul>
      </template>
    </div>
    <div v-if="p" class="gjp-wrap">
      <table class="data gjp-table">
        <thead><tr><th>{{ t('gjp.c.feature') }}</th>
          <th v-for="k in p.kinds" :key="k" class="center">{{ t('gjp.c.new') }}<div class="small muted">{{ t('gjp.k.' + k) }}</div></th>
          <th>{{ t('gjp.c.open') }}</th><th class="right">{{ t('gjp.c.use') }}</th><th class="right">{{ t('gjp.c.30') }}</th><th class="right">{{ t('gjp.c.tips') }}</th></tr></thead>
        <tbody v-for="x in groups" :key="x.g">
          <tr class="gjp-g"><td :colspan="p.kinds.length + 5">{{ t('gj.g.' + x.g) }}</td></tr>
          <tr v-for="f in x.list" :key="f.key" data-testid="gjp-row" :data-key="f.key" :data-open="lines[f.key].open">
            <td><b>{{ featureName(f.key) }}</b> <span v-if="f.money" class="tag">{{ t('gjp.money') }}</span>
              <div v-if="f.gone" class="small muted">{{ t('gjp.gone') }}</div>
              <div v-else-if="lines[f.key].open === 'off' && openOf(f) !== 'off'" class="small gjp-warn" data-testid="gjp-warn">{{ t('gjp.off_warn') }}</div></td>
            <td v-for="k in p.kinds" :key="k" class="center">
              <input v-if="f.kinds.includes(k)" type="checkbox" :checked="lines[f.key].new_for.includes(k)" :disabled="lines[f.key].open !== 'open' || f.gone"
                :aria-label="`${featureName(f.key)} · ${t('gjp.k.' + k)}`" :data-kind="k" data-testid="gjp-new" @change="toggle(f, k)" />
              <span v-else class="muted">—</span></td>
            <td><select v-model="lines[f.key].open" data-testid="gjp-open" :aria-label="`${featureName(f.key)} · ${t('gjp.c.open')}`" @change="saved = false">
              <option value="open">{{ t('gjp.o.open') }}</option><option value="keep">{{ t('gjp.o.keep') }}</option><option value="off">{{ t('gjp.o.off') }}</option>
            </select></td>
            <td class="right num" data-testid="gjp-use">{{ t('gjp.use', { n: f.on, m: f.stores }) }}</td>
            <td class="right num small" data-testid="gjp-30">{{ t('gjp.30', { a: f.opened_30, b: f.closed_30 }) }}</td>
            <td class="right num small" data-testid="gjp-tips">{{ t('gjp.tips', { a: f.tips_30, b: f.looks_30, c: f.nos_30 }) }}</td>
          </tr>
        </tbody>
      </table>
    </div>
    <div v-if="p" class="gjp-foot">
      <span class="small muted">{{ t('gjp.stats_note') }}</span>
      <span class="grow"></span>
      <span v-if="p.updated_by" class="small muted">{{ t('gjp.updated', { who: p.updated_by, time: fmtDateTime(p.updated_at) }) }}</span>
      <span v-if="saved" class="small" style="color:var(--ok)" data-testid="gjp-saved">✓ {{ t('gjp.saved') }}</span>
      <button type="button" class="btn primary" :disabled="saving || changed.length === 0" data-testid="gjp-save" @click="save">{{ t('gjp.save') }}</button>
    </div>
  </div>
</template>

<style scoped>
.gjp { margin-top: 16px; }
.gjp-wrap { overflow-x: auto; }
.gjp-table td, .gjp-table th { vertical-align: top; }
.gjp-table .center { text-align: center; }
.gjp-g td { background: var(--bg-soft, #f7f7f7); font-weight: 600; font-size: 13px; }
.gjp-warn { color: var(--warn, #b26a00); max-width: 360px; }
.gjp-skip { margin: 4px 0 0; padding-inline-start: 18px; }
.gjp-foot { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; margin-top: 10px; }
.gjp-foot .grow { flex: 1; }
</style>
