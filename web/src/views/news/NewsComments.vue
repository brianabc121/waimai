<script setup lang="ts">
// The comments of a news (docs/NEWS_DESIGN.md §5.4, 效果图 03): the editors'
// picks on top, then 热门 · 最新; answers one level deep, three shown and
// "展开 N 条回复". The desk answers as 河马新闻 with the official mark,
// which goes by the kind of writer, never by a name. A news read first says
// so; the writer sees their own waiting ("审核中，只有你看得到").
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { t } from '../../i18n'
import { avatarOf, communityError, type PostFace } from '../../posts'
import { deleteMyNewsComment, likeNewsComment, newsAgo, newsComments, newsError, newsReplies, type NewsComment, type NewsComments, type NewsView } from '../../news'
import OfficialBadge from '../im/OfficialBadge.vue'
import { note, reportIt, signedIn } from '../feed/feed'
import { personPath } from '../../plaza'

const props = defineProps<{ news: NewsView }>()
const emit = defineEmits<{ write: [reply?: NewsComment]; count: [n: number] }>()
const router = useRouter()
const sort = ref<'hot' | 'new'>('hot')
const page = ref<NewsComments | null>(null)
const items = ref<NewsComment[]>([])
const state = reactive({ busy: false, error: '' })

const mode = computed(() => page.value?.comment ?? props.news.comment)
const closedWord = computed(() => mode.value.mode === 'off' ? t('nw.c_off') : !mode.value.open ? t('nw.c_closed') : mode.value.mode === 'review' ? t('nw.c_review') : '')

async function load(reset: boolean) {
  state.busy = true; state.error = ''
  try {
    const p = await newsComments(props.news.id, sort.value, reset ? 0 : items.value.length)
    page.value = p
    items.value = reset ? p.items : [...items.value, ...p.items.filter(x => !items.value.some(y => y.id === x.id))]
    emit('count', p.count)
  } catch (e) { state.error = newsError(e) }
  state.busy = false
}
watch(sort, () => void load(true))
onMounted(() => void load(true))
defineExpose({ reload: () => load(true) })

const nameOf = (c: NewsComment) => c.author.name
const initial = (c: NewsComment) => [...nameOf(c)][0] ?? ''
const official = (c: NewsComment) => c.author.kind === 'editor'
const pic = (c: NewsComment) => c.author.kind === 'customer' ? avatarOf(c.author as PostFace) : ''
const authorTo = (c: NewsComment) => c.author.kind === 'customer' && c.author.handle ? personPath(c.author.handle) : ''

async function moreReplies(c: NewsComment) {
  try { c.replies = await newsReplies(c.id); c.reply_count = c.replies.length } catch (e) { note(newsError(e)) }
}
const liking = new Set<number>()
async function like(c: NewsComment) {
  if (!(await signedIn(router)) || liking.has(c.id)) return
  liking.add(c.id)
  const on = !c.liked
  c.liked = on; c.likes = Math.max(0, c.likes + (on ? 1 : -1))
  try { const r = await likeNewsComment(c.id, on); c.likes = r.likes; c.liked = r.liked } catch (e) {
    c.liked = !on; c.likes = Math.max(0, c.likes + (on ? -1 : 1)); note(communityError(e))
  }
  liking.delete(c.id)
}
async function remove(c: NewsComment) {
  if (!confirm(t('nw.c_delete_ask'))) return
  try { await deleteMyNewsComment(c.id); await load(true) } catch (e) { note(communityError(e)) }
}
const canReply = computed(() => mode.value.open && mode.value.mode !== 'off')
</script>

<template>
  <section id="comments" class="card nwc" data-testid="news-comments">
    <header class="nwc-head">
      <h2>{{ t('nw.c_title', { n: page?.count ?? news.comments }) }}</h2>
      <div class="nwc-seg" role="tablist">
        <button v-for="k in (['hot', 'new'] as const)" :key="k" type="button" role="tab" :class="{ on: sort === k }" :data-sort="k" @click="sort = k">{{ t('nw.c_' + k) }}</button>
      </div>
    </header>
    <p v-if="closedWord" class="nwc-mode" data-testid="news-comment-mode" :data-mode="mode.mode">{{ closedWord }}</p>
    <div v-if="state.error" class="banner bad small">{{ state.error }}</div>

    <!-- 编辑精选 -->
    <div v-if="page?.picked.length" class="nwc-picked" data-testid="news-picked">
      <b class="lbl">{{ t('nw.c_picked') }}</b>
      <template v-for="c in page.picked" :key="'p' + c.id">
        <div class="nwc-c picked" data-testid="news-comment" :data-id="c.id">
          <span class="av"><img v-small="40" v-if="pic(c)" :src="pic(c)" alt="" /><i v-else>{{ initial(c) }}</i></span>
          <div class="main"><div class="who">{{ nameOf(c) }}<i class="pk">{{ t('nw.c_pick') }}</i></div><p>{{ c.body }}</p></div>
        </div>
      </template>
    </div>

    <p v-if="page && !items.length && !closedWord" class="nwc-none">{{ t('nw.c_none') }}</p>
    <div v-for="c in items" :key="c.id" class="nwc-c" data-testid="news-comment" :data-id="c.id" :data-status="c.status">
      <span class="av" :class="{ off: official(c) }"><img v-small="40" v-if="pic(c)" :src="pic(c)" alt="" /><i v-else>{{ initial(c) }}</i></span>
      <div class="main">
        <div class="who"><router-link v-if="authorTo(c)" :to="authorTo(c)">{{ nameOf(c) }}</router-link><template v-else>{{ nameOf(c) }}</template>
          <OfficialBadge v-if="official(c)" /><i v-if="c.picked" class="pk">{{ t('nw.c_pick') }}</i></div>
        <p>{{ c.body }}</p>
        <div class="ops">
          <time>{{ newsAgo(c.at) }}</time>
          <em v-if="c.status !== 'published'" class="wait" data-testid="news-comment-pending">{{ t(c.status === 'folded' ? 'nw.st_folded' : 'nw.c_pending') }}</em>
          <button v-if="!c.mine && canReply" type="button" class="link" data-testid="news-reply" @click="emit('write', c)">{{ t('fd.reply') }}</button>
          <button v-if="c.mine" type="button" class="link" data-testid="news-comment-delete" @click="remove(c)">{{ t('nw.c_delete') }}</button>
          <button v-else-if="!official(c)" type="button" class="link" data-testid="news-comment-report" @click="reportIt(router, 'news_comment', c.id, '', c.author.handle)">{{ t('fd.report') }}</button>
          <button type="button" class="like" :class="{ on: c.liked }" data-testid="news-comment-like" @click="like(c)">
            <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linejoin="round"><path d="M7.5 10.5v9H4.5v-9zM7.5 10.5l4-7c1.4 0 2.3 1 2 2.4l-.8 3.6h5.6c1.2 0 2 1.1 1.7 2.3l-1.7 6.5c-.2.9-1 1.7-2 1.7H7.5" /></svg>{{ c.likes || '' }}</button>
        </div>
        <div v-if="c.replies?.length" class="answers">
          <div v-for="a in c.replies" :key="a.id" class="ans" data-testid="news-comment" :data-id="a.id" :data-status="a.status">
            <b class="who">{{ nameOf(a) }}</b><OfficialBadge v-if="official(a)" />
            <template v-if="a.reply_to"> {{ t('fd.reply_to') }} <b class="who">{{ a.reply_to }}</b></template>：{{ a.body }}
            <span class="ops">
              <time>{{ newsAgo(a.at) }}</time>
              <em v-if="a.status !== 'published'" class="wait">{{ t(a.status === 'folded' ? 'nw.st_folded' : 'nw.c_pending') }}</em>
              <button v-if="!a.mine && canReply" type="button" class="link" @click="emit('write', a)">{{ t('fd.reply') }}</button>
              <button v-if="a.mine" type="button" class="link" @click="remove(a)">{{ t('nw.c_delete') }}</button>
              <button v-else-if="!official(a)" type="button" class="link" @click="reportIt(router, 'news_comment', a.id, '', a.author.handle)">{{ t('fd.report') }}</button>
            </span>
          </div>
          <button v-if="(c.reply_count ?? 0) > c.replies.length" type="button" class="link more" data-testid="news-replies-more" @click="moreReplies(c)">{{ t('nw.c_replies', { n: (c.reply_count ?? 0) - c.replies.length }) }}</button>
        </div>
      </div>
    </div>
    <button v-if="page?.more" type="button" class="btn small more-c" :disabled="state.busy" @click="load(false)">{{ t('nw.c_more') }}</button>
  </section>
</template>

<style scoped>
.nwc { display: grid; gap: 10px; }
.nwc-head { display: flex; align-items: center; justify-content: space-between; gap: 10px; }
.nwc-head h2 { margin: 0; font-size: 16px; }
.nwc-seg { display: flex; background: #efe3d0; border-radius: 10px; padding: 3px; }
.nwc-seg button { border: 0; background: none; min-height: 0; font-size: 13px; padding: 3px 12px; border-radius: 8px; color: #6f5a4b; cursor: pointer; }
.nwc-seg button.on { background: #fff; color: var(--red); font-weight: 700; }
.nwc-mode { margin: 0; font-size: 13px; color: #8a6d4f; padding: 7px 10px; border-radius: 10px; background: rgba(251, 231, 179, .45); border: 1px dashed #e7c98e; }
.nwc-none { color: var(--muted); font-size: 13px; text-align: center; padding: 10px 0; margin: 0; }
.nwc-picked { display: grid; gap: 8px; padding: 10px; border-radius: 10px; background: #fff7e8; border: 1px solid #f0dcb8; }
.nwc-picked .lbl { color: #a06a00; font-size: 13px; }
.nwc-c { display: grid; grid-template-columns: 34px minmax(0, 1fr); gap: 10px; }
.nwc-c + .nwc-c { border-top: 1px solid var(--line); padding-top: 10px; }
.nwc-picked .nwc-c + .nwc-c { border-top: 0; padding-top: 0; }
.av { width: 34px; height: 34px; border-radius: 50%; background: #e9d8c2; color: #6f5a4b; display: grid; place-items: center; overflow: hidden; font-weight: 700; }
.av.off { background: var(--red); color: #fff; }
.av img { width: 100%; height: 100%; object-fit: cover; }
.av i { font-style: normal; }
.main { min-width: 0; display: grid; gap: 4px; }
.who { font-size: 13px; color: #6f5a4b; display: flex; align-items: center; gap: 5px; flex-wrap: wrap; }
.who a { color: inherit; }
.main p { margin: 0; font-size: 15px; line-height: 1.6; white-space: pre-wrap; overflow-wrap: anywhere; }
.pk { font-style: normal; font-size: 11px; color: #a06a00; background: #fbe7b3; border-radius: 4px; padding: 0 5px; }
.ops { display: flex; align-items: center; gap: 12px; font-size: 12px; color: var(--muted); flex-wrap: wrap; }
.ops .link { border: 0; background: none; padding: 0; min-height: 0; color: var(--muted); font-size: 12px; cursor: pointer; }
.ops .wait { font-style: normal; color: #a06a00; }
.like { margin-inline-start: auto; border: 0; background: none; color: var(--muted); display: inline-flex; align-items: center; gap: 3px; font-size: 12px; cursor: pointer; padding: 0; }
.like.on { color: var(--red); }
.answers { display: grid; gap: 6px; background: #f8f0e4; border-radius: 8px; padding: 8px 10px; font-size: 14px; line-height: 1.6; }
.ans .who { display: inline; font-weight: 600; color: #6f5a4b; }
.ans .ops { display: inline-flex; margin-inline-start: 8px; }
.answers .more { border: 0; background: none; color: var(--red); font-size: 13px; text-align: start; padding: 0; cursor: pointer; }
.more-c { justify-self: center; }
</style>
