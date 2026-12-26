<script setup lang="ts">
// Store settings: work shifts (docs/SHIFT_DESIGN.md §4). Off by default; the
// owner switches them on, names the shifts and sets their times. A change
// never touches the past: it starts with the next shift day.
import { computed, onMounted, reactive, ref } from 'vue'
import { put } from '../api'
import { t } from '../i18n'
import { isOwner } from '../session'
import { SHIFT_COLORS, endsNextDay, hhmm, layout, lengthText, loadWorkShifts, workShifts, type ShiftEntry, type WorkShiftPlan, type WorkShiftSettings } from '../workShifts'

const props = defineProps<{ branchId: number }>()
const owner = computed(() => isOwner())
const f = reactive<{ on: boolean; shifts: ShiftEntry[] }>({ on: false, shifts: [] })
const error = ref('')
const ok = ref(false)
const asking = ref(false)

const presets: Record<number, [string, string, string][]> = {
  2: [['ws.m1', '09:00', '21:00'], ['ws.m3', '21:00', '09:00']],
  3: [['ws.m1', '08:00', '17:00'], ['ws.m2', '17:00', '00:00'], ['ws.m3', '00:00', '08:00']],
}
function preset(n: number) {
  f.shifts = presets[n].map(([k, start, end], i) => ({ name: t(k), color: SHIFT_COLORS[n === 2 && i === 1 ? 2 : i], start, end }))
}
const fromPlan = (p: WorkShiftPlan): ShiftEntry[] => p.shifts.map(s => ({ name: s.name, color: s.color, start: s.start, end: s.end }))
function fill(ws: WorkShiftSettings | null) {
  f.on = !!ws?.on
  // what the owner saved last is what they edit: the waiting version, else the running one
  const p = ws?.next?.enabled ? ws.next : ws?.current?.enabled ? ws.current : null
  if (p) f.shifts = fromPlan(p)
  else preset(3)
}
// no form until the store's shifts are read: it said "off" meanwhile, and a
// save switched the store's shifts off without asking
const state = ref<'loading' | 'read' | 'failed'>('loading')
async function read() {
  state.value = 'loading'
  if (!await loadWorkShifts(props.branchId)) { state.value = 'failed'; return }
  fill(workShifts.value); state.value = 'read'
}
onMounted(read)

const lay = computed(() => layout(f.shifts))
const gaps = computed(() => lay.value.blocks.filter(b => b.gap).map(b => `${hhmm(lay.value.dayStart + b.from)}–${hhmm(lay.value.dayStart + b.to)}`).join(', '))
function add() {
  const last = f.shifts[f.shifts.length - 1]
  f.shifts.push({ name: '', color: SHIFT_COLORS[f.shifts.length % SHIFT_COLORS.length], start: last?.end ?? '08:00', end: f.shifts[0]?.start ?? '08:00' })
}
// the running version is on: new times wait for the next shift day
const running = computed(() => !!workShifts.value?.current?.enabled)
const confirmText = computed(() => !f.on ? t('ws.confirm_off') : running.value ? t('ws.confirm_next') : t('ws.confirm_now'))
const pending = computed(() => {
  const n = workShifts.value?.next
  return n ? t(n.enabled ? 'ws.pending' : 'ws.pending_off', { day: n.effective_day, t: n.day_start }) : ''
})

function ask() {
  error.value = ''; ok.value = false
  if (f.on && lay.value.error) { error.value = t(lay.value.error); return }
  // switching off a store that never had shifts needs no question
  if (!f.on && !running.value && !workShifts.value?.next) { void save(); return }
  asking.value = true
}
async function save() {
  asking.value = false
  try {
    workShifts.value = await put<WorkShiftSettings>(`/merchant/branches/${props.branchId}/work-shifts`, { on: f.on, shifts: f.on ? f.shifts : [] })
    fill(workShifts.value); ok.value = true
  } catch (e) { error.value = (e as Error).message }
}
</script>

<template>
  <form class="ox-panel stack" data-testid="work-shifts" @submit.prevent="ask">
    <div class="ox-panel-h" style="margin:0">
      <h2>{{ t('ws.title') }}</h2>
      <template v-if="state === 'read'">
        <span class="tag" :class="f.on ? 'ok' : ''" data-testid="ws-state">{{ t(f.on ? 'ws.on' : 'ws.off') }}</span>
        <span class="grow"></span>
        <label class="check" style="margin:0"><input type="checkbox" v-model="f.on" :disabled="!owner" data-testid="ws-on" />{{ t('ws.on') }}</label>
        <button v-if="owner" class="btn primary" data-testid="ws-save">{{ t('save') }}</button>
      </template>
    </div>
    <p class="muted small" style="margin:0">{{ t('ws.sub') }}</p>
    <div v-if="state === 'loading'" class="muted small">{{ t('loading') }}</div>
    <div v-else-if="state === 'failed'" class="small" data-testid="ws-failed">{{ t('load_failed') }} <button type="button" class="btn small" @click="read">{{ t('retry') }}</button></div>
    <div v-if="error" class="banner bad" data-testid="ws-error">{{ error }}</div>
    <div v-else-if="ok" class="banner ok">{{ t('saved') }}</div>
    <div v-if="pending" class="banner info" data-testid="ws-pending">{{ pending }}</div>
    <p v-if="!owner" class="muted small" style="margin:0">{{ t('ws.owner_only') }}</p>

    <template v-if="state === 'read' && f.on">
      <div class="row wrap" style="gap:8px;align-items:center">
        <h3 style="margin:0">{{ t('ws.times') }}</h3>
        <span class="grow"></span>
        <span class="muted small">{{ t('ws.tz', { tz: workShifts?.timezone ?? '' }) }}</span>
      </div>
      <div v-if="owner" class="row wrap" style="gap:8px">
        <button type="button" class="btn small" data-testid="ws-preset-2" @click="preset(2)">{{ t('ws.preset2') }} · 09:00–21:00 / 21:00–09:00</button>
        <button type="button" class="btn small" data-testid="ws-preset-3" @click="preset(3)">{{ t('ws.preset3') }} · 08:00–17:00 / 17:00–00:00 / 00:00–08:00</button>
      </div>
      <div v-if="!lay.error" class="wsbar" data-testid="ws-bar">
        <div v-for="(b, i) in lay.blocks" :key="i" :class="{ gap: b.gap }" :style="{ flex: b.to - b.from, background: b.gap ? undefined : b.color }" :title="`${hhmm(lay.dayStart + b.from)}–${hhmm(lay.dayStart + b.to)}`">
          <span>{{ b.name }}</span><small>{{ hhmm(lay.dayStart + b.from) }}</small>
        </div>
      </div>
      <div class="wsrows">
        <div v-for="(s, i) in f.shifts" :key="i" class="wsrow" :data-testid="'ws-row-' + i">
          <i class="dot" :style="{ background: s.color }"></i>
          <input v-model="s.name" maxlength="20" :placeholder="t('ws.name')" :aria-label="t('ws.name')" :disabled="!owner" required />
          <input v-model="s.start" type="time" :aria-label="t('ws.start')" :disabled="!owner" required />
          <span class="muted">{{ t('ws.to') }}</span>
          <input v-model="s.end" type="time" :aria-label="t('ws.end')" :disabled="!owner" required />
          <span class="muted small len">{{ lengthText(s) }}<template v-if="endsNextDay(s)"> · {{ t('ws.next_day') }}</template></span>
          <button v-if="owner && f.shifts.length > 2" type="button" class="btn link" @click="f.shifts.splice(i, 1)">{{ t('ws.remove') }}</button>
        </div>
      </div>
      <div class="row wrap" style="gap:8px;align-items:center">
        <button v-if="owner && f.shifts.length < 6" type="button" class="btn small" data-testid="ws-add" @click="add">＋ {{ t('ws.add') }}</button>
        <span class="muted small">{{ t('ws.day_hint', { t: f.shifts[0]?.start ?? '' }) }}</span>
      </div>
      <div v-if="lay.error" class="banner bad" data-testid="ws-check">{{ t(lay.error) }}</div>
      <div v-else-if="gaps" class="banner info" data-testid="ws-check">{{ t('ws.gap', { t: gaps }) }}</div>
      <div v-else class="banner ok" data-testid="ws-check">✓ {{ t('ws.full') }}</div>
    </template>
    <p v-else-if="state === 'read'" class="muted small" style="margin:0">{{ t('ws.note_off') }}</p>

    <div class="sheet-mask" v-if="asking" @click.self="asking = false">
      <div class="sheet center" data-testid="ws-confirm">
        <div class="sheet-head row between"><h2>{{ t('ws.confirm_title') }}</h2><button type="button" class="btn link" @click="asking = false">✕</button></div>
        <div class="sheet-body stack">
          <p style="margin:0">{{ confirmText }}</p>
          <div class="row" style="justify-content:flex-end;gap:8px">
            <button type="button" class="btn" @click="asking = false">{{ t('cancel') }}</button>
            <button type="button" class="btn primary" data-testid="ws-confirm-save" @click="save">{{ t('save') }}</button>
          </div>
        </div>
      </div>
    </div>
  </form>
</template>

<style scoped>
.wsbar { display: flex; height: 46px; border-radius: 8px; overflow: hidden; }
.wsbar > div { color: #fff; display: flex; flex-direction: column; align-items: center; justify-content: center; min-width: 0; border-right: 2px solid var(--card, #fff); font-weight: 700; font-size: 13px; line-height: 1.2; }
.wsbar > div span { max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; padding: 0 4px; }
.wsbar > div small { font-weight: 400; font-size: 11px; opacity: .9; }
.wsbar > div.gap { background: repeating-linear-gradient(45deg, #ece8e1, #ece8e1 6px, #f7f1e7 6px, #f7f1e7 12px); color: #8a7b6f; }
.wsrows { display: grid; gap: 8px; }
.wsrow { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.wsrow input:not([type=time]) { flex: 1 1 120px; min-width: 100px; max-width: 220px; }
.wsrow input[type=time] { width: 146px; }
.wsrow .len { flex: 1 1 120px; }
.dot { width: 12px; height: 12px; border-radius: 4px; flex: none; }
</style>
