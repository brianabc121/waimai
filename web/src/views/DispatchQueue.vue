<script setup lang="ts">
// Dispatch order for waiting riders, with separate groups for those still out and off duty (docs/DISPATCH_DESIGN.md §25).
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { ApiError, api } from '../api'
import { t } from '../i18n'
import { hm } from '../dispatch'
import type { QueuedRider } from '../types'
import MxIcon from './MxIcon.vue'
import '../riderSwap'
import { useLineReorder } from './manual/useLineReorder'

const p = defineProps<{
  riders: QueuedRider[]; deliveryCounts: ReadonlyMap<number, number>; branchId: number; editable: boolean; line: (rider: QueuedRider) => string;
  timezone?: string; refresh: () => Promise<void>
}>()
const emit = defineEmits<{ close: []; saved: []; pick: [rider: QueuedRider] }>()
const reasons = ['meal', 'restroom', 'away']
const dialog = ref<HTMLDialogElement | null>(null)
const waiting = computed(() => p.riders.filter(r => r.since != null).map(r => r.id))
const roster = computed(() => {
  const road: QueuedRider[] = [], off: QueuedRider[] = []
  for (const r of p.riders) {
    if (r.since != null) continue
    // Older delivery orders can still be open after their trip has expired.
    if (r.left_at != null || p.deliveryCounts.has(r.id) || r.state !== 'off') road.push(r)
    else off.push(r)
  }
  return [
    { kind: 'road', label: 'dsp.queue.not_back', riders: road },
    { kind: 'off', label: 'dsp.queue.off_duty', riders: off },
  ].filter(group => group.riders.length > 0)
})
const initial = (name: string) => [...(name.trim().split(/\s+/).pop() ?? '')][0]?.toUpperCase() ?? '?'
function roadStatus(r: QueuedRider) {
  const count = Math.max(r.carrying, p.deliveryCounts.get(r.id) ?? 0)
  // a breakdown not cleared: out of the queue till fixed or back (docs/RIDER_SWAP_DESIGN.md §4.5)
  // told to another store they ride for: that store sees to it (review 21f1e0c B34+B35-10)
  if (r.state === 'trouble') return [r.elsewhere ? t('jj.q.trouble_at', { store: r.elsewhere }) : t('jj.q.trouble'),
    count ? t('dsp.queue.delivering', { n: count }) : ''].filter(Boolean).join(' · ')
  if (count) return t('dsp.queue.delivering', { n: count })
  if (r.state === 'elsewhere') return t('dsp.r.elsewhere', { store: r.elsewhere ?? '' })
  return t('dsp.queue.returning')
}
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
const rows = computed(() => order.value.flatMap((id, i) => {
  const r = byID.value.get(id)
  return r?.since != null ? [{ r, rank: i + 1, was: touched.value.has(id) && id !== before.value[i] ? before.value.indexOf(id) + 1 : 0 }] : []
}))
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
      // only the riders moved by hand are marked 调过; the rest take the numbers left (review 21f1e0c B34+B35-9)
      moved: [...touched.value].filter(id => order.value.indexOf(id) !== before.value.indexOf(id)),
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
        <p v-if="waiting.length" id="dispatch-queue-hint" data-testid="dp-queue-hint">{{ t(movable ? 'dsp.queue.hint_drag' : 'dsp.queue.hint') }}</p>
      </div>
      <button type="button" class="btn small dq-x" :disabled="saving" :aria-label="t('close')" @click="dialog?.close()">×</button>
    </header>
    <div v-if="!waiting.length" class="dq-idle" data-testid="dp-queue-empty">
      <span class="dq-idle-icon"><MxIcon name="helmet" :size="29" /></span>
      <p id="dispatch-queue-hint" data-testid="dp-queue-hint">{{ t('dsp.queue.unavailable') }}</p>
    </div>
    <ol v-if="rows.length" class="dq-list" :class="{ lifting: liftedKey }" data-testid="dp-riders"
      @pointerdown="movable && !saving && !stale && reorder.begin($event)"
      @pointermove="reorder.follow" @pointerup="reorder.finish" @pointerleave="reorder.leave"
      @pointercancel="reorder.cancelPointer" @lostpointercapture="reorder.cancelPointer"
      @touchmove="reorder.preventPan" @contextmenu="reorder.preventMenu">
      <li v-for="{ r, rank, was } in rows" :key="r.id" class="dq-row" :data-line-key="r.id"
        :class="{ first: rank === 1, moved: was > 0,
          'drop-before': dropHint?.key === r.id && !dropHint.after, 'drop-after': dropHint?.key === r.id && dropHint.after }"
        :data-rider="r.username" :data-state="r.state" :data-rank="rank">
        <div class="dq-line" :class="{ lifted: liftedKey === r.id }">
          <b class="dq-rank">{{ rank }}</b>
          <div class="dq-who">
            <!-- picking a rider closes the dialog: not while an order moved by hand is unsaved (review 21f1e0c F14-15) -->
            <button type="button" class="dq-pick" :disabled="!editable || saving || dirty" :title="dirty ? t('dsp.queue.save_first') : undefined"
              @click="emit('pick', r)">{{ r.display_name }}</button>
            <span v-if="rank === 1" class="dq-tag next" data-testid="dp-queue-first">{{ t('dsp.queue.first') }}</span>
            <span v-if="was" class="dq-tag was" data-testid="dp-queue-was">{{ t('dsp.queue.was', { n: was }) }}</span>
            <span v-else-if="r.queue_adjustment" class="dq-tag changed" data-testid="dp-queue-adjusted"
              :title="t('dsp.queue.positions', r.queue_adjustment)">{{ t('dsp.queue.adjusted', { reason: r.queue_adjustment.reason }) }}</span>
            <div class="dq-meta" data-testid="dp-queue-line">{{ line(r) }}</div>
          </div>
          <span v-if="movable" class="dq-handle" role="button" tabindex="0" :aria-disabled="saving || stale"
            :aria-label="t('dsp.queue.drag', { name: r.display_name })" aria-keyshortcuts="ArrowUp ArrowDown" data-testid="dp-queue-handle"
            @keydown.up.prevent="!saving && !stale && moveBy(r.id, -1, $event)" @keydown.down.prevent="!saving && !stale && moveBy(r.id, 1, $event)">⠿</span>
        </div>
      </li>
    </ol>
    <div v-if="roster.length" class="dq-roster">
      <section v-for="group in roster" :key="group.kind" :aria-labelledby="'dq-status-' + group.kind" :data-testid="'dp-queue-' + group.kind">
        <h3 :id="'dq-status-' + group.kind">{{ t(group.label) }} <span class="dq-count" :class="group.kind">{{ group.riders.length }}</span></h3>
        <ul class="dq-status-list" role="list">
          <li v-for="r in group.riders" :key="r.id" class="dq-status-row" :data-rider="r.username" :data-state="r.state">
            <span class="dq-avatar" aria-hidden="true">{{ initial(r.display_name) }}</span>
            <div class="dq-status-who">
              <button v-if="group.kind === 'road' && r.state !== 'off' && editable" type="button" class="dq-pick" :disabled="saving || dirty"
                :title="dirty ? t('dsp.queue.save_first') : undefined" @click="emit('pick', r)">{{ r.display_name }}</button>
              <b v-else>{{ r.display_name }}</b>
              <small v-if="group.kind === 'road' && r.back_at" class="dq-meta">{{ t('dsp.r.back_at', { time: hm(r.back_at, timezone) }) }}</small>
            </div>
            <span v-if="group.kind === 'road'" class="dq-status" data-testid="dp-queue-road-status">{{ roadStatus(r) }}</span>
          </li>
        </ul>
      </section>
    </div>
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
        <!-- reading the newest order failed: said, not hidden behind "the order changed" (F14-15) -->
        <span v-if="stale && error" class="dq-reload-error" data-testid="dp-queue-reload-error">{{ error }}</span>
      </div>
      <footer v-if="dirty && !stale" class="dq-foot">
        <button type="button" class="btn small" :disabled="saving" data-testid="dp-queue-undo" @click="undo">{{ t('dsp.queue.undo') }}</button>
        <button type="submit" class="btn small primary" data-testid="dp-queue-save" :disabled="!canSave">{{ t('dsp.queue.save') }}</button>
      </footer>
    </form>
    <footer v-else-if="!waiting.length" class="dq-return">
      <button type="button" class="btn" data-testid="dp-queue-return" :disabled="saving" @click="dialog?.close()">{{ t('dsp.queue.return_dispatch') }}</button>
    </footer>
  </dialog>
</template>

<style scoped>
.dispatch-queue { color: var(--ink); background: var(--card); border: 1px solid var(--line); border-radius: 18px; width: min(500px, calc(100% - 24px)); max-height: min(90dvh, 730px); padding: 0; box-shadow: 0 20px 64px #30211740; }
.dispatch-queue::backdrop { background: #21181070; }
.dq-head { display: flex; align-items: center; gap: 10px; padding: 14px 20px; border-bottom: 1px solid var(--line); position: sticky; top: 0; z-index: 3; background: var(--card); }
.dq-head h2 { margin: 0; font-size: 20px; }
.dq-head p { margin: 3px 0 0; color: var(--muted); font-size: 13px; }
.dq-x { margin-inline-start: auto; flex: none; width: 34px; min-height: 34px; }
.dq-idle { display: flex; align-items: center; gap: 14px; padding: 16px 20px 18px; }
.dq-idle p { margin: 0; font-size: 20px; font-weight: 800; }
.dq-idle-icon { display: grid; place-items: center; flex: none; width: 56px; height: 56px; border-radius: 50%; color: #a35d12; background: #faedd8; }
.dq-roster { display: grid; gap: 18px; padding: 12px 20px 18px; }
.dq-idle + .dq-roster { padding-top: 0; }
.dq-roster h3 { display: flex; align-items: center; gap: 8px; margin: 0 0 8px; font-size: 16px; }
.dq-count { min-width: 24px; padding: 1px 6px; border-radius: 999px; text-align: center; font-size: 12px; background: #eee7dd; color: var(--ink); }
.dq-count.road, .dq-status { background: #f9e6c9; color: #815019; }
.dq-status-list { margin: 0; padding: 0; list-style: none; border: 1px solid var(--line); border-radius: 12px; }
.dq-status-row { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 10px; min-height: 46px; padding: 7px 12px; }
.dq-status-row + .dq-status-row { border-top: 1px solid var(--line); }
.dq-avatar { display: grid; place-items: center; flex: none; width: 32px; height: 32px; border-radius: 50%; color: #593b27; background: #efe1cf; font-size: 14px; font-weight: 700; }
.dq-status-who { flex: 1 1 95px; min-width: 0; font-size: 15px; overflow-wrap: anywhere; }
.dq-status-who b, .dq-status-who .dq-pick { font-weight: 600; }
.dq-status-who .dq-pick:hover { text-decoration: underline; }
.dq-status-who .dq-meta { display: block; }
.dq-status { border-radius: 999px; padding: 3px 8px; font-size: 12px; font-weight: 700; max-width: 100%; overflow-wrap: anywhere; }
.dq-return { display: flex; justify-content: flex-end; padding: 12px 20px 14px; border-top: 1px solid var(--line); background: var(--card); position: sticky; bottom: 0; z-index: 2; }
.dq-list { list-style: none; margin: 0; padding: 4px 8px 8px; }
.dq-row { position: relative; }
.dq-row + .dq-row > .dq-line { border-top-color: #f1e8da; }
.dq-line { display: grid; grid-template-columns: 28px minmax(0, 1fr) auto; align-items: center; gap: 10px; padding: 9px 8px; border: 1px solid transparent; border-radius: 0; background: var(--card); }
.dq-row.moved > .dq-line { background: #edf4fa; border-color: #a9bdcb; border-radius: 10px; }
.dq-row.moved + .dq-row > .dq-line { border-top-color: transparent; }
.dq-rank { display: grid; place-items: center; width: 28px; height: 28px; border-radius: 50%; background: #f4ebde; font-size: 14px; }
.dq-row.first .dq-rank { background: var(--brand); color: #fff; }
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
