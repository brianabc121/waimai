<script setup lang="ts">
// The size of a news' text, the reader's own (docs/NEWS_DESIGN.md §5.3), and
// at the end 投诉: over the news, or on a wide screen under its "Aa 字号".
import { t } from '../../i18n'
import { NEWS_SIZES } from '../../news'

defineProps<{ size: number; complain?: boolean }>()
const emit = defineEmits<{ pick: [size: number]; complain: [] }>()
</script>

<template>
  <div class="nwa-size" data-testid="news-sizes">
    <span>{{ t('nw.size') }}</span>
    <button v-for="n in NEWS_SIZES" :key="n" type="button" class="pill" :class="{ red: size === n }" :style="{ fontSize: (n - 3) + 'px' }" @click="emit('pick', n)">A</button>
    <button v-if="complain" type="button" class="btn link small cp" data-testid="news-complain-top" @click="emit('complain')">{{ t('nw.complain') }}</button>
  </div>
</template>

<style scoped>
.nwa-size { display: flex; align-items: center; gap: 8px; }
.cp { margin-inline-start: auto; }
</style>
