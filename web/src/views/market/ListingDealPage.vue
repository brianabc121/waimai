<script setup lang="ts">
// The conversation of a listing (docs/SECONDHAND_JOBS_DESIGN.md §6.4,
// screen 05): who it is with, the listing pinned on top, the messages, and
// below them a picture or the card to meet. Hints of new messages come over
// the customer's stream; the page reads itself again.
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { intlTag, t } from '../../i18n'
import { useLive } from '../../live'
import { RATINGS, REVIEW_REPORT_REASONS, dealSide, listingDeal, marketError, meetSpots, phaseName, priceText, proposeMeet, replyMeet, reportReview, reviewDeal,
  sendDealPhoto, type ListingDealView, type MeetSpot, type Rating } from '../../market'
import { personPath, postPhoto } from '../../plaza'
import { pinPrice, type ViewingDo } from '../../homesNav'
import { avatarOf, type PostFace } from '../../posts'
import { clientId } from '../../riderChat'
import DealChat from '../jobs/DealChat.vue'
import { aboutPath, showAbout } from '../../im/pane'
import { cached, keep } from '../../im/local'
import MePage from '../me/MePage.vue'
import SoldSheet from './SoldSheet.vue'

const props = defineProps<{ id: string }>()
const router = useRouter()
const id = Number(props.id)
const at = dealSide(id)
const v = ref<ListingDealView | null>(null)
const error = ref(''), busy = ref(false), note = ref('')
const meeting = ref(false), selling = ref(false)
const meet = ref({ at: '', place: '', spot: 0 })
const spots = ref<MeetSpot[]>([])

async function load() {
  try { v.value = await listingDeal(id); error.value = ''; void keep('ldeal:' + id, JSON.parse(JSON.stringify(v.value))) } catch (e) { error.value = marketError(e) }
}
const ready = ref(false)
// as this device kept it, at once; then the server's (docs/IM_UX_DESIGN.md §8)
onMounted(async () => {
  const kept = await cached<ListingDealView>('ldeal:' + id)
  if (kept && !v.value) v.value = kept
  await load(); ready.value = true
  // the stream opens once the page is read: useLive asked before that and
  // heard nothing (the page only read itself every 30 s)
  live.reconnect()
})
// a hint about another conversation reads nothing here; one that is well is not asked by the clock (docs/IM_PERF_DESIGN.md LT7)
const live = useLive(() => ready.value ? '/customer/events' : null, load, { quiet: true, told: () => !error.value, whole: 2 * 60_000, about: c => c === `deal:${id}` })

const writable = computed(() => !!v.value && v.value.open && !v.value.blocked && !v.value.blocked_me)
const pin = computed(() => v.value?.kind === 'house' ? undefined : v.value?.listing)
// a home's conversation (docs/HOMES_DESIGN.md FY33): no meeting card, no sold, no reviews
const house = computed(() => v.value?.kind === 'house' ? v.value.house : undefined)
const pic = (f: PostFace) => avatarOf(f)
const say = (s: string) => { note.value = s; window.setTimeout(() => { note.value = '' }, 3200) }

async function act(f: () => Promise<unknown>) {
  busy.value = true
  try { await f(); await load() } catch (e) { say(marketError(e)) }
  busy.value = false
}
async function addPhoto(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  await act(async () => {
    const p = await postPhoto(file).catch(() => { throw new Error(t('xz.e.photo')) })
    await sendDealPhoto(id, p, clientId())
  })
}
function openMeet() {
  const d = new Date(Date.now() + 24 * 3600000)
  d.setMinutes(0, 0, 0)
  const pad = (n: number) => String(n).padStart(2, '0')
  meet.value = { at: `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:00`, place: '', spot: 0 }
  meetError.value = ''
  meeting.value = true
  // the stores near that are a place to meet (§6.5): suggested, never required
  meetSpots(id).then(r => { spots.value = r.spots }).catch(() => { spots.value = [] })
}
function pickSpot(s: MeetSpot) {
  if (meet.value.spot === s.id) { meet.value.spot = 0; meet.value.place = ''; return }
  meet.value.spot = s.id
  meet.value.place = s.name
}
// The sheet stays open, with what was filled in, until the server takes it;
// what it says no to shows in the sheet (F11b-19).
const meetError = ref(''), meetBusy = ref(false)
async function sendMeet() {
  if (!meet.value.at || !meet.value.place.trim() || meetBusy.value) return
  const spot = spots.value.find(s => s.id === meet.value.spot && s.name === meet.value.place.trim()) ? meet.value.spot : 0
  meetBusy.value = true; meetError.value = ''
  try {
    await proposeMeet(id, new Date(meet.value.at).toISOString(), meet.value.place.trim(), clientId(), spot)
    meeting.value = false
    await load()
  } catch (e) { meetError.value = marketError(e) } finally { meetBusy.value = false }
}

// the reviews after the sale (§6.7)
const rv = ref<{ rating: Rating | ''; body: string }>({ rating: '', body: '' })
const review = computed(() => v.value?.review)
const dayOf = (iso?: string) => iso ? new Date(iso).toLocaleDateString(intlTag(), { month: 'short', day: 'numeric' }) : ''
async function sendReview() {
  if (!rv.value.rating) return
  const r = rv.value.rating
  await act(() => reviewDeal(id, r, rv.value.body.trim()))
}
const reporting = ref(false), reportWhy = ref(''), reported = ref(false)
async function sendReport() {
  const r = review.value?.theirs
  if (!r || !reportWhy.value) return
  try { await reportReview(r.id, reportWhy.value, ''); reported.value = true; reporting.value = false } catch (e) { say(marketError(e)) }
}
const answerMeet = (msg: number, ok: boolean) => act(() => replyMeet(id, msg, ok))
// 约看房's card in a home's conversation (FY35): its words load with it
async function answerViewing(vid: number, what: ViewingDo, when: string, why: string, done?: () => void) {
  if (busy.value) return
  busy.value = true
  let said: ((e: unknown) => string) | undefined
  try {
    const m = await import('../../homesMore')
    said = m.moreError
    await m.answerViewing(vid, what, when || undefined, why)
    done?.()
    await load()
  } catch (e) { say(said ? said(e) : t('load_failed')) }
  busy.value = false
}
</script>

<template>
  <MePage :title="v ? v.other.name : t('xz.deal')" back="/messages">
    <template #right><a class="btn link small ab-open" :href="aboutPath('deal', Number(id))" :aria-label="t('ix.ab_title')" :title="t('ix.ab_title')" data-testid="chat-who" @click.prevent="showAbout(router, 'deal', Number(id))">
      <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="9" /><path d="M12 11v6M12 7.5v.5" /></svg></a></template>
    <div v-if="error" class="banner bad" data-testid="ldeal-error">{{ error }}</div>
    <div v-if="!v" class="muted">{{ error ? '' : t('loading') }}</div>
    <template v-else>
      <div class="card who" data-testid="ldeal" :data-side="v.side">
        <router-link v-if="v.other.handle" :to="personPath(v.other.handle)" class="face">
          <img v-if="pic(v.other)" :src="pic(v.other)" alt="" class="ava" /><span v-else class="ava ph">{{ [...v.other.name][0] }}</span>
        </router-link>
        <span v-else class="ava ph">{{ [...v.other.name][0] }}</span>
        <router-link v-if="house && !house.gone" :to="`/homes/${house.code}`" class="pin" data-testid="ldeal-pin" data-kind="house">
          <img v-if="house.cover" v-small="60" :src="house.cover.url" alt="" />
          <span class="grow"><b>{{ house.title }}</b>
            <span><em>{{ pinPrice(house) }}</em> <small class="ph" :data-phase="house.phase">{{ t('fy.pin.ph.' + house.phase) }}</small></span></span>
        </router-link>
        <span v-else-if="house" class="pin gone">{{ t('fy.pin.gone') }}</span>
        <router-link v-else-if="pin && !pin.gone" :to="`/market/${pin.id}`" class="pin" data-testid="ldeal-pin">
          <img v-if="pin.cover" v-small="60" :src="pin.cover.url" alt="" />
          <span class="grow"><b>{{ pin.title }}</b>
            <span><em :class="{ free: pin.free }">{{ priceText(pin) }}</em> <small class="ph" :data-phase="pin.phase">{{ pin.sold_to_me ? t('xz.sold_you') : phaseName(pin.phase) }}</small></span></span>
        </router-link>
        <span v-else class="pin gone">{{ t('xz.gone') }}</span>
        <span class="side small muted">{{ v.side === 'seller' ? t(house ? 'fy.you_lister' : 'xz.you_seller') : '' }}</span>
      </div>
      <div class="card chat">
        <DealChat :deal="v" side="customer" :at="at" :draft-key="`deal:${id}`" :typing-key="`deal:${id}`" :title="v.other.name" @changed="load" @meet="answerMeet" @viewing="answerViewing" />
        <div v-if="writable" class="tools">
          <label class="tool" data-testid="ldeal-photo"><input type="file" accept="image/*" hidden data-testid="ldeal-photo-input" :disabled="busy" @change="addPhoto" />🖼 <span>{{ t('xz.photo') }}</span></label>
          <button v-if="!house" type="button" class="tool" :disabled="busy" data-testid="ldeal-meet" @click="openMeet">📅 <span>{{ t('xz.meet') }}</span></button>
          <button v-if="v.side === 'seller' && pin && (pin.phase === 'selling' || pin.phase === 'reserved')" type="button" class="tool" data-testid="ldeal-sold" @click="selling = true">✓ <span>{{ t('xz.sold') }}</span></button>
        </div>
      </div>
      <!-- what sellers said of this buyer, for the seller only (§6.7) -->
      <p v-if="v.side === 'seller' && v.buyer" class="small muted rec" data-testid="ldeal-buyer-record">
        {{ v.buyer.bought || v.buyer.good + v.buyer.ok + v.buyer.bad ? t('xz.rv.record', { n: v.buyer.bought, good: v.buyer.good, ok: v.buyer.ok, bad: v.buyer.bad }) : t('xz.rv.record_none') }}</p>
      <!-- the reviews after the sale (§6.7) -->
      <div v-if="review" class="card rv" data-testid="ldeal-review">
        <template v-if="review.can">
          <b>{{ v.side === 'buyer' ? t('xz.rv.of_seller') : t('xz.rv.of_buyer') }}</b>
          <div class="rates">
            <button v-for="r in RATINGS" :key="r" type="button" class="rate" :class="[r, { on: rv.rating === r }]" :data-testid="'rv-' + r" @click="rv.rating = r">{{ t('xz.rv.' + r) }}</button>
          </div>
          <textarea v-model="rv.body" rows="2" maxlength="100" :placeholder="t('xz.rv.ph')" data-testid="rv-body"></textarea>
          <small class="muted">{{ t('xz.rv.until', { day: dayOf(review.until) }) }}<template v-if="v.side === 'seller'"> · {{ t('xz.rv.buyer_note') }}</template></small>
          <button type="button" class="btn primary" :disabled="!rv.rating || busy" data-testid="rv-send" @click="sendReview">{{ t('xz.rv.send') }}</button>
        </template>
        <div v-if="review.mine" class="line" data-testid="rv-mine"><span class="muted">{{ t('xz.rv.mine') }}</span>
          <i class="rt" :class="review.mine.rating">{{ t('xz.rv.' + review.mine.rating) }}</i> {{ review.mine.body }}</div>
        <div v-if="review.theirs" class="line" data-testid="rv-theirs"><span class="muted">{{ t('xz.rv.theirs') }}</span>
          <i class="rt" :class="review.theirs.rating">{{ t('xz.rv.' + review.theirs.rating) }}</i> {{ review.theirs.body }}
          <button v-if="!reported" type="button" class="btn link small" data-testid="rv-report" @click="reporting = !reporting">{{ t('xz.rv.report') }}</button>
          <small v-else class="muted">{{ t('xz.rv.reported') }}</small>
          <div v-if="reporting" class="rr">
            <label v-for="r in REVIEW_REPORT_REASONS" :key="r"><input v-model="reportWhy" type="radio" :value="r" /> {{ t('xz.rv.r.' + r) }}</label>
            <button type="button" class="btn small" :disabled="!reportWhy" data-testid="rv-report-send" @click="sendReport">{{ t('xz.report') }}</button>
          </div>
        </div>
      </div>
      <p class="small muted pr">{{ t('xz.safety_text') }}</p>
    </template>

    <div v-if="meeting" class="sheet-mask meetm" @click.self="meeting = false">
      <form class="sheet" data-testid="meet-sheet" @submit.prevent="sendMeet">
        <div class="sheet-head"><b>{{ t('xz.m.title') }}</b></div>
        <div class="sheet-body">
          <label class="fld"><span>{{ t('xz.m.at') }}</span><input v-model="meet.at" type="datetime-local" data-testid="meet-at" /></label>
          <label class="fld"><span>{{ t('xz.m.place') }}</span><input v-model="meet.place" maxlength="60" :placeholder="t('xz.m.place_ph')" data-testid="meet-place" /></label>
          <div v-if="spots.length" class="spots" data-testid="meet-spots">
            <span class="small muted">🏪 {{ t('xz.spot.near') }}</span>
            <button v-for="s in spots" :key="s.id" type="button" class="spot" :class="{ on: meet.spot === s.id }" data-testid="meet-spot" :data-id="s.id" @click="pickSpot(s)">
              <b>{{ s.name }}</b><small>{{ s.address }}<template v-if="s.km != null"> · {{ t('xz.spot.km', { km: s.km.toFixed(1) }) }}</template></small></button>
            <small class="muted">{{ t('xz.spot.hint') }}</small>
          </div>
          <p class="small muted">{{ t('xz.m.note') }}</p>
          <div v-if="meetError" class="banner bad small" data-testid="meet-error">{{ meetError }}</div>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="!meet.at || !meet.place.trim() || meetBusy" data-testid="meet-send">{{ t('xz.m.send') }}</button></div>
      </form>
    </div>
    <SoldSheet v-if="selling && pin" :id="pin.id" :title="pin.title" @close="selling = false" @done="selling = false; load()" />
    <div v-if="note" class="lnote" role="status" data-testid="ldeal-note">{{ note }}</div>
  </MePage>
</template>

<style scoped>
.who { display: flex; align-items: center; gap: 10px; }
.face { flex: none; }
.ava { width: 38px; height: 38px; border-radius: 50%; object-fit: cover; display: block; }
.ava.ph { display: grid; place-items: center; background: #3e8f73; color: #fff; font-size: 16px; }
.pin { flex: 1; min-width: 0; display: flex; align-items: center; gap: 10px; color: var(--ink); text-decoration: none; }
.pin img { flex: none; width: 48px; height: 48px; border-radius: 8px; object-fit: cover; }
.pin.gone { color: var(--muted); font-size: 14px; }
.grow { flex: 1; min-width: 0; display: grid; gap: 2px; }
.grow b { font-weight: 500; font-size: 14px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.grow em { font-style: normal; color: var(--red, #9b1c1c); font-weight: 700; }
.grow em.free { color: #b07a12; }
.ph { font-size: 11px; background: #e6f3ea; color: #23784b; border-radius: 5px; padding: 1px 6px; }
.ph[data-phase=reserved] { background: #fbe9c8; color: #9a5b00; }
.ph[data-phase=sold], .ph[data-phase=off], .ph[data-phase=expired] { background: #eee6da; color: #6b5a48; }
.side { flex: none; }
.chat { display: grid; gap: 8px; }
.tools { display: flex; gap: 14px; border-top: 1px solid #f0e6d8; padding-top: 8px; }
.tool { display: flex; align-items: center; gap: 4px; border: 0; background: none; color: #6b5a48; font: inherit; font-size: 14px; cursor: pointer; padding: 2px 0; }
.pr { text-align: center; line-height: 1.6; }
.meetm { z-index: 85; }
.fld { display: grid; gap: 4px; margin-bottom: 10px; }
.fld span { font-size: 13px; color: var(--muted); }
.fld input { font: inherit; font-size: 15px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; }
.spots { display: grid; gap: 6px; margin-bottom: 10px; }
.spot { display: grid; gap: 1px; text-align: start; border: 1px solid #ecdcc3; background: #fff; border-radius: 10px; padding: 7px 10px; font: inherit; cursor: pointer; }
.spot b { font-weight: 500; font-size: 14px; }
.spot small { color: var(--muted); font-size: 12px; }
.spot.on { border-color: var(--red, #9b1c1c); background: #fbf3ea; }
.rec { text-align: center; }
.rv { display: grid; gap: 8px; }
.rates { display: flex; gap: 8px; }
.rate { flex: 1; border: 1px solid #ecdcc3; background: #fff; border-radius: 999px; padding: 6px 0; font: inherit; font-size: 14px; cursor: pointer; }
.rate.on.good { background: #e6f3ea; border-color: #23784b; color: #23784b; }
.rate.on.ok { background: #fbe9c8; border-color: #9a5b00; color: #9a5b00; }
.rate.on.bad { background: #f6e0dc; border-color: #9b1c1c; color: #9b1c1c; }
.rv textarea { font: inherit; font-size: 14px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; resize: none; }
.rv .line { font-size: 14px; display: flex; flex-wrap: wrap; gap: 6px; align-items: baseline; }
.rt { font-style: normal; font-size: 12px; border-radius: 5px; padding: 0 6px; }
.rt.good { background: #e6f3ea; color: #23784b; } .rt.ok { background: #fbe9c8; color: #9a5b00; } .rt.bad { background: #f6e0dc; color: #9b1c1c; }
.rr { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; width: 100%; font-size: 13px; }
.lnote { position: fixed; left: 50%; bottom: calc(86px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 95; max-width: calc(100% - 32px); background: rgba(30, 20, 14, .88); color: #fff; padding: 9px 16px; border-radius: 10px; font-size: 14px; }
</style>
