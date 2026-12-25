<script setup lang="ts">
// 用户等级 (docs/USER_LEVEL_DESIGN.md §11): four tabs. This one holds the
// frame, "先试算 / 保存" (saving asks for a try of the numbers as they stand)
// and the first tab: the switch, the day's run, the monthly review, the
// levels and their perks, and what was changed when.
import { computed, onMounted, ref } from 'vue'
import { t } from '../../../i18n'
import { ago, count, fmtDateTime, pct } from '../util'
import { countryName } from '../../../coupons'
import { LV_MAX_LEVELS, LV_MIN_LEVELS, fitCoupons, loadLevels, lv, lvDirty, lvTried, openLevels, reloadLevels, runLevels, saveNow, tryNow, type LvDiff, type LvLog, type LvRunResult } from './levels'
import LevelsActs from './LevelsActs.vue'
import LevelsCoupons from './LevelsCoupons.vue'
import LevelsTry from './LevelsTry.vue'
import LevelsUsers from './LevelsUsers.vue'
import './levels.css'

type Tab = 'levels' | 'acts' | 'try' | 'users'
const TABS: Tab[] = ['levels', 'acts', 'try', 'users']
const tab = ref<Tab>('levels')
const dirty = computed(lvDirty), tried = computed(lvTried)
const r = computed(() => lv.r), page = computed(() => lv.page)
// the customer "试算" asked to see
const pick = ref(0)

onMounted(openLevels)

function goTry() {
  tab.value = 'try'
  void tryNow()
}
function openUser(id: number) {
  pick.value = id
  tab.value = 'users'
}

// ---- 现在重算 ----
const running = ref(false), ran = ref<LvRunResult | null>(null)
async function runNow() {
  if (running.value) return
  running.value = true; lv.error = ''; ran.value = null
  try {
    ran.value = await runLevels()
    await reloadLevels()
  } catch (e) { lv.error = (e as Error).message } finally { running.value = false }
}

// ---- 等级 ----
const top3 = computed(() => {
  const p = page.value
  if (!p || !p.total) return 0
  return p.people.slice(-3).reduce((a, b) => a + b, 0) / p.total
})
const peopleTop = computed(() => Math.max(1, ...(page.value?.people ?? [])))
function addLevel() {
  const ls = r.value!.levels
  if (ls.length >= LV_MAX_LEVELS) return
  const last = ls[ls.length - 1]
  ls.push({ min: Math.max(last.min * 2, last.min + 100), orders: last.orders, reviews: last.reviews, confirm: false, color: last.color, perks: { ...last.perks } })
  fitCoupons(r.value!)
}
function dropLevel() {
  const ls = r.value!.levels
  if (ls.length > LV_MIN_LEVELS) ls.pop()
  fitCoupons(r.value!)
}

// ---- 改动记录 ----
// "levels.3.min" → "Lv3 成长值门槛"; "acts.post.pts" → "发动态 分"; "coupons.PH.up.3.value" → "等级券 菲律宾 Lv3 升级券 减多少"
function pathText(path: string): string {
  const p = path.split('.')
  switch (p[0]) {
    case 'levels':
      if (p.length === 1) return t('ad.lv.levels')
      if (p[2] === 'perks') return `Lv${p[1]} ${t('ad.lv.perk.' + p[3])}`
      return `Lv${p[1]} ${p[2] ? t('ad.lv.h_' + p[2]) : ''}`.trim()
    case 'acts': return `${t('ad.lv.a.' + p[1])} ${p[2] === 'on' ? '' : p[2] === 'day_max' ? t('ad.lv.day_max') : t('ad.lv.pts')}`.trim()
    case 'per': return `${t('ad.lv.per')} ${p[1] ?? ''}`.trim()
    case 'day_caps': return `${t('ad.lv.c.' + p[1])} ${t('ad.lv.day_cap')}`
    case 'caps': return `${t('ad.lv.c.' + p[1])} ${t(lv.page?.rules.window === 'total' ? 'ad.lv.cap_total' : 'ad.lv.cap')}`
    case 'suspect': return `${t('ad.lv.suspect')} ${t('ad.lv.s_' + p[1])}`
    case 'coupons': {
      const head = `${t('ad.lv.coupons')} ${countryName(p[1] ?? '', p[1] ?? '')}`
      if (p[2] === 'up' || p[2] === 'month') return `${head} Lv${p[3]} ${t('ad.lv.cp_h_' + p[2])} ${t(p[4] === 'min' ? 'ad.lv.cp_min' : 'ad.lv.cp_value')}`
      return `${head} ${p[2] === 'on' ? t('ad.lv.cp_p_on') : p[2] === 'days' ? t('ad.lv.cp_p_days') : ''}`.trim()
    }
    case 'mode': return t('ad.lv.mode')
    case 'window': return t('ad.lv.window')
    case 'hour': return t('ad.lv.hour')
    case 'hold_days': return t('ad.lv.hold')
    default: return t('ad.lv.' + p[0])
  }
}
function valueText(path: string, v: unknown): string {
  if (v === null || v === undefined) return '—'
  if (path === 'mode') return t('ad.lv.mode_' + v)
  if (path === 'window') return t('ad.lv.window_' + v)
  if (typeof v === 'boolean') return v ? '✓' : '✕'
  if (path.startsWith('per.') && typeof v === 'number') return String(v / 100)
  if (/^coupons\..+\.(value|min)$/.test(path) && typeof v === 'number') return String(v / 100)
  return typeof v === 'object' ? JSON.stringify(v) : String(v)
}
const diffText = (d: LvDiff) => t('ad.lv.fromto', { k: pathText(d.path), from: valueText(d.path, d.from), to: valueText(d.path, d.to) })
const open = ref<number[]>([])
const logLine = (c: LvLog) => (c.changes.length > 4 && !open.value.includes(c.version) ? c.changes.slice(0, 4) : c.changes).map(diffText).join('；')
</script>

<template>
  <div class="page lvp" data-testid="lv-page">
    <div class="head">
      <div class="seg light tabs">
        <button v-for="k in TABS" :key="k" type="button" :class="{ on: tab === k }" :data-testid="'lv-tab-' + k" @click="tab = k">{{ t('ad.lv.tab_' + k) }}</button>
      </div>
      <span class="grow"></span>
      <template v-if="tab !== 'users' && r">
        <span v-if="dirty" class="small unsaved" data-testid="lv-dirty">● {{ t('ad.lv.dirty') }}</span>
        <span v-else-if="lv.saved" class="small ok" data-testid="lv-saved">✓ {{ t('ad.lv.saved') }}</span>
        <button type="button" class="btn" :disabled="lv.trying" data-testid="lv-try" @click="goTry">{{ t('ad.lv.try_btn') }}</button>
        <button type="button" class="btn primary" :disabled="lv.busy || !dirty || !tried || lv.newer" :title="t('ad.lv.save_hint')" data-testid="lv-save" @click="saveNow">{{ t('ad.lv.save') }}</button>
      </template>
    </div>
    <div v-if="lv.error" class="banner bad" data-testid="lv-error">{{ lv.error }}</div>
    <div v-if="lv.newer" class="banner warn" data-testid="lv-newer">{{ t('ad.lv.newer') }}
      <button type="button" class="btn small" data-testid="lv-newer-read" @click="loadLevels">{{ t('ad.lv.newer_read') }}</button></div>

    <!-- 等级和权益 -->
    <template v-if="tab === 'levels' && r && page">
      <div class="card">
        <div class="bar">
          <b>{{ t('ad.lv.mode') }}</b>
          <div class="seg light">
            <button type="button" :class="{ on: r.mode === 'off' }" data-testid="lv-mode-off" @click="r.mode = 'off'">{{ t('ad.lv.mode_off') }}</button>
            <button type="button" :class="{ on: r.mode === 'watch' }" data-testid="lv-mode-watch" @click="r.mode = 'watch'">{{ t('ad.lv.mode_watch') }}</button>
            <button type="button" :class="{ on: r.mode === 'on' }" data-testid="lv-mode-on" @click="r.mode = 'on'">{{ t('ad.lv.mode_on') }}</button>
          </div>
          <b>{{ t('ad.lv.window') }}</b>
          <div class="seg light">
            <button type="button" :class="{ on: r.window === 'rolling' }" data-testid="lv-window-rolling" @click="r.window = 'rolling'">{{ t('ad.lv.window_rolling') }}</button>
            <button type="button" :class="{ on: r.window === 'total' }" data-testid="lv-window-total" @click="r.window = 'total'">{{ t('ad.lv.window_total') }}</button>
          </div>
          <p class="small muted wide" data-testid="lv-mode-hint">{{ t(`ad.lv.mode_${r.mode}_hint`) }}</p>
        </div>
        <div class="bar">
          <label class="inline"><b>{{ t('ad.lv.hour') }}</b>
            <input v-model.number="r.hour" type="number" min="0" max="23" data-testid="lv-hour" /><em>{{ t('ad.lv.hour_unit') }}</em></label>
          <span class="grow"></span>
          <span class="small muted" data-testid="lv-last-run">{{ page.last_run ? t('ad.lv.last_run', { t: ago(page.last_run.finished_at ?? page.last_run.started_at), n: count(page.last_run.people) }) : t('ad.lv.never') }}
            · {{ t('ad.lv.next_run', { t: fmtDateTime(page.next_run) }) }}<template v-if="page.dirty"> · <span data-testid="lv-waiting" :data-n="page.dirty">{{ t('ad.lv.waiting', { n: count(page.dirty) }) }}</span></template></span>
          <button type="button" class="btn small" :disabled="running || page.rules.mode === 'off'" data-testid="lv-run" @click="runNow">{{ running ? t('ad.lv.running') : t('ad.lv.run') }}</button>
          <p v-if="ran" class="small ok wide" data-testid="lv-ran" :data-people="ran.people" :data-left="ran.left" :data-coupons="ran.coupons">✓ {{ t('ad.lv.run_done', { n: count(ran.people), ups: count(ran.ups) }) }}
            <template v-if="ran.coupons">· {{ t('ad.lv.run_coupons', { n: count(ran.coupons) }) }}</template>
            <template v-if="ran.left">· {{ t('ad.lv.run_left', { n: count(ran.left) }) }}</template></p>
          <p class="small muted wide">{{ t('ad.lv.daily_hint') }}</p>
        </div>
        <div class="bar">
          <b>{{ t('ad.lv.review') }}</b>
          <label class="inline">{{ t('ad.lv.max_down') }}<input v-model.number="r.max_down" type="number" min="1" :max="LV_MAX_LEVELS" data-testid="lv-max-down" /><em>{{ t('ad.lv.levels_unit') }}</em></label>
          <label class="inline">{{ t('ad.lv.hold') }}<input v-model.number="r.hold_days" type="number" min="0" max="365" data-testid="lv-hold" /><em>{{ t('ad.lv.hold_unit') }}</em></label>
          <label class="chk"><input v-model="r.notice" type="checkbox" data-testid="lv-notice" /> {{ t('ad.lv.notice') }}</label>
          <p class="small muted wide" data-testid="lv-review-note"><template v-if="page.last_review">{{ t('ad.lv.last_review', { day: page.last_review.day, downs: count(page.last_review.downs), warned: count(page.last_review.warned) }) }} · </template>{{ t('ad.lv.next_review', { t: fmtDateTime(page.next_review) }) }}</p>
        </div>
      </div>

      <div class="card">
        <h3>{{ t('ad.lv.levels') }} <small class="muted">{{ t('ad.lv.levels_hint') }}</small></h3>
        <div class="scroll">
          <table class="tbl" data-testid="lv-levels">
            <thead><tr><th>{{ t('ad.lv.h_level') }}</th><th>{{ t('ad.lv.h_color') }}</th><th>{{ t('ad.lv.h_min') }}</th><th>{{ t('ad.lv.h_orders') }}</th><th>{{ t('ad.lv.h_reviews') }}</th>
              <th>{{ t('ad.lv.h_confirm') }}</th><th>{{ t('ad.lv.h_people', { n: count(page.total) }) }}</th></tr></thead>
            <tbody>
              <tr v-for="(l, i) in r.levels" :key="i" data-testid="lv-level" :data-n="i + 1">
                <td><span class="lvb" :style="{ background: l.color }">Lv{{ i + 1 }}</span></td>
                <td><input v-model="l.color" type="color" :aria-label="t('ad.lv.h_color')" :data-testid="'lv-color-' + (i + 1)" /></td>
                <template v-if="i === 0"><td class="muted">0</td><td class="muted">—</td><td class="muted">—</td><td class="muted">—</td></template>
                <template v-else>
                  <td><input v-model.number="l.min" type="number" min="1" max="10000000" :data-testid="'lv-min-' + (i + 1)" /></td>
                  <td><input v-model.number="l.orders" type="number" min="0" max="1000" :data-testid="'lv-orders-' + (i + 1)" /></td>
                  <td><input v-model.number="l.reviews" type="number" min="0" max="1000" :data-testid="'lv-reviews-' + (i + 1)" /></td>
                  <td><input v-model="l.confirm" type="checkbox" :aria-label="t('ad.lv.h_confirm')" :data-testid="'lv-confirm-' + (i + 1)" /></td>
                </template>
                <td><div class="meter" :data-testid="'lv-people-' + (i + 1)" :data-n="page.people[i] ?? 0">
                  <i :style="{ width: Math.round((page.people[i] ?? 0) * 110 / peopleTop) + 'px', background: l.color }"></i><span>{{ count(page.people[i] ?? 0) }}</span></div></td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="row wrap">
          <button type="button" class="btn link" :disabled="r.levels.length >= LV_MAX_LEVELS" data-testid="lv-level-add" @click="addLevel">{{ t('ad.lv.add_level') }}</button>
          <button type="button" class="btn link" :disabled="r.levels.length <= LV_MIN_LEVELS" data-testid="lv-level-drop" @click="dropLevel">{{ t('ad.lv.drop_level') }}</button>
        </div>
        <p class="note small">{{ t('ad.lv.top_share', { pct: pct(top3) }) }} {{ t('ad.lv.confirm_hint', { n: count(page.top_wait) }) }}</p>
      </div>

      <div class="cols wide-left">
        <div class="card">
          <h3>{{ t('ad.lv.perks') }} <small class="muted">{{ t('ad.lv.perks_hint') }}</small></h3>
          <div class="scroll">
            <table class="tbl" data-testid="lv-perks">
              <thead><tr><th></th><th v-for="k in ['frame', 'posts', 'comments', 'meetups', 'support']" :key="k" :title="t('ad.lv.perk.' + k + '_h')">{{ t('ad.lv.perk.' + k) }}</th></tr></thead>
              <tbody>
                <tr v-for="(l, i) in r.levels" :key="i">
                  <td><span class="lvb" :style="{ background: l.color }">Lv{{ i + 1 }}</span></td>
                  <td><input v-model="l.perks.frame" type="checkbox" :aria-label="t('ad.lv.perk.frame')" :data-testid="'lv-perk-frame-' + (i + 1)" /></td>
                  <td><input v-model.number="l.perks.posts" type="number" min="0" max="50" :data-testid="'lv-perk-posts-' + (i + 1)" /></td>
                  <td><input v-model.number="l.perks.comments" type="number" min="0" max="500" :data-testid="'lv-perk-comments-' + (i + 1)" /></td>
                  <td><input v-model.number="l.perks.meetups" type="number" min="0" max="20" :data-testid="'lv-perk-meetups-' + (i + 1)" /></td>
                  <td><input v-model="l.perks.support" type="checkbox" :aria-label="t('ad.lv.perk.support')" :data-testid="'lv-perk-support-' + (i + 1)" /></td>
                </tr>
              </tbody>
            </table>
          </div>
          <p class="note small">{{ t('ad.lv.perk.posts') }}、{{ t('ad.lv.perk.comments') }}：{{ t('ad.lv.perk.posts_h') }}。{{ t('ad.lv.perk.meetups') }}：{{ t('ad.lv.perk.meetups_h') }}。</p>
        </div>
        <div class="card">
          <h3>{{ t('ad.lv.log') }}</h3>
          <p v-if="!page.log.length" class="muted small">{{ t('ad.lv.log_none') }}</p>
          <div v-for="c in page.log" :key="c.version" class="logline small" data-testid="lv-log" :data-version="c.version">
            <span class="muted">{{ fmtDateTime(c.at) }}</span>
            <span><b>{{ c.by }}</b> <template v-if="c.changes.length">{{ logLine(c) }}
              <button v-if="c.changes.length > 4 && !open.includes(c.version)" type="button" class="btn link" @click="open.push(c.version)">{{ t('ad.lv.log_n', { n: c.changes.length }) }}</button></template>
              <template v-else>{{ t('ad.lv.log_first') }}</template></span>
          </div>
        </div>
      </div>
      <LevelsCoupons />
      <div class="row wrap foot"><span class="muted small">{{ t('ad.lv.save_hint') }}</span></div>
    </template>

    <LevelsActs v-if="tab === 'acts'" />
    <LevelsTry v-if="tab === 'try'" @open="openUser" />
    <LevelsUsers v-if="tab === 'users'" :pick="pick" @changed="reloadLevels" />
  </div>
</template>
