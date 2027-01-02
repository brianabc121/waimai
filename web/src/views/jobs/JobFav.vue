<script setup lang="ts">
// ♡ of a job (docs/JOBS_RESEARCH_DESIGN.md §3): kept for oneself, in "我的求职
// → 收藏的职位"; the poster never hears of it. Signed in first. label: with
// its word under it, in a phone's bar.
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { favJob, isKept, jobError, type JobCard } from '../../jobs'

const props = defineProps<{ job: JobCard; label?: boolean }>()
const emit = defineEmits<{ say: [words: string] }>()
const router = useRouter()
const on = computed(() => isKept(props.job))
async function tap() {
  if (!(await loadCustomer())) { void router.push(loginRoute(router.currentRoute.value.fullPath)); return }
  const to = !on.value
  try { await favJob(props.job, to); emit('say', t(to ? 'jb.fav_done' : 'jb.fav_off')) } catch (e) { emit('say', jobError(e)) }
}
</script>

<template>
  <button type="button" class="jfav" :class="{ on, label }" :aria-pressed="on" :aria-label="label ? undefined : t(on ? 'jb.faved' : 'jb.fav')" data-testid="job-fav" data-help="job-fav" @click="tap">
    <svg viewBox="0 0 24 24" width="21" height="21" :fill="on ? 'currentColor' : 'none'" stroke="currentColor" stroke-width="1.9" stroke-linejoin="round" aria-hidden="true"><path d="M12 20s-7.5-4.6-7.5-10A4.3 4.3 0 0 1 12 7.4 4.3 4.3 0 0 1 19.5 10c0 5.4-7.5 10-7.5 10z" /></svg>
    <span v-if="label">{{ t(on ? 'jb.faved' : 'jb.fav') }}</span>
  </button>
</template>

<style scoped>
.jfav { flex: none; display: inline-grid; place-items: center; width: 34px; height: 32px; min-height: 0; padding: 0; border: 0; border-radius: 50%; background: none; color: #b9a38b; font: inherit; cursor: pointer; }
.jfav:hover, .jfav.on { color: var(--red); }
.jfav.label { flex: 0 1 auto; grid-template-columns: minmax(0, auto); width: auto; height: auto; min-width: 34px; gap: 1px; justify-items: center; border-radius: 8px; color: #6f5a4b; font-size: 11.5px; line-height: 1.3; }
.jfav.label span { min-width: 0; max-width: min(58px, 100%); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.jfav.label.on { color: var(--red); }
</style>
