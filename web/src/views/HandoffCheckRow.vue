<script setup lang="ts">
// One bag at the counter (docs/HANDOFF_CHECK_DESIGN.md §6.1, 图 05): the
// order's #23, the 3 boxes, and what the server said of the digits as soon
// as they are typed — "对了", or whose bag it is. Used in the desk's sheet
// and in the courier's form.
import { ref } from 'vue'
import { ApiError, post } from '../api'
import { t } from '../i18n'
import { bagText } from '../runTag'
import type { HandoffOrder } from '../handoffCheck'
import { checkText, waitUntil } from '../handoffStaff'
import HandoffDigits from './HandoffDigits.vue'

const props = defineProps<{ order: HandoffOrder; disabled?: boolean; head?: string; sub?: string }>()
// ok: the digits are right; reset: they are no more; wait: 5 wrong in a row
const emit = defineEmits<{ ok: [digits: string]; reset: []; wait: [until: string] }>()
const state = ref<'' | 'ok' | 'bad'>('')
const msg = ref('')
const busy = ref(false)
const box = ref<InstanceType<typeof HandoffDigits> | null>(null)
const seq = () => bagText(props.order) || props.order.public_no
const line = () => props.sub ?? [bagText(props.order) ? props.order.public_no : '',
  props.order.bags ? t('hc.sh.bags', { n: props.order.bags }) : ''].filter(Boolean).join(' · ')

async function done(d: string) {
  busy.value = true; msg.value = ''
  try {
    await post(`/merchant/orders/${props.order.order_id}/check`, { check_digits: d })
    state.value = 'ok'
    emit('ok', d)
  } catch (e) {
    state.value = 'bad'
    msg.value = e instanceof ApiError ? checkText(e) : (e as Error).message
    const until = waitUntil(e)
    if (until) emit('wait', until)
    box.value?.clear()
  } finally { busy.value = false }
}
// a key after a wrong try starts again
function typed(d: string) {
  if (d && state.value === 'bad') { state.value = ''; msg.value = '' }
}
// the hand-over found these digits wrong after all
function wrong(m: string) {
  state.value = 'bad'; msg.value = m
  box.value?.clear()
  emit('reset')
}
defineExpose({ focus: () => box.value?.focus(), wrong })
</script>

<template>
  <div class="hcr" :class="state" :data-hc-row="order.order_id" :data-state="state" data-testid="hc-row">
    <div class="hcr-who">
      <template v-if="head"><b class="hcr-head">{{ head }}</b></template>
      <b v-else class="hcr-seq">{{ seq() }}</b>
      <span class="hcr-sub">{{ line() }}</span>
    </div>
    <HandoffDigits ref="box" :state="state" :disabled="disabled || busy || state === 'ok'" :label="t('hc.type_one', { seq: seq() })"
      @typed="typed" @done="done" />
    <span v-if="state === 'ok'" class="hcr-ok" data-testid="hc-row-ok">✓ {{ t('hc.sh.ok') }}</span>
    <span v-else-if="msg" class="hcr-msg" data-testid="hc-row-msg">{{ msg }}</span>
  </div>
</template>

<style scoped>
.hcr { display: grid; grid-template-columns: minmax(96px, 1fr) auto minmax(0, 1.2fr); gap: 6px 12px; align-items: center;
  border: 1.5px solid #eadfcd; border-radius: 12px; padding: 10px 12px; background: #fffdf9; }
.hcr.ok { border-color: #bfe3cb; background: #f3fbf5; }
.hcr.bad { border-color: #f0c2bb; background: #fdf3f1; }
.hcr-who { display: grid; gap: 2px; min-width: 0; }
.hcr-seq { font-size: 26px; font-weight: 800; line-height: 1.1; font-variant-numeric: tabular-nums; }
.hcr-head { font-size: 14.5px; }
.hcr-sub { font-size: 12px; color: var(--muted); }
.hcr-ok { color: var(--ok, #15803d); font-size: 13px; font-weight: 700; }
.hcr-msg { color: var(--bad, #c0392b); font-size: 12.5px; line-height: 1.4; }
@media (max-width: 560px) {
  .hcr { grid-template-columns: 1fr auto; }
  .hcr-ok, .hcr-msg { grid-column: 1 / -1; }
}
</style>
