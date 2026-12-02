<script setup lang="ts">
// One job on its own page (docs/SECONDHAND_JOBS_DESIGN.md §7.3, screen 07,
// /jobs/:id). On a phone the customer's page; on an iPad the plaza's page
// with the job in the middle; on a computer the jobs' list on the left and
// this job beside it (docs/PLAZA_PC_DESIGN.md §10), even when it is not in
// the list, as a shared link opens it.
import { t } from '../../i18n'
import { wide } from '../../wide'
import PlazaPage from '../plaza/PlazaPage.vue'
import JobBody from './JobBody.vue'
import JobsHome from './JobsHome.vue'

defineProps<{ id: string }>()
</script>

<template>
  <JobsHome v-if="wide" />
  <PlazaPage v-else channel="jobs" :title="t('jb.detail')" back="/jobs"><JobBody :id="id" /></PlazaPage>
</template>
