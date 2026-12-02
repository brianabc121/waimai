<script setup lang="ts">
// Applying to a job (docs/SECONDHAND_JOBS_DESIGN.md §7.4,
// docs/SEEKER_CARD_DESIGN.md §7): the card as the store will get it, with
// "修改" to the card page and back; no card yet, the three quick steps first.
// Then the age and the rules, the right to work when the job asks for it
// (this application only), and the phone, off by default.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { newKey } from '../../api'
import { t } from '../../i18n'
import { applyDrafts, applyJob, jobError, mySeekerCard, promiseText, type JobDetail, type SeekerCard } from '../../jobs'
import { mall } from '../../mall'
import { me } from '../me/me'
import SeekerCardFace from './SeekerCardFace.vue'
import SeekerQuickStart from './SeekerQuickStart.vue'

const props = defineProps<{ job: JobDetail }>()
const emit = defineEmits<{ close: []; done: [id: number] }>()
const router = useRouter()

// undefined while loading; null: no card, the quick steps are showing
const card = ref<SeekerCard | null | undefined>(undefined)
const quick = ref(false)
// the card could not be read: said so, with "重试"; never taken for no card,
// whose quick steps would make a new one (review 2e50bcc M11)
const loadError = ref('')
// what was put in before going to the card page comes back (review 2e50bcc L02)
const draft = applyDrafts.get(props.job.id)
const f = reactive({ age: draft?.age ?? false, permit: draft?.permit ?? false, phone: draft?.phone ?? false, note: draft?.note ?? '', busy: false, error: '' })
const key = draft?.key ?? newKey()
watch(() => [f.age, f.permit, f.phone, f.note], () => {
  applyDrafts.set(props.job.id, { age: f.age, permit: f.permit, phone: f.phone, note: f.note, key })
})
async function load() {
  loadError.value = ''
  try {
    const c = (await mySeekerCard()).card ?? null
    card.value = c
    quick.value = !c
    if (!draft) f.age = !!c?.age_ok
  } catch (e) { loadError.value = jobError(e) }
}
onMounted(load)
function close() { applyDrafts.delete(props.job.id); emit('close') }
const noWants = computed(() => !!card.value && !card.value.wants.length)
const ready = computed(() => !!card.value?.name.trim() && !noWants.value && f.age && (props.job.permit !== 'have' || f.permit))
// the card page, and back here with the sheet open again
const cardPage = () => `/me/jobs/card?back=${encodeURIComponent(`/jobs/${props.job.id}?apply=1`)}`
function editCard() { void router.push(cardPage()) }
function made(c: SeekerCard) { card.value = c; f.age = !!c.age_ok }
function quickClosed() { quick.value = false; if (!card.value) close() }
function quickMore() { void router.push(cardPage()) }

async function send() {
  if (!card.value || !ready.value) return
  f.busy = true; f.error = ''
  try {
    const r = await applyJob(props.job.id, { card: card.value, age_ok: f.age, permit_ok: f.permit, share_phone: f.phone, note: f.note.trim() }, key)
    applyDrafts.delete(props.job.id)
    emit('done', r.id)
  } catch (e) { f.error = jobError(e) }
  f.busy = false
}
</script>

<template>
  <SeekerQuickStart v-if="quick" :apply-title="job.title" :country="mall.loc?.region?.country_code" :nick="me.profile?.nickname"
    @made="made" @apply="quick = false" @more="quickMore" @close="quickClosed" />
  <div v-else-if="loadError" class="sheet-mask japply" @click.self="close">
    <div class="sheet" data-testid="apply-load-error">
      <div class="sheet-head"><b>{{ t('jb.apply_title', { title: job.title }) }}</b></div>
      <div class="sheet-body"><div class="banner bad small">{{ loadError }}</div></div>
      <div class="sheet-foot"><button type="button" class="btn primary block" data-testid="apply-load-retry" @click="load">{{ t('retry') }}</button></div>
    </div>
  </div>
  <div v-else-if="card" class="sheet-mask japply" @click.self="close">
    <form class="sheet" data-testid="apply-sheet" @submit.prevent="send">
      <div class="sheet-head"><b>{{ t('jb.apply_title', { title: job.title }) }}</b></div>
      <div class="sheet-body">
        <!-- a person's job: who they are to us (docs/OPEN_HIRING_DESIGN.md §8) -->
        <p v-if="job.store.person" class="pnote small" data-testid="apply-person-note">{{ t('jb.p.apply_note') }}</p>
        <div class="cap"><span>{{ t('jb.your_card') }}<small>{{ t('jb.sc.apply_sub') }}</small></span></div>
        <SeekerCardFace :card="card" short edit data-testid="apply-card" @edit="editCard" />
        <div v-if="noWants" class="banner warn small" data-testid="apply-need-wants">{{ t('jb.sc.need_wants') }}
          <button type="button" class="btn link small" @click="editCard">{{ t('jb.edit_card') }} ›</button></div>
        <p class="small muted">{{ t('jb.snapshot') }}</p>
        <label class="chk"><input v-model="f.age" type="checkbox" data-testid="apply-age" /> {{ t('jb.age_ok', { n: job.apply_age || 18 }) }}</label>
        <label v-if="job.permit === 'have'" class="chk"><input v-model="f.permit" type="checkbox" data-testid="apply-permit" /> {{ t('jb.permit_ok') }}</label>
        <label class="sw">
          <span><b>{{ t(job.store.person ? 'jb.share_phone_p' : 'jb.share_phone') }}</b><small>{{ t(job.store.person ? 'jb.share_phone_hint_p' : 'jb.share_phone_hint') }}</small></span>
          <input v-model="f.phone" type="checkbox" role="switch" data-testid="apply-phone" /><i aria-hidden="true"></i>
        </label>
        <label class="note"><span class="small">{{ t('jb.note') }}</span>
          <textarea v-model="f.note" rows="2" maxlength="200" :placeholder="t('jb.note_ph')" data-testid="apply-note"></textarea></label>
        <p class="promise small">
          <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3l7 3v5c0 4.5-3 8.3-7 10-4-1.7-7-5.5-7-10V6zM9 12l2 2 4-4" /></svg>
          <span>{{ promiseText(job.store) }}</span></p>
        <div v-if="f.error" class="banner bad small" data-testid="apply-error">{{ f.error }}</div>
      </div>
      <div class="sheet-foot"><button class="btn primary block" :disabled="!ready || f.busy" data-testid="apply-send">{{ t('jb.apply_go') }}</button></div>
    </form>
  </div>
</template>

<style scoped>
.japply { z-index: 80; }
.japply .sheet { max-height: 92vh; display: flex; flex-direction: column; }
.japply .sheet-body { overflow-y: auto; display: grid; gap: 10px; }
.cap { font-size: 14px; font-weight: 700; }
.pnote { margin: 0; padding: 8px 10px; border-radius: 10px; background: #e8eefb; color: #2f4a80; line-height: 1.55; }
.cap small { display: inline; margin-inline-start: 6px; font-size: 12px; font-weight: 400; color: var(--muted); }
.chk { display: flex; gap: 8px; align-items: flex-start; font-size: 14px; }
.chk input { margin-top: 3px; }
.sw { display: flex; align-items: center; gap: 12px; padding: 10px 12px; border-radius: 12px; background: #faf5ec; position: relative; cursor: pointer; }
.sw > span { flex: 1; min-width: 0; display: grid; gap: 2px; }
.sw b { font-size: 14px; font-weight: 600; }
.sw small { font-size: 12px; color: var(--muted); line-height: 1.45; }
.sw input { position: absolute; opacity: 0; width: 1px; height: 1px; }
.sw i { flex: none; width: 44px; height: 26px; border-radius: 13px; background: #dccfbf; position: relative; transition: background .15s; }
.sw i::after { content: ""; position: absolute; top: 3px; inset-inline-start: 3px; width: 20px; height: 20px; border-radius: 50%; background: #fff; box-shadow: 0 1px 3px rgba(0, 0, 0, .2); transition: inset-inline-start .15s; }
.sw input:checked + i { background: #2f7d4f; }
.sw input:checked + i::after { inset-inline-start: 21px; }
.sw input:focus-visible + i { outline: 2px solid var(--red); outline-offset: 2px; }
.note { display: grid; gap: 4px; }
textarea { width: 100%; box-sizing: border-box; resize: vertical; font: inherit; font-size: 15px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; }
.promise { margin: 0; padding: 8px 10px; border-radius: 10px; background: #eef6f0; color: #2f6a47; line-height: 1.5; display: flex; gap: 6px; align-items: flex-start; }
.promise svg { flex: none; margin-top: 1px; }
</style>
