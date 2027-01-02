<script setup lang="ts">
// What one looks at first of a job, in four boxes (docs/JOBS_RESEARCH_DESIGN.md
// §3): when it starts, how many days a week, what comes with it, what it asks
// for. A one-off job: which days, how many of them and what it comes to.
import { computed } from 'vue'
import { t } from '../../i18n'
import { gigSum, gigText, gigWhen, langText, perkName, type JobDetail } from '../../jobs'

const props = defineProps<{ job: JobDetail }>()
const ICONS: Record<string, string> = {
  hours: 'M12 20.5a8.5 8.5 0 1 0 0-17 8.5 8.5 0 0 0 0 17zM12 7.5V12l3 2',
  week: 'M5 5.5h14a1.5 1.5 0 0 1 1.5 1.5v11.5A1.5 1.5 0 0 1 19 20H5a1.5 1.5 0 0 1-1.5-1.5V7A1.5 1.5 0 0 1 5 5.5zM3.5 10h17M8 3v4M16 3v4M9 14.5l2 2 4-4',
  perks: 'M4 9h16v4H4zM5.5 13v7.5h13V13M12 9v11.5M12 9c-5 0-5-5-2.5-5S12 9 12 9zM12 9c5 0 5-5 2.5-5S12 9 12 9z',
  asks: 'M4.5 5h15A1.5 1.5 0 0 1 21 6.5v11a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 17.5v-11A1.5 1.5 0 0 1 4.5 5zM9 12a2 2 0 1 0 0-4 2 2 0 0 0 0 4zM6 16c.5-1.5 1.6-2.2 3-2.2s2.5.7 3 2.2M14.5 10H18M14.5 13.5H18',
}
const tiles = computed(() => {
  const j = props.job, sep = t('jb.sc.sep'), dates = j.gig_dates ?? [], gig = j.kind === 'gig' && dates.length > 0
  const about = j.hours_week ? t(j.days_week ? 'jb.about_hours' : 'jb.hours_week', { n: j.hours_week }) : ''
  // what comes with it: a place to live and meals first
  const own = [...j.live_in ? [t('jb.p.live_in')] : [], ...j.perks.filter(p => p === 'meals' || p === 'housing').map(perkName)]
  const rest = j.perks.filter(p => p !== 'meals' && p !== 'housing').map(perkName)
  const out = [
    gig ? { k: 'hours', label: t('jb.gig_when'), main: dates.length > 2 ? [gigWhen(j)] : dates.map(d => gigText([d])), sub: '' }
      : { k: 'hours', label: t('jb.tile.hours'), main: j.shifts.slice(0, 3).map(s => `${s.name} ${s.start}–${s.end}`), sub: j.hours_note ?? '' },
    gig ? { k: 'week', label: t('jb.tile.days'), main: [t('jb.days', { n: dates.length })], sub: dates.length > 1 && j.pay_unit === 'day' ? gigSum(j) : '' }
      : { k: 'week', label: t('jb.tile.week'), main: j.days_week ? [t('jb.days', { n: j.days_week })] : [], sub: about },
    { k: 'perks', label: t('jb.tile.perks'), main: [(own.length ? own : rest).join(sep)], sub: own.length ? rest.join(sep) : '' },
    j.langs.length ? { k: 'asks', label: t('jb.tile.asks'), main: [j.langs.map(langText).join(sep)], sub: t('jb.exp.' + j.experience) }
      : { k: 'asks', label: t('jb.tile.asks'), main: [t('jb.exp.' + j.experience)], sub: '' },
  ]
  // not said: what is known goes up, else it says so
  return out.map(x => {
    const main = x.main.filter(Boolean)
    return main.length ? { ...x, main } : { ...x, main: [x.sub || t('jb.unsaid')], sub: '', none: !x.sub }
  })
})
</script>

<template>
  <div class="jt4"><div class="j4" data-testid="job-facts">
    <div v-for="x in tiles" :key="x.k" :data-fact="x.k">
      <span class="tl"><svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path :d="ICONS[x.k]" /></svg>{{ x.label }}</span>
      <b v-for="(l, i) in x.main" :key="i" :class="{ none: 'none' in x && x.none }">{{ l }}</b>
      <small v-if="x.sub">{{ x.sub }}</small>
    </div>
  </div></div>
</template>

<style scoped>
.jt4 { container-type: inline-size; }
.j4 { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
.j4 > div { min-width: 0; padding: 11px 12px; border: 1px solid #f0e2ca; border-radius: 12px; background: #fbf2e2; }
.tl { display: flex; align-items: center; gap: 5px; margin-bottom: 4px; font-size: 12.5px; color: #8a6a2e; }
.tl svg { flex: none; }
.j4 b { display: block; font-size: 14.5px; line-height: 1.45; overflow-wrap: anywhere; }
.j4 b.none { font-weight: 400; color: var(--muted); }
.j4 small { display: block; font-size: 13px; line-height: 1.45; color: #6b5a48; overflow-wrap: anywhere; }
@container (min-width: 620px) { .j4 { grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 10px; } }
</style>
