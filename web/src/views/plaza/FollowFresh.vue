<script setup lang="ts">
// "关注的人有新动态" over the plaza's 推荐 (docs/FOLLOW_DESIGN.md GS43): the
// faces of up to eight followed accounts with posts the reader has not seen,
// and "全部"; it leads to the page 关注. With nothing new it is not there.
import { computed } from 'vue'
import { pick, t } from '../../i18n'
import type { StripEntry } from '../../follows'
import { avatarOf, type PostFace } from '../../posts'

const props = defineProps<{ accounts: StripEntry[] }>()
const faces = computed(() => props.accounts.filter(a => a.fresh).slice(0, 8))
const nameOf = (f: PostFace) => f.kind === 'brand' ? pick(f.name, f.name_en || f.name) : f.name
const tone = (f: PostFace) => 't' + [...f.name].reduce((n, c) => n + c.charCodeAt(0), 0) % 6
</script>

<template>
  <router-link v-if="faces.length" to="/plaza/following" class="ffr" data-testid="plaza-follow-fresh">
    <span class="faces" aria-hidden="true">
      <span v-for="a in faces" :key="a.who" class="av" :class="[a.face.kind === 'brand' ? 'sq' : tone(a.face)]" :data-who="a.who"
        :style="a.face.kind === 'brand' && a.face.color && !avatarOf(a.face) ? { background: a.face.color } : {}">
        <img v-if="avatarOf(a.face)" :src="avatarOf(a.face)" alt="" loading="lazy" /><template v-else>{{ [...nameOf(a.face)][0] ?? '' }}</template></span>
    </span>
    <b>{{ t('fo.strip_t') }}</b>
    <span class="all">{{ t('fo.strip_all') }}<svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M9 6l6 6-6 6" /></svg></span>
  </router-link>
</template>

<style scoped>
.ffr { display: flex; align-items: center; gap: 10px; margin: 0 0 10px; padding: 8px 12px; background: var(--paper, #fffaf2); border: 1px solid #efe2cf; border-radius: 12px; color: var(--ink, #2b211a); text-decoration: none; min-width: 0; }
.faces { display: flex; flex: none; padding-inline-start: 6px; }
.av { width: 30px; height: 30px; border-radius: 50%; margin-inline-start: -6px; display: grid; place-items: center; overflow: hidden; border: 2px solid #f0c24b; background: #c9a27a; color: #fff; font-size: 13px; font-weight: 700; box-sizing: border-box; }
.av.sq { border-radius: 9px; background: var(--red, #a02c20); }
.av img { width: 100%; height: 100%; object-fit: cover; display: block; }
.av.t0 { background: #b5651d; } .av.t1 { background: #5b7f95; } .av.t2 { background: #7a8f4e; } .av.t3 { background: #a0527a; } .av.t4 { background: #4f7a6c; } .av.t5 { background: #8a6bb0; }
b { flex: 1; min-width: 0; font-size: 13.5px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.all { flex: none; display: inline-flex; align-items: center; gap: 1px; font-size: 12.5px; color: #8a7a6a; }
</style>
