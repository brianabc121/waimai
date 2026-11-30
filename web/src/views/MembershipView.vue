<script setup lang="ts">
// "Store membership" (商家会员, docs/STICKER_DESIGN.md §7.4): the owner's page.
// Its state, what it gives, how to open or renew it (with the platform, by
// hand: nothing is paid in the system, Q3, Q23), and its records.
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { get, post } from '../api'
import { extend, intlTag, t } from '../i18n'
import '../officeStrings'
import { session } from '../session'
import { loadMemberBrief, memberDay, type MembershipState } from '../stickers'

extend({
  'mbr.sub': ['开通后全店都能在聊天里发动图。表情和表情符号一直免费。', 'With it, everyone at the store can send GIFs in chats. Stickers and emoji stay free.'],
  'mbr.until': ['到 {day}', 'Until {day}'], 'mbr.left': ['还剩 {n} 天', '{n} days left'], 'mbr.ended_on': ['{day} 已到期，动图重新上锁', 'Ended on {day}; GIFs are locked again'],
  'mbr.none_note': ['现在可以看动图，但不能发。', 'You can look at GIFs but not send them.'],
  'mbr.what': ['会员能做什么', 'What it gives'],
  'mbr.w_gif': ['在客户消息和平台消息里发全部动图', 'Send every GIF to customers and to the platform'], 'mbr.w_gif_on': ['已能用', 'Ready'], 'mbr.w_gif_off': ['开通后能用', 'With the membership'],
  'mbr.w_free': ['表情和表情符号一直免费，不受会员影响', 'Stickers and emoji are always free'],
  'mbr.w_more': ['以后新加的会员功能', 'Member features added later'],
  'mbr.how': ['怎么开通、续期', 'How to open or renew'],
  'mbr.step1': ['联系平台', 'Contact the platform'], 'mbr.step2': ['平台确认', 'The platform confirms'], 'mbr.step3': ['马上能用，不用重新登录', 'Works at once, no new sign-in'],
  'mbr.price': ['价格', 'Price'], 'mbr.ask': ['联系平台客服开通', 'Ask platform support'], 'mbr.wechat': ['微信 {id}', 'WeChat {id}'], 'mbr.copied': ['已复制微信号', 'WeChat ID copied'],
  'mbr.asked': ['{day} 已经联系过平台，平台会尽快回复', 'You asked the platform on {day}; they will answer soon'],
  'mbr.c.kind': ['类型', 'Kind'], 'mbr.c.period': ['会员期', 'Period'], 'mbr.c.note': ['说明', 'Note'], 'mbr.c.at': ['开通时间', 'Opened'],
})

interface Rec { id: number; kind: string; starts_at: string; ends_at: string; note: string; created_at: string; stopped_at?: string; stop_reason?: string }
interface Mine { branch_id: number; branch_name: string; state: MembershipState; records: Rec[]; settings: { price_note: string; wechat: string }; asked_at?: string }

const router = useRouter()
const bid = session.branchId!
const info = ref<Mine | null>(null), error = ref(''), note = ref('')
onMounted(async () => {
  try { info.value = await get<Mine>(`/merchant/branches/${bid}/membership`) } catch (e) { error.value = (e as Error).message }
  void loadMemberBrief(bid, true)
})
const st = computed(() => info.value?.state)
const day = (s?: string) => s ? new Date(s).toLocaleDateString(intlTag()) : ''
async function ask() {
  await post(`/merchant/branches/${bid}/membership/ask`).catch(() => null)
  void router.push({ path: '/merchant/support', query: { say: t('mbr.ask_text', { store: info.value?.branch_name ?? '' }) } })
}
async function copyWechat() {
  try { await navigator.clipboard.writeText(info.value?.settings.wechat ?? ''); note.value = t('mbr.copied') } catch { /* shown anyway */ }
  setTimeout(() => { note.value = '' }, 2500)
}
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="membership-page">
    <div class="ox-head">
      <div><h1>{{ t('mbr.nav') }}</h1><p class="ox-sub">{{ t('mbr.sub') }}</p></div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <template v-if="info && st">
      <section class="ox-panel mbv-state" :class="st.status" data-testid="membership-state" :data-status="st.status">
        <span class="mbv-badge">{{ t('mbr.s.' + st.status) }}</span>
        <div class="grow">
          <b v-if="st.active">{{ t('mbr.until', { day: memberDay(st.ends_at) }) }} · {{ t('mbr.left', { n: st.days_left ?? 0 }) }}</b>
          <b v-else-if="st.status === 'ended'">{{ t('mbr.ended_on', { day: memberDay(st.ends_at) }) }}</b>
          <b v-else>{{ t('mbr.none_note') }}</b>
          <div v-if="st.soon" class="small bad">{{ t('mbr.banner', { day: memberDay(st.ends_at), n: st.days_left ?? 0 }) }}</div>
        </div>
      </section>
      <div class="ox-split">
        <section class="ox-panel">
          <h3>{{ t('mbr.what') }}</h3>
          <ul class="mbv-list">
            <li><span>🎞 {{ t('mbr.w_gif') }}</span><i class="ox-tag" :class="{ on: st.active }">{{ st.active ? t('mbr.w_gif_on') : t('mbr.w_gif_off') }}</i></li>
            <li><span>😊 {{ t('mbr.w_free') }}</span></li>
            <li><span>✨ {{ t('mbr.w_more') }}</span></li>
          </ul>
        </section>
        <section class="ox-panel">
          <h3>{{ t('mbr.how') }}</h3>
          <ol class="mbv-steps"><li>{{ t('mbr.step1') }}</li><li>{{ t('mbr.step2') }}</li><li>{{ t('mbr.step3') }}</li></ol>
          <div class="mbv-price"><small>{{ t('mbr.price') }}</small><span data-testid="membership-price">{{ info.settings.price_note || t('mbr.price_ask') }}</span></div>
          <div class="row wrap" style="gap:8px;margin-top:10px">
            <button class="btn primary" data-testid="membership-ask" @click="ask">{{ t('mbr.ask') }}</button>
            <button v-if="info.settings.wechat" class="btn" data-testid="membership-wechat" @click="copyWechat">{{ t('mbr.wechat', { id: info.settings.wechat }) }}</button>
          </div>
          <div v-if="note" class="small ok" style="margin-top:6px">{{ note }}</div>
          <div v-if="info.asked_at" class="small muted" style="margin-top:6px" data-testid="membership-asked">{{ t('mbr.asked', { day: day(info.asked_at) }) }}</div>
        </section>
      </div>
      <section class="ox-panel">
        <div class="ox-panel-h"><h2>{{ t('mbr.records') }}</h2></div>
        <div v-if="!info.records.length" class="ox-empty">{{ t('mbr.no_records') }}</div>
        <div v-else class="ox-scroll">
          <table class="data" data-testid="membership-records">
            <thead><tr><th>{{ t('mbr.c.kind') }}</th><th>{{ t('mbr.c.period') }}</th><th>{{ t('mbr.c.note') }}</th><th>{{ t('mbr.c.at') }}</th></tr></thead>
            <tbody>
              <tr v-for="r in info.records" :key="r.id">
                <td><span class="ox-tag">{{ t('mbr.k.' + r.kind) }}</span></td>
                <td>{{ day(r.starts_at) }} – {{ day(r.ends_at) }}
                  <div v-if="r.stopped_at" class="small bad">{{ t('mbr.stopped', { day: day(r.stopped_at), r: r.stop_reason ?? '' }) }}</div></td>
                <td class="small">{{ r.note }}</td>
                <td class="small muted">{{ day(r.created_at) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </template>
  </div>
  </div>
</template>

<style>
.mbv-state { display: flex; gap: 14px; align-items: center; }
.mbv-badge { flex: none; font-weight: 800; font-size: 15px; padding: 8px 14px; border-radius: 10px; background: #f3ebdf; color: #5b4636; }
.mbv-state.active .mbv-badge, .mbv-state.trial .mbv-badge { background: linear-gradient(135deg, #f8d27a, #e6b54a); color: #5c1a0f; }
.mbv-state.ended .mbv-badge { background: #fde8e6; color: var(--bad, #b42318); }
.mbv-list { list-style: none; margin: 0; padding: 0; display: grid; gap: 10px; }
.mbv-list li { display: flex; justify-content: space-between; gap: 8px; align-items: center; }
.mbv-list .ox-tag.on { background: #e7f6ec; color: #1a7f37; }
.mbv-steps { margin: 0 0 10px; padding-inline-start: 20px; display: grid; gap: 4px; }
.mbv-price { background: #faf6ee; border-radius: 10px; padding: 8px 12px; display: grid; gap: 2px; white-space: pre-wrap; }
.mbv-price small { color: #8a6d3b; }
</style>
