<script setup lang="ts">
// 群设置 of a group customers made (docs/USER_GROUP_DESIGN.md §8, mockup 04).
// A plain member sees what is theirs: the notice, their link, their name in
// this group, what they are told of, leaving. The owner and the admins also
// keep the group here: its name and picture, the notice, who speaks and how
// fast, everyone muted for a while; the owner alone: what newcomers read,
// hiding the members, handing the group over, closing it.
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError } from '../../api'
import { groupPage, leaveGroup, reportInGroup, unhideInGroup, whenShort, type GroupView } from '../../groups'
import { t } from '../../i18n'
import { tick } from '../../tick'
import {
  daysName, dissolveOwnGroup, maxName, OWN_INTRO_MAX, OWN_MUTE_ALL, OWN_NAME_MAX, OWN_NICK_MAX, OWN_NOTICE_MAX, OWN_SEE_DAYS, OWN_SLOW, ownError, ownMembers, ownMuteAll, muteName,
  roleName, setOwnAvatar, setOwnNick, setOwnNotify, slowName, updateOwnGroup, type NotifyMode, type OwnMember, type OwnPatch,
} from '../../ownGroups'
import MePage from '../me/MePage.vue'
import GroupAva from './GroupAva.vue'
import GroupReport from './GroupReport.vue'
import './own.css'

const props = defineProps<{ id: string }>()
const router = useRouter()
const gid = computed(() => Number(props.id) || 0)
const view = ref<GroupView | null>(null), people = ref<OwnMember[]>([])
const error = ref(''), note = ref(''), busy = ref(false)
const own = computed(() => view.value?.own)
const owner = computed(() => own.value?.role === 'owner')
const admin = computed(() => !!own.value && own.value.role !== 'member')
const live = computed(() => !!view.value?.me.member && view.value.group.status === 'active' && !!own.value)

async function load() {
  error.value = ''
  try {
    const v = await groupPage(gid.value)
    if (v.group.kind !== 'own') { await router.replace(`/groups/${gid.value}?info=1`); return }
    view.value = v
    document.title = v.group.name
    if (v.me.member && v.group.status === 'active') people.value = (await ownMembers(gid.value).catch(() => null))?.members.slice(0, 4) ?? []
  } catch (e) { error.value = ownError(e) }
}
onMounted(load)
function say(s: string) { note.value = s; window.setTimeout(() => { if (note.value === s) note.value = '' }, 2500) }
async function act(what: () => Promise<unknown>, done = '') {
  if (busy.value) return false
  busy.value = true
  try { await what(); await load(); if (done) say(done); return true } catch (e) { say(ownError(e)); await load(); return false } finally { busy.value = false }
}
const set = (p: OwnPatch) => act(() => updateOwnGroup(gid.value, p), t('saved'))

// ---- the name, the line about the group and its picture ----
const editing = ref(false), name = ref(''), intro = ref('')
function edit() { name.value = view.value?.group.name ?? ''; intro.value = view.value?.group.intro ?? ''; editing.value = true }
async function saveFace(anyway = false) {
  if (!name.value.trim() || busy.value) return
  busy.value = true
  try {
    await updateOwnGroup(gid.value, { name: name.value.trim(), intro: intro.value.trim(), anyway })
    await load()
    say(t('saved')); editing.value = false
  } catch (e) {
    // a name that reads like a store's: asked once, then changed as named, as when it is made (ZQ6)
    if (e instanceof ApiError && e.code === 'LIKE_BRAND' && !anyway) {
      busy.value = false
      if (window.confirm(t('ug.like_brand', { brand: String(e.details?.brand ?? '') }))) await saveFace(true)
    } else say(ownError(e))
  } finally { busy.value = false }
}
function pickAvatar(e: Event) {
  const el = e.target as HTMLInputElement, f = el.files?.[0]
  el.value = ''
  if (f) void act(() => setOwnAvatar(gid.value, f), t('saved'))
}
// ---- the notice ----
const noticing = ref(false), noticeText = ref('')
function editNotice() { if (!admin.value) return; noticeText.value = view.value?.notice?.text ?? ''; noticing.value = true }
async function saveNotice() { if (await set({ notice: noticeText.value.trim() })) noticing.value = false }
// ---- mine: my name here, what I am told of ----
const nick = ref(''), nicking = ref(false)
function editNick() { nick.value = own.value?.nick ?? ''; nicking.value = true }
async function saveNick() { if (await act(() => setOwnNick(gid.value, nick.value.trim()), t('saved'))) nicking.value = false }
const MODES: NotifyMode[] = ['all', 'mention', 'off']
const mode = computed<NotifyMode>(() => own.value?.notify_mode || own.value?.notify_default || 'mention')
const setMode = (m: NotifyMode) => act(() => setOwnNotify(gid.value, m))
const unhide = (handle?: string) => handle && act(() => unhideInGroup(gid.value, handle))
// ---- everyone muted for a while ----
const mutedAll = computed(() => own.value?.muted_all ? t('ug.muted_all_until', { t: whenShort(own.value.muted_all) }) : t('ug.off'))
function muteAll(e: Event) {
  const el = e.target as HTMLSelectElement, m = Number(el.value)
  el.value = ''
  void act(() => ownMuteAll(gid.value, m))
}
// ---- reporting the group to the platform (ZQ22): anyone in it but its owner ----
const reporting = ref(false)
const sendReport = (reason: string, text: string) => reportInGroup(gid.value, 0, reason, text)
// ---- leaving, closing ----
async function leave() {
  if (!window.confirm(t('ug.leave_confirm'))) return
  if (await act(() => leaveGroup(gid.value))) await router.replace('/messages')
}
async function dissolve() {
  if (!window.confirm(t('ug.dissolve_confirm', { name: view.value?.group.name ?? '' }))) return
  busy.value = true
  try { await dissolveOwnGroup(gid.value); await router.replace('/messages') } catch (e) { say(ownError(e)) } finally { busy.value = false }
}
</script>

<template>
  <MePage class="ug-page" :title="t('ug.settings')" :back="`/groups/${id}`" active="messages" layout="narrow">
    <div v-if="error" class="banner bad" data-testid="ugs-error">{{ error }}</div>
    <template v-if="view">
      <div class="card ugs-face" data-testid="ug-settings" :data-role="own?.role">
        <div class="ugs-head">
          <GroupAva :name="view.group.name" :avatar="view.group.avatar" :faces="view.group.faces" :size="52" />
          <span class="ugs-two"><b class="ugs-name" data-testid="ugs-name">{{ view.group.name }}</b>
            <small>{{ t('grp.members', { n: view.group.members }) }} · {{ owner ? t('ug.you_owner') : t('ug.owner') + ' ' + (own?.owner.name ?? '') }}</small></span>
          <button v-if="live && admin" type="button" class="btn link ugs-edit" data-testid="ugs-edit" @click="edit">{{ t('ug.edit_face') }} ›</button>
        </div>
        <p v-if="view.group.intro" class="ugs-intro">{{ view.group.intro }}</p>
        <div v-if="live" class="ugs-people">
          <router-link v-for="m in people" :key="m.handle" :to="`/groups/${id}/members`" class="ugs-p">
            <span class="ugs-pa">{{ [...m.name][0] }}<i v-if="m.role !== 'member'" :class="m.role">{{ roleName(m.role) }}</i></span><small>{{ m.name }}</small></router-link>
          <router-link v-if="own?.can_invite" :to="`/groups/${id}/invite`" class="ugs-p" data-testid="ugs-invite-tile"><span class="ugs-pa plus">+</span><small>{{ t('ug.invite') }}</small></router-link>
        </div>
        <router-link v-if="live" :to="`/groups/${id}/members`" class="ugs-all" data-testid="ugs-members">{{ t('ug.see_all', { n: view.group.members }) }} ›</router-link>
      </div>
      <div v-if="live && own?.no_join" class="banner warn" data-testid="ugs-nojoin" :data-how="own.no_join">{{ t('ug.nojoin_' + own.no_join) }}</div>
      <div v-if="!live" class="banner warn" data-testid="ugs-closed">{{ view.me.why === 'dissolved' || view.group.status !== 'active' ? t('grp.why.dissolved') : t('grp.left_note') }}</div>

      <template v-if="live && own">
        <div class="card me-rows">
          <button type="button" :disabled="!admin" data-testid="ugs-notice" @click="editNotice"><span>{{ t('ug.notice') }}</span>
            <span class="v"><span class="ugs-clip">{{ view.notice?.text || t(admin ? 'ug.notice_none_admin' : 'ug.none') }}</span><i v-if="admin" class="chev rtl-flip">›</i></span></button>
          <router-link v-if="own.can_invite" :to="`/groups/${id}/invite`" data-testid="ugs-invite"><span>{{ t('ug.invite') }}</span>
            <span class="v">{{ admin ? `${daysName(own.link_days)} · ${maxName(own.link_max)}` : t('ug.my_link') }}<i class="chev rtl-flip">›</i></span></router-link>
          <router-link v-if="admin" :to="`/groups/${id}/requests`" data-testid="ugs-requests"><span>{{ t('ug.requests') }}</span>
            <span class="v"><b v-if="own.requests" class="ugs-num" data-testid="ugs-req-num">{{ own.requests }}</b><template v-else-if="!own.join_approval">{{ t('ug.approval_off') }}</template><i class="chev rtl-flip">›</i></span></router-link>
          <router-link v-if="owner" :to="`/groups/${id}/members`" data-testid="ugs-admins"><span>{{ t('ug.admins') }}</span>
            <span class="v">{{ own.admins }} / {{ own.max_admins }}<i class="chev rtl-flip">›</i></span></router-link>
          <router-link v-if="admin" :to="`/groups/${id}/log`" data-testid="ugs-log"><span>{{ t('ug.log.title') }}</span>
            <span class="v"><i class="chev rtl-flip">›</i></span></router-link>
        </div>

        <template v-if="admin">
          <div class="me-sec">{{ t('ug.sec_keep') }}</div>
          <div class="card me-rows" data-testid="ugs-keep">
            <label><span>{{ t('ug.speak') }}</span>
              <select class="v" :value="view.group.speak" :disabled="busy" data-testid="ugs-speak" @change="set({ speak: ($event.target as HTMLSelectElement).value as 'all' | 'admins' })">
                <option value="all">{{ t('ug.speak_all') }}</option><option value="admins">{{ t('ug.speak_admins') }}</option></select></label>
            <label><span>{{ t('ug.slow') }}</span>
              <select class="v" :value="own.slow_secs" :disabled="busy" data-testid="ugs-slow" @change="set({ slow_secs: Number(($event.target as HTMLSelectElement).value) })">
                <option v-for="n in OWN_SLOW" :key="n" :value="n">{{ slowName(n) }}</option></select></label>
            <label><span class="ugs-two"><b>{{ t('ug.mute_all') }}</b><small data-testid="ugs-muted-all">{{ mutedAll }}</small></span>
              <select class="v" value="" :disabled="busy" data-testid="ugs-mute-all" @change="muteAll">
                <option value="" disabled>{{ t('ug.choose') }}</option>
                <option v-if="own.muted_all" value="0">{{ t('ug.mute_all_end') }}</option>
                <option v-for="m in OWN_MUTE_ALL" :key="m" :value="m">{{ muteName(m) }}</option></select></label>
            <template v-if="owner">
              <label><span class="ugs-two"><b>{{ t('ug.see_days', { n: OWN_SEE_DAYS }) }}</b><small>{{ t('ug.see_days_h') }}</small></span>
                <input class="v" type="checkbox" :checked="own.new_see_days > 0" :disabled="busy" data-testid="ugs-see" @change="tick($event, on => set({ new_see_days: on ? OWN_SEE_DAYS : 0 }), () => (own?.new_see_days ?? 0) > 0)" /></label>
              <label :class="{ off: !own.can_hide }"><span class="ugs-two"><b>{{ t('ug.hide_members') }}</b><small>{{ t(own.can_hide ? 'ug.hide_members_h' : 'ug.hide_members_small') }}</small></span>
                <input class="v" type="checkbox" :checked="own.members_hidden" :disabled="busy || !own.can_hide" data-testid="ugs-hide" @change="tick($event, on => set({ members_hidden: on }), () => !!own?.members_hidden)" /></label>
              <router-link v-if="!own.meetup" :to="{ path: `/groups/${id}/members`, query: { transfer: '1' } }" data-testid="ugs-transfer"><span>{{ t('ug.transfer') }}</span>
                <span class="v"><template v-if="own.transfer && !own.transfer.to_me">{{ t('ug.offer_wait', { name: own.transfer.name }) }}</template><i class="chev rtl-flip">›</i></span></router-link>
            </template>
          </div>
        </template>

        <div class="me-sec">{{ t('ug.sec_mine') }}</div>
        <div class="card me-rows" data-testid="ugs-mine">
          <button type="button" data-testid="ugs-nick" @click="editNick"><span>{{ t('ug.nick') }}</span>
            <span class="v">{{ own.nick || view.me.nickname || '—' }}<i class="chev rtl-flip">›</i></span></button>
          <div class="ugs-notify"><span>{{ t('ug.notify') }}</span>
            <span class="ugs-seg" role="radiogroup">
              <button v-for="m in MODES" :key="m" type="button" role="radio" :aria-checked="mode === m" :class="{ on: mode === m }" :disabled="busy" :data-mode="m" data-testid="ugs-notify" @click="setMode(m)">{{ t('ug.notify_' + m) }}</button>
            </span>
            <small class="muted">{{ t(own.notify_default === 'all' ? 'ug.notify_h_small' : 'ug.notify_h_big') }}</small></div>
          <div v-for="h in view.hidden" :key="h.handle" data-testid="ugs-hidden"><span>{{ t('ug.hidden_one', { name: h.name }) }}</span>
            <button type="button" class="btn link small v" :disabled="busy" data-testid="ugs-unhide" @click="unhide(h.handle)">{{ t('grp.unhide') }}</button></div>
          <button v-if="!owner" type="button" :disabled="busy" data-testid="ugs-report" @click="reporting = true"><span>{{ t('grp.report_group_title') }}</span><span class="v">›</span></button>
          <button v-if="!owner" type="button" class="ugs-red" :disabled="busy" data-testid="ugs-leave" @click="leave">{{ t('ug.leave') }}</button>
          <button v-else type="button" class="ugs-red" :disabled="busy" data-testid="ugs-dissolve" @click="dissolve">{{ t('ug.dissolve') }}</button>
        </div>
        <p class="note">{{ t(owner ? 'ug.owner_leave_note' : 'ug.leave_note') }} {{ t('pf.no_dm') }}</p>
      </template>
    </template>

    <GroupReport v-if="reporting" :title="t('grp.report_group_title')" :send="sendReport" @close="reporting = false" @done="reporting = false; say(t('grp.report_done'))" />
    <!-- the name, the line about the group, its picture -->
    <div v-if="editing && view" class="sheet-mask" @click.self="editing = false">
      <form class="sheet" data-testid="ugs-face-sheet" @submit.prevent="saveFace()">
        <div class="sheet-head row between"><b>{{ t('ug.edit_face') }}</b><button type="button" class="btn link" @click="editing = false">{{ t('close') }}</button></div>
        <div class="ug-form">
          <label class="field"><span>{{ t('ug.name') }}</span><input v-model="name" :maxlength="OWN_NAME_MAX" required data-testid="ugs-name-in" /></label>
          <label class="field"><span>{{ t('ug.intro') }}</span><textarea v-model="intro" rows="3" :maxlength="OWN_INTRO_MAX" data-testid="ugs-intro-in"></textarea></label>
          <div class="row" style="gap:8px;flex-wrap:wrap">
            <label class="btn small"><input type="file" accept="image/*" hidden data-testid="ugs-avatar" @change="pickAvatar" />{{ t('ug.avatar_pick') }}</label>
            <button v-if="view.group.avatar" type="button" class="btn small" :disabled="busy" data-testid="ugs-avatar-off" @click="set({ no_avatar: true })">{{ t('ug.avatar_faces') }}</button>
          </div>
          <p class="note">{{ t('ug.avatar_h') }}</p>
          <button class="btn primary block" :disabled="busy || !name.trim()" data-testid="ugs-face-save">{{ t('save') }}</button>
        </div>
      </form>
    </div>
    <div v-if="noticing" class="sheet-mask" @click.self="noticing = false">
      <form class="sheet" data-testid="ugs-notice-sheet" @submit.prevent="saveNotice">
        <div class="sheet-head row between"><b>{{ t('ug.notice') }}</b><button type="button" class="btn link" @click="noticing = false">{{ t('close') }}</button></div>
        <div class="ug-form">
          <textarea v-model="noticeText" rows="5" :maxlength="OWN_NOTICE_MAX" :placeholder="t('ug.notice_ph')" data-testid="ugs-notice-in"></textarea>
          <button class="btn primary block" :disabled="busy" data-testid="ugs-notice-save">{{ t('save') }}</button>
        </div>
      </form>
    </div>
    <div v-if="nicking" class="sheet-mask" @click.self="nicking = false">
      <form class="sheet" data-testid="ugs-nick-sheet" @submit.prevent="saveNick">
        <div class="sheet-head row between"><b>{{ t('ug.nick') }}</b><button type="button" class="btn link" @click="nicking = false">{{ t('close') }}</button></div>
        <div class="ug-form">
          <input v-model="nick" :maxlength="OWN_NICK_MAX" :placeholder="view?.me.nickname" data-testid="ugs-nick-in" />
          <p class="note">{{ t('ug.nick_h') }}</p>
          <button class="btn primary block" :disabled="busy" data-testid="ugs-nick-save">{{ t('save') }}</button>
        </div>
      </form>
    </div>
    <div v-if="note" class="me-toast" role="status" data-testid="ug-toast">{{ note }}</div>
  </MePage>
</template>

<style>
.ugs-face { display: grid; gap: 10px; }
.ugs-head { display: flex; gap: 12px; align-items: center; }
.ugs-head .ugs-two { flex: 1; } .ugs-name { font-size: 16px; font-weight: 600 !important; overflow-wrap: anywhere; }
.ugs-edit { color: var(--red); white-space: nowrap; flex: none; }
.ugs-intro { margin: 0; white-space: pre-wrap; color: var(--muted); font-size: 13px; }
.ugs-people { display: grid; grid-template-columns: repeat(5, 1fr); gap: 6px; }
.ugs-p { display: grid; justify-items: center; gap: 3px; color: var(--ink); text-decoration: none; min-width: 0; }
.ugs-p small { font-size: 11.5px; max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--muted); }
.ugs-pa { position: relative; width: 44px; height: 44px; border-radius: 12px; background: #5d6fa8; color: #fff; display: grid; place-items: center; font-weight: 700; font-size: 17px; }
.ugs-pa.plus { background: none; border: 1.5px dashed #cdb9a0; color: #a8937b; font-weight: 400; font-size: 22px; }
.ugs-pa i { position: absolute; top: -5px; inset-inline-end: -8px; font-style: normal; font-size: 9.5px; line-height: 14px; padding: 0 4px; border-radius: 5px; background: #e3ecf7; color: #2c5a8f; font-weight: 600; white-space: nowrap; }
.ugs-pa i.owner { background: var(--gold-soft, #fbe7b3); color: #8a5a00; }
.ugs-all { justify-self: center; color: var(--muted); font-size: 13px; text-decoration: none; }
.ugs-clip { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 46vw; }
.ugs-num { background: #d9453a; color: #fff; border-radius: 999px; min-width: 18px; padding: 0 5px; font-size: 12px; line-height: 18px; text-align: center; }
.me-rows > label.off { opacity: .55; }
.me-rows > .ugs-notify { display: grid; grid-template-columns: 1fr; gap: 6px; cursor: default; padding: 10px 0; }
.ugs-seg { display: grid; grid-auto-flow: column; grid-auto-columns: 1fr; background: #efe4d3; border-radius: 10px; padding: 3px; gap: 3px; }
.ugs-seg button { border: 0; background: none; font: inherit; font-size: 13px; padding: 6px 4px; border-radius: 8px; cursor: pointer; color: var(--ink); }
.ugs-seg button.on { background: #fff; color: var(--red); font-weight: 600; box-shadow: 0 1px 2px rgba(0, 0, 0, .08); }
.me-rows > button:disabled { cursor: default; }
</style>
