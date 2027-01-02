<script setup lang="ts">
// A request to pay an order as a card in a chat (docs/PAY_FOR_ME_DESIGN.md §5,
// mockup 02): who asks, the store, what, how much and how long, as the server
// reads them now. The one asked pays or says 这次不了, which only the one who
// asked is told; the one who asked follows it on the order's page.
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { money, t } from '../../i18n'
import { useNow } from '../../now'
import { serverNow } from '../../serverClock'
import { declinePay, goodsLine, left, live, payForError, payPath, whyOver, type PayAskCard } from '../../payFor'

// said: only the grey line "A paid ₱469 for B"
const props = defineProps<{ c?: PayAskCard; said?: boolean }>()
// changed: the card as it is now; without one it is not as shown any more, and who shows it reads it again
const emit = defineEmits<{ changed: [c?: PayAskCard] }>()
const router = useRouter()
const ok = computed(() => !!props.c?.code)
const now = useNow(1000)
const clock = computed(() => serverNow(now.value))
// the minutes it was held for somebody are over and nothing was sent: it is
// open to all again, and nobody tells the chats of it
const c = computed<PayAskCard>(() => {
  const p = props.c!
  return p.status === 'paying' && !left(p.hold_until, clock.value) ? { ...p, status: 'open', mine: false, payer: undefined } : p
})
const mine = computed(() => c.value.role === 'asker')
const who = computed(() => c.value.payer?.name ?? t('dfc.p.somebody'))
const head = computed(() => {
  const p = c.value
  switch (p.status) {
    case 'open': return t(mine.value ? 'dfc.c.mine' : 'dfc.c.ask')
    case 'paying': return p.mine ? t('dfc.c.paying_me') : t('dfc.c.paying', { n: who.value })
    case 'checking': return t('dfc.c.checking')
    case 'paid': return p.mine ? t('dfc.c.paid_me') : t('dfc.c.paid', { n: who.value })
    case 'expired': return t('dfc.c.expired')
  }
  return t('dfc.c.over')
})
const tone = computed(() => c.value.status === 'open' ? 'red' : c.value.status === 'paid' ? 'green' : live(c.value) ? 'amber' : 'grey')
const side = computed(() => {
  const p = c.value
  if (p.status === 'paid') return p.paid_at ? new Date(p.paid_at).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' }) : ''
  const l = live(p) ? left(p.status === 'paying' ? p.hold_until : p.status === 'open' ? p.expires_at : '', clock.value) : ''
  return l ? t('dfc.c.left', { t: l }) : ''
})
const line = computed(() => {
  const p = c.value
  if (p.status === 'paying' && !p.mine) return t('dfc.c.paying_h', { n: who.value })
  if (p.status === 'checking') return p.mine ? t('dfc.c.checking_me') : t('dfc.c.checking_h', { n: who.value })
  if (p.status === 'paid') return p.mine ? '' : t('dfc.c.paid_h', { n: who.value })
  if (!live(p)) return whyOver(p)
  return p.declined ? t('dfc.c.said_no') : ''
})
const busy = ref(false), error = ref('')
async function no() {
  if (busy.value) return
  busy.value = true; error.value = ''
  try { emit('changed', await declinePay(c.value.code)) } catch (e) { error.value = payForError(e, c.value.currency); emit('changed') } finally { busy.value = false }
}
const open = () => void router.push(payPath(c.value.code))
</script>

<template>
  <span v-if="said">{{ ok ? t('dfc.sys', { a: who, b: c.asker.name, s: money(c.amount, c.currency) }) : t('dfc.c.gone') }}</span>
  <div v-else-if="!ok" class="pac gone" data-testid="pay-card" data-status="gone">{{ t('dfc.c.gone') }}</div>
  <div v-else class="pac" data-testid="pay-card" :data-status="c.status" :data-role="c.role" @click.stop>
    <div class="top" :class="tone"><b>{{ head }}</b><small v-if="side" data-testid="pay-card-left">{{ side }}</small></div>
    <button type="button" class="mid" data-testid="pay-card-open" @click="open">
      <span v-if="c.goods.some(g => g.pic)" class="pics"><template v-for="(g, i) in c.goods.slice(0, 3)" :key="i"><img v-small="44" v-if="g.pic" :src="g.pic" alt="" loading="lazy" /></template></span>
      <span class="two"><b>{{ c.store }}</b><small>{{ goodsLine(c.goods, c.pieces) }}</small></span>
    </button>
    <p v-if="c.note" class="note">“{{ c.note }}”</p>
    <div class="sum" :class="{ green: c.status === 'paid', off: tone === 'grey' }"><span>{{ t(c.status === 'paid' ? 'dfc.c.was' : 'dfc.c.to_pay') }}</span><b data-testid="pay-card-amount">{{ money(c.amount, c.currency) }}</b></div>
    <p v-if="line" class="line" data-testid="pay-card-line">{{ line }}</p>
    <p v-if="error" class="line bad" data-testid="pay-card-error">{{ error }}</p>
    <div v-if="mine && live(c)" class="acts"><button type="button" class="b" data-testid="pay-card-track" @click="open">{{ t('dfc.c.track') }}</button></div>
    <template v-else-if="c.role === 'friend' && c.status === 'open'">
      <div class="acts"><button v-if="!c.declined" type="button" class="b" :disabled="busy" data-testid="pay-card-no" @click="no">{{ t('dfc.c.no') }}</button>
        <button type="button" class="b go" data-testid="pay-card-pay" @click="open">{{ t('dfc.c.pay') }}</button></div>
      <small class="safe">{{ t('dfc.c.safe') }}</small>
    </template>
    <div v-else-if="c.mine && live(c)" class="acts"><button type="button" class="b go" data-testid="pay-card-on" @click="open">{{ t(c.status === 'paying' ? 'dfc.c.go_on' : 'dfc.c.see') }}</button></div>
  </div>
</template>

<style scoped>
.pac { width: 264px; max-width: 100%; box-sizing: border-box; border: 1px solid #ead9c2; border-radius: 12px; background: #fffdf9; overflow: hidden; text-align: start; color: #2f1810; white-space: normal; }
.pac.gone { padding: 10px 12px; color: #7d7064; font-size: 13px; }
.top { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding: 9px 12px; color: #fff; }
.top b { font-size: 14px; font-weight: 600; min-width: 0; overflow-wrap: anywhere; } .top small { font-size: 12px; flex: none; font-variant-numeric: tabular-nums; }
.red { background: #a23021; } .amber { background: #a86a14; } .green.top { background: #23784b; } .grey { background: #8a7c6c; }
.mid { display: flex; align-items: center; gap: 10px; width: 100%; border: 0; background: none; padding: 10px 12px; font: inherit; color: inherit; text-align: start; cursor: pointer; }
.pics { display: flex; flex: none; }
.pics img { width: 40px; height: 40px; border-radius: 8px; object-fit: cover; border: 2px solid #fffdf9; box-sizing: border-box; }
.pics img + img { margin-inline-start: -16px; }
.two { min-width: 0; display: grid; gap: 2px; }
.two b { font-size: 14px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.two small { font-size: 12px; color: #7d7064; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.note { margin: 0 12px 8px; font-size: 13px; overflow-wrap: anywhere; }
.sum { display: flex; align-items: baseline; justify-content: space-between; gap: 10px; margin: 0 12px; padding: 8px 0; border-top: 1px dashed #e3d3bb; font-size: 13px; color: #7d7064; }
.sum b { font-size: 20px; font-weight: 700; color: #a23021; font-variant-numeric: tabular-nums; } .sum.green b { color: #23784b; } .sum.off b { color: #8a7c6c; }
.line { margin: 0 12px 10px; padding: 7px 10px; border-radius: 8px; background: #f7efe3; font-size: 12px; line-height: 1.5; color: #5d5046; }
.line.bad { background: #fbe9e5; color: #a23021; }
.acts { display: flex; gap: 8px; padding: 2px 12px 12px; }
.b { flex: 1; min-height: 38px; border-radius: 999px; border: 1px solid #d9c7ae; background: #fff; font: inherit; font-size: 14px; color: #2f1810; cursor: pointer; padding: 4px 8px; }
.b.go { flex: 1.5; background: #a23021; border-color: #a23021; color: #fff; font-weight: 600; }
.b:disabled { opacity: .5; }
.safe { display: block; margin: -4px 12px 10px; font-size: 11px; color: #7d7064; line-height: 1.5; }
</style>
