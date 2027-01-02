<script setup lang="ts">
// A private chat with a group mate (docs/USER_GROUP_DESIGN.md §21): who it is
// with and the group the two share, the messages, a picture. Before the other
// answers only a few messages go: the line over the box counts them down, and
// says why the box is closed when it is. Blocking and reporting are in the
// chat itself (jobs/DealChat.vue). Someone who is no contact and was not
// answered yet, 陌生消息 (docs/CONTACTS_DESIGN.md §6, mockup 02), is first
// told of: who they are, and to be taken, let be or blocked. Hints of new messages come over the
// customer's stream; the page reads itself again.
import { computed, defineAsyncComponent, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { intlTag, t } from '../../i18n'
import { useLive } from '../../live'
import { dmError, dmOf, dmSide, dmWaitText, sendDMPhoto, type DMView } from '../../dm'
import { contactError, leaveDM, onContacts, setContact, takeDM } from '../../people'
import { blockDeal } from '../../jobs'
import { personPath, postPhoto } from '../../plaza'
import { avatarOf } from '../../posts'
import { clientId } from '../../riderChat'
import DealChat from '../jobs/DealChat.vue'
import { aboutPath, showAbout } from '../../im/pane'
import { cached, keep, touched } from '../../im/local'
import MePage from '../me/MePage.vue'
import { lazyPart } from '../../lazyPart'
import '../../im/payTool'

const PersonCard = lazyPart(() => import('../profile/PersonCard.vue'))
// 让 TA 付款 (docs/PAY_FOR_ME_DESIGN.md §4.2): down only once it is asked for
const PayAskOrders = defineAsyncComponent(() => import('../payfor/PayAskOrders.vue'))

const props = defineProps<{ id: string }>()
const router = useRouter()
const id = Number(props.id)
const at = dmSide(id)
const v = ref<DMView | null>(null)
const card = ref(false) // their card, as from a group: the name for them, the contacts, their page
const error = ref(''), busy = ref(false), note = ref('')

async function load() {
  try { v.value = await dmOf(id); error.value = ''; void keep('dm:' + id, JSON.parse(JSON.stringify(v.value))) } catch (e) { error.value = dmError(e) }
}
const ready = ref(false)
// as this device kept it, at once; then the server's (docs/IM_UX_DESIGN.md §8)
onMounted(async () => {
  const kept = await cached<DMView>('dm:' + id)
  if (kept && !v.value) v.value = kept
  await load(); ready.value = true
  // the stream opens once the page is read: useLive asked before that and
  // heard nothing (the page only read itself every 30 s)
  live.reconnect()
})
// a hint about another conversation reads nothing here; one that is well is not asked by the clock (docs/IM_PERF_DESIGN.md LT7)
const live = useLive(() => ready.value ? '/customer/events' : null, load, { quiet: true, told: () => !error.value, whole: 2 * 60_000, about: c => c === `dm:${id}` })

const pic = computed(() => v.value ? avatarOf(v.value.other) : '')
const blocked = computed(() => !!v.value && (v.value.blocked || v.value.blocked_me))
// not taken yet: it is read, and nothing is written before one of the three buttons
const stranger = computed(() => blocked.value ? undefined : v.value?.stranger)
const writable = computed(() => !!v.value && v.value.open && !blocked.value && !v.value.wait && !v.value.stranger)
const name = computed(() => v.value ? v.value.contact?.remark || v.value.other.name : '')
// words alone go until the other has taken the chat: the video button goes too
const deal = computed(() => v.value?.text_only ? { ...v.value, video: false } : v.value)
// the words over the box: why it is closed, or how many more may go
const wait = computed(() => v.value && !blocked.value ? dmWaitText(v.value) : '')
const left = computed(() => v.value && writable.value && v.value.left >= 0 ? v.value.left : -1)
const empty = computed(() => !!v.value && !v.value.messages.length)
const asking = ref(false)
const say = (s: string) => { note.value = s; window.setTimeout(() => { note.value = '' }, 3200) }

// ---- someone who is no contact ----
const joined = computed(() => {
  const [y, m] = (stranger.value?.joined ?? '').split('-').map(Number)
  return y && m ? new Date(y, m - 1, 1).toLocaleDateString(intlTag(), { year: 'numeric', month: 'long' }) : ''
})
const taken = ref(false) // just now: the line that offers to keep them
const AWAY = '/messages?view=strangers'
async function take() {
  if (busy.value) return
  busy.value = true
  try { await takeDM(id); taken.value = true; await load(); touched() } catch (e) { say(dmError(e)) }
  busy.value = false
}
async function leave(block = false) {
  if (busy.value || (block && !confirm(t('dl.block_confirm')))) return
  busy.value = true
  try { await (block ? blockDeal(at, true) : leaveDM(id)); touched(); void router.replace(AWAY) } catch (e) { say(dmError(e)) }
  busy.value = false
}
// ---- the reader's contacts ----
const addable = computed(() => !!v.value?.contact && !v.value.contact.in && !!v.value.other.handle && !blocked.value && !v.value.stranger)
async function add() {
  const h = v.value?.other.handle
  if (!h || busy.value) return
  busy.value = true
  try { await setContact(h, { on: true }); taken.value = false; say(t('ct.add_done')) } catch (e) { say(contactError(e)) }
  busy.value = false
}
// put on the list or named elsewhere on the page (the information column)
onBeforeUnmount(onContacts(() => { void load() }))

async function addPhoto(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || busy.value) return
  busy.value = true
  try {
    const p = await postPhoto(file).catch(() => { throw new Error(t('dm.e.photo')) })
    await sendDMPhoto(id, p, clientId())
  } catch (e) { say(dmError(e)) }
  await load()
  busy.value = false
}
</script>

<template>
  <MePage :title="v ? name : t('dm.title')" :back="v?.stranger ? AWAY : '/messages'" active="messages" class="ug-page" :class="{ asked: !!stranger }">
    <template #right><a v-if="!stranger" class="btn link small ab-open" :href="aboutPath('dm', id)" :aria-label="t('ix.ab_title')" :title="t('ix.ab_title')" data-testid="chat-who" @click.prevent="showAbout(router, 'dm', id)">
      <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="9" /><path d="M12 11v6M12 7.5v.5" /></svg></a></template>
    <div v-if="error" class="banner bad" data-testid="dm-error">{{ error }}</div>
    <div v-if="!v" class="muted">{{ error ? '' : t('loading') }}</div>
    <template v-else>
      <div v-if="taken && addable" class="strip" data-testid="dm-strip"><span>{{ t('ct.s_strip') }}</span>
        <button type="button" class="btn small" :disabled="busy" data-testid="dm-strip-add" @click="add">{{ t('ct.add') }}</button>
        <button type="button" class="x" :aria-label="t('close')" @click="taken = false">×</button></div>
      <!-- who they are, before they are taken -->
      <div v-if="stranger" class="card about" data-testid="dm-stranger">
        <span class="face"><img v-if="pic" :src="pic" alt="" class="ava big" /><span v-else class="ava ph big">{{ [...v.other.name][0] }}</span></span>
        <b data-testid="dm-name">{{ v.other.name }}<em v-if="stranger.new" class="new" data-testid="dm-stranger-new">{{ t('ct.s_new') }}</em></b>
        <small class="muted">{{ t('ct.s_not_contact') }}</small>
        <dl>
          <div><dt>{{ t('ct.shared') }}</dt><dd data-testid="dm-stranger-groups">{{ stranger.groups.length ? stranger.groups.join('、') : t('ct.s_no_group') }}</dd></div>
          <div v-if="joined"><dt>{{ t('ct.s_joined') }}</dt><dd>{{ joined }}</dd></div>
          <div v-if="stranger.posts !== undefined"><dt>{{ t('ct.s_posts') }}</dt><dd>{{ t('ct.s_posts_n', { n: stranger.posts }) }}</dd></div>
        </dl>
        <router-link v-if="v.other.handle" :to="personPath(v.other.handle)" class="small" data-testid="dm-stranger-page">{{ t('dm.page') }} ›</router-link>
      </div>
      <p v-if="stranger" class="warn small">⚠ {{ t('ct.s_warn') }}</p>
      <div v-else class="card who" data-testid="dm" :data-left="v.left" :data-wait="v.wait || ''">
        <component :is="v.other.handle ? 'button' : 'span'" :type="v.other.handle ? 'button' : undefined" class="face" :aria-label="v.other.handle ? name : undefined" data-testid="dm-face" @click="card = !!v.other.handle">
          <img v-if="pic" :src="pic" alt="" class="ava" /><span v-else class="ava ph">{{ [...name][0] }}</span>
        </component>
        <span class="grow"><b data-testid="dm-name">{{ name }}</b>
          <small v-if="v.contact?.remark" class="muted" data-testid="dm-nick">{{ t('ct.nick', { name: v.other.name }) }}</small>
          <small v-else-if="v.group" class="muted" data-testid="dm-group">{{ t(v.group_kind === 'fan' ? 'dm.from_fan' : 'dm.from_own', { name: v.group }) }}</small>
          <small v-else class="muted" :data-testid="v.mutual ? 'dm-mutual' : undefined">{{ t(v.mutual ? 'dm.from_follow' : 'dm.tag') }}</small></span>
        <button v-if="addable && !taken" type="button" class="btn small" :disabled="busy" data-testid="dm-contact-add" @click="add">{{ t('ct.add') }}</button>
      </div>
      <div class="card chat">
        <p v-if="empty && writable" class="hello muted small" data-testid="dm-hello">{{ t('dm.hello') }}</p>
        <DealChat :deal="deal!" side="customer" :at="at" :draft-key="`dm:${id}`" :typing-key="`dm:${id}`" :locked="!!v.wait || !!v.stranger" :asking="!!stranger" :error-of="dmError" :title="name" @changed="load" />
        <div v-if="stranger" class="ask" data-testid="dm-ask">
          <small class="muted">{{ t('ct.s_until') }}</small>
          <div><button type="button" class="btn bad" :disabled="busy" data-testid="dm-stranger-block" @click="leave(true)">{{ t('ct.s_block') }}</button>
            <button type="button" class="btn" :disabled="busy" data-testid="dm-stranger-leave" @click="leave()">{{ t('ct.s_leave') }}</button>
            <button type="button" class="btn primary" :disabled="busy" data-testid="dm-stranger-take" @click="take">{{ t('ct.s_take') }}</button></div>
        </div>
        <div v-else-if="wait" class="banner info small" data-testid="dm-wait" :data-why="v.wait">{{ wait }}</div>
        <p v-else-if="left >= 0" class="left small muted" data-testid="dm-left">{{ left === v.first ? t('dm.first_note', { n: v.first }) : t('dm.left', { n: left }) }}</p>
        <p v-if="writable && v.text_only" class="left small muted" data-testid="dm-text-only">{{ t('dm.text_only') }}</p>
        <div v-else-if="writable" class="tools">
          <label class="tool" data-testid="dm-photo"><input type="file" accept="image/*" hidden data-testid="dm-photo-input" :disabled="busy" @change="addPhoto" />🖼 <span>{{ t('dm.photo') }}</span></label>
          <button v-if="v.other.handle" data-help="dm-payask" type="button" class="tool" data-testid="dm-payask" @click="asking = true">💰 <span>{{ t('dfc.plus') }}</span></button>
        </div>
      </div>
      <p v-if="!stranger" class="small muted pr">{{ t('dm.safety') }}</p>
    </template>
    <PersonCard v-if="card && v?.other.handle" :handle="v.other.handle" :name="v.other.name" :avatar="v.other.avatar" @close="card = false; load()" @note="say" />
    <PayAskOrders v-if="asking && v" :to="{ handle: v.other.handle }" :name="name" @close="asking = false" @sent="load" />
    <div v-if="note" class="lnote" role="status" data-testid="dm-note">{{ note }}</div>
  </MePage>
</template>

<style scoped>
.who { display: flex; align-items: center; gap: 10px; }
.face { flex: none; border: 0; padding: 0; background: none; }
button.face { cursor: pointer; }
.ava { width: 42px; height: 42px; border-radius: 50%; object-fit: cover; display: block; }
.ava.ph { display: grid; place-items: center; background: #3e8f73; color: #fff; font-size: 17px; }
.grow { flex: 1; min-width: 0; display: grid; gap: 2px; }
.grow b { font-weight: 600; font-size: 15px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.grow small { font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.chat { display: grid; gap: 8px; }
.hello { text-align: center; margin: 4px 0 0; }
.left { margin: 0; text-align: center; }
.tools { display: flex; gap: 14px; border-top: 1px solid #f0e6d8; padding-top: 8px; }
.tool { display: flex; align-items: center; gap: 4px; border: 0; background: none; color: #6b5a48; font: inherit; font-size: 14px; cursor: pointer; padding: 2px 0; }
.strip { display: flex; align-items: center; gap: 10px; padding: 8px 12px; border-radius: 12px; background: #fbeecb; font-size: 13.5px; }
.strip span { flex: 1; min-width: 0; }
.strip .btn { flex: none; background: #fff; }
.strip .x { border: 0; background: none; font-size: 20px; line-height: 1; color: var(--muted); cursor: pointer; padding: 2px 4px; }
.about { display: grid; justify-items: center; gap: 4px; text-align: center; }
.about > b { font-size: 17px; }
.ava.big { width: 64px; height: 64px; font-size: 25px; }
.new { font-style: normal; font-size: 11.5px; font-weight: 400; background: #eceef1; color: #6b7280; border-radius: 4px; padding: 1px 6px; margin-inline-start: 6px; vertical-align: 2px; }
.about dl { width: 100%; margin: 8px 0 4px; border-top: 1px solid var(--line); }
.about dl > div { display: flex; justify-content: space-between; gap: 14px; padding: 8px 2px; border-bottom: 1px solid #f0e6d7; text-align: start; }
.about dt { flex: none; color: var(--muted); }
.about dd { margin: 0; text-align: end; min-width: 0; overflow-wrap: anywhere; }
.about a { color: var(--red); padding: 4px; }
.warn { margin: 0; padding: 9px 12px; border-radius: 12px; background: #fff3d6; color: #7a5200; line-height: 1.6; }
.ask { display: grid; gap: 8px; border-top: 1px solid #f0e6d8; padding-top: 10px; text-align: center; }
.ask > div { display: flex; flex-wrap: wrap; gap: 8px; }
.ask .btn { flex: 1 1 auto; min-height: 42px; padding: 7px 14px; white-space: nowrap; }
.ask .btn.primary { flex: 2 1 auto; }
.ask .btn.bad { color: var(--red); }
/* on a wide screen who they are stands on the right, where the information of a chat is (mockup 05) */
@media (min-width: 1280px) {
  .asked :deep(.mp-body) { grid-template-columns: minmax(0, 1fr) 320px; gap: 12px 20px; }
  .asked .about { grid-column: 2; grid-row: 1 / span 3; align-self: start; }
  .asked .warn, .asked .chat { grid-column: 1; }
}
@media (min-width: 768px) { .ask > div { width: 100%; max-width: 460px; margin: 0 auto; } }
.pr { text-align: center; line-height: 1.6; }
.lnote { position: fixed; left: 50%; bottom: calc(86px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 95; max-width: calc(100% - 32px); background: rgba(30, 20, 14, .88); color: #fff; padding: 9px 16px; border-radius: 10px; font-size: 14px; }
</style>
