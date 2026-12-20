<script setup lang="ts">
// "Open a store" under "My" (docs/MERCHANT_SIGNUP_DESIGN.md §5.1): no form to
// wait on any more, but the sign-up itself, with the number the customer
// signed in with. A number that already has a store goes to the back office.
// Applications sent before the change are still listed with their replies.
import '../signup/signupStrings'
import { onMounted, reactive, ref, watch } from 'vue'
import { get } from '../../api'
import { t } from '../../i18n'
import MeIntro from './MeIntro.vue'
import MePage from './MePage.vue'
import { prettyPhone } from '../../dial'
import { dateTime, me, myApplications, type Application } from './me'

const list = ref<Application[]>([])
const mine = reactive({ loaded: false, phone: '', has: false })
watch(() => me.profile?.id, async id => { if (id) list.value = await myApplications().catch(() => []) }, { immediate: true })
onMounted(async () => {
  const r = await get<{ verified: boolean; phone?: string; has_account?: boolean }>('/signup/me').catch(() => null)
  if (r?.verified && r.phone) Object.assign(mine, { phone: r.phone, has: !!r.has_account })
  mine.loaded = true
})
</script>

<template>
  <MePage :title="t('ma.title')" layout="split">
    <MeIntro :title="t('mi.apply')" :sub="t('mi.apply_sub')" :icon="'M5 10.5V19h14v-8.5M3.5 7 5 4h14l1.5 3v1a2.2 2.2 0 0 1-4.25.8 2.2 2.2 0 0 1-4.25 0 2.2 2.2 0 0 1-4.25 0A2.2 2.2 0 0 1 3.5 8zM9.5 19v-4.5h5V19'" />
    <div class="card main stack" data-testid="apply-open">
      <h3 class="ma-h">{{ t('su.me_title') }}</h3>
      <p class="ma-p">{{ t('su.me_intro') }}</p>
      <template v-if="mine.has">
        <div class="banner info" data-testid="apply-has">{{ t('su.me_has') }}</div>
        <RouterLink class="btn primary block big" to="/login" data-testid="apply-office">{{ t('su.me_office') }}</RouterLink>
      </template>
      <template v-else>
        <div v-if="mine.phone" class="small muted" data-testid="apply-phone">{{ t('su.me_phone', { phone: prettyPhone(mine.phone) }) }}</div>
        <RouterLink class="btn primary block big" :to="{ path: '/signup', query: { from: 'me' } }" data-testid="apply-go">{{ t('su.me_go') }}</RouterLink>
      </template>
    </div>
    <div v-if="list.length" class="side">
      <h3 class="me-sec">{{ t('su.me_old') }}</h3>
      <div v-for="a in list" :key="a.id" class="card stack" data-testid="application" :data-status="a.status">
        <div class="row between"><b>{{ a.store_name }}</b>
          <span class="tag" :class="{ ok: a.status === 'approved', bad: a.status === 'rejected', warn: a.status === 'pending' }">{{ t('ma.s_' + a.status) }}</span></div>
        <div class="small muted">{{ a.contact_name }} · {{ prettyPhone(a.phone) }}<template v-if="a.place_name || a.city"> · {{ a.place_name || a.city }}</template> · {{ dateTime(a.created_at) }}</div>
        <div v-if="a.reply" class="reply"><b>{{ t('ma.reply') }}</b>：{{ a.reply }}</div>
      </div>
    </div>
  </MePage>
</template>

<style scoped>
.ma-h { margin: 0; font-size: 16px; }
.ma-p { margin: 0; font-size: 14px; color: var(--muted); line-height: 1.6; }
.reply { background: var(--bg); border-radius: 10px; padding: 8px 10px; font-size: 13px; white-space: pre-wrap; }
</style>
