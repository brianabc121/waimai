<script setup lang="ts">
// The rider queue (docs/DISPATCH_DESIGN.md §24, brian 2026-12-20): one list, top to bottom the order riders get the
// next delivery. Those waiting at the store come first and can be dragged (⠿, or ↑↓ on it); those out on a trip
// follow, faded, and join when back; riders off duty are not listed. The reason and "save" show only once moved.
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { ApiError, api } from '../api'
import { t } from '../i18n'
import type { QueuedRider } from '../types'
import { useLineReorder } from './manual/useLineReorder'

const p = defineProps<{ riders: QueuedRider[]; branchId: number; editable: boolean; line: (rider: QueuedRider) => string; refresh: () => Promise<void> }>()
const emit = defineEmits<{ close: []; saved: []; pick: [rider: QueuedRider] }>()
const reasons = ['meal', 'restroom', 'away']
const dialog = ref<HTMLDialogElement | null>(null)
const waiting = computed(() => p.riders.filter(r => r.since != null).map(r => r.id))
// out on a trip (or one for another store): after those waiting, in the order the server gives
const road = computed(() => p.riders.filter(r => r.since == null && r.state !== 'off'))
const before = ref<number[]>([...waiting.value])
const order = ref<number[]>([...before.value])
const reason = ref('')
// the riders the desk moved itself: only they say where they were (the others shift by one, said by the numbers)
const touched = ref(new Set<number>())
const saving = ref(false)
const changedOnServer = ref(false)
const error = ref('')
const same = (a: number[], b: number[]) => a.length === b.length && a.every((id, i) => id === b[i])
const dirty = computed(() => !same(order.value, before.value))
const stale = computed(() => changedOnServer.value || !same(before.value, waiting.value))
const movable = computed(() => p.editable && order.value.length > 1)
const canSave = computed(() => p.editable && dirty.value && !stale.value && !saving.value && !!reason.value.trim())
const byID = computed(() => new Map(p.riders.map(r => [r.id, r])))
const rows = computed(() => {
  const queued = order.value.flatMap((id, i) => {
    const r = byID.value.get(id)
    return r ? [{ r, rank: i + 1, waits: true, was: touched.value.has(id) && id !== before.value[i] ? before.value.indexOf(id) + 1 : 0 }] : []
  })
  return [...queued, ...road.value.map((r, i) => ({ r, rank: queued.length + i + 1, waits: false, was: 0 }))]
})
const hint = computed(() => waiting.value.length ? t(movable.value ? 'dsp.queue.hint_drag' : 'dsp.queue.hint')
  : road.value.length ? t('dsp.queue.all_out') : t('dsp.queue.nobody'))
watch(waiting, value => {
  if (!dirty.value && !saving.value) {
    before.value = [...value]
    order.value = [...value]
  }
})
onMounted(() => dialog.value?.showModal())

function move(id: number, target: number, after: boolean) {
  if (stale.value || saving.value) return
  const from = order.value.indexOf(id)
  const to = order.value.indexOf(target)
  if (from < 0 || to < 0 || from === to) return
  const copy = [...order.value]
  copy.splice(from, 1)
  copy.splice(to - Number(from < to) + Number(after), 0, id)
  order.value = copy
  touched.value = new Set([...touched.value, id])
}
const reorder = useLineReorder(move, { slot: '.dq-row[data-line-key]', row: '.dq-line', handle: '.dq-handle', holdMs: 0 })
const { liftedKey, dropHint } = reorder
async function moveBy(id: number, step: -1 | 1, event: KeyboardEvent) {
  const target = order.value[order.value.indexOf(id) + step]
  if (target == null || liftedKey.value) return
  move(id, target, step > 0)
  await nextTick()
  ;(event.target as HTMLElement).focus({ preventScroll: true })
}
function undo() {
  order.value = [...before.value]
  touched.value = new Set()
  reason.value = ''
  error.value = ''
}

async function reload() {
  saving.value = true
  try {
    await p.refresh()
    await nextTick()
    before.value = [...waiting.value]
    order.value = [...before.value]
    touched.value = new Set()
    changedOnServer.value = false
    error.value = ''
  } catch (e) { error.value = (e as Error).message }
  finally { saving.value = false }
}

async function save() {
  if (!canSave.value) return
  saving.value = true
  error.value = ''
  try {
    await api('PUT', `/merchant/branches/${p.branchId}/dispatch/rider-queue`, {
      before: before.value, order: order.value, reason: reason.value.trim(),
    })
    emit('saved')
  } catch (e) {
    if (e instanceof ApiError && e.code === 'RIDER_QUEUE_CHANGED') {
      changedOnServer.value = true
    } else error.value = (e as Error).message
  } finally { saving.value = false }
}
</script>

<template>
  <dialog ref="dialog" class="dispatch-queue" aria-labelledby="dispatch-queue-title" aria-describedby="dispatch-queue-hint"
    data-testid="dp-queue" @close="emit('close')" @cancel="saving && $event.preventDefault()">
    <header class="dq-head">
      <div>
        <h2 id="dispatch-queue-title">{{ t('dsp.queue.title') }}</h2>
        <p id="dispatch-queue-hint" data-testid="dp-queue-hint">{{ hint }}</p>
      </div>
      <button type="button" class="btn small dq-x" :disabled="saving" :aria-label="t('close')" @click="dialog?.close()">×</button>
    </header>
    <ol class="dq-list" :class="{ lifting: liftedKey }" data-testid="dp-riders"
      @pointerdown="movable && !saving && !stale && reorder.begin($event)"
      @pointermove="reorder.follow" @pointerup="reorder.finish" @pointerleave="reorder.leave"
      @pointercancel="reorder.cancelPointer" @lostpointercapture="reorder.cancelPointer"
      @touchmove="reorder.preventPan" @contextmenu="reorder.preventMenu">
      <li v-for="{ r, rank, waits, was } in rows" :key="r.id" class="dq-row" :data-line-key="waits ? r.id : undefined"
        :class="{ first: waits && rank === 1, road: !waits, moved: was > 0,
          'drop-before': dropHint?.key === r.id && !dropHint.after, 'drop-after': dropHint?.key === r.id && dropHint.after }"
        :data-rider="r.username" :data-state="r.state" :data-rank="rank">
        <div class="dq-line" :class="{ lifted: liftedKey === r.id }">
          <b class="dq-rank">{{ rank }}</b>
          <div class="dq-who">
            <button type="button" class="dq-pick" :disabled="!editable || saving" @click="emit('pick', r)">{{ r.display_name }}</button>
            <span v-if="waits && rank === 1" class="dq-tag next" data-testid="dp-queue-first">{{ t('dsp.queue.first') }}</span>
            <span v-if="was" class="dq-tag was" data-testid="dp-queue-was">{{ t('dsp.queue.was', { n: was }) }}</span>
            <span v-else-if="waits && r.queue_adjustment" class="dq-tag changed" data-testid="dp-queue-adjusted"
              :title="t('dsp.queue.positions', r.queue_adjustment)">{{ t('dsp.queue.adjusted', { reason: r.queue_adjustment.reason }) }}</span>
            <div class="dq-meta" data-testid="dp-queue-line">{{ line(r) }}</div>
          </div>
          <span v-if="waits && movable" class="dq-handle" role="button" tabindex="0" :aria-disabled="saving || stale"
            :aria-label="t('dsp.queue.drag', { name: r.display_name })" aria-keyshortcuts="ArrowUp ArrowDown" data-testid="dp-queue-handle"
            @keydown.up.prevent="!saving && !stale && moveBy(r.id, -1, $event)" @keydown.down.prevent="!saving && !stale && moveBy(r.id, 1, $event)">⠿</span>
        </div>
      </li>
    </ol>
    <form v-if="editable && (dirty || stale || error)" class="dq-why" @submit.prevent="save">
      <template v-if="dirty && !stale">
        <label for="dispatch-queue-reason">{{ t('dsp.queue.reason') }}</label>
        <div class="dq-reasons">
          <button v-for="key in reasons" :key="key" class="btn small" type="button" :disabled="saving"
            :aria-pressed="reason.trim() === t('dsp.queue.' + key)" @click="reason = t('dsp.queue.' + key)">{{ t('dsp.queue.' + key) }}</button>
          <input id="dispatch-queue-reason" class="input" data-testid="dp-queue-reason" v-model="reason" maxlength="80" required :disabled="saving" :placeholder="t('dsp.queue.placeholder')">
        </div>
      </template>
      <div v-if="stale || error" class="dq-error" role="alert">
        <span>{{ stale ? t('dsp.queue.stale') : error }}</span>
        <button v-if="stale" type="button" class="btn small" :disabled="saving" @click="reload">{{ t('dsp.queue.reload') }}</button>
      </div>
      <footer v-if="dirty && !stale" class="dq-foot">
        <button type="button" class="btn small" :disabled="saving" data-testid="dp-queue-undo" @click="undo">{{ t('dsp.queue.undo') }}</button>
        <button type="submit" class="btn small primary" data-testid="dp-queue-save" :disabled="!canSave">{{ t('dsp.queue.save') }}</button>
      </footer>
    </form>
  </dialog>
</template>

<style scoped>
.dispatch-queue { color: var(--ink); background: var(--card); border: 1px solid var(--line); border-radius: 14px; width: min(460px, calc(100% - 24px)); max-height: min(90dvh, 730px); padding: 0; box-shadow: 0 20px 64px #30211740; }
.dispatch-queue::backdrop { background: #21181070; }
.dq-head { display: flex; align-items: flex-start; gap: 10px; padding: 14px 16px 11px; border-bottom: 1px solid var(--line); position: sticky; top: 0; z-index: 3; background: var(--card); }
.dq-head h2 { margin: 0; font-size: 19px; }
.dq-head p { margin: 3px 0 0; color: var(--muted); font-size: 13px; }
.dq-x { margin-inline-start: auto; min-width: 34px; }
.dq-list { list-style: none; margin: 0; padding: 4px 8px 8px; }
.dq-row { position: relative; }
.dq-row + .dq-row > .dq-line { border-top-color: #f1e8da; }
.dq-line { display: grid; grid-template-columns: 28px minmax(0, 1fr) auto; align-items: center; gap: 10px; padding: 9px 8px; border: 1px solid transparent; border-radius: 0; background: var(--card); }
.dq-row.moved > .dq-line { background: #edf4fa; border-color: #a9bdcb; border-radius: 10px; }
.dq-row.moved + .dq-row > .dq-line { border-top-color: transparent; }
.dq-rank { display: grid; place-items: center; width: 28px; height: 28px; border-radius: 50%; background: #f4ebde; font-size: 14px; }
.dq-row.first .dq-rank { background: var(--brand); color: #fff; }
.dq-row.road .dq-line { opacity: .62; }
.dq-row.road .dq-rank { background: transparent; border: 1.5px dashed #cdbba6; color: var(--muted); font-weight: 600; }
.dq-row.road .dq-pick { font-weight: 600; }
.dq-pick { border: 0; padding: 0; background: none; color: inherit; font: inherit; font-size: 15px; font-weight: 800; cursor: pointer; text-align: start; }
.dq-pick:disabled { cursor: default; }
.dq-tag { display: inline-block; margin-inline-start: 6px; border-radius: 6px; padding: 0 6px; font-size: 11.5px; font-weight: 700; white-space: nowrap; vertical-align: 1px; }
.dq-tag.next { background: #e5f4e9; color: #166345; }
.dq-tag.changed { background: #f7e6c5; color: #754811; }
.dq-tag.was { background: #dcecfb; color: #285b82; }
.dq-meta { font-size: 12.5px; color: var(--muted); margin-top: 2px; overflow-wrap: anywhere; }
.dq-handle { display: grid; place-items: center; min-width: 32px; min-height: 36px; border-radius: 8px; color: #b6a592; font-size: 20px; cursor: grab; touch-action: none; user-select: none; -webkit-user-select: none; }
.dq-handle:hover { background: #f4ebde; color: var(--ink); }
.dq-handle:focus-visible { outline: 2px solid var(--brand); outline-offset: -2px; }
.dq-handle[aria-disabled=true] { cursor: default; opacity: .5; }
.dq-list.lifting { cursor: grabbing; user-select: none; }
.dq-line.lifted { position: relative; z-index: 2; border-radius: 10px; background: #fff7e7; box-shadow: 0 6px 18px #5a1a1233, inset 0 0 0 1px #cd933c;
  transform: translateY(var(--line-drag-y, 0px)); scale: .985 1.035; }
:is(.drop-before, .drop-after)::after { content: ''; position: absolute; z-index: 1; inset-inline: 8px; height: 3px; border-radius: 3px; background: #a97123; pointer-events: none; }
.drop-before::after { inset-block-start: -2px; }
.drop-after::after { inset-block-end: -2px; }
.dq-why { border-top: 1px solid var(--line); padding: 11px 16px 13px; background: #fffaf2; position: sticky; bottom: 0; z-index: 3; }
.dq-why label { display: block; margin: 0 0 7px; font-weight: 700; font-size: 13px; }
.dq-reasons { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.dq-reasons .input { flex: 1 1 140px; min-width: 0; }
.dq-reasons [aria-pressed=true] { background: #faecd4; border-color: #d4b17d; color: #754811; }
.dq-foot { display: flex; justify-content: flex-end; gap: 8px; margin-top: 11px; }
.dq-error { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; color: #a62721; font-size: 13px; }
.dq-error + .dq-foot { margin-top: 8px; }
@media (pointer: coarse) { .dq-handle { min-width: 44px; min-height: 44px; } }
@media (prefers-reduced-motion: no-preference) {
  .dq-line.lifted { animation: dq-lift 160ms ease-out; }
  @keyframes dq-lift { from { scale: 1; box-shadow: none; } }
}
</style>
