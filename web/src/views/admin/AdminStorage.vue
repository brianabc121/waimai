<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ApiError, get, post, put } from '../../api'
import { t } from '../../i18n'
import { fmtDateTime } from './util'
import AdminStorageFiles from './AdminStorageFiles.vue'
import AdminStorageMove from './AdminStorageMove.vue'

// Object storage and CDN (docs/OBJECT_STORAGE_DESIGN.md §8). The secret key
// never comes back from the server: the page shows a masked hint, and a
// filled-in box replaces it.
interface Stats { ready: number; ready_bytes: number; in_use: number; pending: number; trashed: number; in_database: number; in_database_bytes: number }
interface View {
  driver: 'db' | 's3'; provider: string; endpoint: string; endpoint_url: string; access_key_id: string; secret_hint: string
  public_bucket: string; private_bucket: string; cdn_base: string; direct: boolean; from_env: boolean; purge_zone: string; purge_token_hint: string
  updated_at: string | null; updated_by: string; origins: string[]; stats: Stats
}
interface Check { id: string; state: 'ok' | 'warn' | 'bad'; detail: string }

const view = ref<View | null>(null)
const form = reactive({ driver: 'db', provider: 'r2', endpoint: '', access_key_id: '', secret: '', public_bucket: '', private_bucket: '', cdn_base: '', direct: true, purge_zone: '', purge_token: '' })
const checks = ref<Check[] | null>(null)
const checkedAt = ref('')
const error = ref(''), saved = ref(false)
const busy = ref('') // save, test or setup
const tab = ref<'settings' | 'files' | 'move'>('settings')

function take(v: View) {
  view.value = v
  Object.assign(form, { driver: v.driver, provider: v.provider || 'r2', endpoint: v.endpoint, access_key_id: v.access_key_id, secret: '',
    public_bucket: v.public_bucket, private_bucket: v.private_bucket, cdn_base: v.cdn_base, direct: v.direct, purge_zone: v.purge_zone, purge_token: '' })
}
onMounted(async () => {
  try { take(await get<View>('/admin/storage')) } catch (e) { error.value = (e as Error).message }
})

const isR2 = computed(() => form.provider === 'r2')
// an R2 account id becomes the address by itself
const endpointURL = computed(() => {
  const e = form.endpoint.trim()
  if (!e) return ''
  if (isR2.value && !e.includes('.')) return `https://${e}.r2.cloudflarestorage.com`
  return e.includes('://') ? e : 'https://' + e
})
const body = () => ({ ...form })
const size = (n: number) => n >= 1 << 30 ? (n / (1 << 30)).toFixed(1) + ' GB' : n >= 1 << 20 ? (n / (1 << 20)).toFixed(1) + ' MB' : Math.ceil(n / 1024) + ' KB'

function show(list: Check[]) { checks.value = list; checkedAt.value = new Date().toISOString() }
async function run(what: 'save' | 'test' | 'setup') {
  if (busy.value) return
  busy.value = what; error.value = ''; saved.value = false
  try {
    if (what === 'save') {
      const r = await put<{ storage: View; checks: Check[] | null }>('/admin/storage', body())
      take(r.storage); saved.value = true
      if (r.checks) show(r.checks)
    } else if (what === 'test') {
      show((await post<{ checks: Check[] }>('/admin/storage/test', body())).checks)
    } else {
      show((await post<{ checks: Check[] }>('/admin/storage/setup')).checks)
    }
  } catch (e) {
    const code = e instanceof ApiError ? e.code : ''
    error.value = t('ad.st.err.' + code) === 'ad.st.err.' + code ? (e as Error).message : t('ad.st.err.' + code)
    if (e instanceof ApiError && Array.isArray(e.details)) show(e.details as Check[])
  }
  busy.value = ''
}
// the set-up works on the saved values
const dirty = computed(() => {
  const v = view.value
  return !v || form.secret !== '' || form.driver !== v.driver || form.provider !== (v.provider || 'r2') || form.endpoint !== v.endpoint ||
    form.access_key_id !== v.access_key_id || form.public_bucket !== v.public_bucket || form.private_bucket !== v.private_bucket ||
    form.cdn_base !== v.cdn_base || form.direct !== v.direct || form.purge_zone !== v.purge_zone || form.purge_token !== ''
})
const filled = computed(() => !!(form.endpoint && form.access_key_id && (form.secret || view.value?.secret_hint) && form.public_bucket && form.private_bucket && form.cdn_base))
</script>

<template>
  <div class="adm-page adm-st">
    <div class="row wrap">
      <div class="tabs">
        <button :class="{ on: tab === 'settings' }" data-testid="st-tab-settings" @click="tab = 'settings'">{{ t('ad.st.tab_settings') }}</button>
        <button :class="{ on: tab === 'files' }" data-testid="st-tab-files" @click="tab = 'files'">{{ t('ad.st.tab_files') }}</button>
        <button :class="{ on: tab === 'move' }" data-testid="st-tab-move" @click="tab = 'move'">{{ t('ad.st.tab_move') }}</button>
      </div>
    </div>
    <AdminStorageFiles v-if="tab === 'files'" />
    <AdminStorageMove v-else-if="tab === 'move'" />
    <template v-else>
    <div class="banner info">{{ t('ad.st.intro') }}</div>
    <div v-if="view?.from_env" class="banner warn">{{ t('ad.st.from_env') }}</div>
    <div v-if="error" class="banner bad" data-testid="st-error">{{ error }}</div>
    <div v-if="saved" class="banner ok" data-testid="st-saved">{{ t('ad.set.saved') }}</div>
    <div v-if="view" class="st-cols">
      <div>
        <div class="card">
          <div class="head">
            <h2>{{ t('ad.st.where') }}</h2>
            <span class="tag" :class="{ ok: view.driver === 's3' }" data-testid="st-active">{{ t('ad.st.active_' + view.driver) }}</span>
          </div>
          <label class="st-field wide"><b>{{ t('ad.st.driver') }}</b>
            <select v-model="form.driver" data-testid="st-driver">
              <option value="db">{{ t('ad.st.driver_db') }}</option>
              <option value="s3">{{ t('ad.st.driver_s3') }}</option>
            </select>
            <small>{{ t('ad.st.driver_hint') }}</small>
          </label>
          <div class="st-grid">
            <label class="st-field"><b>{{ t('ad.st.provider') }}</b>
              <select v-model="form.provider" data-testid="st-provider">
                <option value="r2">Cloudflare R2</option><option value="s3">Amazon S3</option>
                <option value="oss">{{ t('ad.st.p_oss') }}</option><option value="minio">{{ t('ad.st.p_minio') }}</option>
                <option value="other">{{ t('ad.st.p_other') }}</option>
              </select>
            </label>
            <label class="st-field"><b>{{ isR2 ? 'Account ID' : t('ad.st.endpoint') }}</b>
              <input v-model.trim="form.endpoint" spellcheck="false" data-testid="st-endpoint" :placeholder="isR2 ? '8f3c21d0…' : 'https://s3.example.com'" />
              <small v-if="isR2 && endpointURL" class="mono">{{ endpointURL }}</small>
            </label>
            <label class="st-field"><b>Access Key ID</b>
              <input v-model.trim="form.access_key_id" spellcheck="false" autocomplete="off" data-testid="st-key" />
            </label>
            <label class="st-field"><b>Secret Access Key</b>
              <input v-model.trim="form.secret" type="password" autocomplete="new-password" spellcheck="false" data-testid="st-secret"
                :placeholder="view.secret_hint ? t('ad.set.replace') : t('ad.set.enter')" />
              <small v-if="view.secret_hint"><span class="mono" data-testid="st-mask">{{ view.secret_hint }}</span> · {{ t('ad.st.secret_kept') }}</small>
            </label>
            <label class="st-field"><b>{{ t('ad.st.pub') }}</b>
              <input v-model.trim="form.public_bucket" spellcheck="false" data-testid="st-pub" />
              <small>{{ t('ad.st.pub_hint') }}</small>
            </label>
            <label class="st-field"><b>{{ t('ad.st.priv') }}</b>
              <input v-model.trim="form.private_bucket" spellcheck="false" data-testid="st-priv" />
              <small>{{ t('ad.st.priv_hint') }}</small>
            </label>
          </div>
        </div>
        <div class="card">
          <div class="head"><h2>CDN</h2></div>
          <label class="st-field wide"><b>{{ t('ad.st.cdn') }}</b>
            <input v-model.trim="form.cdn_base" spellcheck="false" placeholder="https://img.example.com" data-testid="st-cdn" />
            <small>{{ t('ad.st.cdn_hint') }}</small>
          </label>
          <label class="st-field wide"><b>{{ t('ad.st.direct') }}</b>
            <select v-model="form.direct" data-testid="st-direct">
              <option :value="true">{{ t('ad.st.direct_on') }}</option>
              <option :value="false">{{ t('ad.st.direct_off') }}</option>
            </select>
            <small>{{ t('ad.st.direct_hint') }}</small>
          </label>
          <div class="st-field wide"><b>{{ t('ad.st.purge') }}</b>
            <div class="st-grid">
              <input v-model.trim="form.purge_zone" spellcheck="false" placeholder="Zone ID" data-testid="st-purge-zone" />
              <input v-model.trim="form.purge_token" type="password" autocomplete="new-password" :placeholder="view.purge_token_hint || t('ad.st.purge_token')" data-testid="st-purge-token" />
            </div>
            <small>{{ t('ad.st.purge_hint') }}</small>
          </div>
          <div class="st-foot">
            <button class="btn primary" :disabled="!!busy || !dirty" data-testid="st-save" @click="run('save')">{{ busy === 'save' ? t('ad.set.checking') : t('save') }}</button>
            <button class="btn" :disabled="!!busy || !filled" data-testid="st-test" @click="run('test')">{{ busy === 'test' ? t('ad.set.checking') : t('ad.st.test') }}</button>
            <button class="btn" :disabled="!!busy || dirty || !filled" :title="dirty ? t('ad.st.setup_save_first') : ''" data-testid="st-setup" @click="run('setup')">{{ busy === 'setup' ? t('ad.set.checking') : t('ad.st.setup') }}</button>
            <span class="grow"></span>
            <span v-if="view.updated_at" class="small muted">{{ t('ad.set.updated', { who: view.updated_by || '—', at: fmtDateTime(view.updated_at) }) }}</span>
          </div>
          <div class="small muted">{{ t('ad.st.setup_hint', { o: view.origins.join('、') || '—' }) }}</div>
        </div>
      </div>
      <div>
        <div class="card" data-testid="st-checks">
          <div class="head"><h2>{{ t('ad.st.result') }}</h2><span v-if="checkedAt" class="small muted">{{ fmtDateTime(checkedAt) }}</span></div>
          <div v-if="!checks" class="small muted">{{ t('ad.st.result_none') }}</div>
          <ul v-else class="st-checks">
            <li v-for="c in checks" :key="c.id" :class="c.state" :data-check="c.id" :data-state="c.state">
              <i>{{ c.state === 'ok' ? '✓' : c.state === 'warn' ? '!' : '✕' }}</i>
              <div><div>{{ t('ad.st.c.' + c.id + (c.state === 'ok' ? '' : '_no')) }}</div><div v-if="c.detail" class="small muted">{{ c.detail }}</div></div>
            </li>
          </ul>
        </div>
        <div class="card" data-testid="st-stats">
          <div class="head"><h2>{{ t('ad.st.files') }}</h2></div>
          <div class="st-stat"><span>{{ t('ad.st.s_ready') }}</span><b>{{ view.stats.ready }}</b><span class="small muted">{{ size(view.stats.ready_bytes) }} · {{ t('ad.st.s_in_use', { n: view.stats.in_use }) }}</span></div>
          <div class="st-stat"><span>{{ t('ad.st.s_pending') }}</span><b>{{ view.stats.pending }}</b><span class="small muted">{{ t('ad.st.s_pending_hint') }}</span></div>
          <div class="st-stat"><span>{{ t('ad.st.s_trashed') }}</span><b>{{ view.stats.trashed }}</b><span class="small muted">{{ t('ad.st.s_trashed_hint') }}</span></div>
          <div class="st-stat"><span>{{ t('ad.st.s_db') }}</span><b>{{ view.stats.in_database }}</b><span class="small muted">{{ size(view.stats.in_database_bytes) }} · {{ t('ad.st.s_db_hint') }}</span></div>
        </div>
        <div class="card">
          <div class="head"><h2>{{ t('ad.st.how') }}</h2></div>
          <ol class="st-how small">
            <li v-for="n in 4" :key="n">{{ t('ad.st.how_' + n) }}</li>
          </ol>
        </div>
      </div>
    </div>
    </template>
  </div>
</template>

<style scoped>
.st-cols { display: grid; grid-template-columns: minmax(0, 1.15fr) minmax(0, 1fr); gap: 16px; align-items: start; }
.st-cols .card { margin-bottom: 16px; }
.st-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 14px 16px; }
.st-field { display: block; font-size: 13px; min-width: 0; }
.st-field.wide { margin-bottom: 14px; }
.st-field b { display: block; margin-bottom: 5px; }
.st-field input, .st-field select { width: 100%; box-sizing: border-box; }
.st-field small { display: block; margin-top: 4px; color: var(--muted, #8a929c); font-size: 12px; word-break: break-all; }
.st-foot { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; margin: 4px 0 8px; }
.st-checks { list-style: none; margin: 0; padding: 0; }
.st-checks li { display: flex; gap: 10px; padding: 8px 0; border-top: 1px solid var(--line, #eee); font-size: 13.5px; }
.st-checks li:first-child { border-top: 0; }
.st-checks i { font-style: normal; font-weight: 700; width: 18px; text-align: center; flex: none; }
.st-checks .ok i { color: var(--ok, #16803c); } .st-checks .warn i { color: var(--warn, #b26a00); } .st-checks .bad i { color: var(--bad, #c62828); }
.st-checks .small { word-break: break-word; }
.st-stat { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 0 12px; padding: 8px 0; border-top: 1px solid var(--line, #eee); font-size: 13.5px; }
.st-stat:first-of-type { border-top: 0; }
.st-stat .small { grid-column: 1 / -1; }
.st-how { margin: 0; padding-left: 18px; line-height: 1.9; }
@media (max-width: 1000px) { .st-cols { grid-template-columns: 1fr; } }
@media (max-width: 560px) { .st-grid { grid-template-columns: 1fr; } }
</style>
