<script setup lang="ts">
// "本店在招" on the store page's "商家" tab (docs/SECONDHAND_JOBS_DESIGN.md
// §5.4): the jobs this store is hiring for; nothing when there are none.
import { onMounted, ref } from 'vue'
import { t } from '../../i18n'
import { payText, storeJobs, tagsOf, type JobCard } from '../../jobs'

const props = defineProps<{ slug: string }>()
const list = ref<JobCard[]>([])
onMounted(async () => { list.value = (await storeJobs(props.slug).catch(() => null))?.jobs ?? [] })
</script>

<template>
  <section v-if="list.length" class="sjobs" data-testid="store-jobs">
    <h3>{{ t('jb.store_jobs') }} <small class="muted">{{ t('jb.store_jobs_n', { n: list.length }) }}</small></h3>
    <router-link v-for="j in list" :key="j.id" :to="`/jobs/${j.id}`" class="sj" data-testid="store-job">
      <span class="grow"><b>{{ j.title }}</b><small>{{ tagsOf(j).map(x => x.text).join(' · ') }}</small></span>
      <b class="pay">{{ payText(j) }}</b>
    </router-link>
  </section>
</template>

<style scoped>
.sjobs { display: grid; gap: 8px; }
.sj { display: flex; align-items: center; gap: 10px; padding: 10px 12px; border: 1px solid #efe3d1; border-radius: 10px; color: var(--ink); text-decoration: none; background: #fffdf9; }
.grow { flex: 1; min-width: 0; }
.grow b { display: block; font-size: 14px; }
.grow small { display: block; color: var(--muted); font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pay { flex: none; color: var(--red, #9b1c1c); font-size: 14px; }
</style>
