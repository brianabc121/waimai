<script setup lang="ts">
// A customer's card (docs/PROFILE_MOMENTS_DESIGN.md §5.1, §5.2, mockup 02):
// the picture, the community name, the city if they show it, the line about
// themselves, their last posts as squares and "看 TA 的主页". Below, "不看
// TA 的消息" (in a group) · 举报 · 拉黑. "私聊" when the two are in a group
// together (docs/USER_GROUP_DESIGN.md §21, dm.ts). "加到联系人" puts them on
// the reader's own list, which they are not asked about or told of, and a
// contact can be given a name (docs/CONTACTS_DESIGN.md, people.ts).
// A page kept to oneself shows the name and the picture only; one's own
// card leads to the profile and the privacy settings.
import { computed, nextTick, ref, watch } from 'vue'
import { blocked, unblocked } from '../feed/feed'
import { useRouter } from 'vue-router'
import { t } from '../../i18n'
import { blockPerson, plazaError, reportPerson } from '../../plaza'
import { dmError, dmPath, startDM } from '../../dm'
import { REMARK_MAX, contactError, setContact } from '../../people'
import '../../ownGroups' // its words: 群友
import { opsChatError, opsChatPath, startOpsChat } from '../../opsChat'
import { avatarOf, PERSON_REASON } from '../../posts'
import { count, type FollowState } from '../../follows'
import { personCard, type PersonCard } from '../../profile'
import { opsAboutPath } from '../../ops'
import GroupReport from '../groups/GroupReport.vue'
import ProfileSheet from './ProfileSheet.vue'
import ThumbStrip from './ThumbStrip.vue'
import LevelBadge from '../../level/LevelBadge.vue'
import OpsBadge from '../ops/OpsBadge.vue'
import { lvRing } from '../../level/look'
import FollowButton from '../plaza/FollowButton.vue'

// name and avatar: as the message showed them, until the card is read;
// group: the group it was opened from (its members see "不看 TA 的消息")
// own: that group is one customers made (ownGroups.ts): its member is a 群友, not a store's fan
// inline: a page of its own beside the contacts (im/ContactPage.vue), not over what is under it
const props = defineProps<{ handle: string; name?: string; avatar?: boolean; group?: number; own?: boolean; inline?: boolean }>()
const emit = defineEmits<{ close: []; hide: []; unhide: []; note: [text: string] }>()
const router = useRouter()
const card = ref<PersonCard | null>(null), error = ref(''), busy = ref(false), reporting = ref(false)

async function load() {
  error.value = ''
  try { card.value = await personCard(props.handle, props.group ?? 0) } catch (e) { error.value = plazaError(e) || t('pf.load_failed') }
}
watch(() => [props.handle, props.group], () => { card.value = null; void load() }, { immediate: true })

const name = computed(() => card.value?.name ?? props.name ?? '')
// the name the reader gave them stands first, their own under it
const remark = computed(() => card.value?.contact?.remark ?? '')
const pic = computed(() => avatarOf({ kind: 'customer', name: name.value, handle: props.handle, avatar: card.value?.avatar ?? props.avatar }))
const tone = computed(() => 't' + [...name.value].reduce((n, c) => n + c.charCodeAt(0), 0) % 6)
// "粉丝 N" beside the city (docs/FOLLOW_DESIGN.md GS51); a page kept to oneself says no number
const sub = computed(() => [remark.value ? t('ct.nick', { name: name.value }) : '', card.value?.city ? `📍 ${card.value.city}` : '', card.value?.follow && !card.value.hidden ? t('fo.fans_n', { n: count(card.value.follow.followers) }) : '',
  card.value?.member && !card.value.mine ? t(props.own ? 'ug.mate' : 'pf.fan') : ''].filter(Boolean).join(' · '))
function followed(st: FollowState) {
  const f = card.value?.follow
  if (f) Object.assign(f, { followed: st.followed, follows_me: !!st.follows_me, followers: st.followers, starred: st.followed && !!f.starred })
}

function page() { emit('close'); void router.push(`/u/${encodeURIComponent(props.handle)}`) }
function go(to: string) { emit('close'); void router.push(to) }
async function block() {
  const c = card.value
  if (!c || busy.value) return
  const on = !c.blocked
  if (on && !confirm(t('pz.block_confirm'))) return
  busy.value = true
  try {
    await blockPerson(props.handle, on)
    if (on) blocked(props.handle); else unblocked(props.handle) // the lists kept underneath
    emit('note', t(on ? 'pz.blocked' : 'pz.unblocked'))
    await load()
  } catch (e) { error.value = plazaError(e) } finally { busy.value = false }
}
const sendReport = (reason: string, note: string) => reportPerson(props.handle, reason, note)
// 私聊: the chat with them, begun if there is none; nothing is sent yet
async function chat() {
  if (busy.value) return
  busy.value = true; error.value = ''
  try {
    const r = await startDM(props.handle)
    emit('close')
    void router.push(dmPath(r.id))
  } catch (e) { error.value = dmError(e) } finally { busy.value = false }
}
// ---- the reader's contacts ----
const naming = ref<string | null>(null), nameBox = ref<HTMLInputElement | null>(null)
async function contact(on: boolean) {
  const c = card.value
  if (!c?.contact || busy.value) return
  if (!on && !confirm(t('ct.remove_q', { name: remark.value || name.value }))) return
  busy.value = true; error.value = ''; naming.value = null
  try { c.contact = await setContact(props.handle, { on }); emit('note', t(on ? 'ct.add_done' : 'ct.remove_done')) } catch (e) { error.value = contactError(e) } finally { busy.value = false }
}
function editName() { naming.value = remark.value; void nextTick(() => nameBox.value?.focus()) }
async function saveName() {
  const c = card.value
  if (!c?.contact || naming.value === null || busy.value) return
  busy.value = true; error.value = ''
  try { c.contact = await setContact(props.handle, { remark: naming.value }); naming.value = null; emit('note', t('ct.remark_done')) } catch (e) { error.value = contactError(e) } finally { busy.value = false }
}
// 私聊 an account of the platform (docs/OPS_API_DESIGN.md YY52)
async function opsChat() {
  if (busy.value) return
  busy.value = true; error.value = ''
  try {
    const r = await startOpsChat(props.handle)
    emit('close')
    void router.push(opsChatPath(r.id))
  } catch (e) { error.value = opsChatError(e) } finally { busy.value = false }
}
</script>

<template>
  <ProfileSheet v-if="!reporting" testid="person-card" :label="remark || name" :inline="inline" @close="emit('close')">
    <div class="pf-who" :data-handle="handle">
      <span class="pf-ava" :class="tone" :style="lvRing(card?.lv)"><img v-if="pic" :src="pic" alt="" /><template v-else>{{ [...(remark || name)][0] ?? '' }}</template></span>
      <span class="pf-nm"><b><span data-testid="pf-name">{{ remark || name }}</span><em v-if="card?.contact?.mutual" class="pf-tag" data-testid="pf-mutual">{{ t('ct.mutual') }}</em><LevelBadge :lv="card?.lv" /><OpsBadge :tag="card?.ops" page /></b><small v-if="sub" data-testid="pf-sub">{{ sub }}</small></span>
    </div>
    <!-- an account of the platform: said whatever its label (docs/OPS_API_DESIGN.md YY13) -->
    <p v-if="card?.ops" class="pf-ops" data-testid="pf-ops">{{ t('ops.card_line') }} · <router-link :to="opsAboutPath" @click="emit('close')">{{ t('ops.about_link') }} ›</router-link></p>
    <div v-if="error" class="banner bad small" style="margin-top:10px" data-testid="pf-error">{{ error }}</div>
    <template v-if="card">
      <p v-if="card.bio" class="pf-bio" data-testid="pf-bio">“{{ card.bio }}”</p>
      <p v-if="card.member && card.hidden_here" class="pf-foot" style="text-align:start" data-testid="pf-hidden-here">{{ t('pf.hidden_here') }}</p>
      <div v-if="!card.mine && (card.contact?.in || card.groups?.length || !card.hidden)" class="pf-rows">
        <form v-if="card.contact?.in && naming !== null" @submit.prevent="saveName">
          <input ref="nameBox" v-model="naming" :maxlength="REMARK_MAX" :placeholder="t('ct.remark_ph')" :aria-label="t('ct.remark')" data-testid="pf-remark-input" @keydown.esc.stop.prevent="naming = null" />
          <button :disabled="busy" data-testid="pf-remark-save">{{ t('save') }}</button></form>
        <button v-else-if="card.contact?.in" type="button" data-testid="pf-remark" @click="editName"><b>{{ t('ct.remark') }}</b><span>{{ remark || t('ct.remark_add') }} ›</span></button>
        <div v-if="card.groups?.length" data-testid="pf-groups"><b>{{ t('ct.shared') }}</b><span>{{ card.groups.join('、') }}</span></div>
        <button v-if="!card.hidden" type="button" data-testid="pf-page" @click="page"><b>{{ t('pf.see_page') }}</b><span>›</span></button>
      </div>
      <!-- a page kept to oneself, or one side blocked the other: the name and the picture only -->
      <div v-if="card.hidden" class="pf-lock" data-testid="pf-hidden">
        <svg viewBox="0 0 24 24" width="30" height="30" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M7 10.5V8a5 5 0 0 1 10 0v2.5M5.5 10.5h13v10h-13zM12 14.5v2.5" /></svg>
        <b>{{ card.blocked ? t('pz.you_blocked') : t('pz.no_page') }}</b>
      </div>
      <template v-else>
        <ThumbStrip :label="t(card.mine ? 'pf.my_posts' : 'pf.ta_posts')" :count="card.posts" :thumbs="card.thumbs" @open="page" />
        <p v-if="card.visibility === 'month'" class="pf-foot" style="text-align:start;margin-top:4px">{{ t('pf.month_note') }}</p>
      </template>
      <template v-if="card.mine">
        <button v-if="!card.hidden" type="button" class="pf-btn" data-testid="pf-page" @click="page">{{ t('pf.my_page') }}</button>
        <div class="pf-btns">
          <button type="button" class="pf-btn line" data-testid="pf-edit" @click="go('/me/profile')">{{ t('pz.edit_profile') }}</button>
          <button type="button" class="pf-btn line" data-testid="pf-privacy" @click="go('/me/privacy')">{{ t('pz.privacy') }}</button>
        </div>
        <p class="pf-foot">{{ t('pf.mine_note') }}</p>
      </template>
      <template v-else>
        <!-- follow, keep, write: one row (docs/CONTACTS_DESIGN.md mockup 06) -->
        <div class="pf-trio">
          <FollowButton v-if="!card.hidden && card.follow?.can" kind="person" :id="handle" :name="name" :followed="card.follow.followed" :follows-me="card.follow.follows_me" :starred="card.follow.starred"
            :closed="card.follow.can === 'closed'" source="card" menu up wide quiet @change="followed" @star="on => { if (card?.follow) card.follow.starred = on }" @said="s => emit('note', s)" />
          <!-- on the reader's own list: nobody is asked or told (LX2) -->
          <template v-if="card.contact && !card.blocked">
            <span v-if="card.contact.in" class="pf-btn in" data-testid="pf-contact-in">{{ t('ct.added') }}</span>
            <button v-else type="button" class="pf-btn line" :disabled="busy" data-testid="pf-contact-add" @click="contact(true)">{{ t('ct.add') }}</button>
          </template>
          <button v-if="card.ops && !card.blocked" type="button" class="pf-btn" :disabled="busy" data-testid="pf-ops-chat" @click="opsChat">
            <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 5.5h16v11H9.500L5.500 20v-3.500H4z" /></svg>
            {{ t('oc.go') }}</button>
          <button v-else-if="card.dm?.can" type="button" class="pf-btn" :disabled="busy" data-testid="pf-chat" @click="chat">
            <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 5.5h16v11H9.500L5.500 20v-3.500H4z" /></svg>
            {{ t('dm.go') }}</button>
          <button v-else-if="card.dm?.why === 'meetup_pre'" type="button" class="pf-btn line" disabled data-testid="pf-chat-pre">🔒 {{ t('dm.go') }}</button>
        </div>
        <p v-if="!card.ops && card.dm?.why === 'off'" class="pf-foot" data-testid="pf-chat-off">{{ t('dm.off') }}</p>
        <p v-else-if="!card.ops && card.dm?.why === 'meetup_pre'" class="pf-foot">{{ t('dm.w.meetup_pre') }}</p>
        <div class="pf-acts">
          <template v-if="card.member">
            <button v-if="card.hidden_here" type="button" data-testid="pf-unhide" @click="emit('unhide')">{{ t('pf.unhide_msgs') }}</button>
            <button v-else type="button" data-testid="pf-hide" @click="emit('hide')">{{ t('pf.hide_msgs') }}</button>
          </template>
          <button v-if="card.contact?.in" type="button" :disabled="busy" data-testid="pf-contact-remove" @click="contact(false)">{{ t('ct.remove') }}</button>
          <button type="button" data-testid="pf-report" @click="reporting = true">{{ t('pf.report') }}</button>
          <button type="button" class="bad" :disabled="busy" data-testid="pf-block" @click="block">{{ t(card.blocked ? 'pf.unblock' : 'pf.block') }}</button>
        </div>
        <!-- what the place it was opened from adds: a group's owner managing its member -->
        <slot />
        <p v-if="!card.ops" class="pf-foot">{{ t('pf.no_dm') }}</p>
      </template>
    </template>
  </ProfileSheet>
  <GroupReport v-else :title="t('pz.report_page')" :send="sendReport" :extra="[PERSON_REASON]" @close="reporting = false" @done="reporting = false; emit('note', t('grp.report_done')); emit('close')" />
</template>
