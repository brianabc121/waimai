<script setup lang="ts">
// The call layer sits beside the pages, so a voice call goes on while its
// two sides move around the site (views/chat/CallLayer.vue); "copy card"
// says where to paste it, whichever page it was copied on. Both load beside
// the page rather than in the entry script, so that the first screen comes
// sooner (docs/SEO_DESIGN.md §12).
import { defineAsyncComponent } from 'vue'

const CallLayer = defineAsyncComponent(() => import('./views/chat/CallLayer.vue'))
const ClipToast = defineAsyncComponent(() => import('./views/chat/ClipToast.vue'))
</script>

<template><router-view /><CallLayer /><ClipToast /></template>
