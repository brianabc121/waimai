<script setup lang="ts">
// "到店服务" in the marketplace (docs/BOOKING_DESIGN.md §13): stores that
// take bookings, nearest first, each saying when it has a free time
// ("今天 15:30 有空") and what its services start from ("₱300 起"). Only
// stores whose licences the platform checked are listed where their country
// asks for one (§9 of SERVICE_DESIGN). Asked with the customer's spot, a
// card may be at a place for ads (docs/MALL_ADS_DESIGN.md §18.4 point 6):
// marked “广告 ⓘ” as a store's card is, seen and opened sent back.
import { defineAsyncComponent, ref, watch } from 'vue'
import { t } from '../../i18n'
import { mallServices, type MallLoc } from '../../mall'
import type { MallService } from '../../service'
import ServiceCard from './ServiceCard.vue'
import '../service/svcStrings2'
import '../signup/signupStrings'
// the box opens on a tap: its code and texts come then, not with the list
const AdWhy = defineAsyncComponent(() => import('./AdWhy.vue'))

const props = defineProps<{ loc: MallLoc }>()
const INDUSTRIES = ['', 'hair', 'nails', 'skin', 'massage', 'pet', 'photo', 'car', 'venue', 'fitness', 'tutor']
const industry = ref(''), list = ref<MallService[] | null>(null), failed = ref(false)
let seq = 0
async function load() {
  const n = ++seq
  failed.value = false
  try {
    const r = (await mallServices(props.loc, { industry: industry.value })).stores
    if (n === seq) list.value = r
  } catch { if (n === seq) failed.value = true }
}
// the country too: a city of the same name elsewhere is another place (review 5b80f72 F11a-18)
watch(() => [props.loc.lat, props.loc.lng, props.loc.region?.country_code, props.loc.region?.city, industry.value].join('|'), load, { immediate: true })
const why = ref<MallService | null>(null)
</script>

<template>
  <section class="msv" data-testid="mall-services">
    <div class="chips">
      <button v-for="k in INDUSTRIES" :key="k" :class="{ on: industry === k }" :data-industry="k" @click="industry = k">{{ k ? t('su.t.' + k) : t('ml.all') }}</button>
    </div>
    <p v-if="failed" class="state small">{{ t('ml.load_failed') }} <button class="btn link" @click="load">{{ t('retry') }}</button></p>
    <div v-else-if="!list" class="grid"><div v-for="i in 3" :key="i" class="skel"></div></div>
    <p v-else-if="!list.length" class="state" data-testid="mall-services-none">{{ t('bk.ms.none') }}</p>
    <div v-else class="grid">
      <ServiceCard v-for="s in list" :key="s.slug" :store="s" @why="why = s" />
    </div>
    <AdWhy v-if="why?.ad" :ad="why.ad" @close="why = null" />
  </section>
</template>

<style scoped>
.msv { display: grid; gap: 12px; }
.chips { display: flex; gap: 6px; overflow-x: auto; padding-bottom: 2px; }
.chips button { flex: none; border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 5px 12px; font: inherit; font-size: 13px; cursor: pointer; color: var(--ink); }
.chips button.on { background: var(--red, #a02c20); border-color: var(--red, #a02c20); color: #fff; font-weight: 600; }
.grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 12px; }
.skel { height: 180px; border-radius: 14px; background: linear-gradient(90deg, #f3ebe0, #faf5ee, #f3ebe0); }
.state { text-align: center; color: var(--muted); padding: 20px; }
@media (max-width: 600px) { .grid { grid-template-columns: minmax(0, 1fr); } }
</style>
