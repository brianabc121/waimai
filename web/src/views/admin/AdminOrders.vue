<script setup lang="ts">
// 订单查询 (docs/ORDER_NO_DESIGN.md §6.3, Q10): support pastes the order
// number a customer or a store reads out and the order opens, read only.
// Its last 6 digits, or the store's own number (Hippo-5), need the day, the
// store or the phone too: over the platform several orders a day end alike.
// The customer's contacts are cut until support says why it looks (查看记录).
import { computed, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, get } from '../../api'
import { extend, t, whenText } from '../../i18n'
import { money } from '../../moneyFmt'
import { orderNoText, readOrderNo } from '../../orderNo'
import '../../orderNoWords'
import '../../orderTypes'
import { qs } from './util'

extend({
  'ad.ord.hint': ['贴上顾客或门店报的订单编号（带不带空格都行），回车就打开那张单；只有尾号 6 位或店内单号（Hippo-5）时，再加日期、门店或完整手机号。', 'Paste the order ID a customer or a store reads out (with or without spaces) and press Enter to open it; with only its last 6 digits or the store\'s own number (Hippo-5), add the day, the store or the whole phone number.'],
  'ad.ord.q': ['订单编号、尾号 6 位或店内单号', 'Order ID, its last 6 digits or the store\'s number'],
  'ad.ord.date': ['下单日期（门店当地）', 'Day ordered (store\'s time)'],
  'ad.ord.store': ['门店或商户名', 'Store or merchant'],
  // the whole number: the hits show its last 4 digits, and a search by
  // its ending found the hidden ones one at a time (review 4985cb9 D-1)
  'ad.ord.phone': ['完整手机号', 'Whole phone number'],
  'ad.ord.phone_whole': ['手机号要输完整（可以带 0 或国家区号）：结果里的号码是打码的，不能按尾号查。', 'Type the whole phone number (with its 0 or the country code): the numbers shown are cut, so they are not found by their last digits.'],
  'ad.ord.find': ['查询', 'Find'],
  'ad.ord.need_more': ['尾号和店内单号全平台每天会重复：再加日期、门店或手机号。', 'Last digits and store numbers repeat over the platform every day: add the day, the store or the phone.'],
  'ad.ord.none': ['没有找到订单', 'No order found'],
  'ad.ord.hits': ['找到 {n} 张，点一张打开', '{n} found: pick one'],
  'ad.ord.store_col': ['门店', 'Store'],
  'ad.ord.customer': ['顾客', 'Customer'],
  'ad.ord.contacts': ['看完整联系方式', 'See the contacts in full'],
  'ad.ord.contacts_hint': ['号码默认打码；看完整号码要选原因，记在“查看记录”里。', 'Numbers are cut; seeing them whole asks why and is kept on the Views page.'],
  'ad.ord.contact': ['联系人电话', 'Contact phone'],
  'ad.ord.contacts_seen': ['已显示完整号码，这次查看记在“查看记录”里。', 'Shown in full; this look is kept on the Views page.'],
  'ad.ord.address': ['地址', 'Address'],
  'ad.ord.timeline': ['经过', 'What happened'],
  'ad.ord.items': ['商品', 'Items'],
  'ad.ord.amounts': ['金额', 'Amounts'],
  'ad.ord.chats': ['相关会话', 'Conversations'],
  'ad.ord.chat_store': ['顾客和门店的聊天', 'The customer and the store'],
  'ad.ord.chat_support': ['顾客和平台客服', 'The customer and support'],
  'ad.ord.chat_rider': ['顾客和骑手的会话', 'The customer and the rider'],
  'ad.ord.no_chats': ['这张单没有相关会话', 'No conversation about this order'],
  'ad.ord.ev.created': ['下单', 'Placed'],
  'ad.ord.ev.accepted': ['商家接单', 'Accepted'],
  'ad.ord.ev.packed': ['出餐（打包好）', 'Ready (packed)'],
  'ad.ord.ev.picked_up': ['骑手取餐', 'Rider picked it up'],
  'ad.ord.ev.delivered': ['送达', 'Delivered'],
  'ad.ord.ev.handed_off': ['交给顾客', 'Handed over'],
  'ad.ord.ev.completed': ['完成', 'Completed'],
  'ad.ord.ev.closed': ['关闭', 'Closed'],
  'ad.ord.ev.refund': ['退款 {amount}', 'Refund {amount}'],
  'ad.ord.ev.changed': ['改过资料', 'Details changed'],
  'ad.ord.scheduled': ['预约 {at}', 'For {at}'],
  'ad.ord.subtotal': ['商品小计', 'Items'],
  'ad.ord.packaging': ['包装费', 'Packaging'],
  'ad.ord.delivery_fee': ['配送费', 'Delivery'],
  'ad.ord.service': ['服务费', 'Service charge'],
  'ad.ord.discount': ['优惠', 'Discounts'],
  'ad.ord.staff_discount': ['结账优惠', 'Discount at checkout'],
  'ad.ord.total': ['合计', 'Total'],
  'ad.ord.balance': ['余额付', 'Paid from balance'],
  'ad.ord.due': ['待收', 'To collect'],
  'ad.ord.refunded': ['已退', 'Refunded'],
  'ad.ord.voided': ['已退货', 'taken off'],
  'ad.ord.back': ['返回结果', 'Back to the results'],
})

interface Hit {
  id: number; order_no: string; public_no: string; kind: string; order_type: string; service_type: string; display_status: string
  total: number; currency: string; created_at: string; timezone: string; branch_id: number; store: string; merchant_id: number; merchant: string; phone: string
}
interface Card {
  order: any
  store: { branch_id: number; name: string; slug: string; merchant_id: number; merchant: string }
  chats: { store_chat: number; support: string; rider: number }
}
interface Contacts { phone: string; contact_phone: string; wechat: string; telegram: string; line: string; whatsapp: string }

const route = useRoute(), router = useRouter()
const ask = reactive({ q: '', date: '', store: '', phone: '' })
const hits = ref<Hit[] | null>(null)
const card = ref<Card | null>(null)
const contacts = ref<Contacts | null>(null)
const error = ref('')
const busy = ref(false)

const openID = computed(() => Number(route.query.id) || 0)

async function find() {
  error.value = ''
  const r = readOrderNo(ask.q)
  if (r.kind === 'wrong') { error.value = t('on.wrong'); return }
  if ((r.kind === 'tail' || (r.kind === 'none' && ask.q.trim())) && !ask.date && !ask.store.trim() && !ask.phone.trim()) {
    error.value = t('ad.ord.need_more'); return
  }
  busy.value = true
  try {
    const out = await get<{ orders: Hit[] }>('/admin/orders' + qs({ q: ask.q.trim(), date: ask.date, store: ask.store.trim(), phone: ask.phone.trim() }))
    hits.value = out.orders
    // a whole number is one order: straight to it
    if (r.kind === 'whole' && out.orders.length === 1) void router.replace({ query: { no: r.digits, id: out.orders[0].id } })
    else void router.replace({ query: ask.q.trim() ? { no: ask.q.trim() } : {} })
  } catch (e) {
    const code = e instanceof ApiError ? e.code : ''
    error.value = code === 'ORDER_NO_WRONG' ? t('on.wrong') : code === 'ORDER_NEED_MORE' ? t('ad.ord.need_more')
      : code === 'PHONE_WHOLE' ? t('ad.ord.phone_whole') : (e as Error).message
  } finally { busy.value = false }
}

async function open(id: number) {
  card.value = null; contacts.value = null
  if (!id) return
  try { card.value = await get<Card>(`/admin/orders/${id}`); error.value = '' }
  catch (e) { error.value = (e as Error).message }
}
watch(openID, id => void open(id), { immediate: true })
// ?no=: a link from a conversation or the ledger opens with the number in
if (typeof route.query.no === 'string' && route.query.no) { ask.q = route.query.no; if (!openID.value) void find() }

function pick(h: Hit) { void router.push({ query: { ...route.query, id: h.id } }) }
function back() { const q = { ...route.query }; delete q.id; void router.push({ query: q }) }

async function seeContacts() {
  if (!card.value) return
  try { contacts.value = await get<Contacts>(`/admin/orders/${card.value.order.id}/contacts`) }
  catch (e) { if (!(e instanceof ApiError && e.code === 'VIEW_REASON')) error.value = (e as Error).message }
}

const o = computed(() => card.value?.order)
const tz = computed(() => o.value?.timezone || undefined)
const cur = computed(() => o.value?.currency || 'PHP')
const m = (v: number) => money(v, cur.value)
const when = (iso: string) => whenText(iso, tz.value)

// what happened, in the order it did
const events = computed(() => {
  const x = o.value
  if (!x) return []
  const ev: { at: string; what: string; note?: string }[] = []
  const add = (at: string | null | undefined, what: string, note = '') => { if (at) ev.push({ at, what, note }) }
  add(x.created_at, t('ad.ord.ev.created'), x.scheduled_for ? t('ad.ord.scheduled', { at: when(x.scheduled_for) }) : '')
  add(x.accepted_at, t('ad.ord.ev.accepted'))
  add(x.packed_at, t('ad.ord.ev.packed'))
  add(x.delivery?.picked_up_at, t('ad.ord.ev.picked_up'), x.delivery?.rider_name || '')
  add(x.delivery?.delivered_at, t('ad.ord.ev.delivered'))
  add(x.handed_off_at, t('ad.ord.ev.handed_off'))
  add(x.details_changed_at, t('ad.ord.ev.changed'))
  for (const r of x.refunds ?? []) add(r.at, t('ad.ord.ev.refund', { amount: m(r.amount) }), r.reason || '')
  add(x.completed_at, t('ad.ord.ev.completed'))
  add(x.closed_at, t('ad.ord.ev.closed'), x.close_reason || '')
  return ev.sort((a, b) => a.at.localeCompare(b.at))
})
const discount = computed(() => {
  const tt = o.value?.totals
  return tt ? (tt.discount || 0) : 0
})
</script>

<template>
  <div class="adm-page aord">
    <p class="muted small" style="margin:0">{{ t('ad.ord.hint') }}</p>
    <form class="row wrap aord-find" data-testid="ord-find" @submit.prevent="find">
      <input v-model="ask.q" class="aord-q" :placeholder="t('ad.ord.q')" autofocus data-testid="ord-q" />
      <input v-model="ask.date" type="date" :title="t('ad.ord.date')" style="width:170px" data-testid="ord-date" />
      <input v-model="ask.store" :placeholder="t('ad.ord.store')" style="width:160px" data-testid="ord-store" />
      <input v-model="ask.phone" :placeholder="t('ad.ord.phone')" style="width:150px" inputmode="tel" data-testid="ord-phone" />
      <button class="btn primary" :disabled="busy" data-testid="ord-go">{{ t('ad.ord.find') }}</button>
    </form>
    <div v-if="error" class="banner bad" data-testid="ord-error">{{ error }}</div>

    <template v-if="card && o">
      <button v-if="hits && hits.length > 1" class="btn link small" style="align-self:flex-start" @click="back">‹ {{ t('ad.ord.back') }}</button>
      <div class="card stack" data-testid="ord-card" :data-id="o.id">
        <div class="row wrap aord-head">
          <div class="grow">
            <div class="muted small">{{ t('on.id') }}</div>
            <div class="aord-no" data-testid="ord-no">{{ orderNoText(o.order_no) }}</div>
            <div class="small">{{ t('on.store_no') }} <b data-testid="ord-public-no">{{ o.public_no }}</b>
              <!-- the store's number of the day (#23, PR #488) once orders carry it -->
              <span v-if="o.day_seq" class="tag" data-testid="ord-seq">#{{ o.day_seq }}</span>
              <span class="tag">{{ t('ot.t.' + o.order_type) }}</span>
              <span class="tag" data-testid="ord-status">{{ t('s.' + o.display_status) }}</span></div>
          </div>
          <div class="aord-store">
            <div class="muted small">{{ t('ad.ord.store_col') }}</div>
            <router-link :to="`/admin/merchants/${card.store.merchant_id}`" data-testid="ord-store-link">{{ card.store.name }}</router-link>
            <div class="small muted">{{ card.store.merchant }}</div>
          </div>
        </div>

        <div class="aord-grid">
          <section>
            <h3>{{ t('ad.ord.customer') }}</h3>
            <div>{{ o.customer_name || '—' }} <span class="mono" data-testid="ord-phone-shown">{{ contacts?.phone || o.customer_phone }}</span></div>
            <div v-if="o.contact_phone" class="small">{{ t('ad.ord.contact') }} <span class="mono">{{ contacts?.contact_phone || o.contact_phone }}</span></div>
            <div v-if="contacts" class="small muted" data-testid="ord-contacts">
              <span v-if="contacts.wechat">WeChat {{ contacts.wechat }} </span><span v-if="contacts.telegram">Telegram {{ contacts.telegram }} </span>
              <span v-if="contacts.line">LINE {{ contacts.line }} </span><span v-if="contacts.whatsapp">WhatsApp {{ contacts.whatsapp }}</span>
              <div>{{ t('ad.ord.contacts_seen') }}</div>
            </div>
            <template v-else>
              <button class="btn small" style="align-self:flex-start" data-testid="ord-see-contacts" @click="seeContacts">{{ t('ad.ord.contacts') }}</button>
              <div class="small muted">{{ t('ad.ord.contacts_hint') }}</div>
            </template>
            <div v-if="o.address_line" class="small"><span class="muted">{{ t('ad.ord.address') }}</span> {{ o.address_line }}<template v-if="o.address_unit"> · {{ o.address_unit }}</template></div>
          </section>

          <section>
            <h3>{{ t('ad.ord.timeline') }}</h3>
            <ol class="aord-tl" data-testid="ord-timeline">
              <li v-for="(e, i) in events" :key="i"><span class="num muted">{{ when(e.at) }}</span> {{ e.what }}<span v-if="e.note" class="small muted"> · {{ e.note }}</span></li>
            </ol>
          </section>

          <section>
            <h3>{{ t('ad.ord.items') }}</h3>
            <div v-for="it in o.items" :key="it.id" class="row aord-line" :class="{ voided: it.prep_status === 'cancelled' }">
              <span class="grow">{{ it.name }} × {{ it.qty }}<span v-if="it.prep_status === 'cancelled'" class="small muted"> · {{ t('ad.ord.voided') }}</span></span>
              <span class="num">{{ m(it.line_total) }}</span>
            </div>
          </section>

          <section>
            <h3>{{ t('ad.ord.amounts') }}</h3>
            <div class="row aord-line"><span class="grow">{{ t('ad.ord.subtotal') }}</span><span class="num">{{ m(o.totals.subtotal) }}</span></div>
            <div v-if="o.totals.packaging_fee" class="row aord-line"><span class="grow">{{ t('ad.ord.packaging') }}</span><span class="num">{{ m(o.totals.packaging_fee) }}</span></div>
            <div v-if="o.totals.delivery_fee" class="row aord-line"><span class="grow">{{ t('ad.ord.delivery_fee') }}</span><span class="num">{{ m(o.totals.delivery_fee) }}</span></div>
            <div v-if="o.totals.service_charge" class="row aord-line"><span class="grow">{{ t('ad.ord.service') }}</span><span class="num">{{ m(o.totals.service_charge) }}</span></div>
            <div v-if="discount" class="row aord-line"><span class="grow">{{ t('ad.ord.discount') }}</span><span class="num">−{{ m(discount) }}</span></div>
            <div v-if="o.totals.staff_discount" class="row aord-line"><span class="grow">{{ t('ad.ord.staff_discount') }}</span><span class="num">−{{ m(o.totals.staff_discount) }}</span></div>
            <div class="row aord-line total"><span class="grow">{{ t('ad.ord.total') }}</span><b class="num" data-testid="ord-total">{{ m(o.totals.total) }}</b></div>
            <div v-if="o.credit_paid" class="row aord-line"><span class="grow">{{ t('ad.ord.balance') }}</span><span class="num">{{ m(o.credit_paid) }}</span></div>
            <div v-if="o.due && o.payment_status !== 'paid'" class="row aord-line"><span class="grow">{{ t('ad.ord.due') }}</span><span class="num">{{ m(o.due) }}</span></div>
            <div v-if="o.refunded" class="row aord-line"><span class="grow">{{ t('ad.ord.refunded') }}</span><span class="num">{{ m(o.refunded) }}</span></div>
          </section>

          <section>
            <h3>{{ t('ad.ord.chats') }}</h3>
            <div class="stack" style="gap:4px" data-testid="ord-chats">
              <router-link v-if="card.chats.store_chat" :to="{ path: '/admin/chats', query: { id: card.chats.store_chat } }" data-testid="ord-chat-store">{{ t('ad.ord.chat_store') }}</router-link>
              <router-link v-if="card.chats.support" :to="{ path: '/admin/support', query: { party: card.chats.support } }" data-testid="ord-chat-support">{{ t('ad.ord.chat_support') }}</router-link>
              <router-link v-if="card.chats.rider" :to="{ path: '/admin/rider-chats', query: { order: card.chats.rider } }" data-testid="ord-chat-rider">{{ t('ad.ord.chat_rider') }}</router-link>
              <span v-if="!card.chats.store_chat && !card.chats.support && !card.chats.rider" class="muted small">{{ t('ad.ord.no_chats') }}</span>
            </div>
          </section>
        </div>
      </div>
    </template>

    <template v-else-if="hits">
      <div v-if="hits.length === 0" class="muted" data-testid="ord-none">{{ t('ad.ord.none') }}</div>
      <template v-else>
        <div class="muted small">{{ t('ad.ord.hits', { n: hits.length }) }}</div>
        <div class="card flush">
          <table class="data" data-testid="ord-hits">
            <thead><tr><th>{{ t('on.id') }}</th><th>{{ t('on.store_no') }}</th><th>{{ t('ad.ord.store_col') }}</th><th>{{ t('ad.ord.customer') }}</th><th>{{ t('ad.ord.total') }}</th><th>{{ t('ad.time') }}</th></tr></thead>
            <tbody>
              <tr v-for="h in hits" :key="h.id" class="click" :data-no="h.order_no" @click="pick(h)">
                <td class="mono">{{ orderNoText(h.order_no) }}</td>
                <td>{{ h.public_no }} <span class="tag">{{ t('s.' + h.display_status) }}</span></td>
                <td>{{ h.store }}<div class="small muted">{{ h.merchant }}</div></td>
                <td class="mono">{{ h.phone }}</td>
                <td class="num">{{ money(h.total, h.currency) }}</td>
                <td class="num">{{ whenText(h.created_at, h.timezone) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
    </template>
  </div>
</template>

<style scoped>
.aord-find { align-items: center; gap: 8px; }
.aord-find input { height: 36px; flex: none; }
.aord-q { width: min(340px, 100%); font-family: ui-monospace, monospace; }
.aord-no { font-size: 22px; font-weight: 700; letter-spacing: .04em; font-family: ui-monospace, monospace; }
.aord-head { align-items: flex-start; gap: 16px; }
.aord-store { min-width: 160px; }
.aord-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(260px, 1fr)); gap: 16px 24px; }
.aord-grid h3 { margin: 0 0 6px; font-size: 14px; }
.aord-grid section { display: flex; flex-direction: column; gap: 4px; }
.aord-tl { margin: 0; padding-left: 18px; display: flex; flex-direction: column; gap: 3px; font-size: 13px; }
.aord-line { font-size: 13px; gap: 8px; }
.aord-line.total { border-top: 1px solid var(--line); padding-top: 4px; }
.aord-line.voided { text-decoration: line-through; color: var(--muted); }
</style>
