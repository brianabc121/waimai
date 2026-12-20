<script setup lang="ts">
// An amount in the store's currency (必用). strike crosses out a price the
// platform gave as the original: never one a template worked out (MB22).
import { computed } from 'vue'
import { money } from '../../../moneyFmt'
import { useShell } from '../shell'

const props = defineProps<{ value: number; strike?: boolean }>()
const sh = useShell()
const text = computed(() => money(props.value, sh.currency.value))
</script>

<template>
  <s v-if="strike" class="hm-money">{{ text }}</s>
  <span v-else class="hm-money">{{ text }}</span>
</template>
