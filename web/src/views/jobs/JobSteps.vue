<script setup lang="ts">
// 投递以后 (docs/JOBS_RESEARCH_DESIGN.md §3): the four steps after applying,
// said before one applies; once applied, how far it is.
import { computed } from 'vue'
import { t } from '../../i18n'
import type { JobDetail } from '../../jobs'

const props = defineProps<{ job: JobDetail }>()
const AT: Record<string, number> = { new: 1, seen: 2, talking: 3, interview: 3, hired: 4 }
const at = computed(() => props.job.applied ? AT[props.job.applied.status] ?? 0 : 1)
</script>

<template>
  <section v-if="at" class="card steps" data-testid="job-steps" :data-at="at">
    <h2>{{ t('jb.step.title') }}</h2>
    <ol><li v-for="n in 4" :key="n" :class="{ on: n <= at }"><i>{{ n }}</i>{{ t('jb.step.' + n) }}</li></ol>
    <p>{{ t('jb.step.note') }}</p>
  </section>
</template>

<style scoped>
h2 { margin: 0 0 5px; font-size: 15px; }
ol { position: relative; display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 4px; margin: 8px 0 0; padding: 0; list-style: none; text-align: center; font-size: 12.5px; line-height: 1.35; color: #6b5a48; }
ol::before { content: ""; position: absolute; inset-inline: 12%; top: 10px; height: 2px; background: #e6d3b4; }
li { overflow-wrap: anywhere; }
li i { position: relative; display: grid; place-items: center; width: 22px; height: 22px; box-sizing: border-box; margin: 0 auto 4px; border: 2px solid #dcc59e; border-radius: 50%; background: #fff; color: #8a6a2e; font-style: normal; font-size: 12px; font-weight: 700; }
li.on { color: var(--red); font-weight: 600; }
li.on i { border-color: var(--red); background: var(--red); color: #fff; }
p { margin: 8px 0 0; text-align: center; font-size: 12.5px; color: var(--muted); }
</style>
