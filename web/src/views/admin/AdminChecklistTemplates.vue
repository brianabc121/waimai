<script setup lang="ts">
// The platform's checklist templates (docs/CHECKLIST_DESIGN.md §16): the
// ones every store sees under "每日清单 → 模板", by kind of store. The
// built-in ones can be changed, turned off and restored; new ones written.
// Written in Chinese with the stores' own editor; translated when saved.
import { computed, onMounted, reactive, ref } from 'vue'
import { del, get, post, put } from '../../api'
import { t } from '../../i18n'
import { blankItem, ckError, whenText, whoText, type Checklist, type CkPage } from '../../checklist'
import ChecklistEditor from '../checklist/ChecklistEditor.vue'
import '../checklist/strings'
import '../checklist/strings2'
import '../checklist/strings3'
import './cktStrings'

interface Tpl {
  key: string; kind: string; status: 'on' | 'off'; sort: number; builtin: boolean; changed: boolean
  list: Checklist; updated_at: string | null; updated_by: string; langs: string[]
}
const KINDS = ['food', 'drink', 'retail', 'beauty', 'parcel', 'rider']
const tpls = ref<Tpl[]>([])
const error = ref(''), done = ref(''), busy = ref(false)
const kind = ref('food')
async function load() {
  try { tpls.value = (await get<{ templates: Tpl[] }>('/admin/checklist-templates')).templates } catch (e) { error.value = ckError(e) }
}
onMounted(load)
const shown = computed(() => tpls.value.filter(x => x.kind === kind.value))
const count = (k: string) => tpls.value.filter(x => x.kind === k && x.status === 'on').length
// the editor has no store, no people, no shifts
const page: CkPage = { lists: [], stores: [], stations: [], custom_posts: [], shifts: [], staff: [], manage: true }

const editing = ref<{ key: string; list: Checklist } | null>(null)
const meta = reactive({ kind: 'food', status: 'on' as 'on' | 'off', sort: 0 })
function edit(x: Tpl | null) {
  error.value = ''; done.value = ''
  if (x) {
    Object.assign(meta, { kind: x.kind, status: x.status, sort: x.sort })
    editing.value = { key: x.key, list: JSON.parse(JSON.stringify(x.list)) }
  } else {
    Object.assign(meta, { kind: kind.value, status: 'on', sort: tpls.value.length })
    editing.value = { key: '', list: blank() }
  }
}
function blank(): Checklist {
  return { id: 0, branch_id: 0, name: '', icon: '', status: 'on', split: 'shared', days_kind: 'daily', weekdays: [], monthdays: [], once_day: '',
    start_anchor: 'open', start_at: '09:00', start_offset: -30, start_shift: '', times: [], every_min: 0, every_until: '', due_min: 30, due_anchor: true,
    close_min: 120, grace_min: 10, remind_start: false, remind_at: true, remind_before: 10, remind_late: true, escalate_min: 15,
    branches: [], targets: [{ kind: 'all' }], items: [blankItem()] }
}
const body = (x: { kind: string; status: string; sort: number }, list: Checklist) => ({ kind: x.kind, status: x.status, sort: x.sort, list })
async function submit(list: Checklist) {
  const e = editing.value
  if (!e) return
  busy.value = true; error.value = ''
  try {
    if (e.key) await put(`/admin/checklist-templates/${e.key}`, body(meta, list))
    else await post('/admin/checklist-templates', body(meta, list))
    editing.value = null; kind.value = meta.kind; done.value = t('ad.ckt.saved', { name: list.name })
    await load()
  } catch (x) { error.value = ckError(x) }
  busy.value = false
}
async function act(fn: () => Promise<unknown>, ok = '') {
  busy.value = true; error.value = ''; done.value = ''
  try { await fn(); done.value = ok; await load() } catch (x) { error.value = ckError(x) }
  busy.value = false
}
const setOn = (x: Tpl, on: boolean) => act(() => put(`/admin/checklist-templates/${x.key}`, body({ ...x, status: on ? 'on' : 'off' }, x.list)))
function reset(x: Tpl) {
  if (confirm(t(x.builtin ? 'ad.ckt.reset_q' : 'ad.ckt.delete_q', { name: x.list.name }))) void act(() => del(`/admin/checklist-templates/${x.key}`))
}
const day = (s: string | null) => (s ? s.slice(0, 10) : '')
</script>

<template>
  <div class="adm-page" data-testid="ckt-page">
    <template v-if="!editing">
      <div class="row between wrap" style="gap:10px">
        <div class="ox-chips"><button v-for="k in KINDS" :key="k" :class="{ on: kind === k }" :data-kind="k" @click="kind = k">{{ t('dk.tpl.kind.' + k) }}
          <span class="n">{{ count(k) }}</span></button></div>
        <button class="btn primary" data-testid="ckt-new" @click="edit(null)">＋ {{ t('ad.ckt.new') }}</button>
      </div>
      <p class="small muted" style="margin:0">{{ t('ad.ckt.hint') }}</p>
      <div v-if="error" class="banner bad">{{ error }}</div>
      <div v-else-if="done" class="banner ok" data-testid="ckt-done">{{ done }}</div>
      <div class="ox-panel flush">
        <div v-for="x in shown" :key="x.key" class="tplrow" :class="{ off: x.status === 'off' }" :data-key="x.key" :data-name="x.list.name">
          <div class="grow">
            <div><b>{{ x.list.icon }} {{ x.list.name }}</b>
              <span class="ox-pill plain">{{ t(x.builtin ? 'ad.ckt.builtin' : 'ad.ckt.own') }}</span>
              <span v-if="x.builtin && x.changed" class="ox-pill warn">{{ t('ad.ckt.changed') }}</span>
              <span v-if="x.status === 'off'" class="ox-pill bad">{{ t('ad.ckt.off') }}</span></div>
            <div class="small muted">{{ whenText(x.list) }} · {{ whoText(x.list, []) }} · {{ t('ad.ckt.items_n', { n: x.list.items.length }) }}
              · {{ t('ad.ckt.langs_n', { n: x.langs.length }) }}<template v-if="x.updated_at"> · {{ t('ad.ckt.updated', { who: x.updated_by || '—', at: day(x.updated_at) }) }}</template></div>
            <div class="small items">{{ x.list.items.map(i => i.name).join('、') }}</div>
          </div>
          <div class="acts">
            <button class="btn small" data-act="edit" @click="edit(x)">{{ t('ad.ckt.edit') }}</button>
            <button class="btn small" :disabled="busy" data-act="toggle" @click="setOn(x, x.status !== 'on')">{{ t(x.status === 'on' ? 'ad.ckt.turn_off' : 'ad.ckt.turn_on') }}</button>
            <button v-if="x.builtin && x.changed" class="btn small" :disabled="busy" data-act="reset" @click="reset(x)">{{ t('ad.ckt.reset') }}</button>
            <button v-if="!x.builtin" class="btn small danger" :disabled="busy" data-act="delete" @click="reset(x)">{{ t('ad.ckt.delete') }}</button>
          </div>
        </div>
        <p v-if="!shown.length" class="ox-empty">{{ t('ad.ckt.none') }}</p>
      </div>
    </template>

    <template v-else>
      <div v-if="error" class="banner bad" data-testid="ckt-error">{{ error }}</div>
      <ChecklistEditor :key="editing.key || 'new'" :list="editing.list" :page="page" tpl @close="editing = null" @submit="submit">
        <template #extra>
          <div class="f tplmeta"><span class="lb">{{ t('ad.ckt.kind') }}</span>
            <div class="row gap wrap">
              <select v-model="meta.kind" data-testid="ckt-kind"><option v-for="k in KINDS" :key="k" :value="k">{{ t('dk.tpl.kind.' + k) }}</option></select>
              <label class="chk"><input type="checkbox" :checked="meta.status === 'on'" data-testid="ckt-on" @change="meta.status = ($event.target as HTMLInputElement).checked ? 'on' : 'off'" /> {{ t('ad.ckt.status_on') }}</label>
              <label class="chk">{{ t('ad.ckt.sort') }} <input v-model.number="meta.sort" type="number" min="0" max="999" class="num" /></label>
            </div></div>
        </template>
      </ChecklistEditor>
    </template>
  </div>
</template>

<style scoped>
.tplrow { display: flex; gap: 12px; align-items: flex-start; padding: 12px 14px; border-bottom: 1px solid var(--line); }
.tplrow.off { opacity: .6; }
.tplrow .grow { flex: 1; min-width: 0; display: grid; gap: 3px; }
.tplrow .ox-pill { margin-inline-start: 6px; }
.items { color: #6f5a4b; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.acts { display: flex; gap: 6px; flex-wrap: wrap; justify-content: flex-end; }
.n { margin-inline-start: 4px; opacity: .6; font-size: 12px; }
.tplmeta { display: grid; grid-template-columns: 80px minmax(0, 1fr); gap: 8px 12px; padding: 10px 0; border-bottom: 1px solid #f3ebdf; align-items: center; }
.tplmeta .lb { color: #6f5a4b; font-size: 14px; }
.row.gap { gap: 10px; align-items: center; }
.chk { display: flex; gap: 6px; align-items: center; }
.num { width: 72px; }
</style>
