<script setup lang="ts">
// "Take a number" (docs/QUEUE_DISPLAY_DESIGN.md §8): the QR code at the door
// opens this page. A browser holds one number per store; coming back here
// with a number still in line goes straight to it. A store that sells
// services (docs/BOOKING_DESIGN.md §9.1) gives numbers for a service, for
// someone or anyone, with about how long the wait is; a guest who booked
// says "我到了" here instead.
import '../signup/signupStrings'
import '../service/svcStrings2'
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, get, post } from '../../api'
import { stableKey } from '../../retry'
import { keeper } from '../../keep'
import { customer, loadCustomer, loginRoute } from '../../customer'
import { locale, pick, t } from '../../i18n'
import { useLive } from '../../live'
import LangButton from '../LangButton.vue'
import PhoneInput from '../PhoneInput.vue'
import { isPhoneCheck } from '../../phoneMsg'
import { estText, groupName, groupRange, qErr, type QueuePublic } from '../../queue'
import { guestClient, savedToken, saveToken } from './guest'

const props = defineProps<{ slug: string }>()
const route = useRoute(), router = useRouter()
const q = ref<QueuePublic | null>(null)
const error = ref('')
const missing = ref(false)

async function load() {
  try { q.value = await get<QueuePublic>(`/queue/${encodeURIComponent(props.slug)}`) }
  catch (e) { if (e instanceof ApiError && e.status === 404) missing.value = true; else throw e }
}
useLive(() => null, load)

onMounted(async () => {
  const tok = savedToken(props.slug)
  if (!tok) return
  const g = await get<{ status: string }>(`/queue/tickets/${tok}`).catch(() => null)
  if (g && (g.status === 'waiting' || g.status === 'called' || g.status === 'skipped')) void router.replace(`/q/t/${tok}`)
})

const people = ref(0)
const more = ref(false)
const phone = ref('')
const agree = ref(false)
const busy = ref(false)
const store = computed(() => q.value ? pick(q.value.store, q.value.store_en) : '')
const canTake = computed(() => !!q.value?.open && !q.value.paused && !q.value.preparing)
const fits = computed(() => q.value?.groups.find(g => people.value >= g.min_people && people.value <= g.max_people))

// ---- the line for services ----
const svc = computed(() => q.value?.service ?? null)
const both = computed(() => !!svc.value && q.value!.groups.length > 0)
const mode = ref<'table' | 'service'>('table')
watch(svc, v => { if (v && !q.value?.groups.length) mode.value = 'service' }, { immediate: true })
const serviceMode = computed(() => !!svc.value && mode.value === 'service')
watch(serviceMode, v => { if (v && !people.value) people.value = 1 }, { immediate: true })
const itemId = ref(0), staffId = ref(0), gender = ref<'' | 'f' | 'm'>('')
const svcStaff = computed(() => {
  const it = svc.value?.items.find(i => i.id === itemId.value)
  return (svc.value?.staff ?? []).filter(s => !it?.staff_ids.length || it.staff_ids.includes(s.id))
})
watch(svcStaff, list => { if (staffId.value && !list.some(s => s.id === staffId.value)) staffId.value = 0 })
// about how long, for the service and the person picked
const wait = ref<number | null>(null)
watch([itemId, staffId, gender], async () => {
  wait.value = null
  if (!itemId.value) return
  const p = new URLSearchParams({ item: String(itemId.value), staff: String(staffId.value || ''), gender: staffId.value ? '' : gender.value })
  try { wait.value = (await get<{ minutes: number }>(`/queue/${encodeURIComponent(props.slug)}/service-wait?${p}`)).minutes } catch { wait.value = null }
})
const stateText = (s: { state: string; waiting: number; minutes: number }) =>
  s.state === 'later' ? t('bk.tk.later') : s.waiting ? t('bk.tk.ahead', { n: s.waiting, m: s.minutes }) : s.state === 'free' ? t('bk.tk.free') : t('bk.tk.busy', { m: s.minutes })

// ---- "我到了": a guest who booked checks in here ----
interface Arrive { order_id: number; public_no: string; status: string; starts_at: string; services: string[]; staff: string[]; token: string }
const bookings = ref<Arrive[] | null>(null), arrived = ref(0)
async function loadBookings() {
  if (!svc.value || !(await loadCustomer()) || !customer.verified) return
  try { bookings.value = (await get<{ bookings: Arrive[] }>(`/stores/${encodeURIComponent(props.slug)}/arrive`)).bookings } catch { bookings.value = null }
}
watch(svc, v => { if (v && bookings.value === null) void loadBookings() })
async function arrive(b: Arrive) {
  busy.value = true; error.value = ''
  try {
    bookings.value = (await post<{ bookings: Arrive[] }>(`/stores/${encodeURIComponent(props.slug)}/arrive/${b.order_id}`)).bookings
    arrived.value = b.order_id
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'NOT_CONFIRMED' ? t('bk.tk.not_confirmed')
      : e instanceof ApiError && e.code === 'TABLE_AT_DESK' ? t('bk.tk.table_at_desk') : qErr(e)
  }
  busy.value = false
}
const hmOf = (iso: string) => new Date(iso).toLocaleTimeString(locale.value, { hour: '2-digit', minute: '2-digit' })

// one key for the same form: pressing again after a lost answer gets back
// the number taken, with its link (review 5b80f72 F02-19)
const takeKeys = stableKey(keeper('session'), 'queue-take:' + props.slug)
// the guest's number (optional), checked as the server does (PhoneInput)
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null)
async function take() {
  if (!people.value || !agree.value || (serviceMode.value && !itemId.value)) return
  if (phone.value && phoneBox.value && !phoneBox.value.check()) return
  busy.value = true
  error.value = ''
  try {
    const svcPart = serviceMode.value ? { item_id: itemId.value, staff_id: staffId.value, gender: staffId.value ? '' : gender.value } : {}
    const body = { people: people.value, phone: phone.value, client: guestClient(), lang: locale.value, ...svcPart }
    const r = await post<{ token: string }>(`/queue/${encodeURIComponent(props.slug)}/tickets`, body, { 'Idempotency-Key': takeKeys.for(body) })
    takeKeys.done()
    saveToken(props.slug, r.token)
    void router.replace(`/q/t/${r.token}`)
  } catch (e) {
    const tok = savedToken(props.slug)
    if (e instanceof ApiError && e.code === 'QUEUE_HAS_TICKET' && tok) { void router.replace(`/q/t/${tok}`); return }
    if (e instanceof ApiError && isPhoneCheck(e.code) && phoneBox.value) phoneBox.value.showError(e.code, e.details)
    else error.value = qErr(e)
  }
  busy.value = false
}
</script>

<template>
  <div class="warm qg">
    <header class="qg-top">
      <div class="row">
        <img v-small="80" v-if="q?.logo" class="av" :src="q.logo" alt="" />
        <div v-else class="av">{{ store.slice(0, 1) || '·' }}</div>
        <div class="grow"><h1 data-testid="qg-store">{{ store || t('qu.g.title') }}</h1>
          <small>{{ q ? (canTake ? t('qu.g.open') : t('qu.g.closed')) : '' }}</small></div>
        <LangButton class="qg-lang" />
      </div>
    </header>
    <main class="qg-body">
      <div v-if="missing" class="pcard center">{{ t('qu.g.notfound') }}</div>
      <template v-else-if="q">
        <div v-if="q?.preparing" class="pcard warnbox" data-testid="qg-soon">{{ t('tb.soon') }}</div>
        <div v-else-if="!canTake" class="pcard warnbox" data-testid="qg-closed">{{ t('qu.g.closed') }}</div>
        <section v-if="svc" class="pcard" data-testid="qg-arrive">
          <h2>{{ t('bk.tk.booked') }}</h2>
          <template v-if="bookings && bookings.length">
            <div v-for="b in bookings" :key="b.order_id" class="bk" data-testid="qg-booking" :data-no="b.public_no">
              <div class="grow"><b>{{ hmOf(b.starts_at) }}</b> {{ b.services.join(' + ') }}<small v-if="b.staff.length"> · {{ b.staff.join('、') }}</small></div>
              <span v-if="b.status === 'arrived' || arrived === b.order_id" class="ok" data-testid="qg-arrived">{{ t('bk.tk.arrived') }}</span>
              <button v-else class="pbtn sm" :disabled="busy" data-testid="qg-arrive-go" @click="arrive(b)">{{ t('bk.tk.here') }}</button>
            </div>
            <router-link v-if="arrived" class="lnk" :to="`/o/${bookings.find(b => b.order_id === arrived)?.token}`">{{ t('bk.tk.see_order') }} ›</router-link>
          </template>
          <p v-else-if="bookings" class="muted">{{ t('bk.tk.none_today') }}</p>
          <router-link v-else-if="customer.loaded && !customer.verified" class="lnk" :to="loginRoute(route.fullPath, slug)">{{ t('bk.tk.login') }} ›</router-link>
        </section>
        <div v-if="both" class="modes">
          <button :class="{ on: mode === 'table' }" data-testid="qg-mode-table" @click="mode = 'table'">{{ t('bk.tk.mode_table') }}</button>
          <button :class="{ on: mode === 'service' }" data-testid="qg-mode-service" @click="mode = 'service'">{{ t('bk.tk.mode_service') }}</button>
        </div>
        <template v-if="serviceMode && svc">
          <section class="pcard" data-testid="qg-svc">
            <h2>{{ t('bk.tk.what') }}</h2>
            <button v-for="it in svc.items" :key="it.id" class="pick" :class="{ on: itemId === it.id }" data-testid="qg-item" :data-name="it.name" @click="itemId = it.id">
              <span class="grow">{{ pick(it.name, it.name_en) }}</span><small>{{ t('bk.dk.mins', { n: it.minutes }) }}</small></button>
            <p v-if="!svc.items.length" class="muted">{{ t('bk.tk.no_items') }}</p>
          </section>
          <section v-if="itemId" class="pcard">
            <h2>{{ t('bk.tk.who', { word: pick(svc.staff_word, svc.staff_word_en) || t('bk.staff_word') }) }}</h2>
            <button class="pick" :class="{ on: !staffId }" data-testid="qg-anyone" @click="staffId = 0">
              <span class="grow">{{ t('bk.dk.anyone') }}</span><small>{{ svc.anyone ? t('bk.tk.ahead', { n: svc.anyone, m: svc.any_minutes }) : t('bk.tk.free') }}</small></button>
            <div v-if="!staffId && svc.gender_pick" class="gen">
              <button :class="{ on: gender === '' }" @click="gender = ''">{{ t('bk.tk.any_gender') }}</button>
              <button :class="{ on: gender === 'f' }" data-testid="qg-gender-f" @click="gender = 'f'">{{ t('bk.tk.female') }}</button>
              <button :class="{ on: gender === 'm' }" @click="gender = 'm'">{{ t('bk.tk.male') }}</button>
            </div>
            <button v-for="s in svcStaff" :key="s.id" class="pick" :class="{ on: staffId === s.id }" data-testid="qg-staff" :data-name="s.name" @click="staffId = s.id">
              <img v-if="s.photo" class="ph" :src="s.photo" alt="" /><span v-else class="ph">{{ s.name.slice(0, 1) }}</span>
              <span class="grow">{{ s.name }}<small v-if="s.level_name"> · {{ s.level_name }}</small></span><small>{{ stateText(s) }}</small></button>
            <p v-if="wait !== null" class="est" data-testid="qg-wait">{{ wait ? t('bk.tk.wait', { n: wait }) : t('bk.tk.wait_now') }}</p>
          </section>
        </template>
        <section v-if="!serviceMode" class="pcard">
          <h2>{{ t('qu.g.lines') }}</h2>
          <div v-for="g in q.groups" :key="g.id" class="gl" :class="{ on: fits?.id === g.id }">
            <span class="l">{{ g.letter }}</span>{{ groupName(g) }} <small>{{ groupRange(g) }}</small>
            <em v-if="g.waiting">{{ t('qu.g.waiting_n', { n: g.waiting }) + ' · ' + estText(g.est_minutes) }}</em><em v-else>{{ t('qu.g.line_none') }}</em>
          </div>
        </section>
        <section v-if="canTake && (!serviceMode || itemId)" class="pcard">
          <h2>{{ t(serviceMode ? 'bk.tk.people' : 'qu.g.people') }}</h2>
          <div class="ppg">
            <button v-for="n in (serviceMode ? 6 : 12)" :key="n" :class="{ on: people === n }" :data-testid="'qg-p' + n" @click="people = n; more = false">{{ n }}</button>
          </div>
          <div v-if="!serviceMode" class="morep">
            <button class="lnk" :class="{ on: more }" @click="more = true; if (people <= 12) people = 13">{{ t('qu.t.more') }}</button>
            <input v-if="more" v-model.number="people" type="number" min="13" max="99" inputmode="numeric" />
          </div>
          <h2 class="mt">{{ t('qu.t.phone') }} <small>{{ t('qu.g.phone_hint') }}</small></h2>
          <PhoneInput ref="phoneBox" v-model="phone" class="qg-phone" :country="q?.country || 'PH'" :label="t('qu.t.phone')" testid="qg-phone" />
          <label class="agree"><input v-model="agree" type="checkbox" data-testid="qg-agree" /> {{ t('qu.g.agree', { n: q.settings.requeue_after }) }}</label>
          <p v-if="error" class="err" data-testid="qg-error">{{ error }}</p>
          <button class="pbtn" :disabled="busy || !people || !agree || (serviceMode && !itemId)" data-testid="qg-take" @click="take">{{ t('qu.g.take') }}</button>
        </section>
      </template>
    </main>
  </div>
</template>

<style scoped>
.qg { min-height: 100vh; min-height: 100dvh; }
.qg-top { background: var(--red-bg); color: #fff; padding: 18px 16px 16px; }
.qg-top .row { display: flex; align-items: center; gap: 10px; max-width: 560px; margin: 0 auto; }
.av { width: 44px; height: 44px; border-radius: 12px; background: var(--gold); color: var(--red-deep); font-weight: 900; display: grid; place-items: center; font-size: 20px; object-fit: cover; flex: none; }
.qg-top h1 { margin: 0; font-size: 17px; } .qg-top small { color: var(--gold-soft); font-size: 12.5px; }
.grow { flex: 1; min-width: 0; }
.qg-lang { color: #fff; }
.qg-body { padding: 14px; display: flex; flex-direction: column; gap: 12px; max-width: 560px; margin: 0 auto; }
.pcard { background: var(--paper); border: 1px solid var(--line); border-radius: 14px; padding: 12px 14px; }
.pcard.center { text-align: center; padding: 30px; color: var(--muted); }
.warnbox { background: #fff3e6; border-color: #e8b27a; color: #a2510a; font-weight: 700; text-align: center; }
.pcard h2 { margin: 0 0 8px; font-size: 15px; } .pcard h2 small { color: var(--muted); font-weight: 500; font-size: 12px; }
.pcard h2.mt { margin-top: 14px; }
.gl { display: flex; align-items: center; gap: 8px; padding: 7px 0; font-size: 13.5px; border-top: 1px dashed #eadbc5; flex-wrap: wrap; }
.gl:first-of-type { border-top: 0; }
.gl.on { color: var(--red); font-weight: 700; }
.gl .l { width: 22px; height: 22px; border-radius: 6px; background: var(--red); color: #fff; font-weight: 800; display: grid; place-items: center; font-size: 12px; }
.gl small { color: var(--muted); } .gl em { font-style: normal; margin-inline-start: auto; color: var(--muted); }
.ppg { display: grid; grid-template-columns: repeat(6, 1fr); gap: 6px; }
.ppg button { height: 42px; border-radius: 10px; border: 1.5px solid var(--line); background: #fff; font-weight: 800; font-size: 16px; color: var(--ink); cursor: pointer; }
.ppg button.on { background: var(--red); color: #fff; border-color: var(--red); }
.morep { display: flex; align-items: center; gap: 10px; margin-top: 8px; }
.lnk { border: 0; background: none; color: var(--red); font-weight: 700; padding: 4px 0; cursor: pointer; }
.morep input { width: 90px; }
.pin { width: 100%; }
.agree { display: flex; gap: 8px; align-items: flex-start; font-size: 13px; color: var(--muted); margin: 12px 0; line-height: 1.5; }
.err { color: #b42318; font-weight: 700; margin: 0 0 10px; }
.pbtn { width: 100%; background: var(--red); color: #fff; border: 0; border-radius: 999px; padding: 13px; font-weight: 800; font-size: 16px; cursor: pointer; }
.pbtn:disabled { opacity: .5; cursor: default; }
.pbtn.sm { width: auto; padding: 7px 14px; font-size: 13.5px; }
.bk { display: flex; align-items: center; gap: 10px; padding: 8px 0; border-top: 1px dashed #eadbc5; font-size: 13.5px; }
.bk:first-of-type { border-top: 0; }
.bk small { color: var(--muted); }
.ok { color: #1f7a3f; font-weight: 700; }
.modes { display: grid; grid-template-columns: 1fr 1fr; gap: 6px; background: var(--paper); border: 1px solid var(--line); border-radius: 12px; padding: 4px; }
.modes button, .gen button { border: 0; background: none; border-radius: 9px; padding: 9px; font-weight: 700; color: var(--muted); cursor: pointer; }
.modes button.on, .gen button.on { background: var(--red); color: #fff; }
.pick { display: flex; align-items: center; gap: 10px; width: 100%; border: 1.5px solid var(--line); background: #fff; border-radius: 10px; padding: 10px 12px; margin-top: 6px; text-align: start; cursor: pointer; font: inherit; color: var(--ink); }
.pick.on { border-color: var(--red); background: #fff6f3; }
.pick small { color: var(--muted); font-size: 12px; }
.ph { width: 30px; height: 30px; border-radius: 50%; object-fit: cover; background: var(--gold-soft); display: grid; place-items: center; font-weight: 800; color: var(--red-deep); flex: none; }
.gen { display: flex; gap: 4px; margin: 6px 0; }
.gen button { border: 1px solid var(--line); background: #fff; flex: 1; }
.est { color: var(--red); font-weight: 700; margin: 10px 0 0; }
.muted { color: var(--muted); }
</style>
