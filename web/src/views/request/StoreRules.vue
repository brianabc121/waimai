<script setup lang="ts">
// "设置 → 店规" (docs/STAFF_REQUEST_DESIGN.md §8.1, §8.2, effect picture 10):
// the merchant's numbered rules (shared by their stores, or a few), how many
// of this store's people read each wording, a template to start from; and
// how long each level of warning counts, the days to explain a final one.
// Only the owner changes them.
import { computed, onMounted, ref } from 'vue'
import { get, post, put } from '../../api'
import { locale, t } from '../../i18n'
import { currentRole, session } from '../../session'
import { jgError, levelText, ruleCats, ruleName, templateRules, warnLevels,
  type DisciplineSettings, type StoreRule, type StoreRuleInput, type TplSet } from '../../discipline'
import './disciplineStrings'

const bid = session.branchId!
const base = `/merchant/branches/${bid}`
const owner = computed(() => currentRole()?.role === 'owner')
const rules = ref<StoreRule[]>([])
const set = ref<DisciplineSettings | null>(null)
const error = ref(''), notice = ref(''), busy = ref(false)
// the merchant's other stores, to keep a rule to some
const stores = computed(() => (session.user?.roles ?? []).filter(r => r.role === 'owner').map(r => ({ id: r.branch_id, name: r.branch_name })))

async function load() {
  try {
    const [r, s] = await Promise.all([get<{ rules: StoreRule[] }>(`${base}/store-rules?lang=${locale.value}`), get<DisciplineSettings>(`${base}/discipline-settings`)])
    rules.value = r.rules; set.value = s
  } catch (e) { error.value = jgError(e) }
}
onMounted(load)

const editing = ref<(StoreRuleInput & { id?: number }) | null>(null)
const blank = (): StoreRuleInput => ({ cat: 'attendance', body: '', suggest: '', level: '', branches: [] })
const edit = (r: StoreRule) => { editing.value = { id: r.id, cat: r.cat, body: r.body, suggest: r.suggest, level: r.level, branches: [...r.branches], active: r.active } }
async function act(f: () => Promise<unknown>, ok?: string) {
  if (busy.value) return
  busy.value = true; error.value = ''; notice.value = ''
  try { await f(); if (ok) notice.value = ok; await load() } catch (e) { error.value = jgError(e) }
  busy.value = false
}
const saveRule = () => act(async () => {
  const x = editing.value!
  if (x.id) await put(`${base}/store-rules/${x.id}`, x)
  else await post(`${base}/store-rules`, { rules: [x] })
  editing.value = null
}, t('jg.s.saved'))
const toggle = (r: StoreRule) => act(() => put(`${base}/store-rules/${r.id}`, { cat: r.cat, body: r.body, suggest: r.suggest, level: r.level, branches: r.branches, active: !r.active }))
function useTemplate(s: TplSet) {
  const list = templateRules(s)
  if (!confirm(t('jg.s.tpl_confirm', { set: t('jg.s.tpl.' + s), n: list.length }))) return
  void act(() => post(`${base}/store-rules`, { rules: list }), t('jg.s.saved'))
}
const saveSettings = () => act(() => put(`${base}/discipline-settings`, set.value), t('jg.s.saved'))
const storeName = (id: number) => stores.value.find(s => s.id === id)?.name ?? `#${id}`
</script>

<template>
  <section class="ox-split jg-set" data-testid="jg-settings">
    <div class="ox-panel" data-testid="jg-rules">
      <div class="ox-panel-h"><h2>{{ t('jg.s.rules') }}</h2><span class="grow"></span>
        <button v-if="owner" class="btn small" data-testid="jg-rule-new" @click="editing = blank()">＋ {{ t('jg.s.add') }}</button></div>
      <p class="small muted">{{ t('jg.s.rules_hint') }}</p>
      <div v-if="error" class="banner bad small">{{ error }}</div>
      <div v-if="notice" class="banner ok small" data-testid="jg-set-notice">{{ notice }}</div>
      <div v-if="owner" class="row wrap jg-tpl"><span class="small muted">{{ t('jg.s.template') }}</span>
        <button v-for="s in (['food', 'retail', 'general'] as const)" :key="s" class="btn small" :data-tpl="s" :disabled="busy" @click="useTemplate(s)">{{ t('jg.s.tpl.' + s) }}</button></div>
      <div v-for="r in rules" :key="r.id" class="jg-srule" :class="{ off: !r.active || !r.here }" :data-no="r.no">
        <div class="row between"><b>{{ ruleName(r) }}</b>
          <span class="small muted"><template v-if="!r.active">{{ t('jg.s.stopped') }} · </template><template v-else-if="!r.here">{{ t('jg.s.other_store') }} · </template>
            {{ t('jg.s.version', { n: r.version }) }}<template v-if="r.here && r.active"> · <span data-testid="jg-read-n">{{ t('jg.s.read_n', { read: r.read, staff: r.staff }) }}</span></template></span></div>
        <p>{{ r.body_tr || r.body }}</p>
        <p v-if="r.suggest || r.level" class="small muted">{{ r.suggest_tr || r.suggest }}<template v-if="r.level"> · {{ t('jg.s.level') }} {{ levelText(r.level) }}</template>
          <template v-if="r.branches.length"> · {{ r.branches.map(storeName).join('、') }}</template></p>
        <div v-if="owner" class="row"><button class="btn link small" :data-edit="r.no" @click="edit(r)">{{ t('rq.o.edit') }}</button>
          <button class="btn link small" :data-toggle="r.no" @click="toggle(r)">{{ r.active ? t('jg.s.stop') : t('jg.s.start') }}</button></div>
      </div>
      <form v-if="editing" class="stack jg-sform" data-testid="jg-rule-form" @submit.prevent="saveRule">
        <label>{{ t('jg.s.cat') }}<select v-model="editing.cat" data-testid="jg-rule-cat"><option v-for="c in ruleCats" :key="c" :value="c">{{ t('jg.cat.' + c) }}</option></select></label>
        <label>{{ t('jg.s.body') }}<textarea v-model="editing.body" rows="2" maxlength="500" data-testid="jg-rule-body"></textarea></label>
        <label>{{ t('jg.s.suggest') }}<input v-model="editing.suggest" maxlength="120" :placeholder="t('jg.s.suggest_ph')" data-testid="jg-rule-suggest" /></label>
        <label>{{ t('jg.s.level') }}<select v-model="editing.level"><option value="">{{ t('jg.s.level_none') }}</option>
          <option v-for="l in warnLevels" :key="l" :value="l">{{ levelText(l) }}</option></select></label>
        <div v-if="stores.length > 1" class="stack"><span>{{ t('jg.s.stores') }}</span>
          <label class="chk"><input type="checkbox" :checked="!editing.branches.length" @change="editing.branches = []" /> {{ t('jg.s.all_stores') }}</label>
          <label v-for="s in stores" :key="s.id" class="chk"><input v-model="editing.branches" type="checkbox" :value="s.id" /> {{ s.name }}</label></div>
        <p class="small muted">{{ t('jg.w.rules_hint') }}</p>
        <div class="row"><button class="btn primary" :disabled="busy || !editing.body.trim()" data-testid="jg-rule-save">{{ t('jg.s.save') }}</button>
          <button class="btn" type="button" @click="editing = null">{{ t('jg.s.cancel') }}</button></div>
      </form>
    </div>
    <div v-if="set" class="ox-panel" data-testid="jg-dset">
      <div class="ox-panel-h"><h2>{{ t('jg.s.warn_h') }}</h2></div>
      <label v-for="l in warnLevels" :key="l" class="rq-setrow">{{ t('jg.s.months', { level: levelText(l) }) }}
        <input v-model.number="set[`${l}_months`]" type="number" min="1" max="36" :disabled="!owner" :data-months="l" /></label>
      <label class="rq-setrow">{{ t('jg.s.explain_days') }}
        <input :value="set.explain_days ?? ''" type="number" min="1" max="14" :placeholder="String(set.explain_default)" :disabled="!owner" data-testid="jg-explain-days"
          @input="set.explain_days = ($event.target as HTMLInputElement).value ? Number(($event.target as HTMLInputElement).value) : null" /></label>
      <p class="small muted">{{ t('jg.s.explain_default', { n: set.explain_default }) }}</p>
      <label class="rq-setrow">{{ t('jg.s.late_hint') }}
        <input v-model.number="set.late_hint" type="number" min="0" max="31" :disabled="!owner" data-testid="jg-late-hint" /></label>
      <p class="small muted">{{ t('jg.s.late_hint_note') }}</p>
      <label class="rq-setrow">{{ t('jg.s.honor') }}
        <input v-model="set.honor_board" type="checkbox" :disabled="!owner" data-testid="jg-honor" /></label>
      <p class="small muted">{{ t('jg.s.honor_note') }}</p>
      <button v-if="owner" class="btn primary" :disabled="busy" data-testid="jg-dset-save" @click="saveSettings">{{ t('jg.s.save') }}</button>
      <p v-else class="small muted">{{ t('rq.o.s.owner_only') }}</p>
    </div>
  </section>
</template>

<style scoped>
.jg-set { margin-top: 14px; }
.rq-setrow { display: flex; justify-content: space-between; align-items: center; gap: 10px; padding: 8px 0; border-bottom: 1px solid #f0e6d8; flex-wrap: wrap; }
.rq-setrow input[type=number] { width: 90px; }
.jg-tpl { gap: 6px; align-items: center; margin: 6px 0 10px; }
.jg-srule { border-top: 1px solid var(--line, #eee); padding: 8px 0; }
.jg-srule p { margin: 4px 0; }
.jg-srule.off { opacity: .6; }
.jg-sform { border: 1px solid var(--line, #ddd); border-radius: 8px; padding: 10px; margin-top: 10px; gap: 8px; }
.jg-sform label { display: flex; flex-direction: column; gap: 4px; }
.jg-sform label.chk { flex-direction: row; }
</style>
