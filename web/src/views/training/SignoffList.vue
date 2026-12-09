<script setup lang="ts">
// 待确认 (docs/TRAINING_DESIGN.md §6.7, 效果图 08 右): those who learned a
// manual that asks for a trainer's check, for the owner, a manager with
// training.signoff or a trainer of the store. The trainer watches the person
// do it, ticks the key points of every step seen done, and says "会了" or
// "还不会" with why; the person hears either on the phone. The workbench's
// "学习" and the back office's "实操确认" tab both show it.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { get, post } from '../../api'
import { intlTag, locale, t } from '../../i18n'
import { errText, trainingBase, type TSignoff } from '../../training'
import './checkStrings'

const props = defineProps<{ mode: 'work' | 'office'; bid: number }>()
const emit = defineEmits<{ count: [n: number] }>()
const list = ref<TSignoff[] | null>(null)
const signer = ref(false)
const error = ref(''), note = ref('')

async function load() {
  const lang = encodeURIComponent(locale.value)
  const url = props.mode === 'work' ? `/work/training-signoffs?branch=${props.bid}&lang=${lang}` : `${trainingBase(props.bid)}/signoffs?lang=${lang}`
  try {
    const r = await get<{ signer: boolean; list: TSignoff[] }>(url)
    signer.value = r.signer; list.value = r.list; error.value = ''
    emit('count', r.list.length)
  } catch (e) { error.value = errText(e) }
}
onMounted(load)
watch(locale, load)
defineExpose({ load })

const day = (iso: string) => new Date(iso).toLocaleDateString(intlTag(), { month: 'short', day: 'numeric' })

// checking one person: the key points by step
const cur = reactive({ s: null as TSignoff | null, ticked: [] as string[], notYet: false, note: '', busy: false, error: '' })
const groups = computed(() => {
  const out: { step: number; title: string; items: TSignoff['checks'] }[] = []
  for (const c of cur.s?.checks ?? []) {
    const g = out.find(x => x.step === c.step)
    if (g) g.items.push(c); else out.push({ step: c.step, title: c.title, items: [c] })
  }
  return out
})
const all = computed(() => !!cur.s && cur.ticked.length === cur.s.checks.length)
function open(s: TSignoff) { Object.assign(cur, { s, ticked: [], notYet: false, note: '', busy: false, error: '' }) }
function tick(key: string) { cur.ticked = cur.ticked.includes(key) ? cur.ticked.filter(k => k !== key) : [...cur.ticked, key] }
async function send(ok: boolean) {
  const s = cur.s
  if (!s) return
  if (!ok && !cur.note.trim()) { cur.error = t('trn.so.need_why'); return }
  cur.busy = true; cur.error = ''
  const url = props.mode === 'work' ? `/work/training-signoffs/${s.manual_id}/${s.user_id}?branch=${props.bid}`
    : `${trainingBase(props.bid)}/signoffs/${s.manual_id}/${s.user_id}`
  try {
    await post(url, { ok, note: ok ? '' : cur.note.trim(), checks: cur.ticked })
    note.value = t(ok ? 'trn.so.ok_sent' : 'trn.so.not_yet_sent', { name: s.name })
    cur.s = null
    await load()
  } catch (e) { cur.error = errText(e); if (e && (e as { code?: string }).code === 'TRAINING_SIGNED') void load() } finally { cur.busy = false }
}
</script>

<template>
  <div v-if="signer || mode === 'office'" class="trs" :class="mode" data-testid="signoffs">
    <h3 v-if="mode === 'work' && list?.length" class="trl-h">{{ t('trn.so.list') }}</h3>
    <div v-if="note" class="banner ok small" data-testid="signoff-note-sent">{{ note }}</div>
    <div v-if="error" class="banner bad small">{{ error }}</div>
    <p v-if="mode === 'office' && list && !signer" class="muted">{{ t('trn.so.not_signer') }}</p>
    <p v-else-if="mode === 'office' && list && !list.length" class="ox-empty" data-testid="signoffs-empty">{{ t('trn.so.none') }}</p>
    <button v-for="s in list ?? []" :key="s.manual_id + ':' + s.user_id" type="button" class="trl-item trs-item" data-testid="signoff-row"
      :data-manual="s.manual_id" :data-user="s.user_id" @click="open(s)">
      <span class="trs-av">{{ s.name.slice(0, 1) }}</span>
      <span class="trl-main">
        <b>{{ s.name }}</b>
        <span class="small muted">{{ s.title }}</span>
        <span class="trl-state wait">{{ t('trn.so.learned_on', { day: day(s.done_at) }) }}</span>
      </span>
      <span class="trs-go">{{ t('trn.so.go') }} <span class="rtl-flip">›</span></span>
    </button>

    <div v-if="cur.s" class="sheet-mask" @click.self="!cur.busy && (cur.s = null)">
      <div class="sheet center trs-sheet" data-testid="signoff-sheet">
        <div class="sheet-head"><h2>{{ cur.s.name }} · {{ cur.s.title }}</h2></div>
        <div class="sheet-body stack">
          <p class="small muted" style="margin: 0">{{ t('trn.so.how') }}</p>
          <p v-if="!cur.s.checks.length" class="small">{{ t('trn.so.no_points') }}</p>
          <div v-for="g in groups" :key="g.step" class="trs-group">
            <span class="small muted">{{ t('trn.ed.step_n', { n: g.step }) }}<template v-if="g.title"> · {{ g.title }}</template></span>
            <label v-for="c in g.items" :key="c.key" class="trs-check" :class="{ on: cur.ticked.includes(c.key) }">
              <input type="checkbox" :checked="cur.ticked.includes(c.key)" :data-check="c.key" @change="tick(c.key)" /><span>{{ c.text }}</span></label>
          </div>
          <template v-if="cur.notYet">
            <label class="stack"><span>{{ t('trn.so.why') }}</span>
              <textarea v-model="cur.note" rows="2" maxlength="200" :placeholder="t('trn.so.why_ph')" data-testid="signoff-why"></textarea></label>
          </template>
          <div v-if="cur.error" class="banner bad small" data-testid="signoff-error">{{ cur.error }}</div>
        </div>
        <div class="sheet-foot row" style="gap: 8px">
          <template v-if="cur.notYet">
            <button class="btn" :disabled="cur.busy" @click="cur.notYet = false">{{ t('trn.cancel') }}</button>
            <button class="btn primary grow" :disabled="cur.busy || !cur.note.trim()" data-act="send-not-yet" @click="send(false)">{{ t('trn.so.send_not_yet') }}</button>
          </template>
          <template v-else>
            <button class="btn" :disabled="cur.busy" data-act="not-yet" @click="cur.notYet = true">{{ t('trn.so.not_yet') }}</button>
            <button class="btn primary grow" :disabled="cur.busy || !all" data-act="sign-ok" @click="send(true)">{{ t('trn.so.ok') }}</button>
          </template>
        </div>
      </div>
    </div>
  </div>
</template>

<style>
.trs { display: grid; gap: 10px; }
.trs.office { max-width: 760px; }
.trs-av { width: 42px; height: 42px; border-radius: 50%; background: #f6e7c8; color: #8a5a00; display: grid; place-items: center; font-weight: 700; flex: none; }
.trs-go { color: var(--brand); font-weight: 700; font-size: 13.5px; white-space: nowrap; }
.trl-state.wait { color: #a15c07; }
.trs-group { display: grid; gap: 6px; }
.trs-check { display: flex; gap: 10px; align-items: flex-start; padding: 10px 12px; border: 1px solid var(--line); border-radius: 10px; cursor: pointer; }
.trs-check.on { border-color: #9fd09c; background: #f3faf1; }
.trs-check input { margin-top: 3px; width: 18px; height: 18px; flex: none; }
.trs-sheet .sheet-head h2 { font-size: 17px; margin: 0; overflow-wrap: anywhere; }
</style>
