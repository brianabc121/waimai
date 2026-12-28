<script setup lang="ts">
// 黄页 › 导入 (docs/OPS_API_DESIGN.md YY65, mockup 07): what the platform's
// keys put in that may be an entry there already (the same number, or a like
// name within 100 m, HY20), as it came, beside the ones it may be. Merging
// fills in only what that entry lacks; one that is not the same place goes
// in as its own; or it is dropped. The decided ones stay to look back on.
import { ref, watch } from 'vue'
import { ApiError } from '../../../api'
import { t } from '../../../i18n'
import { fmtDate, fmtDateTime } from '../util'
import { adminYpHeld, createYpHeld, dropYpHeld, mergeYpHeld, type AdminYpHeld } from './ypAdmin'

const emit = defineEmits<{ (e: 'changed'): void }>()
const STATUSES = ['pending', 'merged', 'created', 'dropped'] as const
const status = ref<typeof STATUSES[number]>('pending')
const list = ref<AdminYpHeld[]>([]), more = ref(false), error = ref(''), note = ref(''), busy = ref(0)
const notes = ref<Record<number, string>>({})
const say = (e: unknown) => e instanceof ApiError ? e.message : String(e)
let asked = 0
async function load(next = false) {
  const n = ++asked
  try {
    const r = await adminYpHeld(status.value, next ? list.value.length : 0)
    if (n !== asked) return
    list.value = next ? [...list.value, ...r.held] : r.held; more.value = r.more; error.value = ''
  } catch (e) { if (n === asked) error.value = say(e) }
}
watch(status, () => { note.value = ''; void load() }, { immediate: true })

const field = (f: string) => t('ad.yp.ip.f.' + f)
async function act(h: AdminYpHeld, what: 'merge' | 'create' | 'drop', code = '') {
  if (busy.value) return
  if (what === 'drop' && !window.confirm(t('ad.yp.ip.drop_q', { name: h.input.name }))) return
  busy.value = h.id; note.value = ''; error.value = ''
  const why = (notes.value[h.id] ?? '').trim()
  try {
    if (what === 'merge') {
      const m = (await mergeYpHeld(h.id, code, why)).merged
      note.value = m.filled.length ? t('ad.yp.ip.merged', { code: m.code, what: m.filled.map(field).join('、') }) : t('ad.yp.ip.merged_none', { code: m.code })
    } else if (what === 'create') {
      note.value = t('ad.yp.ip.created', { code: (await createYpHeld(h.id, why)).entry.code })
    } else {
      await dropYpHeld(h.id, why); note.value = t('ad.yp.ip.dropped')
    }
    list.value = list.value.filter(x => x.id !== h.id)
    // the page is done, there are more waiting
    if (!list.value.length && more.value) await load()
    emit('changed')
  } catch (e) { error.value = say(e) } finally { busy.value = 0 }
}
const where = (h: AdminYpHeld) => [h.input.address, ...(h.input.phones ?? [])].filter(Boolean).join(' · ')
</script>

<template>
  <div class="cyi" data-testid="cyy-imports">
    <p class="small muted">{{ t('ad.yp.ip.note') }}</p>
    <div class="tabs cyi-st">
      <button v-for="s in STATUSES" :key="s" type="button" :class="{ on: status === s }" :data-status="s" @click="status = s">{{ t('ad.yp.ip.st.' + s) }}</button>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="cyi-note" @click="note = ''">{{ note }}</div>
    <div class="card">
      <div v-if="!list.length" class="muted small none">{{ status === 'pending' ? t('ad.yp.ip.none') : t('ad.yp.ip.none_done') }}</div>
      <table v-else class="cyi-table">
        <thead><tr><th>{{ t('ad.yp.ip.c_in') }}</th><th>{{ t('ad.yp.ip.c_same') }}</th><th>{{ t('ad.yp.ip.c_why') }}</th><th></th></tr></thead>
        <tbody>
          <template v-for="h in list" :key="h.id">
            <tr v-for="(s, i) in (h.same.length ? h.same : [null])" :key="h.id + '-' + i" data-testid="cyi-row" :data-id="h.id" :class="{ first: i === 0 }">
              <td v-if="i === 0" :rowspan="Math.max(h.same.length, 1)">
                <b>{{ h.input.name }}</b><small>{{ h.input.category }}<template v-if="where(h)"> · {{ where(h) }}</template></small>
                <small class="muted">{{ t('ad.yp.ip.key', { name: h.key_name }) }}<template v-if="h.job_id"> · {{ t('ad.yp.ip.job', { id: h.job_id }) }}</template>
                  <template v-if="h.ref"> · {{ h.ref }}</template> · {{ fmtDateTime(h.created_at) }}</small>
                <template v-if="status === 'pending'">
                  <input v-model="notes[h.id]" maxlength="200" :placeholder="t('ad.yp.ip.note_ph')" data-testid="cyi-why" />
                  <div class="acts">
                    <button type="button" class="btn small" :disabled="!!busy" data-testid="cyi-create" @click="act(h, 'create')">{{ t('ad.yp.ip.create') }}</button>
                    <button type="button" class="btn small bad" :disabled="!!busy" data-testid="cyi-drop" @click="act(h, 'drop')">{{ t('ad.yp.ip.drop') }}</button>
                  </div>
                </template>
                <small v-else class="muted">{{ t('ad.yp.ip.st.' + h.status) }}<template v-if="h.code"> · {{ h.code }}</template>
                  <template v-if="h.decided_at"> · {{ t('ad.yp.ip.decided', { who: h.decided_by ?? '', d: fmtDate(h.decided_at) }) }}</template>
                  <template v-if="h.note"> · {{ h.note }}</template></small>
              </td>
              <td><template v-if="s"><a :href="'/directory/' + s.code" target="_blank" rel="noopener"><b>{{ s.name }}</b></a>
                <small>{{ [s.area, s.code, s.claimed ? t('ad.yp.ip.claimed') : t('ad.yp.ip.unclaimed')].filter(Boolean).join(' · ') }}</small></template>
                <span v-else class="muted">—</span></td>
              <td><small v-if="s">{{ t('ad.yp.ip.why.' + s.why) }}</small></td>
              <td class="end"><button v-if="s && status === 'pending'" type="button" class="btn small primary" :disabled="!!busy || s.claimed"
                data-testid="cyi-merge" :data-code="s.code" @click="act(h, 'merge', s.code)">{{ t('ad.yp.ip.merge') }}</button></td>
            </tr>
          </template>
        </tbody>
      </table>
      <button v-if="more" type="button" class="btn link small more" @click="load(true)">{{ t('ad.yp.more', { n: 20 }) }}</button>
    </div>
  </div>
</template>

<style scoped>
.cyi { display: grid; gap: 10px; }
.cyi p { margin: 0; }
.cyi-st { justify-self: start; }
.cyi-table { width: 100%; border-collapse: collapse; font-size: 13px; }
.cyi-table th { text-align: start; font-weight: 500; color: var(--muted); padding: 6px 8px; border-bottom: 1px solid #eee; }
.cyi-table td { padding: 8px; vertical-align: top; }
.cyi-table tr.first td { border-top: 1px solid #f0f0f0; }
.cyi-table small { display: block; color: var(--muted); }
.cyi-table input { width: 100%; margin-top: 6px; }
.acts { display: flex; gap: 6px; flex-wrap: wrap; margin-top: 6px; }
.end { text-align: end; white-space: nowrap; }
.none { padding: 12px; }
.more { margin-top: 8px; }
</style>
