<script setup lang="ts">
// 题库 → Excel 导入 (docs/TRAINING_EXAM_DESIGN.md §5.1 3): the sheet is read
// first and shown row by row (a new question, one the bank has already, or
// why it cannot be taken); then the new ones go in.
import { computed, ref } from 'vue'
import { upload } from '../../api'
import { has, locale, t } from '../../i18n'
import { errText, trainingBase, type QKind } from '../../training'
import './examStrings4'

const props = defineProps<{ bid: number }>()
const emit = defineEmits<{ close: []; done: [n: number] }>()
const base = trainingBase(props.bid)

interface Row { row: number; chapter: string; manual: number; kind?: QKind; text: string; result: 'new' | 'same' | 'error'; code?: string; error?: string }
interface Result { rows: Row[]; counts: Record<string, number>; done: boolean }

const file = ref<File | null>(null), res = ref<Result | null>(null), error = ref(''), busy = ref(false)
const n = (k: string) => res.value?.counts[k] ?? 0
async function send(apply: boolean) {
  if (!file.value) return
  busy.value = true; error.value = ''
  try {
    res.value = await upload<Result>(`${base}/bank/import?apply=${apply ? 1 : 0}`, file.value)
    if (apply) emit('done', n('new'))
  } catch (e) { error.value = errText(e) } finally { busy.value = false }
}
function pick(e: Event) {
  const el = e.target as HTMLInputElement
  file.value = el.files?.[0] ?? null
  // the same file chosen again after it was put right reads again (review 5b80f72 F09a-17)
  el.value = ''
  res.value = null
  if (file.value) void send(false)
}
const why = (r: Row) => r.code && has('exm.im.e.' + r.code) ? t('exm.im.e.' + r.code) : r.error ?? ''
const shown = computed(() => (res.value?.rows ?? []).slice().sort((a, b) => (a.result === 'error' ? 0 : 1) - (b.result === 'error' ? 0 : 1) || a.row - b.row))
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet center wide exi" data-testid="bank-import">
      <div class="sheet-head"><b>{{ t('exm.im.title') }}</b>
        <button class="btn link" :aria-label="t('close')" @click="emit('close')">×</button></div>
      <div class="sheet-body">
        <p class="muted small">{{ t('exm.im.sub') }}</p>
        <div class="row wrap exi-acts">
          <a class="btn small" :href="`/api/v1${base}/bank/template?lang=${locale}`" download data-testid="bank-template">{{ t('exm.im.template') }}</a>
          <label class="btn small primary"><input type="file" accept=".xlsx" hidden data-testid="bank-import-file" @change="pick" />{{ t('exm.im.choose') }}</label>
          <span v-if="file" class="small muted">{{ file.name }}</span>
        </div>
        <div v-if="error" class="banner bad small">{{ error }}</div>
        <template v-if="res">
          <div v-if="res.done" class="banner ok" data-testid="bank-import-done">{{ t('exm.im.done', { n: n('new') }) }}</div>
          <p v-else class="small" data-testid="bank-import-sum">{{ t('exm.im.sum', { a: n('new'), b: n('same'), c: n('error') }) }}</p>
          <div class="ox-scroll exi-table">
            <table class="data">
              <thead><tr><th>{{ t('exm.im.col.row') }}</th><th>{{ t('exm.im.col.chapter') }}</th><th>{{ t('exm.col.kind') }}</th>
                <th>{{ t('exm.col.text') }}</th><th>{{ t('exm.im.col.result') }}</th></tr></thead>
              <tbody>
                <tr v-for="r in shown" :key="r.row" data-testid="bank-import-row" :data-result="r.result" :data-row="r.row">
                  <td>{{ r.row }}</td>
                  <td>{{ r.chapter || t('exm.others') }}</td>
                  <td><span v-if="r.kind" class="exr-kind" :class="r.kind">{{ t('trn.q.k.' + r.kind) }}</span></td>
                  <td>{{ r.text }}</td>
                  <td><span class="ox-tag" :class="r.result === 'error' ? 'brand' : r.result === 'new' ? 'ok' : ''">{{ t('exm.im.r.' + r.result) }}</span>
                    <div v-if="r.result === 'error'" class="small exi-why">{{ why(r) }}</div></td>
                </tr>
              </tbody>
            </table>
          </div>
        </template>
      </div>
      <div class="sheet-foot row">
        <span class="grow"></span>
        <button class="btn" @click="emit('close')">{{ t(res?.done ? 'exm.r.done' : 'trn.cancel') }}</button>
        <button v-if="res && !res.done" class="btn primary" :disabled="busy || !n('new')" data-act="import" @click="send(true)">{{ t('exm.im.go', { n: n('new') }) }}</button>
      </div>
    </div>
  </div>
</template>

<style>
.exi.sheet.center { max-width: 860px; width: calc(100% - 28px); }
.exi .sheet-head { display: flex; justify-content: space-between; align-items: center; }
.exi .exi-acts { gap: 8px; align-items: center; margin: 8px 0; }
.exi-table { max-height: 46vh; }
.exi-why { color: var(--bad); margin-top: 2px; }
</style>
