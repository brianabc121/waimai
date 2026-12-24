<script setup lang="ts">
// The card that cheers a level a customer went up to (docs/USER_LEVEL_DESIGN.md
// §9.3, DJ36): once, the next time they open a page of their own after the
// day's run. Going down is told in a message only.
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { t } from '../i18n'
import { ownSite } from '../site'
import { me } from '../views/me/me'
import LevelBadge from './LevelBadge.vue'
import { levelSeen, lvCouponText, lvNum, myLevel, perkLines, type MyLevel } from './level'

const router = useRouter()
const lv = ref<MyLevel | null>(null)
// the level is the platform's: a store's own page says nothing of it
const due = computed(() => !ownSite() && (me.profile?.lv_cheer ?? 0) > 0)
watch(due, async on => {
  if (!on || lv.value) return
  try {
    const v = await myLevel(true)
    if (v.on && v.cheer > 0) lv.value = v
  } catch { /* the next page asks again */ }
}, { immediate: true })
const perks = computed(() => lv.value ? perkLines(lv.value.level, lv.value.perks).filter(p => p.key !== 'badge') : [])
// the upgrade coupon that came with the level (DJ35), where their country gives one
const gift = computed(() => lv.value?.gift && lv.value.currency ? lvCouponText(lv.value.gift, lv.value.currency) : '')
function close(see: boolean) {
  lv.value = null
  if (me.profile) me.profile.lv_cheer = 0
  void levelSeen().catch(() => {})
  if (see) void router.push('/me/level')
}
</script>

<template>
  <div v-if="lv" class="lvcheer" data-testid="lv-cheer" :data-lv="lv.level" @click.self="close(false)">
    <div class="box" role="dialog" aria-modal="true">
      <div class="top">
        <span class="crown"><svg viewBox="0 0 24 24" width="34" height="34" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M4.500 8.500 8 12l4-6 4 6 3.500-3.500-1.500 9h-12zM6 20.500h12" /></svg></span>
        <p class="hi">{{ t('lv.cheer') }} <LevelBadge :lv="lv.level" :color="lv.color" big /></p>
        <p class="sub">{{ lv.next ? t('lv.cheer_sub', { n: lvNum(lv.growth), lv: lv.next.level, min: lvNum(lv.next.min) }) : t('lv.cheer_top', { n: lvNum(lv.growth) }) }}</p>
      </div>
      <div class="rest">
        <template v-if="perks.length">
          <small>{{ t('lv.cheer_perks') }}</small>
          <p class="chips"><span v-for="p in perks" :key="p.key">{{ p.title }}</span></p>
        </template>
        <p v-if="gift" class="gift" data-testid="lv-cheer-gift"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M3.500 6.500h17v3a2.500 2.500 0 0 0 0 5v3h-17v-3a2.500 2.500 0 0 0 0-5zM9.500 7v10" /></svg>
          <span>{{ t('lv.cheer_gift', { coupon: gift }) }}</span></p>
        <div class="acts">
          <button type="button" class="btn" data-testid="lv-cheer-ok" @click="close(false)">{{ t('lv.cheer_ok') }}</button>
          <button type="button" class="btn primary" data-testid="lv-cheer-see" @click="close(true)">{{ t('lv.cheer_see') }}</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.lvcheer { position: fixed; inset: 0; z-index: 120; background: rgba(40, 22, 12, .55); display: grid; place-items: center; padding: 24px; }
.box { width: min(360px, 100%); border-radius: 18px; overflow: hidden; background: var(--paper, #fffaf1); box-shadow: 0 18px 48px rgba(40, 15, 5, .35); }
.top { padding: 22px 18px 20px; text-align: center; color: #fff; display: grid; gap: 8px; justify-items: center;
  background: var(--motif) 0 0 / 56px 56px, linear-gradient(180deg, var(--red-deep, #8f2318) 0%, #b23a2a 100%); }
.crown { width: 64px; height: 64px; border-radius: 50%; display: grid; place-items: center; color: #8a4a08; background: radial-gradient(circle at 35% 30%, #ffe9b0, #e6ae45); box-shadow: 0 0 0 4px rgba(255, 230, 170, .35); }
.hi { margin: 4px 0 0; font-size: 20px; font-weight: 600; display: flex; align-items: center; gap: 8px; flex-wrap: wrap; justify-content: center; }
.sub { margin: 0; font-size: 12px; opacity: .9; }
.rest { padding: 14px 16px 16px; display: grid; gap: 8px; }
.rest small { color: var(--muted); font-size: 12px; }
.chips { margin: 0; display: flex; flex-wrap: wrap; gap: 6px; }
.chips span { background: #fbeed3; color: #9a5b0c; border-radius: 999px; padding: 3px 10px; font-size: 12px; font-weight: 500; }
.gift { margin: 2px 0 0; display: flex; gap: 8px; align-items: center; padding: 8px 10px; border-radius: 10px; background: #fdf0ee; color: var(--red, #a62b1f); font-size: 13px; font-weight: 500; }
.gift svg { flex: none; }
.acts { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; margin-top: 6px; }
.acts .btn { border-radius: 999px; min-height: 42px; font-weight: 600; border: 1px solid var(--red, #a62b1f); background: #fff; color: var(--red, #a62b1f); }
.acts .btn.primary { background: var(--red, #a62b1f); color: #fff; }
</style>
