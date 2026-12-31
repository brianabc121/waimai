<script setup lang="ts">
// A conversation's pictures and videos, links and cards (docs/IM_UX_DESIGN.md
// §6.16, mockup 06 right): three tabs, the newest first, by month. A picture
// opens full screen, a video and a link in the conversation where they were
// sent; a coupon in a card is claimed as anywhere else.
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { intlTag, t } from '../../i18n'
import { convId, loadInbox, rowLink } from '../../inbox'
import { findInConv, type ConvHit } from '../../im/find'
import { cardKey, cardLink, claimFromCard, lookCards, readRefs, type CardRef, type CardView } from '../../cards'
import MePage from '../me/MePage.vue'
import LinkText from './LinkText.vue'
import MediaViewer, { type ViewPic } from './MediaViewer.vue'
import './im.css'
import { lazyPart } from '../../lazyPart'

// what is on a card brings the directory, events, homes and more: down only where there is one
const CardMessage = lazyPart(() => import('../chat/CardMessage.vue'), 'card')

const props = defineProps<{ kind: string; id: string }>()
const router = useRouter()
type Tab = 'photo' | 'link' | 'card'
const TABS: Tab[] = ['photo', 'link', 'card']
const tab = ref<Tab>('photo')
const hits = ref<ConvHit[]>([]), more = ref(false), busy = ref(false), error = ref('')
const views = ref<Record<string, CardView>>({})
const chat = ref('') // the conversation's own address
const PAGE = 60

// seq: only the latest read lands; a tab picked while one was on its way is
// read at once, not left with the other tab's hits (review 5b80f72 F10a-5)
let seq = 0
async function read(next = false) {
  if (next && busy.value) return
  const n = ++seq, which = tab.value
  busy.value = true; error.value = ''
  try {
    const before = next && hits.value.length ? hits.value[hits.value.length - 1].at : ''
    const r = await findInConv(props.kind, props.id, '', which, before)
    if (n !== seq) return
    hits.value = next ? [...hits.value, ...r.hits] : r.hits
    more.value = r.hits.length >= PAGE
    if (which === 'card') {
      const refs = r.hits.flatMap(h => refsOf(h)).filter(c => !views.value[cardKey(c)])
      if (refs.length) {
        const got = await lookCards({ kind: 'customer' }, refs, []).catch(() => null)
        for (const v of got?.cards ?? []) views.value[cardKey(v)] = v
      }
    }
  } catch (e) { if (n === seq) error.value = (e as Error).message } finally { if (n === seq) busy.value = false }
}
watch(tab, () => { hits.value = []; void read() })
watch(() => [props.kind, props.id], async () => {
  void read()
  const box = await loadInbox().catch(() => null)
  const r = box?.rows.find(x => x.kind === props.kind && convId(x) === props.id)
  chat.value = r ? rowLink(r) : ''
}, { immediate: true })

const refsOf = (h: ConvHit): CardRef[] => { try { return readRefs(JSON.parse(h.text ?? '')) } catch { return [] } }
// by month, newest first
const months = computed(() => {
  const out: { label: string; hits: ConvHit[] }[] = []
  const thisYear = new Date().getFullYear()
  for (const h of hits.value) {
    const d = new Date(h.at)
    const label = d.toLocaleDateString(intlTag(), d.getFullYear() === thisYear ? { month: 'long' } : { year: 'numeric', month: 'long' })
    if (out[out.length - 1]?.label !== label) out.push({ label, hits: [] })
    out[out.length - 1].hits.push(h)
  }
  return out
})
const pics = computed<ViewPic[]>(() => hits.value.filter(h => h.what !== 'video' && h.url).map(h => ({ key: h.msg, src: h.url!, at: h.at, who: h.mine ? t('ix.me') : '' })))
const picAt = ref(-1)
// where it was sent, in the conversation
function inChat(msg: string) { if (chat.value) void router.push(`${chat.value}?find=${encodeURIComponent(msg)}`) }
function open(h: ConvHit) {
  if (h.what === 'video' || !h.url) { inChat(h.msg); return }
  picAt.value = pics.value.findIndex(p => p.key === h.msg)
}
function goCard(v: CardView) { const to = cardLink(v); if (to) void router.push(to) }
// a coupon is claimed as in the conversation; a group's in the group
const claiming = ref('')
async function claim(h: ConvHit, v: CardView) {
  if ((props.kind !== 'store' && props.kind !== 'support') || !v.slug) { inChat(h.msg); return }
  claiming.value = cardKey(v)
  try { await claimFromCard(v.slug, v.id, props.kind === 'support' ? 'support' : 'chat', h.msg); views.value[cardKey(v)] = { ...v, claimed: true } }
  catch (e) { error.value = (e as Error).message }
  claiming.value = ''
}
const hhmm = (iso: string) => new Date(iso).toLocaleString(intlTag(), { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })
</script>

<template>
  <MePage :title="t('ix.ab_media')" back="/messages" active="messages">
    <div class="ix-media" data-testid="conv-media">
      <nav class="im-tabs" role="tablist">
        <button v-for="k in TABS" :key="k" type="button" role="tab" :aria-selected="tab === k" :class="{ on: tab === k }" :data-testid="'media-tab-' + k" @click="tab = k">{{ t('ix.media_' + k) }}</button>
      </nav>
      <div v-if="error" class="banner bad">{{ error }}</div>
      <template v-for="m in months" :key="m.label">
        <h4 class="im-month">{{ m.label }}</h4>
        <div v-if="tab === 'photo'" class="im-grid">
          <button v-for="h in m.hits" :key="h.msg" type="button" class="im-pic" data-testid="media-pic" :data-msg="h.msg" @click="open(h)">
            <video v-if="h.what === 'video'" :src="h.url" muted preload="metadata"></video>
            <img v-else v-small="130" :src="h.url" alt="" loading="lazy" />
            <i v-if="h.what === 'video'" aria-hidden="true">▶</i>
          </button>
        </div>
        <div v-else-if="tab === 'link'" class="im-list">
          <div v-for="h in m.hits" :key="h.msg" class="im-link" data-testid="media-link">
            <LinkText :text="h.text ?? ''" />
            <button type="button" class="btn link small" @click="inChat(h.msg)">{{ hhmm(h.at) }} · {{ t('ix.media_in_chat') }}</button>
          </div>
        </div>
        <div v-else class="im-list">
          <div v-for="h in m.hits" :key="h.msg" class="im-card" data-testid="media-card">
            <CardMessage v-if="refsOf(h).some(c => views[cardKey(c)])" :refs="refsOf(h).filter(c => views[cardKey(c)])" :views="views" viewer="customer" :mine="false" :busy="claiming" @go="goCard" @claim="v => claim(h, v)" />
            <span v-else class="muted">{{ t('ix.find_card') }}</span>
            <button type="button" class="btn link small" @click="inChat(h.msg)">{{ hhmm(h.at) }} · {{ t('ix.media_in_chat') }}</button>
          </div>
        </div>
      </template>
      <p v-if="!busy && !hits.length && !error" class="muted im-none" data-testid="media-none">{{ t('ix.media_none') }}</p>
      <button v-if="more" type="button" class="btn small im-more" :disabled="busy" data-testid="media-more" @click="read(true)">{{ t('ix.media_more') }}</button>
      <p v-if="busy" class="muted im-none">{{ t('loading') }}</p>
    </div>
    <MediaViewer v-if="picAt >= 0 && pics.length" :pics="pics" :start="picAt" @close="picAt = -1" @locate="k => { picAt = -1; inChat(k) }" />
  </MePage>
</template>
