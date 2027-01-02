<script setup lang="ts">
// A news (docs/NEWS_DESIGN.md §5.3, 效果图 02): its section and place, the
// title and lead, who wrote it and when (and when it changed), the cover
// with where the picture is from, the text, "对你有什么影响", the sources,
// the corrections, how it was written; 有用 · 收藏 · 转发, related news, the
// comments, and at the foot the editorial policy and "about". A bar at the
// bottom writes a comment. The size of the text is the reader's, kept on
// this phone. A licensed copy says whose it is; a link is its title and
// sentence and the way to its original, with no comments. "查看翻译"
// turns a news in another language into the reader's; "投诉" is at the foot.
// The third batch: the reading is counted with the code of the link it came
// by and where it came from (a push, a search engine), and once more when
// the reader gets three quarters down the text; WeChat's browser gets a
// line on sharing from there; Google's "Add to favorites" at the end.
// From an iPad up it is the plaza's page, not "个人中心"; on a computer the
// related news, the day's important ones and Google's button are in a column
// beside it that stays in view (docs/PLAZA_PC_DESIGN.md §8, 效果图 05). From
// 1280 up the two are as wide as the channels over them, and "Aa" and 转发
// stand in the line of who wrote it; from 1600 up the page widens and the
// briefs and more news take a third column on the left. A line of the text is
// 40 characters at most whatever the width (docs/NEWS_WIDE_DESIGN.md §3).
// By a preview link (docs/NEWS_DESK_DESIGN.md §8.3) it is a story not out
// yet, or the change not out yet: read only, nothing to like, keep, share or
// comment, and the reading is not counted.
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, onMounted, ref, watch, type ObjectDirective } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { cameFrom } from '../../cameFrom'
import { intlTag, t } from '../../i18n'
import { cardLink } from '../../cards'
import { ApiError } from '../../api'
import { communityError, COMMENT_MAX } from '../../posts'
import {
  addNewsComment, complainNews, COMPLAINT_REASONS, inWeChat, keepNewsCode, likeNews, markSeen, newsDetail, newsError, newsFrom, newsHome,
  newsPreview, newsSize, newsTime, newsToday, saveNews, setNewsSize, translateNews, viewedNews, type NewsCard, type NewsComment, type NewsHome, type NewsTranslation, type NewsView,
} from '../../news'
import { besideNews } from '../../newsSide'
import { broad, desk, wide } from '../../wide'
import PlazaPage from '../plaza/PlazaPage.vue'
import FeedDialogs from '../feed/FeedDialogs.vue'
import { gateOr, note, signedIn } from '../feed/feed'
import NewsBeside from './NewsBeside.vue'
import NewsComments from './NewsComments.vue'
import NewsFlash from './NewsFlash.vue'
import NewsGoogle from './NewsGoogle.vue'
import NewsShare from './NewsShare.vue'
import NewsSizes from './NewsSizes.vue'
// 今日汇率, loaded apart as on the news' home
const RateStrip = defineAsyncComponent(() => import('../rates/RateStrip.vue'))

const props = defineProps<{ id?: string; token?: string }>()
const preview = computed(() => !!props.token)
const router = useRouter()
const route = useRoute()
const news = ref<NewsView | null>(null)
const error = ref('')
const sharing = ref(false), sizing = ref(false)
const size = ref(newsSize())
// "Aa" and 转发 in the line of who wrote it, not in a row of their own
const inLine = computed(() => desk.value && !preview.value)
const comments = ref<InstanceType<typeof NewsComments> | null>(null)

// only the last asked for is shown: a slower answer for the news before
// does not take its place (review 5b80f72 F11a-5)
let seq = 0
async function load() {
  const my = ++seq
  error.value = ''
  tr.value = null; showTr.value = false; trBusy.value = false
  try {
    const n = props.token ? await newsPreview(props.token) : await newsDetail(Number(props.id))
    if (my !== seq) return
    news.value = n
    document.title = news.value.title + ' - ' + t('nw.title')
    if (props.token) return
    markSeen(news.value.id)
    // the code of the link they came by, kept a week in case they sign up (§5.5)
    const code = typeof route.query.s === 'string' ? route.query.s : ''
    keepNewsCode(code)
    // the first page of the visit has no page before it in this tab's history
    const first = !(window.history.state as { back?: string } | null)?.back
    void viewedNews(news.value.id, { s: code, from: newsFrom(route.query, cameFrom(), first) }).catch(() => null)
    readTo = 0
    await nextTick(); onScroll()
    // "我的新闻" links to the comments
    if (location.hash === '#comments' || location.hash === '#corrections') { await nextTick(); document.querySelector(location.hash)?.scrollIntoView() }
  } catch (e) { if (my === seq) { error.value = newsError(e); news.value = null } }
}
onMounted(() => { void load(); window.addEventListener('scroll', onScroll, { passive: true }) })
// beside the text: the day's important news on a computer; from 1600 up the
// briefs and more news too, which the news' home has. Each asked for once,
// also when the window grows wide enough later.
const today = ref<NewsCard[]>([]), home = ref<NewsHome | null>(null)
const three = computed(() => broad.value && !preview.value)
const homeDone = ref(false)
let todayAsked = false, homeAsked = false
watch([wide, three], ([w, th]) => {
  if (w && !preview.value && !todayAsked) { todayAsked = true; void newsToday().then(l => { today.value = l }, () => null) }
  if (th && !homeAsked) { homeAsked = true; void newsHome({ section: '', q: '', offset: 0 }).then(h => { home.value = h }, () => null).finally(() => { homeDone.value = true }) }
}, { immediate: true })
const beside = computed(() => besideNews(news.value?.id ?? 0, news.value?.related ?? [], today.value, home.value))
// the left column has its place while it is read, and goes without when there
// is nothing for it: the first few news, or the home did not load
const left = computed(() => three.value && (!homeDone.value || beside.value.flash.length + beside.value.more.length > 0))
// A column stays in view under the top of the window; one taller than the
// window by its foot, or its end was out of reach until the news ended.
const watching = new WeakMap<Element, ResizeObserver>()
const vStay: ObjectDirective<HTMLElement> = {
  mounted(el) {
    if (!('ResizeObserver' in window)) return
    const o = new ResizeObserver(() => el.style.setProperty('--tall', el.offsetHeight + 'px'))
    o.observe(el); watching.set(el, o)
  },
  unmounted(el) { watching.get(el)?.disconnect() },
}
onBeforeUnmount(() => window.removeEventListener('scroll', onScroll))
watch(() => [props.id, props.token], () => { window.scrollTo({ top: 0 }); void load() })

// 读完 (§6.8): the bottom of the screen past three quarters of the text, once a page
const bodyEl = ref<HTMLElement | null>(null)
let readTo = 0
function onScroll() {
  const n = news.value, el = bodyEl.value
  if (!n || !el || readTo === n.id || preview.value) return
  // a link has no text of its own to read to the end (review 5b80f72 F11a-15)
  if (n.kind === 'link') return
  const r = el.getBoundingClientRect()
  if (r.height > 0 && window.innerHeight - r.top >= r.height * 0.75) {
    readTo = n.id
    void viewedNews(n.id, { done: true }).catch(() => null)
  }
}

// WeChat's own browser: how to pass it on from there, how to read on (§5.5)
const wechat = inWeChat()
const wechatOff = ref(false)

// "查看翻译": fetched once, then switched back and forth (§5.8)
const tr = ref<NewsTranslation | null>(null)
const showTr = ref(false), trBusy = ref(false)
const text = computed(() => (showTr.value && tr.value) || news.value)
async function translate() {
  const n = news.value
  if (!n || trBusy.value) return
  if (tr.value) { showTr.value = !showTr.value; return }
  trBusy.value = true
  const my = seq
  try {
    const got = await translateNews(n.id)
    // the news changed meanwhile: not this one's translation
    if (my !== seq) return
    tr.value = got; showTr.value = true
  } catch (e) { if (my === seq) note(newsError(e)) }
  if (my === seq) trBusy.value = false
}

const title = computed(() => news.value && text.value ? text.value.title + (news.value.unconfirmed ? t('nw.unconfirmed') : '') : '')
const isLink = computed(() => news.value?.kind === 'link')
const placeWord = computed(() => {
  const n = news.value
  if (!n) return ''
  if (n.city) return n.city
  // in the app's language, as the lists (review 5b80f72 F11a-21)
  if (n.country) { try { return new Intl.DisplayNames([intlTag()], { type: 'region' }).of(n.country) ?? n.country } catch { return n.country } }
  return ''
})
const deskName = computed(() => t('nw.title'))
const credit = computed(() => {
  const c = news.value?.cover
  if (!c) return ''
  const who = c.credit || (c.credit_kind === 'own' || c.credit_kind === 'title' ? deskName.value : '')
  return who ? t('nw.photo', { credit: who }) : ''
})
const srcLang = (l?: string) => !l || l.startsWith('zh') || l === news.value?.lang ? '' : l.toUpperCase()

// 有用 · 收藏
const busy = ref('')
async function like() {
  const n = news.value
  if (!n || busy.value || !(await signedIn(router))) return
  busy.value = 'like'
  const on = !n.liked
  try { const r = await likeNews(n.id, on); n.likes = r.likes; n.liked = r.liked } catch (e) { note(communityError(e)) }
  busy.value = ''
}
async function keep() {
  const n = news.value
  if (!n || busy.value || !(await signedIn(router))) return
  busy.value = 'save'
  try { const r = await saveNews(n.id, !n.saved); n.saves = r.saves; n.saved = r.saved } catch (e) { note(communityError(e)) }
  busy.value = ''
}
function pickSize(n: number) { size.value = n; setNewsSize(n); sizing.value = false }

// 投诉: anyone, signed in or not, leaves an email for the answer (§4.6)
const complaint = ref<null | { reason: string; body: string; email: string; website: string }>(null)
const cpError = ref(''), cpBusy = ref(false)
function complain() { sizing.value = false; cpError.value = ''; complaint.value = { reason: '', body: '', email: '', website: '' } }
async function sendComplaint() {
  const n = news.value, c = complaint.value
  if (!n || !c || cpBusy.value || !c.reason || !c.body.trim() || !c.email.trim()) return
  cpBusy.value = true; cpError.value = ''
  try { await complainNews(n.id, { ...c, body: c.body.trim(), email: c.email.trim() }); complaint.value = null; note(t('nw.cp_sent')) }
  catch (e) { cpError.value = newsError(e) }
  cpBusy.value = false
}

// writing a comment
const writing = ref<null | { reply?: NewsComment }>(null)
const body = ref(''), sendError = ref(''), sending = ref(false), unkind = ref(false)
const canWrite = computed(() => !!news.value?.comment.open && news.value.comment.mode !== 'off')
async function write(reply?: NewsComment) {
  if (!canWrite.value) { note(news.value?.comment.mode === 'off' ? t('nw.c_off') : t('nw.c_closed')); return }
  if (!(await signedIn(router))) return
  body.value = ''; sendError.value = ''; unkind.value = false
  writing.value = { reply }
}
async function send(anyway = false) {
  const n = news.value, w = writing.value
  if (!n || !w || sending.value || !body.value.trim()) return
  sending.value = true; sendError.value = ''
  try {
    const r = await addNewsComment(n.id, body.value.trim(), w.reply?.id ?? 0, anyway)
    writing.value = null
    if (r.status !== 'published') note(t('nw.c_sent_review'))
    await comments.value?.reload()
  } catch (e) {
    if (gateOr(e, () => void send(anyway))) return
    if (e instanceof ApiError && e.code === 'KINDNESS') { unkind.value = true; return }
    sendError.value = newsError(e) === (e as Error).message ? communityError(e) : newsError(e)
  } finally { sending.value = false }
}
</script>

<template>
  <PlazaPage channel="news" :title="t('nw.title')" back="/news" backed>
    <template v-if="!inLine" #right>
      <button type="button" class="btn link bar-ic" :aria-label="t('nw.size')" data-testid="news-size" @click="sizing = !sizing">Aa</button>
      <button v-if="news && !preview" type="button" class="btn link bar-ic" :aria-label="t('nw.share')" data-testid="news-share-top" @click="sharing = true">
        <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M12 15V4M8 8l4-4 4 4M5 12v7h14v-7" /></svg></button>
    </template>
    <div v-if="wechat && !wechatOff" class="nwa-wx" data-testid="news-wechat-hint">
      <span>{{ t('nw.wx_hint') }}</span><button type="button" :aria-label="t('close')" @click="wechatOff = true">×</button></div>
    <NewsSizes v-if="sizing && !inLine" class="card" :size="size" :complain="!!news && !preview" @pick="pickSize" @complain="complain" />
    <div v-if="error" class="card empty" data-testid="news-error">{{ error }}
      <div style="margin-top:12px"><router-link to="/news" class="btn">{{ t('nw.title') }}</router-link></div></div>
    <div v-else-if="!news" class="muted">{{ t('loading') }}</div>
    <div v-else class="nwa-wrap" :class="{ two: wide && !preview, left }">
     <div class="nwa-main">
      <p v-if="preview" class="nwa-pv" data-testid="news-preview">{{ t('nw.preview') }}</p>
      <article class="card nwa" data-testid="news-article" :data-id="news.id" :data-kind="news.kind" :style="{ '--nw-pick': size + 'px' }">
        <p v-if="news.repost" class="repost" data-testid="news-repost">{{ t('nw.repost', { source: news.repost.name }) }}
          <template v-if="news.repost.url"> · <a :href="news.repost.url" target="_blank" rel="noopener">{{ t('nw.open_original') }}</a></template></p>
        <p class="sec"><i :class="{ alert: news.section.alert }">{{ news.section.name }}</i><span v-if="placeWord"> · {{ placeWord }}</span>
          <router-link v-if="news.topic" :to="`/news/topic/${news.topic.slug}`" class="topic" data-testid="news-topic-link">{{ t('nw.in_topic', { name: news.topic.name }) }}</router-link></p>
        <p v-if="news.expired" class="expired" data-testid="news-expired">{{ t('nw.expired', { date: new Date(news.published_at).toLocaleDateString(intlTag(), { month: 'long', day: 'numeric' }) }) }}</p>
        <h1 data-testid="news-title">{{ title }}</h1>
        <p v-if="text?.dek" class="dek">{{ text.dek }}</p>
        <a v-if="isLink && news.link_url" :href="news.link_url" target="_blank" rel="noopener nofollow" class="btn primary go" data-testid="news-open-link"
          @click="preview || viewedNews(news.id).catch(() => null)">{{ t('nw.open_original') }} ↗</a>
        <p v-if="isLink && news.sources[0]" class="small muted">{{ t('nw.link_note', { source: news.sources[0].name }) }}</p>
        <div class="by-row"><p class="by">
          <b>{{ news.publisher }}</b>
          <template v-if="news.author.slug"> · <router-link :to="`/news/author/${news.author.slug}`" data-testid="news-author">{{ news.author.name }}</router-link></template>
          <span class="when"><time :datetime="news.published_at">{{ newsTime(news.published_at) }}</time>
            <template v-if="news.modified_at"> · {{ t('nw.updated', { time: newsTime(news.modified_at) }) }}</template></span>
        </p>
          <span v-if="inLine" class="tools">
            <button type="button" :aria-expanded="sizing" data-testid="news-size" @click="sizing = !sizing"><b aria-hidden="true">Aa</b>{{ t('nw.size') }}</button>
            <button type="button" data-testid="news-share-top" @click="sharing = true">
              <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M12 15V4M8 8l4-4 4 4M5 12v7h14v-7" /></svg>{{ t('nw.share') }}</button>
          </span></div>
        <NewsSizes v-if="sizing && inLine" class="sizes" :size="size" complain @pick="pickSize" @complain="complain" />
        <p v-if="news.can_translate && !preview" class="tr">
          <button type="button" class="btn link small" :disabled="trBusy" data-testid="news-translate" @click="translate">
            {{ trBusy ? t('nw.translating') : showTr ? t('nw.show_original') : t('nw.translate') }}</button>
          <small v-if="showTr" class="muted" data-testid="news-machine">{{ t('nw.machine') }}</small></p>
        <figure v-if="news.cover" class="cover"><img :src="news.cover.url" alt="" :width="news.cover.w || 1200" :height="news.cover.h || 675" />
          <figcaption v-if="credit">{{ credit }}</figcaption></figure>

        <div ref="bodyEl" class="body" data-testid="news-body">
          <template v-for="(b, i) in text?.body ?? []" :key="i">
            <p v-if="b.t === 'p'">{{ b.x }}</p>
            <h2 v-else-if="b.t === 'h'">{{ b.x }}</h2>
            <ul v-else-if="b.t === 'ul'"><li v-for="(it, j) in b.items" :key="j">{{ it }}</li></ul>
            <blockquote v-else-if="b.t === 'quote'">“{{ b.x }}”<cite v-if="b.by"> — {{ b.by }}</cite></blockquote>
            <figure v-else-if="b.t === 'img'"><img :src="b.url" :alt="b.x || ''" :width="b.w || undefined" :height="b.h || undefined" loading="lazy" />
              <figcaption v-if="b.x || b.credit">{{ [b.x, b.credit ? t('nw.photo', { credit: b.credit }) : ''].filter(Boolean).join(' · ') }}</figcaption></figure>
            <div v-else-if="b.t === 'table'" class="tblw"><table class="tbl" data-testid="news-table"><caption v-if="b.x">{{ b.x }}</caption>
              <thead><tr><th v-for="(h, j) in b.head" :key="j" scope="col">{{ h }}</th></tr></thead>
              <tbody><tr v-for="(r, j) in b.rows" :key="j"><td v-for="(c, k) in r" :key="k">{{ c }}</td></tr></tbody></table></div>
            <figure v-else-if="b.t === 'bars'" class="bars" data-testid="news-bars"><figcaption v-if="b.x">{{ b.x }}</figcaption>
              <div v-for="(r, j) in b.rows" :key="j" class="bar"><span>{{ r[0] }}</span>
                <i role="presentation"><s :style="{ width: Math.min(100, Number(r[1]) || 0) + '%' }"></s></i><span class="pc">{{ r[1] }}%</span></div></figure>
            <router-link v-else-if="b.t === 'store' && b.store && b.store.state === 'ok'" :to="cardLink(b.store)" class="store" data-testid="news-store">
              <img v-small="60" v-if="b.store.logo" :src="b.store.logo" alt="" /><span v-else class="lg">{{ (b.store.name ?? '').slice(0, 1) }}</span>
              <span class="grow"><b>{{ b.store.name }}</b><small v-if="b.store.text">{{ b.store.text }}</small></span>
              <span class="go">{{ t('nw.visit') }} ›</span></router-link>
          </template>
        </div>

        <section v-if="text?.impact.length" class="impact" data-testid="news-impact">
          <h2>{{ t('nw.impact') }}</h2>
          <ul><li v-for="(x, i) in text.impact" :key="i">{{ x }}</li></ul>
        </section>
        <section v-if="news.sources.length" class="srcs" data-testid="news-sources">
          <h2>{{ t('nw.sources') }}</h2>
          <ul><li v-for="(s, i) in news.sources" :key="i"><b>{{ s.name }}</b><template v-if="s.url || s.title">：<a v-if="s.url" :href="s.url" target="_blank" rel="noopener">{{ s.title || s.url }}</a><template v-else>{{ s.title }}</template></template>
            <small v-if="srcLang(s.lang)"> ({{ srcLang(s.lang) }})</small></li></ul>
        </section>
        <section v-if="news.corrections.length" id="corrections" class="fixes" data-testid="news-corrections">
          <h2>{{ t('nw.corrections') }}</h2>
          <ul><li v-for="(c, i) in news.corrections" :key="i"><time>{{ newsTime(c.at) }}</time> {{ c.note }}</li></ul>
        </section>
        <p class="note">{{ news.used_ai ? t('nw.note_ai') : t('nw.note') }}</p>

        <div v-if="!preview" class="acts">
          <button type="button" :class="{ on: news.liked }" :disabled="busy === 'like'" data-testid="news-like" @click="like">
            <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><path d="M7.5 10.5v9H4.5v-9zM7.5 10.5l4-7c1.4 0 2.3 1 2 2.4l-.8 3.6h5.6c1.2 0 2 1.1 1.7 2.3l-1.7 6.5c-.2.9-1 1.7-2 1.7H7.5" /></svg>
            {{ t('nw.useful') }} <span data-testid="news-likes">{{ news.likes || '' }}</span></button>
          <button type="button" :class="{ on: news.saved }" :disabled="busy === 'save'" data-testid="news-save" @click="keep">
            <svg viewBox="0 0 24 24" width="20" height="20" :fill="news.saved ? 'currentColor' : 'none'" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><path d="M6.5 4.5h11v16l-5.5-3.6-5.5 3.6z" /></svg>
            {{ news.saved ? t('nw.saved') : t('nw.save') }}</button>
          <button type="button" data-testid="news-share" @click="sharing = true">
            <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 15V4M8 8l4-4 4 4M5 12v7h14v-7" /></svg>
            {{ t('nw.share') }}</button>
        </div>
      </article>

      <template v-if="!preview">
      <NewsBeside v-if="news.related.length && !wide" class="nwa-rel" :title="t('nw.related')" :items="news.related" data-testid="news-related" />

      <NewsComments v-if="!isLink" :key="news.id" ref="comments" :news="news" @write="write" @count="n => news && (news.comments = n)" />

      <NewsGoogle v-if="!wide" />

      <p class="nwa-foot"><button type="button" class="linkish" data-testid="news-complain" @click="complain">{{ t('nw.complain') }}</button> ·
        <router-link to="/news/policy">{{ t('nw.policy') }}</router-link> · <router-link to="/news/about">{{ t('nw.about') }}</router-link></p>

      <div v-if="!isLink" class="nwa-bar">
        <button type="button" class="box" data-testid="news-write" @click="write()">{{ canWrite ? t('nw.c_ph') : (news.comment.mode === 'off' ? t('nw.c_off') : t('nw.c_closed')) }}</button>
        <button type="button" class="ic" :class="{ on: news.liked }" :aria-label="t('nw.useful')" @click="like">
          <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><path d="M7.5 10.5v9H4.5v-9zM7.5 10.5l4-7c1.4 0 2.3 1 2 2.4l-.8 3.6h5.6c1.2 0 2 1.1 1.7 2.3l-1.7 6.5c-.2.9-1 1.7-2 1.7H7.5" /></svg><small>{{ news.likes || '' }}</small></button>
        <button type="button" class="ic" :aria-label="t('nw.share')" @click="sharing = true">
          <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 15V4M8 8l4-4 4 4M5 12v7h14v-7" /></svg></button>
      </div>
      </template>
     </div>

      <aside v-if="wide && !preview" v-stay class="nwa-side" data-testid="news-side">
        <NewsBeside v-if="news.related.length" side :pics="desk" :title="t('nw.related')" :items="news.related" data-testid="news-related" />
        <NewsBeside v-if="beside.today.length" side :pics="desk" :title="t('nw.today')" :items="beside.today" data-testid="news-side-today" />
        <RateStrip v-if="three" card />
        <NewsGoogle class="nwa-g" />
      </aside>
      <aside v-if="left" v-stay class="nwa-side first" data-testid="news-side-first">
        <NewsFlash v-if="beside.flash.length" class="nwa-f" :items="beside.flash" @more="router.push('/news?k=brief')" />
        <NewsBeside v-if="beside.more.length" side :title="t('nw.more')" :items="beside.more" data-testid="news-side-more" />
      </aside>

      <NewsShare v-if="sharing" :news="news" @close="sharing = false" />
      <div v-if="complaint" class="sheet-mask" @click.self="complaint = null">
        <form class="sheet" data-testid="news-complaint-sheet" @submit.prevent="sendComplaint">
          <div class="sheet-body cp-form">
            <b>{{ t('nw.cp_title') }}</b>
            <fieldset><legend class="small muted">{{ t('nw.cp_reason') }}</legend>
              <label v-for="r in COMPLAINT_REASONS" :key="r" class="pill" :class="{ red: complaint.reason === r }">
                <input v-model="complaint.reason" type="radio" name="cp-reason" :value="r" :data-testid="`news-cp-${r}`" />{{ t(`nw.cp_r_${r}`) }}</label>
            </fieldset>
            <textarea v-model="complaint.body" rows="4" maxlength="2000" :placeholder="t('nw.cp_body')" data-testid="news-cp-body"></textarea>
            <input v-model="complaint.email" type="email" maxlength="200" autocomplete="email" :placeholder="t('nw.cp_email')" data-testid="news-cp-email" />
            <!-- left empty by people; robots fill it in -->
            <input v-model="complaint.website" class="hp" type="text" name="website" tabindex="-1" autocomplete="off" aria-hidden="true" />
            <div v-if="cpError" class="banner bad small" data-testid="news-cp-error">{{ cpError }}</div>
            <button class="btn primary" :disabled="cpBusy || !complaint.reason || !complaint.body.trim() || !complaint.email.trim()" data-testid="news-cp-send">{{ t('nw.cp_send') }}</button>
          </div>
        </form>
      </div>
      <div v-if="writing" class="sheet-mask" @click.self="writing = null">
        <form class="sheet" data-testid="news-comment-sheet" @submit.prevent="send()">
          <div class="sheet-body">
            <textarea v-model="body" rows="3" :maxlength="COMMENT_MAX" data-testid="news-comment-box" autofocus
              :placeholder="writing.reply ? t('nw.c_reply_ph', { name: writing.reply.author.name }) : t('nw.c_ph')"></textarea>
            <div v-if="news.comment.mode === 'review'" class="small muted">{{ t('nw.c_review') }}</div>
            <div v-if="unkind" class="banner warn small">{{ t('fd.kind_q') }}
              <div class="row" style="margin-top:6px"><button type="button" class="btn small" @click="unkind = false">{{ t('fd.kind_edit') }}</button>
                <button type="button" class="btn small" @click="send(true)">{{ t('fd.kind_send') }}</button></div></div>
            <div v-if="sendError" class="banner bad small" data-testid="news-comment-error">{{ sendError }}</div>
            <div class="row between"><span class="small muted">{{ body.length }} / {{ COMMENT_MAX }}</span>
              <button class="btn primary small" :disabled="sending || !body.trim()" data-testid="news-comment-send">{{ t('nw.c_send') }}</button></div>
          </div>
        </form>
      </div>
    </div>
    <FeedDialogs />
  </PlazaPage>
</template>

<style scoped>
.bar-ic { color: #fff; font-weight: 700; font-size: 15px; min-width: 32px; }
@media (min-width: 768px) { .bar-ic { color: var(--ink); } }
/* a phone, an iPad: one column; a computer: a column beside the text; from
   1600 one on each side of it */
.nwa-wrap, .nwa-main { display: contents; }
.nwa-wrap.two { display: grid; grid-template-columns: minmax(0, 1fr) 240px; gap: 18px; align-items: start; }
.two .nwa-main { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; align-content: start; min-width: 0; }
.two .nwa, .two .nwc, .two .nwa-foot, .two .nwa-bar { max-width: none; }
.nwa-side { position: sticky; top: min(16px, calc(100vh - var(--tall, 0px) - 16px)); display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; align-content: start; min-width: 0; }
/* --nw-pick: the size the reader chose; --nw-size: what it is on this screen */
.nwa { --nw-size: var(--nw-pick, 17px); display: grid; gap: 12px; padding: 16px; }
.nwa .sec { margin: 0; font-size: 13px; color: var(--muted); }
.nwa .sec i { font-style: normal; color: var(--red); font-weight: 600; }
.nwa .sec i.alert { color: #7a5200; background: #fbe7a6; border-radius: 4px; padding: 1px 6px; }
.nwa .expired { margin: 0; padding: 8px 12px; border-radius: 8px; background: #fff6e0; color: #7a5600; font-size: 14px; }
.nwa h1 { margin: 0; font-size: 22px; line-height: 1.4; font-weight: 700; }
.nwa .dek { margin: 0; color: #6f5a4b; font-size: 15px; line-height: 1.6; }
.nwa .by { margin: 0; font-size: 13px; color: var(--muted); display: flex; flex-wrap: wrap; gap: 2px 4px; align-items: center; }
.nwa .by b { color: var(--ink); }
.nwa .by a { color: var(--red); }
.nwa .by .when { flex-basis: 100%; }
.by-row { min-width: 0; }
.tools { display: flex; flex-wrap: wrap; gap: 8px; }
.tools button { display: inline-flex; align-items: center; gap: 5px; min-height: 34px; padding: 4px 14px; border: 0; border-radius: 999px; background: #f4ead9; color: #5a4636; font: inherit; font-size: 14px; cursor: pointer; }
.tools button:hover, .tools button[aria-expanded="true"] { background: var(--gold-soft); color: var(--red-deep); }
.sizes { padding: 8px 12px; border-radius: 10px; background: #fbf5ec; }
/* the shop's cover picture in styles.css is also .cover (132 high) */
.cover { margin: 0 -16px; width: auto; height: auto; }
.cover img, .body figure img { display: block; width: 100%; height: auto; background: #efe3d0; }
figcaption { font-size: 12px; color: var(--muted); padding: 4px 16px 0; }
.body figure figcaption { padding: 4px 0 0; }
.body { display: grid; gap: 12px; font-size: var(--nw-size, 17px); line-height: 1.75; }
.body p, .body ul, .body blockquote, .body figure { margin: 0; }
.body h2 { margin: 6px 0 0; font-size: calc(var(--nw-size, 17px) + 1px); }
.body ul { padding-inline-start: 1.3em; }
.body blockquote { border-inline-start: 3px solid var(--gold, #e9b949); padding: 2px 12px; color: #5a4636; }
.body blockquote cite { font-style: normal; font-size: 13px; color: var(--muted); }
.body .tblw { overflow-x: auto; }
.body .tbl { width: 100%; border-collapse: collapse; font-size: calc(var(--nw-size, 17px) - 2px); line-height: 1.5; }
.body .tbl caption { text-align: start; color: var(--muted); font-size: 13px; padding-bottom: 4px; }
.body .tbl th { text-align: start; font-weight: 500; color: var(--muted); padding: 6px 8px; border-bottom: 1px solid #e3d5c0; }
.body .tbl td { padding: 8px; border-bottom: 1px solid #efe5d3; }
.body .bars { display: grid; gap: 8px; font-size: calc(var(--nw-size, 17px) - 2px); line-height: 1.4; }
.body .bars figcaption { color: var(--muted); font-size: 13px; }
.body .bar { display: grid; grid-template-columns: minmax(4em, 7em) 1fr 3em; gap: 10px; align-items: center; }
.body .bar i { height: 12px; border-radius: 6px; background: #efe3d0; overflow: hidden; }
.body .bar s { display: block; height: 100%; border-radius: 6px; background: var(--red, #9b1c1c); }
.body .bar .pc { text-align: end; }
.store { display: flex; align-items: center; gap: 10px; padding: 10px; border-radius: 10px; background: #fbf5ec; border: 1px solid var(--line); color: var(--ink); text-decoration: none; font-size: 14px; }
.store img, .store .lg { width: 40px; height: 40px; border-radius: 8px; object-fit: cover; background: var(--red); color: #fff; display: grid; place-items: center; font-weight: 700; flex: none; }
.store .grow { display: grid; min-width: 0; }
.store small { color: var(--muted); font-size: 12px; }
.store .go { color: var(--red); font-size: 13px; flex: none; }
.impact { background: #fbf1df; border: 1px solid #f0dcb8; border-radius: 12px; padding: 12px 14px; }
.impact h2, .srcs h2, .fixes h2 { margin: 0 0 6px; font-size: 15px; }
.impact h2 { color: #7d1d14; }
.impact ul, .srcs ul, .fixes ul { margin: 0; padding-inline-start: 1.2em; display: grid; gap: 4px; font-size: 15px; line-height: 1.6; }
.srcs ul, .fixes ul { font-size: 13px; color: #5a4636; }
.srcs a { color: var(--red); overflow-wrap: anywhere; }
.fixes time { color: var(--muted); }
.note { margin: 0; font-size: 12px; color: var(--muted); }
.acts { display: flex; justify-content: space-around; border-top: 1px solid var(--line); padding-top: 10px; }
.acts button { border: 0; background: none; display: inline-flex; align-items: center; gap: 4px; font-size: 14px; color: #6f5a4b; cursor: pointer; padding: 6px 10px; }
.acts button.on { color: var(--red); font-weight: 600; }
.nwa-foot { text-align: center; font-size: 12px; color: var(--muted); margin: 4px 0 64px; }
.nwa-pv { margin: 0 0 10px; padding: 8px 12px; border-radius: 10px; background: #fff3d6; color: #7a4b00; font-size: 13px; font-weight: 600; }
.nwa-wx { display: flex; align-items: center; gap: 8px; padding: 8px 12px; border-radius: 10px; background: #e9f7ef; color: #155d35; font-size: 13px; }
.nwa-wx span { flex: 1; }
.nwa-wx button { border: 0; background: none; font-size: 18px; color: inherit; cursor: pointer; line-height: 1; }
.nwa-foot a, .nwa-foot .linkish { color: var(--muted); }
.linkish { border: 0; background: none; padding: 0; font: inherit; text-decoration: underline; cursor: pointer; }
.nwa .repost { margin: 0; font-size: 13px; color: #6f5a4b; background: #fbf1df; border: 1px solid #f0dcb8; border-radius: 8px; padding: 6px 10px; }
.nwa .repost a { color: var(--red); }
.nwa .sec .topic { margin-inline-start: 8px; color: var(--red); font-size: 12px; border: 1px solid currentColor; border-radius: 10px; padding: 0 8px; text-decoration: none; }
.nwa .go { justify-self: start; }
.nwa .tr { margin: 0; display: flex; align-items: center; gap: 8px; }
.nwa .tr .btn { padding: 0; color: var(--red); }
.cp-form { display: grid; gap: 10px; }
.cp-form fieldset { border: 0; padding: 0; margin: 0; display: flex; flex-wrap: wrap; gap: 6px; }
.cp-form fieldset legend { width: 100%; margin-bottom: 4px; }
.cp-form label.pill { cursor: pointer; }
.cp-form label.pill input { position: absolute; opacity: 0; pointer-events: none; }
.cp-form .hp { position: absolute; left: -9999px; width: 1px; height: 1px; opacity: 0; }
.nwa-bar { position: fixed; inset-inline: 0; bottom: calc(var(--tabbar-h) + env(safe-area-inset-bottom)); z-index: 30; display: flex; align-items: center; gap: 10px; padding: 8px 12px; background: var(--paper); border-top: 1px solid var(--line); }
.nwa-bar .box { flex: 1; text-align: start; border: 0; border-radius: 18px; background: #f1e6d6; color: var(--muted); height: 36px; padding: 0 14px; font-size: 14px; cursor: text; }
.nwa-bar .ic { border: 0; background: none; color: #6f5a4b; display: inline-flex; align-items: center; gap: 2px; cursor: pointer; padding: 4px; }
.nwa-bar .ic.on { color: var(--red); }
@media (min-width: 768px) {
  .nwa { max-width: 720px; justify-self: center; width: 100%; padding: 24px 28px; }
  .cover { margin: 0 -28px; }
  .nwa h1 { font-size: 26px; }
  .nwa-rel, .nwc, .nwa-foot { max-width: 720px; justify-self: center; width: 100%; }
  .nwa-bar { position: sticky; bottom: 0; max-width: 720px; justify-self: center; width: 100%; border-radius: 12px; border: 1px solid var(--line); }
  .nwa-foot { margin-bottom: 8px; }
}
/* room for it (docs/NEWS_WIDE_DESIGN.md §3): as wide as the channels above,
   the text larger, a line of it 40 characters at most and in the middle of
   its card, the picture as wide as the text */
@media (min-width: 1280px) {
  .nwa-wrap.two { grid-template-columns: minmax(0, 1fr) 340px; gap: 24px; }
  .two .nwa { --nw-size: calc(var(--nw-pick, 17px) + 1px); gap: 14px; padding: 28px max(28px, calc((100% - var(--nw-size) * 40) / 2)); }
  .two .nwa h1 { font-size: 28px; }
  .two .nwa .dek { font-size: calc(var(--nw-size) - 1px); }
  .two .nwa .by { font-size: 14px; }
  .two .by-row { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: 10px 16px; }
  .two .cover { margin: 2px 0; }
  .two .cover img { border-radius: 12px; }
  .two .cover figcaption { padding-inline: 0; }
  .two .impact ul { font-size: calc(var(--nw-size) - 2px); }
  .nwa-side { gap: 16px; }
  .nwa-side .nwa-g { justify-self: stretch; width: auto; border-radius: 14px; }
}
@media (min-width: 1600px) {
  .nwa-wrap.two { grid-template-columns: minmax(0, 1fr) 25%; gap: 28px; }
  .nwa-wrap.left { grid-template-columns: 19% minmax(0, 1fr) 25%; }
  .left .nwa-main { grid-area: 1 / 2; }
  .left .nwa-side { grid-area: 1 / 3; }
  .left .nwa-side.first { grid-area: 1 / 1; }
  .nwa-side .nwa-f { padding: 16px 18px; }
  .two .nwa { --nw-size: calc(var(--nw-pick, 17px) + 2px); padding-block: 32px; }
  .two .nwa h1 { font-size: 32px; }
}
</style>
