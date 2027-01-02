<script setup lang="ts">
// One applicant to a person's job (docs/OPEN_HIRING_DESIGN.md §9, 效果图
// 06): the card as they sent it, their note and phone, the conversation, and
// what to do: an interview at the place of work, a place to meet or a public
// place (§8), not a match, hired, ask for the phone. The store's desk, for a
// person.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { t } from '../../i18n'
import { REJECT_REASONS, appAbout, appName, type StoreApplication } from '../../hiring'
import { statusName } from '../../jobs'
import type { MeetSpot } from '../../market'
import { hiringDeal, myHiringApp, myHiringAskPhone, myHiringHire, myHiringInterview, myHiringMeetSpots, myHiringReject, personHireError } from '../../personHire'
import DealChat from './DealChat.vue'
import SeekerCardFace from './SeekerCardFace.vue'

const props = defineProps<{ id: number }>()
const emit = defineEmits<{ changed: [] }>()
const app = ref<StoreApplication | null>(null)
const error = ref(''), busy = ref(false)

// numbered: an answer for the applicant shown before is dropped (F11b-1)
let seq = 0
async function load() {
  const n = ++seq, id = props.id
  try {
    const a = await myHiringApp(id)
    if (n === seq && id === props.id) { app.value = a; error.value = '' }
  } catch (e) { if (n === seq) error.value = personHireError(e) }
}
// Another applicant: their own places to meet, and no sheet left open from
// the one before (F11b-6).
watch(() => props.id, () => {
  app.value = null; spots.value = null
  iv.open = false; rj.open = false; hiring.value = false
  void load()
})
onMounted(load)
defineExpose({ load, error })

const at = computed(() => hiringDeal(props.id))
const card = computed(() => app.value?.card ?? null)
const asking = computed(() => app.value?.status === 'asking') // they only asked: no card, and nothing to decide
const ended = computed(() => ['hired', 'rejected', 'withdrawn', 'closed'].includes(app.value?.status ?? ''))
// the applicant asked to meet first at a meeting point
const wantsMeet = computed(() => app.value?.interview?.reply === 'meet')

// act answers whether the step itself went through: a reading after it that
// fails does not keep the sheet open to send it twice (F11b-16)
async function act(f: () => Promise<unknown>): Promise<boolean> {
  busy.value = true; error.value = ''
  let ok = false
  try { await f(); ok = true } catch (e) { error.value = personHireError(e) }
  if (ok) { emit('changed'); await load() }
  busy.value = false
  return ok
}

// the interview: at the place of work, a place to meet near it, or a public place
const iv = reactive({ open: false, at: '', who: '', bring: '', place: 'work' as 'work' | 'meet' | 'public', spot: 0, name: '' })
const spots = ref<MeetSpot[] | null>(null)
async function newInterview() {
  const d = new Date(Date.now() + 86400000)
  const pad = (n: number) => String(n).padStart(2, '0')
  iv.at = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T15:00`
  iv.who = ''; iv.bring = ''; iv.name = ''; iv.place = wantsMeet.value ? 'meet' : 'work'; iv.spot = 0; iv.open = true
  const id = props.id
  if (!spots.value) {
    const got = (await myHiringMeetSpots(id).catch(() => ({ spots: [] as MeetSpot[] }))).spots
    if (id !== props.id) return
    spots.value = got
  }
  if (iv.place === 'meet' && spots.value.length) iv.spot = spots.value[0].id
}
const ivReady = computed(() => !!iv.at && (iv.place === 'work' || (iv.place === 'meet' ? !!iv.spot : !!iv.name.trim())))
async function sendInterview() {
  if (!ivReady.value) return
  if (await act(() => myHiringInterview(props.id, {
    at: new Date(iv.at).toISOString(), who: iv.who.trim(), bring: iv.bring.trim(), place: iv.place,
    spot: iv.place === 'meet' ? iv.spot : undefined, place_name: iv.place === 'public' ? iv.name.trim() : undefined,
  }))) iv.open = false
}
const rj = reactive({ open: false, reason: '' })
async function sendReject() {
  if (await act(() => myHiringReject(props.id, rj.reason))) rj.open = false
}
const hiring = ref(false)
async function hire() {
  if (await act(() => myHiringHire(props.id))) hiring.value = false
}
</script>

<template>
  <div class="hd" data-testid="hiring-desk">
    <div v-if="error" class="banner bad" data-testid="hd-error">{{ error }}</div>
    <div v-if="!app" class="muted">{{ error ? '' : t('loading') }}</div>
    <template v-else>
      <div class="who" data-testid="hd-open" :data-status="app.status">
        <div class="grow"><b class="nm">{{ appName(app) }}</b>
          <div class="small muted">{{ appAbout(app) }} · <span class="st">{{ statusName(app.status) }}</span>
            <template v-if="app.reject_reason"> · {{ t('hr.a.reason', { reason: t('hr.rj.' + app.reject_reason) }) }}</template></div></div>
      </div>
      <div v-if="!ended && !asking" class="acts">
        <button type="button" class="btn small" :disabled="busy" data-testid="hd-interview" @click="newInterview">📅 {{ t('hr.a.do_interview') }}</button>
        <button type="button" class="btn small" :disabled="busy" data-testid="hd-reject" @click="rj.open = true; rj.reason = ''">{{ t('hr.a.do_reject') }}</button>
        <button type="button" class="btn primary small" :disabled="busy" data-testid="hd-hire" @click="hiring = true">{{ t('hr.a.do_hire') }}</button>
      </div>
      <p v-if="wantsMeet && !ended" class="banner warn small" data-testid="hd-wants-meet">{{ t('dl.ev.interview_meet') }}</p>
      <p v-if="asking" class="banner info small" data-testid="hd-only-asked">{{ t('hr.a.only_asked') }}</p>
      <SeekerCardFace v-else-if="card" :card="card" short data-testid="hd-card" />
      <dl v-if="!asking" class="kv">
        <template v-if="app.note"><dt>{{ t('hr.a.note') }}</dt><dd>{{ app.note }}</dd></template>
        <dt>{{ t('hr.a.phone') }}</dt>
        <dd><template v-if="app.phone"><a :href="'tel:' + app.phone" data-testid="hd-phone">{{ app.phone }}</a></template>
          <template v-else>{{ t('hr.a.no_phone') }} <button v-if="!ended" type="button" class="btn link small" :disabled="busy" data-testid="hd-ask-phone" @click="act(() => myHiringAskPhone(id))">{{ t('hr.a.ask_phone') }}</button></template></dd>
        <template v-if="app.permit === 'have' && app.permit_ok"><dt></dt><dd class="small okc">✓ {{ t('hr.a.permit_ok') }}</dd></template>
      </dl>
      <DealChat v-if="app.deal" :deal="app.deal" side="store" person :at="at" :typing-key="`hiring:${app.id}`" :title="appName(app)" @changed="load" />
    </template>

    <div v-if="iv.open" class="sheet-mask hdm" @click.self="iv.open = false">
      <form class="sheet" data-testid="hd-iv-sheet" @submit.prevent="sendInterview">
        <div class="sheet-head"><b>{{ t('hr.iv.title') }}</b></div>
        <div class="sheet-body fm">
          <label class="f"><span>{{ t('hr.iv.at') }}</span><input v-model="iv.at" type="datetime-local" required data-testid="hd-iv-at" /></label>
          <div class="f"><span>{{ t('hp.iv.where') }}</span>
            <label class="opt" :class="{ on: iv.place === 'work' }"><input v-model="iv.place" type="radio" value="work" data-place="work" />
              <span><b>{{ t('hp.iv.work') }}</b><small>{{ t('hp.iv.work_sub') }}</small></span></label>
            <label class="opt" :class="{ on: iv.place === 'meet' }"><input v-model="iv.place" type="radio" value="meet" data-place="meet" @change="!iv.spot && spots?.length && (iv.spot = spots[0].id)" />
              <span><b>{{ t('hp.iv.meet') }}</b><small>{{ t('hp.iv.meet_sub') }}</small></span></label>
            <div v-if="iv.place === 'meet'" class="spots" data-testid="hd-spots">
              <p v-if="spots && !spots.length" class="small muted">{{ t('hp.iv.no_spots') }}</p>
              <label v-for="s in spots ?? []" :key="s.id" class="spot" :class="{ on: iv.spot === s.id }"><input v-model="iv.spot" type="radio" :value="s.id" :data-spot="s.id" />
                <span><b>🏪 {{ s.name }}</b><small>{{ s.address }}<template v-if="s.km != null"> · {{ s.km.toFixed(1) }} km</template></small></span></label>
            </div>
            <label class="opt" :class="{ on: iv.place === 'public' }"><input v-model="iv.place" type="radio" value="public" data-place="public" />
              <span><b>{{ t('hp.iv.public') }}</b></span></label>
            <input v-if="iv.place === 'public'" v-model="iv.name" maxlength="60" :placeholder="t('hp.iv.public_ph')" data-testid="hd-iv-public" />
          </div>
          <label class="f"><span>{{ t('hr.iv.who') }}</span><input v-model="iv.who" maxlength="30" :placeholder="t('hp.iv.who_ph')" data-testid="hd-iv-who" /></label>
          <label class="f"><span>{{ t('hr.iv.bring') }}</span><input v-model="iv.bring" maxlength="100" :placeholder="t('hp.iv.bring_ph')" /></label>
          <div v-if="error" class="banner bad small">{{ error }}</div>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="busy || !ivReady" data-testid="hd-iv-send">{{ t('hr.iv.send') }}</button></div>
      </form>
    </div>
    <div v-if="rj.open" class="sheet-mask hdm" @click.self="rj.open = false">
      <form class="sheet" data-testid="hd-reject-sheet" @submit.prevent="sendReject">
        <div class="sheet-head"><b>{{ t('hr.rj.title') }}</b></div>
        <div class="sheet-body">
          <p class="small muted">{{ t('hr.rj.hint') }}</p>
          <div class="reasons"><label v-for="r in REJECT_REASONS" :key="r" :class="{ on: rj.reason === r }"><input v-model="rj.reason" type="radio" :value="r" :data-reason="r" /> {{ t('hr.rj.' + r) }}</label></div>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="busy" data-testid="hd-reject-send">{{ t('hr.rj.send') }}</button></div>
      </form>
    </div>
    <div v-if="hiring && app" class="sheet-mask hdm" @click.self="hiring = false">
      <div class="sheet" data-testid="hd-hire-sheet">
        <div class="sheet-head"><b>{{ t('hp.h.title', { name: card?.name ?? '' }) }}</b></div>
        <div class="sheet-body"><p class="small">{{ t('hp.h.note', { name: card?.name ?? '' }) }}</p></div>
        <div class="sheet-foot"><button type="button" class="btn primary block" :disabled="busy" data-testid="hd-hire-go" @click="hire">{{ t('hr.h.go_only') }}</button></div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.hd { display: grid; gap: 12px; min-width: 0; }
.who { display: flex; gap: 12px; align-items: center; }
.grow { flex: 1; min-width: 0; }
.nm { font-size: 18px; }
.st { color: var(--red, #9b1c1c); font-weight: 600; }
.acts { display: flex; gap: 8px; flex-wrap: wrap; }
.kv { display: grid; grid-template-columns: 72px minmax(0, 1fr); gap: 6px 10px; margin: 0; padding: 10px 12px; border-radius: 10px; background: #fbf6ee; font-size: 14px; }
.kv dt { color: var(--muted); }
.kv dd { margin: 0; }
.okc { color: #2f7a2a; }
.hdm { z-index: 85; }
.hdm .sheet { max-height: 92vh; display: flex; flex-direction: column; }
.hdm .sheet-body { overflow-y: auto; }
.fm { display: grid; gap: 10px; }
.f { display: grid; gap: 6px; }
.f > span { font-weight: 600; font-size: 14px; }
.f input:not([type=radio]) { font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 7px 10px; min-width: 0; }
.opt, .spot { display: flex; gap: 10px; align-items: flex-start; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; cursor: pointer; }
.opt.on, .spot.on { border-color: var(--red, #9b1c1c); background: #fff3ee; }
.opt input, .spot input { margin-top: 3px; accent-color: var(--red, #9b1c1c); }
.opt span, .spot span { display: grid; gap: 2px; min-width: 0; }
.opt small, .spot small { color: var(--muted); font-size: 12px; overflow-wrap: anywhere; }
.spots { display: grid; gap: 6px; padding-inline-start: 18px; }
.reasons { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
.reasons label { display: flex; align-items: center; gap: 6px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; cursor: pointer; }
.reasons label.on { border-color: var(--red, #9b1c1c); color: var(--red, #9b1c1c); }
</style>
