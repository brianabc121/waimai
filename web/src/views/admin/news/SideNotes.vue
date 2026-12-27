<script setup lang="ts">
// 备注 (docs/NEWS_DESK_DESIGN.md §10.1): editors talk about a story here, the
// first first; one may @ someone on the desk, who sees a number on 稿件 in
// the menu and "@你" in the list until they open the story; a sentence of
// the text may go with it (selected in the text, then "引用选中的字"), and a
// click on it goes back there. Sent back with its reason, sent for review,
// approved and taken over are written here on their own. Readers never see
// them; one who only reads the story may write too.
import { computed, onActivated, ref, watch } from 'vue'
import { t } from '../../../i18n'
import { fmtDateTime } from '../util'
import { addNote, articleNotes, deskError, type NewsNote, type NewsPerson } from './newsAdmin'

const props = defineProps<{ id: number; people: NewsPerson[]; me: number; selected: string }>()
const emit = defineEmits<{ quote: [string]; read: [] }>()
const notes = ref<NewsNote[]>([])
const body = ref(''), quote = ref(''), to = ref<number[]>([])
const error = ref(''), busy = ref(false)

async function load() {
  error.value = ''
  try { notes.value = await articleNotes(props.id); emit('read') } catch (e) { error.value = deskError(e) }
}
// each time the tab is opened: it is kept while others are looked at
onActivated(load)
watch(() => props.id, load)
const others = computed(() => props.people.filter(p => p.id !== props.me && !to.value.includes(p.id)))
const named = (id: number) => props.people.find(p => p.id === id)?.name ?? '#' + id
function mention(e: Event) {
  const el = e.target as HTMLSelectElement, id = Number(el.value)
  el.value = '0'
  if (id && !to.value.includes(id)) to.value.push(id)
}
async function send() {
  if (!body.value.trim()) return
  busy.value = true; error.value = ''
  try {
    notes.value = await addNote(props.id, { body: body.value.trim(), quote: quote.value, mentions: to.value })
    body.value = ''; quote.value = ''; to.value = []
  } catch (e) { error.value = deskError(e) }
  busy.value = false
}
defineExpose({ load })
</script>

<template>
  <div class="snotes" data-testid="nf-notes">
    <p class="muted small">{{ t('ad.nw.d.nt.hint') }}</p>
    <p v-if="!notes.length" class="muted">{{ t('ad.nw.d.nt.none') }}</p>
    <div v-for="n in notes" :key="n.id" class="note" :class="[n.kind, { unread: n.unread }]" data-testid="nf-note" :data-kind="n.kind">
      <small class="muted"><b>{{ n.kind.startsWith('ops_') ? t('ad.nw.d.nt.ops_by', { key: n.body }) : n.by || '—' }}</b> · {{ fmtDateTime(n.at) }}<span v-if="n.kind !== 'note'" class="k">{{ t('ad.nw.d.nt.k.' + n.kind) }}</span></small>
      <button v-if="n.quote" type="button" class="q" data-testid="nf-note-quote" @click="emit('quote', n.quote)">“{{ n.quote }}”</button>
      <p v-if="n.kind.startsWith('ops_')">{{ t('ad.nw.d.nt.ops.' + n.kind) }}</p>
      <p v-else-if="n.body && n.kind !== 'takeover'">{{ n.body }}</p>
      <p v-else-if="n.kind === 'takeover'">{{ t('ad.nw.d.nt.took', { name: n.body }) }}</p>
      <small v-if="n.mentions.length" class="at">{{ n.mentions.map(m => '@' + m.name).join(' ') }}</small>
    </div>
    <div class="compose">
      <div v-if="quote" class="qchip">“{{ quote }}”<button type="button" class="btn link sm" :aria-label="t('ad.nw.b.del')" @click="quote = ''">✕</button></div>
      <textarea v-model="body" rows="3" maxlength="500" :placeholder="t('ad.nw.d.nt.ph')" data-testid="nf-note-body"></textarea>
      <div v-if="to.length" class="tos"><span v-for="id in to" :key="id" class="chip">@{{ named(id) }}<button type="button" @click="to = to.filter(x => x !== id)">✕</button></span></div>
      <div class="row">
        <select :value="0" data-testid="nf-note-at" @change="mention"><option :value="0">{{ t('ad.nw.d.nt.at') }}</option>
          <option v-for="p in others" :key="p.id" :value="p.id">{{ p.name }}</option></select>
        <button type="button" class="btn sm" :disabled="!selected" data-testid="nf-note-use-quote" @click="quote = selected.slice(0, 200)">{{ t('ad.nw.d.nt.quote') }}</button>
        <span class="grow"></span>
        <button type="button" class="btn sm primary" :disabled="busy || !body.trim()" data-testid="nf-note-send" @click="send">{{ t('ad.nw.d.nt.send') }}</button>
      </div>
      <p v-if="error" class="bad small">{{ error }}</p>
    </div>
  </div>
</template>

<style scoped>
.snotes { display: grid; gap: 10px; }
.snotes > p { margin: 0; }
.note { display: grid; gap: 4px; padding: 8px 10px; border-radius: 10px; background: #faf6f0; }
.note.unread { background: #fff4e0; box-shadow: inset 3px 0 0 #e0a43a; }
.note.submit, .note.approve, .note.takeover { background: #f4f4f2; }
.note.return { background: #fff3f1; }
.note p { margin: 0; font-size: 14px; line-height: 1.55; white-space: pre-wrap; }
.note .k { margin-inline-start: 6px; font-size: 11.5px; background: #eee; border-radius: 4px; padding: 0 5px; color: #6b5444; }
.note.return .k { background: #fde2e2; color: #9b1c1c; }
.note.approve .k { background: #e6f2e6; color: #2f6b2f; }
.q { border: 0; border-inline-start: 3px solid #d9c6ae; background: none; text-align: start; padding: 0 0 0 8px; color: #6f5a4b; font: inherit; font-size: 13px; cursor: pointer; }
.q:hover { color: #2b211b; }
.at { color: #1f4f99; }
.compose { display: grid; gap: 6px; border-top: 1px solid var(--line); padding-top: 10px; }
.compose textarea { width: 100%; font: inherit; }
.row { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.row select { width: auto; max-width: 150px; font-size: 13px; }
.grow { flex: 1; }
.qchip { font-size: 13px; color: #6f5a4b; border-inline-start: 3px solid #d9c6ae; padding-inline-start: 8px; display: flex; gap: 4px; align-items: center; }
.tos { display: flex; gap: 4px; flex-wrap: wrap; }
.chip { background: #e3edfb; color: #1f4f99; border-radius: 999px; padding: 1px 8px; font-size: 12.5px; display: inline-flex; gap: 4px; align-items: center; }
.chip button { border: 0; background: none; color: inherit; cursor: pointer; padding: 0; font-size: 11px; }
.bad { color: var(--bad); margin: 0; }
</style>
