<script setup lang="ts">
// The store's "发送记录" (docs/CARD_MESSAGE_DESIGN.md §7.3): every "send to
// customers" and sending by conditions, what came of it, and — for those
// with the "定向发送" permission — pausing, resuming or stopping one still
// going. "Orders" are orders within 24 hours of opening the card, which the
// page says are not necessarily because of it.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { intlTag, money, t } from '../i18n'
import { can, session } from '../session'
import { cardSend, cardSends, quietText, setCardSend, skipOrder, type CardFilters, type CardPause, type CardQuota, type CardRules, type CardSendRow, type CardSendTarget } from '../cardSends'
import '../officeStrings'

const bid = session.branchId!
const route = useRoute(), router = useRouter()
const sends = ref<CardSendRow[] | null>(null)
const pause = ref<CardPause | undefined>()
const quota = ref<CardQuota | null>(null)
const rules = ref<CardRules | undefined>()
const error = ref(''), busy = ref(false)
const canControl = computed(() => can('card.send'))

async function load() {
  try {
    const out = await cardSends(bid)
    sends.value = out.sends ?? []; pause.value = out.state.pause; quota.value = out.state.quota; rules.value = out.state.rules
  } catch (e) { error.value = (e as Error).message }
}
// a sending still going is asked about again every 10 seconds
let timer = 0
onMounted(() => { void load(); timer = window.setInterval(() => { if (sends.value?.some(s => s.status === 'sending')) void load(); if (open.value?.send.status === 'sending') void loadOne() }, 10000) })
onBeforeUnmount(() => window.clearInterval(timer))

// ---- one sending's customers ----
const openId = computed(() => Number(route.query.send) || 0)
const open = ref<{ send: CardSendRow; targets: CardSendTarget[] } | null>(null)
async function loadOne() {
  const id = openId.value
  // another sending's customers are not left under this one while it loads,
  // nor put under it when they come late (review 5b80f72 F10a-7)
  if (open.value?.send.id !== id) open.value = null
  if (!id) return
  try {
    const got = await cardSend(bid, id)
    if (openId.value === id) open.value = got
  } catch (e) { if (openId.value === id) error.value = (e as Error).message }
}
watch(openId, loadOne, { immediate: true })
const show = (s: CardSendRow) => router.replace({ query: openId.value === s.id ? {} : { send: String(s.id) } })

async function act(s: CardSendRow, action: 'pause' | 'resume' | 'stop') {
  if (action === 'stop' && !confirm(t('sd.stop_confirm'))) return
  busy.value = true; error.value = ''
  try { await setCardSend(bid, s.id, action); await load(); if (openId.value === s.id) await loadOne() } catch (e) { error.value = (e as Error).message }
  busy.value = false
}

const when = (at: string) => new Date(at).toLocaleString(intlTag(), { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })
const day = (at: string) => new Date(at).toLocaleDateString(intlTag(), { month: 'long', day: 'numeric' })
const skipN = (s: CardSendRow) => Object.values(s.skipped ?? {}).reduce((a, b) => a + b, 0)
const skipLines = (s: CardSendRow) => skipOrder.filter(k => s.skipped?.[k]).map(k => `${t('sd.why_' + k)}: ${s.skipped[k]}`)
function filterText(f: CardFilters): string {
  const out: string[] = []
  if (f.order_days) out.push(`${t('sd.f_order')} ${t('sd.f_days', { n: f.order_days })}`)
  if (f.chat_days) out.push(`${t('sd.f_chat')} ${t('sd.f_days', { n: f.chat_days })}`)
  if (f.min_orders) out.push(`${t('sd.f_min')} ${f.min_orders}`)
  if (f.stored) out.push(t('sd.f_stored'))
  if (f.expiring) out.push(t('sd.f_expiring'))
  return out.join(' · ')
}
const stateCls: Record<string, string> = { sending: 'ok', paused: 'gold', stopped: 'off', done: '' }
const targetCls: Record<string, string> = { sent: 'ok', pending: 'gold', skipped: 'off', failed: 'bad' }
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="card-sends-page">
    <div class="ox-head">
      <div><h1>{{ t('sd.nav') }}</h1><p class="ox-sub">{{ t('sd.page_intro') }}</p></div>
    </div>
    <div v-if="error" class="banner bad" data-testid="cs-error">{{ error }}</div>
    <div v-if="pause" class="banner warn" data-testid="cs-paused">{{ t('sd.paused', { day: day(pause.until) }) }} · {{ pause.by === 'brake' ? t('sd.paused_brake') : t('sd.paused_platform') }}<template v-if="pause.note">：{{ pause.note }}</template></div>
    <p v-if="quota" class="muted small" style="margin:0 0 10px" data-testid="cs-quota">{{ t('sd.quota', { left: quota.left, limit: quota.limit, used: quota.used }) }} · {{ t('sd.quiet', quietText(rules)) }}</p>

    <section class="ox-panel">
      <div v-if="sends && !sends.length" class="ox-empty" data-testid="cs-empty">{{ t('sd.empty') }}</div>
      <div v-else class="ox-scroll">
        <table class="data">
          <thead><tr><th>{{ t('sd.preview') }}</th><th>{{ t('sd.state') }}</th><th class="num">{{ t('sd.c_sent') }}</th><th class="num">{{ t('sd.c_skipped') }}</th>
            <th class="num">{{ t('sd.c_opened') }}</th><th class="num">{{ t('sd.c_claimed') }}</th><th class="num">{{ t('sd.c_orders') }}</th>
            <th class="num">{{ t('sd.c_optout') }} / {{ t('sd.c_reported') }}</th><th class="right">{{ t('ox.ops') }}</th></tr></thead>
          <tbody>
            <template v-for="s in sends ?? []" :key="s.id">
              <tr data-testid="cs-row" :data-id="s.id" :data-status="s.status" :class="{ on: openId === s.id }">
                <td><b class="ox-strong">{{ s.preview }}</b>
                  <div v-if="s.note" class="small">“{{ s.note }}”</div>
                  <div class="muted small">{{ when(s.created_at) }} · {{ t(s.mode === 'pick' ? 'sd.mode_pick' : 'sd.mode_target') }}<template v-if="s.brand"> · {{ s.brand }}</template><template v-if="s.by"> · {{ t('sd.by', { name: s.by }) }}</template></div>
                  <div v-if="s.mode === 'target' && filterText(s.filters)" class="muted small">{{ filterText(s.filters) }}</div></td>
                <td><span class="tag ox-pill" :class="stateCls[s.status]" data-testid="cs-status">{{ t('sd.st_' + s.status) }}</span>
                  <div v-if="s.status === 'paused' && s.paused_by === 'brake'" class="muted small">{{ t('sd.paused_brake') }}</div>
                  <div v-else-if="s.status === 'paused' && s.paused_by === 'platform'" class="muted small">{{ t('sd.paused_platform') }}</div></td>
                <td class="num" data-testid="cs-sent">{{ s.sent }}<div v-if="s.pending" class="muted small">{{ t('sd.c_pending') }} {{ s.pending }}</div></td>
                <td class="num" :title="skipLines(s).join('\n')" data-testid="cs-skipped">{{ skipN(s) }}</td>
                <td class="num" data-testid="cs-opened">{{ s.opened }}</td>
                <td class="num">{{ s.claimed }}</td>
                <td class="num" data-testid="cs-orders">{{ s.orders }}<div v-if="s.orders" class="muted small">{{ money(s.order_total, s.currency) }}</div></td>
                <td class="num">{{ s.opted_out }} / {{ s.reported }}</td>
                <td class="right"><span class="ox-ops">
                  <template v-if="canControl">
                    <button v-if="s.status === 'sending'" class="op" :disabled="busy" data-testid="cs-pause" @click="act(s, 'pause')">{{ t('sd.pause') }}</button>
                    <button v-if="s.status === 'paused' && s.paused_by !== 'brake' && s.paused_by !== 'platform'" class="op red" :disabled="busy" data-testid="cs-resume" @click="act(s, 'resume')">{{ t('sd.resume') }}</button>
                    <button v-if="s.status === 'sending' || s.status === 'paused'" class="op bad" :disabled="busy" data-testid="cs-stop" @click="act(s, 'stop')">{{ t('sd.stop') }}</button>
                  </template>
                  <button class="op red" data-testid="cs-detail" @click="show(s)">{{ t('sd.detail') }}</button>
                </span></td>
              </tr>
              <tr v-if="openId === s.id && open" class="cs-detail-row">
                <td colspan="9">
                  <div v-if="skipLines(open.send).length" class="muted small cs-why">{{ skipLines(open.send).join(' · ') }}</div>
                  <table class="data cs-targets" data-testid="cs-targets">
                    <thead><tr><th>{{ t('sd.who') }}</th><th>{{ t('sd.state') }}</th><th></th></tr></thead>
                    <tbody>
                      <tr v-for="x in open.targets" :key="x.customer_id" data-testid="cs-target" :data-status="x.status">
                        <td>{{ x.name || '—' }}<span v-if="x.phone_tail" class="muted small"> · {{ x.phone_tail }}</span></td>
                        <td><span class="tag" :class="targetCls[x.status]">{{ t('sd.t_' + x.status) }}</span>
                          <span v-if="x.reason" class="muted small"> {{ t('sd.why_' + x.reason) }}</span>
                          <span v-if="x.promo" class="tag gold" style="margin-inline-start:4px">{{ t('sd.promo_tag') }}</span></td>
                        <td class="small muted">
                          <template v-if="x.sent_at">{{ when(x.sent_at) }}</template>
                          <template v-if="x.opened"> · {{ t('sd.c_opened') }}</template><template v-if="x.claimed"> · {{ t('sd.c_claimed') }}</template></td>
                      </tr>
                    </tbody>
                  </table>
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
    </section>
  </div>
  </div>
</template>

<style scoped>
tr.on > td { background: #fff7ea; }
.cs-detail-row > td { background: #fffaf2; padding: 8px 12px 12px; }
.cs-why { margin: 0 0 8px; }
.cs-targets { background: #fff; }
</style>
