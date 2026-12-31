<script setup lang="ts">
// 黄页 站内咨询 (docs/YELLOW_PAGES_DESIGN.md HY13, §22.5): the conversation of
// an entry, the asker's and its keeper's: the entry pinned on top, the
// messages, a picture. A link never goes; words that look like a scam put a
// warning under them for the other side; blocking and reporting are in the
// chat itself (jobs/DealChat.vue). An entry deleted or taken down leaves it
// to be read. Hints of new messages come over the customer's stream.
import { computed, onMounted, ref } from 'vue'
import { t } from '../../i18n'
import { useLive } from '../../live'
import { personPath, postPhoto } from '../../plaza'
import { avatarOf } from '../../posts'
import { clientId } from '../../riderChat'
import { catName, whereText, ypIcon, ypTone } from '../../yp'
import { sendYpChatPhoto, ypChatError, ypChatOf, ypChatSide, type YpChatView } from '../../ypChat'
import DealChat from '../jobs/DealChat.vue'
import { cached, keep } from '../../im/local'
import MePage from '../me/MePage.vue'

const props = defineProps<{ id: string }>()
const id = Number(props.id)
const at = ypChatSide(id)
const v = ref<YpChatView | null>(null)
const error = ref(''), busy = ref(false), note = ref('')

async function load() {
  try { v.value = await ypChatOf(id); error.value = ''; void keep('yp:' + id, JSON.parse(JSON.stringify(v.value))) } catch (e) { error.value = ypChatError(e) }
}
const ready = ref(false)
// as this device kept it, at once; then the server's (docs/IM_UX_DESIGN.md §8)
onMounted(async () => {
  const kept = await cached<YpChatView>('yp:' + id)
  if (kept && !v.value) v.value = kept
  await load(); ready.value = true
  live.reconnect()
})
// a hint about another conversation reads nothing here; one that is well is not asked by the clock (docs/IM_PERF_DESIGN.md LT7)
const live = useLive(() => ready.value ? '/customer/events' : null, load, { quiet: true, told: () => !error.value, whole: 2 * 60_000, about: c => c === `yp:${id}` })

const pic = computed(() => v.value ? avatarOf(v.value.other) : '')
const writable = computed(() => !!v.value && v.value.open && !v.value.blocked && !v.value.blocked_me && !v.value.gone && !v.value.moved)
const empty = computed(() => !!v.value && !v.value.messages.length)
const say = (s: string) => { note.value = s; window.setTimeout(() => { note.value = '' }, 3200) }

async function addPhoto(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || busy.value) return
  busy.value = true
  try {
    const p = await postPhoto(file).catch(() => { throw new Error(t('yp.chat.e.photo')) })
    await sendYpChatPhoto(id, p, clientId())
  } catch (e) { say(ypChatError(e)) }
  await load()
  busy.value = false
}
</script>

<template>
  <MePage :title="v ? v.other.name : t('yp.chat.title')" back="/messages" class="ug-page">
    <div v-if="error" class="banner bad" data-testid="yc-error">{{ error }}</div>
    <div v-if="!v" class="muted">{{ error ? '' : t('loading') }}</div>
    <template v-else>
      <div class="card who" data-testid="yp-chat-page" :data-side="v.side" :data-gone="v.gone ? '1' : ''">
        <component :is="v.other.handle ? 'router-link' : 'span'" :to="v.other.handle ? personPath(v.other.handle) : undefined" class="face">
          <img v-if="pic" :src="pic" alt="" class="ava" /><span v-else class="ava ph">{{ [...v.other.name][0] }}</span>
        </component>
        <span class="grow"><b data-testid="yc-name">{{ v.other.name }}</b>
          <small class="muted">{{ t(v.side === 'asker' ? 'yp.chat.asker' : 'yp.chat.keeper') }}</small></span>
      </div>
      <router-link v-if="!v.gone" :to="`/directory/${v.entry.code}`" class="card pin" data-testid="yc-entry">
        <span class="pi" :style="v.entry.photo ? {} : { background: ypTone(v.entry.category) }"><img v-if="v.entry.photo" v-small="44" :src="v.entry.photo" alt="" /><i v-else>{{ ypIcon(v.entry.category) }}</i></span>
        <span class="grow"><b>{{ v.entry.name }}</b><small class="muted">{{ [catName(v.entry.category), whereText({ ...v.entry, distance_km: undefined })].filter(Boolean).join(' · ') }}</small></span>
        <span class="go">›</span>
      </router-link>
      <div v-else class="card pin gone" data-testid="yc-gone"><span class="grow"><b>{{ v.entry.name }}</b><small>{{ t('yp.chat.gone') }}</small></span></div>
      <div class="card chat">
        <p v-if="v.moved" class="moved small" data-testid="yc-moved">{{ t('yp.chat.moved') }}</p>
        <p v-if="empty && writable" class="hello muted small">{{ t('yp.chat.hello_asker') }}</p>
        <DealChat :deal="v" side="customer" :at="at" :draft-key="`yp:${id}`" :typing-key="`yp:${id}`" :error-of="ypChatError" :title="v.other.name" @changed="load" />
        <div v-if="writable" class="tools">
          <label class="tool" data-testid="yc-photo"><input type="file" accept="image/*" hidden data-testid="yc-photo-input" :disabled="busy" @change="addPhoto" />🖼 <span>{{ t('yp.chat.photo') }}</span></label>
        </div>
      </div>
      <p class="small muted pr">{{ t('yp.chat.safety') }}</p>
    </template>
    <div v-if="note" class="lnote" role="status" data-testid="yc-note">{{ note }}</div>
  </MePage>
</template>

<style scoped>
.who, .pin { display: flex; align-items: center; gap: 10px; }
.face { flex: none; text-decoration: none; }
.ava { width: 42px; height: 42px; border-radius: 50%; object-fit: cover; display: block; }
.ava.ph { display: grid; place-items: center; background: #8a6d4f; color: #fff; font-size: 17px; }
.grow { flex: 1; min-width: 0; display: grid; gap: 2px; }
.grow b { font-weight: 600; font-size: 15px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.grow small { font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pin { text-decoration: none; color: inherit; }
.pin .pi { flex: none; width: 44px; height: 44px; border-radius: 10px; overflow: hidden; display: grid; place-items: center; }
.pin .pi img { width: 100%; height: 100%; object-fit: cover; }
.pin .pi i { font-style: normal; font-size: 24px; }
.pin .go { color: var(--muted); font-size: 20px; }
.pin.gone small { color: #a15c07; white-space: normal; }
.chat { display: grid; gap: 8px; }
.hello { text-align: center; margin: 4px 0 0; }
.moved { margin: 0; color: #a15c07; }
.tools { display: flex; gap: 14px; border-top: 1px solid #f0e6d8; padding-top: 8px; }
.tool { display: flex; align-items: center; gap: 4px; border: 0; background: none; color: #6b5a48; font: inherit; font-size: 14px; cursor: pointer; padding: 2px 0; }
.pr { text-align: center; line-height: 1.6; }
.lnote { position: fixed; left: 50%; bottom: calc(86px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 95; max-width: calc(100% - 32px); background: rgba(30, 20, 14, .88); color: #fff; padding: 9px 16px; border-radius: 10px; font-size: 14px; }
</style>
