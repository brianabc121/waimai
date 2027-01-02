<script setup lang="ts">
// The "动态" tab of the store page (docs/FEED_PLAZA_DESIGN.md §6): the
// brand's posts, newest first with the pinned one on top. A product card
// opens the product right here; an offer opens the store's offers. Above
// them, "近期活动": the brand's own meetups to come (docs/MEETUP_DESIGN.md §9),
// and the brand's numbers: 粉丝 · 动态 · 获赞 (docs/FOLLOW_DESIGN.md GS50).
import { onMounted, reactive } from 'vue'
import { useRouter } from 'vue-router'
import { cardLink, type CardView } from '../../cards'
import { count } from '../../follows'
import { t } from '../../i18n'
import type { MeetupCard } from '../../meetups'
import { communityError, feedSeen, storeFeed, type FeedPost } from '../../posts'
import MeetupItem from '../meetups/MeetupItem.vue'
import FeedDialogs from './FeedDialogs.vue'
import PostItem from './PostItem.vue'

const props = defineProps<{ slug: string; latest?: string | null }>()
const emit = defineEmits<{ item: [id: number]; promos: [] }>()
const router = useRouter()

const state = reactive<{ posts: FeedPost[]; meetups: MeetupCard[]; more: boolean; busy: boolean; error: string; numbers: { followers: number; posts: number; likes: number } | null }>({ posts: [], meetups: [], more: false, busy: true, error: '', numbers: null })
async function load(reset: boolean) {
  state.busy = true; state.error = ''
  try {
    const p = await storeFeed(props.slug, reset ? 0 : state.posts.length)
    state.posts = reset ? p.posts : [...state.posts, ...p.posts]
    if (reset) { state.meetups = p.meetups ?? []; state.numbers = p.numbers ?? null }
    state.more = p.more
  } catch (e) { state.error = communityError(e) }
  state.busy = false
}
onMounted(() => {
  void load(true)
  feedSeen(props.slug, props.latest)
})

function card(v: CardView) {
  if (v.slug === props.slug && v.k === 'item') { emit('item', v.id); return }
  if (v.slug === props.slug && v.k === 'promo') { emit('promos'); return }
  const to = cardLink(v)
  if (to) void router.push(to)
}
const open = (p: FeedPost) => router.push(`/p/${p.id}?from=store`)
</script>

<template>
  <div class="sfeed" data-testid="store-feed">
    <div v-if="state.error" class="banner bad" style="margin:12px 16px">{{ state.error }}</div>
    <p v-if="state.numbers" class="nums" data-testid="store-feed-numbers">
      <span><b data-testid="store-fans">{{ count(state.numbers.followers) }}</b>{{ t('fo.n_fans') }}</span>
      <span><b>{{ count(state.numbers.posts) }}</b>{{ t('fo.n_posts') }}</span>
      <span><b>{{ count(state.numbers.likes) }}</b>{{ t('fo.n_likes') }}</span>
    </p>
    <section v-if="state.meetups.length" class="meets" data-testid="store-feed-meetups">
      <h3>{{ t('hz.store_soon') }}</h3>
      <div class="strip"><MeetupItem v-for="m in state.meetups" :key="m.id" :m="m" class="one" /></div>
    </section>
    <p v-if="!state.error && !state.busy && !state.posts.length && !state.meetups.length" class="muted none">{{ t('fd.none') }}</p>
    <PostItem v-for="p in state.posts" :key="p.id" :post="p" :slug="slug" src="store" @card="card" @open="open(p)" />
    <div v-if="state.more" class="section"><button class="btn block" :disabled="state.busy" data-testid="feed-more" @click="load(false)">{{ t('fd.more') }}</button></div>
    <FeedDialogs />
  </div>
</template>

<style scoped>
.sfeed { background: var(--paper, #fff); padding-bottom: 16px; }
.none { text-align: center; padding: 36px 0; margin: 0; }
.nums { display: flex; gap: 22px; margin: 0; padding: 12px 16px; border-bottom: 1px solid var(--line, #eee2d0); color: var(--muted, #8a7667); font-size: 13px; }
.nums span { display: inline-flex; align-items: baseline; gap: 4px; }
.nums b { color: var(--ink, #2b1d14); font-size: 16px; }
.section { padding: 12px 16px; }
.meets { padding: 12px 16px 4px; border-bottom: 1px solid var(--line, #eee2d0); }
.meets h3 { margin: 0 0 8px; font-size: 15px; }
.strip { display: grid; grid-auto-flow: column; grid-auto-columns: minmax(260px, 86%); gap: 10px; overflow-x: auto; padding-bottom: 8px; scroll-snap-type: x mandatory; }
.strip .one { scroll-snap-align: start; }
@media (min-width: 1024px) { .strip { grid-auto-columns: minmax(280px, 48%); } }
@media (min-width: 1024px) { .sfeed { max-width: 640px; } }
/* as wide as the store's page (docs/PAGE_WIDTH.md): the posts beside each other, not one narrow column */
@media (min-width: 1280px) {
  .sfeed { max-width: none; display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); align-items: start; column-gap: 12px; }
  .sfeed > .nums, .sfeed > .meets, .sfeed > .none, .sfeed > .section, .sfeed > .banner { grid-column: 1 / -1; }
  .strip { grid-auto-columns: minmax(280px, 32%); }
}
@media (min-width: 1600px) { .sfeed { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
</style>
