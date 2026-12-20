<script setup lang="ts">
// The coupons the customer can take (a ready-made block): taking one asks
// them to log in first.
import { computed } from 'vue'
import { sn } from '../../../i18n'
import StoreCoupons from '../../../views/StoreCoupons.vue'
import { useShell } from '../shell'

const sh = useShell()
const name = computed(() => sn(sh.store.value.branch))
</script>

<template>
  <StoreCoupons :slug="sh.slug" :currency="sh.currency.value" :store="name" />
</template>
