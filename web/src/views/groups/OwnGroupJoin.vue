<script setup lang="ts">
// The page of an invitation, /j/<code> (docs/USER_GROUP_DESIGN.md §6.2,
// mockup 02): what the group is before one is in it: its name and picture,
// how many are in it, how old it is, its owner and who invites, and a line
// that it is a customers' group, not a store's or the platform's. One button
// comes in or, where the owner looks at who comes, asks with a line. Nothing
// said in the group is shown. One not signed in signs in and comes back.
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '../../api'
import { loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { joinOwnGroup, OWN_NOTE_MAX, ownError, ownJoinInfo, reportOwnByLink, type OwnJoinInfo } from '../../ownGroups'
import GroupAva from './GroupAva.vue'
import GroupReport from './GroupReport.vue'
import './own.css'

const props = defineProps<{ code: string }>()
const route = useRoute(), router = useRouter()
const info = ref<OwnJoinInfo | null>(null)
const error = ref(''), busy = ref(false), note = ref('')

async function load() {
  error.value = ''
  await loadCustomer()
  try {
    info.value = await ownJoinInfo(props.code)
    document.title = info.value.group?.name || t('ug.tag')
  } catch (e) {
    if (e instanceof ApiError && (e.status === 404 || e.status === 410)) info.value = { code: props.code, state: 'gone', signed_in: false }
    else error.value = ownError(e)
  }
}
// "I pressed join, then went to sign in": kept in this tab for this code and
// a quarter of an hour, never in the address (anyone could print a link that
// joins whoever opens it: the customer group's page, review 21f1e0c F10b-2)
const ASKED = 'own-join-asked'
function askedToJoin(): boolean {
  try {
    const v = JSON.parse(sessionStorage.getItem(ASKED) || 'null') as { code?: string; at?: number } | null
    sessionStorage.removeItem(ASKED)
    return !!v && v.code === props.code && typeof v.at === 'number' && Date.now() - v.at < 15 * 60 * 1000
  } catch { return false }
}
onMounted(async () => {
  const asked = askedToJoin()
  await load()
  // back from signing in: in at once, unless the owner is to be asked (the line is theirs to write)
  if (asked && info.value?.signed_in && info.value.state === 'ok' && !info.value.group?.approval) await join()
})

const g = computed(() => info.value?.group)
// why the button is not there
const blocked = computed(() => {
  const i = info.value
  switch (i?.state) {
    case 'gone': return t('ug.e.LINK_GONE')
    case 'full': return t('ug.e.GROUP_FULL')
    case 'closed': return t('ug.e.GROUPS_CLOSED')
    case 'paused': return t('ug.e.GROUP_PAUSED')
    case 'nojoin': return t('ug.e.GROUP_NO_JOIN')
    case 'banned': return t('ug.e.GROUP_BANNED')
    case 'wait': return t('ug.e.JOIN_WAIT', { n: i.wait_days ?? 1 })
  }
  return ''
})
async function join() {
  const i = info.value
  if (!i || busy.value) return
  if (!i.signed_in) {
    try { sessionStorage.setItem(ASKED, JSON.stringify({ code: props.code, at: Date.now() })) } catch { /* private mode: one more press after signing in */ }
    await router.push(loginRoute(route.fullPath))
    return
  }
  busy.value = true; error.value = ''
  try {
    const r = await joinOwnGroup(props.code, note.value.trim())
    if (r.group_id && !r.pending) await router.replace(`/groups/${r.group_id}`)
    else await load()
  } catch (e) {
    error.value = ownError(e)
    await load()
  } finally { busy.value = false }
}
function goBack() { if (window.history.state?.back) router.back(); else void router.replace('/') }
// "举报这个群" from its link's page, by one not in it (ZQ22): signed in first
const reporting = ref(false), reported = ref(false)
async function report() {
  if (!info.value?.signed_in) { await router.push(loginRoute(route.fullPath)); return }
  reporting.value = true
}
const sendReport = (reason: string, text: string) => reportOwnByLink(props.code, reason, text)
</script>

<template>
  <div class="phone warm ugj" data-testid="own-join" :data-state="info?.state">
    <header class="ugj-top">
      <button class="ugj-back" :aria-label="t('back')" data-testid="ugj-back" @click="goBack"><svg class="rtl-flip" viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
    </header>
    <div v-if="info" class="card ugj-card">
      <template v-if="g">
        <GroupAva :name="g.name" :avatar="g.avatar" :faces="g.faces" :size="76" />
        <h1 data-testid="ugj-name">{{ g.name }}</h1>
        <p class="muted small" data-testid="ugj-line">{{ t('grp.members', { n: g.members }) }} · <span :class="{ 'ugj-fresh': g.fresh }">{{ g.fresh ? t('ug.join_fresh') : t('ug.join_days', { n: g.days }) }}</span></p>
        <dl class="ugj-facts">
          <dt>{{ t('ug.join_inviter') }}</dt><dd data-testid="ugj-inviter">{{ g.inviter || '—' }}</dd>
          <dt>{{ t('ug.owner') }}</dt><dd data-testid="ugj-owner">{{ g.owner }}</dd>
          <template v-if="g.intro"><dt>{{ t('ug.intro') }}</dt><dd>{{ g.intro }}</dd></template>
        </dl>
        <!-- a customers' group, said before coming in; in red while it is a day old (ZQ7) -->
        <p class="ugj-warn" :class="{ red: g.fresh }" data-testid="ugj-warn">{{ g.fresh ? t('ug.join_warn_fresh') + ' ' : '' }}{{ t('ug.join_warn') }}</p>
        <!-- someone reported it this week (ZQ7) -->
        <p v-if="g.reported" class="ugj-warn red" data-testid="ugj-reported">{{ t('ug.join_reported') }}</p>
      </template>
      <div v-if="error" class="banner bad" data-testid="ugj-error">{{ error }}</div>
      <div v-if="blocked" class="banner warn" data-testid="ugj-blocked">{{ blocked }}</div>
      <template v-else-if="info.state === 'member'">
        <router-link class="btn primary block ugj-go" :to="`/groups/${info.group_id}`" data-testid="ugj-open">{{ t('grp.open') }}</router-link>
      </template>
      <div v-else-if="info.state === 'pending'" class="banner" data-testid="ugj-pending">{{ t('ug.join_pending') }}</div>
      <template v-else-if="g">
        <label v-if="g.approval && info.signed_in" class="ugj-note"><span>{{ t('ug.join_ask') }} <small class="muted">{{ t('ug.join_ask_h') }}</small></span>
          <textarea v-model="note" rows="2" :maxlength="OWN_NOTE_MAX" :placeholder="t('ug.join_note_ph', { n: OWN_NOTE_MAX })" data-testid="ugj-note"></textarea></label>
        <button class="btn primary block ugj-go" :disabled="busy" data-testid="ugj-join" @click="join">
          {{ !info.signed_in ? t('grp.join_login') : g.approval ? t('ug.join_ask') : t('ug.join') }}</button>
        <p class="small muted">{{ t('ug.join_note') }}</p>
      </template>
      <router-link v-if="blocked" to="/" class="btn block">{{ t('ug.go_home') }}</router-link>
      <div v-if="reported" class="banner ok" data-testid="ugj-report-done">{{ t('grp.report_done') }}</div>
      <button v-else-if="g && info.state !== 'member'" type="button" class="btn link small bad" :title="info.signed_in ? undefined : t('ug.report_login')" data-testid="ugj-report" @click="report">{{ t('grp.report_group_title') }}</button>
    </div>
    <GroupReport v-if="reporting" :title="t('grp.report_group_title')" :send="sendReport" @close="reporting = false" @done="reporting = false; reported = true" />
    <div v-else-if="error" class="banner bad" style="margin:16px">{{ error }}</div>
  </div>
</template>

<style>
.ugj { min-height: 100dvh; }
.ugj-top { height: 140px; background: var(--red-bg); display: flex; align-items: flex-start; padding: 10px; }
.ugj-back { border: 0; background: rgba(255, 255, 255, .15); color: #fff; width: 38px; height: 38px; border-radius: 50%; display: grid; place-items: center; cursor: pointer; }
.ugj-card { margin: -70px 16px 16px; display: grid; gap: 10px; justify-items: center; text-align: center; padding: 20px 18px; }
.ugj-card > .btn, .ugj-card > .banner { justify-self: stretch; }
.ugj-card h1 { margin: 4px 0 0; font-size: 20px; overflow-wrap: anywhere; }
.ugj-card p { margin: 0; }
.ugj-card .ug-ava { box-shadow: 0 6px 18px rgba(90, 40, 15, .2); }
.ugj-go { font-size: 16px; padding: 12px; }
.ugj-fresh { color: #b42318; font-weight: 600; }
.ugj-facts { justify-self: stretch; margin: 0; display: grid; grid-template-columns: auto 1fr; gap: 6px 14px; text-align: start; background: var(--paper); border: 1px solid var(--line); border-radius: 12px; padding: 10px 14px; font-size: 14px; }
.ugj-facts dt { color: var(--muted); } .ugj-facts dd { margin: 0; overflow-wrap: anywhere; white-space: pre-wrap; }
.ugj-warn { justify-self: stretch; text-align: start; background: #fff6dc; border: 1px solid #f1dfaa; color: #6b4a00; border-radius: 12px; padding: 9px 12px; font-size: 13px; line-height: 1.55; }
.ugj-warn.red { background: #fdecea; border-color: #f3c1bb; color: #9b1c12; }
.ugj-note { justify-self: stretch; display: grid; gap: 4px; text-align: start; }
.ugj-note > span { display: flex; justify-content: space-between; align-items: baseline; gap: 8px; font-weight: 500; }
.ugj-note small { font-weight: 400; font-size: 12px; }
.ugj-note textarea { font: inherit; padding: 8px 10px; border: 1px solid var(--line); border-radius: 10px; resize: vertical; }
</style>
