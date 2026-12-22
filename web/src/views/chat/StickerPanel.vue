<script setup lang="ts">
// The sticker panel under the box (docs/STICKER_DESIGN.md §6.2–§6.6, §7.1):
// three tabs, emoji · stickers · GIFs, and one search over them. A tap
// sends a sticker; a long press (or a right click) shows it big, with
// "favourite" and "send", and letting go sends nothing. On a computer it is
// a small window over the box and a pause of the mouse shows it bigger.
// A store without the membership sees the GIFs with a lock. In the
// conversation of an order (noGif, Q9) there are no GIFs at all.
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { t } from '../../i18n'
import {
  browseStickers, categoryOf, emojiGroups, loadPanel, panelOf, searchStickers, setStickerTab, setSuggest, stickerError, stickerOf,
  stickerPrefs, usedEmoji, type StickerCat, type StickerSearch, type StickerSide, type StickerView,
} from '../../stickers'
import StickerBig from './StickerBig.vue'

const props = defineProps<{ side: StickerSide; noGif?: boolean }>()
const emit = defineEmits<{ send: [v: StickerView, q: string]; emoji: [e: string]; locked: [v: StickerView | null]; close: [] }>()

const panel = computed(() => panelOf(props.side))
const error = ref('')
onMounted(() => {
  void loadPanel(props.side).catch(e => { if (!panel.value) error.value = stickerError(e) })
  document.addEventListener('keydown', onKey)
})
const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape' && !big.value) { e.preventDefault(); emit('close') } } // taken: not also the messages window's (imPop.ts)
const view = (id: number) => stickerOf(props.side, id)
const views = (ids: number[] | undefined) => (ids ?? []).map(view).filter((v): v is StickerView => !!v && !v.gone)

const tab = computed(() => props.noGif && stickerPrefs.tab === 'gif' ? 'static' : stickerPrefs.tab)
const tabs = computed(() => props.noGif ? (['emoji', 'static'] as const) : (['emoji', 'static', 'gif'] as const))
function pickTab(x: 'emoji' | 'static' | 'gif') { setStickerTab(x); q.value = ''; cat.value = null; catSeq++; catList.busy = false; void nextTick(() => { if (body.value) body.value.scrollTop = 0 }) }

// ---- stickers: what was sent lately, the favourites, each pack ----
const group = ref<'recent' | 'fav' | number>('recent')
const favStatic = computed(() => views(panel.value?.favs).filter(v => v.kind === 'static'))
const favGif = computed(() => views(panel.value?.favs).filter(v => v.kind === 'gif'))
watch(panel, p => {
  // nothing sent yet: the first pack opens instead of an empty row
  if (p && group.value === 'recent' && !p.recent.length && p.packs.length) group.value = p.packs[0].id
}, { immediate: true })
const groupItems = computed(() => {
  const p = panel.value
  if (!p) return []
  if (group.value === 'recent') return views(p.recent)
  if (group.value === 'fav') return favStatic.value
  return views(p.packs.find(k => k.id === group.value)?.items)
})

// ---- GIFs: a category, or the hot list and what comes after it ----
const cat = ref<StickerCat | null>(null)
const catList = reactive({ items: [] as StickerView[], tags: [] as string[], tag: '', page: 0, more: false, busy: false })
// catSeq: each category or tag opened is a list of its own; a page asked for
// an earlier one is dropped, and the new one is read at once (review 5b80f72 F10a-6)
let catSeq = 0
async function openCat(c: StickerCat, tag = '') {
  cat.value = c
  catSeq++
  Object.assign(catList, { items: [], tag, page: 0, more: true, busy: false })
  if (!tag) catList.tags = []
  if (body.value) body.value.scrollTop = 0
  await moreCat()
}
async function moreCat() {
  if (!cat.value || catList.busy || !catList.more) return
  catList.busy = true
  const c = cat.value, n = catSeq
  try {
    const r = await categoryOf(props.side, c.id, catList.tag, catList.page + 1)
    if (n !== catSeq) return
    catList.items.push(...r.items); catList.page++; catList.more = r.more
    if (!catList.tag && r.tags) catList.tags = r.tags
  } catch (e) {
    if (n === catSeq) { error.value = stickerError(e); catList.more = false }
  } finally { if (n === catSeq) catList.busy = false }
}
const browse = reactive({ items: [] as StickerView[], page: 0, more: true, busy: false })
async function moreBrowse() {
  if (browse.busy || !browse.more) return
  browse.busy = true
  try {
    const r = await browseStickers(props.side, browse.page + 1)
    browse.items.push(...r.items); browse.page++; browse.more = r.more
  } catch { browse.more = false } finally { browse.busy = false }
}
const hot = computed(() => views(panel.value?.hot))
const lockBar = computed(() => props.side.kind === 'store' && panel.value && !panel.value.gifs)

// ---- search (§6.4), over all three tabs ----
const q = ref('')
const found = ref<(StickerSearch & { page: number; q: string }) | null>(null)
const searching = ref(false)
let qTimer = 0
watch(q, w => {
  clearTimeout(qTimer)
  const word = w.trim()
  if (!word) { found.value = null; return }
  qTimer = window.setTimeout(() => void search(word, 1), 300)
})
async function search(word: string, page: number) {
  searching.value = true
  try {
    const r = await searchStickers(props.side, word, page, props.noGif ? 'static' : 'all')
    if (q.value.trim() !== word) return
    if (page > 1 && found.value) {
      found.value = { ...found.value, static: [...found.value.static, ...r.static], gif: [...found.value.gif, ...r.gif], more: r.more, page }
    } else found.value = { ...r, page, q: word }
  } catch (e) { error.value = stickerError(e) } finally { searching.value = false }
}
const searchWord = (w: string) => { q.value = w }

// more as the list is scrolled to its end
const body = ref<HTMLElement | null>(null)
function onScroll() {
  const el = body.value
  if (!el || el.scrollHeight - el.scrollTop - el.clientHeight > 160) return
  if (found.value?.more && !searching.value) void search(found.value.q, found.value.page + 1)
  else if (!q.value && tab.value === 'gif') { if (cat.value) void moreCat(); else void moreBrowse() }
}
watch([tab, () => !!panel.value], ([x, has]) => { if (x === 'gif' && has && !browse.page) void nextTick(onScroll) }, { immediate: true })

// ---- a GIF moves while it is in sight, unless motion is to be reduced ----
const calm = (() => { try { return matchMedia('(prefers-reduced-motion: reduce)').matches || !!(navigator as any).connection?.saveData } catch { return false } })()
const inSight = reactive(new Set<number>())
let io: IntersectionObserver | null = null
function watchCell(el: unknown) {
  if (calm || !(el instanceof HTMLElement) || !('IntersectionObserver' in window)) return
  io ??= new IntersectionObserver(es => {
    for (const e of es) {
      const id = Number((e.target as HTMLElement).dataset.id)
      if (e.isIntersecting) inSight.add(id); else inSight.delete(id)
    }
  }, { threshold: 0.3 })
  io.observe(el)
}
onBeforeUnmount(() => { io?.disconnect(); document.removeEventListener('keydown', onKey); clearTimeout(qTimer); clearTimeout(pressTimer); clearTimeout(hoverTimer) })
const cellSrc = (v: StickerView) => v.kind === 'gif' ? (inSight.has(v.id) || hovered.value?.id === v.id ? v.panel || v.still : v.still || v.panel) : v.panel || v.url

// ---- a tap sends; a long press shows it big ----
const big = ref<StickerView | null>(null)
let pressTimer = 0, pressed = false, from = ''
function down(v: StickerView, e: PointerEvent) {
  pressed = false // a long press before, let go without a click, is over (review 5b80f72 F10a-16)
  if (e.pointerType === 'mouse') return
  clearTimeout(pressTimer)
  pressTimer = window.setTimeout(() => { pressed = true; big.value = v; from = q.value.trim() }, 450)
}
function up() { clearTimeout(pressTimer) }
function tap(v: StickerView) {
  if (pressed) { pressed = false; return } // the long press showed it; letting go sends nothing
  if (v.lock) { emit('locked', v); return }
  emit('send', v, q.value.trim())
}
function bigSend(v: StickerView) { big.value = null; emit('send', v, from) }
watch(big, v => { if (!v) pressed = false })
function menu(v: StickerView, e: Event) { e.preventDefault(); clearTimeout(pressTimer); big.value = v; from = q.value.trim() }
// the mouse resting on one shows it bigger, with its name
const hovered = ref<StickerView | null>(null)
let hoverTimer = 0
function enter(v: StickerView, e: PointerEvent) {
  if (e.pointerType !== 'mouse') return
  clearTimeout(hoverTimer)
  hoverTimer = window.setTimeout(() => { hovered.value = v }, 500)
}
function leave() { clearTimeout(hoverTimer); hovered.value = null }

function emoji(e: string) { usedEmoji(e); emit('emoji', e) }
const emojiTitle = (k: string) => t('stk.emoji_' + k)
</script>

<template>
  <div class="stp" data-testid="sticker-panel" :data-tab="tab" @click.stop>
    <div class="stp-top">
      <div class="stp-tabs" role="tablist">
        <button v-for="x in tabs" :key="x" type="button" role="tab" :aria-selected="tab === x" :class="{ on: tab === x }"
          :aria-label="t('stk.tab_' + x)" :data-testid="'sticker-tab-' + x" @click="pickTab(x)">{{ x === 'emoji' ? '😀' : t('stk.tab_' + x) }}</button>
      </div>
      <input v-model="q" type="search" class="stp-q" :placeholder="t(noGif ? 'stk.search_static' : 'stk.search')" maxlength="30" data-testid="sticker-search" @keydown.esc.stop="q ? (q = '') : emit('close')" />
    </div>
    <div v-if="error" class="stp-err small bad">{{ error }}</div>

    <div ref="body" class="stp-body" @scroll.passive="onScroll">
      <!-- search: stickers and GIFs together, two parts -->
      <template v-if="q.trim()">
        <div v-if="found && found.q === q.trim()" data-testid="sticker-found">
          <div v-if="found.related.length" class="stp-chips"><small>{{ t('stk.related') }}</small>
            <button v-for="w in found.related" :key="w" type="button" data-testid="sticker-related" @click="searchWord(w)">{{ w }}</button></div>
          <template v-if="found.static.length">
            <h5>{{ t('stk.found_static') }}</h5>
            <div class="stp-grid">
              <button v-for="v in found.static" :key="v.id" type="button" class="stp-cell" :class="{ lock: v.lock }" :data-id="v.id" :title="v.name" data-testid="sticker-cell"
                @pointerdown="down(v, $event)" @pointerup="up" @pointerleave="up(); leave()" @pointerenter="enter(v, $event)" @contextmenu="menu(v, $event)" @click="tap(v)">
                <img :src="cellSrc(v)" :alt="v.name" loading="lazy" draggable="false" /></button>
            </div>
          </template>
          <template v-if="found.gif.length && !noGif">
            <h5>{{ t('stk.found_gif') }}</h5>
            <div class="stp-grid gif">
              <button v-for="v in found.gif" :key="v.id" :ref="watchCell" type="button" class="stp-cell gif" :class="{ lock: v.lock }" :data-id="v.id" :title="v.name" data-testid="sticker-cell" data-kind="gif"
                @pointerdown="down(v, $event)" @pointerup="up" @pointerleave="up(); leave()" @pointerenter="enter(v, $event)" @contextmenu="menu(v, $event)" @click="tap(v)">
                <img :src="cellSrc(v)" :alt="v.name" loading="lazy" draggable="false" /><i v-if="v.lock" class="stp-lock">🔒</i></button>
            </div>
          </template>
          <div v-if="!found.static.length && (noGif || !found.gif.length)" class="stp-none" data-testid="sticker-not-found">
            <span>{{ t('stk.not_found', { q: found.q }) }}</span>
            <div class="stp-chips"><button v-for="w in found.try ?? []" :key="w" type="button" @click="searchWord(w)">{{ w }}</button></div>
          </div>
        </div>
        <div v-else class="stp-none">{{ t('stk.loading') }}</div>
      </template>

      <!-- emoji: put into the box where the cursor is, sent with the words (§6.6) -->
      <template v-else-if="tab === 'emoji'">
        <template v-if="stickerPrefs.emoji.length">
          <h5>{{ t('stk.recent_emoji') }}</h5>
          <div class="stp-emo"><button v-for="e in stickerPrefs.emoji" :key="'r' + e" type="button" @click="emoji(e)">{{ e }}</button></div>
        </template>
        <template v-for="g in emojiGroups" :key="g.key">
          <h5>{{ emojiTitle(g.key) }}</h5>
          <div class="stp-emo"><button v-for="e in g.list" :key="e" type="button" data-testid="sticker-emoji" @click="emoji(e)">{{ e }}</button></div>
        </template>
      </template>

      <!-- stickers -->
      <template v-else-if="tab === 'static'">
        <div v-if="!panel" class="stp-none">{{ t('stk.loading') }}</div>
        <template v-else>
          <div v-if="!groupItems.length" class="stp-none">{{ t(group === 'fav' ? 'stk.no_favs' : group === 'recent' ? 'stk.no_recent' : 'stk.none_here') }}</div>
          <div class="stp-grid">
            <button v-for="v in groupItems" :key="v.id" type="button" class="stp-cell" :class="{ lock: v.lock }" :data-id="v.id" :title="v.name" data-testid="sticker-cell" data-kind="static"
              @pointerdown="down(v, $event)" @pointerup="up" @pointerleave="up(); leave()" @pointerenter="enter(v, $event)" @contextmenu="menu(v, $event)" @click="tap(v)">
              <img :src="cellSrc(v)" :alt="v.name" loading="lazy" draggable="false" /></button>
          </div>
        </template>
      </template>

      <!-- GIFs -->
      <template v-else>
        <div v-if="lockBar" class="stp-lockbar" data-testid="sticker-lock-bar">🔒 {{ t('stk.lock_bar') }}
          <button type="button" class="btn link small" @click="emit('locked', null)">{{ t('stk.lock_more') }}</button></div>
        <div v-if="!panel" class="stp-none">{{ t('stk.loading') }}</div>
        <template v-else-if="cat">
          <div class="stp-cathead"><button type="button" class="btn link small" data-testid="sticker-cat-back" @click="cat = null">‹ {{ t('stk.back') }}</button><b>{{ cat.name }}</b></div>
          <div v-if="catList.tags.length" class="stp-chips">
            <button type="button" :class="{ on: !catList.tag }" @click="openCat(cat, '')">{{ t('stk.all') }}</button>
            <button v-for="w in catList.tags" :key="w" type="button" :class="{ on: catList.tag === w }" data-testid="sticker-cat-tag" @click="openCat(cat, w)">{{ w }}</button>
          </div>
          <div class="stp-grid gif">
            <button v-for="v in catList.items" :key="v.id" :ref="watchCell" type="button" class="stp-cell gif" :class="{ lock: v.lock }" :data-id="v.id" :title="v.name" data-testid="sticker-cell" data-kind="gif"
              @pointerdown="down(v, $event)" @pointerup="up" @pointerleave="up(); leave()" @pointerenter="enter(v, $event)" @contextmenu="menu(v, $event)" @click="tap(v)">
              <img :src="cellSrc(v)" :alt="v.name" loading="lazy" draggable="false" /><i v-if="v.lock" class="stp-lock">🔒</i></button>
          </div>
          <div v-if="catList.busy" class="stp-none">{{ t('stk.loading') }}</div>
          <div v-else-if="!catList.items.length" class="stp-none">{{ t('stk.none_here') }}</div>
        </template>
        <template v-else>
          <template v-if="panel.recent_gif.length || favGif.length">
            <h5>{{ panel.recent_gif.length ? t('stk.recent') : t('stk.favs') }}</h5>
            <div class="stp-row">
              <button v-for="v in (panel.recent_gif.length ? views(panel.recent_gif) : favGif)" :key="v.id" :ref="watchCell" type="button" class="stp-cell gif" :class="{ lock: v.lock }" :data-id="v.id" :title="v.name" data-testid="sticker-cell" data-kind="gif"
                @pointerdown="down(v, $event)" @pointerup="up" @pointerleave="up(); leave()" @pointerenter="enter(v, $event)" @contextmenu="menu(v, $event)" @click="tap(v)">
                <img :src="cellSrc(v)" :alt="v.name" loading="lazy" draggable="false" /><i v-if="v.lock" class="stp-lock">🔒</i></button>
            </div>
          </template>
          <template v-if="panel.recent_gif.length && favGif.length">
            <h5>{{ t('stk.favs') }}</h5>
            <div class="stp-row">
              <button v-for="v in favGif" :key="v.id" :ref="watchCell" type="button" class="stp-cell gif" :class="{ lock: v.lock }" :data-id="v.id" :title="v.name" data-testid="sticker-cell" data-kind="gif"
                @pointerdown="down(v, $event)" @pointerup="up" @pointerleave="up(); leave()" @pointerenter="enter(v, $event)" @contextmenu="menu(v, $event)" @click="tap(v)">
                <img :src="cellSrc(v)" :alt="v.name" loading="lazy" draggable="false" /><i v-if="v.lock" class="stp-lock">🔒</i></button>
            </div>
          </template>
          <template v-if="panel.cats.length">
            <h5>{{ t('stk.cats') }}</h5>
            <div class="stp-cats">
              <button v-for="c in panel.cats" :key="c.id" type="button" class="stp-cat" :class="{ fest: c.festival }" data-testid="sticker-cat" @click="openCat(c)">
                <img v-if="view(c.cover)" :src="view(c.cover)!.still || view(c.cover)!.panel" alt="" loading="lazy" draggable="false" />
                <span>{{ c.name }}</span></button>
            </div>
          </template>
          <h5>{{ t('stk.hot') }}</h5>
          <div class="stp-grid gif" data-testid="sticker-hot">
            <button v-for="v in [...hot, ...browse.items]" :key="v.id" :ref="watchCell" type="button" class="stp-cell gif" :class="{ lock: v.lock }" :data-id="v.id" :title="v.name" data-testid="sticker-cell" data-kind="gif"
              @pointerdown="down(v, $event)" @pointerup="up" @pointerleave="up(); leave()" @pointerenter="enter(v, $event)" @contextmenu="menu(v, $event)" @click="tap(v)">
              <img :src="cellSrc(v)" :alt="v.name" loading="lazy" draggable="false" /><i v-if="v.lock" class="stp-lock">🔒</i></button>
          </div>
          <div v-if="browse.busy" class="stp-none">{{ t('stk.loading') }}</div>
          <div v-else-if="!hot.length && !browse.items.length" class="stp-none">{{ t('stk.none_here') }}</div>
        </template>
      </template>
      <label class="stp-pref small"><input type="checkbox" :checked="stickerPrefs.suggest" data-testid="sticker-suggest-pref" @change="setSuggest(($event.target as HTMLInputElement).checked)" /> {{ t('stk.suggest_on') }}</label>
    </div>

    <!-- the packs along the bottom of the stickers tab -->
    <div v-if="tab === 'static' && !q.trim() && panel" class="stp-packs">
      <button type="button" :class="{ on: group === 'recent' }" :title="t('stk.recent')" data-testid="sticker-group-recent" @click="group = 'recent'">🕘</button>
      <button v-for="k in panel.packs" :key="k.id" type="button" :class="{ on: group === k.id }" :title="k.name" data-testid="sticker-group" @click="group = k.id">
        <img v-if="view(k.icon)" :src="view(k.icon)!.panel" :alt="k.name" draggable="false" /><span v-else>{{ k.name.slice(0, 2) }}</span></button>
      <button type="button" :class="{ on: group === 'fav' }" :title="t('stk.favs')" data-testid="sticker-group-fav" @click="group = 'fav'">★</button>
    </div>

    <div v-if="hovered" class="stp-hover" aria-hidden="true">
      <img :src="hovered.kind === 'gif' && !calm ? hovered.url : hovered.still || hovered.url" alt="" /><span>{{ hovered.name }}</span>
    </div>
    <StickerBig v-if="big" :view="big" :side="side" send @send="bigSend" @locked="v => { big = null; emit('locked', v) }" @close="big = null" />
  </div>
</template>

<style>
.stp { display: flex; flex-direction: column; height: 300px; background: #fff; border-top: 1px solid #eee; position: relative; }
.stp-top { display: flex; flex-direction: column; gap: 6px; padding: 8px 10px 4px; }
.stp-tabs { display: flex; gap: 4px; }
.stp-tabs button { border: 0; background: none; padding: 4px 12px; border-radius: 14px; font: inherit; font-size: 14px; color: #5b6470; cursor: pointer; }
.stp-tabs button.on { background: #f5efe6; color: var(--brand, #a02c20); font-weight: 600; }
.stp-q { border: 0; background: #f1f3f5; border-radius: 16px; padding: 6px 12px; font: inherit; font-size: 14px; min-width: 0; }
.stp-err { padding: 0 12px; }
.stp-body { flex: 1; min-height: 0; overflow-y: auto; padding: 0 10px 8px; overscroll-behavior: contain; }
.stp-body h5 { margin: 8px 2px 4px; font-size: 12px; font-weight: 500; color: #8a8f98; }
.stp-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(68px, 1fr)); gap: 4px; }
.stp-grid.gif { grid-template-columns: repeat(auto-fill, minmax(96px, 1fr)); }
.stp-row { display: flex; gap: 4px; overflow-x: auto; padding-bottom: 2px; }
.stp-row .stp-cell { flex: none; width: 88px; }
.stp-cell { position: relative; aspect-ratio: 1; border: 0; background: none; padding: 4px; border-radius: 10px; cursor: pointer; -webkit-touch-callout: none; user-select: none; }
.stp-cell:hover { background: #f6f3ee; }
.stp-cell img { width: 100%; height: 100%; object-fit: contain; display: block; pointer-events: none; }
.stp-cell.gif { padding: 2px; } .stp-cell.gif img { object-fit: cover; border-radius: 8px; }
.stp-cell.lock img { filter: grayscale(.85); opacity: .55; }
.stp-lock { position: absolute; inset-inline-end: 6px; bottom: 6px; font-style: normal; font-size: 13px; }
.stp-lockbar { background: #fff7e6; color: #8a5a00; border-radius: 8px; padding: 6px 10px; font-size: 13px; margin: 2px 0 4px; }
.stp-cats { display: grid; grid-template-columns: repeat(auto-fill, minmax(96px, 1fr)); gap: 6px; }
.stp-cat { position: relative; aspect-ratio: 4 / 3; border: 0; border-radius: 10px; overflow: hidden; background: #f5efe6; cursor: pointer; padding: 0; }
.stp-cat img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; opacity: .9; }
.stp-cat span { position: absolute; inset-inline: 0; bottom: 0; padding: 14px 6px 4px; background: linear-gradient(transparent, rgba(0, 0, 0, .55)); color: #fff; font-size: 13px; font-weight: 600; text-align: start; overflow-wrap: anywhere; }
.stp-cat.fest { outline: 2px solid #e6c36a; }
.stp-cathead { display: flex; align-items: center; gap: 6px; margin: 4px 0; }
.stp-chips { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; margin: 6px 0; }
.stp-chips small { color: #8a8f98; }
.stp-chips button { border: 1px solid #e4dccd; background: #fff; border-radius: 14px; padding: 2px 10px; font: inherit; font-size: 13px; cursor: pointer; color: #4b4f56; }
.stp-chips button.on { border-color: var(--brand, #a02c20); color: var(--brand, #a02c20); }
.stp-none { text-align: center; color: #8a8f98; font-size: 13px; padding: 18px 8px; }
.stp-emo { display: grid; grid-template-columns: repeat(auto-fill, minmax(38px, 1fr)); }
.stp-emo button { border: 0; background: none; font-size: 24px; line-height: 38px; height: 38px; cursor: pointer; border-radius: 8px; padding: 0; font-family: "Apple Color Emoji", "Segoe UI Emoji", "Noto Color Emoji", sans-serif; }
.stp-emo button:hover { background: #f6f3ee; }
.stp-pref { display: flex; align-items: center; gap: 6px; justify-content: center; color: #8a8f98; padding: 10px 0 2px; }
.stp-packs { display: flex; gap: 2px; border-top: 1px solid #f0f0f0; padding: 4px 8px; overflow-x: auto; flex: none; }
.stp-packs button { flex: none; width: 40px; height: 34px; border: 0; background: none; border-radius: 8px; cursor: pointer; font-size: 16px; color: #8a8f98; padding: 3px; }
.stp-packs button.on { background: #f5efe6; color: var(--brand, #a02c20); }
.stp-packs img { width: 100%; height: 100%; object-fit: contain; }
.stp-hover { position: absolute; top: 8px; inset-inline-end: 8px; z-index: 2; background: #fff; border-radius: 12px; box-shadow: 0 6px 24px rgba(0, 0, 0, .18); padding: 8px; display: flex; flex-direction: column; align-items: center; gap: 4px; pointer-events: none; }
.stp-hover img { width: 140px; height: 140px; object-fit: contain; }
.stp-hover span { font-size: 13px; max-width: 140px; text-align: center; }
/* a small window over the box on a computer (§7.1) */
@media (min-width: 768px) {
  .stp { position: absolute; bottom: 8px; inset-inline-end: 12px; width: 430px; max-width: calc(100% - 24px); height: 440px; border: 1px solid #eee; border-radius: 14px; box-shadow: 0 10px 36px rgba(0, 0, 0, .16); z-index: 20; }
}
</style>
