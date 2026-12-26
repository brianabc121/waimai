<script setup lang="ts">
// The head office's goods (docs/CHAIN_DESIGN.md §7.1, §7.4, Q5–Q8, mockup
// 04): every good once, with the stores it is for, each store's price, what
// a store may change and whether the stores have it yet. A price that is not
// the same everywhere says so; hovering it lists each store's. "下发…" opens
// the preview (HqPublishDrawer).
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get, post, put } from '../../api'
import { money, t, whenText } from '../../i18n'
import { currentHQ, hqCan, session } from '../../session'
import { hqErr } from '../../hqMenu'
import { itemRule, pctText, type HQCategory, type HQItem, type HQItemsView } from '../../hqItems'
import { mark, markColor } from '../../hq'
import HqPublishDrawer from './HqPublishDrawer.vue'
import HqStoreSale from './HqStoreSale.vue'
import BulkImport from '../BulkImport.vue'

const hq = computed(() => currentHQ()!)
const route = useRoute(), router = useRouter()
const data = ref<HQItemsView | null>(null)
const error = ref(''), notice = ref('')
const may = computed(() => hqCan('hq.items') && !session.user?.is_platform_admin)
const base = computed(() => `/hq/${hq.value.merchant_id}`)
async function load() {
  error.value = ''
  try {
    data.value = await get<HQItemsView>(`${base.value}/items`)
    // goods gone since (an import undone) leave the picked too (review 5b80f72 F06-16)
    const have = new Set(data.value.items.map(it => it.id))
    if ([...picked.value].some(id => !have.has(id))) picked.value = new Set([...picked.value].filter(id => have.has(id)))
  } catch (e) { error.value = hqErr(e) }
}
onMounted(load)
const cur = computed(() => data.value?.currency ?? 'PHP')

// category tabs, filter chips, search
const cat = ref(Number(route.query.cat) || 0)
const filter = ref<'' | 'diff' | 'local' | 'pending'>('')
const q = ref('')
const prices = (it: HQItem) => it.stores.filter(s => s.in)
const differs = (it: HQItem) => new Set(prices(it).map(s => s.now && !s.now.archived ? s.now.price : s.price)).size > 1
const locals = (it: HQItem) => it.stores.filter(s => s.now && !s.now.archived && s.now.local_price != null)
const inCat = (c: number) => (data.value?.items ?? []).filter(it => !c || it.category_id === c)
const shown = computed(() => inCat(cat.value).filter(it => {
  const s = q.value.trim().toLowerCase()
  if (s && ![it.name, it.name_en, it.code].some(x => x.toLowerCase().includes(s))) return false
  if (filter.value === 'diff' && !differs(it)) return false
  if (filter.value === 'local' && !locals(it).length) return false
  if (filter.value === 'pending' && !it.pending) return false
  return true
}))
const count = (f: typeof filter.value) => inCat(cat.value).filter(it => f === 'diff' ? differs(it) : f === 'local' ? locals(it).length : it.pending).length
const catName = (id: number) => data.value?.categories.find(c => c.id === id)?.name ?? ''
const groupName = (id: number) => data.value?.groups.find(g => g.id === id)?.name ?? ''
function scopeText(it: HQItem) {
  const n = prices(it).length
  if (it.scope.all) return t('ls.i.scope_all', { n })
  const names = [...it.scope.groups.map(groupName), ...it.scope.stores.map(id => data.value?.stores.find(s => s.id === id)?.name ?? '')].filter(Boolean)
  return n || names.length ? t('ls.i.scope_n', { names: names.join('、'), n }) : t('ls.i.scope_none')
}
// the hand-downs set for a time (§7.5): a banner, and the time on each good;
// a good not changed since it was set waits for that time, not for "下发"
const sched = (it: HQItem) => data.value?.scheduled?.find(x => x.item_ids.includes(it.id)) ?? null
const covered = (it: HQItem) => { const x = sched(it); return !!x && Date.parse(it.changed_at) <= Date.parse(x.created_at) }
const pendingNow = computed(() => (data.value?.items ?? []).filter(it => it.pending && !covered(it)).length)
function status(it: HQItem): [string, string] {
  if (it.pending && covered(it)) return ['info', t('ls.i.st.at', { at: whenText(sched(it)!.run_at) })]
  if (!it.published_at) return ['warn', t('ls.i.st.never')]
  if (it.pending) return ['warn', t('ls.i.st.pending', { n: it.pending })]
  return ['ok', t('ls.i.st.done')]
}
// how the stores sell it now (docs/BULK_OFFSALE_DESIGN.md §6.3): 3 家在售 · 1 家总部下架 · …
function saleLine(it: HQItem): { k: string; text: string }[] {
  const n = { on: 0, hq_off: 0, store_off: 0, sold: 0 }
  for (const s of it.stores) {
    const c = s.now
    if (!c || c.archived) continue
    if (c.hq_off) n.hq_off++
    else if (!c.published) n.store_off++
    else if (c.sold_out) n.sold++
    else n.on++
  }
  return (['on', 'hq_off', 'store_off', 'sold'] as const).filter(k => n[k]).map(k => ({ k, text: t('ls.i.sale.' + k, { n: n[k] }) }))
}

// the stores' prices when they are not the same everywhere
const pop = ref(0)
const sellNow = (s: HQItem['stores'][number]) => s.now && !s.now.archived ? s.now.price : null

// picking goods to hand down
const picked = ref<Set<number>>(new Set())
function togglePick(id: number) { const s = new Set(picked.value); s.has(id) ? s.delete(id) : s.add(id); picked.value = s }
const allPicked = computed(() => shown.value.length > 0 && shown.value.every(it => picked.value.has(it.id)))
// the rows shown go in or out; what was picked under another category or
// filter stays (review 5b80f72 F06-6)
function togglePage() {
  const next = new Set(picked.value)
  const off = allPicked.value
  for (const it of shown.value) if (off) next.delete(it.id); else next.add(it.id)
  picked.value = next
}
const publishing = ref<number[] | null>(null)
function published(msg: string) { publishing.value = null; stopped.value = null; picked.value = new Set(); notice.value = msg; void load() }
const pickedItems = computed(() => (data.value?.items ?? []).filter(it => picked.value.has(it.id)))

// 在门店下架 / 上架 at once, and 停用 several then the hand-down that deletes
// them from the stores (docs/BULK_OFFSALE_DESIGN.md §6.2, §6.3)
const sale = ref<'off' | 'on' | null>(null)
function saleDone(msg: string) { sale.value = null; picked.value = new Set(); notice.value = msg; void load() }
const stopped = ref<{ n: number; names: string } | null>(null)
async function stop() {
  const list = pickedItems.value
  const names = list.slice(0, 6).map(it => [it.code, it.name].filter(Boolean).join(' ')).join('、') + (list.length > 6 ? '…' : '')
  if (!list.length || !window.confirm(t('ls.i.stop_q', { n: list.length, names }))) return
  error.value = ''; notice.value = ''
  try {
    await post(`${base.value}/items/stop`, { item_ids: list.map(it => it.id) })
    stopped.value = { n: list.length, names }
    publishing.value = list.map(it => it.id)
  } catch (e) { error.value = hqErr(e) }
}
function closePublish() {
  publishing.value = null
  if (stopped.value) { stopped.value = null; picked.value = new Set(); void load() }
}

// categories
async function newCat() {
  const name = window.prompt(t('ls.i.cat_name'))?.trim()
  if (!name) return
  try { const r = await post<{ id: number }>(`${base.value}/item-categories`, { name, sort: data.value?.categories.length ?? 0 }); await load(); cat.value = r.id } catch (e) { error.value = hqErr(e) }
}
async function renameCat(c: HQCategory) {
  const name = window.prompt(t('ls.i.cat_name'), c.name)?.trim()
  if (!name || name === c.name) return
  try { await put(`${base.value}/item-categories/${c.id}`, { name, name_en: c.name_en, sort: c.sort }); await load() } catch (e) { error.value = hqErr(e) }
}
async function delCat(c: HQCategory) {
  if (!window.confirm(`${t('ls.i.del_cat')}: ${c.name}?`)) return
  try { await put(`${base.value}/item-categories/${c.id}`, { archived: true }); cat.value = 0; await load() } catch (e) { error.value = hqErr(e) }
}
const catOn = computed(() => data.value?.categories.find(c => c.id === cat.value) ?? null)

// whether the stores may add their own goods (§7.3)
async function setLocal(on: boolean) {
  try { await put(`${base.value}/items-settings`, { local_items: on }); await load() } catch (e) { error.value = hqErr(e) }
}
const open = (it: HQItem | null) => router.push(it ? `/hq/items/${it.id}` : { path: '/hq/items/new', query: cat.value ? { cat: cat.value } : {} })
const otherCur = computed(() => (data.value?.stores ?? []).filter(s => s.currency !== cur.value))
// the head office's goods by Excel and from pictures (§7.1, §24.9): the store's bulk import panel with the head office's base
const bulk = ref(false)
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="hq-items" @click="pop = 0">
    <div class="ox-head">
      <div><h1>{{ t('ls.i.title') }}</h1><p class="ox-sub">{{ t('ls.i.sub', { n: data?.items.length ?? 0 }) }}</p></div>
      <div v-if="may" class="ox-acts">
        <button data-help="hq-import" class="btn" data-testid="hq-import" @click="bulk = true">⤓ {{ t('ls.bi.btn') }}</button>
        <button class="btn" data-testid="hq-cat-new" @click="newCat">{{ t('ls.i.new_cat') }}</button>
        <button data-help="hq-item-new" class="btn" data-testid="hq-item-new" :disabled="!data?.categories.length" :title="data && !data.categories.length ? t('ls.ie.e.cat') : ''" @click="open(null)">+ {{ t('ls.i.new') }}</button>
        <button data-help="hq-publish" class="btn primary" data-testid="hq-publish" :disabled="!data?.items.length" @click="publishing = picked.size ? [...picked] : []">
          {{ picked.size ? t('ls.i.publish_n', { n: picked.size }) : t('ls.i.publish') }}</button>
      </div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="hq-items-notice">{{ notice }}</div>
    <div v-if="pendingNow" class="banner warn hq-pend" data-testid="hq-items-pending">
      <span class="grow">{{ t('ls.i.pending', { n: pendingNow }) }}</span>
      <button v-if="may" class="btn small" @click="filter = 'pending'">{{ t('ls.i.f.pending') }}</button>
    </div>

    <div v-for="x in data?.scheduled ?? []" :key="x.id" class="banner info hq-pend" data-testid="hq-items-scheduled">
      <span class="grow">{{ t('ls.i.scheduled', { at: whenText(x.run_at), n: x.item_ids.length }) }}</span>
      <router-link class="btn small" to="/hq/publishes">{{ t('ls.nav.publishes') }} ›</router-link>
    </div>

    <div class="ox-tabs" data-testid="hq-cats">
      <button :class="{ on: !cat }" data-cat="0" @click="cat = 0">{{ t('ls.i.all') }} <span class="n">{{ data?.items.length ?? 0 }}</span></button>
      <button v-for="c in data?.categories ?? []" :key="c.id" :class="{ on: cat === c.id }" :data-cat="c.id" @click="cat = c.id">{{ c.name }} <span class="n">{{ c.items }}</span></button>
      <span v-if="may && catOn" class="end row" style="gap:6px">
        <button class="btn small" data-testid="hq-cat-rename" @click="renameCat(catOn)">{{ t('ls.i.rename') }}</button>
        <button v-if="!catOn.items" class="btn small" data-testid="hq-cat-del" @click="delCat(catOn)">{{ t('ls.i.del_cat') }}</button>
      </span>
    </div>
    <div class="ox-tools">
      <div class="ox-chips" data-testid="hq-item-filters">
        <button :class="{ on: !filter }" @click="filter = ''">{{ t('ls.i.all') }}</button>
        <button :class="{ on: filter === 'diff' }" data-f="diff" @click="filter = 'diff'">{{ t('ls.i.f.diff') }}<span class="n">{{ count('diff') }}</span></button>
        <button :class="{ on: filter === 'local' }" data-f="local" @click="filter = 'local'">{{ t('ls.i.f.local') }}<span class="n">{{ count('local') }}</span></button>
        <button :class="{ on: filter === 'pending' }" data-f="pending" @click="filter = 'pending'">{{ t('ls.i.f.pending') }}<span class="n">{{ count('pending') }}</span></button>
      </div>
      <span class="grow"></span>
      <div class="ox-search"><input v-model="q" type="search" :placeholder="t('ls.i.search')" :aria-label="t('ls.i.search')" /></div>
    </div>

    <div v-if="may && picked.size" class="hq-pickbar" data-testid="hq-pickbar">
      <b>{{ t('ls.i.picked', { n: picked.size }) }}</b>
      <button class="btn small" data-testid="hq-store-off" @click="sale = 'off'">{{ t('ls.i.store_off') }}</button>
      <button class="btn small" data-testid="hq-store-on" @click="sale = 'on'">{{ t('ls.i.store_on') }}</button>
      <button class="btn small bad" data-testid="hq-stop" @click="stop">{{ t('ls.i.stop') }}</button>
      <span class="grow"></span>
      <button class="btn link small" data-testid="hq-pick-clear" @click="picked = new Set()">{{ t('cancel') }}</button>
    </div>

    <section class="ox-panel flush">
      <div class="ox-scroll">
        <table class="data hq-items" data-testid="hq-item-list">
          <thead><tr>
            <th v-if="may" class="ck"><input type="checkbox" :checked="allPicked" :aria-label="t('ls.i.all')" @change="togglePage" /></th>
            <th>{{ t('ls.i.c.item') }}</th><th class="right">{{ t('ls.i.c.price') }}</th><th>{{ t('ls.i.c.stores_price') }}</th>
            <th>{{ t('ls.i.c.scope') }}</th><th>{{ t('ls.i.c.rule') }}</th><th>{{ t('ls.i.c.local') }}</th><th>{{ t('ls.i.c.status') }}</th></tr></thead>
          <tbody>
            <tr v-if="data && !shown.length"><td :colspan="may ? 8 : 7" class="ox-empty">{{ data.items.length ? t('ls.i.none') : t('ls.i.empty') }}</td></tr>
            <tr v-for="it in shown" :key="it.id" :data-item="it.id" :class="{ picked: picked.has(it.id) }">
              <td v-if="may" class="ck"><input type="checkbox" :checked="picked.has(it.id)" :aria-label="it.name" @change="togglePick(it.id)" /></td>
              <td><a href="#" class="hq-item" data-testid="hq-item-open" @click.prevent="open(it)">
                <img v-small="84" v-if="it.image_url" :src="it.image_url" alt="" loading="lazy" /><span v-else class="noimg">{{ [...it.name][0] }}</span>
                <span><b>{{ it.name }}</b><small class="muted">{{ [it.code, catName(it.category_id)].filter(Boolean).join(' · ') }}</small></span></a></td>
              <td class="right ox-money">{{ money(it.price, it.currency) }}</td>
              <td class="hq-pp">
                <template v-if="differs(it)">
                  <button class="ox-tag diff" data-testid="hq-item-diff" @mouseenter="pop = it.id" @click.stop="pop = pop === it.id ? 0 : it.id">{{ t('ls.i.diff') }}</button>
                  <div v-if="pop === it.id" class="hq-pop" data-testid="hq-item-pop" @click.stop @mouseleave="pop = 0">
                    <div class="hq-pop-h">{{ t('ls.i.pop', { name: it.name }) }}</div>
                    <div v-for="s in it.stores" :key="s.branch_id" class="hq-pop-r" :data-store="s.branch_id">
                      <span class="grow"><b>{{ s.name }}</b> <small class="muted">
                        <template v-if="!s.in">{{ s.currency !== it.currency ? t('ls.i.pop_cur') : t('ls.i.pop_out') }}</template>
                        <template v-else-if="s.plan_name">{{ s.plan_name }} {{ s.fixed != null ? '' : pctText(s.pct_bp) }} → {{ money(s.plan_price, it.currency) }}</template>
                        <template v-else>{{ t('ls.i.pop_hq') }}</template></small></span>
                      <span v-if="s.now?.local_price != null && !s.now.archived" class="ox-tag gold">{{ t('ls.i.pop_local') }}</span>
                      <b v-if="s.in" class="ox-money">{{ money(sellNow(s) ?? s.price, it.currency) }}</b>
                    </div>
                    <div v-if="it.pending" class="hq-pop-f">{{ t('ls.i.pop_next') }}: {{ t('ls.i.st.pending', { n: it.pending }) }}</div>
                  </div>
                </template>
                <span v-else class="muted small">{{ t('ls.i.same') }}</span>
              </td>
              <td class="small">{{ scopeText(it) }}</td>
              <td class="small">{{ itemRule(it) }}</td>
              <td><span v-for="s in locals(it)" :key="s.branch_id" class="ox-tag gold" data-testid="hq-item-local">{{ t('ls.i.local_tag', { store: s.name, p: money(s.now!.local_price!, it.currency) }) }}</span>
                <span v-if="!locals(it).length" class="muted">—</span></td>
              <td><span class="ox-pill" :class="status(it)[0]" data-testid="hq-item-status">{{ status(it)[1] }}</span>
                <small v-if="sched(it) && !(it.pending && covered(it))" class="hq-at-tag" data-testid="hq-item-scheduled">{{ t('ls.i.st.at', { at: whenText(sched(it)!.run_at) }) }}</small>
                <small v-if="saleLine(it).length" class="hq-sale" data-testid="hq-item-sale"><template v-for="(x, i) in saleLine(it)" :key="x.k">{{ i ? ' · ' : '' }}<span :class="x.k">{{ x.text }}</span></template></small></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
    <div class="banner info small">{{ t('ls.i.link_note') }}</div>
    <div v-if="otherCur.length" class="banner info small" data-testid="hq-items-cur">{{ t('ls.i.no_stores', { cur }) }}
      <span v-for="s in otherCur" :key="s.id" class="ox-tag"><span class="mk tiny" :style="{ background: markColor(s.id) }">{{ mark(s.name) }}</span> {{ s.name }} · {{ s.currency }}</span></div>

    <section v-if="data" class="ox-panel hq-local" data-testid="hq-local-items">
      <div class="grow"><b>{{ t('ls.i.local_items') }}</b><p class="small muted">{{ t(data.local_items ? 'ls.i.local_items_on' : 'ls.i.local_items_off') }}</p></div>
      <div class="hq-seg" role="radiogroup">
        <button type="button" :class="{ on: data.local_items }" :disabled="!may" data-local="on" @click="setLocal(true)">{{ t('ls.i.local_yes') }}</button>
        <button type="button" :class="{ on: !data.local_items }" :disabled="!may" data-local="off" @click="setLocal(false)">{{ t('ls.i.local_no') }}</button>
      </div>
      <span v-if="data.published_at" class="small muted">{{ t('ls.mi.last', { at: whenText(data.published_at) }) }}</span>
    </section>

    <HqPublishDrawer v-if="publishing" :mid="hq.merchant_id" :item-ids="publishing" :view="data" :stopped="stopped" @close="closePublish" @done="published" />
    <HqStoreSale v-if="sale && data" :mid="hq.merchant_id" :view="data" :items="pickedItems" :on="sale === 'on'" @close="sale = null" @done="saleDone" />
    <div v-if="bulk" class="sheet-mask" @click.self="bulk = false; load()">
      <div class="sheet center warm" style="max-width:980px;width:100%" data-testid="hq-bulk">
        <div class="sheet-head row"><h2 class="grow">{{ t('ls.bi.title') }}</h2><button class="btn small" data-testid="hq-bulk-close" @click="bulk = false; load()">×</button></div>
        <div class="sheet-body"><BulkImport hq :base="base" :cur="cur" :cats="(data?.categories ?? []).map(c => c.name)" :can-edit="may" @changed="load" /></div>
      </div>
    </div>
  </div>
  </div>
</template>

<style>
.hq-items td.ck, .hq-items th.ck { width: 34px; }
.hq-items tr.picked { background: #fdf6ea; }
.hq-at-tag { display: block; margin-top: 4px; color: #2556a8; white-space: nowrap; }
.hq-sale { display: block; margin-top: 4px; color: var(--muted); }
.hq-sale .hq_off { color: #b42318; font-weight: 700; }
.hq-pickbar { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; padding: 10px 14px; margin-bottom: 10px; border-radius: 12px;
  background: #fdf0ec; border: 1px solid #f3c9bd; position: sticky; top: 0; z-index: 5; }
.hq-pickbar > b { color: var(--brand); margin-inline-end: 4px; }
.hq-pickbar .btn.bad { color: #b42318; border-color: #f0b8ae; }
.hq-item { display: flex; align-items: center; gap: 10px; color: inherit; text-decoration: none; min-width: 180px; }
.hq-item img, .hq-item .noimg { width: 40px; height: 40px; border-radius: 9px; object-fit: cover; flex: none; }
.hq-item .noimg { display: grid; place-items: center; background: #f3ebdf; color: #8a6a12; font-weight: 800; }
.hq-item > span { display: grid; gap: 2px; min-width: 0; }
.hq-item:hover b { color: var(--brand); }
.hq-pp { position: relative; }
.ox-tag.diff { background: #efe7fb; color: #6b3fb5; border: 0; cursor: pointer; font: inherit; font-size: 12.5px; font-weight: 700; }
.hq-pop { position: absolute; z-index: 20; top: 100%; inset-inline-start: 0; width: min(420px, 86vw); background: #fff; border: 1px solid var(--line); border-radius: 12px;
  box-shadow: 0 10px 30px rgba(60, 30, 10, .18); padding: 8px 0; }
.hq-pop-h { padding: 6px 14px 8px; font-weight: 700; color: #2f1810; }
.hq-pop-r { display: flex; align-items: center; gap: 8px; padding: 7px 14px; border-top: 1px solid #f3ebdf; font-size: 13.5px; }
.hq-pop-r .grow { min-width: 0; overflow-wrap: anywhere; }
.hq-pop-f { padding: 8px 14px 2px; border-top: 1px solid #f3ebdf; color: var(--muted); font-size: 12.5px; }
.hq-pend { display: flex; align-items: center; gap: 10px; }
.hq-local { display: flex; flex-wrap: wrap; align-items: center; gap: 10px 16px; }
.hq-local .grow { flex: 1 1 240px; }
.hq-local p { margin: 2px 0 0; }
.hq-local .hq-seg { width: 240px; margin: 0; }
.hq-local .hq-seg button { white-space: nowrap; }
.mk.tiny { width: 18px; height: 18px; font-size: 10px; border-radius: 5px; vertical-align: middle; }
</style>
