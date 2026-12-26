<script setup lang="ts">
// A listing in the two columns of the channel (docs/SECONDHAND_JOBS_DESIGN.md
// §6.1, screen 02): the cover in its own shape (at most 4:5 tall), the
// title, the price, how worn and how far, the seller. A reserved one is
// faded and says so. An ad (docs/LISTING_ADS_DESIGN.md TG69, the seller's
// own 推一推) is the same card with “广告 ⓘ” on its cover; opening it sends
// the card's token back (seen, clicked).
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { t } from '../../i18n'
import { condName, coverRatio, kmText, priceText, type ListingCard } from '../../market'
import { overTo } from '../../plazaOverlay'
import { avatarOf } from '../../posts'
import { adOpened, vAdSeen } from '../../tgAd'
import AdMark from '../mall/AdMark.vue'

const props = defineProps<{ item: ListingCard; seller?: boolean; over?: boolean }>()
const route = useRoute()
// over the list on a computer (docs/PLAZA_PC_DESIGN.md §7), else the page
const to = computed(() => props.over ? overTo(route, `/market/${props.item.id}`) : `/market/${props.item.id}`)
const ratio = computed(() => coverRatio(props.item.cover))
const pic = computed(() => avatarOf(props.item.seller))
const line = computed(() => [condName(props.item.condition), kmText(props.item.distance_km)].filter(Boolean).join(' · '))
function opened() { if (props.item.ad) adOpened(props.item.ad.token) }
</script>

<template>
  <router-link v-ad-seen="item.ad?.token" :to="to" class="li" :class="{ dim: item.phase === 'reserved' }" data-testid="listing-item" :data-id="item.id" :data-phase="item.phase"
    :data-ad="item.ad ? '1' : undefined" @click="opened">
    <span class="cover" :style="{ aspectRatio: String(ratio) }">
      <span v-if="item.ad" class="admk"><AdMark :ad="item.ad" /></span>
      <img v-if="item.cover" v-small="230" :src="item.cover.url" :alt="item.title" loading="lazy" decoding="async" />
      <span v-if="item.leaving_on" class="badge left">{{ t('xz.leaving') }}</span>
      <span v-else-if="item.deliver" class="badge right">{{ t('xz.deliver') }}</span>
      <span v-if="item.phase === 'reserved'" class="held">{{ t('xz.ph.reserved') }}</span>
    </span>
    <span class="txt">
      <span class="ttl">{{ item.title }}</span>
      <span class="price" :class="{ free: item.free }"><b data-testid="listing-price">{{ priceText(item) }}</b>
        <small v-if="item.haggle && !item.free" class="hg">{{ t('xz.haggle') }}</small></span>
      <small class="muted">{{ line }}</small>
      <span v-if="seller !== false" class="who">
        <img v-if="pic" :src="pic" alt="" class="ava" /><span v-else class="ava ph">{{ [...item.seller.name][0] }}</span>
        <span class="nm">{{ item.seller.name }}</span>
      </span>
    </span>
  </router-link>
</template>

<style scoped>
.li { display: flex; flex-direction: column; break-inside: avoid; margin-bottom: 10px; border-radius: 12px; overflow: hidden; background: var(--paper, #fff); color: var(--ink); text-decoration: none; box-shadow: 0 2px 10px rgba(90, 40, 15, .07); }
.li.dim { opacity: .55; }
.cover { position: relative; display: block; background: #efe6d8; }
.cover img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; display: block; }
.badge { position: absolute; top: 8px; font-size: 11px; padding: 1px 7px; border-radius: 6px; }
.badge.left { left: 8px; background: #3b2416; color: #f6d79a; }
.badge.right { right: 8px; background: rgba(255, 255, 255, .92); color: #23784b; }
.admk { position: absolute; bottom: 8px; inset-inline-start: 8px; z-index: 1; }
.held { position: absolute; left: 50%; top: 50%; transform: translate(-50%, -50%); background: rgba(40, 28, 20, .72); color: #fff; padding: 4px 12px; border-radius: 8px; font-size: 13px; }
.txt { display: grid; gap: 3px; padding: 8px 10px 10px; min-width: 0; }
.ttl { font-size: 14px; line-height: 1.4; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; overflow-wrap: anywhere; }
.price { display: flex; align-items: center; gap: 6px; }
.price b { color: var(--red, #9b1c1c); font-size: 17px; }
.price.free b { color: #b07a12; }
.hg { font-size: 11px; color: var(--red, #9b1c1c); border: 1px solid #e9b8a8; border-radius: 5px; padding: 0 4px; }
small.muted { font-size: 12px; }
/* a computer: the card lifts under the mouse (docs/PLAZA_PC_DESIGN.md §9) */
@media (hover: hover) and (min-width: 1024px) {
  .li { transition: transform .15s ease, box-shadow .15s ease; }
  .li:hover { transform: translateY(-2px); box-shadow: 0 8px 22px rgba(90, 40, 15, .14); }
  .li:focus-visible { outline: 2px solid var(--red); outline-offset: 2px; }
  .li { margin-bottom: 14px; }
}
.who { display: flex; align-items: center; gap: 6px; margin-top: 2px; min-width: 0; }
.ava { flex: none; width: 20px; height: 20px; border-radius: 50%; object-fit: cover; }
.ava.ph { display: grid; place-items: center; background: #d9774b; color: #fff; font-size: 11px; }
.nm { font-size: 12px; color: #6b5a48; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
</style>
