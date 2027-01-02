<script setup lang="ts">
import { storeURL } from '../site'
import '../addon'
import '../progress'
import { computed, defineAsyncComponent, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import ZoneTag from './ZoneTag.vue'
import '../officeStrings'
import { ApiError, get, once, patch, post, put } from '../api'
import { both, extend, money, pick, t, toMajor, toMinor } from '../i18n'
import { stayAt } from '../stayAt'
import { can, currentRole, isOwner, reloadUser, session, storeCountry } from '../session'
import { isPhoneCheck, phoneApiText } from '../phoneMsg'
import PhoneInput from './PhoneInput.vue'
import { GOODS_MODES, SERVICE_MODES } from '../orderKind'
import { CONTACT_FIELDS } from '../addresses'
import type { Branch, Station, Zone } from '../types'
import LangsButton from './LangsButton.vue'
import LangsCard from './LangsCard.vue'
import './langsStrings'
import PaySettingsCard from './checkout/PaySettingsCard.vue'
import PayCodesCard from './runs/PayCodesCard.vue'
import OrderNumberingCard from './OrderNumberingCard.vue'
import WorkShiftsCard from './WorkShiftsCard.vue'
import '../workShifts'
import PlatformsCard from './PlatformsCard.vue'
import StoreFactsCard from './StoreFactsCard.vue'
import StorePicturesCard from './StorePicturesCard.vue'
import { fmtSetting } from '../hqSettings'
import { featureLink, featureOff, featureOn } from '../features'
import { storeShows } from '../help/reach'
import '../stickers'
import type { SettingKey, SettingValue, StoreHQSettings } from '../hqSettings'
const MyAccountCard = defineAsyncComponent(() => import('./MyAccountCard.vue'))

const bid = session.branchId!
const branch = ref<Branch | null>(null)
const zones = ref<Zone[]>([])
const stations = ref<Station[]>([])
const error = ref('')
const saved = ref(false)
const texts = ref<InstanceType<typeof LangsCard> | null>(null)

const s = reactive({ name: '', name_en: '', address: '', phone: '', phone_ext: '', tax: 12, tax_inclusive: true, service: 0, packaging: 0,
  min_order: 0, accept_timeout_minutes: 10, addon_confirm_minutes: 5, cook_target_minutes: 15, delivery_enabled: true, pickup_enabled: true, paused: false, open_time: '00:00', close_time: '00:00', notify_sms: true, prep_minutes: 30,
  kitchen_slow_minutes: 15, detour_percent: 30, detour_km: 1, notice: '', intro: '', contact_fields: [] as string[] })
const st = reactive({ id: 0, name: '', name_en: '', active: true })

// what the head office hands this store (docs/CHAIN_DESIGN.md §13): a
// locked setting is shown and not changed here; a suggestion the store has
// changed shows what the head office suggests
const hqs = ref<StoreHQSettings | null>(null)
const locked = (k: SettingKey) => !!hqs.value?.locks[k]
function formVal(k: SettingKey): SettingValue {
  switch (k) {
    case 'tax': return { rate_bp: Math.round(s.tax * 100), inclusive: s.tax_inclusive }
    case 'service': return { rate_bp: Math.round(s.service * 100) }
    case 'packaging': return { amount: toMinor(s.packaging) }
    case 'min_order': return { amount: toMinor(s.min_order) }
    case 'accept': return { minutes: s.accept_timeout_minutes }
    case 'addon': return { minutes: s.addon_confirm_minutes }
    case 'prep': return { minutes: s.prep_minutes }
    case 'cook_target': return { minutes: s.cook_target_minutes }
    case 'kitchen_slow': return { minutes: s.kitchen_slow_minutes }
    case 'hours': return { open: s.open_time, close: s.close_time }
    default: return {}
  }
}
function hqMark(k: SettingKey): string {
  if (locked(k)) return t('ls.st.locked')
  const v = hqs.value?.suggested[k]
  if (!v || !branch.value) return ''
  const cur = branch.value.currency
  return fmtSetting(k, v, cur) === fmtSetting(k, formVal(k), cur) ? '' : t('ls.st.suggested', { v: fmtSetting(k, v, cur) })
}

// ---- how the store shows in the marketplace ----
interface Listing { listed: boolean; hidden: boolean; tagline: string; category_ids: number[]
  categories: { id: number; name: string; name_en: string; icon: string }[]; has_location: boolean; has_zones: boolean; has_logo: boolean; has_cover: boolean
  // opened: a store getting ready is not listed; goods of goods_needed on
  // sale for a store that signed up itself; new: its card says "new"
  opened?: boolean; goods?: number; goods_needed?: number; new?: boolean }
const listing = ref<Listing | null>(null)
const ml = reactive({ listed: true, tagline: '', category_ids: [] as number[] })
const mallSaved = ref(false), mallError = ref('')
// The pictures card saved: the marketplace card's "no logo / no cover" goes
// by what is kept now, not by what was read when the page opened (review
// 21f1e0c F04-10).
function picturesSaved(p: { logo_url: string; cover_url: string }) {
  if (branch.value) Object.assign(branch.value, p)
  if (listing.value) Object.assign(listing.value, { has_logo: !!p.logo_url, has_cover: !!p.cover_url })
}
function setListing(l: Listing) { listing.value = l; Object.assign(ml, { listed: l.listed, tagline: l.tagline, category_ids: [...l.category_ids] }) }
function toggleCat(id: number) {
  if (ml.category_ids.includes(id)) ml.category_ids = ml.category_ids.filter(x => x !== id)
  else if (ml.category_ids.length < 2) ml.category_ids = [...ml.category_ids, id]
}
async function saveListing() {
  mallError.value = ''; mallSaved.value = false
  try { setListing(await put(`/merchant/branches/${bid}/mall`, ml)); mallSaved.value = true } catch (e) { mallError.value = (e as Error).message }
}
extend({
  // 店铺链接's QR code and the rest of the page of the link (docs/MERCHANT_FEATURES_DESIGN.md GJ24)
  'set.link_qr': ['二维码', 'QR code'],
  // 员工 off: one's own account is here (§22.5)
  'set.mine': ['我的账号', 'My account'], 'set.mine_pw': ['改密码', 'Change password'],
  'set.mine_hint': ['“员工”没有打开，你自己的姓名、手机号、登录账号和密码在这里改。', 'Staff is off, so change your own name, number, username and password here.'],
  'mls.title': ['商城展示', 'Marketplace'], 'mls.hint': ['顾客在商城首页按自己的位置看到能送到的店。这里决定你的店在不在里面、显示什么。', 'Customers see the stores that deliver to them on the marketplace home page. Decide here whether yours is there and what it says.'],
  'mls.online_off': ['顾客不能在网上下单，所以商城不列本店。要列出来，先打开：', 'Customers cannot order online, so the marketplace does not list your store. To be listed, turn on:'],
  'mls.listed': ['在商城里展示', 'Show in the marketplace'], 'mls.listed_hint': ['关掉以后，顾客仍然可以用店铺链接直接下单', 'When off, customers can still order through the store link'],
  'mls.cats': ['店铺分类（最多选 2 个）', 'Categories (up to 2)'], 'mls.tagline': ['一句话介绍', 'Tagline'], 'mls.tagline_ph': ['例如：现煮牛肉面，每天现熬汤头', 'For example: beef noodles, broth made daily'],
  'mls.hidden': ['平台已把这家店从商城下架。有疑问请联系平台。', 'The platform has taken this store off the marketplace. Contact the platform if you have questions.'],
  'mls.no_location': ['还没有设置店铺位置，商城里不会出现。', 'The store has no location yet, so it does not appear.'],
  'mls.no_zones': ['还没有画配送范围，商城里只会出现在“可自取”里。', 'No delivery area is drawn yet, so the store only shows under pickup.'],
  'mls.no_logo': ['还没有店铺头像，建议上传。', 'There is no store logo yet. Uploading one is recommended.'],
  'mls.no_cover': ['还没有封面图，电脑和 iPad 上的店铺卡会是空的。', 'There is no cover picture, so the card is empty on a computer or tablet.'],
  'mls.fix_map': ['去配送地图', 'Delivery map'], 'mls.fix_tpl': ['去上传', 'Upload them'], 'mls.preview': ['看看商城', 'Open the marketplace'],
  'mls.not_open': ['店铺还在筹备中，开始营业以后才会出现在商城里。', 'The store is still getting ready. It appears in the marketplace once it opens.'],
  'mls.fix_open': ['去开店引导', 'Opening guide'],
  'mls.few_goods': ['上架商品不到 {need} 件（现在 {n} 件），商城里不会出现。', 'Fewer than {need} items are on sale (now {n}), so the store does not appear.'],
  'mls.fix_goods': ['去商品管理', 'Items'],
  'mls.new_tag': ['新店期内，商城里的店铺卡会带“新店”标签。', 'While the store is new, its marketplace card says "New".'],
})

async function load() {
  if (!listing.value && can('mall')) void get(`/merchant/branches/${bid}/mall`).then(setListing).catch(() => null)
  void once<StoreHQSettings>(`/merchant/branches/${bid}/hq-settings`).then(x => { hqs.value = x }).catch(() => null)
  const m = await get(`/merchant/branches/${bid}/setup`)
  const b: Branch = m.branch
  branch.value = b; zones.value = m.zones; stations.value = m.stations
  modes.value = b.service_modes?.length ? [...b.service_modes] : ['delivery', 'pickup']
  Object.assign(s, { name: b.name, name_en: b.name_en, address: b.address, phone: b.phone, phone_ext: b.phone_ext ?? '', tax: b.tax_rate_bp / 100,
    tax_inclusive: b.tax_inclusive, service: b.service_charge_bp / 100, packaging: toMajor(b.packaging_fee), min_order: toMajor(b.min_order_amount),
    accept_timeout_minutes: b.accept_timeout_minutes, addon_confirm_minutes: b.addon_confirm_minutes ?? 5, cook_target_minutes: b.cook_target_minutes ?? 15, delivery_enabled: b.delivery_enabled, pickup_enabled: b.pickup_enabled,
    paused: b.paused, open_time: b.open_time, close_time: b.close_time, notify_sms: b.notify_sms,
    prep_minutes: b.prep_minutes,
    kitchen_slow_minutes: b.kitchen_slow_minutes, detour_percent: b.detour_percent, detour_km: b.detour_meters / 1000,
    notice: b.notice, intro: b.intro, contact_fields: [...(b.contact_fields ?? [])] })
}
// a link to a part of the page (#set-pictures): there once it is drawn
const route = useRoute()
async function toPart() {
  if (/^#set-[a-z]+$/.test(route.hash)) { await nextTick(); stayAt(document.querySelector(route.hash)) }
}
onMounted(async () => { await load(); await toPart() })
// and one followed while the page is open (店铺资料 in the menu, review 1184f67 F33-13)
watch(() => route.hash, toPart)

// the store's number, checked as the server does (PhoneInput)
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null)
async function run(fn: () => Promise<unknown>) {
  error.value = ''; saved.value = false
  try { await fn(); await load(); saved.value = true; return true } catch (e) {
    if (e instanceof ApiError && isPhoneCheck(e.code)) { phoneBox.value?.showError(e.code, e.details); error.value = phoneApiText(e, 'business', storeCountry()); return false }
    error.value = e instanceof ApiError && e.code === 'HQ_SETTING' ? t('ls.e.HQ_SETTING') : (e as Error).message
    return false
  }
}

function saveSettings() {
  if (phoneBox.value && !phoneBox.value.check()) return
  return run(() => put(`/merchant/branches/${bid}/settings`, {
  name: s.name, name_en: s.name_en, address: s.address, phone: s.phone, phone_ext: s.phone_ext, tax_rate_bp: Math.round(s.tax * 100), tax_inclusive: s.tax_inclusive,
  service_charge_bp: Math.round(s.service * 100), packaging_fee: toMinor(s.packaging), min_order_amount: toMinor(s.min_order),
  accept_timeout_minutes: s.accept_timeout_minutes, addon_confirm_minutes: s.addon_confirm_minutes, cook_target_minutes: s.cook_target_minutes, delivery_enabled: s.delivery_enabled, pickup_enabled: s.pickup_enabled,
  paused: s.paused, open_time: s.open_time, close_time: s.close_time, notify_sms: s.notify_sms,
  prep_minutes: s.prep_minutes,
  kitchen_slow_minutes: s.kitchen_slow_minutes, detour_percent: s.detour_percent, detour_meters: Math.round(s.detour_km * 1000),
  notice: s.notice, intro: s.intro, contact_fields: s.contact_fields })).then(ok => {
    // the other languages follow a few seconds after the save
    if (ok) void texts.value?.load()
    return ok
  })
}

function editStation(x: Station | null) {
  Object.assign(st, x ? { id: x.id, name: x.name, name_en: x.name_en, active: x.active } : { id: 0, name: '', name_en: '', active: true })
}
// a station saved reads the stations again, not the whole page: settings
// written above and not saved yet stay (review 5b80f72 F04-10)
async function saveStation() {
  const body = { name: st.name, name_en: st.name_en, active: st.active, sort: st.id ? stations.value.find(x => x.id === st.id)?.sort ?? 0 : stations.value.length }
  error.value = ''; saved.value = false
  try {
    await (st.id ? put(`/merchant/branches/${bid}/stations/${st.id}`, body) : post(`/merchant/branches/${bid}/stations`, body))
    stations.value = (await get<{ stations: Station[] }>(`/merchant/branches/${bid}/stations`)).stations
    editStation(null)
  } catch (e) { error.value = (e as Error).message }
}

// the store's own page (docs/ORDER_TYPES_DESIGN.md §5)
const link = () => branch.value ? storeURL(branch.value) : ''
const copied = ref(false)
async function copyLink() { try { await navigator.clipboard.writeText(link()); copied.value = true } catch { /* the link is shown anyway */ } }
// the sections in the rail; a click scrolls to one
// How the store sells, goods and services (docs/ORDER_KIND_DESIGN.md §9): the
// owner ticks them; the side menu follows. A merchant that only hires opens
// ordering from its own bar instead.
const modes = ref<string[]>([]), modesBusy = ref(false), modesSaved = ref(false)
const showModes = computed(() => isOwner() && !currentRole()?.hire_only && !currentRole()?.homes_only)
function toggleMode(m: string) { modesSaved.value = false; modes.value = modes.value.includes(m) ? modes.value.filter(x => x !== m) : [...modes.value, m] }
async function saveModes() {
  modesBusy.value = true; error.value = ''
  try {
    modes.value = (await put<{ modes: string[] }>(`/merchant/branches/${bid}/modes`, { modes: modes.value })).modes
    await reloadUser(); modesSaved.value = true
  } catch (e) { error.value = (e as Error).message }
  modesBusy.value = false
}
const sections = computed(() => [
  { id: 'set-link', label: t('share_link'), on: true },
  { id: 'set-modes', label: t('ok.modes'), on: showModes.value },
  { id: 'set-store', label: t('store_settings'), on: can('settings') },
  { id: 'set-pictures', label: t('spic.title'), on: can('settings') || can('store.design') },
  { id: 'set-pay', label: t('ox.set.pay'), on: can('settings') },
  { id: 'set-paycodes', label: t('gr.pk.title'), on: can('settings') },
  { id: 'set-facts', label: t('sfc.title'), on: can('settings') },
  { id: 'set-numbers', label: t('ot.set.title'), on: can('settings') },
  { id: 'set-shifts', label: t('ws.title'), on: can('settings') && featureOn('work_shifts') },
  { id: 'set-platforms', label: t('pf.set.title'), on: can('settings') && featureOn('platform') },
  { id: 'set-texts', label: t('lg.set.title'), on: can('menu.translate') },
  { id: 'set-mall', label: t('mls.title'), on: !!listing.value && can('mall') },
  { id: 'set-zones', label: t('zones'), on: can('delivery.map') },
  { id: 'set-stations', label: t('stations'), on: can('settings') && featureOn('kitchen_plus') },
  { id: 'set-staff', label: t(featureOff('staff') ? 'set.mine' : 'staff'), on: can('staff.view') },
  { id: 'set-member', label: t('mbr.nav'), on: storeShows('/merchant/membership') },
].filter(x => x.on))
const at = ref('set-link')
function jump(id: string) { at.value = id; document.getElementById(id)?.scrollIntoView({ behavior: 'smooth', block: 'start' }) }
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page setpage" v-if="branch">
    <div class="ox-head">
      <div><h1>{{ t('settings') }}</h1><p class="ox-sub">{{ t('ox.set.sub') }}</p></div>
      <div class="ox-acts"><a class="btn" :href="link()" target="_blank" rel="noopener">{{ t('ox.set.open_store') }}</a></div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-else-if="saved" class="banner ok">{{ t('saved') }}</div>

    <div class="ox-body">
    <aside class="ox-rail">
      <div class="ox-rail-h">{{ t('ox.set.sections') }}</div>
      <div class="ox-rail-list">
        <button v-for="x in sections" :key="x.id" type="button" class="ox-cat" :class="{ on: at === x.id }" @click="jump(x.id)"><span class="nm">{{ x.label }}</span></button>
      </div>
    </aside>
    <div class="ox-stack setmain">
    <section id="set-link" class="ox-panel stack">
      <div class="ox-panel-h" style="margin:0"><h2>{{ t('share_link') }}</h2></div>
      <div class="linkrow"><a :href="link()" target="_blank">{{ link() }}</a><button type="button" class="btn small" @click="copyLink">{{ copied ? t('copied') : t('copy_link') }}</button>
        <router-link v-if="storeShows('/merchant/site-link')" class="btn small" to="/merchant/site-link" data-help="set-link-qr" data-testid="set-link-qr">{{ t('set.link_qr') }} ›</router-link></div>
    </section>

    <form v-if="showModes" id="set-modes" class="ox-panel stack" data-testid="set-modes" @submit.prevent="saveModes">
      <div class="ox-panel-h" style="margin:0"><h2>{{ t('ok.modes') }}</h2><span class="grow"></span>
        <span v-if="modesSaved" class="muted small" data-testid="modes-saved">{{ t('ok.modes_saved') }}</span>
        <button class="btn primary" :disabled="modesBusy || !modes.length" data-testid="modes-save">{{ t('save') }}</button></div>
      <p class="muted small" style="margin:0">{{ t('ok.modes_hint') }}</p>
      <div v-for="[g, list] in ([['goods', GOODS_MODES], ['service', SERVICE_MODES]] as const)" :key="g" class="modes-g">
        <b class="small">{{ t('su.g.' + g) }}</b>
        <div class="row wrap"><label v-for="m in list" :key="m" class="check"><input type="checkbox" :checked="modes.includes(m)" :data-testid="'mode-' + m"
          @change="toggleMode(m)" />{{ t('su.m.' + m) }}</label></div>
      </div>
      <template v-if="modes.includes('home')">
        <p class="muted small" style="margin:0">{{ t('ok.home_zones') }} <router-link to="/merchant/delivery-map">{{ t('mls.fix_map') }} ›</router-link></p>
        <p v-if="branch?.home_review" class="small" :class="branch.home_review === 'approved' ? 'muted' : 'ox-tip'" style="margin:0" data-testid="home-review">{{ t('ok.home_review.' + branch.home_review) }}</p>
      </template>
    </form>

    <form v-if="can('settings')" id="set-store" class="ox-panel" @submit.prevent="saveSettings">
      <div class="ox-panel-h"><h2>{{ t('store_settings') }}</h2><span class="grow"></span>
        <LangsButton :base="`/merchant/branches/${bid}`" :scope="`branch/${bid}`" :name="s.name" /><button class="btn primary">{{ t('save') }}</button></div>
      <h3>{{ t('ox.set.basic') }}</h3>
      <div class="grid2">
        <label class="field"><span>{{ t('mtr.store_name') }}</span><input v-model="s.name" name="store_name" required /></label>
        <label class="field"><span>{{ t('address') }}</span><input v-model="s.address" /></label>
        <div class="pfield" data-help="set-phone"><span>{{ t('phone') }}</span><PhoneInput ref="phoneBox" v-model="s.phone" v-model:ext="s.phone_ext"
          use="business" :country="branch?.country_code || storeCountry()" :label="t('phone')" :input-attrs="{ name: 'phone' }" testid="set-phone" /></div>
        <label class="field" data-help="set-hours"><span>{{ t('open_time') }} <span v-if="hqMark('hours')" class="hq-mark" :class="{ lock: locked('hours') }" :data-hq="'hours'" :title="locked('hours') ? t('ls.st.locked_hint') : ''">{{ hqMark('hours') }}</span></span><input type="time" v-model="s.open_time" required :disabled="locked('hours')" /></label>
        <label class="field" data-help="set-hours"><span>{{ t('close_time') }}</span><input type="time" v-model="s.close_time" required :disabled="locked('hours')" /></label>
      </div>
      <h3 data-help="set-fees">{{ t('ox.set.fees') }}</h3>
      <div class="grid2">
        <label class="field"><span>{{ t('tax_rate') }} <span v-if="hqMark('tax')" class="hq-mark" :class="{ lock: locked('tax') }" :data-hq="'tax'" :title="locked('tax') ? t('ls.st.locked_hint') : ''">{{ hqMark('tax') }}</span></span><input type="number" min="0" max="50" step="0.01" name="tax" v-model.number="s.tax" :disabled="locked('tax')" /></label>
        <label class="field"><span>{{ t('service_rate') }} <span v-if="hqMark('service')" class="hq-mark" :class="{ lock: locked('service') }" :data-hq="'service'" :title="locked('service') ? t('ls.st.locked_hint') : ''">{{ hqMark('service') }}</span></span><input type="number" min="0" max="50" step="0.01" name="service" v-model.number="s.service" :disabled="locked('service')" /></label>
        <label class="field"><span>{{ t('packaging_fee') }} ({{ branch.currency }}) <span v-if="hqMark('packaging')" class="hq-mark" :class="{ lock: locked('packaging') }" :data-hq="'packaging'" :title="locked('packaging') ? t('ls.st.locked_hint') : ''">{{ hqMark('packaging') }}</span></span><input type="number" min="0" step="0.01" name="packaging" v-model.number="s.packaging" :disabled="locked('packaging')" /></label>
        <label class="field"><span>{{ t('min_order') }} ({{ branch.currency }}) <span v-if="hqMark('min_order')" class="hq-mark" :class="{ lock: locked('min_order') }" :data-hq="'min_order'" :title="locked('min_order') ? t('ls.st.locked_hint') : ''">{{ hqMark('min_order') }}</span></span><input type="number" min="0" step="0.01" name="min_order" v-model.number="s.min_order" :disabled="locked('min_order')" /></label>
        <label class="check"><input type="checkbox" v-model="s.tax_inclusive" :disabled="locked('tax')" />{{ t('tax_inclusive') }}</label>
      </div>
      <h3 data-help="set-timing">{{ t('ox.set.timing') }}</h3>
      <div class="grid2">
        <label class="field"><span>{{ t('accept_timeout') }} <span v-if="hqMark('accept')" class="hq-mark" :class="{ lock: locked('accept') }" :data-hq="'accept'" :title="locked('accept') ? t('ls.st.locked_hint') : ''">{{ hqMark('accept') }}</span></span><input type="number" min="1" max="120" name="accept_timeout_minutes" v-model.number="s.accept_timeout_minutes" :disabled="locked('accept')" /></label>
        <label class="field"><span>{{ t('ao.set.minutes') }} <span v-if="hqMark('addon')" class="hq-mark" :class="{ lock: locked('addon') }" :data-hq="'addon'" :title="locked('addon') ? t('ls.st.locked_hint') : ''">{{ hqMark('addon') }}</span></span><input type="number" min="1" max="60" data-testid="addon-minutes" v-model.number="s.addon_confirm_minutes" :title="t('ao.set.minutes_hint')" :disabled="locked('addon')" /></label>
        <label class="field"><span>{{ t('prep_minutes') }} <span v-if="hqMark('prep')" class="hq-mark" :class="{ lock: locked('prep') }" :data-hq="'prep'" :title="locked('prep') ? t('ls.st.locked_hint') : ''">{{ hqMark('prep') }}</span></span><input type="number" min="5" max="240" name="prep_minutes" v-model.number="s.prep_minutes" :disabled="locked('prep')" /></label>
        <label class="field"><span>{{ t('kp.set.target') }} <span v-if="hqMark('cook_target')" class="hq-mark" :class="{ lock: locked('cook_target') }" :data-hq="'cook_target'" :title="locked('cook_target') ? t('ls.st.locked_hint') : ''">{{ hqMark('cook_target') }}</span></span><input type="number" min="5" max="90" name="cook_target_minutes" data-testid="cook-target" v-model.number="s.cook_target_minutes" :title="t('kp.set.target_hint')" :disabled="locked('cook_target')" /></label>
        <label class="field"><span>{{ t('set.slow_minutes') }} <span v-if="hqMark('kitchen_slow')" class="hq-mark" :class="{ lock: locked('kitchen_slow') }" :data-hq="'kitchen_slow'" :title="locked('kitchen_slow') ? t('ls.st.locked_hint') : ''">{{ hqMark('kitchen_slow') }}</span></span><input type="number" min="1" max="120" name="kitchen_slow_minutes" v-model.number="s.kitchen_slow_minutes" :disabled="locked('kitchen_slow')" /></label>
        <label class="field"><span>{{ t('set.detour_percent') }}</span><input type="number" min="5" max="300" name="detour_percent" v-model.number="s.detour_percent" /></label>
        <label class="field"><span>{{ t('set.detour_km') }}</span><input type="number" min="0.1" max="20" step="0.1" name="detour_km" v-model.number="s.detour_km" /></label>
      </div>
      <h3>{{ t('ox.set.switches') }}</h3>
      <div class="grid2 checks">
        <!-- delivery and pickup side by side: the opening guide's tip lights up the two (web/src/guide.ts) -->
        <label class="check" data-help="set-modes"><input type="checkbox" v-model="s.delivery_enabled" />{{ t('delivery') }}</label>
        <label class="check" data-help="set-modes"><input type="checkbox" v-model="s.pickup_enabled" />{{ t('pickup') }}</label>
        <label class="check"><input data-help="set-pause" type="checkbox" v-model="s.paused" />{{ t('pause_orders') }}</label>
        <label class="check"><input data-help="set-sms" type="checkbox" v-model="s.notify_sms" />{{ t('notify_sms') }}</label>
      </div>
      <fieldset data-help="set-contact" class="contact-fields" data-testid="contact-fields">
        <legend>{{ t('set.contact_fields') }}</legend>
        <p class="muted small">{{ t('set.contact_fields_hint') }}</p>
        <div class="row wrap">
          <label v-for="f in CONTACT_FIELDS" :key="f" class="check"><input type="checkbox" name="contact_fields" :value="f" v-model="s.contact_fields" />{{ t('ad.f.' + f) }}</label>
        </div>
      </fieldset>
      <label class="field"><span>{{ t('set.notice') }}</span><textarea data-help="set-notice" name="notice" v-model="s.notice" rows="2" maxlength="300"></textarea></label>
      <label class="field"><span>{{ t('set.intro') }}</span><textarea data-help="set-intro" name="intro" v-model="s.intro" rows="3" maxlength="500"></textarea></label>
      <div class="setfoot"><button class="btn primary" data-help="set-save" data-testid="settings-save">{{ t('save') }}</button></div>
    </form>

    <div v-if="branch && (can('settings') || can('store.design'))" id="set-pictures"><StorePicturesCard :branch-id="bid" :logo="branch.logo_url ?? ''"
      :cover="branch.cover_url ?? ''" @saved="picturesSaved" /></div>
    <div v-if="can('settings')" id="set-pay"><PaySettingsCard :branch-id="bid" /></div>
    <div v-if="can('settings')" id="set-paycodes"><PayCodesCard :branch-id="bid" /></div>
    <div v-if="can('settings')" id="set-facts"><StoreFactsCard :branch-id="bid" /></div>

    <div v-if="can('settings')" id="set-numbers"><OrderNumberingCard :branch="branch" @saved="b => branch = b" /></div>
    <div v-if="can('settings') && featureOn('work_shifts')" id="set-shifts"><WorkShiftsCard :branch-id="bid" /></div>
    <div v-if="can('settings') && featureOn('platform')" id="set-platforms"><PlatformsCard :branch-id="bid" /></div>

    <div v-if="can('menu.translate')" id="set-texts"><LangsCard ref="texts" :base="`/merchant/branches/${bid}`" /></div>

    <form v-if="listing && can('mall')" id="set-mall" class="ox-panel stack" data-testid="mall-listing" @submit.prevent="saveListing">
      <h2>{{ t('mls.title') }}</h2>
      <p class="muted small">{{ t('mls.hint') }}</p>
      <div v-if="listing.hidden" class="banner bad" data-testid="mall-listing-hidden">{{ t('mls.hidden') }}</div>
      <div v-if="!listing.has_location" class="banner warn small">{{ t('mls.no_location') }} <router-link to="/merchant/delivery-map">{{ t('mls.fix_map') }}</router-link></div>
      <div v-else-if="!listing.has_zones" class="banner warn small">{{ t('mls.no_zones') }} <router-link to="/merchant/delivery-map">{{ t('mls.fix_map') }}</router-link></div>
      <div v-if="!listing.has_logo || !listing.has_cover" class="banner warn small">{{ t(listing.has_logo ? 'mls.no_cover' : 'mls.no_logo') }} <a href="#set-pictures">{{ t('mls.fix_tpl') }}</a></div>
      <div v-if="listing.opened === false" class="banner warn small" data-testid="mall-listing-preparing">{{ t('mls.not_open') }} <router-link to="/merchant/start">{{ t('mls.fix_open') }}</router-link></div>
      <div v-if="listing.goods_needed && (listing.goods ?? 0) < listing.goods_needed" class="banner warn small" data-testid="mall-listing-goods">{{ t('mls.few_goods', { n: listing.goods ?? 0, need: listing.goods_needed }) }} <router-link to="/merchant/menu">{{ t('mls.fix_goods') }}</router-link></div>
      <div v-if="featureOff('online_orders')" class="banner warn small" data-testid="mall-listing-online">{{ t('mls.online_off') }} <router-link :to="featureLink('online_orders')">{{ t('gj.f.online_orders') }}</router-link></div>
      <p v-if="listing.new" class="small muted" style="margin:0">{{ t('mls.new_tag') }}</p>
      <label class="check"><input type="checkbox" v-model="ml.listed" data-testid="mall-listed" />{{ t('mls.listed') }} <span class="muted small">{{ t('mls.listed_hint') }}</span></label>
      <div>
        <div class="muted small" style="margin-bottom:6px">{{ t('mls.cats') }}</div>
        <div class="row wrap" style="gap:8px">
          <button v-for="c in listing.categories" :key="c.id" type="button" class="btn small" :class="{ primary: ml.category_ids.includes(c.id) }"
            :disabled="!ml.category_ids.includes(c.id) && ml.category_ids.length >= 2" data-testid="mall-cat" @click="toggleCat(c.id)">{{ c.icon }} {{ pick(c.name, c.name_en) }}</button>
        </div>
      </div>
      <label class="field" style="margin:0"><span>{{ t('mls.tagline') }}</span><input v-model="ml.tagline" maxlength="40" :placeholder="t('mls.tagline_ph')" data-testid="mall-tagline" /></label>
      <div v-if="mallError" class="banner bad small">{{ mallError }}</div>
      <div class="row" style="gap:10px;align-items:center">
        <button class="btn primary" data-testid="mall-listing-save">{{ t('save') }}</button>
        <a class="btn" href="/" target="_blank" rel="noopener">{{ t('mls.preview') }}</a>
        <span v-if="mallSaved" class="tag ok" data-testid="mall-listing-saved">{{ t('saved') }}</span>
      </div>
    </form>

    <div v-if="can('delivery.map')" id="set-zones" class="ox-panel stack">
      <h2>{{ t('zones') }}</h2>
      <p class="muted">{{ t('zones_moved') }}</p>
      <div><ZoneTag v-for="zone in zones" :key="zone.id" class="set-zone" :class="{ off: !zone.active }" :name="`${both(zone.name, zone.name_en)} · ${money(zone.fee, branch.currency)}`" :color="zone.color" /></div>
      <router-link class="btn" to="/merchant/delivery-map" data-testid="to-delivery-map">{{ t('delivery_map') }}</router-link>
    </div>

    <div v-if="can('settings') && featureOn('kitchen_plus')" id="set-stations" class="ox-panel stack">
      <h2>{{ t('stations') }}</h2>
      <p class="muted small">{{ t('stations_hint') }}</p>
      <table class="data" v-if="stations.length">
        <tbody><tr v-for="x in stations" :key="x.id">
          <td>{{ both(x.name, x.name_en) }}</td>
          <td class="muted small">{{ t('items_n', { n: x.item_count }) }} · {{ t('tasks_n', { n: x.open_tasks }) }}</td>
          <td><span class="tag" :class="x.active ? 'ok' : ''">{{ x.active ? t('enabled') : t('disabled') }}</span></td>
          <td class="right"><button class="btn small" @click="editStation(x)">{{ t('edit') }}</button></td>
        </tr></tbody>
      </table>
      <form class="row wrap" @submit.prevent="saveStation">
        <input v-model="st.name" :placeholder="t('lg.name')" required style="flex:1 1 140px" />
        <label class="check" style="margin:0"><input type="checkbox" v-model="st.active" />{{ t('enabled') }}</label>
        <button data-help="set-station-new" class="btn primary">{{ st.id ? t('save') : t('new_station') }}</button>
        <button v-if="st.id" type="button" class="btn" @click="editStation(null)">{{ t('cancel') }}</button>
      </form>
    </div>

    <!-- 员工 off (§22.5): one's own account, which its page would change -->
    <div v-if="can('staff.manage') && featureOff('staff')" id="set-staff"><MyAccountCard :branch-id="bid" /></div>
    <div v-else-if="can('staff.view')" id="set-staff" class="ox-panel row between">
      <span><b>{{ t('staff') }}</b> <span class="muted small">{{ t('staff_moved') }}</span></span>
      <router-link class="btn" to="/merchant/staff">{{ t('staff') }}</router-link>
    </div>
    <!-- 商家会员: the platform's paid service, one line at the bottom (GJ24) -->
    <div v-if="storeShows('/merchant/membership')" id="set-member" class="ox-panel row between" data-testid="set-membership">
      <b>{{ t('mbr.nav') }}</b>
      <router-link class="btn" to="/merchant/membership" data-help="set-membership">{{ t('mbr.nav') }} ›</router-link>
    </div>
  </div>
    </div>
    </div>
  </div>
</template>

<style scoped>
.set-zone { margin: 0 6px 6px 0; font-size: 12.5px; line-height: 22px; padding: 0 8px; }
.set-zone.off { opacity: .5; }
.grid2 { display: grid; grid-template-columns: 1fr 1fr; gap: 0 12px; }
.grid2.checks { gap: 4px 12px; margin-bottom: 12px; }
.setpage h3 { margin: 14px 0 8px; padding-top: 12px; border-top: 1px solid var(--line); font-size: 15px; color: #2f1810; }
.setpage .ox-panel-h + h3 { border-top: 0; padding-top: 0; margin-top: 0; }
.setpage .ox-panel h2 { font-size: 18px; color: #2f1810; }
.hq-mark { display: inline-block; margin-inline-start: 6px; padding: 0 6px; border-radius: 6px; background: #f6ead6; color: #8a5a12; font-size: 11px; font-weight: 500; }
.hq-mark.lock { background: #8b1e1e; color: #fff; }
.field input:disabled { background: #f5efe6; color: #8b7b6b; cursor: not-allowed; }
.modes-g { display: grid; gap: 4px; }
.setmain > [id] { scroll-margin-top: 16px; }
.setmain :deep(.card) { background: var(--card); border-color: var(--line); }
.setfoot { display: flex; justify-content: flex-end; }
.linkrow { display: flex; flex-wrap: wrap; gap: 10px; align-items: center; } .linkrow a { overflow-wrap: anywhere; font-weight: 600; }
.contact-fields { border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px 2px; margin: 0 0 12px; }
.contact-fields legend { font-weight: 600; padding: 0 6px; }
.contact-fields .row { gap: 4px 22px; margin-top: 8px; }
</style>
