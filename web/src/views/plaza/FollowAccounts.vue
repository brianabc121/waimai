<script setup lang="ts">
// Accounts in a column, each with its follow button: those suggested (with
// why, and "不感兴趣") and those a search found (docs/FOLLOW_DESIGN.md GS47,
// GS57, GS58). A line leads to the person's page or the store.
import { pick, t } from '../../i18n'
import { count, type FollowRow, type FollowSource, type FollowState, type SuggestWhy } from '../../follows'
import { personPath } from '../../plaza'
import { avatarOf, type PostFace } from '../../posts'
import { storePath } from '../../site'
import LevelBadge from '../../level/LevelBadge.vue'
import { lvRing } from '../../level/look'
import MerchantBadge from '../im/MerchantBadge.vue'
import OpsBadge from '../ops/OpsBadge.vue'
import FollowButton from './FollowButton.vue'

type Row = FollowRow & { why?: SuggestWhy }
// compact: in a narrow column (beside the list on a computer): no badges, the name on two lines
defineProps<{ rows: Row[]; source: FollowSource; skippable?: boolean; compact?: boolean }>()
const emit = defineEmits<{ skip: [row: Row] }>()
const nameOf = (f: PostFace) => f.kind === 'brand' ? pick(f.name, f.name_en || f.name) : f.name
const tone = (f: PostFace) => 't' + [...f.name].reduce((n, c) => n + c.charCodeAt(0), 0) % 6
const to = (f: PostFace) => f.kind === 'brand' ? (f.slug ? storePath(f.slug) : '') : f.handle ? personPath(f.handle) : ''
const idOf = (f: PostFace) => (f.kind === 'brand' ? f.slug : f.handle) ?? ''
const sub = (r: Row) => r.why ? t('fo.sg.w.' + r.why) : r.face.kind === 'customer' && r.bio ? r.bio : t('fo.fans_n', { n: count(r.followers) })
function changed(r: Row, st: FollowState) { r.followed = st.followed; r.followers = st.followers }
</script>

<template>
  <div class="accs" :class="{ compact }">
    <div v-for="r in rows" :key="r.face.kind + idOf(r.face)" class="row" data-testid="account-row" :data-id="idOf(r.face)" :data-kind="r.face.kind" :data-why="r.why">
      <component :is="to(r.face) ? 'router-link' : 'span'" :to="to(r.face)" class="who">
        <span class="av" :class="[r.face.kind === 'brand' ? 'sq' : tone(r.face)]" :style="[r.face.kind === 'brand' && r.face.color && !avatarOf(r.face) ? { background: r.face.color } : {}, r.face.kind === 'customer' ? lvRing(r.face.lv) : {}]">
          <img v-if="avatarOf(r.face)" :src="avatarOf(r.face)" alt="" loading="lazy" /><template v-else>{{ [...nameOf(r.face)][0] ?? '' }}</template></span>
        <span class="nm"><b><span>{{ nameOf(r.face) }}</span><template v-if="!compact"><MerchantBadge v-if="r.face.kind === 'brand'" /><LevelBadge v-else :lv="r.face.lv" /></template><OpsBadge :tag="r.face.ops" /></b>
          <small>{{ sub(r) }}</small></span>
      </component>
      <FollowButton v-if="r.can" :kind="r.face.kind === 'brand' ? 'store' : 'person'" :id="idOf(r.face)" :name="nameOf(r.face)" :followed="r.followed" :follows-me="r.follows_me"
        :closed="r.can === 'closed'" :source="source" @change="st => changed(r, st)" />
      <button v-if="skippable && !r.followed" type="button" class="skip" :aria-label="t('fo.sg.skip')" :title="t('fo.sg.skip')" data-testid="account-skip" @click="emit('skip', r)">
        <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" aria-hidden="true"><path d="M6 6l12 12M18 6 6 18" /></svg></button>
    </div>
  </div>
</template>

<style scoped>
.row { display: flex; align-items: center; gap: 8px; padding: 10px 0; border-bottom: 1px solid var(--line, #efe6d8); min-width: 0; }
.row:last-child { border-bottom: 0; }
.who { flex: 1 1 auto; min-width: 0; display: flex; align-items: center; gap: 10px; color: var(--ink, #2b211a); text-decoration: none; }
.av { flex: none; width: 44px; height: 44px; border-radius: 50%; background: #c98b4a; color: #fff; display: grid; place-items: center; overflow: hidden; font-size: 18px; font-weight: 700; }
.av.sq { border-radius: 11px; background: var(--red, #a02c20); }
.av img { width: 100%; height: 100%; object-fit: cover; }
.av.t0 { background: #6f8f3a; } .av.t1 { background: #2f6ea3; } .av.t2 { background: #b4584a; }
.av.t3 { background: #8a6a2b; } .av.t4 { background: #5d6fa8; } .av.t5 { background: #3f8a7a; }
.nm { min-width: 0; display: grid; gap: 2px; }
.nm b { display: flex; align-items: center; gap: 5px; min-width: 0; font-size: 14.5px; font-weight: 600; }
.nm b > span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.nm small { color: var(--muted, #8a7a6a); font-size: 12.5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.skip { flex: none; width: 30px; height: 30px; display: grid; place-items: center; border: 0; background: none; color: #b3a595; border-radius: 50%; cursor: pointer; padding: 0; }
.skip:hover { background: #f4ede3; color: #7a6a5a; }
.compact .row { gap: 6px; }
.compact .av { width: 38px; height: 38px; font-size: 16px; }
.compact .who { gap: 8px; }
.compact .nm b > span { white-space: normal; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; line-height: 1.3; overflow-wrap: anywhere; }
.compact .skip { width: 24px; height: 24px; }
</style>
