<script setup lang="ts">
// 我的新闻 (docs/NEWS_DESIGN.md §5.6, 效果图 06): the news this customer
// saved (a news taken down says so) and what they said under news, with how
// each comment does: showing, under review, folded or removed, the likes and
// the replies. The push settings come with the pushes (the third batch).
import { onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../../i18n'
import { deleteMyNewsComment, myNewsComments, myNewsSaves, newsAgo, newsError, newsPath, type MyNewsComment, type NewsCard } from '../../news'
import { communityError } from '../../posts'
import MePage from '../me/MePage.vue'
import MeIntro from '../me/MeIntro.vue'

const route = useRoute(), router = useRouter()
type Tab = 'saves' | 'comments'
const tab = ref<Tab>(route.query.tab === 'comments' ? 'comments' : 'saves')
const saves = ref<NewsCard[] | null>(null), comments = ref<MyNewsComment[] | null>(null)
const more = ref(false), busy = ref(false), error = ref('')

async function load(reset = true) {
  busy.value = true; error.value = ''
  try {
    if (tab.value === 'saves') {
      const r = await myNewsSaves(reset ? 0 : saves.value?.length ?? 0)
      saves.value = reset ? r.items : [...saves.value ?? [], ...r.items]; more.value = r.more
    } else {
      const r = await myNewsComments(reset ? 0 : comments.value?.length ?? 0)
      comments.value = reset ? r.items : [...comments.value ?? [], ...r.items]; more.value = r.more
    }
  } catch (e) { error.value = newsError(e) }
  busy.value = false
}
onMounted(() => void load())
watch(tab, v => { more.value = false; void router.replace({ query: { tab: v === 'saves' ? undefined : v } }); void load() })

const stateWord = (c: MyNewsComment) => t('nw.st_' + (['published', 'pending', 'checking', 'folded', 'removed'].includes(c.status) ? c.status : 'removed'))
async function remove(c: MyNewsComment) {
  if (!confirm(t('nw.c_delete_ask'))) return
  try { await deleteMyNewsComment(c.id); comments.value = comments.value?.filter(x => x.id !== c.id) ?? null } catch (e) { error.value = communityError(e) }
}
const ICON = 'M5 4h11l3 3v13H5zM8 9h8M8 13h8M8 17h5'
</script>

<template>
  <MePage :title="t('nw.mine')" back="/me" data-testid="my-news">
    <MeIntro :title="t('nw.mine')" :sub="t('nw.my_sub')" :icon="ICON" />
    <div class="mtabs" role="tablist">
      <button v-for="x in (['saves', 'comments'] as const)" :key="x" type="button" role="tab" :class="{ on: tab === x }" :data-tab="x" @click="tab = x">{{ t('nw.my_' + x) }}</button>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>

    <template v-if="tab === 'saves'">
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
      <div v-else class="cl">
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
  </MePage>
</template>

<style scoped>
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
