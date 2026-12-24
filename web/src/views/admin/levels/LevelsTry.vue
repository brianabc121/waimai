<script setup lang="ts">
// 试算 (docs/USER_LEVEL_DESIGN.md §11.3): everyone with a record worked out
// by the numbers on the page, saved or not, next to how they stand now.
// The same code as the day's run; nothing is written.
import { computed } from 'vue'
import { t } from '../../../i18n'
import { count, ms } from '../util'
import { LV_CLASSES, lv, lvDirty, lvTried, tryNow } from './levels'

const emit = defineEmits<{ open: [id: number] }>()
const out = computed(() => lv.out)
// the levels of the rules that were tried
const levels = computed(() => lv.triedJSON ? (JSON.parse(lv.triedJSON).levels as { color: string }[]) : [])
const rows = computed(() => {
  const o = out.value
  if (!o) return []
  const n = Math.max(o.now.length, o.after.length), top = Math.max(1, ...o.now, ...o.after)
  return Array.from({ length: n }, (_, i) => ({
    n: i + 1, color: levels.value[i]?.color ?? '#8a8a8a', now: o.now[i] ?? 0, after: o.after[i] ?? 0,
    wNow: Math.round((o.now[i] ?? 0) * 160 / top), wAfter: Math.round((o.after[i] ?? 0) * 160 / top),
  }))
})
const classes = computed(() => {
  const o = out.value
  if (!o) return []
  const sum = (m: Record<string, number>) => Math.max(1, LV_CLASSES.reduce((a, c) => a + (m[c] ?? 0), 0))
  const a = sum(o.classes_now), b = sum(o.classes_after)
  return LV_CLASSES.map(c => ({ c, now: o.classes_now[c] ?? 0, after: o.classes_after[c] ?? 0, pNow: Math.round((o.classes_now[c] ?? 0) * 100 / a), pAfter: Math.round((o.classes_after[c] ?? 0) * 100 / b) }))
})
const same = computed(() => {
  const o = out.value
  return !!o && !o.ups && !o.downs && JSON.stringify(o.classes_now) === JSON.stringify(o.classes_after) && !lvDirty()
})
const stale = computed(() => !!out.value && !lvTried())
</script>

<template>
  <div class="card row wrap">
    <span class="small grow" data-testid="lv-try-intro">{{ out ? t('ad.lv.try_intro', { n: count(out.customers) }) : lv.trying ? t('ad.lv.running') : t('ad.lv.save_hint') }}
      <template v-if="out?.sampled"> {{ t('ad.lv.try_sampled', { n: out.every }) }}</template>
      <template v-if="out"> {{ t('ad.lv.try_ms', { t: ms(out.ms) }) }}</template></span>
    <button type="button" class="btn small" :class="{ primary: stale || !out }" :disabled="lv.trying" data-testid="lv-try-again" @click="tryNow">{{ lv.trying ? t('ad.lv.running') : out ? t('ad.lv.try_run') : t('ad.lv.try_btn') }}</button>
  </div>
  <div v-if="out && !out.customers" class="card muted small" data-testid="lv-try-none">{{ t('ad.lv.try_none') }}</div>
  <div v-else-if="out" class="cols" :style="stale ? { opacity: .55 } : {}" data-testid="lv-try-out" :data-customers="out.customers" :data-ups="out.ups" :data-downs="out.downs">
    <div class="col">
      <div class="card">
        <h3>{{ t('ad.lv.try_levels') }}</h3>
        <div class="scroll">
          <table class="tbl" data-testid="lv-try-levels">
            <thead><tr><th></th><th>{{ t('ad.lv.try_now') }}</th><th>{{ t('ad.lv.try_after') }}</th></tr></thead>
            <tbody>
              <tr v-for="x in rows" :key="x.n" data-testid="lv-try-level" :data-n="x.n" :data-now="x.now" :data-after="x.after">
                <td><span class="lvb" :style="{ background: x.color }">Lv{{ x.n }}</span></td>
                <td><div class="meter"><i :style="{ width: x.wNow + 'px' }"></i><span>{{ count(x.now) }}</span></div></td>
                <td><div class="meter"><i class="after" :style="{ width: x.wAfter + 'px' }"></i><span>{{ count(x.after) }}</span></div></td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="tiles" style="margin-top: 12px">
          <div class="tile hot" data-testid="lv-try-ups" :data-n="out.ups"><b>{{ t('ad.lv.n_people', { n: count(out.ups) }) }}</b><small>{{ t('ad.lv.try_ups') }}</small></div>
          <div class="tile" data-testid="lv-try-top" :data-n="out.top_wait"><b>{{ t('ad.lv.n_people', { n: count(out.top_wait) }) }}</b><small>{{ t('ad.lv.try_top') }}</small></div>
          <div class="tile cool" data-testid="lv-try-downs" :data-n="out.downs"><b>{{ t('ad.lv.n_people', { n: count(out.downs) }) }}</b><small>{{ t('ad.lv.try_downs') }}</small><small>{{ t('ad.lv.try_downs_hint') }}</small></div>
        </div>
        <p v-if="same" class="note small" data-testid="lv-try-same">{{ t('ad.lv.try_same') }}</p>
      </div>
    </div>
    <div class="col">
      <div class="card">
        <h3>{{ t('ad.lv.try_classes') }}</h3>
        <table class="tbl" data-testid="lv-try-classes">
          <thead><tr><th></th><th class="num">{{ t('ad.lv.try_now') }}</th><th class="num">{{ t('ad.lv.try_after') }}</th></tr></thead>
          <tbody>
            <tr v-for="x in classes" :key="x.c" :data-class="x.c" :data-now="x.now" :data-after="x.after">
              <td>{{ t('ad.lv.c.' + x.c) }}</td><td class="num">{{ count(x.now) }} <span class="muted small">{{ x.pNow }}%</span></td>
              <td class="num"><b>{{ count(x.after) }}</b> <span class="muted small">{{ x.pAfter }}%</span></td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-if="out.people.length" class="card">
        <h3>{{ t('ad.lv.try_people') }}</h3>
        <table class="tbl" data-testid="lv-try-people">
          <tbody>
            <tr v-for="p in out.people" :key="p.customer_id" data-testid="lv-try-person" :data-id="p.customer_id">
              <td>{{ p.nickname || t('ad.lv.u_noname') }}</td>
              <td>Lv{{ p.level }} · {{ count(p.growth) }}</td><td>→ <b>Lv{{ p.level_after }} · {{ count(p.growth_after) }}</b></td>
              <td><button type="button" class="btn small" @click="emit('open', p.customer_id)">{{ t('ad.lv.try_open') }}</button></td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>
