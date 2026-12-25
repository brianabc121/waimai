<script setup lang="ts">
// A manager's look at one item (docs/CHECKLIST_DESIGN.md §9.2, mockup 09):
// the photos big, with the reference beside them; "fine" or "send it back"
// with a reason and the minutes to redo it in; a line on an item missed.
// The back office's "today" and the workbench's "全店" share it.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { blob, post } from '../../api'
import { t } from '../../i18n'
import { answerText, awayOf, ckError, hhmm, rangeText, retryPhoto, stateClass, type CkMark, type CkRun } from '../../checklist'
import './strings'
import './strings2'

const props = defineProps<{ mark: CkMark; run: CkRun; tz: string; branch: number; manage: boolean }>()
const emit = defineEmits<{ close: []; changed: [note: string] }>()
const base = `/merchant/branches/${props.branch}`
const error = ref('')
const busy = ref(false)

// the photos: this item's, and those of the one it redoes (both stay, §9.2)
const before = computed(() => props.mark.redo_of ? props.run.marks?.find(m => m.id === props.mark.redo_of) ?? null : null)
const urls = ref<Record<string, string>>({})
async function load(kind: 'photo' | 'ref', id: number) {
  const k = kind + id
  if (urls.value[k] !== undefined) return
  urls.value[k] = ''
  try { urls.value[k] = await blob(kind === 'photo' ? `${base}/checklist-photos/${id}` : `${base}/checklist-refs/${id}`) } catch (e) { if (retryPhoto(e)) delete urls.value[k] /* else purged */ }
}
watch(() => props.mark, m => {
  for (const id of m.photos) void load('photo', id)
  for (const id of m.refs) void load('ref', id)
  for (const id of before.value?.photos ?? []) void load('photo', id)
}, { immediate: true })
onBeforeUnmount(() => { for (const u of Object.values(urls.value)) if (u) URL.revokeObjectURL(u) })
const big = ref(0)
const shown = computed(() => props.mark.photos[big.value] ?? props.mark.photos[0])

const REASONS = ['dk.rv.r.partial', 'dk.rv.r.dirty', 'dk.rv.r.blurry', 'dk.rv.r.other']
const reason = ref('')
const line = ref('')
const minutes = ref(15)
const lookable = computed(() => props.mark.status === 'done' && props.mark.review !== 'redo')
const missed = computed(() => props.mark.status === 'missed')
const why = computed(() => {
  const r = reason.value && reason.value !== 'dk.rv.r.other' ? t(reason.value) : ''
  const l = line.value.trim()
  return r && l ? `${r}：${l}` : r || l
})

async function send(body: Record<string, unknown>, note: string) {
  busy.value = true; error.value = ''
  try { await post(`${base}/checklist-marks/${props.mark.id}/review`, body); emit('changed', note) } catch (e) { error.value = ckError(e) }
  busy.value = false
}
const fine = () => send({ ok: true, note: line.value.trim() }, t('dk.rv.ok_done'))
const redo = () => send({ redo: true, reason: why.value, minutes: minutes.value }, t('dk.rv.redo_done', { name: props.mark.done_by_name || '' }))
const rangeOf = (m: CkMark) => rangeText(m.low, m.high, m.unit)
const missedNote = ref(props.mark.review_note)
const noteMissed = () => send({ note: missedNote.value.trim() }, t('dk.rv.note_done'))
</script>

<template>
  <div class="sheet-mask" data-testid="ck-review" @click.self="emit('close')">
    <div class="ckrv">
      <div class="row between head">
        <div><b>{{ run.icon }} {{ run.name }} · {{ mark.name }}</b>
          <div class="small muted">{{ hhmm(run.starts_at, tz) }}<template v-if="mark.at_time"> · {{ t('dk.rv.at', { at: hhmm(mark.at_time, tz) }) }}</template></div></div>
        <span class="pill" :class="stateClass(mark.state)">{{ mark.state === 'late' ? t('dk.overdue_n', { n: mark.late_min }) : t('dk.st.' + mark.state) }}</span>
        <button class="btn link" :aria-label="t('close')" @click="emit('close')">×</button>
      </div>

      <div v-if="mark.photos.length" class="stage">
        <img :src="urls['photo' + shown] || undefined" alt="" data-testid="ck-review-photo" />
        <div v-if="mark.photos.length > 1" class="strip">
          <button v-for="(id, i) in mark.photos" :key="id" :class="{ on: i === big }" @click="big = i"><img :src="urls['photo' + id] || undefined" alt="" /></button>
        </div>
      </div>
      <div v-if="mark.refs.length || before?.photos.length" class="side">
        <div v-if="mark.refs.length" class="refs"><span class="small muted">{{ t('dk.rv.ref') }}</span>
          <img v-for="id in mark.refs" :key="id" :src="urls['ref' + id] || undefined" alt="" /></div>
        <div v-if="before?.photos.length" class="refs"><span class="small muted">{{ t('dk.rv.before', { at: hhmm(before.done_at, tz) }) }}</span>
          <img v-for="id in before.photos" :key="id" :src="urls['photo' + id] || undefined" alt="" /></div>
      </div>

      <div class="facts small">
        <div v-if="mark.done_at">{{ mark.done_by_name }} {{ hhmm(mark.done_at, tz) }}<template v-if="mark.late_min"> · {{ t('dk.late_n', { n: mark.late_min }) }}</template>
          <template v-if="mark.via === 'desk'"> · {{ t('dk.rv.desk') }}</template>
          <template v-else-if="awayOf(mark) !== null"> · {{ t('dk.away', { m: awayOf(mark)! }) }}</template></div>
        <div v-if="answerText(mark)" :class="{ abn: mark.abnormal }" data-testid="ck-review-answer">{{ answerText(mark) }}
          <template v-if="mark.method === 'number' && (mark.low !== null || mark.high !== null)"> · {{ t('dk.rv.normal', { r: rangeOf(mark) }) }}</template></div>
        <div v-if="mark.purged" class="muted">{{ t('dk.purged', { n: mark.purged }) }}</div>
        <div v-if="mark.review === 'ok'" class="okc">✓ {{ t('dk.looked_ok', { who: mark.review_by }) }}<template v-if="mark.review_note"> · {{ mark.review_note }}</template></div>
        <div v-if="mark.review === 'redo'" class="bad">{{ t('dk.sent_back', { who: mark.review_by, why: mark.review_note }) }}</div>
        <div v-if="missed && mark.review_note && !manage" class="muted">{{ mark.review_note }}</div>
      </div>

      <div v-if="error" class="banner bad small">{{ error }}</div>

      <template v-if="manage && lookable">
        <div class="redo">
          <b>{{ t('dk.rv.redo_title') }}</b>
          <div class="chips"><button v-for="r in REASONS" :key="r" :class="{ on: reason === r }" :data-reason="r" @click="reason = reason === r ? '' : r">{{ t(r) }}</button></div>
          <input v-model="line" maxlength="60" :placeholder="t('dk.rv.line_ph')" data-testid="ck-review-line" />
          <div class="row gap"><span class="small muted">{{ t('dk.rv.minutes') }}</span>
            <div class="chips"><button v-for="n in [10, 15, 30]" :key="n" :class="{ on: minutes === n }" @click="minutes = n">{{ n }}</button></div></div>
        </div>
        <div class="row acts">
          <button class="btn" :disabled="busy || mark.review === 'ok'" data-testid="ck-review-ok" @click="fine">{{ t('dk.rv.ok') }}</button>
          <button class="btn primary" :disabled="busy || !why" data-testid="ck-review-redo" @click="redo">{{ mark.done_by_name ? t('dk.rv.redo_to', { name: mark.done_by_name }) : t('dk.rv.redo') }}</button>
        </div>
      </template>
      <template v-else-if="manage && missed">
        <b>{{ t('dk.rv.note_title') }}</b>
        <input v-model="missedNote" maxlength="100" :placeholder="t('dk.rv.note_ph')" data-testid="ck-review-note" />
        <button class="btn primary" :disabled="busy || !missedNote.trim()" data-testid="ck-review-save" @click="noteMissed">{{ t('dk.rv.note_save') }}</button>
      </template>
    </div>
  </div>
</template>

<style scoped>
.ckrv { background: #fff; border-radius: 14px; padding: 14px; width: min(94vw, 560px); max-height: 92vh; overflow-y: auto; margin: 4vh auto; display: grid; gap: 12px; }
.head { align-items: flex-start; gap: 8px; } .head > div { flex: 1; min-width: 0; }
.stage { display: grid; gap: 8px; }
.stage > img { width: 100%; max-height: 52vh; object-fit: contain; background: #222; border-radius: 10px; min-height: 180px; }
.strip { display: flex; gap: 6px; } .strip button { border: 2px solid transparent; padding: 0; border-radius: 8px; background: none; cursor: pointer; }
.strip button.on { border-color: var(--brand, #b42318); } .strip img { width: 56px; height: 56px; object-fit: cover; border-radius: 6px; display: block; }
.side { display: flex; gap: 14px; flex-wrap: wrap; }
.refs { display: flex; gap: 6px; align-items: center; } .refs img { width: 56px; height: 56px; object-fit: cover; border-radius: 6px; background: #f3ebdf; }
.facts { display: grid; gap: 4px; }
.abn { color: #a15c07; font-weight: 700; } .okc { color: #2f7a2a; } .bad { color: var(--bad, #b42318); }
.redo { display: grid; gap: 8px; border-top: 1px solid #f0e6d8; padding-top: 10px; }
.acts { gap: 10px; } .acts .btn { flex: 1; }
.gap { gap: 8px; align-items: center; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; }
.chips > button { padding: 6px 14px; border-radius: 999px; background: #fff; border: 1px solid #e6d9c7; font: inherit; font-size: 13.5px; color: #5b4636; cursor: pointer; }
.chips > button.on { background: #fdecea; border-color: #b42318; color: #b42318; font-weight: 700; }
.pill { padding: 2px 10px; border-radius: 999px; font-size: 12.5px; font-weight: 700; background: #efe9e1; color: #6f5a4b; white-space: nowrap; }
.pill.ok { background: #e6f2e2; color: #2f7a2a; } .pill.warn, .pill.abn { background: #fdf0d5; color: #a15c07; } .pill.bad { background: #fbe3df; color: #b42318; }
.pill.dark { background: #7a1f16; color: #fff; } .pill.info, .pill.brand { background: #e4ecf8; color: #2556a8; }
input { width: 100%; box-sizing: border-box; }
</style>
