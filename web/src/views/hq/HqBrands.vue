<script setup lang="ts">
// The head office's brands (docs/CHAIN_DESIGN.md §8.1, mockup 08): a brand
// a card with its outlets; a store "opens" the brand by having an outlet of
// it — the store itself (its page and QR codes stay) or one more shop page
// in it. The brand's members are one list at every outlet (§9.1, rule LS5):
// opening the brand at a store with members of its own merges them in.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { latest } from '../../retry'
import { get, post, put } from '../../api'
import { t, whenText } from '../../i18n'
import { currentHQ, hqCan, session } from '../../session'
import { hqError, mark, markColor } from '../../hq'
import '../../hqBrandMenu'
import { BRAND_COLORS, type ChainBrand, type ChainOutlet, type HQBrandStore, type HQBrandsView, type OutletPreview } from '../../hqBrands'

const hq = computed(() => currentHQ()!)
const base = computed(() => `/hq/${hq.value.merchant_id}`)
const may = computed(() => hqCan('hq.brands') && !session.user?.is_platform_admin)
const data = ref<HQBrandsView | null>(null)
const error = ref('')
async function load() {
  try { data.value = await get<HQBrandsView>(`${base.value}/brands`); error.value = '' } catch (e) { error.value = hqError(e) }
}
onMounted(load)

const hoursText = (o: ChainOutlet) => o.open_time
  ? t('ls.bd.hours_own', { h: `${o.open_time}–${o.close_time}` })
  : t('ls.bd.hours_store', { h: `${o.store_open}–${o.store_close}` })
function state(o: ChainOutlet): [string, string] {
  if (o.status !== 'active') return ['off', t('ls.bd.st.off')]
  if (o.store_status === 'preparing') return ['prep', t('ls.bd.st.preparing')]
  if (o.paused || o.store_status === 'paused') return ['paused', t('ls.bd.st.paused')]
  return ['open', t('ls.bd.st.open')]
}
const storeOf = (id: number) => data.value?.stores.find(s => s.id === id)
// the stores' brands not yet the head office's, for bringing one up
const fromChoices = computed(() => (data.value?.stores ?? []).filter(s => !s.parcel)
  .flatMap(s => s.brands.filter(b => !b.chain_brand_id && b.status === 'active').map(b => ({ store: s, brand: b }))))

// ---- a brand ----
const bf = reactive({ open: false, id: 0, from: 0, name: '', name_en: '', code: '', color: BRAND_COLORS[0], intro: '', busy: false, error: '' })
function newBrand() {
  Object.assign(bf, { open: true, id: 0, from: 0, name: '', name_en: '', code: '', color: BRAND_COLORS[(data.value?.brands.length ?? 0) % BRAND_COLORS.length],
    intro: '', busy: false, error: '' })
}
function editBrand(b: ChainBrand) {
  Object.assign(bf, { open: true, id: b.id, from: 0, name: b.name, name_en: b.name_en, code: b.code, color: b.color, intro: b.intro, busy: false, error: '' })
}
// bringing a store's brand up fills the form with it
watch(() => bf.from, id => {
  const c = fromChoices.value.find(x => x.brand.id === id)
  if (!c || bf.id) return
  Object.assign(bf, { name: c.brand.name, name_en: c.brand.name_en, code: c.brand.code, color: c.brand.color })
})
const fromPick = computed(() => fromChoices.value.find(x => x.brand.id === bf.from))
const codePreview = computed(() => {
  const c = (bf.code || 'YPX').toUpperCase()
  return t('ls.bd.f.code_hint', { no: c + '000112', no2: c + '000112-2' })
})
async function saveBrand() {
  bf.busy = true; bf.error = ''
  const body = { name: bf.name, name_en: bf.name_en, code: bf.code, color: bf.color, intro: bf.intro, from_brand_id: bf.from }
  const old = data.value?.brands.find(b => b.id === bf.id)
  try {
    if (bf.id) await put(`${base.value}/brands/${bf.id}`, { ...body, logo_url: old?.logo_url ?? '', cover_url: old?.cover_url ?? '' })
    else await post(`${base.value}/brands`, body)
    bf.open = false
    await load()
  } catch (e) { bf.error = hqError(e) }
  bf.busy = false
}

// ---- an outlet ----
const of = reactive({ open: false, brand: null as ChainBrand | null, brandId: 0, branch: 0, how: 'main' as 'main' | 'new', name: '', name_en: '',
  own: false, open_time: '10:00', close_time: '22:00', dine: true, delivery: true, paused: false, status: 'active', is_main: false,
  busy: false, error: '', preview: null as OutletPreview | null })
const freeStores = computed(() => (data.value?.stores ?? []).filter(s => !of.brand?.outlets.some(o => o.branch_id === s.id)))
const pickedStore = computed<HQBrandStore | undefined>(() => storeOf(of.branch))
const mainOf = (s?: HQBrandStore) => s?.brands.find(b => b.is_main)
const mainTaken = computed(() => { const m = mainOf(pickedStore.value); return m?.chain_brand_id ? m : null })
const takenName = computed(() => {
  const m = mainTaken.value
  return m ? data.value?.brands.find(b => b.id === m.chain_brand_id)?.name ?? m.name : ''
})
const dineTaken = computed(() => !!pickedStore.value?.brands.some(b => b.dine_in && b.status === 'active' && !(of.how === 'main' && b.is_main) && b.id !== of.brandId))
function openAt(b: ChainBrand) {
  // the stores free for this brand, not the last one opened (review 5b80f72 F06-4)
  const s = (data.value?.stores ?? []).find(x => !x.parcel && !b.outlets.some(o => o.branch_id === x.id))
  Object.assign(of, { open: true, brand: b, brandId: 0, branch: s?.id ?? 0, how: 'main', own: false, open_time: '10:00', close_time: '22:00',
    paused: false, status: 'active', is_main: false, busy: false, error: '', preview: null })
  pickStore()
}
function pickStore() {
  const s = pickedStore.value
  if (!of.brand || !s) return
  of.name = `${of.brand.name}（${s.name}）`
  of.name_en = ''
  of.how = mainTaken.value ? 'new' : 'main'
  const m = mainOf(s)
  of.dine = of.how === 'main' ? !!m?.dine_in : false
  of.delivery = true
  void loadPreview()
}
watch(() => of.how, h => {
  const m = mainOf(pickedStore.value)
  if (!of.brandId) of.dine = h === 'main' ? !!m?.dine_in : false
})
// (review 5b80f72 F06-5: an older answer that comes last is dropped)
const previewTurn = latest()
async function loadPreview() {
  of.preview = null
  const mine = previewTurn.next()
  if (!of.brand || !of.branch) return
  try {
    const r = await get<OutletPreview>(`${base.value}/brands/${of.brand.id}/preview?branch_id=${of.branch}`)
    if (mine()) of.preview = r
  } catch { /* shown on save */ }
}
function editOutlet(b: ChainBrand, o: ChainOutlet) {
  Object.assign(of, { open: true, brand: b, brandId: o.brand_id, branch: o.branch_id, how: o.is_main ? 'main' : 'new', name: o.name, name_en: o.name_en,
    own: !!o.open_time, open_time: o.open_time || o.store_open || '10:00', close_time: o.close_time || o.store_close || '22:00',
    dine: o.dine_in, delivery: o.delivery, paused: o.paused, status: o.status, is_main: o.is_main, busy: false, error: '', preview: null })
}
async function saveOutlet() {
  if (!of.brand) return
  of.busy = true; of.error = ''
  const body = { branch_id: of.branch, how: of.how, name: of.name, name_en: of.name_en, open_time: of.own ? of.open_time : '',
    close_time: of.own ? of.close_time : '', dine_in: of.dine, delivery: of.delivery, paused: of.paused, status: of.status }
  try {
    if (of.brandId) await put(`${base.value}/brands/${of.brand.id}/outlets/${of.brandId}`, body)
    else await post(`${base.value}/brands/${of.brand.id}/outlets`, body)
    of.open = false
    await load()
  } catch (e) { of.error = hqError(e) }
  of.busy = false
}
const newSlug = computed(() => `${of.brand?.slug ?? ''}-${pickedStore.value?.slug ?? ''}`)
const storeHours = computed(() => { const s = pickedStore.value; return s ? `${s.open_time}–${s.close_time}` : '' })
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="hq-brands">
    <div class="ox-head">
      <div><h1>{{ t('ls.nav.brands') }}</h1><p class="ox-sub">{{ t('ls.bd.sub') }}</p></div>
      <div v-if="may" class="ox-acts"><button class="btn primary" data-testid="hq-brand-new" @click="newBrand">+ {{ t('ls.bd.new') }}</button></div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="data && !data.brands.length" class="banner info" data-testid="hq-brand-empty">{{ t('ls.bd.empty') }}</div>

    <div class="bd-grid">
      <section v-for="b in data?.brands ?? []" :key="b.id" class="ox-panel bd-card" :data-brand="b.id" :style="{ '--c': b.color }">
        <div class="bd-h">
          <div class="bd-logo">{{ [...b.name][0] }}</div>
          <div class="grow">
            <div class="row" style="gap:8px;flex-wrap:wrap"><b class="bd-name" data-testid="hq-brand-name">{{ b.name }}</b>
              <span class="bd-code" data-testid="hq-brand-code">{{ b.code }}</span><span class="tag gold">{{ t('ls.bd.hq') }}</span></div>
            <div class="muted small">{{ t('ls.bd.members_n', { n: b.members }) }} · {{ t('ls.bd.page', { slug: b.slug }) }}</div>
          </div>
          <button v-if="may" class="btn small" data-testid="hq-brand-edit" @click="editBrand(b)">{{ t('ls.bd.edit') }}</button>
        </div>
        <div class="row between bd-sub">
          <b>{{ t('ls.bd.outlets', { n: b.outlets.length }) }}</b>
          <span class="row" style="gap:10px"><span class="muted small">{{ t('ls.bd.outlets_hint') }}</span>
            <button v-if="may" class="btn small" data-testid="hq-brand-open" @click="openAt(b)">+ {{ t('ls.bd.open_more') }}</button></span>
        </div>
        <div class="ox-scroll">
          <table class="data bd-outlets" data-testid="hq-brand-outlets">
            <thead><tr><th>{{ t('ls.bd.c.outlet') }}</th><th>{{ t('ls.bd.c.hours') }}</th><th>{{ t('ls.bd.c.platforms') }}</th><th>{{ t('ls.bd.c.state') }}</th></tr></thead>
            <tbody>
              <tr v-for="o in b.outlets" :key="o.brand_id" :data-outlet="o.brand_id" :class="{ click: may && o.in_reach }"
                @click="may && o.in_reach && editOutlet(b, o)">
                <td><div class="row" style="gap:10px"><span class="mk" :style="{ background: markColor(o.branch_id) }">{{ mark(o.store_name) }}</span>
                  <div><b data-testid="hq-outlet-name">{{ o.name }}</b> <span v-if="o.is_main" class="tag">{{ t('ls.bd.main_tag') }}</span>
                    <div class="muted small mono">/{{ o.slug }}</div></div></div></td>
                <td class="small">{{ hoursText(o) }}</td>
                <td><span v-for="p in o.platforms" :key="p" class="chip">{{ p }}</span><span v-if="!o.platforms.length" class="muted">—</span></td>
                <td><span class="st" :class="state(o)[0]" data-testid="hq-outlet-state">{{ state(o)[1] }}</span></td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="row between bd-foot small"><span class="muted">{{ t('ls.bd.members_row') }}</span>
          <span>{{ t('ls.bd.members_one', { n: b.outlets.length }) }}</span></div>
        <div class="row between bd-foot small"><span class="muted" data-testid="hq-brand-menu-state">{{ b.menu_hq ? t('ls.bm.card_hq') : t('ls.bm.card_store') }}<template
          v-if="b.menu_hq && b.menu_published_at"> · {{ whenText(b.menu_published_at) }}</template></span>
          <router-link class="btn small" :to="`/hq/brands/${b.id}/menu`" data-testid="hq-brand-menu">{{ t('ls.bm.link') }} ›</router-link></div>
      </section>
    </div>

    <section class="ox-panel bd-what">
      <div class="ox-panel-h pad"><b>{{ t('ls.bd.what') }}</b></div>
      <div class="bd-what-g">
        <div><span class="tag gold">{{ t('ls.bd.what_brand') }}</span>
          <p>· {{ t('ls.bd.what_brand_1', { code: data?.brands[0]?.code ?? 'YPX' }) }}</p><p>· {{ t('ls.bd.what_brand_2') }}</p><p>· {{ t('ls.bd.what_brand_3') }}</p></div>
        <div><span class="tag blue">{{ t('ls.bd.what_outlet') }}</span>
          <p>· {{ t('ls.bd.what_outlet_1') }}</p><p>· {{ t('ls.bd.what_outlet_2') }}</p><p>· {{ t('ls.bd.what_outlet_3') }}</p></div>
      </div>
    </section>

    <!-- a brand -->
    <div v-if="bf.open" class="ckdesk-mask" data-testid="hq-brand-form" @click.self="bf.open = false">
      <aside class="ckdesk hq-drawer">
        <div class="row between ckdesk-h"><b>{{ bf.id ? t('ls.bd.edit') : t('ls.bd.new') }}</b><button class="btn link" :aria-label="t('close')" @click="bf.open = false">×</button></div>
        <form class="stack hq-form" @submit.prevent="saveBrand">
          <label v-if="!bf.id" class="stack">{{ t('ls.bd.f.from') }}<select v-model.number="bf.from" data-testid="hq-brand-from">
            <option :value="0">{{ t('ls.bd.f.from_new') }}</option>
            <option v-for="c in fromChoices" :key="c.brand.id" :value="c.brand.id">{{ t('ls.bd.f.from_store', { store: c.store.name, brand: c.brand.name }) }}</option>
          </select><span v-if="fromPick" class="muted small" data-testid="hq-brand-from-hint">{{ t('ls.bd.f.from_hint', { n: fromPick.brand.members }) }}</span></label>
          <label class="stack">{{ t('ls.bd.f.name') }}<input v-model="bf.name" maxlength="40" required data-testid="hq-brand-f-name" /></label>
          <label class="stack">{{ t('ls.bd.f.name_en') }}<input v-model="bf.name_en" maxlength="60" /></label>
          <label class="stack">{{ t('ls.bd.f.code') }}<input v-model="bf.code" maxlength="8" required class="mono" style="text-transform:uppercase" data-testid="hq-brand-f-code" />
            <span class="muted small" data-testid="hq-brand-f-preview">{{ codePreview }}</span></label>
          <div class="stack">{{ t('ls.bd.f.color') }}
            <div class="row" style="gap:6px;flex-wrap:wrap">
              <button v-for="c in BRAND_COLORS" :key="c" type="button" class="sw" :class="{ on: bf.color === c }" :style="{ background: c }" :aria-label="c" @click="bf.color = c"></button>
            </div></div>
          <label class="stack">{{ t('ls.bd.f.intro') }}<input v-model="bf.intro" maxlength="300" /></label>
          <p v-if="bf.id" class="muted small">{{ t('ls.bd.f.sync') }}</p>
          <div v-if="bf.error" class="banner bad" data-testid="hq-brand-f-error">{{ bf.error }}</div>
          <div class="row between"><button type="button" class="btn" @click="bf.open = false">{{ t('cancel') }}</button>
            <button class="btn primary" :disabled="bf.busy" data-testid="hq-brand-f-save">{{ t('save') }}</button></div>
        </form>
      </aside>
    </div>

    <!-- an outlet: opening the brand at a store, or changing one -->
    <div v-if="of.open && of.brand" class="ckdesk-mask" data-testid="hq-outlet-form" @click.self="of.open = false">
      <aside class="ckdesk hq-drawer">
        <div class="row between ckdesk-h"><b>{{ of.brandId ? t('ls.bd.o.edit') : t('ls.bd.o.title') }}</b><button class="btn link" :aria-label="t('close')" @click="of.open = false">×</button></div>
        <form class="stack hq-form" @submit.prevent="saveOutlet">
          <div class="stack">{{ t('ls.bd.o.brand') }}<span><span class="bd-pill" :style="{ '--c': of.brand.color }">{{ of.brand.name }} {{ of.brand.code }}</span></span></div>
          <label v-if="!of.brandId" class="stack">{{ t('ls.bd.o.store') }}<select v-model.number="of.branch" required data-testid="hq-outlet-store" @change="pickStore">
            <option v-for="s in freeStores" :key="s.id" :value="s.id" :disabled="s.parcel">{{ s.name }}{{ s.parcel ? `（${t('ls.bd.o.parcel')}）` : '' }}</option>
          </select><span v-if="!freeStores.length" class="muted small">{{ t('ls.bd.o.no_store') }}</span></label>
          <div v-else class="stack">{{ t('ls.bd.o.store') }}<span>{{ pickedStore?.name ?? '' }}</span></div>
          <div v-if="!of.brandId && pickedStore" class="stack">{{ t('ls.bd.o.how') }}
            <label class="opt"><input v-model="of.how" type="radio" value="main" :disabled="!!mainTaken" data-testid="hq-outlet-how-main" />{{ t('ls.bd.o.how_main') }}</label>
            <span class="muted small" style="padding-left:24px">{{ mainTaken ? t('ls.bd.o.how_taken', { name: takenName }) : t('ls.bd.o.how_main_hint', { name: mainOf(pickedStore)?.name ?? '' }) }}</span>
            <label class="opt"><input v-model="of.how" type="radio" value="new" data-testid="hq-outlet-how-new" />{{ t('ls.bd.o.how_new') }}</label>
            <span class="muted small" style="padding-left:24px">{{ t('ls.bd.o.how_new_hint') }}</span>
          </div>
          <label class="stack">{{ t('ls.bd.o.name') }}<input v-model="of.name" maxlength="40" required data-testid="hq-outlet-f-name" /></label>
          <div class="stack">{{ t('ls.bd.o.url') }}<span class="mono small" data-testid="hq-outlet-url">{{ of.brandId ? '/' + (of.brand.outlets.find(o => o.brand_id === of.brandId)?.slug ?? '')
            : of.how === 'main' ? '/' + (pickedStore?.slug ?? '') : t('ls.bd.o.url_new', { slug: newSlug }) }}</span></div>
          <div class="stack">{{ t('ls.bd.o.hours') }}
            <label class="opt"><input v-model="of.own" type="radio" :value="false" />{{ t('ls.bd.o.hours_store', { h: storeHours }) }}</label>
            <label class="opt"><input v-model="of.own" type="radio" :value="true" />{{ t('ls.bd.o.hours_own') }}
              <template v-if="of.own"><input v-model="of.open_time" type="time" /> – <input v-model="of.close_time" type="time" /></template></label>
          </div>
          <div class="stack">{{ t('ls.bd.o.modes') }}
            <label class="opt"><input v-model="of.delivery" type="checkbox" data-testid="hq-outlet-delivery" />{{ t('ls.bd.o.delivery') }}</label>
            <label class="opt"><input v-model="of.dine" type="checkbox" :disabled="!of.dine && dineTaken" data-testid="hq-outlet-dine" />{{ t('ls.bd.o.dine') }}</label>
          </div>
          <template v-if="of.brandId">
            <label class="opt"><input v-model="of.paused" type="checkbox" data-testid="hq-outlet-paused" />{{ t('ls.bd.o.paused') }}</label>
            <label class="opt"><input type="checkbox" :checked="of.status !== 'active'" :disabled="of.is_main" data-testid="hq-outlet-off"
              @change="of.status = ($event.target as HTMLInputElement).checked ? 'disabled' : 'active'" />{{ t('ls.bd.o.off') }}</label>
            <span v-if="of.is_main" class="muted small">{{ t('ls.bd.o.off_hint') }}</span>
          </template>
          <div v-if="!of.brandId" class="banner info small" data-testid="hq-outlet-members">
            <template v-if="!of.brand.member_brand_id">{{ t('ls.bd.o.members_first') }}</template>
            <template v-else-if="of.how === 'main' && of.preview && of.preview.members > 0">{{ t('ls.bd.o.members_merge', { n: of.preview.members, brand: of.brand.name,
              merge: of.preview.merge, renumber: of.preview.renumber, next: String(of.preview.next_no).padStart(6, '0') }) }}</template>
            <template v-else>{{ t('ls.bd.o.members_join') }}</template>
          </div>
          <p class="muted small">{{ t('ls.bd.o.platforms') }}</p>
          <div v-if="of.error" class="banner bad" data-testid="hq-outlet-f-error">{{ of.error }}</div>
          <div class="row between"><button type="button" class="btn" @click="of.open = false">{{ t('cancel') }}</button>
            <button class="btn primary" :disabled="of.busy || !of.branch" data-testid="hq-outlet-f-save">{{ of.brandId ? t('save') : t('ls.bd.o.open') }}</button></div>
        </form>
      </aside>
    </div>
  </div>
  </div>
</template>

<style scoped>
.bd-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 520px), 1fr)); gap: 16px; align-items: start; }
.bd-card { border-top: 4px solid var(--c); }
.bd-h { display: flex; gap: 12px; align-items: center; padding: 14px 16px; min-width: 0; }
.bd-h .grow { min-width: 0; flex: 1; }
.bd-logo { width: 48px; height: 48px; flex: none; border-radius: 12px; display: grid; place-items: center; color: #fff; font-weight: 800; font-size: 22px; background: var(--c); }
.bd-name { font-size: 18px; overflow-wrap: anywhere; }
.bd-code { background: #2b1a12; color: #fff; border-radius: 4px; padding: 1px 6px; font-size: 12px; font-weight: 700; font-family: ui-monospace, monospace; }
.tag.gold { background: #f8e3b2; color: #7a3e00; }
.tag.blue { background: #dbeafe; color: #1e40af; }
.bd-sub { padding: 8px 16px; border-top: 1px solid var(--line); gap: 8px; flex-wrap: wrap; }
.bd-outlets .mk { width: 28px; height: 28px; flex: none; border-radius: 8px; display: grid; place-items: center; color: #fff; font-weight: 700; font-size: 12px; }
.bd-outlets tr.click { cursor: pointer; }
.bd-outlets tr.click:hover td { background: #fbf6ef; }
.chip { display: inline-block; border: 1px solid var(--line); border-radius: 999px; padding: 1px 8px; font-size: 12px; margin: 1px 4px 1px 0; }
.st { border-radius: 999px; padding: 2px 10px; font-size: 12px; white-space: nowrap; }
.st.open { background: #dcf3e6; color: #1f7a4a; }
.st.paused { background: #fdecc8; color: #8a5a00; }
.st.prep { background: #eee; color: #555; }
.st.off { background: #f3d6d2; color: #9a2a1c; }
.bd-foot { padding: 10px 16px; border-top: 1px solid var(--line); gap: 8px; }
.bd-what { margin-top: 16px; }
.bd-what-g { display: grid; grid-template-columns: repeat(auto-fit, minmax(260px, 1fr)); gap: 12px 24px; padding: 4px 16px 14px; }
.bd-what-g p { margin: 6px 0 0; font-size: 13px; color: #4b3a2e; }
.ox-panel-h.pad { padding: 12px 16px; }
.sw { width: 26px; height: 26px; border-radius: 50%; border: 2px solid #fff; box-shadow: 0 0 0 1px var(--line); cursor: pointer; padding: 0; }
.sw.on { box-shadow: 0 0 0 2px #3b1f14; }
.bd-pill { display: inline-block; border-radius: 999px; padding: 2px 10px; font-size: 12px; font-weight: 700; color: #7a3e00; background: #f8e3b2; }
</style>
