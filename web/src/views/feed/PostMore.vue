<script setup lang="ts">
// "更多推荐" under a post's comments (docs/PLAZA_RECO_DESIGN.md §10.7, RC70,
// RC71, 效果图 05): what is like it, in the plaza's small cards, two in a row
// on a phone. More comes as the page is scrolled, for as long as there is
// any; without signing in it is the first ten and "登录看更多".
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { loginRoute } from '../../customer'
import { t } from '../../i18n'
import { postMore, type FeedPost } from '../../posts'
import PlazaCards from '../plaza/PlazaCards.vue'

const props = defineProps<{ id: number }>()
const router = useRouter()
const list = ref<FeedPost[]>([])
const more = ref(false), signIn = ref(false), busy = ref(false)
const end = ref<HTMLElement | null>(null)
// the post changes under the page (/p/1 to /p/2): an answer for the old one is dropped
let seq = 0
async function load(first: boolean) {
  if (busy.value && !first) return
  const n = first ? ++seq : seq
  if (first) { list.value = []; more.value = false; signIn.value = false }
  busy.value = true
  try {
    const page = await postMore(props.id, first ? [] : list.value.map(p => p.id))
    if (n !== seq) return
    const have = new Set(list.value.map(p => p.id))
    list.value = list.value.concat(page.posts.filter(p => !have.has(p.id)))
    // a page of nothing new ends it: the list never asks for ever
    more.value = page.more && page.posts.some(p => !have.has(p.id))
    signIn.value = !!page.sign_in
  } catch { if (n === seq) more.value = false } finally { if (n === seq) busy.value = false }
  // the end of the list may still be on the screen (a few short cards): the
  // watcher speaks only when that changes, so it is asked again
  if (n === seq && more.value) void nextTick(look)
}
watch(() => props.id, () => void load(true), { immediate: true })

let watcher: IntersectionObserver | null = null
function look() {
  if (!watcher || !end.value) return
  watcher.unobserve(end.value)
  watcher.observe(end.value)
}
onMounted(() => {
  if (!('IntersectionObserver' in window) || !end.value) return
  watcher = new IntersectionObserver(es => { if (es.some(e => e.isIntersecting) && more.value && !busy.value) void load(false) }, { rootMargin: '600px' })
  watcher.observe(end.value)
})
onBeforeUnmount(() => watcher?.disconnect())
const login = () => void router.push(loginRoute(router.currentRoute.value.fullPath))
</script>

<template>
  <section v-show="list.length" class="pm" data-testid="more-posts" :data-n="list.length">
    <h3>{{ t('fd.more_title') }}</h3>
    <PlazaCards :posts="list" src="plaza" />
    <button v-if="more && !busy" type="button" class="pm-next" data-testid="more-posts-next" @click="load(false)">{{ t('fd.more_next') }}</button>
    <p v-if="busy && list.length" class="pm-busy muted">{{ t('loading') }}</p>
    <div v-if="signIn" class="pm-in" data-testid="more-posts-login">
      <span>{{ t('fd.more_login_hint') }}</span>
      <button type="button" data-testid="more-posts-login-go" @click="login">{{ t('fd.more_login') }}</button>
    </div>
  </section>
  <div ref="end" class="pm-end" aria-hidden="true"></div>
</template>

<style scoped>
.pm { display: grid; gap: 10px; margin-top: 14px; min-width: 0; }
.pm h3 { margin: 0; font-size: 15px; font-weight: 700; color: #3b2a1f; }
@media (min-width: 768px) { .pm { gap: 14px; } .pm h3 { font-size: 18px; } }
.pm-next { justify-self: center; border: 1px solid var(--red, #9b1c1c); background: #fff; color: var(--red, #9b1c1c); border-radius: 999px; padding: 8px 22px; font-size: 14px; cursor: pointer; }
.pm-busy { text-align: center; margin: 0; font-size: 13px; }
.pm-in { display: grid; justify-items: center; gap: 8px; padding: 14px 12px; border-radius: 12px; background: #fbf4e8; color: #6f5a4b; font-size: 13px; text-align: center; }
.pm-in button { border: 0; border-radius: 999px; background: var(--red, #9b1c1c); color: #fff; font-weight: 700; padding: 9px 26px; font-size: 14px; cursor: pointer; }
.pm-end { height: 1px; }
</style>
