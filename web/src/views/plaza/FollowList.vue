<script setup lang="ts">
// The lists of following (docs/FOLLOW_DESIGN.md §8, 效果图 05): the people
// one follows, the stores one follows, and one's followers, each tab with
// how many. A line has the picture, the name with the level or the store's
// mark, a line about them, the star of 特别关注 and the follow button; a
// follower's line has "回关" and "移除" (they are not told, GS8), and "新" on
// those who came since the list was last read. The same page shows another
// person's lists at /u/<handle>/follows, when they made them public (GS17).
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '../../api'
import { loadCustomer, loginRoute } from '../../customer'
import { count, followError, myFollows, personFollows, removeFan, starPerson, starStore, type FollowRow, type FollowState, type FollowTab } from '../../follows'
import { pick, t } from '../../i18n'
import { addPage } from '../../im/pageMerge'
import { blockPerson, personPath, plazaError } from '../../plaza'
import { avatarOf, type PostFace } from '../../posts'
import { storePath } from '../../site'
import LevelBadge from '../../level/LevelBadge.vue'
import OpsBadge from '../ops/OpsBadge.vue'
import { lvRing } from '../../level/look'
import MerchantBadge from '../im/MerchantBadge.vue'
import MePage from '../me/MePage.vue'
import '../profile/pfStrings'
import FollowButton from './FollowButton.vue'
import FollowSuggest from './FollowSuggest.vue'

const props = defineProps<{ handle?: string }>()
const route = useRoute(), router = useRouter()
const TABS: FollowTab[] = ['people', 'stores', 'fans']
const tabOf = (v: unknown): FollowTab => TABS.includes(v as FollowTab) ? v as FollowTab : 'people'
const tab = ref<FollowTab>(tabOf(route.query.tab))
const ask = reactive({ q: '', sort: '' })
const typed = ref('')
const list = reactive({ rows: [] as FollowRow[], next: '', people: 0, stores: 0, fans: 0, mine: !props.handle, open: false, busy: false, error: '', done: false, needLogin: false })
const toast = ref('')
let toastTimer = 0
function say(text: string) {
  toast.value = text
  clearTimeout(toastTimer); toastTimer = window.setTimeout(() => { toast.value = '' }, 2600)
}

// how many of the lines shown left the list since its last page was read
// (removed, let go): the next page starts that much sooner, and nobody is
// passed over (review bea0966 F30a-11)
let gone = 0
const keyOf = (r: FollowRow) => r.face.kind + (r.brand_id ?? idOf(r.face))
let seq = 0
async function load(reset: boolean) {
  const n = ++seq
  if (reset) gone = 0
  const less = gone
  list.busy = true; list.error = ''
  try {
    if (!props.handle && !(await loadCustomer())) { if (n === seq) { list.needLogin = true; list.busy = false; list.done = true } return }
    const a = { tab: tab.value, q: ask.q, sort: tab.value === 'fans' ? '' : ask.sort, after: reset ? '' : list.next, gone: less }
    const l = props.handle ? await personFollows(props.handle, a) : await myFollows(a)
    if (n !== seq) return
    list.rows = reset ? l.rows : addPage(list.rows, l.rows, keyOf)
    gone -= less
    list.next = l.rows.length ? l.next ?? '' : ''
    Object.assign(list, { people: l.people, stores: l.stores, fans: l.fans, mine: !!l.mine, open: !!l.public, needLogin: false, done: true })
  } catch (e) {
    if (n !== seq) return
    if (e instanceof ApiError && e.code === 'PHONE_NOT_VERIFIED') list.needLogin = true
    else list.error = followError(e)
    list.done = true
  }
  if (n === seq) list.busy = false
}
onMounted(() => load(true))
watch(() => [tab.value, ask.q, ask.sort, props.handle].join('|'), () => load(true))
// another list, or another person's: nobody of the one before stands under
// its buttons while it is read (review bea0966 F30a-12)
watch(() => [tab.value, props.handle], (_, [, whose]) => {
  list.rows = []; list.next = ''; removing.value = null
  if (whose !== props.handle) list.done = false
}, { flush: 'sync' })
// the tab is in the address, so a link can name it and the way back finds it
watch(tab, v => { void router.replace({ path: route.path, query: v === 'people' ? {} : { tab: v } }) })
function search() { ask.q = typed.value.trim() }

const title = computed(() => props.handle && !list.mine ? t('fo.l.title_of') : t('fo.l.title'))
const back = computed(() => props.handle ? personPath(props.handle) : '/plaza/following')
const nameOf = (f: PostFace) => f.kind === 'brand' ? pick(f.name, f.name_en || f.name) : f.name
const tone = (f: PostFace) => 't' + [...f.name].reduce((n, c) => n + c.charCodeAt(0), 0) % 6
const to = (f: PostFace) => f.kind === 'brand' ? (f.slug ? storePath(f.slug) : '') : f.handle ? personPath(f.handle) : ''
const idOf = (f: PostFace) => (f.kind === 'brand' ? f.slug : f.handle) ?? ''
const sub = (r: FollowRow) => {
  if (r.hidden) return t('fo.l.hidden')
  if (r.face.kind === 'brand') return [r.open == null ? '' : t(r.open ? 'pf.open' : 'pf.closed'), t('fo.fans_n', { n: count(r.followers) })].filter(Boolean).join(' · ')
  return r.bio || (list.mine && tab.value === 'fans' ? t('fo.l.follows_you') : t('fo.fans_n', { n: count(r.followers) }))
}
const none = computed(() => ask.q ? t('fo.l.none_q') : !list.mine ? t('fo.l.none') : t('fo.l.none_' + tab.value))

function changed(r: FollowRow, st: FollowState) {
  const was = !!r.followed
  r.followed = st.followed; r.followers = st.followers
  if (r.face.kind === 'customer') r.follows_me = !!st.follows_me
  if (!st.followed) r.starred = false
  // one's own numbers on the tabs move with it
  if (list.mine && was !== st.followed) {
    const k = r.face.kind === 'brand' ? 'stores' : 'people'
    list[k] = Math.max(0, list[k] + (st.followed ? 1 : -1))
    if (tab.value === k) gone += st.followed ? -1 : 1
  }
}
const starring = ref('')
async function star(r: FollowRow) {
  const id = idOf(r.face), on = !r.starred
  if (!id || starring.value) return
  starring.value = id
  try {
    await (r.face.kind === 'brand' ? starStore : starPerson)(id, on)
    r.starred = on
    say(t(on ? 'fo.star_on' : 'fo.star_off'))
  } catch (e) { say(followError(e)) } finally { starring.value = '' }
}

// 移除粉丝 (GS8): asked once; they are not told
const removing = ref<FollowRow | null>(null), busy = ref(false)
async function remove(block: boolean) {
  const r = removing.value, h = r?.face.handle
  if (!r || !h || busy.value) return
  if (block && !confirm(t('pz.block_confirm'))) return
  busy.value = true
  try {
    if (block) await blockPerson(h, true); else await removeFan(h)
    list.rows = list.rows.filter(x => x !== r)
    gone++
    list.fans = Math.max(0, list.fans - 1)
    // blocking lets go of them on both sides (GS5)
    if (block && r.followed) list.people = Math.max(0, list.people - 1)
    removing.value = null
    say(t(block ? 'pz.blocked' : 'fo.l.removed'))
  } catch (e) { say(block ? plazaError(e) : followError(e)) } finally { busy.value = false }
}
const login = () => router.push(loginRoute(route.fullPath))
</script>

<template>
  <MePage :title="title" :back="back" open layout="narrow" active="plaza">
    <div class="fl" data-testid="follow-list" :data-tab="tab" :data-mine="list.mine ? '1' : undefined">
      <div v-if="list.needLogin" class="card empty" data-testid="follow-list-login">{{ t('fo.l.login') }}<br />
        <button type="button" class="btn primary" style="margin-top:14px" @click="login">{{ t('me.login') }}</button></div>
      <template v-else>
        <nav class="tabs" role="tablist">
          <button v-for="k in TABS" :key="k" type="button" role="tab" :aria-selected="tab === k" :class="{ on: tab === k }" :data-testid="'follow-tab-' + k" @click="tab = k">
            {{ t('fo.l.' + k) }} <small v-if="list.done && !list.error">{{ count(list[k]) }}</small></button>
        </nav>
        <form class="find" role="search" @submit.prevent="search">
          <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round"><circle cx="10.5" cy="10.5" r="6.5" /><path d="m15.5 15.5 5 5" /></svg>
          <input v-model="typed" type="search" enterkeyhint="search" maxlength="30" :placeholder="t('fo.l.search')" :aria-label="t('fo.l.search')" data-testid="follow-list-search" @input="typed.trim() || search()" />
        </form>
        <div v-if="tab !== 'fans'" class="sorts">
          <button type="button" :class="{ on: ask.sort === '' }" data-testid="follow-sort-new" @click="ask.sort = ''">{{ t('fo.l.sort_new') }}</button>
          <button type="button" :class="{ on: ask.sort === 'posted' }" data-testid="follow-sort-posted" @click="ask.sort = 'posted'">{{ t('fo.l.sort_posted') }}</button>
        </div>
        <!-- whom to follow, over one's own list of people (GS57) -->
        <FollowSuggest v-if="list.mine && tab === 'people' && !ask.q && list.done" class="lsg" />
        <div v-if="list.error" class="banner bad" data-testid="follow-list-error">{{ list.error }}</div>
        <div v-else-if="list.done && !list.busy && !list.rows.length" class="card empty" data-testid="follow-list-empty">{{ none }}</div>
        <div v-else-if="list.rows.length" class="card rows">
          <div v-for="r in list.rows" :key="r.face.kind + idOf(r.face)" class="row" :class="{ dim: r.hidden }" data-testid="follow-row" :data-id="idOf(r.face)">
            <component :is="to(r.face) && !r.hidden ? 'router-link' : 'span'" :to="to(r.face)" class="who">
              <span class="av" :class="[r.face.kind === 'brand' ? 'sq' : tone(r.face)]" :style="[r.face.kind === 'brand' && r.face.color && !avatarOf(r.face) ? { background: r.face.color } : {}, r.face.kind === 'customer' ? lvRing(r.face.lv) : {}]">
                <img v-if="avatarOf(r.face)" :src="avatarOf(r.face)" alt="" loading="lazy" /><template v-else>{{ [...nameOf(r.face)][0] ?? '' }}</template></span>
              <span class="nm"><b><span>{{ nameOf(r.face) }}</span><MerchantBadge v-if="r.face.kind === 'brand'" /><LevelBadge v-else :lv="r.face.lv" /><OpsBadge :tag="r.face.ops" /><i v-if="r.new" class="new" data-testid="follow-row-new">{{ t('fo.l.new') }}</i></b>
                <small>{{ sub(r) }}</small></span>
            </component>
            <button v-if="list.mine && tab !== 'fans' && r.followed" type="button" class="star" :class="{ on: r.starred }" :aria-pressed="!!r.starred" :aria-label="t(r.starred ? 'fo.unstar' : 'fo.star')" :title="t(r.starred ? 'fo.unstar' : 'fo.star')"
              :disabled="starring === idOf(r.face)" data-testid="follow-row-star" @click="star(r)">
              <svg viewBox="0 0 24 24" width="20" height="20"><path d="M12 3.6l2.600 5.300 5.800.800-4.200 4.100 1 5.800-5.200-2.700-5.200 2.700 1-5.800-4.200-4.100 5.800-.800z" :fill="r.starred ? 'currentColor' : 'none'" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" /></svg></button>
            <button v-if="list.mine && tab === 'fans'" type="button" class="rm" data-testid="follow-row-remove" @click="removing = r">{{ t('fo.l.remove') }}</button>
            <FollowButton v-if="r.can" :kind="r.face.kind === 'brand' ? 'store' : 'person'" :id="idOf(r.face)" :name="nameOf(r.face)" :followed="r.followed" :follows-me="r.follows_me"
              :closed="r.can === 'closed'" source="list" quiet @change="st => changed(r, st)" @said="say" />
          </div>
        </div>
        <div v-if="list.next" class="more"><button type="button" class="btn" :disabled="list.busy" data-testid="follow-list-more" @click="load(false)">{{ t('fd.more') }}</button></div>
        <p v-if="list.mine && list.done && !list.error" class="note" data-testid="follow-list-note" :data-public="list.open ? '1' : undefined">{{ list.open ? '' : '🔒 ' }}{{ t(list.open ? 'fo.l.public' : 'fo.l.only_me') }} <router-link to="/me/privacy">{{ t('pz.privacy') }} ›</router-link></p>
      </template>
    </div>

    <div v-if="removing" class="sheet-bg" @click.self="removing = null">
      <div class="sheet" role="dialog" aria-modal="true" :aria-label="t('fo.l.remove_t')" data-testid="follow-remove-sheet">
        <h3>{{ t('fo.l.remove_t') }}</h3>
        <p class="who2"><span class="av" :class="tone(removing.face)"><img v-if="avatarOf(removing.face)" :src="avatarOf(removing.face)" alt="" /><template v-else>{{ [...removing.face.name][0] ?? '' }}</template></span><b>{{ removing.face.name }}</b></p>
        <p class="txt">{{ t('fo.l.remove_s') }}</p>
        <div class="btns">
          <button type="button" class="btn" :disabled="busy" @click="removing = null">{{ t('cancel') }}</button>
          <button type="button" class="btn primary" :disabled="busy" data-testid="follow-remove-ok" @click="remove(false)">{{ t('fo.l.remove') }}</button>
        </div>
        <button type="button" class="blk" :disabled="busy" data-testid="follow-remove-block" @click="remove(true)">{{ t('fo.l.block') }}</button>
      </div>
    </div>
    <div v-if="toast" class="me-toast" role="status" data-testid="follow-list-toast">{{ toast }}</div>
  </MePage>
</template>

<style scoped>
.fl { display: grid; gap: 10px; min-width: 0; }
.tabs { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); background: var(--paper); border-radius: 12px; box-shadow: 0 3px 12px rgba(90, 40, 15, .06); overflow: hidden; }
.tabs button { position: relative; border: 0; background: none; min-height: 46px; padding: 6px 4px; font: inherit; font-size: 14.5px; color: #6b5444; cursor: pointer; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tabs button small { font-size: 12px; color: var(--muted); }
.tabs button.on { color: var(--red); font-weight: 700; }
.tabs button.on::after { content: ""; position: absolute; inset-inline: 18%; bottom: 0; height: 3px; border-radius: 2px; background: var(--red); }
.find { display: flex; align-items: center; gap: 6px; height: 40px; padding: 0 12px; border-radius: 20px; background: #fff; border: 1px solid var(--line); color: var(--muted); }
.find input { flex: 1; min-width: 0; height: 38px; border: 0; padding: 0; background: none; font-size: 15px; outline: none; -webkit-appearance: none; appearance: none; }
.sorts { display: flex; gap: 16px; padding: 0 4px; }
.sorts button { border: 0; background: none; padding: 2px 0; font: inherit; font-size: 13px; color: var(--muted); cursor: pointer; }
.sorts button.on { color: var(--red); font-weight: 600; }
.rows { padding: 2px 14px; }
.lsg { margin: 0 0 10px; }
.row { display: flex; align-items: center; gap: 8px; padding: 11px 0; border-bottom: 1px solid var(--line); min-width: 0; }
.row:last-child { border-bottom: 0; }
.row.dim .who { opacity: .55; }
.who { flex: 1 1 auto; min-width: 0; display: flex; align-items: center; gap: 10px; color: var(--ink); text-decoration: none; }
.av { flex: none; width: 46px; height: 46px; border-radius: 50%; background: #c98b4a; color: #fff; display: grid; place-items: center; overflow: hidden; font-size: 19px; font-weight: 700; }
.av.sq { border-radius: 11px; background: var(--red); }
.av img { width: 100%; height: 100%; object-fit: cover; }
.av.t0 { background: #6f8f3a; } .av.t1 { background: #2f6ea3; } .av.t2 { background: #b4584a; }
.av.t3 { background: #8a6a2b; } .av.t4 { background: #5d6fa8; } .av.t5 { background: #3f8a7a; }
.nm { min-width: 0; display: grid; gap: 2px; }
.nm b { display: flex; align-items: center; gap: 5px; min-width: 0; font-size: 15px; font-weight: 600; }
.nm b > span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.nm small { color: var(--muted); font-size: 12.5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.new { flex: none; font-style: normal; font-size: 11px; font-weight: 600; color: var(--red); background: #fbe3dc; border-radius: 4px; padding: 0 5px; line-height: 17px; }
.star { flex: none; width: 34px; height: 34px; border: 0; background: none; color: #cdbba6; display: grid; place-items: center; cursor: pointer; padding: 0; }
.star.on { color: #d99a1f; }
.rm { flex: none; border: 0; background: none; color: var(--muted); font: inherit; font-size: 13px; padding: 6px 4px; cursor: pointer; white-space: nowrap; }
.more { display: grid; place-items: center; padding: 6px; }
.note a { color: var(--red); white-space: nowrap; }
.sheet-bg { position: fixed; inset: 0; z-index: 80; background: rgba(40, 20, 10, .45); display: grid; align-items: end; justify-items: center; }
.sheet { width: 100%; max-width: 460px; background: var(--paper); border-radius: 18px 18px 0 0; padding: 20px 18px calc(18px + env(safe-area-inset-bottom)); display: grid; gap: 12px; justify-items: center; text-align: center; }
.sheet h3 { margin: 0; font-size: 17px; }
.who2 { margin: 0; display: flex; align-items: center; gap: 10px; font-size: 16px; }
.txt { margin: 0; color: #6b5444; font-size: 13.5px; line-height: 1.7; }
.btns { width: 100%; display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.btns .btn { min-height: 44px; font-size: 15px; }
.blk { border: 0; background: none; color: var(--red); font: inherit; font-size: 13.5px; cursor: pointer; padding: 4px; }
@media (min-width: 768px) {
  .sheet-bg { align-items: center; }
  .sheet { border-radius: 18px; }
}
</style>
