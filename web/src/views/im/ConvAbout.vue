<script setup lang="ts">
// A conversation's information (docs/IM_UX_DESIGN.md §6.16, mockup 06): who
// it is with, the big buttons, its pictures, links and cards, the customer's
// orders at the store, mute and pin, report and delete. One page for every
// kind of conversation; what it lists differs. On a wide screen the same
// thing is the third column beside the open conversation (§5.10, mockup 10).
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { intlTag, t } from '../../i18n'
import { canDelete, loadInbox, merchantRow, rowLink, rowName, setInboxPref, type InboxRow } from '../../inbox'
import { customerChat, setTranslate, translates, type CustomerChat } from '../../chat'
import { riderChat, type RiderChat } from '../../riderChat'
import { convMedia, type ConvMedia } from '../../im/find'
import { money } from '../../moneyFmt'
import { storePath } from '../../site'
import ChatReport from '../chat/ChatReport.vue'
import OfficialBadge from './OfficialBadge.vue'
import MerchantBadge from './MerchantBadge.vue'
import './im.css'

const props = defineProps<{ kind: string; id: number; side?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const router = useRouter()

const row = ref<InboxRow | null>(null), store = ref<CustomerChat | null>(null), rider = ref<RiderChat | null>(null)
const media = ref<ConvMedia | null>(null)
const error = ref(''), note = ref(''), busy = ref(false), reporting = ref(false), gone = ref(false)

async function load() {
  error.value = ''; gone.value = false; store.value = null; rider.value = null; media.value = null
  try {
    const box = await loadInbox()
    row.value = box.rows.find(r => r.kind === props.kind && r.id === props.id) ?? null
    if (!row.value) { gone.value = true; return }
    const r = row.value
    const [m] = await Promise.all([
      r.kind === 'notices' ? null : convMedia(r.kind, r.id).catch(() => null),
      r.kind === 'store' && r.store?.slug ? customerChat(r.store.slug).then(v => { store.value = v }, () => null) : null,
      // only what the conversation is about: no messages (after the last there can be)
      r.kind === 'rider' && r.rider?.token ? riderChat(`/customer/rider-chat/${r.rider.token}`, Number.MAX_SAFE_INTEGER).then(v => { rider.value = v }, () => null) : null,
    ])
    media.value = m
  } catch (e) { error.value = (e as Error).message }
}
watch(() => [props.kind, props.id], () => void load(), { immediate: true })

const name = computed(() => row.value ? rowName(row.value) : '')
const face = computed(() => row.value?.face?.logo || row.value?.deal?.other.logo || row.value?.group?.brand?.logo || '')
const link = computed(() => row.value ? rowLink(row.value) : '/messages')
const hours = computed(() => store.value?.open_time && store.value.close_time && store.value.open_time !== store.value.close_time ? `${store.value.open_time}–${store.value.close_time}` : '')
const day = (iso?: string | null) => iso ? new Date(iso).toLocaleString(intlTag(), { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }) : ''
// the lines under the name
const lines = computed<string[]>(() => {
  const r = row.value
  if (!r) return []
  switch (r.kind) {
    case 'store': {
      const s = store.value
      if (!s) return []
      return [[t(s.open_now ? 'ch.open' : 'ch.closed'), hours.value].filter(Boolean).join(' · '), s.reply_in ? t('ch.reply_' + s.reply_in) : '', s.address ?? ''].filter(Boolean)
    }
    case 'support': return [t('ix.ab_support')]
    case 'rider': {
      const c = r.rider, v = rider.value
      if (!c) return []
      return [`${c.store} · #${c.public_no}`,
        v?.closes_at ? t(v.open ? 'ix.ab_closes' : 'ix.ab_closed', { at: day(v.closes_at) }) : t(c.open ? 'ix.ab_open' : 'ix.closed')]
    }
    case 'group': return r.group ? [t('ix.members', { n: r.group.members })] : []
    case 'deal': return r.deal ? [r.deal.listing.title, t(r.deal.side === 'seller' ? 'ix.ab_you_sell' : 'ix.ab_you_buy')] : []
    case 'job': return r.job ? [r.job.job.title] : []
    default: return []
  }
})
// the page the conversation is about
const about = computed(() => {
  const r = row.value
  if (!r) return null
  if (r.kind === 'store' && r.store?.slug) return { to: storePath(r.store.slug), label: t('ix.ab_order'), icon: 'bag' }
  if (r.kind === 'deal' && r.deal) return { to: `/market/${r.deal.listing.id}`, label: t('ix.ab_listing'), icon: 'bag' }
  if (r.kind === 'job' && r.job) return { to: `/jobs/${r.job.job.id}`, label: t('ix.ab_job'), icon: 'bag' }
  if (r.kind === 'group') return { to: `${link.value}?info=1`, label: t('grp.info'), icon: 'info' }
  if (r.kind === 'rider' && r.rider?.token) return { to: `/o/${r.rider.token}`, label: t('ix.ab_the_order'), icon: 'bag' }
  return null
})
// groups are searched from the inbox; the others in the conversation too
const searchable = computed(() => !!row.value && row.value.kind !== 'group' && row.value.kind !== 'notices')
const total = computed(() => media.value ? media.value.count.photos + media.value.count.links + media.value.count.cards : 0)
const muted = computed(() => !!row.value && (row.value.muted || (props.kind === 'store' && !!store.value?.quiet)))

async function pref(body: Parameters<typeof setInboxPref>[1]) {
  if (!row.value || busy.value) return
  busy.value = true; error.value = ''
  try {
    const box = await setInboxPref(row.value, body)
    row.value = box.rows.find(r => r.kind === props.kind && r.id === props.id) ?? row.value
    if (store.value && body.mute) store.value.quiet = body.mute !== 'off'
  } catch (e) { error.value = (e as { code?: string }).code === 'INBOX_PIN_LIMIT' ? t('ix.pin_limit') : (e as Error).message }
  busy.value = false
}
async function remove() {
  if (!row.value || !confirm(t('ix.ab_delete_q'))) return
  await pref({ delete: true })
  if (!error.value) void router.replace('/messages')
}
const go = (to: string) => { void router.push(to) }
// automatic translation, for the store's chat and support (§6.13): kept on this device
const trPeer = computed(() => row.value?.kind === 'store' ? store.value?.peer ?? '' : row.value?.kind === 'support' ? 'p_1' : '')
const trOn = ref(true)
watch(trPeer, p => { trOn.value = !p || translates(p) }, { immediate: true })
function toggleTr() { if (trPeer.value) { trOn.value = !trOn.value; setTranslate(trPeer.value, trOn.value) } }
</script>

<template>
  <div class="ix-about" :class="{ side }" data-testid="conv-about" :data-kind="kind">
    <button v-if="side" type="button" class="ab-x" :aria-label="t('close')" :title="t('close')" data-testid="conv-about-close" @click="emit('close')">×</button>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="conv-about-note">{{ note }}</div>
    <p v-if="gone" class="muted ab-gone">{{ t('ix.ab_gone') }}</p>
    <template v-else-if="row">
      <section class="ab-head">
        <img v-if="face" class="ab-ava" :src="face" alt="" />
        <span v-else class="ab-ava" :class="'k-' + row.kind" aria-hidden="true">{{ [...name][0] || '' }}</span>
        <h2 data-testid="conv-about-name">{{ name }} <OfficialBadge v-if="row.official" /><MerchantBadge v-else-if="merchantRow(row)" /></h2>
        <p v-for="(l, i) in lines" :key="i" class="muted">{{ l }}</p>
        <div class="ab-acts">
          <a v-if="store?.phone" class="ab-act" :href="`tel:${store.phone}`" data-testid="about-call">
            <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M6.6 3.5h2.6l1.3 3.6-1.8 1.4a12 12 0 0 0 5.8 5.8l1.4-1.8 3.6 1.3v2.6a2 2 0 0 1-2.2 2A16.5 16.5 0 0 1 4.6 5.7a2 2 0 0 1 2-2.2z" /></svg>
            {{ t('ix.ab_call') }}</a>
          <button v-if="about" type="button" class="ab-act" data-testid="about-go" @click="go(about.to)">
            <svg v-if="about.icon === 'bag'" viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M5 8h14l-1 12H6L5 8z" /><path d="M9 8a3 3 0 0 1 6 0" /></svg>
            <svg v-else viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><circle cx="12" cy="12" r="9" /><path d="M12 11v6M12 7.5v.5" /></svg>
            {{ about.label }}</button>
          <button v-if="searchable" type="button" class="ab-act" data-testid="about-search" @click="go(`${link}?search=1`)">
            <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><circle cx="11" cy="11" r="6.5" /><path d="M20 20l-4.3-4.3" /></svg>
            {{ t('ix.ab_search') }}</button>
        </div>
      </section>

      <router-link v-if="media" class="ab-sec ab-media" :to="`/messages/media/${row.kind}/${row.id}`" data-testid="about-media">
        <span class="ab-row"><span>{{ t('ix.ab_media') }}</span><span class="muted">{{ total }} ›</span></span>
        <span v-if="media.latest.length" class="ab-thumbs">
          <img v-for="h in media.latest.slice(0, side ? 4 : 5)" :key="h.msg" :src="h.url" alt="" loading="lazy" />
        </span>
      </router-link>

      <section v-if="store?.orders?.length" class="ab-sec" data-testid="about-orders">
        <div class="ab-row ab-title"><span>{{ t('ix.ab_orders') }}</span><span class="muted">{{ t('ix.ab_n_orders', { n: store.orders.length }) }}</span></div>
        <router-link v-for="o in store.orders.slice(0, 5)" :key="o.id" class="ab-row ab-order" :to="o.token ? `/o/${o.token}` : '/orders'">
          <b>#{{ o.public_no }}</b><span class="muted">{{ t('s.' + o.status) }} · {{ money(o.total, o.currency) }}</span></router-link>
      </section>

      <section v-if="row.kind !== 'notices'" class="ab-sec">
        <label class="ab-row ab-switch">
          <span>{{ t('ix.ab_mute') }}</span>
          <input type="checkbox" role="switch" :checked="muted" :disabled="busy" data-testid="about-mute" @change="pref({ mute: muted ? 'off' : 'always' })" />
        </label>
        <label class="ab-row ab-switch">
          <span>{{ t('ix.ab_pin') }}</span>
          <input type="checkbox" role="switch" :checked="row.pinned" :disabled="busy" data-testid="about-pin" @change="pref({ pin: !row.pinned })" />
        </label>
        <label v-if="trPeer" class="ab-row ab-switch">
          <span>{{ t('ch.tr_auto') }}<small class="ab-sub muted">{{ t('ch.tr_auto_hint') }}</small></span>
          <input type="checkbox" role="switch" :checked="trOn" data-testid="about-translate" @change="toggleTr" />
        </label>
      </section>

      <section v-if="row.kind === 'store' || canDelete(row)" class="ab-sec">
        <button v-if="row.kind === 'store' && row.store?.slug" type="button" class="ab-row bad" data-testid="about-report" @click="reporting = true">{{ t('ch.report_store') }}</button>
        <button v-if="canDelete(row)" type="button" class="ab-row bad" data-testid="about-delete" @click="remove">
          <span>{{ t('ix.ab_delete') }}</span><span class="muted">{{ t('ix.ab_only_me') }}</span></button>
      </section>
      <p v-if="row.kind === 'rider' || row.kind === 'deal' || row.kind === 'job'" class="muted small ab-foot">{{ t('ix.ab_block_there') }}</p>
    </template>
    <p v-else-if="!error" class="muted ab-gone">{{ t('loading') }}</p>
    <ChatReport v-if="reporting && row?.store?.slug" :path="`/customer/chats/${row.store.slug}/report`" :title="t('ch.report_store')" optout
      @close="reporting = false" @done="reporting = false; note = t('ch.reported')" />
  </div>
</template>
