<script setup lang="ts">
// One sticker or GIF (docs/STICKER_DESIGN.md §9.3): how it looks in a
// conversation, its still frame, files and numbers; its name (with the other
// languages), meaning, tags, emoji, categories or pack, who may send it, the
// languages it shows in, when, the hot list; taking it off; deleting it for
// good, with a reason, for complaints.
import { computed, onMounted, reactive, ref } from 'vue'
import { get, patch, post, put } from '../../api'
import { t } from '../../i18n'
import { LANGS } from '../../langs'
import { aiError, dateIn, dateOut, size, words, type AdminCat, type AdminPack, type AdminSticker, type StickerSuggestion } from './stickerAdmin'
import { fmtDateTime } from './util'

// ai: a model may be asked for a name, tags and categories (Q18)
const props = defineProps<{ id: number; packs: AdminPack[]; cats: AdminCat[]; ai?: boolean }>()
const emit = defineEmits<{ close: []; changed: [s: AdminSticker] }>()

const s = ref<AdminSticker | null>(null), error = ref(''), busy = ref(false), saved = ref(false)
const f = reactive({
  name: '', meaning: '', tags: '', emojis: '', cats: [] as number[], pack: 0, customer: 'default', store: 'default', langs: [] as string[], some: false,
  window: false, from: '', to: '', hot: '', status: 'draft', still: 0,
})
function fill(x: AdminSticker) {
  s.value = x
  Object.assign(f, {
    name: x.name, meaning: x.meaning, tags: x.tags.join('，'), emojis: x.emojis.join(' '), cats: [...x.cats], pack: x.pack_id ?? 0,
    customer: x.customer_send, store: x.store_send, langs: [...x.langs], some: x.langs.length > 0,
    window: !!(x.show_from || x.show_to), from: dateIn(x.show_from), to: dateIn(x.show_to), hot: x.hot, status: x.status === 'deleted' ? 'off' : x.status, still: x.still_ms,
  })
}
onMounted(async () => {
  try { fill(await get<AdminSticker>(`/admin/stickers/${props.id}`)) } catch (e) { error.value = (e as Error).message }
})
const gone = computed(() => s.value?.status === 'deleted')

async function save() {
  if (!s.value || busy.value) return
  busy.value = true; error.value = ''; saved.value = false
  const body: Record<string, unknown> = {
    name: f.name, meaning: f.meaning, tags: words(f.tags), emojis: f.emojis.split(/\s+/).filter(Boolean),
    langs: f.some ? f.langs : [], customer_send: f.customer, hot: f.hot, status: f.status,
    show: f.window ? { from: dateOut(f.from), to: dateOut(f.to) } : { from: null, to: null },
  }
  if (s.value.kind === 'gif') Object.assign(body, { cats: f.cats, store_send: f.store, still_ms: Number(f.still) || 0 })
  else body.pack_id = f.pack
  try {
    const x = await patch<AdminSticker>(`/admin/stickers/${s.value.id}`, body)
    fill(x); saved.value = true; emit('changed', x)
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}

// a model's suggestion, put into the form: saved only with "保存"
const asking = ref(false), asked = ref('')
async function askAI() {
  if (!s.value || asking.value) return
  asking.value = true; error.value = ''; asked.value = ''
  try {
    const x = await post<StickerSuggestion>(`/admin/stickers/${s.value.id}/suggest`)
    // no name suggested: the one written stays (review 5b80f72 F07a-13)
    if (x.name) f.name = x.name
    if (x.meaning) f.meaning = x.meaning
    f.tags = [...new Set([...words(f.tags), ...x.tags])].slice(0, 20).join('，')
    if (s.value.kind === 'gif') f.cats = [...new Set([...f.cats, ...x.cats])]
    asked.value = t('ad.stk.ai_filled')
  } catch (e) { error.value = aiError(e) } finally { asking.value = false }
}

// deleting for good, for a complaint
const deleting = ref(false), reason = ref('')
async function remove() {
  if (!s.value || !reason.value.trim()) return
  busy.value = true; error.value = ''
  try {
    await post(`/admin/stickers/${s.value.id}/delete`, { reason: reason.value.trim() })
    const x = await get<AdminSticker>(`/admin/stickers/${s.value.id}`)
    fill(x); deleting.value = false; emit('changed', x)
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}

// the name and the meaning in the other languages
interface TrField { entity: string; entity_id: number; field: string; text: string }
interface Tr { field: string; lang: string; text: string; status: string }
const tr = ref<{ fields: TrField[]; translations: Tr[] } | null>(null), trEdit = reactive<Record<string, string>>({}), trOpen = ref(false)
const others = LANGS.filter(l => l.code !== 'zh')
async function openTr() {
  trOpen.value = !trOpen.value
  if (!trOpen.value || !s.value) return
  try {
    tr.value = await get(`/admin/sticker-translations/sticker/${s.value.id}`)
    for (const x of tr.value!.translations) trEdit[x.field + ':' + x.lang] = x.text
  } catch (e) { error.value = (e as Error).message }
}
const trOf = (field: string, lang: string) => tr.value?.translations.find(x => x.field === field && x.lang === lang)
async function saveTr() {
  if (!s.value || !tr.value) return
  const edits = []
  for (const fl of tr.value.fields) for (const l of others) {
    const k = fl.field + ':' + l.code, had = trOf(fl.field, l.code)?.text ?? '', now = (trEdit[k] ?? '').trim()
    if (now !== had) edits.push({ entity: 'sticker', entity_id: s.value.id, field: fl.field, lang: l.code, text: now })
  }
  if (!edits.length) return
  busy.value = true
  try { await put(`/admin/sticker-translations/sticker/${s.value.id}`, { edits }); tr.value = await get(`/admin/sticker-translations/sticker/${s.value.id}`); saved.value = true } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
const toggleLang = (c: string) => { f.langs = f.langs.includes(c) ? f.langs.filter(x => x !== c) : [...f.langs, c] }
const toggleCat = (id: number) => { f.cats = f.cats.includes(id) ? f.cats.filter(x => x !== id) : [...f.cats, id] }
</script>

<template>
  <div class="sheet-mask side" @click.self="!busy && emit('close')">
    <div class="sheet side ase" role="dialog" aria-modal="true" data-testid="sticker-edit">
      <div class="sheet-head row">
        <b class="grow">{{ t('ad.stk.ed_title') }} · {{ s?.name ?? '…' }}</b>
        <span v-if="s" class="tag">{{ t('ad.stk.st.' + s.state) }}</span>
        <button class="btn small" :disabled="busy" @click="emit('close')">{{ t('close') }}</button>
      </div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad">{{ error }}</div>
        <template v-if="s">
          <div v-if="gone" class="banner warn">{{ t('ad.stk.ed_deleted', { r: s.delete_reason ?? '' }) }}</div>
          <div class="ase-look">
            <div class="ase-chat"><img v-if="s.url" :src="s.url" :alt="s.name" :class="{ gif: s.kind === 'gif' }" /></div>
            <div class="small" style="display:flex;flex-direction:column;gap:4px;min-width:0">
              <span>{{ t('ad.stk.ed_numbers', { c: s.sent_7_customer, s: s.sent_7_store, t: s.sent_all }) }}</span>
              <span class="muted">{{ t('ad.stk.ed_orig', { name: s.orig_name || '—', mime: s.orig_mime, size: size(s.orig_size) }) }}</span>
              <span class="muted">{{ s.w }}×{{ s.h }}<template v-if="s.kind === 'gif'"> · {{ t('ad.stk.up_ms', { s: (s.ms / 1000).toFixed(1), f: s.frames }) }}</template> · {{ fmtDateTime(s.created_at) }}</span>
              <span v-for="x in s.files ?? []" :key="x.role" class="muted">{{ x.role }} · {{ x.mime }} · {{ x.w }}×{{ x.h }} · {{ size(x.size) }}</span>
            </div>
          </div>
          <template v-if="!gone">
            <label>{{ t('ad.stk.ed_name') }}
              <div class="row" style="gap:6px"><input v-model="f.name" maxlength="30" class="grow" data-testid="sticker-edit-name" />
                <button type="button" class="btn small" data-testid="sticker-edit-tr" @click="openTr">{{ t('ad.stk.ed_trans') }}</button>
                <button v-if="ai" type="button" class="btn small" :disabled="asking" data-testid="sticker-edit-ai" @click="askAI">✨ {{ t(asking ? 'ad.stk.ai_busy' : 'ad.stk.ai_ask') }}</button></div></label>
            <div v-if="asked" class="small" style="color:var(--ok)" data-testid="sticker-edit-ai-done">✓ {{ asked }}</div>
            <div v-if="trOpen && tr" class="ase-tr card" data-testid="sticker-tr">
              <div v-for="fl in tr.fields" :key="fl.field" class="stack" style="gap:4px">
                <b class="small">{{ t('ad.stk.tr_field.' + fl.field) }}：{{ fl.text }}</b>
                <label v-for="l in others" :key="l.code" class="ase-trrow"><span class="small">{{ l.name }}</span>
                  <input v-model="trEdit[fl.field + ':' + l.code]" maxlength="60" :placeholder="t('ad.stk.tr_none')" :dir="l.code === 'ar' ? 'rtl' : undefined" />
                  <i v-if="trOf(fl.field, l.code)" class="tag small">{{ trOf(fl.field, l.code)!.status === 'human' ? t('ad.stk.tr_human') : t('ad.stk.tr_machine') }}</i></label>
              </div>
              <button type="button" class="btn small primary" :disabled="busy" @click="saveTr">{{ t('ad.stk.tr_save') }}</button>
            </div>
            <label>{{ t('ad.stk.ed_meaning') }}<input v-model="f.meaning" maxlength="30" :placeholder="f.name" /></label>
            <label>{{ t('ad.stk.ed_tags') }}<input v-model="f.tags" :placeholder="t('ad.stk.tags_ph')" data-testid="sticker-edit-tags" /><small class="muted">{{ t('ad.stk.ed_auto') }}</small></label>
            <label>{{ t('ad.stk.ed_emojis') }}<input v-model="f.emojis" placeholder="🙏 👍" /></label>
            <div v-if="s.kind === 'gif'"><span>{{ t('ad.stk.ed_cats') }}</span>
              <div class="ase-chips"><button v-for="c in cats" :key="c.id" type="button" :class="{ on: f.cats.includes(c.id) }" @click="toggleCat(c.id)">{{ c.name }}</button></div></div>
            <label v-else>{{ t('ad.stk.ed_pack') }}<select v-model.number="f.pack"><option v-for="p in packs" :key="p.id" :value="p.id">{{ p.name }}</option></select></label>
            <div><span>{{ t('ad.stk.ed_who') }}</span>
              <div class="row wrap" style="gap:8px">
                <label class="row" style="gap:4px">{{ t('ad.stk.ed_cust') }}<select v-model="f.customer" style="width:auto"><option value="default">{{ t('ad.stk.who_default') }}</option><option value="yes">{{ t('ad.stk.who_yes') }}</option><option value="no">{{ t('ad.stk.who_no') }}</option></select></label>
                <label v-if="s.kind === 'gif'" class="row" style="gap:4px">{{ t('ad.stk.ed_store') }}<select v-model="f.store" style="width:auto" data-testid="sticker-edit-store"><option value="default">{{ t('ad.stk.who_default') }}</option><option value="member">{{ t('ad.stk.who_member') }}</option><option value="all">{{ t('ad.stk.who_all') }}</option></select></label>
              </div></div>
            <div><span>{{ t('ad.stk.ed_langs') }}</span>
              <div class="row wrap" style="gap:10px"><label class="row" style="gap:4px"><input v-model="f.some" type="radio" :value="false" /> {{ t('ad.stk.ed_langs_all') }}</label>
                <label class="row" style="gap:4px"><input v-model="f.some" type="radio" :value="true" /> {{ t('ad.stk.ed_langs_some') }}</label></div>
              <div v-if="f.some" class="ase-chips"><button v-for="l in LANGS" :key="l.code" type="button" :class="{ on: f.langs.includes(l.code) }" @click="toggleLang(l.code)">{{ l.name }}</button></div></div>
            <div><span>{{ t('ad.stk.ed_show') }}</span>
              <div class="row wrap" style="gap:10px"><label class="row" style="gap:4px"><input v-model="f.window" type="radio" :value="false" /> {{ t('ad.stk.ed_always') }}</label>
                <label class="row" style="gap:4px"><input v-model="f.window" type="radio" :value="true" /> {{ t('ad.stk.ed_window') }}</label>
                <template v-if="f.window"><input v-model="f.from" type="date" style="width:auto" /> – <input v-model="f.to" type="date" style="width:auto" /></template></div></div>
            <label>{{ t('ad.stk.ed_hot') }}<select v-model="f.hot"><option value="">{{ t('ad.stk.hot_auto') }}</option><option value="pin">{{ t('ad.stk.hot_pin') }}</option><option value="out">{{ t('ad.stk.hot_out') }}</option></select></label>
            <label v-if="s.kind === 'gif'">{{ t('ad.stk.ed_still') }}<input v-model.number="f.still" type="number" min="0" :max="Math.max(s.ms - 1, 0)" step="100" /><small class="muted">{{ t('ad.stk.ed_still_hint') }}</small></label>
            <label>{{ t('ad.stk.ed_status') }}<select v-model="f.status" data-testid="sticker-edit-status"><option value="draft">{{ t('ad.stk.st.draft') }}</option><option value="on">{{ t('ad.stk.st.on') }}</option><option value="off">{{ t('ad.stk.st.off') }}</option></select></label>
            <div class="row" style="gap:8px">
              <button type="button" class="btn primary" :disabled="busy" data-testid="sticker-edit-save" @click="save">{{ t('ad.stk.ed_save') }}</button>
              <span v-if="saved" class="small" style="color:var(--ok)">✓ {{ t('ad.stk.ed_saved') }}</span>
            </div>
            <div class="ase-danger">
              <button v-if="!deleting" type="button" class="btn link small bad" data-testid="sticker-delete-open" @click="deleting = true">{{ t('ad.stk.ed_delete') }}</button>
              <template v-else>
                <label>{{ t('ad.stk.ed_delete_reason') }}<textarea v-model="reason" rows="2" maxlength="300" data-testid="sticker-delete-reason"></textarea></label>
                <div class="row" style="gap:8px"><button type="button" class="btn bad" :disabled="busy || !reason.trim()" data-testid="sticker-delete-go" @click="remove">{{ t('ad.stk.ed_delete_go') }}</button>
                  <button type="button" class="btn" @click="deleting = false">{{ t('cancel') }}</button></div>
              </template>
            </div>
          </template>
        </template>
      </div>
    </div>
  </div>
</template>

<style>
.ase { max-width: 520px; }
.ase label { display: grid; gap: 4px; }
.ase-look { display: flex; gap: 12px; align-items: flex-start; }
.ase-chat { flex: none; width: 132px; height: 132px; border-radius: 12px; background: #f4f4f4; display: grid; place-items: center; }
.ase-chat img { max-width: 118px; max-height: 118px; object-fit: contain; } .ase-chat img.gif { border-radius: 10px; }
.ase-chips { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 4px; }
.ase-chips button { border: 1px solid var(--line); background: #fff; border-radius: 14px; padding: 2px 10px; font: inherit; font-size: 13px; cursor: pointer; }
.ase-chips button.on { border-color: var(--brand); color: var(--brand); background: #fff5f3; }
.ase-tr { display: grid; gap: 10px; padding: 10px; }
.ase-trrow { grid-template-columns: 90px minmax(0, 1fr) auto !important; align-items: center; }
.ase-danger { border-top: 1px dashed var(--line); padding-top: 10px; display: grid; gap: 8px; }
</style>
