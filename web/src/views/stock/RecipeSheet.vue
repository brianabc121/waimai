<script setup lang="ts">
// 配方 Excel (docs/INVENTORY_DESIGN.md §6, fifth batch): the store's recipes
// as a sheet (a row for every item with none yet, to fill in), read back
// row by row first; taken, every item with ingredients in the sheet gets
// the sheet's recipe in place of its own. Nothing is taken while a row is
// wrong; a recipe moves no stock and no money.
import { computed, ref } from 'vue'
import { upload } from '../../api'
import { t } from '../../i18n'
import { qtyText, stockError } from '../../stock'
import { type RecipeSheet, type RecipeSheetRow } from '../../stockTools'
import '../../stockGridMore'

const props = defineProps<{ base: string }>()
const emit = defineEmits<{ close: []; done: [RecipeSheet] }>()

const file = ref<File | null>(null)
const read = ref<RecipeSheet | null>(null)
const error = ref('')
const busy = ref(false)
const wrong = computed(() => read.value?.counts.error ?? 0)
const sheet = computed(() => `/api/v1${props.base}/stock/recipes/sheet`)

async function choose(e: Event) {
  const f = (e.target as HTMLInputElement).files?.[0]
  ;(e.target as HTMLInputElement).value = ''
  if (!f) return
  file.value = f; read.value = null; error.value = ''; busy.value = true
  try { read.value = await upload<RecipeSheet>(`${props.base}/stock/recipes/sheet`, f) } catch (x) { error.value = stockError(x) } finally { busy.value = false }
}
async function take() {
  if (!file.value || wrong.value) return
  busy.value = true; error.value = ''
  try {
    const out = await upload<RecipeSheet>(`${props.base}/stock/recipes/sheet?apply=1`, file.value)
    if (out.done) emit('done', out)
    else read.value = out
  } catch (x) { error.value = stockError(x) } finally { busy.value = false }
}
const why = (r: RecipeSheetRow) => {
  const k = 'kc.rs.e.' + r.error
  const s = t(k)
  return s === k ? r.error_text ?? '' : s
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet center wide" data-testid="recipe-sheet">
      <div class="sheet-head"><h2>{{ t('kc.rs.title') }}</h2></div>
      <div class="sheet-body stack">
        <p class="small muted">{{ t('kc.rs.how') }}</p>
        <div class="row picks">
          <a class="btn" :href="sheet" download data-testid="recipe-download">{{ t('kc.rs.download') }}</a>
          <label class="btn primary">{{ t('kc.rs.pick') }}
            <input type="file" accept=".xlsx,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" hidden data-testid="recipe-file" @change="choose" /></label>
          <span v-if="file" class="small muted">{{ file.name }}</span>
        </div>
        <div v-if="busy && !read" class="muted">{{ t('kc.op.reading') }}</div>
        <div v-if="error" class="banner bad" data-testid="recipe-error">{{ error }}</div>
        <template v-if="read">
          <b data-testid="recipe-counts">{{ t('kc.rs.counts', { items: read.items, ok: read.counts.ok ?? 0, skip: read.counts.skip ?? 0, error: wrong }) }}</b>
          <div v-if="wrong" class="banner bad small" data-testid="recipe-fix">{{ t('kc.rs.fix') }}</div>
          <div class="ox-scroll rows">
            <table class="data" data-testid="recipe-rows">
              <thead><tr><th>{{ t('kc.op.col.row') }}</th><th>{{ t('kc.rs.col.item') }}</th><th>{{ t('kc.rs.col.stock') }}</th>
                <th class="num">{{ t('kc.rc.qty') }}</th><th>{{ t('kc.op.col.result') }}</th></tr></thead>
              <tbody>
                <tr v-for="r in read.rows" :key="r.row" :data-row="r.row" :data-result="r.result">
                  <td class="muted">{{ r.row }}</td>
                  <td><b>{{ r.item || r.code || '—' }}</b><span v-if="r.spec" class="small muted"> · {{ r.spec }}</span></td>
                  <td><span v-if="r.stock_code" class="ox-code">{{ r.stock_code }}</span> {{ r.stock || '—' }}<span v-if="r.only" class="small muted"> · {{ t('kc.rs.only.' + r.only) }}</span></td>
                  <td class="num">{{ r.result === 'ok' ? qtyText(r.qty, r.base ?? '') : '' }}</td>
                  <td><span class="ox-pill" :class="r.result === 'error' ? 'bad' : r.result === 'ok' ? 'ok' : ''">{{ t('kc.rs.r.' + r.result) }}</span>
                    <div v-if="r.result === 'error'" class="small bad-text" data-testid="recipe-why">{{ why(r) }}</div></td>
                </tr>
              </tbody>
            </table>
          </div>
        </template>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" @click="emit('close')">{{ t('cancel') }}</button>
        <button type="button" class="btn primary grow" :disabled="busy || !read || !!wrong || !read.items" data-testid="recipe-go" @click="take">{{ t('kc.rs.go') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.stack { display: grid; gap: 10px; }
.stack p { margin: 0; }
.picks { gap: 8px; align-items: center; flex-wrap: wrap; }
.picks label.btn { cursor: pointer; }
.sheet.wide { max-width: 760px; }
.rows { max-height: 46vh; overflow: auto; }
.bad-text { color: var(--brand); }
.num { text-align: end; }
</style>
