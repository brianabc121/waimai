<script setup lang="ts">
// 今日要闻 on the mall's home (docs/NEWS_DESIGN.md §5.1): a line under the
// banners, "要闻｜…", turning every few seconds through the few important
// news of the city and the country (at most 3); none where the channel is
// closed. A tap opens the news (its back arrow is the news channel); "×"
// hides the line for 7 days on this phone.
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { t } from '../../i18n'
import { mallCountry } from '../../mall'
import { markSeen, newsPath, newsToday, type NewsCard } from '../../news'

const OFF = 'news-today-off', WEEK = 7 * 24 * 3600 * 1000
const hidden = (() => { try { return Date.now() - Number(localStorage.getItem(OFF) || 0) < WEEK } catch { return false } })()
const items = ref<NewsCard[]>([]), at = ref(0), off = ref(hidden)
let timer = 0

async function load() {
  if (off.value) return
  try { items.value = await newsToday(); at.value = 0 } catch { items.value = [] }
}
onMounted(() => {
  void load()
  timer = window.setInterval(() => { if (items.value.length > 1 && !document.hidden) at.value = (at.value + 1) % items.value.length }, 4000)
})
onBeforeUnmount(() => clearInterval(timer))
watch(mallCountry, (a, b) => { if (a !== b) void load() })

function hide() {
  off.value = true
  try { localStorage.setItem(OFF, String(Date.now())) } catch { /* a private window: hidden for now */ }
}
</script>

<template>
  <div v-if="!off && items.length" class="nwt" data-testid="news-today">
    <router-link :to="newsPath(items[at].id)" class="go" :data-id="items[at].id" @click="markSeen(items[at].id)">
      <b>{{ t('nw.today') }}</b>
      <Transition name="nwt" mode="out-in"><span :key="items[at].id" class="tx">{{ items[at].title }}</span></Transition>
      <i aria-hidden="true">›</i>
    </router-link>
    <button type="button" class="x" :aria-label="t('nw.today_off')" :title="t('nw.today_off')" data-testid="news-today-off" @click="hide">×</button>
  </div>
</template>

<style scoped>
.nwt { display: flex; align-items: center; gap: 4px; margin-top: 10px; background: #fff; border: 1px solid var(--line); border-radius: 10px; padding: 0 4px 0 10px; height: 38px; overflow: hidden; }
.go { flex: 1; min-width: 0; display: flex; align-items: center; gap: 8px; color: var(--ink); text-decoration: none; font-size: 13px; height: 100%; }
.go b { flex: none; color: var(--red); font-weight: 700; padding-inline-end: 8px; border-inline-end: 1px solid var(--line); line-height: 1; }
.tx { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.go i { flex: none; font-style: normal; color: var(--muted); }
.x { flex: none; border: 0; background: none; color: var(--muted); font-size: 18px; width: 28px; height: 28px; cursor: pointer; line-height: 1; }
.nwt-enter-active, .nwt-leave-active { transition: transform .25s, opacity .25s; }
.nwt-enter-from { transform: translateY(60%); opacity: 0; }
.nwt-leave-to { transform: translateY(-60%); opacity: 0; }
</style>
