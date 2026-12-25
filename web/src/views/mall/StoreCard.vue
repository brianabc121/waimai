<script setup lang="ts">
// One store of the marketplace. On a phone it is a row with the store's
// picture on the left; from a tablet up it is a card with the cover on top.
// What it says about delivery is only the fee, the minimum and the time. A
// store near the customer that does not deliver to them keeps its colours and
// says "no delivery" next to the distance; opening it starts its cart on pickup when it offers that.
// A head office brand has one card, its nearest outlet's, named by the brand
// with the outlet's store, and leads to the brand's page when it has more
// outlets listed (docs/CHAIN_DESIGN.md §8.3). A card at a place for ads is
// the same card marked “广告 ⓘ”; the ⓘ says why it is there, and the card
// seen and opened is sent back with its token (docs/MALL_ADS_DESIGN.md §5.3,
// src/tgAd.ts).
import { storePath } from '../../site'
import { brandPath } from '../../mallBrand'
import { computed, ref, type Directive } from 'vue'
import { money, pick, promoLabel, t, mn, sn } from '../../i18n'
import { cart, useCart } from '../../cart'
import { cartCount, catName, distanceText, type MallCategory, type MallStore } from '../../mall'
import { adOpened, unwatchAd, watchAd } from '../../tgAd'

const props = defineProps<{ store: MallStore; categories: MallCategory[] }>()

const s = computed(() => props.store)
const open = computed(() => s.value.status === 'open')
const inCart = computed(() => cartCount(s.value.slug))
const kinds = computed(() => s.value.categories
  .map(code => props.categories.find(c => c.code === code)).filter((c): c is MallCategory => !!c).map(catName).join(' · '))
const shut = computed(() => s.value.status === 'paused' ? t('ml.paused') : t('ml.closed'))
const opens = computed(() => s.value.status === 'closed' && s.value.opens_at
  ? t(s.value.opens_tomorrow ? 'ml.opens_tomorrow' : 'ml.opens_today', { t: s.value.opens_at }) : '')
const eta = computed(() => open.value && s.value.delivery?.eta_minutes ? t('ml.minutes', { n: s.value.delivery.eta_minutes }) : '')
const far = computed(() => s.value.distance_m != null ? distanceText(s.value.distance_m) : '')
const picture = computed(() => s.value.logo_url || s.value.cover_url)
const cover = computed(() => s.value.cover_url || s.value.logo_url)
// a store in its first weeks says so (docs/MERCHANT_SIGNUP_DESIGN.md §8.2), as does one nobody rated or bought from yet
// (not one whose reviews are only too few lately: its score is the platform's
// default too, docs/RATING_DESIGN.md; review d70f746 F12-10)
const isNew = computed(() => s.value.new || (!s.value.rated && !s.value.monthly_sales))
const nodel = computed(() => s.value.no_delivery)
const chain = computed(() => s.value.chain ?? null)
const to = computed(() => chain.value?.more ? brandPath(chain.value.slug) : storePath(s.value.slug))
const title = computed(() => chain.value ? pick(chain.value.name, chain.value.name_en) : sn(s.value))
function opened() {
  if (s.value.ad) adOpened(s.value.ad.token)
  if (nodel.value && s.value.pickup && !chain.value?.more) { useCart(s.value.slug); cart.service = 'pickup' }
}
// an ad's card: why it is there, and seen once half of it was on the screen for a second
const why = ref(false)
const vAdSeen: Directive<Element, string | undefined> = {
  mounted(el, b) { if (b.value) watchAd(el, b.value) },
  updated(el, b) { if (b.value) watchAd(el, b.value); else unwatchAd(el) },
  unmounted(el) { unwatchAd(el) },
}
</script>

<template>
  <router-link :to="to" class="mcard" :class="{ off: !open, nodel }" data-testid="mall-store" :data-slug="s.slug" :data-nodelivery="nodel || undefined"
    :data-chain="chain?.slug" :data-ad="s.ad ? '1' : undefined" v-ad-seen="s.ad?.token" @click="opened">
    <div class="cover" :style="cover ? { backgroundImage: `url(${cover})` } : {}">
      <span v-if="eta" class="eta">{{ eta }}</span>
      <span v-if="!open" class="veil">{{ shut }}<template v-if="opens"> · {{ opens }}</template></span>
    </div>
    <div class="pic">
      <img v-small="96" v-if="picture" :src="picture" alt="" loading="lazy" />
      <span v-else class="bowl"><svg viewBox="0 0 24 24" width="56%" height="56%" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"><path d="M9 3.500c-.8.9.8 1.7 0 2.600M12 3.500c-.8.9.8 1.7 0 2.600M15 3.500c-.8.9.8 1.7 0 2.6" /><path d="M4 11h16a8 8 0 0 1-5 7.400V20H9v-1.600A8 8 0 0 1 4 11z" fill="currentColor" stroke="none" /></svg></span>
      <span v-if="!open" class="veil">{{ shut }}</span>
      <i v-if="inCart" class="n" data-testid="mall-cart-count"><svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 5h2.500l2 10h10l2-7H7" /><circle cx="9.5" cy="19" r="1.2" /><circle cx="16.5" cy="19" r="1.2" /></svg>{{ inCart }}</i>
    </div>
    <div class="body">
      <h3><span v-if="s.ad" class="ad" role="button" tabindex="0" :aria-label="t('tg.ad.why')" data-testid="mall-ad" @click.prevent.stop="why = true"
          @keydown.enter.prevent.stop="why = true">{{ t('tg.ad.label') }}<i aria-hidden="true">i</i></span><span>{{ title }}</span><em v-if="isNew" class="new" data-testid="mall-new" :data-self="s.new ? '1' : undefined">{{ t('ml.new') }}</em></h3>
      <p v-if="s.rating != null || s.monthly_sales || kinds" class="l1">
        <span v-if="s.rating != null" class="rate">★ {{ s.rating.toFixed(1) }}</span>
        <span v-if="s.monthly_sales">{{ t('ml.monthly', { n: s.monthly_sales }) }}</span>
        <span v-if="kinds" class="kinds">{{ kinds }}</span>
      </p>
      <p class="l2">
        <span v-if="far" class="ic"><svg viewBox="0 0 24 24" width="17" height="17" fill="currentColor"><path fill-rule="evenodd" d="M12 22s7-6.3 7-11.800a7 7 0 1 0-14 0C5 15.7 12 22 12 22zm0-9.200a2.6 2.6 0 1 0 0-5.2 2.6 2.6 0 0 0 0 5.200z" /></svg>{{ far }}</span>
        <span v-if="chain && s.store" class="outlet" data-testid="mall-outlet">{{ s.store }}</span>
        <span v-if="eta" class="etatext">{{ eta }}</span>
        <span v-if="opens" class="opens">{{ opens }}</span>
        <span v-if="nodel" class="nod" data-testid="mall-no-delivery">{{ t('ml.no_delivery') }}</span>
        <span v-if="nodel && s.pickup" class="pk" data-testid="mall-pickup-ok">{{ t('ml.pickup_ok') }}</span>
        <template v-else-if="s.delivery">
          <span class="ic"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 6.500h11v10h-11zM13.5 10h4l3 3.500v3h-7" /><circle cx="7" cy="17.5" r="1.8" /><circle cx="17" cy="17.5" r="1.8" /></svg>
            <template v-if="s.delivery.fee">{{ t('ml.fee_word') }} <b>{{ money(s.delivery.fee, s.currency) }}</b></template>
            <b v-else>{{ t('ml.fee_free') }}</b></span>
          <span v-if="s.delivery.min_order">{{ t('ml.min', { amt: money(s.delivery.min_order, s.currency) }) }}</span>
        </template>
        <span v-else-if="s.min_order_from && !nodel">{{ t('ml.min_from', { amt: money(s.min_order_from, s.currency) }) }}</span>
      </p>
      <p v-if="s.tagline" class="tagline">{{ s.tagline }}</p>
      <div class="tags">
        <span v-for="(p, i) in s.promos" :key="i" class="tag promo">{{ pick(p.name, p.name_en) || promoLabel(p, s.currency) }}</span>
        <span v-if="s.scheduling" class="tag gold">{{ t('ml.can_schedule') }}</span>
        <span v-if="chain?.more" class="tag gold" data-testid="mall-chain-more">{{ t('ls.bp.more', { n: chain.more }) }} ›</span>
      </div>
      <div v-if="s.dishes.length" class="dishes">
        <div v-for="(d, i) in s.dishes" :key="i" class="dish">
          <img v-small="76" v-if="d.image_url" :src="d.image_url" alt="" loading="lazy" />
          <span v-else class="ph"></span>
          <span class="dn">{{ mn(d) }}</span>
          <b>{{ money(d.price, s.currency) }}</b>
        </div>
      </div>
    </div>
  </router-link>
  <Teleport v-if="why" to="body">
    <div class="adwhy" role="dialog" aria-modal="true" :aria-label="t('tg.ad.why')" data-testid="mall-ad-why" @click.self="why = false">
      <div class="sheet">
        <h4>{{ t('tg.ad.why') }}</h4>
        <ul><li>{{ t('tg.ad.why_1') }}</li><li>{{ t('tg.ad.why_2') }}</li><li>{{ t('tg.ad.why_3') }}</li><li>{{ t('tg.ad.why_4') }}</li></ul>
        <button class="ok" data-testid="mall-ad-why-ok" @click="why = false">{{ t('tg.ad.ok') }}</button>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.mcard { display: grid; grid-template-columns: 96px minmax(0, 1fr); gap: 14px; padding: 12px 12px 12px 14px; background: var(--paper); border: 1px solid var(--line); border-radius: 14px; color: var(--ink); box-shadow: inset 4px 0 0 var(--red); overflow: hidden; }
.cover { display: none; }
.pic { position: relative; width: 96px; height: 96px; }
.pic img, .pic .bowl { width: 100%; height: 100%; border-radius: 12px; object-fit: cover; display: block; }
.bowl { display: grid !important; place-items: center; background: #9a3018; color: #fbe9c2; }
.pic .veil { position: absolute; inset: 0; border-radius: 12px; background: rgba(59, 31, 20, .62); color: #fff; font-size: 13px; font-weight: 700; display: grid; place-items: center; text-align: center; }
.pic .n { position: absolute; top: -5px; inset-inline-end: -7px; height: 24px; padding: 0 8px 0 6px; border-radius: 12px; background: var(--paper); color: var(--red); font-style: normal; font-size: 14px; font-weight: 800; display: flex; align-items: center; gap: 3px; border: 1.5px solid var(--red); }
.body { min-width: 0; }
h3 { font-size: 19px; font-weight: 800; display: flex; align-items: center; gap: 8px; min-width: 0; }
h3 span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; }
h3 .ad { flex: none; display: inline-flex; align-items: center; gap: 3px; font-size: 11.5px; font-weight: 600; line-height: 17px; padding: 0 4px 0 6px; border: 1px solid #c9b29a; border-radius: 5px; color: #7a6352; background: #fffaf3; cursor: pointer; overflow: visible; }
h3 .ad i { font-style: normal; font-size: 9.5px; font-weight: 700; width: 12px; height: 12px; line-height: 10px; border: 1px solid currentColor; border-radius: 50%; display: inline-grid; place-items: center; }
h3 .new { flex: none; font-style: normal; font-size: 12.500px; font-weight: 600; padding: 1px 8px; border-radius: 6px; background: var(--gold-soft); color: var(--red-deep); }
.l1, .l2 { display: flex; flex-wrap: wrap; gap: 2px 0; font-size: 14px; color: var(--muted); margin-top: 4px; align-items: center; }
.l1 > span + span, .l2 > span + span { margin-inline-start: 10px; padding-inline-start: 10px; border-inline-start: 1px solid #cbb9a2; }
.l1 .rate { color: var(--red); font-weight: 700; }
.l1 .kinds { display: none; overflow: hidden; text-overflow: ellipsis; }
.l2 .ic { display: inline-flex; align-items: center; gap: 5px; }
.l2 .ic svg { flex: none; color: #8c7461; }
.l2 b { color: var(--red); font-weight: 800; font-size: 15.500px; }
.tagline { font-size: 12.500px; color: var(--muted); margin-top: 3px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tags { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 8px; }
.tags:empty { display: none; }
.tag { font-size: 12.500px; padding: 2px 9px; border-radius: 7px; background: #efe5d6; color: var(--ink); white-space: nowrap; border: 1px solid transparent; }
.tag.promo { background: none; color: var(--red); border-color: #c98a78; }
.tag.gold { background: var(--gold-soft); color: var(--red-deep); }
.dishes { display: flex; gap: 8px; margin-top: 10px; }
.dish { width: 76px; font-size: 12px; display: grid; }
.dish img, .dish .ph { width: 76px; height: 56px; border-radius: 8px; object-fit: cover; background: #efe5d6; }
.dish .dn { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; margin-top: 2px; }
.dish b { color: var(--red); }
.off h3, .off .l1, .off .l2, .off .rate, .off .l2 b { color: #a6978a; }
.mcard.off { box-shadow: inset 4px 0 0 #cdbda8; }
/* near but no delivery: same colours as the others, only marked in the line below the name */
.l2 .nod { color: #8a4a3a; font-weight: 700; font-size: 12.5px; display: inline-flex; align-items: center; gap: 4px; }
.l2 .nod::before { content: ""; width: 11px; height: 11px; border-radius: 50%; border: 1.5px solid currentColor; background: linear-gradient(135deg, transparent 44%, currentColor 44%, currentColor 56%, transparent 56%); }
/* pickup still works: a small chip right after "no delivery", no divider between */
.l2 > .pk { margin-inline-start: 6px; padding: 0 6px; border: 1px solid #d6c6b1; border-radius: 5px; background: #fff; color: #6d5a4b; font-size: 11px; line-height: 17px; font-weight: 600; white-space: nowrap; }

/* the short row */

/* why this ad: a sheet from the bottom on a phone, a box in the middle from a tablet up */
.adwhy { position: fixed; inset: 0; z-index: 90; background: rgba(40, 20, 10, .45); display: flex; align-items: flex-end; justify-content: center; }
.adwhy .sheet { width: 100%; max-width: 520px; background: var(--paper, #fffaf3); color: var(--ink, #3b1f14); border-radius: 18px 18px 0 0; padding: 18px 20px calc(16px + env(safe-area-inset-bottom)); }
.adwhy h4 { font-size: 17px; font-weight: 800; margin: 0 0 8px; }
.adwhy ul { margin: 0; padding-inline-start: 18px; display: grid; gap: 6px; font-size: 14px; line-height: 1.55; color: #5b4636; }
.adwhy .ok { margin-top: 14px; width: 100%; height: 44px; border: 0; border-radius: 22px; background: var(--red, #9a2a1c); color: #fff; font-size: 15px; font-weight: 700; cursor: pointer; }
@media (min-width: 768px) { .adwhy { align-items: center; } .adwhy .sheet { border-radius: 16px; padding-bottom: 18px; } }

@media (min-width: 768px) {
  .mcard { grid-template-columns: minmax(0, 1fr); gap: 0; padding: 0; position: relative; transition: box-shadow .15s; box-shadow: none; }
  .mcard.off { box-shadow: none; }
  .mcard:hover { box-shadow: 0 6px 20px rgba(90, 40, 15, .14); }
  .cover { display: block; position: relative; height: 148px; background: var(--gold-soft) center / cover no-repeat; }
  .cover .eta { position: absolute; top: 10px; inset-inline-end: 10px; background: var(--paper); border-radius: 12px; padding: 1px 9px; font-size: 13px; font-weight: 700; }
  .cover .veil { position: absolute; inset: 0; background: rgba(59, 31, 20, .62); color: #fff; font-weight: 700; display: grid; place-items: center; text-align: center; padding: 0 10px; }
  .pic { width: 56px; height: 56px; margin: -34px 0 0 16px; z-index: 1; }
  .pic img, .pic .bowl { border: 3px solid var(--paper); border-radius: 12px; }
  .pic .veil { display: none; }
  .body { padding: 6px 16px 14px; }
  h3 { font-size: 17.500px; }
  .l1 .kinds { display: inline; }
  .l2 .etatext, .l2 .opens { display: none; }
  .tags { min-height: 25px; }
  .tags:empty { display: flex; }
}
</style>
