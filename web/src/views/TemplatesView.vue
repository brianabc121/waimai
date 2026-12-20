<script setup lang="ts">
// The store page's templates (docs/STORE_THEME_DESIGN.md §7.1, mockup 06):
// "in use" has a card for each way in (delivery, the table's QR menu, the
// tablet) and for each brand's delivery page: the template and colour scheme
// guests see, when it was published, a draft not yet published, and the
// history of the last 20, each of which can be gone back to. "Design" opens
// the editor (themes/ThemeEditor.vue). The store's logo and cover are the
// store's own, in Settings (Q5).
import { computed, onMounted, ref } from 'vue'
import { get, post } from '../api'
import { t, whenText } from '../i18n'
import { session } from '../session'
import type { Brand, ChannelTheme, ThemeDef, ThemeHistoryEntry, ThemeLook } from '../types'
import { changesText, presetName, schemeName, themeName, themeShot } from './themes/catalog'
import { lookChanges } from './themes/themeLook'

interface Card { key: string; brand: Brand | null; ct: ChannelTheme }
const bid = session.branchId!
const cards = ref<Card[]>([])
const themes = ref<ThemeDef[]>([])
const versionOf = (l: ThemeLook) => l.version || themes.value.find(d => d.key === l.theme)?.version || ''
const error = ref('')
const notice = ref('')
const busy = ref(false)
// the card whose history is open, and its history
const open = ref<Card | null>(null)
const history = ref<ThemeHistoryEntry[]>([])

const brandQ = (b: Brand | null) => (b ? `?brand=${b.id}` : '')
async function load() {
  // a brand of the store has its own delivery page (Q6); the dine-in ways
  // in are the store's
  let brands: Brand[] = []
  try { brands = (await get<{ brands: Brand[] }>(`/merchant/branches/${bid}/brands`)).brands } catch { /* none */ }
  const main = await get<{ channels: ChannelTheme[]; themes: ThemeDef[] }>(`/merchant/branches/${bid}/themes`)
  themes.value = main.themes
  const list: Card[] = main.channels.map(ct => ({ key: `0-${ct.channel}`, brand: null, ct }))
  for (const b of brands.filter(b => !b.is_main && b.status === 'active' && b.delivery)) {
    const r = await get<{ channels: ChannelTheme[] }>(`/merchant/branches/${bid}/themes${brandQ(b)}`)
    const ct = r.channels.find(c => c.channel === 'delivery')
    if (ct) list.push({ key: `${b.id}-delivery`, brand: b, ct })
  }
  cards.value = list
  if (open.value) {
    open.value = list.find(c => c.key === open.value?.key) ?? null
    if (open.value) await loadHistory(open.value)
  }
}
onMounted(() => load().catch(e => { error.value = (e as Error).message }))

const title = (c: Card) => c.brand ? t('tm.card.brand', { name: c.brand.name, channel: t('ch.' + c.ct.channel) }) : t('ch.' + c.ct.channel)
const editTo = (c: Card) => ({ path: `/merchant/templates/edit/${c.ct.channel}`, query: c.brand ? { brand: String(c.brand.id) } : {} })
const draftText = (c: Card) => c.ct.draft ? changesText(lookChanges(c.ct.published, c.ct.draft), c.ct.draft.theme) : ''

async function loadHistory(c: Card) {
  history.value = (await get<{ history: ThemeHistoryEntry[] }>(`/merchant/branches/${bid}/themes/${c.ct.channel}/history${brandQ(c.brand)}`)).history
}
async function toggleHistory(c: Card) {
  error.value = ''; notice.value = ''
  if (open.value?.key === c.key) { open.value = null; return }
  try { await loadHistory(c); open.value = c } catch (e) { error.value = (e as Error).message }
}
// what each published one changed from the one before it (the oldest kept
// one may have had one before it that is no longer kept)
const rows = computed(() => history.value.map((h, i) => {
  const prev = history.value[i + 1]?.look ?? null
  let what: string
  if (h.restored_from) {
    const from = history.value.find(x => x.id === h.restored_from)
    what = from ? t('tm.chg.restored', { when: whenText(from.published_at) }) : t('tm.chg.restored_old')
  } else if (!prev && history.value.length >= 20) what = presetName(h.look.theme, h.look.preset)
  else what = changesText(lookChanges(prev, h.look), h.look.theme)
  return { h, what, name: `${themeName(h.look.theme)} ${versionOf(h.look)}`.trim() }
}))
async function restore(h: ThemeHistoryEntry) {
  const c = open.value
  if (!c || !confirm(t('tm.hist.restore_q', { when: whenText(h.published_at) }))) return
  busy.value = true; error.value = ''; notice.value = ''
  try {
    await post(`/merchant/branches/${bid}/themes/${c.ct.channel}/history/${h.id}/restore${brandQ(c.brand)}`)
    await load()
    notice.value = t('tm.hist.restored')
  } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
</script>

<template>
  <div class="page">
    <h1 style="margin-bottom:12px">{{ t('templates') }}</h1>
    <div class="ox-tabs" style="margin-bottom:14px"><button class="on">{{ t('tm.tab.mine') }}</button></div>
    <div v-if="error" class="banner bad" style="margin-bottom:12px">{{ error }}</div>
    <div v-if="notice" class="banner ok" style="margin-bottom:12px" data-test="tpl-notice">{{ notice }}</div>

    <div class="cards">
      <div v-for="c in cards" :key="c.key" class="card tcard" :data-card="c.key" :data-channel="c.brand ? undefined : c.ct.channel">
        <div class="row between" style="gap:8px">
          <h2 class="row" style="gap:8px;margin:0">{{ title(c) }}
            <span v-if="c.ct.draft" class="tag warn" data-test="has-draft">{{ t('tm.card.draft') }}</span></h2>
          <span class="small muted">{{ c.ct.published_at && (c.ct.own || !c.brand) ? t('tm.card.published', { when: whenText(c.ct.published_at) }) : t('tm.card.never') }}</span>
        </div>
        <div class="row" style="gap:14px;align-items:flex-start">
          <img v-if="themeShot(c.ct.published.theme)" :src="themeShot(c.ct.published.theme)" alt="" class="shot" :class="c.ct.channel" />
          <div class="stack" style="gap:4px;min-width:0">
            <div><b>{{ themeName(c.ct.published.theme) }}</b> <span class="muted small">{{ versionOf(c.ct.published) }}</span></div>
            <div data-test="scheme">{{ t('tm.card.scheme', { name: schemeName(c.ct.published.theme, c.ct.published.preset, c.ct.channel) }) }}</div>
            <div v-if="c.ct.published.tokens && Object.keys(c.ct.published.tokens).length" class="small muted">{{ changesText(lookChanges({ ...c.ct.published, tokens: {} }, c.ct.published), c.ct.published.theme) }}</div>
            <div v-if="c.brand && !c.ct.own" class="small muted">{{ t('tm.card.same') }}</div>
            <div v-if="c.ct.draft" class="small draft" data-test="draft-text">{{ t('tm.card.draft_is', { changes: draftText(c) }) }}</div>
          </div>
        </div>
        <div class="row wrap" style="gap:8px">
          <router-link class="btn primary" :to="editTo(c)" data-test="edit">{{ t('tm.card.edit') }}</router-link>
          <button class="btn" data-test="history" @click="toggleHistory(c)">{{ open?.key === c.key ? t('tm.card.hide') : t('tm.card.history') }}</button>
        </div>
      </div>
    </div>

    <div v-if="open" class="card" style="margin-top:16px" data-test="history-list">
      <div class="row" style="gap:10px;align-items:baseline;margin-bottom:6px">
        <h2 style="margin:0">{{ t('tm.hist.title', { channel: title(open) }) }}</h2><span class="small muted">{{ t('tm.hist.kept') }}</span>
      </div>
      <p v-if="!rows.length" class="muted">{{ t('tm.hist.none') }}</p>
      <table v-else class="hist">
        <tr v-for="(r, i) in rows" :key="r.h.id" :data-hist="r.h.id">
          <td class="nowrap">{{ whenText(r.h.published_at) }}</td>
          <td class="nowrap">{{ r.h.by || t('tm.hist.someone') }}</td>
          <td>{{ r.name }} · {{ r.what }}</td>
          <td class="right nowrap">
            <span v-if="i === 0 && (open.ct.own || !open.brand)" class="tag ok">{{ t('tm.hist.now') }}</span>
            <button v-else class="btn small" :disabled="busy" data-test="restore" @click="restore(r.h)">{{ t('tm.hist.restore') }}</button>
          </td>
        </tr>
      </table>
    </div>

    <p class="small muted" style="margin-top:16px" data-test="pics-moved">{{ t('tm.ed.pics') }}
      <router-link :to="{ path: '/merchant/settings', hash: '#set-pictures' }">{{ t('tm.ed.pics_go') }} ›</router-link></p>
  </div>
</template>

<style scoped>
.cards { display: grid; grid-template-columns: repeat(auto-fill, minmax(360px, 1fr)); gap: 16px; }
@media (max-width: 560px) { .cards { grid-template-columns: minmax(0, 1fr); } }
.tcard { display: flex; flex-direction: column; gap: 12px; }
.shot { width: 72px; height: 150px; object-fit: cover; object-position: top; border-radius: 10px; border: 3px solid #1f2328; flex: none; }
.shot.ipad { width: 150px; height: 100px; }
.draft { color: var(--warn-ink, #8a5a00); }
.hist { width: 100%; border-collapse: collapse; }
.hist td { padding: 10px 6px; border-top: 1px solid var(--line); vertical-align: middle; }
.hist tr:first-child td { border-top: 0; }
.nowrap { white-space: nowrap; }
</style>
