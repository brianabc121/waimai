<script setup lang="ts">
// One applicant to a person's job, as its own page (docs/OPEN_HIRING_DESIGN.md
// §9): from "我的招聘" on a phone, from the inbox and from the notices.
import { ref } from 'vue'
import { t } from '../../i18n'
import { useLive } from '../../live'
import MePage from '../me/MePage.vue'
import HiringDesk from './HiringDesk.vue'

const props = defineProps<{ id: string }>()
const desk = ref<InstanceType<typeof HiringDesk> | null>(null)
useLive(() => '/customer/events', () => void desk.value?.load(),
  { quiet: true, told: () => !desk.value?.error, whole: 2 * 60_000, about: c => c === `hiring:${Number(props.id)}` })
</script>

<template>
  <MePage :title="t('hp.tab.apps')" back="/me/hiring?tab=apps">
    <div class="card"><HiringDesk ref="desk" :id="Number(props.id)" /></div>
  </MePage>
</template>
