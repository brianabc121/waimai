<script setup lang="ts">
// One of the store's promotional pictures (block "banner"): the one the
// owner chose (media), else the first; nothing when the store has none.
import { computed } from 'vue'
import { useMedia, HmImg, type PageSection } from '@hm/theme'

const props = defineProps<{ section: PageSection }>()
const media = useMedia()
const picture = computed(() => {
  const still = media.value.filter(m => m.kind !== 'video' || m.poster)
  return still.find(m => m.id === Number(props.section.settings.picture)) ?? still[0] ?? null
})
</script>

<template>
  <div v-if="picture" class="st-banner">
    <HmImg :src="picture.kind === 'video' ? picture.poster : picture.url" :alt="picture.title" ratio="16/9" />
  </div>
</template>

<style scoped>
.st-banner { max-width: calc(var(--hm-page-w) + 32px); margin: 12px auto 0; padding: 0 16px; }
.st-banner :deep(.hm-img) { width: 100%; border-radius: var(--hm-radius); }
</style>
