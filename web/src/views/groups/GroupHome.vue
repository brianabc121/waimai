<script setup lang="ts">
// A fans' group's home, /groups/:id/home (docs/PROFILE_MOMENTS_DESIGN.md §7,
// mockup 03): the cover with the group's picture, its name and intro, 进入群聊 ·
// 分享群 · 私聊店铺, the notice, the perks running (each opens its message in
// the chat), and three tabs: 动态 like moments (the store's posts to the group
// with a gold 群专享, its public ones, and the picks of the chat with a red
// 精华; the one the store pinned first), 照片 by month, 晒单 two a row. Its
// members alone open it; ?post=<id> brings that post into view.
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { cardLink, type CardView } from '../../cards'
import { couponTitle } from '../../coupons'
import { byMonth, groupHome, groupMoments, type GroupHome, type GroupPhoto, type HomeItem, type HomePerk, type HomeTab } from '../../groupHome'
import { groupError, speakLine, whenShort } from '../../groups'
import { runTitle } from '../../runs'
import { loadCustomer, loginRoute } from '../../customer'
import { addPage } from '../../im/pageMerge'
import { intlTag, t } from '../../i18n'
import type { FeedPost } from '../../posts'
import FeedDialogs from '../feed/FeedDialogs.vue'
import PostItem from '../feed/PostItem.vue'
import GroupShare from './GroupShare.vue'
import GroupPickItem from './GroupPickItem.vue'
import type { StickerSide } from '../../stickers'

const props = defineProps<{ id: string }>()
const gid = computed(() => Number(props.id))
const route = useRoute(), router = useRouter()

const home = ref<GroupHome | null>(null)
const error = ref(''), longIntro = ref(false), introOpen = ref(false), sharing = ref(false)
const introEl = ref<HTMLElement | null>(null)
const tab = ref<HomeTab>('posts')
// given: how many the server gave so far, which is where the next page
// starts; error: why 更多 did not bring any, said by the button
interface HomeList { items: HomeItem[]; posts: FeedPost[]; photos: GroupPhoto[]; more: boolean; busy: boolean; read: boolean; given: number; error: string }
const emptyList = (): HomeList => ({ items: [], posts: [], photos: [], more: false, busy: false, read: false, given: 0, error: '' })
const lists = reactive<Record<HomeTab, HomeList>>({ posts: emptyList(), photos: emptyList(), shaidan: emptyList() })
const side: StickerSide = { kind: 'customer' }
const cur = computed(() => lists[tab.value])

async function load() {
  error.value = ''
  try {
    home.value = await groupHome(gid.value)
    document.title = home.value.group.name
    await nextTick()
    const el = introEl.value
    longIntro.value = !!el && el.scrollHeight > el.clientHeight + 2
  } catch (e) { error.value = groupError(e) }
}
const itemKey = (it: HomeItem) => it.kind + (it.post?.id ?? it.pick?.msg.id ?? 0)
async function read(which: HomeTab, more = false) {
  const l = lists[which]
  if (l.busy) return
  l.busy = true; l.error = ''
  try {
    const r = await groupMoments(gid.value, which, more ? l.given : 0)
    const items = r.items ?? []
    // a further page without what is shown already (im/pageMerge.ts)
    l.items = more ? addPage(l.items, items, itemKey) : items
    l.posts = more ? addPage(l.posts, r.posts, p => p.id) : r.posts
    l.photos = more ? addPage(l.photos, r.photos, ph => ph.url + ph.at) : r.photos
    l.given = (more ? l.given : 0) + (which === 'photos' ? r.photos.length : which === 'posts' ? items.length : r.posts.length)
    l.more = r.more; l.read = true
  } catch (e) {
    // 更多 that failed says so where it was pressed, at the foot of a long
    // list; the bar under the cover is a screen away (review 21f1e0c F10b-18)
    if (more) l.error = groupError(e); else error.value = groupError(e)
  } finally { l.busy = false }
}
// a post asked for by the line in the chat: into view, read further back if need be
async function toPost(id: number) {
  for (let i = 0; i < 5; i++) {
    await nextTick()
    const el = document.querySelector<HTMLElement>(`.gh-posts [data-testid=post][data-id="${id}"]`)
    if (el) { el.scrollIntoView({ block: 'start' }); el.classList.add('gh-lit'); return }
    if (!lists.posts.more) return
    await read('posts', true)
  }
}
onMounted(async () => {
  // not signed in (or no longer): to signing in, and back to this address,
  // the post asked for with it; the page showed the server's refusal over
  // an empty cover (review 21f1e0c F10b-7)
  if (!(await loadCustomer())) { await router.replace(loginRoute(route.fullPath)); return }
  await load()
  if (!home.value) return
  await read('posts')
  const p = Number(route.query.post)
  if (p > 0) await toPost(p)
})
watch(tab, x => { if (!lists[x].read) void read(x) })

const g = computed(() => home.value?.group)
const brand = computed(() => g.value?.brand)
const logo = computed(() => brand.value?.logo ?? '')
const counts = computed(() => home.value?.counts ?? { group: 0, public: 0, picks: 0, shaidan: 0 })
const tabs = computed(() => [
  { k: 'posts' as const, n: counts.value.group + counts.value.public + (counts.value.picks ?? 0) },
  { k: 'photos' as const, n: 0 },
  { k: 'shaidan' as const, n: counts.value.shaidan },
])

// a perk in one line: what it is, and how it stands
function perkKind(p: HomePerk) {
  return p.kind === 'run' ? t('rn.tag') : t('grp.pk.' + p.kind)
}
function perkWhat(p: HomePerk) {
  if (p.kind === 'run' && p.run) return runTitle(p.run, p.run.timezone)
  if (p.kind === 'poll') return p.question ?? ''
  return p.name || couponTitle({ kind: p.coupon_kind ?? 'store_free', value: p.value ?? 0, threshold: p.threshold ?? 0 }, p.currency ?? '')
}
function perkState(p: HomePerk) {
  if (p.state === 'gone') return t('grp.pk.gone_short')
  if (p.kind === 'poll') return t('grp.pk.voters', { n: p.voters ?? 0 })
  if (p.kind === 'run') return p.run && p.state === 'ok' ? t('rn.closes', { time: whenShort(p.run.closes_at) }) : t('grp.pk.ended_short')
  if (p.kind === 'rush' && p.state === 'early' && p.starts_at) return t('grp.pk.starts', { t: whenShort(p.starts_at), n: p.total ?? '∞' })
  if (p.kind === 'rush') return t('grp.pk.rushing', { n: p.left ?? 0 })
  return p.claimed ? t('grp.pk.got_use') : ''
}
const toChat = (seq = 0) => router.push(`/groups/${gid.value}${seq ? '?find=' + seq : ''}`)

function card(v: CardView) {
  const to = cardLink(v)
  if (to) void router.push(to)
}
const openPost = (p: FeedPost | number) => router.push(`/p/${typeof p === 'number' ? p : p.id}?from=group`)
function openPhoto(ph: GroupPhoto) {
  if (ph.seq) void toChat(ph.seq)
  else if (ph.post) void openPost(ph.post)
}
const months = computed(() => byMonth(lists.photos.photos, intlTag()))
const thumbOf = (p: FeedPost) => p.media.find(m => m.t === 'image')?.url ?? p.media.find(m => m.t === 'video')?.poster ?? ''

function goBack() { if (window.history.state?.back) router.back(); else void toChat() }
</script>

<template>
  <div class="phone warm ghome" data-testid="group-home">
    <header class="gh-cover" :class="{ bare: !home?.cover }">
      <img v-if="home?.cover" :src="home.cover" alt="" />
      <button class="gh-back" :aria-label="t('back')" data-testid="gh-back" @click="goBack">
        <svg class="rtl-flip" viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
    </header>
    <div v-if="error" class="banner bad gh-err" data-testid="gh-error">{{ error }}</div>

    <div v-if="home && g && brand" class="gh-body">
      <section class="gh-card" data-testid="gh-card">
        <div class="gh-face">
          <span class="gh-logo"><img v-if="logo" :src="logo" alt="" /><i v-else>{{ [...brand.name][0] }}</i><b>{{ t('grp.mark') }}</b></span>
          <span class="gh-nm"><b data-testid="gh-name">{{ g.name }}</b><small>{{ t('grp.members', { n: g.members }) }} · {{ speakLine(g.speak) }}</small></span>
        </div>
        <template v-if="g.intro">
          <p ref="introEl" class="gh-intro" :class="{ open: introOpen }" data-testid="gh-intro">{{ g.intro }}</p>
          <button v-if="longIntro && !introOpen" type="button" class="link gh-more-intro" @click="introOpen = true">{{ t('gh.more_intro') }}</button>
        </template>
        <div class="gh-btns">
          <button type="button" class="btn primary" data-testid="gh-chat" @click="toChat()">{{ t('gh.open_chat') }}</button>
          <!-- a meetup's group has no code: nobody comes in by one -->
          <button v-if="home.code" type="button" class="btn" data-testid="gh-share" @click="sharing = true">{{ t('gh.share') }}</button>
          <router-link v-if="home.slug" class="btn" :to="`/chat/${home.slug}`" data-testid="gh-dm">{{ t('gh.dm_store') }}</router-link>
        </div>
      </section>

      <button v-if="home.notice" type="button" class="gh-notice" data-testid="gh-notice" @click="toChat()">
        <b>📢 {{ t('grp.notice') }}</b><span>{{ home.notice.text }}</span></button>

      <section v-if="home.perks.length" class="gh-perks" :aria-label="t('gh.perks')">
        <button v-for="p in home.perks" :key="p.id" type="button" class="gh-perk" :class="p.kind" data-testid="gh-perk" :data-kind="p.kind" @click="toChat(p.seq)">
          <i>{{ perkKind(p) }}</i><b>{{ perkWhat(p) }}</b><small>{{ perkState(p) || t('gh.perk_go') }}</small></button>
      </section>

      <nav class="gh-tabs" role="tablist">
        <button v-for="x in tabs" :key="x.k" type="button" role="tab" :aria-selected="tab === x.k" :class="{ on: tab === x.k }" :data-testid="'gh-tab-' + x.k" @click="tab = x.k">
          {{ t('gh.tab.' + x.k) }}<small v-if="x.n">{{ x.n }}</small></button>
      </nav>
      <div v-if="home.muted && tab !== 'photos'" class="banner warn small gh-muted" data-testid="gh-muted">{{ t('gh.muted') }}</div>

      <div v-if="tab === 'posts'" class="gh-posts" data-testid="gh-posts">
        <p v-if="cur.read && !cur.items.length" class="muted gh-none">{{ t('gh.none_posts') }}</p>
        <template v-for="it in cur.items" :key="it.kind + (it.post?.id ?? it.pick?.msg.id)">
          <GroupPickItem v-if="it.pick" :pick="it.pick" :brand="brand.name" :logo="logo" :side="side" :pinned="it.pinned" @chat="toChat(it.pick.msg.seq)" @card="card" />
          <div v-else-if="it.post" class="gh-item" :class="{ pinned: it.pinned }" :data-pinned="it.pinned || null">
            <span v-if="it.pinned" class="gh-pinned" data-testid="gh-pinned">📌 {{ t('gh.pinned') }}</span>
            <PostItem :post="it.post" :slug="home.slug" src="group" @card="card" @open="openPost(it.post)" />
          </div>
        </template>
      </div>
      <div v-else-if="tab === 'photos'" class="gh-photos" data-testid="gh-photos">
        <p class="muted small gh-note">{{ t('gh.photos_note', { n: home.history_days ?? 3 }) }}</p>
        <p v-if="cur.read && !cur.photos.length" class="muted gh-none">{{ t('gh.none_photos') }}</p>
        <template v-for="m in months" :key="m.month">
          <h4>{{ m.month }}</h4>
          <div class="gh-grid">
            <button v-for="ph in m.photos" :key="ph.url + ph.at" type="button" class="gh-ph" data-testid="gh-photo" :data-seq="ph.seq || null" :data-post="ph.post || null" @click="openPhoto(ph)">
              <img :src="ph.url" alt="" loading="lazy" /></button>
          </div>
        </template>
      </div>
      <div v-else class="gh-shaidan" data-testid="gh-shaidan">
        <p class="muted small gh-note">{{ t('gh.shaidan_note') }}</p>
        <p v-if="cur.read && !cur.posts.length" class="muted gh-none">{{ t('gh.none_shaidan') }}</p>
        <div class="gh-two">
          <button v-for="p in cur.posts" :key="p.id" type="button" class="gh-sd" data-testid="gh-sd" :data-id="p.id" @click="openPost(p)">
            <span v-if="thumbOf(p)" class="pic"><img :src="thumbOf(p)" alt="" loading="lazy" /></span>
            <span class="tx">{{ p.body }}</span>
            <span class="by"><b>{{ p.author.name }}</b><small>♡ {{ p.likes }}</small></span>
          </button>
        </div>
      </div>
      <div v-if="cur.more" class="gh-moreb">
        <p v-if="cur.error" class="bad small gh-more-err" role="alert" data-testid="gh-more-error">{{ cur.error }}</p>
        <button class="btn block" :disabled="cur.busy" data-testid="gh-more" @click="read(tab, true)">{{ t('fd.more') }}</button>
      </div>
      <FeedDialogs />
    </div>

    <GroupShare v-if="sharing && home && g && brand" :brand="brand.name" :logo="logo" :group="g.name" :line="t('grp.entry_members', { n: g.members })"
      :gift="home.join_gift ? couponTitle(home.join_gift, home.join_gift.currency) : ''"
      :codes="[{ code: home.code, label: '', hint: '' }]" from="share" @close="sharing = false" />
  </div>
</template>

<style>
.ghome { min-height: 100dvh; padding-bottom: 24px; }
.gh-cover { position: relative; height: 180px; background: var(--red-bg, #9b1c1c); overflow: hidden; }
.gh-cover img { width: 100%; height: 100%; object-fit: cover; display: block; }
.gh-back { position: absolute; top: 10px; inset-inline-start: 10px; border: 0; background: rgba(0, 0, 0, .28); color: #fff; width: 38px; height: 38px; border-radius: 50%; display: grid; place-items: center; cursor: pointer; }
.gh-err { margin: 12px; }
.gh-card { position: relative; margin: -46px 12px 0; background: #fffaf2; border-radius: 16px; padding: 14px 16px; box-shadow: 0 6px 18px rgba(90, 40, 15, .14); display: grid; gap: 10px; }
.gh-face { display: flex; gap: 12px; align-items: flex-start; }
.gh-logo { position: relative; width: 64px; height: 64px; border-radius: 16px; background: var(--red); color: #fff; display: grid; place-items: center; font-size: 26px; font-weight: 700;
  border: 3px solid #fffaf2; flex: none; margin-top: -42px; }
.gh-logo img { width: 100%; height: 100%; object-fit: cover; border-radius: 13px; }
.gh-logo i { font-style: normal; }
.gh-logo b { position: absolute; inset-inline-start: -4px; bottom: -4px; background: var(--gold, #f4cf73); color: var(--red); font-size: 10px; padding: 0 4px; border-radius: 4px; }
.gh-nm { display: grid; gap: 2px; min-width: 0; }
.gh-nm b { font-size: 18px; color: var(--ink); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.gh-nm small { color: var(--muted); font-size: 12.5px; }
.gh-intro { margin: 0; white-space: pre-wrap; color: #5b4636; font-size: 14px; line-height: 1.5; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.gh-intro.open { display: block; }
.gh-more-intro { justify-self: start; margin-top: -6px; font-size: 13px; }
.gh-btns { display: flex; gap: 8px; }
.gh-btns .btn { flex: 1; border-radius: 999px; padding: 8px 6px; font-size: 14px; text-align: center; }
.gh-btns .btn:not(.primary) { background: #fff; border: 1px solid var(--red); color: var(--red); }
.gh-notice { display: flex; gap: 8px; width: calc(100% - 24px); margin: 12px 12px 0; text-align: start; background: #fff7dd; border: 1px solid #f1d58a; border-radius: 12px; padding: 10px 12px;
  font: inherit; font-size: 14px; color: #5b4636; cursor: pointer; }
.gh-notice b { color: #b45309; white-space: nowrap; }
.gh-perks { display: flex; gap: 8px; overflow-x: auto; padding: 12px 12px 2px; scrollbar-width: none; }
.gh-perk { flex: none; width: 140px; display: grid; gap: 2px; text-align: start; border: 1px solid var(--line); background: #fff; border-radius: 12px; padding: 8px 10px; font: inherit; cursor: pointer; }
.gh-perk.rush, .gh-perk.coupon { background: #fff1ec; border-color: #f3c3b4; }
.gh-perk i { font-style: normal; font-size: 11.5px; font-weight: 700; color: var(--red); }
.gh-perk.poll i { color: #2f6ea3; } .gh-perk.run i { color: #8a5a00; }
.gh-perk b { font-size: 13.5px; color: var(--ink); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.gh-perk small { font-size: 12px; color: var(--muted); }
/* a post brought into view (from its line in the chat) stops under the tabs, which stay at the top */
.gh-posts [data-testid=post], .gh-posts .gpi { scroll-margin-top: 52px; }
.gh-more-err { margin: 0 0 8px; text-align: center; }
.gh-tabs { display: flex; gap: 22px; padding: 0 16px; margin-top: 12px; border-bottom: 1px solid var(--line); background: #fffaf2; position: sticky; top: 0; z-index: 2; }
.gh-tabs button { border: 0; background: none; font: inherit; font-size: 15px; padding: 10px 0; color: #6b5a4c; cursor: pointer; border-bottom: 2px solid transparent; }
.gh-tabs button small { font-size: 12px; margin-inline-start: 3px; color: var(--muted); }
.gh-tabs button.on { color: var(--red); font-weight: 700; border-bottom-color: var(--red); }
.gh-muted { margin: 8px 12px 0; }
.gh-posts { background: var(--paper, #fff); }
.gh-item.pinned { position: relative; }
.gh-pinned { position: absolute; top: 8px; inset-inline-end: 14px; z-index: 1; font-size: 11.5px; color: #8a5a00; background: #fff7dd; border: 1px solid #f1d58a; border-radius: 999px; padding: 0 8px; }
.gh-posts .gh-lit { animation: gh-lit 2.4s ease-out; }
@keyframes gh-lit { from { background: #fff3c4; } to { background: transparent; } }
.gh-none { text-align: center; padding: 36px 0; margin: 0; }
.gh-note { margin: 10px 16px 0; }
.gh-photos h4 { margin: 14px 16px 6px; font-size: 14px; color: #5b4636; }
.gh-grid { display: grid; grid-template-columns: repeat(4, 1fr); gap: 3px; padding: 0 12px; }
.gh-ph { border: 0; padding: 0; aspect-ratio: 1; background: #eee3d3; cursor: pointer; overflow: hidden; }
.gh-ph img { width: 100%; height: 100%; object-fit: cover; display: block; }
.gh-two { columns: 2; column-gap: 8px; padding: 10px 12px; }
.gh-sd { break-inside: avoid; display: grid; gap: 6px; width: 100%; margin-bottom: 8px; border: 0; background: #fff; border-radius: 12px; overflow: hidden; text-align: start; font: inherit;
  cursor: pointer; padding: 0 0 8px; box-shadow: 0 1px 3px rgba(60, 30, 10, .08); }
.gh-sd .pic img { width: 100%; display: block; max-height: 220px; object-fit: cover; }
.gh-sd .tx { padding: 0 8px; font-size: 13.5px; color: var(--ink); display: -webkit-box; -webkit-line-clamp: 3; line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; }
.gh-sd .pic + .tx { -webkit-line-clamp: 2; line-clamp: 2; }
.gh-sd .by { display: flex; justify-content: space-between; padding: 0 8px; font-size: 12px; color: var(--muted); }
.gh-sd .by b { font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.gh-moreb { padding: 12px 16px; }
@media (min-width: 768px) {
  .gh-cover { height: 220px; }
  .gh-body { max-width: 760px; margin: 0 auto; }
  .gh-btns .btn { flex: 0 1 180px; }
  .gh-grid { grid-template-columns: repeat(6, 1fr); }
  .gh-two { columns: 3; }
}
</style>
