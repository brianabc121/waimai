<script setup lang="ts">
// The goods (block "goods", required): the shelf of big pictures.
import type { PageSection } from '@hm/theme'
import Shelf from '../Shelf.vue'

defineProps<{ section: PageSection }>()
</script>

<template>
  <Shelf />
</template>
