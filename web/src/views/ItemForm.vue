<script setup lang="ts">
// The item editor, shared by the merchant's menu page and the platform back
// office. `base` is the API prefix of the branch, for example
// /merchant/branches/3 or /admin/branches/3.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ApiError, get, post, put } from '../api'
import { both, money, t, toMajor, toMinor } from '../i18n'
import { can, currentRole } from '../session'
import type { Item, OptionOverride, OptionTemplate, ServiceSpec, Station } from '../types'
import { type BranchPlatform, platformName } from '../platforms'
import '../optionTemplates'
import { lineOf } from '../optionTemplates'
import '../menuPage'
import ImageUpload from './ImageUpload.vue'
import PhotoList from './PhotoList.vue'
import './manualStrings'
import LangsButton from './LangsButton.vue'
import './langsStrings'
import ItemServiceFields from './service/ItemServiceFields.vue'
import './service/svcStrings2'
import ItemTraining from './training/ItemTraining.vue'
import ItemStock from './stock/ItemStock.vue'
import '../stock'
import './training/itemStrings'
import { hqErr } from '../hqMenu'

// services: the store sells services, so a new item may be one; kind: what a new item is.
const props = defineProps<{ item: Item | null; categoryId?: number; cats: { id: number; name: string }[]; stations: Station[]; cur: string; base: string; platforms?: BranchPlatform[]
  services?: boolean; kind?: 'goods' | 'service' }>()
const emit = defineEmits<{ saved: []; changed: []; close: []; 'manage-templates': [] }>()

interface OptForm { name: string; name_en: string; extra: number; sold_out: boolean }
interface GroupForm { name: string; name_en: string; min_select: number; max_select: number; options: OptForm[] }
interface Form { id: number; category_id: number; code: string; name: string; name_en: string; description: string; image_url: string
  photos: string[]; details: string
  price: number; published: boolean; sold_out: boolean; needs_prep: boolean
  delivery_available: boolean; pickup_available: boolean; dine_in_available: boolean; sort: number; station_id: number | null; groups: GroupForm[]
  template_ids: number[] }

function blank(): Form {
  return { id: 0, category_id: 0, code: '', name: '', name_en: '', description: '', image_url: '', photos: [], details: '', price: 0, published: false, sold_out: false,
    needs_prep: true, delivery_available: true, pickup_available: true, dine_in_available: true, sort: 0, station_id: null, groups: [],
    template_ids: [] }
}

const it = props.item
const f = reactive<Form>(it ? {
  id: it.id, category_id: it.category_id, code: it.code ?? '', name: it.name, name_en: it.name_en, description: it.description, image_url: it.image_url,
  photos: [...(it.photos ?? [])], details: it.details ?? '',
  price: toMajor(it.price), published: it.published, sold_out: it.sold_out,
  needs_prep: it.needs_prep, delivery_available: it.delivery_available, pickup_available: it.pickup_available, dine_in_available: it.dine_in_available ?? true, sort: it.sort, station_id: it.station_id,
  // groups that come from an option template are edited on the templates page, not here
  groups: it.groups.filter(g => !g.template_id).map(g => ({ name: g.name, name_en: g.name_en, min_select: g.min_select, max_select: g.max_select,
    options: g.options.map(o => ({ name: o.name, name_en: o.name_en, extra: toMajor(o.price_delta), sold_out: o.sold_out })) })),
  template_ids: [...(it.template_ids ?? [])],
} : { ...blank(), category_id: props.categoryId || props.cats[0]?.id || 0 })
const error = ref('')
const busy = ref(false)
// the manuals on the good (docs/TRAINING_DESIGN.md §7.1): the store's own back
// office, for those who manage manuals
// what the item takes from stock (docs/INVENTORY_DESIGN.md §6.3): the store's own back office
const stockOn = computed(() => /^\/merchant\/branches\/\d+$/.test(props.base) && (can('menu.edit') || can('inventory.manage')))
const stockRef = ref<InstanceType<typeof ItemStock> | null>(null)
const trainingBid = computed(() => { const m = /^\/merchant\/branches\/(\d+)$/.exec(props.base); return m && can('training.manage') ? Number(m[1]) : 0 })

// A service (docs/BOOKING_DESIGN.md §5.1): stock, sold out, the kitchen and
// delivery mean nothing to it, so the form leaves them out; it is sold only in
// service orders. An item turned back into goods drops its service parts.
const blankService = (): ServiceSpec => ({ dur_do: 30, dur_wait: 0, dur_do2: 0, buffer_min: 0, online_bookable: true, price_from: false, staff_need: 1,
  chosen_fee: null, level_prices: [], staff_ids: [], room_kinds: [],
  // a store that only comes to homes does its services there (§5.9)
  where: currentRole()?.home && !currentRole()?.visit ? 'home' : 'visit' })
const isService = ref(it ? it.kind === 'service' : props.kind === 'service')
const svc = ref<ServiceSpec>(it?.service ? { ...it.service, level_prices: [...(it.service.level_prices ?? [])], staff_ids: [...(it.service.staff_ids ?? [])],
  room_kinds: [...(it.service.room_kinds ?? [])] } : blankService())
const canBeService = computed(() => isService.value || !!props.services)

// Platform prices (docs/ORDER_TYPES_DESIGN.md §6.2), in major units; empty
// means the server works it out from the store's markup. Prices kept for a
// platform the store no longer sells on are sent back unchanged.
const pp = reactive<Record<number, number | ''>>({})
for (const p of props.platforms ?? []) {
  const own = it?.platform_prices?.[p.id]
  pp[p.id] = own == null ? '' : toMajor(own)
}
const autoPrice = (pid: number) => it?.platform_auto?.[pid]
function platformPrices(): Record<number, number> {
  const out: Record<number, number> = {}
  for (const [k, v] of Object.entries(it?.platform_prices ?? {})) out[Number(k)] = v
  for (const p of props.platforms ?? []) {
    const v = pp[p.id]
    if (v === '' || v == null || !Number.isFinite(Number(v))) delete out[p.id]
    else out[p.id] = toMinor(Number(v))
  }
  return out
}

// The store's option templates (docs/OPTION_TEMPLATE_DESIGN.md §4.5): up to
// ten per item, in the order customers see them; the item note is on every
// item, last. null when the list could not be loaded, in which case the item
// keeps the templates it has.
const MAX_TEMPLATES = 10
const templates = ref<OptionTemplate[] | null>(null)
onMounted(async () => {
  templates.value = (await get<{ templates: OptionTemplate[] }>(`${props.base}/option-templates`).catch(() => null))?.templates ?? null
})
const tplOf = (id: number) => templates.value?.find(x => x.id === id)
const itemNoteTpl = computed(() => templates.value?.find(x => x.purpose === 'item_note'))
// notes for the whole order go with ways of ordering, not items
// a copy of a head office template is on the head office's goods only (§7.6)
const unused = computed(() => (templates.value ?? []).filter(x => x.purpose !== 'item_note' && x.purpose !== 'order_note' && !x.hq && !f.template_ids.includes(x.id)))

// What this item changes of its priced templates' choices (T3): its own
// price (in major units; '' follows the template) or left off.
interface OvForm { price: number | ''; hidden: boolean }
const ov = reactive<Record<number, OvForm>>({})
for (const v of it?.template_overrides ?? []) ov[v.template_item_id] = { price: v.price == null ? '' : toMajor(v.price), hidden: v.hidden }
const ovOpen = reactive<Record<number, boolean>>({})
const pricedOn = computed(() => f.template_ids.map(tplOf).filter((x): x is OptionTemplate => !!x && x.priced))
// every choice shown has its row, so the inputs bind to something
watch(pricedOn, l => { for (const x of l) for (const i of x.items) ov[i.id] ??= { price: '', hidden: false } }, { immediate: true })
const ovOf = (id: number): OvForm => ov[id] ?? { price: '', hidden: false }
const changedIn = (x: OptionTemplate) => x.items.filter(i => { const v = ov[i.id]; return v && (v.price !== '' || v.hidden) }).length
function resetOv(x: OptionTemplate) { for (const i of x.items) ov[i.id] = { price: '', hidden: false } }
function overrides(): OptionOverride[] {
  const on = new Set(pricedOn.value.flatMap(x => x.items.map(i => i.id)))
  return Object.entries(ov).filter(([id, v]) => on.has(Number(id)) && (v.price !== '' || v.hidden))
    .map(([id, v]) => ({ template_item_id: Number(id), price: v.price === '' ? null : toMinor(Number(v.price)), hidden: v.hidden }))
}
const adding = ref(false)
function addTemplate(id: number) { if (f.template_ids.length < MAX_TEMPLATES && !f.template_ids.includes(id)) f.template_ids.push(id); adding.value = false }
function moveTemplate(i: number, d: number) {
  const j = i + d
  if (j < 0 || j >= f.template_ids.length) return
  const ids = f.template_ids; [ids[i], ids[j]] = [ids[j], ids[i]]
}

async function save() {
  const body = {
    category_id: f.category_id, code: f.code.trim().toUpperCase(), name: f.name, name_en: f.name_en, description: f.description, image_url: f.image_url, photos: f.photos, details: f.details,
    price: toMinor(f.price), published: f.published, sold_out: f.sold_out,
    needs_prep: !isService.value && f.needs_prep, delivery_available: f.delivery_available, pickup_available: f.pickup_available, dine_in_available: f.dine_in_available, sort: f.sort,
    station_id: !isService.value && f.needs_prep ? f.station_id : null,
    groups: f.groups.map(g => ({ name: g.name, name_en: g.name_en, min_select: Number(g.min_select), max_select: Number(g.max_select),
      options: g.options.map(o => ({ name: o.name, name_en: o.name_en, price_delta: toMinor(o.extra), sold_out: o.sold_out })) })),
    ...(templates.value ? { template_ids: f.template_ids, template_overrides: overrides() } : {}),
    ...(props.platforms?.length ? { platform_prices: platformPrices() } : {}),
    service: isService.value ? { ...svc.value, dur_wait: svc.value.dur_do2 ? svc.value.dur_wait : 0 } : null,
  }
  error.value = ''; busy.value = true
  try {
    await (f.id ? put(`${props.base}/items/${f.id}`, body) : post(`${props.base}/items`, body))
    // what it takes from stock goes after the item (it may be a service now)
    // the item is saved even when its stock is not: the list reads it again
    // and the form stays open on the stock's error (review 5b80f72 F04-15)
    if (stockRef.value && !(await stockRef.value.save())) { emit('changed'); return }
    emit('saved')
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'CODE_TAKEN' ? t('vo.code_taken', { name: e.details?.name ?? '' })
      : e instanceof ApiError && e.code === 'TEMPLATE_TOO_FEW' ? t('ot.too_few', { title: e.details?.title ?? '' })
      : e instanceof ApiError && e.code === 'SERVICE_WORDS' ? t('bk.svc_words', { words: ((e.details?.words ?? []) as string[]).join('、') }) : hqErr(e, props.cur)
  } finally { busy.value = false }
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <form class="sheet center" data-testid="item-form" @submit.prevent="save">
      <div class="sheet-head row between"><h2>{{ f.id ? t('edit') : t('new_item') }}</h2>
        <LangsButton :base="base" :scope="f.id ? `item/${f.id}` : null" :name="f.name" /></div>
      <div class="sheet-body">
        <div v-if="error" class="banner bad" style="margin-bottom:12px">{{ error }}</div>
        <div v-if="canBeService" class="kinds" role="radiogroup" data-testid="item-kind">
          <button type="button" role="radio" :aria-checked="!isService" :class="{ on: !isService }" data-testid="item-kind-goods" @click="isService = false">{{ t('bk.it.goods') }}</button>
          <button type="button" role="radio" :aria-checked="isService" :class="{ on: isService }" data-testid="item-kind-service" @click="isService = true">{{ t('bk.it.service') }}</button>
        </div>
        <div class="grid2">
          <label class="field" data-guide="item-name"><span>{{ t('lg.item_name') }}</span><input v-model="f.name" name="item_name" required /></label>
          <label class="field" data-guide="item-cat"><span>{{ t('category') }}</span><select v-model="f.category_id">
            <option v-for="c in cats" :key="c.id" :value="c.id">{{ c.name }}</option></select></label>
          <label class="field" data-guide="item-price"><span>{{ t('price') }} ({{ cur }})</span><input type="number" min="0" step="0.01" v-model.number="f.price" required /></label>
          <label class="field"><span>{{ t('vo.code') }}</span><input v-model="f.code" maxlength="12" data-testid="item-code" :placeholder="t('vo.code_ph')" /></label>
        </div>
        <div v-if="platforms?.length" class="field" data-testid="item-platform-prices"><span>{{ t('pf.price') }} ({{ cur }})</span>
          <div class="pfp">
            <label v-for="p in platforms" :key="p.id" :data-platform="p.prefix">
              <i :style="{ background: p.color }"></i><b>{{ platformName(p) }}</b>
              <input v-model="pp[p.id]" type="number" min="0" step="0.01"
                :placeholder="autoPrice(p.id) != null ? t('pf.auto') + ' ' + money(autoPrice(p.id)!, cur) : t('pf.auto')" />
            </label>
          </div>
          <div class="muted small" style="margin-bottom:6px">{{ t('pf.price_hint') }}</div>
        </div>
        <label class="field"><span>{{ t('description') }}</span><input v-model="f.description" /></label>
        <ImageUpload v-model="f.image_url" :base="base" :ratio="1" :width="800" :label="t('im.dish')" :hint="t('im.dish_hint')" testid="item-image" data-guide="item-image" />
        <PhotoList v-model="f.photos" :base="base" :ratio="1" :width="800" :max="8" :label="t('im.more')" :hint="t('im.more_hint')" testid="item-photos" />
        <label class="field"><span>{{ t('im.details') }}</span>
          <textarea v-model="f.details" rows="4" maxlength="2000" :placeholder="t('im.details_ph')" data-testid="item-details"></textarea></label>
        <ItemServiceFields v-if="isService" v-model="svc" :base="base" :cur="cur" :price="f.price" />
        <div v-if="!isService" class="field" data-testid="item-channels"><span>{{ t('it.channels') }}</span>
          <div class="chans">
            <label class="check"><input type="checkbox" v-model="f.dine_in_available" data-testid="item-dine-in" />{{ t('dine_in') }}</label>
            <label class="check"><input type="checkbox" v-model="f.delivery_available" data-testid="item-delivery" />{{ t('it.delivery') }}</label>
            <label class="check"><input type="checkbox" v-model="f.pickup_available" data-testid="item-pickup" />{{ t('it.pickup') }}</label>
          </div>
          <div v-if="!f.dine_in_available && !f.delivery_available && !f.pickup_available" class="small" style="color:var(--warn)">{{ t('it.no_channel') }}</div>
        </div>
        <div class="grid2">
          <label class="check" data-guide="item-pub"><input type="checkbox" v-model="f.published" data-testid="item-published" />{{ t('mx.f_on_sale') }}</label>
          <template v-if="!isService">
          <label class="check"><input type="checkbox" v-model="f.needs_prep" />{{ t('needs_prep') }}</label>
          </template>
        </div>

        <label class="field" v-if="!isService && f.needs_prep && stations.length" style="margin-top:10px"><span>{{ t('station') }}</span>
          <select v-model="f.station_id">
            <option :value="null">{{ t('unassigned') }}</option>
            <option v-for="x in stations.filter(x => x.active || x.id === f.station_id)" :key="x.id" :value="x.id">{{ both(x.name, x.name_en) }}</option>
          </select></label>

        <section v-if="templates" class="notes" data-testid="item-templates">
          <h3>{{ t('ot.tab') }}</h3>
          <div class="muted small" style="margin-bottom:8px">{{ t('ot.form_hint') }}</div>
          <div class="tplpick">
            <div v-for="(id, i) in f.template_ids" :key="id" class="tplrow on" :data-testid="'item-tpl-' + (tplOf(id)?.name ?? id)">
              <div class="grow"><b>{{ tplOf(id)?.icon }} {{ tplOf(id)?.name ?? '—' }}</b><small v-if="tplOf(id)">{{ tplOf(id)!.title }} · {{ lineOf(tplOf(id)!) }}</small></div>
              <button type="button" class="btn small" :disabled="i === 0" :aria-label="t('mx.move_up')" @click="moveTemplate(i, -1)">↑</button>
              <button type="button" class="btn small" :disabled="i === f.template_ids.length - 1" :aria-label="t('mx.move_down')" @click="moveTemplate(i, 1)">↓</button>
              <button type="button" class="btn small danger" :aria-label="t('delete')" @click="f.template_ids.splice(i, 1)">×</button>
            </div>
            <div v-if="itemNoteTpl" class="tplrow lock" data-testid="item-tpl-note">
              <div class="grow"><b>🔒 {{ itemNoteTpl.title }}</b><small>{{ t('ot.note_pinned') }}</small></div>
            </div>
          </div>
          <div class="row" style="margin-top:6px;gap:12px;flex-wrap:wrap">
            <select v-if="adding" class="grow" data-testid="item-tpl-pick" @change="addTemplate(Number(($event.target as HTMLSelectElement).value))">
              <option value="" selected disabled>{{ t('ot.add_tpl') }}</option>
              <option v-for="x in unused" :key="x.id" :value="x.id">{{ x.icon }} {{ x.name }} · {{ x.title }}</option>
            </select>
            <button v-else-if="unused.length && f.template_ids.length < MAX_TEMPLATES" type="button" class="btn small" data-testid="item-tpl-add" @click="adding = true">{{ t('ot.add_tpl') }}</button>
            <a href="#" class="small" @click.prevent="emit('manage-templates')">{{ t('ot.manage') }}</a>
          </div>
          <!-- only for this item: a choice's own price, or left off (T3) -->
          <div v-for="x in pricedOn" :key="x.id" class="ovbox" :data-testid="'item-ov-' + x.name">
            <button type="button" class="ovhead" :aria-expanded="!!ovOpen[x.id]" @click="ovOpen[x.id] = !ovOpen[x.id]">
              <span class="grow">{{ t('ot.ov') }} · {{ x.name }}</span>
              <span v-if="changedIn(x)" class="tag">{{ t('ot.ov_custom') }} {{ changedIn(x) }}</span><span aria-hidden="true">{{ ovOpen[x.id] ? '▴' : '▾' }}</span></button>
            <div v-if="ovOpen[x.id]" class="ovbody">
              <div class="muted small">{{ t('ot.ov_hint') }}</div>
              <div v-for="o in x.items.filter(i => i.active)" :key="o.id" class="ovrow" :class="{ off: ovOf(o.id).hidden }" :data-testid="'item-ov-row-' + o.name">
                <span class="grow">{{ o.name }} <small class="muted">{{ t('ot.ov_tpl', { p: '+' + money(o.price, cur) }) }}</small></span>
                <input v-model="ovOf(o.id).price" type="number" min="0" step="0.01" class="ovp" :placeholder="toMajor(o.price).toFixed(2)" :disabled="ovOf(o.id).hidden"
                  :aria-label="t('tp.col_price')" data-testid="item-ov-price" />
                <label class="ovh"><input v-model="ovOf(o.id).hidden" type="checkbox" data-testid="item-ov-hide" />{{ t('ot.ov_hidden') }}</label>
              </div>
              <button v-if="changedIn(x)" type="button" class="btn link small" data-testid="item-ov-reset" @click="resetOv(x)">{{ t('ot.ov_reset') }}</button>
            </div>
          </div>
        </section>

        <ItemStock v-if="stockOn && f.id" ref="stockRef" :base="base" :item-id="f.id" :cur="cur" :service="isService" />
        <section v-else-if="stockOn" class="notes" data-testid="item-stock"><h3>{{ t(isService ? 'kc.us.svc_title' : 'kc.us.title') }}</h3>
          <div class="muted small">{{ t('kc.us.save_first') }}</div></section>

        <ItemTraining v-if="trainingBid && f.id" :bid="trainingBid" :item-id="f.id" />
        <section v-else-if="trainingBid" class="notes" data-testid="item-training">
          <h3>{{ t('trn.it.title') }}</h3><div class="muted small">{{ t('trn.it.save_first') }}</div></section>

        <h3 style="margin:14px 0 8px">{{ t('option_groups') }}</h3>
        <div v-for="(g, gi) in f.groups" :key="gi" class="card stack" style="margin-bottom:10px;background:#fafafa">
          <div class="grid2">
            <label class="field" style="grid-column:1 / -1"><span>{{ t('lg.name') }}</span><input v-model="g.name" required /></label>
            <label class="field"><span>{{ t('min_sel') }}</span><input type="number" min="0" v-model.number="g.min_select" /></label>
            <label class="field"><span>{{ t('max_sel') }}</span><input type="number" min="1" v-model.number="g.max_select" /></label>
          </div>
          <div v-for="(o, oi) in g.options" :key="oi" class="row">
            <input v-model="o.name" :placeholder="t('lg.name')" required style="flex:1 1 0" />
            <input type="number" min="0" step="0.01" v-model.number="o.extra" :placeholder="t('extra')" style="width:90px" />
            <button type="button" class="btn small danger" @click="g.options.splice(oi, 1)">×</button>
          </div>
          <div class="row between">
            <button type="button" class="btn small" @click="g.options.push({ name: '', name_en: '', extra: 0, sold_out: false })">+ {{ t('add_option') }}</button>
            <button type="button" class="btn small danger" @click="f.groups.splice(gi, 1)">{{ t('delete') }}</button>
          </div>
        </div>
        <button type="button" class="btn small" @click="f.groups.push({ name: '', name_en: '', min_select: 1, max_select: 1, options: [{ name: '', name_en: '', extra: 0, sold_out: false }] })">+ {{ t('add_group') }}</button>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" @click="emit('close')">{{ t('cancel') }}</button>
        <button class="btn primary grow" :disabled="busy">{{ t('save') }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.chans { display: flex; flex-wrap: wrap; gap: 4px 20px; }
.kinds { display: inline-flex; border: 1px solid var(--line); border-radius: 999px; padding: 3px; margin-bottom: 12px; gap: 2px; }
.kinds button { border: 0; background: none; padding: 6px 16px; border-radius: 999px; font: inherit; cursor: pointer; color: var(--muted); }
.kinds button.on { background: var(--brand); color: #fff; }
.grid2 { display: grid; grid-template-columns: 1fr 1fr; gap: 0 12px; align-items: center; }
.notes { margin-top: 14px; }
.pfp { display: grid; grid-template-columns: repeat(auto-fill, minmax(190px, 1fr)); gap: 6px 12px; }
.pfp label { display: flex; align-items: center; gap: 6px; }
.pfp i { width: 10px; height: 10px; border-radius: 50%; flex: none; }
.pfp b { font-weight: 600; white-space: nowrap; }
.pfp input { flex: 1; min-width: 0; }
.notes h3 { margin: 0 0 4px; }
.tplpick { display: grid; gap: 8px; }
.ovbox { border: 1px solid var(--line); border-radius: 10px; margin-top: 8px; }
.ovhead { width: 100%; display: flex; align-items: center; gap: 8px; border: 0; background: none; padding: 8px 12px; font: inherit; cursor: pointer; text-align: start; color: var(--ink); }
.ovbody { padding: 0 12px 10px; display: grid; gap: 6px; }
.ovrow { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.ovrow .grow { min-width: 0; overflow-wrap: anywhere; }
.ovrow.off .grow { color: var(--muted); text-decoration: line-through; }
.ovp { width: 110px; }
.ovh { display: inline-flex; align-items: center; gap: 4px; font-size: 13px; white-space: nowrap; }
.tplrow { display: flex; align-items: center; gap: 6px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 12px; }
.tplrow.on { border-color: var(--brand); background: var(--brand-soft); }
.tplrow.lock { background: #faf6ef; border-style: dashed; }
.tplrow .grow { min-width: 0; }
.tplpick small { display: block; color: var(--muted); font-size: 12.5px; margin-top: 2px; overflow-wrap: anywhere; }
</style>
