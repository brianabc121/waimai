<script setup lang="ts">
// "我的 → 我的等级" (docs/USER_LEVEL_DESIGN.md §9.2, 效果图 02): the level,
// the growth all together, how far the next level is and what it also asks
// for, whether the level is safe at the review to come, the perks of the
// level, and the kinds of things that make one grow. Only roughly (DJ41,
// brian 2026-12-24): nothing here says what a thing is worth, and the
// numbers move once a day.
import { computed, onMounted, ref } from 'vue'
import { ApiError } from '../../api'
import { t } from '../../i18n'
import LevelBadge from '../../level/LevelBadge.vue'
import { LV_WAYS, lvDay, lvNum, lvWhen, myLevel, perkLines, type MyLevel } from '../../level/level'
import MePage from './MePage.vue'

const lv = ref<MyLevel | null>(null)
const error = ref('')
async function load() {
  error.value = ''
  try { lv.value = await myLevel() } catch (e) { error.value = e instanceof ApiError ? e.message : t('lv.load_failed') }
}
onMounted(load)

// the bar runs from the level's own threshold to the next one's
const part = computed(() => {
  const v = lv.value
  if (!v?.next) return 100
  const span = v.next.min - v.min
  return span > 0 ? Math.round(Math.min(Math.max((v.growth - v.min) / span, 0), 1) * 100) : 0
})
const perks = computed(() => lv.value ? perkLines(lv.value.level, lv.value.perks, { month: lv.value.month, currency: lv.value.currency }) : [])
const ways = computed(() => (lv.value?.ways ?? []).filter(w => w in LV_WAYS))
// what the next level asks for besides growth
const more = computed(() => {
  const n = lv.value?.next
  if (!n) return []
  const out: string[] = []
  if (n.orders > 0) out.push(t('lv.need_orders', { n: n.orders }))
  if (n.reviews > 0) out.push(t('lv.need_reviews', { n: n.reviews }))
  return out
})
// one line about the level at the review to come
const keep = computed(() => {
  const v = lv.value
  if (!v) return null
  if (v.frozen) return { bad: true, text: v.frozen_until ? t('lv.frozen', { day: lvDay(v.frozen_until) }) : t('lv.frozen_forever'), more: [] as string[] }
  const k = v.keep
  if (!k) return null
  if (k.safe) return { bad: false, text: t('lv.keep_safe', { day: lvDay(k.review_at) }), more: [] as string[] }
  const cond: string[] = []
  if (k.orders > 0) cond.push(t('lv.need_orders', { n: k.orders }))
  if (k.reviews > 0) cond.push(t('lv.need_reviews', { n: k.reviews }))
  const text = !k.down_at ? t('lv.keep_low', { lv: v.level, n: lvNum(k.gap) })
    : k.gap > 0 ? t('lv.keep_risk', { day: lvDay(k.down_at), to: k.down_to, n: lvNum(k.gap), lv: v.level })
    : t('lv.keep_risk_cond', { day: lvDay(k.down_at), to: k.down_to })
  return { bad: true, text, more: cond }
})
</script>

<template>
  <MePage :title="t('me.level')" layout="narrow">
    <template #right><router-link to="/me/level/rules" class="btn link" data-testid="lv-rules-top">{{ t('lv.rules_short') }}</router-link></template>
    <div v-if="error" class="banner bad" data-testid="lv-error">{{ error }} <button type="button" class="btn small" @click="load">{{ t('retry') }}</button></div>
    <div v-else-if="!lv" class="muted">{{ t('loading') }}</div>
    <div v-else-if="!lv.on" class="empty" data-testid="lv-off">{{ t('lv.off') }}</div>
    <template v-else>
      <div class="lv-top">
        <div class="lvcard" data-testid="lv-card" :data-level="lv.level" :data-growth="lv.growth">
          <div class="head">
            <LevelBadge :lv="lv.level" :color="lv.color" big />
            <p class="of"><b>{{ t('lv.of', { n: lv.levels }) }}</b><span>{{ t(lv.window === 'rolling' ? 'lv.window' : 'lv.window_total') }}</span></p>
            <p class="num"><b data-testid="lv-growth">{{ lvNum(lv.growth) }}</b><span>{{ t('lv.growth_label') }}</span></p>
          </div>
          <div class="bar" role="progressbar" :aria-valuenow="part" aria-valuemin="0" aria-valuemax="100"><i :style="{ width: part + '%' }"></i></div>
          <div v-if="lv.next" class="ends"><span>Lv{{ lv.level }} · {{ lvNum(lv.min) }}</span><span>Lv{{ lv.next.level }} · {{ lvNum(lv.next.min) }}</span></div>
          <router-link v-if="lv.top_wait && lv.next" to="/me/level/perks" class="gap" data-testid="lv-gap">{{ t('lv.top_wait', { lv: lv.next.level }) }}</router-link>
          <router-link v-else-if="lv.next" to="/me/level/perks" class="gap" data-testid="lv-gap" :data-gap="lv.next.gap">
            <span>{{ lv.next.gap > 0 ? t('lv.gap', { n: lvNum(lv.next.gap), lv: lv.next.level }) : t('lv.gap_met', { lv: lv.next.level }) }}</span>
            <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="m9 5 7 7-7 7" /></svg>
          </router-link>
          <p v-else class="gap" data-testid="lv-gap">{{ t('lv.top') }}</p>
          <p v-for="m in more" :key="m" class="also" data-testid="lv-also">{{ m }}</p>
          <p v-if="lv.next?.confirm && !lv.top_wait" class="also">{{ t('lv.need_confirm') }}</p>
          <p class="foot" data-testid="lv-updated">
            <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><circle cx="12" cy="12" r="8.500" /><path d="M12 7.500V12l3 2" /></svg>
            {{ t('lv.daily') }} · {{ lv.updated_at ? t('lv.updated', { when: lvWhen(lv.updated_at) }) : t('lv.not_yet', { when: lvWhen(lv.next_run) }) }}
          </p>
        </div>
      </div>

      <div v-if="keep || lv.expiring > 0" class="state" :class="{ bad: keep?.bad }" data-testid="lv-keep" :data-safe="keep ? !keep.bad : null">
        <svg v-if="keep && !keep.bad" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="m5 12.500 4.500 4.500L19 7.500" /></svg>
        <svg v-else viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="8.500" /><path d="M12 7.500v5M12 16h.01" /></svg>
        <p>
          <span v-if="keep">{{ keep.text }}</span>
          <span v-for="m in keep?.more ?? []" :key="m">{{ m }}</span>
          <span v-if="lv.expiring > 0 && lv.keep" data-testid="lv-expiring">{{ t('lv.expiring', { day: lvDay(lv.keep.review_at), n: lvNum(lv.expiring) }) }}</span>
        </p>
      </div>

      <div class="card" data-testid="lv-perks">
        <div class="row between"><h2>{{ t('lv.my_perks') }}</h2>
          <router-link to="/me/level/perks" class="morelink" data-testid="lv-all-perks">{{ t('lv.all_perks') }}
            <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="m9 5 7 7-7 7" /></svg></router-link></div>
        <div class="perks">
          <div v-for="p in perks" :key="p.key" class="perk" :data-perk="p.key">
            <span class="ic"><svg viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path :d="p.icon" /></svg></span>
            <small>{{ p.title }}</small>
          </div>
        </div>
      </div>

      <div class="card" data-testid="lv-how">
        <div class="row between"><h2>{{ t('lv.how') }}</h2><small class="muted">{{ t('lv.daily') }}</small></div>
        <div class="ways">
          <div v-for="w in ways" :key="w" class="way" :data-way="w">
            <span class="ic"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path :d="LV_WAYS[w].icon" /></svg></span>
            <p><b>{{ t('lv.w.' + w) }}</b><small>{{ t('lv.w.' + w + '_sub') }}</small></p>
            <router-link :to="LV_WAYS[w].to" class="pill red" :data-testid="'lv-go-' + w">{{ t('lv.w.' + w + '_go') }}</router-link>
          </div>
        </div>
      </div>
      <p class="hownote" data-testid="lv-how-note">{{ t('lv.how_note') }}</p>
      <router-link to="/me/level/rules" class="ruleslink" data-testid="lv-rules">{{ t('lv.rules') }}
        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="m9 5 7 7-7 7" /></svg></router-link>
    </template>
  </MePage>
</template>

<style scoped>
/* the bar's red runs on under the card and ends in a curve, as on the other pages of "me" (MeIntro) */
.lv-top { margin: -12px -12px 2px; padding: 6px 12px 0; position: relative; }
.lv-top::before { content: ""; position: absolute; inset-inline: 0; top: 0; height: 64px; --motif-y: -52px; background: var(--red-bg); border-radius: 0 0 50% 50% / 0 0 18px 18px; }
.lvcard { position: relative; border-radius: 16px; padding: 16px 16px 12px; color: #4a2a08; display: grid; gap: 8px; overflow: hidden;
  background: radial-gradient(120% 90% at 100% 60%, rgba(255, 255, 255, .28) 0 34%, transparent 35%), linear-gradient(135deg, #f8dc97 0%, #f1c66a 55%, #e6ae45 100%);
  box-shadow: 0 8px 22px rgba(120, 70, 10, .25); }
.head { display: flex; align-items: center; gap: 10px; }
.head p { margin: 0; display: grid; gap: 1px; }
.of b { font-size: 16px; font-weight: 700; }
.of span, .num span { font-size: 12px; opacity: .75; }
.num { margin-inline-start: auto !important; text-align: end; }
.num b { font-size: 26px; font-weight: 700; line-height: 1.1; font-variant-numeric: tabular-nums; }
.bar { height: 8px; border-radius: 999px; background: rgba(120, 70, 10, .2); overflow: hidden; margin-top: 4px; }
.bar i { display: block; height: 100%; border-radius: 999px; background: linear-gradient(90deg, #a62b1f, #c9701c); min-width: 4px; }
.ends { display: flex; justify-content: space-between; font-size: 12px; font-weight: 600; }
.gap { margin: 2px 0 0; display: flex; align-items: center; gap: 2px; font-size: 14px; font-weight: 600; color: #4a2a08; }
.also { margin: 0; font-size: 12px; opacity: .85; }
.foot { margin: 4px 0 0; padding-top: 8px; border-top: 1px solid rgba(120, 70, 10, .18); display: flex; align-items: center; gap: 5px; font-size: 12px; opacity: .8; }
.state { display: flex; gap: 8px; align-items: flex-start; border-radius: 12px; padding: 10px 12px; background: #eaf5ee; color: #1f6b45; font-size: 13px; line-height: 1.55; }
.state.bad { background: #fdf0dc; color: #9a5b0c; }
.state svg { flex: none; margin-top: 1px; }
.state p { margin: 0; display: grid; gap: 2px; }
.row.between { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.morelink, .ruleslink { display: inline-flex; align-items: center; gap: 1px; color: var(--red); font-size: 13px; font-weight: 500; }
.ruleslink { justify-self: center; padding: 6px 0 2px; }
.perks { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 10px 6px; margin-top: 10px; }
.perk { display: grid; gap: 6px; justify-items: center; text-align: center; min-width: 0; }
.perk .ic, .way .ic { display: grid; place-items: center; color: #9a5b0c; background: linear-gradient(160deg, #fdebc4, #f6cf85); }
.perk .ic { width: 46px; height: 46px; border-radius: 14px; }
.perk small { font-size: 12px; line-height: 1.35; color: var(--ink); overflow-wrap: anywhere; }
.ways { display: grid; margin-top: 4px; }
.way { display: flex; align-items: center; gap: 10px; padding: 10px 0; border-top: 1px solid var(--line); }
.way:first-child { border-top: 0; }
.way .ic { width: 36px; height: 36px; border-radius: 10px; flex: none; background: #fbeee0; color: var(--red); }
.way p { margin: 0; flex: 1; min-width: 0; display: grid; gap: 1px; }
.way b { font-size: 14px; font-weight: 600; }
.way small { font-size: 12px; color: var(--muted); line-height: 1.4; }
.way .pill { padding: 5px 14px; font-size: 13px; }
.hownote { margin: 0; padding: 10px 12px; border-radius: 12px; background: rgba(120, 70, 10, .05); color: var(--muted); font-size: 12px; line-height: 1.7; }
@media (min-width: 768px) {
  .lv-top { margin: 0; padding: 0; }
  .lv-top::before { display: none; }
  .perks { grid-template-columns: repeat(5, minmax(0, 1fr)); }
}
@media (max-width: 360px) { .num b { font-size: 22px; } .perks { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
</style>
