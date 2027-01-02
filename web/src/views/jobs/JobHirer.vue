<script setup lang="ts">
// Who hires (docs/JOBS_RESEARCH_DESIGN.md §3): the store, the business that
// only hires or the person, how lately they came and how soon they mostly
// answer, how long they have been here, and the page of a store or business.
// A person has no page (docs/OPEN_HIRING_DESIGN.md §10). In it: 先问一句.
import { computed } from 'vue'
import { t } from '../../i18n'
import { answerText, brandName, cameText, indName, storeTrust, type JobDetail } from '../../jobs'
import { storePath } from '../../site'
import JobLogo from './JobLogo.vue'

const props = defineProps<{ job: JobDetail }>()
const s = computed(() => props.job.store)
const came = computed(() => [cameText(s.value), answerText(s.value)].filter(Boolean).join(' · '))
</script>

<template>
  <section class="card hirer" :data-testid="s.person ? 'job-person-card' : 'job-hirer'">
    <div class="h1">
      <JobLogo :store="s" :size="44" />
      <div class="hn"><b>{{ brandName(s.brand) }}<small v-if="s.rating"> ★{{ s.rating.toFixed(1) }}</small>
          <em v-if="s.person" class="pbg">{{ t('jb.p.badge') }}</em><em v-else-if="s.hire_only" class="biz" data-testid="job-biz">{{ t('jb.ho.badge') }}</em></b>
        <span v-if="came" class="came" :class="{ lately: (s.came_days ?? 9) < 2 }" data-testid="job-came">{{ came }}</span></div>
    </div>
    <p :class="{ warnc: s.new }">{{ s.industry ? indName(s.industry) + ' · ' : '' }}{{ storeTrust(s) }}</p>
    <p v-if="s.person" class="muted">{{ t('jb.p.note') }}</p>
    <router-link v-else-if="s.brand.slug" :to="storePath(s.brand.slug)" class="go" data-testid="job-store">{{ t(s.hire_only ? 'jb.ho.page' : 'jb.store_page') }} ›</router-link>
    <slot />
  </section>
</template>

<style scoped>
.h1 { display: flex; align-items: center; gap: 12px; }
.hn { min-width: 0; line-height: 1.45; }
.hn b { display: block; font-size: 15.5px; overflow-wrap: anywhere; }
.hn b small { font-size: 12.5px; font-weight: 500; color: #8a6a2e; }
.biz, .pbg { margin-inline-start: 6px; padding: 0 6px; border-radius: 4px; font-size: 11.5px; font-style: normal; font-weight: 500; line-height: 18px; white-space: nowrap; display: inline-block; vertical-align: 1px; }
.biz { background: #dff3f0; color: #17766b; }
.pbg { background: #e8eefb; color: #3a5a9b; }
.came { display: block; font-size: 13px; color: var(--muted); }
.came::before { content: ""; display: inline-block; width: 7px; height: 7px; margin-inline-end: 5px; border-radius: 50%; background: #c9b9a3; vertical-align: 1px; }
.came.lately { color: #2f7d53; }
.came.lately::before { background: #31a566; }
p { margin: 7px 0 0; font-size: 13px; line-height: 1.5; color: #6b5a48; }
p.warnc { color: #9a5b00; }
p.muted { margin-top: 3px; color: var(--muted); }
.go { display: inline-block; margin-top: 3px; color: var(--red); font-size: 13px; text-decoration: none; }
.go:hover { text-decoration: underline; }
</style>
