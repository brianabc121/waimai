<script setup lang="ts">
// The row of faces over "关注" (docs/FOLLOW_DESIGN.md GS23): the accounts the
// reader follows, those with something new first, in a gold ring; a star on
// 特别关注. A face pressed shows that account's posts alone, pressed again all
// of them. The last, "全部", leads to the list of following.
import { pick, t } from '../../i18n'
import { count, type StripEntry } from '../../follows'
import { avatarOf, type PostFace } from '../../posts'

defineProps<{ accounts: StripEntry[]; who: string; total: number }>()
const emit = defineEmits<{ pick: [who: string] }>()
const nameOf = (f: PostFace) => f.kind === 'brand' ? pick(f.name, f.name_en || f.name) : f.name
const tone = (f: PostFace) => 't' + [...f.name].reduce((n, c) => n + c.charCodeAt(0), 0) % 6
</script>

<template>
  <nav class="fst" data-testid="follow-strip" :aria-label="t('fo.pc_mine')">
    <button v-for="a in accounts" :key="a.who" type="button" class="one" :class="{ on: who === a.who, fresh: a.fresh, dim: !!who && who !== a.who }"
      :aria-pressed="who === a.who" data-testid="follow-face" :data-who="a.who" :data-fresh="a.fresh ? '1' : undefined" @click="emit('pick', who === a.who ? '' : a.who)">
      <span class="ring">
        <span class="av" :class="[a.face.kind === 'brand' ? 'sq' : tone(a.face)]" :style="a.face.kind === 'brand' && a.face.color && !avatarOf(a.face) ? { background: a.face.color } : {}">
          <img v-if="avatarOf(a.face)" :src="avatarOf(a.face)" alt="" loading="lazy" /><template v-else>{{ [...nameOf(a.face)][0] ?? '' }}</template></span>
        <i v-if="a.starred" class="star" :title="t('fo.starred')" aria-hidden="true"><svg viewBox="0 0 24 24" width="11" height="11"><path d="M12 3.6l2.600 5.300 5.800.800-4.200 4.100 1 5.800-5.200-2.700-5.200 2.700 1-5.800-4.200-4.100 5.800-.800z" fill="currentColor" /></svg></i>
      </span>
      <small>{{ nameOf(a.face) }}</small>
      <span v-if="a.fresh" class="sr">{{ t('fo.fresh') }}</span>
    </button>
    <router-link to="/plaza/following/list" class="one all" data-testid="follow-strip-all">
      <span class="ring"><span class="av">{{ t('fo.strip_all') }}</span></span>
      <small>{{ count(total) }}</small>
    </router-link>
  </nav>
</template>

<style scoped>
.fst { display: flex; gap: 6px; overflow-x: auto; scrollbar-width: none; padding: 10px 8px 8px; margin: 0 -10px; background: var(--paper); }
.fst::-webkit-scrollbar { display: none; }
.one { position: relative; flex: none; width: 70px; display: grid; justify-items: center; gap: 5px; border: 0; background: none; padding: 0; cursor: pointer; color: var(--ink); font: inherit; text-decoration: none; }
.one.dim { opacity: .45; }
.ring { position: relative; width: 58px; height: 58px; border-radius: 50%; display: grid; place-items: center; border: 2px solid transparent; }
.fresh .ring { border-color: #e0a52b; }
.on .ring { border-color: var(--red); }
.av { width: 48px; height: 48px; border-radius: 50%; background: #c98b4a; color: #fff; display: grid; place-items: center; overflow: hidden; font-size: 20px; font-weight: 700; }
.av.sq { border-radius: 12px; background: var(--red); }
.av img { width: 100%; height: 100%; object-fit: cover; }
.av.t0 { background: #6f8f3a; } .av.t1 { background: #2f6ea3; } .av.t2 { background: #b4584a; }
.av.t3 { background: #8a6a2b; } .av.t4 { background: #5d6fa8; } .av.t5 { background: #3f8a7a; }
.star { position: absolute; inset-inline-end: -1px; bottom: -1px; width: 18px; height: 18px; border-radius: 50%; background: #fff; color: #d99a1f; display: grid; place-items: center; box-shadow: 0 1px 3px rgba(0, 0, 0, .2); }
.one small { max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 12px; color: #5c4638; }
.on small { color: var(--red); font-weight: 600; }
.all .ring { border: 1.5px dashed #d9c7ae; }
.all .av { background: none; color: var(--red); font-size: 13px; font-weight: 600; }
.sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
@media (min-width: 768px) {
  .fst { margin: 0; border-radius: 14px; padding: 12px 10px 10px; box-shadow: 0 3px 12px rgba(90, 40, 15, .06); }
}
</style>
