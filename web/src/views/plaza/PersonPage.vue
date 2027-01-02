<script setup lang="ts">
// A customer's page (docs/FEED_PLAZA_DESIGN.md §9.1), laid out as
// docs/PERSON_PAGE_DESIGN.md says (plan A): a card with the cover, the picture,
// the name, the city (if they show it), the line about themselves and 关注 · 粉丝
// · 获赞 (docs/FOLLOW_DESIGN.md §6, §10: the numbers open the lists when they are
// one's own or made public), then the posts by day with their pictures large;
// "吃过的店" if they turned it on, and what they sell. A page kept to oneself
// shows the picture, the name, the cover and the line only. "⋯" reports the
// page or blocks them; one's own page leads to the profile, the cover and the
// privacy settings, and to writing. On a computer the card is on the left and
// what they sell and whom else to follow on the right (from 1600; narrower, what
// they sell is under the card). "返回" is back to where the reader was.
import { computed, defineAsyncComponent, onActivated, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../../i18n'
import { count, type FollowState } from '../../follows'
import { blockPerson, personPage, plazaError, type PersonPage as Page } from '../../plaza'
import { keepOrder, postTo } from '../../listOrder'
import { broad, tablet, wide } from '../../wide'
import { reading } from '../../postStats'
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
import '../profile/pfStrings'
import LevelBadge from '../../level/LevelBadge.vue'
import OpsBadge from '../ops/OpsBadge.vue'
import { lvRing } from '../../level/look'
import FollowButton from './FollowButton.vue'
import FollowSuggest from './FollowSuggest.vue'
import PersonPosts from './PersonPosts.vue'
import { usePop } from './pop'
import PersonSells from './PersonSells.vue'
import { openedByLink, shareLink } from '../../followStore'
import { dmError, dmPath, startDM } from '../../dm'
import type { ProfileCardIn } from './profilePoster'

// 分享主页 (GS88): the sheet and what draws the poster come when it is opened
const ProfileShare = defineAsyncComponent(() => import('./ProfileShare.vue'))

const props = defineProps<{ handle: string }>()
const router = useRouter()
const page = ref<Page | null>(null)
const error = ref(''), busy = ref(false)
// "⋯": a press anywhere else or Esc closes it
const moreAt = ref<HTMLElement | null>(null), menu = usePop(moreAt)
const route = useRoute()
const tab = ref<'posts' | 'stores' | 'selling'>(route.query.tab === 'selling' ? 'selling' : 'posts')
// what they sell in the second-hand channel (docs/SECONDHAND_JOBS_DESIGN.md §13)
const sells = ref<ListingCard[] | null>(null)
async function loadSells(again = false) {
  if (sells.value && !again) return
  try { sells.value = (await personListings(props.handle, mall.loc?.lat ?? undefined, mall.loc?.lng ?? undefined)).listings } catch { sells.value ??= [] }
}
// read for their tab, and on a computer for the few beside the posts
watch(() => [tab.value, page.value?.selling ?? 0, page.value?.hidden, wide.value] as const, ([tb, n, hid, pc]) => { if (n && (tb === 'selling' || hid || pc)) void loadSells() })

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
    // somebody who only sells: what they sell is what there is to see
    if (!page.value && !route.query.tab && !p.posts && p.selling) tab.value = 'selling'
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
// a post's page goes to the one before and after in this order, a listing's in the order of what they sell
const listName = () => `u/${props.handle}`
const sellName = computed(() => `sell/${props.handle}`)
function listed() {
  const p = page.value
  if (p) keepOrder(listName(), p.grid.map(x => x.id), p.more ? () => load(true) : undefined)
}
watch(() => [page.value?.grid.length, page.value?.more], listed)
watch(sells, l => { if (l) keepOrder(sellName.value, l.map(x => x.id)) })
// gone from one's own page to change it (the profile, the privacy, a new post):
// it is read again on coming back, which the page kept as it was would not show
let changing = false
const change = () => { changing = true }
onActivated(() => {
  if (page.value) document.title = page.value.name
  listed()
  if (changing) { changing = false; void load(); if (sells.value) void loadSells(true) }
})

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

// 私聊: an account of the platform, or one the reader may write to
const chats = computed(() => page.value?.ops && !page.value.blocked ? 'ops' : page.value?.follow?.can && page.value.dm?.can ? 'dm' : '')
// beside the posts: a few of what they sell, and whom else to follow
const sellsBeside = (max: number) => tab.value !== 'selling' && !page.value?.hidden && page.value?.selling && sells.value?.length ? max : 0
const suggested = ref(true)
const rail = computed(() => broad.value && !!page.value && (suggested.value || !!sellsBeside(4)))
const suggestCity = computed(() => reading.city || page.value?.grid.find(p => p.plaza_id)?.plaza_id)
function allSells() { tab.value = 'selling'; window.scrollTo({ top: 0 }) }
// writing from one's own page goes to the city whose plaza was read last, else where the customer is
const writeTo = () => ({ path: '/plaza/write', query: reading.city ? { city: String(reading.city) } : {} })

function back() { if (window.history.state?.back) router.back(); else void router.replace('/plaza') }
const toPost = (id: number) => postTo(id, 'person', listName())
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
// a post deleted on its own page leaves the grid too (F11a-8)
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
    <div class="ph-wrap" :class="{ three: rail }">
    <div class="ph-side">
    <button v-if="wide" type="button" class="ph-back" data-testid="person-back" @click="back">
      <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m15 5-7 7 7 7" /></svg>{{ t('back') }}</button>
    <header class="ph-top">
      <div class="ph-cover" :class="{ none: !page?.cover }" data-testid="person-cover">
        <img v-if="page?.cover" :src="page.cover" alt="" />
        <div class="bar">
          <button v-if="!wide" type="button" :aria-label="t('back')" data-testid="person-back" @click="back">
            <svg class="turn" viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
          <span class="grow"></span>
          <button v-if="card && !wide" type="button" :aria-label="t('fo.ps.title')" data-testid="person-share" @click="sharing = true">
            <svg viewBox="0 0 24 24" width="21" height="21" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 15V4M8 7.5 12 3.5l4 4M5 12.5V19a1.5 1.5 0 0 0 1.5 1.5h11A1.5 1.5 0 0 0 19 19v-6.5" /></svg></button>
          <span v-if="page && !page.mine" ref="moreAt" class="menu-wrap">
            <button data-help="pp-more" type="button" class="dots" :aria-label="t('pz.page_more')" aria-haspopup="menu" :aria-expanded="menu" data-testid="person-more" @click="menu = !menu">⋯</button>
            <span v-if="menu" class="menu" role="menu">
              <button type="button" role="menuitem" data-testid="person-report" @click="report">{{ t('pz.report_page') }}</button>
              <button data-help="pp-block" type="button" role="menuitem" data-testid="person-block" @click="block(!page.blocked)">{{ blockWord }}</button>
            </span>
          </span>
        </div>
        <router-link v-if="page?.mine" to="/me/profile" class="cam" data-testid="person-cover-edit" @click="change">
          <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round" aria-hidden="true"><path d="M4 8h3.5L9 5.5h6L16.5 8H20v11H4z" /><circle cx="12" cy="13" r="3.2" /></svg>{{ t(page.cover ? 'pz.cover_change' : 'pz.cover_add') }}</router-link>
      </div>
      <div v-if="page" class="id">
        <span class="av" :class="tone" :style="lvRing(page.lv)"><img v-if="pic" :src="pic" alt="" /><template v-else>{{ initial }}</template></span>
        <div class="who">
          <b class="nm" data-testid="person-name">{{ page.name }} <LevelBadge :lv="page.lv" /><OpsBadge :tag="page.ops" page link /></b>
          <small v-if="page.city" class="city" data-testid="person-city"><svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linejoin="round" aria-hidden="true"><path d="M12 21.5s7-6.2 7-11.5a7 7 0 1 0-14 0c0 5.3 7 11.5 7 11.5z" /><circle cx="12" cy="10" r="2.6" /></svg>{{ page.city }}</small>
        </div>
      </div>
      <!-- an account of the platform: said at the top whatever its label (docs/OPS_API_DESIGN.md YY13) -->
      <div v-if="page?.ops" class="ops-note" data-testid="person-ops">
        <p>{{ t('ops.page_note') }}</p>
        <p v-if="page.ops.intro" data-testid="person-ops-intro">{{ page.ops.intro }}</p>
        <small>{{ t('ops.page_team', { team: t('ops.team') }) }}<template v-if="page.ops.topic"> · {{ t('ops.topic', { topic: page.ops.topic }) }}</template><template v-if="page.ops.old_name"> · {{ t('ops.old_name', { name: page.ops.old_name }) }}</template></small>
        <span class="ops-go"><router-link :to="opsAboutPath" data-testid="person-ops-about">{{ t('ops.about_link') }} ›</router-link>
          <router-link :to="{ path: opsTakedownPath, query: { kind: 'account', handle: page.handle } }" data-testid="person-ops-takedown">{{ t('ops.td.short') }} ›</router-link></span>
      </div>
      <p v-if="page?.bio" class="bio" data-testid="person-bio">{{ page.bio }}</p>
      <div v-if="page && !page.hidden" class="stats" data-testid="person-stats">
        <template v-if="page.follow">
          <component :is="listTo('people') ? 'router-link' : 'span'" :to="listTo('people')" data-testid="person-following"><b>{{ count(page.follow.following) }}</b><small>{{ t('fo.n_following') }}</small></component>
          <component :is="listTo('fans') ? 'router-link' : 'span'" :to="listTo('fans')" data-testid="person-fans"><b>{{ count(page.follow.followers) }}</b><small>{{ t('fo.n_fans') }}</small></component>
        </template>
        <span><b>{{ count(page.likes) }}</b><small>{{ t('pf.likes') }}</small></span>
      </div>
      <div v-if="page?.mine" class="acts">
        <router-link to="/me/profile" class="act" data-testid="person-edit" @click="change"><svg viewBox="0 0 24 24" width="16" height="16" aria-hidden="true"><path d="m5 19 1-4L16.5 4.5l3 3L9 18z" /></svg>{{ t('pz.edit_profile') }}</router-link>
        <button v-if="card" type="button" class="act" :data-testid="wide ? 'person-share' : 'person-share-2'" @click="sharing = true"><svg viewBox="0 0 24 24" width="16" height="16" aria-hidden="true"><path d="M12 15V4M8 7.5 12 3.5l4 4M5 12.5V19a1.5 1.5 0 0 0 1.5 1.5h11A1.5 1.5 0 0 0 19 19v-6.5" /></svg>{{ t('fo.ps.go') }}</button>
      </div>
      <div v-else-if="page && (page.follow?.can || chats || (card && tablet))" class="acts">
        <FollowButton v-if="page.follow?.can" kind="person" :id="page.handle" :name="page.name" :followed="page.follow.followed" :follows-me="page.follow.follows_me" :starred="page.follow.starred"
          :closed="page.follow.can === 'closed'" :source="by" menu wide @change="followed" @star="on => { if (page?.follow) page.follow.starred = on }" />
        <button v-if="chats === 'ops'" type="button" class="act" :disabled="chatting" data-testid="person-ops-chat" @click="opsChat"><svg viewBox="0 0 24 24" width="16" height="16" aria-hidden="true"><path d="M4.5 5.5h15V16H11l-4 3.5V16H4.5z" /></svg>{{ t('oc.go') }}</button>
        <button v-else-if="chats" type="button" class="act" :disabled="chatting" data-testid="person-chat" @click="chat"><svg viewBox="0 0 24 24" width="16" height="16" aria-hidden="true"><path d="M4.5 5.5h15V16H11l-4 3.5V16H4.5z" /></svg>{{ t('dm.go') }}</button>
        <button v-if="card && tablet" type="button" class="act" :class="{ sq: chats }" :aria-label="t('fo.ps.go')" :title="chats ? t('fo.ps.go') : undefined" :data-testid="wide ? 'person-share' : 'person-share-2'" @click="sharing = true">
          <svg viewBox="0 0 24 24" width="16" height="16" aria-hidden="true"><path d="M12 15V4M8 7.5 12 3.5l4 4M5 12.5V19a1.5 1.5 0 0 0 1.5 1.5h11A1.5 1.5 0 0 0 19 19v-6.5" /></svg><template v-if="!chats">{{ t('fo.ps.go') }}</template></button>
      </div>
      <p v-if="page?.mine" class="seen" data-testid="person-seen">
        <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round" aria-hidden="true"><path d="M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12z" /><circle cx="12" cy="12" r="2.8" /></svg>
        <span>{{ t('pz.seen.' + page.visibility) }}</span>
        <router-link to="/me/privacy" data-testid="person-privacy" @click="change">{{ t('pz.privacy') }} ›</router-link></p>
    </header>
    <PersonSells v-if="wide && !broad && page && sells && sellsBeside(2)" :items="sells" :total="page.selling ?? 0" :max="2" :list="sellName" @all="allSells" />
    </div>

    <main class="ph-body">
      <div v-if="error" class="banner bad" data-testid="person-error">{{ error }}</div>
      <template v-else-if="page">
        <div v-if="page.blocked" class="blocked" data-testid="person-blocked">{{ t('pz.you_blocked') }}
          <button type="button" class="btn small" @click="block(false)">{{ t('pz.unblock') }}</button></div>
        <!-- kept to oneself (Q14) -->
        <div v-if="page.hidden" class="empty" data-testid="person-hidden">
          <svg viewBox="0 0 24 24" width="32" height="32" aria-hidden="true"><path d="M7 10.5V8a5 5 0 0 1 10 0v2.5M5.5 10.5h13v10h-13zM12 14.5v2.5" /></svg>
          <b>{{ t('pz.no_page') }}</b>
          <small>{{ t('pz.no_page_sub') }}</small>
        </div>
        <div v-if="page.hidden && page.selling && sells?.length" class="sell" data-testid="person-selling">
          <h3 class="sellh">{{ t('xz.my.selling') }} {{ page.selling }}</h3>
          <ListingGrid :items="sells" :seller="false" :list="sellName" />
        </div>
        <!-- the tabs only on a page that is not kept to oneself (F11a-4) -->
        <template v-if="!page.hidden">
          <nav class="tabs">
            <button type="button" :class="{ on: tab === 'posts' }" data-testid="person-tab-posts" @click="tab = 'posts'">{{ t('pz.posts_n') }} {{ page.posts }}</button>
            <button v-if="page.stores.length" type="button" :class="{ on: tab === 'stores' }" data-testid="person-tab-stores" @click="tab = 'stores'">{{ t('pz.stores_eaten') }} {{ page.stores.length }}</button>
            <button v-if="page.selling" type="button" :class="{ on: tab === 'selling' }" data-testid="person-tab-selling" @click="tab = 'selling'">{{ t('xz.my.selling') }} {{ page.selling }}</button>
            <template v-if="page.mine">
              <span class="grow"></span>
              <router-link v-if="tab === 'selling'" to="/market/new" class="write" data-testid="person-sell-new" @click="change"><svg viewBox="0 0 24 24" width="15" height="15" aria-hidden="true"><path d="M12 5v14M5 12h14" /></svg>{{ t('xz.post') }}</router-link>
              <router-link v-else :to="writeTo()" class="write" data-testid="person-write" @click="change"><svg viewBox="0 0 24 24" width="15" height="15" aria-hidden="true"><path d="m5 19 1-4L16.5 4.5l3 3L9 18z" /></svg>{{ t('pz.write') }}</router-link>
            </template>
          </nav>
          <p v-if="page.visibility === 'month' && !page.mine" class="muted small month">{{ t('pz.month_only') }}</p>
          <template v-if="tab === 'posts'">
            <div v-if="!page.grid.length" class="empty" data-testid="person-empty">
              <svg viewBox="0 0 24 24" width="32" height="32" aria-hidden="true"><path d="M4.5 5.5h15V16H11l-4 3.5V16H4.5z" /></svg>
              <template v-if="page.mine">
                <b>{{ t('pz.none_mine') }}</b><small>{{ t('pz.none_mine_sub') }}</small>
                <router-link :to="writeTo()" class="go" data-testid="person-empty-write" @click="change">{{ t('pz.none_mine_go') }}</router-link>
              </template>
              <template v-else>
                <b>{{ t('pz.no_posts') }}</b><small v-if="page.follow?.can && page.follow.can !== 'closed' && !page.follow.followed">{{ t('pz.none_follow') }}</small>
              </template>
            </div>
            <PersonPosts v-else :posts="page.grid" :to="toPost" :city="!!page.city" data-testid="person-grid" />
            <div v-if="page.more" class="more"><button type="button" class="btn" :disabled="busy" @click="load(true)">{{ t('fd.more') }}</button></div>
          </template>
          <div v-else-if="tab === 'selling'" class="sell" data-testid="person-selling">
            <p v-if="!sells" class="muted none">{{ t('loading') }}</p>
            <ListingGrid v-else :items="sells" :seller="false" :list="sellName" />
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

    <aside v-if="rail && page" class="ph-rail" data-testid="person-rail">
      <PersonSells v-if="sells && sellsBeside(4)" :items="sells" :total="page.selling ?? 0" :max="4" :list="sellName" @all="allSells" />
      <FollowSuggest :city="suggestCity" :but="handle" compact @got="n => { suggested = n > 0 }" />
    </aside>
    </div>
    <CustomerTabs active="plaza" />
    <FeedDialogs />
    <ProfileShare v-if="sharing && card" :card="card" :file="`${handle}.png`" @close="sharing = false" />
  </div>
</template>

<style scoped>
.person { min-height: 100vh; padding-bottom: calc(var(--tabbar-h) + 24px); }
.grow { flex: 1; }
.ph-top { background: var(--paper); padding-bottom: 14px; position: relative; }
/* the cover: their picture as it is, or a low band of the warm pattern */
.ph-cover { position: relative; aspect-ratio: 3 / 2; max-height: 260px; width: 100%; background: var(--red-bg); }
.ph-cover.none { aspect-ratio: auto; height: 112px; }
.ph-cover > img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; display: block; }
.bar { position: absolute; inset: 0 0 auto; z-index: 3; display: flex; align-items: center; height: 48px; padding: 0 4px; background: linear-gradient(rgba(0, 0, 0, .28), transparent); }
.bar button { border: 0; background: none; color: #fff; width: 44px; height: 44px; cursor: pointer; font-size: 20px; display: grid; place-items: center; filter: drop-shadow(0 1px 2px rgba(0, 0, 0, .4)); }
[dir=rtl] .turn, [dir=rtl] .ph-back svg { transform: scaleX(-1); }
.menu-wrap { position: relative; }
.menu { position: absolute; inset-inline-end: 4px; top: 42px; z-index: 5; background: #fff; border-radius: 10px; box-shadow: 0 8px 24px rgba(60, 25, 10, .2); padding: 5px; display: grid; }
.menu button { color: var(--ink); width: auto; height: auto; padding: 10px 16px; white-space: nowrap; font-size: 14px; display: block; text-align: start; filter: none; border-radius: 7px; }
.menu button:hover { background: #f8efe1; }
.cam { position: absolute; z-index: 2; bottom: 10px; inset-inline-end: 10px; display: inline-flex; align-items: center; gap: 5px; border-radius: 999px; background: rgba(0, 0, 0, .34); color: #fff; font-size: 12.5px; line-height: 18px; padding: 5px 11px; text-decoration: none; }
.cam:hover { background: rgba(0, 0, 0, .5); color: #fff; }
.id { position: relative; z-index: 1; display: flex; align-items: flex-start; gap: 12px; padding: 0 16px; margin-top: -34px; pointer-events: none; }
.id a, .id button, .id b { pointer-events: auto; }
.av { flex: none; width: 82px; height: 82px; border-radius: 16px; border: 3px solid #fff; background: #c98b4a; color: #fff; display: grid; place-items: center; font-size: 34px; font-weight: 700; overflow: hidden; box-shadow: 0 3px 10px rgba(0, 0, 0, .18); }
.av img { width: 100%; height: 100%; object-fit: cover; }
.av.t0 { background: #6f8f3a; } .av.t1 { background: #2f6ea3; } .av.t2 { background: #b4584a; }
.av.t3 { background: #8a6a2b; } .av.t4 { background: #5d6fa8; } .av.t5 { background: #3f8a7a; }
.who { min-width: 0; display: grid; gap: 1px; justify-items: start; min-height: 46px; margin-top: 36px; align-content: center; }
.nm { font-size: 20px; line-height: 1.3; overflow-wrap: anywhere; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; max-height: 2.6em; }
.city { display: inline-flex; align-items: center; gap: 3px; color: var(--muted); font-size: 13.5px; }
.city svg { flex: none; color: #c9962b; }
.bio { margin: 10px 16px 0; font-size: 14.5px; line-height: 1.5; color: #5d4636; overflow-wrap: anywhere; }
.stats { display: flex; gap: 22px; margin: 10px 16px 0; }
.stats > * { display: flex; align-items: baseline; gap: 4px; color: var(--ink); text-decoration: none; }
.stats b { font-size: 17px; }
.stats small { font-size: 13px; color: var(--muted); }
.acts { display: flex; gap: 8px; margin: 12px 16px 0; }
.act { display: inline-flex; align-items: center; justify-content: center; gap: 5px; flex: 1 1 0; min-width: 0; min-height: 40px; padding: 4px 12px; border-radius: 999px; border: 1px solid #d9c7ae; background: none; color: var(--ink); font: inherit; font-size: 14.5px; font-weight: 600; line-height: 1.25; text-align: center; text-decoration: none; cursor: pointer; }
.act:hover:not(:disabled) { border-color: var(--red); color: var(--red); }
.act:disabled { opacity: .6; cursor: default; }
.act.sq { flex: 0 0 40px; padding: 0; }
.act svg, .write svg { flex: none; fill: none; stroke: currentColor; stroke-width: 2; stroke-linecap: round; stroke-linejoin: round; }
.acts :deep(.fb-wrap) { flex: 1 1 26px; min-width: 0; }
.acts :deep(.fb span) { white-space: normal; }
.seen { display: flex; align-items: center; gap: 5px; margin: 12px 16px 0; color: var(--muted); font-size: 13px; }
.seen svg { flex: none; }
.seen a { margin-inline-start: auto; flex: none; color: var(--red); text-decoration: none; }
.tabs { display: flex; align-items: flex-end; gap: 26px; min-height: 42px; padding: 0 16px; background: var(--paper); border-bottom: 1px solid var(--line); }
.tabs > button { position: relative; border: 0; background: none; padding: 9px 0 11px; cursor: pointer; color: var(--muted); font: inherit; font-size: 16px; line-height: 22px; white-space: nowrap; }
.tabs > button.on { color: var(--ink); font-weight: 700; }
.tabs > button.on::after { content: ""; position: absolute; inset: auto 0 -1px; height: 3px; border-radius: 2px; background: var(--red); }
.write { display: inline-flex; align-items: center; gap: 5px; margin-bottom: 6px; padding: 5px 14px; border-radius: 999px; background: var(--red); color: #fff; font-size: 14px; font-weight: 600; line-height: 20px; white-space: nowrap; text-decoration: none; }
.write:hover { background: var(--red-deep, #8f251b); color: #fff; }
.month { padding: 8px 18px 0; margin: 0; }
.more { display: grid; place-items: center; padding: 14px; }
.none { text-align: center; padding: 40px 0; }
.sellh { margin: 16px 0 8px; font-size: 15px; }
.sell { padding: 12px 12px 0; }
.stores { display: grid; gap: 8px; padding: 12px; }
.st { display: flex; align-items: center; gap: 10px; background: var(--paper); border-radius: 12px; padding: 10px 12px; color: var(--ink); }
.lg { width: 40px; height: 40px; border-radius: 10px; background: var(--red); color: #fff; display: grid; place-items: center; overflow: hidden; font-weight: 700; }
.lg img { width: 100%; height: 100%; object-fit: cover; }
.blocked { display: flex; align-items: center; justify-content: space-between; gap: 10px; margin: 12px; padding: 10px 14px; background: var(--gold-soft); border-radius: 10px; }
.empty { display: grid; justify-items: center; gap: 8px; padding: 44px 24px; text-align: center; color: var(--muted); }
.empty svg { fill: none; stroke: currentColor; stroke-width: 1.6; stroke-linecap: round; stroke-linejoin: round; }
.empty b { margin-top: 4px; font-size: 18px; color: var(--ink); }
.empty small { font-size: 14px; line-height: 1.5; max-width: 30em; }
.go { margin-top: 8px; padding: 10px 28px; border-radius: 999px; background: var(--red); color: #fff; font-weight: 600; text-decoration: none; }
.go:hover { background: var(--red-deep, #8f251b); color: #fff; }
.ops-note { margin: 12px 16px 0; padding: 10px 12px; border-radius: 10px; background: #f5f0fd; border: 1px solid #e2d6f6; color: #3f2570; font-size: 13px; line-height: 1.55; display: grid; gap: 4px; text-align: start; }
.ops-note p { margin: 0; }
.ops-note small { color: #6d5a93; font-size: 12px; }
.ops-note a { color: #5b2fa6; font-weight: 600; font-size: 12.5px; }
.ops-go { display: flex; gap: 14px; flex-wrap: wrap; }
/* an iPad held upright: the buttons beside the name and the numbers */
@media (min-width: 768px) and (max-width: 1023px) {
  .person { padding-bottom: 40px; }
  .id { padding: 0 24px; }
  .bio, .stats, .seen, .ops-note { margin-inline: 24px; }
  .acts { position: absolute; inset-inline-end: 24px; top: 134px; margin: 0; min-width: 280px; }
  .ph-cover:not(.none) ~ .acts { top: 282px; }
  .who { max-width: calc(100% - 420px); }
  .tabs { padding: 0 24px; }
  .sell, .stores { padding-inline: 24px; }
}
/* a computer: the card on the left with the cover on top, the days beside it */
@media (min-width: 1024px) {
  .person { padding-bottom: 40px; }
  .ph-wrap { max-width: var(--page-max); margin: 0 auto; padding: 20px var(--page-pad) 0; display: grid; grid-template-columns: 300px minmax(0, 1fr); gap: 24px; align-items: start; }
  .ph-side { display: grid; gap: 14px; min-width: 0; }
  .ph-back { display: inline-flex; align-items: center; gap: 4px; height: 24px; min-height: 0; padding: 0; border: 0; background: none; color: var(--muted); font: inherit; font-size: 14px; cursor: pointer; justify-self: start; }
  .ph-back:hover { color: var(--red); }
  .ph-top { border-radius: 16px; padding-bottom: 18px; box-shadow: 0 3px 12px rgba(90, 40, 15, .08); }
  .ph-cover { border-radius: 16px 16px 0 0; max-height: none; }
  .ph-cover.none { height: 84px; }
  .ph-cover > img { border-radius: inherit; }
  .bar { height: auto; inset: 10px 10px auto auto; padding: 0; background: none; }
  [dir=rtl] .bar { inset: 10px auto auto 10px; }
  .bar .dots { width: 32px; height: 32px; min-height: 0; padding: 0; border-radius: 50%; background: rgba(0, 0, 0, .3); font-size: 18px; line-height: 1; filter: none; }
  .bar .dots:hover { background: rgba(0, 0, 0, .5); }
  .menu { inset-inline-end: 0; top: 38px; }
  .cam { top: 10px; bottom: auto; }
  .id { flex-direction: column; align-items: center; gap: 8px; margin-top: -46px; padding: 0 20px; }
  .av { width: 92px; height: 92px; border-radius: 18px; font-size: 36px; }
  .who { justify-items: center; text-align: center; gap: 3px; min-height: 0; max-width: 100%; margin-top: 0; }
  .nm { font-size: 21px; }
  .bio { margin: 8px 20px 0; text-align: center; }
  .stats { display: grid; grid-auto-flow: column; grid-auto-columns: minmax(0, 1fr); gap: 0; margin: 14px 20px 0; padding: 10px 0; border-block: 1px solid var(--line); }
  .stats > * { display: grid; justify-items: center; gap: 0; line-height: 1.4; }
  .stats > * + * { border-inline-start: 1px solid var(--line); }
  .stats b { font-size: 18px; }
  .stats small { font-size: 12.5px; }
  .stats a:hover b, .stats a:hover small { color: var(--red); }
  .acts { margin: 14px 20px 0; }
  .seen { margin: 14px 20px 0; }
  .ops-note { margin: 12px 20px 0; }
  .ph-body { min-width: 0; }
  .tabs { background: none; padding: 0; margin-bottom: 14px; min-height: 38px; }
  .tabs > button { padding-top: 5px; }
  .month { padding: 0 2px 10px; }
  .sell, .stores { padding: 0; }
  .stores { grid-template-columns: repeat(auto-fill, minmax(240px, 1fr)); }
  .blocked { margin: 0 0 14px; }
  .empty { padding: 56px 20px; background: var(--paper); border-radius: 16px; box-shadow: 0 3px 12px rgba(90, 40, 15, .08); }
}
/* kept in sight where they are not taller than the window */
@media (min-width: 1024px) and (min-height: 720px) { .ph-side { position: sticky; top: 16px; } }
@media (min-width: 1600px) {
  .ph-wrap.three { grid-template-columns: 300px minmax(0, 1fr) 340px; }
  .ph-rail { display: grid; gap: 14px; min-width: 0; margin-top: 38px; }
  .ph-rail :deep(.fsg) { border: 0; border-radius: 16px; padding: 14px 16px 8px; box-shadow: 0 3px 12px rgba(90, 40, 15, .08); }
  .ph-rail :deep(.fsg header b) { font-size: 16px; }
}
@media (min-width: 1600px) and (min-height: 860px) { .ph-rail { position: sticky; top: 54px; } }
</style>
