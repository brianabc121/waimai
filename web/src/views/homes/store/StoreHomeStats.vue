<script setup lang="ts">
// 房源 → 数据, /merchant/homes/stats (docs/HOMES_DESIGN.md §11, FY57): the
// last 7 or 30 days, views, saves, chats and numbers looked at, by who handles
// the homes and by home. Only the store sees them; everything is free, and no
// home is put first for money (Q17).
import { onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../../../i18n'
import { latest } from '../../../retry'
import { session } from '../../../session'
import { storeHomeStats, storeHomesError, type StoreHouseStats } from '../../../storeHomes'
import StoreFrame from './StoreFrame.vue'

const bid = session.branchId!
const route = useRoute(), router = useRouter()
const days = ref(route.query.days === '7' ? 7 : 30)
const st = ref<StoreHouseStats | null>(null), error = ref('')
const KEYS = ['views', 'favs', 'chats', 'reveals'] as const
const turn = latest()
async function load() {
  const mine = turn.next()
  error.value = ''
  try { const r = await storeHomeStats(bid, days.value); if (mine()) st.value = r } catch (e) { if (mine()) error.value = storeHomesError(e) }
}
// one that ended is only read here: the server takes no change of it
const open = (h: { status: string; phase: string }) => (h.status === 'published' || h.status === 'pending') && (h.phase === 'open' || h.phase === 'talking')
onMounted(load)
watch(days, d => { void router.replace({ query: d === 30 ? {} : { days: String(d) } }); void load() })
</script>

<template>
  <StoreFrame :title="t('fy.sm.stats_h', { n: days })" back="/merchant/homes">
    <template #right>
      <span class="ox-views"><button v-for="d in [7, 30]" :key="d" type="button" :class="{ on: days === d }" :data-days="d" data-testid="store-stats-days" @click="days = d">{{ t('fy.sm.st.d' + d) }}</button></span>
    </template>
    <p class="ox-tip">{{ t('fy.sm.stats_hint') }}</p>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="!st && !error" class="muted">{{ t('loading') }}</div>
    <template v-if="st">
      <div class="ox-stats" data-testid="store-stats-total">
        <div v-for="k in KEYS" :key="k" class="ox-stat"><span class="l">{{ t('fy.sm.st.' + k) }}</span><b class="v" :data-k="k">{{ st.total[k] }}</b></div>
      </div>
      <section class="ox-panel">
        <div class="ox-panel-h"><b class="ox-strong">{{ t('fy.sm.st.by_agent') }}</b></div>
        <div v-if="!st.by_agent.length" class="ox-empty">{{ t('fy.sm.st.none') }}</div>
        <div v-else class="ox-scroll"><table class="data">
          <thead><tr><th>{{ t('fy.sm.col.agent') }}</th><th class="num">{{ t('fy.sm.st.homes') }}</th><th v-for="k in KEYS" :key="k" class="num">{{ t('fy.sm.st.' + k) }}</th></tr></thead>
          <tbody><tr v-for="a in st.by_agent" :key="a.id" data-testid="store-stats-agent" :data-id="a.id">
            <td>{{ a.name || '—' }}</td><td class="num">{{ a.homes }}</td><td v-for="k in KEYS" :key="k" class="num">{{ a[k] }}</td></tr></tbody>
        </table></div>
      </section>
      <section class="ox-panel">
        <div class="ox-panel-h"><b class="ox-strong">{{ t('fy.sm.st.by_home') }}</b></div>
        <div v-if="!st.by_home.length" class="ox-empty">{{ t('fy.sm.st.none') }}</div>
        <div v-else class="ox-scroll"><table class="data">
          <thead><tr><th>{{ t('fy.sm.col.home') }}</th><th>{{ t('fy.sm.col.agent') }}</th><th v-for="k in KEYS" :key="k" class="num">{{ t('fy.sm.st.' + k) }}</th></tr></thead>
          <tbody><tr v-for="h in st.by_home" :key="h.code" data-testid="store-stats-home" :data-code="h.code">
            <td><router-link v-if="open(h)" :to="`/merchant/homes/${h.code}/edit`">{{ h.title }}</router-link><template v-else>{{ h.title }}</template></td><td>{{ h.agent || '—' }}</td>
            <td v-for="k in KEYS" :key="k" class="num">{{ h[k] }}</td></tr></tbody>
        </table></div>
      </section>
    </template>
  </StoreFrame>
</template>
