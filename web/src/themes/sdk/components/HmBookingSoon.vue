<script setup lang="ts">
// "最早可约" (推荐 for a service store, SDK 1.7): a week of days with the
// first time each is free from; the day tapped is kept for the booking page.
// Nothing is drawn by a store with nothing to book by the time, nor by one
// with classes, whose timetable says it. On a computer <HmBookingBar
// place="side"> has it.
import { computed } from 'vue'
import SoonDays from '../../../views/service/SoonDays.vue'
import { useWide } from '../../../grid'
import { useShell } from '../shell'

const sh = useShell()
const wide = useWide()
const classes = computed(() => sh.store.value.categories.some(c => c.items.some(i => i.service?.book_shape === 'class')))
</script>

<template>
  <SoonDays v-if="sh.booking?.on && !wide && !classes" :slug="sh.slug" :soon="sh.booking.soon" :info="sh.booking.info" :timezone="sh.store.value.branch.timezone" :pick="sh.booking.pick" />
</template>
