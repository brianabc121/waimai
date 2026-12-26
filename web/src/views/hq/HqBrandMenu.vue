<script setup lang="ts">
// A head office brand's catalog (docs/CHAIN_DESIGN.md §8.2, §24.12, rule
// LS13): which head office goods the brand sells for delivery and pickup, in
// its own categories, under its names, pictures and brand prices. Saving
// keeps a draft; "下发到分店" first shows what each outlet will have — the
// brand prices through each store's price plan — then writes it at every
// outlet, locked there. Orders already placed keep their prices.
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute } from 'vue-router'
import { get, newKey, post, put } from '../../api'
import { money, t, toMajor, toMinor, whenText } from '../../i18n'
import { currentHQ, hqCan, session } from '../../session'
import { hqError, mark, markColor } from '../../hq'
import type { BrandMenuPlan, HQBrandMenu, HQBrandMenuDraft } from '../../hqBrandMenu'
import '../../hqBrandMenu'
import ImageUpload from '../ImageUpload.vue'
import '../../brands'

interface Row { on: boolean; cat: string; name: string; name_en: string; image_url: string; price: number | ''; published: boolean }

const route = useRoute()
const id = Number(route.params.id)
const hq = computed(() => currentHQ()!)
const base = computed(() => `/hq/${hq.value.merchant_id}`)
const may = computed(() => hqCan('hq.brands') && !session.user?.is_platform_admin)
const data = ref<HQBrandMenu | null>(null)
const cur = computed(() => data.value?.currency ?? 'PHP')
const own = ref(false), local = ref(true)
const cats = ref<{ key: string; name: string; name_en: string }[]>([])
const rows = reactive<Record<number, Row>>({})
const order = ref<number[]>([])
const error = ref(''), notice = ref(''), busy = ref(false), q = ref('')
let nextKey = 1

function fill(m: { own_menu: boolean; outlet_local: boolean; categories: HQBrandMenu['categories']; items: HQBrandMenu['items'] }, keyOf = (cid: number) => 'c' + cid) {
  own.value = m.own_menu
  local.value = m.outlet_local
  cats.value = m.categories.map(c => ({ key: keyOf(c.id), name: c.name, name_en: c.name_en }))
  const picked = new Map(m.items.map(i => [i.hq_item_id, i]))
  for (const g of data.value?.goods ?? []) {
    const p = picked.get(g.id)
    rows[g.id] = { on: !!p, cat: p?.category_id ? keyOf(p.category_id) : '', name: p?.name ?? '', name_en: p?.name_en ?? '',
      image_url: p?.image_url ?? '', price: p?.price != null ? toMajor(p.price) : '', published: p?.published ?? true }
  }
  // the brand's order first, then the rest of the head office's goods
  order.value = [...m.items.map(i => i.hq_item_id).filter(i => rows[i]), ...(data.value?.goods ?? []).map(g => g.id).filter(i => !picked.has(i))]
}
async function load() {
  try {
    data.value = await get<HQBrandMenu>(`${base.value}/brands/${id}/menu`)
    fill(data.value)
    error.value = ''
  } catch (e) { error.value = hqError(e) }
}
onMounted(load)

const byId = computed(() => new Map((data.value?.goods ?? []).map(g => [g.id, g])))
const shown = computed(() => {
  const k = q.value.trim().toLowerCase()
  return order.value.map(i => byId.value.get(i)!).filter(g => g && (!k || [g.name, g.name_en, g.code, rows[g.id]?.name].some(s => (s ?? '').toLowerCase().includes(k))))
})
const pickedN = computed(() => order.value.filter(i => rows[i]?.on).length)
function addCat() { cats.value.push({ key: 'n' + nextKey++, name: '', name_en: '' }) }
function dropCat(k: string) {
  cats.value = cats.value.filter(c => c.key !== k)
  for (const r of Object.values(rows)) if (r.cat === k) r.cat = ''
}
function moveCat(i: number, d: number) {
  const j = i + d
  if (j < 0 || j >= cats.value.length) return
  const c = cats.value.splice(i, 1)[0]; cats.value.splice(j, 0, c)
}
function pickAll(on: boolean) { for (const g of shown.value) rows[g.id].on = on }

// start from an outlet's catalog as the store wrote it
const fromOutlet = ref(0)
async function bringIn() {
  if (!fromOutlet.value) return
  error.value = ''; notice.value = ''
  try {
    const d = await get<HQBrandMenuDraft>(`${base.value}/brands/${id}/menu/from/${fromOutlet.value}`)
    const n = nextKey++
    fill({ own_menu: true, outlet_local: local.value, categories: d.categories, items: d.items }, cid => `f${n}_${cid}`)
    notice.value = t('ls.bm.from_done', { n: d.items.length, skipped: d.skipped })
  } catch (e) { error.value = hqError(e) }
}

const pic = ref(0)
async function save(): Promise<boolean> {
  error.value = ''; notice.value = ''; busy.value = true
  const body = { own_menu: own.value, outlet_local: local.value, categories: cats.value.map(c => ({ key: c.key, name: c.name, name_en: c.name_en })),
    items: order.value.filter(i => rows[i]?.on).map(i => {
      const r = rows[i]
      return { hq_item_id: i, category_key: r.cat, name: r.name, name_en: r.name_en, image_url: r.image_url,
        price: r.price === '' ? null : toMinor(r.price), published: r.published }
    }) }
  try {
    data.value = await put<HQBrandMenu>(`${base.value}/brands/${id}/menu`, body)
    fill(data.value)
    notice.value = t('ls.bm.saved')
    return true
  } catch (e) { error.value = hqError(e); return false } finally { busy.value = false }
}

// handing down: save, preview, then write it at every outlet
const plan = ref<BrandMenuPlan | null>(null)
const pv = reactive({ open: false, busy: false, error: '' })
async function preview() {
  if (!(await save())) return
  Object.assign(pv, { open: true, busy: false, error: '' })
  plan.value = null
  try { plan.value = await post<BrandMenuPlan>(`${base.value}/brands/${id}/menu/preview`, {}) } catch (e) { pv.error = hqError(e) }
}
async function publish() {
  pv.busy = true; pv.error = ''
  try {
    const out = await post<{ outlets: number }>(`${base.value}/brands/${id}/menu/publish`, {}, { 'Idempotency-Key': newKey() })
    pv.open = false
    await load()
    notice.value = t('ls.bm.pv.done', { n: out.outlets })
  } catch (e) { pv.error = hqError(e) }
  pv.busy = false
}
const nothing = computed(() => !!plan.value && plan.value.changes === 0 && !plan.value.menu)
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page stack" data-testid="hq-brand-menu">
    <div class="ox-head">
      <div><h1>{{ t('ls.bm.title', { name: data?.brand ?? '' }) }}</h1>
        <p class="ox-sub">{{ t('ls.bm.sub', { n: data?.outlets.length ?? 0 }) }}</p></div>
      <router-link class="btn" to="/hq/brands">‹ {{ t('ls.nav.brands') }}</router-link>
    </div>
    <div v-if="error" class="banner bad" data-testid="hbm-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="hbm-notice">{{ notice }}</div>
    <div v-if="data" class="banner" :class="data.unpublished ? 'warn' : 'info'" data-testid="hbm-state">
      <template v-if="data.unpublished">{{ t('ls.bm.unpublished') }}</template>
      <template v-else-if="data.published_at">{{ t('ls.bm.published', { at: whenText(data.published_at) }) }}</template>
      <template v-else>{{ t('ls.bm.never') }}</template>
    </div>

    <!-- not before it is read: saved then, the brand lost its catalog -->
    <p v-if="!data && !error" class="muted">{{ t('loading') }}</p>
    <section v-if="data" class="ox-panel stack">
      <label class="check"><input v-model="own" type="checkbox" :disabled="!may" data-testid="hbm-own" /><b>{{ t('ls.bm.own') }}</b></label>
      <p class="muted small" style="margin:0">{{ own ? t('ls.bm.own_hint') : t('ls.bm.off_hint') }}</p>
      <template v-if="own">
        <label class="check"><input v-model="local" type="checkbox" :disabled="!may" data-testid="hbm-local" />{{ t('ls.bm.local') }}</label>
        <div v-if="may && data.outlets.length" class="row wrap" style="gap:8px">
          <select v-model.number="fromOutlet" style="max-width:260px" :aria-label="t('ls.bm.from')" data-testid="hbm-from">
            <option :value="0">{{ t('ls.bm.from') }}…</option>
            <option v-for="o in data.outlets" :key="o.brand_id" :value="o.brand_id">{{ o.name }}</option>
          </select>
          <button type="button" class="btn small" :disabled="!fromOutlet" data-testid="hbm-from-go" @click="bringIn">{{ t('ls.bm.from_go') }}</button>
        </div>
      </template>
    </section>

    <template v-if="own">
      <section class="ox-panel stack">
        <div class="row between"><b>{{ t('bm.cats') }}</b>
          <button v-if="may" type="button" class="btn small" data-testid="hbm-add-cat" @click="addCat">＋ {{ t('bm.add_cat') }}</button></div>
        <div v-for="(c, i) in cats" :key="c.key" class="row wrap catrow">
          <input v-model="c.name" :placeholder="t('bm.cat_name')" maxlength="40" :disabled="!may" data-testid="hbm-cat-name" />
          <template v-if="may">
            <button type="button" class="btn small" :disabled="i === 0" @click="moveCat(i, -1)">↑</button>
            <button type="button" class="btn small" :disabled="i === cats.length - 1" @click="moveCat(i, 1)">↓</button>
            <button type="button" class="btn small danger" @click="dropCat(c.key)">{{ t('delete') }}</button>
          </template>
        </div>
        <p v-if="!cats.length" class="muted small" style="margin:0">{{ t('bm.no_cats') }}</p>
      </section>

      <section class="ox-panel">
        <div class="ox-tools">
          <label class="ox-search"><input v-model="q" type="search" :placeholder="t('bm.search')" /></label>
          <template v-if="may">
            <button type="button" class="btn small" @click="pickAll(true)">{{ t('bm.pick_all') }}</button>
            <button type="button" class="btn small" @click="pickAll(false)">{{ t('bm.pick_none') }}</button>
          </template>
          <span class="grow"></span>
          <span class="muted small" data-testid="hbm-picked">{{ t('bm.picked', { n: pickedN }) }}</span>
        </div>
        <div class="ox-scroll">
          <table class="data bmtable">
            <thead><tr><th></th><th>{{ t('ls.bm.good') }}</th><th>{{ t('bm.brand_name') }}</th><th>{{ t('bm.price') }} ({{ cur }})</th>
              <th>{{ t('bm.cat') }}</th><th>{{ t('bm.on_sale') }}</th><th></th></tr></thead>
            <tbody>
              <tr v-for="g in shown" :key="g.id" :class="{ off: !rows[g.id].on }" :data-good="g.id">
                <td><input v-model="rows[g.id].on" type="checkbox" :disabled="!may" :aria-label="g.name" data-testid="hbm-pick" /></td>
                <td><span v-if="g.code" class="muted">{{ g.code }} </span><b>{{ g.name }}</b>
                  <div class="muted small">{{ t('ls.bm.hq_price', { p: money(g.price, cur) }) }}
                    <span v-if="g.no_plan" class="tag">{{ t('ls.bm.no_plan') }}</span>
                    <span v-if="!g.published" class="tag warn">{{ t('ls.bm.not_out') }}</span></div></td>
                <td><input v-model="rows[g.id].name" :placeholder="g.name" :disabled="!may || !rows[g.id].on" maxlength="80" data-testid="hbm-name" /></td>
                <td><input v-model="rows[g.id].price" type="number" min="0" step="0.01" :placeholder="t('ls.bm.price_ph')"
                  :disabled="!may || !rows[g.id].on" class="price" data-testid="hbm-price" /></td>
                <td><select v-model="rows[g.id].cat" :disabled="!may || !rows[g.id].on" data-testid="hbm-cat">
                  <option value="">{{ t('bm.cat_more') }}</option>
                  <option v-for="c in cats" :key="c.key" :value="c.key">{{ c.name || '—' }}</option></select></td>
                <td><input v-model="rows[g.id].published" type="checkbox" :disabled="!may || !rows[g.id].on" :aria-label="t('bm.on_sale')" /></td>
                <td><button type="button" class="btn small" :disabled="!may || !rows[g.id].on" @click="pic = g.id">
                  {{ rows[g.id].image_url ? t('bm.pic_own') : t('bm.pic') }}</button></td>
              </tr>
            </tbody>
          </table>
        </div>
        <p class="muted small">{{ t('ls.bm.hint') }}</p>
      </section>
    </template>

    <div v-if="may && data" class="row" style="justify-content:flex-end;gap:8px">
      <button class="btn" :disabled="busy" data-testid="hbm-save" @click="save">{{ t('save') }}</button>
      <button class="btn primary" :disabled="busy || !data.outlets.length" data-testid="hbm-publish" @click="preview">{{ t('ls.bm.publish') }}</button>
    </div>

    <template v-if="pic">
      <div class="sheet-mask" @click="pic = 0"></div>
      <div class="sheet center">
        <div class="sheet-head"><h2>{{ byId.get(pic)?.name }}</h2></div>
        <div class="sheet-body">
          <ImageUpload v-model="rows[pic].image_url" :base="base" :ratio="1" :width="800" :label="t('bm.pic')" testid="hbm-image" />
        </div>
        <div class="sheet-foot row">
          <button type="button" class="btn grow" @click="rows[pic].image_url = ''">{{ t('bm.pic_store') }}</button>
          <button type="button" class="btn primary grow" @click="pic = 0">{{ t('bm.done') }}</button>
        </div>
      </div>
    </template>

    <!-- handing down -->
    <div v-if="pv.open" class="ckdesk-mask" data-testid="hbm-preview" @click.self="pv.open = false">
      <aside class="ckdesk hbm-pv">
        <div class="row between ckdesk-h"><span><b>{{ t('ls.bm.pv.title') }}</b> <small class="muted">{{ t('ls.bm.pv.sub') }}</small></span>
          <button class="btn link" :aria-label="t('close')" @click="pv.open = false">×</button></div>
        <div class="stack hbm-pv-body">
          <div v-if="pv.error" class="banner bad" data-testid="hbm-pv-error">{{ pv.error }}</div>
          <div v-if="nothing" class="banner ok">{{ t('ls.e.NOTHING_TO_PUBLISH') }}</div>
          <div v-else-if="plan?.menu && !plan.changes" class="banner info">{{ t('ls.bm.pv.menu') }}</div>
          <p v-if="plan && !plan.outlets.length" class="muted">{{ t('ls.bm.pv.none') }}</p>
          <section v-for="o in plan?.outlets ?? []" :key="o.brand_id" class="hbm-ps" :data-outlet="o.brand_id">
            <div class="hbm-ps-h"><span class="mk" :style="{ background: markColor(o.branch_id) }">{{ mark(o.store) }}</span><b>{{ o.name }}</b>
              <small class="muted grow">{{ o.off ? '' : t('ls.bm.pv.items', { n: o.items }) }}</small></div>
            <div v-if="o.off" class="hbm-pl muted">{{ t('ls.bm.pv.off') }}</div>
            <div v-for="(c, i) in o.changes" :key="i" class="hbm-pl" :class="c.action" :data-change="c.action" :data-item="c.item">
              <span class="act">{{ t('ls.bm.pv.' + c.action) }}</span><span class="nm">{{ c.item }}</span>
              <span class="grow what"><template v-if="c.from_name"><s>{{ c.from_name }}</s> · </template>
                <template v-if="c.action === 'update' && c.from !== c.to"><s>{{ money(c.from!, cur) }}</s> → </template>
                <b v-if="c.to != null" data-testid="hbm-pv-price">{{ money(c.to, cur) }}</b><s v-else-if="c.from != null">{{ money(c.from, cur) }}</s></span></div>
            <div v-if="!o.off && !o.changes.length" class="hbm-pl muted">{{ t('ls.bm.pv.same') }}</div>
            <div v-if="o.missing.length" class="hbm-pl muted small" data-testid="hbm-pv-missing">{{ t('ls.bm.pv.missing', { names: o.missing.join('、') }) }}</div>
          </section>
        </div>
        <div class="hbm-pv-f"><span class="grow"></span>
          <button class="btn" @click="pv.open = false">{{ t('cancel') }}</button>
          <button class="btn primary" :disabled="pv.busy || !plan || nothing" data-testid="hbm-pv-go" @click="publish">{{ t('ls.bm.pv.go') }}</button></div>
      </aside>
    </div>
  </div>
  </div>
</template>

<style scoped>
.catrow { gap: 6px; }
.catrow input { flex: 1 1 140px; min-width: 0; }
.bmtable input:not([type=checkbox]), .bmtable select { width: 100%; min-width: 90px; }
.bmtable input.price { max-width: 110px; }
.bmtable tr.off td { color: #9a8f84; }
.tag.warn { background: #fff4e0; color: #9a5b00; }
.ckdesk.hbm-pv { width: min(720px, 100vw); display: flex; flex-direction: column; }
.hbm-pv-body { flex: 1; padding: 12px 16px; overflow: auto; }
.hbm-ps { background: #fff; border: 1px solid var(--line); border-radius: 12px; overflow: hidden; }
.hbm-ps-h { display: flex; align-items: center; gap: 10px; padding: 9px 12px; background: #fbf3e6; flex-wrap: wrap; }
.hbm-ps-h .mk { width: 24px; height: 24px; font-size: 11px; border-radius: 6px; }
.hbm-pl { display: flex; align-items: center; flex-wrap: wrap; gap: 4px 12px; padding: 9px 12px; border-top: 1px solid #f3ebdf; font-size: 14px; }
.hbm-pl.add { background: #f4fbf6; } .hbm-pl.remove { background: #fff6f4; }
.hbm-pl .act { color: var(--muted); min-width: 44px; }
.hbm-pl .nm { min-width: 110px; font-weight: 600; color: #2f1810; }
.hbm-pl .what { min-width: 0; overflow-wrap: anywhere; }
.hbm-pl .what s { color: var(--muted); }
.hbm-pv-f { display: flex; align-items: center; gap: 10px; padding: 12px 16px; border-top: 1px solid var(--line); background: #fffdf9; }
.hbm-pv-f .grow { flex: 1; }
</style>
