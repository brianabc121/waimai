<script setup lang="ts">
// The follow button (docs/FOLLOW_DESIGN.md §5): the same one wherever a
// person or a store can be followed, in four looks. Not followed: red, "＋
// 关注", or "回关" when they follow the reader; followed: white with a red
// line, "已关注", or "互相关注". One who takes no new followers shows it
// grey (GS7). Pressed while following, it offers 特别关注 and 取消关注
// (GS49, menu), or asks once and unfollows (a line of a list). Whoever is
// not signed in is sent to sign in and comes back.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { checkFollowDot, followError, followLook, followPerson, followStore, starPerson, starStore, type FollowSource, type FollowState } from '../../follows'
import { t } from '../../i18n'
import { note, signedIn } from '../feed/feed'

const props = defineProps<{
  kind: 'person' | 'store'
  // a person's page number, or a store's address
  id: string
  name?: string
  followed?: boolean; followsMe?: boolean; starred?: boolean
  // they take no new followers
  closed?: boolean
  // where it is pressed (GS14); post: on which post, when on one (its heat counts the follow)
  source?: FollowSource
  post?: number
  menu?: boolean
  // the menu opens above the button (at the foot of a card, GS49)
  up?: boolean
  // wide: as wide as its row. quiet: the place it is on says what happened (@said)
  wide?: boolean; quiet?: boolean
  // the store whose page it is on, for signing in there
  slug?: string
}>()
const emit = defineEmits<{ change: [st: FollowState]; star: [on: boolean]; said: [text: string] }>()
const router = useRouter()
const busy = ref(false), open = ref(false)
const look = computed(() => followLook({ followed: props.followed, follows_me: props.followsMe }))
const shut = computed(() => !!props.closed && !props.followed)

function say(text: string) {
  emit('said', text)
  if (!props.quiet) note(text)
}
async function set(on: boolean) {
  open.value = false
  if (busy.value) return
  // from the press itself: a second one while the sign-in is asked about is no second follow
  busy.value = true
  try {
    if (!(await signedIn(router, props.slug))) return
    const st = props.kind === 'person' ? await followPerson(props.id, on, props.source, props.post) : await followStore(props.id, on, props.source, props.post)
    emit('change', st)
    // a store's coupon for this follow (关注礼, GS77) is said first: it is what is new
    // (which coupon is told by a part of its own; when that cannot be fetched
    // the follow is still made, and the coupon still theirs)
    const gift = st.gift
    if (gift) say(await import('../../coupons').then(m => t('fo.done_gift', { c: m.couponTitle(gift, gift.currency) }), () => t('cb.fg.got')))
    else say(on ? t(st.first ? 'fo.done_first' : props.kind === 'person' ? 'fo.done' : 'fo.done_store') : t('fo.undone'))
    checkFollowDot(true)
  } catch (e) { say(followError(e)) } finally { busy.value = false }
}
function press() {
  if (shut.value) return
  if (!props.followed) { void set(true); return }
  if (props.menu) { open.value = !open.value; return }
  if (confirm(t('fo.unfollow_confirm', { name: props.name ?? '' }))) void set(false)
}
async function star() {
  open.value = false
  if (busy.value) return
  const on = !props.starred
  busy.value = true
  try {
    await (props.kind === 'person' ? starPerson : starStore)(props.id, on)
    emit('star', on)
    say(t(on ? 'fo.star_on' : 'fo.star_off'))
  } catch (e) { say(followError(e)) } finally { busy.value = false }
}
// a press anywhere else closes the menu
const close = () => { open.value = false }
watch(open, on => { if (on) setTimeout(() => window.addEventListener('click', close, { once: true })); else window.removeEventListener('click', close) })
onBeforeUnmount(() => window.removeEventListener('click', close))
</script>

<template>
  <span class="fb-wrap" :class="{ wide }">
    <button type="button" class="fb" :class="[shut ? 'shut' : look, { wide }]" :disabled="busy || shut" :aria-pressed="!!followed" :aria-haspopup="menu && followed ? 'menu' : undefined"
      data-testid="follow-btn" :data-look="shut ? 'closed' : look" :data-starred="starred ? '1' : undefined" @click.stop="press">
      <template v-if="shut">{{ t('fo.closed') }}</template>
      <template v-else>
        <svg v-if="!followed" viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2.8" stroke-linecap="round" aria-hidden="true"><path d="M12 5v14M5 12h14" /></svg>
        <svg v-else-if="starred" class="st" viewBox="0 0 24 24" width="13" height="13" aria-hidden="true"><path d="M12 3.6l2.600 5.300 5.800.800-4.200 4.100 1 5.800-5.200-2.700-5.200 2.700 1-5.800-4.200-4.100 5.800-.800z" fill="currentColor" /></svg>
        <span>{{ t('fo.' + look) }}</span>
      </template>
    </button>
    <span v-if="open" class="fb-menu" :class="{ up }" role="menu" data-testid="follow-menu">
      <button type="button" role="menuitem" data-testid="follow-star" @click.stop="star">{{ t(starred ? 'fo.unstar' : 'fo.star') }}</button>
      <button type="button" role="menuitem" class="bad" data-testid="follow-undo" @click.stop="set(false)">{{ t('fo.unfollow') }}</button>
    </span>
  </span>
</template>

<style scoped>
.fb-wrap { position: relative; display: inline-flex; flex: none; max-width: 100%; }
.fb-wrap.wide { display: flex; flex: 1 1 auto; }
.fb { display: inline-flex; align-items: center; justify-content: center; gap: 3px; min-height: 30px; min-width: 0; max-width: 100%; padding: 4px 14px; border-radius: 999px; border: 1.5px solid var(--red, #a02c20); font: inherit; font-size: 13px; font-weight: 600; line-height: 1.25; cursor: pointer; white-space: nowrap; }
.fb span { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
.fb svg { flex: none; }
.fb.follow, .fb.back { background: var(--red, #a02c20); color: #fff; }
.fb.follow:hover:not(:disabled), .fb.back:hover:not(:disabled) { background: var(--red-deep, #8f251b); border-color: var(--red-deep, #8f251b); }
.fb.following, .fb.mutual { background: #fff; color: var(--red, #a02c20); }
.fb .st { color: #d99a1f; }
.fb:disabled { opacity: .65; cursor: default; }
.fb.shut { background: #efe6d8; border-color: #e3d6c1; color: var(--muted, #8a7667); font-weight: 500; opacity: 1; white-space: normal; text-align: center; }
.fb.wide { flex: 1 1 auto; min-height: 40px; font-size: 15px; }
.fb-menu { position: absolute; inset-inline-end: 0; top: calc(100% + 6px); z-index: 30; min-width: 156px; display: grid; padding: 4px; border-radius: 10px; background: #fff; box-shadow: 0 6px 20px rgba(0, 0, 0, .18); }
.fb-wrap.wide .fb-menu { inset-inline: 0; }
.fb-menu.up { top: auto; bottom: calc(100% + 6px); }
.fb-menu button { border: 0; background: none; min-height: 0; padding: 10px 16px; text-align: start; font: inherit; font-size: 14px; color: var(--ink, #2b1d14); cursor: pointer; white-space: nowrap; }
.fb-menu button:hover { background: var(--gold-soft, #fbe7b3); border-radius: 7px; }
.fb-menu .bad { color: var(--red, #a02c20); }
</style>
