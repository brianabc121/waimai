<script setup lang="ts">
// Booking a service (服务店必用): the services, a time, the people; the
// booking itself is the platform's.
import { computed } from 'vue'
import StoreServices from '../../../views/service/StoreServices.vue'
import '../../../views/service/svcStrings'
import { useShell } from '../shell'

const sh = useShell()
const canBook = computed(() => !sh.soon.value && !sh.store.value.branch.paused)
</script>

<template>
  <StoreServices :store="sh.store.value" :slug="sh.slug" :can-book="canBook" />
</template>
