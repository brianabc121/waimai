<script setup lang="ts">
// The call layer sits beside the pages, so a voice call goes on while its
// two sides move around the site (views/chat/CallLayer.vue).
import CallLayer from './views/chat/CallLayer.vue'
</script>

<template><router-view /><CallLayer /></template>
