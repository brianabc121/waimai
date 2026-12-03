<script setup lang="ts">
// The cards of a service order on the guest's order page (资料卡,
// docs/SERVICE_DESIGN.md §5.8): for each service, the guest (or their pet,
// their car) it is for, filled in before coming or picked from the cards
// they have at the store. Only the store reads them.
import { computed, onMounted, ref } from 'vue'
import { ApiError, get, put } from '../../api'
import { t } from '../../i18n'
import type { CardInput, OrderCardLine, OrderCards, ProfileCard } from '../../service'
import CardForm from './CardForm.vue'
import './svcStrings2'

// name: the booking's, the first guest's own card starts with it
const props = defineProps<{ token: string; name?: string }>()
const data = ref<OrderCards | null>(null), error = ref(''), busy = ref(false)
const path = computed(() => `/customer/orders/${encodeURIComponent(props.token)}/cards`)
onMounted(async () => { data.value = await get<OrderCards>(path.value).catch(() => null) })
const formOf = (l: OrderCardLine) => data.value?.forms.find(f => f.subject === l.subject && f.on) ?? null
const rows = computed(() => (data.value?.lines ?? []).filter(l => formOf(l)))
const many = computed(() => new Set(rows.value.map(l => l.guest)).size > 1)
const cardById = computed(() => new Map((data.value?.cards ?? []).map(c => [c.id, c])))
const cardOf = (l: OrderCardLine) => l.card_id ? cardById.value.get(l.card_id) ?? null : null
const others = (l: OrderCardLine) => (data.value?.cards ?? []).filter(c => c.subject === l.subject && c.id !== l.card_id)

const editing = ref<{ line: OrderCardLine; card: ProfileCard | null } | null>(null)
async function send(body: Record<string, unknown>) {
  busy.value = true; error.value = ''
  try {
    data.value = (await put<{ cards: OrderCards }>(path.value, body)).cards
    editing.value = null
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'CONSENT_NEEDED' ? t('bk.pf.need_consent') : (e as Error).message
  }
  busy.value = false
}
const save = (input: CardInput) => editing.value && send({ ...input, card_id: editing.value.card?.id ?? 0, line_id: editing.value.line.line_id })
const use = (l: OrderCardLine, c: ProfileCard) => send({ card_id: c.id, line_id: l.line_id, subject: c.subject, name: '', answers: {}, consent: false })
</script>

<template>
  <section v-if="rows.length" class="ocb" data-testid="order-cards">
    <h3>{{ t('bk.pf.title') }}</h3>
    <p class="muted small">{{ t('bk.pf.order_hint') }}</p>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-for="l in rows" :key="l.line_id" class="ln" data-testid="order-card-line" :data-line="l.line_id">
      <div class="top"><span class="grow">{{ l.name }}<small v-if="many"> · {{ t('bk.guest_n', { n: l.guest }) }}</small></span>
        <template v-if="cardOf(l)"><span class="done" data-testid="order-card-done">✓ {{ cardOf(l)!.name }}</span>
          <button class="btn small" data-testid="order-card-edit" @click="editing = { line: l, card: cardOf(l) }">{{ t('bk.pf.edit') }}</button></template>
        <button v-else class="btn small primary" data-testid="order-card-fill" @click="editing = { line: l, card: null }">{{ t('bk.pf.fill') }}</button></div>
      <div v-if="cardOf(l)?.expired" class="warn">{{ t('bk.pf.expired_tell', { names: cardOf(l)!.name }) }}</div>
      <div v-if="others(l).length" class="use"><span class="muted small">{{ t('bk.pf.use') }}</span>
        <button v-for="c in others(l)" :key="c.id" class="chip" :disabled="busy" @click="use(l, c)">{{ c.name }}</button></div>
    </div>
    <div v-if="editing" class="sheet-mask" @click.self="editing = null">
      <div class="sheet">
        <div class="sheet-head row between"><h2>{{ t('bk.pf.title') }} · {{ editing.line.name }}</h2><button class="btn link" @click="editing = null">✕</button></div>
        <div class="sheet-body">
          <CardForm :form="formOf(editing.line)!" :card="editing.card" :subject="editing.line.subject" :name="editing.line.subject === 'person' && editing.line.guest === 1 ? props.name : ''" :busy="busy" @save="save" @cancel="editing = null" />
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.ocb { background: var(--paper, #fff); border: 1px solid #efe3d1; border-radius: 14px; padding: 12px 14px; display: grid; gap: 8px; }
.ocb h3 { margin: 0; font-size: 15px; }
.ocb p { margin: 0; }
.ln { border-top: 1px dashed #efe3d1; padding-top: 8px; display: grid; gap: 6px; }
.top { display: flex; align-items: center; gap: 8px; }
.grow { flex: 1; min-width: 0; }
.top small { color: var(--muted); }
.done { color: #1f7a3f; font-weight: 600; font-size: 13px; }
.warn { background: #fff4cc; color: #7a5a00; border-radius: 8px; padding: 4px 8px; font-size: 12.5px; }
.use { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.chip { border: 1px solid #e3d3bb; background: #fff; border-radius: 999px; padding: 3px 10px; font: inherit; font-size: 12.5px; cursor: pointer; }
</style>
