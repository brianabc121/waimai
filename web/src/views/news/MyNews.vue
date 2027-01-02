<script setup lang="ts">
// 我的新闻 (docs/NEWS_DESIGN.md §5.6, 效果图 06): the news this customer
// saved (a news taken down says so) and what they said under news, with how
// each comment does: showing, under review, folded or removed, the likes and
// the replies; 推送设置 (§5.7): the safety alerts (on until switched off)
// and the morning news (off until switched on), of the country and city
// whose news they read, and whether this browser gets reminders at all.
import { onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { intlTag, t } from '../../i18n'
import {
  deleteMyNewsComment, myNewsComments, myNewsSaves, newsAgo, newsError, newsPath, newsPrefs, setNewsPrefs, type MyNewsComment, type NewsCard, type NewsPrefs,
} from '../../news'
import { chatPush, enableChatPush, setupChatPush } from '../../webpush'
import { communityError } from '../../posts'
import PlazaPage from '../plaza/PlazaPage.vue'
import MeIntro from '../me/MeIntro.vue'

const route = useRoute(), router = useRouter()
type Tab = 'saves' | 'comments' | 'push'
const TABS: Tab[] = ['saves', 'comments', 'push']
const tab = ref<Tab>(TABS.includes(route.query.tab as Tab) ? route.query.tab as Tab : 'saves')
const prefs = ref<NewsPrefs | null>(null)
const saves = ref<NewsCard[] | null>(null), comments = ref<MyNewsComment[] | null>(null)
const more = ref(false), busy = ref(false), error = ref('')

// the tab asked for last: a slower answer for the tab before does not set
// "more" or "busy" for this one (review 5b80f72 F11a-17)
let seq = 0
async function load(reset = true) {
  const my = ++seq
  busy.value = true; error.value = ''
  try {
    if (tab.value === 'push') {
      const p = await newsPrefs()
      if (my !== seq) return
      prefs.value = p
      await setupChatPush('customer')
    } else if (tab.value === 'saves') {
      const r = await myNewsSaves(reset ? 0 : saves.value?.length ?? 0)
      if (my !== seq) return
      saves.value = reset ? r.items : [...saves.value ?? [], ...r.items]; more.value = r.more
    } else {
      const r = await myNewsComments(reset ? 0 : comments.value?.length ?? 0)
      if (my !== seq) return
      comments.value = reset ? r.items : [...comments.value ?? [], ...r.items]; more.value = r.more
    }
  } catch (e) { if (my === seq) error.value = newsError(e) }
  if (my === seq) busy.value = false
}
onMounted(() => void load())
watch(tab, v => { more.value = false; void router.replace({ query: { tab: v === 'saves' ? undefined : v } }); void load() })

async function setPref(p: { alert?: boolean; daily?: boolean }) {
  error.value = ''
  try { prefs.value = await setNewsPrefs(p) } catch (e) { error.value = newsError(e); prefs.value = await newsPrefs().catch(() => prefs.value) }
}
async function remindHere() {
  await enableChatPush('customer')
  prefs.value = await newsPrefs().catch(() => prefs.value)
}
const placeOf = (p: NewsPrefs) => {
  let c = p.country
  try { c = p.country ? new Intl.DisplayNames([intlTag()], { type: 'region' }).of(p.country) ?? p.country : '' } catch { /* old browser */ }
  return [c, p.city].filter(Boolean).join(' · ')
}
const stateWord = (c: MyNewsComment) => t('nw.st_' + (['published', 'pending', 'checking', 'folded', 'removed'].includes(c.status) ? c.status : 'removed'))
async function remove(c: MyNewsComment) {
  if (!confirm(t('nw.c_delete_ask'))) return
  try { await deleteMyNewsComment(c.id); comments.value = comments.value?.filter(x => x.id !== c.id) ?? null } catch (e) { error.value = communityError(e) }
}
const ICON = 'M5 4h11l3 3v13H5zM8 9h8M8 13h8M8 17h5'
</script>

<template>
  <PlazaPage channel="news" :title="t('nw.mine')" back="/me" :open="false" list tab="me" data-testid="my-news">
    <MeIntro :title="t('nw.mine')" :sub="t('nw.my_sub')" :icon="ICON" />
    <div class="mtabs" role="tablist">
      <button v-for="x in TABS" :key="x" type="button" role="tab" :class="{ on: tab === x }" :data-tab="x" @click="tab = x">{{ t('nw.my_' + x) }}</button>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>

    <template v-if="tab === 'push'">
      <div v-if="!prefs" class="muted">{{ t('loading') }}</div>
      <template v-else>
        <div class="card pf" data-testid="news-prefs">
          <label class="sw"><span><b>{{ t('nw.p_alert') }}</b><small>{{ t('nw.p_alert_h') }}</small></span>
            <input type="checkbox" :checked="prefs.alert" data-testid="news-pref-alert" @change="setPref({ alert: ($event.target as HTMLInputElement).checked })" /></label>
          <label class="sw"><span><b>{{ t('nw.p_daily') }}</b><small>{{ t('nw.p_daily_h') }}</small></span>
            <input type="checkbox" :checked="prefs.daily" data-testid="news-pref-daily" @change="setPref({ daily: ($event.target as HTMLInputElement).checked })" /></label>
          <p class="small muted where" data-testid="news-pref-where">{{ prefs.country ? t('nw.p_where', { place: placeOf(prefs) }) : t('nw.p_nowhere') }}</p>
        </div>
        <div v-if="!chatPush.on" class="card pf-dev" data-testid="news-pref-device">
          <p class="small">{{ chatPush.denied ? t('nw.p_denied') : chatPush.supported ? (prefs.devices ? t('nw.p_other_devices') : t('nw.p_no_device')) : t('nw.p_unsupported') }}</p>
          <button v-if="chatPush.supported && !chatPush.denied" type="button" class="btn primary small" :disabled="chatPush.busy" @click="remindHere">{{ t('nw.p_turn_on') }}</button>
        </div>
        <p class="small muted">{{ t('nw.p_note') }}</p>
      </template>
    </template>
    <template v-else-if="tab === 'saves'">
      <div v-if="!saves" class="muted">{{ t('loading') }}</div>
      <div v-else-if="!saves.length" class="card empty" data-testid="my-news-none">{{ t('nw.my_none_saves') }}<br /><router-link to="/news" class="btn small go">{{ t('nw.title') }}</router-link></div>
      <ul v-else class="card list">
        <li v-for="c in saves" :key="c.id" data-testid="my-news-save" :data-id="c.id" :class="{ gone: c.gone }">
          <router-link :to="newsPath(c.id)">
            <span class="tx"><b><i v-if="c.gone" class="tag">{{ t('nw.gone_tag') }}</i>{{ c.title }}</b>
              <small>{{ [c.section, newsAgo(c.at)].filter(Boolean).join(' · ') }}</small></span>
            <img v-if="c.pic && !c.gone" :src="c.pic" alt="" loading="lazy" width="96" height="54" />
          </router-link>
        </li>
      </ul>
    </template>
    <template v-else>
      <div v-if="!comments" class="muted">{{ t('loading') }}</div>
      <div v-else-if="!comments.length" class="card empty" data-testid="my-news-none">{{ t('nw.my_none_comments') }}</div>
      <div v-else class="cl own-list">
        <div v-for="c in comments" :key="c.id" class="card mc" data-testid="my-news-comment" :data-id="c.id" :data-status="c.status">
          <router-link :to="newsPath(c.news_id) + '#comments'" class="on"><i v-if="c.news_gone" class="tag">{{ t('nw.gone_tag') }}</i>{{ c.news_title }}</router-link>
          <p>{{ c.body }}</p>
          <div class="ops">
            <span class="st" :data-status="c.status">{{ stateWord(c) }}</span>
            <i v-if="c.picked" class="pk">{{ t('nw.c_pick') }}</i>
            <span>{{ t('nw.likes_n', { n: c.likes }) }}</span>
            <span>{{ t('nw.replies_n', { n: c.replies }) }}</span>
            <time>{{ newsAgo(c.at) }}</time>
            <button v-if="c.status !== 'removed'" type="button" class="link" data-testid="my-news-delete" @click="remove(c)">{{ t('nw.c_delete') }}</button>
          </div>
        </div>
      </div>
    </template>
    <button v-if="more" type="button" class="btn block" :disabled="busy" @click="load(false)">{{ t('fd.more') }}</button>
  </PlazaPage>
</template>

<style scoped>
.pf { display: grid; gap: 4px; padding: 6px 14px; }
.sw { display: flex; align-items: center; gap: 12px; padding: 10px 0; cursor: pointer; }
.sw + .sw { border-top: 1px solid var(--line); }
.sw span { flex: 1; display: grid; gap: 3px; }
.sw b { font-size: 15px; font-weight: 600; }
.sw small { color: var(--muted); font-size: 12px; line-height: 1.5; }
.sw input { width: 20px; height: 20px; accent-color: var(--red); flex: none; }
.pf .where { margin: 0 0 6px; }
.pf-dev { display: flex; align-items: center; gap: 10px; }
.pf-dev p { flex: 1; margin: 0; }
.mtabs { display: flex; gap: 20px; font-size: 15px; padding: 0 4px; }
.mtabs button { border: 0; background: none; padding: 4px 0; color: var(--muted); cursor: pointer; font: inherit; }
.mtabs button.on { color: var(--ink); font-weight: 700; box-shadow: inset 0 -3px 0 var(--red, #9b1c1c); }
.empty { text-align: center; color: var(--muted); padding: 28px 12px; line-height: 2; }
.empty .go { margin-top: 6px; }
.list { list-style: none; margin: 0; padding: 0 14px; }
.list li + li { border-top: 1px solid var(--line); }
.list a { display: flex; gap: 12px; align-items: center; padding: 12px 0; color: var(--ink); text-decoration: none; }
.tx { flex: 1; display: grid; gap: 5px; min-width: 0; }
.tx b { font-size: 15px; font-weight: 600; line-height: 1.45; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.tx small { color: var(--muted); font-size: 12px; }
.list img { flex: none; width: 96px; height: 54px; object-fit: cover; border-radius: 6px; background: #efe3d0; }
.gone b { color: #9b8b7d; }
.tag { font-style: normal; font-size: 11px; background: #eee6da; color: #6b5a48; border-radius: 4px; padding: 0 5px; margin-inline-end: 5px; vertical-align: 2px; }
.cl { display: grid; gap: 10px; }
.mc { display: grid; gap: 6px; }
.mc .on { font-size: 13px; color: #6f5a4b; text-decoration: none; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mc p { margin: 0; font-size: 15px; line-height: 1.6; white-space: pre-wrap; overflow-wrap: anywhere; }
.ops { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; font-size: 12px; color: var(--muted); }
.st { border-radius: 4px; padding: 0 6px; background: #e6f2e6; color: #2f6b2f; }
.st[data-status=pending], .st[data-status=checking] { background: #fbe9c8; color: #9a5b00; }
.st[data-status=folded], .st[data-status=removed] { background: #fde2e2; color: #9b1c1c; }
.pk { font-style: normal; font-size: 11px; color: #a06a00; background: #fbe7b3; border-radius: 4px; padding: 0 5px; }
.ops .link { margin-inline-start: auto; border: 0; background: none; padding: 0; min-height: 0; color: var(--muted); font-size: 12px; cursor: pointer; }
</style>
