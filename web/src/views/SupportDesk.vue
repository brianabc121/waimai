<script setup lang="ts">
// The store's conversation with platform support. Everyone at the desk shares it.
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../i18n'
import { useLive } from '../live'
import { session } from '../session'
import { connect, describeChat, storeSupport, storeSupportRead, type ChatOrder, type SupportChat } from '../chat'
import '../officeStrings'
import { brandsHere, multiBrand, useBrandPick } from '../brands'
import ChatPane from './chat/ChatPane.vue'
import MemberTag from './chat/MemberTag.vue'
import AssistBar from './chat/AssistBar.vue'
import BrandSeg from './brands/BrandSeg.vue'
import OfficialBadge from './im/OfficialBadge.vue'
import PresenceText from './im/PresenceText.vue'
import { typingAt, typingOf, typingText } from '../im/typing'

const router = useRouter(), route = useRoute()
const bid = session.branchId!
const info = ref<SupportChat | null>(null)
const error = ref(''), readOnly = ref(false)
const pane = ref<InstanceType<typeof ChatPane> | null>(null)
const me = computed(() => ({ uid: session.user!.id, name: session.user!.display_name || session.user!.username }))
// a store with several brands says which brand it writes about; 0 is the whole store
const { pick: brandPick } = useBrandPick('support', brandsHere, true)

async function load() {
  try { info.value = await storeSupport(bid) } catch (e) { error.value = (e as Error).message }
}
// the store's events also say when the platform has read or answered
useLive(() => `/merchant/branches/${bid}/events`, load, { quiet: true, aside: true, about: c => c === 'support' })
onMounted(async () => {
  try { await connect(`desk:${bid}`) } catch (e) {
    const code = (e as { code?: string }).code
    if (code === 'READ_ONLY') readOnly.value = true
    else error.value = describeChat(code ?? 'CHAT_DOWN')
  }
})
// the platform looking at the store's page reads nothing (docs/READ_RECEIPT_DESIGN.md §4)
async function seen(to: number) { if (!readOnly.value) await storeSupportRead(bid, to) }
const blocked = computed(() => readOnly.value ? t('admin_viewing') : '')
// a sentence another page wrote for the owner ("I would like the store
// membership", docs/STICKER_DESIGN.md §7.4): in the box, sent only when they tap send
watch(pane, p => {
  const say = typeof route.query.say === 'string' ? route.query.say : ''
  if (!p || !say) return
  p.put(say.slice(0, 200))
  void router.replace({ query: { ...route.query, say: undefined } })
})
// the platform writes, or its assistant thinks (docs/IM_UX_DESIGN.md §6.14)
const theyType = typingOf(() => 'support:0')
function openOrder(o: ChatOrder) { void router.push({ path: '/merchant/orders', query: { order: o.id } }) }
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page spd-page">
    <div class="ox-head">
      <div><h1>{{ t('msg.platform') }}</h1><p class="ox-sub">{{ t('ox.sp.sub') }}</p></div>
    </div>
  <div class="spd-body">
  <div class="spd" data-testid="store-support">
    <header class="spd-head">
      <span class="spd-ava">{{ t('sp.ava') }}</span>
      <span class="grow"><b>{{ t('sp.title') }} <OfficialBadge /></b><span v-if="theyType" class="small ix-typing" data-testid="chat-typing">{{ typingText(theyType) }}</span><span v-else class="small muted"><template v-if="info?.presence"><PresenceText :p="info.presence" who="support" /> · </template>{{ t('ox.sp.shared') }}</span></span>
      <MemberTag />
    </header>
    <div v-if="multiBrand()" class="spd-brands" data-testid="support-brand">
      <span class="small muted">{{ t('sp.about_brand') }}</span>
      <BrandSeg v-model="brandPick" :brands="brandsHere()" all :all-label="t('sp.whole_store')" />
    </div>
    <div v-if="error" class="banner bad" style="margin:12px" data-testid="support-error">{{ error }}</div>
    <AssistBar v-if="info" :state="info.assist" support :blocked="!!blocked" @staff="pane?.say(t('ast.to_support_text'), { ast: 'staff' })" />
    <div v-if="info?.assist?.on" class="spd-ai" data-testid="chat-privacy">{{ t('ast.privacy') }}</div>
    <ChatPane v-if="info" ref="pane" :peer="info.peer" self="store" :branch-id="`desk:${bid}`" :staff="me" :peer-read-id="info.peer_read_id" :blocked="blocked" desk :title="t('sp.title')"
      :upload-path="`/merchant/branches/${bid}/support/images`" :orders="info.orders" :empty-text="t('sp.store_start')"
      :brand="brandPick || undefined" :brands="brandsHere()" :bot-owner="t('sp.title')"
      typing-key="support:0" :typing="readOnly ? undefined : typingAt(`/merchant/branches/${bid}/support`)"
      @seen="seen" @activity="load" @order="openOrder" />
  </div>
  <aside class="spd-side">
    <div class="ox-panel">
      <h3>{{ t('ox.sp.can') }}</h3>
      <p class="small muted">{{ t('sp.store_tip') }}</p>
      <ul class="spd-list"><li v-for="k in ['account', 'money', 'menu', 'other']" :key="k">{{ t('ox.sp.k.' + k) }}</li></ul>
    </div>
    <div class="ox-tip"><b>{{ t('ox.sp.tip_h') }}</b>{{ t('ox.sp.tip') }}</div>
  </aside>
  </div>
  </div>
  </div>
</template>

<style>
.spd-page { grid-template-rows: auto minmax(0, 1fr); height: calc(100dvh - var(--shell-top, 0px)); }
.spd-body { display: grid; grid-template-columns: minmax(0, 1fr) 280px; gap: 14px; min-height: 0; }
.spd { display: flex; flex-direction: column; min-height: 0; background: #f3ece1; border: 1px solid var(--line); border-radius: 12px; overflow: hidden; }
.spd-ai { flex: none; font-size: 12px; color: #8a7a6c; text-align: center; padding: 4px 12px; background: #f7f1e8; }
.spd-head { flex: none; display: flex; gap: 12px; align-items: center; background: var(--card); border-bottom: 1px solid var(--line); padding: 12px 16px; }
.spd-head .grow { display: grid; gap: 2px; min-width: 0; }
.spd-brands { flex: none; display: flex; gap: 10px; align-items: center; flex-wrap: wrap; background: var(--card); border-bottom: 1px solid var(--line); padding: 8px 16px; }
.spd-side { display: grid; gap: 14px; align-content: start; }
.spd-side h3 { margin-top: 0; }
.spd-list { margin: 8px 0 0; padding-inline-start: 18px; display: grid; gap: 4px; font-size: 14px; }
@media (max-width: 1023px) { .spd-body { grid-template-columns: minmax(0, 1fr); } .spd-side { display: none; } }
@media (max-width: 767px) { .spd-page { padding: 0; gap: 0; } .spd-page .ox-head { padding: 12px; } .spd { border-radius: 0; border-width: 1px 0 0; } }
.spd-ava { width: 40px; height: 40px; border-radius: 12px; background: var(--brand); color: #fff; display: grid; place-items: center; font-weight: 700; flex: none; }
</style>
