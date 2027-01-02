<script setup lang="ts">
// A friend's transfer for a customer's order, looked at on the order's page
// (docs/PAY_FOR_ME_DESIGN.md §7, picture 06): the screenshot beside what is
// to come in, then it came or it did not. What is said is about the picture
// shown: another sent meanwhile is refused (RUN_PAY_OTHER).
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { blob } from '../api'
import { money, t } from '../i18n'
import { latest } from '../retry'
import { can } from '../session'
import type { Order, PayChannel } from '../types'
import { payFilePath } from '../groupRuns'
import { claimWay, decidePayAsk, payAskErr, payClock } from '../payAsk'
import MxIcon from './MxIcon.vue'

const props = defineProps<{ order: Order; bid: number; ways?: PayChannel[] }>()
const emit = defineEmits<{ (e: 'done', note: string): void; (e: 'moved'): void }>()

const ask = computed(() => props.order.pay_ask!)
const claim = computed(() => ask.value.claim)
const payer = computed(() => ask.value.payer ?? '')
const s = computed(() => money(claim.value?.amount ?? 0, props.order.currency))
const way = computed(() => claim.value ? claimWay(claim.value, props.ways) : '')
const accepts = computed(() => ask.value.timing === 'first' && props.order.acceptance_status === 'pending')

const url = ref(''), missed = ref(false), busy = ref(false), error = ref('')
const pic = latest()
function drop() { pic.next(); if (url.value) URL.revokeObjectURL(url.value); url.value = '' }
async function load() {
  drop(); missed.value = false
  const c = claim.value
  if (!c?.file_id || !can('order.handle')) return
  const mine = pic.next()
  try {
    const u = await blob(payFilePath(props.bid, c.file_id))
    if (mine()) url.value = u; else URL.revokeObjectURL(u)
  } catch { if (mine()) missed.value = true }
}
watch(() => claim.value?.id, () => { error.value = ''; void load() }, { immediate: true })
onBeforeUnmount(drop)

async function decide(ok: boolean) {
  const c = claim.value
  if (!c || busy.value) return
  if (!ok && !confirm(t('df.c.no_ask', { s: s.value, n: payer.value }))) return
  busy.value = true; error.value = ''
  try {
    await decidePayAsk(props.order.id, c.id, ok)
    emit('done', t(ok ? 'df.c.done' : 'df.c.refused', { n: payer.value }))
  } catch (e) { error.value = payAskErr(e); emit('moved') }
  busy.value = false
}
</script>

<template>
  <section v-if="claim" class="pad" aria-labelledby="pad-title" data-testid="pay-ask-check">
    <h3 id="pad-title">{{ t('df.c.title') }}</h3>
    <div class="pad-in">
      <a v-if="url" class="pad-pic" :href="url" target="_blank" rel="noopener" :title="t('df.c.big')"><img :src="url" :alt="t('df.c.big')" data-testid="pay-ask-pic" /></a>
      <button v-else-if="missed" type="button" class="pad-pic pad-none" @click="load">{{ t('df.c.no_pic') }}</button>
      <span v-else class="pad-pic pad-none">{{ can('order.handle') ? t('df.c.loading') : '—' }}</span>
      <dl class="pad-kv">
        <dt>{{ t('df.c.who') }}</dt><dd><b>{{ t('df.c.for', { a: payer, b: order.customer_name || order.public_no }) }}</b><small v-if="ask.payer_phone && ask.payer_phone !== payer">{{ ask.payer_phone }}</small></dd>
        <dt>{{ t('df.c.amount') }}</dt><dd><b class="pad-amt" data-testid="pay-ask-amount">{{ s }}</b></dd>
        <dt>{{ t('df.c.to') }}</dt><dd>{{ way }}</dd>
        <template v-if="claim.ref"><dt>{{ t('df.c.ref') }}</dt><dd class="pad-ref">{{ claim.ref }}</dd></template>
        <dt>{{ t('df.c.at') }}</dt><dd>{{ payClock(claim.created_at, order.timezone) }}</dd>
      </dl>
    </div>
    <p class="pad-warn" data-testid="pay-ask-warn"><MxIcon name="info" :size="15" />{{ ask.closed ? t('df.c.warn_closed', { s, n: payer }) : t('df.c.warn', { m: way, s }) }}</p>
    <div v-if="error" class="banner bad small" role="alert" data-testid="pay-ask-error">{{ error }}</div>
    <div v-if="can('order.handle')" class="pad-acts">
      <button type="button" class="btn pad-ok" data-help="ord-payask-ok" :disabled="busy" data-testid="pay-ask-ok" @click="decide(true)">{{ t(ask.closed ? 'df.c.ok_closed' : accepts ? 'df.c.ok_accept' : 'df.c.ok') }}</button>
      <button type="button" class="btn" :disabled="busy" data-testid="pay-ask-no" @click="decide(false)">{{ t('df.c.no') }}</button>
    </div>
    <p v-if="!can('order.handle')" class="pad-h">{{ t('df.c.no_perm') }}</p>
    <p v-else-if="!ask.closed" class="pad-h">{{ t('df.c.no_h', { n: payer }) }}</p>
  </section>
</template>

<style scoped>
.pad { display: grid; gap: 10px; padding: 12px 14px 13px; border: 1px solid #cdb6ec; border-radius: 12px; background: #faf6ff; }
.pad h3 { margin: 0; color: #5b2f8f; }
.pad-in { display: flex; gap: 14px; align-items: flex-start; }
.pad-pic { flex: none; width: 132px; height: 176px; border: 1px solid #ddcff0; border-radius: 9px; background: #fff; overflow: hidden; display: grid; place-items: center; }
.pad-pic img { width: 100%; height: 100%; object-fit: contain; }
.pad-none { padding: 8px; color: var(--muted); font: inherit; font-size: 12px; text-align: center; }
.pad-kv { flex: 1; min-width: 0; display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 6px 12px; margin: 0; font-size: 13.5px; }
.pad-kv dt { color: var(--muted); white-space: nowrap; }
.pad-kv dd { margin: 0; overflow-wrap: anywhere; }
.pad-kv dd small { display: block; color: var(--muted); }
.pad-amt { font-size: 18px; color: var(--brand); font-variant-numeric: tabular-nums; }
.pad-ref { font-variant-numeric: tabular-nums; }
.pad-warn { display: flex; gap: 7px; align-items: flex-start; margin: 0; padding: 8px 10px; border: 1px solid #f0d9a6; border-radius: 9px; background: #fdf3dc; color: #7a4f0d; font-size: 13px; line-height: 1.5; }
.pad-warn > :first-child { flex: none; margin-block-start: 2px; }
.pad-acts { display: flex; gap: 9px; }
.pad-acts .btn { min-height: 42px; }
.pad-ok { flex: 1; background: #237a47; border-color: #237a47; color: #fff; font-weight: 700; }
.pad-h { margin: 0; color: var(--muted); font-size: 12.5px; line-height: 1.5; }
@media (max-width: 480px) { .pad-in { gap: 10px; } .pad-pic { width: 104px; height: 140px; } }
</style>
