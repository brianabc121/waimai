<script setup lang="ts">
// The item editor, shared by the merchant's menu page and the platform back
// office. `base` is the API prefix of the branch, for example
// /merchant/branches/3 or /admin/branches/3.
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, useId, watch } from 'vue'
import { ApiError, get, post, put } from '../api'
import { both, money, t, toMajor, toMinor } from '../i18n'
import { can, currentRole } from '../session'
import { featureOn } from '../features'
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
import { imeKey } from '../ime'

// services: the store sells services, so a new item may be one; kind: what a new item is.
const props = defineProps<{ item: Item | null; categoryId?: number; cats: { id: number; name: string }[]; stations: Station[]; cur: string; base: string; platforms?: BranchPlatform[]
  services?: boolean; kind?: 'goods' | 'service'; tabbed?: boolean }>()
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
const itemCode = computed(() => f.code.trim().toUpperCase())
const tabIds = ['basic', 'sales', 'options', 'operations'] as const
type EditorTab = typeof tabIds[number]
const activeTab = ref<EditorTab>('basic')
const editorId = useId()
const editorForm = ref<HTMLFormElement>()
const editorBody = ref<HTMLElement>()
const openGroups = reactive(new Set<GroupForm>())
const opener = props.tabbed ? document.activeElement : null
onMounted(() => {
  if (props.tabbed) editorForm.value?.querySelector<HTMLButtonElement>('[data-testid="item-tab-basic"]')?.focus({ preventScroll: true })
})
onBeforeUnmount(() => {
  if (opener instanceof HTMLElement && opener.isConnected) opener.focus({ preventScroll: true })
})

function showTab(tab: EditorTab) {
  if (!props.tabbed || activeTab.value === tab) return
  activeTab.value = tab
  if (editorBody.value) editorBody.value.scrollTop = 0
}

function tabKey(event: KeyboardEvent, index: number) {
  const rtl = getComputedStyle(event.currentTarget as HTMLElement).direction === 'rtl'
  let next = index
  switch (event.key) {
    case 'ArrowLeft': next += rtl ? 1 : -1; break
    case 'ArrowRight': next += rtl ? -1 : 1; break
    case 'Home': next = 0; break
    case 'End': next = tabIds.length - 1; break
    default: return
  }
  event.preventDefault()
  const tab = tabIds[(next + tabIds.length) % tabIds.length]
  showTab(tab)
  editorForm.value?.querySelector<HTMLButtonElement>(`[data-testid="item-tab-${tab}"]`)?.focus()
}

function keepFocus(event: KeyboardEvent) {
  if (!props.tabbed) return
  const focusable = Array.from(editorForm.value?.querySelectorAll<HTMLElement>('a[href], button, input, select, textarea, [tabindex]') ?? [])
    .filter(el => el.tabIndex >= 0 && !el.matches(':disabled') && el.getClientRects().length)
  const first = focusable[0], last = focusable[focusable.length - 1]
  const edge = event.shiftKey ? first : last
  if (event.target !== edge) return
  event.preventDefault()
  const next = event.shiftKey ? last : first
  next?.focus()
}

function addGroup() {
  const group = { name: '', name_en: '', min_select: 1, max_select: 1, options: [{ name: '', name_en: '', extra: 0, sold_out: false }] }
  f.groups.push(group)
  openGroups.add(group)
}

function setCover(index: number) {
  const photo = f.photos[index]
  if (!photo || photo === f.image_url) return
  if (f.image_url && !f.photos.includes(f.image_url)) f.photos.splice(index, 1, f.image_url)
  else f.photos.splice(index, 1)
  f.image_url = photo
}

function groupSummary(g: GroupForm) {
  const min = Number(g.min_select), max = Number(g.max_select)
  const range = min === max ? t('mx.editor.group_required', { n: min })
    : min ? t('mx.editor.group_range', { min, max }) : t('mx.editor.group_optional', { n: max })
  return `${range} · ${t('mx.editor.option_count', { n: g.options.length })}`
}
// the manuals on the good (docs/TRAINING_DESIGN.md §7.1): the store's own back
// office, for those who manage manuals
// what the item takes from stock (docs/INVENTORY_DESIGN.md §6.3): the store's own back office
const stockOn = computed(() => /^\/merchant\/branches\/\d+$/.test(props.base) && (can('menu.edit') || can('inventory.manage')))
const stockRef = ref<InstanceType<typeof ItemStock> | null>(null)
// 做法卡 goes with 培训手册, the station with 后厨分工 (docs/MERCHANT_FEATURES_DESIGN.md GJ15)
const trainingBid = computed(() => { const m = /^\/merchant\/branches\/(\d+)$/.exec(props.base); return m && can('training.manage') && featureOn('training') ? Number(m[1]) : 0 })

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
// What the form holds, to tell whether anything was changed since it opened
// (an override row nobody filled in is not a change).
const held = () => JSON.stringify([f, isService.value, svc.value, pp, Object.entries(ov).filter(([, v]) => v.price !== '' || v.hidden)])
const opened = held()
// Closing by accident (Esc, a click outside) asks first when something was
// changed; the form's own Cancel and × close as before (review 21f1e0c F04-1, F04-6).
function leave() {
  if (props.tabbed && busy.value) return
  if (held() !== opened && !confirm(t('tp.unsaved'))) return
  emit('close')
}
// Esc: not the one that ends an input method's word, nor one a box over the
// form (the picture cropper) already took.
function onEsc(e: KeyboardEvent) {
  if (!props.tabbed || imeKey(e) || e.defaultPrevented) return
  leave()
}
// A click outside closes only when it began outside: text selected by
// dragging and let go beyond the form's edge lands on the mask too.
let downOnMask = false
function maskDown(e: PointerEvent) { downOnMask = e.target === e.currentTarget }
function maskClick() { if (downOnMask) leave() }
const adding = ref(false)
function addTemplate(id: number) { if (f.template_ids.length < MAX_TEMPLATES && !f.template_ids.includes(id)) f.template_ids.push(id); adding.value = false }
function moveTemplate(i: number, d: number) {
  const j = i + d
  if (j < 0 || j >= f.template_ids.length) return
  const ids = f.template_ids; [ids[i], ids[j]] = [ids[j], ids[i]]
}

// The browser's constraint checks also cover fields in the other panes.
// Make the first invalid field visible before asking the browser to focus it.
function validDraft() {
  if (!props.tabbed) return true
  const invalid = editorForm.value?.querySelector<HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement>('input:invalid, select:invalid, textarea:invalid')
  if (!invalid) return true
  const tab = invalid.closest<HTMLElement>('[data-editor-pane]')?.dataset.editorPane
  if (tabIds.includes(tab as EditorTab)) showTab(tab as EditorTab)
  const group = invalid.closest<HTMLElement>('[data-editor-group]')?.dataset.editorGroup
  if (group !== undefined) openGroups.add(f.groups[Number(group)])
  const template = invalid.closest<HTMLElement>('[data-editor-template]')?.dataset.editorTemplate
  if (template !== undefined) ovOpen[Number(template)] = true
  void nextTick(() => {
    invalid.focus()
    invalid.reportValidity()
  })
  return false
}

async function save() {
  if (busy.value || !validDraft()) return
  const body = {
    category_id: f.category_id, code: itemCode.value, name: f.name, name_en: f.name_en, description: f.description, image_url: f.image_url, photos: f.photos, details: f.details,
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
    if (stockRef.value && !(await stockRef.value.save())) { showTab('operations'); emit('changed'); return }
    emit('saved')
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'CODE_TAKEN' ? t('vo.code_taken', { name: e.details?.name ?? '' })
      : e instanceof ApiError && e.code === 'TEMPLATE_TOO_FEW' ? t('ot.too_few', { title: e.details?.title ?? '' })
      : e instanceof ApiError && e.code === 'SERVICE_WORDS' ? t('bk.svc_words', { words: ((e.details?.words ?? []) as string[]).join('、') }) : hqErr(e, props.cur)
    if (e instanceof ApiError && e.code === 'CODE_TAKEN') {
      showTab('basic')
      await nextTick()
      editorForm.value?.querySelector<HTMLInputElement>('[data-testid="item-code"]')?.focus()
    } else if (e instanceof ApiError && e.code === 'TEMPLATE_TOO_FEW') showTab('options')
  } finally { busy.value = false }
}
</script>

<template>
  <div class="sheet-mask" @pointerdown="maskDown" @click.self="maskClick">
    <form ref="editorForm" class="sheet center" :class="{ 'item-editor': tabbed }" data-testid="item-form" :novalidate="tabbed"
      :role="tabbed ? 'dialog' : undefined" :aria-modal="tabbed || undefined" :aria-labelledby="`${editorId}-title`"
      @submit.prevent="save" @keydown.tab="keepFocus" @keydown.esc="onEsc">
      <div class="sheet-head row between">
        <div class="item-heading">
          <h2 :id="`${editorId}-title`">{{ f.id ? t(tabbed ? 'mx.editor.edit' : 'edit') : t('new_item') }}</h2>
          <div v-if="tabbed && (itemCode || f.name)" class="item-heading-product">
            <b v-if="itemCode" class="item-heading-code"><bdi>{{ itemCode }}</bdi></b>
            <span v-if="f.name" class="item-heading-name">{{ f.name }}</span>
          </div>
        </div>
        <div class="item-heading-actions">
          <LangsButton :base="base" :scope="f.id ? `item/${f.id}` : null" :name="f.name" />
          <button v-if="tabbed" type="button" class="item-editor-close" :aria-label="t('close')" :disabled="busy" @click="emit('close')">×</button>
        </div>
      </div>
      <div v-if="tabbed" class="item-editor-tabs" role="tablist" :aria-label="t('mx.editor.edit')">
        <button v-for="(tab, i) in tabIds" :id="`${editorId}-tab-${tab}`" :key="tab" type="button" role="tab"
          :data-testid="'item-tab-' + tab" :aria-selected="activeTab === tab" :aria-controls="`${editorId}-pane-${tab}`"
          :data-help="tab === 'sales' ? (activeTab !== 'sales' ? 'item-pub item-tab-sales' : undefined) : tab === 'options' ? 'item-tab-options' : tab === 'operations' ? 'item-tab-ops' : undefined"
          :tabindex="activeTab === tab ? 0 : -1" @click="showTab(tab)" @keydown="tabKey($event, i)">
          {{ t(tab === 'sales' && isService ? 'mx.editor.service' : 'mx.editor.' + tab) }}
        </button>
      </div>
      <div v-if="error && tabbed" class="banner bad item-editor-error" role="alert">{{ error }}</div>
      <div ref="editorBody" class="sheet-body">
        <div v-if="error && !tabbed" class="banner bad" style="margin-bottom:12px">{{ error }}</div>
        <section v-show="!tabbed || activeTab === 'basic'" :id="`${editorId}-pane-basic`" data-editor-pane="basic"
          :role="tabbed ? 'tabpanel' : undefined" :aria-labelledby="tabbed ? `${editorId}-tab-basic` : undefined">
          <div v-if="canBeService" class="kinds" role="radiogroup" data-testid="item-kind">
            <button type="button" role="radio" :aria-checked="!isService" :class="{ on: !isService }" data-testid="item-kind-goods" @click="isService = false">{{ t('bk.it.goods') }}</button>
            <button type="button" role="radio" :aria-checked="isService" :class="{ on: isService }" data-testid="item-kind-service" @click="isService = true">{{ t('bk.it.service') }}</button>
          </div>
          <div class="item-basic-layout">
            <div class="item-basic-text">
              <div class="grid2">
                <label class="field" data-help="item-name"><span>{{ t('lg.item_name') }}</span><input v-model="f.name" name="item_name" required /></label>
                <label class="field" data-help="item-cat"><span>{{ t('category') }}</span><select v-model="f.category_id">
                  <option v-for="c in cats" :key="c.id" :value="c.id">{{ c.name }}</option></select></label>
                <label class="field" data-help="item-price"><span>{{ t('price') }} ({{ cur }})</span><input type="number" min="0" step="0.01" v-model.number="f.price" required /></label>
                <label class="field"><span>{{ t('vo.code') }}</span><input data-help="item-code" v-model="f.code" maxlength="12" data-testid="item-code" :placeholder="t('vo.code_ph')" /></label>
              </div>
              <label class="field"><span>{{ t('description') }}</span><input v-model="f.description" /></label>
              <label class="field"><span>{{ t('im.details') }}</span>
                <textarea v-model="f.details" rows="4" maxlength="2000" :placeholder="t('im.details_ph')" data-testid="item-details"></textarea></label>
            </div>
            <div class="item-editor-media">
              <ImageUpload v-model="f.image_url" :base="base" :ratio="1" :width="800" :label="t(tabbed ? 'mx.editor.cover' : 'im.dish')" :hint="t('im.dish_hint')"
                :upload-only="tabbed" testid="item-image" data-help="item-image" />
              <PhotoList v-model="f.photos" data-help="item-photos" :base="base" :ratio="1" :width="800" :max="8" :label="t('im.more')" :hint="t('im.more_hint')"
                :manage="tabbed" :cover="f.image_url" testid="item-photos" @make-cover="setCover" />
            </div>
          </div>
        </section>

        <section v-show="!tabbed || activeTab === 'sales'" :id="`${editorId}-pane-sales`" class="item-sales" :class="{ 'item-sales-service': isService }" data-editor-pane="sales"
          :role="tabbed ? 'tabpanel' : undefined" :aria-labelledby="tabbed ? `${editorId}-tab-sales` : undefined">
          <section class="item-editor-card item-availability">
            <label class="check item-setting" data-help="item-pub">
              <input type="checkbox" :role="tabbed ? 'switch' : undefined" v-model="f.published" data-testid="item-published" />
              <span>{{ t('mx.f_on_sale') }}</span><span v-if="tabbed" class="item-switch" aria-hidden="true"></span>
            </label>
            <div data-help="item-channels" v-if="!isService" class="field item-channels" data-testid="item-channels">
              <h3 v-if="tabbed">{{ t('it.channels') }}</h3><span v-else>{{ t('it.channels') }}</span>
              <div class="chans">
                <label class="check"><input type="checkbox" v-model="f.dine_in_available" data-testid="item-dine-in" /><span>{{ t('dine_in') }}</span></label>
                <label class="check"><input type="checkbox" v-model="f.delivery_available" data-testid="item-delivery" /><span>{{ t('it.delivery') }}</span></label>
                <label class="check"><input type="checkbox" v-model="f.pickup_available" data-testid="item-pickup" /><span>{{ t('it.pickup') }}</span></label>
              </div>
              <div v-if="!f.dine_in_available && !f.delivery_available && !f.pickup_available" class="small item-channel-warning">{{ t('it.no_channel') }}</div>
            </div>
          </section>
          <ItemServiceFields v-if="isService" v-model="svc" class="item-editor-card" :base="base" :cur="cur" :price="f.price" />
          <section data-help="item-prep" v-else class="item-editor-card item-prep">
            <h3 v-if="tabbed">{{ t('kitchen') }}</h3>
            <label class="check item-setting">
              <input type="checkbox" :role="tabbed ? 'switch' : undefined" v-model="f.needs_prep" />
              <span>{{ t('needs_prep') }}</span><span v-if="tabbed" class="item-switch" aria-hidden="true"></span>
            </label>
            <label class="field" v-if="f.needs_prep && stations.length && featureOn('kitchen_plus')"><span>{{ t('station') }}</span>
              <select v-model="f.station_id">
                <option :value="null">{{ t('unassigned') }}</option>
                <option v-for="x in stations.filter(x => x.active || x.id === f.station_id)" :key="x.id" :value="x.id">{{ both(x.name, x.name_en) }}</option>
              </select>
            </label>
          </section>
          <section data-help="item-pf-price" v-if="platforms?.length" class="field item-editor-card item-platforms" data-testid="item-platform-prices">
            <h3 v-if="tabbed">{{ t('pf.price') }} <small class="muted">{{ cur }}</small></h3>
            <span v-else>{{ t('pf.price') }} ({{ cur }})</span>
            <div class="pfp">
              <label v-for="p in platforms" :key="p.id" :data-platform="p.prefix">
                <span class="item-platform-name"><i :style="{ background: p.color }"></i><b>{{ platformName(p) }}</b></span>
                <input v-model="pp[p.id]" type="number" min="0" step="0.01"
                  :placeholder="autoPrice(p.id) != null ? t('pf.auto') + ' ' + money(autoPrice(p.id)!, cur) : t('pf.auto')" />
              </label>
            </div>
            <p class="muted small">{{ t('pf.price_hint') }}</p>
          </section>
        </section>

        <section v-show="!tabbed || activeTab === 'options'" :id="`${editorId}-pane-options`" class="item-options" data-editor-pane="options"
          :role="tabbed ? 'tabpanel' : undefined" :aria-labelledby="tabbed ? `${editorId}-tab-options` : undefined">
          <section v-if="templates" class="notes item-editor-card item-option-templates" data-testid="item-templates">
            <h3>{{ t('ot.tab') }}</h3>
            <p class="muted small item-template-hint">{{ t('ot.form_hint') }}</p>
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
            <div class="row wrap item-template-actions">
              <select v-if="adding" class="grow" data-testid="item-tpl-pick" @change="addTemplate(Number(($event.target as HTMLSelectElement).value))">
                <option value="" selected disabled>{{ t('ot.add_tpl') }}</option>
                <option v-for="x in unused" :key="x.id" :value="x.id">{{ x.icon }} {{ x.name }} · {{ x.title }}</option>
              </select>
              <button data-help="item-tpl-add" v-else-if="unused.length && f.template_ids.length < MAX_TEMPLATES" type="button" class="btn small" data-testid="item-tpl-add" @click="adding = true">{{ t('ot.add_tpl') }}</button>
              <a href="#" class="small" @click.prevent="emit('manage-templates')">{{ t('ot.manage') }}</a>
            </div>
            <!-- only for this item: a choice's own price, or left off (T3) -->
            <div v-for="x in pricedOn" :key="x.id" class="ovbox" :data-editor-template="x.id" :data-testid="'item-ov-' + x.name">
              <button type="button" class="ovhead" :aria-expanded="!!ovOpen[x.id]" @click="ovOpen[x.id] = !ovOpen[x.id]">
                <span class="grow">{{ t('ot.ov') }} · {{ x.name }}</span>
                <span v-if="changedIn(x)" class="tag">{{ t('ot.ov_custom') }} {{ changedIn(x) }}</span><span aria-hidden="true">{{ ovOpen[x.id] ? '▴' : '▾' }}</span></button>
              <div v-if="tabbed || ovOpen[x.id]" v-show="ovOpen[x.id]" class="ovbody">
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

          <section class="notes item-editor-card item-option-groups">
            <div class="row between item-group-title">
              <h3>{{ t('option_groups') }}</h3>
              <button data-help="item-group-add" type="button" class="btn small" data-testid="item-group-add" @click="addGroup">+ {{ t('add_group') }}</button>
            </div>
            <div v-for="(g, gi) in f.groups" :key="gi" class="item-spec-group" :data-editor-group="gi">
              <button v-if="tabbed" type="button" class="item-spec-toggle" :aria-expanded="openGroups.has(g)"
                :aria-controls="`${editorId}-group-${gi}`" @click="openGroups.has(g) ? openGroups.delete(g) : openGroups.add(g)">
                <b>{{ g.name || t('lg.name') }}</b>
                <span class="muted small">{{ groupSummary(g) }}</span>
                <span class="item-editor-caret" aria-hidden="true"></span>
              </button>
              <div v-show="!tabbed || openGroups.has(g)" :id="`${editorId}-group-${gi}`" class="item-spec-edit stack">
                <div class="item-spec-fields" :class="{ grid2: !tabbed }">
                  <label class="field item-group-name"><span>{{ t('lg.name') }}</span><input v-model="g.name" required /></label>
                  <label class="field"><span>{{ t('min_sel') }}</span><input type="number" min="0" v-model.number="g.min_select" /></label>
                  <label class="field"><span>{{ t('max_sel') }}</span><input type="number" min="1" v-model.number="g.max_select" /></label>
                </div>
                <div v-if="tabbed && g.options.length" class="item-spec-option item-spec-columns" aria-hidden="true">
                  <span>{{ t('lg.name') }}</span><span>{{ t('extra') }} ({{ cur }})</span>
                </div>
                <div v-for="(o, oi) in g.options" :key="oi" class="item-spec-option">
                  <input v-model="o.name" :placeholder="t('lg.name')" :aria-label="t('lg.name')" required />
                  <input type="number" min="0" step="0.01" v-model.number="o.extra" :placeholder="t('extra')" :aria-label="t('extra')" />
                  <button type="button" class="btn small danger" :aria-label="t('delete')" @click="g.options.splice(oi, 1)">×</button>
                </div>
                <div class="row between wrap item-spec-actions">
                  <button type="button" class="btn small" @click="g.options.push({ name: '', name_en: '', extra: 0, sold_out: false })">+ {{ t('add_option') }}</button>
                  <button type="button" class="btn small danger" @click="openGroups.delete(g); f.groups.splice(gi, 1)">{{ t('delete') }}</button>
                </div>
              </div>
            </div>
          </section>
        </section>

        <section v-show="!tabbed || activeTab === 'operations'" :id="`${editorId}-pane-operations`" class="item-operations" data-editor-pane="operations"
          :role="tabbed ? 'tabpanel' : undefined" :aria-labelledby="tabbed ? `${editorId}-tab-operations` : undefined">
          <ItemStock v-if="stockOn && f.id" ref="stockRef" class="item-editor-card item-stock-card" :base="base" :item-id="f.id" :cur="cur" :service="isService" />
          <section v-else-if="stockOn" class="notes item-editor-card" data-testid="item-stock"><h3>{{ t(isService ? 'kc.us.svc_title' : 'kc.us.title') }}</h3>
            <div class="muted small">{{ t('kc.us.save_first') }}</div></section>
          <ItemTraining v-if="trainingBid && f.id" class="item-editor-card" :bid="trainingBid" :item-id="f.id" />
          <section v-else-if="trainingBid" class="notes item-editor-card" data-testid="item-training">
            <h3>{{ t('trn.it.title') }}</h3><div class="muted small">{{ t('trn.it.save_first') }}</div></section>
          <p v-if="tabbed && !stockOn && !trainingBid" class="muted item-editor-card">{{ t('mx.editor.empty_operations') }}</p>
        </section>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn" :class="{ grow: !tabbed }" :disabled="tabbed && busy" @click="emit('close')">{{ t('cancel') }}</button>
        <button data-help="item-save" type="submit" class="btn primary" :class="{ grow: !tabbed }" :disabled="busy">{{ t('save') }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
:global(html:has(.item-editor)) { overflow: hidden; }
.sheet.item-editor {
  --editor-rule: #e8dcca;
  --editor-bg: #fffcf7;
  width: min(960px, calc(100% - 32px));
  height: min(820px, calc(100dvh - 48px));
  max-width: none;
  max-height: none;
  background: var(--editor-bg);
  border-radius: 16px;
  color: var(--ink);
  overflow: hidden;
  box-shadow: 0 20px 58px #2519134d;
}
.item-editor .sheet-head { padding: 18px 22px; gap: 10px; border-color: var(--editor-rule); flex: none; }
.item-heading, .item-heading-actions { display: flex; align-items: center; gap: 12px; }
.item-heading { min-width: 0; }
.item-heading-actions { flex: none; }
.item-editor .sheet-head h2 { margin: 0; font-size: 22px; white-space: nowrap; }
.item-heading-product { min-width: 0; display: flex; align-items: center; gap: 8px; padding-inline-start: 12px; border-inline-start: 1px solid var(--editor-rule); }
.item-heading-code { padding: 2px 6px; border-radius: 4px; background: #f6e6dc; color: var(--brand); font-size: 12px; }
.item-heading-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.item-editor-close { border: 0; background: none; border-radius: 6px; width: 36px; height: 36px; font-size: 26px; line-height: 1; cursor: pointer; }
.item-editor-close:hover:not(:disabled) { background: #f3e8dc; }
.item-editor-tabs { display: flex; gap: 10px; overflow-x: auto; padding-inline: 18px; border-bottom: 1px solid var(--editor-rule); flex: none; }
.item-editor-tabs button {
  border: 0; border-bottom: 3px solid transparent; background: transparent; padding: 11px 12px 9px;
  color: var(--muted); font-weight: 650; white-space: nowrap; cursor: pointer;
}
.item-editor-tabs button[aria-selected="true"] { color: var(--brand); border-bottom-color: var(--brand); }
.item-editor-tabs button:focus-visible { outline-offset: -4px; }
.item-editor .sheet-body { flex: 1; min-height: 0; padding: 22px; overscroll-behavior: contain; scrollbar-width: thin; }
.item-editor-error { flex: none; margin: 10px 22px 0; }
.item-editor .sheet-foot { flex: none; justify-content: flex-end; gap: 10px; padding-inline: 22px; border-color: var(--editor-rule); }
.item-editor .sheet-foot .btn { min-width: 96px; font-weight: 650; }
.item-editor .item-basic-layout { display: grid; grid-template-columns: minmax(0, 1.5fr) minmax(0, 1fr); gap: 24px; }
.item-editor .item-basic-text { padding-block-start: 4px; }
.item-editor .item-basic-text :is(input, select, textarea) { width: 100%; min-width: 0; }
.item-editor .item-basic-text .grid2 { column-gap: 16px; align-items: start; }
.item-editor .item-basic-text textarea { min-height: 125px; resize: vertical; }
.item-editor .item-editor-media { min-width: 0; border-inline-start: 1px solid var(--editor-rule); padding-inline-start: 22px; }
.item-editor .item-editor-media :deep(.field > span) { font-weight: 650; }
.item-editor .item-editor-media :deep(.field > span .small) { font-weight: 400; }
.item-editor .item-editor-media :deep(.imgfield .line) { display: grid; gap: 10px; }
.item-editor .item-editor-media :deep(.imgfield .pic) { width: min(100%, 260px); height: auto; margin-inline: auto; border-color: var(--editor-rule); }
.item-editor .item-editor-media :deep(.imgfield .side > .row) { justify-content: center; }
.item-editor .item-editor-media :deep(.photos .tiles) { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); }
.item-editor .item-editor-media :deep(.photos .tile) { width: 100%; }
.item-editor :is(.item-sales, .item-options, .item-operations) { display: grid; gap: 16px; }
.item-editor .item-editor-card { margin: 0; border: 1px solid var(--editor-rule); border-radius: 12px; padding: 18px; background: #fffdf9; min-width: 0; }
.item-editor .item-editor-card > .field { margin-block-end: 0; }
.item-editor .item-editor-card h3 { font-size: 16px; }
.item-editor .item-sales { grid-template-columns: repeat(2, minmax(0, 1fr)); }
.item-editor .item-sales-service { grid-template-columns: minmax(0, 1fr); }
.item-editor .item-sales h3 { margin: 0 0 10px; }
.item-editor .item-availability, .item-editor .item-prep { display: grid; align-content: start; gap: 12px; }
.item-editor .item-prep h3 { margin: 0; }
.item-editor .item-availability .item-channels { padding-block-start: 12px; border-block-start: 1px solid var(--editor-rule); }
.item-editor .item-setting {
  position: relative; justify-content: space-between; gap: 12px; margin: 0; min-height: 48px; padding: 10px 12px;
  border: 1px solid var(--editor-rule); border-radius: 9px; background: #f9f4eb; cursor: pointer; font-weight: 650;
}
.item-editor .item-setting input { position: absolute; inset-inline-end: 12px; width: 38px; height: 24px; margin: 0; opacity: 0; cursor: inherit; }
.item-switch { position: relative; width: 38px; height: 22px; flex: none; border-radius: 12px; background: #8c8073; pointer-events: none; }
.item-switch::before { content: ''; position: absolute; inset-block-start: 3px; inset-inline-start: 3px; width: 16px; height: 16px; border-radius: 50%; background: #fff; }
.item-setting input:checked ~ .item-switch { background: var(--brand); }
.item-setting input:checked ~ .item-switch::before { inset-inline-start: 19px; }
.item-setting input:focus-visible ~ .item-switch { outline: 2px solid var(--brand); outline-offset: 3px; }
.item-editor .chans { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 108px), 1fr)); gap: 6px; }
.item-editor .chans .check {
  min-width: 0; min-height: 42px; margin: 0; padding: 7px 9px; border: 1px solid var(--editor-rule); border-radius: 8px;
  background: #fff; cursor: pointer; font-size: 13px;
}
.item-editor .chans .check:has(input:checked) { border-color: #e1bcb0; background: #fbf0ea; color: var(--brand-dark); }
.item-channel-warning { color: var(--warn); }
.item-editor .item-channel-warning { margin-top: 8px; }
.item-editor .item-platforms { grid-column: 1 / -1; }
.item-editor .item-platforms h3 small { font-size: 12px; font-weight: 550; }
.item-editor .pfp { gap: 8px; grid-template-columns: repeat(auto-fit, minmax(min(100%, 190px), 1fr)); }
.item-editor .pfp label { display: grid; gap: 6px; padding: 10px; background: #f9f4eb; border: 1px solid var(--editor-rule); border-radius: 8px; }
.item-editor .pfp b { white-space: normal; }
.item-editor .item-platforms p { margin-top: 8px; }

.item-editor .item-options { grid-template-columns: minmax(0, 2fr) minmax(0, 3fr); align-items: start; }
.item-editor .item-option-groups:only-child { grid-column: 1 / -1; }
.item-template-hint { margin-bottom: 8px; }
.item-template-actions { margin-top: 8px; }
.item-editor .tplrow { padding: 9px; }
.item-editor .tplrow.on { background: #f9f4eb; border-color: var(--editor-rule); }
.item-editor .tplrow .btn { flex: none; width: 30px; min-height: 30px; padding: 0; }
.item-editor .item-template-actions { padding-block-start: 10px; }
.item-editor .item-template-actions > select { flex-basis: 170px; }
.item-editor .ovhead { min-height: 42px; }
.item-editor .ovhead[aria-expanded="true"] { border-block-end: 1px solid var(--editor-rule); background: #f9f4eb; }
.item-editor .ovbody { padding-top: 10px; }
.item-editor .ovrow { padding: 8px 0; border-block-end: 1px solid var(--editor-rule); }
.item-editor .ovrow .grow { flex-basis: 100%; }
.item-editor .ovh { white-space: normal; }
.item-group-title { gap: 8px; flex-wrap: wrap; }
.item-group-title h3 { margin: 0; }
.item-editor .item-group-title > .btn { color: var(--brand-dark); border-color: #e1bcb0; background: #fbf0ea; }
.item-spec-group { margin-top: 8px; border: 1px solid var(--line); border-radius: 8px; background: #fffdf9; }
.item-spec-toggle {
  display: grid; grid-template-columns: minmax(0, 1fr) auto auto; align-items: center; gap: 8px;
  width: 100%; border: 0; border-radius: 8px; background: transparent; padding: 10px 12px; text-align: start; cursor: pointer;
}
.item-spec-toggle b { overflow-wrap: anywhere; }
.item-spec-toggle:hover, .item-spec-toggle[aria-expanded="true"] { background: #f7efe3; }
.item-spec-toggle[aria-expanded="true"] { border-end-start-radius: 0; border-end-end-radius: 0; border-block-end: 1px solid var(--editor-rule); }
.item-editor-caret { width: 7px; height: 7px; border-inline-end: 1.5px solid; border-block-end: 1.5px solid; transform: translateY(-2px) rotate(45deg); margin-inline: 4px; }
.item-spec-toggle[aria-expanded="true"] .item-editor-caret { transform: translateY(2px) rotate(225deg); }
.item-spec-edit { padding: 10px 12px 12px; }
.item-group-name { grid-column: 1 / -1; }
.item-spec-option { display: grid; grid-template-columns: minmax(0, 1fr) minmax(64px, 96px) auto; align-items: center; gap: 8px; }
.item-spec-option input { min-width: 0; width: 100%; }
.item-editor .item-spec-edit { display: grid; gap: 8px; padding: 12px; }
.item-editor .item-spec-edit > * { margin-top: 0; }
.item-editor .item-spec-fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
.item-editor .item-spec-fields .field { margin: 0; }
.item-editor .item-spec-option { grid-template-columns: minmax(0, 1fr) minmax(78px, 108px) 34px; }
.item-editor .item-spec-columns { color: var(--muted); font-size: 12px; margin-top: 4px; }
.item-editor .item-spec-actions { margin-top: 4px; padding-top: 10px; border-block-start: 1px solid var(--editor-rule); }

.item-editor .item-stock-card { gap: 10px; }
.item-editor .item-stock-card :deep(.kinds) {
  display: grid; grid-auto-flow: column; grid-auto-columns: 1fr; justify-self: stretch; gap: 5px;
  padding: 4px; border-radius: 10px; background: #f9f4eb;
}
.item-editor .item-stock-card :deep(.kinds button) { min-width: 0; min-height: 38px; padding: 6px 8px; border-radius: 7px; font-weight: 650; overflow-wrap: anywhere; }
.item-editor .item-stock-card :deep(.stock-recipe-off) { padding: 8px 10px; border-radius: 7px; background: #f9f4eb; }
.item-editor .item-stock-card :deep(.stock-count-fields) { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); align-items: start; gap: 10px; }
.item-editor .item-stock-card :deep(.field) { margin: 0; min-width: 0; }
.item-editor .item-stock-card :deep(.rrow) { padding: 8px; background: #f9f4eb; border: 1px solid var(--editor-rule); border-radius: 8px; }
.item-editor .item-stock-card :deep(.recipe > button) { justify-self: start; }
.item-editor .item-operations :deep(.itr-count) { flex: none; padding: 3px 9px; border-radius: 999px; background: #f3ebdf; font-variant-numeric: tabular-nums; }
.item-editor .item-operations :deep(.itr-hint) { margin-block: 6px 10px; }
.item-editor .item-operations :deep(.itr-row) { flex-wrap: wrap; padding: 10px 12px; }
.item-editor .item-operations :deep(.itr-row .grow) { flex-basis: 55%; }
.item-editor .item-operations :deep(.itr-actions) { padding-top: 10px; border-block-start: 1px solid var(--editor-rule); }
@media (max-width: 840px) {
  .item-editor :is(.item-sales, .item-options) { grid-template-columns: minmax(0, 1fr); }
}
@media (max-width: 700px) {
  .sheet.center.item-editor { width: 100%; height: 100dvh; margin: 0; border-radius: 0; }
  .item-editor .sheet-head, .item-editor .sheet-body { padding: 14px; }
  .item-editor .sheet-head h2 { font-size: 18px; }
  .item-heading { flex-wrap: wrap; gap: 2px; }
  .item-heading-product { border: 0; padding: 0; flex-basis: 100%; font-size: 12px; }
  .item-heading-actions { gap: 4px; }
  .item-editor-tabs { padding-inline: 8px; gap: 2px; }
  .item-editor-tabs button { font-size: 13px; padding-inline: 10px; }
  .item-editor .sheet-foot { padding-inline: 14px; }
  .item-editor .sheet-foot .btn { flex: 1; }
  .item-editor .item-basic-layout { grid-template-columns: minmax(0, 1fr); gap: 12px; }
  .item-editor .item-basic-text .grid2 { grid-template-columns: minmax(0, 1fr); }
  .item-editor .item-editor-media { border-inline-start: 0; border-block-start: 1px solid var(--editor-rule); padding: 12px 0 0; }
  .item-editor .item-editor-card { padding: 12px; }
  .item-editor :is(.item-sales, .item-options, .item-operations) { gap: 12px; }
  .item-spec-toggle { grid-template-columns: minmax(0, 1fr) auto; }
  .item-spec-toggle .small { grid-column: 1; }
  .item-spec-toggle .item-editor-caret { grid-column: 2; grid-row: 1 / span 2; }
  .item-editor .item-operations :deep(.itr-row .grow) { flex-basis: 100%; }
}
.chans { display: flex; flex-wrap: wrap; gap: 4px 20px; }
.kinds { display: inline-flex; border: 1px solid var(--line); border-radius: 999px; padding: 3px; margin-bottom: 12px; gap: 2px; }
.kinds button { border: 0; background: none; padding: 6px 16px; border-radius: 999px; font: inherit; cursor: pointer; color: var(--muted); }
.kinds button.on { background: var(--brand); color: #fff; }
.grid2 { display: grid; grid-template-columns: 1fr 1fr; gap: 0 12px; align-items: center; }
.notes { margin-top: 14px; }
.pfp { display: grid; grid-template-columns: repeat(auto-fill, minmax(190px, 1fr)); gap: 6px 12px; }
.pfp label { display: flex; align-items: center; gap: 6px; }
.item-platform-name { display: inline-flex; gap: 6px; align-items: center; }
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
