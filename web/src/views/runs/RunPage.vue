<script setup lang="ts">
// A store's 拼单 by its link, /go/<code> (docs/MERCHANT_GROUP_ORDER_DESIGN.md
// SJ15, SJ18, SJ20, mockup 04): anyone may read it, signed in or not: the
// store, where and when, the deadline and what is left of it, the delivery
// fee each, how near it is to going ahead, who ordered what (the first
// character of a name, never an address or an amount). "我也要" opens the
// store's page in its mode (?run=); one with an order of it goes to theirs.
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { customer, loadCustomer, loginRoute } from '../../customer'
import { money, t, whenText } from '../../i18n'
import { storePath } from '../../site'
import { runLeft, runNeeds, runOpen, runTitle, type RunPublic } from '../../runs'
import { serverNow } from '../../serverClock'
import { canPostToPlaza, plazaWritePath } from '../../plazaRuns'

const props = defineProps<{ run: RunPublic }>()
const route = useRoute(), router = useRouter()
const r = computed(() => props.run)
const tz = computed(() => r.value.timezone)
const now = ref(serverNow())
let tick = 0
onMounted(() => {
  tick = window.setInterval(() => { now.value = serverNow() }, 20000)
  document.title = `${r.value.store} · ${runTitle(r.value, tz.value)}`
  void loadCustomer()
})
onUnmounted(() => window.clearInterval(tick))

const open = computed(() => runOpen(r.value, now.value))
const needs = computed(() => runNeeds(r.value))
const room = computed(() => r.value.max_orders != null ? Math.max(0, r.value.max_orders - r.value.orders) : null)
const state = computed(() => {
  switch (r.value.status) {
    case 'failed': return t('rn.st_failed')
    case 'cancelled': return t('rn.st_cancelled')
    case 'done': return t('rn.st_done')
    case 'closed': return t('rn.st_closed', { n: r.value.orders })
  }
  return open.value ? '' : t('rn.st_closed', { n: r.value.orders })
})
const no = (n: number) => String(n).padStart(2, '0')
// the store's page in the run's mode
const shop = computed(() => `${storePath(r.value.slug)}?run=${r.value.code}`)
async function go() {
  if (r.value.my_token) { void router.push(`/o/${r.value.my_token}`); return }
  if (!(await loadCustomer())) { void router.push(loginRoute(shop.value, r.value.slug)); return }
  void router.push(shop.value)
}
const copied = ref(false)
async function share() {
  const url = location.origin + route.path
  try {
    if (navigator.share) { await navigator.share({ title: `${r.value.store} · ${runTitle(r.value, tz.value)}`, url }); return }
    await navigator.clipboard.writeText(url)
    copied.value = true
    setTimeout(() => { copied.value = false }, 2000)
  } catch { /* closed the share sheet */ }
}
function goBack() { if (window.history.state?.back) router.back(); else void router.replace(storePath(r.value.slug)) }
</script>

<template>
  <div class="phone warm rnp" data-testid="run-page" :data-status="r.status" :data-open="open || undefined">
    <header class="ugj-top rnp-top">
      <button class="ugj-back" :aria-label="t('back')" data-testid="rnp-back" @click="goBack"><svg class="rtl-flip" viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
      <button class="btn small rnp-share" data-testid="rnp-share" @click="share">{{ copied ? t('rn.copied') : t('rn.share') }}</button>
    </header>
    <div class="card rnp-card">
      <div class="rnp-store">
        <img v-if="r.logo" class="rnp-logo" :src="r.logo" alt="" /><span v-else class="rnp-ph">{{ [...r.store][0] }}</span>
        <div class="grow"><b>{{ r.store }}</b><small class="rnp-tag">{{ t('rn.tag') }}</small></div>
      </div>
      <h1 data-testid="rnp-title">{{ runTitle(r, tz) }}</h1>
      <p v-if="r.mode === 'drop' && r.place_line" class="small muted rnp-line">{{ r.place_line }}</p>
      <div v-if="state" class="banner warn rnp-state" data-testid="rnp-state">{{ state }}<template v-if="r.end_reason"> · {{ t('rn.why', { s: r.end_reason }) }}</template></div>
      <div v-else class="rnp-clock" data-testid="rnp-clock">⏱ {{ t('rn.closes', { time: whenText(r.closes_at, tz) }) }} · <b>{{ t('rn.left', { s: runLeft(r.closes_at, now) }) }}</b></div>
      <div class="rnp-pills">
        <span v-if="r.mode === 'drop'" class="rnp-pill gold" data-testid="rnp-fee">{{ t('rn.fee', { s: money(r.fee, r.currency) }) }}</span>
        <span v-if="r.mode !== 'own' && r.min_order" class="rnp-pill">{{ t('rn.min_order', { s: money(r.min_order, r.currency) }) }}</span>
        <span class="rnp-pill" :class="r.pay === 'first' ? 'red' : ''" data-testid="rnp-pay">{{ r.pay === 'first' ? t('rn.pay_first') : t('rn.pay_any') }}</span>
      </div>
      <div class="rnp-count" data-testid="rnp-count">
        <b>{{ t('rn.orders', { n: r.orders }) }}</b>
        <span v-if="room != null"> · {{ room ? t('rn.room', { n: room }) : t('rn.full') }}</span>
        <span v-if="needs" class="rnp-need" :class="{ met: needs.met }" data-testid="rnp-need">{{ needs.text }}</span>
      </div>
      <p v-if="r.note" class="rnp-note">“{{ r.note }}”</p>
      <div v-if="r.items.length" class="rnp-items" data-testid="rnp-items">
        <div class="co-label">{{ t('rn.items') }}</div>
        <span v-for="i in r.items" :key="i.item_id" class="rnp-item">{{ i.name }}
          <small v-if="i.cap != null" :class="{ out: i.cap - i.taken <= 0 }">{{ i.cap - i.taken > 0 ? t('rn.item_left', { n: i.cap - i.taken }) : t('rn.item_out') }}</small></span>
      </div>
      <button v-if="r.my_token" class="btn primary block big rnp-go" data-testid="rnp-mine" @click="go">{{ t('rn.mine', { no: no(r.my_run_no ?? 0) }) }}</button>
      <template v-else-if="open && (room == null || room > 0)">
        <button class="btn primary block big rnp-go" data-testid="rnp-go" @click="go">{{ customer.verified ? t('rn.go') : t('rn.sign_in') }}</button>
        <p v-if="!customer.verified" class="small muted rnp-hint">{{ t('rn.login_h') }}</p>
      </template>
      <router-link :to="storePath(r.slug)" class="btn block rnp-store-link" data-testid="rnp-store">{{ t('rn.store') }}</router-link>
      <!-- passed on to the plaza (GC3): on the platform's address, where the plaza is -->
      <router-link v-if="open && canPostToPlaza()" :to="plazaWritePath(r.code)" class="small rnp-place" data-testid="rnp-to-plaza">📣 {{ t('gc.to_plaza') }} · {{ t('gc.to_plaza_h') }}</router-link>
      <router-link v-if="r.place_code" :to="{ path: `/go/p/${r.place_code}`, query: { stay: '1' } }" class="small rnp-place" data-testid="rnp-place">🔔 {{ t('rn.pl.place_link', { place: r.place_name ?? '' }) }}</router-link>
    </div>
    <div class="card rnp-list" data-testid="rnp-list">
      <div class="co-label">{{ t('rn.list') }}</div>
      <div v-for="l in r.lines" :key="l.no" class="rnp-row" :class="{ mine: l.mine }" data-testid="rnp-row">
        <b class="rnp-no">{{ no(l.no) }}</b><span class="rnp-who">{{ l.who }}<small v-if="l.mine" class="rnp-me">{{ t('rn.mine_tag') }}</small></span><span class="grow rnp-goods">{{ l.goods }}</span>
      </div>
      <p v-if="!r.lines.length" class="small muted">{{ t('rn.list_none') }}</p>
    </div>
  </div>
</template>

<style scoped>
.rnp { padding-bottom: 24px; }
.rnp-top { display: flex; align-items: center; justify-content: space-between; }
.rnp-card, .rnp-list { margin: 12px; display: grid; gap: 10px; }
.rnp-store { display: flex; align-items: center; gap: 10px; }
.rnp-store .grow { display: grid; min-width: 0; }
.rnp-logo, .rnp-ph { width: 44px; height: 44px; border-radius: 10px; object-fit: cover; flex: none; }
.rnp-ph { display: grid; place-items: center; background: #ead9cc; color: #6b5a4c; font-weight: 700; font-size: 18px; }
.rnp-tag { color: var(--red); font-weight: 600; font-size: 12px; }
.rnp h1 { margin: 2px 0 0; font-size: 22px; line-height: 1.3; color: #2f1810; overflow-wrap: anywhere; }
.rnp-line { margin: -6px 0 0; }
.rnp-clock { color: var(--red); font-size: 14px; }
.rnp-pills { display: flex; flex-wrap: wrap; gap: 6px; }
.rnp-pill { font-size: 12.5px; line-height: 18px; padding: 3px 9px; border-radius: 999px; background: #f4ece2; color: #5b4636; }
.rnp-pill.gold { background: #f6d77b; color: #7a1f12; font-weight: 700; }
.rnp-pill.red { background: #fbe4dc; color: var(--red); font-weight: 600; }
.rnp-count { display: flex; flex-wrap: wrap; align-items: baseline; gap: 4px 6px; font-size: 14px; }
.rnp-need { margin-inline-start: auto; color: #a15c07; font-weight: 600; }
.rnp-need.met { color: #2f7a2a; }
.rnp-note { margin: 0; color: #6f5a4b; overflow-wrap: anywhere; }
.rnp-items { display: flex; flex-wrap: wrap; gap: 6px; align-items: baseline; }
.rnp-items .co-label { width: 100%; }
.rnp-item { border: 1px solid var(--line); border-radius: 8px; padding: 4px 9px; background: #fff; font-size: 13.5px; }
.rnp-item small { color: var(--muted); margin-inline-start: 4px; } .rnp-item small.out { color: var(--bad); }
.rnp-go { margin-top: 4px; }
.rnp-hint { margin: -4px 0 0; text-align: center; }
.rnp-place { justify-self: center; color: var(--red); }
.rnp-row { display: flex; align-items: baseline; gap: 8px; padding: 7px 0; border-bottom: 1px dashed var(--line); font-size: 14px; }
.rnp-row:last-child { border-bottom: 0; }
.rnp-row.mine { background: #fdf3ea; margin: 0 -8px; padding-inline: 8px; border-radius: 8px; }
.rnp-no { font-variant-numeric: tabular-nums; color: var(--red); min-width: 22px; }
.rnp-who { flex: none; }
.rnp-me { margin-inline-start: 4px; font-size: 11px; padding: 0 5px; border-radius: 4px; background: var(--red); color: #fff; }
.rnp-goods { color: #5b4636; overflow-wrap: anywhere; }
</style>
