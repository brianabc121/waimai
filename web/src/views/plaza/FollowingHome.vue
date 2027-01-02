<script setup lang="ts">
// "关注", the plaza's first channel (docs/FOLLOW_DESIGN.md §7, 效果图 02, 06):
// what the people and stores one follows wrote, by time alone, the newest
// first, wherever they are; the last 30 days and no further. On top the row
// of faces (those with something new first); a face pressed shows that
// account alone. One column of whole posts, as a moments feed has them:
// the text, the pictures, likes and comments right under each. More than
// three in a row of one account fold into "还发了 N 条" (GS28); under what is
// new since the last visit a line says "上次看到这里", and at the end of the
// days "都看完了" (GS29). Among the posts, by time, one line for each thing
// the followed put up in the plaza's other channels (GS32): the reader may
// turn those off, and the device remembers. On a computer a card beside it
// has one's numbers.
import { computed, nextTick, onActivated, onBeforeUnmount, onDeactivated, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { cardLink, type CardView } from '../../cards'
import { customer } from '../../customer'
import { count, followDotOff, followError, followMoves, following, followingSeen, followingStrip, noteTo, type FollowNote, type FollowStrip as Strip } from '../../follows'
import { pick, t } from '../../i18n'
import { addPage } from '../../im/pageMerge'
import { channelCity } from '../../plaza'
import { keepOrder, postTo } from '../../listOrder'
import { avatarOf, when, type FeedPost, type PostFace } from '../../posts'
import { broad, wide } from '../../wide'
import FeedDialogs from '../feed/FeedDialogs.vue'
import PostItem from '../feed/PostItem.vue'
import { fx, gonePost, signedIn } from '../feed/feed'
import FollowStrip from './FollowStrip.vue'
import FollowSuggest from './FollowSuggest.vue'
import RecoSide from './RecoSide.vue'
import PlazaCities from './PlazaCities.vue'
import PlazaFrame from './PlazaFrame.vue'

defineOptions({ name: 'FollowingHome' })
const router = useRouter()
const FILTERS = ['', 'people', 'stores', 'starred'] as const
const ask = reactive({ filter: '' as string, who: '' })
const typed = ref('')
const state = reactive({ posts: [] as FeedPost[], notes: [] as FollowNote[], next: '', busy: false, error: '', needLogin: false, done: false, following: 0, days: 30 })
// the lines "发布了…": shown unless the reader turned them off on this device
const NOTES_KEY = 'hm.fo.notes'
const kept = () => { try { return localStorage.getItem(NOTES_KEY) } catch { return null } }
const showNotes = ref(kept() !== '0')
// the switch shows once there is something it would hide, and while it hides
const hadNotes = ref(false)
function toggleNotes() {
  showNotes.value = !showNotes.value
  try { localStorage.setItem(NOTES_KEY, showNotes.value ? '1' : '0') } catch { /* private mode: this visit only */ }
  void load(true)
}
const strip = ref<Strip | null>(null)
// three columns from 1600 up, once there is something for the right one
const three = computed(() => broad.value && !state.needLogin && !!strip.value && state.following > 0)
// the plaza's city on the bar: the other channels read it, this one does not
const { list: cityList, city, choosing, init: initCity, pick: pickCity } = channelCity()

// When the page was opened the time before: what is newer is new. It stays
// while the page is looked at; the server is told "seen" once a visit.
const seenAt = ref(0)
let marked = 0
let seq = 0
async function load(reset: boolean) {
  const n = ++seq
  state.busy = true; state.error = ''
  try {
    const p = await following({ ...ask, after: reset ? '' : state.next, notes: showNotes.value })
    if (n !== seq) return
    state.posts = reset ? p.posts : addPage(state.posts, p.posts, x => x.id)
    state.notes = reset ? p.notes ?? [] : addPage(state.notes, p.notes ?? [], x => x.kind + x.id)
    if (state.notes.length) hadNotes.value = true
    state.next = p.posts.length ? p.next ?? '' : ''
    state.needLogin = !!p.need_login; state.following = p.following; state.days = p.days; state.done = true
    if (reset) opened.clear()
    if (!marked && !p.need_login) {
      seenAt.value = p.seen_at ? new Date(p.seen_at).getTime() : 0
      marked = Date.now()
      followDotOff()
      void followingSeen().catch(() => null)
    }
  } catch (e) { if (n === seq) state.error = followError(e) }
  if (n !== seq) return
  state.busy = false
  // one that failed is not asked again by itself: "更多" does (review bea0966 F30a-1)
  if (!state.error) void stillNear()
}
let stripSeq = 0
async function loadStrip() {
  const n = ++stripSeq
  try {
    const s = await followingStrip()
    if (n !== stripSeq) return // of the one signed in before, or an older read
    strip.value = s
    // the one account looked at is gone from the row (let go, blocked): the whole list again
    if (ask.who && !s.accounts.some(a => a.who === ask.who)) ask.who = ''
  } catch { /* the page stands without its row */ }
}
watch(() => [ask.filter, ask.who].join('|'), () => { window.scrollTo({ top: 0 }); void load(true) })

const nameOf = (f: PostFace) => f.kind === 'brand' ? pick(f.name, f.name_en || f.name) : f.name
const only = computed(() => strip.value?.accounts.find(a => a.who === ask.who)?.face ?? null)

// what the list shows: posts, a line where a run of one account is folded,
// the lines "发布了…" each at its time, and the line "上次看到这里" under what
// is new
type Item = { k: 'post'; p: FeedPost } | { k: 'more'; id: number; face: PostFace; n: number } | { k: 'seen' } | { k: 'note'; n: FollowNote }
const opened = reactive(new Set<number>())
const same = (a: FeedPost, b: FeedPost) => a.author.kind === b.author.kind && (a.author.kind === 'customer' ? a.author.handle === b.author.handle : a.brand_id === b.brand_id)
const items = computed(() => {
  const out: Item[] = [], ps = state.posts, ns = state.notes
  let lined = !seenAt.value || !!ask.who, fresh = false, ni = 0
  const line = (at: number) => {
    if (!lined && at <= seenAt.value) { lined = true; if (fresh) out.push({ k: 'seen' }) }
    if (at > seenAt.value) fresh = true
  }
  // the lines newer than a moment, before what is of that moment. A page's
  // lines go back to its last post; those of the last page to the end of the days.
  const notesTo = (at: number) => {
    for (; ni < ns.length && new Date(ns[ni].at).getTime() > at; ni++) { line(new Date(ns[ni].at).getTime()); out.push({ k: 'note', n: ns[ni] }) }
  }
  for (let i = 0; i < ps.length; i++) {
    const p = ps[i], at = new Date(p.at).getTime()
    notesTo(at)
    line(at)
    if (!p.tucked) { out.push({ k: 'post', p }); continue }
    let j = i
    while (j < ps.length && ps[j].tucked && same(ps[j], p)) j++
    if (opened.has(p.id)) for (let k = i; k < j; k++) out.push({ k: 'post', p: ps[k] })
    else out.push({ k: 'more', id: p.id, face: p.author, n: j - i })
    i = j - 1
  }
  if (!state.next) notesTo(-Infinity)
  return out
})
const tone = (f: PostFace) => 't' + [...f.name].reduce((n, c) => n + c.charCodeAt(0), 0) % 6
const ended = computed(() => state.done && !state.busy && !state.next && !state.error)

// more as the end comes near; a page that still leaves it in reach reads the next
const end = ref<HTMLElement | null>(null)
const next = () => state.next && !state.busy ? load(false) : undefined
const watcher = 'IntersectionObserver' in window
  ? new IntersectionObserver(es => { if (!state.error && es.some(e => e.isIntersecting)) void next() }, { rootMargin: '600px' }) : null
// the end is there once one is signed in, whenever that is
watch(end, (el, was) => { if (was) watcher?.unobserve(was); if (el) watcher?.observe(el) }, { flush: 'post' })
async function stillNear() {
  await nextTick()
  const el = end.value
  if (!el || !el.isConnected || state.busy || !state.next) return
  if (el.getBoundingClientRect().top < window.innerHeight + 600) void next()
}
onMounted(() => {
  document.title = t('fo.nav')
  void initCity()
  void loadStrip()
  void load(true)
})
onBeforeUnmount(() => watcher?.disconnect())
// signed in on another page and back: the page is theirs now. Signed out, or
// in as someone else, while it is kept: nothing of the one before stays (GS17,
// GS71), neither what they follow nor how far they had read.
const whose = () => customer.verified ? customer.phone || '?' : ''
watch(whose, (now, was) => {
  if (!was && !state.needLogin) return // the one it was opened for, now known
  if (was) {
    seq++; stripSeq++
    Object.assign(state, { posts: [], notes: [], next: '', busy: false, error: '', needLogin: false, done: false, following: 0 })
    Object.assign(ask, { filter: '', who: '' })
    strip.value = null; hadNotes.value = false; seenAt.value = 0; marked = 0; left = 0
    opened.clear()
  }
  if (now) void loadStrip()
  void load(true)
})

// a post's page goes to the one before and after in this order
const listed = () => keepOrder('follow', state.posts.map(p => p.id), state.next ? next : undefined)
watch(() => state.posts.map(p => p.id).join(',') + '|' + state.next, listed)
// kept while one looks at a post: back here it is as it was, unless one
// followed or let go of someone meanwhile. After ten minutes away it is a
// new visit: what was read then is under the line.
let left = 0, here = true
// moves: the follows and unfollows the list was read after
let moves = followMoves.n
function again() {
  moves = followMoves.n
  void loadStrip()
  void load(true)
}
onDeactivated(() => { left = Date.now(); here = false })
onActivated(() => {
  here = true
  document.title = t('fo.nav')
  listed()
  if (!left) return
  const visit = Date.now() - left >= 10 * 60e3 && !state.busy
  if (!visit && moves === followMoves.n) return
  if (visit) { left = 0; if (marked) { seenAt.value = marked; marked = 0 } }
  again()
})
// followed or let go of here: the faces and the numbers move with it. With
// nothing on the page yet (whom to follow stands there) the posts come too;
// a list being read is left as it is until one is back
watch(() => followMoves.n, () => {
  if (!here) return
  if (!state.posts.length) again()
  else void loadStrip()
})
// blocked, deleted or hidden from a post's sheet: out of the list with the
// lines "发布了…" of theirs, and the row is read again
const goneNote = (n: FollowNote) => gonePost({ id: 0, brand_id: n.brand_id, author: n.by })
watch(() => [fx.blocked, fx.dropped.length, fx.hiddenBrands.length], () => {
  state.posts = state.posts.filter(p => !gonePost(p))
  state.notes = state.notes.filter(n => !goneNote(n))
  void loadStrip()
})

const open = (p: FeedPost) => router.push(postTo(p.id, 'follow', 'follow'))
function card(v: CardView) { const to = cardLink(v); if (to) void router.push(to) }
function gone(p: FeedPost) { state.posts = state.posts.filter(x => x.id !== p.id) }
// the search is the plaza's: it looks in the city's posts
function search() { const q = typed.value.trim(); if (q) void router.push({ path: '/plaza', query: { q } }) }
const login = () => signedIn(router)
</script>

<template>
  <PlazaFrame channel="following" data-testid="following" :where="city?.name ?? t('pz.choose_city')" where-id="following-city" :country="city?.country"
    v-model="typed" query="" :placeholder="t('pz.search_ph')" search-id="following-search" @search="search" @clear="typed = ''" @where="choosing = !!cityList">
    <template v-if="wide && !state.needLogin" #sort>
      <div class="pz-seg" role="tablist" data-testid="follow-filters">
        <button v-for="k in FILTERS" :key="k" type="button" role="tab" :aria-selected="ask.filter === k" :class="{ on: ask.filter === k }" :data-filter="k || 'all'" @click="ask.filter = k">{{ t('fo.f.' + (k || 'all')) }}</button>
      </div>
    </template>
    <template v-if="wide && !state.needLogin" #info>
      <button v-if="hadNotes || !showNotes" type="button" class="fw-nt" :class="{ on: showNotes }" :aria-pressed="showNotes" :title="t('fo.nt.chip_t')" :aria-label="t('fo.nt.chip_t')"
        data-testid="follow-notes-toggle" @click="toggleNotes"><i aria-hidden="true"></i>{{ t('fo.nt.chip') }}</button>
      <router-link to="/plaza/following/list" class="fw-list" data-testid="follow-list-link">{{ t('fo.list') }} ›</router-link>
    </template>

    <div class="fw" :class="{ pc: wide, three: three }">
      <!-- from 1600 up one's numbers are on the left and whom to follow on the right (docs/PAGE_WIDTH.md) -->
      <aside v-if="three" class="fw-side" data-testid="following-left">
        <div class="card mine">
          <h3>{{ t('fo.pc_mine') }}<router-link to="/plaza/following/list" data-testid="following-manage">{{ t('fo.manage') }} ›</router-link></h3>
          <div class="nums">
            <router-link to="/plaza/following/list"><b>{{ count(strip?.following ?? 0) }}</b><small>{{ t('fo.n_following') }}</small></router-link>
            <router-link to="/plaza/following/list?tab=fans"><b>{{ count(strip?.fans ?? 0) }}</b><small>{{ t('fo.n_fans') }}</small></router-link>
          </div>
        </div>
        <RecoSide />
      </aside>
      <div class="fw-main">
        <template v-if="state.needLogin"><div class="pz-empty fw-empty" data-testid="following-login">
          <span class="ico"><svg viewBox="0 0 24 24" width="30" height="30" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M9 11.500a3.500 3.500 0 1 0 0-7 3.500 3.500 0 0 0 0 7zM2.500 20c.800-3.400 3.200-5.200 6.500-5.200s5.700 1.800 6.500 5.200M16 4.800a3.500 3.500 0 0 1 0 6.400M18.200 15.200c1.700.800 2.800 2.400 3.300 4.800" /></svg></span>
          <h3>{{ t('fo.login_t') }}</h3>
          <div class="acts"><button type="button" class="btn primary" data-testid="following-login-btn" @click="login">{{ t('me.login') }}</button>
            <router-link to="/plaza" class="btn">{{ t('fo.go_feed') }}</router-link></div>
        </div>
          <!-- the city's popular accounts for one not signed in (GS57) -->
          <FollowSuggest class="fw-sg" :city="city?.id" /></template>
        <template v-else>
          <FollowStrip v-if="strip?.accounts.length" :accounts="strip.accounts" :who="ask.who" :total="strip.following" @pick="w => { ask.who = w }" />
          <div v-if="!wide && state.following > 0" class="fw-bar">
            <nav class="pz-chips" data-testid="follow-filters">
              <button v-for="k in FILTERS" :key="k" type="button" :class="{ on: ask.filter === k }" :data-filter="k || 'all'" @click="ask.filter = k">{{ t('fo.f.' + (k || 'all')) }}</button>
              <button v-if="hadNotes || !showNotes" type="button" class="fw-nt" :class="{ on: showNotes }" :aria-pressed="showNotes" :title="t('fo.nt.chip_t')" :aria-label="t('fo.nt.chip_t')"
                data-testid="follow-notes-toggle" @click="toggleNotes"><i aria-hidden="true"></i>{{ t('fo.nt.chip') }}</button>
            </nav>
            <router-link to="/plaza/following/list" class="fw-list" data-testid="follow-list-link">{{ t('fo.list') }} ›</router-link>
          </div>
          <div v-if="only" class="fw-only" data-testid="follow-only">{{ t('fo.only', { name: nameOf(only) }) }}
            <button type="button" class="link" @click="ask.who = ''">{{ t('fo.only_x') }}</button></div>
          <div v-if="state.error" class="banner bad" data-testid="following-error">{{ state.error }}</div>

          <!-- following nobody yet (GS30) -->
          <div v-if="state.done && !state.following" class="pz-empty fw-empty" data-testid="following-empty">
            <span class="ico"><svg viewBox="0 0 24 24" width="30" height="30" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M9 11.500a3.500 3.500 0 1 0 0-7 3.500 3.500 0 0 0 0 7zM2.500 20c.800-3.400 3.200-5.200 6.500-5.200s5.700 1.800 6.500 5.200M16 4.800a3.500 3.500 0 0 1 0 6.400M18.200 15.200c1.700.800 2.800 2.400 3.300 4.800" /></svg></span>
            <h3>{{ t('fo.empty_t') }}</h3>
            <p>{{ t('fo.empty_s') }}</p>
            <p class="how">{{ t('fo.empty_how') }}</p>
            <div class="acts"><router-link to="/plaza" class="btn primary" data-testid="following-go-feed">{{ t('fo.go_feed') }}</router-link></div>
          </div>
          <template v-else>
            <div v-if="items.length" class="fw-posts" data-testid="following-posts">
              <template v-for="it in items" :key="it.k === 'post' ? 'p' + it.p.id : it.k === 'more' ? 'm' + it.id : it.k === 'note' ? 'n' + it.n.kind + it.n.id : 'seen'">
                <PostItem v-if="it.k === 'post'" :post="it.p" :slug="it.p.author.slug ?? ''" src="follow" enter @card="card" @open="open(it.p)" @gone="gone(it.p)" />
                <button v-else-if="it.k === 'more'" type="button" class="fw-more" data-testid="follow-tucked" :data-n="it.n" @click="opened.add(it.id)">
                  {{ t('fo.tucked', { name: nameOf(it.face), n: it.n }) }} ›</button>
                <router-link v-else-if="it.k === 'note'" :to="noteTo(it.n)" class="fw-note" data-testid="follow-note" :data-kind="it.n.kind">
                  <span class="av" :class="[it.n.by.kind === 'brand' ? 'sq' : tone(it.n.by)]" :style="it.n.by.kind === 'brand' && it.n.by.color && !avatarOf(it.n.by) ? { background: it.n.by.color } : {}">
                    <img v-if="avatarOf(it.n.by)" :src="avatarOf(it.n.by)" alt="" loading="lazy" /><template v-else>{{ [...nameOf(it.n.by)][0] ?? '' }}</template></span>
                  <span class="tx">{{ t('fo.nt.' + it.n.kind, { name: nameOf(it.n.by), title: it.n.title }) }}</span>
                  <small>{{ when(it.n.at) }}</small><span class="go" aria-hidden="true">›</span>
                </router-link>
                <div v-else class="fw-seen" data-testid="follow-seen-line">{{ t('fo.seen_line') }}</div>
              </template>
            </div>
            <!-- the end of the days: nothing is hidden further down (GS29) -->
            <div v-if="ended && items.length && !ask.who" class="fw-end" data-testid="following-end">
              <span class="ok"><svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="m5 12.500 4.500 4.500L19 7.500" /></svg></span>
              <b>{{ t('fo.end_t') }}</b>
              <small>{{ t('fo.end_s', { n: state.days }) }}</small>
              <router-link to="/plaza" class="btn" data-testid="following-go-feed">{{ t('fo.go_feed') }}</router-link>
            </div>
            <div v-else-if="ended && !items.length" class="pz-empty fw-empty" data-testid="following-quiet">
              <template v-if="ask.who || ask.filter"><p class="quiet">{{ t('fo.none_here') }}</p></template>
              <template v-else>
                <h3>{{ t('fo.quiet_t', { n: state.days }) }}</h3>
                <p>{{ t('fo.quiet_s') }}</p>
                <div class="acts"><router-link to="/plaza" class="btn primary" data-testid="following-go-feed">{{ t('fo.go_feed') }}</router-link></div>
              </template>
            </div>
          </template>
          <!-- whom to follow (GS57): following nobody yet, and on a phone under "都看完了"; a computer has it at the side -->
          <FollowSuggest v-if="state.done && (!state.following || (!wide && ended && !ask.who && !ask.filter))" class="fw-sg" :city="city?.id" :explain="!state.following" />
          <div ref="end" class="end">
            <button v-if="state.next" type="button" class="btn" :disabled="state.busy" data-testid="following-more" @click="next()">{{ t('fd.more') }}</button>
          </div>
        </template>
      </div>

      <!-- a computer: one's own numbers beside the list (效果图 06) -->
      <aside v-if="wide && !state.needLogin && strip" class="fw-side" data-testid="following-side">
        <div v-if="!three" class="card mine">
          <h3>{{ t('fo.pc_mine') }}<router-link to="/plaza/following/list" data-testid="following-manage">{{ t('fo.manage') }} ›</router-link></h3>
          <div class="nums">
            <router-link to="/plaza/following/list"><b>{{ count(strip.following) }}</b><small>{{ t('fo.n_following') }}</small></router-link>
            <router-link to="/plaza/following/list?tab=fans"><b>{{ count(strip.fans) }}</b><small>{{ t('fo.n_fans') }}</small></router-link>
          </div>
        </div>
        <RecoSide v-if="!three" />
        <FollowSuggest v-if="state.following" :city="city?.id" compact />
      </aside>
    </div>

    <template #cities><PlazaCities v-if="choosing && cityList" :list="cityList" :chosen="city?.id ?? 0" @pick="pickCity" @close="choosing = false" /></template>
    <template #after>
      <FeedDialogs />
    </template>
  </PlazaFrame>
</template>

<style scoped>
.fw { display: grid; gap: 10px; min-width: 0; }
.fw-main { display: grid; gap: 10px; align-content: start; min-width: 0; }
.fw-sg { margin: 0 2px; }
.fw-bar { display: flex; align-items: center; gap: 8px; min-width: 0; }
.fw-bar .pz-chips { flex: 1 1 auto; min-width: 0; }
.fw-list { flex: none; color: var(--red); font-size: 13.5px; text-decoration: none; white-space: nowrap; }
.fw-only { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 8px 12px; border-radius: 10px; background: var(--gold-soft); color: var(--red-deep); font-size: 13.5px; }
.fw-only .link { border: 0; background: none; color: var(--red); font: inherit; font-weight: 600; cursor: pointer; padding: 2px 4px; white-space: nowrap; }
/* min-width: a line of one row (.fw-note) is cut at the column's width, never makes the column wider */
.fw-posts { margin: 0 -10px; background: var(--paper); min-width: 0; }
.fw-posts :deep(.fp:last-child) { border-bottom: 0; }
.fw-more { display: block; width: 100%; border: 0; border-bottom: 1px solid #f1e7da; background: var(--paper); color: #2f6ea3; font: inherit; font-size: 14px; text-align: start; padding: 12px 16px 12px 72px; cursor: pointer; }
.fw-note { display: flex; align-items: center; gap: 12px; padding: 9px 16px; border-bottom: 1px solid #f1e7da; background: var(--paper); color: #5c4638; font-size: 14px; text-decoration: none; min-width: 0; }
.fw-note .av { flex: none; width: 32px; height: 32px; margin: 0 6px; border-radius: 50%; background: #c98b4a; color: #fff; display: grid; place-items: center; overflow: hidden; font-size: 14px; font-weight: 700; }
.fw-note .av.sq { border-radius: 9px; background: var(--red); }
.fw-note .av img { width: 100%; height: 100%; object-fit: cover; }
.fw-note .av.t0 { background: #6f8f3a; } .fw-note .av.t1 { background: #2f6ea3; } .fw-note .av.t2 { background: #b4584a; }
.fw-note .av.t3 { background: #8a6a2b; } .fw-note .av.t4 { background: #5d6fa8; } .fw-note .av.t5 { background: #3f8a7a; }
.fw-note .tx { flex: 1 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fw-note small { flex: none; color: var(--muted); font-size: 12px; }
.fw-note .go { flex: none; color: #c3a98c; font-size: 18px; line-height: 1; }
.fw-nt { flex: none; display: inline-flex; align-items: center; gap: 5px; border: 1px solid #e3d3bd; border-radius: 999px; background: none; color: #7a6453; font: inherit; font-size: 13px; padding: 4px 11px; cursor: pointer; white-space: nowrap; }
.fw-nt i { width: 13px; height: 13px; border-radius: 3px; border: 1.5px solid #c3a98c; display: inline-block; position: relative; }
.fw-nt.on { color: var(--red-deep); border-color: #e0b98c; background: var(--gold-soft); }
.fw-nt.on i { border-color: var(--red); background: var(--red); }
.fw-nt.on i::after { content: ""; position: absolute; inset-inline-start: 3px; top: 0; width: 3.5px; height: 7px; border: solid #fff; border-width: 0 1.6px 1.6px 0; transform: rotate(45deg); }
.fw-seen { display: flex; align-items: center; gap: 12px; padding: 12px 18px; background: var(--bg); color: #a8623a; font-size: 12.5px; }
.fw-seen::before, .fw-seen::after { content: ""; flex: 1; height: 1px; background: #e6c9a8; }
.fw-end { display: grid; justify-items: center; gap: 6px; padding: 26px 18px 8px; text-align: center; }
.fw-end .ok { width: 44px; height: 44px; border-radius: 50%; background: #e3efe2; color: #3d7a4a; display: grid; place-items: center; }
.fw-end b { font-size: 16px; }
.fw-end small { color: var(--muted); font-size: 13px; }
.fw-end .btn { margin-top: 8px; color: var(--red); border-color: var(--red); }
.fw-empty .ico { width: 68px; height: 68px; border-radius: 50%; background: var(--gold-soft); color: #a8752a; display: grid; place-items: center; margin-bottom: 4px; }
.fw-empty .how { font-size: 12.5px; }
.quiet { padding: 30px 0; }
.end { display: grid; place-items: center; padding: 10px 0 8px; min-height: 20px; }
@media (min-width: 768px) {
  .fw-posts { margin: 0; border-radius: 14px; overflow: hidden; box-shadow: 0 3px 12px rgba(90, 40, 15, .06); }
  .fw-main { max-width: 680px; width: 100%; margin: 0 auto; }
}
/* a computer: as wide as the channels over it (pageWidth.css), the list with
   one's numbers beside it; in three from 1600 up, so a line stays readable */
.fw.pc { grid-template-columns: minmax(0, 1fr) 300px; gap: 24px; align-items: start; }
.fw.pc.three { grid-template-columns: 280px minmax(0, 1fr) 320px; }
.fw.pc .fw-main { margin: 0; max-width: none; }
.fw.pc > .fw-main:only-child { grid-column: 1 / -1; }
.fw.pc > .fw-main:only-child .fw-sg { width: 100%; max-width: 760px; margin: 0 auto; }
.fw-side { position: sticky; top: 16px; display: grid; gap: 14px; }
.mine h3 { margin: 0 0 10px; font-size: 15px; display: flex; align-items: center; justify-content: space-between; }
.mine h3 a { font-size: 13px; font-weight: 400; color: var(--red); text-decoration: none; }
.nums { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.nums a { display: grid; justify-items: center; gap: 2px; padding: 8px 0; border-radius: 10px; background: #fbf4e8; color: var(--ink); text-decoration: none; }
.nums b { font-size: 20px; }
.nums small { font-size: 12.5px; color: var(--muted); }
</style>
