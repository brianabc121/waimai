<script setup lang="ts">
// Excel 导入 (快递集运第四批, docs/PARCEL_DESIGN.md §5.6, §5.9, §19): a
// partner warehouse's records of parcels taken in (inbound), or an upstream
// line's steps of batches (steps). The sheet is read first and shown row by
// row (what each becomes, or why not); then the good rows go in, and a row
// that went wrong does not stop the others.
import { computed, ref } from 'vue'
import { upload } from '../../api'
import { has, t } from '../../i18n'
import { latest } from '../../retry'
import { kg, nodeText, parcelBase, type ParcelWarehouse } from '../../parcel'
import './parcelTools'

const props = defineProps<{ kind: 'inbound' | 'steps'; warehouses?: ParcelWarehouse[] }>()
const emit = defineEmits<{ close: []; done: [] }>()

interface Row {
  row: number; tracking?: string; mark?: string; weight_g?: number; l?: number; w?: number; h?: number; shelf?: string; photo_link?: string
  batch?: string; at?: string; node?: string; note?: string; result: string; who?: string; code?: string; error?: string
}
interface Result { rows: Row[]; counts: Record<string, number>; done: boolean }

const file = ref<File | null>(null), res = ref<Result | null>(null), error = ref(''), busy = ref(false)
const wh = ref(props.warehouses?.[0]?.id ?? 0)
const good = computed(() => res.value ? res.value.rows.filter(r => r.result !== 'error' && r.result !== 'had').length : 0)
const path = (apply: boolean) => `${parcelBase()}/import/${props.kind}?apply=${apply ? 1 : 0}${props.kind === 'inbound' && wh.value ? `&warehouse_id=${wh.value}` : ''}`

// one import at a time; once in, the sheet is not read again for another
// warehouse (review 5b80f72 F08-19). A reading (the preview) is of the file
// it was sent for: another file picked while the first is still read takes
// its place, and the first one's rows are dropped when they come. They were
// shown under the second file's name, and 导入 then sent the second file,
// which nobody had looked at (review 21f1e0c F08+F09a+F09b-6). While rows
// are going in, no other file is taken.
const applying = ref(false), turn = latest()
async function send(apply: boolean) {
  if (!file.value || applying.value || res.value?.done) return
  if (apply && busy.value) return
  const f = file.value, mine = turn.next()
  busy.value = true; applying.value = apply; error.value = ''
  try {
    const r = await upload<Result>(path(apply), f)
    if (mine()) { res.value = r; if (apply) emit('done') }
  } catch (e) { if (mine()) error.value = (e as Error).message }
  if (mine()) { busy.value = false; applying.value = false }
}
function pick(e: Event) {
  const el = e.target as HTMLInputElement
  if (applying.value) { el.value = ''; return }
  file.value = el.files?.[0] ?? null
  res.value = null
  if (file.value) void send(false)
}
// why a row cannot be taken, in the page's language when the reason is known
const why = (r: Row) => r.code && r.code !== 'other' && has('jy.im.e.' + r.code) ? t('jy.im.e.' + r.code) : r.error ?? ''
const tone = (r: string) => r === 'error' ? 'bad' : r === 'unknown' || r === 'had' ? 'warn' : 'ok'
const when = (iso?: string) => iso ? iso.slice(0, 16).replace('T', ' ') : ''
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet center wide" data-testid="import-sheet">
      <div class="sheet-head"><b>{{ t(kind === 'inbound' ? 'jy.im.inbound' : 'jy.im.steps') }}</b>
        <button class="btn link" :aria-label="t('close')" @click="emit('close')">×</button></div>
      <div class="sheet-body">
        <p class="muted small">{{ t(kind === 'inbound' ? 'jy.im.inbound_sub' : 'jy.im.steps_sub') }}</p>
        <div class="row wrap">
          <a class="btn small" :href="`/api/v1${parcelBase()}/import/${kind}/template`" download data-testid="import-template">{{ t('jy.im.template') }}</a>
          <label v-if="kind === 'inbound' && (warehouses?.length ?? 0) > 1" class="field inline"><span>{{ t('jy.d.warehouse') }}</span>
            <select v-model.number="wh" :disabled="busy || !!res?.done" @change="file && send(false)"><option v-for="w in warehouses" :key="w.id" :value="w.id">{{ w.name }}</option></select></label>
          <label class="btn small primary"><input type="file" accept=".xlsx" hidden :disabled="applying" data-testid="import-file" @change="pick" />{{ t('jy.im.choose') }}</label>
          <span v-if="file" class="small muted">{{ file.name }}</span>
        </div>
        <div v-if="error" class="banner bad" data-testid="import-error">{{ error }}</div>
        <template v-if="res">
          <div class="counts small" data-testid="import-counts">
            <span v-for="(n, k) in res.counts" :key="k" class="pill" :class="tone(String(k))" :data-result="k">{{ t('jy.im.r.' + k) }} {{ n }}</span>
          </div>
          <div class="scroll">
            <table class="data compact">
              <tbody>
                <tr v-for="r in res.rows" :key="r.row" data-testid="import-row" :data-result="r.result">
                  <td class="muted small">{{ r.row }}</td>
                  <template v-if="kind === 'inbound'">
                    <td class="mono">{{ r.tracking }}</td>
                    <td class="small">{{ r.weight_g ? kg(r.weight_g) : '' }}<template v-if="r.l"> · {{ r.l }}×{{ r.w }}×{{ r.h }}</template><template v-if="r.shelf"> · {{ r.shelf }}</template></td>
                  </template>
                  <template v-else>
                    <td class="mono">{{ r.batch }}</td>
                    <td class="small">{{ when(r.at) }} · {{ r.node ? nodeText(r.node) : '' }}<template v-if="r.note"> · {{ r.note }}</template></td>
                  </template>
                  <td class="small"><span class="pill" :class="tone(r.result)">{{ t('jy.im.r.' + r.result) }}</span>
                    <span v-if="r.who" class="who">{{ r.who }}</span><div v-if="r.error" class="bad-t">{{ why(r) }}</div></td>
                </tr>
              </tbody>
            </table>
          </div>
        </template>
      </div>
      <div class="sheet-foot">
        <span v-if="res?.done" class="ok-t" data-testid="import-done">{{ t('jy.im.done') }}</span>
        <button v-else class="btn primary block" :disabled="busy || !res || !good" data-testid="import-go" @click="send(true)">{{ t('jy.im.go', { n: good }) }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.wide { max-width: 760px; width: 100%; }
.counts { display: flex; gap: 6px; flex-wrap: wrap; margin: 8px 0; }
.scroll { max-height: 50vh; overflow: auto; }
.field.inline { display: flex; align-items: center; gap: 6px; margin: 0; }
.bad-t { color: var(--red, #c0392b); }
.who { margin-left: 6px; }
.ok-t { color: #16a34a; font-weight: 600; }
.pill.ok { background: #e7f6ec; color: #16653a; } .pill.warn { background: #fff4e0; color: #a15c07; } .pill.bad { background: #fde8e8; color: #b42318; }
</style>
