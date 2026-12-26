<script setup lang="ts">
// 竞价推广 → 规则 (docs/MALL_ADS_DESIGN.md TG28, TG29): the rules, the same
// for every merchant, as the server has them: where the ads go (the
// places of a list of 60, from the code), the floors in force and to come
// in the store's country, how ads rank and what a click costs, the clicks
// not charged and the words of the search; then every change of the
// floors, who (the platform), when, what, from when.
import { computed, onMounted, ref } from 'vue'
import { get } from '../api'
import { money, t } from '../i18n'
import { TG_KINDS, type TgKind, type TgRules } from '../tg'
import { TG_CHANNELS } from '../tgChannel'
import { clock, dayOf } from './staff/time'
import { useTgWhere } from '../tgWhere'

const page = ref<TgRules | null>(null)
const error = ref('')
onMounted(async () => {
  try { page.value = await get<TgRules>(`${useTgWhere().base}/rules`) } catch (e) { error.value = (e as Error).message }
})
const tz = computed(() => page.value?.timezone || 'Asia/Manila')
const when = (iso: string) => `${dayOf(iso, tz.value)} ${clock(iso, tz.value)}`
const m = (v: number) => money(v, page.value?.currency)
const kindName = (k: string) => t(k === 'nearby' ? 'tg.pl.nearby' : k === 'search' ? 'tg.pl.search' : k === 'services' ? 'tg.pl.services' : 'tg.ch.' + k)
// the mall's places, then the plaza's channels (docs/LISTING_ADS_DESIGN.md §7.6)
const ROWS: string[] = [...TG_KINDS, ...TG_CHANNELS]
const places = (k: TgKind) => (page.value?.slots[k] ?? []).slice(0, 5).join('、')
const lim = (k: string) => page.value?.limits[k] ?? 0
</script>

<template>
  <div class="stack" data-testid="tg-rules">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <template v-if="page">
      <div v-if="!page.on" class="banner warn">{{ t('tg.n.country_off') }}</div>
      <div class="ox-panel stack">
        <div class="ox-panel-h"><h2>{{ t('tg.r.title') }}</h2></div>
        <p class="p">{{ t('tg.r.intro', { n: page.notice_days }) }}</p>
        <h3>{{ t('tg.r.where') }}</h3>
        <p class="p">{{ t('tg.r.nearby', { s: places('nearby') }) }}</p>
        <p class="p">{{ t('tg.r.search', { s: places('search') }) }}</p>
        <p class="p s">{{ t('tg.r.not') }}</p>
        <h3>{{ t('tg.r.floors') }}</h3>
        <div class="table-wrap">
          <table class="ox-table" data-testid="tg-rules-floors">
            <thead><tr><th>{{ t('tg.r.c.kind') }}</th><th class="r">{{ t('tg.r.c.floor') }}</th><th class="r">{{ t('tg.r.c.min') }}</th><th>{{ t('tg.r.c.coming') }}</th></tr></thead>
            <tbody>
              <tr v-for="k in ROWS" :key="k" :data-kind="k">
                <td>{{ kindName(k) }}</td>
                <td class="r">{{ page.floors[k] ? m(page.floors[k]!.floor) : t('tg.r.none') }}</td>
                <td class="r">{{ page.floors[k] ? m(page.floors[k]!.min_daily) : '—' }}</td>
                <td><span v-for="c in page.coming[k]" :key="c.id" class="coming" data-testid="tg-rules-coming">{{ t('tg.r.from', { d: when(c.starts_at), f: m(c.floor), m: m(c.min_daily) }) }}</span>
                  <span v-if="!page.coming[k]?.length" class="s">—</span></td>
              </tr>
            </tbody>
          </table>
        </div>
        <h3>{{ t('tg.r.rank') }}</h3>
        <p class="p">{{ t('tg.r.rank_1') }}</p>
        <p class="p">{{ t('tg.r.rank_2') }}</p>
        <p class="p">{{ t('tg.r.rank_3', { d: lim('rate_days'), n: lim('city_shows') }) }}</p>
        <h3>{{ t('tg.r.free') }}</h3>
        <p class="p">{{ t('tg.r.free_1', { m: lim('viewer_minute'), t: lim('net_ten'), d: lim('viewer_day'), k: lim('token_minutes') }) }}</p>
        <h3>{{ t('tg.r.words') }}</h3>
        <p class="p">{{ t('tg.r.words_1', { n: lim('words') }) }}</p>
      </div>
      <div class="ox-panel stack">
        <div class="ox-panel-h"><h2>{{ t('tg.r.log') }}</h2></div>
        <div class="table-wrap">
          <table class="ox-table" data-testid="tg-rules-log">
            <thead><tr><th>{{ t('tg.r.c.when') }}</th><th>{{ t('tg.r.c.who') }}</th><th>{{ t('tg.r.c.what') }}</th><th>{{ t('tg.r.c.start') }}</th><th>{{ t('tg.r.c.why') }}</th></tr></thead>
            <tbody>
              <tr v-for="f in page.log" :key="f.id" data-testid="tg-rules-change">
                <td class="nowrap">{{ when(f.created_at) }}</td>
                <td>{{ t('tg.r.by') }}</td>
                <td>{{ t('tg.r.what', { k: kindName(f.kind), f: m(f.floor), m: m(f.min_daily) }) }}</td>
                <td class="nowrap">{{ when(f.starts_at) }}</td>
                <td>{{ f.note || '—' }}</td>
              </tr>
              <tr v-if="!page.log.length"><td colspan="5" class="s">{{ t('tg.r.log_none') }}</td></tr>
            </tbody>
          </table>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
h3 { font-size: 15px; margin: 6px 0 0; }
.p { margin: 0; font-size: 13.5px; line-height: 1.6; }
.s { color: var(--muted); font-size: 12.5px; }
.r { text-align: end; }
.nowrap { white-space: nowrap; }
.coming { display: block; font-size: 12.5px; color: #8a5a12; }
.table-wrap { overflow-x: auto; }
</style>
