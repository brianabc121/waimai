<script setup lang="ts">
// A group order on a post in the plaza (docs/MERCHANT_GROUP_ORDER_DESIGN.md
// GC7, GC8): a 商家拼单 as the fan groups' card shows it (SJ13: where and
// when, the deadline and what is left of it, the delivery fee each, pay
// first, what it sells only, how many ordered and the room left, one's own
// number), or a customer's group order (the store, how it is served, when it
// closes, how many are in it, a treat; never where it goes). "我也要" /
// "加入拼单" open its page; once it is over the card says how and has no button.
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { money, t, whenText } from '../../i18n'
import type { CardView } from '../../cards'
import { runLeft, runOpen, runTitle } from '../../runs'
import { serverNow } from '../../serverClock'
import '../../plazaRuns'

const props = defineProps<{ v: CardView; customer: boolean }>()
const emit = defineEmits<{ go: [] }>()
const now = ref(serverNow())
let tick = 0
onMounted(() => { tick = window.setInterval(() => { now.value = serverNow() }, 30000) })
onUnmounted(() => window.clearInterval(tick))

const r = computed(() => props.v.run)
const g = computed(() => props.v.gorder)
const runOn = computed(() => props.v.state === 'ok' && !!r.value && runOpen(r.value, now.value))
const goOn = computed(() => props.v.state === 'ok' && !!g.value && Date.parse(g.value.closes_at) > now.value)
// how a run ended, in a few words, as the fan groups' card says it
const runEnded = computed(() => {
  const x = r.value
  if (!x) return t('gc.over')
  if (x.status === 'closed') return t('rn.st_closed', { n: x.orders })
  if (x.status === 'open') return props.v.state === 'gone' ? t('rn.full') : t('rn.closed_short')
  return t('rn.st_' + x.status)
})
const goEnded = computed(() => props.v.state === 'off' ? t('gc.link_off') : t('gc.over'))
const no = (n: number) => String(n).padStart(2, '0')
const pic = computed(() => r.value?.pic || props.v.logo || g.value?.logo || '')
const store = computed(() => props.v.store || g.value?.store || '')
</script>

<template>
  <button v-if="v.k === 'run' && r" type="button" class="cm-card rpc" :class="{ off: !runOn }" data-testid="card-run" :data-state="v.state" :data-code="r.code" @click="emit('go')">
    <span class="rpc-pic"><img v-small="340" v-if="pic" :src="pic" alt="" loading="lazy" /><i v-else>{{ [...store][0] }}</i><em>{{ t('gc.kind') }}</em></span>
    <span class="rpc-body">
      <small class="rpc-by">{{ store }} · {{ t('gc.by_store') }}</small>
      <b class="rpc-title" data-testid="card-run-title">{{ runTitle(r, r.timezone) }}</b>
      <small v-if="runOn" class="rpc-cd" data-testid="card-run-left">{{ t('rn.closes', { time: whenText(r.closes_at, r.timezone) }) }} · {{ t('rn.left', { s: runLeft(r.closes_at, now) }) }}</small>
      <small v-if="r.mode === 'drop'" data-testid="card-run-fee">{{ t('rn.fee', { s: money(r.fee, r.currency) }) }}<template v-if="r.pay === 'first'"> · {{ t('rn.pay_first_short') }}</template></small>
      <small v-else-if="r.pay === 'first'">{{ t('rn.pay_first_short') }}</small>
      <small v-if="r.goods?.length" class="rpc-goods">{{ t('rn.items') }}：{{ r.goods.join('、') }}</small>
      <small class="rpc-count" data-testid="card-run-count">{{ t('rn.orders', { n: r.orders }) }}<template v-if="runOn && r.max_orders"> · {{ t('rn.room', { n: Math.max(r.max_orders - r.orders, 0) }) }}</template><template v-if="runOn && r.need_orders && r.counted < r.need_orders"> · {{ t('rn.need_n', { n: r.need_orders - r.counted }) }}</template></small>
      <span class="rpc-act">
        <em v-if="!runOn" class="rpc-off" data-testid="card-run-ended">{{ runEnded }}</em>
        <span v-if="customer && r.my_run_no" class="btn small go" data-testid="card-run-mine">{{ t('rn.mine', { no: no(r.my_run_no) }) }}</span>
        <span v-else-if="customer && runOn" class="btn small primary go" data-testid="card-run-go">{{ t('rn.go') }}</span>
      </span>
    </span>
  </button>
  <button v-else-if="v.k === 'gorder' && g" type="button" class="cm-card rpc" :class="{ off: !goOn }" data-testid="card-gorder" :data-state="v.state" :data-code="v.code || undefined" @click="emit('go')">
    <span class="rpc-pic"><img v-small="340" v-if="pic" :src="pic" alt="" loading="lazy" /><i v-else>{{ [...store][0] }}</i><em>{{ t('gc.kind') }}</em></span>
    <span class="rpc-body">
      <small class="rpc-by">{{ g.treat ? t('gc.by_treat') : t('gc.by_customer') }}</small>
      <b class="rpc-title" data-testid="card-gorder-store">{{ store }} · {{ g.service_type === 'pickup' ? t('cm.pickup') : t('cm.delivery') }}</b>
      <small v-if="goOn" class="rpc-cd">{{ t('gc.closes', { time: whenText(g.closes_at) }) }} · {{ t('rn.left', { s: runLeft(g.closes_at, now) }) }}</small>
      <small class="rpc-count" data-testid="card-gorder-people">{{ t('gc.people', { n: g.people }) }}</small>
      <small v-if="g.note" class="rpc-goods">“{{ g.note }}”</small>
      <span class="rpc-act">
        <em v-if="!goOn" class="rpc-off" data-testid="card-gorder-ended">{{ goEnded }}</em>
        <span v-if="customer && (g.mine || g.starter)" class="btn small go" data-testid="card-gorder-open">{{ t('gc.open') }}</span>
        <span v-else-if="customer && goOn && v.code" class="btn small primary go" data-testid="card-gorder-join">{{ t('gc.join') }}</span>
      </span>
    </span>
  </button>
</template>

<style scoped>
.rpc { display: flex; flex-direction: column; align-items: stretch; padding: 0; overflow: hidden; background: #fffaf2; border-color: #ecd6ad; text-align: start; }
.rpc-pic { position: relative; display: block; width: 100%; aspect-ratio: 16 / 7; background: #f6efe4; }
.rpc-pic img { display: block; width: 100%; height: 100%; object-fit: cover; }
.rpc-pic i { display: grid; place-items: center; height: 100%; font-style: normal; font-weight: 700; font-size: 28px; color: #a02c20; }
.rpc-pic em { position: absolute; top: 8px; inset-inline-start: 8px; font-style: normal; font-size: 11px; font-weight: 700; line-height: 18px; padding: 0 6px; border-radius: 4px; background: var(--red, #a02c20); color: #fff; }
.rpc-body { display: flex; flex-direction: column; gap: 3px; padding: 9px 12px 11px; min-width: 0; }
.rpc-by { color: #8a6d4f; }
.rpc-title { font-size: 15px; line-height: 1.4; overflow-wrap: anywhere; }
.rpc-cd { color: #a02c20; font-weight: 600; }
.rpc-goods { color: #6b5a4c; overflow-wrap: anywhere; }
.rpc-count { color: #5b4636; }
.rpc-act { display: flex; align-items: center; justify-content: flex-end; gap: 8px; margin-top: 4px; min-height: 28px; }
.rpc-off { margin-inline-end: auto; font-style: normal; color: #9b8b7d; font-size: 13px; }
.rpc.off .rpc-pic img { filter: grayscale(.6); opacity: .8; }
</style>
