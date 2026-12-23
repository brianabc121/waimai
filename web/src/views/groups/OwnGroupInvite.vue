<script setup lang="ts">
// 邀请群友 (docs/USER_GROUP_DESIGN.md §6.1, mockup 01): the member's own link
// and its QR, to send or to show; nobody can be put in a group. The link is
// the member's (ZQ9): the owner sees whose link each newcomer used. How long
// links last, how many each lets in, whether joining is asked first and
// whether members invite are the group's settings, its owner's and admins'.
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { groupPage, type GroupView } from '../../groups'
import { intlTag, t } from '../../i18n'
import {
  daysName, drawInvite, inviteQR, LINK_DAYS, LINK_MAX, maxName, ownError, ownLink, ownLinkUrl, resetOwnLinks, updateOwnGroup, type OwnLink, type OwnPatch,
} from '../../ownGroups'
import MePage from '../me/MePage.vue'
import GroupAva from './GroupAva.vue'
import './own.css'

const props = defineProps<{ id: string }>()
const route = useRoute()
const gid = computed(() => Number(props.id) || 0)
const view = ref<GroupView | null>(null), link = ref<OwnLink | null>(null)
const qr = ref(''), error = ref(''), note = ref(''), busy = ref(false)
const own = computed(() => view.value?.own)
const admin = computed(() => !!own.value && own.value.role !== 'member')
const url = computed(() => link.value ? ownLinkUrl(link.value.code) : '')
const until = computed(() => link.value?.expires_at
  ? t('ug.inv_until', { d: new Date(link.value.expires_at).toLocaleDateString(intlTag(), { month: 'long', day: 'numeric' }) }) : t('ug.forever'))
const line = computed(() => view.value ? `${t('grp.members', { n: view.value.group.members })} · ${t('ug.owner')} ${own.value?.owner.name ?? ''}` : '')

async function load() {
  error.value = ''
  try {
    view.value = await groupPage(gid.value)
    link.value = await ownLink(gid.value)
    qr.value = await inviteQR(url.value, 440)
  } catch (e) { link.value = null; qr.value = ''; error.value = ownError(e) }
}
onMounted(load)

function say(s: string) { note.value = s; window.setTimeout(() => { if (note.value === s) note.value = '' }, 2500) }
async function copy() {
  try { await navigator.clipboard.writeText(url.value); say(t('gsh.copied')) } catch { say(url.value) }
}
const words = computed(() => t('ug.inv_words', { group: view.value?.group.name ?? '' }))
const canShare = typeof navigator !== 'undefined' && typeof navigator.share === 'function'
async function share() {
  try { await navigator.share({ text: words.value, url: url.value }) } catch (e) { if ((e as DOMException)?.name !== 'AbortError') await copy() }
}
async function save() {
  if (!view.value || !link.value) return
  try {
    const a = document.createElement('a')
    a.href = await drawInvite({ name: view.value.group.name, line: line.value, link: url.value, until: until.value })
    a.download = `group-${link.value.code}.png`; a.click()
    say(t('gsh.saved'))
  } catch { say(t('gsh.failed')) }
}

// the group's settings of its links
async function set(p: OwnPatch) {
  if (busy.value) return
  busy.value = true
  try { await updateOwnGroup(gid.value, p); await load() } catch (e) { say(ownError(e)) } finally { busy.value = false }
}
async function reset() {
  if (busy.value || !window.confirm(t('ug.reset_confirm'))) return
  busy.value = true
  try { await resetOwnLinks(gid.value); await load(); say(t('ug.reset_done')) } catch (e) { say(ownError(e)) } finally { busy.value = false }
}
</script>

<template>
  <MePage class="ug-page" :title="t('ug.invite')" :back="`/groups/${id}`" active="messages" layout="narrow">
    <div v-if="route.query.new" class="banner ok" data-testid="ug-inv-new">{{ t('ug.inv_new') }}</div>
    <div v-if="error" class="banner bad" data-testid="ug-inv-error">{{ error }}</div>
    <div v-if="own?.no_join" class="banner warn" data-testid="ug-inv-nojoin" :data-how="own.no_join">{{ t('ug.nojoin_' + own.no_join) }}</div>
    <template v-if="view && link">
      <div class="card ugi-card" data-testid="ug-invite" :data-code="link.code" :data-link="url">
        <GroupAva :name="view.group.name" :avatar="view.group.avatar" :faces="view.group.faces" :size="64" />
        <b class="ugi-name">{{ view.group.name }}</b>
        <small class="muted">{{ line }}</small>
        <img v-if="qr" class="ugi-qr" :src="qr" :alt="t('gsh.alt', { group: view.group.name })" data-testid="ug-inv-qr" />
        <small class="muted">{{ t('ug.inv_scan') }}</small>
        <small class="muted" data-testid="ug-inv-until">{{ until }}<template v-if="link.max_uses"> · {{ t('ug.inv_uses', { n: link.uses, max: link.max_uses }) }}</template></small>
      </div>
      <div class="ugi-acts">
        <button v-if="canShare" type="button" class="btn primary" data-testid="ug-inv-share" @click="share">{{ t('ug.inv_share') }}</button>
        <button type="button" class="btn" :class="{ primary: !canShare }" data-testid="ug-inv-copy" @click="copy">{{ t('gsh.copy') }}</button>
        <button type="button" class="btn" data-testid="ug-inv-save" @click="save">{{ t('gsh.save') }}</button>
      </div>
      <p class="note">{{ t('ug.inv_note') }}</p>
    </template>

    <template v-if="view && own && admin">
      <div class="me-sec">{{ t('ug.link_set') }}</div>
      <div class="card me-rows" data-testid="ug-link-set">
        <label><span>{{ t('ug.link_days') }}</span>
          <select class="v" :value="own.link_days" :disabled="busy" data-testid="ug-link-days" @change="set({ link_days: Number(($event.target as HTMLSelectElement).value) })">
            <option v-for="d in LINK_DAYS" :key="d" :value="d">{{ daysName(d) }}</option></select></label>
        <label><span>{{ t('ug.link_max') }}</span>
          <select class="v" :value="own.link_max" :disabled="busy" data-testid="ug-link-max" @change="set({ link_max: Number(($event.target as HTMLSelectElement).value) })">
            <option v-for="n in LINK_MAX" :key="n" :value="n">{{ maxName(n) }}</option></select></label>
        <label><span class="ugs-two"><b>{{ t('ug.approval') }}</b><small>{{ t('ug.approval_h') }}</small></span>
          <input class="v" type="checkbox" :checked="own.join_approval" :disabled="busy" data-testid="ug-approval" @change="set({ join_approval: ($event.target as HTMLInputElement).checked })" /></label>
        <label v-if="own.role === 'owner'"><span class="ugs-two"><b>{{ t('ug.members_invite') }}</b><small>{{ t('ug.members_invite_h') }}</small></span>
          <input class="v" type="checkbox" :checked="own.invite_by_members" :disabled="busy" data-testid="ug-members-invite" @change="set({ invite_by_members: ($event.target as HTMLInputElement).checked })" /></label>
        <button type="button" class="ugs-red" :disabled="busy" data-testid="ug-link-reset" @click="reset">{{ t('ug.reset') }}</button>
      </div>
      <p class="note">{{ t('ug.link_set_note') }}</p>
    </template>
    <div v-if="note" class="me-toast" role="status" data-testid="ug-toast">{{ note }}</div>
  </MePage>
</template>

<style>
.ugi-card { display: grid; justify-items: center; gap: 4px; text-align: center; padding: 18px 14px !important; }
.ugi-name { font-size: 17px; margin-top: 6px; overflow-wrap: anywhere; }
.ugi-qr { width: min(240px, 68vw); height: auto; border-radius: 10px; margin: 8px 0 4px; border: 1px solid var(--line); background: #fff; }
.ugi-acts { display: grid; grid-auto-flow: column; grid-auto-columns: 1fr; gap: 8px; }
</style>
