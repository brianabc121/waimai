<script setup lang="ts">
// The call layer sits beside the pages, so a voice call goes on while its
// two sides move around the site (views/chat/CallLayer.vue).
import CallLayer from './views/chat/CallLayer.vue'
// "copy card" says where to paste it, whichever page it was copied on
import ClipToast from './views/chat/ClipToast.vue'
</script>

<template><router-view /><CallLayer /><ClipToast /></template>
