<script setup lang="ts">
// The platform's 店铺模板 › 模板审核 (docs/STORE_THEME_DESIGN.md §10, §17.11,
// §17.13): the watch's alerts (a template it blocked, a drop from the cart to
// checkout), the templates this build carries, where each one is (waiting
// for review, on trial, listed, blocked), the review of its version in the
// build, how many stores use it and how it did over the last 7 days; the
// ones still being made too. One opens on its own page (AdminThemeDetail.vue).
import { onMounted, ref } from 'vue'
import { get, post } from '../../api'
import { intlTag, t } from '../../i18n'
import { themeName, themeShot } from '../themes/catalog'
import { monitor } from './monitor'
import { alertText, bad, badLine, pct, seconds, stateTag, waiting, type AdminThemeRow, type ThemeAlert } from './themeAdmin'
import './themeAdminStrings'

const rows = ref<AdminThemeRow[] | null>(null), alerts = ref<ThemeAlert[]>([]), error = ref('')
async function load() {
  try {
    const r = await get<{ themes: AdminThemeRow[]; alerts: ThemeAlert[] }>('/admin/themes')
    rows.value = r.themes; alerts.value = r.alerts
    monitor.themesWaiting = waiting(r.themes, r.alerts)
    // read: what failed before is over (review 21f1e0c F06+F07a+F07b-10: the red bar stayed until the page was loaded again)
    error.value = ''
  } catch (e) { error.value = (e as Error).message }
}
onMounted(load)
function reviewText(r: AdminThemeRow): string {
  if (r.dev) return ''
  if (r.state === 'listed' && r.review === 'waiting' && r.listed_version !== r.version) return t('ad.th.rv.recheck')
  return t('ad.th.rv.' + r.review)
}
const reportText = (r: AdminThemeRow) => (r.report == null ? t('ad.th.rep.none') : t(r.report ? 'ad.th.rep.ok' : 'ad.th.rep.bad'))
const when = (x: string) => new Date(x).toLocaleString(intlTag(), { dateStyle: 'medium', timeStyle: 'short' })
async function read(a: ThemeAlert) {
  try { await post(`/admin/theme-alerts/${a.id}/read`); await load() } catch (e) { error.value = (e as Error).message }
}
</script>

<template>
  <div class="adm-page" data-testid="themes-admin">
    <p class="muted" style="margin:0">{{ t('ad.th.lead') }}</p>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="alerts.length" class="card flush" data-testid="theme-alerts">
      <div class="head"><h2>{{ t('ad.th.al.title') }}</h2></div>
      <div v-for="a in alerts" :key="a.id" class="th-alert" :class="{ unread: !a.read_at }" data-testid="theme-alert" :data-kind="a.kind">
        <span class="tag" :class="a.kind === 'blocked' ? 'bad' : 'warn'">{{ a.kind === 'blocked' ? t('ad.th.auto') : t('ad.th.d.conv') }}</span>
        <span class="grow">{{ alertText(a, themeName(a.theme), t) }} <span class="muted small">· {{ when(a.at) }}</span></span>
        <router-link :to="`/admin/themes/${a.theme}`" class="btn small">{{ t('ad.th.open') }}</router-link>
        <button v-if="!a.read_at" class="btn small" data-testid="theme-alert-read" @click="read(a)">{{ t('ad.th.al.read') }}</button>
      </div>
    </div>
    <div v-if="rows && !rows.length" class="muted">{{ t('ad.th.none') }}</div>
    <div v-else-if="rows" class="card flush">
      <table class="data">
        <thead><tr><th>{{ t('ad.th.col.theme') }}</th><th>{{ t('ad.th.col.version') }}</th><th>{{ t('ad.th.col.state') }}</th>
          <th>{{ t('ad.th.col.review') }}</th><th class="num">{{ t('ad.th.col.stores') }}</th><th>{{ t('ad.th.col.week') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="r in rows" :key="r.key" :data-key="r.key" data-testid="theme-row">
            <td><div class="row" style="gap:10px">
              <img v-if="themeShot(r.key)" :src="themeShot(r.key)" alt="" class="th-thumb" />
              <div><b>{{ themeName(r.key) }}</b><div class="small muted">{{ r.key }}</div></div></div></td>
            <td>{{ r.version }}<div v-if="r.listed_version && r.listed_version !== r.version" class="small muted">{{ t('ad.th.listed_v', { v: r.listed_version }) }}</div></td>
            <td><span class="tag" :class="stateTag(r.state)" data-testid="theme-state">{{ t('ad.th.st.' + r.state, { n: r.trials }) }}</span>
              <span v-if="r.blocked_auto" class="tag bad" style="margin-left:4px">{{ t('ad.th.auto') }}</span>
              <div v-if="r.dev" class="small muted th-dev">{{ t('ad.th.dev_hint') }}</div></td>
            <td><template v-if="!r.dev"><span data-testid="theme-review">{{ reviewText(r) }}</span>
              <div class="small" :class="r.report == null ? 'muted' : r.report ? 'ok-t' : 'bad-t'">{{ reportText(r) }}</div></template></td>
            <td class="num">{{ r.stores }}</td>
            <td class="small" data-testid="theme-week">
              <template v-if="r.week.opens">
                <div>{{ t('ad.th.wk.opens', { n: r.week.opens }) }} · <span :class="{ 'bad-t': badLine(r.week) }">{{ t('ad.th.wk.bad', { p: pct(bad(r.week), r.week.opens) }) }}</span></div>
                <div class="muted"><template v-if="r.week.adds">{{ t('ad.th.wk.conv', { p: pct(r.week.checkouts, r.week.adds) }) }} · </template>{{ t('ad.th.wk.p75', { s: seconds(r.week.p75_ms) || '—' }) }}</div>
              </template>
              <span v-else class="muted">{{ t('ad.th.wk.none') }}</span>
            </td>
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
.th-alert { display: flex; align-items: center; gap: 8px; padding: 10px 16px; border-top: 1px solid var(--line, #eef0f2); }
.th-alert.unread { background: #fff8e6; }
.grow { flex: 1; }
.ok-t { color: #2b8a3e; }
.bad-t { color: #c92a2a; }
</style>
