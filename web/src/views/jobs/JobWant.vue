<script setup lang="ts">
// "你在找" over the jobs (docs/JOBS_RESEARCH_DESIGN.md §3): what one's job
// card asks for, with the way to change it, and 有新的告诉我: new jobs that
// match all of it are told in one's messages (internal/app/hire_alerts.go).
// Without a card, the hint to fill one in.
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { catName, jobError, kindName, langName, partsText, setJobAlerts, weekText, type SeekerCard } from '../../jobs'

const props = defineProps<{ card: SeekerCard | null; plaza?: number }>()
const emit = defineEmits<{ say: [words: string]; city: [] }>()
const router = useRouter()
const busy = ref(false)
const sep = computed(() => t('jb.sc.sep'))
const wants = computed(() => props.card?.wants.map(catName).join(sep.value) || t('jb.want_none'))
const line = computed(() => {
  const c = props.card
  return c ? [c.kinds.map(k => k === 'gig' ? t('jb.gig_short') : kindName(k)).join(sep.value), weekText(c.days), partsText(c.parts), c.langs.map(l => langName(l.code)).join(sep.value)].filter(Boolean).join(' · ') : ''
})
async function edit() {
  const to = '/me/jobs/card'
  void router.push(await loadCustomer() ? to : loginRoute(to))
}
async function alerts() {
  const c = props.card
  if (!c || busy.value) return
  if (!c.alerts && !props.plaza) { emit('city'); return }
  busy.value = true
  try {
    c.alerts = await setJobAlerts(!c.alerts, props.plaza ?? 0)
    emit('say', t(c.alerts ? 'jb.alert_on' : 'jb.alert_off'))
  } catch (e) { emit('say', jobError(e)) }
  busy.value = false
}
</script>

<template>
  <section v-if="card" class="jw" data-testid="jobs-want">
    <div class="w1">
      <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="3" y="5" width="18" height="14" rx="2" /><circle cx="9" cy="11" r="2.2" /><path d="M5.8 16.2c.7-1.6 1.8-2.4 3.2-2.4s2.5.8 3.2 2.4M14.5 10h4M14.5 13.5h3" /></svg>
      <b :title="wants">{{ t('jb.want', { what: wants }) }}</b>
      <button type="button" class="ed" data-testid="jobs-want-edit" @click="edit">{{ t('jb.edit_card') }}</button>
    </div>
    <div class="w2">
      <span class="ln" :title="line">{{ line }}</span>
      <button type="button" class="sw" role="switch" :aria-checked="!!card.alerts" :disabled="busy" data-testid="jobs-alerts" data-help="jobs-alerts" @click="alerts">{{ t('jb.alert') }}<i :class="{ on: card.alerts }"></i></button>
    </div>
  </section>
  <button v-else type="button" class="jw tip" data-testid="jobs-card-tip" @click="edit">
    <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="3" y="5" width="18" height="14" rx="2" /><circle cx="9" cy="11" r="2.2" /><path d="M5.8 16.2c.7-1.6 1.8-2.4 3.2-2.4s2.5.8 3.2 2.4M14.5 10h4M14.5 13.5h3" /></svg>
    <span>{{ t('jb.card_fit') }}</span><b>{{ t('jb.card_go') }} ›</b>
  </button>
</template>

<style scoped>
.jw { display: grid; grid-template-columns: minmax(0, 1fr); gap: 3px; padding: 9px 13px; border: 1px solid #efd9a4; border-radius: 14px; background: linear-gradient(90deg, #fdeec4, #fbf3dd); color: var(--ink); }
.w1, .w2 { display: flex; align-items: center; gap: 7px; min-width: 0; }
.jw svg { flex: none; }
.w1 b { flex: 1; min-width: 0; font-size: 15px; line-height: 1.4; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ed { flex: none; min-height: 0; padding: 2px 4px; border: 0; background: none; color: var(--red); font: inherit; font-size: 13px; font-weight: 600; cursor: pointer; }
.w2 { font-size: 13px; color: #7a5f3c; }
.ln { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.sw { flex: none; display: flex; align-items: center; gap: 6px; max-width: 65%; min-height: 24px; padding: 0; border: 0; background: none; color: #5b4636; font: inherit; font-size: 13px; text-align: end; cursor: pointer; }
.sw i { flex: none; position: relative; width: 34px; height: 20px; border-radius: 10px; background: #d3c2a8; transition: background .15s; }
.sw i::after { content: ""; position: absolute; top: 2px; inset-inline-start: 2px; width: 16px; height: 16px; border-radius: 50%; background: #fff; transition: inset-inline-start .15s; }
.sw i.on { background: #1f7a4a; }
.sw i.on::after { inset-inline-start: 16px; }
.jw button:focus-visible { outline: 2px solid var(--red); outline-offset: 2px; }
.tip { display: flex; align-items: center; gap: 10px; width: 100%; min-height: 0; padding: 11px 13px; font: inherit; font-size: 14px; text-align: start; color: #6b4a1f; cursor: pointer; }
.tip svg { color: var(--red); }
.tip span { flex: 1; min-width: 0; line-height: 1.4; }
.tip b { flex: none; color: var(--red); font-weight: 600; }
</style>
