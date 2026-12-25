<script setup lang="ts">
// Correcting what a rider wrote down at the door of one order, before its cash is counted
// (docs/CHANGE_TO_BALANCE_DESIGN.md §4.10, rule W61 of docs/BALANCE_CHECK.md): what the customer really handed over
// and how the change was given. The server works out what that moves in the customer's balance (taken back as far
// as they still hold it, or added), shown here before anything is written (preview); what they spent meanwhile
// cannot be taken back and stays with the rider to make good. The customer is told of every correction.
import { computed, onMounted, ref, watch } from 'vue'
import { ApiError, post } from '../api'
import { money, t, toMajor } from '../i18n'
import { amountMinor } from '../amountText'
import { refused, stableKey } from '../retry'
import { apiChangeError, type ChangeTo } from '../change'
import type { Cash, ChangeFix } from '../types'

const props = defineProps<{ row: Cash; currency: string }>()
const emit = defineEmits<{ done: [f: ChangeFix]; close: [] }>()

const REASONS = ['rider_typo', 'customer_gave', 'way', 'not_agreed', 'other'] as const
const WAYS: ChangeTo[] = ['cash', 'credit', 'notes']
const m = (n: number) => money(n, props.currency)
const given = ref(String(toMajor(props.row.amount_given ?? props.row.amount_collected)))
const way = ref<ChangeTo>((props.row.change_to as ChangeTo) || 'cash')
// the customer said it is not what they agreed to: that is why it is corrected, unless staff say otherwise
const reason = ref<typeof REASONS[number] | ''>(props.row.change_disputed_at && !props.row.change_dispute_done_at ? 'not_agreed' : '')
const note = ref('')
const typed = computed(() => amountMinor(given.value))
const body = () => ({ given: typed.value ?? 0, change_to: way.value, reason: reason.value || 'rider_typo', note: note.value.trim() })

// what it comes to, asked of the server whenever the amount or the way changes: nothing is written
const preview = ref<ChangeFix | null>(null)
const previewError = ref(''), same = ref(false), closed = ref(false)
let seq = 0
async function look() {
  const n = ++seq
  preview.value = null; previewError.value = ''; same.value = false
  if (typed.value == null) return
  // "other" is asked with its note at the end: the amounts do not depend on the reason
  const b = { ...body(), reason: 'rider_typo', note: '' }
  try {
    const p = await post<ChangeFix>(`/merchant/cash-collections/${props.row.id}/change-fix/preview`, b)
    if (n === seq) preview.value = p
  } catch (e) {
    if (n !== seq) return
    if (e instanceof ApiError && e.code === 'CHANGE_FIX_SAME') same.value = true
    else if (e instanceof ApiError && e.code === 'CHANGE_FIX_CLOSED') { closed.value = true; previewError.value = t('zl.f.closed') }
    else previewError.value = (e instanceof ApiError && (apiChangeError(e.code, e.details, props.currency) || (e.code === 'VALIDATION' ? t('zl.f.short') : ''))) || (e as Error).message
  }
}
let timer = 0
// What was worked out goes at the first key, not when the next answer is asked for: Enter pressed meanwhile saved an
// amount nobody had seen worked out (review d70f746 F18-6). An answer still on its way is for the amount before.
watch([given, way], () => {
  seq++; preview.value = null; previewError.value = ''; same.value = false
  clearTimeout(timer); timer = window.setTimeout(look, 250)
}, { flush: 'sync' })
onMounted(look)

const busy = ref(false), error = ref('')
const key = stableKey()
const ready = computed(() => !!preview.value && !!reason.value && (reason.value !== 'other' || !!note.value.trim()))
// not while it is being saved: the answer says what moved
function shut() { if (!busy.value) emit('close') }
async function save() {
  if (!ready.value || busy.value) return
  busy.value = true; error.value = ''
  const b = body()
  try {
    const f = await post<ChangeFix>(`/merchant/cash-collections/${props.row.id}/change-fix`, b, { 'Idempotency-Key': key.for(b) })
    key.done()
    emit('done', f)
  } catch (e) {
    if (refused(e)) key.done()
    error.value = e instanceof ApiError && e.code === 'CHANGE_FIX_CLOSED' ? t('zl.f.closed') : e instanceof ApiError && e.code === 'CHANGE_FIX_SAME' ? t('zl.f.same')
      : (e instanceof ApiError && apiChangeError(e.code, e.details, props.currency)) || (e as Error).message
    // the customer's balance moved meanwhile: what it comes to is asked again
    void look()
  } finally { busy.value = false }
}
</script>

<template>
  <div class="sheet-mask" @click.self="shut">
    <form class="sheet center" data-testid="change-fix-sheet" @submit.prevent="save">
      <div class="sheet-head"><h2>{{ t('zl.f.title') }} · {{ row.public_no }}</h2></div>
      <div class="sheet-body stack">
        <p class="small muted" style="margin:0" data-testid="change-fix-was">{{ t('zl.f.was', { name: row.rider_name, due: m(row.amount_due) }) }}
          {{ row.amount_given == null ? t('zl.f.was_none') : t('zl.d.done', { g: m(row.amount_given), b: m(row.change_cash ?? 0), s: m(row.change_in ?? 0) }) }}</p>
        <label class="field"><span>{{ t('zl.f.given') }}</span>
          <input v-model="given" type="number" min="0" step="0.01" inputmode="decimal" data-testid="change-fix-given" /></label>
        <label class="field"><span>{{ t('zl.f.way') }}</span>
          <select v-model="way" data-testid="change-fix-way">
            <option v-for="w in WAYS" :key="w" :value="w">{{ t('zl.f.way.' + w) }}</option>
          </select></label>
        <div v-if="same" class="small muted" data-testid="change-fix-same">{{ t('zl.f.same') }}</div>
        <div v-else-if="previewError" class="banner bad small" role="alert" data-testid="change-fix-cannot">{{ previewError }}</div>
        <div v-else-if="preview" class="cf-preview" data-testid="change-fix-preview" :data-store="preview.store" :data-back="preview.back" :data-moved="preview.moved" :data-lost="preview.lost">
          <div><b>{{ t('zl.f.after') }}</b> {{ t('zl.d.done', { g: m(preview.given), b: m(preview.back), s: m(preview.store) }) }}</div>
          <div v-if="preview.moved < 0" data-testid="change-fix-moved">{{ t('zl.f.take_back', { s: m(-preview.moved) }) }}</div>
          <div v-else-if="preview.moved > 0" data-testid="change-fix-moved">{{ t('zl.f.add', { s: m(preview.moved) }) }}</div>
          <div v-else class="muted" data-testid="change-fix-moved">{{ t('zl.f.no_move') }}</div>
          <div v-if="preview.lost > 0" class="cf-lost" data-testid="change-fix-lost">{{ t('zl.f.lost', { s: m(preview.lost), name: row.rider_name }) }}</div>
          <div data-testid="change-fix-owed" :data-owed="preview.cash.amount_collected + (preview.cash.change_in ?? 0)">
            {{ t('zl.f.owed', { name: row.rider_name, s: m(preview.cash.amount_collected + (preview.cash.change_in ?? 0)) }) }}</div>
        </div>
        <template v-if="!closed">
          <label class="field"><span>{{ t('zl.f.reason') }}</span>
            <select v-model="reason" data-testid="change-fix-reason">
              <option value="" disabled>{{ t('zl.s.pick') }}</option>
              <option v-for="r in REASONS" :key="r" :value="r">{{ t('zl.f.reason.' + r) }}</option>
            </select></label>
          <label class="field"><span>{{ t(reason === 'other' ? 'zl.f.note_need' : 'zl.f.note') }}</span>
            <input v-model="note" maxlength="200" data-testid="change-fix-note" /></label>
          <p class="small muted" style="margin:0">{{ t('zl.f.tell') }}</p>
        </template>
        <div v-if="error" class="banner bad" role="alert" data-testid="change-fix-error">{{ error }}</div>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn" :disabled="busy" @click="shut">{{ t('cancel') }}</button>
        <button v-if="!closed" class="btn primary" :disabled="busy || !ready" data-testid="change-fix-ok">{{ t('zl.f.ok') }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.cf-preview { border: 1px solid #e8c97a; background: #fdf8ea; border-radius: 10px; padding: 10px 12px; font-size: 13px; display: flex; flex-direction: column; gap: 4px; }
.cf-lost { color: var(--bad); font-weight: 600; }
</style>
