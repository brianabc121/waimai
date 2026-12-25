<script setup lang="ts">
// Two versions of a story side by side in one (docs/NEWS_DESK_DESIGN.md
// §10.2 和上次比, §11.2 和线上比): what was put in green, what was taken
// out red and struck through, line by line, a changed line word by word.
import { computed, onMounted, onUnmounted } from 'vue'
import { t } from '../../../i18n'
import { diffStory, type StoryWords } from './paperText'

const props = defineProps<{ title: string; from: StoryWords; to: StoryWords }>()
const emit = defineEmits<{ close: [] }>()
const d = computed(() => diffStory(props.from, props.to))
function onKey(e: KeyboardEvent) { if (e.key === 'Escape') emit('close') }
onMounted(() => document.addEventListener('keydown', onKey))
onUnmounted(() => document.removeEventListener('keydown', onKey))
</script>

<template>
  <div class="dmask" @click.self="emit('close')">
    <div class="dbox" role="dialog" data-testid="nf-diff" :data-changes="d.changes">
      <header><b>{{ title }}</b><small class="muted">{{ t('ad.nw.d.df.changes', { n: d.changes }) }}</small>
        <button type="button" class="x" :aria-label="t('ad.nw.d.close')" @click="emit('close')">×</button></header>
      <div class="lines">
        <p v-for="(l, i) in d.lines" :key="i" :class="['ln', l.what, { same: l.parts.every(p => p.k === 'same') }]">
          <small v-if="l.what === 'cover' || l.what === 'source' || l.what === 'link'" class="muted">{{ t(l.what === 'cover' ? 'ad.nw.f.cover' : l.what === 'link' ? 'ad.nw.d.link_h' : 'ad.nw.f.sources') }}：</small>
          <template v-for="(p, j) in l.parts" :key="j"><ins v-if="p.k === 'add'">{{ p.x }}<img v-if="p.url" :src="p.url" alt="" /></ins><del v-else-if="p.k === 'del'">{{ p.x }}<img v-if="p.url" :src="p.url" alt="" /></del><span v-else>{{ p.x }}<img v-if="p.url" :src="p.url" alt="" /></span></template>
        </p>
      </div>
      <footer><small class="muted"><ins>{{ t('ad.nw.d.df.add') }}</ins> <del>{{ t('ad.nw.d.df.del') }}</del></small></footer>
    </div>
  </div>
</template>

<style scoped>
.dmask { position: fixed; inset: 0; z-index: 65; background: rgba(30, 22, 16, .4); display: grid; place-items: center; padding: 20px; }
.dbox { background: #fff; border-radius: 14px; width: min(820px, 100%); max-height: 100%; display: flex; flex-direction: column; overflow: hidden; }
header { display: flex; gap: 10px; align-items: baseline; padding: 14px 18px; border-bottom: 1px solid var(--line); }
header b { font-size: 16px; }
.x { margin-inline-start: auto; border: 0; background: none; font-size: 24px; line-height: 1; cursor: pointer; color: #8a7767; }
.lines { overflow: auto; padding: 16px 24px 24px; display: grid; gap: 10px; }
.ln { margin: 0; font-size: 15.5px; line-height: 1.75; color: #2b211b; white-space: pre-wrap; }
.ln.same { color: #8a7767; }
.ln.title { font-size: 22px; font-weight: 700; line-height: 1.4; }
.ln.dek { font-size: 16.5px; color: #6f5a4b; }
.ln.impact { background: #fbf1df; border-radius: 8px; padding: 2px 10px; }
.ln.source, .ln.cover, .ln.link { font-size: 13.5px; }
.ln img { width: 160px; max-width: 45%; border-radius: 6px; vertical-align: middle; margin: 4px 6px; }
del img { opacity: .6; outline: 2px solid #9b1c1c; } ins img { outline: 2px solid #1d5b1d; }
ins { background: #dcf3dc; color: #1d5b1d; text-decoration: none; border-radius: 3px; }
del { background: #fde2e2; color: #9b1c1c; text-decoration: line-through; border-radius: 3px; }
footer { padding: 8px 18px; border-top: 1px solid var(--line); }
@media (max-width: 760px) { .dmask { padding: 0; } .dbox { border-radius: 0; height: 100%; } .lines { padding: 12px 14px; } }
</style>
