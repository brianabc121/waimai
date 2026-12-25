<script setup lang="ts">
// 转发 (docs/NEWS_DESIGN.md §5.5, 效果图 04、05): in the app, to the plaza (a
// post with the news's card in it), to a fan group the customer is in (the
// news's card), or as a card copied for a conversation; out of it, the
// phone's own share sheet (on a computer, a few common apps), WeChat and the
// share picture, the link with its title. Every link out carries a code of
// its own, so the data page can say what each way brought; nothing in it
// says who passed it on. Customers do not message one another (the plaza's
// rule), so a friend gets the link.
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { intlTag, t } from '../../i18n'
import { copyCard } from '../../cardClip'
import { groupError, myGroups, sendToGroup, type MyGroup } from '../../groups'
import { inWeChat, newsPath, newsShareCode, sharedNews, type NewsShareWay, type NewsView } from '../../news'
import { stableKey } from '../../retry'
import { shareUrl } from '../../share'
import { gateOr, note, signedIn } from '../feed/feed'
import { drawNewsImage } from './newsImage'

const props = defineProps<{ news: NewsView }>()
const emit = defineEmits<{ close: [] }>()
const router = useRouter()

const link = (code: string) => shareUrl(location.origin, newsPath(props.news.id)) + (code ? `?s=${code}` : '')
const canShare = typeof navigator !== 'undefined' && typeof navigator.share === 'function'
const wechat = inWeChat()
// a code for this way, told to the server after the tap has done its work
function passOn(way: NewsShareWay): string {
  const code = newsShareCode()
  void sharedNews(props.news.id, way, code).catch(() => null)
  return code
}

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
  const code = newsShareCode()
  try {
    await navigator.share({ title: props.news.title, text: props.news.dek || props.news.title, url: link(code) })
    void sharedNews(props.news.id, 'system', code).catch(() => null)
  } catch { /* closed */ }
  emit('close')
}
// on a computer there is no share sheet: the apps people use most
const apps: { way: NewsShareWay; name: string; letter: string; color: string; url: (u: string, title: string) => string }[] = [
  { way: 'whatsapp', name: 'WhatsApp', letter: 'W', color: '#25d366', url: (u, x) => `https://wa.me/?text=${encodeURIComponent(x + ' ' + u)}` },
  { way: 'telegram', name: 'Telegram', letter: 'T', color: '#229ed9', url: (u, x) => `https://t.me/share/url?url=${encodeURIComponent(u)}&text=${encodeURIComponent(x)}` },
  { way: 'facebook', name: 'Facebook', letter: 'f', color: '#1877f2', url: u => `https://www.facebook.com/sharer/sharer.php?u=${encodeURIComponent(u)}` },
  { way: 'line', name: 'LINE', letter: 'L', color: '#06c755', url: u => `https://social-plugins.line.me/lineit/share?url=${encodeURIComponent(u)}` },
]
function app(a: (typeof apps)[number]) {
  window.open(a.url(link(passOn(a.way)), props.news.title), '_blank', 'noopener')
  emit('close')
}
async function copyLink() {
  const code = newsShareCode()
  const s = `${props.news.title} ${link(code)}`
  let ok = false
  try { await navigator.clipboard.writeText(s); ok = true } catch {
    try {
      const el = document.createElement('textarea')
      el.value = s; el.style.position = 'fixed'; el.style.opacity = '0'
      document.body.appendChild(el); el.select(); ok = document.execCommand('copy'); el.remove()
    } catch { ok = false }
  }
  if (ok) { note(t('nw.copied')); void sharedNews(props.news.id, 'link', code).catch(() => null) }
  emit('close')
}

// 分享图: WeChat reads no previews, so its button gives the picture too
const view = ref<'ways' | 'image' | 'groups'>('ways')
const image = ref(''), imageFor = ref<'image' | 'wechat'>('image'), drawing = ref(false)
async function picture(way: 'image' | 'wechat') {
  if (drawing.value) return
  drawing.value = true; imageFor.value = way; view.value = 'image'; image.value = ''
  const n = props.news
  try {
    image.value = await drawNewsImage({
      title: n.title, dek: n.dek, section: n.section.name, place: n.city || regionName(n.country), cover: n.cover?.url, link: link(passOn(way)),
      date: new Date(n.published_at).toLocaleDateString(intlTag(), { year: 'numeric', month: 'long', day: 'numeric' }),
    })
  } catch (e) { note((e as Error)?.message || String(e)); view.value = 'ways' }
  drawing.value = false
}
const fileName = computed(() => `hippo-news-${props.news.id}.png`)
function regionName(cc?: string) {
  if (!cc) return ''
  try { return new Intl.DisplayNames([intlTag()], { type: 'region' }).of(cc) ?? cc } catch { return cc }
}

// 发到群聊: the groups they are in (a store's fans' and those customers made,
// docs/USER_GROUP_DESIGN.md §15), one picked, a line of their own
const groups = ref<MyGroup[] | null>(null), group = ref<MyGroup | null>(null)
const words = ref(''), sending = ref(false), groupErr = ref('')
async function toGroups() {
  if (!(await signedIn(router))) return
  view.value = 'groups'; groupErr.value = ''; group.value = null; carded.value = 0
  try { groups.value = (await myGroups()).groups.filter(g => g.status === 'active') } catch (e) { groupErr.value = groupError(e); groups.value = [] }
}
// carded: the group that has the card, but not their words after it: these
// alone go again (they were lost without a word; review d70f746 F12-7). One
// id per group and what is sent: tried again, nothing is said twice.
const carded = ref(0)
const cardId = stableKey(), lineId = stableKey()
const wordsOnly = computed(() => !!group.value && carded.value === group.value.id)
async function sendGroup() {
  const g = group.value
  if (!g || sending.value) return
  sending.value = true; groupErr.value = ''
  try {
    if (carded.value !== g.id) await sendToGroup(g.id, { kind: 'cards', cards: [{ k: 'news', id: props.news.id }], client_id: cardId.for([g.id, props.news.id]) })
    // their line goes after the card, a message of its own as in the chat
    // (sent with the card it was checked and then kept nowhere)
    const line = words.value.trim()
    if (line) {
      carded.value = g.id
      try { await sendToGroup(g.id, { kind: 'text', body: line, client_id: lineId.for([g.id, line]) }) } catch (e) {
        groupErr.value = t('nw.s_words_failed', { name: g.name, why: groupError(e) })
        sending.value = false
        return
      }
    }
    note(t('nw.s_group_sent', { name: g.name }))
    emit('close')
  } catch (e) {
    // the community's gate the first time (age, rules, a name): the article's dialogs ask, then this goes again
    sending.value = false
    if (gateOr(e, () => void sendGroup())) return
    groupErr.value = groupError(e)
  }
  sending.value = false
}
</script>

<template>
  <div class="sheet-mask nws" @click.self="emit('close')">
    <div class="sheet" data-testid="news-share-sheet">
      <div class="sheet-head">
        <button v-if="view !== 'ways'" type="button" class="btn link small back" data-testid="share-back" @click="view = 'ways'">‹</button>
        <b>{{ view === 'image' ? t('nw.s_image') : view === 'groups' ? t('nw.s_group') : t('nw.s_title') }}</b></div>
      <div v-if="view === 'ways'" class="sheet-body">
        <p class="lbl">{{ t('nw.s_in') }}</p>
        <div class="row-ic">
          <button type="button" data-testid="share-plaza" @click="toPlaza">
            <span class="ic red"><svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><path d="M4 11.5 12 4l8 7.5V20h-5v-5H9v5H4z" /></svg></span>{{ t('nw.s_plaza') }}</button>
          <button type="button" data-testid="share-group" @click="toGroups">
            <span class="ic red"><svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="9" cy="9" r="3.2" /><circle cx="16.5" cy="10" r="2.6" /><path d="M3.5 19c.6-3 2.8-4.6 5.5-4.6s4.9 1.6 5.5 4.6M14.5 14.8c2.6-.4 5 .9 5.8 4.2" /></svg></span>{{ t('nw.s_group') }}</button>
          <button type="button" data-testid="share-card" @click="card">
            <span class="ic gold"><svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><rect x="4" y="5" width="16" height="14" rx="2" /><path d="M8 10h8M8 14h5" /></svg></span>{{ t('cc.copy') }}</button>
        </div>
        <p class="lbl">{{ t('nw.s_out') }}</p>
        <div class="row-ic">
          <button v-if="canShare && !wechat" type="button" data-testid="share-system" @click="system">
            <span class="ic"><svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 15V4M8 8l4-4 4 4M5 12v7h14v-7" /></svg></span>{{ t('nw.s_system') }}</button>
          <button type="button" data-testid="share-wechat" @click="picture('wechat')">
            <span class="ic" style="background:#07c160;color:#fff"><svg viewBox="0 0 24 24" width="22" height="22" fill="currentColor"><ellipse cx="9.5" cy="10" rx="6.5" ry="5.3" /><ellipse cx="15.5" cy="14.5" rx="5.5" ry="4.5" stroke="#07c160" stroke-width="1.2" /></svg></span>{{ t('nw.s_wechat') }}</button>
          <template v-if="!canShare">
            <button v-for="a in apps" :key="a.way" type="button" :data-testid="`share-${a.way}`" @click="app(a)">
              <span class="ic letter" :style="{ background: a.color }">{{ a.letter }}</span>{{ a.name }}</button>
          </template>
          <button type="button" data-testid="share-link" @click="copyLink">
            <span class="ic"><svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1" /></svg></span>{{ t('nw.copy_link') }}</button>
          <button type="button" data-testid="share-image" @click="picture('image')">
            <span class="ic"><svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><rect x="5" y="3.5" width="14" height="17" rx="2" /><path d="M8 7.5h8M8 11h5" /><rect x="12.5" y="14" width="4" height="4" /></svg></span>{{ t('nw.s_image') }}</button>
        </div>
      </div>

      <div v-else-if="view === 'image'" class="sheet-body img-body">
        <p class="small hint" data-testid="share-image-hint">{{ imageFor === 'wechat' ? t('nw.s_wechat_h') : t('nw.s_image_h') }}</p>
        <div v-if="!image" class="muted small">{{ t('loading') }}</div>
        <img v-else :src="image" alt="" class="poster" data-testid="news-share-image" />
        <a v-if="image && !wechat" :href="image" :download="fileName" class="btn primary block" data-testid="share-image-save">{{ t('nw.s_save') }}</a>
      </div>

      <div v-else class="sheet-body grp-body" data-testid="share-groups">
        <div v-if="groups === null" class="muted small">{{ t('loading') }}</div>
        <p v-else-if="!groups.length" class="muted small" data-testid="share-no-groups">{{ t('nw.s_no_groups') }}</p>
        <template v-else>
          <button v-for="g in groups" :key="g.id" type="button" class="grp" :class="{ on: group?.id === g.id }" data-testid="share-group-item" @click="group = g">
            <b>{{ g.name }}</b><small>{{ g.kind === 'own' ? t('nw.s_own') : g.brand.name }} · {{ t('nw.s_members', { n: g.members }) }}</small></button>
          <textarea v-model="words" rows="2" maxlength="200" :placeholder="t('nw.s_group_ph')" data-testid="share-group-words"></textarea>
        </template>
        <div v-if="groupErr" class="banner bad small" data-testid="share-group-error">{{ groupErr }}</div>
        <button v-if="groups?.length" type="button" class="btn primary block" :disabled="!group || sending || (wordsOnly && !words.trim())" data-testid="share-group-send" @click="sendGroup">{{ t(wordsOnly ? 'nw.s_words_again' : 'nw.c_send') }}</button>
      </div>
      <div class="sheet-foot"><button type="button" class="btn block" @click="emit('close')">{{ t('cancel') }}</button></div>
    </div>
  </div>
</template>

<style scoped>
.sheet-head { display: flex; align-items: center; gap: 6px; }
.sheet-head .back { font-size: 22px; padding: 0 6px 0 0; line-height: 1; }
.lbl { margin: 0 0 8px; font-size: 12px; color: var(--muted); }
.row-ic { display: flex; gap: 14px 18px; margin-bottom: 14px; flex-wrap: wrap; }
.row-ic button { border: 0; background: none; display: grid; justify-items: center; gap: 6px; font-size: 12px; color: var(--ink); cursor: pointer; width: 72px; padding: 0; }
.ic { width: 48px; height: 48px; border-radius: 50%; display: grid; place-items: center; background: #f1e6d6; color: #6f5a4b; }
.ic.red { background: var(--red); color: #fff; }
.ic.gold { background: #fbe7b3; color: #7d1d14; }
.ic.letter { color: #fff; font-weight: 700; font-size: 20px; }
.img-body { display: grid; gap: 10px; justify-items: center; }
.img-body .hint { margin: 0; color: #6f5a4b; text-align: center; }
.poster { width: min(100%, 300px); height: auto; border-radius: 8px; box-shadow: 0 2px 12px rgba(59, 29, 20, .18); -webkit-touch-callout: default; }
.grp-body { display: grid; gap: 8px; max-height: 60vh; overflow-y: auto; }
.grp { display: grid; gap: 2px; text-align: start; border: 1px solid var(--line); border-radius: 10px; background: #fff; padding: 10px 12px; cursor: pointer; color: var(--ink); }
.grp.on { border-color: var(--red); background: #fbf1ec; }
.grp small { color: var(--muted); font-size: 12px; }
</style>
