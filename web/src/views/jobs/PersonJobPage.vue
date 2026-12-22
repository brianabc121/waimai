<script setup lang="ts">
// "发招聘 → 家里或个人请人" (docs/OPEN_HIRING_DESIGN.md §4.2, §6, 效果图 03,
// 04): what is missing first (18 or more and the rules), the kinds of job a
// person may post by industry, then the form, then "已提交". A merchant posts
// in the back office (Q17); one stopped, paused or muted is told why.
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { intlTag, t } from '../../i18n'
import { catIcon, catName, indIcon, indName, loadHireTree } from '../../jobs'
import { mall } from '../../mall'
import { blankPersonJob, myHiringJob, personHireError, personHireForm, takeHireRules, type PersonHireForm, type PersonJobIn } from '../../personHire'
import { jobInOf } from '../../hiring'
import PlazaPage from '../plaza/PlazaPage.vue'
import PersonJobForm from './PersonJobForm.vue'

const props = defineProps<{ id?: string }>()
const router = useRouter()
const editing = computed(() => !!props.id)
const form = ref<PersonHireForm | null>(null)
const job = ref<PersonJobIn | null>(null)
const error = ref(''), busy = ref(false)
const gate = reactive({ age: false, rules: false })
// the kind of job is picked first (new jobs), and again from the form
const picking = ref(false)
const sent = ref<{ id: number; status: string } | null>(null)
// the form is drawn again when the place of work moves to another country
const formKey = ref(0)
const formEl = ref<{ draft: () => PersonJobIn } | null>(null)

async function loadForm(lat?: number, lng?: number) {
  form.value = await personHireForm(lat, lng)
}
onMounted(async () => {
  void loadHireTree().catch(() => {})
  try {
    if (props.id) {
      const j = await myHiringJob(Number(props.id))
      const p = j.place
      await loadForm(p?.lat, p?.lng)
      job.value = { ...jobInOf(j), poster_name: p?.poster_name ?? '', lat: p?.lat ?? 0, lng: p?.lng ?? 0, addr: p?.addr ?? '', area: p?.area ?? '', live_in: !!p?.live_in }
    } else {
      const l = mall.loc
      await loadForm(l?.lat ?? undefined, l?.lng ?? undefined)
      job.value = blankPersonJob(form.value!)
      picking.value = true
    }
  } catch (e) { error.value = personHireError(e) }
})

// what stops a new job (§4.2)
const blocker = computed(() => {
  const f = form.value
  if (!f) return ''
  if (f.merchant) return 'merchant'
  if (f.off_forever || f.off_until) return 'off'
  if (!editing.value && f.paused) return 'paused'
  if (f.muted_until) return 'muted'
  if (f.country && !f.on) return 'off_here'
  return ''
})
const needRules = computed(() => !!form.value?.need.includes('rules'))
async function agree() {
  if (!gate.age || !gate.rules || busy.value) return
  busy.value = true; error.value = ''
  try { await takeHireRules(); form.value!.need = form.value!.need.filter(n => n !== 'rules') } catch (e) { error.value = personHireError(e) }
  busy.value = false
}

// the kinds of job a person may post, under their industries
const groups = computed(() => (form.value?.industries ?? []).map(i => ({ code: i.code, cats: (form.value?.categories ?? []).filter(c => c.industry === i.code) })).filter(g => g.cats.length))
function pick(code: string) {
  if (!job.value) return
  job.value.category = code
  picking.value = false
  formKey.value++
}

// What was filled in comes back with the place and with "换一个": the form is
// drawn again from it, and only the kind of job, the money and the perks the
// new country offers change (F11b-2).
function changeKind(draft: PersonJobIn) {
  job.value = draft
  picking.value = true
}
async function placeMoved(lat: number, lng: number, draft: PersonJobIn) {
  const was = form.value?.country
  job.value = draft
  try {
    await loadForm(lat, lng)
    // another country: its money, perks and minimum wage
    if (form.value?.country !== was) {
      // what is filled in now, not when the place was picked: the title
      // typed while the country's form was read was lost with the form
      // drawn again from the earlier draft (review 21f1e0c F11a+F11b-7)
      const now = formEl.value?.draft() ?? draft
      const perks = form.value?.perks ?? []
      job.value = { ...now, perks: now.perks.filter(p => perks.includes(p)) }
      formKey.value++
    }
  } catch (e) { error.value = personHireError(e) }
}
function done(id: number, status: string) {
  sent.value = { id, status }
  window.scrollTo(0, 0)
}
const offDay = computed(() => form.value?.off_until ? new Date(form.value.off_until).toLocaleDateString(intlTag()) : '')
</script>

<template>
  <PlazaPage channel="jobs" :title="editing ? t('hp.edit') : t('hp.new')" back="/me/hiring" :open="false" narrow tab="me">
    <div v-if="error && !form" class="banner bad" data-testid="pj-page-error">{{ error }}</div>
    <div v-else-if="!form || !job" class="muted">{{ t('loading') }}</div>

    <!-- submitted (§6.2) -->
    <div v-else-if="sent" class="card done" data-testid="pj-sent" :data-status="sent.status">
      <div class="ok">✓</div>
      <h3>{{ sent.status === 'pending' ? t('hp.sent') : t('hr.saved_published') }}</h3>
      <p class="small muted">{{ sent.status === 'pending' ? t('hp.sent_pending') : t('hp.sent_published') }}</p>
      <div class="row">
        <router-link class="btn" to="/me/hiring" data-testid="pj-go-mine">{{ t('hp.see_mine') }}</router-link>
        <router-link v-if="sent.status === 'published'" class="btn primary" :to="`/jobs/${sent.id}`">{{ t('hp.see_job') }}</router-link>
      </div>
    </div>

    <div v-else-if="blocker" class="card empty" data-testid="pj-blocked" :data-why="blocker">
      <template v-if="blocker === 'merchant'">{{ t('hp.merchant') }}<br /><router-link to="/merchant/hiring" class="linkish">{{ t('hp.merchant_go') }} ›</router-link></template>
      <template v-else-if="blocker === 'off'">{{ form.off_forever ? t('hp.off_forever') : t('hp.off_until', { day: offDay }) }}<br />
        <router-link to="/me/hiring" class="linkish">{{ t('hp.actions') }} ›</router-link></template>
      <template v-else-if="blocker === 'paused'">{{ t('hp.paused') }}</template>
      <template v-else-if="blocker === 'muted'">{{ t('hp.muted') }}</template>
      <template v-else>{{ t('hp.off_here') }}</template>
    </div>

    <!-- the gate (效果图 03) -->
    <form v-else-if="needRules" class="card gate" data-testid="pj-gate" @submit.prevent="agree">
      <h3>{{ t('hp.gate') }}</h3>
      <p class="small muted">{{ t('hp.gate_sub') }}</p>
      <div class="gi done"><span>✓</span><b>{{ t('hp.g.login') }}</b></div>
      <label class="gi"><span>{{ gate.age ? '✓' : '○' }}</span><b>{{ t('hp.g.age') }}</b><input v-model="gate.age" type="checkbox" data-testid="pj-gate-age" /></label>
      <label class="gi"><span>{{ gate.rules ? '✓' : '○' }}</span><b>{{ t('hp.g.rules') }}<small>{{ t('hp.g.rules_list') }}</small></b>
        <input v-model="gate.rules" type="checkbox" data-testid="pj-gate-rules" /></label>
      <div v-if="error" class="banner bad small">{{ error }}</div>
      <button class="btn primary block" :disabled="!gate.age || !gate.rules || busy" data-testid="pj-gate-go">{{ t('hp.g.go') }}</button>
      <p class="small muted noagent">{{ t('jb.post.no_agent') }}</p>
    </form>

    <!-- the kind of job, by industry (效果图 03) -->
    <div v-else-if="picking" class="pick" data-testid="pj-pick">
      <div class="card"><h3>{{ t('hp.pick') }}</h3><p class="small muted">{{ t('hp.pick_sub') }}</p></div>
      <div v-for="g in groups" :key="g.code" class="card grp" :data-ind="g.code">
        <h4><svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path :d="indIcon(g.code)" /></svg>{{ indName(g.code) }}</h4>
        <div class="tiles">
          <button v-for="c in g.cats" :key="c.code" type="button" class="tile" :class="{ on: job.category === c.code && editing }" :data-cat="c.code" @click="pick(c.code)">
            <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path :d="catIcon(c.code)" /></svg>
            <span>{{ catName(c.code) }}</span><small v-if="c.prereview" class="pre">{{ t('hr.flag.role') }}</small></button>
        </div>
      </div>
      <router-link to="/signup?from=jobs" class="card biz">{{ t('hp.pick_biz') }} ›</router-link>
      <p class="small muted noagent">{{ t('jb.post.no_agent') }}</p>
    </div>

    <template v-else>
      <p v-if="form.foreign" class="banner info small" data-testid="pj-foreign">{{ t('hr.flag.foreign_phone') }}</p>
      <PersonJobForm ref="formEl" :key="formKey" :form="form" :job="job" :id="id ? Number(id) : undefined" @done="done" @place="placeMoved" @kind="changeKind" />
    </template>
  </PlazaPage>
</template>

<style scoped>
.empty { text-align: center; color: var(--muted); padding: 28px 12px; line-height: 1.8; }
.linkish { color: var(--red, #9b1c1c); }
.gate { display: grid; gap: 4px; }
.gate h3, .pick h3 { margin: 0; }
.gi { display: flex; align-items: center; gap: 10px; padding: 10px 0; border-bottom: 1px solid #f0e6d8; }
.gi > span { flex: none; width: 20px; color: #23784b; font-weight: 700; }
.gi b { flex: 1; display: grid; gap: 2px; font-weight: 500; }
.gi b small { font-weight: 400; color: var(--muted); font-size: 12px; line-height: 1.6; }
.gi input[type=checkbox] { width: 20px; height: 20px; accent-color: var(--red, #9b1c1c); }
.gate .btn { margin-top: 10px; }
.noagent { text-align: center; margin: 6px 0 0; }
.pick { display: grid; gap: 10px; }
.grp h4 { margin: 0 0 8px; display: flex; align-items: center; gap: 6px; font-size: 14px; color: #6b5a48; }
.grp h4 svg { color: #b07d2a; }
.tiles { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; }
.tile { display: grid; justify-items: center; gap: 4px; padding: 10px 4px; border: 1px solid #eadbc6; border-radius: 12px; background: #fff; color: #5b4636; font: inherit; font-size: 13.5px; cursor: pointer; text-align: center; }
.tile svg { color: #b07d2a; }
.tile span { line-height: 1.25; overflow-wrap: anywhere; }
.tile .pre { color: #9a5b00; font-size: 11px; line-height: 1.3; }
.tile.on { border: 1.5px solid var(--red, #9b1c1c); background: #fff3ee; }
.biz { display: block; text-align: center; color: var(--red, #9b1c1c); text-decoration: none; font-size: 14px; }
.done { display: grid; justify-items: center; gap: 6px; text-align: center; padding: 28px 16px; }
.done .ok { width: 52px; height: 52px; border-radius: 50%; background: #e3f3ea; color: #23784b; display: grid; place-items: center; font-size: 26px; font-weight: 800; }
.done h3 { margin: 4px 0 0; }
.done p { margin: 0; line-height: 1.6; }
.row { display: flex; gap: 10px; margin-top: 8px; flex-wrap: wrap; justify-content: center; }
</style>
