<script setup lang="ts">
// The "动态" tab of the store page (docs/FEED_PLAZA_DESIGN.md §6): the
// brand's posts, newest first with the pinned one on top. A product card
// opens the product right here; an offer opens the store's offers.
import { onMounted, reactive } from 'vue'
import { useRouter } from 'vue-router'
import { cardLink, type CardView } from '../../cards'
import { t } from '../../i18n'
import { communityError, feedSeen, storeFeed, type FeedPost } from '../../posts'
import FeedDialogs from './FeedDialogs.vue'
import PostItem from './PostItem.vue'

const props = defineProps<{ slug: string; latest?: string | null }>()
const emit = defineEmits<{ item: [id: number]; promos: [] }>()
const router = useRouter()

const state = reactive<{ posts: FeedPost[]; more: boolean; busy: boolean; error: string }>({ posts: [], more: false, busy: true, error: '' })
async function load(reset: boolean) {
  state.busy = true; state.error = ''
  try {
    const p = await storeFeed(props.slug, reset ? 0 : state.posts.length)
    state.posts = reset ? p.posts : [...state.posts, ...p.posts]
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
    <p v-else-if="!state.busy && !state.posts.length" class="muted none">{{ t('fd.none') }}</p>
    <PostItem v-for="p in state.posts" :key="p.id" :post="p" :slug="slug" src="store" @card="card" @open="open(p)" />
    <div v-if="state.more" class="section"><button class="btn block" :disabled="state.busy" data-testid="feed-more" @click="load(false)">{{ t('fd.more') }}</button></div>
    <FeedDialogs />
  </div>
</template>

<style scoped>
.sfeed { background: var(--paper, #fff); padding-bottom: 16px; }
.none { text-align: center; padding: 36px 0; margin: 0; }
.section { padding: 12px 16px; }
@media (min-width: 1024px) { .sfeed { max-width: 640px; } }
</style>
