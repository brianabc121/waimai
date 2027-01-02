<script setup lang="ts">
// "最早可约" (推荐 for a service store, SDK 1.7): a week of days with the
// first time each is free from; the day tapped is kept for the booking page.
// A store that only comes to homes has "上门到哪里" in its place (SDK 1.9):
// whether it comes to the customer's address, the fee and the first day.
// Nothing is drawn by a store with nothing to book by the time, nor by one
// with classes, whose timetable says it. On a computer <HmBookingBar
// place="side"> has it.
import { computed, defineAsyncComponent } from 'vue'
import SoonDays from '../../../views/service/SoonDays.vue'
import { useWide } from '../../../grid'
import { useShell } from '../shell'

// only a store that comes to homes downloads it
const HomeWhere = defineAsyncComponent(() => import('../../../views/service/HomeWhere.vue'))
const sh = useShell()
const wide = useWide()
const classes = computed(() => sh.store.value.categories.some(c => c.items.some(i => i.service?.book_shape === 'class')))
// what the storefront says holds until the rules are read: no week of days is shown first, then taken away
const home = computed(() => sh.booking?.info ? !sh.booking.info.settings.visit && sh.booking.info.settings.home : !(sh.store.value.branch.service_modes ?? []).includes('visit'))
</script>

<template>
  <HomeWhere v-if="sh.booking?.on && !wide && home" :store="sh.store.value" :slug="sh.slug" :info="sh.booking.info" :soon="sh.booking.soon" :pick="sh.booking.pick" />
  <SoonDays v-else-if="sh.booking?.on && !wide && !classes" :slug="sh.slug" :soon="sh.booking.soon" :info="sh.booking.info" :timezone="sh.store.value.branch.timezone" :pick="sh.booking.pick" />
</template>
