<script setup lang="ts">
// A friend paying an order, on the order's own page (docs/PAY_FOR_ME_DESIGN.md
// §4, mockups 01 ③ and 04): while it waits for one the time left, who it went
// to and who looked, and the ways on: somebody else, paying it oneself,
// cancelling. Of an order the store has, asking; once paid, who did, the thanks
// and whom a refund goes to. Amounts and times are the server's.
import { computed, ref, watch } from 'vue'
import { money, t } from '../../i18n'
import { useNow } from '../../now'
import { serverNow } from '../../serverClock'
import { PAY_NOTE_MAX, endPayAsk, left, payForError, thankPayer, type FriendPaySend } from '../../payFor'
import type { Order } from '../../types'
import PayPeople from './PayPeople.vue'

const props = defineProps<{ order: Order; token: string; store: string; open?: boolean }>()
// changed: the order as it is now; moved: read it again; cancel: the page asks and does it
const emit = defineEmits<{ changed: [o: Order]; moved: []; cancel: [] }>()

const o = computed(() => props.order)
const p = computed(() => o.value.friend_pay!)
const ask = computed(() => p.value.ask)
const s = (n: number) => money(n, o.value.currency)
const first = computed(() => ask.value?.timing === 'first' && !!o.value.awaiting_payer)
// the page of who placed it: theirs has the link, and whom it went to
const mine = computed(() => p.value.can || !!ask.value?.code)
const amount = computed(() => ask.value?.amount ?? p.value.need ?? 0)
const now = useNow(1000)
const clock = computed(() => serverNow(now.value))
const held = computed(() => ask.value?.status === 'paying' || ask.value?.status === 'checking')
const asking = computed(() => ask.value?.status === 'open')
const who = computed(() => p.value.payer?.name ?? t('dfc.p.somebody'))
// the ring: what is left of the half hour
const WAIT = 30 * 60
const secs = computed(() => ask.value?.expires_at ? Math.max(0, (new Date(ask.value.expires_at).getTime() - clock.value) / 1000) : 0)
const RING = 2 * Math.PI * 44
const arc = computed(() => RING * (1 - Math.min(1, secs.value / WAIT)))
const hhmm = (iso?: string) => iso ? new Date(iso).toLocaleTimeString('en-GB', { timeZone: o.value.timezone, hour: '2-digit', minute: '2-digit' }) : ''
const nameOf = (x: FriendPaySend) => x.group?.name ?? x.friend?.name ?? ''
const went = computed(() => p.value.sends.filter(x => x.chat || x.group))
const looked = computed(() => p.value.sends.filter(x => !x.chat && !x.group))
const declined = computed(() => p.value.sends.filter(x => x.declined))
// waiting for one friend alone it says their name
const only = computed(() => p.value.sends.length === 1 && p.value.sends[0].friend && !p.value.sends[0].declined ? p.value.sends[0].friend.name : '')
function seenLine(x: FriendPaySend): string {
  if (x.declined) return t('dfc.w.declined')
  if (x.group) return ''
  if (!x.seen) return t('dfc.w.unseen')
  if (!x.seen_at) return t('dfc.w.seen')
  const m = Math.floor((clock.value - new Date(x.seen_at).getTime()) / 60000)
  return m < 1 ? t('dfc.w.seen_now') : m < 60 ? t('dfc.w.seen_ago', { n: m }) : t('dfc.w.seen')
}

// come from the checkout, and not sent to anybody yet: whom to ask is the next thing
const picking = ref(!!props.open && !p.value.sends.length && (p.value.can || asking.value))
watch(held, on => { if (on) picking.value = false })
const busy = ref(false), error = ref('')
async function act(fn: () => Promise<Order>) {
  if (busy.value) return
  busy.value = true; error.value = ''
  try { emit('changed', await fn()) } catch (e) { error.value = payForError(e, o.value.currency); emit('moved') } finally { busy.value = false }
}
const self = () => { if (window.confirm(t('dfc.w.self_ask'))) void act(() => endPayAsk(props.token, 'self')) }
const stop = () => { if (window.confirm(t('dfc.o.stop_ask'))) void act(() => endPayAsk(props.token, 'withdrawn')) }

// ---- thanks, once ----
const words = ref(''), writing = ref(false)
const quick = computed(() => [t('dfc.o.thank_q1', { n: who.value }), t('dfc.o.thank_q2'), t('dfc.o.thank_q3')])
const thank = (w: string) => { if (w.trim()) void act(() => thankPayer(props.token, w.trim())) }
</script>

<template>
  <!-- waiting for a friend: nobody at the store has it yet -->
  <section v-if="first && ask" class="ofp wait" data-testid="friend-pay" :data-status="ask.status">
    <div class="ofp-head">
      <svg v-if="asking" viewBox="0 0 100 100" width="112" height="112" role="img" :aria-label="t('dfc.c.left', { t: left(ask.expires_at, clock) || '0:00' })">
        <circle cx="50" cy="50" r="44" fill="none" stroke="#eadccb" stroke-width="7" />
        <circle cx="50" cy="50" r="44" fill="none" stroke="currentColor" stroke-width="7" stroke-linecap="round" :stroke-dasharray="RING" :stroke-dashoffset="arc" transform="rotate(-90 50 50)" />
        <text x="50" y="57" text-anchor="middle" font-size="21" fill="currentColor" data-testid="friend-pay-left">{{ left(ask.expires_at, clock) || '0:00' }}</text>
      </svg>
      <h1 data-testid="status">{{ ask.status === 'checking' ? t('dfc.w.checking', { n: who }) : ask.status === 'paying' ? t('dfc.w.paying', { n: who })
        : only ? t('dfc.w.head_who', { n: only, s: s(amount) }) : t('dfc.w.head', { s: s(amount) }) }}</h1>
      <p v-if="ask.status === 'checking'">{{ t('dfc.w.checking_h') }}</p>
      <p v-else-if="ask.status === 'paying'" data-testid="friend-pay-held">{{ t('dfc.w.paying_h', { left: left(ask.hold_until, clock) || '0:00' }) }}</p>
      <p v-else>{{ t('dfc.w.first') }}<br />{{ t('dfc.w.until', { time: hhmm(ask.expires_at) }) }}</p>
    </div>
    <div v-if="error" class="banner bad" data-testid="friend-pay-error">{{ error }}</div>
    <div v-for="(x, i) in declined" :key="'no' + i" class="banner warn" data-testid="friend-pay-declined"><b>{{ t('dfc.w.declined_by', { n: nameOf(x) }) }}</b> · {{ t('dfc.w.declined_by_h') }}</div>
    <ol class="ofp-line">
      <li v-for="(x, i) in went" :key="i" class="done" data-testid="friend-pay-sent"><div><b>{{ t('dfc.w.sent_to', { n: nameOf(x) }) }}</b><small>{{ hhmm(x.at) }}</small></div><p v-if="seenLine(x)">{{ seenLine(x) }}</p></li>
      <li v-for="(x, i) in looked" :key="'l' + i" class="done" data-testid="friend-pay-looked"><div><b>{{ t('dfc.w.opened', { n: nameOf(x) }) }}</b><small>{{ hhmm(x.at) }}</small></div><p v-if="x.declined">{{ seenLine(x) }}</p></li>
      <li v-if="!went.length && !looked.length" data-testid="friend-pay-unsent"><div><b>{{ t('dfc.w.not_sent') }}</b></div><p>{{ t('dfc.w.not_sent_h') }}</p></li>
      <li class="cur"><div><b>{{ held ? t(ask.status === 'checking' ? 'dfc.w.checking' : 'dfc.w.paying', { n: who }) : t('dfc.w.step_pay') }}</b></div><p v-if="ask.note">“{{ ask.note }}”</p></li>
      <li><div><b>{{ t('dfc.w.step_shop') }}</b></div></li>
      <li><div><b>{{ t(o.service_type === 'delivery' ? 'dfc.w.step_way' : 'dfc.w.step_pickup') }}</b></div></li>
    </ol>
    <div v-if="mine" class="ofp-acts">
      <button type="button" class="act" :class="{ lead: !went.length }" :disabled="held || busy" data-testid="friend-pay-more" @click="picking = true">
        <span><b>{{ t(went.length ? 'dfc.w.more' : 'dfc.w.send') }}</b><small>{{ t('dfc.w.more_h') }}</small></span><i class="rtl-flip">›</i></button>
      <button type="button" class="act" :disabled="held || busy" data-testid="friend-pay-self" @click="self">
        <span><b>{{ t('dfc.w.self') }}</b><small>{{ t(o.service_type === 'delivery' ? 'dfc.w.self_cod' : 'dfc.w.self_pickup') }}</small></span><i class="rtl-flip">›</i></button>
      <button type="button" class="act red" :disabled="held || busy" data-testid="act-cancel" @click="emit('cancel')">
        <span><b>{{ t('dfc.w.cancel') }}</b><small>{{ t('dfc.w.cancel_h') }}</small></span><i class="rtl-flip">›</i></button>
    </div>
  </section>

  <!-- an order the store has: a friend may pay what is left -->
  <section v-else-if="p.can" class="ofp row1" data-testid="friend-pay" data-status="can">
    <span class="grow"><b>{{ t('dfc.title') }}</b><small>{{ t('dfc.o.ask_h', { s: s(amount) }) }}</small></span>
    <button data-help="od-friend-pay" type="button" class="btn act-go" data-testid="friend-pay-ask" @click="picking = true">{{ t('dfc.o.go') }}</button>
  </section>

  <section v-else-if="ask && (asking || held)" class="ofp" data-testid="friend-pay" :data-status="ask.status">
    <h2>{{ ask.status === 'checking' ? t('dfc.w.checking', { n: who }) : ask.status === 'paying' ? t('dfc.w.paying', { n: who }) : t('dfc.o.asking', { s: s(amount) }) }}</h2>
    <p class="sub">{{ ask.status === 'paying' ? t('dfc.w.paying_h', { left: left(ask.hold_until, clock) || '0:00' }) : t('dfc.o.asking_h') }}</p>
    <div v-if="error" class="banner bad" data-testid="friend-pay-error">{{ error }}</div>
    <ul v-if="p.sends.length" class="ofp-sent">
      <li v-for="(x, i) in p.sends" :key="i" data-testid="friend-pay-sent"><span>{{ nameOf(x) }}</span><small :class="{ no: x.declined }">{{ seenLine(x) || hhmm(x.at) }}</small></li>
    </ul>
    <div v-if="mine" class="ofp-two">
      <button type="button" class="btn act-go" :disabled="held || busy" data-testid="friend-pay-more" @click="picking = true">{{ t(went.length ? 'dfc.w.more' : 'dfc.w.send') }}</button>
      <button type="button" class="btn" :disabled="held || busy" data-testid="friend-pay-stop" @click="stop">{{ t('dfc.o.stop') }}</button>
    </div>
  </section>

  <section v-else-if="ask?.status === 'paid'" class="ofp paid" data-testid="friend-pay" data-status="paid">
    <h2><span class="ok" aria-hidden="true">✓</span>{{ t('dfc.o.paid', { n: who, s: s(amount) }) }}</h2>
    <template v-if="mine">
      <p class="sub">{{ t('dfc.o.paid_h', { n: who }) }}</p>
      <div v-if="error" class="banner bad" data-testid="friend-pay-error">{{ error }}</div>
      <p v-if="p.thanks" class="said" data-testid="friend-pay-thanked">{{ t('dfc.o.thanked', { s: p.thanks }) }}</p>
      <div v-else class="ofp-thanks" data-testid="friend-pay-thank">
        <small>{{ t('dfc.o.thank') }}</small>
        <button v-for="x in quick" :key="x" type="button" class="chip" :disabled="busy" data-testid="friend-pay-quick" @click="thank(x)">{{ x }}</button>
        <button v-if="!writing" type="button" class="chip" data-testid="friend-pay-write" @click="writing = true">{{ t('dfc.o.thank_ph') }}…</button>
        <form v-else class="ofp-write" @submit.prevent="thank(words)"><input v-model="words" :maxlength="PAY_NOTE_MAX" :placeholder="t('dfc.o.thank_ph')" data-testid="friend-pay-words" />
          <button class="btn act-go" :disabled="busy || !words.trim()" data-testid="friend-pay-say">{{ t('dfc.o.send') }}</button></form>
      </div>
    </template>
  </section>

  <PayPeople v-if="picking && mine" :token="token" :store="store" :amount="amount" :currency="o.currency" :pay="p" @close="picking = false" @changed="x => emit('changed', x)" @moved="emit('moved')" />
</template>

<style scoped>
.ofp { background: var(--paper); border-radius: 12px; padding: 12px 14px; box-shadow: 0 3px 12px rgba(90, 40, 15, .08); display: grid; gap: 10px; min-width: 0; }
.ofp h2 { margin: 0; font-size: 15px; font-weight: 600; }
.ofp .sub, .ofp p { margin: 0; color: var(--muted); font-size: 12.5px; line-height: 1.6; }
.ofp .btn { border-radius: 999px; min-height: 36px; }
.act-go { border-color: var(--red); background: #fff; color: var(--red); font-weight: 600; }
.ofp.row1 { display: flex; align-items: center; gap: 12px; }
.ofp.row1 .grow { flex: 1; min-width: 0; display: grid; gap: 3px; }
.ofp.row1 b { font-size: 15px; font-weight: 600; }
.ofp.row1 small { color: var(--muted); font-size: 12.5px; line-height: 1.5; }
.ofp.row1 .btn { flex: none; }
.ofp-head { display: grid; justify-items: center; text-align: center; gap: 6px; padding: 6px 0 2px; color: var(--red); }
.ofp-head svg text { font-variant-numeric: tabular-nums; }
.ofp-head h1 { margin: 2px 0 0; font-size: 20px; font-weight: 600; color: var(--ink); }
.ofp-line { list-style: none; margin: 0; padding: 12px 0 0; border-top: 1px solid var(--line); display: grid; }
.ofp-line li { position: relative; padding: 0 0 14px; padding-inline-start: 24px; }
.ofp-line li:last-child { padding-bottom: 0; }
.ofp-line li::before { content: ''; position: absolute; inset-inline-start: 3px; top: 4px; width: 11px; height: 11px; border-radius: 50%; background: #d9ccba; z-index: 1; }
.ofp-line li:not(:last-child)::after { content: ''; position: absolute; inset-inline-start: 8px; top: 8px; bottom: -4px; width: 2px; background: #eadccb; }
.ofp-line li.done::before { background: #23784b; }
.ofp-line li.cur::before { background: var(--red); box-shadow: 0 0 0 4px #f5ddd2; }
.ofp-line li.cur b { color: var(--red); }
.ofp-line li > div { display: flex; justify-content: space-between; gap: 10px; }
.ofp-line b { font-weight: 500; font-size: 14px; overflow-wrap: anywhere; min-width: 0; }
.ofp-line small { color: var(--muted); font-size: 12px; flex: none; }
.ofp-acts { display: grid; gap: 8px; }
.act { display: flex; align-items: center; gap: 10px; text-align: start; border: 1px solid var(--line); border-radius: 12px; background: #fff; padding: 10px 14px; font: inherit; color: var(--ink); cursor: pointer; }
.act span { flex: 1; min-width: 0; display: grid; gap: 2px; }
.act b { font-size: 15px; font-weight: 600; } .act small { color: var(--muted); font-size: 12px; }
.act i { font-style: normal; color: var(--red); font-size: 20px; }
.act.red b { color: var(--red); }
.act.lead { background: var(--red); border-color: var(--red); } .act.lead b, .act.lead i { color: #fff; } .act.lead small { color: rgba(255, 246, 227, .85); }
.act:disabled { opacity: .5; cursor: default; }
.ofp-sent { list-style: none; margin: 0; padding: 0; display: grid; gap: 6px; }
.ofp-sent li { display: flex; justify-content: space-between; gap: 10px; font-size: 14px; }
.ofp-sent span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ofp-sent small { flex: none; color: var(--muted); } .ofp-sent .no { color: #b4561c; }
.ofp-two { display: flex; gap: 8px; flex-wrap: wrap; }
.ofp.paid { border: 1px solid #a9d3bb; background: #f3faf5; }
.ofp.paid h2 { display: flex; align-items: center; gap: 8px; color: #1f6b41; }
.ok { flex: none; width: 22px; height: 22px; border-radius: 50%; display: grid; place-items: center; background: #23784b; color: #fff; font-size: 13px; }
.said { color: var(--ink) !important; }
.ofp-thanks { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.ofp-thanks small { flex-basis: 100%; color: var(--muted); font-size: 12px; }
.chip { border: 1px solid #cfe3d6; background: #fff; border-radius: 999px; padding: 6px 12px; font: inherit; font-size: 13px; cursor: pointer; color: var(--ink); }
.ofp-write { display: flex; gap: 8px; flex: 1 1 100%; }
.ofp-write input { flex: 1; min-width: 0; border: 1px solid var(--line); border-radius: 999px; padding: 6px 14px; font: inherit; font-size: 15px; background: #fff; }
</style>
