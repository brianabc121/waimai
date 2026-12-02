<script setup lang="ts">
// The platform's "AI 搜索" tab (docs/GEO_DESIGN.md §10, 效果图 06): which AI
// crawlers came and whether something keeps them off, the AIs reading our
// pages for someone day by day, the visits and orders the AI assistants
// sent; links to the reports of Google and Bing; what robots.txt says.
import { computed, onMounted, ref } from 'vue'
import { ApiError, get } from '../../api'
import { t } from '../../i18n'
import { aiName } from '../../aiNames'
import { ago, fmtDate } from './util'

interface Bot { bot: string; class: string; week: number; month: number; last_at: string | null; kinds: string[]; non200: number; blocked: number }
interface Source { ai: string; visits: number; orders: number; kind?: string }
interface Alert { kind: 'missing' | 'blocked'; bot: string; share?: number }
interface Status { since: string; watching: boolean; noindex: boolean; bots: Bot[]; alerts: Alert[]; user_days: { day: string; n: number }[]
  sources: Source[]; signal: string }

const view = ref<Status | null>(null)
const error = ref('')
onMounted(async () => {
  try { view.value = await get<Status>('/admin/seo/ai') } catch (e) { error.value = (e as ApiError).message }
})
const peak = computed(() => Math.max(1, ...(view.value?.user_days.map(d => d.n) ?? [])))
const flagged = (b: Bot) => view.value?.alerts.some(a => a.bot === b.bot) ?? false
const kinds = (b: Bot) => b.kinds.map(k => t('ad.geo.k_' + k)).join('、') || '—'
const num = (n: number) => n.toLocaleString()
</script>

<template>
  <div class="geo" data-testid="seo-ai">
    <div class="banner info">{{ t('ad.geo.intro') }}</div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <template v-if="view">
      <div v-if="view.noindex" class="banner warn" data-testid="geo-noindex">{{ t('ad.geo.noindex') }}</div>
      <div v-if="view.alerts.length" class="banner warn geo-alert" data-testid="geo-alerts">
        <p v-for="a in view.alerts" :key="a.kind + a.bot" :data-alert="a.kind" :data-bot="a.bot"><b>⚠ {{ a.kind === 'missing' ? t('ad.geo.missing', { bot: a.bot }) : t('ad.geo.blocked', { bot: a.bot, n: a.share ?? 0 }) }}</b></p>
        <ol><li v-for="i in 4" :key="i">{{ t('ad.geo.fix_' + i) }}</li></ol>
      </div>
      <p v-else-if="!view.watching" class="muted small waiting" data-testid="geo-waiting">{{ t('ad.geo.waiting', { date: fmtDate(view.since) }) }}</p>
      <div class="geo-cols" :class="{ grey: view.noindex }">
        <div>
          <div class="card">
            <div class="head"><h2>{{ t('ad.geo.bots') }}</h2><span class="muted small">{{ t('ad.geo.bots_sub') }}</span></div>
            <div class="scroll">
              <table class="data" data-testid="geo-bots"><thead><tr><th>{{ t('ad.geo.bot') }}</th><th>{{ t('ad.geo.class') }}</th>
                <th class="right">{{ t('ad.geo.week') }}</th><th class="right">{{ t('ad.geo.month') }}</th><th>{{ t('ad.geo.last') }}</th>
                <th>{{ t('ad.geo.kinds') }}</th><th class="right">{{ t('ad.geo.non200') }}</th></tr></thead>
                <tbody><tr v-for="b in view.bots" :key="b.bot" :data-bot="b.bot">
                  <td class="mono">{{ b.bot }}</td>
                  <td><span class="pill" :class="b.class">{{ t('ad.geo.c_' + b.class) }}</span></td>
                  <td class="right" :class="{ warn: flagged(b) && !b.week }">{{ num(b.week) }}</td>
                  <td class="right">{{ num(b.month) }}</td>
                  <td :class="{ warn: flagged(b) }">{{ b.last_at ? ago(b.last_at) : t('ad.geo.never') }}</td>
                  <td>{{ kinds(b) }}</td>
                  <td class="right" :class="{ warn: b.blocked > 10 }">{{ b.month ? b.non200 + '%' : '—' }}</td></tr></tbody></table>
            </div>
            <small class="muted">{{ t('ad.geo.classes_hint') }}</small>
          </div>
          <div class="card" data-testid="geo-signal">
            <div class="head"><h2>{{ t('ad.geo.signal') }}</h2></div>
            <pre class="mono">{{ view.signal }}</pre>
            <small class="muted">{{ t('ad.geo.signal_hint') }}</small>
            <small class="muted">{{ t('ad.geo.deploy') }}</small>
          </div>
        </div>
        <div>
          <div class="card" data-testid="geo-days">
            <div class="head col"><h2>{{ t('ad.geo.days') }}</h2><span class="muted small">{{ t('ad.geo.days_sub') }}</span></div>
            <div class="bars"><i v-for="d in view.user_days" :key="d.day" :style="{ height: Math.max(2, d.n * 100 / peak) + '%' }" :title="d.day + ' · ' + d.n"></i></div>
            <div class="bar-lab"><span>{{ view.user_days[0]?.day.slice(5) }}</span><span>{{ t('ad.geo.today') }} · {{ num(view.user_days[view.user_days.length - 1]?.n ?? 0) }}</span></div>
          </div>
          <div class="card" data-testid="geo-sources">
            <div class="head"><h2>{{ t('ad.geo.sources') }}</h2><span class="muted small">{{ t('ad.geo.sources_sub') }}</span></div>
            <table v-if="view.sources.length" class="data"><thead><tr><th>{{ t('ad.geo.ai') }}</th><th class="right">{{ t('ad.geo.visits') }}</th>
              <th class="right">{{ t('ad.geo.orders') }}</th><th>{{ t('ad.geo.landed') }}</th></tr></thead>
              <tbody><tr v-for="s in view.sources" :key="s.ai" :data-ai="s.ai"><td>{{ aiName(s.ai) }}</td><td class="right">{{ num(s.visits) }}</td>
                <td class="right">{{ num(s.orders) }}</td><td>{{ s.kind ? t('ad.geo.k_' + s.kind) : '—' }}</td></tr></tbody></table>
            <p v-else class="muted small">{{ t('ad.geo.no_sources') }}</p>
            <small class="muted">{{ t('ad.geo.google_note') }}</small>
          </div>
          <div class="card" data-testid="geo-reports">
            <div class="head"><h2>{{ t('ad.geo.reports') }}</h2></div>
            <div class="rep"><i>G</i><div><b>{{ t('ad.geo.gsc') }}</b><small class="muted">{{ t('ad.geo.gsc_hint') }}</small></div>
              <a href="https://search.google.com/search-console" target="_blank" rel="noopener">{{ t('ad.geo.open') }} ›</a></div>
            <div class="rep"><i>B</i><div><b>{{ t('ad.geo.bing') }}</b><small class="muted">{{ t('ad.geo.bing_hint') }}</small></div>
              <a href="https://www.bing.com/webmasters" target="_blank" rel="noopener">{{ t('ad.geo.open') }} ›</a></div>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.geo { display: grid; gap: 14px; }
.geo-cols { display: grid; grid-template-columns: minmax(0, 1.55fr) minmax(0, 1fr); gap: 16px; align-items: start; }
.geo-cols .card { margin-bottom: 16px; }
.geo-cols.grey { opacity: .6; }
@media (max-width: 1100px) { .geo-cols { grid-template-columns: 1fr; } }
.geo-alert p { margin: 0 0 4px; }
.geo-alert ol { margin: 6px 0 0; padding-inline-start: 20px; font-size: 13px; }
.scroll { overflow-x: auto; }
.data td { white-space: nowrap; }
.data td.right { text-align: end; font-variant-numeric: tabular-nums; }
.card > .head.col { flex-direction: column; align-items: flex-start; gap: 2px; }
.waiting { margin: 0; }
.warn { color: #b45309; font-weight: 600; }
.pill { display: inline-block; padding: 1px 8px; border-radius: 99px; font-size: 12px; background: #eef2ff; color: #3730a3; }
.pill.index { background: #e3f3ea; color: #166534; }
.pill.training { background: #fdf0d8; color: #92400e; }
.card small { display: block; margin-top: 6px; font-size: 12px; }
.bars { display: flex; align-items: flex-end; gap: 4px; height: 110px; padding-top: 6px; }
.bars i { flex: 1; background: #93c5fd; border-radius: 3px 3px 0 0; min-height: 2px; }
.bars i:last-child { background: #2563eb; }
.bar-lab { display: flex; justify-content: space-between; font-size: 12px; color: var(--muted, #8a929c); margin-top: 4px; }
.rep { display: grid; grid-template-columns: 28px minmax(0, 1fr) auto; gap: 10px; align-items: center; padding: 10px 0; border-top: 1px solid var(--line, #eee); font-size: 13.5px; }
.rep:first-of-type { border-top: 0; }
.rep > i { width: 28px; height: 28px; border-radius: 50%; background: #f1f5f9; display: grid; place-items: center; font-style: normal; font-weight: 700; }
.rep small { margin-top: 2px; }
pre { white-space: pre-wrap; word-break: break-all; font-size: 12.5px; background: #f7f7f8; padding: 8px; border-radius: 6px; margin: 0; }
.mono { font-family: ui-monospace, Menlo, Consolas, monospace; }
</style>
