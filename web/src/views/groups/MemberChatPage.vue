<script setup lang="ts">
// A private chat with a group mate (docs/USER_GROUP_DESIGN.md §21): who it is
// with and the group the two share, the messages, a picture. Before the other
// answers only a few messages go: the line over the box counts them down, and
// says why the box is closed when it is. Blocking and reporting are in the
// chat itself (jobs/DealChat.vue). Hints of new messages come over the
// customer's stream; the page reads itself again.
import { computed, defineAsyncComponent, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { t } from '../../i18n'
import { useLive } from '../../live'
import { dmError, dmOf, dmSide, dmWaitText, sendDMPhoto, type DMView } from '../../dm'
import { personPath, postPhoto } from '../../plaza'
import { avatarOf } from '../../posts'
import { clientId } from '../../riderChat'
import DealChat from '../jobs/DealChat.vue'
import { aboutPath, showAbout } from '../../im/pane'
import { cached, keep } from '../../im/local'
import MePage from '../me/MePage.vue'
import '../../im/payTool'

// 让 TA 付款 (docs/PAY_FOR_ME_DESIGN.md §4.2): down only once it is asked for
const PayAskOrders = defineAsyncComponent(() => import('../payfor/PayAskOrders.vue'))

const props = defineProps<{ id: string }>()
const router = useRouter()
const id = Number(props.id)
const at = dmSide(id)
const v = ref<DMView | null>(null)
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
const writable = computed(() => !!v.value && v.value.open && !blocked.value && !v.value.wait)
// the words over the box: why it is closed, or how many more may go
const wait = computed(() => v.value && !blocked.value ? dmWaitText(v.value) : '')
const left = computed(() => v.value && writable.value && v.value.left >= 0 ? v.value.left : -1)
const empty = computed(() => !!v.value && !v.value.messages.length)
const asking = ref(false)
const say = (s: string) => { note.value = s; window.setTimeout(() => { note.value = '' }, 3200) }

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
  <MePage :title="v ? v.other.name : t('dm.title')" back="/messages" class="ug-page">
    <template #right><a class="btn link small ab-open" :href="aboutPath('dm', id)" :aria-label="t('ix.ab_title')" :title="t('ix.ab_title')" data-testid="chat-who" @click.prevent="showAbout(router, 'dm', id)">
      <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="9" /><path d="M12 11v6M12 7.5v.5" /></svg></a></template>
    <div v-if="error" class="banner bad" data-testid="dm-error">{{ error }}</div>
    <div v-if="!v" class="muted">{{ error ? '' : t('loading') }}</div>
    <template v-else>
      <div class="card who" data-testid="dm" :data-left="v.left" :data-wait="v.wait || ''">
        <component :is="v.other.handle ? 'router-link' : 'span'" :to="v.other.handle ? personPath(v.other.handle) : undefined" class="face" data-testid="dm-face">
          <img v-if="pic" :src="pic" alt="" class="ava" /><span v-else class="ava ph">{{ [...v.other.name][0] }}</span>
        </component>
        <span class="grow"><b data-testid="dm-name">{{ v.other.name }}</b>
          <small v-if="v.group" class="muted" data-testid="dm-group">{{ t(v.group_kind === 'fan' ? 'dm.from_fan' : 'dm.from_own', { name: v.group }) }}</small>
          <small v-else class="muted" :data-testid="v.mutual ? 'dm-mutual' : undefined">{{ t(v.mutual ? 'dm.from_follow' : 'dm.tag') }}</small></span>
      </div>
      <div class="card chat">
        <p v-if="empty && writable" class="hello muted small" data-testid="dm-hello">{{ t('dm.hello') }}</p>
        <DealChat :deal="v" side="customer" :at="at" :draft-key="`dm:${id}`" :typing-key="`dm:${id}`" :locked="!!v.wait" :error-of="dmError" :title="v.other.name" @changed="load" />
        <div v-if="wait" class="banner info small" data-testid="dm-wait" :data-why="v.wait">{{ wait }}</div>
        <p v-else-if="left >= 0" class="left small muted" data-testid="dm-left">{{ left === v.first ? t('dm.first_note', { n: v.first }) : t('dm.left', { n: left }) }}</p>
        <div v-if="writable" class="tools">
          <label class="tool" data-testid="dm-photo"><input type="file" accept="image/*" hidden data-testid="dm-photo-input" :disabled="busy" @change="addPhoto" />🖼 <span>{{ t('dm.photo') }}</span></label>
          <button v-if="v.other.handle" data-help="dm-payask" type="button" class="tool" data-testid="dm-payask" @click="asking = true">💰 <span>{{ t('dfc.plus') }}</span></button>
        </div>
      </div>
      <p class="small muted pr">{{ t('dm.safety') }}</p>
    </template>
    <PayAskOrders v-if="asking && v" :to="{ handle: v.other.handle }" :name="v.other.name" @close="asking = false" @sent="load" />
    <div v-if="note" class="lnote" role="status" data-testid="dm-note">{{ note }}</div>
  </MePage>
</template>

<style scoped>
.who { display: flex; align-items: center; gap: 10px; }
.face { flex: none; text-decoration: none; }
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
.pr { text-align: center; line-height: 1.6; }
.lnote { position: fixed; left: 50%; bottom: calc(86px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 95; max-width: calc(100% - 32px); background: rgba(30, 20, 14, .88); color: #fff; padding: 9px 16px; border-radius: 10px; font-size: 14px; }
</style>
