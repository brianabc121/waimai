<script setup lang="ts">
// "我的等级 → 等级说明" (docs/USER_LEVEL_DESIGN.md §9.2, 效果图 03): how
// levels work, only roughly (DJ41, brian 2026-12-24). It names the kinds of
// things that make one grow, when the numbers are updated, how one goes up
// and down, and what does not count. No worth of anything, no limits: with
// them one could work out what to game.
import { computed, onMounted, ref } from 'vue'
import { ApiError } from '../../api'
import { t } from '../../i18n'
import { LV_WAYS, levelLadder, type LvLadder } from '../../level/level'
import MePage from './MePage.vue'

const ladder = ref<LvLadder | null>(null)
const error = ref('')
async function load() {
  error.value = ''
  try { ladder.value = await levelLadder() } catch (e) { error.value = e instanceof ApiError ? e.message : t('lv.load_failed') }
}
onMounted(load)
const rolling = computed(() => ladder.value?.window === 'rolling')
const ways = computed(() => (ladder.value?.ways ?? []).filter(w => w in LV_WAYS))
</script>

<template>
  <MePage :title="t('lv.rules')" back="/me/level" layout="narrow">
    <div v-if="error" class="banner bad" data-testid="lvr-error">{{ error }} <button type="button" class="btn small" @click="load">{{ t('retry') }}</button></div>
    <div v-else-if="!ladder" class="muted">{{ t('loading') }}</div>
    <div v-else-if="!ladder.on" class="empty" data-testid="lv-off">{{ t('lv.off') }}</div>
    <template v-else>
      <div class="card" data-testid="lvr-from">
        <h2>{{ t('lv.r.from') }}</h2>
        <p>{{ t(rolling ? 'lv.r.from_p' : 'lv.r.from_p_total') }}</p>
        <div v-for="w in ways" :key="w" class="way" :data-way="w">
          <span class="ic"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path :d="LV_WAYS[w].icon" /></svg></span>
          <p><b>{{ t('lv.w.' + w) }}</b><small>{{ t('lv.w.' + w + '_sub') }}</small></p>
        </div>
        <p class="note">{{ t('lv.r.from_note') }}</p>
      </div>
      <div class="card" data-testid="lvr-when">
        <h2>{{ t('lv.r.when') }}</h2>
        <p>{{ t('lv.r.when_daily') }}</p>
        <p>{{ t('lv.r.when_up') }}</p>
        <p v-if="rolling" data-testid="lvr-review">{{ t('lv.r.when_review', { n: ladder.max_down, days: ladder.hold_days }) }}<template v-if="ladder.notice"> {{ t('lv.r.when_notice') }}</template></p>
        <p v-else data-testid="lvr-never">{{ t('lv.r.never_down') }}</p>
        <router-link to="/me/level/perks" class="me-go" data-testid="lvr-perks">{{ t('lv.all_perks') }} ›</router-link>
      </div>
      <div class="card" data-testid="lvr-not">
        <h2>{{ t('lv.r.not') }}</h2>
        <p>{{ t('lv.r.not_p') }}</p>
      </div>
    </template>
  </MePage>
</template>

<style scoped>
.card { display: grid; gap: 6px; }
.card p { margin: 0; line-height: 1.65; font-size: 13.500px; }
.way { display: flex; align-items: center; gap: 10px; padding: 8px 0; border-top: 1px solid var(--line); }
.way:first-of-type { border-top: 0; }
.way .ic { flex: none; width: 32px; height: 32px; border-radius: 9px; display: grid; place-items: center; background: #fbeee0; color: var(--red); }
.way p { display: grid; gap: 1px; }
.way b { font-size: 14px; font-weight: 600; }
.way small { font-size: 12px; color: var(--muted); }
</style>
