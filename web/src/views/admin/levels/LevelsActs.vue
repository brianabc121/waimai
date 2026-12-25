<script setup lang="ts">
// 成长规则 (docs/USER_LEVEL_DESIGN.md §6, §11.2): what each thing is worth,
// the limits of a day and of 12 months, and when the system marks a
// customer as 可疑. These numbers are the platform's alone (DJ41).
import { computed, ref } from 'vue'
import { t } from '../../../i18n'
import { LV_ACTS, LV_CLASSES, LV_DAY_MAX, lv } from './levels'

const r = computed(() => lv.r)
const half = [['spend', 'review', 'group'], ['plaza', 'meetup']]

// money for a point is kept in minor units and typed in whole money
const perOf = (c: string) => (r.value!.per[c] ?? 0) / 100
function setPer(c: string, e: Event) {
  const v = Number((e.target as HTMLInputElement).value)
  r.value!.per[c] = Number.isFinite(v) ? Math.round(v * 100) : 0
}
const currencies = computed(() => Object.keys(r.value?.per ?? {}).sort())
const code = ref('')
function addPer() {
  const c = code.value.trim().toUpperCase()
  if (!/^[A-Z]{3}$/.test(c) || !r.value || c in r.value.per) return
  r.value.per[c] = 1000
  code.value = ''
}
// what is taken away is kept below zero and typed as a plain number
function setMinus(k: string, e: Event) {
  const v = Number((e.target as HTMLInputElement).value)
  r.value!.acts[k].pts = Number.isFinite(v) ? -Math.abs(Math.round(v)) : 0
}
function reset() {
  if (!lv.r || !lv.page) return
  const d = JSON.parse(JSON.stringify(lv.page.defaults))
  // the switch, the hour and the levels are the first tab's
  for (const k of ['acts', 'per', 'order_max', 'store_day', 'staff', 'meetup_min', 'meetup_each', 'meetup_each_max', 'group_min', 'likes_per', 'day_caps', 'caps', 'suspect'] as const) {
    (lv.r as Record<string, unknown>)[k] = d[k]
  }
  lv.saved = false
}
</script>

<template>
  <template v-if="r">
    <p class="muted small intro">{{ t('ad.lv.acts_intro') }}</p>
    <div class="cols">
      <div v-for="(col, ci) in half" :key="ci" class="col">
        <div v-for="c in col" :key="c" class="card" :data-testid="'lv-class-' + c">
          <h3>{{ t('ad.lv.c.' + c) }}</h3>
          <div v-for="k in LV_ACTS[c]" :key="k" class="fld act" :class="{ off: !r.acts[k].on }">
            <input v-model="r.acts[k].on" type="checkbox" :aria-label="t('ad.lv.a.' + k)" :data-testid="'lv-on-' + k" />
            <span><span>{{ t('ad.lv.a.' + k) }}</span>
              <small class="muted">{{ t('ad.lv.ah.' + k) }}</small></span>
            <input v-model.number="r.acts[k].pts" type="number" min="0" max="1000" :data-testid="'lv-pts-' + k" /><em>{{ t('ad.lv.pts') }}</em>
            <div v-if="LV_DAY_MAX.includes(k)" class="sub">{{ t('ad.lv.day_max') }}
              <input v-model.number="r.acts[k].day_max" type="number" min="0" max="1000" :data-testid="'lv-daymax-' + k" />{{ k === 'likes' ? t('ad.lv.day_max_pts') : t('ad.lv.day_max_posts') }} <small class="muted">{{ t('ad.lv.cap0') }}</small></div>
          </div>

          <template v-if="c === 'spend'">
            <div class="pers">
              <div class="phead"><span>{{ t('ad.lv.per') }}</span><small class="muted">{{ t('ad.lv.per_hint') }}</small></div>
              <div class="pgrid">
                <label v-for="cur in currencies" :key="cur" class="pcell" data-testid="lv-per-row" :data-currency="cur">
                  <b>{{ cur }}</b>
                  <input type="number" min="0.01" step="0.01" :value="perOf(cur)" :data-testid="'lv-per-' + cur" @change="setPer(cur, $event)" />
                  <button type="button" class="btn link" :aria-label="'✕ ' + cur" :data-testid="'lv-per-drop-' + cur" @click="delete r.per[cur]">✕</button>
                </label>
              </div>
              <div class="row wrap"><input v-model="code" type="text" maxlength="3" :placeholder="t('ad.lv.per_code')" class="pcode" data-testid="lv-per-code" @keyup.enter="addPer" />
                <button type="button" class="btn link" data-testid="lv-per-add" @click="addPer">{{ t('ad.lv.per_add') }}</button></div>
            </div>
            <label class="fld"><span>{{ t('ad.lv.order_max') }}</span><input v-model.number="r.order_max" type="number" min="1" max="100000" data-testid="lv-order-max" /><em>{{ t('ad.lv.pts') }}</em></label>
            <label class="fld"><span>{{ t('ad.lv.store_day') }}</span><input v-model.number="r.store_day" type="number" min="1" max="100" data-testid="lv-store-day" /><em>{{ t('ad.lv.orders_unit') }}</em></label>
            <div class="fld one"><label class="chk"><input v-model="r.staff" type="checkbox" data-testid="lv-staff" /> {{ t('ad.lv.staff') }}</label></div>
          </template>
          <template v-if="c === 'meetup'">
            <label class="fld"><span>{{ t('ad.lv.meetup_min') }}</span><input v-model.number="r.meetup_min" type="number" min="1" max="100" data-testid="lv-meetup-min" /><em>{{ t('ad.lv.people_unit') }}</em></label>
            <label class="fld"><span>{{ t('ad.lv.meetup_each') }}</span><input v-model.number="r.meetup_each" type="number" min="0" max="100" data-testid="lv-meetup-each" /><em>{{ t('ad.lv.pts') }}</em></label>
            <label class="fld"><span>{{ t('ad.lv.meetup_each_max') }}</span><input v-model.number="r.meetup_each_max" type="number" min="0" max="1000" data-testid="lv-meetup-each-max" /><em>{{ t('ad.lv.pts') }}</em></label>
          </template>
          <label v-if="c === 'group'" class="fld"><span>{{ t('ad.lv.group_min') }}</span><input v-model.number="r.group_min" type="number" min="1" max="50" data-testid="lv-group-min" /><em>{{ t('ad.lv.people_unit') }}</em></label>
          <label v-if="c === 'plaza'" class="fld"><span>{{ t('ad.lv.likes_per') }}</span><input v-model.number="r.likes_per" type="number" min="1" max="1000" data-testid="lv-likes-per" /><em>{{ t('ad.lv.people_unit') }}</em></label>

          <label class="fld"><span>{{ t('ad.lv.day_cap') }}<small class="muted">{{ t('ad.lv.cap0') }}</small></span><input v-model.number="r.day_caps[c]" type="number" min="0" max="10000000" :data-testid="'lv-daycap-' + c" /><em>{{ t('ad.lv.pts') }}</em></label>
          <label class="fld"><span>{{ t(r.window === 'total' ? 'ad.lv.cap_total' : 'ad.lv.cap') }}<small class="muted">{{ t('ad.lv.cap0') }}</small></span><input v-model.number="r.caps[c]" type="number" min="0" max="10000000" :data-testid="'lv-cap-' + c" /><em>{{ t('ad.lv.pts') }}</em></label>
        </div>

        <div v-if="ci === 0" class="card" data-testid="lv-class-minus">
          <h3>{{ t('ad.lv.c.minus') }}</h3>
          <div v-for="k in LV_ACTS.minus" :key="k" class="fld act" :class="{ off: !r.acts[k].on }">
            <input v-model="r.acts[k].on" type="checkbox" :aria-label="t('ad.lv.a.' + k)" :data-testid="'lv-on-' + k" />
            <span><span>{{ t('ad.lv.a.' + k) }}</span>
              <small class="muted">{{ t('ad.lv.ah.' + k) }}</small></span>
            <input type="number" min="0" max="1000" :value="-r.acts[k].pts" :aria-label="t('ad.lv.minus_pts')" :data-testid="'lv-pts-' + k" @change="setMinus(k, $event)" /><em>{{ t('ad.lv.pts') }}</em>
          </div>
        </div>
        <div v-else class="card" data-testid="lv-suspect">
          <h3>{{ t('ad.lv.suspect') }} <small class="muted">{{ t('ad.lv.suspect_hint') }}</small></h3>
          <label class="chk"><input v-model="r.suspect.gain" type="checkbox" data-testid="lv-s-gain" /> <b>{{ t('ad.lv.s_gain') }}</b></label>
          <div class="row wrap small">
            <label class="inline">{{ t('ad.lv.s_gain_min') }}<input v-model.number="r.suspect.gain_min" type="number" min="1" max="1000000" data-testid="lv-s-gain-min" /><em>{{ t('ad.lv.pts') }}</em></label>
            <label class="inline">{{ t('ad.lv.s_gain_times') }}<input v-model.number="r.suspect.gain_times" type="number" min="1" max="100" data-testid="lv-s-gain-times" /><em>{{ t('ad.lv.times') }}</em></label>
          </div>
          <label class="chk" style="margin-top: 10px"><input v-model="r.suspect.store" type="checkbox" data-testid="lv-s-store" /> <b>{{ t('ad.lv.s_store') }}</b></label>
          <div class="row wrap small">
            <label class="inline">{{ t('ad.lv.s_share') }}<input v-model.number="r.suspect.share" type="number" min="1" max="100" data-testid="lv-s-share" /><em>{{ t('ad.lv.s_share_unit') }}</em></label>
            <label class="inline">{{ t('ad.lv.s_store_days') }}<input v-model.number="r.suspect.store_days" type="number" min="1" max="365" data-testid="lv-s-store-days" /><em>{{ t('ad.lv.days') }}</em></label>
          </div>
          <label class="chk" style="margin-top: 10px"><input v-model="r.suspect.crowd" type="checkbox" data-testid="lv-s-crowd" /> <b>{{ t('ad.lv.s_crowd') }}</b></label>
          <p class="muted small" style="margin: 2px 0 4px">{{ t('ad.lv.s_crowd_hint') }}</p>
          <div class="row wrap small">
            <label class="inline">{{ t('ad.lv.s_crowd_min') }}<input v-model.number="r.suspect.crowd_min" type="number" min="1" max="1000000" data-testid="lv-s-crowd-min" /><em>{{ t('ad.lv.s_crowd_min_unit') }}</em></label>
            <label class="inline">{{ t('ad.lv.s_crowd_share') }}<input v-model.number="r.suspect.crowd_share" type="number" min="1" max="100" data-testid="lv-s-crowd-share" /><em>{{ t('ad.lv.s_crowd_share_unit') }}</em></label>
          </div>
          <div class="row wrap small">
            <label class="inline">{{ t('ad.lv.s_crowd_same') }}<input v-model.number="r.suspect.crowd_same" type="number" min="0" max="20" data-testid="lv-s-crowd-same" /><em>{{ t('ad.lv.s_crowd_same_unit') }}</em></label>
          </div>
          <p class="note small">{{ t('ad.lv.s_fixed') }}</p>
        </div>
      </div>
    </div>
    <div class="row wrap foot">
      <button type="button" class="btn small" data-testid="lv-reset" @click="reset">{{ t('ad.lv.reset') }}</button>
      <span class="muted small">{{ t('ad.lv.save_hint') }}</span>
    </div>
  </template>
</template>

<style scoped>
.pers { padding: 8px 0 10px; border-bottom: 1px solid var(--line); display: grid; gap: 8px; }
.phead { display: grid; gap: 2px; }
.phead small { font-size: 12px; }
.pgrid { display: grid; grid-template-columns: repeat(auto-fill, minmax(132px, 1fr)); gap: 6px 10px; }
.pcell { display: grid; grid-template-columns: 34px minmax(0, 1fr) 18px; gap: 4px; align-items: center; font-size: 13px; }
.pcell .btn.link { padding: 0; }
.pers .pcode { width: 150px; }
.fld.one { grid-template-columns: minmax(0, 1fr); }
</style>
