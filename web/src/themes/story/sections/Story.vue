<script setup lang="ts">
// The brand's story (block "story"): the owner's title and words, else
// the template's title and the store's own introduction, with a picture
// the owner chose beside it on a computer.
import { computed } from 'vue'
import { t, useMedia, useStore, HmImg, type PageSection } from '@hm/theme'

const props = defineProps<{ section: PageSection }>()
const store = useStore()
const media = useMedia()
const s = computed(() => props.section.settings)
const title = computed(() => String(s.value.title || '') || t('story.story.title'))
const body = computed(() => String(s.value.body || '') || store.value.intro)
const picture = computed(() => {
  const m = media.value.find(x => x.id === Number(s.value.picture))
  return m ? { src: m.kind === 'video' ? m.poster : m.url, alt: m.title } : null
})
</script>

<template>
  <section v-if="body || picture" id="sy-story" class="sy-story" :class="{ two: picture }">
    <div class="sy-text">
      <p class="sy-eyebrow">{{ t('story.nav.story') }}</p>
      <h2>{{ title }}</h2>
      <p class="sy-body">{{ body }}</p>
    </div>
    <HmImg v-if="picture" class="sy-pic" :src="picture.src" :alt="picture.alt" ratio="4/3" />
  </section>
</template>

<style scoped>
.sy-story { max-width: calc(var(--hm-page-w) + 40px); margin: 0 auto; padding: calc(40px * var(--hm-density, 1)) 20px 8px; scroll-margin-top: calc(64px + var(--hm-top, 0px)); display: grid; gap: 24px; }
.sy-eyebrow { margin: 0 0 6px; font-size: 13px; letter-spacing: .2em; color: var(--hm-accent); text-transform: uppercase; }
.sy-story h2 { margin: 0 0 14px; font-size: clamp(26px, 6vw, 36px); line-height: 1.25; font-weight: 600; overflow-wrap: anywhere; }
.sy-body { margin: 0; font-size: 17px; line-height: 1.85; color: var(--hm-ink); white-space: pre-line; overflow-wrap: anywhere; max-width: 40em; }
.sy-pic { width: 100%; border-radius: var(--hm-radius); }
@media (min-width: 900px) { .sy-story.two { grid-template-columns: 1.1fr 1fr; align-items: center; gap: 48px; } }
</style>
