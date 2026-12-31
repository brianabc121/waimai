<script setup lang="ts">
// The customer's chat with platform support.
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { cached, keep, touched } from '../../im/local'
import { useHeading } from '../../im/heading'
import { offline } from '../../im/outbox'
import { aboutPath, inPane, showAbout } from '../../im/pane'
import { customerTyping, typingOf, typingText } from '../../im/typing'
import { useLive } from '../../live'
import ConvFindBar from '../im/ConvFindBar.vue'
import { caughtUp, customerSupport, customerSupportRead, type SupportChat } from '../../chat'
import { setupChatPush } from '../../webpush'
import { countSoon } from '../../inboxBadge'
import { platformInfo, type PlatformInfo } from '../me/me'
import ChatPane from './ChatPane.vue'
import AssistBar from './AssistBar.vue'
import OfficialBadge from '../im/OfficialBadge.vue'
import OfficialCard from '../profile/OfficialCard.vue'
import '../profile/pfStrings'
import PresenceText from '../im/PresenceText.vue'
import { clipView, currentClip } from '../../cardClip'
import './chatpage.css'
import '../im/im.css'

const route = useRoute(), router = useRouter()
const info = ref<SupportChat | null>(null), platform = ref<PlatformInfo | null>(null)
const error = ref('')
const pane = ref<InstanceType<typeof ChatPane> | null>(null)
const heading = useHeading(() => load().then(() => { if (info.value) caughtUp(info.value.peer, info.value.last_id ?? 0) }), () => !!info.value?.orders.some(o => o.open))
const again = () => heading.soon()

async function load() {
  try {
    const v = await customerSupport()
    info.value = v
    void keep('info:support', v) // the plain answer: a reactive copy cannot be stored
  } catch (e) {
    // without signal the heading this device kept (§8)
    const kept = offline(e) && !info.value ? await cached<NonNullable<typeof info.value>>('info:support') : null
    if (kept) info.value = kept
    else if (!(offline(e) && info.value)) error.value = (e as Error).message
  }
}
onMounted(async () => {
  if (!(await loadCustomer())) { await router.replace(loginRoute(route.fullPath)); return }
  document.title = t('sp.title')
  void platformInfo().then(p => { platform.value = p }, () => null)
  await load()
  void setupChatPush('customer')
  // the card the customer copied, brought from the messages list (?paste=1)
  await nextTick()
  const c = route.query.paste && info.value ? currentClip() : null
  if (c) pane.value?.pend([c.card], [clipView(c)])
  // words a page wrote for the customer to send, such as the rates page's
  // "数字不对？" (docs/EXCHANGE_RATE_DESIGN.md HL48): in the box, not sent,
  // after what they had begun to write (review bea0966 F06…F11a-11)
  const say = typeof route.query.say === 'string' ? route.query.say.slice(0, 500) : ''
  if (say && info.value) pane.value?.add(say)
  if (route.query.paste || route.query.say) void router.replace({ query: {} })
})
const phone = computed(() => platform.value?.support_phone?.replace(/[^+\d]/g, '') ?? '')
// (a failure goes back to the pane, which reports again: im/seen.ts)
async function seen(to: number) { await customerSupportRead(to); countSoon(); touched() }
// "正在输入…" (§6.14): the platform, or its assistant thinking
const pane2 = inPane()
useLive(() => pane2.value ? null : '/customer/events', () => {})
const theyType = typingOf(() => 'support:0')
// they read or write: they are here, whatever the heading was told before,
// which could stand for two minutes (docs/IM_PERF_DESIGN.md §13)
const there = () => { if (!info.value?.presence?.online) again() }
watch(theyType, who => { if (who && who !== 'bot') there() })
const ping = customerTyping('support', 0)
// searching this conversation (§6.17)
const searching = ref(route.query.search === '1'), note = ref('')
const found = typeof route.query.find === 'string' ? route.query.find : ''
async function goFound(id: string) { if (!(await pane.value?.highlight(id))) note.value = t('ix.find_gone') }
// another message of the same conversation found, while it is open beside the list
watch(() => route.query.find, f => { if (typeof f === 'string' && f && pane.value) void goFound(f) })
function goBack() { if (window.history.state?.back) router.back(); else void router.replace('/messages') }
// the picture opens the platform's card (docs/PROFILE_MOMENTS_DESIGN.md §5.4)
const card = ref(false)
</script>

<template>
  <div class="phone chatpage warm" data-testid="support-page">
    <header class="ch-bar">
      <button :aria-label="t('back')" data-testid="chat-back" @click="goBack">
        <svg class="rtl-flip" viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
      <a class="ch-who" :href="aboutPath('support', 0)" data-testid="chat-who" @click.prevent="showAbout(router, 'support', 0)">
        <span class="ch-ava support ch-tap" role="button" tabindex="0" :aria-label="t('pf.official_ava')" :title="t('pf.official_ava')" data-testid="chat-ava"
          @click.stop.prevent="card = true" @keydown.enter.stop.prevent="card = true">{{ t('sp.ava') }}</span>
        <span class="ch-ttl"><span class="ch-name">{{ t('sp.title') }}<OfficialBadge /></span><small v-if="theyType" class="ix-typing" data-testid="chat-typing">{{ typingText(theyType) }}</small><small v-else-if="info?.presence || platform?.support_hours"><PresenceText :p="info?.presence" who="support" /><template v-if="info?.presence && platform?.support_hours"> · </template><template v-if="platform?.support_hours">{{ t('sp.hours', { h: platform.support_hours }) }}</template></small></span>
      </a>
      <span class="right row"><button v-if="info?.thread_id" class="ch-call" :aria-label="t('ix.find_in')" :title="t('ix.find_in')" data-testid="chat-find" @click="searching = !searching">
        <svg viewBox="0 0 24 24" width="21" height="21" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"><circle cx="11" cy="11" r="6" /><path d="M20 20l-4.5-4.5" /></svg></button>
        <a v-if="phone" class="ch-call" :href="`tel:${phone}`" :aria-label="t('sp.call')" :title="t('sp.call')" data-testid="support-call">
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M6.6 3.5h2.6l1.3 3.6-1.8 1.4a12 12 0 0 0 5.800 5.800l1.4-1.800 3.600 1.300v2.600a2 2 0 0 1-2.200 2A16.500 16.500 0 0 1 4.600 5.700a2 2 0 0 1 2-2.200z" /></svg></a></span>
    </header>
    <ConvFindBar v-if="searching && info?.thread_id" kind="support" :id="0" @go="goFound" @close="searching = false" />
    <div v-if="error" class="banner bad" style="margin:12px">{{ error }}</div>
    <div v-if="note" class="banner info" style="margin:12px" data-testid="chat-note">{{ note }}</div>
    <AssistBar v-if="info" :state="info.assist" support @staff="pane?.say(t('ast.to_support_text'), { ast: 'staff' })" />
    <ChatPane v-if="info" ref="pane" :peer="info.peer" self="customer" :peer-read-id="info.peer_read_id" :title="t('sp.title')" :unread="info.unread" draft-key="support:0" typing-key="support:0" :typing="ping" :find="found || undefined"
      upload-path="/customer/support/images" :orders="info.orders" :empty-text="t('sp.start')" :bot-owner="t('sp.title')" @seen="seen" @activity="again" @there="there" @order="o => o.token && router.push(`/o/${o.token}`)">
      <template #top>
        <div class="ch-tip" data-testid="support-tip">{{ t('sp.tip') }}</div>
        <div v-if="info.assist?.on" class="ch-tip" data-testid="chat-privacy">{{ t(info.assist.remember ? 'ast.privacy_mem_support' : 'ast.privacy') }}</div>
      </template>
    </ChatPane>
    <OfficialCard v-if="card" :hours="platform?.support_hours" @close="card = false" />
  </div>
</template>
