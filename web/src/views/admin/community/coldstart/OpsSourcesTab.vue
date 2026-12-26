<script setup lang="ts">
// 冷启动 › 来源 (docs/OPS_API_DESIGN.md §13, YY89–YY94): where the accounts'
// posts may come from — what each is, what may be done with it, the domains
// pictures may be pulled from, what a post says under it, until when it is
// licensed — and how many posts name it; one taken away is named no more.
import '../../opsAdmin'
import { onMounted, reactive, ref } from 'vue'
import { get, post, put } from '../../../../api'
import { t } from '../../../../i18n'
import { SOURCE_KINDS, SOURCE_USES, type OpsSource } from '../../opsAdmin'
import { fmtDate } from '../../util'

const list = ref<OpsSource[]>([]), error = ref(''), note = ref('')
async function load() {
  try { list.value = (await get<{ sources: OpsSource[] }>('/admin/ops/sources')).sources; error.value = '' } catch (e) { error.value = (e as Error).message }
}
onMounted(load)

const sel = ref<OpsSource | null>(null), editing = ref(false), busy = ref(false), fErr = ref('')
const f = reactive({ name: '', url: '', kind: 'licensed', uses: 'summary', domains: '', credit: '', license_note: '', expires_on: '' })
function edit(s: OpsSource | null) {
  sel.value = s; editing.value = true; fErr.value = ''
  Object.assign(f, s ? { name: s.name, url: s.url, kind: s.kind, uses: s.uses, domains: s.domains.join('\n'), credit: s.credit,
    license_note: s.license_note ?? '', expires_on: s.expires_on ?? '' }
    : { name: '', url: '', kind: 'licensed', uses: 'summary', domains: '', credit: '', license_note: '', expires_on: '' })
}
async function save() {
  busy.value = true; fErr.value = ''
  const body = { ...f, domains: f.uses === 'pull' ? f.domains.split(/[\s,]+/).map(x => x.trim()).filter(Boolean) : [] }
  try {
    if (sel.value) await put(`/admin/ops/sources/${sel.value.id}`, body)
    else await post('/admin/ops/sources', body)
    editing.value = false; note.value = t('ad.ops.saved'); void load()
  } catch (e) { fErr.value = (e as Error).message }
  busy.value = false
}
async function setOff(s: OpsSource, off: boolean) {
  if (off && !confirm(t('ad.ops.s.off_q', { name: s.name }))) return
  try { await post(`/admin/ops/sources/${s.id}/${off ? 'off' : 'on'}`, {}); void load() } catch (e) { error.value = (e as Error).message }
}
const state = (s: OpsSource) => s.off ? 'off' : s.ended ? 'ended' : 'ok'
const tone = (s: OpsSource) => ({ off: '', ended: 'bad', ok: 'ok' }[state(s)])
</script>

<template>
  <div class="ost" data-testid="ocs-sources">
    <div class="row"><p class="small muted grow">{{ t('ad.ops.s.hint') }}</p>
      <button class="btn primary small" data-testid="ocs-s-new" @click="edit(null)">＋ {{ t('ad.ops.s.new') }}</button></div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="note" class="banner ok" @click="note = ''">{{ note }}</div>
    <div class="card flush">
      <table class="data" data-testid="ocs-source-list">
        <thead><tr><th>{{ t('ad.ops.s.name') }}</th><th>{{ t('ad.ops.s.kind') }}</th><th>{{ t('ad.ops.s.uses') }}</th><th>{{ t('ad.ops.s.credit') }}</th>
          <th>{{ t('ad.ops.s.expires') }}</th><th class="right">{{ t('ad.ops.s.posts') }}</th><th>{{ t('ad.ops.a.state') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="s in list" :key="s.id" :data-source="s.name">
            <td><b>{{ s.name }}</b><div v-if="s.url" class="small"><a :href="s.url" target="_blank" rel="noopener nofollow">{{ s.url }}</a></div>
              <div v-if="s.domains.length" class="muted small mono">{{ s.domains.join(' ') }}</div></td>
            <td class="small">{{ t('ad.ops.sk.' + s.kind) }}</td>
            <td class="small">{{ t('ad.ops.su.' + s.uses) }}</td>
            <td class="small">{{ s.credit || s.name }}</td>
            <td class="small">{{ s.expires_on ? fmtDate(s.expires_on) : '—' }}<div v-if="s.license_note" class="muted">{{ s.license_note }}</div></td>
            <td class="right num">{{ s.posts }}</td>
            <td><span class="tag" :class="tone(s)" data-testid="ocs-s-state">{{ t('ad.ops.s.st.' + state(s)) }}</span></td>
            <td class="acts">
              <button v-if="s.kind !== 'own'" class="btn small" @click="edit(s)">{{ t('ad.ops.s.edit') }}</button>
              <button v-if="s.kind !== 'own' && !s.off" class="btn small" data-testid="ocs-s-off" @click="setOff(s, true)">{{ t('ad.ops.s.off') }}</button>
              <button v-else-if="s.off" class="btn small" @click="setOff(s, false)">{{ t('ad.ops.s.on') }}</button></td>
          </tr>
          <tr v-if="!list.length"><td colspan="8" class="muted">{{ t('ad.ops.s.none') }}</td></tr>
        </tbody>
      </table>
    </div>

    <form v-if="editing" class="card osf" data-testid="ocs-s-form" @submit.prevent="save">
      <div class="head"><h3>{{ sel ? sel.name : t('ad.ops.s.new') }}</h3><button type="button" class="btn small" @click="editing = false">×</button></div>
      <label>{{ t('ad.ops.s.name') }}<input v-model="f.name" maxlength="60" required data-testid="ocs-s-name" /></label>
      <label>{{ t('ad.ops.s.url') }}<input v-model="f.url" maxlength="300" placeholder="https://" data-testid="ocs-s-url" /></label>
      <label>{{ t('ad.ops.s.kind') }}<select v-model="f.kind" data-testid="ocs-s-kind">
        <option v-for="k in SOURCE_KINDS.filter(k => k !== 'own')" :key="k" :value="k">{{ t('ad.ops.sk.' + k) }}</option></select></label>
      <label>{{ t('ad.ops.s.uses') }}<select v-model="f.uses" data-testid="ocs-s-uses">
        <option v-for="u in SOURCE_USES" :key="u" :value="u">{{ t('ad.ops.su.' + u) }}</option></select></label>
      <label v-if="f.uses === 'pull'">{{ t('ad.ops.s.domains') }} <span class="muted small">{{ t('ad.ops.s.domains_hint') }}</span>
        <textarea v-model="f.domains" rows="2" class="mono" placeholder="img.example.com" data-testid="ocs-s-domains"></textarea></label>
      <label>{{ t('ad.ops.s.credit') }} <span class="muted small">{{ t('ad.ops.s.credit_hint') }}</span>
        <input v-model="f.credit" maxlength="60" data-testid="ocs-s-credit" /></label>
      <label>{{ t('ad.ops.s.license') }} <span v-if="f.kind === 'licensed'" class="muted small">{{ t('ad.ops.s.license_hint') }}</span>
        <input v-model="f.license_note" maxlength="500" :required="f.kind === 'licensed'" data-testid="ocs-s-license" /></label>
      <label>{{ t('ad.ops.s.expires') }} <span class="muted small">{{ t('ad.ops.s.expires_hint') }}</span>
        <input v-model="f.expires_on" type="date" data-testid="ocs-s-expires" /></label>
      <div v-if="fErr" class="banner bad small" data-testid="ocs-s-error">{{ fErr }}</div>
      <div class="row"><span class="grow"></span><button class="btn primary" :disabled="busy" data-testid="ocs-s-save">{{ t('ad.ops.save') }}</button></div>
    </form>
  </div>
</template>

<style scoped>
/* table.data td says start, which a td.right loses to */
.data td.right { text-align: end; }
.ost { display: grid; gap: 10px; }
.ost p { margin: 0; }
.row { display: flex; gap: 8px; align-items: center; }
.acts { white-space: nowrap; }
.acts .btn { margin-inline-start: 4px; }
.osf { display: grid; gap: 10px; max-width: 640px; }
.osf label { display: grid; gap: 4px; font-size: 13px; font-weight: 600; }
.head { display: flex; justify-content: space-between; align-items: center; }
h3 { margin: 0; font-size: 15px; }
</style>
