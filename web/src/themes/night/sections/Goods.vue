<script setup lang="ts">
// Every good (block "goods", required).
import type { PageSection } from '@hm/theme'
import Menu from '../Menu.vue'

defineProps<{ section: PageSection }>()
</script>

<template>
  <div class="nt-all"><Menu /></div>
</template>
