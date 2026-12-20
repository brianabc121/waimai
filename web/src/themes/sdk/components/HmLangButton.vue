<script setup lang="ts">
// The language button (必用): the platform's, in every template.
import LangButton from '../../../views/LangButton.vue'
defineProps<{ label?: 'short' | 'icon' }>()
</script>

<template>
  <LangButton :label="label" />
</template>
