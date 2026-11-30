<script setup lang="ts">
// "表情和动图" (docs/STICKER_DESIGN.md §9.1–§9.3): GIFs · stickers ·
// categories and packs · numbers and searches. The lists filter, sort, pick
// many for one change, and upload many files at once; each file is checked
// and converted on the server, which says what is wrong with it.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get, post, upload } from '../../api'
import { t } from '../../i18n'
import Pager from './Pager.vue'
import AdminStickerEdit from './AdminStickerEdit.vue'
import AdminStickerGroups from './AdminStickerGroups.vue'
import AdminStickerStats from './AdminStickerStats.vue'
import { side, size, words, type AdminCat, type AdminPack, type AdminSticker, type AdminStickerPage, type StickerUploaded } from './stickerAdmin'

const route = useRoute(), router = useRouter()
type Tab = 'gif' | 'static' | 'groups' | 'stats'
const tab = computed<Tab>(() => (['gif', 'static', 'groups', 'stats'] as const).find(x => x === route.query.tab) ?? 'gif')
const go = (x: Tab) => void router.replace({ query: { tab: x } })

const packs = ref<AdminPack[]>([]), cats = ref<AdminCat[]>([])
async function loadGroups() {
  const r = await get<{ packs: AdminPack[]; cats: AdminCat[] }>('/admin/sticker-groups')
  packs.value = r.packs; cats.value = r.cats
}

// ---- the list ----
const f = reactive({ q: '', status: 'all', group: 0, customer: '', store: '', sort: 'hot', page: 1 })
const list = ref<AdminStickerPage | null>(null), error = ref(''), loading = ref(false)
const kind = computed(() => tab.value === 'static' ? 'static' : 'gif')
async function load() {
  if (tab.value !== 'gif' && tab.value !== 'static') return
  loading.value = true; error.value = ''
  const q = new URLSearchParams({ kind: kind.value, q: f.q, status: f.status, sort: f.sort, page: String(f.page), customer: f.customer, store: f.store })
  if (f.group) q.set(kind.value === 'gif' ? 'cat' : 'pack', String(f.group))
  try { list.value = await get<AdminStickerPage>('/admin/stickers?' + q) } catch (e) { error.value = (e as Error).message } finally { loading.value = false }
}
let qTimer = 0
watch(() => f.q, () => { clearTimeout(qTimer); qTimer = window.setTimeout(() => { f.page = 1; void load() }, 300) })
watch(() => [f.status, f.group, f.customer, f.store, f.sort], () => { f.page = 1; void load() })
watch(tab, () => { Object.assign(f, { group: 0, page: 1, store: '' }); picked.value = []; editing.value = 0; upOpen.value = false; void load() })
onMounted(() => { void loadGroups().catch(e => { error.value = (e as Error).message }); void load() })
function page(p: number) { f.page = p; void load() }

// ---- many at once ----
const picked = ref<number[]>([])
const pick = (id: number) => { picked.value = picked.value.includes(id) ? picked.value.filter(x => x !== id) : [...picked.value, id] }
const bulk = reactive({ action: 'on', cat: 0, pack: 0, tags: '', customer: 'default', store: 'default', hot: '', note: '' })
async function applyBulk() {
  if (!picked.value.length) return
  error.value = ''; bulk.note = ''
  try {
    const r = await post<{ changed: number }>('/admin/stickers-bulk', { ids: picked.value, action: bulk.action, cat_id: bulk.cat, pack_id: bulk.pack,
      tags: words(bulk.tags), customer_send: bulk.customer, store_send: bulk.store, hot: bulk.hot })
    bulk.note = t('ad.stk.b_done', { n: r.changed }); picked.value = []
    await load()
  } catch (e) { error.value = (e as Error).message }
}
const actions = computed(() => kind.value === 'gif' ? ['on', 'off', 'add_cat', 'remove_cat', 'add_tags', 'remove_tags', 'who', 'hot'] : ['on', 'off', 'pack', 'add_tags', 'remove_tags', 'who', 'hot'])

// ---- uploading (§9.2): one file after another ----
interface Up { file: File; name: string; state: 'wait' | 'busy' | 'ok' | 'bad'; out?: StickerUploaded; error?: string; discarded?: boolean }
const upOpen = ref(false), ups = ref<Up[]>([]), upBusy = ref(false), dragging = ref(false)
const common = reactive({ tags: '', group: 0, cats: [] as number[], on: true })
const fileName = (n: string) => n.replace(/^.*[\\/]/, '').replace(/\.[^.]+$/, '').slice(0, 30)
function add(files: FileList | File[] | null) {
  const more = [...(files ?? [])].map(file => ({ file, name: fileName(file.name), state: 'wait' as const }))
  if (ups.value.length + more.length > 200) error.value = t('ad.stk.up_too_many')
  ups.value = [...ups.value, ...more].slice(0, 200)
}
function dropped(e: DragEvent) { dragging.value = false; add(e.dataTransfer?.files ?? null) }
async function startUpload() {
  if (upBusy.value) return
  upBusy.value = true
  for (const u of ups.value) {
    if (u.state !== 'wait') continue
    u.state = 'busy'
    const q = new URLSearchParams({ kind: kind.value, file: u.file.name, name: u.name, tags: words(common.tags).join(','), status: common.on ? 'on' : 'draft' })
    if (kind.value === 'gif') q.set('cats', common.cats.join(','))
    else if (common.group) q.set('pack', String(common.group))
    try {
      u.out = await upload<StickerUploaded>('/admin/stickers/upload?' + q, u.file)
      u.state = u.out.ok ? 'ok' : 'bad'
    } catch (e) { u.state = 'bad'; u.error = (e as Error).message }
  }
  upBusy.value = false
  void load()
}
async function discard(u: Up) {
  const id = u.out?.sticker?.id
  if (!id) return
  try { await post(`/admin/stickers/${id}/discard`); u.discarded = true; void load() } catch (e) { u.error = (e as Error).message }
}
const toggleCommonCat = (id: number) => { common.cats = common.cats.includes(id) ? common.cats.filter(x => x !== id) : [...common.cats, id] }

// ---- one ----
const editing = ref(0)
function changed(x: AdminSticker) {
  const l = list.value
  if (!l) return
  const i = l.items.findIndex(s => s.id === x.id)
  if (i >= 0) l.items[i] = { ...l.items[i], ...x }
}
const stateTone = (s: string) => s === 'on' ? 'ok' : s === 'deleted' ? 'bad' : s === 'off' || s === 'ended' ? '' : 'warn'
const catName = (id: number) => cats.value.find(c => c.id === id)?.name ?? ''
</script>

<template>
  <div class="page stack" data-testid="admin-stickers">
    <p class="muted small" style="margin:0">{{ t('ad.stk.intro') }}</p>
    <div class="tabs" role="tablist">
      <button v-for="x in (['gif', 'static', 'groups', 'stats'] as const)" :key="x" :class="{ on: tab === x }" role="tab" :aria-selected="tab === x" :data-testid="'stk-tab-' + x" @click="go(x)">{{ t('ad.stk.t_' + x) }}</button>
    </div>
    <div v-if="error" class="banner bad" data-testid="stk-error">{{ error }}</div>

    <AdminStickerGroups v-if="tab === 'groups'" :packs="packs" :cats="cats" @changed="loadGroups" />
    <AdminStickerStats v-else-if="tab === 'stats'" />
    <template v-else>
      <div class="card stack">
        <div class="row wrap" style="gap:8px">
          <input v-model="f.q" class="grow" style="min-width:180px" :placeholder="t('ad.stk.search')" data-testid="stk-q" />
          <select v-model="f.status" style="width:auto">
            <option v-for="s in ['all', 'draft', 'on', 'scheduled', 'ended', 'off', 'deleted']" :key="s" :value="s">{{ t('ad.stk.st.' + s) }}</option></select>
          <select v-model.number="f.group" style="width:auto">
            <option :value="0">{{ t(kind === 'gif' ? 'ad.stk.any_cat' : 'ad.stk.any_pack') }}</option>
            <option v-for="g in (kind === 'gif' ? cats : packs)" :key="g.id" :value="g.id">{{ g.name }}</option></select>
          <select v-model="f.customer" style="width:auto"><option value="">{{ t('ad.stk.cust_any') }}</option><option value="yes">{{ t('ad.stk.cust_yes') }}</option><option value="no">{{ t('ad.stk.cust_no') }}</option></select>
          <select v-if="kind === 'gif'" v-model="f.store" style="width:auto"><option value="">{{ t('ad.stk.store_any') }}</option><option value="member">{{ t('ad.stk.store_member') }}</option><option value="all">{{ t('ad.stk.store_all') }}</option></select>
          <select v-model="f.sort" style="width:auto"><option v-for="s in ['hot', 'new', 'total', 'order']" :key="s" :value="s">{{ t('ad.stk.sort_' + s) }}</option></select>
          <button class="btn primary" data-testid="stk-upload-open" @click="upOpen = !upOpen">{{ t('ad.stk.upload') }}</button>
        </div>

        <!-- uploading many -->
        <div v-if="upOpen" class="stk-up stack" data-testid="stk-upload">
          <b>{{ t('ad.stk.up_title', { kind: t('ad.stk.t_' + kind) }) }}</b>
          <label class="stk-drop" :class="{ on: dragging }" @dragover.prevent="dragging = true" @dragleave="dragging = false" @drop.prevent="dropped">
            <input type="file" multiple hidden :accept="kind === 'gif' ? 'image/gif,image/apng,image/png,video/mp4' : 'image/png,image/jpeg,image/webp,image/gif'" data-testid="stk-files" @change="add(($event.target as HTMLInputElement).files); ($event.target as HTMLInputElement).value = ''" />
            <span>{{ t('ad.stk.up_drop') }}</span>
            <small class="muted">{{ t(kind === 'gif' ? 'ad.stk.up_gif_types' : 'ad.stk.up_static_types') }}</small>
          </label>
          <div class="stk-common">
            <b class="small">{{ t('ad.stk.up_common') }}</b>
            <input v-model="common.tags" :placeholder="t('ad.stk.tags_ph')" />
            <div v-if="kind === 'gif'" class="ase-chips"><button v-for="c in cats" :key="c.id" type="button" :class="{ on: common.cats.includes(c.id) }" @click="toggleCommonCat(c.id)">{{ c.name }}</button></div>
            <select v-else v-model.number="common.group"><option :value="0">{{ t('ad.stk.ed_pack') }}</option><option v-for="p in packs" :key="p.id" :value="p.id">{{ p.name }}</option></select>
            <div class="row wrap" style="gap:12px">
              <label class="row" style="gap:4px"><input v-model="common.on" type="radio" :value="true" /> {{ t('ad.stk.up_status_on') }}</label>
              <label class="row" style="gap:4px"><input v-model="common.on" type="radio" :value="false" /> {{ t('ad.stk.up_status_draft') }}</label>
            </div>
          </div>
          <div v-for="(u, i) in ups" :key="i" class="stk-uprow" data-testid="stk-up-row" :data-state="u.state">
            <img v-if="u.out?.sticker?.panel" :src="u.out.sticker.panel" alt="" />
            <span v-else class="stk-upph">{{ u.file.name.split('.').pop() }}</span>
            <div class="grow stack" style="gap:2px;min-width:0">
              <div class="row" style="gap:6px"><input v-model="u.name" :disabled="u.state !== 'wait'" maxlength="30" class="grow" /><span class="small muted">{{ size(u.file.size) }}</span></div>
              <span v-if="u.state === 'wait'" class="small muted">{{ t('ad.stk.up_wait') }}</span>
              <span v-else-if="u.state === 'busy'" class="small muted">{{ t('ad.stk.up_busy') }}</span>
              <template v-else-if="u.out">
                <span class="small" :class="u.out.ok ? '' : 'bad'">{{ u.out.ok ? '✓ ' + t('ad.stk.up_ok') : '✗ ' + t('ad.stk.up_bad') }}
                  <template v-if="u.out.w"> · {{ t('ad.stk.up_info', { w: u.out.w, h: u.out.h, size: size(u.out.size) }) }}</template>
                  <template v-if="u.out.ms"> · {{ t('ad.stk.up_ms', { s: (u.out.ms / 1000).toFixed(1), f: u.out.frames }) }}</template>
                  <template v-for="x in u.out.files" :key="x.role"> · {{ x.role }} {{ size(x.size) }}</template></span>
                <span v-for="p in u.out.problems" :key="p" class="small bad">{{ side(p) }}</span>
                <span v-for="l in u.out.like" :key="l.id" class="small warn">{{ t('ad.stk.up_like', { name: l.name, n: l.like ?? 0 }) }}
                  <button v-if="u.out.ok && !u.discarded" class="btn link small" @click="discard(u)">{{ t('ad.stk.up_discard') }}</button></span>
              </template>
              <span v-if="u.error" class="small bad">{{ u.error }}</span>
            </div>
          </div>
          <div class="row" style="gap:8px">
            <button class="btn primary" :disabled="upBusy || !ups.some(u => u.state === 'wait')" data-testid="stk-upload-go" @click="startUpload">{{ t('ad.stk.up_start') }}</button>
            <button class="btn" :disabled="upBusy" @click="upOpen = false; ups = []">{{ t('ad.stk.up_close') }}</button>
          </div>
        </div>

        <!-- many at once -->
        <div v-if="picked.length" class="stk-bulk row wrap" data-testid="stk-bulk">
          <b>{{ t('ad.stk.picked', { n: picked.length }) }}</b>
          <select v-model="bulk.action" style="width:auto"><option v-for="a in actions" :key="a" :value="a">{{ t('ad.stk.b_' + a) }}</option></select>
          <select v-if="bulk.action === 'add_cat' || bulk.action === 'remove_cat'" v-model.number="bulk.cat" style="width:auto"><option v-for="c in cats" :key="c.id" :value="c.id">{{ c.name }}</option></select>
          <select v-if="bulk.action === 'pack'" v-model.number="bulk.pack" style="width:auto"><option v-for="p in packs" :key="p.id" :value="p.id">{{ p.name }}</option></select>
          <input v-if="bulk.action === 'add_tags' || bulk.action === 'remove_tags'" v-model="bulk.tags" :placeholder="t('ad.stk.tags_ph')" style="width:auto" />
          <template v-if="bulk.action === 'who'">
            <select v-model="bulk.customer" style="width:auto"><option value="default">{{ t('ad.stk.ed_cust') }} · {{ t('ad.stk.who_default') }}</option><option value="yes">{{ t('ad.stk.cust_yes') }}</option><option value="no">{{ t('ad.stk.cust_no') }}</option></select>
            <select v-if="kind === 'gif'" v-model="bulk.store" style="width:auto"><option value="default">{{ t('ad.stk.ed_store') }} · {{ t('ad.stk.who_default') }}</option><option value="member">{{ t('ad.stk.store_member') }}</option><option value="all">{{ t('ad.stk.store_all') }}</option></select>
          </template>
          <select v-if="bulk.action === 'hot'" v-model="bulk.hot" style="width:auto"><option value="">{{ t('ad.stk.hot_auto') }}</option><option value="pin">{{ t('ad.stk.hot_pin') }}</option><option value="out">{{ t('ad.stk.hot_out') }}</option></select>
          <button class="btn primary small" data-testid="stk-bulk-go" @click="applyBulk">{{ t('ad.stk.b_apply') }}</button>
          <button class="btn small" @click="picked = []">{{ t('ad.stk.unpick') }}</button>
        </div>
        <div v-else-if="bulk.note" class="small" style="color:var(--ok)">✓ {{ bulk.note }}</div>

        <div v-if="list && !list.items.length && !loading" class="muted small" data-testid="stk-none">{{ t('ad.stk.none') }}</div>
        <div v-else-if="list" class="stk-grid" :class="kind">
          <div v-for="s in list.items" :key="s.id" class="stk-card" :class="{ picked: picked.includes(s.id) }" data-testid="stk-card" :data-id="s.id" :data-state="s.state">
            <label class="stk-pick"><input type="checkbox" :checked="picked.includes(s.id)" @change="pick(s.id)" /></label>
            <button type="button" class="stk-pic" @click="editing = s.id"><img v-if="s.panel" :src="kind === 'gif' ? s.still || s.panel : s.panel" :alt="s.name" loading="lazy" /></button>
            <b class="stk-name" :title="s.name">{{ s.name }}</b>
            <div class="stk-tags"><span class="tag" :class="stateTone(s.state)">{{ t('ad.stk.st.' + s.state) }}</span>
              <span v-if="s.builtin" class="tag">{{ t('ad.stk.builtin') }}</span>
              <span v-if="s.hot === 'pin'" class="tag warn">{{ t('ad.stk.pin') }}</span><span v-else-if="s.hot === 'out'" class="tag">{{ t('ad.stk.out') }}</span></div>
            <small class="muted">{{ t('ad.stk.sent7', { n: s.sent_7 }) }}<template v-if="kind === 'gif' && s.cats.length"> · {{ s.cats.map(catName).filter(Boolean).join('、') }}</template></small>
            <small v-if="s.tags.length" class="muted stk-tagline">{{ s.tags.join('、') }}</small>
          </div>
        </div>
        <Pager v-if="list && list.total > list.size" :total="list.total" :page="list.page" :size="list.size" @go="page">
          <button class="btn small" @click="picked = [...new Set([...picked, ...(list?.items.map(s => s.id) ?? [])])]">{{ t('ad.stk.pick_all') }}</button>
        </Pager>
        <div v-else-if="list?.items.length" class="row"><button class="btn small" @click="picked = list!.items.map(s => s.id)">{{ t('ad.stk.pick_all') }}</button></div>
      </div>
    </template>
    <AdminStickerEdit v-if="editing" :id="editing" :packs="packs" :cats="cats" @close="editing = 0" @changed="changed" />
  </div>
</template>

<style>
.stk-up { border: 1px dashed var(--line); border-radius: 12px; padding: 12px; background: #fcfbf8; }
.stk-drop { display: grid; gap: 4px; place-items: center; text-align: center; border: 2px dashed var(--line); border-radius: 12px; padding: 22px 12px; cursor: pointer; background: #fff; }
.stk-drop.on { border-color: var(--brand); background: #fff5f3; }
.stk-common { display: grid; gap: 6px; }
.stk-uprow { display: flex; gap: 10px; align-items: flex-start; border-top: 1px solid var(--line); padding-top: 8px; }
.stk-uprow img, .stk-upph { flex: none; width: 56px; height: 56px; object-fit: contain; border-radius: 8px; background: #f4f4f4; display: grid; place-items: center; font-size: 12px; color: #8a8f98; text-transform: uppercase; }
.stk-bulk { gap: 8px; background: #fff8e8; border-radius: 10px; padding: 8px 10px; align-items: center; }
.stk-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 10px; }
.stk-grid.static { grid-template-columns: repeat(auto-fill, minmax(130px, 1fr)); }
.stk-card { position: relative; border: 1px solid var(--line); border-radius: 12px; padding: 8px; display: grid; gap: 4px; background: #fff; min-width: 0; }
.stk-card.picked { border-color: var(--brand); box-shadow: 0 0 0 2px rgba(160, 44, 32, .15); }
.stk-pick { position: absolute; top: 6px; inset-inline-start: 6px; z-index: 1; }
.stk-pic { border: 0; padding: 0; background: #f6f6f6; border-radius: 10px; aspect-ratio: 1; cursor: pointer; display: grid; place-items: center; overflow: hidden; }
.stk-pic img { width: 100%; height: 100%; object-fit: contain; }
.stk-grid.gif .stk-pic img { object-fit: cover; }
.stk-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 14px; }
.stk-tags { display: flex; flex-wrap: wrap; gap: 4px; }
.stk-tagline { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ase-chips { display: flex; flex-wrap: wrap; gap: 6px; }
.ase-chips button { border: 1px solid var(--line); background: #fff; border-radius: 14px; padding: 2px 10px; font: inherit; font-size: 13px; cursor: pointer; }
.ase-chips button.on { border-color: var(--brand); color: var(--brand); background: #fff5f3; }
</style>
