<script setup lang="ts">
// A profile card filled in against a store's questions (资料卡,
// docs/SERVICE_DESIGN.md §5.8): the guest on their phone after booking, or
// staff on the iPad. Answers to a choice keep the store's own text; the
// answers that need care are marked, and a date that runs out is said.
import { computed, reactive, ref, watch } from 'vue'
import { pick, t } from '../../i18n'
import type { Answer, CardInput, CardSubject, ProfileCard, ProfileForm } from '../../service'
import './svcStrings2'

const props = defineProps<{ form: ProfileForm; card?: ProfileCard | null; subject?: CardSubject; name?: string; staff?: boolean; busy?: boolean }>()
const emit = defineEmits<{ save: [input: CardInput]; cancel: [] }>()
const subject = computed<CardSubject>(() => props.card?.subject ?? props.subject ?? props.form.subject)
const name = ref(props.card?.name ?? props.name ?? '')
const answers = reactive<Record<string, Answer>>({ ...(props.card?.answers ?? {}) })
const consent = ref(!!props.card?.consent_at)
const err = ref('')
const multi = (id: string) => (Array.isArray(answers[id]) ? answers[id] : []) as string[]
function toggle(id: string, v: string) {
  const now = multi(id)
  answers[id] = now.includes(v) ? now.filter(x => x !== v) : [...now, v]
}
const needConsent = computed(() => !!props.form.consent && !props.staff)
watch(consent, v => { if (v && err.value === t('bk.pf.need_consent')) err.value = '' })
function save() {
  err.value = ''
  if (!name.value.trim()) { err.value = t('bk.pf.need_name'); return }
  // empty as the server reads it: spaces only are no answer (review 5b80f72 B14-5)
  const empty = (v: unknown) => v === undefined || v === null || (typeof v === 'string' && !v.trim()) || (Array.isArray(v) && !v.length)
  const missing = props.form.questions.find(q => q.required && empty(answers[q.id]))
  if (missing) { err.value = t('bk.pf.need_answer', { q: pick(missing.text, missing.text_en) }); return }
  if (needConsent.value && !consent.value) { err.value = t('bk.pf.need_consent'); return }
  emit('save', { subject: subject.value, name: name.value.trim(), answers: { ...answers }, consent: consent.value })
}
</script>

<template>
  <div class="cf" data-testid="card-form" :data-subject="subject">
    <label class="fld"><span>{{ t('bk.pf.name_' + subject) }}</span>
      <input v-model="name" maxlength="30" data-testid="card-name" /></label>
    <div v-for="q in form.questions" :key="q.id" class="q" :data-q="q.id">
      <div class="qt">{{ pick(q.text, q.text_en) }}<b v-if="q.required" class="req">*</b></div>
      <input v-if="q.type === 'text'" v-model="(answers[q.id] as string)" maxlength="200" />
      <input v-else-if="q.type === 'date'" v-model="(answers[q.id] as string)" type="date" />
      <div v-else-if="q.type === 'bool'" class="opts">
        <button type="button" class="opt" :class="{ on: answers[q.id] === true }" data-testid="card-yes" @click="answers[q.id] = true">{{ t('bk.yes') }}</button>
        <button type="button" class="opt" :class="{ on: answers[q.id] === false }" data-testid="card-no" @click="answers[q.id] = false">{{ t('bk.no') }}</button>
      </div>
      <div v-else-if="q.type === 'single'" class="opts">
        <button v-for="o in q.options" :key="o.text" type="button" class="opt" :class="{ on: answers[q.id] === o.text }" @click="answers[q.id] = o.text">{{ pick(o.text, o.text_en) }}</button>
      </div>
      <div v-else class="opts">
        <button v-for="o in q.options" :key="o.text" type="button" class="opt" :class="{ on: multi(q.id).includes(o.text) }" @click="toggle(q.id, o.text)">{{ pick(o.text, o.text_en) }}</button>
      </div>
      <div v-if="q.expiry" class="muted small">{{ t('bk.pf.expiry_hint') }}</div>
    </div>
    <label v-if="form.consent" class="consent"><input v-model="consent" type="checkbox" data-testid="card-consent" />
      <span>{{ form.consent }}<template v-if="staff"> {{ t('bk.pf.staff_consent') }}</template></span></label>
    <div class="muted small">{{ t('bk.pf.private') }}</div>
    <div v-if="err" class="banner bad">{{ err }}</div>
    <div class="acts">
      <button type="button" class="btn" @click="emit('cancel')">{{ t('bk.cancel') }}</button>
      <button type="button" class="btn primary" :disabled="busy" data-testid="card-save" @click="save">{{ t('bk.pf.save') }}</button>
    </div>
  </div>
</template>

<style scoped>
.cf { display: grid; gap: 12px; }
.fld { display: grid; gap: 4px; }
.fld span, .qt { font-weight: 600; font-size: 14px; }
.req { color: var(--brand, #a1281f); margin-inline-start: 2px; }
.q { display: grid; gap: 6px; }
.opts { display: flex; flex-wrap: wrap; gap: 6px; }
.opt { border: 1px solid var(--line, #ddd); background: #fff; border-radius: 999px; padding: 5px 12px; font: inherit; font-size: 13px; cursor: pointer; }
.opt.on { border-color: var(--brand, #a1281f); color: var(--brand, #a1281f); font-weight: 600; background: #fff7f5; }
.consent { display: flex; gap: 8px; align-items: flex-start; font-size: 13px; }
.consent input { width: auto; margin-top: 3px; }
.acts { display: flex; gap: 8px; justify-content: flex-end; }
</style>
