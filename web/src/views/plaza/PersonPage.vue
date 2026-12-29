<script setup lang="ts">
// A customer's page (docs/FEED_PLAZA_DESIGN.md §9.1), drawn as WeChat's
// "个人相册" (docs/PROFILE_MOMENTS_DESIGN.md §6, mockup 02): the cover with
// the name and the picture on it, the line about themselves and the city
// (if they show it), posts and likes, then the posts by day; "吃过的店" if
// they turned it on, and what they sell. Under the line: 关注 · 粉丝 · 获赞 and
// the follow button (docs/FOLLOW_DESIGN.md §6, §10); the numbers open the
// lists when they are one's own or made public. A page kept to oneself shows the
// picture, the name, the cover and the line only. "…" reports the page or
// blocks them; one's own page leads to the profile and the privacy settings.
// On a computer the cover, picture, name and numbers are a card on the left,
// and the days beside it; a post opens over the page (docs/PLAZA_PC_DESIGN.md §11).
import { computed, defineAsyncComponent, onActivated, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../../i18n'
import { count, type FollowState } from '../../follows'
import { blockPerson, personPage, plazaError, type PersonPage as Page } from '../../plaza'
import { over, overList, overTo } from '../../plazaOverlay'
import { wide } from '../../wide'
import { avatarOf } from '../../posts'
import { storePath } from '../../site'
import { opsAboutPath, opsTakedownPath } from '../../ops'
import { opsChatError, opsChatPath, startOpsChat } from '../../opsChat'
import FeedDialogs from '../feed/FeedDialogs.vue'
import { blocked, fx, gonePost, note, reportIt, signedIn, unblocked } from '../feed/feed'
import CustomerNav from '../me/CustomerNav.vue'
import CustomerTabs from '../me/CustomerTabs.vue'
import { personListings, type ListingCard } from '../../market'
import { mall } from '../../mall'
import ListingGrid from '../market/ListingGrid.vue'
import MomentsAlbum from '../profile/MomentsAlbum.vue'
import '../profile/pfStrings'
import LevelBadge from '../../level/LevelBadge.vue'
import OpsBadge from '../ops/OpsBadge.vue'
import { lvRing } from '../../level/look'
import FollowButton from './FollowButton.vue'
import { openedByLink, shareLink } from '../../followStore'
import { dmError, dmPath, startDM } from '../../dm'
import type { ProfileCardIn } from './profilePoster'

// 分享主页 (GS88): the sheet and what draws the poster come when it is opened
const ProfileShare = defineAsyncComponent(() => import('./ProfileShare.vue'))

const props = defineProps<{ handle: string }>()
const router = useRouter()
const page = ref<Page | null>(null)
const error = ref(''), busy = ref(false), menu = ref(false)
const route = useRoute()
const tab = ref<'posts' | 'stores' | 'selling'>(route.query.tab === 'selling' ? 'selling' : 'posts')
// what they sell in the second-hand channel (docs/SECONDHAND_JOBS_DESIGN.md §13)
const sells = ref<ListingCard[] | null>(null)
async function loadSells() {
  if (sells.value) return
  try { sells.value = (await personListings(props.handle, mall.loc?.lat ?? undefined, mall.loc?.lng ?? undefined)).listings } catch { sells.value = [] }
}
watch(() => [tab.value, page.value?.selling ?? 0, page.value?.hidden] as const, ([tb, n, hid]) => { if (n && (tb === 'selling' || hid)) void loadSells() })

// Each load knows which person and which turn it was for: an answer for
// another page, or an older one, is dropped. "更多" that fails keeps the page
// and says so in a note; the error bar is only for the page itself (F11a-16).
let seq = 0
// where a follow pressed here comes from: the page itself, or the shared link it was opened by
const by = ref<'page' | 'link'>('page')
async function load(more = false) {
  const n = ++seq, who = props.handle
  by.value = openedByLink(who) ? 'link' : 'page'
  busy.value = true
  if (!more) error.value = ''
  try {
    const p = await personPage(who, more && page.value ? page.value.grid.length : 0)
    if (n !== seq || who !== props.handle) return
    page.value = more && page.value ? { ...p, grid: [...page.value.grid, ...p.grid] } : p
    document.title = p.name
  } catch (e) {
    if (n !== seq) return
    if (more && page.value) note(plazaError(e))
    else error.value = plazaError(e)
  } finally { if (n === seq) busy.value = false }
}
onMounted(() => load())
watch(() => props.handle, () => { page.value = null; sells.value = null; void load() })
// the window over the page goes through the posts in this order
function listed() {
  const p = page.value
  if (p) overList('p', p.grid.map(x => x.id), p.more ? () => load(true) : undefined)
}
watch(() => [page.value?.grid.length, page.value?.more], listed)
onActivated(() => { if (page.value) document.title = page.value.name; listed() })

const face = computed(() => page.value ? { kind: 'customer' as const, name: page.value.name, handle: page.value.handle, avatar: page.value.avatar } : null)
const pic = computed(() => face.value ? avatarOf(face.value) : '')
const initial = computed(() => [...(page.value?.name ?? '')][0] ?? '')
// the colour of their picture in a group's chat and on their card
const tone = computed(() => 't' + [...(page.value?.name ?? '')].reduce((n, c) => n + c.charCodeAt(0), 0) % 6)
// the poster of the page: the numbers the page shows, 粉丝 first (GS88)
const TONES = ['#6f8f3a', '#2f6ea3', '#b4584a', '#8a6a2b', '#5d6fa8', '#3f8a7a']
const sharing = ref(false)
const card = computed<ProfileCardIn | null>(() => {
  const p = page.value
  if (!p || p.hidden) return null
  return { name: p.name, pic: pic.value, color: TONES[Number(tone.value.slice(1))], line: p.bio || '', fans: p.follow?.followers, following: p.follow?.following, likes: p.likes,
    link: shareLink(`${location.origin}/u/${encodeURIComponent(p.handle)}`) }
})
// the two lists: one's own, or theirs once they made them public (GS17)
const listTo = (tab: 'people' | 'fans') => {
  const p = page.value
  if (!p || !(p.mine || p.follow?.lists)) return ''
  return (p.mine ? '/plaza/following/list' : `/u/${encodeURIComponent(p.handle)}/follows`) + (tab === 'fans' ? '?tab=fans' : '')
}
function followed(st: FollowState) {
  const p = page.value, f = p?.follow
  if (f) Object.assign(f, { followed: st.followed, follows_me: !!st.follows_me, followers: st.followers, starred: st.followed && !!f.starred })
  // two who follow each other may write in private (GS13); whether they
  // still may once one lets go is asked when the button is pressed
  if (p && st.followed && st.follows_me && !p.dm) p.dm = { can: true }
}
// 私聊: the chat with them, begun if there is none; nothing is sent yet
const chatting = ref(false)
async function chat() {
  if (chatting.value || !page.value) return
  chatting.value = true
  try { void router.push(dmPath((await startDM(page.value.handle)).id)) } catch (e) { note(dmError(e)) } finally { chatting.value = false }
}

function back() { if (window.history.state?.back) router.back(); else void router.replace('/plaza') }
const postTo = (id: number) => overTo(route, `/p/${id}`, { from: 'person' })
function report() { menu.value = false; void reportIt(router, 'person', 0, '', props.handle) }
// 私聊 an account of the platform (docs/OPS_API_DESIGN.md YY52): the chat, begun if there is none; nothing is sent yet
async function opsChat() {
  if (chatting.value || !(await signedIn(router))) return
  chatting.value = true
  try { void router.push(opsChatPath((await startOpsChat(props.handle)).id)) } catch (e) { note(opsChatError(e)) } finally { chatting.value = false }
}
async function block(on: boolean) {
  menu.value = false
  if (!(await signedIn(router))) return
  if (on && !confirm(t('pz.block_confirm'))) return
  try {
    await blockPerson(props.handle, on)
    if (on) blocked(props.handle); else unblocked(props.handle) // the lists kept underneath
    note(t(on ? 'pz.blocked' : 'pz.unblocked'))
    await load()
  } catch (e) { note(plazaError(e)) }
}
// blocked from the report sheet: the page says so
watch(() => fx.blocked, h => { if (h === props.handle) void load() })
// a post deleted in the window over the page leaves the grid too (F11a-8)
watch(() => fx.dropped.length, () => {
  const p = page.value
  if (p && p.grid.some(x => gonePost(x))) p.grid = p.grid.filter(x => !gonePost(x))
})
// an account of the platform is "not seen" rather than blocked (docs/OPS_API_DESIGN.md YY18): the same list
const blockWord = computed(() => page.value?.ops ? t(page.value.blocked ? 'ops.see_again' : 'ops.no_see') : t(page.value?.blocked ? 'pz.unblock' : 'pz.block'))
</script>

<template>
  <div class="person warm" data-testid="person-page" :data-handle="handle">
    <CustomerNav active="plaza" />
    <div class="ph-wrap">
    <div class="ph-side">
    <router-link v-if="wide" to="/plaza" class="ph-back" data-testid="person-back">
      <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg>{{ t('pz.back_plaza') }}</router-link>
    <header class="ph-top">
      <div class="ph-cover" :class="{ none: !page?.cover }" data-testid="person-cover">
        <img v-if="page?.cover" :src="page.cover" alt="" />
        <div v-if="!wide" class="bar">
          <button type="button" :aria-label="t('back')" data-testid="person-back" @click="back">
            <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
          <span class="grow"></span>
          <button v-if="card" type="button" :aria-label="t('fo.ps.title')" data-testid="person-share" @click="sharing = true">
            <svg viewBox="0 0 24 24" width="21" height="21" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 15V4M8 7.5 12 3.5l4 4M5 12.5V19a1.5 1.5 0 0 0 1.5 1.5h11A1.5 1.5 0 0 0 19 19v-6.5" /></svg></button>
          <span v-if="page && !page.mine" class="menu-wrap">
            <button type="button" :aria-label="t('fd.report')" data-testid="person-more" @click="menu = !menu">⋯</button>
            <span v-if="menu" class="menu">
              <button type="button" data-testid="person-report" @click="report">{{ t('pz.report_page') }}</button>
              <button data-help="pp-block" type="button" data-testid="person-block" @click="block(!page.blocked)">{{ blockWord }}</button>
            </span>
          </span>
        </div>
        <b v-if="page && !wide" class="cv-name" data-testid="person-name">{{ page.name }} <LevelBadge :lv="page.lv" /><OpsBadge :tag="page.ops" page link /></b>
        <span v-if="page" class="av" :class="tone" :style="lvRing(page.lv)"><img v-if="pic" :src="pic" alt="" /><template v-else>{{ initial }}</template></span>
      </div>
      <div v-if="page" class="who">
        <b v-if="wide" class="nm" data-testid="person-name">{{ page.name }} <LevelBadge :lv="page.lv" /><OpsBadge :tag="page.ops" page link /></b>
        <!-- an account of the platform: said at the top whatever its label (docs/OPS_API_DESIGN.md YY13) -->
        <div v-if="page.ops" class="ops-note" data-testid="person-ops">
          <p>{{ t('ops.page_note') }}</p>
          <p v-if="page.ops.intro" data-testid="person-ops-intro">{{ page.ops.intro }}</p>
          <small>{{ t('ops.page_team', { team: t('ops.team') }) }}<template v-if="page.ops.topic"> · {{ t('ops.topic', { topic: page.ops.topic }) }}</template><template v-if="page.ops.old_name"> · {{ t('ops.old_name', { name: page.ops.old_name }) }}</template></small>
          <span class="ops-go"><router-link :to="opsAboutPath" data-testid="person-ops-about">{{ t('ops.about_link') }} ›</router-link>
            <router-link :to="{ path: opsTakedownPath, query: { kind: 'account', handle: page.handle } }" data-testid="person-ops-takedown">{{ t('ops.td.short') }} ›</router-link></span>
        </div>
        <p v-if="page.bio || page.city" class="bio"><span v-if="page.bio" data-testid="person-bio">{{ page.bio }}</span><template v-if="page.bio && page.city"> · </template><span v-if="page.city" data-testid="person-city">📍 {{ page.city }}</span></p>
      </div>
      <div v-if="page && !page.hidden" class="stats" data-testid="person-stats">
        <template v-if="page.follow">
          <component :is="listTo('people') ? 'router-link' : 'span'" :to="listTo('people')" data-testid="person-following"><b>{{ count(page.follow.following) }}</b><small>{{ t('fo.n_following') }}</small></component>
          <component :is="listTo('fans') ? 'router-link' : 'span'" :to="listTo('fans')" data-testid="person-fans"><b>{{ count(page.follow.followers) }}</b><small>{{ t('fo.n_fans') }}</small></component>
        </template>
        <span><b>{{ count(page.likes) }}</b><small>{{ t('pf.likes') }}</small></span>
      </div>
      <div v-if="page && !page.mine && page.ops && !page.blocked" class="mine fo oc">
        <button type="button" class="btn small" :disabled="chatting" data-testid="person-ops-chat" @click="opsChat">{{ t('oc.go') }}</button>
      </div>
      <div v-if="page && !page.mine && page.follow?.can" class="mine fo">
        <FollowButton kind="person" :id="page.handle" :name="page.name" :followed="page.follow.followed" :follows-me="page.follow.follows_me" :starred="page.follow.starred"
          :closed="page.follow.can === 'closed'" :source="by" menu wide @change="followed" @star="on => { if (page?.follow) page.follow.starred = on }" />
        <button v-if="page.dm?.can" type="button" class="btn small dm" :disabled="chatting" data-testid="person-chat" @click="chat">{{ t('dm.go') }}</button>
      </div>
      <div v-if="page?.mine" class="mine">
        <router-link to="/me/profile" class="btn small" data-testid="person-edit">{{ t('pz.edit_profile') }}</router-link>
        <router-link to="/me/privacy" class="btn small" data-testid="person-privacy">{{ t('pz.privacy') }}</router-link>
        <button v-if="wide && card" type="button" class="btn small" data-testid="person-share" @click="sharing = true">{{ t('fo.ps.go') }}</button>
      </div>
      <div v-else-if="page && wide" class="mine acts">
        <button v-if="card" type="button" class="btn small" data-testid="person-share" @click="sharing = true">{{ t('fo.ps.go') }}</button>
        <button data-help="pp-block" type="button" class="btn small" data-testid="person-block" @click="block(!page.blocked)">{{ blockWord }}</button>
        <button type="button" class="btn small" data-testid="person-report" @click="report">{{ t('pz.report_page') }}</button>
      </div>
    </header>
    </div>

    <main class="ph-body">
      <div v-if="error" class="banner bad" data-testid="person-error">{{ error }}</div>
      <template v-else-if="page">
        <div v-if="page.blocked" class="blocked" data-testid="person-blocked">{{ t('pz.you_blocked') }}
          <button type="button" class="btn small" @click="block(false)">{{ t('pz.unblock') }}</button></div>
        <!-- kept to oneself (Q14) -->
        <div v-if="page.hidden" class="closed" data-testid="person-hidden">
          <span class="lock"><svg viewBox="0 0 24 24" width="30" height="30" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M7 10.5V8a5 5 0 0 1 10 0v2.5M5.5 10.5h13v10h-13zM12 14.5v2.5" /></svg></span>
          <b>{{ t('pz.no_page') }}</b>
          <small>{{ t('pz.no_page_sub') }}</small>
          <div class="rows">
            <button type="button" @click="report">⚑ {{ t('pz.report_page') }}</button>
            <button type="button" @click="block(!page.blocked)">⦸ {{ page.blocked ? t('pz.unblock') : t('pz.block') }}<small>{{ t('pz.block_sub') }}</small></button>
          </div>
        </div>
        <div v-if="page.hidden && page.selling && sells?.length" data-testid="person-selling">
          <h3 class="sellh">{{ t('xz.my.selling') }} {{ page.selling }}</h3>
          <ListingGrid :items="sells" :seller="false" over />
        </div>
        <!-- the tabs only on a page that is not kept to oneself (F11a-4) -->
        <template v-if="!page.hidden">
          <nav class="tabs">
            <button type="button" :class="{ on: tab === 'posts' }" data-testid="person-tab-posts" @click="tab = 'posts'">{{ t('pz.posts_n') }} {{ page.posts }}</button>
            <button v-if="page.stores.length" type="button" :class="{ on: tab === 'stores' }" data-testid="person-tab-stores" @click="tab = 'stores'">{{ t('pz.stores_eaten') }} {{ page.stores.length }}</button>
            <button v-if="page.selling" type="button" :class="{ on: tab === 'selling' }" data-testid="person-tab-selling" @click="tab = 'selling'">{{ t('xz.my.selling') }} {{ page.selling }}</button>
          </nav>
          <p v-if="page.visibility === 'month' && !page.mine" class="muted small month">{{ t('pz.month_only') }}</p>
          <template v-if="tab === 'posts'">
            <p v-if="!page.grid.length" class="muted none">{{ t('pz.no_posts') }}</p>
            <MomentsAlbum v-else :posts="page.grid" :to="postTo" data-testid="person-grid" />
            <div v-if="page.more" class="more"><button type="button" class="btn" :disabled="busy" @click="load(true)">{{ t('fd.more') }}</button></div>
          </template>
          <div v-else-if="tab === 'selling'" data-testid="person-selling">
            <p v-if="!sells" class="muted none">{{ t('loading') }}</p>
            <ListingGrid v-else :items="sells" :seller="false" over />
          </div>
          <div v-else class="stores" data-testid="person-stores">
            <router-link v-for="s in page.stores" :key="s.slug" :to="storePath(s.slug ?? '')" class="st">
              <span class="lg" :style="s.color && !s.logo ? { background: s.color } : {}"><img v-small="60" v-if="s.logo" :src="s.logo" alt="" /><template v-else>{{ [...s.name][0] }}</template></span>
              <b>{{ s.name }}</b></router-link>
          </div>
        </template>
      </template>
      <p v-else class="muted none">{{ t('loading') }}</p>
    </main>
    </div>
    <CustomerTabs active="plaza" />
    <FeedDialogs v-if="!over.open" />
    <ProfileShare v-if="sharing && card" :card="card" :file="`${handle}.png`" @close="sharing = false" />
  </div>
</template>

<style scoped>
.sellh { margin: 16px 0 8px; font-size: 15px; }
.person { min-height: 100vh; padding-bottom: calc(var(--tabbar-h) + 24px); }
.ph-top { background: var(--paper); padding-bottom: 14px; }
/* the cover: their picture, or the warm pattern; the name and the picture on it */
.ph-cover { position: relative; aspect-ratio: 3 / 2; max-height: 300px; width: 100%; background: var(--red-bg); }
.ph-cover > img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; display: block; }
.ph-cover::after { content: ""; position: absolute; inset: auto 0 0; height: 45%; background: linear-gradient(transparent, rgba(0, 0, 0, .35)); pointer-events: none; }
.ph-cover.none::after { display: none; }
.bar { position: absolute; inset: 0 0 auto; z-index: 2; display: flex; align-items: center; height: 48px; padding: 0 4px; background: linear-gradient(rgba(0, 0, 0, .28), transparent); }
.bar button { border: 0; background: none; color: #fff; width: 44px; height: 44px; cursor: pointer; font-size: 20px; display: grid; place-items: center; filter: drop-shadow(0 1px 2px rgba(0, 0, 0, .4)); }
.grow { flex: 1; }
.menu-wrap { position: relative; }
.menu { position: absolute; inset-inline-end: 4px; top: 40px; z-index: 5; background: #fff; border-radius: 8px; box-shadow: 0 6px 20px rgba(0, 0, 0, .18); padding: 4px; display: grid; filter: none; }
.menu button { color: var(--ink); width: auto; height: auto; padding: 9px 18px; white-space: nowrap; font-size: 14px; display: block; text-align: start; filter: none; }
.cv-name { position: absolute; z-index: 1; bottom: 12px; inset-inline-end: 112px; inset-inline-start: 16px; text-align: end; color: #fff; font-size: 20px; font-weight: 700; text-shadow: 0 1px 4px rgba(0, 0, 0, .55); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.av { position: absolute; z-index: 1; inset-inline-end: 16px; bottom: -30px; width: 84px; height: 84px; border-radius: 14px; border: 3px solid #fff; background: #c98b4a; color: #fff; display: grid; place-items: center; font-size: 34px; font-weight: 700; overflow: hidden; box-shadow: 0 3px 10px rgba(0, 0, 0, .18); }
.av img { width: 100%; height: 100%; object-fit: cover; }
.av.t0 { background: #6f8f3a; } .av.t1 { background: #2f6ea3; } .av.t2 { background: #b4584a; }
.av.t3 { background: #8a6a2b; } .av.t4 { background: #5d6fa8; } .av.t5 { background: #3f8a7a; }
.who { padding: 38px 18px 0; text-align: end; max-width: 960px; margin: 0 auto; }
.bio { margin: 0; color: var(--muted); font-size: 14px; overflow-wrap: anywhere; }
.stats { display: flex; justify-content: flex-end; gap: 22px; padding: 8px 18px 0; max-width: 960px; margin: 0 auto; }
.stats > * { display: flex; align-items: baseline; gap: 4px; color: var(--ink); text-decoration: none; }
.mine.fo { padding-top: 12px; }
.mine.oc .btn { min-width: 96px; }
.mine.fo :deep(.fb-wrap) { max-width: 260px; }
.mine.fo .dm { flex: none; align-self: stretch; border-radius: 999px; padding: 0 18px; }
.stats b { font-size: 17px; }
.stats small { font-size: 13px; color: var(--muted); }
.mine { display: flex; justify-content: flex-end; gap: 8px; padding: 12px 18px 0; max-width: 960px; margin: 0 auto; }
.mine .btn { border-color: #d9c7ae; color: var(--ink); background: none; border-radius: 999px; }
.ph-body { max-width: 960px; margin: 0 auto; }
.tabs { display: flex; gap: 24px; padding: 0 18px; background: var(--paper); border-bottom: 1px solid var(--line); }
.tabs button { border: 0; background: none; padding: 12px 0; cursor: pointer; color: var(--muted); font-size: 15px; position: relative; }
.tabs button.on { color: var(--ink); font-weight: 600; }
.tabs button.on::after { content: ""; position: absolute; left: 50%; bottom: 4px; width: 18px; height: 3px; margin-left: -9px; border-radius: 2px; background: var(--red); }
.month { padding: 8px 18px 0; margin: 0; }
.more { display: grid; place-items: center; padding: 14px; }
.none { text-align: center; padding: 40px 0; }
.stores { display: grid; gap: 8px; padding: 12px; }
.st { display: flex; align-items: center; gap: 10px; background: var(--paper); border-radius: 12px; padding: 10px 12px; color: var(--ink); }
.lg { width: 40px; height: 40px; border-radius: 10px; background: var(--red); color: #fff; display: grid; place-items: center; overflow: hidden; font-weight: 700; }
.lg img { width: 100%; height: 100%; object-fit: cover; }
.blocked { display: flex; align-items: center; justify-content: space-between; gap: 10px; margin: 12px; padding: 10px 14px; background: var(--gold-soft); border-radius: 10px; }
.closed { display: grid; justify-items: center; gap: 8px; padding: 48px 20px; text-align: center; }
.lock { width: 76px; height: 76px; border-radius: 50%; background: #efe3d1; color: var(--muted); display: grid; place-items: center; }
.closed b { font-size: 17px; }
.closed small { color: var(--muted); }
.rows { width: 100%; max-width: 420px; margin-top: 20px; background: var(--paper); border-radius: 12px; padding: 0 14px; text-align: start; }
.rows button { display: flex; align-items: center; gap: 8px; width: 100%; border: 0; border-bottom: 1px solid var(--line); background: none; padding: 14px 0; cursor: pointer; font-size: 15px; color: var(--ink); }
.rows button:last-child { border-bottom: 0; }
.rows small { margin-inline-start: auto; color: var(--muted); font-size: 12px; }
@media (min-width: 768px) {
  .person { padding-bottom: 40px; }
  .ph-top { border-radius: 0 0 16px 16px; overflow: hidden; }
}
/* a computer: the card on the left with the cover on top, the days beside it */
@media (min-width: 1024px) {
  .ph-wrap { max-width: 1060px; margin: 0 auto; padding: 20px 24px 0; display: grid; grid-template-columns: 300px minmax(0, 720px); justify-content: center; gap: 24px; align-items: start; }
  .ph-side { position: sticky; top: 16px; display: grid; gap: 10px; }
  .ph-back { display: inline-flex; align-items: center; gap: 4px; color: var(--muted); font-size: 14px; text-decoration: none; justify-self: start; }
  .ph-back:hover { color: var(--red); }
  .ph-top { border-radius: 16px; padding: 0 0 20px; box-shadow: 0 3px 12px rgba(90, 40, 15, .08); overflow: visible; }
  .ph-cover { border-radius: 16px 16px 0 0; }
  .ph-cover > img { border-radius: inherit; }
  .ph-cover::after { display: none; }
  .av { inset-inline-end: auto; left: 50%; margin-left: -46px; bottom: -46px; width: 92px; height: 92px; }
  [dir="rtl"] .av { left: auto; right: 50%; margin-left: 0; margin-right: -46px; }
  .who { padding: 54px 20px 0; text-align: center; display: grid; gap: 6px; max-width: none; }
  .who .nm { font-size: 20px; overflow-wrap: anywhere; }
  .stats { justify-content: center; padding: 14px 0 0; max-width: none; }
  .mine { justify-content: center; flex-wrap: wrap; padding: 16px 0 0; max-width: none; }
  .mine.acts .btn { color: var(--muted); }
  .mine.fo { padding: 16px 24px 0; }
  .mine.fo :deep(.fb-wrap) { max-width: none; }
  .ph-body { max-width: none; margin: 0; min-width: 0; }
  .tabs { background: none; padding: 0 2px; margin-bottom: 12px; }
}
.ops-note { margin: 8px 0 4px; padding: 10px 12px; border-radius: 10px; background: #f5f0fd; border: 1px solid #e2d6f6; color: #3f2570; font-size: 13px; line-height: 1.55; display: grid; gap: 4px; text-align: start; }
.ops-note p { margin: 0; }
.ops-note small { color: #6d5a93; font-size: 12px; }
.ops-note a { color: #5b2fa6; font-weight: 600; font-size: 12.5px; }
.ops-go { display: flex; gap: 14px; flex-wrap: wrap; }
</style>
