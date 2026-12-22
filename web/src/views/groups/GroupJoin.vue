<script setup lang="ts">
// The page of a group code, /g/<code> (docs/CUSTOMER_GROUP_DESIGN.md §7.2,
// mockup 02): the group, its rules and who may speak, and one button. A
// customer already in another group of the brand is offered to go there or
// to move; full, banned and closed say so plainly. Opened by a scan (the
// store's QR, a member's card, 2026-12-20): one who signs in first comes back
// here and is put in without a second press.
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '../../api'
import { loadCustomer, loginRoute } from '../../customer'
import { couponTitle } from '../../coupons'
import { t } from '../../i18n'
import { storePath } from '../../site'
import { GROUP_SOURCES, groupError, groupJoinInfo, joinGroup, speakLine, type GroupJoinInfo } from '../../groups'
import type { FeedPost } from '../../posts'

const props = defineProps<{ code: string }>()
const route = useRoute(), router = useRouter()
const info = ref<GroupJoinInfo | null>(null)
const error = ref(''), gone = ref(false), busy = ref(false)
const other = ref<{ id: number; name: string } | null>(null)
const source = computed(() => {
  const f = String(route.query.from ?? '')
  return (GROUP_SOURCES as readonly string[]).includes(f) ? f : 'qr'
})

async function load() {
  error.value = ''
  await loadCustomer()
  try {
    info.value = await groupJoinInfo(props.code)
    document.title = info.value.group?.name || t('grp.title')
    const mine = info.value.mine
    if (mine && info.value.group && mine.id !== info.value.group.id) other.value = { id: mine.id, name: mine.name }
  } catch (e) {
    if (e instanceof ApiError && (e.status === 404 || e.code === 'NOT_FOUND' || e.code === 'GROUP_GONE')) gone.value = true
    else error.value = groupError(e)
  }
}
// "I pressed join, then went to sign in": kept on this device, in this tab,
// for this code and a quarter of an hour. It was a ?join=1 in the address,
// which anyone could put in a link or print in a QR: whoever opened it
// signed in was put in the group without pressing anything (review 21f1e0c
// F10b-2).
const ASKED = 'group-join-asked'
function askedToJoin(): boolean {
  try {
    const v = JSON.parse(sessionStorage.getItem(ASKED) || 'null') as { code?: string; at?: number } | null
    sessionStorage.removeItem(ASKED)
    return !!v && v.code === props.code && typeof v.at === 'number' && Date.now() - v.at < 15 * 60 * 1000
  } catch { return false }
}
onMounted(async () => {
  const asked = askedToJoin()
  await load()
  // an old link may still carry the mark: it means nothing now, and goes
  if (route.query.join !== undefined) {
    const query = { ...route.query }
    delete query.join
    await router.replace({ query })
  }
  // back from signing in to join: join now, once
  if (asked && info.value?.signed_in && !blocked.value && !other.value) await join()
})

const here = computed(() => !!info.value?.mine && info.value.mine.id === info.value.group?.id)
// the joining gift a first join brings (§7.3, §10.1); moving brings none
const gift = computed(() => info.value?.gift && !other.value && !here.value ? couponTitle(info.value.gift, info.value.gift.currency) : '')
async function join(move = false) {
  const i = info.value
  if (!i || busy.value) return
  if (!i.signed_in) {
    try { sessionStorage.setItem(ASKED, JSON.stringify({ code: props.code, at: Date.now() })) } catch { /* private mode: one more press after signing in */ }
    await router.push(loginRoute(route.fullPath))
    return
  }
  if (here.value && i.mine) { await router.replace(`/groups/${i.mine.id}`); return }
  busy.value = true; error.value = ''
  try {
    const r = await joinGroup(props.code, source.value, move)
    await router.replace(`/groups/${r.group_id}`)
  } catch (e) {
    if (e instanceof ApiError && e.code === 'IN_OTHER_GROUP') other.value = { id: Number(e.details?.group_id), name: String(e.details?.name ?? '') }
    else error.value = groupError(e)
  } finally { busy.value = false }
}
// opened by a scan there is nothing behind: the store, or the home page
function goBack() {
  if (window.history.state?.back) router.back()
  else void router.replace(info.value?.slug ? storePath(info.value.slug) : '/')
}
// what is on the group's home (docs/PROFILE_MOMENTS_DESIGN.md §7.8): the brand's latest public posts, and a line of what joining shows
const preview = computed(() => {
  const p = info.value?.preview
  return p && (p.posts.length || p.group_posts || p.picks || p.perks) ? p : null
})
const lockLine = computed(() => {
  const p = preview.value
  if (!p) return ''
  const lock = p.group_posts && p.picks ? t('gh.preview_lock2', { n: p.group_posts, m: p.picks })
    : p.group_posts ? t('gh.preview_lock', { n: p.group_posts }) : p.picks ? t('gh.preview_picks_only', { m: p.picks }) : ''
  return [lock, p.perks ? t('gh.preview_perks', { n: p.perks }) : ''].filter(Boolean).join('，')
})
const thumbOf = (p: FeedPost) => p.media.find(m => m.t === 'image')?.url ?? p.media.find(m => m.t === 'video')?.poster ?? ''
const blocked = computed(() => {
  const i = info.value
  if (!i) return ''
  return i.closed ? t('grp.closed') : i.banned ? t('grp.banned') : i.full && !here.value ? t('grp.full') : ''
})
</script>

<template>
  <div class="phone warm gjoin" data-testid="group-join">
    <header class="gj-top">
      <button class="gj-back" :aria-label="t('back')" data-testid="gj-back" @click="goBack"><svg class="rtl-flip" viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
    </header>
    <div v-if="gone" class="card gj-card" data-testid="gj-gone">
      <p>{{ t('grp.bad_code') }}</p>
      <router-link to="/" class="btn block">{{ t('grp.see_store') }}</router-link>
    </div>
    <div v-else-if="info" class="card gj-card">
      <template v-if="info.group">
        <span class="gj-logo"><img v-if="info.group.brand.logo" :src="info.group.brand.logo" alt="" /><i v-else>{{ [...info.group.brand.name][0] }}</i><b>{{ t('grp.mark') }}</b></span>
        <h1 data-testid="gj-name">{{ info.group.name }}</h1>
        <p class="muted small">{{ t('grp.of_store', { store: info.store }) }} · {{ t('grp.members', { n: info.group.members }) }}</p>
        <p v-if="info.group.intro" class="gj-intro">{{ info.group.intro }}</p>
        <div class="gj-rules">
          <b>{{ t('grp.rules') }}</b>
          <ol><li>{{ t('grp.rule1') }}</li><li>{{ t('grp.rule2') }}</li><li>{{ t('grp.rule3') }}</li></ol>
          <p class="small">{{ t('grp.speak_line', { how: speakLine(info.group.speak) }) }}</p>
        </div>
      </template>
      <section v-if="preview" class="gj-preview" data-testid="gj-preview">
        <div class="gj-pv-h"><b>{{ t('gh.preview_title') }}</b><small>{{ t('gh.preview_public') }}</small></div>
        <router-link v-for="p in preview.posts" :key="p.id" :to="`/p/${p.id}`" class="gj-pv" data-testid="gj-pv-post" :data-id="p.id">
          <span v-if="thumbOf(p)" class="pic"><img :src="thumbOf(p)" alt="" loading="lazy" /></span><span class="tx">{{ p.body }}</span></router-link>
        <p v-if="lockLine" class="gj-lock" data-testid="gj-lock">🔒 {{ lockLine }}</p>
      </section>
      <div v-if="gift && !blocked" class="gj-gift" data-testid="gj-gift">
        <b>🎁 {{ t('grp.gift_offer', { what: gift }) }}</b>
        <small>{{ t('grp.gift_note', { n: info.gift!.valid_days }) }}</small>
      </div>
      <div v-if="error" class="banner bad" data-testid="gj-error">{{ error }}</div>
      <div v-if="blocked" class="banner warn" data-testid="gj-blocked">{{ blocked }}</div>
      <template v-else-if="other" >
        <div class="banner" data-testid="gj-other">{{ t('grp.in_other', { name: other.name }) }}</div>
        <router-link class="btn block" :to="`/groups/${other.id}`" data-testid="gj-go-other">{{ t('grp.go_other') }}</router-link>
        <button class="btn primary block" :disabled="busy" data-testid="gj-move" @click="join(true)">{{ t('grp.move') }}</button>
        <p class="small muted">{{ t('grp.move_note') }}</p>
      </template>
      <button v-else-if="info.group" class="btn primary block gj-go" :disabled="busy" data-testid="gj-join" @click="join()">
        {{ here ? t('grp.open') : info.signed_in ? t('grp.join') : t('grp.join_login') }}</button>
      <p v-if="info.group && !blocked && !here" class="small muted">{{ t('grp.join_note') }}</p>
      <router-link v-if="info.slug" class="btn link small" :to="storePath(info.slug)" data-testid="gj-store">{{ t('grp.see_store') }} ›</router-link>
    </div>
    <div v-else-if="error" class="banner bad" style="margin:16px">{{ error }}</div>
  </div>
</template>

<style>
.gjoin { min-height: 100dvh; }
.gj-top { height: 140px; background: var(--red-bg); display: flex; align-items: flex-start; padding: 10px; }
.gj-back { border: 0; background: rgba(255, 255, 255, .15); color: #fff; width: 38px; height: 38px; border-radius: 50%; display: grid; place-items: center; cursor: pointer; }
.gj-card { margin: -70px 16px 16px; display: grid; gap: 10px; justify-items: center; text-align: center; padding: 20px 18px; }
.gj-card > .btn, .gj-card > .banner { justify-self: stretch; }
.gj-card h1 { margin: 4px 0 0; font-size: 20px; }
.gj-card p { margin: 0; }
.gj-logo { position: relative; width: 76px; height: 76px; border-radius: 20px; background: var(--red); color: #fff; display: grid; place-items: center; font-size: 30px; font-weight: 700;
  box-shadow: 0 6px 18px rgba(90, 40, 15, .2); }
.gj-logo img { width: 100%; height: 100%; object-fit: cover; border-radius: inherit; }
.gj-logo i { font-style: normal; }
.gj-logo b { position: absolute; inset-inline-end: -6px; bottom: -6px; background: var(--gold); color: var(--red); font-size: 12px; padding: 1px 6px; border-radius: 6px; }
.gj-intro { white-space: pre-wrap; color: var(--ink); }
.gj-rules { justify-self: stretch; text-align: start; background: var(--paper); border: 1px solid var(--line); border-radius: 12px; padding: 10px 14px; }
.gj-rules ol { margin: 6px 0; padding-inline-start: 20px; color: var(--muted); font-size: 13.5px; }
.gj-go { font-size: 16px; padding: 12px; }
.gj-preview { justify-self: stretch; text-align: start; display: grid; gap: 8px; background: #fff; border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; }
.gj-pv-h { display: flex; justify-content: space-between; align-items: baseline; } .gj-pv-h small { color: var(--muted); font-size: 12px; }
.gj-pv { display: flex; gap: 10px; align-items: center; color: var(--ink); text-decoration: none; font-size: 13.5px; }
.gj-pv .pic { width: 44px; height: 44px; border-radius: 8px; overflow: hidden; flex: none; background: #eee3d3; }
.gj-pv .pic img { width: 100%; height: 100%; object-fit: cover; }
.gj-pv .tx { min-width: 0; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.gj-lock { margin: 0; border: 1px dashed #e6c27a; background: repeating-linear-gradient(135deg, #fffaf0 0 8px, #fff5e0 8px 16px); border-radius: 10px; padding: 8px 10px; color: #8a5a00; font-size: 13px; }
.gj-gift { justify-self: stretch; display: grid; gap: 2px; background: #fff6ec; border: 1px dashed #e6a26a; border-radius: 12px; padding: 10px 14px; }
.gj-gift b { color: var(--red); } .gj-gift small { color: var(--muted); }
</style>
