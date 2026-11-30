<script setup lang="ts">
// The conversation of a listing (docs/SECONDHAND_JOBS_DESIGN.md §6.4,
// screen 05): who it is with, the listing pinned on top, the messages, and
// below them a picture or the card to meet. Hints of new messages come over
// the customer's stream; the page reads itself again.
import { computed, onMounted, ref } from 'vue'
import { t } from '../../i18n'
import { useLive } from '../../live'
import { dealSide, listingDeal, marketError, phaseName, priceText, proposeMeet, replyMeet, sendDealPhoto, type ListingDealView } from '../../market'
import { personPath, postPhoto } from '../../plaza'
import { avatarOf, type PostFace } from '../../posts'
import { clientId } from '../../riderChat'
import DealChat from '../jobs/DealChat.vue'
import MePage from '../me/MePage.vue'
import SoldSheet from './SoldSheet.vue'

const props = defineProps<{ id: string }>()
const id = Number(props.id)
const at = dealSide(id)
const v = ref<ListingDealView | null>(null)
const error = ref(''), busy = ref(false), note = ref('')
const meeting = ref(false), selling = ref(false)
const meet = ref({ at: '', place: '' })

async function load() {
  try { v.value = await listingDeal(id); error.value = '' } catch (e) { error.value = marketError(e) }
}
const ready = ref(false)
onMounted(async () => { await load(); ready.value = true })
useLive(() => ready.value ? '/customer/events' : null, load)

const writable = computed(() => !!v.value && v.value.open && !v.value.blocked && !v.value.blocked_me)
const pin = computed(() => v.value?.listing)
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
  meet.value = { at: `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:00`, place: '' }
  meeting.value = true
}
async function sendMeet() {
  if (!meet.value.at || !meet.value.place.trim()) return
  meeting.value = false
  await act(() => proposeMeet(id, new Date(meet.value.at).toISOString(), meet.value.place.trim(), clientId()))
}
const answerMeet = (msg: number, ok: boolean) => act(() => replyMeet(id, msg, ok))
</script>

<template>
  <MePage :title="v ? v.other.name : t('xz.deal')" back="/me/messages">
    <div v-if="error" class="banner bad" data-testid="ldeal-error">{{ error }}</div>
    <div v-if="!v" class="muted">{{ error ? '' : t('loading') }}</div>
    <template v-else>
      <div class="card who" data-testid="ldeal" :data-side="v.side">
        <router-link v-if="v.other.handle" :to="personPath(v.other.handle)" class="face">
          <img v-if="pic(v.other)" :src="pic(v.other)" alt="" class="ava" /><span v-else class="ava ph">{{ [...v.other.name][0] }}</span>
        </router-link>
        <span v-else class="ava ph">{{ [...v.other.name][0] }}</span>
        <router-link v-if="pin && !pin.gone" :to="`/market/${pin.id}`" class="pin" data-testid="ldeal-pin">
          <img v-if="pin.cover" :src="pin.cover.url" alt="" />
          <span class="grow"><b>{{ pin.title }}</b>
            <span><em :class="{ free: pin.free }">{{ priceText(pin) }}</em> <small class="ph" :data-phase="pin.phase">{{ pin.sold_to_me ? t('xz.sold_you') : phaseName(pin.phase) }}</small></span></span>
        </router-link>
        <span v-else class="pin gone">{{ t('xz.gone') }}</span>
        <span class="side small muted">{{ v.side === 'seller' ? t('xz.you_seller') : '' }}</span>
      </div>
      <div class="card chat">
        <DealChat :deal="v" side="customer" :at="at" @changed="load" @meet="answerMeet" />
        <div v-if="writable" class="tools">
          <label class="tool" data-testid="ldeal-photo"><input type="file" accept="image/*" hidden data-testid="ldeal-photo-input" :disabled="busy" @change="addPhoto" />🖼 <span>{{ t('xz.photo') }}</span></label>
          <button type="button" class="tool" :disabled="busy" data-testid="ldeal-meet" @click="openMeet">📅 <span>{{ t('xz.meet') }}</span></button>
          <button v-if="v.side === 'seller' && pin && (pin.phase === 'selling' || pin.phase === 'reserved')" type="button" class="tool" data-testid="ldeal-sold" @click="selling = true">✓ <span>{{ t('xz.sold') }}</span></button>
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
          <p class="small muted">{{ t('xz.m.note') }}</p>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="!meet.at || !meet.place.trim()" data-testid="meet-send">{{ t('xz.m.send') }}</button></div>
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
.lnote { position: fixed; left: 50%; bottom: calc(86px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 95; max-width: calc(100% - 32px); background: rgba(30, 20, 14, .88); color: #fff; padding: 9px 16px; border-radius: 10px; font-size: 14px; }
</style>
