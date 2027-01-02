<script setup lang="ts">
// The page of a merchant who only hires (docs/OPEN_HIRING_DESIGN.md §4.3,
// screen 05): a card of what the platform knows (the phone checked, the
// address on the map, how long it has been here and how many people it
// hired), its jobs open now, and plainly that no licence was looked at. No
// "opening soon", no goods.
import { computed, onMounted, ref } from 'vue'
import { sn, t } from '../../i18n'
import { hireOnlyLine, indName, loadHireTree, storeJobs, type HireMerchant, type JobCard } from '../../jobs'
import { googleMapsLink } from '../../maps'
import type { Storefront } from '../../types'
import JobItem from './JobItem.vue'

const props = defineProps<{ store: Storefront; slug: string }>()
defineEmits<{ report: [] }>()
const list = ref<JobCard[] | null>(null)
const m = ref<HireMerchant | null>(null)
const b = computed(() => props.store.branch)
const name = computed(() => sn(b.value))
const logo = computed(() => props.store.logo || '')
const place = computed(() => [b.value.district, b.value.city].filter(Boolean).join(', '))

onMounted(async () => {
  void loadHireTree().catch(() => {})
  const r = await storeJobs(props.slug).catch(() => null)
  list.value = r?.jobs ?? []
  m.value = r?.merchant ?? null
})
</script>

<template>
  <div class="hos" data-testid="hire-only-store">
    <div class="hcard">
      <img v-small="90" v-if="logo" class="hlogo" :src="logo" alt="" />
      <span v-else class="hlogo gold">{{ name.slice(0, 1) }}</span>
      <h1>{{ name }}</h1>
      <span class="biz">{{ t('jb.ho.badge') }}</span>
      <p class="line">{{ [m ? indName(m.industry) : '', place, t('jb.ho.only')].filter(Boolean).join(' · ') }}</p>
      <ul class="facts">
        <li><i>✓</i><span><b>{{ t('jb.ho.phone_ok') }}</b></span></li>
        <li v-if="b.address"><i>✓</i><span><b>{{ t('jb.ho.on_map') }}</b>
          <small>{{ b.address }} · {{ t('jb.ho.interview_here') }}
            <a v-if="b.lat != null && b.lng != null" :href="googleMapsLink(b.lat, b.lng)" target="_blank" rel="noopener">{{ t('jb.map') }}</a></small></span></li>
        <li v-if="m"><i>✓</i><span><b>{{ hireOnlyLine(m.days, m.hires) }}</b><small>{{ t('jb.ho.record') }}</small></span></li>
      </ul>
      <p v-if="b.intro_tr || b.intro" class="intro">{{ b.intro_tr || b.intro }}</p>
    </div>

    <h2>{{ t('jb.ho.hiring_n', { n: list?.length ?? 0 }) }}</h2>
    <div v-if="!list" class="muted">{{ t('loading') }}</div>
    <div v-else-if="!list.length" class="card empty">{{ t('jb.ho.none') }}</div>
    <div v-else class="jl"><JobItem v-for="j in list" :key="j.id" :job="j" /></div>

    <p class="note" data-testid="hire-only-note">{{ t('jb.ho.report_note') }}</p>
    <button type="button" class="reportbtn" data-testid="report" @click="$emit('report')">{{ t('sf.report') }}</button>
  </div>
</template>

<style scoped>
.hos { display: grid; gap: 12px; padding: 14px 16px 32px; max-width: 720px; margin: 0 auto; width: 100%; box-sizing: border-box; }
.hcard { display: grid; justify-items: center; gap: 6px; padding: 20px 16px 14px; border-radius: 16px; background: var(--paper, #fffaf2); box-shadow: 0 3px 12px rgba(90, 40, 15, .08); text-align: center; }
.hlogo { width: 64px; height: 64px; border-radius: 16px; object-fit: cover; display: grid; place-items: center; font-size: 28px; font-weight: 800; }
.hlogo.gold { background: linear-gradient(135deg, #f8d98a, #e9b44c); color: #8a3b12; }
h1 { margin: 4px 0 0; font-size: 20px; }
.biz { font-size: 12px; padding: 1px 8px; border-radius: 5px; background: #dff3f0; color: #17766b; }
.line { margin: 0; color: #6b5a48; font-size: 13.5px; }
.facts { list-style: none; margin: 6px 0 0; padding: 0; width: 100%; display: grid; text-align: start; }
.facts li { display: flex; gap: 10px; padding: 10px 2px; border-top: 1px solid #efe3d1; }
.facts i { flex: none; width: 22px; height: 22px; border-radius: 50%; background: #23784b; color: #fff; font-style: normal; font-size: 13px; display: grid; place-items: center; }
.facts b { display: block; font-size: 14.5px; }
.facts small { display: block; color: var(--muted); font-size: 12.5px; margin-top: 2px; overflow-wrap: anywhere; }
.facts a { margin-inline-start: 4px; }
.intro { margin: 4px 0 0; color: #5b4636; font-size: 14px; white-space: pre-wrap; text-align: start; width: 100%; }
h2 { margin: 6px 2px 0; font-size: 16px; }
.jl { display: grid; gap: 10px; }
.empty { text-align: center; color: var(--muted); padding: 22px 12px; }
.note { margin: 4px 0 0; padding: 10px 12px; border-radius: 10px; background: #fbf1df; color: #8a5a1c; font-size: 12.5px; line-height: 1.5; }
.reportbtn { justify-self: center; border: 0; background: none; color: var(--muted); font: inherit; font-size: 13px; text-decoration: underline; cursor: pointer; }
/* a computer, as wide as every page (docs/PAGE_WIDTH.md): who it is on the left, what it has on the right */
@media (min-width: 1280px) {
  .hos { max-width: var(--page-max); padding: 20px var(--page-pad) 32px; grid-template-columns: 360px minmax(0, 1fr); grid-template-rows: repeat(6, auto) 1fr; column-gap: 24px; align-items: start; }
  .hcard { grid-column: 1; grid-row: 1 / span 7; position: sticky; top: 16px; }
  .hos > :not(.hcard) { grid-column: 2; }
  .jl { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
}
</style>
