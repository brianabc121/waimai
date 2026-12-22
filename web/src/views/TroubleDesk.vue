<script setup lang="ts">
// The store telling a breakdown for a rider who phoned in (docs/RIDER_SWAP_DESIGN.md
// §4.2): the same choices as on the rider's phone; where is what the rider
// said, the rider's last position going with it when there is one.
import { computed, reactive } from 'vue'
import { ApiError, post } from '../api'
import { t } from '../i18n'
import { stableKey } from '../retry'
import { TROUBLE_FOODS, TROUBLE_KINDS, kindText } from '../riderSwap'

const props = defineProps<{ branchId: number; riderId: number; name: string }>()
const emit = defineEmits<{ close: []; done: [msg: string] }>()
const f = reactive({ kind: '', food: 'ok', place: '', note: '', busy: false, error: '' })
const ready = computed(() => !!f.kind && (f.kind !== 'other' || !!f.note.trim()))
const key = stableKey()
async function go() {
  if (!ready.value || f.busy) return
  const body = { kind: f.kind, food: f.food, place_note: f.place.trim(), note: f.note.trim() }
  f.busy = true; f.error = ''
  try {
    await post(`/merchant/branches/${props.branchId}/riders/${props.riderId}/trouble`, body, { 'Idempotency-Key': key.for(body) })
    key.done()
    emit('done', t('jj.d.reported', { name: props.name }))
  } catch (e) {
    const d = e instanceof ApiError ? e.details as { field?: string } | undefined : undefined
    f.error = e instanceof ApiError && (e.code === 'NOT_ON_THE_ROAD' || e.code === 'TROUBLE_ELSEWHERE') ? t('jj.s.err.' + e.code) : d?.field === 'place_note' ? t('jj.r.no_pos') : (e as Error).message
  }
  f.busy = false
}
</script>

<template>
  <div class="d-mask" @click.self="emit('close')">
    <div class="d-dlg" data-testid="trouble-desk">
      <h3>{{ t('jj.d.report_t', { name }) }}</h3>
      <b class="small">{{ t('jj.r.what') }}</b>
      <div class="chips"><button v-for="k in TROUBLE_KINDS" :key="k" type="button" :class="{ on: f.kind === k }" :data-kind="k" @click="f.kind = k">{{ kindText(k) }}</button></div>
      <b class="small">{{ t('jj.r.food') }}</b>
      <div class="chips"><button v-for="x in TROUBLE_FOODS" :key="x" type="button" :class="{ on: f.food === x }" :data-food="x" @click="f.food = x">{{ t('jj.food.' + x) }}</button></div>
      <b class="small">{{ t('jj.d.report_where') }}</b>
      <input v-model="f.place" class="input" maxlength="200" :placeholder="t('jj.r.place')" data-testid="trouble-desk-place">
      <input v-if="f.kind === 'other'" v-model="f.note" class="input" maxlength="200" :placeholder="t('jj.r.note')" data-testid="trouble-desk-note">
      <div v-if="f.error" class="banner bad small" data-testid="trouble-desk-error">{{ f.error }}</div>
      <div class="row"><span class="sp"></span><button type="button" class="btn" @click="emit('close')">{{ t('dsp.cancel') }}</button>
        <button type="button" class="btn primary" :disabled="!ready || f.busy" data-testid="trouble-desk-go" @click="go">{{ t('jj.r.send') }}</button></div>
    </div>
  </div>
</template>

<style scoped>
.d-mask { position: fixed; inset: 0; background: rgba(30, 20, 14, .45); z-index: 50; display: grid; place-items: center; padding: 16px; }
.d-dlg { background: var(--card); border-radius: 14px; padding: 16px; width: min(420px, 100%); display: grid; gap: 8px; }
.d-dlg h3 { margin: 0; font-size: 17px; }
.row { display: flex; gap: 8px; margin-top: 4px; }
.sp { flex: 1; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; }
.chips button { font: inherit; font-size: 13px; border: 1px solid var(--line); border-radius: 999px; padding: 4px 12px; background: #fff; cursor: pointer; }
.chips button.on { border-color: var(--brand); color: var(--brand); background: #fff6f1; font-weight: 700; }
</style>
