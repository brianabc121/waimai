<script setup lang="ts">
// 转发 (docs/NEWS_DESIGN.md §5.5, 效果图 04): in the app, to the plaza (a
// post with the news's card in it) or as a card copied for a conversation;
// out of it, the phone's own share sheet and the link with its title.
// Customers do not message one another (the plaza's rule), so a friend gets
// the link.
import { useRouter } from 'vue-router'
import { t } from '../../i18n'
import { copyCard } from '../../cardClip'
import { newsPath, sharedNews, type NewsView } from '../../news'
import { shareUrl } from '../../share'
import { note, signedIn } from '../feed/feed'

const props = defineProps<{ news: NewsView }>()
const emit = defineEmits<{ close: [] }>()
const router = useRouter()

const link = () => shareUrl(location.origin, newsPath(props.news.id))
const canShare = typeof navigator !== 'undefined' && typeof navigator.share === 'function'

// the post goes to the city the customer is in, as every plaza post does
// (docs/FEED_PLAZA_DESIGN.md §10.4): not the one they happen to look at
async function toPlaza() {
  if (!(await signedIn(router))) return
  emit('close')
  void router.push({ path: '/plaza/write', query: { news: String(props.news.id) } })
}
async function card() {
  const n = props.news
  await copyCard({ card: { k: 'news', id: n.id }, name: n.title, pic: n.cover?.small || n.cover?.url, store: n.publisher }, t('nw.s_card', { title: n.title }))
  void sharedNews(n.id, 'card').catch(() => null)
  emit('close')
}
async function system() {
  try {
    await navigator.share({ title: props.news.title, text: props.news.dek || props.news.title, url: link() })
    void sharedNews(props.news.id, 'system').catch(() => null)
  } catch { /* closed */ }
  emit('close')
}
async function copyLink() {
  const s = `${props.news.title} ${link()}`
  let ok = false
  try { await navigator.clipboard.writeText(s); ok = true } catch {
    try {
      const el = document.createElement('textarea')
      el.value = s; el.style.position = 'fixed'; el.style.opacity = '0'
      document.body.appendChild(el); el.select(); ok = document.execCommand('copy'); el.remove()
    } catch { ok = false }
  }
  if (ok) { note(t('nw.copied')); void sharedNews(props.news.id, 'link').catch(() => null) }
  emit('close')
}
</script>

<template>
  <div class="sheet-mask nws" @click.self="emit('close')">
    <div class="sheet" data-testid="news-share-sheet">
      <div class="sheet-head"><b>{{ t('nw.s_title') }}</b></div>
      <div class="sheet-body">
        <p class="lbl">{{ t('nw.s_in') }}</p>
        <div class="row-ic">
          <button type="button" data-testid="share-plaza" @click="toPlaza">
            <span class="ic red"><svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><path d="M4 11.5 12 4l8 7.5V20h-5v-5H9v5H4z" /></svg></span>{{ t('nw.s_plaza') }}</button>
          <button type="button" data-testid="share-card" @click="card">
            <span class="ic gold"><svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><rect x="4" y="5" width="16" height="14" rx="2" /><path d="M8 10h8M8 14h5" /></svg></span>{{ t('cc.copy') }}</button>
        </div>
        <p class="lbl">{{ t('nw.s_out') }}</p>
        <div class="row-ic">
          <button v-if="canShare" type="button" data-testid="share-system" @click="system">
            <span class="ic"><svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 15V4M8 8l4-4 4 4M5 12v7h14v-7" /></svg></span>{{ t('nw.s_system') }}</button>
          <button type="button" data-testid="share-link" @click="copyLink">
            <span class="ic"><svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1" /></svg></span>{{ t('nw.copy_link') }}</button>
        </div>
      </div>
      <div class="sheet-foot"><button type="button" class="btn block" @click="emit('close')">{{ t('cancel') }}</button></div>
    </div>
  </div>
</template>

<style scoped>
.lbl { margin: 0 0 8px; font-size: 12px; color: var(--muted); }
.row-ic { display: flex; gap: 18px; margin-bottom: 14px; flex-wrap: wrap; }
.row-ic button { border: 0; background: none; display: grid; justify-items: center; gap: 6px; font-size: 12px; color: var(--ink); cursor: pointer; width: 72px; padding: 0; }
.ic { width: 48px; height: 48px; border-radius: 50%; display: grid; place-items: center; background: #f1e6d6; color: #6f5a4b; }
.ic.red { background: var(--red); color: #fff; }
.ic.gold { background: #fbe7b3; color: #7d1d14; }
</style>
