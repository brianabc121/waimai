<script setup lang="ts">
// "我的求职" (docs/SECONDHAND_JOBS_DESIGN.md §5.3, §7.4): the job card on
// top, then every application with its job, store, status and last words.
import { onMounted, ref } from 'vue'
import { t } from '../../i18n'
import { brandName, catName, dayAgo, jobError, myApplications, mySeekerCard, payText, statusName, type MyApplication, type SeekerCard } from '../../jobs'
import MePage from '../me/MePage.vue'
import { dealLast } from '../../market'

const apps = ref<MyApplication[] | null>(null)
const card = ref<SeekerCard | null | undefined>(undefined)
const error = ref('')
onMounted(async () => {
  try {
    const [a, c] = await Promise.all([myApplications(), mySeekerCard()])
    apps.value = a.applications; card.value = c.card
  } catch (e) { error.value = jobError(e) }
})
const tone = (s: string) => s === 'hired' ? 'ok' : s === 'interview' ? 'warn' : s === 'rejected' || s === 'withdrawn' || s === 'closed' ? 'off' : 'info'
</script>

<template>
  <MePage :title="t('jb.mine')" back="/me">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <router-link to="/me/jobs/card" class="card mycard" data-testid="my-card">
      <span class="ic">🪪</span>
      <span class="grow">
        <b>{{ t('jb.card') }}</b>
        <small v-if="card">{{ card.name }}<template v-if="card.wants.length"> · {{ card.wants.map(catName).join('、') }}</template></small>
        <small v-else-if="card === null" class="muted">{{ t('jb.card_none') }} · {{ t('jb.card_prompt_sub') }}</small>
      </span>
      <span class="go">{{ card ? t('jb.edit_card') : t('jb.card_go') }} ›</span>
    </router-link>
    <h2 class="me-sec">{{ t('jb.my_apps') }}</h2>
    <div v-if="!apps" class="muted">{{ t('loading') }}</div>
    <div v-else-if="!apps.length" class="card empty" data-testid="my-apps-none">
      <p>{{ t('jb.no_apps') }}</p><router-link to="/jobs" class="btn small">{{ t('jb.go_jobs') }}</router-link></div>
    <router-link v-for="a in apps" :key="a.id" :to="`/me/jobs/${a.id}`" class="card app" data-testid="my-app" :data-status="a.status">
      <div class="row between"><b class="ttl">{{ a.job.title }}</b><span class="st" :class="tone(a.status)">{{ statusName(a.status) }}</span></div>
      <div class="row between small"><span class="muted">{{ brandName(a.job.store.brand) }}</span><span class="pay">{{ payText(a.job) }}</span></div>
      <div class="row between small"><span class="last">{{ dealLast(a.last_text || '') }}</span>
        <span class="muted">{{ dayAgo(a.last_at) }}<i v-if="a.unread" class="num" data-testid="my-app-unread">{{ a.unread }}</i></span></div>
    </router-link>
  </MePage>
</template>

<style scoped>
.mycard { display: flex; align-items: center; gap: 12px; color: var(--ink); text-decoration: none; }
.mycard .ic { font-size: 26px; }
.mycard b { display: block; font-size: 15px; }
.mycard small { display: block; font-size: 12px; margin-top: 2px; }
.grow { flex: 1; min-width: 0; }
.go { color: var(--red, #9b1c1c); font-size: 13px; flex: none; }
.empty { text-align: center; color: var(--muted); }
.app { display: grid; gap: 6px; color: var(--ink); text-decoration: none; }
.row { display: flex; align-items: center; gap: 8px; }
.between { justify-content: space-between; }
.ttl { font-size: 15px; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pay { color: var(--red, #9b1c1c); font-weight: 700; }
.last { color: var(--muted); min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.st { flex: none; font-size: 12px; padding: 1px 8px; border-radius: 999px; }
.st.info { background: #eef2fb; color: #3a5aa8; }
.st.warn { background: #fff1d9; color: #9a5b00; }
.st.ok { background: #e3f3ea; color: #23784b; }
.st.off { background: #f1ece6; color: #8a7a6a; }
.num { display: inline-grid; place-items: center; min-width: 16px; height: 16px; padding: 0 4px; margin-inline-start: 6px; border-radius: 8px; background: var(--red, #9b1c1c); color: #fff; font-style: normal; font-size: 11px; }
</style>
