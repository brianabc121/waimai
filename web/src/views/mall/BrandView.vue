<script setup lang="ts">
// A head office brand's page (docs/CHAIN_DESIGN.md §8.3, §24.13, 效果图 09):
// the brand, its rating over every outlet, then its outlets near where the
// customer is — the ones that deliver to them first, open ones before
// closed, nearest first — with the nearest open one that delivers picked.
// The customer may pick another; the button goes to the picked outlet's
// page. An outlet's own address, code and table codes lead there as before.
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { locale, money, pick, t } from '../../i18n'
import { distanceText, mall, mallSpot, shortPlace } from '../../mall'
import { mallBrand, type BrandOutlet, type MallBrandPage } from '../../mallBrand'
import { cart, useCart } from '../../cart'
import { storePath } from '../../site'
import { pageTitle } from '../../seo'
import MePage from '../me/MePage.vue'
import { count, followError, followStore, storeFollow } from '../../follows'
import '../me/me' // its texts (mf.*)
import { loadCustomer, loginRoute } from '../../customer'
import { ApiError } from '../../api'
import { goneStatus } from '../../httpStatus'

const props = defineProps<{ slug: string }>()
const router = useRouter()
const page = ref<MallBrandPage | null>(null)
const missing = ref(false)
// trouble reading it (a dropped line): try again, not "no such brand" (F11a-23)
const failed = ref('')
const chosen = ref('')

const spot = computed(() => mall.loc?.source === 'region' ? null : mallSpot())
// shownFor: the address of the brand on screen. A reading that fails keeps
// the page only when it is the same brand's (its place or language
// changed); another brand's page never stays under this address: brand A's
// name and outlets stood at /brand/b, and 去点单 went into one of A's stores
// (review 21f1e0c F11a+F11b-4)
let seq = 0, shownFor = ''
async function load() {
  const n = ++seq, slug = props.slug
  try {
    const p = await mallBrand(slug, spot.value)
    if (n !== seq) return
    page.value = p; shownFor = slug; missing.value = false; failed.value = ''
    if (!p.outlets.some(o => o.slug === chosen.value)) chosen.value = p.pick || p.outlets[0]?.slug || ''
    pageTitle(`${pick(p.name, p.name_en)} - ${t('ml.brand')}`)
  } catch (e) {
    if (n !== seq) return
    if (e instanceof ApiError && goneStatus(e.status, e.code)) { missing.value = true; page.value = null; failed.value = '' }
    else if (!page.value || shownFor !== slug) { page.value = null; chosen.value = ''; failed.value = t('load_failed') }
  }
}
watch(() => [props.slug, spot.value?.lat, spot.value?.lng, locale.value].join('|'), () => void load(), { immediate: true })

// following the brand (what "收藏" was, docs/FOLLOW_DESIGN.md GS3): followed
// at any outlet is followed at all of them (§8.3); the calls go by an
// outlet's address. Its followers are those of every outlet together (GS50).
const favorite = ref(false), followers = ref<number | null>(null)
const toast = ref('')
let toastOff = 0
const favSlug = computed(() => chosen.value || page.value?.outlets[0]?.slug || '')
watch(favSlug, sl => { if (sl) void storeFollow(sl).then(f => { favorite.value = !!f.followed; followers.value = f.followers }).catch(() => null) })
async function toggleFavorite() {
  if (!(await loadCustomer())) { void router.push(loginRoute(`/mall/b/${props.slug}`)); return }
  let gift = false
  try {
    const st = await followStore(favSlug.value, !favorite.value, 'store')
    favorite.value = st.followed; followers.value = st.followers
    // the outlet's coupon for this follow (关注礼, GS77) is said first, and stays longer
    gift = !!st.gift
    toast.value = st.gift ? t('fo.done_gift', { c: (await import('../../coupons')).couponTitle(st.gift, st.gift.currency) })
      : t(favorite.value ? 'ls.fv.on' : 'ls.fv.off', { brand: name.value })
  } catch (e) { toast.value = followError(e) }
  // the one before no longer takes this one off (review bea0966 F06…F11a-17)
  clearTimeout(toastOff)
  toastOff = window.setTimeout(() => { toast.value = '' }, gift ? 4000 : 2000)
}

const name = computed(() => page.value ? pick(page.value.name, page.value.name_en) : '')
const picked = computed(() => page.value?.outlets.find(o => o.slug === chosen.value) ?? null)
const outletName = (o: BrandOutlet) => o.store || o.name_tr || pick(o.name, o.name_en)
const place = computed(() => mall.loc?.name ? shortPlace(mall.loc.name) : '')
function shut(o: BrandOutlet) { return o.status === 'paused' ? t('ml.paused') : o.status === 'closed' ? t('ml.closed') : '' }
function opens(o: BrandOutlet) {
  return o.status === 'closed' && o.opens_at ? t(o.opens_tomorrow ? 'ml.opens_tomorrow' : 'ml.opens_today', { t: o.opens_at }) : ''
}
function go() {
  const o = picked.value
  if (!o) return
  // an outlet that does not deliver here is for picking up
  if (o.no_delivery && o.pickup) { useCart(o.slug); cart.service = 'pickup' }
  void router.push(storePath(o.slug))
}
</script>

<template>
  <MePage :title="name || t('ml.brand')" open back="/" active="home" layout="one">
    <div v-if="missing" class="card empty" data-testid="brand-missing">{{ t('ls.bp.missing') }}</div>
    <div v-else-if="failed && !page" class="card empty" data-testid="brand-failed">{{ failed }}
      <button type="button" class="btn small" data-testid="brand-retry" @click="failed = ''; load()">{{ t('retry') }}</button></div>
    <div v-else-if="!page" class="muted">{{ t('loading') }}</div>
    <div v-else class="bp" data-testid="brand-page" :data-pick="page.pick">
      <section class="bp-head" :style="{ '--bc': page.color }">
        <img v-small="90" v-if="page.logo_url" :src="page.logo_url" alt="" class="logo" />
        <span v-else class="logo ph">{{ name.slice(0, 1) }}</span>
        <div class="grow">
          <h1 data-testid="brand-name">{{ name }}</h1>
          <p class="meta">
            <span data-testid="brand-outlets">{{ t('ls.bp.outlets', { n: page.outlets.length + page.far }) }}</span>
            <template v-if="page.rating != null"> · <b class="rate">★ {{ page.rating.toFixed(1) }}</b></template>
            <template v-if="page.reviews"> · <span data-testid="brand-reviews">{{ t('ls.bp.reviews', { n: page.reviews }) }}</span></template>
            <template v-if="followers != null"> · <span data-testid="brand-fans">{{ t('fo.fans_n', { n: count(followers) }) }}</span></template>
          </p>
          <p v-if="page.intro" class="intro">{{ page.intro }}</p>
        </div>
        <button v-if="favSlug" type="button" class="fav" :class="{ on: favorite }" :aria-label="t(favorite ? 'mf.faved' : 'mf.fav')" :aria-pressed="favorite"
          data-testid="brand-favorite" @click="toggleFavorite">
          <svg viewBox="0 0 24 24" width="22" height="22" :fill="favorite ? 'currentColor' : 'none'" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3.500l2.6 5.3 5.9.9-4.3 4.1 1 5.8-5.2-2.8-5.2 2.8 1-5.8-4.3-4.1 5.9-.900z" /></svg>
          <span>{{ t(favorite ? 'mf.faved' : 'mf.fav') }}</span></button>
      </section>
      <div v-if="toast" class="bp-toast" role="status" data-testid="brand-toast">{{ toast }}</div>

      <div class="bp-h2"><b>{{ t('ls.bp.pick_title') }}</b>
        <span v-if="spot && place" class="muted small">📍 {{ t('ls.bp.to', { place }) }}</span></div>
      <p v-if="!spot" class="bp-note" data-testid="brand-no-spot">{{ t('ls.bp.no_spot') }}</p>
      <p v-if="!page.outlets.length" class="card empty">{{ t('ls.bp.none') }}</p>
      <button v-for="o in page.outlets" :key="o.slug" type="button" class="bp-o" :class="{ on: o.slug === chosen, off: o.status !== 'open' || o.no_delivery }"
        data-testid="brand-outlet" :data-slug="o.slug" :aria-pressed="o.slug === chosen" @click="chosen = o.slug">
        <span class="row1"><b class="nm">{{ outletName(o) }}</b>
          <span v-if="o.distance_m != null" class="km">{{ distanceText(o.distance_m) }}</span></span>
        <span class="row2">
          <span class="st" :class="o.status">{{ shut(o) || t('open') }}</span>
          <template v-if="o.no_delivery"><span data-testid="brand-outlet-far">{{ o.pickup ? t('ls.bp.too_far_pickup') : t('ls.bp.too_far') }}</span></template>
          <template v-else-if="o.delivery">
            <span>{{ o.delivery.fee ? `${t('ml.fee_word')} ${money(o.delivery.fee, o.currency)}` : t('ml.fee_free') }}</span>
            <span v-if="o.delivery.min_order">{{ t('ml.min', { amt: money(o.delivery.min_order, o.currency) }) }}</span>
            <span v-if="o.delivery.eta_minutes">{{ t('ml.minutes', { n: o.delivery.eta_minutes }) }}</span>
          </template>
          <span v-else-if="o.min_order_from">{{ t('ml.min_from', { amt: money(o.min_order_from, o.currency) }) }}</span>
          <span v-if="opens(o)">{{ opens(o) }}</span>
          <em v-if="o.slug === page.pick" class="mine" data-testid="brand-picked">{{ t('ls.bp.picked') }}</em>
        </span>
      </button>
      <p v-if="page.outlets.length || page.far" class="bp-note">ⓘ {{ t('ls.bp.auto') }}<template v-if="page.far"> {{ t('ls.bp.far', { n: page.far }) }}</template></p>

      <div v-if="picked" class="bp-go">
        <span class="grow"><small v-if="picked.delivery?.eta_minutes">{{ t('ls.bp.go_eta', { name: outletName(picked), n: picked.delivery.eta_minutes }) }}</small>
          <small v-else>{{ outletName(picked) }}</small>
          <b v-if="picked.delivery">{{ picked.delivery.fee ? `${t('ml.fee_word')} ${money(picked.delivery.fee, picked.currency)}` : t('ml.fee_free') }}</b></span>
        <button class="btn primary" data-testid="brand-go" @click="go">{{ t('ls.bp.go', { name: outletName(picked) }) }}</button>
      </div>
    </div>
  </MePage>
</template>

<style scoped>
.bp { display: flex; flex-direction: column; gap: 10px; padding-bottom: 84px; }
.bp-head { display: flex; gap: 14px; align-items: flex-start; background: var(--paper, #fffaf2); border: 1px solid var(--line); border-radius: 16px; padding: 16px; }
.bp-head .logo { width: 64px; height: 64px; border-radius: 14px; object-fit: cover; flex: none; }
.bp-head .logo.ph { display: grid; place-items: center; background: var(--bc, #a02c20); color: #fff; font-size: 30px; font-weight: 700; }
.bp-head h1 { margin: 0 0 4px; font-size: 20px; color: #2f1810; }
.bp-head .meta { margin: 0; color: var(--muted); font-size: 13px; }
.bp-head .rate { color: #c58a00; }
.bp-head .intro { margin: 6px 0 0; font-size: 13px; color: #5c4a3c; }
.bp-head .fav { flex: none; display: inline-flex; flex-direction: column; align-items: center; gap: 2px; border: 0; background: none; color: var(--muted); font: inherit; font-size: 12px; cursor: pointer; padding: 2px 4px; }
.bp-head .fav.on { color: var(--star, #e0a100); }
.bp-toast { position: fixed; left: 50%; top: 40%; transform: translateX(-50%); z-index: 30; background: rgba(40, 24, 16, .88); color: #fff; padding: 10px 16px; border-radius: 10px; font-size: 14px; max-width: 80vw; text-align: center; }
.grow { flex: 1; min-width: 0; }
.bp-h2 { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; margin-top: 6px; font-size: 16px; }
.bp-o { display: flex; flex-direction: column; gap: 6px; text-align: start; width: 100%; background: #fff; border: 1px solid var(--line); border-radius: 14px; padding: 12px 14px; font: inherit; color: var(--ink); cursor: pointer; }
.bp-o.on { border-color: var(--red, #a02c20); box-shadow: 0 0 0 1.5px var(--red, #a02c20) inset; background: #fffaf6; }
.bp-o.off .nm { color: #6f625a; }
.bp-o .row1 { display: flex; justify-content: space-between; gap: 8px; align-items: baseline; }
.bp-o .nm { font-size: 16px; overflow-wrap: anywhere; }
.bp-o .km { color: var(--red, #a02c20); font-weight: 700; white-space: nowrap; }
.bp-o .row2 { display: flex; flex-wrap: wrap; gap: 4px 10px; align-items: center; font-size: 13px; color: var(--muted); }
.bp-o .st { padding: 1px 8px; border-radius: 6px; background: #e8f5ee; color: #1f7a4a; font-size: 12px; }
.bp-o .st.closed, .bp-o .st.paused { background: #f1ece6; color: #8a7d72; }
.bp-o .mine { font-style: normal; padding: 1px 8px; border-radius: 6px; border: 1px solid #e0b25a; background: #fff6e0; color: #9a6400; font-size: 12px; }
.bp-note { margin: 0; padding: 10px 12px; border-radius: 12px; background: #fff6e0; border: 1px dashed #e8c98a; color: #7a5a20; font-size: 13px; }
.bp-go { position: fixed; inset-inline: 0; bottom: 0; z-index: 20; display: flex; align-items: center; gap: 12px; padding: 12px 16px calc(12px + env(safe-area-inset-bottom)); background: #fffdf9; border-top: 1px solid var(--line); }
.bp-go .grow { display: flex; flex-direction: column; }
.bp-go small { color: var(--muted); }
.bp-go b { color: var(--red, #a02c20); font-size: 17px; }
.bp-go .btn { border-radius: 999px; padding: 10px 22px; }
@media (min-width: 900px) { .bp-go { position: sticky; bottom: 0; border: 1px solid var(--line); border-radius: 14px; } }
/* from 1600 up the page is wider (docs/PAGE_WIDTH.md): the outlets two by two */
@media (min-width: 1600px) {
  .bp { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); align-content: start; }
  .bp > :not(.bp-o) { grid-column: 1 / -1; }
}
</style>
