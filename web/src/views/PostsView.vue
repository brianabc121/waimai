<script setup lang="ts">
// "店铺动态" in the back office (docs/FEED_PLAZA_DESIGN.md §5): the store's
// posts with this week's numbers, writing and editing one, pinning, and a
// drawer with each post's comments, where the store answers in its brand's
// name, folds a comment or reports it. A store cannot delete a customer's
// comment. A post the platform took down shows why, with an appeal. A post
// in the plaza shows its heat, how far it is read and what each city saw of
// it, and what the platform decided about its reach, with an appeal too
// (docs/PLAZA_HEAT_DESIGN.md §8). The last tab, "粉丝", is who follows the
// store (docs/FOLLOW_DESIGN.md §14, StoreFans.vue): its dot says some came
// since the list was read, the week's numbers how many came and went, and a
// post's line how many saw it on the page "关注".
import { computed, defineAsyncComponent, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { intlTag, t } from '../i18n'
import { money } from '../moneyFmt'
import { currentRole, session } from '../session'
import { clearBadge } from '../badges'
import { postsNew } from '../officeNav'
import { brandsHere, multiBrand, useBrandPick } from '../brands'
import { appealStore, communityError, deletePost, deleteStoreComment, foldComment, pinPost, reachWords, REPORT_REASONS, reportComment, seenComments,
  storeComments, storePosts, storeReply, type FeedPost, type PostAction, type PostComment, type StorePostList } from '../posts'
import BrandSeg from './brands/BrandSeg.vue'
import PostCompose from './feed/PostCompose.vue'
import '../officeStrings'
import { adopt, clear, job, roomOf } from '../video/send'
import { wayText } from '../video/strings'
import VideoCard from '../video/VideoCard.vue'
import '../groupHome' // 群专享 (docs/PROFILE_MOMENTS_DESIGN.md §7.4)
import '../storeFans'
const StoreFans = defineAsyncComponent(() => import('./feed/StoreFans.vue'))

const bid = session.branchId!
const brands = computed(() => brandsHere().filter(b => b.active))
const { pick: brand } = useBrandPick('posts', brandsHere, true)
const filters = ['all', 'published', 'scheduled', 'held', 'removed'] as const
const filter = ref<typeof filters[number]>('all')
// the list of posts, or who follows the store (?tab=fans)
const view = ref<'posts' | 'fans'>('posts')
const newFans = ref(0)
const data = ref<StorePostList | null>(null)
const error = ref(''), note = ref(''), busy = ref(false)

async function load(more = false) {
  error.value = ''
  try {
    const r = await storePosts(bid, filter.value, more ? data.value?.posts.length ?? 0 : 0, brand.value)
    data.value = more && data.value ? { ...r, posts: [...data.value.posts, ...r.posts] } : r
    if (view.value !== 'fans') newFans.value = r.fans?.new ?? 0
  } catch (e) { error.value = communityError(e) }
}
// ---- a video on its way (docs/PLAZA_VIDEO_DESIGN.md §6): its card stands
// over the list once the post is written, and one half sent before the
// browser was closed goes on from here ----
const videoBase = `/merchant/branches/${bid}`
const videoHere = computed(() => !!job.step && job.used && job.base === videoBase)
const unwritten = ref(false) // one half sent whose post is not written yet
async function lookForVideo() {
  if (job.step) { unwritten.value = !job.used && job.base === videoBase; return }
  const room = await roomOf(videoBase).catch(() => null)
  if (!room || job.step) return
  // deleted meanwhile, in the editor or on another computer: the bar over the list goes too (review d70f746 F02-5)
  if (!room.open) { unwritten.value = false; return }
  if (room.open.post) void adopt(videoBase, room); else unwritten.value = true
}
watch(() => job.step, (now, was) => {
  if (job.used && now !== was && ['sent', 'ready', 'failed'].includes(now)) void load()
  if (now === 'ready' && job.used && !compose.value) { say(job.way?.held ? t('vdo.held') : t('vdo.p.out')); clear() }
})
const wayOf = (p: FeedPost) => p.media.find(m => m.way)?.way

const newComments = ref(0)
const route = useRoute(), router = useRouter()
// closed, the address asks for the writing no more: pressed again, the bar at
// the bottom went to the same address and nothing opened (review d70f746 F22-31)
function unasked() { if (route.query.video) void router.replace({ query: { ...route.query, video: undefined } }) }
function show(v: 'posts' | 'fans') {
  view.value = v
  if (v === 'fans') newFans.value = 0
  void router.replace({ query: { ...route.query, tab: v === 'fans' ? 'fans' : undefined } })
}
watch(() => route.query.video, v => { if (v && job.step && !job.used) compose.value ??= { post: null } })
// the helper can send someone who is already on the page to its other tab
watch(() => route.query.tab, v => { view.value = v === 'fans' ? 'fans' : 'posts' })
onMounted(async () => {
  if (route.query.tab === 'fans') view.value = 'fans'
  if (route.query.video && job.step && !job.used) compose.value = { post: null }
  void lookForVideo()
  // from a fans' group's desk (docs/PROFILE_MOMENTS_DESIGN.md §9): ?group= writes to it, ?comments= opens a post's comments
  const g = Number(route.query.group)
  if (g > 0) compose.value = { post: null, group: g }
  await load()
  newComments.value = data.value?.new_comments ?? 0
  if (newComments.value) clearBadge('comments', postsNew, seenComments(bid))
  const c = Number(route.query.comments)
  const p = c > 0 ? data.value?.posts.find(x => x.id === c) ?? (window.history.state?.post?.id === c ? window.history.state.post as FeedPost : null) : null
  if (p) void openComments(p)
})
watch([filter, brand], () => load())

// ---- writing ----
const compose = ref<{ post: FeedPost | null; group?: number } | null>(null)
function say(msg: string) {
  note.value = msg
  setTimeout(() => { note.value = '' }, 4000)
}
function done(msg: string) {
  compose.value = null; unwritten.value = false
  unasked()
  say(msg)
  void load()
}
function closed() { compose.value = null; unasked(); void lookForVideo() }

// ---- a row ----
const brandName = (p: FeedPost) => brands.value.find(b => b.id === p.brand_id)?.name ?? p.author.name
const when = (at: string) => new Date(at).toLocaleString(intlTag(), { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })
const thumb = (p: FeedPost) => p.media[0]?.t === 'video' ? p.media[0].poster ?? '' : p.media[0]?.url ?? ''
const stCls: Record<string, string> = { published: 'ok', scheduled: 'info', checking: 'warn', pending: 'warn', preparing: 'info', folded: 'warn', removed: 'bad' }
function stText(p: FeedPost) {
  return p.status === 'scheduled' ? t('ps.st.scheduled', { day: when(p.at) }) : t('ps.st.' + p.status)
}
async function run(f: () => Promise<unknown>) {
  busy.value = true; error.value = ''
  try { await f(); await load() } catch (e) { error.value = communityError(e) }
  busy.value = false
}
const pin = (p: FeedPost) => run(() => pinPost(bid, p.id, !p.pinned))
const remove = (p: FeedPost) => { if (confirm(t('ps.delete_confirm'))) void run(() => deletePost(bid, p.id)) }

// ---- an appeal: against a post taken down, or (heat) against what the platform decided about its reach ----
const appeal = reactive({ id: 0, text: '', heat: false })
async function sendAppeal(p: FeedPost) {
  const a = appeal.heat ? p.heat_action : p.action
  if (!a || !appeal.text.trim()) return
  await run(() => appealStore(bid, a.id, appeal.text.trim()))
  if (!error.value) { appeal.id = 0; appeal.text = ''; note.value = t('ps.appeal_sent') }
}
const canAppeal = (a?: PostAction) => !!a && !a.appeal && !!a.appeal_until && new Date(a.appeal_until).getTime() > Date.now()

// ---- how far a post is read, and what each city saw of it ----
const cityOpen = ref(0)
// "按来源看": the post whose table is open
const srcOpen = ref(0)
function reachOf(p: FeedPost) {
  const r = p.reach!
  const far = r.cities.filter(c => c.now)
  return reachWords({ tier: r.tier, next: r.next, next_people: r.next_people, home: r.cities.find(c => c.home)?.name, cities: far.slice(0, 3).map(c => c.name), city_n: r.city_n,
    all: r.all, world: r.world, pick: r.pick, stay: r.stay, back: r.back })
}

// ---- the comments drawer ----
const drawer = ref<FeedPost | null>(null)
const comments = ref<PostComment[] | null>(null)
const reply = reactive({ to: null as PostComment | null, body: '', busy: false, error: '' })
const rep = reactive({ id: 0, reason: '', note: '' })
async function openComments(p: FeedPost) {
  drawer.value = p; comments.value = null
  Object.assign(reply, { to: null, body: '', error: '' })
  await readComments()
}
async function readComments() {
  if (!drawer.value) return
  try { comments.value = (await storeComments(bid, drawer.value.id)).comments } catch (e) { reply.error = communityError(e) }
}
const tops = computed(() => (comments.value ?? []).filter(c => !c.parent_id))
const answersOf = (c: PostComment) => (comments.value ?? []).filter(x => x.parent_id === c.id)
const answered = (c: PostComment) => answersOf(c).some(x => x.author.kind === 'brand')
async function sendReply() {
  const p = drawer.value
  if (!p || !reply.body.trim() || reply.busy) return
  reply.busy = true; reply.error = ''
  try {
    await storeReply(bid, p.id, reply.body.trim(), reply.to?.id ?? 0)
    reply.body = ''; reply.to = null
    await readComments()
    void load()
  } catch (e) { reply.error = communityError(e) } finally { reply.busy = false }
}
async function act(f: () => Promise<unknown>) {
  reply.error = ''
  try { await f(); await readComments() } catch (e) { reply.error = communityError(e) }
}
const fold = (c: PostComment) => act(() => foldComment(bid, c.id, !c.folded))
const dropMine = (c: PostComment) => { if (confirm(t('fd.delete_confirm'))) void act(() => deleteStoreComment(bid, c.id)) }
async function sendReport() {
  if (!rep.id || !rep.reason) return
  await act(() => reportComment(bid, rep.id, rep.reason, rep.note.trim()))
  if (!reply.error) { rep.id = 0; rep.reason = ''; rep.note = ''; note.value = t('fd.report_done_store') }
}
const replyAs = computed(() => drawer.value ? brandName(drawer.value) : '')
const drawerCount = computed(() => comments.value ? comments.value.length : drawer.value?.comment_count ?? 0)
// "比上周 +20%"
// nothing last week: no percent to give, a dash (review 5b80f72 F04-17; the
// cards show it only when last week had some)
function vs(a: number, b: number) {
  if (!b) return t('ps.vs_last', { d: a ? '—' : '0%' })
  const d = Math.round((a - b) * 100 / b)
  return t('ps.vs_last', { d: (d > 0 ? '+' : '') + d + '%' })
}
const cur = computed(() => currentRole()?.currency || 'PHP')
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="posts-page">
    <div class="ox-head">
      <div><h1>{{ t('ps.nav') }}</h1><p class="ox-sub">{{ t('ps.intro') }}</p></div>
      <div class="ox-acts">
        <BrandSeg v-if="multiBrand() && !compose" v-model="brand" :brands="brands" all />
        <button data-help="post-new" v-if="!compose" class="btn primary" data-testid="post-new" @click="compose = { post: null }">＋ {{ t('ps.new') }}</button>
      </div>
    </div>
    <div v-if="note" class="banner ok" data-testid="posts-note">{{ note }}</div>
    <div v-if="error" class="banner bad" data-testid="posts-error">{{ error }}</div>

    <template v-if="compose">
      <h2 class="ps-h2">{{ compose.post ? t('ps.edit') : t('ps.new') }}</h2>
      <PostCompose :bid="bid" :brands="brands" :brand="brand" :post="compose.post" :group="compose.group" :ai-write="!!data?.ai_write" :reach="data?.reach" :fans="data?.fans?.followers ?? 0" @done="done" @cancel="closed" />
    </template>

    <template v-else>
      <div class="ox-tabs" role="tablist">
        <button type="button" :class="{ on: view === 'posts' }" data-testid="posts-posts-tab" @click="show('posts')">{{ t('fo.sm.tab_posts') }}</button>
        <button type="button" class="fans-tab" :class="{ on: view === 'fans' }" data-testid="posts-fans-tab" data-help="posts-fans" @click="show('fans')">{{ t('fo.sm.tab') }}
          <i v-if="newFans" class="dot" :title="t('fo.sm.new_n', { n: newFans })" data-testid="posts-fans-dot">{{ newFans > 99 ? '99+' : newFans }}</i></button>
      </div>
      <VideoCard v-if="videoHere" test-url="/merchant/video-test" @another="clear()" @dropped="load()" />
      <div v-else-if="unwritten" class="banner warn row between" data-testid="posts-unwritten"><span>{{ t('ps.unwritten') }}</span>
        <button type="button" class="btn small" @click="compose = { post: null }">{{ t('ps.unwritten_go') }}</button></div>
      <div v-if="data && view === 'posts'" class="ox-stats" data-testid="posts-week" :title="t('ps.stats_hint')">
        <div class="ox-stat"><span class="l">{{ t('ps.w_posts') }}</span><span class="v">{{ data.week.posts }}</span>
          <small class="muted">{{ t('ps.w_last', { n: data.last_week.posts }) }}</small></div>
        <div class="ox-stat"><span class="l">{{ t('ps.w_views') }}</span><span class="v" data-testid="posts-week-views">{{ data.week.views }}</span>
          <small v-if="data.last_week.views" class="muted">{{ vs(data.week.views, data.last_week.views) }}</small></div>
        <div class="ox-stat"><span class="l">{{ t('ps.w_orders') }}</span><span class="v" data-testid="posts-week-orders">{{ data.week.orders }}</span>
          <small class="muted"><template v-if="data.week.amount">{{ money(data.week.amount, cur) }}</template><template v-if="data.last_week.orders"> · {{ vs(data.week.orders, data.last_week.orders) }}</template></small></div>
        <div class="ox-stat"><span class="l">{{ t('ps.w_likes') }}</span><span class="v">{{ data.week.likes }}</span>
          <small class="muted" v-if="data.last_week.likes">{{ vs(data.week.likes, data.last_week.likes) }}</small></div>
        <div class="ox-stat"><span class="l">{{ t('ps.w_comments') }}</span><span class="v">{{ data.week.comments }}</span>
          <small v-if="newComments" class="new" data-testid="posts-new-comments">{{ t('ps.new_comments', { n: newComments }) }}</small></div>
        <div class="ox-stat"><span class="l">{{ t('fo.sm.w_fans') }}</span><span class="v" data-testid="posts-week-fans">{{ data.week.fans ?? 0 }}</span>
          <small class="muted">{{ t('fo.sm.w_gone', { n: data.week.fans_gone ?? 0 }) }}<template v-if="data.last_week.fans"> · {{ vs(data.week.fans ?? 0, data.last_week.fans) }}</template></small></div>
      </div>

      <div v-if="view === 'posts'" class="ox-chips" role="tablist" data-testid="posts-filters">
        <button v-for="x in filters" :key="x" type="button" :class="{ on: filter === x }" :data-filter="x" @click="filter = x">{{ t('ps.f.' + x) }}</button>
      </div>

      <StoreFans v-if="view === 'fans'" :bid="bid" :brand="brand" @seen="newFans = 0" />
      <section v-else class="ox-panel">
        <div v-if="data && !data.posts.length" class="ox-empty" data-testid="posts-empty">{{ t('ps.empty') }}</div>
        <div v-for="p in data?.posts ?? []" :key="p.id" class="prow" :class="{ gone: p.status === 'removed' }" data-testid="store-post" :data-id="p.id" :data-status="p.status">
          <span class="th"><img v-small="100" v-if="thumb(p)" :src="thumb(p)" alt="" loading="lazy" /><i v-else>{{ [...(p.body || '·')][0] }}</i></span>
          <div class="main">
            <div class="txt">{{ p.body || '—' }}</div>
            <div class="sub">
              <span class="ox-pill" :class="stCls[p.status]" data-testid="post-status">{{ stText(p) }}</span>
              <span v-if="p.plaza && p.status !== 'removed' && p.audience !== 'groups'" class="ox-pill plain" :class="{ info: p.plaza === 'in', warn: p.plaza === 'held' }" data-testid="post-plaza" :data-plaza="p.plaza">{{ t('ps.pz.' + p.plaza) }}</span>
              <span v-if="p.pinned" class="ox-tag gold">{{ t('fd.pinned') }}</span>
              <span v-if="p.audience === 'groups'" class="ox-tag gold" data-testid="post-groups">{{ t('gh.to_groups_tag') }} · {{ (p.groups ?? []).map(g => g.name).join('、') }}</span>
              <span v-if="multiBrand()" class="ox-tag">{{ brandName(p) }}</span>
              <span v-if="p.status !== 'scheduled'" class="muted small">{{ when(p.at) }}</span>
              <span class="muted small">♡ {{ p.likes }} · {{ t('fd.comment') }} {{ p.comment_count }}</span>
            </div>
            <div v-if="wayOf(p)" class="reach way" :class="{ stay: wayOf(p)!.state === 'failed' }" data-testid="post-way" :data-state="wayOf(p)!.state">
              <span>{{ wayText(wayOf(p)!) }}</span></div>
            <div v-else-if="p.status === 'pending' && p.media[0]?.video" class="reach way" data-testid="post-way" data-state="held">{{ t('vdo.held') }}</div>
            <div v-if="p.stats && p.status !== 'preparing' && p.status !== 'scheduled' && p.status !== 'removed'" class="nums" data-testid="post-stats" :data-views="p.stats.views" :data-orders="p.stats.orders">
              <b v-if="p.plaza === 'in' && p.status === 'published'" class="heat" :title="t('ps.heat_tip')" data-testid="post-heat" :data-heat="p.heat ?? 0">🔥 {{ t('ps.heat', { n: p.heat ?? 0 }) }}</b>
              <span>{{ t('ps.stats', { views: p.stats.views, opens: p.stats.opens, enters: p.stats.enters }) }}</span>
              <span v-if="p.stats.follow_views" data-testid="post-follow-views" :data-n="p.stats.follow_views">{{ t('fo.sm.p_views', { n: p.stats.follow_views }) }}</span>
              <b v-if="p.stats.orders" class="got">{{ t('ps.stats_orders', { n: p.stats.orders, amount: money(p.stats.amount, cur) }) }}</b>
              <button v-if="p.stats.by_src?.length" type="button" class="link" data-testid="post-sources-open" @click="srcOpen = srcOpen === p.id ? 0 : p.id">{{ t('ps.sr_open') }} {{ srcOpen === p.id ? '▴' : '▾' }}</button>
            </div>
            <table v-if="p.stats?.by_src?.length && srcOpen === p.id" class="cities" data-testid="post-sources">
              <thead><tr><th>{{ t('ps.sr_src') }}</th><th>{{ t('ps.rc_views') }}</th><th>{{ t('ps.rc_opens') }}</th><th>{{ t('ps.rc_enters') }}</th><th>{{ t('ps.sr_orders') }}</th></tr></thead>
              <tbody>
                <tr v-for="x in p.stats.by_src" :key="x.src" :data-src="x.src" :data-views="x.views" :data-opens="x.opens" :data-enters="x.enters" :data-orders="x.orders">
                  <td>{{ t('ps.sr.' + x.src) }}</td><td>{{ x.views }}</td><td>{{ x.opens }}</td><td>{{ x.enters }}</td><td>{{ x.orders }}</td>
                </tr>
              </tbody>
              <tfoot><tr><td colspan="5" class="muted">{{ t('ps.sr_hint') }}</td></tr></tfoot>
            </table>
            <div v-if="p.reach && p.status === 'published'" class="reach" data-testid="post-reach" :data-tier="p.reach.tier" :data-cities="p.reach.city_n" :data-stay="p.reach.stay || undefined">
              <span :class="{ far: p.reach.city_n > 0 || p.reach.all }">{{ reachOf(p).where }}</span>
              <span v-if="reachOf(p).note" class="rn" :class="{ stay: !!p.reach.stay }">{{ reachOf(p).note }}</span>
              <button v-if="p.reach.cities.length > 1" type="button" class="link" data-testid="post-cities-open" @click="cityOpen = cityOpen === p.id ? 0 : p.id">{{ t('ps.rc_cities') }} {{ cityOpen === p.id ? '▴' : '▾' }}</button>
            </div>
            <table v-if="p.reach && cityOpen === p.id" class="cities" data-testid="post-cities">
              <thead><tr><th>{{ t('ps.rc_city') }}</th><th>{{ t('ps.rc_views') }}</th><th>{{ t('ps.rc_opens') }}</th><th>{{ t('ps.rc_enters') }}</th></tr></thead>
              <tbody>
                <tr v-for="c in p.reach.cities" :key="c.id" :class="{ past: !c.home && !c.now }" :data-city="c.id">
                  <td>{{ c.name }} <small class="muted">{{ c.home ? t('ps.rc_home') : c.now ? t('ps.rc_km', { km: c.km ?? 0 }) : t('ps.rc_past') }}</small></td>
                  <td>{{ c.views }}</td><td>{{ c.opens }}</td><td>{{ c.enters }}</td>
                </tr>
              </tbody>
              <tfoot><tr><td colspan="4" class="muted">{{ t('ps.rc_hint') }}</td></tr></tfoot>
            </table>
            <div v-if="p.heat_action && p.status === 'published'" class="why warn" data-testid="post-heat-action" :data-kind="p.heat_action.kind">
              {{ t('ps.ha', { what: t('fd.a.' + p.heat_action.kind) }) }} · {{ t('fd.a_why', { why: p.heat_action.note ?? '' }) }}
              <span v-if="p.heat_action.appeal" class="ox-tag">{{ t('fd.ap.' + p.heat_action.appeal) }}</span>
              <button v-else-if="canAppeal(p.heat_action) && !(appeal.id === p.id && appeal.heat)" type="button" class="btn small" data-testid="post-heat-appeal" @click="appeal.id = p.id; appeal.heat = true; appeal.text = ''">{{ t('ps.appeal') }}</button>
              <div v-if="appeal.id === p.id && appeal.heat" class="apl">
                <textarea v-model="appeal.text" rows="2" maxlength="500" :placeholder="t('ps.appeal_ph')" data-testid="post-heat-appeal-text"></textarea>
                <button type="button" class="btn primary small" :disabled="busy || !appeal.text.trim()" data-testid="post-heat-appeal-send" @click="sendAppeal(p)">{{ t('fd.appeal_send') }}</button>
              </div>
            </div>
            <div v-if="p.status === 'removed' && p.action" class="why" data-testid="post-removed">
              {{ t('ps.removed_why', { rule: p.action.rule }) }}
              <span v-if="p.action.appeal" class="ox-tag">{{ t('fd.ap.' + p.action.appeal) }}</span>
              <button v-else-if="canAppeal(p.action) && appeal.id !== p.id" type="button" class="btn small" data-testid="post-appeal" @click="appeal.id = p.id; appeal.heat = false; appeal.text = ''">{{ t('ps.appeal') }}</button>
              <div v-if="appeal.id === p.id && !appeal.heat" class="apl">
                <textarea v-model="appeal.text" rows="2" maxlength="500" :placeholder="t('ps.appeal_ph')" data-testid="post-appeal-text"></textarea>
                <button type="button" class="btn primary small" :disabled="busy || !appeal.text.trim()" data-testid="post-appeal-send" @click="sendAppeal(p)">{{ t('fd.appeal_send') }}</button>
              </div>
            </div>
          </div>
          <span class="ox-ops">
            <button v-if="p.status !== 'removed' && p.status !== 'scheduled' && p.status !== 'preparing'" class="op red" data-testid="post-comments" @click="openComments(p)">{{ t('ps.comments', { n: p.comment_count }) }}</button>
            <button v-if="p.status !== 'removed'" class="op" data-testid="post-edit" @click="compose = { post: p }">{{ t('ps.do_edit') }}</button>
            <button data-help="post-pin" v-if="p.status === 'published' && p.audience !== 'groups'" class="op" :disabled="busy" data-testid="post-pin" @click="pin(p)">{{ p.pinned ? t('ps.pin_off') : t('ps.pin_on') }}</button>
            <button class="op bad" :disabled="busy" data-testid="post-delete" @click="remove(p)">{{ t('ps.delete') }}</button>
          </span>
        </div>
        <div v-if="data?.more" style="padding:12px"><button class="btn block" @click="load(true)">{{ t('fd.more') }}</button></div>
      </section>
      <button v-if="view === 'posts'" data-help="post-new" class="btn primary fab" data-testid="post-new-phone" @click="compose = { post: null }">＋ {{ t('ps.new') }}</button>
    </template>

    <!-- the comments of a post -->
    <div v-if="drawer" class="sheet-mask side" @click.self="drawer = null">
      <div class="sheet ps-drawer" data-testid="post-drawer">
        <div class="sheet-head row between"><b class="ell">{{ t('ps.comments', { n: drawerCount }) }} · {{ drawer.body.slice(0, 20) }}</b>
          <button type="button" class="btn link small" @click="drawer = null">{{ t('fd.close') }}</button></div>
        <div class="sheet-body">
          <p class="muted small">{{ t('ps.fold_hint') }}</p>
          <div v-if="comments && !comments.length" class="muted" style="padding:20px 0;text-align:center">{{ t('ps.no_comments') }}</div>
          <div v-for="c in tops" :key="c.id" class="dcm" :class="{ folded: c.folded }" data-testid="drawer-comment" :data-id="c.id">
            <div class="hd"><b>{{ c.author.name }}</b><span class="muted small">{{ when(c.at) }}</span>
              <span v-if="c.folded" class="ox-tag">{{ t('ps.folded') }}</span></div>
            <div class="bd">{{ c.body }}</div>
            <div class="ops">
              <template v-if="c.author.kind === 'customer'">
                <button type="button" class="link" data-testid="dc-reply" @click="reply.to = c">{{ answered(c) ? t('ps.replied') : t('fd.reply') }}</button>
                <button type="button" class="link" data-testid="dc-fold" @click="fold(c)">{{ c.folded ? t('ps.unfold') : t('ps.fold') }}</button>
                <button type="button" class="link" data-testid="dc-report" @click="rep.id = c.id; rep.reason = ''">{{ t('fd.report') }}</button>
              </template>
              <button v-else type="button" class="link" @click="dropMine(c)">{{ t('fd.delete') }}</button>
            </div>
            <div v-if="rep.id === c.id" class="rep">
              <select v-model="rep.reason" data-testid="dc-report-reason"><option value="" disabled>{{ t('fd.report_title') }}</option>
                <option v-for="r in REPORT_REASONS" :key="r" :value="r">{{ t('fd.r.' + r) }}</option></select>
              <input v-model="rep.note" maxlength="300" :placeholder="t('fd.report_note')" />
              <button type="button" class="btn small primary" :disabled="!rep.reason" data-testid="dc-report-send" @click="sendReport">{{ t('fd.report_send') }}</button>
            </div>
            <div v-for="a in answersOf(c)" :key="a.id" class="ans" :class="{ folded: a.folded }" data-testid="drawer-comment" :data-id="a.id">
              <b :class="{ store: a.author.kind === 'brand' }">{{ a.author.name }}</b><template v-if="a.reply_to"> {{ t('fd.reply_to') }} {{ a.reply_to }}</template>：{{ a.body }}
              <span class="ops">
                <template v-if="a.author.kind === 'customer'">
                  <button type="button" class="link" @click="reply.to = a">{{ t('fd.reply') }}</button>
                  <button type="button" class="link" @click="fold(a)">{{ a.folded ? t('ps.unfold') : t('ps.fold') }}</button>
                  <button type="button" class="link" @click="rep.id = a.id; rep.reason = ''">{{ t('fd.report') }}</button>
                </template>
                <button v-else type="button" class="link" @click="dropMine(a)">{{ t('fd.delete') }}</button>
              </span>
              <div v-if="rep.id === a.id" class="rep">
                <select v-model="rep.reason"><option value="" disabled>{{ t('fd.report_title') }}</option>
                  <option v-for="r in REPORT_REASONS" :key="r" :value="r">{{ t('fd.r.' + r) }}</option></select>
                <input v-model="rep.note" maxlength="300" :placeholder="t('fd.report_note')" />
                <button type="button" class="btn small primary" :disabled="!rep.reason" @click="sendReport">{{ t('fd.report_send') }}</button>
              </div>
            </div>
          </div>
        </div>
        <div v-if="drawer.comments_on" class="sheet-foot">
          <div class="small muted">{{ reply.to ? t('ps.reply_to_as', { name: replyAs, to: reply.to.author.name }) : t('ps.reply_as', { name: replyAs }) }}
            <button v-if="reply.to" type="button" class="link" @click="reply.to = null">✕</button></div>
          <div v-if="reply.error" class="banner bad small">{{ reply.error }}</div>
          <div class="row">
            <input v-model="reply.body" class="grow" maxlength="300" data-testid="dc-reply-box" @keydown.enter.prevent="sendReply" />
            <button type="button" class="btn primary" :disabled="reply.busy || !reply.body.trim()" data-testid="dc-reply-send" @click="sendReply">{{ t('fd.reply') }}</button>
          </div>
        </div>
      </div>
    </div>
  </div>
  </div>
</template>

<style scoped>
.ps-h2 { font-size: 18px; margin: 0; color: #2f1810; }
.ox-stat .new { color: var(--brand); font-weight: 700; }
.ox-tabs > button.on { color: var(--brand); border-bottom: 2px solid var(--brand); }
.ox-tabs > .fans-tab { display: inline-flex; align-items: center; gap: 6px; }
.fans-tab .dot { font-style: normal; min-width: 18px; height: 18px; padding: 0 5px; border-radius: 9px; background: var(--brand); color: #fff; font-size: 11.5px; font-weight: 700;
  display: inline-grid; place-items: center; font-variant-numeric: tabular-nums; }
.prow { display: grid; grid-template-columns: 64px minmax(0, 1fr) auto; gap: 12px; align-items: center; padding: 12px 14px; border-bottom: 1px solid var(--line); }
.prow:last-child { border-bottom: 0; }
.prow.gone { background: #fff4f2; }
.th { width: 64px; height: 64px; border-radius: 8px; background: #f1e3cf; overflow: hidden; display: grid; place-items: center; color: var(--brand); font-weight: 700; font-size: 22px; }
.th img { width: 100%; height: 100%; object-fit: cover; }
.th i { font-style: normal; }
.main { min-width: 0; display: grid; gap: 6px; }
.txt { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: #2f1810; font-weight: 600; }
.sub { display: flex; flex-wrap: wrap; gap: 4px 8px; align-items: center; }
.nums { display: flex; flex-wrap: wrap; gap: 4px 12px; font-size: 13px; color: #6f5a4b; }
.nums .got { color: var(--brand); }
.nums .heat { color: #c0561b; cursor: help; }
.reach { display: flex; flex-wrap: wrap; gap: 4px 12px; align-items: center; font-size: 13px; color: #6f5a4b; }
.reach .far { color: #b3401f; font-weight: 600; }
.reach .rn { color: var(--muted); }
.reach .rn.stay { color: #b7791f; }
.reach .link, .nums .link { color: var(--brand); }
.way { color: #7a5b1d; } .way.stay { color: var(--bad); }
.cities { border-collapse: collapse; font-size: 13px; width: 100%; max-width: 520px; background: #fbf6ee; border-radius: 8px; overflow: hidden; }
.cities th, .cities td { padding: 5px 10px; text-align: start; border-bottom: 1px solid var(--line); font-weight: 400; }
.cities th { color: #6f5a4b; font-size: 12px; white-space: nowrap; }
.cities th:not(:first-child), .cities td:not(:first-child) { text-align: end; font-variant-numeric: tabular-nums; width: 64px; }
.cities tr.past td { color: var(--muted); }
.cities tfoot td { border-bottom: 0; font-size: 12px; text-align: start !important; width: auto !important; }
.why.warn { color: #9a5b12; }
.why { color: var(--bad); font-size: 13.5px; display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.apl { flex-basis: 100%; display: flex; gap: 8px; align-items: flex-start; }
.apl textarea { flex: 1; font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 6px 8px; }
.fab { display: none; }
.ps-drawer { width: 100%; }
.ell { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.dcm { padding: 10px 0; border-bottom: 1px solid var(--line); display: grid; gap: 4px; }
.dcm.folded > .bd, .ans.folded { opacity: .55; }
.hd { display: flex; gap: 8px; align-items: center; }
.bd { white-space: pre-wrap; overflow-wrap: anywhere; }
.ops { display: inline-flex; gap: 12px; margin-inline-start: 6px; }
.link { border: 0; background: none; padding: 0; color: #6f5a4b; cursor: pointer; font-size: 13px; }
.ans { margin-top: 4px; background: #f7f1e8; border-radius: 6px; padding: 6px 10px; font-size: 14px; overflow-wrap: anywhere; }
.ans b.store { color: var(--brand); }
.rep { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; margin-top: 4px; }
.rep select, .rep input { font: inherit; font-size: 13px; padding: 4px 6px; border: 1px solid var(--line); border-radius: 6px; }
.sheet-foot .row { display: flex; gap: 8px; margin-top: 6px; }
.sheet-foot input.grow { flex: 1; min-width: 0; font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 8px 10px; }
@media (min-width: 768px) { .ps-drawer { max-width: 440px; height: 100%; max-height: none; border-radius: 0; } }
@media (max-width: 767px) {
  .prow { grid-template-columns: 56px minmax(0, 1fr); }
  .th { width: 56px; height: 56px; }
  .prow > .ox-ops { grid-column: 1 / -1; justify-content: flex-start; }
  .ox-head .btn.primary { display: none; }
  .fab { display: block; position: fixed; inset-inline-end: 16px; bottom: calc(76px + env(safe-area-inset-bottom)); z-index: 20; border-radius: 999px; padding: 12px 20px; box-shadow: 0 6px 18px rgba(160, 44, 32, .35); }
}
</style>
