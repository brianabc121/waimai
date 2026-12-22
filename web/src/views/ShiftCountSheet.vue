<script setup lang="ts">
// Counting the drawer at the end of a shift (docs/SHIFT_DESIGN.md §5.5): the
// shifts of one shift day, what each drawer should hold, and the count.
// Nobody has to count; a count changes no order and no figure.
import { onMounted, reactive, ref } from 'vue'
import { api, get } from '../api'
import { money, t, toMinor } from '../i18n'
import { session } from '../session'
import { type ShiftCountSheet } from '../workShifts'
import { clock, dayOf } from './staff/time'
import { codeText } from '../deliveryFail'

const props = defineProps<{ day?: string }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const bid = session.branchId!
const sheet = ref<ShiftCountSheet | null>(null)
const mayCorrect = ref(false)
const error = ref('')
const f = reactive({ shift: 0, text: '', note: '', busy: false })

async function load() {
  try {
    const r = await get<{ sheet: ShiftCountSheet; may_correct: boolean }>(`/merchant/branches/${bid}/shift-count${props.day ? '?day=' + props.day : ''}`)
    sheet.value = r.sheet; mayCorrect.value = r.may_correct; error.value = ''
  } catch (e) { error.value = (e as Error).message }
}
onMounted(load)
const m = (v: number) => money(v, sheet.value?.currency ?? 'PHP')
const stamp = (iso: string) => `${dayOf(iso, sheet.value!.timezone).slice(5)} ${clock(iso, sheet.value!.timezone)}`
const diffText = (d: number) => d === 0 ? t('wc.even') : d < 0 ? t('wc.short', { v: m(-d) }) : t('wc.over', { v: m(d) })
function open(id: number, c: { counted: number; note: string } | null) {
  Object.assign(f, { shift: id, text: c ? String(c.counted / 100) : '', note: c?.note ?? '' })
  error.value = ''
}
async function save() {
  if (f.text.trim() === '' || !(Number(f.text) >= 0)) { error.value = t('wc.need_amount'); return }
  f.busy = true; error.value = ''
  try {
    await api('PUT', `/merchant/branches/${bid}/shift-count`, { day: sheet.value!.day, shift_id: f.shift, counted: toMinor(f.text), note: f.note })
    f.shift = 0
    await load()
    emit('saved')
  } catch (e) { error.value = (e as Error).message } finally { f.busy = false }
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet center" data-testid="shift-count">
      <div class="sheet-head row between"><h2>{{ t('wc.title') }}</h2><button type="button" class="btn link" @click="emit('close')">✕</button></div>
      <div class="sheet-body stack">
        <p class="muted small" style="margin:0">{{ t('wc.hint') }}</p>
        <div v-if="error" class="banner bad" data-testid="wc-error">{{ error }}</div>
        <p v-if="sheet && !sheet.shifts.length" class="muted" style="margin:0">{{ t('wc.none') }}</p>
        <div v-for="s in sheet?.shifts ?? []" :key="s.id" class="wc" :data-shift="s.name">
          <div class="row wrap" style="gap:8px;align-items:center">
            <i class="dot" :style="{ background: s.color }"></i><b>{{ s.name }}</b>
            <span class="muted small">{{ stamp(s.from) }} – {{ stamp(s.to) }}</span>
            <span class="grow"></span>
            <span v-if="!s.started" class="tag">{{ t('wc.not_started') }}</span>
            <span v-else-if="s.count" class="tag" :class="s.count.counted === s.count.expected ? 'ok' : 'warn'" data-testid="wc-state">{{ t('wc.counted') }} · {{ diffText(s.count.counted - s.count.expected) }}</span>
            <span v-else class="tag" data-testid="wc-state">{{ t('wc.not_counted') }}</span>
          </div>
          <template v-if="s.started">
            <div class="kv"><span>{{ t('wr.expected') }}<template v-if="s.running"> · {{ t('wc.running') }}</template></span><b data-testid="wc-expected">{{ m(s.expected) }}</b></div>
            <div v-if="s.count" class="muted small">{{ t('wc.by', { name: s.count.counted_by || '—', at: stamp(s.count.at), v: m(s.count.counted) }) }}
              <template v-if="s.count.note"> · {{ s.count.note }}</template>
              <template v-if="s.count.corrections"> · {{ t('wc.corrected', { n: s.count.corrections }) }}</template></div>
            <div v-if="f.shift === s.id" class="stack" style="gap:8px">
              <label class="field" style="margin:0"><span>{{ t('wc.amount') }}</span><input v-model="f.text" inputmode="decimal" data-testid="wc-amount" /></label>
              <input v-model="f.note" maxlength="200" :placeholder="t('wc.note')" :aria-label="t('wc.note')" />
              <div class="row" style="gap:8px;justify-content:flex-end">
                <button type="button" class="btn" @click="f.shift = 0">{{ t('cancel') }}</button>
                <button type="button" class="btn primary" :disabled="f.busy" data-testid="wc-save" @click="save">{{ t('save') }}</button>
              </div>
            </div>
            <div v-else-if="!s.count || mayCorrect" class="row" style="justify-content:flex-end">
              <button type="button" class="btn small" :class="{ primary: !s.count }" data-testid="wc-open" @click="open(s.id, s.count)">{{ t(s.count ? 'wc.correct' : 'wc.count') }}</button>
            </div>
          </template>
        </div>
        <!-- failed deliveries still waiting for the store: the next shift takes them over (docs/DELIVERY_FAIL_DESIGN.md §4.3, Q6) -->
        <div v-if="sheet?.failed?.length" class="wc wc-failed" data-testid="wc-failed">
          <b>{{ t('sb.d.shift_failed', { n: sheet.failed.length }) }}</b>
          <span class="muted small">{{ t('sb.d.shift_hint') }}</span>
          <router-link v-for="x in sheet.failed" :key="x.order_id" class="small wc-fl" :to="{ path: '/merchant/orders', query: { order: x.order_id } }" :data-failed="x.public_no" @click="emit('close')">
            <b>{{ x.public_no }}</b> · {{ codeText(x.code) || '—' }}<template v-if="x.failed_at"> · {{ stamp(x.failed_at) }}</template><template v-if="x.rider"> · {{ x.rider }}</template></router-link>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.wc { border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; display: grid; gap: 8px; }
.dot { width: 10px; height: 10px; border-radius: 3px; flex: none; }
.wc-failed { border-color: #f0c6c0; background: #fff6f4; }
.wc-fl { color: inherit; }
.kv { display: flex; justify-content: space-between; gap: 10px; }
</style>
