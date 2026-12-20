<script setup lang="ts">
// The platform's 店铺模板 › 模板审核 (docs/STORE_THEME_DESIGN.md §10, §17.11):
// the templates this build carries, where each one is (waiting for review,
// on trial, listed, blocked), the review of its version in the build and how
// many stores use it; the ones still being made too. One opens on its own
// page (AdminThemeDetail.vue).
import { onMounted, ref } from 'vue'
import { get } from '../../api'
import { t } from '../../i18n'
import { themeName, themeShot } from '../themes/catalog'
import { monitor } from './monitor'
import { stateTag, type AdminThemeRow } from './themeAdmin'
import './themeAdminStrings'

const rows = ref<AdminThemeRow[] | null>(null), error = ref('')
onMounted(async () => {
  try {
    rows.value = (await get<{ themes: AdminThemeRow[] }>('/admin/themes')).themes
    monitor.themesWaiting = rows.value.filter(x => !x.dev && x.review === 'waiting' && x.state !== 'blocked').length
  } catch (e) { error.value = (e as Error).message }
})
function reviewText(r: AdminThemeRow): string {
  if (r.dev) return ''
  if (r.state === 'listed' && r.review === 'waiting' && r.listed_version !== r.version) return t('ad.th.rv.recheck')
  return t('ad.th.rv.' + r.review)
}
const reportText = (r: AdminThemeRow) => (r.report == null ? t('ad.th.rep.none') : t(r.report ? 'ad.th.rep.ok' : 'ad.th.rep.bad'))
</script>

<template>
  <div class="adm-page" data-testid="themes-admin">
    <p class="muted" style="margin:0">{{ t('ad.th.lead') }}</p>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-else-if="rows && !rows.length" class="muted">{{ t('ad.th.none') }}</div>
    <div v-else-if="rows" class="card flush">
      <table class="data">
        <thead><tr><th>{{ t('ad.th.col.theme') }}</th><th>{{ t('ad.th.col.version') }}</th><th>{{ t('ad.th.col.state') }}</th>
          <th>{{ t('ad.th.col.review') }}</th><th class="num">{{ t('ad.th.col.stores') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="r in rows" :key="r.key" :data-key="r.key" data-testid="theme-row">
            <td><div class="row" style="gap:10px">
              <img v-if="themeShot(r.key)" :src="themeShot(r.key)" alt="" class="th-thumb" />
              <div><b>{{ themeName(r.key) }}</b><div class="small muted">{{ r.key }}</div></div></div></td>
            <td>{{ r.version }}<div v-if="r.listed_version && r.listed_version !== r.version" class="small muted">{{ t('ad.th.listed_v', { v: r.listed_version }) }}</div></td>
            <td><span class="tag" :class="stateTag(r.state)" data-testid="theme-state">{{ t('ad.th.st.' + r.state, { n: r.trials }) }}</span>
              <div v-if="r.dev" class="small muted th-dev">{{ t('ad.th.dev_hint') }}</div></td>
            <td><template v-if="!r.dev"><span data-testid="theme-review">{{ reviewText(r) }}</span>
              <div class="small" :class="r.report == null ? 'muted' : r.report ? 'ok-t' : 'bad-t'">{{ reportText(r) }}</div></template></td>
            <td class="num">{{ r.stores }}</td>
            <td><router-link v-if="!r.dev" :to="`/admin/themes/${r.key}`" class="btn small" data-testid="theme-open">{{ t('ad.th.open') }}</router-link></td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.th-thumb { width: 64px; height: 48px; object-fit: cover; border-radius: 6px; border: 1px solid var(--line, #e5e7eb); }
.th-dev { max-width: 260px; margin-top: 4px; }
.ok-t { color: #2b8a3e; }
.bad-t { color: #c92a2a; }
</style>
