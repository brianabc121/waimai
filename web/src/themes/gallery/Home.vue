<script setup lang="ts">
// The gallery template's page (theme.json pages.home): the store page on the
// delivery channel, the table's page on the qr channel.
import { useTable } from '@hm/theme'
import StorePage from './StorePage.vue'
import TablePage from './TablePage.vue'

const table = useTable()
</script>

<template>
  <TablePage v-if="table" />
  <StorePage v-else />
</template>
