<script setup lang="ts">
// 运营号私聊 (docs/OPS_API_DESIGN.md §9.2, YY51–YY59, mockup 06): the
// customer's conversation with an account of the platform. The line at the
// top says who it is whatever the account's label (YY12a): "对方是河马平台
// 的运营账号 · 关于运营号". A model's words carry "AI 回复", its first ones
// say so (DealChat.vue); "转人工" passes it to the platform's people;
// "不再接收运营号消息" turns off the switch of YY18. Blocking and reporting
// are in the chat itself; hints of new messages come over the customer's
// stream.
import { computed, onMounted, ref } from 'vue'
import { locale, t } from '../../i18n'
import { useLive } from '../../live'
import { personPath, postPhoto } from '../../plaza'
import { avatarOf } from '../../posts'
import { clientId } from '../../riderChat'
import { sendDeal } from '../../jobs'
import { opsAboutPath } from '../../ops'
import { opsChatError, opsChatOf, opsChatSide, opsChatsOff, sendOpsChatPhoto, type OpsChatView } from '../../opsChat'
import DealChat from '../jobs/DealChat.vue'
import OpsBadge from './OpsBadge.vue'
import { cached, keep } from '../../im/local'
import MePage from '../me/MePage.vue'

const props = defineProps<{ id: string }>()
const id = Number(props.id)
const at = opsChatSide(id)
const v = ref<OpsChatView | null>(null)
const error = ref(''), busy = ref(false), note = ref('')

async function load() {
  try { v.value = await opsChatOf(id); error.value = ''; void keep('ops:' + id, JSON.parse(JSON.stringify(v.value))) } catch (e) { error.value = opsChatError(e) }
}
const ready = ref(false)
// as this device kept it, at once; then the server's (docs/IM_UX_DESIGN.md §8)
onMounted(async () => {
  const kept = await cached<OpsChatView>('ops:' + id)
  if (kept && !v.value) v.value = kept
  await load(); ready.value = true
  live.reconnect()
})
// a hint about another conversation reads nothing here; one that is well is not asked by the clock (docs/IM_PERF_DESIGN.md LT7)
const live = useLive(() => ready.value ? '/customer/events' : null, load, { quiet: true, told: () => !error.value, whole: 2 * 60_000, about: c => c === `ops:${id}` })

const pic = computed(() => v.value ? avatarOf(v.value.other) : '')
const writable = computed(() => !!v.value && v.value.open && !v.value.blocked && !v.value.blocked_me)
const empty = computed(() => !!v.value && !v.value.messages.length)
const say = (s: string) => { note.value = s; window.setTimeout(() => { note.value = '' }, 3200) }

async function addPhoto(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || busy.value) return
  busy.value = true
  try {
    const p = await postPhoto(file).catch(() => { throw new Error(t('oc.e.photo')) })
    await sendOpsChatPhoto(id, p, clientId())
  } catch (e) { say(opsChatError(e)) }
  await load()
  busy.value = false
}
// "转人工": said in the reader's language; the server knows each of them (ops_chat.go opsHumanWords)
async function human() {
  if (busy.value) return
  busy.value = true
  try { await sendDeal(at, t('oc.human'), clientId(), locale.value) } catch (e) { say(opsChatError(e)) }
  await load()
  busy.value = false
}
async function off() {
  if (busy.value || !confirm(t('oc.off_q'))) return
  busy.value = true
  try { await opsChatsOff(); say(t('oc.off_done')) } catch (e) { say(opsChatError(e)) }
  busy.value = false
}
</script>

<template>
  <MePage :title="v ? v.other.name : t('oc.title')" back="/messages" class="ug-page">
    <div v-if="error" class="banner bad" data-testid="oc-error">{{ error }}</div>
    <div v-if="!v" class="muted">{{ error ? '' : t('loading') }}</div>
    <template v-else>
      <div class="card who" data-testid="ops-chat-page" :data-human="v.human ? '1' : ''">
        <component :is="v.other.handle ? 'router-link' : 'span'" :to="v.other.handle ? personPath(v.other.handle) : undefined" class="face">
          <img v-if="pic" :src="pic" alt="" class="ava" /><span v-else class="ava ph">{{ [...v.other.name][0] }}</span>
        </component>
        <span class="grow"><b><span data-testid="oc-name">{{ v.other.name }}</span><OpsBadge :tag="v.other.ops" /></b>
          <small class="muted" data-testid="oc-sub">{{ t(v.human ? 'oc.sub_human' : 'oc.sub') }}</small></span>
      </div>
      <div class="card chat">
        <!-- whatever the label: who this is (YY12a, YY51) -->
        <p class="who-note" data-testid="oc-note">{{ t('oc.note') }} · <router-link :to="opsAboutPath" data-testid="oc-about">{{ t('ops.about_link') }}</router-link></p>
        <p v-if="empty && writable" class="hello muted small">{{ t('oc.hello') }}</p>
        <DealChat :deal="v" side="customer" :at="at" :draft-key="`ops:${id}`" :typing-key="`ops:${id}`" :error-of="opsChatError" :title="v.other.name" @changed="load" />
        <div v-if="writable" class="tools">
          <button v-if="!v.human && !empty" type="button" class="chip" :disabled="busy" data-testid="oc-human" @click="human">{{ t('oc.human') }}</button>
          <button type="button" class="chip" :disabled="busy" data-testid="oc-off" @click="off">{{ t('oc.off') }}</button>
          <span class="grow2"></span>
          <label class="tool" data-testid="oc-photo"><input type="file" accept="image/*" hidden data-testid="oc-photo-input" :disabled="busy" @change="addPhoto" />🖼 <span>{{ t('oc.photo') }}</span></label>
        </div>
      </div>
      <p class="small muted pr">{{ t('oc.safety') }}</p>
    </template>
    <div v-if="note" class="lnote" role="status" data-testid="oc-toast">{{ note }}</div>
  </MePage>
</template>

<style scoped>
.who { display: flex; align-items: center; gap: 10px; }
.face { flex: none; text-decoration: none; }
.ava { width: 42px; height: 42px; border-radius: 50%; object-fit: cover; display: block; }
.ava.ph { display: grid; place-items: center; background: #6d4fa0; color: #fff; font-size: 17px; }
.grow { flex: 1; min-width: 0; display: grid; gap: 2px; }
.grow b { font-weight: 600; font-size: 15px; display: flex; align-items: center; min-width: 0; }
.grow b > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.grow small { font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.chat { display: grid; gap: 8px; }
.who-note { margin: 0 auto; max-width: 92%; text-align: center; font-size: 12px; line-height: 1.6; color: #7a6a58; background: #f3ece2; border-radius: 8px; padding: 6px 12px; }
.who-note a { color: #5b2fa6; font-weight: 600; }
.hello { text-align: center; margin: 4px 0 0; }
.tools { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; border-top: 1px solid #f0e6d8; padding-top: 8px; }
.chip { border: 1px solid #d9cbb8; background: #fff; color: #5a4632; border-radius: 999px; padding: 4px 12px; font: inherit; font-size: 13px; cursor: pointer; }
.chip:disabled { opacity: .6; cursor: default; }
.grow2 { flex: 1; }
.tool { display: flex; align-items: center; gap: 4px; border: 0; background: none; color: #6b5a48; font: inherit; font-size: 14px; cursor: pointer; padding: 2px 0; }
.pr { text-align: center; line-height: 1.6; }
.lnote { position: fixed; left: 50%; bottom: calc(86px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 95; max-width: calc(100% - 32px); background: rgba(30, 20, 14, .88); color: #fff; padding: 9px 16px; border-radius: 10px; font-size: 14px; }
</style>
