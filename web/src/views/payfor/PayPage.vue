<script setup lang="ts">
// 帮 TA 付款, /pay/<code> (docs/PAY_FOR_ME_DESIGN.md §6, §11, mockups 03 and
// 05): what a friend sees of an order and how they pay it. Anyone with the
// link sees who asks, for what and how much; to pay one signs in, so that a
// refund finds its way back. It shows no address, number or note: the server
// sends none. Every amount is the server's.
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, newKey } from '../../api'
import { loadCustomer, loginRoute } from '../../customer'
import { avatarOf } from '../../face'
import { locale, money, mn, t } from '../../i18n'
import { useLive } from '../../live'
import { useNow } from '../../now'
import { serverNow } from '../../serverClock'
import {
  PAY_REPORT_REASONS, declinePay, leavePay, left, live, payByBalance, payForError, payPage, progressText, reportPay, takePay, whyOver, type PayAskPage,
} from '../../payFor'
import '../../posts' // a report's reasons (pz.r.*)
import JobReport from '../jobs/JobReport.vue'
import CustomerFrame from '../me/CustomerFrame.vue'
import PayTransfer from './PayTransfer.vue'

const props = defineProps<{ code: string }>()
const route = useRoute(), router = useRouter()
const p = ref<PayAskPage | null>(null)
const gone = ref(false), error = ref(''), busy = ref(false), ready = ref(false)
const now = useNow(1000)
const clock = computed(() => serverNow(now.value))
const s = (n: number) => money(n, p.value?.currency)

async function load() {
  const code = props.code
  try {
    const next = await payPage(code)
    if (code !== props.code) return
    // their own request: where it is and whom to ask is on the order's page
    if (next.order) { void router.replace(`/o/${next.order}`); return }
    p.value = next; gone.value = false
    document.title = t('dfc.p.title')
  } catch (e) {
    if (code !== props.code) return
    if (e instanceof ApiError && e.status === 404) { p.value = null; gone.value = true } else if (!p.value) error.value = payForError(e)
    else throw e
  }
}
// who reads is told of what becomes of it by their own stream; the page also reads itself now and then
const stream = useLive(() => ready.value && p.value?.signed_in ? '/customer/events' : null, load, { quiet: true })
onMounted(async () => { await loadCustomer().catch(() => false); await load(); ready.value = true; stream.reconnect() })
watch(() => props.code, () => { p.value = null; how.value = ''; void load() })

const isLive = computed(() => !!p.value && live(p.value))
const face = (f?: { handle?: string; avatar?: boolean; name: string }) => f ? avatarOf({ kind: 'customer', ...f }) : ''
const who = computed(() => p.value?.payer?.name ?? t('dfc.p.somebody'))
const asker = computed(() => p.value?.asker.name ?? '')
const hhmm = (iso?: string) => iso ? new Date(iso).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' }) : ''
// somebody else is paying it, or sent a transfer
const taken = computed(() => !!p.value && (p.value.status === 'paying' || p.value.status === 'checking') && !p.value.mine)
const canPay = computed(() => !!p.value && p.value.role === 'friend' && (p.value.status === 'open' || p.value.status === 'paying' && !!p.value.mine))
const wayNames = computed(() => (p.value?.ways ?? []).map(w => w.names?.[locale.value] || w.name).join(t('dfc.comma')))
// how: their balance when it covers all of it, else a transfer, until they choose
const how = ref<'' | 'credit' | 'transfer'>('')
const way = computed(() => {
  const b = p.value?.balance, credit = !!b?.enough && !b.frozen
  if (how.value === 'credit' && credit) return 'credit'
  if (how.value === 'transfer' && p.value?.ways.length) return 'transfer'
  return credit ? 'credit' : p.value?.ways.length ? 'transfer' : ''
})
// transferring: the order is held for them, or they say what they sent when it was over
const transferring = ref(false)
const held = computed(() => !!p.value && p.value.status === 'paying' && !!p.value.mine)
watch(held, on => { if (on && !p.value?.balance?.enough) transferring.value = true; if (!on && !p.value?.late) transferring.value = false })

async function act(fn: () => Promise<PayAskPage>, after?: () => void) {
  if (busy.value) return
  busy.value = true; error.value = ''
  try { p.value = await fn(); after?.() } catch (e) {
    error.value = payForError(e, p.value?.currency)
    await load().catch(() => undefined)
  } finally { busy.value = false }
}
// one key for one amount: pressed again after an answer that was lost, it is paid once
let key = '', keyOf = ''
function byBalance() {
  const a = p.value!
  if (!window.confirm(t('dfc.p.sure', { s: s(a.amount), store: a.store, left: s(a.balance!.left) }))) return
  const what = `${a.code}:${a.amount}`
  if (keyOf !== what) { key = newKey(); keyOf = what }
  void act(() => payByBalance(a.code, a.amount, key))
}
const toTransfer = () => act(() => takePay(props.code), () => { transferring.value = true; window.scrollTo(0, 0) })
const notNow = () => act(() => leavePay(props.code), () => { transferring.value = false })
const decline = () => act(() => declinePay(props.code))
const signIn = () => void router.push(loginRoute(route.fullPath))
function goBack() {
  if (transferring.value && !p.value?.late) { transferring.value = false; return }
  if (window.history.state?.back) router.back(); else void router.replace('/')
}
const reporting = ref(false), reported = ref(false)

// where the order is, to who paid it: nothing of where it goes
const steps = computed(() => {
  const at = p.value?.progress
  if (!at) return []
  const late = at === 'ready' || at === 'way'
  const order = ['shop', 'making', 'done'] as const
  const i = late ? 1 : order.indexOf(at as 'shop')
  return order.map((k, n) => ({ k, label: progressText(n === 1 && late ? at : k, p.value?.pickup), cls: at === 'done' || n < i ? 'done' : n === i ? 'cur' : '' }))
})
</script>

<template>
  <div class="phone warm pp" data-testid="pay-page" :data-status="p?.status ?? (gone ? 'gone' : '')" :data-role="p?.role">
    <CustomerFrame active="messages" solo>
    <header class="pp-top" :class="{ tall: p && !transferring && p.status !== 'paid' }">
      <div class="bar">
        <button type="button" :aria-label="t('back')" data-testid="pay-back" @click="goBack"><svg class="rtl-flip" viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
        <b>{{ t(transferring ? 'dfc.t.title' : 'dfc.p.title') }}</b><span></span></div>
      <div v-if="p && !transferring && p.status !== 'paid'" class="ask">
        <img v-if="face(p.asker)" :src="face(p.asker)" alt="" /><span v-else class="ph">{{ [...asker][0] }}</span>
        <h1 data-testid="pay-asker">{{ t('dfc.p.asks', { n: asker }) }}</h1>
        <p v-if="p.note" data-testid="pay-note-said">{{ p.note }}</p>
      </div>
    </header>

    <div v-if="gone" class="pp-body"><div class="card mid" data-testid="pay-gone"><p>{{ t('dfc.p.gone') }}</p><router-link to="/" class="btn">{{ t('dfc.p.home') }}</router-link></div></div>
    <div v-else-if="!p" class="pp-body muted">{{ error || t('loading') }}</div>

    <!-- the transfer: held for them, or late -->
    <div v-else-if="transferring && (held || p.late)" class="pp-body">
      <div v-if="held" class="banner warn" data-testid="pay-held">⏱ {{ t('dfc.t.held', { t: left(p.hold_until, clock) || '0:00' }) }}</div>
      <div v-if="p.claim?.status === 'refused'" class="banner bad" data-testid="pay-refused">{{ t('dfc.t.refused') }}</div>
      <PayTransfer :p="p" :amount="held ? p.amount : p.late!" @sent="x => { p = x; transferring = false }" @moved="load" />
      <button v-if="held" type="button" class="btn link" :disabled="busy" data-testid="pay-leave" @click="notNow">{{ t('dfc.t.leave') }}</button>
    </div>

    <!-- paid by who reads this -->
    <div v-else-if="p.status === 'paid' && p.mine" class="pp-body">
      <div class="card paid" data-testid="pay-done"><span class="ok" aria-hidden="true">✓</span>
        <h1>{{ t('dfc.d.head', { n: asker }) }}</h1><b data-testid="pay-done-amount">{{ s(p.amount) }}</b>
        <small>{{ t(p.paid_how === 'credit' ? 'dfc.d.line_credit' : 'dfc.d.line_transfer', { store: p.store, time: hhmm(p.paid_at) }) }}</small></div>
      <div v-if="p.owed" class="banner info" data-testid="pay-owed">{{ t('dfc.d.owed', { s: s(p.owed) }) }}</div>
      <div v-if="p.back" class="banner ok" data-testid="pay-back-money">{{ t('dfc.d.back', { s: s(p.back) }) }}</div>
      <div v-if="p.thanks" class="card said" data-testid="pay-thanks"><img v-if="face(p.asker)" :src="face(p.asker)" alt="" /><span v-else class="ph">{{ [...asker][0] }}</span><span><b>{{ asker }}</b>{{ p.thanks }}</span></div>
      <div class="card"><div class="row"><h2>{{ t('dfc.d.order') }}</h2><small>{{ t('dfc.d.rough') }}</small></div>
        <p v-if="p.progress === 'closed'" data-testid="pay-progress" data-at="closed">{{ t('dfc.d.closed') }}</p>
        <ol v-else class="line" data-testid="pay-progress" :data-at="p.progress"><li class="done"><span>{{ t('dfc.d.you') }}</span><small>{{ hhmm(p.paid_at) }}</small></li>
          <li v-for="x in steps" :key="x.k" :class="x.cls"><span>{{ x.label }}</span></li></ol></div>
      <div class="card facts"><dl><dt>{{ t('dfc.d.refund') }}</dt><dd>{{ t(p.paid_how === 'credit' ? 'dfc.d.refund_credit' : 'dfc.d.refund_transfer') }}</dd>
        <dt>{{ t('dfc.d.where') }}</dt><dd><router-link to="/orders?tab=paid-for" data-testid="pay-list">{{ t('dfc.d.where_h') }}</router-link></dd></dl></div>
      <router-link v-if="p.chat" class="btn block" :to="`/me/chats/${p.chat}`" data-testid="pay-chat">{{ t('dfc.d.chat', { n: asker }) }}</router-link>
    </div>

    <div v-else class="pp-body" :class="{ up: p.status !== 'paid' }">
      <div v-if="error" class="banner bad" data-testid="pay-error">{{ error }}</div>
      <!-- over, or paid by somebody else -->
      <div v-if="!isLive" class="card mid" data-testid="pay-over" :data-why="p.status === 'paid' ? 'paid' : p.end_reason || p.status">
        <template v-if="p.status === 'paid'"><h2>{{ t('dfc.p.paid_other', { n: who }) }}</h2><p>{{ t('dfc.p.paid_other_h') }}</p></template>
        <template v-else><h2>{{ t('dfc.p.over') }}</h2><p>{{ whyOver(p) }}</p></template></div>
      <!-- the bill -->
      <div v-if="p.goods.length" class="card" data-testid="pay-bill">
        <div class="due"><span><small>{{ t('dfc.p.to', { store: p.store }) }}</small><b data-testid="pay-amount">{{ s(p.amount) }}</b></span>
          <small v-if="p.status === 'open' && left(p.expires_at, clock)" data-testid="pay-left">{{ t('dfc.c.left', { t: left(p.expires_at, clock) }) }}</small></div>
        <div v-for="(g, i) in p.goods" :key="i" class="good" data-testid="pay-good"><img v-small="44" v-if="g.pic" :src="g.pic" alt="" loading="lazy" /><span v-else class="ph">{{ [...mn(g)][0] }}</span>
          <span class="grow">{{ mn(g) }} ×{{ g.qty }}</span><span>{{ s(g.amount) }}</span></div>
        <div v-for="l in p.lines" :key="l.key" class="fee" data-testid="pay-line" :data-key="l.key"><span>{{ t('dfc.p.l.' + l.key) }}</span><span>{{ l.amount < 0 ? '−' + s(-l.amount) : s(l.amount) }}</span></div>
      </div>

      <div v-if="taken" class="banner warn" data-testid="pay-taken"><b>{{ p.status === 'checking' ? t('dfc.c.checking') : t('dfc.p.taken', { n: who }) }}</b><br />{{ t(p.status === 'checking' ? 'dfc.c.checking_h' : 'dfc.p.taken_h', { n: who }) }}</div>
      <div v-else-if="p.mine && p.status === 'checking'" class="card mid" data-testid="pay-checking"><h2>{{ t('dfc.t.checking') }}</h2><p>{{ t('dfc.t.checking_h', { s: s(p.claim?.amount ?? p.amount) }) }}</p></div>
      <div v-else-if="!isLive && p.claim?.status === 'submitted'" class="card mid" data-testid="pay-checking"><h2>{{ t('dfc.t.checking') }}</h2><p>{{ t('dfc.t.checking_back', { s: s(p.claim.amount) }) }}</p></div>

      <div v-if="p.late" class="card mid" data-testid="pay-late"><h2>{{ t('dfc.t.late') }}</h2><p>{{ t(p.end_reason === 'self' || p.end_reason === 'withdrawn' ? 'dfc.t.late_again' : 'dfc.t.late_h', { s: s(p.late) }) }}</p>
        <button type="button" class="btn" data-testid="pay-late-go" @click="transferring = true">{{ t('dfc.t.late') }}</button></div>

      <div v-if="canPay" class="card" data-testid="pay-how">
        <h2>{{ t('dfc.p.how') }}</h2>
        <button v-if="p.balance && (p.balance.have || p.balance.frozen)" type="button" role="radio" :aria-checked="way === 'credit'" class="how" :class="{ on: way === 'credit' }" :disabled="!p.balance.enough || p.balance.frozen"
          data-testid="pay-by-balance" @click="how = 'credit'"><i></i><span><b>{{ t('dfc.p.balance') }}</b>
            <small>{{ p.balance.frozen ? t('dfc.p.balance_frozen') : p.balance.enough ? t('dfc.p.balance_ok', { have: s(p.balance.have), left: s(p.balance.left) }) : t('dfc.p.balance_short', { have: s(p.balance.have) }) }}</small></span></button>
        <button v-if="p.ways.length" type="button" role="radio" :aria-checked="way === 'transfer'" class="how" :class="{ on: way === 'transfer' }" data-testid="pay-by-transfer" @click="how = 'transfer'"><i></i>
          <span><b>{{ t('dfc.p.transfer') }}</b><small>{{ t('dfc.p.transfer_h', { ways: wayNames }) }}</small></span></button>
        <p v-if="!way" class="small" data-testid="pay-no-way">{{ t('dfc.p.no_way', { n: asker }) }}</p>
      </div>
      <div v-if="p.declined && canPay" class="banner info" data-testid="pay-said-no">{{ t('dfc.p.said_no', { n: asker }) }}</div>
      <div v-if="isLive" class="banner warn" data-testid="pay-warn">🛡 {{ t('dfc.p.warn', { n: asker }) }}</div>
      <p v-if="isLive && !p.signed_in" class="small muted mid" data-testid="pay-sign-why">{{ t('dfc.p.sign_in_h') }}</p>
      <p v-if="p.signed_in && p.status !== 'paid'" class="small muted mid">{{ reported ? t('dfc.p.reported') : t('dfc.p.stranger') }}
        <button v-if="!reported" type="button" class="btn link" data-testid="pay-report" @click="reporting = true">{{ t('dfc.p.report') }}</button></p>

      <div v-if="canPay || isLive && !p.signed_in" class="pp-foot">
        <button v-if="!p.signed_in" type="button" class="btn primary" data-testid="pay-sign-in" @click="signIn">{{ t('dfc.p.sign_in') }}</button>
        <template v-else>
          <button v-if="!p.declined" type="button" class="btn no" :disabled="busy" data-testid="pay-no" @click="decline">{{ t('dfc.c.no') }}</button>
          <button v-if="way === 'credit'" type="button" class="btn primary" :disabled="busy" data-testid="pay-go" @click="byBalance">{{ t('dfc.p.pay_balance', { s: s(p.amount) }) }}</button>
          <button v-else type="button" class="btn primary" :disabled="busy || !way" data-testid="pay-go" @click="toTransfer">{{ t('dfc.p.go_transfer', { s: s(p.amount) }) }}</button>
        </template>
      </div>
    </div>
    </CustomerFrame>
    <JobReport v-if="reporting" :reasons="PAY_REPORT_REASONS" prefix="pz.r." :title="t('dfc.p.report')" :after="t('dfc.p.report_h')" :send="(r, n) => reportPay(code, r, n)" @close="reporting = false" @done="reporting = false; reported = true" />
  </div>
</template>

<style>
.pp { min-height: 100vh; padding-bottom: calc(96px + env(safe-area-inset-bottom)); font-size: 14px; }
.pp-top { background: var(--red-bg); color: #fff; }
.pp-top .bar { display: grid; grid-template-columns: 48px 1fr 48px; align-items: center; height: 52px; }
.pp-top .bar button { border: 0; background: none; color: #fff; height: 52px; display: grid; place-items: center; cursor: pointer; }
.pp-top .bar b { text-align: center; font-size: 17px; font-weight: 600; }
.pp-top.tall { padding-bottom: 44px; }
.pp-top .ask { display: grid; justify-items: center; gap: 8px; padding: 4px 16px 0; text-align: center; }
.pp-top .ask img, .pp-top .ask .ph { width: 64px; height: 64px; border-radius: 50%; object-fit: cover; border: 3px solid rgba(255, 236, 214, .7); box-sizing: border-box; }
.pp-top .ask .ph { display: grid; place-items: center; background: #5d6fa8; font-size: 26px; font-weight: 600; }
.pp-top h1 { margin: 0; font-size: 19px; font-weight: 600; overflow-wrap: anywhere; }
.pp-top .ask p { margin: 0; background: rgba(255, 255, 255, .16); border-radius: 999px; padding: 5px 16px; font-size: 14px; overflow-wrap: anywhere; }
.pp-body { padding: 12px; display: grid; gap: 10px; align-content: start; }
.pp-body.up { margin-top: -44px; }
.pp .card { border: 0; border-radius: 12px; padding: 14px; background: var(--paper); box-shadow: 0 3px 12px rgba(90, 40, 15, .08); min-width: 0; }
.pp .card h2 { margin: 0; font-size: 15px; font-weight: 600; }
.pp .card p { margin: 0; line-height: 1.6; }
.pp .mid { text-align: center; } .pp .card.mid { display: grid; gap: 8px; justify-items: center; }
.pp .btn { border-radius: 999px; min-height: 40px; }
.pp .btn.link { min-height: 0; }
.pp .btn.primary { background: var(--red); border-color: var(--red); color: #fff; }
.pp .due { display: flex; align-items: flex-end; justify-content: space-between; gap: 10px; margin-bottom: 8px; }
.pp .due > span { display: grid; } .pp .due small { color: var(--muted); font-size: 12px; font-variant-numeric: tabular-nums; }
.pp .due b { font-size: 28px; line-height: 1.2; color: var(--red); font-variant-numeric: tabular-nums; }
.pp .good { display: flex; align-items: center; gap: 10px; padding: 5px 0; }
.pp .good img, .pp .good .ph { width: 42px; height: 42px; border-radius: 8px; object-fit: cover; flex: none; } .pp .good .ph { display: grid; place-items: center; background: var(--gold-soft); color: #b98a3a; }
.pp .good .grow { flex: 1; min-width: 0; overflow-wrap: anywhere; }
.pp .fee { display: flex; justify-content: space-between; gap: 10px; padding: 4px 0; color: #5d5046; }
.pp .how { display: flex; align-items: center; gap: 12px; width: 100%; margin-top: 10px; padding: 12px 14px; border: 1px solid var(--line); border-radius: 12px; background: #fff; font: inherit; color: var(--ink); text-align: start; cursor: pointer; }
.pp .how.on { border: 1.5px solid var(--red); background: #fdf4f0; }
.pp .how:disabled { opacity: .55; cursor: default; }
.pp .how i { flex: none; width: 18px; height: 18px; border-radius: 50%; border: 1.5px solid #cdbda8; box-sizing: border-box; background: #fff; } .pp .how.on i { border: 6px solid var(--red); }
.pp .how span { min-width: 0; display: grid; gap: 2px; } .pp .how b { font-size: 15px; font-weight: 600; } .pp .how small { color: var(--muted); font-size: 12px; overflow-wrap: anywhere; }
.pp-foot { position: fixed; z-index: 20; inset-inline: 0; bottom: 0; margin: 0 auto; max-width: 560px; box-sizing: border-box; display: flex; align-items: center; gap: 10px; padding: 10px 14px calc(10px + env(safe-area-inset-bottom)); background: var(--paper); border-top: 1px solid var(--line); }
.pp-foot .btn.primary { flex: 1; min-height: 46px; font-size: 16px; } .pp-foot .no { min-height: 46px; border-color: var(--red); color: var(--red); background: #fff; }
.pp-foot small { flex: 0 1 40%; color: var(--muted); font-size: 12px; line-height: 1.4; }
.pp .paid { display: grid; justify-items: center; gap: 6px; text-align: center; border: 1px solid #a9d3bb; background: #f3faf5; color: #1f6b41; padding: 20px 14px; }
.pp .paid .ok { width: 56px; height: 56px; border-radius: 50%; display: grid; place-items: center; background: #23784b; color: #fff; font-size: 30px; }
.pp .paid h1 { margin: 4px 0 0; font-size: 18px; font-weight: 600; } .pp .paid b { font-size: 30px; line-height: 1.2; } .pp .paid small { color: #5b6d60; }
.pp .said { display: flex; align-items: center; gap: 12px; } .pp .said img, .pp .said .ph { width: 40px; height: 40px; border-radius: 50%; object-fit: cover; flex: none; }
.pp .said .ph { display: grid; place-items: center; background: #5d6fa8; color: #fff; font-weight: 600; } .pp .said > span:last-child { display: grid; gap: 2px; min-width: 0; overflow-wrap: anywhere; }
.pp .row { display: flex; align-items: baseline; justify-content: space-between; gap: 10px; margin-bottom: 8px; } .pp .row small { color: var(--muted); font-size: 12px; }
.pp .line { list-style: none; margin: 0; padding: 0; }
.pp .line li { position: relative; padding: 0 0 14px; padding-inline-start: 24px; display: flex; justify-content: space-between; } .pp .line li:last-child { padding-bottom: 0; }
.pp .line li::before { content: ''; position: absolute; inset-inline-start: 3px; top: 5px; width: 11px; height: 11px; border-radius: 50%; background: #d9ccba; z-index: 1; }
.pp .line li:not(:last-child)::after { content: ''; position: absolute; inset-inline-start: 8px; top: 8px; bottom: -4px; width: 2px; background: #eadccb; }
.pp .line li.done::before { background: #23784b; } .pp .line li.cur::before { background: var(--red); box-shadow: 0 0 0 4px #f5ddd2; } .pp .line li.cur { color: var(--red); } .pp .line small { color: var(--muted); }
.pp .facts dl { margin: 0; display: grid; grid-template-columns: auto 1fr; gap: 8px 14px; } .pp .facts dt { color: var(--muted); } .pp .facts dd { margin: 0; } .pp .facts a { color: var(--red); }
@media (min-width: 768px) {
  .pp.phone { max-width: none; }
  .pp-top { border-radius: 14px; max-width: 560px; margin: 0 auto; } .pp-body { max-width: 560px; margin-inline: auto; } .pp-body.up { margin-top: -44px; }
  .pp-foot { position: static; border: 0; background: none; padding: 4px 0; }
}
</style>
