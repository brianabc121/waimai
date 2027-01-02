<script setup lang="ts">
// The page of a real estate agent's store (docs/HOMES_DESIGN.md FY55, FY56):
// a card of what the platform knows (the phone checked, the address on the
// map, the store's license number and whether we checked it, with where to
// look it up), then its homes out now. It sells nothing: no goods, no
// "opening soon".
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { customer, loadCustomer, loginRoute } from '../../customer'
import { sn, t } from '../../i18n'
import { brandHomes, favHouse, homesError, licenseChecked, licenseText, type BrandHomes, type HouseCard } from '../../homes'
import { googleMapsLink } from '../../maps'
import type { Storefront } from '../../types'
import HomeCard from './HomeCard.vue'

const props = defineProps<{ store: Storefront }>()
defineEmits<{ report: [] }>()
const out = ref<BrandHomes | null>(null), list = ref<HouseCard[]>([]), busy = ref(false), error = ref('')
const router = useRouter()
const b = computed(() => props.store.branch)
const name = computed(() => sn(b.value))
const logo = computed(() => props.store.logo || '')
const place = computed(() => [b.value.district, b.value.city].filter(Boolean).join(', '))
const no = computed(() => out.value?.store_no)

async function load(more = false) {
  const id = props.store.brand?.id
  if (!id || busy.value) return
  busy.value = true; error.value = ''
  try {
    const r = await brandHomes(id, more ? list.value.length : 0)
    list.value = more ? [...list.value, ...r.homes] : r.homes
    out.value = r
  } catch (e) { error.value = homesError(e) } // what was read stays, and the button to try again
  busy.value = false
}
async function fav(h: HouseCard, on: boolean) {
  if (!customer.verified && !(await loadCustomer())) { void router.push(loginRoute('/homes/' + h.code)); return }
  h.fav = on
  try { await favHouse(h.code, on) } catch (e) { h.fav = !on; error.value = homesError(e) }
}
onMounted(() => load())
</script>

<template>
  <div class="hms" data-testid="homes-only-store">
    <div class="hcard">
      <img v-small="90" v-if="logo" class="hlogo" :src="logo" alt="" />
      <span v-else class="hlogo gold">{{ name.slice(0, 1) }}</span>
      <h1>{{ name }}</h1>
      <span class="biz">{{ t('fy.st_badge') }}</span>
      <p v-if="place" class="line">{{ place }}</p>
      <ul class="facts">
        <li><i>✓</i><span><b>{{ t('fy.st_phone') }}</b></span></li>
        <li v-if="b.address"><i>✓</i><span><b>{{ t('fy.st_map') }}</b>
          <small>{{ b.address }}
            <a v-if="b.lat != null && b.lng != null" :href="googleMapsLink(b.lat, b.lng)" target="_blank" rel="noopener">{{ t('fy.st_mapl') }}</a></small></span></li>
        <li v-if="no" data-testid="homes-only-no"><i :class="{ wait: !licenseChecked(no) }">{{ licenseChecked(no) ? '✓' : 'i' }}</i><span><b>{{ licenseText(no) }}</b>
          <small>{{ licenseChecked(no) ? t('fy.no_checked') : t('fy.no_waiting') }}
            <a v-if="no.url" :href="no.url" target="_blank" rel="noopener">{{ t('fy.no_check') }}</a></small></span></li>
        <!-- what its visits said in 90 days (FY40) -->
        <li v-if="out?.seen" data-testid="homes-only-seen"><i>✓</i><span><b>{{ out.seen.said ? t('fy.brand_seen', { n: out.seen.viewings, p: out.seen.same_pct }) : t('fy.brand_seen_none', { n: out.seen.viewings }) }}</b></span></li>
      </ul>
      <p v-if="b.intro_tr || b.intro" class="intro">{{ b.intro_tr || b.intro }}</p>
    </div>

    <h2>{{ t('fy.store_homes') }} <small v-if="out" class="muted">{{ out.total }}</small></h2>
    <div v-if="error" class="banner bad" data-testid="homes-only-error">{{ error }}
      <button v-if="!out" type="button" class="btn small" :disabled="busy" data-testid="homes-only-retry" @click="load()">{{ t('retry') }}</button></div>
    <div v-if="!out" class="muted">{{ error ? '' : t('loading') }}</div>
    <div v-else-if="!list.length" class="card empty" data-testid="homes-only-none">{{ t('fy.st_none') }}</div>
    <div v-else class="hl"><HomeCard v-for="h in list" :key="h.code" :h="h" @fav="on => fav(h, on)" /></div>
    <button v-if="out?.more" type="button" class="btn" :disabled="busy" @click="load(true)">{{ t('fy.st_more') }}</button>

    <p class="note">{{ t('fy.st_note') }}</p>
    <button type="button" class="reportbtn" data-testid="report" @click="$emit('report')">{{ t('sf.report') }}</button>
  </div>
</template>

<style scoped>
.hms { display: grid; gap: 12px; padding: 14px 16px 32px; max-width: 760px; margin: 0 auto; width: 100%; box-sizing: border-box; }
.hcard { display: grid; justify-items: center; gap: 6px; padding: 20px 16px 14px; border-radius: 16px; background: var(--paper, #fffaf2); box-shadow: 0 3px 12px rgba(90, 40, 15, .08); text-align: center; }
.hlogo { width: 64px; height: 64px; border-radius: 16px; object-fit: cover; display: grid; place-items: center; font-size: 28px; font-weight: 800; }
.hlogo.gold { background: linear-gradient(135deg, #f8d98a, #e9b44c); color: #8a3b12; }
h1 { margin: 4px 0 0; font-size: 20px; }
.biz { font-size: 12px; padding: 1px 8px; border-radius: 5px; background: #e7eefb; color: #2556a8; }
.line { margin: 0; color: #6b5a48; font-size: 13.5px; }
.facts { list-style: none; margin: 6px 0 0; padding: 0; width: 100%; display: grid; text-align: start; }
.facts li { display: flex; gap: 10px; padding: 10px 2px; border-top: 1px solid #efe3d1; }
.facts i { flex: none; width: 22px; height: 22px; border-radius: 50%; background: #23784b; color: #fff; font-style: normal; font-size: 13px; display: grid; place-items: center; }
.facts i.wait { background: #b5a48f; }
.facts b { display: block; font-size: 14.5px; }
.facts small { display: block; color: var(--muted); font-size: 12.5px; margin-top: 2px; overflow-wrap: anywhere; }
.facts a { margin-inline-start: 4px; }
.intro { margin: 4px 0 0; color: #5b4636; font-size: 14px; white-space: pre-wrap; text-align: start; width: 100%; }
h2 { margin: 6px 2px 0; font-size: 16px; }
.hl { display: grid; gap: 10px; grid-template-columns: repeat(auto-fill, minmax(220px, 1fr)); }
.empty { text-align: center; color: var(--muted); padding: 22px 12px; }
.note { margin: 4px 0 0; padding: 10px 12px; border-radius: 10px; background: #fbf1df; color: #8a5a1c; font-size: 12.5px; line-height: 1.5; }
.reportbtn { justify-self: center; border: 0; background: none; color: var(--muted); font: inherit; font-size: 13px; text-decoration: underline; cursor: pointer; }
/* a computer, as wide as every page (docs/PAGE_WIDTH.md): who it is on the left, what it has on the right */
@media (min-width: 1280px) {
  .hms { max-width: var(--page-max); padding: 20px var(--page-pad) 32px; grid-template-columns: 360px minmax(0, 1fr); grid-template-rows: repeat(6, auto) 1fr; column-gap: 24px; align-items: start; }
  .hcard { grid-column: 1; grid-row: 1 / span 7; position: sticky; top: 16px; }
  .hms > :not(.hcard) { grid-column: 2; }
  .hl { grid-template-columns: repeat(auto-fill, minmax(250px, 1fr)); gap: 14px; }
}
</style>
