<script setup lang="ts">
// Where a job is (docs/SECONDHAND_JOBS_DESIGN.md §7.3), on a small map since
// 2027-01-02 (docs/JOBS_RESEARCH_DESIGN.md §3): a store's address with its
// pin, how far and about how long on foot, and the way there; of a person
// only the area, a circle of 500 m (docs/OPEN_HIRING_DESIGN.md §8). Without
// the platform's map key a drawn one stands in for the map.
import { computed, onMounted, ref } from 'vue'
import { intlTag, t } from '../../i18n'
import { distText, personArea, workPlace, type JobDetail } from '../../jobs'
import { walkMinutes } from '../../locations'
import { googleMapsLink, mapsKey } from '../../maps'

const props = defineProps<{ job: JobDetail }>()
const W = 336, H = 168
const key = ref(''), broken = ref(false)
onMounted(async () => { key.value = await mapsKey() })
const s = computed(() => props.job.store)
const at = computed(() => s.value.lat != null && s.value.lng != null ? { lat: s.value.lat, lng: s.value.lng } : null)
const zoom = computed(() => s.value.person ? 14 : 15)
const pic = computed(() => at.value && key.value && key.value !== 'stub' && !broken.value
  ? `https://maps.googleapis.com/maps/api/staticmap?center=${at.value.lat},${at.value.lng}&zoom=${zoom.value}&size=${W * 1.5}x${H * 1.5}&scale=2&language=${encodeURIComponent(intlTag())}&key=${encodeURIComponent(key.value)}` : '')
// the circle of 500 m as the picture shows it, in parts of its width
const ring = computed(() => at.value ? 1000 / (156543.03392 * Math.cos(at.value.lat * Math.PI / 180) / 2 ** zoom.value) / (W * 1.5) * 100 + '%' : '')
// on foot: no farther than some three kilometres, and never to a person's circle
const far = computed(() => {
  const m = props.job.distance_m
  if (m === undefined) return ''
  return !s.value.person && m <= 3000 ? t('lc.away', { d: distText(m), n: walkMinutes(m) }) : t('jb.away', { d: distText(m) })
})
</script>

<template>
  <section class="card where" data-testid="job-where">
    <div v-if="at" class="map" aria-hidden="true">
      <img v-if="pic" :src="pic" alt="" loading="lazy" @error="broken = true" />
      <svg v-else viewBox="0 0 336 168" preserveAspectRatio="xMidYMid slice"><rect width="336" height="168" fill="#f3ecdf" /><path d="M0 104h336M0 40h336M96 0v168M236 0v168" stroke="#fff" stroke-width="12" /><path d="M0 146 336 66" stroke="#ead9bb" stroke-width="7" /></svg>
      <i v-if="s.person" class="ring" :style="{ width: ring }"></i>
      <span v-else class="pin">{{ t('jb.here') }}</span>
    </div>
    <div class="tx">
      <h2 class="sr">{{ t('jb.place') }}</h2>
      <b v-if="far" class="far">{{ far }}</b>
      <div class="ad"><p v-if="s.person" data-testid="job-area">{{ personArea(s) }}</p><p v-else data-testid="job-addr">{{ workPlace(s) }}</p>
        <a v-if="!s.person && at" :href="googleMapsLink(at.lat, at.lng)" target="_blank" rel="noopener" data-testid="job-map">{{ t('jb.way') }} ›</a></div>
      <small v-if="s.person">{{ t('jb.p.area_note') }}</small>
    </div>
  </section>
</template>

<style scoped>
.where { padding: 0 !important; overflow: hidden; }
.map { position: relative; aspect-ratio: 2 / 1; max-height: 220px; width: 100%; overflow: hidden; background: #f3ecdf; }
.map img, .map svg { position: absolute; top: 50%; left: 50%; width: 100%; height: auto; min-height: 100%; transform: translate(-50%, -50%); display: block; object-fit: cover; }
.pin { position: absolute; left: 50%; top: 50%; max-width: 90%; transform: translate(-50%, calc(-100% - 7px)); padding: 0 11px; border: 1.5px solid #fff; border-radius: 14px; background: var(--red); color: #fff; font-size: 13px; font-weight: 700; line-height: 26px; white-space: nowrap; box-shadow: 0 2px 6px rgba(60, 20, 10, .35); }
.pin::after { content: ""; position: absolute; left: 50%; bottom: -8px; margin-left: -6px; border: 6px solid transparent; border-top-color: var(--red); border-bottom: 0; }
.ring { position: absolute; left: 50%; top: 50%; aspect-ratio: 1; transform: translate(-50%, -50%); border: 1.5px solid rgba(160, 44, 32, .45); border-radius: 50%; background: rgba(160, 44, 32, .12); }
.tx { padding: 11px 14px 12px; }
.sr { position: absolute; width: 1px; height: 1px; margin: 0; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
.far { display: block; font-size: 15px; line-height: 1.4; }
.ad { display: flex; align-items: flex-end; gap: 12px; }
.ad p { flex: 1; min-width: 0; margin: 0; font-size: 13.5px; line-height: 1.5; color: #6b5a48; overflow-wrap: anywhere; }
.ad a { flex: none; color: var(--red); font-size: 13.5px; font-weight: 600; line-height: 1.5; text-decoration: none; }
.ad a:hover { text-decoration: underline; }
.tx small { display: block; margin-top: 3px; font-size: 12.5px; line-height: 1.5; color: var(--muted); }
</style>
