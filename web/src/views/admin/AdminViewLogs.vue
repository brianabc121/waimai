<script setup lang="ts">
// The platform opening conversations it is not part of: who, when, which and
// why (docs/SECURITY_DESIGN.md SEC-8). Only the platform's administrators
// see this page; an account that opened more than 50 conversations in an
// hour is listed on top.
import { onMounted, reactive, ref } from 'vue'
import { get } from '../../api'
import { extend, t } from '../../i18n'
import Pager from './Pager.vue'
import { fmtDateTime, qs } from './util'

extend({
  'vl.hint': ['平台打开别人的聊天（店铺和顾客、骑手会话、粉丝群、消息助手的记录）和在“订单查询”看顾客的完整联系方式，都要选原因并记在这里，保留一年。同一个人 30 分钟内重复打开同一段只记一次。平台客服是平台自己的会话，自动记为“处理客服”。', 'Every time the platform opens someone else\'s conversation (a store and a customer, a rider chat, a customer group, the message assistant\'s record) or sees a customer\'s contacts in full on Order lookup, it says why and it is noted here for a year. Opening the same one again within 30 minutes is one note. Support conversations are the platform\'s own and are noted as "handling support".'],
  'vl.alerts': ['一小时内打开超过 50 段聊天的账号', 'Accounts that opened more than 50 conversations in an hour'],
  'vl.alert_line': ['{who} 在 {hour} 这一小时打开了 {n} 段', '{who} opened {n} in the hour from {hour}'],
  'vl.all_kinds': ['全部种类', 'All kinds'],
  'vl.k.store_chat': ['店铺聊天', 'Store chat'], 'vl.k.rider_chat': ['骑手会话', 'Rider chat'], 'vl.k.group': ['粉丝群', 'Customer group'],
  'vl.k.assist_case': ['消息助手记录', 'Assistant record'], 'vl.k.support': ['平台客服', 'Support'],
  'vl.k.order': ['订单联系方式', 'Order contacts'], 'vl.open_order': ['打开订单', 'Open the order'],
  'vl.r.report': ['处理举报', 'Report'], 'vl.r.support': ['处理客服', 'Support'], 'vl.r.dispute': ['处理纠纷', 'Dispute'], 'vl.r.other': ['其他', 'Other'],
  'vl.who': ['谁', 'Who'], 'vl.what': ['哪段', 'Which'], 'vl.why': ['原因', 'Why'],
  'vl.only': ['只看这个', 'Only this'], 'vl.clear': ['看全部', 'Show all'],
})

const SIZE = 50
const kind = ref('')
const userID = ref(0), targetID = ref(0)
const page = ref(1)
const data = reactive<{ logs: any[]; total: number; alerts: any[] }>({ logs: [], total: 0, alerts: [] })
const error = ref('')

async function load() {
  try {
    Object.assign(data, await get('/admin/view-logs' + qs({ kind: kind.value, user_id: userID.value || '', target_id: targetID.value || '', page: page.value })))
    error.value = ''
  } catch (e) { error.value = (e as Error).message }
}
onMounted(load)
function reload() { page.value = 1; void load() }
function go(p: number) { page.value = p; void load() }
function only(u: number, target = 0, k = '') { userID.value = u; targetID.value = target; if (k) kind.value = k; reload() }
</script>

<template>
  <div class="adm-page">
    <p class="muted small" style="margin:0">{{ t('vl.hint') }}</p>
    <div v-if="data.alerts.length" class="banner warn" data-testid="view-alerts">
      <b>{{ t('vl.alerts') }}</b>
      <div v-for="a in data.alerts" :key="a.user_id + a.hour"><a href="#" @click.prevent="only(a.user_id)">{{ t('vl.alert_line', { who: a.who, hour: fmtDateTime(a.hour), n: a.views }) }}</a></div>
    </div>
    <div class="row wrap">
      <select v-model="kind" style="width:170px" data-testid="view-kind" @change="reload">
        <option value="">{{ t('vl.all_kinds') }}</option>
        <option v-for="k in ['store_chat', 'rider_chat', 'group', 'assist_case', 'support', 'order']" :key="k" :value="k">{{ t('vl.k.' + k) }}</option>
      </select>
      <button v-if="userID || targetID" class="btn small" @click="only(0)">{{ t('vl.clear') }}</button>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="card flush">
      <table class="data" data-testid="view-logs">
        <thead><tr><th>{{ t('ad.time') }}</th><th>{{ t('vl.who') }}</th><th>{{ t('vl.what') }}</th><th>{{ t('vl.why') }}</th><th>{{ t('ad.ip') }}</th></tr></thead>
        <tbody>
          <tr v-for="l in data.logs" :key="l.id" :data-kind="l.kind">
            <td class="num">{{ fmtDateTime(l.at) }}</td>
            <td><a href="#" :title="t('vl.only')" @click.prevent="only(l.user_id)">{{ l.who }}</a></td>
            <td><a href="#" :title="t('vl.only')" @click.prevent="only(0, l.target_id, l.kind)"><span class="tag">{{ t('vl.k.' + l.kind) }}</span> #{{ l.target_id }}</a>
              <span class="small muted"> {{ l.store }}<template v-if="l.store && l.customer"> · </template>{{ l.customer }}</span>
              <router-link v-if="l.kind === 'order'" class="small" :to="{ path: '/admin/orders', query: { id: l.target_id } }"> {{ t('vl.open_order') }}</router-link></td>
            <td>{{ t('vl.r.' + l.reason) }}<span v-if="l.note" class="small muted"> · {{ l.note }}</span></td>
            <td class="mono">{{ l.ip }}</td>
          </tr>
          <tr v-if="data.logs.length === 0"><td colspan="5" class="muted">{{ t('ad.empty') }}</td></tr>
        </tbody>
      </table>
    </div>
    <Pager :total="data.total" :page="page" :size="SIZE" @go="go" />
  </div>
</template>
