<script setup lang="ts">
// What the customer picked and the way on to the booking page (服务店必用,
// SDK 1.7). place="bottom": a bar at the foot of the screen, there once
// something is picked; "side": a card beside the services, on a computer
// (from 1,024 pixels, where the bar is not drawn), where who and when are
// chosen too. Put both.
import { defineAsyncComponent } from 'vue'
import { useWide } from '../../../grid'
import { useShell } from '../shell'

// a phone downloads the bar only
const BookBar = defineAsyncComponent(() => import('../../../views/service/BookBar.vue'))
const BookSide = defineAsyncComponent(() => import('../../../views/service/BookSide.vue'))
withDefaults(defineProps<{ place?: 'bottom' | 'side' }>(), { place: 'bottom' })
const sh = useShell()
const wide = useWide()
</script>

<template>
  <template v-if="sh.booking && wide === (place === 'side')">
    <BookSide v-if="wide" :store="sh.store.value" :slug="sh.slug" :info="sh.booking.info" :soon="sh.booking.soon" :pick="sh.booking.pick" :can-book="sh.booking.can" @go="more => sh.booking!.go(more)" />
    <BookBar v-else :store="sh.store.value" :info="sh.booking.info" :pick="sh.booking.pick" :can-book="sh.booking.can" @go="sh.booking.go()" />
  </template>
</template>
