<script setup lang="ts">
// Excel 批量导入房源 (docs/HOMES_DESIGN.md FY53, §23.11): the sheet read
// first and shown row by row (what each becomes, or why not); then the good
// rows listed as from the form, a row that went wrong not stopping the others.
import { computed, ref } from 'vue'
import { t } from '../../../i18n'
import { latest } from '../../../retry'
import { houseMoney } from '../../../homes'
import { houseTemplateURL, importHomes, importWhy, type HouseImport, type HouseImportRow } from '../../../homesImport'
import { storeHomesError } from '../../../storeHomes'

const props = defineProps<{ bid: number }>()
// close: whether homes are going in still
const emit = defineEmits<{ close: [going: boolean]; done: [] }>()

const file = ref<File | null>(null), res = ref<HouseImport | null>(null), error = ref(''), busy = ref(false), applying = ref(false)
const good = computed(() => res.value ? res.value.rows.filter(r => r.result === 'new').length : 0)
// a reading is of the file it was sent for: another file picked meanwhile
// takes its place (as the parcels' import, review 21f1e0c F08+F09a+F09b-6)
const turn = latest()
// the rows a listing answered: a sheet goes in part by part (a request lists
// for so long), and one cut short goes on from there
const answered = ref<number[]>([])
// those to list, of this go and the ones before it that were cut short: a
// row with a fault, or out already, is answered too and is none of them
// (review 1184f67 F26a-17: 12 of 8 done)
const toList = ref<number[]>([])
const listed = computed(() => toList.value.filter(n => answered.value.includes(n)).length)
function took(r: HouseImport) {
  const old = res.value
  if (!old) { res.value = r; return }
  const now = new Map(r.rows.map(x => [x.row, x]))
  const rows = old.rows.map(x => now.get(x.row) ?? x), counts: Record<string, number> = {}
  for (const x of rows) counts[x.result] = (counts[x.result] ?? 0) + 1
  answered.value = [...answered.value, ...r.rows.filter(x => x.result !== 'new').map(x => x.row)]
  res.value = { ...r, rows, counts }
}
async function list(f: File, mine: () => boolean) {
  toList.value = [...new Set([...toList.value, ...(res.value?.rows ?? []).filter(r => r.result === 'new').map(r => r.row)])]
  for (;;) {
    const had = answered.value.length
    const r = await importHomes(props.bid, f, true, answered.value)
    if (!mine()) return
    r.done = !r.left
    took(r)
    if (!r.left) return
    if (answered.value.length === had) { error.value = t('fy.im.cut'); return } // none went in: not asked for ever
  }
}
async function send(apply: boolean) {
  if (!file.value || applying.value || res.value?.done || apply && busy.value) return
  const f = file.value, mine = turn.next()
  busy.value = true; applying.value = apply; error.value = ''
  try {
    if (apply) await list(f, mine)
    else { const r = await importHomes(props.bid, f, false); if (mine()) res.value = r }
  } catch (e) { if (mine()) error.value = storeHomesError(e) + (apply && answered.value.length ? ' ' + t('fy.im.cut') : '') }
  if (mine() && apply && answered.value.length) emit('done')
  if (mine()) { busy.value = false; applying.value = false }
}
function pick(e: Event) {
  const el = e.target as HTMLInputElement
  if (applying.value) { el.value = ''; return }
  file.value = el.files?.[0] ?? null
  el.value = ''
  res.value = null; answered.value = []; toList.value = []
  if (file.value) void send(false)
}
const tone = (r: string) => r === 'error' ? 'bad' : r === 'same' || r === 'held' ? 'warn' : 'ok'
const what = (r: HouseImportRow) => [r.biz_deal ? t('fy.biz.' + r.biz_deal) : r.deal ? t('fy.tab.' + r.deal) : '', r.kind ? t('fy.kind.' + r.kind) : '', r.building, r.size_sqm ? `${r.size_sqm}㎡` : '',
  r.price && res.value ? houseMoney(r.price, res.value.currency) : ''].filter(Boolean).join(' · ')
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close', applying)">
    <div class="sheet center hi-wide" data-testid="homes-import">
      <div class="sheet-head hi-head"><h2>{{ t('fy.im.title') }}</h2>
        <button type="button" class="btn link" :aria-label="t('close')" data-testid="homes-import-close" @click="emit('close', applying)">×</button></div>
      <div class="sheet-body">
        <p class="muted small">{{ t('fy.im.intro') }}</p>
        <div class="hi-bar">
          <a class="btn small" :href="houseTemplateURL(bid)" download data-testid="homes-import-template">{{ t('fy.im.template') }}</a>
          <label class="btn small primary" :class="{ off: applying }"><input type="file" accept=".xlsx" hidden :disabled="applying" data-testid="homes-import-file" @change="pick" />{{ t('fy.im.choose') }}</label>
          <span v-if="file" class="small muted">{{ file.name }}</span>
        </div>
        <div v-if="busy" class="muted small" data-testid="homes-import-busy">{{ !applying ? t('fy.im.reading') : answered.length ? t('fy.im.going_n', { n: listed, all: toList.length }) : t('fy.im.going') }}</div>
        <div v-if="error" class="banner bad" data-testid="homes-import-error">{{ error }}</div>
        <template v-if="res">
          <div class="hi-counts small" data-testid="homes-import-counts">
            <span v-for="(n, k) in res.counts" :key="k" class="pill" :class="tone(String(k))" :data-result="k">{{ t('fy.im.r.' + k) }} {{ n }}</span>
            <span class="muted">{{ t('fy.im.room', { live: res.live, max: res.live_max, today: res.today, day: res.today_max }) }}</span>
          </div>
          <div class="hi-scroll">
            <table class="data compact">
              <tbody>
                <tr v-for="r in res.rows" :key="r.row" data-testid="homes-import-row" :data-row="r.row" :data-result="r.result" :data-home="r.home || ''">
                  <td class="muted small">{{ r.row }}</td>
                  <td><b class="hi-t">{{ r.title || '—' }}</b><small class="muted blk">{{ what(r) }}<template v-if="r.photos"> · {{ t('fy.im.photos', { n: r.photos }) }}</template><template v-if="r.agent"> · {{ r.agent }}</template></small></td>
                  <td class="small"><span class="pill" :class="tone(r.result)">{{ t('fy.im.r.' + r.result) }}</span>
                    <a v-if="r.home" :href="`/homes/${r.home}`" target="_blank" rel="noopener" class="hi-open">{{ t('fy.im.open') }} ›</a>
                    <div v-if="r.result === 'error' || r.code === 'same'" class="hi-why" data-testid="homes-import-why">{{ importWhy(r) }}</div></td>
                </tr>
              </tbody>
            </table>
          </div>
        </template>
      </div>
      <div class="sheet-foot">
        <span v-if="res?.done" class="hi-done" data-testid="homes-import-done">✓ {{ t('fy.im.done') }}</span>
        <button v-else class="btn primary block" :disabled="busy || !res || !good" data-testid="homes-import-go" @click="send(true)">{{ t('fy.im.go', { n: good }) }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.hi-wide { max-width: 820px; width: 100%; }
.hi-head { display: flex; justify-content: space-between; align-items: center; gap: 8px; }
.hi-head h2 { margin: 0; }
.hi-bar { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; margin: 8px 0; }
.hi-bar .off { opacity: .5; pointer-events: none; }
.hi-counts { display: flex; gap: 6px; flex-wrap: wrap; align-items: center; margin: 8px 0; }
.hi-scroll { max-height: 52vh; overflow: auto; }
.hi-t { font-weight: 600; }
.blk { display: block; }
.hi-why { color: var(--red, #b42318); margin-top: 2px; }
.hi-open { margin-left: 6px; }
.hi-done { color: #16a34a; font-weight: 600; }
.pill.ok { background: #e7f6ec; color: #16653a; } .pill.warn { background: #fff4e0; color: #a15c07; } .pill.bad { background: #fde8e8; color: #b42318; }
</style>
