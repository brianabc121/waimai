<script setup lang="ts">
// The classic template's store page (docs/STORE_THEME_DESIGN.md §6.3 #1),
// as it has always looked, in the marketplace's deep red, cream and gold. The
// store card stands on its pictures; under it the tabs (goods, reviews, posts,
// the store); on a computer the cart stays beside the goods. It is the one
// every store starts with and the one the platform falls back to, so it
// supports every kind of store: goods, services (booking) and parcel
// forwarders (docs/STORE_THEME_DESIGN.md Q9).
import { computed, nextTick, ref, watch } from 'vue'
import {
  money, onShowCategory, openItem, pickOutlet, share, login, showDeals, t,
  useBooking, useCart, useCatalog, useChannel, useCustomer, useDeals, useEntry, useFacts, useFeed, useMedia, useParcel, useSettings, useStore, useStoredOffer,
  HmAccountMenu, HmBooking, HmBookingBar, HmBookingSoon, HmCartBar, HmCoupons, HmFeed, HmGroupEntry, HmJobs, HmLangButton, HmLink, HmMedia, HmPage,
  HmParcelHome, HmPhotos, HmReportLink, HmReviews, HmSkipLink, HmStatusBar, type ThemeItem,
} from '@hm/theme'
import MenuList from './sections/MenuList.vue'
import ServiceHead from './sections/ServiceHead.vue'

const store = useStore()
const channel = useChannel()
const entry = useEntry()
const cart = useCart()
const catalog = useCatalog()
const deals = useDeals()
const me = useCustomer()
const feed = useFeed()
const stored = useStoredOffer()
const facts = useFacts()
const parcel = useParcel()
const booking = useBooking()
const settings = useSettings()
// promotional pictures and videos, else the cover: the same 16:9 frame in every store
const media = useMedia()

const tab = ref<'menu' | 'reviews' | 'feed' | 'info'>(entry.tab === 'feed' ? 'feed' : 'menu')
// A store that sells services: "预约服务" lists them and leads to booking; one
// that sells goods too switches between the two, starting on services for a
// beauty place (docs/ORDER_KIND_DESIGN.md §7.1). Services are not in the cart.
const sells = computed(() => store.value.sells)
const side = ref(entry.side)
const onSvc = computed(() => sells.value.services && (!sells.value.goods || (side.value || (sells.value.servicesFirst ? 'svc' : 'goods')) === 'svc'))
// a store people book first has a head of its own, and its services a panel
// beside them on a computer (docs/SERVICE_STORE_STYLE_DESIGN.md FD2, FD16, FD18)
const svcHead = computed(() => sells.value.services && !parcel.only && (!sells.value.goods || sells.value.servicesFirst))
const svcPage = computed(() => tab.value === 'menu' && onSvc.value)
// few services are all in sight on a phone: nothing to search (FD11)
const fewSvc = computed(() => svcHead.value && !sells.value.goods && booking.services < 10)
// the brand's posts (docs/FEED_PLAZA_DESIGN.md §6): no tab without any, a dot for one not seen here
const feedDot = ref(tab.value !== 'feed' && feed.unseen)
watch(tab, v => { if (v === 'feed') feedDot.value = false })
// what the page says about the store first, read when the tab opens
watch(tab, v => { if (v === 'info') facts.load() }, { immediate: true })

// the owner's layout of the goods; a tablet's default is the grid
const layout = computed(() => {
  const v = settings.value.layout
  return v === 'list' || v === 'featured' || v === 'grid' ? v : channel.value.channel === 'ipad' ? 'grid' : 'list'
})
const dealOf = (it: ThemeItem) => deals.tags(it.id).join(' · ')

// ---- the store card ----
const name = computed(() => store.value.name)
const one = (n: number) => n.toFixed(1).replace(/\.0$/, '')
const salesText = computed(() => { const n = store.value.sales; return n >= 1000 ? Math.floor(n / 100) * 100 + '+' : String(n) })
const chain = computed(() => store.value.chain)
const stateText = computed(() => store.value.status === 'open' ? t('open') : store.value.status === 'preparing' ? t('sf.soon') : store.value.status === 'paused' ? t('paused') : t('closed'))
// a forwarder resting or closed: only its people do not answer
const csOff = computed(() => parcel.restOff)

// The notice scrolls only when it does not fit on its line.
const marq = ref<HTMLElement | null>(null)
const scrolls = ref(false)
watch(marq, el => { if (el) scrolls.value = el.scrollWidth > el.clientWidth + 1 }, { flush: 'post' })

// ---- search within the goods ----
const searching = ref(false)
const query = ref('')
const searchBox = ref<HTMLInputElement | null>(null)
async function toggleSearch() {
  searching.value = !searching.value
  query.value = ''
  if (searching.value) { tab.value = 'menu'; await nextTick(); searchBox.value?.focus() }
}
const searchText = computed(() => onSvc.value ? t('bk.s.search', { word: booking.word }) : t('sf.search'))
const shownCats = computed(() => catalog.search(query.value))

// ---- a required category the cart still lacks ----
const menu = ref<InstanceType<typeof MenuList> | null>(null)
onShowCategory(async id => {
  // the goods' side too: on the services there is no list to scroll, and no
  // cart bar either (review 21f1e0c F15-24)
  searching.value = false; query.value = ''; tab.value = 'menu'
  if (sells.value.goods) side.value = 'goods'
  await nextTick()
  menu.value?.scrollTo(id)
})

// "skip to the goods" from another tab: the goods are not on the page there,
// so the tab is opened first (review 21f1e0c F15-25)
async function skipToGoods(e: Event) {
  if (tab.value === 'menu') return
  e.preventDefault()
  tab.value = 'menu'
  await nextTick()
  const el = document.getElementById('hm-goods')
  if (!el) return
  el.setAttribute('tabindex', '-1')
  el.focus({ preventScroll: true })
  el.scrollIntoView()
}

// ---- hours ----
const hoursText = computed(() => {
  const h = store.value.hours
  if (h.open === h.close) return t('sf.all_day')
  return t('sf.daily', { from: h.open, to: (h.close < h.open ? t('sf.next_day') : '') + h.close })
})

// the cart bar under the goods, and wherever the cart has something
const barOn = computed(() => !(tab.value === 'menu' && (onSvc.value || parcel.only)) && (tab.value === 'menu' || cart.count > 0 || cart.open))
</script>

<template>
  <HmPage class="phone wide shop" :class="{ solo: tab !== 'menu' || (onSvc && !booking.services), svcs: svcPage, parcel: parcel.only, rv: tab === 'reviews' }">
    <HmSkipLink to="hm-goods" @click="skipToGoods" />
    <div class="hero" :class="{ media: media.length || store.cover, svc: svcHead }">
    <div v-if="svcHead && (media.length || store.cover)" class="hero-media"><HmPhotos /><i class="lip"></i></div>
    <div v-else-if="media.length" class="hero-media"><HmMedia /><i class="lip"></i></div>
    <div v-else-if="store.cover" class="hero-media"><div class="still" data-testid="hero-cover"><img :src="store.cover" alt="" fetchpriority="high" /></div><i class="lip"></i></div>
    <!-- the store card -->
    <header class="shophead">
      <div class="tools">
        <!-- back to the marketplace; delivery or pickup is chosen at checkout -->
        <HmLink v-if="channel.inMall" to="mall" class="ico" :aria-label="t('ml.back_mall')" :title="t('ml.back_mall')" data-testid="back-mall">
          <svg viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="m14.5 5-7 7 7 7" /></svg><span class="lbl">{{ t('ml.back_mall') }}</span></HmLink>
        <span class="grow"></span>
        <button v-if="!parcel.only" class="ico search" :class="{ on: searching, few: fewSvc }" :aria-label="searchText" data-testid="search-toggle" @click="toggleSearch">
          <svg viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="10.5" cy="10.5" r="6.5" /><path d="m15.5 15.5 5 5" /></svg><span class="lbl">{{ searchText }}</span></button>
        <button v-if="channel.inMall" class="ico" :class="{ fav: me.favorite }" :aria-label="t(me.favorite ? 'mf.faved' : 'mf.fav')" :aria-pressed="me.favorite" data-testid="favorite" @click="me.toggleFavorite()">
          <svg viewBox="0 0 24 24" width="24" height="24" :fill="me.favorite ? 'currentColor' : 'none'" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3.500l2.6 5.3 5.9.9-4.3 4.1 1 5.8-5.2-2.8-5.2 2.8 1-5.8-4.3-4.1 5.9-.900z" /></svg></button>
        <button class="ico" :aria-label="t('sf.share')" data-testid="share" @click="share()">
          <svg viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="18" cy="5" r="2.6" /><circle cx="6" cy="12" r="2.6" /><circle cx="18" cy="19" r="2.6" /><path d="m8.3 10.7 7.4-4.4M8.3 13.3l7.4 4.4" /></svg></button>
        <div class="acct">
          <button class="ico" :class="{ on: me.menuOpen, in: me.loggedIn }" :aria-label="t('sf.account')" data-testid="account" @click="login()">
            <svg viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="8.5" r="3.8" /><path d="M4.5 20c1.2-3.6 4-5.4 7.5-5.4s6.3 1.8 7.5 5.4" /></svg></button>
          <HmAccountMenu />
        </div>
        <HmLangButton class="lang" />
      </div>
      <!-- the store's name, offers and notice; beside the pictures on a computer -->
      <div v-if="svcHead" class="idwrap"><ServiceHead :bare="!media.length && !store.cover" @reviews="tab = 'reviews'" />
        <HmLink v-if="stored.on" class="svbar" to="offers" data-testid="offers-bar">
          <span class="svtag">{{ t('sv.c.topup') }}</span>
          <span class="grow">{{ stored.best ? t('sv.c.bar', { pay: money(stored.best.pay), bonus: money(stored.best.bonus) }) : stored.name }}</span>
          <span class="more">{{ t('sv.c.title') }} ›</span></HmLink></div>
      <div v-else class="idwrap">
      <div class="ident">
        <img v-if="store.logo" :src="store.logo" alt="" class="logo" />
        <div v-else class="logo ph">{{ name.slice(0, 1) }}</div>
        <div class="grow">
          <div class="nameline"><h1>{{ name }}</h1>
            <span v-if="chain?.outlet && chain.outlet !== name" class="outlet" data-testid="outlet-name">{{ chain.outlet }}</span>
            <button v-if="chain" type="button" class="switch" data-testid="outlet-switch-open" @click="pickOutlet()">⇄ {{ t('ls.os.switch') }}</button></div>
          <div class="meta">
            <span v-if="store.rating" class="score" data-testid="score"><i>★</i>{{ one(store.rating.average) }}</span>
            <span v-else class="muted">{{ t('sf.no_rating') }}</span>
            <span v-if="parcel.only" class="muted" data-testid="parcel-shipped"><template v-if="parcel.info?.shipped_90">{{ t('jy.h.shipped', { n: parcel.info.shipped_90 }) }}</template></span>
            <span v-else class="muted" data-testid="sales">{{ t('sf.sales', { n: salesText }) }}</span>
            <span v-if="!csOff" class="state" :class="{ off: store.status !== 'open' }">{{ stateText }}</span>
          </div>
          <!-- a forwarder: checked by the platform, its warehouses, pickup points, the door -->
          <div v-if="parcel.only" class="chips pchips">
            <span v-if="parcel.info?.checked" class="ok" data-testid="ph-checked">✓ {{ t('jy.h.checked') }}</span>
            <span v-for="w in parcel.warehouses" :key="w" class="gd" :title="t('jy.h.warehouse', { name: w })">{{ w }}</span>
            <span v-if="parcel.info?.points.length">{{ t('jy.h.points_n', { n: parcel.info.points.length }) }}</span>
            <span v-if="parcel.info?.door">{{ t('jy.h.door_short', { fee: money(parcel.info.door.fee_from) }) }}</span>
          </div>
          <div v-else class="chips">
            <span v-if="store.services.delivery">{{ t('sf.own_delivery') }}</span>
            <span v-if="store.services.pickup">{{ t('sf.self_pickup') }}</span>
            <span v-if="store.services.delivery">{{ t('sf.cod') }}</span>
          </div>
          <p v-if="csOff && parcel.info" class="cs" data-testid="parcel-cs">{{ t('jy.h.cs_off') }}</p>
        </div>
      </div>
      <div class="promoline" v-if="deals.all.length">
        <div class="chips brand"><span v-for="p in deals.all.slice(0, 3)" :key="p.id" :title="p.name">{{ p.label }}</span></div>
        <button class="more" data-testid="promos-more" @click="showDeals()">{{ t('sf.promos_n', { n: deals.all.length }) }} ›</button>
      </div>
      <HmCoupons />
      <HmGroupEntry />
      <HmLink v-if="stored.on" class="svbar" to="offers" data-testid="offers-bar">
        <span class="svtag">{{ t('sv.c.topup') }}</span>
        <span class="grow">{{ stored.best ? t('sv.c.bar', { pay: money(stored.best.pay), bonus: money(stored.best.bonus) }) : stored.name }}</span>
        <span class="more">{{ t('sv.c.title') }} ›</span></HmLink>
      <div class="notice" v-if="store.notice" data-testid="notice">
        <span class="lbl">{{ t('sf.notice') }}</span>
        <!-- a notice too long for the line scrolls round and round -->
        <div ref="marq" class="marq" :class="{ run: scrolls }"><span :style="{ animationDuration: Math.max(8, store.notice.length / 4) + 's' }">{{ store.notice }}<template v-if="scrolls"><i></i>{{ store.notice }}<i></i></template></span></div>
      </div>
      </div>
    </header>
    <!-- a forwarder on a computer: three numbers on the right of its card -->
    <div v-if="parcel.only && parcel.kpis.length" class="pkpis" data-testid="parcel-kpis">
      <div v-for="x in parcel.kpis" :key="x.k"><b>{{ x.v }}</b><span>{{ x.k }}</span></div>
    </div>
    </div>

    <div v-if="svcHead && booking.services && !searching" class="soonwrap"><HmBookingSoon /></div>

    <nav class="shoptabs">
      <button :class="{ on: tab === 'menu' }" data-tab="menu" @click="tab = 'menu'">{{ parcel.only ? t('jy.nav') : sells.services && !sells.goods ? booking.tab : t('sf.tab_menu') }}</button>
      <button :class="{ on: tab === 'reviews' }" data-tab="reviews" @click="tab = 'reviews'">{{ t('sf.tab_reviews') }}<small v-if="store.rating?.count">{{ store.rating.count }}</small></button>
      <button v-if="feed.count" :class="{ on: tab === 'feed' }" data-tab="feed" data-testid="tab-feed" @click="tab = 'feed'">{{ t('fd.tab') }}<i v-if="feedDot" class="dot" data-testid="feed-dot"></i></button>
      <button :class="{ on: tab === 'info' }" data-tab="info" @click="tab = 'info'">{{ t('sf.tab_store') }}</button>
    </nav>

    <div class="shop-cols"><div class="shop-main">
    <HmFeed v-if="tab === 'feed'" />
    <div v-else-if="tab === 'reviews'" class="shop-reviews"><HmReviews /></div>

    <!-- the store (C02) -->
    <div v-else-if="tab === 'info'" class="about">
      <section v-if="facts.facts" data-testid="store-glance">
        <p class="glance">{{ facts.facts.glance }}</p>
        <ul v-if="facts.facts.facts.length" class="facts" data-testid="store-facts">
          <li v-for="(x, i) in facts.facts.facts" :key="i"><b v-if="x.label">{{ x.label }}</b> {{ x.text }}</li>
        </ul>
      </section>
      <section>
        <h3>{{ t('sf.hours') }}</h3><p>{{ hoursText }}</p>
        <template v-if="store.services.delivery">
          <h3>{{ t('sf.delivery_hours') }}</h3>
          <p>{{ t('sf.delivery_same') }}<template v-if="store.canSchedule">，{{ t('sf.can_schedule') }}</template></p>
        </template>
      </section>
      <section v-if="store.address || store.phone">
        <template v-if="store.address"><h3>{{ t('address') }}</h3><p>{{ store.address }}</p></template>
        <template v-if="store.phone"><h3>{{ t('phone') }}</h3><p><a :href="'tel:' + store.phone">{{ store.phone }}</a></p></template>
      </section>
      <section>
        <HmLink class="btn block" data-testid="store-chat" to="chat">{{ t('ch.contact_store') }}</HmLink>
      </section>
      <section v-if="store.meetSpot" data-testid="store-meet-spot">
        <p class="meetspot">🤝 {{ t('sf.meet_spot') }}</p>
      </section>
      <HmJobs />
      <section v-if="store.services.delivery && store.zones.length">
        <h3>{{ t('zones') }}</h3>
        <div v-for="(z, i) in store.zones" :key="i" class="row between zone">
          <span>{{ z.name }}</span><span class="price">{{ money(z.fee) }}</span>
        </div>
      </section>
      <section><h3>{{ t('sf.about') }}</h3><p :class="{ muted: !store.intro }">{{ store.intro || t('sf.none') }}</p></section>
      <section><h3>{{ t('sf.notice_title') }}</h3><p :class="{ muted: !store.notice }">{{ store.notice || t('sf.none') }}</p></section>
      <section><HmReportLink class="reportbtn" /></section>
    </div>

    <!-- the goods (C01) -->
    <div v-else id="hm-goods" class="menuwrap">
      <HmStatusBar part="state" />
      <div class="pre" v-if="searching">
        <input ref="searchBox" v-model="query" type="search" class="searchbox" :placeholder="searchText" data-testid="search-box" />
      </div>
      <HmStatusBar part="note" />
      <!-- a store that only forwards parcels: its lines, rules, real times (docs/PARCEL_DESIGN.md §4.2) -->
      <div v-if="parcel.only" class="pre"><HmParcelHome @reviews="tab = 'reviews'" /></div>
      <HmLink v-else-if="parcel.on" to="parcels" class="pre parcel-go" data-testid="store-parcel">
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><path d="M3.5 7.5 12 3l8.5 4.5v9L12 21l-8.5-4.5zM3.5 7.5 12 12l8.5-4.5M12 12v9" /></svg>
        <span class="grow">{{ t('jy.c.store_entry') }}</span><span class="rtl-flip">›</span></HmLink>
      <div v-if="sells.services && sells.goods" class="pre"><div class="sides" role="tablist" data-testid="store-sides">
        <button role="tab" :aria-selected="onSvc" :class="{ on: onSvc }" data-testid="side-svc" @click="side = 'svc'">{{ t('bk.c.side_svc') }}</button>
        <button role="tab" :aria-selected="!onSvc" :class="{ on: !onSvc }" data-testid="side-goods" @click="side = 'goods'">{{ t('bk.c.side_goods') }}</button>
      </div></div>
      <HmBooking v-if="onSvc" :query="searching ? query : ''" @reviews="tab = 'reviews'" />
      <template v-else-if="!parcel.only">
      <p v-if="query.trim() && !shownCats.length" class="muted" style="text-align:center;padding:36px 0;margin:0">{{ t('sf.search_none') }}</p>
      <MenuList ref="menu" :categories="shownCats" :layout="layout" :qty-of="cart.qtyOf" :deal-of="dealOf" stats
        @add="cart.add($event.id)" @dec="cart.dec($event.id)" @show="openItem($event.id)" />
      </template>
    </div>
    </div>

    <!-- the cart beside the goods on a computer; smaller screens use the bar below -->
    <aside v-if="svcPage && booking.services" class="sidecart"><HmBookingBar place="side" /></aside>
    <aside class="sidecart" v-else-if="tab === 'menu' && !onSvc && !parcel.only" data-testid="side-cart">
      <HmCartBar place="side" />
    </aside>
    </div>

    <!-- the cart bar: what the cart costs now, what it would have cost, the offer it earns and the next one -->
    <HmCartBar v-if="barOn" place="bottom" />
    <HmBookingBar v-if="svcPage" place="bottom" />
  </HmPage>
</template>
<style scoped>
.shop { --star: #f5a623; --menu-top: 50px; background: var(--bg);
  /* the marketplace's colours: cream cards on a beige page, prices in the deep red */
  --menu-bg: var(--paper); --rail-bg: #f3e6d2; --price: var(--red); --soft-red: #f9e4dc; }

/* the store card */
.shophead { background: var(--paper); border-radius: 0 0 18px 18px; padding: 12px 16px 14px; display: grid; grid-template-columns: minmax(0, 1fr); gap: 10px; }
.tools { display: flex; align-items: center; gap: 6px; }
.tools .seg.light button { padding: 5px 14px; font-size: 14px; }
.ico { width: 38px; height: 38px; border: 0; background: none; color: var(--ink); border-radius: 50%; display: grid; place-items: center; cursor: pointer; }
.ico:hover, .ico.on { background: var(--gold-soft); }
.ico.in { color: var(--brand); }
.ico.fav { color: var(--star); }
/* on a phone the customer's tabs lie under the cart bar (HmPage) */
@media (max-width: 767.98px) {
  .shop { --tabs: calc(var(--tabbar-h) + env(safe-area-inset-bottom)); padding-bottom: calc(96px + var(--tabs)); }
  /* on the menu the room kept for the cart bar is part of the menu, so the
     category rail and the dishes run on under the bar instead of stopping above
     a strip of page */
  .shop:not(.solo) { padding-bottom: 0; --menu-pad: calc(96px + var(--tabs)); }
}
.acct { position: relative; }
.acct-menu { position: absolute; inset-inline-end: 0; top: 44px; z-index: 30; background: var(--paper); border: 1px solid var(--line); border-radius: 12px; box-shadow: 0 8px 24px rgba(0, 0, 0, .14); padding: 12px; width: 200px; display: grid; gap: 6px; }
.lang { color: var(--muted); margin-inline-start: 4px; }
.ident { display: flex; gap: 12px; align-items: flex-start; }
.logo { width: 76px; height: 76px; border-radius: 10px; border: 1px solid var(--line); object-fit: cover; flex: none; background: var(--paper); }
.nameline { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.nameline .outlet { padding: 2px 8px; border-radius: 6px; background: #f3eee7; color: #6f5a48; font-size: 13px; }
.nameline .switch { flex: none; padding: 4px 12px; border-radius: 999px; border: 1px solid var(--red, #b8322a); background: #fff; color: var(--red, #b8322a); font-size: 13px; cursor: pointer; }
.logo.ph { display: grid; place-items: center; background: var(--brand-soft); color: var(--brand-dark); font-size: 34px; font-weight: 700; border-color: transparent; }
.ident h1 { font-size: 20px; line-height: 1.25; overflow-wrap: anywhere; }
.meta { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 12px; margin-top: 4px; font-size: 14px; }
.score { color: var(--star); font-weight: 700; font-size: 15px; } .score i { font-style: normal; margin-inline-end: 2px; }
.state { font-size: 12px; font-weight: 600; color: var(--ok); } .state.off { color: var(--warn); }
.chips { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 6px; min-width: 0; }
.chips span { border: 1px solid #cdbba3; color: var(--muted); border-radius: 5px; padding: 0 6px; font-size: 12px; line-height: 20px; white-space: nowrap; }
.chips.brand { margin: 0; flex: 1; flex-wrap: nowrap; overflow: hidden; }
.chips.brand span { border-color: var(--brand); color: var(--brand-dark); overflow: hidden; text-overflow: ellipsis; flex: 0 1 auto; }
.promoline { display: flex; align-items: center; gap: 8px; }
.svbar { display: flex; align-items: center; gap: 8px; margin-top: 8px; padding: 7px 10px; border-radius: 10px; background: linear-gradient(90deg, #fff1d6, #fbe2b8);
  border: 1px solid #efc983; color: #7a3e00; font-size: 13px; text-decoration: none; }
.svbar .svtag { background: #b8392a; color: #fff; border-radius: 5px; padding: 0 6px; font-size: 12px; font-weight: 700; white-space: nowrap; }
.svbar .grow { flex: 1; min-width: 0; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.svbar .more { white-space: nowrap; color: #b8392a; }
.more { border: 0; background: none; color: var(--muted); font-size: 14px; white-space: nowrap; cursor: pointer; padding: 0; }
.notice { display: flex; gap: 4px; color: var(--muted); font-size: 14px; }
.notice .lbl { flex: none; }
.marq { overflow: hidden; flex: 1; min-width: 0; white-space: nowrap; }
.marq span { display: inline-block; }
.marq i { display: inline-block; width: 48px; }
.marq.run span { animation: marq 14s linear infinite; }
@keyframes marq { to { transform: translateX(-50%); } }
@media (prefers-reduced-motion: reduce) { .marq.run span { animation: none; } }

/* With promo media the card stands on the lower edge of the pictures and the
   buttons lie over them; from tablet width up the pictures sit beside the card. */
.hero { position: relative; }
.hero-media { position: relative; --promo-foot: 28px; }
.still { aspect-ratio: 16 / 9; background: #1c1c1c; overflow: hidden; }
.still img { display: block; width: 100%; height: 100%; object-fit: cover; }
.hero-media::before { content: ''; position: absolute; inset: 0 0 auto; height: 72px; z-index: 1; pointer-events: none; background: linear-gradient(rgba(0, 0, 0, .45), transparent); }
.lip { position: absolute; inset-inline-start: 0; inset-inline-end: 0; bottom: -1px; height: 18px; background: var(--paper); border-radius: 18px 18px 0 0; pointer-events: none; }
.hero.media .shophead { padding-top: 0; }
@media (max-width: 767.98px) {
  .hero.media .tools { position: absolute; top: 8px; inset-inline-start: 12px; inset-inline-end: 10px; z-index: 5; color: #fff; }
  .hero.media .tools .ico, .hero.media .tools .lang { color: #fff; filter: drop-shadow(0 1px 2px rgba(0, 0, 0, .5)); }
  .hero.media .tools .lang { border-color: rgba(255, 255, 255, .85); }
  .hero.media .tools .ico:hover, .hero.media .tools .ico.on { background: rgba(255, 255, 255, .22); }
  .hero.media .acct-menu { color: var(--ink); }
}

/* 预约服务 | 买商品 */
.sides { display: inline-flex; border: 1px solid #e3d3bb; border-radius: 999px; padding: 3px; margin: 10px 0 2px; background: #fff; }
.sides button { border: 0; background: none; padding: 6px 18px; border-radius: 999px; font: inherit; font-size: 14px; color: var(--muted); cursor: pointer; }
.sides button.on { background: var(--brand); color: #fff; font-weight: 600; }
/* the three tabs */
.shoptabs { position: sticky; top: var(--hm-top, 0px); z-index: 15; display: flex; gap: 30px; height: 50px; margin-top: 10px; padding: 0 22px; background: var(--paper); border-radius: 18px 18px 0 0; border-bottom: 1px solid var(--line); }
.shoptabs button { position: relative; border: 0; background: none; padding: 0 2px; font-size: 16px; color: var(--muted); cursor: pointer; }
.shoptabs button.on { color: var(--ink); font-weight: 700; }
.shoptabs button.on::after { content: ''; position: absolute; left: 50%; bottom: 6px; width: 22px; height: 3px; margin-inline-start: -11px; border-radius: 2px; background: var(--brand); }
.shoptabs .dot { position: absolute; top: 12px; inset-inline-end: -8px; width: 7px; height: 7px; border-radius: 50%; background: #e53935; }
.shoptabs small { font-size: 11px; color: var(--muted); margin-inline-start: 2px; font-weight: 400; }

/* The menu fills what is left of the screen, so the category rail runs to the
   bottom however few dishes there are, but it never makes the page taller than
   the screen: the page is a column at least a screen high and the menu takes
   the rest of it. */
.shop { display: flex; flex-direction: column; min-height: 100vh; min-height: 100dvh; }
/* the reviews (HmReviews paints with the colour scheme): the marketplace's deep red and cream, as the rest of this page */
.shop-reviews { padding: 12px 12px 18px; --hm-surface: var(--paper); --hm-ink: var(--ink); --hm-muted: var(--muted); --hm-line: var(--line); --hm-brand: var(--red); --hm-on-brand: #fff; --hm-radius: 14px; }
.shop-cols { flex: 1 0 auto; display: flex; flex-direction: column; }
.shop-main { flex: 1 0 auto; display: flex; flex-direction: column; }
.shop-main > * { flex: none; }
.menuwrap { background: var(--paper); flex: 1 0 auto !important; display: flex; flex-direction: column; }
.menuwrap > .menu { flex: 1; }
.menuwrap:focus { outline: none; }
.pre { padding: 10px 14px 0; } .pre:last-of-type { padding-bottom: 10px; }
.searchbox { width: 100%; border: 0; background: var(--rail-bg); border-radius: 999px; padding: 9px 16px; font-size: 15px; }

/* the store tab */
.about { display: grid; gap: 8px; background: var(--bg); }
.about section { background: var(--paper); padding: 14px 18px; }
.about h3 { font-size: 15px; font-weight: 500; margin-top: 12px; }
.about h3:first-child { margin-top: 0; }
.about p { margin: 6px 0 0; color: var(--muted); white-space: pre-wrap; overflow-wrap: anywhere; }
.about .zone { padding: 6px 0 0; color: var(--muted); }
.about .meetspot { margin: 0; color: #2f6a47; }
.about .glance { margin: 0; color: var(--ink, inherit); line-height: 1.7; }
.about .facts { margin: 10px 0 0; padding: 0; list-style: none; display: grid; gap: 4px; color: var(--muted); font-size: 14px; }
.about .facts b { font-weight: 500; color: var(--ink, inherit); margin-inline-end: 4px; }
.reportbtn { border: 0; background: none; padding: 0; color: #7a1b2b; font-size: 15px; cursor: pointer; }


.sidecart { display: none; }
.idwrap { display: contents; }
.tools .lbl { display: none; }
@media (min-width: 768px) {
  /* the store card: the tools along the top, the name and offers on the left,
     the pictures on the right */
  .hero { margin: 16px var(--gut) 0; background: var(--paper); border: 1px solid #efe3d1; border-radius: 16px; box-shadow: 0 2px 12px rgba(59, 31, 20, .05);
    padding: 10px 24px 20px; display: grid; grid-template-columns: minmax(0, 1fr) auto; column-gap: 28px; }
  .shophead { display: contents; }
  .tools { grid-column: 1 / -1; grid-row: 1; padding-bottom: 10px; margin-bottom: 16px; border-bottom: 1px solid #efe3d1; }
  .idwrap { grid-column: 1; grid-row: 2; display: grid; grid-template-columns: minmax(0, 1fr); gap: 10px; align-content: start; min-width: 0; }
  .hero-media { grid-column: 2; grid-row: 2; align-self: start; width: clamp(240px, 26vw, 320px); --promo-foot: 10px; border-radius: 12px; overflow: hidden; }
  .hero-media::before, .lip { display: none; }
  .hero.media .shophead { padding: 0; }
  .logo { width: 80px; height: 80px; border-radius: 14px; }
  .ident h1 { font-size: 22px; }
  .chips span { border: 0; background: #f3e6d2; color: #6f5a49; }
  .chips.brand span { background: #fbe3dc; color: var(--red); }
  .shoptabs { margin: 16px var(--gut) 0; padding: 0 22px; gap: 36px; border-radius: 14px; border: 1px solid #efe3d1; border-bottom-color: #efe3d1; }
  .shop-cols { padding: 0 var(--gut); }
  .shop-main { border-radius: 0 0 14px 14px; overflow: clip; }
  .about section { padding: 16px 26px; }
}
@media (min-width: 1024px) {
  /* the back link and the search say what they are */
  .tools .lbl { display: inline; }
  .tools > a.ico { width: auto; border-radius: 8px; padding: 0 10px 0 4px; gap: 4px; display: inline-flex; font-size: 14px; color: var(--muted); }
  .tools > a.ico svg { width: 20px; height: 20px; }
  .tools > button.ico.search { width: auto; height: 34px; border-radius: 9px; padding: 0 12px; gap: 6px; display: inline-flex; background: #f3e6d2; font-size: 13px; color: var(--muted); margin-inline-end: 6px; }
  .tools > button.ico.search svg { width: 17px; height: 17px; }
  .tools > button.ico.search.on { background: var(--gold-soft); color: var(--ink); }

  /* the menu and the cart side by side; the tabs above the menu only */
  .shop-cols { display: grid; grid-template-columns: minmax(0, 1fr) 340px; gap: 20px; align-items: start; margin-top: 14px; }
  .shop.solo .shop-cols { grid-template-columns: minmax(0, 1fr); }
  .shoptabs { margin-inline-end: calc(var(--gut) + 360px); }
  .shop.solo .shoptabs { margin-inline-end: var(--gut); }
  .shop-main { align-self: stretch; border-radius: 14px; }
  .shop.solo .shop-main { background: var(--paper); border: 1px solid #efe3d1; }
  /* the reviews are cards of their own on the page */
  .shop.solo.rv .shop-main { background: none; border: 0; overflow: visible; }
  .shop-reviews { padding: 0 0 22px; }

  /* the menu: the categories in a card of their own, every dish a card, two
     to a row; both stay under the tabs while the page scrolls */
  .shop { --menu-top: 64px; }
  .shoptabs { box-shadow: 0 -16px 0 var(--bg); }
  .menuwrap { background: none; }
  .menuwrap :deep(.pre) { padding-inline: 0; }
  .menuwrap :deep(.menu.list .body) { --rail: 112px; background: none; gap: 14px; }
  .menuwrap :deep(.menu.list .cats) { position: sticky; top: calc(var(--menu-top) + var(--hm-top, 0px)); width: var(--rail); padding: 6px; background: var(--paper); border: 1px solid #efe3d1; border-radius: 12px; max-height: calc(100vh - var(--menu-top) - var(--hm-top, 0px) - 16px); }
  .menuwrap :deep(.menu.list .cats button) { border-radius: 8px; padding: 12px 10px; text-align: start; }
  .menuwrap :deep(.menu.list .cats button.on) { background: #fff; color: var(--red); box-shadow: 0 1px 4px rgba(59, 31, 20, .08); }
  .menuwrap :deep(.menu.list .cats button.on::before) { top: 10px; bottom: 10px; border-radius: 2px; }
  .menuwrap :deep(.menu.list .cats .badge) { top: 50%; transform: translateY(-50%); inset-inline-end: 8px; }
  .menuwrap :deep(.menu.list .lists) { padding: 0 0 20px; gap: 4px; }
  .menuwrap :deep(.menu.list .cat > h2) { font-size: 15px; font-weight: 700; color: var(--ink); padding: 4px 0 10px; }
  .menuwrap :deep(.menu.list .cat:not(:first-child) > h2) { padding-top: 16px; }
  .menuwrap :deep(.menu.list .items) { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
  .menuwrap :deep(.menu.list .item) { background: var(--paper); border: 1px solid #efe3d1; border-radius: 12px; padding: 12px; gap: 12px; }
  .menuwrap :deep(.menu.list .item:hover) { border-color: #e2cfb4; box-shadow: 0 4px 14px rgba(59, 31, 20, .08); }
  .menuwrap :deep(.menu.list .item img), .menuwrap :deep(.menu.list .item .ph) { width: 96px; height: 96px; border-radius: 10px; }
  .menuwrap :deep(.menu.list .item .bold) { font-size: 15px; }

  /* the cart (HmCartBar's side card) */
  .sidecart { display: block; position: sticky; top: calc(12px + var(--hm-top, 0px)); align-self: start; margin-top: -64px; }
}
/* a store people book (docs/SERVICE_STORE_STYLE_DESIGN.md): its sections on
   the beige, a band between them on a phone, cards on a computer; its
   pictures on the left of its card there, what it says on the right */
.soonwrap { background: var(--paper); margin-top: 8px; padding: 11px 14px 12px; }
.soonwrap:empty { display: none; }
.shop.svcs .menuwrap { background: var(--bg); }
.shop.svcs .pre { background: var(--paper); padding-bottom: 10px; }
.hero.svc .hero-media { --promo-foot: 26px; }
@media (max-width: 767.98px) {
  .shop.svcs { padding-bottom: calc(20px + var(--tabs)); --menu-pad: 0px; }
  .hero.svc .shophead { border-radius: 0; gap: 8px; } .hero.svc:not(.media) .shophead { padding-top: 6px; }
  .soonwrap + .shoptabs, .hero.svc + .shoptabs { margin-top: 8px; border-radius: 0; }
  .ico.search.few { display: none; }
}
@media (min-width: 768px) {
  .hero.svc { background: none; border: 0; box-shadow: none; padding: 0; margin-top: 8px; grid-template-columns: auto minmax(0, 1fr); column-gap: 0; }
  .hero.svc::before { content: ''; grid-column: 1 / -1; grid-row: 2; background: var(--paper); border: 1px solid #efe3d1; border-radius: 16px; box-shadow: 0 2px 12px rgba(59, 31, 20, .05); }
  .hero.svc .tools { border: 0; margin-bottom: 0; padding-bottom: 8px; position: relative; z-index: 6; }
  .hero.svc .hero-media { grid-column: 1; width: clamp(300px, 51vw, calc(var(--hm-page-w) / 2)); margin: 16px 0 16px 16px; border-radius: 0; overflow: visible; --promo-foot: 10px; }
  .hero.svc .hero-media:has(.n1) { width: clamp(260px, 36vw, 420px); } .hero.svc .hero-media:has(.n2) { width: clamp(300px, 46vw, 560px); }
  .hero.svc .idwrap { grid-column: 2; padding: 20px 24px; position: relative; } .hero.svc:not(.media) .idwrap { grid-column: 1 / -1; }
  [dir="rtl"] .hero.svc .hero-media { margin: 16px 16px 16px 0; }
  .soonwrap { margin: 16px var(--gut) 0; border: 1px solid #efe3d1; border-radius: 14px; padding: 13px 18px 15px; }
  .shop.svcs .shop-main { border-radius: 0; overflow: visible; }
  .shop.svcs .shoptabs { border-radius: 14px; }
  .shop.svcs .shop-cols { margin-top: 12px; }
}
@media (min-width: 1024px) {
  .soonwrap { display: none; }
  .shop.svcs .shop-main { background: none; border: 0; }
  .shop.svcs .pre { background: none; }
  /* taller than the window it goes up with the page until its foot is in sight, and stays there */
  .shop.svcs .sidecart { margin-top: -62px; top: min(12px + var(--hm-top, 0px), 100vh - 12px - var(--hm-side, 0px)); }
}
/* as wide as every page (docs/PAGE_WIDTH.md): a wider cart, three dishes to a row */
@media (min-width: 1600px) {
  .hero-media { width: 400px; }
  .shop-cols { grid-template-columns: minmax(0, 1fr) 400px; gap: 24px; }
  .shoptabs { margin-inline-end: calc(var(--gut) + 424px); }
  .menuwrap :deep(.menu.list .body) { --rail: 140px; }
  .menuwrap :deep(.menu.list .items) { grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 14px; }
}
/* a forwarder (docs/PARCEL_DESIGN.md §23): its chips, customer service resting
   as a small line, its page on the beige; three numbers on a computer */
.pchips .ok { background: #e3f1ea; color: #1e7b3a; border-color: transparent; }
.pchips .gd { background: #fff3d6; color: #8a5a00; border-color: #ecc97a; }
.cs { margin: 6px 0 0; font-size: 12px; color: #b4561a; display: flex; align-items: center; gap: 6px; }
.cs::before { content: ''; flex: none; width: 6px; height: 6px; border-radius: 50%; background: currentColor; }
.shop.parcel .menuwrap { background: var(--bg); }
.pkpis { display: none; }
@media (max-width: 767.98px) {
  .shop.parcel:not(.solo) { padding-bottom: calc(var(--tabs) + 12px); }
}
@media (min-width: 1024px) {
  .shop.parcel .shop-cols { grid-template-columns: minmax(0, 1fr); }
  .shop.parcel .shoptabs { margin-inline-end: var(--gut); }
  .shop.parcel:not(.solo) .shop-main { background: none; border: 0; overflow: visible; }
  .pkpis { display: flex; grid-column: 2; grid-row: 2; align-self: center; }
  .hero.media .pkpis { grid-column: 1 / -1; grid-row: 3; margin-top: 14px; justify-self: start; }
  .pkpis > div { display: grid; justify-items: center; gap: 2px; padding: 0 22px; border-inline-start: 1px solid #eadfce; text-align: center; }
  .pkpis > div:first-child { border-inline-start: 0; }
  .pkpis b { font-size: 24px; font-variant-numeric: tabular-nums; }
  .pkpis span { font-size: 12px; color: var(--muted); }
}
.parcel-go { display: flex; align-items: center; gap: 10px; margin-top: 10px; padding: 12px 14px; border-radius: 12px; background: var(--paper, #fff8ee); border: 1px solid #efe2cf; color: var(--red, var(--brand)); font-weight: 600; text-decoration: none; }
</style>
