<script setup lang="ts">
// A conversation's information (docs/IM_UX_DESIGN.md §6.16, mockup 06): who
// it is with, the big buttons, its pictures, links and cards, the customer's
// orders at the store, mute and pin, report and delete. One page for every
// kind of conversation; what it lists differs. On a wide screen the same
// thing is the third column beside the open conversation (§5.10, mockup 10).
import { computed, ref, watch } from 'vue'
import { latest } from '../../retry'
import { useRouter } from 'vue-router'
import { intlTag, t } from '../../i18n'
import { canDelete, convId, loadInbox, merchantRow, rowLink, rowName, setInboxPref, type InboxRow } from '../../inbox'
import { customerChat, type CustomerChat } from '../../chat'
import { riderChat, type RiderChat } from '../../riderChat'
import { convMedia, type ConvMedia } from '../../im/find'
import { money } from '../../moneyFmt'
import { storePath } from '../../site'
import { storeCard, type StoreCard } from '../../profile'
import { avatarOf } from '../../posts'
import ChatReport from '../chat/ChatReport.vue'
import OfficialBadge from './OfficialBadge.vue'
import MerchantBadge from './MerchantBadge.vue'
import PresenceText from './PresenceText.vue'
import { lazyPart } from '../../lazyPart'
import './im.css'

// its words are many: down only for a conversation with someone on Telegram
const TgAbout = lazyPart(() => import('../telegram/TgAbout.vue'), 'card')
// id: the conversation as convId names it (a rider chat: its order's number)
const props = defineProps<{ kind: string; id: string; side?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const router = useRouter()

const row = ref<InboxRow | null>(null), store = ref<CustomerChat | null>(null), rider = ref<RiderChat | null>(null)
const media = ref<ConvMedia | null>(null)
// a store's posts: its card's squares (docs/PROFILE_MOMENTS_DESIGN.md §4)
const feed = ref<StoreCard | null>(null)
const error = ref(''), note = ref(''), busy = ref(false), reporting = ref(false), gone = ref(false)

// Every answer is of the conversation it was asked for: one that comes
// after another conversation was picked is dropped. The store's card, the
// store and the rider were each put in as they came, so store A's posts
// (and the link to A's page) showed under store B's conversation (review
// 21f1e0c F10a-16)
const turn = latest()
async function load() {
  const mine = turn.next()
  error.value = ''; gone.value = false; store.value = null; rider.value = null; media.value = null; feed.value = null
  try {
    const box = await loadInbox()
    if (!mine()) return
    row.value = box.rows.find(r => r.kind === props.kind && convId(r) === props.id) ?? null
    if (!row.value) { gone.value = true; return }
    const r = row.value
    const [m] = await Promise.all([
      r.kind === 'notices' || r.kind === 'telegram' ? null : convMedia(r.kind, convId(r)).catch(() => null),
      r.kind === 'store' && r.store?.slug ? customerChat(r.store.slug).then(v => { if (mine()) store.value = v }, () => null) : null,
      r.kind === 'store' && r.store?.slug ? storeCard(r.store.slug).then(v => { if (mine()) feed.value = v }, () => null) : null,
      // only what the conversation is about: no messages (after the last there can be)
      r.kind === 'rider' && r.rider?.token ? riderChat(`/customer/rider-chat/${r.rider.token}`, Number.MAX_SAFE_INTEGER).then(v => { if (mine()) rider.value = v }, () => null) : null,
    ])
    if (mine()) media.value = m
  } catch (e) { if (mine()) error.value = (e as Error).message }
}
watch(() => [props.kind, props.id], () => void load(), { immediate: true })

const name = computed(() => row.value ? rowName(row.value) : '')
// online or how long ago (§6.18): the conversation's own answer where it was read, else the inbox's
const presence = computed(() => store.value?.presence ?? rider.value?.presence ?? row.value?.presence)
const face = computed(() => row.value?.face?.logo || row.value?.deal?.other.logo || row.value?.group?.brand?.logo || (row.value?.dm ? avatarOf(row.value.dm.other) : '') || '')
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
      return [[t(s.open_now ? 'ch.open' : 'ch.closed'), hours.value].filter(Boolean).join(' · '), s.reply_in && !s.presence?.online ? t('ch.reply_' + s.reply_in) : '', s.address ?? ''].filter(Boolean)
    }
    case 'support': return [t('ix.ab_support')]
    case 'rider': {
      const c = r.rider, v = rider.value
      if (!c) return []
      return [`${c.store} · #${c.public_no}`,
        v?.closes_at ? t(v.open ? 'ix.ab_closes' : 'ix.ab_closed', { at: day(v.closes_at) }) : t(c.open ? 'ix.ab_open' : 'ix.closed')]
    }
    case 'group': return r.group ? [t('ix.members', { n: r.group.members })] : []
    case 'deal':
      if (r.deal?.kind === 'house' && r.deal.house) return [r.deal.house.title, r.deal.side === 'seller' ? t('fy.you_lister') : t('fy.pin.' + r.deal.house.deal)]
      return r.deal ? [r.deal.listing.title, t(r.deal.side === 'seller' ? 'ix.ab_you_sell' : 'ix.ab_you_buy')] : []
    case 'job': return r.job ? [r.job.job.title] : []
    case 'hiring': return r.hiring ? [r.hiring.job_title] : []
    case 'dm': return [t('dm.tag')]
    case 'yp': return r.yp ? [r.yp.name, t('yp.chat.tag')] : []
    case 'ops': return [t('oc.note')]
    default: return []
  }
})
// the page the conversation is about
const about = computed(() => {
  const r = row.value
  if (!r) return null
  if (r.kind === 'store' && r.store?.slug) return { to: storePath(r.store.slug), label: t('ix.ab_order'), icon: 'bag' }
  if (r.kind === 'deal' && r.deal?.house) return { to: `/homes/${r.deal.house.code}`, label: t('fy.pin.about'), icon: 'bag' }
  if (r.kind === 'deal' && r.deal) return { to: `/market/${r.deal.listing.id}`, label: t('ix.ab_listing'), icon: 'bag' }
  if (r.kind === 'job' && r.job) return { to: `/jobs/${r.job.job.id}`, label: t('ix.ab_job'), icon: 'bag' }
  if (r.kind === 'hiring' && r.hiring) return { to: `/jobs/${r.hiring.job_id}`, label: t('ix.ab_job'), icon: 'bag' }
  if (r.kind === 'dm' && r.dm?.other.handle) return { to: `/u/${encodeURIComponent(r.dm.other.handle)}`, label: t('dm.page'), icon: 'info' }
  if (r.kind === 'yp' && r.yp) return { to: `/directory/${r.yp.code}`, label: t('yp.page'), icon: 'info' }
  if (r.kind === 'ops' && r.ops?.other.handle) return { to: `/u/${encodeURIComponent(r.ops.other.handle)}`, label: t('dm.page'), icon: 'info' }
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
    row.value = box.rows.find(r => r.kind === props.kind && convId(r) === props.id) ?? row.value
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
</script>

<template>
  <!-- someone on Telegram: what the bot knows of them (docs/TELEGRAM_DESIGN.md, mockup 04) -->
  <TgAbout v-if="kind === 'telegram'" base="/customer/telegram" :id="Number(id)" side="customer" :column="side" @close="emit('close')">
    <section v-if="row" class="ab-sec">
      <label class="ab-row ab-switch"><span>{{ t('ix.ab_mute') }}</span>
        <input type="checkbox" role="switch" :checked="muted" :disabled="busy" data-testid="about-mute" @change="pref({ mute: muted ? 'off' : 'always' })" /></label>
      <label class="ab-row ab-switch"><span>{{ t('ix.ab_pin') }}</span>
        <input type="checkbox" role="switch" :checked="row.pinned" :disabled="busy" data-testid="about-pin" @change="pref({ pin: !row.pinned })" /></label>
      <button v-if="canDelete(row)" type="button" class="ab-row bad" data-testid="about-delete" @click="remove"><span>{{ t('ix.ab_delete') }}</span><span class="muted">{{ t('ix.ab_only_me') }}</span></button>
    </section>
  </TgAbout>
  <div v-else class="ix-about" :class="{ side }" data-testid="conv-about" :data-kind="kind">
    <button v-if="side" type="button" class="ab-x" :aria-label="t('close')" :title="t('close')" data-testid="conv-about-close" @click="emit('close')">×</button>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="conv-about-note">{{ note }}</div>
    <p v-if="gone" class="muted ab-gone">{{ t('ix.ab_gone') }}</p>
    <template v-else-if="row">
      <section class="ab-head">
        <img v-small="80" v-if="face" class="ab-ava" :src="face" alt="" />
        <span v-else class="ab-ava" :class="'k-' + row.kind" aria-hidden="true">{{ [...name][0] || '' }}</span>
        <h2 data-testid="conv-about-name">{{ name }} <OfficialBadge v-if="row.official" /><MerchantBadge v-else-if="merchantRow(row)" /></h2>
        <p v-if="presence" class="ab-pres"><PresenceText :p="presence" /></p>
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

      <!-- the store's posts (docs/PROFILE_MOMENTS_DESIGN.md §4, mockup 04): its page's "动态" -->
      <router-link v-if="feed && feed.posts && row.store?.slug" class="ab-sec ab-media" :to="storePath(feed.store.slug || row.store.slug) + '?tab=feed'" data-testid="about-feed">
        <span class="ab-row"><span>{{ t('pf.store_posts') }}</span><span class="muted">{{ t('pf.n', { n: feed.posts }) }} ›</span></span>
        <span class="ab-thumbs ab-feed">
          <span v-for="h in feed.thumbs" :key="h.id" class="ab-fth" :data-t="h.t"><img v-if="h.url" :src="h.url" alt="" loading="lazy" /><i v-else>{{ h.text }}</i></span>
        </span>
      </router-link>

      <router-link v-if="media" class="ab-sec ab-media" :to="`/messages/media/${row.kind}/${convId(row)}`" data-testid="about-media">
        <span class="ab-row"><span>{{ t('ix.ab_media') }}</span><span class="muted">{{ total }} ›</span></span>
        <span v-if="media.latest.length" class="ab-thumbs">
          <img v-for="h in media.latest.slice(0, side ? 4 : 5)" :key="h.msg" v-small="80" :src="h.url" alt="" loading="lazy" />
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
      </section>

      <section v-if="row.kind === 'store' || canDelete(row)" class="ab-sec">
        <button v-if="row.kind === 'store' && row.store?.slug" type="button" class="ab-row bad" data-testid="about-report" @click="reporting = true">{{ t('ch.report_store') }}</button>
        <button v-if="canDelete(row)" type="button" class="ab-row bad" data-testid="about-delete" @click="remove">
          <span>{{ t('ix.ab_delete') }}</span><span class="muted">{{ t('ix.ab_only_me') }}</span></button>
      </section>
      <p v-if="row.kind === 'rider' || row.kind === 'deal' || row.kind === 'job' || row.kind === 'hiring' || row.kind === 'dm' || row.kind === 'yp' || row.kind === 'ops'" class="muted small ab-foot">{{ t('ix.ab_block_there') }}</p>
    </template>
    <p v-else-if="!error" class="muted ab-gone">{{ t('loading') }}</p>
    <ChatReport v-if="reporting && row?.store?.slug" :path="`/customer/chats/${row.store.slug}/report`" :title="t('ch.report_store')" optout
      @close="reporting = false" @done="reporting = false; note = t('ch.reported')" />
  </div>
</template>
