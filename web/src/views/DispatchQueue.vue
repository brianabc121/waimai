<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { ApiError, api } from '../api'
import { money, t } from '../i18n'
import type { QueuedRider } from '../types'

const p = defineProps<{ riders: QueuedRider[]; branchId: number; editable: boolean; keepsCash: boolean; currency: string; riderLines: (rider: QueuedRider) => string[]; refresh: () => Promise<void> }>()
const emit = defineEmits<{ close: []; saved: []; pick: [rider: QueuedRider]; cash: [id: number]; float: [id: number] }>()
const reasons = ['meal', 'restroom', 'away']
const dialog = ref<HTMLDialogElement | null>(null)
const waiting = computed(() => p.riders.filter(r => r.since != null).map(r => r.id))
const others = computed(() => p.riders.filter(r => r.since == null))
const before = ref<number[]>([...waiting.value])
const order = ref<number[]>([...before.value])
const reason = ref('')
const saving = ref(false)
const showOthers = ref(false)
const changedOnServer = ref(false)
const error = ref('')
const same = (a: number[], b: number[]) => a.length === b.length && a.every((id, i) => id === b[i])
const dirty = computed(() => !same(order.value, before.value))
const stale = computed(() => changedOnServer.value || !same(before.value, waiting.value))
const canSave = computed(() => p.editable && dirty.value && !stale.value && !saving.value && !!reason.value.trim())
const byID = computed(() => new Map(p.riders.map(r => [r.id, r])))
const rows = computed(() => {
  const queued = order.value.flatMap((id, i) => {
    const r = byID.value.get(id)
    return r ? [{ r, rank: i + 1, pending: id !== before.value[i] }] : []
  })
  return showOthers.value ? [...queued, ...others.value.filter(r => !order.value.includes(r.id)).map(r => ({ r, rank: 0, pending: false }))] : queued
})
watch(waiting, value => {
  if (!dirty.value && !saving.value) {
    before.value = [...value]
    order.value = [...value]
  }
})
onMounted(() => dialog.value?.showModal())

async function move(id: number, step: -1 | 1, event: MouseEvent) {
  if (stale.value || saving.value) return
  const index = order.value.indexOf(id)
  const target = index + step
  if (index < 0 || target < 0 || target >= order.value.length) return
  const row = (event.currentTarget as HTMLElement).closest('li')
  const copy = [...order.value]
  ;[copy[index], copy[target]] = [copy[target], copy[index]]
  order.value = copy
  await nextTick()
  row?.querySelector<HTMLButtonElement>('button[data-queue-move]:not(:disabled)')?.focus()
}

async function reload() {
  saving.value = true
  try {
    await p.refresh()
    await nextTick()
    before.value = [...waiting.value]
    order.value = [...before.value]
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
  <dialog ref="dialog" class="dispatch-queue" aria-labelledby="dispatch-queue-title" data-testid="dp-queue"
    @close="emit('close')" @cancel="saving && $event.preventDefault()">
    <header class="dq-head">
      <h2 id="dispatch-queue-title">{{ t('dsp.queue.title') }}</h2>
      <button type="button" class="btn small" :disabled="saving" :aria-label="t('close')" @click="dialog?.close()">×</button>
    </header>
    <form class="dq-form" @submit.prevent="save">
      <section class="dq-section">
        <h3>{{ t('dsp.queue.order') }}</h3>
        <p v-if="!waiting.length" class="muted">{{ t('dsp.queue.none') }}</p>
        <ol class="dq-list" data-testid="dp-riders">
          <li v-for="{ r, rank, pending } in rows" :key="r.id" class="dq-row"
            :class="{ adjusted: r.queue_adjustment, pending }" :data-rider="r.username" :data-state="r.state">
            <b class="dq-rank" v-if="rank">{{ rank }}</b><span v-else></span>
            <div class="dq-name">
              <button type="button" class="dq-pick" :disabled="!editable || saving" @click="emit('pick', r)">{{ r.display_name }}</button>
              <span v-if="rank === 1" class="dq-tag next">{{ t('dsp.r.next') }}</span>
              <span v-if="pending" class="dq-tag pending">{{ t('dsp.queue.pending') }}</span>
              <span v-else-if="r.queue_adjustment" class="dq-tag changed" data-testid="dp-queue-adjusted">{{ t('dsp.queue.changed') }}</span>
              <div class="dq-meta">{{ riderLines(r).filter(Boolean).join(' · ') }}</div>
              <div v-if="r.queue_adjustment" class="dq-note" data-testid="dp-queue-note">{{ t('dsp.queue.positions', r.queue_adjustment) }}</div>
              <div v-if="r.cash_held" class="dq-meta" data-testid="dp-rider-cash">
                {{ r.float ? t('rf.held', { s: money(r.cash_held, currency), f: money(r.float, currency) }) : t('dsp.r.cash', { s: money(r.cash_held, currency) }) }}
                <button v-if="keepsCash" type="button" class="btn small" data-testid="dp-rider-hand-in" @click="emit('cash', r.id)">{{ t('dsp.r.hand_in') }}</button>
              </div>
              <div v-if="r.trip_change > r.cash_held" class="dq-note" data-testid="dp-rider-change">{{ t('rf.trip', { s: money(r.trip_change, currency), h: money(r.cash_held, currency) }) }}</div>
              <div v-if="r.no_float || (keepsCash && (r.float_short || r.on_duty))" class="dq-meta" data-testid="dp-rider-float">
                <span v-if="r.no_float" class="dq-tag changed">{{ t('rf.no_float') }}</span>
                <span v-if="keepsCash && r.float_short" class="dq-note">{{ t('rf.short', { s: money(r.float_short, currency) }) }}</span>
                <button v-if="keepsCash && r.on_duty" type="button" class="btn small" data-testid="dp-rider-give" @click="emit('float', r.id)">{{ t('rf.give') }}</button>
              </div>
            </div>
            <div v-if="rank && editable" class="dq-buttons">
              <button type="button" class="btn small dq-move" data-queue-move="-1" :disabled="saving || stale || rank === 1" :aria-label="t('dsp.queue.up', { name: r.display_name })" @click="move(r.id, -1, $event)">↑</button>
              <button type="button" class="btn small dq-move" data-queue-move="1" :disabled="saving || stale || rank === order.length" :aria-label="t('dsp.queue.down', { name: r.display_name })" @click="move(r.id, 1, $event)">↓</button>
            </div>
          </li>
        </ol>
        <button v-if="others.length" type="button" class="btn small dq-others" data-testid="dp-off" :aria-expanded="showOthers" @click="showOthers = !showOthers">
          {{ t('dsp.queue.others', { n: others.length }) }} {{ showOthers ? '⌃' : '⌄' }}
        </button>
      </section>
      <section v-if="editable" class="dq-section">
        <label for="dispatch-queue-reason">{{ t('dsp.queue.reason') }}</label>
        <div class="dq-buttons dq-reasons">
          <button v-for="key in reasons" :key="key" class="btn small" type="button" :disabled="saving"
            :aria-pressed="reason.trim() === t('dsp.queue.' + key)" @click="reason = t('dsp.queue.' + key)">{{ t('dsp.queue.' + key) }}</button>
        </div>
        <input id="dispatch-queue-reason" class="input" data-testid="dp-queue-reason" v-model="reason" maxlength="80" required :disabled="saving" :placeholder="t('dsp.queue.placeholder')">
      </section>
      <div v-if="stale || error" class="dq-section dq-error" role="alert">
        <span>{{ stale ? t('dsp.queue.stale') : error }}</span>
        <button v-if="stale" type="button" class="btn small" :disabled="saving" @click="reload">{{ t('dsp.queue.reload') }}</button>
      </div>
      <footer class="dq-foot">
        <button type="button" class="btn small" :disabled="saving" @click="dialog?.close()">{{ t(editable ? 'cancel' : 'close') }}</button>
        <button v-if="editable" type="submit" class="btn small primary" data-testid="dp-queue-save" :disabled="!canSave">{{ t('dsp.queue.save') }}</button>
      </footer>
    </form>
  </dialog>
</template>

<style scoped>
.dispatch-queue { color: var(--ink); background: var(--card); border: 1px solid var(--line); border-radius: 13px; width: min(500px, calc(100% - 24px)); max-height: min(90dvh, 730px); padding: 0; box-shadow: 0 20px 64px #30211740; }
.dispatch-queue::backdrop { background: #21181070; }
.dq-head, .dq-foot { display: flex; justify-content: space-between; align-items: center; gap: 9px; padding: 12px 15px; background: var(--card); position: sticky; z-index: 1; }
.dq-head { top: 0; border-bottom: 1px solid var(--line); }
.dq-head h2 { margin: 0; font-size: 19px; }
.dq-section { padding: 12px 15px; }
.dq-section + .dq-section { border-top: 1px solid var(--line); }
.dq-section h3, .dq-section label { margin: 0 0 7px; font-weight: 700; font-size: 13px; display: block; }
.dq-list { display: grid; gap: 6px; list-style: none; padding: 0; margin: 0; }
.dq-row { display: grid; grid-template-columns: 25px minmax(0, 1fr) auto; align-items: start; gap: 7px; padding: 8px; border: 1px solid var(--line); border-radius: 8px; background: #fbf7ef; }
.dq-row.adjusted { border-color: #d4b17d; background: #fbf2e1; }
.dq-row.pending { border-color: #a9bdcb; background: #edf4fa; }
.dq-rank { display: grid; place-items: center; min-height: 24px; border-radius: 5px; background: var(--card); color: var(--muted); font-size: 12px; }
.dq-pick { border: 0; padding: 0; background: none; color: inherit; font: inherit; font-weight: 800; cursor: pointer; text-align: start; }
.dq-pick:disabled { cursor: default; }
.dq-tag { display: inline-block; margin-inline-start: 5px; border-radius: 5px; padding: 0 5px; font-size: 11px; font-weight: 700; white-space: nowrap; }
.dq-tag.next { background: #e5f4e9; color: #166345; }
.dq-tag.changed { background: #f7e6c5; color: #754811; }
.dq-tag.pending { background: #dcecfb; color: #285b82; }
.dq-meta, .dq-note { font-size: 11px; overflow-wrap: anywhere; }
.dq-meta { color: var(--muted); }
.dq-note { color: #754811; margin-top: 3px; }
.dq-buttons { display: flex; gap: 5px; align-items: center; }
.dq-reasons { flex-wrap: wrap; margin-bottom: 7px; }
.dq-reasons [aria-pressed=true] { background: #faecd4; border-color: #d4b17d; color: #754811; }
.dq-move { min-width: 30px; min-height: 29px; padding: 2px; font-size: 15px; }
.dq-others { margin-top: 6px; }
.dq-foot { bottom: 0; justify-content: flex-end; border-top: 1px solid var(--line); }
.dq-error { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; color: #a62721; font-size: 13px; }
@media (pointer: coarse) { .dq-move { min-width: 40px; min-height: 40px; } }
</style>
