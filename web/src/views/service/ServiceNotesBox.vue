<script setup lang="ts">
// The cards and the records of a service order at the desk (资料卡和服务档案,
// docs/SERVICE_DESIGN.md §5.8, docs/BOOKING_DESIGN.md §10.1): what needs care
// (in yellow), the card of each service filled in on the iPad when the guest
// has none, what was done for the guest last time, and today's record with
// its photos.
import { computed, ref, watch } from 'vue'
import { get, put } from '../../api'
import { dateTime } from '../me/me'
import { t } from '../../i18n'
import { answerText, type CardInput, type OrderCardLine, type OrderCards, type OrderRecords, type ProfileCard, type ServiceRecord } from '../../service'
import CardForm from './CardForm.vue'
import RecordEditor from './RecordEditor.vue'
import './svcStrings2'

const props = defineProps<{ orderId: number; branchBase: string; open: boolean }>()
const cards = ref<OrderCards | null>(null), recs = ref<OrderRecords | null>(null), error = ref(''), busy = ref(false)
async function load() {
  const [c, r] = await Promise.all([
    get<OrderCards>(`/merchant/service-orders/${props.orderId}/cards`).catch(() => null),
    get<OrderRecords>(`/merchant/service-orders/${props.orderId}/records`).catch(() => null),
  ])
  cards.value = c; recs.value = r
}
watch(() => props.orderId, () => void load(), { immediate: true })
const formOf = (l: OrderCardLine) => cards.value?.forms.find(f => f.subject === l.subject && f.on) ?? null
const cardById = computed(() => new Map((cards.value?.cards ?? []).map(c => [c.id, c])))
const cardOf = (l: OrderCardLine) => l.card_id ? cardById.value.get(l.card_id) ?? null : null
const lines = computed(() => cards.value?.lines ?? [])
const recordOf = (lineId: number) => recs.value?.lines.find(r => r.line_id === lineId) ?? null
const alerts = computed(() => [...new Set(lines.value.flatMap(l => cardOf(l)?.alerts ?? []))])
const answered = (c: ProfileCard) => (c.form?.questions ?? []).map(q => ({ q, a: answerText(q, c.answers[q.id]) })).filter(x => x.a)

const editing = ref<{ line: OrderCardLine; card: ProfileCard | null } | null>(null)
async function save(input: CardInput) {
  if (!editing.value) return
  busy.value = true; error.value = ''
  try {
    cards.value = (await put<{ cards: OrderCards }>(`/merchant/service-orders/${props.orderId}/cards`,
      { ...input, card_id: editing.value.card?.id ?? 0, line_id: editing.value.line.line_id })).cards
    editing.value = null
  } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
function saved(r: ServiceRecord) {
  if (!recs.value) return
  const i = recs.value.lines.findIndex(x => x.line_id === r.line_id)
  if (i >= 0) recs.value.lines[i] = r; else recs.value.lines.push(r)
}
</script>

<template>
  <div class="snb" data-testid="svc-notes">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-for="a in alerts" :key="a" class="alert" data-testid="svc-alert">⚠ {{ a }}</div>
    <div v-if="recs?.last" class="last" data-testid="svc-last">
      <b>{{ t('bk.rc.last', { time: dateTime(recs.last.at) }) }}</b> {{ recs.last.service }}<template v-if="recs.last.staff"> · {{ recs.last.staff }}</template>
      <div v-if="recs.last.note" class="small">{{ recs.last.note }}</div>
    </div>
    <template v-for="l in lines" :key="l.line_id">
      <div v-if="formOf(l) || open" class="ln">
        <div class="lt"><b>{{ l.name }}</b>
          <template v-if="formOf(l)">
            <span v-if="cardOf(l)" class="muted small">· {{ cardOf(l)!.name }}<template v-if="cardOf(l)!.expired"> ⚠ {{ t('bk.pf.expired') }}</template></span>
            <span class="grow"></span>
            <button class="btn small" data-testid="svc-card-fill" @click="editing = { line: l, card: cardOf(l) }">{{ cardOf(l) ? t('bk.pf.edit') : t('bk.pf.fill') }}</button>
          </template></div>
        <div v-if="cardOf(l)" class="ans">
          <div v-for="x in answered(cardOf(l)!)" :key="x.q.id" class="small"><span class="muted">{{ x.q.text }}：</span>{{ x.a }}</div></div>
        <RecordEditor v-if="open" :line-id="l.line_id" :record="recordOf(l.line_id)" :base="branchBase" @saved="saved" />
      </div>
    </template>
    <div v-if="editing && formOf(editing.line)" class="sheet-mask" @click.self="editing = null">
      <div class="sheet" data-testid="svc-card-sheet">
        <div class="sheet-head row between"><h2>{{ t('bk.pf.title') }} · {{ editing.line.name }}</h2><button class="btn link" @click="editing = null">✕</button></div>
        <div class="sheet-body"><CardForm :form="formOf(editing.line)!" :card="editing.card" :subject="editing.line.subject" staff :busy="busy" @save="save" @cancel="editing = null" /></div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.snb { display: grid; gap: 8px; }
.alert { background: #fff4cc; color: #7a5a00; border-radius: 8px; padding: 4px 10px; font-size: 13px; }
.last { background: #f6f1ea; border-radius: 8px; padding: 6px 10px; font-size: 13px; }
.ln { border: 1px dashed var(--line); border-radius: 10px; padding: 8px; display: grid; gap: 6px; }
.lt { display: flex; align-items: center; gap: 6px; }
.grow { flex: 1; }
.ans { display: grid; gap: 2px; }
</style>
