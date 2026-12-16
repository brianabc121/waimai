<script setup lang="ts">
// A rule of a forwarder in full, for the sheet a tile of its page opens
// (docs/PARCEL_DESIGN.md §23): storage, the extra services and their
// prices, what may not be sent (the platform's table for the country and
// the store's own), or the real times of every line.
import { computed } from 'vue'
import { money, t } from '../../i18n'
import { extraName, lineName, perText, ruleName, ruleNote, statsText, type ParcelStoreInfo } from '../../parcel'

const props = defineProps<{ s: ParcelStoreInfo; kind: 'storage' | 'extras' | 'rules' | 'times' }>()
const m = (v: number) => money(v, props.s.currency)
// the real times as bars: the median against the most days promised (the dark mark)
const timed = computed(() => props.s.lines.filter(l => l.stats?.median != null))
const scale = computed(() => Math.max(1, ...timed.value.map(l => Math.max(l.days_max, l.stats!.median!))) * 1.15)
const pct = (n: number) => `${Math.min(100, (n / scale.value) * 100)}%`
</script>

<template>
  <div v-if="kind === 'storage'" class="rb" data-testid="ph-storage">
    <div class="kv"><span class="muted">{{ t('jy.h.free') }}</span><span>{{ t('jy.h.free_days', { n: s.free_days }) }}</span></div>
    <div class="kv"><span class="muted">{{ t('jy.h.over') }}</span><span>{{ t('jy.h.per_day', { fee: m(s.per_day) }) }}</span></div>
    <div class="kv"><span class="muted">{{ t('jy.h.longest') }}</span><span>{{ t('jy.h.max_days', { n: s.max_days }) }}</span></div>
  </div>
  <div v-else-if="kind === 'extras'" class="rb" data-testid="ph-extras">
    <div v-for="x in s.extras" :key="x.id" class="kv"><span>{{ extraName(x) }}</span><b>{{ m(x.price) }} {{ perText(x.per) }}</b></div>
  </div>
  <div v-else-if="kind === 'rules' && s.rules" class="rb" data-testid="ph-rules">
    <b class="sub">{{ t('jy.r.ban') }}</b>
    <div class="tags"><span v-for="r in s.rules.ban" :key="r.name" class="tg bad" :title="ruleNote(r)">{{ ruleName(r) }}</span></div>
    <template v-if="s.rules.limit.length">
      <b class="sub">{{ t('jy.r.limit') }}</b>
      <div class="tags"><span v-for="r in s.rules.limit" :key="r.name" class="tg warn" :title="ruleNote(r)">{{ ruleName(r) }}</span></div>
    </template>
    <template v-if="s.rules.store.length">
      <b class="sub">{{ t('jy.r.store') }}</b>
      <div v-for="r in s.rules.store" :key="r.name" class="small" data-testid="ph-store-rule">· {{ r.name }}<span v-if="r.note" class="muted"> · {{ r.note }}</span></div>
    </template>
  </div>
  <div v-else-if="kind === 'times'" class="rb" data-testid="ph-times">
    <div v-for="l in timed" :key="l.id" class="bar">
      <span class="nm">{{ lineName(l) }}</span>
      <span class="track"><i :style="{ width: pct(l.stats!.median!) }"></i><em :style="{ insetInlineStart: pct(l.days_max) }"></em></span>
      <span class="small">{{ statsText(l.stats) }}</span>
    </div>
    <p class="small muted">{{ t('jy.h.times_note') }}</p>
  </div>
</template>

<style scoped>
.rb { display: grid; gap: 6px; }
.kv { display: flex; justify-content: space-between; gap: 12px; padding: 5px 0; border-bottom: 1px solid #f1e6d6; }
.kv:last-child { border-bottom: 0; }
.kv > :first-child { flex: none; max-width: 45%; }
.kv > :last-child { text-align: end; min-width: 0; }
.sub { display: block; margin-top: 6px; font-size: 14px; }
.tags { display: flex; flex-wrap: wrap; gap: 6px; }
.tg { font-size: 12px; padding: 2px 8px; border-radius: 6px; background: #f3ece2; color: var(--ink); }
.tg.bad { background: #fde8e6; color: var(--red); }
.tg.warn { background: #fff3d6; color: #8a5a00; }
.bar { display: grid; grid-template-columns: 6.5em minmax(0, 1fr) auto; gap: 8px; align-items: center; }
.nm { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.track { position: relative; height: 8px; border-radius: 4px; background: #efe5d6; }
.track i { position: absolute; inset-block: 0; inset-inline-start: 0; border-radius: 4px; background: var(--red); }
.track em { position: absolute; top: -4px; bottom: -4px; width: 2px; background: var(--ink); }
</style>
