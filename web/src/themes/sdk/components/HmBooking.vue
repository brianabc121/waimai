<script setup lang="ts">
// Booking a service (服务店必用): the services, the people, two reviews, what
// to know before coming; the booking itself is the platform's. query finds
// services and people by their names and words (SDK 1.7). What is picked
// shows in <HmBookingBar>.
import { defineAsyncComponent } from 'vue'
import { useShell } from '../shell'

// a store of goods only does not download it
const StoreServices = defineAsyncComponent(() => import('../../../views/service/StoreServices.vue'))
defineProps<{ query?: string }>()
defineEmits<{ reviews: [] }>()
const sh = useShell()
</script>

<template>
  <StoreServices v-if="sh.booking" :store="sh.store.value" :slug="sh.slug" :booking="sh.booking" :query="query" @reviews="$emit('reviews')" />
</template>
