<script setup lang="ts">
// A group order on its message in a group customers made
// (docs/USER_GROUP_DESIGN.md §11.2 steps 2 and 5, mockup 05): the store, how
// it stands, how many added goods, and the way in. Once ordered it says
// what the reader owes the starter, as the server worked it out.
import { computed, onBeforeUnmount, watch } from 'vue'
import { money, t } from '../../i18n'
import { whenShort } from '../../groups'
import { gorderLine, type GOrderCard } from '../../groupOrders'
import { serverNow } from '../../serverClock'

const props = defineProps<{ c: GOrderCard }>()
// due: its time came while the page was open (read it again)
const emit = defineEmits<{ open: []; due: [] }>()

const live = computed(() => props.c.state === 'open' || props.c.state === 'closed')
const action = computed(() => props.c.state !== 'open' ? t(props.c.starter && props.c.state === 'closed' ? 'ug.go.to_checkout' : 'ug.go.open')
  : t(props.c.mine ? 'ug.go.change_mine' : 'ug.go.add_mine'))
const owes = computed(() => props.c.state !== 'ordered' ? ''
  // a treat says nobody owes (docs/MERCHANT_GROUP_ORDER_DESIGN.md FX10)
  : props.c.treat ? (props.c.starter ? t('ug.go.treat_you') : t('ug.go.treat_card'))
  : props.c.due == null ? '' : t(props.c.starter ? 'ug.go.owed_you' : 'ug.go.you_owe', { amt: money(props.c.due, props.c.currency) }))

// when it stops taking goods the card is read again, by the server's clock;
// and again while the answer still says open (review d70f746 F19-27)
let timer = 0
function ask() {
  if (props.c.state !== 'open') return
  emit('due')
  timer = window.setTimeout(ask, 30000)
}
watch(() => [props.c.state, props.c.closes_at].join(), () => {
  clearTimeout(timer)
  if (props.c.state !== 'open') return
  const ms = new Date(props.c.closes_at).getTime() - serverNow()
  if (ms < 2 ** 31 - 1) timer = window.setTimeout(ask, Math.max(0, ms) + 500)
}, { immediate: true })
onBeforeUnmount(() => clearTimeout(timer))
</script>

<template>
  <div class="goc" :class="{ over: !live && c.state !== 'ordered' }" data-testid="gorder-card" :data-state="c.state" role="button" tabindex="0"
    @click.stop="emit('open')" @keydown.enter="emit('open')">
    <div class="goc-head">
      <img v-small="60" v-if="c.logo" :src="c.logo" alt="" loading="lazy" /><span v-else class="goc-ph">{{ [...c.store][0] }}</span>
      <span class="goc-two"><small>🛒 {{ t('ug.go.title') }} · {{ t('ug.go.way_' + c.service_type) }}<template v-if="c.treat"> · 🎁 {{ t('ug.go.pay_treat') }}</template></small><b>{{ c.store }}</b></span>
    </div>
    <p v-if="c.note" class="goc-note">{{ c.note }}</p>
    <div class="goc-line" data-testid="gorder-card-state">{{ gorderLine(c, whenShort) }}</div>
    <div class="goc-line muted" data-testid="gorder-card-people">{{ c.people ? t('ug.go.people', { n: c.people }) : t('ug.go.nobody') }}</div>
    <div v-if="owes" class="goc-due" data-testid="gorder-card-due">{{ owes }}</div>
    <button type="button" class="btn small" :class="{ primary: c.state === 'open' || (c.starter && c.state === 'closed') }" data-testid="gorder-card-go">{{ action }}</button>
  </div>
</template>

<style>
.goc { width: 250px; max-width: 100%; display: grid; gap: 6px; padding: 12px; border: 1px solid #ead9cc; border-radius: 12px; background: #fffaf5; cursor: pointer; text-align: start; }
.goc.over { opacity: .7; }
.goc-head { display: flex; align-items: center; gap: 10px; min-width: 0; }
.goc-head img, .goc-ph { width: 38px; height: 38px; border-radius: 9px; object-fit: cover; flex: none; }
.goc-ph { display: grid; place-items: center; background: #ead9cc; color: #6b5a4c; font-weight: 700; }
.goc-two { display: grid; min-width: 0; } .goc-two small { color: var(--muted, #7b6657); font-size: 12px; } .goc-two b { overflow-wrap: anywhere; }
.goc-note { margin: 0; font-size: 14px; overflow-wrap: anywhere; }
.goc-line { font-size: 13px; } .goc-line.muted { color: var(--muted, #7b6657); }
.goc-due { font-size: 14px; font-weight: 700; color: var(--red, #a02c20); font-variant-numeric: tabular-nums; }
.goc .btn { justify-self: start; }
</style>
