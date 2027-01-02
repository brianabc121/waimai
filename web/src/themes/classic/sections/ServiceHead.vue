<script setup lang="ts">
// The head of a store people come to (or that comes to them): how good it
// is, whether it is open, what it may say of itself, where it is and how to
// reach it (docs/SERVICE_STORE_STYLE_DESIGN.md FD2, FD16). Only what is true
// is written: a store nobody booked yet shows no "约过 0 次".
import { computed } from 'vue'
import { HmCoupons, HmGroupEntry, HmLink, pickOutlet, showDeals, t, useBooking, useDeals, useStore } from '@hm/theme'

// bare: no pictures beside it on a computer, so where it is stands on the right
defineProps<{ bare?: boolean }>()
const emit = defineEmits<{ reviews: [] }>()
const store = useStore()
const book = useBooking()
const deals = useDeals()
const name = computed(() => store.value.name)
const chain = computed(() => store.value.chain)
const open = computed(() => store.value.status === 'open' && store.value.openNow)
const stateText = computed(() => store.value.status === 'preparing' ? t('sf.soon') : store.value.status === 'paused' ? t('paused') : t(open.value ? 'open' : 'closed'))
const allDay = computed(() => store.value.hours.open === store.value.hours.close)
const hoursText = computed(() => {
  const h = store.value.hours
  if (allDay.value) return t('sf.all_day')
  return open.value ? t('bk.s.until', { time: h.close }) : t('bk.s.hours', { from: h.open, to: h.close })
})
const score = computed(() => store.value.rating)
const sales = computed(() => { const n = store.value.sales; return n >= 1000 ? Math.floor(n / 100) * 100 + '+' : String(n) })
// the offers on bookings, then those on the goods the store sells too
const offers = computed(() => [...book.deals, ...(store.value.sells.goods ? deals.all.map(d => d.label) : [])].slice(0, 3))
</script>

<template>
  <div class="sh" :class="{ bare }" data-testid="service-head">
    <div class="ident">
      <img v-if="store.logo" :src="store.logo" alt="" class="logo" />
      <div v-else class="logo ph" aria-hidden="true">{{ name.slice(0, 1) }}</div>
      <div class="grow">
        <div class="nameline"><h1>{{ name }}</h1>
          <span v-if="chain?.outlet && chain.outlet !== name" class="outlet" data-testid="outlet-name">{{ chain.outlet }}</span>
          <button v-if="chain" type="button" class="switch" data-testid="outlet-switch-open" @click="pickOutlet()">⇄ {{ t('ls.os.switch') }}</button></div>
        <div class="meta">
          <button v-if="score" type="button" class="rate" @click="emit('reviews')"><span class="score" data-testid="score"><i>★</i> {{ score.average.toFixed(1) }}</span><span v-if="score.count"> {{ t('bk.s.reviews', { n: score.count }) }}</span></button>
          <span v-if="store.sales" data-testid="sales">{{ t('bk.s.times', { n: sales }) }}</span></div>
        <div class="meta"><b class="state" :class="{ off: !open }">{{ stateText }}</b><span>{{ hoursText }}</span><span v-if="book.trade">{{ book.trade }}</span></div>
      </div>
    </div>
    <div class="chips">
      <span v-if="book.licensed" class="ok" data-testid="store-licensed">✓ {{ t('bk.s.licensed') }}</span>
      <span v-if="book.atHome">{{ t('bk.s.at_home') }}</span>
      <template v-if="book.timed"><span>{{ t('bk.v.tag_time') }}</span><span>{{ t('bk.v.tag_walk') }}</span></template>
      <span v-else>{{ t(book.atStore ? 'bk.c.pay_at_store' : 'bk.s.pay_after') }}</span>
      <span v-if="book.chosenFee">{{ t('bk.s.chosen_fee', { word: book.word, fee: book.chosenFee }) }}</span>
      <span v-if="book.genderPick">{{ t('bk.s.gender', { word: book.word }) }}</span>
      <span v-for="x in offers" :key="x" class="gd">{{ x }}</span>
      <button v-if="store.sells.goods && deals.all.length" type="button" class="all" data-testid="promos-more" @click="showDeals()">{{ t('sf.promos_n', { n: deals.all.length }) }} ›</button>
    </div>
    <div class="where">
      <div v-if="book.atStore && store.address" class="addr"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" aria-hidden="true"><path d="M12 21s-7-6.200-7-11.500a7 7 0 0 1 14 0C19 14.800 12 21 12 21z" /><circle cx="12" cy="9.500" r="2.500" /></svg>
        <span>{{ store.address }}<small v-if="book.distance">{{ t('bk.s.away', { d: book.distance }) }}</small></span></div>
      <div v-else-if="book.area || book.homeFee" class="addr" data-testid="store-area"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" aria-hidden="true"><path d="M4 11.500 12 4.500l8 7M6.500 9.500V19h11V9.500" /></svg>
        <span>{{ book.area }}<small v-if="book.homeFee">{{ book.homeFee }}</small></span></div>
      <nav class="acts">
        <a v-if="book.directions" :href="book.directions" target="_blank" rel="noopener" data-testid="store-directions"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M20.500 3.500 3.500 10.700l7 2.800 2.800 7z" /></svg>{{ t('bk.c.directions') }}</a>
        <a v-if="store.phone" :href="'tel:' + store.phone" data-testid="store-call"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 3.500h3l1.500 4.500-2 1.500a12 12 0 0 0 6 6l1.500-2 4.500 1.500v3a2 2 0 0 1-2.200 2A17 17 0 0 1 4 5.700a2 2 0 0 1 2-2.200z" /></svg>{{ t('bk.s.call') }}</a>
        <HmLink to="chat" data-testid="store-ask"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 4c4.700 0 8.500 3.100 8.500 7s-3.800 7-8.500 7c-.9 0-1.800-.1-2.700-.4L5 19.500l1-3.400C4.500 14.800 3.500 13 3.500 11c0-3.900 3.800-7 8.500-7z" /></svg>{{ t('bk.s.ask') }}</HmLink>
      </nav>
    </div>
    <p v-if="store.notice" class="note" data-testid="notice"><b>{{ t('sf.notice') }}</b> {{ store.notice }}</p>
    <HmCoupons />
    <HmGroupEntry />
  </div>
</template>

<style scoped>
.sh { display: grid; grid-template-columns: minmax(0, 1fr); gap: 9px; min-width: 0; }
.ident { display: flex; gap: 12px; align-items: flex-start; }
.grow { flex: 1; min-width: 0; }
.logo { width: 54px; height: 54px; border-radius: 12px; object-fit: cover; flex: none; border: 1px solid var(--line); background: var(--paper); }
.logo.ph { display: grid; place-items: center; background: #8a5a3c; color: #fff; font-size: 25px; font-weight: 700; border: 0; }
.nameline { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 8px; }
h1 { margin: 0; font-size: 19px; line-height: 1.3; overflow-wrap: anywhere; }
.outlet { padding: 2px 8px; border-radius: 6px; background: #f3eee7; color: #6f5a48; font-size: 13px; }
.switch { padding: 3px 11px; border-radius: 999px; border: 1px solid var(--red); background: #fff; color: var(--red); font: inherit; font-size: 13px; cursor: pointer; }
.meta { display: flex; flex-wrap: wrap; align-items: center; margin-top: 2px; font-size: 13px; color: var(--muted); }
.meta > * + *::before { content: '·'; margin: 0 6px; color: #b9a48d; font-weight: 400; }
.rate { display: inline-flex; align-items: baseline; gap: 4px; border: 0; background: none; padding: 0; font: inherit; color: inherit; cursor: pointer; }
.score { color: #b8741a; font-weight: 700; } .score i { font-style: normal; color: var(--star, #f5a623); }
.state { color: #1f7a3f; } .state.off { color: var(--warn); }
.chips { display: flex; flex-wrap: wrap; gap: 6px; }
.chips span { background: #f3e6d2; color: #6f5a49; border-radius: 5px; padding: 0 7px; font-size: 12px; line-height: 20px; }
.chips .ok { background: #e3f1ea; color: #1e7b3a; } .chips .gd { background: #fdeec6; color: #8a5a10; }
.all { border: 0; background: none; padding: 0; font: inherit; font-size: 12.5px; color: var(--muted); cursor: pointer; }
.where { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 10px; border-top: 1px solid #efe3d1; padding-top: 9px; }
.addr { flex: 1 1 130px; min-width: 0; display: flex; gap: 8px; font-size: 13.5px; line-height: 1.4; } .addr svg { flex: none; color: var(--red); margin-top: 1px; }
.addr span { overflow-wrap: anywhere; } .addr small { display: block; color: var(--muted); font-size: 12.5px; }
.acts { display: flex; gap: 4px; margin-inline-start: auto; }
.acts a { display: grid; justify-items: center; gap: 2px; min-width: 46px; font-size: 11.5px; color: var(--ink); text-decoration: none; text-align: center; }
.acts svg { width: 20px; height: 20px; fill: none; stroke: var(--red); stroke-width: 1.8; stroke-linejoin: round; stroke-linecap: round; }
.note { margin: 0; font-size: 13px; line-height: 1.55; color: var(--muted); overflow-wrap: anywhere; } .note b { color: #8a5a10; margin-inline-end: 4px; }
@media (min-width: 768px) {
  .sh { gap: 12px; align-content: start; }
  h1 { font-size: 23px; } .meta { font-size: 13.5px; }
  .where { display: grid; border: 0; padding: 0; gap: 11px; } .addr { font-size: 14px; } .addr small { display: inline; margin-inline-start: 8px; }
  .acts { margin: 0; gap: 9px; flex-wrap: wrap; }
  .acts a { display: inline-flex; align-items: center; min-width: 0; padding: 5px 15px; border: 1.3px solid var(--red); border-radius: 999px; background: #fff; color: var(--red); font-size: 13.5px; font-weight: 600; } .acts svg { width: 15px; height: 15px; }
  .note { border-top: 1px solid #efe3d1; padding-top: 11px; }
  .bare { grid-template-columns: minmax(0, 1fr) minmax(0, .8fr); column-gap: 28px; } .bare > * { grid-column: 1 / -1; } .bare > .ident, .bare > .chips { grid-column: 1; }
  .bare > .where { grid-column: 2; grid-row: 1 / 3; align-content: center; border-inline-start: 1px solid #efe3d1; padding-inline-start: 28px; }
}
</style>
