<script setup lang="ts">
// An order of a store's 拼单 on its customer's page (docs/MERCHANT_GROUP_ORDER_DESIGN.md
// SJ21–SJ24, SJ45, mockup 06): the big 取餐号, where the run is (made after its
// deadline, closed, not enough orders, called off), the way to its page; and,
// for a run paid first, what is left to transfer and how: the store's code
// of each online way, its holder and account, the screenshot, and what the
// store said of it. Every amount is the server's (run_pay.due); the page sends
// back what it showed, so a total that changed meanwhile is refused (PAY_CHANGED).
import { computed, ref, watch } from 'vue'
import { ApiError } from '../../api'
import { locale, money, t, whenText } from '../../i18n'
import '../../addresses'
import { shrinkTo, unreadable } from '../../photo'
import { claimRunPay, runCodePath, runError, runOpen, runTitle, sendRunProof } from '../../runs'
import type { Order } from '../../types'

const props = defineProps<{ order: Order; token: string }>()
const emit = defineEmits<{ (e: 'update', o: Order): void }>()
const o = computed(() => props.order)
const run = computed(() => o.value.run!)
const tz = computed(() => o.value.timezone)
const cur = computed(() => o.value.currency)
const no = computed(() => o.value.run_no ? String(o.value.run_no).padStart(2, '0') : '')
const gone = computed(() => ['cancelled', 'rejected'].includes(o.value.display_status))
const closesAt = computed(() => whenText(run.value.closes_at, tz.value))
const state = computed(() => {
  const s = run.value.status ?? 'open'
  // the rider at the place: come with the number (SJ29)
  const f = o.value.fulfillment_status
  if (!gone.value && f === 'arrived' && run.value.mode === 'drop') return t('rn.o.arrived', { place: run.value.place_name ?? '', no: no.value })
  if (!gone.value && f === 'delivered') return t('rn.o.delivered')
  if (s === 'failed') return t('rn.o.failed')
  if (s === 'cancelled') return t('rn.o.cancelled')
  if (s === 'open' && !gone.value) return t('rn.o.wait', { closes: closesAt.value })
  if (!gone.value) return t('rn.o.closed')
  return ''
})

// ---- paid first (SJ45) ----
const pay = computed(() => o.value.run_pay ?? null)
const claim = computed(() => pay.value?.claim ?? null)
// a transfer may be sent while the run takes orders, and none is being looked at
const canSend = computed(() => !!pay.value && !pay.value.paid && pay.value.due > 0 && !gone.value && claim.value?.status !== 'submitted'
  && runOpen({ status: run.value.status, closes_at: pay.value.closes_at }))
const way = ref(0)
watch(() => pay.value?.ways, ws => { if (ws?.length && !ws.some(w => w.channel_id === way.value)) way.value = ws[0].channel_id }, { immediate: true })
const chosen = computed(() => pay.value?.ways.find(w => w.channel_id === way.value) ?? null)
const wayName = (w: { name: string; names?: Record<string, string> }) => w.names?.[locale.value] || w.name
const codeSrc = computed(() => chosen.value ? '/api/v1' + runCodePath(props.token, chosen.value.channel_id) + '?v=' + (chosen.value.pic ?? 0) : '')

const shot = ref<Blob | null>(null)
// what was left to pay when the screenshot was chosen: the page reads the
// order again by itself, and a total that moved since is not what was sent
// (review d70f746 F19-17)
const shotDue = ref(0)
const shotUrl = ref('')
const ref_ = ref('')
const busy = ref(false)
const err = ref('')
async function picked(ev: Event) {
  const f = (ev.target as HTMLInputElement).files?.[0]
  ;(ev.target as HTMLInputElement).value = ''
  if (!f) return
  err.value = ''
  const due = pay.value?.due ?? 0
  try {
    // the server takes a JPEG of at most 600 KB
    const b = await shrinkTo(f, 1600, 590 << 10)
    if (b.size > 590 << 10) { err.value = t('rn.o.too_big'); return }
    if (shotUrl.value) URL.revokeObjectURL(shotUrl.value)
    shot.value = b; shotUrl.value = URL.createObjectURL(b); shotDue.value = due
  } catch (e) { err.value = t(unreadable(e) ? 'ad.e.photo_read' : 'rn.o.too_big') }
}
function dropShot() {
  if (shotUrl.value) URL.revokeObjectURL(shotUrl.value)
  shot.value = null; shotUrl.value = ''
}
async function send() {
  const to = chosen.value
  if (!pay.value || !to || !shot.value || busy.value) return
  busy.value = true; err.value = ''
  try {
    const p = await sendRunProof(props.token, shot.value)
    const next = await claimRunPay(props.token, { channel_id: to.channel_id, proof_id: p.id, ref: ref_.value.trim(), amount: shotDue.value })
    dropShot(); ref_.value = ''
    emit('update', next as Order)
  } catch (e) {
    // the total moved: the screenshot is of another amount
    if (e instanceof ApiError && e.code === 'PAY_CHANGED') dropShot()
    err.value = e instanceof ApiError && e.code === 'FILE_TOO_LARGE' ? t('rn.o.too_big') : runError(e, cur.value)
  } finally { busy.value = false }
}
</script>

<template>
  <section class="od-card orun" data-testid="order-run" :data-status="run.status">
    <div class="orun-top">
      <div v-if="no && !gone" class="orun-no" data-testid="order-run-no"><small>{{ t('rn.o.no') }}</small><b>{{ no }}</b></div>
      <div class="grow">
        <b class="orun-title">{{ runTitle(run, tz) }}</b>
        <p v-if="state" class="orun-state" data-testid="order-run-state">{{ state }}</p>
      </div>
      <router-link :to="`/go/${run.code}`" class="btn small" data-testid="order-run-page">{{ t('rn.o.page') }}</router-link>
    </div>

    <!-- paid first: what is left, where to send it, the screenshot -->
    <div v-if="pay && !gone" class="orun-pay" data-testid="order-run-pay" :data-paid="pay.paid || undefined">
      <div class="orun-due">
        <b>{{ t('rn.o.pay') }}</b>
        <span v-if="pay.paid" class="orun-ok" data-testid="order-run-paid">{{ t('rn.o.paid') }}</span>
        <span v-else data-testid="order-run-due">{{ t('rn.o.due', { s: money(pay.due, cur) }) }}</span>
      </div>
      <template v-if="!pay.paid">
        <div v-if="claim?.status === 'submitted'" class="banner info" data-testid="order-run-sent">
          <b>{{ t('rn.o.sent') }}</b> · {{ money(claim.amount, cur) }}<br /><small>{{ t('rn.o.sent_h') }}</small></div>
        <div v-else-if="claim?.status === 'refused'" class="banner warn" data-testid="order-run-refused">{{ t('rn.o.refused') }}</div>
        <template v-if="canSend">
          <p v-if="!pay.ways.length" class="muted small" data-testid="order-run-noway">{{ t('rn.o.no_way') }}</p>
          <template v-else>
            <div class="orun-ways" role="radiogroup" :aria-label="t('rn.o.way')">
              <button v-for="w in pay.ways" :key="w.channel_id" type="button" role="radio" :aria-checked="w.channel_id === way"
                :class="{ on: w.channel_id === way }" data-testid="order-run-way" @click="way = w.channel_id">
                <img v-if="w.icon_url" :src="w.icon_url" alt="" />{{ wayName(w) }}</button>
            </div>
            <div v-if="chosen" class="orun-code">
              <img :src="codeSrc" :alt="wayName(chosen)" data-testid="order-run-code" />
              <div class="orun-acct">
                <p>{{ t('rn.o.code_h', { s: money(pay.due, cur) }) }}</p>
                <p v-if="chosen.holder" data-testid="order-run-holder">{{ t('rn.o.holder', { s: chosen.holder }) }}</p>
                <p v-if="chosen.account" data-testid="order-run-account">{{ t('rn.o.account', { s: chosen.account }) }}</p>
                <small class="muted">{{ t('rn.o.save_code') }}</small>
              </div>
            </div>
            <div class="orun-proof">
              <span class="lbl">{{ t('rn.o.proof') }}</span>
              <img v-if="shotUrl" :src="shotUrl" alt="" class="orun-shot" data-testid="order-run-shot" />
              <label class="btn small">
                {{ t(shot ? 'rn.o.repick' : 'rn.o.pick') }}
                <input type="file" accept="image/*" hidden data-testid="order-run-file" @change="picked" />
              </label>
            </div>
            <label class="field" style="margin:8px 0 0"><span>{{ t('rn.o.ref') }}</span>
              <input v-model="ref_" maxlength="40" autocomplete="off" data-testid="order-run-ref" /></label>
            <p v-if="err" class="banner bad" data-testid="order-run-err">{{ err }}</p>
            <button type="button" class="btn primary orun-send" :disabled="!shot || busy" data-testid="order-run-send" @click="send">{{ t('rn.o.send') }}</button>
          </template>
        </template>
        <p class="muted small" data-testid="order-run-deadline">{{ t('rn.o.deadline', { closes: whenText(pay.closes_at, tz) }) }}</p>
      </template>
    </div>
    <!-- closed with a transfer nobody had looked at -->
    <p v-else-if="pay && claim && claim.status !== 'confirmed'" class="banner" :class="claim.status === 'submitted' ? 'info' : 'warn'" data-testid="order-run-off">
      {{ t(claim.status === 'submitted' ? 'rn.o.off_sent' : 'rn.o.off_refused') }}<template v-if="claim.status === 'submitted'"> · {{ money(claim.amount, cur) }}</template></p>
  </section>
</template>

<style scoped>
.orun { display: grid; gap: 12px; }
.orun-top { display: flex; align-items: center; gap: 12px; }
.orun-no { display: grid; justify-items: center; min-width: 74px; padding: 6px 10px; border-radius: 12px; background: var(--red); color: #fff; }
.orun-no small { font-size: 12px; opacity: .85; }
.orun-no b { font-size: 30px; line-height: 1.1; letter-spacing: 1px; font-variant-numeric: tabular-nums; }
.orun-title { display: block; font-size: 15px; }
.orun-state { margin: 2px 0 0; color: var(--muted); font-size: 13px; }
.orun-pay { display: grid; gap: 10px; border-top: 1px dashed var(--line); padding-top: 12px; }
.orun-due { display: flex; justify-content: space-between; align-items: baseline; gap: 10px; }
.orun-due span { font-weight: 700; color: var(--red); }
.orun-due .orun-ok { color: #1f7a3a; }
.orun-ways { display: flex; flex-wrap: wrap; gap: 8px; }
.orun-ways button { display: inline-flex; align-items: center; gap: 6px; padding: 6px 12px; border-radius: 999px; border: 1.5px solid var(--line); background: #fff; font: inherit; font-size: 14px; cursor: pointer; }
.orun-ways button.on { border-color: var(--red); color: var(--red); font-weight: 700; }
.orun-ways img { width: 18px; height: 18px; object-fit: contain; }
.orun-code { display: flex; gap: 12px; align-items: flex-start; }
.orun-code > img { width: 160px; height: 160px; object-fit: contain; border: 1px solid var(--line); border-radius: 10px; background: #fff; flex: none; }
.orun-acct { display: grid; gap: 4px; font-size: 14px; }
.orun-acct p { margin: 0; }
.orun-proof { display: flex; align-items: center; gap: 10px; }
.orun-proof .lbl { font-weight: 600; }
.orun-shot { width: 56px; height: 72px; object-fit: cover; border-radius: 6px; border: 1px solid var(--line); }
.orun-send { justify-self: stretch; }
@media (max-width: 420px) {
  .orun-code { flex-direction: column; align-items: center; }
  .orun-code > img { width: 200px; height: 200px; }
}
</style>
