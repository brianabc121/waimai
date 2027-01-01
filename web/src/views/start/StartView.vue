<script setup lang="ts">
// The opening guide (docs/MERCHANT_SIGNUP_DESIGN.md §7.4): the owner's
// checklist before opening, first in the back office of a new store. Each
// step ticks itself from the store's own data; the first one left is open
// and says why, what to do, and leads to the page where it is done. Trying
// an order and opening the store happen here. Once open, the page wishes the
// store well and helps share its link.
import './startStrings'
import '../../hiring'
import { newDay } from './newStoreStrings'
import '../signup/signupStrings'
import '../../officeStrings'
import QRCode from 'qrcode'
import { computed, onMounted, ref, watch } from 'vue'
import { t } from '../../i18n'
import { ackStep, dismissGuide, guide, hasTips, loadGuide, skipStep, stepLink, type GuideStep } from '../../onboarding'
import { newTryLink, openStore, prep, restoreStore } from '../../prep'
import { get, post } from '../../api'
import { rateText } from '../../fees'
import '../mapStrings'
import { can, currentRole, isOwner, reloadUser, session } from '../../session'
import { featureOff } from '../../features'
import { useRouter } from 'vue-router'
import '../../officeNav'
import { storeURL } from '../../site'
import { tryLink } from '../../tryMode'

const bid = session.branchId!
const router = useRouter()
const info = computed(() => guide.branch === bid ? guide.info : null)
const error = ref(''), busy = ref(false)
const openKey = ref('')
onMounted(async () => {
  const g = await loadGuide(bid)
  if (!g) error.value = t('load_failed')
})
// the first step left opens by itself, and the next one once the open one is done
const isDone = (k: string) => k === 'account' || !!info.value?.steps.find(s => s.key === k)?.done
watch(() => info.value?.next, n => { if (n !== undefined && (!openKey.value || isDone(openKey.value))) openKey.value = n || '' }, { immediate: true })

// a merchant who only hires has the hiring guide (docs/OPEN_HIRING_DESIGN.md §4.3)
// and a real estate agent the guide to listing homes (docs/HOMES_DESIGN.md FY55)
const hm = computed(() => !!info.value?.homes_only)
const ho = computed(() => !!info.value?.hire_only || hm.value)
const gp = computed(() => hm.value ? 'fy.sm.g' : 'ho')
const hoText = (kind: string, key: string) => { const k = `${gp.value}.${kind}.${key}`, x = t(k); return x === k ? '' : x }
// a store that only sells services has the booking guide (docs/BOOKING_DESIGN.md §4.1)
const svc = computed(() => !!info.value?.modes.visit && !info.value?.modes.goods)
// one that only forwards parcels has the parcel guide (docs/PARCEL_DESIGN.md §5.1):
// its location is only a pin, the delivery area is one way to hand over
const pcl = computed(() => !!info.value?.modes.parcel && !info.value?.modes.goods && !info.value?.modes.visit)
const pinOnly = computed(() => pcl.value || !info.value?.modes.delivery)
const name = (s: GuideStep) => (ho.value && hoText('s', s.key)) || (s.key === 'place' && pinOnly.value ? t('og.s.place_only') : t('og.s.' + s.key))
const why = (s: GuideStep) => (ho.value && hoText('w', s.key)) ||
  (s.key === 'try' && (svc.value || pcl.value) ? t(svc.value ? 'og.w.try_svc' : 'og.w.try_parcel') : '') ||
  (s.key === 'place' && pinOnly.value ? t('og.w.place_only') : t('og.w.' + s.key))
// the try step's words: a booking, a shipment or an order
const tryText = (k: string) => { const x = svc.value ? k + '_svc' : pcl.value ? k + '_parcel' : k, y = t(x); return y === x ? t(k) : y }
const todo = (s: GuideStep) => {
  if (s.key === 'place' && pinOnly.value) return []
  const d = (ho.value && hoText('d', s.key)) || t('og.d.' + s.key)
  return d === 'og.d.' + s.key ? [] : d.split('|')
}
// what the store is, for the links: a store that delivers nothing only checks
// its pin on the map. So does anyone on a phone: the map draws areas on a
// computer or tablet only (DeliveryMapView's narrow), and the step says so
const phoneMap = window.matchMedia('(max-width: 767px)').matches
const drawElsewhere = computed(() => phoneMap && !pinOnly.value && !ho.value)
const kind = computed(() => ({ hireOnly: ho.value, homesOnly: hm.value, services: svc.value, parcels: pcl.value, pinOnly: pinOnly.value || phoneMap }))
const go = (key: string, again = false) => stepLink(key, again, kind.value)
// 进阶功能 (docs/MERCHANT_FEATURES_DESIGN.md GJ14): a line to look at them, not a step
const feats = computed(() => currentRole()?.features ?? null)
const moreName = (s: GuideStep) => s.key === 'tables' ? t('og.s.tables_more') : t('og.s.' + s.key)
const left = computed(() => info.value ? info.value.steps.filter(s => (s.required || ho.value) && !s.done).length : 0)
const pct = computed(() => info.value ? Math.round(info.value.done / info.value.total * 100) : 0)
const nameOf = (key: string) => { const s = info.value?.steps.find(x => x.key === key); return s ? name(s) : key }

async function run(fn: () => Promise<unknown>) {
  busy.value = true; error.value = ''
  try { await fn() } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
const later = (s: GuideStep) => run(() => skipStep(bid, s.key, !s.skipped))
const confirm = (s: GuideStep) => run(() => ackStep(bid, s.key))
// 设个优惠 leads on while 优惠活动和券 is off (docs/MERCHANT_FEATURES_DESIGN.md
// F42): one tap turns it on and goes to its page; only the owner switches (GJ3)
const TURNS_ON: Record<string, string> = { promo: 'promos' }
const turnsOn = (key: string) => TURNS_ON[key] && featureOff(TURNS_ON[key]) && isOwner() ? TURNS_ON[key] : ''
const turnOn = (s: GuideStep) => run(async () => {
  await post(`/merchant/branches/${bid}/features/${TURNS_ON[s.key]}`, { on: true })
  await reloadUser()
  await router.push(stepLink(s.key)!)
})
const fold = () => run(() => dismissGuide(bid, !info.value?.dismissed))
// the trade's usual rooms or services in one tap (docs/SERVICE_DESIGN.md §4)
const examples = (what: string) => run(async () => { await post(`/merchant/branches/${bid}/service-examples`, { what }); await loadGuide(bid) })

// ---- the store's link ----
const link = computed(() => info.value ? storeURL(info.value.prep) : '')
const copied = ref('')
async function copy(text: string, what: string) {
  try { await navigator.clipboard.writeText(text); copied.value = what; setTimeout(() => { copied.value = '' }, 2000) } catch { /* shown on the page */ }
}

// ---- trying an order (§7.5) ----
const tryUrl = computed(() => info.value?.prep.try_token ? tryLink(info.value.prep) : '')
const tryQR = ref('')
watch(tryUrl, async u => { tryQR.value = u ? await QRCode.toDataURL(u, { width: 360, margin: 1 }).catch(() => '') : '' }, { immediate: true })
const anotherLink = () => run(async () => { await newTryLink(bid); await loadGuide(bid) })

// ---- opening (§6.2) ----
const opening = ref(false), mall = ref(true)
const sells = computed(() => !!info.value?.prep.sells)
const doOpen = () => run(async () => {
  await openStore(bid, sells.value && mall.value)
  opening.value = false
  await loadGuide(bid)
  // while the platform has to agree, asking does not open the store (§8.6)
  if (!info.value?.preparing) window.dispatchEvent(new CustomEvent('store-opened'))
})
// the platform has to agree before the store opens; the owner asked already
const approval = computed(() => !!info.value?.prep.needs_approval)
const asked = computed(() => !!info.value?.prep.open_requested_at)
// a store archived because it never opened (§8.7)
const restore = () => run(async () => { await restoreStore(bid); await loadGuide(bid) })
// the platform's fee by where an order comes from (docs/PLATFORM_FEE_DESIGN.md
// §4.6), said where the owner chooses the mall and where the link is shared
// (the link's line is the store link page's own, fw.sl.fee): the rates are
// the server's; without them the lines are left out
const fee = ref<{ mall_bp: number; web_bp: number } | null>(null)
onMounted(async () => { try { fee.value = await get(`/merchant/branches/${bid}/fees/rates`) } catch { /* the page without the lines */ } })
const feeVars = computed(() => fee.value ? { mall: rateText(fee.value.mall_bp), web: rateText(fee.value.web_bp) } : null)
const mallFee = computed(() => sells.value && feeVars.value && fee.value!.mall_bp > 0 ? t('og.mall_fee', feeVars.value) : '')
const linkFee = computed(() => sells.value && feeVars.value && fee.value!.web_bp < fee.value!.mall_bp ? t('fw.sl.fee', feeVars.value) : '')
// the limits of its time as a new store (§8.2)
const limits = computed(() => {
  const n = info.value?.prep.new_store
  if (!n) return []
  const mb = (b: number) => Math.round(b / 1048576 * 10) / 10
  return [t('ns.l.sms', { n: n.sms_day, used: n.sms_today }), t('ns.l.vision', { n: n.vision_day }),
    t('ns.l.staff', { n: n.staff_max, used: n.staff }), t('ns.l.upload', { n: n.upload_mb, used: mb(n.upload_used) }),
    ...(n.stored_value ? [] : [t('ns.l.stored')])]
})

// ---- after opening: the poster and sharing ----
const storeQR = ref('')
watch(link, async u => { storeQR.value = u ? await QRCode.toDataURL(u, { width: 480, margin: 1 }).catch(() => '') : '' }, { immediate: true })
const shareText = computed(() => t('og.share_text', { name: session.user?.roles.find(r => r.branch_id === bid)?.branch_name ?? '', url: link.value }))
const whatsapp = computed(() => 'https://wa.me/?text=' + encodeURIComponent(shareText.value))
const line = computed(() => 'https://line.me/R/share?text=' + encodeURIComponent(shareText.value))
const canShare = typeof navigator.share === 'function'
const workUrl = location.origin + '/work'
async function share() { try { await navigator.share({ text: shareText.value, url: link.value }) } catch { /* closed */ } }
async function poster() {
  const store = session.user?.roles.find(r => r.branch_id === bid)?.branch_name ?? ''
  const c = document.createElement('canvas'); c.width = 1080; c.height = 1440
  const g = c.getContext('2d')!
  g.fillStyle = '#8c2214'; g.fillRect(0, 0, c.width, c.height)
  g.fillStyle = '#fbf3e4'; g.fillRect(90, 330, 900, 960)
  g.textAlign = 'center'; g.fillStyle = '#f8d27a'
  g.font = 'bold 96px system-ui, "PingFang SC", "Microsoft YaHei", sans-serif'
  g.fillText(t('og.poster_open'), 540, 170)
  g.fillStyle = '#fff'; g.font = 'bold 64px system-ui, "PingFang SC", "Microsoft YaHei", sans-serif'
  g.fillText(store.length > 16 ? store.slice(0, 16) + '…' : store, 540, 270)
  const img = new Image(); img.src = storeQR.value
  await new Promise(r => { img.onload = r; img.onerror = r })
  g.drawImage(img, 240, 400, 600, 600)
  g.fillStyle = '#2f1810'; g.font = 'bold 56px system-ui, "PingFang SC", "Microsoft YaHei", sans-serif'
  g.fillText(t('og.poster_scan'), 540, 1110)
  g.fillStyle = '#6b4c3b'; g.font = '32px system-ui, sans-serif'
  g.fillText(link.value.replace(/^https?:\/\//, ''), 540, 1190)
  const a = document.createElement('a'); a.href = c.toDataURL('image/png'); a.download = 'store-poster.png'; a.click()
}
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page st-page" data-testid="start">
    <div class="ox-head">
      <div><h1>{{ t(ho ? gp + '.title' : 'og.title') }}</h1>
        <p v-if="info?.preparing" class="ox-sub">{{ t(ho ? gp + '.sub' : 'og.sub') }}</p></div>
      <div class="ox-acts">
        <router-link class="btn" to="/merchant/support">{{ t('og.support') }}</router-link>
        <button v-if="info?.listed" class="btn" :title="info.dismissed ? '' : t('og.fold_hint')" :disabled="busy" data-testid="start-fold" @click="fold">
          {{ info.dismissed ? t('og.unfold') : t('og.fold') }}</button>
      </div>
    </div>
    <div v-if="error" class="banner bad" data-testid="start-error">{{ error }}</div>
    <div v-if="info?.prep.archived" class="banner bad row wrap" style="gap:8px" data-testid="start-archived">
      <span class="grow">{{ t(ho ? gp + '.archived' : 'ns.archived') }}</span>
      <button class="btn small primary" :disabled="busy" data-testid="start-restore" @click="restore">{{ t('ns.restore') }}</button></div>

    <template v-if="info">
      <!-- progress and the store's link -->
      <section class="ox-panel st-top">
        <div class="st-prog">
          <div class="row between"><b data-testid="start-progress">{{ info.done }}/{{ info.total }}</b>
            <span v-if="ho" class="muted small">{{ left ? t('ho.left', { n: left }) : t(gp + '.ready') }}</span>
            <span v-else class="muted small">{{ info.preparing ? (left ? t('og.left', { n: left }) : t('og.ready')) : t('op.opened') }}</span></div>
          <div class="st-bar"><i :style="{ width: pct + '%' }"></i></div>
        </div>
        <div class="st-link">
          <span v-if="ho" class="muted small">{{ t(gp + '.link') }} · {{ t(gp + '.link_hint') }}</span>
          <span v-else class="muted small">{{ t('og.link') }}<template v-if="info.preparing"> · {{ t('og.link_hint') }}</template></span>
          <div class="row" style="gap:8px;min-width:0"><a :href="link" target="_blank" rel="noopener" data-testid="start-link">{{ link }}</a>
            <button class="btn small" @click="copy(link, 'link')">{{ copied === 'link' ? t('og.copied') : t('og.copy') }}</button></div>
        </div>
      </section>

      <!-- open: wishing the store well -->
      <section v-if="!info.preparing" class="ox-panel st-party" data-testid="start-opened">
        <img v-if="storeQR" :src="storeQR" alt="" class="st-qr" />
        <div class="stack" style="gap:10px">
          <h2>🎉 {{ t('og.opened_title') }}</h2>
          <p class="muted" style="margin:0">{{ t('og.opened_sub') }}</p>
          <div class="row wrap" style="gap:8px">
            <button class="btn primary" data-testid="start-poster" @click="poster">{{ t('og.poster') }}</button>
            <a class="btn" :href="whatsapp" target="_blank" rel="noopener" data-testid="start-whatsapp">WhatsApp</a>
            <a class="btn" :href="line" target="_blank" rel="noopener">LINE</a>
            <button class="btn" @click="copy(shareText, 'share')">{{ copied === 'share' ? t('og.copied') : t('og.copy') }}</button>
            <button v-if="canShare" class="btn" @click="share">{{ t('og.share') }}</button>
          </div>
          <p class="small muted" style="margin:0">{{ t('og.wechat_hint') }}</p>
          <p v-if="feats" class="small muted" style="margin:0" data-testid="start-features-later">{{ t('gj.guide.later') }}
            <router-link to="/merchant/features">{{ t('gj.nav') }} ›</router-link></p>
          <p v-if="linkFee" class="small" style="margin:0" data-testid="start-link-fee">{{ linkFee }}
            <router-link v-if="can('bills')" to="/merchant/fees">{{ t('fw.nav') }} ›</router-link></p>
        </div>
      </section>

      <!-- the steps -->
      <ol class="st-steps">
        <li v-for="(s, i) in info.steps" :key="s.key" class="st-step" :class="{ done: s.done, open: openKey === s.key, later: s.skipped }" :data-step="s.key" data-testid="start-step">
          <button type="button" class="st-row" :aria-expanded="openKey === s.key" @click="openKey = openKey === s.key ? '' : s.key">
            <span class="st-dot">{{ s.done ? '✓' : i + 1 }}</span>
            <span class="grow st-name">{{ name(s) }}</span>
            <span v-if="s.key === 'goods' && !s.done" class="tag" data-testid="start-goods-n">{{ t('og.goods_n', { a: s.count ?? 0, b: s.need ?? 5 }) }}</span>
            <span v-if="s.done" class="tag ok">{{ t('og.tag_done') }}</span>
            <span v-else-if="s.skipped" class="tag">{{ t('og.tag_later') }}</span>
            <span v-else-if="s.key === info.next" class="tag warn">{{ t('og.next_tag') }}</span>
            <i class="caret"></i>
          </button>
          <div v-if="openKey === s.key && s.key !== 'account'" class="st-body">
            <p class="st-why">{{ why(s) }}</p>
            <ol v-if="todo(s).length && s.key !== 'try'" class="st-todo"><li v-for="x in todo(s)" :key="x">{{ x }}</li></ol>

            <!-- trying an order -->
            <template v-if="s.key === 'try'">
              <template v-if="info.preparing && info.prep.try_token">
                <p class="small" style="margin:0">{{ tryText('og.try_hint') }}</p>
                <div class="st-try">
                  <img v-if="tryQR" :src="tryQR" alt="" class="st-qr" data-testid="start-try-qr" />
                  <div class="stack" style="gap:8px;min-width:0">
                    <a :href="tryUrl" target="_blank" rel="noopener" class="st-url" data-testid="start-try-link">{{ tryUrl }}</a>
                    <div class="row wrap" style="gap:8px">
                      <button class="btn small" @click="copy(tryUrl, 'try')">{{ copied === 'try' ? t('og.copied') : t('op.copy') }}</button>
                      <button class="btn small" :disabled="busy || !info.prep.try_left" data-testid="start-try-new" @click="anotherLink">{{ t('op.new_link') }}</button>
                      <span class="small muted">{{ t('op.new_left', { n: info.prep.try_left }) }}</span></div>
                    <span class="small muted">{{ t('op.link_note') }}</span>
                  </div>
                </div>
              </template>
              <div v-if="s.waiting" class="banner warn small" data-testid="start-try-wait">{{ tryText('og.try_wait') }}</div>
              <div v-else-if="s.done" class="banner ok small">{{ tryText('og.try_done') }}</div>
            </template>

            <!-- the delivery area on a phone: drawn on a computer or tablet (the map's own words) -->
            <div v-if="s.key === 'place' && drawElsewhere && !s.done" class="banner info small" data-testid="start-place-phone">{{ t('mz.narrow') }}</div>

            <!-- the platform's check of a forwarder: sent, waiting -->
            <div v-if="s.key === 'check' && s.waiting && !s.done" class="banner warn small" data-testid="start-check-wait">{{ t('og.check_wait') }}</div>

            <!-- opening -->
            <template v-if="s.key === 'open' && info.preparing">
              <template v-if="info.missing.length">
                <p class="small" style="margin:0">{{ t('og.open_missing') }}</p>
                <div class="row wrap" style="gap:6px" data-testid="start-missing">
                  <button v-for="m in info.missing" :key="m" type="button" class="btn small" @click="openKey = m">{{ nameOf(m) }}</button></div>
              </template>
              <div v-else-if="asked" class="banner ok small" data-testid="start-asked">{{ t('ns.asked') }}</div>
              <p v-else class="small" style="margin:0">{{ approval ? t('ns.ask_hint') : t('og.open_ready') }}</p>
              <div v-if="!asked"><button class="btn primary" :disabled="busy || info.missing.length > 0 || info.prep.archived" data-testid="start-open"
                @click="opening = true">{{ approval ? t('ns.ask_btn') : t('og.open_btn') }}</button></div>
            </template>

            <div v-if="s.key !== 'open'" class="row wrap st-acts">
              <router-link v-if="go(s.key)" class="btn primary" :to="go(s.key)!" :data-testid="'start-go-' + s.key">{{ s.key === 'try' ? t(svc ? 'og.go_service_orders' : pcl ? 'og.go_parcel_orders' : 'og.go_orders') : s.key === 'job' ? t('hr.new') : t('og.go') }}</router-link>
              <button v-if="svc && (s.key === 'rooms' || s.key === 'services') && !s.done" class="btn" :disabled="busy" :data-testid="'start-examples-' + s.key"
                @click="examples(s.key)">{{ t('og.examples') }}</button>
              <button v-if="s.confirm && !s.done" class="btn" :disabled="busy" :data-testid="'start-confirm-' + s.key" @click="confirm(s)">{{ t('og.confirm') }}</button>
              <button v-if="!s.done" class="btn" :disabled="busy" :data-testid="'start-later-' + s.key" @click="later(s)">{{ s.skipped ? t('og.now') : t('og.later') }}</button>
              <router-link v-if="hasTips(s.key, kind) && info.seen.length" class="btn link small" :to="go(s.key, true)!">{{ t('og.again') }}</router-link>
            </div>
          </div>
        </li>
      </ol>

      <!-- a new store's limits -->
      <section v-if="limits.length && !ho" class="ox-panel" data-testid="start-new-store">
        <div class="ox-panel-h"><h2>{{ t('ns.title', { day: newDay(info.prep.new_store!.until) }) }}</h2></div>
        <p class="muted small" style="margin:0 0 6px">{{ t('ns.hint') }}</p>
        <ul class="small st-limits"><li v-for="l in limits" :key="l">{{ l }}</li></ul>
      </section>

      <!-- once open: being found on Google (docs/SEO_DESIGN.md §13.1) -->
      <section v-if="!info.preparing && can('settings')" class="ox-panel st-google" data-testid="start-google">
        <div class="grow" style="min-width:0"><h2>{{ t('og.google') }}</h2>
          <p class="small muted" style="margin:4px 0 0">{{ t('og.google_hint') }}</p></div>
        <router-link class="btn primary" to="/merchant/site-link?tab=seo" data-testid="start-google-go">{{ t('og.google_go') }}</router-link>
      </section>

      <!-- the next things worth doing -->
      <section v-if="info.more.length || feats" class="ox-panel" data-testid="start-more">
        <div class="ox-panel-h"><h2>{{ t('og.more') }}</h2><span class="muted small">{{ t('og.more_hint') }}</span></div>
        <div v-for="s in info.more" :key="s.key" class="st-more" :class="{ done: s.done }" :data-step="s.key">
          <span class="st-dot small">{{ s.done ? '✓' : '·' }}</span>
          <div class="grow st-more-text"><b>{{ moreName(s) }}</b>
            <div class="small muted">{{ t('og.w.' + s.key) }}<template v-if="s.key === 'app'"> <a href="/work" target="_blank" rel="noopener">{{ workUrl }}</a></template></div></div>
          <div class="row st-more-btns" style="gap:6px;flex:none">
            <button v-if="s.confirm && !s.done" class="btn small" :disabled="busy" :data-testid="'start-confirm-' + s.key" @click="confirm(s)">{{ t('og.confirm') }}</button>
            <button v-if="turnsOn(s.key)" class="btn small" :disabled="busy" :data-testid="'start-on-' + s.key" @click="turnOn(s)">{{ t('gj.guide.on') }}</button>
            <router-link v-else-if="stepLink(s.key)" class="btn small" :to="stepLink(s.key)!">{{ t('og.go') }}</router-link>
          </div>
        </div>
        <div v-if="feats" class="st-more" data-step="features">
          <span class="st-dot small">＋</span>
          <div class="grow st-more-text"><b>{{ t('gj.guide.look') }}</b>
            <div class="small muted">{{ t('gj.guide.look_w', { n: feats.on, m: feats.total }) }}</div></div>
          <router-link class="btn small" to="/merchant/features" data-testid="start-features">{{ t('og.go') }}</router-link>
        </div>
      </section>
    </template>
  </div>

  <template v-if="opening && info">
    <div class="st-mask" @click="opening = false"></div>
    <div class="st-dialog card stack" data-testid="start-open-dialog">
      <h2>{{ t('op.open_title') }}</h2>
      <p class="muted small" style="margin:0">{{ t('op.open_hint') }}</p>
      <label v-if="sells" class="st-mall"><input v-model="mall" type="checkbox" data-testid="start-mall" />
        <span><b>{{ t('op.mall') }}</b><small>{{ t('op.mall_hint') }}</small>
          <small v-if="mallFee" data-testid="start-mall-fee">{{ mallFee }}</small></span></label>
      <div v-if="error" class="banner bad">{{ error }}</div>
      <div class="row" style="justify-content:flex-end;gap:8px">
        <button class="btn" @click="opening = false">{{ t('cancel') }}</button>
        <button class="btn primary" :disabled="busy" data-testid="start-open-confirm" @click="doOpen">{{ approval ? t('ns.ask_btn') : t('op.confirm') }}</button>
      </div>
    </div>
  </template>
  </div>
</template>

<style scoped>
.st-page { max-width: 860px; }
.st-top { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 18px; align-items: center; }
.st-prog b { font-size: 22px; color: #8c2214; }
.st-bar { height: 10px; background: #f1e6d6; border-radius: 99px; overflow: hidden; margin-top: 8px; }
.st-bar i { display: block; height: 100%; background: linear-gradient(90deg, #c0392b, #e67e22); border-radius: 99px; transition: width .3s; }
.st-link { display: grid; gap: 4px; min-width: 0; }
.st-link a { overflow-wrap: anywhere; font-weight: 600; font-size: 14px; }
.st-limits { margin: 0; padding-inline-start: 18px; display: grid; gap: 3px; }
.st-steps { list-style: none; margin: 0; padding: 0; display: grid; gap: 8px; }
.st-step { background: #fff; border: 1px solid var(--line); border-radius: 12px; overflow: hidden; }
.st-step.open { border-color: #e0b07a; box-shadow: 0 2px 10px rgba(140, 34, 20, .08); }
.st-row { display: flex; align-items: center; gap: 10px; width: 100%; background: none; border: 0; padding: 12px 14px; text-align: left; cursor: pointer; font: inherit; color: inherit; }
.st-dot { flex: none; width: 28px; height: 28px; border-radius: 50%; display: inline-flex; align-items: center; justify-content: center; background: #f1e6d6; color: #8c2214; font-weight: 700; font-size: 14px; }
.st-dot.small { width: 22px; height: 22px; font-size: 12px; }
.done .st-dot { background: #2f9e44; color: #fff; }
.st-name { font-weight: 600; min-width: 0; }
.done .st-name { color: var(--muted); }
.st-row .caret { flex: none; width: 8px; height: 8px; border-right: 2px solid #b8a48f; border-bottom: 2px solid #b8a48f; transform: rotate(45deg); margin: 0 4px 4px; transition: transform .15s; }
.open .st-row .caret { transform: rotate(-135deg); margin-bottom: -2px; }
.st-body { padding: 0 14px 14px 52px; display: grid; gap: 10px; }
.st-why { margin: 0; color: #5c4033; line-height: 1.6; }
.st-todo { margin: 0; padding-left: 20px; display: grid; gap: 4px; font-size: 14px; color: #2f1810; }
.st-acts { gap: 8px; align-items: center; }
.st-try { display: flex; gap: 14px; align-items: flex-start; flex-wrap: wrap; }
.st-qr { width: 160px; height: 160px; flex: none; border-radius: 8px; border: 1px solid var(--line); background: #fff; }
.st-url { font-size: 13px; word-break: break-all; color: var(--info); }
.st-party { display: flex; gap: 18px; align-items: center; background: linear-gradient(135deg, #fff7e8, #fdecd3); border-color: #f0c98d; }
.st-party h2 { margin: 0; color: #8c2214; }
.st-more { display: flex; gap: 10px; align-items: center; padding: 10px 0; border-top: 1px dashed var(--line); }
.st-more:first-of-type { border-top: 0; }
.st-more.done b { color: var(--muted); }
.st-more-text { min-width: 0; }
.st-mask { position: fixed; inset: 0; background: rgba(0, 0, 0, .35); z-index: 40; }
.st-dialog { position: fixed; left: 50%; top: 10vh; transform: translateX(-50%); width: min(440px, calc(100vw - 32px)); z-index: 41; }
.st-dialog h2 { margin: 0; font-size: 17px; }
.st-mall { display: flex; gap: 10px; align-items: flex-start; border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; cursor: pointer; }
.st-mall input { margin-top: 3px; }
.st-mall span { display: grid; gap: 2px; }
.st-mall small { color: var(--muted); font-size: 12.5px; }
@media (max-width: 720px) {
  .st-top { grid-template-columns: 1fr; }
  .st-body { padding-left: 14px; }
  .st-party { flex-direction: column; align-items: stretch; }
  .st-party .st-qr { align-self: center; }
  .st-more { flex-wrap: wrap; }
  /* a phone: a line with two buttons puts them under its words, which keep the width to be read */
  .st-more-text { min-width: 180px; }
  .st-more-btns { margin-left: auto; }
}
.st-google { display: flex; gap: 14px; align-items: center; flex-wrap: wrap; }
.st-google h2 { margin: 0; font-size: 16px; }
</style>
