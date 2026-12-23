<script setup lang="ts">
// Starting a poll in a group customers made (docs/USER_GROUP_DESIGN.md
// §11.1): a question, two to ten answers (words, the stores one keeps or
// ordered from, or the store or goods whose card was just copied), whether
// several may be chosen, whether it names who chose what, and when it ends.
import { computed, onMounted, ref, watch } from 'vue'
import { currentClip, type Clip } from '../../cardClip'
import { cardKey, type CardView } from '../../cards'
import type { CardRef } from '../../cardRefs'
import { t } from '../../i18n'
import { groupError } from '../../groups'
import { ownPollStores, POLL_HOURS, POLL_MAX, POLL_MIN, POLL_OPT_MAX, POLL_Q_MAX, type OwnPollIn } from '../../ownPolls'

defineProps<{ busy?: boolean; error?: string }>()
const emit = defineEmits<{ send: [p: OwnPollIn]; close: [] }>()

// an answer: words typed here, or a card (shown by the name and picture it had when picked)
interface Row { text: string; card?: CardRef; pic?: string }
const question = ref('')
const rows = ref<Row[]>([{ text: '' }, { text: '' }])
const multi = ref(false)
const named = ref(true)
const hours = ref(24)
const wrong = ref('')
const room = computed(() => POLL_MAX - rows.value.length)
// what was wrong is said until something is changed
watch([question, rows], () => { wrong.value = '' }, { deep: true })
const has = (c: CardRef) => rows.value.some(r => r.card && cardKey(r.card) === cardKey(c))

function add() { if (room.value > 0) rows.value.push({ text: '' }) }
function drop(i: number) {
  rows.value.splice(i, 1)
  while (rows.value.length < POLL_MIN) rows.value.push({ text: '' })
}
// a card takes the place of the first empty answer, or goes last
function addCard(card: CardRef, name: string, pic?: string) {
  if (has(card)) return
  const row: Row = { text: name, card: { k: card.k, id: card.id, b: card.b }, pic }
  const empty = rows.value.findIndex(r => !r.card && !r.text.trim())
  if (empty >= 0) rows.value[empty] = row
  else if (room.value > 0) rows.value.push(row)
}

// the card copied in the last half hour, when it is a store or goods
const clip = ref<Clip | null>(null)
onMounted(() => {
  const c = currentClip()
  clip.value = c && (c.card.k === 'store' || c.card.k === 'item') ? c : null
})

// the stores to pick from
const picking = ref(false)
const stores = ref<CardView[] | null>(null)
const picked = ref<string[]>([])
async function openStores() {
  picking.value = true; picked.value = []
  if (stores.value) return
  try { stores.value = (await ownPollStores()).stores } catch (e) { stores.value = []; wrong.value = groupError(e) }
}
const free = computed(() => rows.value.filter(r => !r.card && !r.text.trim()).length + room.value)
function tick(v: CardView) {
  const k = cardKey(v)
  if (picked.value.includes(k)) picked.value = picked.value.filter(x => x !== k)
  else if (picked.value.length < free.value) picked.value = [...picked.value, k]
}
function takeStores() {
  for (const v of stores.value ?? []) if (picked.value.includes(cardKey(v))) addCard({ k: v.k, id: v.id, b: v.b }, v.name ?? '', v.pic || v.logo)
  picking.value = false
}

function submit() {
  wrong.value = ''
  const q = question.value.trim()
  const options = rows.value.filter(r => r.card || r.text.trim()).map(r => r.card ? { card: r.card } : { text: r.text.trim() })
  if (!q || options.length < POLL_MIN) { wrong.value = t('ug.pl.need'); return }
  const keys = options.map(o => o.card ? 'c:' + cardKey(o.card) : 't:' + (o.text ?? '').toLowerCase())
  if (new Set(keys).size !== keys.length) { wrong.value = t('ug.pl.same'); return }
  emit('send', { question: q, options, multi: multi.value, named: named.value, hours: hours.value })
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <!-- the stores to pick answers from -->
    <div v-if="picking" class="sheet opf" role="dialog" :aria-label="t('ug.pl.stores_title')" data-testid="poll-stores">
      <div class="sheet-head row between"><b>{{ t('ug.pl.stores_title') }}</b><button type="button" class="btn link" @click="picking = false">{{ t('close') }}</button></div>
      <div class="opf-body">
        <p v-if="!stores" class="small muted">…</p>
        <p v-else-if="!stores.length" class="small muted" data-testid="poll-stores-none">{{ t('ug.pl.stores_none') }}</p>
        <button v-for="v in stores ?? []" :key="cardKey(v)" type="button" class="opf-store" :class="{ on: picked.includes(cardKey(v)) }" :disabled="has(v)"
          data-testid="poll-store" :data-on="picked.includes(cardKey(v)) || null" @click="tick(v)">
          <img v-if="v.pic || v.logo" :src="v.pic || v.logo" alt="" loading="lazy" /><span v-else class="opf-ph">{{ [...(v.name ?? '')][0] }}</span>
          <span class="tx">{{ v.name }}</span><i aria-hidden="true">{{ has(v) || picked.includes(cardKey(v)) ? '✓' : '' }}</i>
        </button>
      </div>
      <div class="opf-foot">
        <button type="button" class="btn primary" :disabled="!picked.length" data-testid="poll-stores-ok" @click="takeStores">{{ t('ug.pl.stores_ok', { n: picked.length }) }}</button>
      </div>
    </div>

    <form v-else class="sheet opf" role="dialog" :aria-label="t('ug.pl.new')" data-testid="poll-form" @submit.prevent="submit">
      <div class="sheet-head row between"><b>{{ t('ug.pl.new') }}</b><button type="button" class="btn link" @click="emit('close')">{{ t('close') }}</button></div>
      <div class="opf-body">
        <label class="opf-l" for="opf-q">{{ t('ug.pl.q') }}</label>
        <input id="opf-q" v-model="question" type="text" :maxlength="POLL_Q_MAX" :placeholder="t('ug.pl.q_ph')" data-testid="poll-q" />
        <span class="opf-l">{{ t('ug.pl.opts') }}</span>
        <div v-for="(r, i) in rows" :key="i" class="opf-row" data-testid="poll-row">
          <span v-if="r.card" class="opf-card" data-testid="poll-card" :data-k="r.card.k">
            <img v-if="r.pic" :src="r.pic" alt="" /><span class="tx">{{ r.text }}</span></span>
          <input v-else v-model="r.text" type="text" :maxlength="POLL_OPT_MAX" :placeholder="t('ug.pl.opt_ph', { n: i + 1 })" :aria-label="t('ug.pl.opt_ph', { n: i + 1 })" data-testid="poll-opt" />
          <button v-if="rows.length > POLL_MIN || r.card" type="button" class="opf-x" :aria-label="t('ug.pl.del')" :title="t('ug.pl.del')" data-testid="poll-del" @click="drop(i)">×</button>
        </div>
        <div class="opf-adds">
          <button type="button" class="btn small" :disabled="room <= 0" data-testid="poll-add" @click="add">＋ {{ t('ug.pl.add') }}</button>
          <button type="button" class="btn small" :disabled="free <= 0" data-testid="poll-add-store" @click="openStores">🏪 {{ t('ug.pl.add_store') }}</button>
          <button v-if="clip && !has(clip.card)" type="button" class="btn small" :disabled="free <= 0" data-testid="poll-paste" @click="addCard(clip.card, clip.name, clip.pic)">
            {{ t('ug.pl.paste', { name: clip.name }) }}</button>
        </div>
        <label class="opf-check"><input v-model="multi" type="checkbox" data-testid="poll-multi" /><span>{{ t('ug.pl.set_multi') }}</span></label>
        <label class="opf-check"><input v-model="named" type="checkbox" data-testid="poll-named" /><span>{{ t('ug.pl.set_named') }}<small>{{ t('ug.pl.set_named_hint') }}</small></span></label>
        <span class="opf-l">{{ t('ug.pl.hours') }}</span>
        <div class="opf-hours" role="radiogroup" :aria-label="t('ug.pl.hours')">
          <button v-for="h in POLL_HOURS" :key="h" type="button" role="radio" :aria-checked="hours === h" :class="{ on: hours === h }" data-testid="poll-hours" :data-h="h" @click="hours = h">{{ t('ug.pl.h' + h) }}</button>
        </div>
        <p v-if="wrong || error" class="banner bad" data-testid="poll-error">{{ wrong || error }}</p>
      </div>
      <div class="opf-foot">
        <button class="btn primary" :disabled="busy" data-testid="poll-send">{{ t('ug.pl.send') }}</button>
      </div>
    </form>
  </div>
</template>

<style>
.opf-body { padding: 12px 16px; overflow-y: auto; display: flex; flex-direction: column; gap: 8px; }
.opf-body input[type=text] { width: 100%; }
.opf-l { font-size: 13px; color: var(--muted, #7b6657); margin-top: 4px; }
.opf-row { display: flex; align-items: center; gap: 8px; }
.opf-row input { flex: 1; min-width: 0; }
.opf-card { flex: 1; min-width: 0; display: flex; align-items: center; gap: 8px; padding: 6px 10px; border: 1px solid #ead9cc; border-radius: 8px; background: #fffaf5; }
.opf-card img, .opf-store img, .opf-ph { width: 28px; height: 28px; border-radius: 6px; object-fit: cover; flex: none; }
.opf-ph { display: grid; place-items: center; background: #ead9cc; color: #6b5a4c; font-weight: 700; }
.opf-card .tx, .opf-store .tx { flex: 1; min-width: 0; overflow-wrap: anywhere; text-align: start; }
.opf-x { flex: none; width: 32px; height: 32px; border-radius: 50%; border: 1px solid var(--line, #e5ded7); background: #fff; color: #7b6657; font: inherit; font-size: 18px; line-height: 1; cursor: pointer; }
.opf-adds { display: flex; flex-wrap: wrap; gap: 8px; }
.opf-adds .btn { max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.opf-check { display: flex; gap: 8px; align-items: flex-start; font-size: 14px; cursor: pointer; }
.opf-check input { margin-top: 3px; flex: none; }
.opf-check small { display: block; color: var(--muted, #7b6657); font-size: 12px; }
.opf-hours { display: flex; flex-wrap: wrap; gap: 6px; }
.opf-hours button { border: 1px solid var(--line, #e5ded7); border-radius: 999px; background: #fff; padding: 5px 12px; font: inherit; font-size: 13px; cursor: pointer; }
.opf-hours button.on { border-color: var(--red, #a02c20); color: var(--red, #a02c20); background: #fdf1ee; }
.opf-store { display: flex; align-items: center; gap: 10px; width: 100%; padding: 8px 10px; border: 1px solid var(--line, #e5ded7); border-radius: 10px; background: #fff; font: inherit; cursor: pointer; }
.opf-store.on { border-color: var(--red, #a02c20); }
.opf-store:disabled { opacity: .55; cursor: default; }
.opf-store i { flex: none; width: 18px; font-style: normal; color: var(--red, #a02c20); }
.opf-foot { padding: 10px 16px calc(10px + env(safe-area-inset-bottom)); border-top: 1px solid var(--line, #e5ded7); display: flex; justify-content: flex-end; }
</style>
