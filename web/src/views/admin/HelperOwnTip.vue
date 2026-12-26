<script setup lang="ts">
// A tip the platform writes or changes (docs/HELPER_DESIGN.md §12.9, 第四批下):
// picked from what the side has (a page, the conditions the browser knows, an
// entry with a page), what it says at most 40 characters in Chinese, the
// other languages translated on save. A news is the 新功能公告 (§11.4).
import { computed, ref, watch } from 'vue'
import { get, post, put } from '../../api'
import { t } from '../../i18n'
import { TIP_SIDES, langName, type OwnTip, type OwnTipForm, type Side } from './helperAdmin'

const props = defineProps<{ edit: OwnTip | null; side: Side }>()
const emit = defineEmits<{ done: [saved: boolean] }>()

const blank = (s: Side): OwnTip => ({ id: 0, tip_id: '', side: s, kind: 'trick', page: '', if: [], unless: [], text: {}, go: '', go_title: '', kinds: [], from: '', until: '', by: '', updated_at: '' })
const f = ref<OwnTip>(props.edit ? { ...props.edit, if: [...props.edit.if], unless: [...props.edit.unless], text: { ...props.edit.text }, kinds: [...props.edit.kinds] } : blank(props.side))
const choices = ref<OwnTipForm | null>(null)
const error = ref(''), busy = ref(false), find = ref('')

async function loadChoices() {
  try { choices.value = await get<OwnTipForm>(`/admin/helper/own-tips?side=${f.value.side}`) } catch (e) { error.value = (e as Error).message }
}
watch(() => f.value.side, (s, old) => {
  if (old && s !== old) { f.value.page = ''; f.value.if = []; f.value.unless = []; f.value.go = ''; f.value.go_title = ''; f.value.kinds = [] }
  void loadChoices()
}, { immediate: true })

const others = computed(() => (choices.value?.langs ?? []).filter(l => l !== 'zh' && l !== 'en'))
const zhCount = computed(() => [...(f.value.text.zh ?? '')].length)
const found = computed(() => {
  const q = find.value.trim().toLowerCase()
  if (!q) return []
  return (choices.value?.entries ?? []).filter(p => p.title.toLowerCase().includes(q) || p.where.toLowerCase().includes(q) || p.id.includes(q)).slice(0, 8)
})
const backOffice = computed(() => f.value.side === 'merchant' || f.value.side === 'hq')

async function save() {
  const x = f.value
  const body = { side: x.side, kind: x.kind, page: x.page, if: x.if, unless: x.unless, text: x.text, go: x.go, kinds: x.kinds, from: x.from, until: x.until }
  busy.value = true; error.value = ''
  try {
    await (x.id ? put(`/admin/helper/own-tips/${x.id}`, body) : post('/admin/helper/own-tips', body))
    emit('done', true)
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
</script>

<template>
  <div class="fh-form fh-own" data-testid="fh-own-form">
    <h3>{{ t('ad.fh.o.form') }}</h3>
    <small class="muted">{{ t('ad.fh.o.hint') }}</small>
    <div v-if="error" class="banner error" data-testid="fh-own-error">{{ error }}</div>
    <div class="row wrap">
      <label>{{ t('ad.fh.o.side') }}
        <select v-model="f.side" class="fh-auto" :disabled="!!f.id" data-testid="fh-own-side"><option v-for="s in TIP_SIDES" :key="s" :value="s">{{ t('ad.fh.side.' + s) }}</option></select></label>
      <div class="tabs">
        <button v-for="k in ['trick', 'news'] as const" :key="k" :class="{ on: f.kind === k }" :data-testid="'fh-own-kind-' + k" @click="f.kind = k">{{ t('ad.fh.t.kind.' + k) }}</button>
      </div>
    </div>
    <small class="muted">{{ t('ad.fh.o.kind_hint.' + f.kind) }}</small>
    <label>{{ t('ad.fh.o.page') }}
      <select v-model="f.page" data-testid="fh-own-page"><option value="">{{ t('ad.fh.t.any_page') }}</option>
        <option v-for="p in choices?.pages ?? []" :key="p.page" :value="p.page">{{ p.title }} · {{ p.page }}</option></select></label>
    <label>{{ t('ad.fh.o.text') }} · 中文 <small class="muted">{{ t('ad.fh.o.count', { n: zhCount }) }}</small>
      <input v-model="f.text.zh" maxlength="40" data-testid="fh-own-text" /></label>
    <label>{{ t('ad.fh.o.text') }} · English<input v-model="f.text.en" maxlength="160" data-testid="fh-own-text-en" /></label>
    <details>
      <summary class="small">{{ t('ad.fh.a.more_langs') }}</summary>
      <label v-for="l in others" :key="l" class="fh-lang1"><span class="small">{{ langName(l) }}</span><input v-model="f.text[l]" maxlength="160" /></label>
    </details>
    <div v-if="choices?.conds.length" class="fh-conds">
      <div><span class="small">{{ t('ad.fh.o.if') }}</span>
        <div class="fh-chips"><label v-for="c in choices.conds" :key="c" class="fh-chip"><input v-model="f.if" type="checkbox" :value="c" :disabled="f.unless.includes(c)" /> {{ t('ad.fh.cond.' + c) }}</label></div></div>
      <div><span class="small">{{ t('ad.fh.o.unless') }}</span>
        <div class="fh-chips"><label v-for="c in choices.conds" :key="c" class="fh-chip"><input v-model="f.unless" type="checkbox" :value="c" :disabled="f.if.includes(c)" :data-testid="'fh-own-unless-' + c" /> {{ t('ad.fh.cond.' + c) }}</label></div></div>
    </div>
    <div><span class="small">{{ t('ad.fh.o.go') }}</span>
      <div class="fh-chips">
        <span v-if="f.go" class="fh-chip on" data-testid="fh-own-go">{{ f.go_title || f.go }} <button class="link" @click="f.go = ''; f.go_title = ''">×</button></span>
        <span v-else class="muted small">{{ t('ad.fh.o.no_go') }}</span>
      </div>
      <input v-if="!f.go" v-model="find" :placeholder="t('ad.fh.a.find')" data-testid="fh-own-find" />
      <div v-if="found.length && !f.go" class="fh-found">
        <button v-for="p in found" :key="p.id" class="link" data-testid="fh-own-found" @click="f.go = p.id; f.go_title = p.title; find = ''">{{ p.title }}<span class="muted small">{{ p.where ? ' · ' + p.where : '' }}</span></button>
      </div>
    </div>
    <div v-if="backOffice && choices?.kinds.length"><span class="small">{{ t('ad.fh.o.kinds') }}</span>
      <div class="fh-chips"><label v-for="k in choices.kinds" :key="k" class="fh-chip"><input v-model="f.kinds" type="checkbox" :value="k" /> {{ t('ad.fh.kinds.' + k) }}</label></div>
    </div>
    <div class="row wrap">
      <label>{{ f.kind === 'news' ? t('ad.fh.o.from_news') : t('ad.fh.o.from') }}<input v-model="f.from" type="date" data-testid="fh-own-from" /></label>
      <label>{{ t('ad.fh.o.to') }}<input v-model="f.until" type="date" data-testid="fh-own-until" /></label>
    </div>
    <div class="row">
      <button class="btn primary" :disabled="busy || !f.text.zh || zhCount > 40 || (f.kind === 'news' && !f.from)" data-testid="fh-own-save" @click="save">{{ t('save') }}</button>
      <button class="btn" @click="emit('done', false)">{{ t('cancel') }}</button>
    </div>
  </div>
</template>

<style>
.fh-own { margin-bottom: 12px; max-width: 900px; }
.fh-own h3 { margin: 0; }
.fh-own .row label { display: grid; gap: 4px; font-size: 13px; }
.fh-lang1 { grid-template-columns: 90px minmax(0, 1fr) !important; align-items: center; margin-top: 6px; }
.fh-conds { display: grid; gap: 6px; }
</style>
