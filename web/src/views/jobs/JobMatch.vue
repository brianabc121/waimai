<script setup lang="ts">
// 和你的求职名片对一对 (docs/JOBS_RESEARCH_DESIGN.md §3): line by line, what
// of a job matches one's card, what does not, and what to ask. Only the
// reader sees it. The right to work is not on the card: always theirs to check.
import { computed } from 'vue'
import { t } from '../../i18n'
import { catName, distText, kindName, langName, type JobDetail } from '../../jobs'
import { matchRows, type MatchKey, type MatchSays } from '../../jobFit'

const props = defineProps<{ job: JobDetail }>()
const match = computed(() => props.job.fit ? matchRows(props.job.fit, props.job.reach) : null)
const LABEL: Record<MatchKey, string> = { cat: 'jb.f.cat', time: 'jb.m.time', kind: 'jb.f.kind', lang: 'jb.langs', far: 'jb.f.km', permit: 'jb.permit' }
function line(k: MatchKey, ok: MatchSays): string {
  const j = props.job, f = j.fit!
  switch (k) {
    case 'cat': return t('jb.m.cat.' + ok, { what: catName(j.category) })
    case 'kind': return t('jb.m.kind.' + ok, { what: kindName(j.kind) })
    case 'lang': return !j.langs.length ? t('jb.m.lang.none') : t('jb.m.lang.' + ok, { what: j.langs.map(l => langName(l.code)).join(t('jb.sc.sep')) })
    case 'time': return ok === 'yes' ? (f.part ? t('jb.m.time.part', { what: t('jb.part.' + f.part) }) : t('jb.m.time.yes')) : ok === 'ask' ? t('jb.m.time.ask') : t(f.why === 'part' ? 'jb.m.time.no_part' : 'jb.m.time.no_days')
    case 'far': return t(j.reach!.card ? 'jb.m.far_card' : 'jb.away', { d: distText(j.reach!.m) })
    case 'permit': return t(j.permit === 'have' ? 'jb.m.permit' : 'jb.permit.help')
  }
}
const MARK: Record<MatchSays, string> = { yes: '✓', no: '✕', ask: '!' }
</script>

<template>
  <section v-if="match" class="jm" data-testid="job-match" :data-yes="match.yes">
    <h2><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="3" y="5" width="18" height="14" rx="2" /><circle cx="9" cy="11" r="2.2" /><path d="M5.8 16.2c.7-1.6 1.8-2.4 3.2-2.4s2.5.8 3.2 2.4M14.5 10h4M14.5 13.5h3" /></svg>
      <span>{{ t('jb.m.title') }}</span><small>{{ t('jb.m.n', { n: match.yes, total: match.rows.length }) }}</small></h2>
    <ul><li v-for="r in match.rows" :key="r.k" :class="r.ok" :data-k="r.k" :data-ok="r.ok"><i aria-hidden="true">{{ MARK[r.ok] }}</i><span class="ml">{{ t(LABEL[r.k]) }}</span><span class="mv">{{ line(r.k, r.ok) }}</span></li></ul>
  </section>
</template>

<style scoped>
.jm { container-type: inline-size; padding: 13px 16px 14px; border: 1px solid #bfe3cd; border-radius: 14px; background: #f0f9f3; }
h2 { display: flex; align-items: center; gap: 8px; margin: 0 0 9px; font-size: 16px; line-height: 1.35; color: #17603a; }
h2 svg { flex: none; }
h2 small { margin-inline-start: auto; flex: none; font-size: 13.5px; font-weight: 600; color: #1f7a4a; }
ul { display: grid; grid-template-columns: minmax(0, 1fr); gap: 7px 22px; margin: 0; padding: 0; list-style: none; }
li { display: flex; align-items: flex-start; gap: 8px; min-width: 0; line-height: 1.45; }
li i { flex: none; display: grid; place-items: center; width: 19px; height: 19px; margin-top: 1px; border-radius: 50%; background: #1f7a4a; color: #fff; font-style: normal; font-size: 12px; font-weight: 800; line-height: 1; }
li.ask i { background: #d9962a; }
li.no i { background: #a8978a; }
.ml { flex: none; width: 76px; color: #56705f; overflow-wrap: break-word; }
.mv { flex: 1; min-width: 0; overflow-wrap: anywhere; }
@container (min-width: 560px) { ul { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
/* what each line is about: one column as wide as its longest word needs */
@supports (grid-template-columns: subgrid) {
  ul { grid-template-columns: 19px fit-content(108px) minmax(0, 1fr); gap: 7px 9px; }
  li { display: grid; grid-column: span 3; grid-template-columns: subgrid; }
  .ml { width: auto; min-width: 54px; }
  @container (min-width: 560px) {
    ul { grid-template-columns: 19px fit-content(108px) minmax(0, 1fr) 19px fit-content(108px) minmax(0, 1fr); }
    li:nth-child(even) i { margin-inline-start: 8px; }
    li:nth-child(even) .ml { padding-inline-start: 8px; }
  }
}
</style>
