<script setup lang="ts">
// 群成员 of a group customers made (docs/USER_GROUP_DESIGN.md §7.2, §8,
// mockup 04): its owner, the admins, then the rest as they came. The owner
// and the admins see whose link each one used, and behind "…" what they may
// do: mute (four lengths), end their link, move out (the link still lets
// them back) or ban (no way back into this group); the owner also names the
// admins and hands the group over, which holds once the other says yes. A
// group that hides its members shows a plain member its owner and admins.
// A meetup's group with some not signed up shows those going and those not
// apart, "还没报名" by their names; the time each has left only to its owner
// and to each one (docs/MEETUP_GROUP_DESIGN.md HZ85).
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { forever, whenShort } from '../../groups'
import { leftText } from '../../meetups'
import { t } from '../../i18n'
import {
  dayOf, muteName, muteOwnMember, offerOwnGroup, OWN_MUTE, ownBans, ownError, ownMembers, removeOwnMember, reopenOwnLink, revokeOwnLink, roleName, setOwnRole, unbanOwnMember,
  type OwnBan, type OwnMember, type OwnMembers,
} from '../../ownGroups'
import MePage from '../me/MePage.vue'
import './own.css'
import LevelBadge from '../../level/LevelBadge.vue'

const props = defineProps<{ id: string }>()
const route = useRoute(), router = useRouter()
const gid = computed(() => Number(props.id) || 0)
const data = ref<OwnMembers | null>(null), bans = ref<OwnBan[]>([])
const error = ref(''), note = ref(''), busy = ref(false), q = ref('')
const owner = computed(() => data.value?.role === 'owner')
const admin = computed(() => !!data.value && data.value.role !== 'member')
// the owner picks whom the group goes to
const transfer = computed(() => owner.value && !data.value?.fixed && route.query.transfer === '1')
const shown = computed(() => {
  const s = q.value.trim().toLowerCase()
  return (data.value?.members ?? []).filter(m => !s || m.name.toLowerCase().includes(s))
})
// whom the reader may manage: the owner everyone else, an admin the plain members
// a meetup's group: those going, then those not signed up (HZ85)
const preList = computed(() => shown.value.filter(m => m.pre))
const parts = computed(() => preList.value.length
  ? [{ key: 'signed', title: t('ug.mt.signed', { n: shown.value.length - preList.value.length }), note: t('ug.mt.signed_note'), list: shown.value.filter(m => !m.pre) },
      { key: 'pre', title: t('ug.mt.pre_n', { n: preList.value.length }), note: t('ug.mt.pre_note'), list: preList.value }]
  : [{ key: 'all', title: '', note: '', list: shown.value }])
const manageable = (m: OwnMember) => !m.me && (owner.value || (admin.value && m.role === 'member'))
const muted = (m: OwnMember) => !!m.muted_until && new Date(m.muted_until) > new Date()
const mutedLine = (m: OwnMember) => forever(m.muted_until) ? t('ug.muted_always') : t('ug.muted_until', { t: whenShort(m.muted_until!) })

async function load() {
  error.value = ''
  try {
    data.value = await ownMembers(gid.value)
    bans.value = data.value.role !== 'member' ? (await ownBans(gid.value)).bans : []
  } catch (e) { error.value = ownError(e) }
}
const sheet = ref<OwnMember | null>(null), muting = ref(false)
function open(m: OwnMember) { if (manageable(m)) { sheet.value = m; muting.value = false } }
onMounted(async () => {
  await load()
  // from a member's card in the chat: their place in the list, opened
  const who = String(route.query.who ?? '')
  const m = who ? data.value?.members.find(x => x.handle === who) : undefined
  if (m) open(m)
})
function say(s: string) { note.value = s; window.setTimeout(() => { if (note.value === s) note.value = '' }, 2500) }
async function act(what: () => Promise<unknown>, done: string) {
  if (busy.value) return
  busy.value = true
  try { await what(); sheet.value = null; await load(); say(done) } catch (e) { say(ownError(e)) } finally { busy.value = false }
}
const role = (m: OwnMember) => act(() => setOwnRole(gid.value, m.handle, m.role === 'admin' ? 'member' : 'admin'), t('saved'))
const mute = (m: OwnMember, minutes: number) => act(() => muteOwnMember(gid.value, m.handle, minutes), t(minutes ? 'ug.mute_done' : 'ug.unmute_done'))
const revoke = (m: OwnMember) => act(() => revokeOwnLink(gid.value, m.handle), t('ug.revoke_done'))
const reopen = (m: OwnMember) => act(() => reopenOwnLink(gid.value, m.handle), t('ug.link_reopen_done'))
function remove(m: OwnMember, ban: boolean) {
  if (!window.confirm(t(ban ? 'ug.ban_confirm' : 'ug.remove_confirm', { name: m.name }))) return
  void act(() => removeOwnMember(gid.value, m.handle, ban), t(ban ? 'ug.ban_done' : 'ug.remove_done'))
}
const unban = (b: OwnBan) => act(() => unbanOwnMember(gid.value, b.handle), t('ug.unban_done'))
async function offer(m: OwnMember) {
  if (busy.value || !window.confirm(t('ug.transfer_confirm', { name: m.name }))) return
  busy.value = true
  try { await offerOwnGroup(gid.value, m.handle); await router.replace(`/groups/${gid.value}`) } catch (e) { say(ownError(e)) } finally { busy.value = false }
}
function tap(m: OwnMember) {
  if (transfer.value) { if (!m.me) void offer(m); return }
  open(m)
}
</script>

<template>
  <MePage class="ug-page" :title="data ? t('ug.members_n', { n: data.total }) : t('ug.members')" :back="`/groups/${id}/settings`" active="messages" layout="narrow">
    <div v-if="error" class="banner bad" data-testid="ugm-error">{{ error }}</div>
    <template v-if="data">
      <div v-if="transfer" class="banner" data-testid="ugm-transfer">{{ t('ug.transfer_pick') }}</div>
      <div v-else-if="data.hidden" class="banner" data-testid="ugm-hidden">{{ t('ug.members_hidden_note') }}</div>
      <input v-model="q" type="search" maxlength="20" class="ugm-q" :placeholder="t('ug.at_search')" data-testid="ugm-q" />
      <template v-for="part in parts" :key="part.key">
      <div v-if="part.title" class="me-sec ugm-sec" :data-part="part.key"><span>{{ part.title }}</span><small class="muted">{{ part.note }}</small></div>
      <div class="card me-rows ugm-list" data-testid="ug-members" :data-role="data.role" :data-part="part.key">
        <div v-for="m in part.list" :key="m.handle" class="ugm-row" :class="{ can: manageable(m) || (transfer && !m.me) }" data-testid="ugm-row" :data-handle="m.handle" :data-role="m.role" :data-muted="muted(m) || null" @click="tap(m)">
          <span class="ug-face">{{ [...m.name][0] }}</span>
          <span class="ugs-two"><b>{{ m.name }}<LevelBadge :lv="m.lv" /><i v-if="m.role !== 'member'" class="ug-role" :class="m.role">{{ roleName(m.role) }}</i><i v-if="m.me" class="ug-tag">{{ t('ix.me') }}</i>
            <i v-if="m.new" class="ug-tag new" data-testid="ugm-new">{{ t('ug.newbie') }}</i><i v-if="muted(m)" class="ug-tag bad" data-testid="ugm-muted">{{ mutedLine(m) }}</i><i v-if="m.link_stopped" class="ug-tag bad" data-testid="ugm-link-stopped">{{ t('ug.link_stopped_tag') }}</i>
            <i v-if="m.pre" class="ug-tag bad" data-testid="ugm-pre">{{ t('ug.mt.pre_tag') }}</i><i v-if="m.pre_until" class="ugm-left" data-testid="ugm-left">{{ leftText(m.pre_until) }}</i></b>
            <small>{{ m.role === 'owner' ? t('ug.made_on', { d: dayOf(m.joined_at) }) : m.invited_by ? t('ug.invited_by', { name: m.invited_by, d: dayOf(m.joined_at) }) : t('ug.joined_on', { d: dayOf(m.joined_at) }) }}</small></span>
          <button v-if="manageable(m) && !transfer" type="button" class="v ugm-more" :aria-label="t('ug.manage_member')" data-testid="ugm-more" @click.stop="open(m)">
            <svg viewBox="0 0 24 24" width="20" height="20" fill="currentColor"><circle cx="5" cy="12" r="1.8" /><circle cx="12" cy="12" r="1.8" /><circle cx="19" cy="12" r="1.8" /></svg></button>
        </div>
        <div v-if="!part.list.length" class="muted">{{ t('ug.none') }}</div>
      </div>
      </template>
      <template v-if="bans.length && !transfer">
        <div class="me-sec">{{ t('ug.bans') }}</div>
        <div class="card me-rows" data-testid="ug-bans">
          <div v-for="b in bans" :key="b.handle" data-testid="ugm-ban" :data-handle="b.handle"><span class="ugs-two"><b>{{ b.name }}</b><small>{{ dayOf(b.at) }}</small></span>
            <button type="button" class="btn small v" :disabled="busy" data-testid="ugm-unban" @click="unban(b)">{{ t('ug.unban') }}</button></div>
        </div>
      </template>
    </template>

    <div v-if="sheet" class="ug-mask" @click.self="sheet = null">
      <div class="ug-acts" role="dialog" :aria-label="sheet.name" data-testid="ugm-sheet">
        <b>{{ sheet.name }}</b>
        <template v-if="muting">
          <button v-for="m in OWN_MUTE" :key="m" type="button" :disabled="busy" :data-minutes="m" data-testid="ugm-mute-for" @click="mute(sheet!, m)">{{ muteName(m) }}</button>
        </template>
        <template v-else>
          <button v-if="owner" type="button" :disabled="busy" data-testid="ugm-role" @click="role(sheet!)">{{ t(sheet.role === 'admin' ? 'ug.admin_off' : 'ug.admin_on') }}</button>
          <button v-if="muted(sheet)" type="button" :disabled="busy" data-testid="ugm-unmute" @click="mute(sheet!, 0)">{{ t('ug.unmute') }}</button>
          <button v-else type="button" data-testid="ugm-mute" @click="muting = true">{{ t('ug.mute') }}…</button>
          <button v-if="sheet.link_stopped" type="button" :disabled="busy" data-testid="ugm-reopen" @click="reopen(sheet!)">{{ t('ug.link_reopen') }}</button>
          <button v-else type="button" :disabled="busy" data-testid="ugm-revoke" @click="revoke(sheet!)">{{ t('ug.revoke') }}</button>
          <button type="button" :disabled="busy" data-testid="ugm-remove" @click="remove(sheet!, false)">{{ t('ug.remove') }}<small>{{ t('ug.remove_h') }}</small></button>
          <button type="button" class="bad" :disabled="busy" data-testid="ugm-ban-btn" @click="remove(sheet!, true)">{{ t('ug.ban') }}<small>{{ t('ug.ban_h') }}</small></button>
          <button v-if="owner && !data?.fixed" type="button" :disabled="busy" data-testid="ugm-offer" @click="offer(sheet!)">{{ t('ug.transfer_to') }}</button>
        </template>
        <button type="button" class="cancel" @click="sheet = null">{{ t('cancel') }}</button>
      </div>
    </div>
    <div v-if="note" class="me-toast" role="status" data-testid="ug-toast">{{ note }}</div>
  </MePage>
</template>

<style>
.ugm-q { font: inherit; padding: 9px 14px; border: 1px solid var(--line); border-radius: 999px !important; width: 100%; box-sizing: border-box; }
.ugm-list > .ugm-row { cursor: default; } .ugm-list > .ugm-row.can { cursor: pointer; }
.ugm-row .ugs-two { flex: 1; } .ugm-row .ugs-two b { display: flex; flex-wrap: wrap; gap: 3px 6px; align-items: center; }
.ugm-sec { display: flex; justify-content: space-between; gap: 8px; align-items: baseline; }
.ugm-sec small { font-size: 12px; font-weight: 400; }
.ugm-left { font-style: normal; font-size: 12px; color: var(--red, #9b1c1c); margin-inline-start: auto; }
.ugm-more { border: 0; background: none; color: #a8937b; padding: 6px; cursor: pointer; flex: none; }
</style>
