<script setup lang="ts">
// Adding or changing a relay (docs/AI_RELAY_POOL_DESIGN.md §8.2). A new
// relay comes with its keys, pasted one a line; a relay's keys are added
// here too, and changed one by one in the key's details.
import './aiRelays'
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { post, put } from '../../api'
import { t } from '../../i18n'
import type { Pool, Relay } from './aiRelays'

const props = defineProps<{ relay: Relay | null }>()
const emit = defineEmits<{ close: []; saved: [pool: Pool] }>()
const r = props.relay
const f = reactive({
  name: r?.name ?? '', kind: r?.kind ?? 'relay', protocol: r?.protocol ?? 'anthropic', base_url: r?.base_url ?? '',
  tier: r?.tier ?? 1, weight: r?.weight ?? 100, models_mode: r?.models_mode ?? 'all',
  models: (r?.models ?? []).join('\n'),
  map: Object.entries(r?.model_map ?? {}).map(([k, v]) => `${k} = ${v}`).join('\n'),
  price_ratio: r?.price_ratio ?? 1, note: r?.note ?? '', enabled: r?.enabled ?? true,
  web_model: r?.web_model ?? '', web_only: r?.web_only ?? false, chat_ok: r?.chat_ok ?? false,
  keys: '', rpm: '', tpm: '', daily: '', inflight: '',
})
const error = ref(''), busy = ref(false)
const keyList = computed(() => f.keys.split(/\r?\n/).map(s => s.trim()).filter(Boolean))

// where questions go, worked out as the server does
const goes = computed(() => {
  if (f.kind === 'anthropic') return 'https://api.anthropic.com/v1/messages'
  try {
    const u = new URL(f.base_url.trim())
    if (u.protocol !== 'https:' && u.protocol !== 'http:') return ''
    let p = u.pathname.replace(/\/+$/, '')
    if (f.protocol === 'openai') { p = p.replace(/\/chat\/completions$/, ''); if (!p) p = '/v1'; return `${u.origin}${p}/chat/completions` }
    p = p.replace(/\/messages$/, '').replace(/\/v1$/, '')
    return `${u.origin}${p}/v1/messages`
  } catch { return '' }
})
const plain = computed(() => f.kind === 'relay' && goes.value.startsWith('http://'))

const num = (s: string | number) => { const n = Number(String(s).trim()); return String(s).trim() === '' || !Number.isFinite(n) ? null : n }
function mapOf(): Record<string, string> | string {
  const out: Record<string, string> = {}
  const lines = f.map.split(/\r?\n/)
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i].trim()
    if (!line) continue
    const m = /^(.+?)\s*(?:=|→|->)\s*(.+)$/.exec(line)
    if (!m) return t('rpl.e.map_bad', { n: i + 1 })
    out[m[1].trim()] = m[2].trim()
  }
  return out
}
async function save() {
  const mm = mapOf()
  if (typeof mm === 'string') { error.value = mm; return }
  const body = {
    name: f.name, kind: f.kind, protocol: f.protocol, base_url: f.base_url, tier: Number(f.tier), weight: Number(f.weight) || 0,
    models_mode: f.models_mode, models: f.models.split(/\r?\n/).map(s => s.trim()).filter(Boolean), model_map: mm,
    price_ratio: num(f.price_ratio) ?? 0, note: f.note, enabled: f.enabled,
    web_model: f.web_model.trim(), web_only: f.web_only && !!f.web_model.trim(), chat_ok: f.kind === 'relay' && f.chat_ok,
  }
  const keys = keyList.value.map(key => ({ key, rpm: num(f.rpm), tpm: num(f.tpm), daily_usd: num(f.daily), max_inflight: num(f.inflight) }))
  busy.value = true; error.value = ''
  try {
    let pool: Pool
    if (!r) pool = await post<Pool>('/admin/ai/relays', { ...body, keys })
    else {
      pool = await put<Pool>(`/admin/ai/relays/${r.id}`, body)
      // the relay is saved even if a key added with it is refused: the pool
      // behind shows it now (review 5b80f72 F07a-11)
      emit('saved', pool)
      if (keys.length) pool = await post<Pool>(`/admin/ai/relays/${r.id}/keys`, { keys })
    }
    emit('saved', pool)
    emit('close')
  } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape' && !busy.value) emit('close') }
onMounted(() => window.addEventListener('keydown', onKey))
onUnmounted(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <div class="sheet-mask side" @click.self="!busy && emit('close')">
    <div class="sheet side" role="dialog" aria-modal="true" data-testid="rp-editor">
      <div class="sheet-head row"><b class="grow">{{ r ? t('rpl.e.edit', { n: r.name }) : t('rpl.e.add') }}</b>
        <button class="btn small" :disabled="busy" @click="emit('close')">{{ t('rpl.e.cancel') }}</button></div>
      <div class="sheet-body form">
        <label>{{ t('rpl.e.name') }}<input v-model="f.name" maxlength="40" :placeholder="t('rpl.e.name_ph')" data-testid="rp-name" /></label>
        <label>{{ t('rpl.e.kind') }}
          <select v-model="f.kind" data-testid="rp-kind"><option value="relay">{{ t('rpl.kind.relay') }}</option><option value="anthropic">{{ t('rpl.kind.anthropic') }}</option></select></label>
        <template v-if="f.kind === 'relay'">
          <label>{{ t('rpl.e.protocol') }}
            <select v-model="f.protocol" data-testid="rp-protocol"><option value="anthropic">{{ t('ad.set.proto_anthropic') }}</option><option value="openai">{{ t('ad.set.proto_openai') }}</option></select></label>
          <label>{{ t('rpl.e.base') }}<input v-model="f.base_url" spellcheck="false" :placeholder="t('ad.set.relay_ph')" data-testid="rp-base" /></label>
        </template>
        <div v-if="goes" class="small">{{ t('rpl.e.goes') }}<span class="mono" data-testid="rp-goes">{{ goes }}</span></div>
        <div v-if="plain" class="banner warn small">{{ t('ad.set.ai_plain') }}</div>
        <div v-if="f.kind === 'relay' && f.protocol === 'openai'" class="small muted">{{ t('ad.set.ai_pdf') }}</div>

        <fieldset>
          <legend>{{ t('rpl.e.keys') }}<span v-if="r" class="small muted"> · {{ t('rpl.e.add_keys') }}</span></legend>
          <div v-if="r && r.keys.length" class="small muted">{{ r.keys.map(k => '…' + k.hint).join('  ') }}</div>
          <textarea v-model="f.keys" rows="3" spellcheck="false" autocomplete="off" class="mono" :placeholder="t('rpl.e.keys_ph')" data-testid="rp-keys"></textarea>
          <div class="small muted">{{ t('rpl.e.keys_hint') }}<b v-if="keyList.length"> {{ t('rpl.e.keys_n', { n: keyList.length }) }}</b></div>
          <div class="grid4">
            <label class="small">{{ t('rpl.e.rpm') }}<input v-model="f.rpm" inputmode="numeric" :placeholder="t('rpl.e.limit_ph')" data-testid="rp-rpm" /></label>
            <label class="small">{{ t('rpl.e.tpm') }}<input v-model="f.tpm" inputmode="numeric" :placeholder="t('rpl.e.limit_ph')" /></label>
            <label class="small">{{ t('rpl.e.daily') }}<input v-model="f.daily" inputmode="decimal" /></label>
            <label class="small">{{ t('rpl.e.inflight') }}<input v-model="f.inflight" inputmode="numeric" /></label>
          </div>
        </fieldset>

        <div class="grid2">
          <label>{{ t('rpl.e.tier') }}
            <select v-model.number="f.tier" data-testid="rp-tier"><option v-for="n in [1, 2, 3]" :key="n" :value="n">{{ t('rpl.tier.' + n) }}</option></select></label>
          <label>{{ t('rpl.e.weight') }}<input v-model.number="f.weight" type="number" min="1" max="100" data-testid="rp-weight" /></label>
        </div>
        <div class="small muted">{{ t('rpl.e.weight_hint') }}</div>

        <fieldset>
          <legend>{{ t('rpl.e.models') }}</legend>
          <label class="radio"><input v-model="f.models_mode" type="radio" value="all" /> {{ t('rpl.e.models_all') }}</label>
          <label class="radio"><input v-model="f.models_mode" type="radio" value="list" data-testid="rp-models-list" /> {{ t('rpl.e.models_list') }}</label>
          <textarea v-if="f.models_mode === 'list'" v-model="f.models" rows="3" spellcheck="false" class="mono" :placeholder="t('rpl.e.models_ph')" data-testid="rp-models"></textarea>
          <div v-if="r && r.models_mode === 'all' && r.fetched_models.length" class="small muted">{{ r.fetched_models.join('、') }}</div>
          <label class="small">{{ t('rpl.e.map') }}<textarea v-model="f.map" rows="2" spellcheck="false" class="mono" :placeholder="t('rpl.e.map_ph')"></textarea></label>
        </fieldset>

        <fieldset>
          <legend>{{ t('rpl.e.web') }}</legend>
          <label class="small">{{ t('rpl.e.web_model') }}<input v-model="f.web_model" spellcheck="false" class="mono" :placeholder="t('rpl.e.web_ph')" data-testid="rp-web-model" /></label>
          <label v-if="f.web_model.trim()" class="radio"><input v-model="f.web_only" type="checkbox" data-testid="rp-web-only" /> {{ t('rpl.e.web_only') }}</label>
          <div class="small muted">{{ t('rpl.e.web_hint') }}</div>
        </fieldset>

        <fieldset v-if="f.kind === 'relay'">
          <legend>{{ t('rpl.e.chat') }}</legend>
          <label class="radio"><input v-model="f.chat_ok" type="checkbox" data-testid="rp-chat-ok" /> {{ t('rpl.e.chat_ok') }}</label>
          <div class="small muted">{{ t('rpl.e.chat_hint') }}</div>
        </fieldset>

        <label>{{ t('rpl.e.ratio') }}<input v-model="f.price_ratio" inputmode="decimal" data-testid="rp-ratio" /></label>
        <div class="small muted">{{ t('rpl.e.ratio_hint') }}</div>
        <label>{{ t('rpl.e.note') }}<input v-model="f.note" maxlength="200" /></label>
        <label v-if="r" class="radio"><input v-model="f.enabled" type="checkbox" /> {{ t('rpl.e.enabled') }}</label>
        <div v-if="error" class="banner bad" data-testid="rp-editor-error">{{ error }}</div>
      </div>
      <div class="sheet-foot row" style="justify-content:flex-end;gap:8px">
        <button class="btn" :disabled="busy" @click="emit('close')">{{ t('rpl.e.cancel') }}</button>
        <button class="btn primary" :disabled="busy || !f.name.trim() || (!r && !keyList.length)" data-testid="rp-save" @click="save">{{ t('rpl.e.save') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.form { display: grid; gap: 10px; }
.form label { display: grid; gap: 4px; font-size: 13px; font-weight: 600; }
.form label.small { font-weight: 500; font-size: 12px; }
.form label.radio { display: flex; gap: 6px; align-items: center; font-weight: 500; }
.form label.radio input { width: auto; }
fieldset { border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; display: grid; gap: 8px; margin: 0; min-width: 0; }
legend { font-size: 13px; font-weight: 700; padding: 0 4px; }
.grid2 { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.grid4 { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; }
.mono { word-break: break-all; }
@media (max-width: 640px) { .grid4 { grid-template-columns: 1fr 1fr; } }
</style>
