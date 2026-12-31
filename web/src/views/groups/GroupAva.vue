<script setup lang="ts">
// The picture of a group customers made (docs/USER_GROUP_DESIGN.md §4): the
// one its owner set or, without one, its first members' faces in a grid, as
// WeChat does. A fans' group has the brand's logo with "群": one look tells
// the two apart.
import { computed } from 'vue'
import { avatarOf } from '../../face'
import type { PostFace } from '../../posts'

const props = withDefaults(defineProps<{ name: string; avatar?: string; faces?: PostFace[]; size?: number }>(), { size: 44 })
const cells = computed(() => (props.faces ?? []).slice(0, 9))
const cols = computed(() => cells.value.length <= 1 ? 1 : cells.value.length <= 4 ? 2 : 3)
const tone = (s: string) => [...s].reduce((n, c) => n + c.charCodeAt(0), 0) % 6
</script>

<template>
  <span class="ug-ava" :class="{ grid: !avatar && cells.length > 1 }" data-testid="ug-ava"
    :style="{ width: size + 'px', height: size + 'px', borderRadius: Math.round(size * .24) + 'px', fontSize: Math.round(size / (cols * 1.9)) + 'px', gridTemplateColumns: `repeat(${cols}, 1fr)` }">
    <img v-small="60" v-if="avatar" class="whole" :src="avatar" alt="" />
    <template v-else-if="cells.length">
      <span v-for="f in cells" :key="f.handle ?? f.name" :class="'t' + tone(f.name)"><img v-if="avatarOf(f)" :src="avatarOf(f)" alt="" loading="lazy" /><template v-else>{{ [...f.name][0] }}</template></span>
    </template>
    <span v-else class="t1">{{ [...name][0] }}</span>
  </span>
</template>

<style>
.ug-ava { display: grid; flex: none; overflow: hidden; background: #2f6ea3; color: #fff; font-weight: 700; line-height: 1; align-content: center; }
.ug-ava.grid { gap: 1px; padding: 2px; background: #e6d8c4; }
.ug-ava > .whole { width: 100%; height: 100%; object-fit: cover; grid-column: 1 / -1; }
.ug-ava > span { display: grid; place-items: center; overflow: hidden; aspect-ratio: 1; background: #6f8f3a; border-radius: 2px; }
.ug-ava:not(.grid) { align-content: stretch; grid-template-rows: 1fr; }
.ug-ava:not(.grid) > span { border-radius: 0; aspect-ratio: auto; }
.ug-ava > span img { width: 100%; height: 100%; object-fit: cover; }
.ug-ava > .t1 { background: #2f6ea3; } .ug-ava > .t2 { background: #b4584a; } .ug-ava > .t3 { background: #8a6a2b; } .ug-ava > .t4 { background: #5d6fa8; } .ug-ava > .t5 { background: #3f8a7a; }
</style>
