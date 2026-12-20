<script setup lang="ts">
// "本店在招": the store's open jobs (a ready-made block); nothing when it has none.
import { defineAsyncComponent } from 'vue'
import { useShell } from '../shell'

const StoreJobsBlock = defineAsyncComponent(() => import('../../../views/jobs/StoreJobsBlock.vue'))
const sh = useShell()
</script>

<template>
  <StoreJobsBlock :slug="sh.slug" />
</template>
