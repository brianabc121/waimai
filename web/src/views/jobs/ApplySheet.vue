<script setup lang="ts">
// Applying to a job (docs/SECONDHAND_JOBS_DESIGN.md §7.4): the card, which
// can be changed on the spot; the age and the rules; the right to work when
// the job asks for it (this application only); the phone, off by default.
import { computed, onMounted, reactive, ref } from 'vue'
import { newKey } from '../../api'
import { t } from '../../i18n'
import { applyJob, catName, emptyCard, jobError, langName, mySeekerCard, type JobDetail, type SeekerCard } from '../../jobs'
import SeekerCardEdit from './SeekerCardEdit.vue'

const props = defineProps<{ job: JobDetail }>()
const emit = defineEmits<{ close: []; done: [id: number] }>()

const card = ref<SeekerCard | null>(null)
const editing = ref(false)
const f = reactive({ age: false, permit: false, phone: false, note: '', busy: false, error: '' })
const key = newKey()
onMounted(async () => {
  const c = (await mySeekerCard().catch(() => null))?.card ?? null
  card.value = c ?? emptyCard()
  editing.value = !c
  f.age = !!c?.age_ok
})
const ready = computed(() => !!card.value?.name.trim() && f.age && (props.job.permit !== 'have' || f.permit))
async function send() {
  if (!card.value) return
  f.busy = true; f.error = ''
  try {
    const r = await applyJob(props.job.id, { card: card.value, age_ok: f.age, permit_ok: f.permit, share_phone: f.phone, note: f.note.trim() }, key)
    emit('done', r.id)
  } catch (e) { f.error = jobError(e) }
  f.busy = false
}
</script>

<template>
  <div class="sheet-mask japply" @click.self="emit('close')">
    <form class="sheet" data-testid="apply-sheet" @submit.prevent="send">
      <div class="sheet-head"><b>{{ t('jb.apply_title', { title: job.title }) }}</b></div>
      <div v-if="card" class="sheet-body">
        <div class="row between"><h4>{{ t('jb.your_card') }}</h4>
          <button v-if="!editing" type="button" class="btn link small" data-testid="apply-edit-card" @click="editing = true">{{ t('jb.edit_card') }}</button></div>
        <SeekerCardEdit v-if="editing" v-model="card" />
        <div v-else class="pv" data-testid="apply-card">
          <b>{{ card.name }}</b>
          <span v-if="card.wants.length">{{ card.wants.map(catName).join('、') }}<template v-if="card.kinds.length"> · {{ card.kinds.map(k => t('jb.kind.' + k)).join(' / ') }}</template></span>
          <span v-if="card.langs.length" class="muted">{{ card.langs.map(l => langName(l.code)).join(' · ') }}</span>
          <span v-if="card.intro" class="muted">{{ card.intro }}</span>
        </div>
        <p class="small muted">{{ t('jb.snapshot') }}</p>
        <label class="chk"><input v-model="f.age" type="checkbox" data-testid="apply-age" /> {{ t('jb.age_ok', { n: job.apply_age || 18 }) }}</label>
        <label v-if="job.permit === 'have'" class="chk"><input v-model="f.permit" type="checkbox" data-testid="apply-permit" /> {{ t('jb.permit_ok') }}</label>
        <label class="chk"><input v-model="f.phone" type="checkbox" data-testid="apply-phone" /> <span>{{ t('jb.share_phone') }}<small class="muted"> · {{ t('jb.share_phone_hint') }}</small></span></label>
        <label class="note"><span class="small">{{ t('jb.note') }}</span>
          <textarea v-model="f.note" rows="2" maxlength="200" :placeholder="t('jb.note_ph')" data-testid="apply-note"></textarea></label>
        <p class="promise small">{{ t('jb.promise_text') }}</p>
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
h4 { margin: 0; font-size: 15px; }
.row { display: flex; align-items: center; }
.between { justify-content: space-between; }
.pv { display: grid; gap: 4px; padding: 10px 12px; border-radius: 10px; background: #faf5ec; font-size: 14px; }
.chk { display: flex; gap: 8px; align-items: flex-start; font-size: 14px; }
.chk input { margin-top: 3px; }
.note { display: grid; gap: 4px; }
textarea { width: 100%; box-sizing: border-box; resize: vertical; font: inherit; font-size: 15px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; }
.promise { margin: 0; padding: 8px 10px; border-radius: 10px; background: #eef6f0; color: #2f6a47; line-height: 1.5; }
</style>
