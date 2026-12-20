<script setup lang="ts">
// A link to one of the platform's pages: the marketplace, the chat with the
// store, its offers (top-up), the customer's parcels with it, their orders,
// their own page. What is inside is the template's.
import { computed } from 'vue'
import { offersPath } from '../../../site'
import { useShell } from '../shell'

const props = defineProps<{ to: 'mall' | 'chat' | 'offers' | 'parcels' | 'orders' | 'me' }>()
const sh = useShell()
const path = computed(() => ({
  mall: '/', chat: `/chat/${sh.store.value.branch.slug}`, offers: offersPath(sh.slug),
  parcels: `/me/parcels/${sh.slug}`, orders: '/orders', me: '/me',
})[props.to])
</script>

<template>
  <router-link :to="path"><slot /></router-link>
</template>
