<script setup lang="ts">
// "我的等级 → 全部权益" (docs/USER_LEVEL_DESIGN.md §9.2, 效果图 03): each
// level, what it takes (growth, and for some levels completed orders and
// reviews) beside what the customer has, and what it gives. The thresholds
// are public; how growth is earned is not (DJ41).
import { computed, onMounted, ref } from 'vue'
import { ApiError } from '../../api'
import { t } from '../../i18n'
import LevelBadge from '../../level/LevelBadge.vue'
import { levelLadder, lvNum, myLevel, newPerks, perkLines, type LvLadder, type MyLevel } from '../../level/level'
import MePage from './MePage.vue'

const ladder = ref<LvLadder | null>(null)
const mine = ref<MyLevel | null>(null)
const error = ref('')
const pick = ref(1)
async function load() {
  error.value = ''
  try {
    const [l, m] = await Promise.all([levelLadder(), myLevel(true)])
    ladder.value = l; mine.value = m
    // the level to come is what one opens this page for
    pick.value = Math.min(m.level + 1, l.steps.length) || 1
  } catch (e) { error.value = e instanceof ApiError ? e.message : t('lv.load_failed') }
}
onMounted(load)

const step = computed(() => ladder.value?.steps[pick.value - 1] ?? null)
const state = computed(() => !mine.value || !step.value ? 'locked' : step.value.level === mine.value.level ? 'mine' : step.value.level < mine.value.level ? 'reached' : 'locked')
// what the level takes, each beside what the customer has
const needs = computed(() => {
  const s = step.value, m = mine.value
  if (!s || !m) return []
  const out: { key: string; text: string; have: string; ok: boolean }[] = []
  if (s.min > 0) out.push({ key: 'growth', text: t('lv.c.growth', { n: lvNum(s.min) }), have: lvNum(m.growth), ok: m.growth >= s.min })
  if (s.orders > 0) out.push({ key: 'orders', text: t('lv.c.orders', { n: s.orders }), have: lvNum(m.orders), ok: m.orders >= s.orders })
  if (s.reviews > 0) out.push({ key: 'reviews', text: t('lv.c.reviews', { n: s.reviews }), have: lvNum(m.reviews), ok: m.reviews >= s.reviews })
  return out
})
const perks = computed(() => {
  const s = step.value
  if (!s || !ladder.value) return []
  // the level coupons are those of the reader's country, where it gives any (DJ35)
  const below = s.level > 1 ? ladder.value.steps[s.level - 2] : null
  const gifts = { up: s.up, month: s.month, currency: ladder.value.currency, days: ladder.value.coupon_days }
  const fresh = newPerks(s.level, s.perks, below?.perks ?? null, gifts, below ?? undefined)
  return perkLines(s.level, s.perks, gifts).map(p => ({ ...p, fresh: fresh.includes(p.key) }))
})
</script>

<template>
  <MePage :title="t('lv.perks_title')" back="/me/level" layout="narrow">
    <div v-if="error" class="banner bad" data-testid="lvp-error">{{ error }} <button type="button" class="btn small" @click="load">{{ t('retry') }}</button></div>
    <div v-else-if="!ladder || !mine" class="muted">{{ t('loading') }}</div>
    <div v-else-if="!ladder.on" class="empty" data-testid="lv-off">{{ t('lv.off') }}</div>
    <template v-else>
      <div class="card steps" data-testid="lvp-steps">
        <button v-for="s in ladder.steps" :key="s.level" type="button" :class="{ on: pick === s.level, mine: s.level === mine.level, done: s.level < mine.level }"
          :data-testid="'lvp-step-' + s.level" :aria-pressed="pick === s.level" @click="pick = s.level">
          <b :style="{ color: pick === s.level ? undefined : s.color }">Lv{{ s.level }}</b>
          <small v-if="s.level === mine.level">{{ t('lv.me') }}</small>
          <svg v-else-if="s.level < mine.level" viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"><path d="m5 12.500 4.500 4.500L19 7.500" /></svg>
          <svg v-else viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M7 11V8.500a5 5 0 0 1 10 0V11M6 11h12v9H6z" /></svg>
        </button>
      </div>

      <div v-if="step" class="card" data-testid="lvp-needs" :data-level="step.level" :data-state="state">
        <div class="row between"><LevelBadge :lv="step.level" :color="step.color" />
          <small class="st" :class="state">{{ t('lv.st_' + state) }}</small></div>
        <p class="note">{{ needs.length ? t(ladder.window === 'rolling' ? 'lv.need_title' : 'lv.need_title_total', { lv: step.level }) : t('lv.need_none') }}</p>
        <div v-for="n in needs" :key="n.key" class="need" :class="{ ok: n.ok }" :data-need="n.key" :data-ok="n.ok">
          <i><svg v-if="n.ok" viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"><path d="m5 12.500 4.500 4.500L19 7.500" /></svg>
            <svg v-else viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="3" stroke-linecap="round"><path d="M7 7l10 10M17 7 7 17" /></svg></i>
          <span>{{ n.text }}</span><small>{{ t('lv.you', { n: n.have }) }}</small>
        </div>
        <div v-if="step.confirm" class="need" data-need="confirm"><i class="dot"></i><span>{{ t('lv.c.confirm') }}</span></div>
      </div>

      <div v-if="step" class="card" data-testid="lvp-perks">
        <h2>{{ t('lv.perks_of', { lv: step.level }) }}</h2>
        <div v-for="p in perks" :key="p.key" class="perk" :data-perk="p.key" :data-new="p.fresh || null">
          <span class="ic"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path :d="p.icon" /></svg></span>
          <p><b>{{ p.title }} <em v-if="p.fresh">{{ t('lv.new') }}</em></b><small>{{ p.sub }}</small></p>
        </div>
      </div>
    </template>
  </MePage>
</template>

<style scoped>
.steps { display: flex; gap: 4px; padding: 8px !important; overflow-x: auto; scrollbar-width: none; }
.steps::-webkit-scrollbar { display: none; }
.steps button { flex: 1 0 44px; display: grid; gap: 3px; justify-items: center; align-content: center; min-height: 50px; padding: 4px 2px; border: 1.500px solid transparent; border-radius: 10px; background: none; cursor: pointer; color: #b9a793; }
.steps b { font-size: 14px; font-weight: 700; }
.steps small { font-size: 11px; line-height: 12px; color: #b0700e; }
.steps button.done { color: #7c9a86; }
.steps button.mine { border-color: #e0b352; }
.steps button.on { background: var(--red); border-color: var(--red); color: #fff; }
.steps button.on small { color: #fff; }
.row.between { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.st { color: var(--muted); font-size: 12px; }
.st.mine { color: #b0700e; font-weight: 600; }
.st.reached { color: #1f6b45; }
.card .note { margin: 8px 0 2px; }
.need { display: flex; align-items: center; gap: 8px; padding: 8px 0; border-top: 1px solid var(--line); font-size: 14px; }
.need:first-of-type { border-top: 0; }
.need i { flex: none; width: 18px; height: 18px; border-radius: 50%; display: grid; place-items: center; background: #fbe3df; color: #c0392b; }
.need.ok i { background: #dff1e6; color: #1f6b45; }
.need i.dot { background: #f3e7d3; }
.need span { flex: 1; min-width: 0; }
.need small { color: var(--muted); font-size: 12px; white-space: nowrap; }
.perk { display: flex; align-items: center; gap: 10px; padding: 10px 0; border-top: 1px solid var(--line); }
.perk:first-of-type { border-top: 0; }
.perk .ic { flex: none; width: 36px; height: 36px; border-radius: 10px; display: grid; place-items: center; background: #fbeee0; color: var(--red); }
.perk p { margin: 0; display: grid; gap: 1px; min-width: 0; }
.perk b { font-size: 14px; font-weight: 600; }
.perk em { font-style: normal; font-size: 10px; font-weight: 700; color: #fff; background: #d79a2c; border-radius: 4px; padding: 0 4px; vertical-align: 1px; }
.perk small { font-size: 12px; color: var(--muted); line-height: 1.45; }
</style>
