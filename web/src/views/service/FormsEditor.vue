<script setup lang="ts">
// The store's questions about guests, pets and cars (资料卡问卷,
// docs/SERVICE_DESIGN.md §5.8): the industry gives the first ones, the store
// adds, changes and takes away. Each save is a new version; cards keep the
// version they were answered to. An answer marked "需注意" shows in yellow to
// the person serving; a date marked "会过期" (a vaccine) is checked when booking.
import { onMounted, ref } from 'vue'
import { get, put } from '../../api'
import { t } from '../../i18n'
import type { FormQuestion, FormType, ProfileForm } from '../../service'
import './svcStrings2'

const props = defineProps<{ base: string; may: boolean }>()
const emit = defineEmits<{ saved: [] }>()
const forms = ref<ProfileForm[]>([]), error = ref(''), busy = ref(''), open = ref('')
const TYPES: FormType[] = ['bool', 'single', 'multi', 'text', 'date']
async function load() {
  try { forms.value = (await get<{ forms: ProfileForm[] }>(`${props.base}/profile-forms`)).forms.map(f => JSON.parse(JSON.stringify(f))) }
  catch (e) { error.value = (e as Error).message }
  if (!open.value) open.value = forms.value.find(f => f.on)?.subject ?? 'person'
}
onMounted(load)
let seq = 0
function addQ(f: ProfileForm) {
  f.questions.push({ id: `n${Date.now() % 1e8}${++seq}`, text: '', text_en: '', type: 'bool', options: [], alert: false, expiry: false, required: false })
}
function moveQ(f: ProfileForm, i: number, d: number) {
  const j = i + d
  if (j < 0 || j >= f.questions.length) return
  ;[f.questions[i], f.questions[j]] = [f.questions[j], f.questions[i]]
}
const hasOptions = (q: FormQuestion) => q.type === 'single' || q.type === 'multi'
async function save(f: ProfileForm) {
  busy.value = f.subject; error.value = ''
  const questions = f.questions.filter(q => q.text.trim()).map(q => ({ ...q, options: hasOptions(q) ? q.options.filter(o => o.text.trim()) : [] }))
  try {
    const out = await put<ProfileForm>(`${props.base}/profile-forms/${f.subject}`, { questions, consent: f.consent, ask: f.ask, on: f.on })
    Object.assign(f, JSON.parse(JSON.stringify({ ...out, questions: out.on ? out.questions : f.questions })))
    emit('saved')
  } catch (e) { error.value = (e as Error).message }
  busy.value = ''
}
</script>

<template>
  <div class="fe" data-testid="forms-editor">
    <p class="muted small">{{ t('bk.pf.editor_hint') }}</p>
    <div v-if="error" class="banner bad" @click="error = ''">{{ error }}</div>
    <div v-for="f in forms" :key="f.subject" class="ox-panel fm" :data-subject="f.subject" data-testid="form-subject">
      <div class="fh" @click="open = open === f.subject ? '' : f.subject">
        <b>{{ t('bk.pf.form_' + f.subject) }}</b>
        <span class="ox-pill" :class="f.on ? 'ok' : ''">{{ f.on ? t('bk.pf.on') : t('bk.pf.off') }}</span>
        <span v-if="f.version" class="muted small">v{{ f.version }} · {{ t('bk.pf.n_questions', { n: f.questions.length }) }}</span>
        <span class="grow"></span><span class="muted">{{ open === f.subject ? '▾' : '▸' }}</span>
      </div>
      <template v-if="open === f.subject">
        <label class="chk"><input v-model="f.on" type="checkbox" :disabled="!may" data-testid="form-on" /> {{ t('bk.pf.use_' + f.subject) }}</label>
        <template v-if="f.on">
          <label class="chk"><input v-model="f.ask" type="checkbox" :disabled="!may" /> {{ t('bk.pf.ask') }}</label>
          <div v-for="(q, i) in f.questions" :key="q.id" class="q" data-testid="form-question">
            <div class="qr">
              <span class="muted">{{ i + 1 }}</span>
              <input v-model="q.text" :placeholder="t('bk.pf.q_text')" maxlength="80" :disabled="!may" data-testid="form-q-text" />
              <input v-model="q.text_en" placeholder="English" maxlength="120" :disabled="!may" />
              <select v-model="q.type" :disabled="!may" data-testid="form-q-type"><option v-for="x in TYPES" :key="x" :value="x">{{ t('bk.pf.type_' + x) }}</option></select>
            </div>
            <div v-if="hasOptions(q)" class="opts">
              <div v-for="(o, j) in q.options" :key="j" class="opt">
                <input v-model="o.text" :placeholder="t('bk.pf.option')" maxlength="40" :disabled="!may" />
                <input v-model="o.text_en" placeholder="English" maxlength="60" :disabled="!may" />
                <label class="chk small"><input v-model="o.alert" type="checkbox" :disabled="!may" /> {{ t('bk.pf.alert') }}</label>
                <button v-if="may" class="btn link small" @click="q.options.splice(j, 1)">✕</button>
              </div>
              <button v-if="may" class="btn small" @click="q.options.push({ text: '', text_en: '', alert: false })">+ {{ t('bk.pf.option') }}</button>
            </div>
            <div class="qf">
              <label v-if="q.type === 'bool' || q.type === 'text'" class="chk small"><input v-model="q.alert" type="checkbox" :disabled="!may" /> {{ t(q.type === 'bool' ? 'bk.pf.alert_yes' : 'bk.pf.alert_any') }}</label>
              <label v-if="q.type === 'date'" class="chk small"><input v-model="q.expiry" type="checkbox" :disabled="!may" /> {{ t('bk.pf.expiry') }}</label>
              <label class="chk small"><input v-model="q.required" type="checkbox" :disabled="!may" /> {{ t('bk.pf.required') }}</label>
              <span class="grow"></span>
              <template v-if="may"><button class="btn link small" @click="moveQ(f, i, -1)">↑</button><button class="btn link small" @click="moveQ(f, i, 1)">↓</button>
                <button class="btn link small bad" @click="f.questions.splice(i, 1)">{{ t('bk.pf.delete') }}</button></template>
            </div>
          </div>
          <button v-if="may" class="btn" data-testid="form-add-q" @click="addQ(f)">+ {{ t('bk.pf.add_q') }}</button>
          <label class="wide">{{ t('bk.pf.consent_text') }}<textarea v-model="f.consent" rows="2" maxlength="1000" :disabled="!may" :placeholder="t('bk.pf.consent_ph')"></textarea></label>
        </template>
        <div class="ox-acts"><span class="grow"></span>
          <button class="btn primary" :disabled="!may || busy === f.subject" data-testid="form-save" @click="save(f)">{{ t('bk.save') }}</button></div>
      </template>
    </div>
  </div>
</template>

<style scoped>
.fe { display: grid; gap: 12px; }
.fm { display: grid; gap: 10px; }
.fh { display: flex; gap: 8px; align-items: center; cursor: pointer; }
.grow { flex: 1; }
.chk { display: flex; gap: 6px; align-items: center; }
.chk input { width: auto; }
.q { border: 1px solid var(--line); border-radius: 10px; padding: 8px; display: grid; gap: 6px; background: #fffdf9; }
.qr { display: grid; grid-template-columns: 20px 1.2fr 1fr 120px; gap: 6px; align-items: center; }
.opts { display: grid; gap: 4px; padding-inline-start: 26px; }
.opt { display: grid; grid-template-columns: 1fr 1fr auto auto; gap: 6px; align-items: center; }
.qf { display: flex; gap: 12px; align-items: center; flex-wrap: wrap; padding-inline-start: 26px; }
.wide { display: grid; gap: 4px; }
.bad { color: var(--bad, #b42318); }
@media (max-width: 760px) { .qr { grid-template-columns: 20px 1fr; } .opt { grid-template-columns: 1fr 1fr; } }
</style>
