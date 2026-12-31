<script setup lang="ts">
// One home in a list (docs/HOMES_DESIGN.md FY4, 效果图 01 ④ and 03 ①): its
// first photo (how many, a floor plan, how long its video), the price and
// what one pays on moving in, its shape, where and how far, up to four marks,
// who listed it (always how: 个人房东, 转租, 找室友 …), when it was updated
// and from when one can live there, and ♡. One under offer says so; one
// cheaper than before says by how much; one rented or sold lately is grey.
// On a computer a wide card with the price on the right; on a phone a big
// photo over the words. still: not a link (the preview while listing).
// An ad (docs/LISTING_ADS_DESIGN.md TG69) is the same card with “广告 ⓘ” on
// its photo; opening it sends the card's token back (seen, clicked).
import { computed } from 'vue'
import { RouterLink } from 'vue-router'
import { t } from '../../i18n'
import { adOpened, vAdSeen } from '../../tgAd'
import AdMark from '../mall/AdMark.vue'
import { houseMoney, housePerUnit, housePrice, houseShape, houseUpfrontLine, houseWhere, monthly, moveText, phaseName, roleName, updatedText, videoClock, type HouseCard } from '../../homes'
import { avatarOf } from '../../posts'

// from: the place one often goes the distance is from (离公司 2.3 公里, FY78)
const props = defineProps<{ h: HouseCard; still?: boolean; wide?: boolean; from?: string }>()
const emit = defineEmits<{ fav: [on: boolean] }>()
const to = computed(() => `/homes/${props.h.code}`)
const face = computed(() => props.h.lister.face)
const pic = computed(() => avatarOf(face.value))
const cut = computed(() => props.h.was_price && props.h.was_price > props.h.price ? props.h.was_price - props.h.price : 0)
const done = computed(() => props.h.phase === 'done')
function opened() { if (props.h.ad && !props.still) adOpened(props.h.ad.token) }
</script>

<template>
  <article v-ad-seen="h.ad?.token" class="hc" :class="{ wide, done }" data-testid="home-card" :data-code="h.code" :data-phase="h.phase" :data-deal="h.deal"
    :data-ad="h.ad ? '1' : undefined">
    <span v-if="h.ad" class="hc-ad"><AdMark :ad="h.ad" /></span>
    <component :is="still ? 'span' : RouterLink" :to="still ? undefined : to" class="hc-pic" tabindex="-1" aria-hidden="true" @click="opened">
      <img v-if="h.cover" v-small="300" :src="h.cover.url" alt="" loading="lazy" decoding="async" />
      <span v-else class="hc-none">🏠</span>
      <span v-if="h.photos" class="hc-chip l">▣ {{ t('fy.photos_n', { n: h.photos }) }}<template v-if="h.plans"> · {{ t('fy.plans') }}</template></span>
      <span v-if="h.video_secs" class="hc-chip r" data-testid="home-card-video">▶ {{ videoClock(h.video_secs) }}</span>
    </component>
    <button v-if="!still" type="button" class="hc-fav" :class="{ on: h.fav }" :aria-label="h.fav ? t('fy.faved') : t('fy.fav')" :aria-pressed="!!h.fav" data-testid="home-card-fav" @click="emit('fav', !h.fav)">
      <svg viewBox="0 0 24 24" width="18" height="18" :fill="h.fav ? 'currentColor' : 'none'" stroke="currentColor" stroke-width="2" stroke-linejoin="round"><path d="M12 20s-7.5-4.6-7.5-10A4.3 4.3 0 0 1 12 7.4 4.3 4.3 0 0 1 19.5 10c0 5.4-7.5 10-7.5 10z" /></svg>
    </button>
    <div class="hc-bd">
      <div class="hc-price">
        <b data-testid="home-card-price">{{ housePrice(h) }}</b>
        <small v-if="!monthly(h) && h.per_sqm">{{ housePerUnit(h) }}</small>
        <span v-if="cut" class="hc-cut">{{ t('fy.cut', { p: houseMoney(cut, h.currency) }) }}</span>
      </div>
      <component :is="still ? 'b' : RouterLink" :to="still ? undefined : to" class="hc-title" data-testid="home-card-title" @click="opened">{{ h.title }}</component>
      <p class="hc-shape"><span v-if="h.deal === 'biz' && h.biz_deal" class="hc-k">{{ t('fy.biz.' + h.biz_deal) }}</span><span v-else-if="h.kind === 'presale'" class="hc-k">{{ t('fy.kind.presale') }}</span>{{ houseShape(h) }}</p>
      <p class="hc-where" data-testid="home-card-where">📍 {{ houseWhere(h, from) }}</p>
      <p v-if="h.deal === 'rent' && h.upfront" class="hc-up" data-testid="home-card-upfront">{{ houseUpfrontLine(h) }}</p>
      <p v-if="h.said_gone" class="hc-gone" data-testid="home-card-gone">⚠ {{ t('fy.tag.said_gone') }}</p>
      <p v-if="h.tags.length" class="hc-tags"><span v-for="g in h.tags" :key="g" :class="{ zh: g === 'zh' || g === 'zh_store' }">{{ t('fy.tag.' + g) }}</span></p>
      <p class="hc-who">
        <img v-if="pic" :src="pic" alt="" class="ava" /><span v-else class="ava ph">{{ [...(face.name || '?')][0] }}</span>
        <span class="role">{{ roleName(h.lister.role) }}</span><span class="nm">{{ face.name }}</span>
        <span v-if="h.papers" class="mk ok" data-testid="home-card-papers">✓ {{ t('fy.pp.' + h.papers.kind) }}</span>
        <span v-else-if="h.lister.kind !== 'store'" class="mk">{{ t('fy.unchecked') }}</span>
        <span v-if="h.phase !== 'open'" class="ph" :data-phase="h.phase">{{ phaseName(h) }}</span>
      </p>
      <p class="hc-when">{{ updatedText(h.updated_at) }}<template v-if="h.deal === 'rent'"> · {{ moveText(h.move_in) }}</template></p>
    </div>
  </article>
</template>

<style scoped>
.hc-ad { position: absolute; top: 8px; inset-inline-start: 8px; z-index: 2; }
/* align-content: start: in a row of taller cards (tiles on a computer, two a row on a tablet) the words stay at the top */
.hc { position: relative; display: grid; align-content: start; background: var(--paper); border-radius: 14px; overflow: hidden; box-shadow: 0 2px 10px rgba(90, 40, 15, .08); min-width: 0; }
.hc.done { opacity: .62; filter: grayscale(.4); }
.hc-pic { position: relative; display: block; aspect-ratio: 16 / 10; background: #efe4d3; overflow: hidden; }
.hc-pic img { width: 100%; height: 100%; object-fit: cover; display: block; }
.hc-none { position: absolute; inset: 0; display: grid; place-items: center; font-size: 40px; opacity: .5; }
.hc-chip { position: absolute; bottom: 8px; font-size: 12px; color: #fff; background: rgba(30, 20, 14, .62); border-radius: 6px; padding: 2px 7px; }
.hc-chip.l { left: 8px; } .hc-chip.r { right: 8px; }
.hc-fav { position: absolute; top: 8px; right: 8px; width: 34px; height: 34px; min-height: 0; padding: 0; border: 0; border-radius: 50%; background: rgba(255, 255, 255, .92); color: var(--red); display: grid; place-items: center; cursor: pointer; box-shadow: 0 1px 4px rgba(0, 0, 0, .15); }
.hc-bd { display: grid; gap: 4px; align-content: start; padding: 10px 14px 12px; min-width: 0; }
.hc-price { display: flex; align-items: baseline; flex-wrap: wrap; gap: 4px 8px; }
.hc-price b { font-size: 20px; color: var(--red); font-weight: 700; }
.hc-price small { font-size: 12.5px; color: var(--muted); }
.hc-k { display: inline-block; font-size: 11.5px; color: #fff; background: #a5532a; border-radius: 4px; padding: 0 5px; margin-inline-end: 6px; }
.hc-cut { font-size: 12px; color: var(--red); background: #fbe6e1; border-radius: 4px; padding: 0 6px; }
.hc-title { font-size: 15.5px; font-weight: 600; color: var(--ink); text-decoration: none; line-height: 1.35; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.hc-shape, .hc-where, .hc-when { margin: 0; font-size: 13px; color: #6b5444; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.hc-when { color: var(--muted); font-size: 12.5px; }
.hc-up { margin: 2px 0 0; justify-self: start; font-size: 13px; color: #8a4b0f; background: #fff3d8; border: 1px solid #f2d79c; border-radius: 6px; padding: 1px 8px; }
.hc-gone { margin: 2px 0 0; font-size: 12px; background: #fff4d6; color: #8a5a00; border-radius: 4px; padding: 2px 6px; justify-self: start; }
.hc-tags { margin: 2px 0 0; display: flex; flex-wrap: wrap; gap: 4px; }
.hc-tags span { font-size: 12px; background: #f3ebe0; color: #6b5444; border-radius: 4px; padding: 1px 6px; }
.hc-tags span.zh { background: #fbe6e1; color: var(--red); }
.hc-who { margin: 2px 0 0; display: flex; align-items: center; gap: 6px; font-size: 13px; min-width: 0; flex-wrap: wrap; }
.hc-who .ava { width: 22px; height: 22px; border-radius: 50%; object-fit: cover; flex: none; }
.hc-who .ava.ph { display: grid; place-items: center; background: #a3412f; color: #fff; font-size: 12px; }
.hc-who .role { font-size: 12px; border: 1px solid #d9c6ae; border-radius: 4px; padding: 0 5px; color: #6b5444; }
.hc-who .nm { color: var(--ink); }
.hc-who .mk { font-size: 12px; color: var(--muted); background: #f3ebe0; border-radius: 4px; padding: 0 5px; }
.hc-who .mk.ok { color: #23784b; background: #e7f4ec; font-weight: 600; }
.hc-who .ph { font-size: 12px; background: #eee6da; color: #6b5a48; border-radius: 4px; padding: 0 6px; }
.hc.wide { grid-template-columns: 300px minmax(0, 1fr); }
.hc.wide .hc-pic { aspect-ratio: auto; min-height: 200px; }
.hc.wide .hc-bd { padding: 14px 18px; grid-template-columns: minmax(0, 1fr) auto; column-gap: 18px; align-content: start; }
.hc.wide .hc-bd > * { grid-column: 1; }
.hc.wide .hc-price { grid-column: 2; grid-row: 1 / span 3; flex-direction: column; align-items: flex-end; text-align: end; }
.hc.wide .hc-price b { font-size: 22px; }
.hc.wide .hc-title { grid-row: 1; }
.hc.wide .hc-fav { left: 260px; right: auto; }
</style>
