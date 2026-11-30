<script setup lang="ts">
// 进群礼异常 (docs/CUSTOMER_GROUP_DESIGN.md §12.5): joining gifts taken by many
// new accounts (made in the last 7 days) from one network in an hour, or from
// one browser in a day. Nothing is done by itself: the platform looks, then
// acts on the group, the store or the accounts where it must.
import { onMounted, ref, watch } from 'vue'
import { t } from '../../../i18n'
import { groupError, groupGiftAlerts, type GiftAlert } from '../../../groups'
import { fmtDateTime } from '../util'
import './groupsAdmin'

const days = ref(7)
const list = ref<GiftAlert[] | null>(null), error = ref('')
async function load() {
  error.value = ''
  try { list.value = (await groupGiftAlerts(days.value)).alerts } catch (e) { error.value = groupError(e) }
}
onMounted(load)
watch(days, load)
const open = ref('')
const keyOf = (a: GiftAlert) => `${a.kind}|${a.key}|${a.from}`
</script>

<template>
  <div class="card cga" data-testid="cyg-alerts">
    <div class="row between">
      <p class="small muted" style="margin:0">{{ t('ad.grp.alerts_h') }}</p>
      <select v-model.number="days" data-testid="cyg-alert-days"><option v-for="d in [1, 7, 30]" :key="d" :value="d">{{ t('ad.grp.alert_days', { n: d }) }}</option></select>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="list && !list.length" class="none muted">{{ t('ad.grp.alerts_none') }}</div>
    <table v-else-if="list" class="cyg-table">
      <thead><tr><th>{{ t('ad.grp.a_kind') }}</th><th>{{ t('ad.grp.a_when') }}</th><th>{{ t('ad.grp.a_gifts') }}</th><th>{{ t('ad.grp.c_store') }}</th><th></th></tr></thead>
      <tbody>
        <template v-for="a in list" :key="keyOf(a)">
          <tr data-testid="cyg-alert" :data-kind="a.kind" @click="open = open === keyOf(a) ? '' : keyOf(a)">
            <td>{{ t('ad.grp.a_k.' + a.kind) }}<small><code>{{ a.key }}</code></small></td>
            <td>{{ fmtDateTime(a.from) }}<small>{{ t(a.kind === 'net' ? 'ad.grp.a_hour' : 'ad.grp.a_day') }}</small></td>
            <td class="hot">{{ a.gifts }}</td>
            <td>{{ a.stores.join('、') }}</td>
            <td><router-link v-for="g in a.groups" :key="g" :to="{ query: { id: g } }" @click.stop>#{{ g }} </router-link></td>
          </tr>
          <tr v-if="open === keyOf(a)" class="cga-sub">
            <td colspan="5">
              <div v-for="x in a.accounts" :key="x.id" class="cga-acc" data-testid="cyg-alert-account">
                <span>{{ t('ad.grp.a_acc', { id: x.id, phone: x.phone }) }}</span>
                <small class="muted">{{ t('ad.grp.a_made', { t: fmtDateTime(x.created) }) }} · {{ t('ad.grp.a_got', { t: fmtDateTime(x.gift_at) }) }}</small>
              </div>
            </td>
          </tr>
        </template>
      </tbody>
    </table>
  </div>
</template>

<style scoped>
.cga { display: grid; gap: 10px; }
.cga select { width: auto; padding: 6px 8px; }
.none { padding: 24px; text-align: center; }
.cyg-table { width: 100%; border-collapse: collapse; font-size: 13.5px; }
.cyg-table th, .cyg-table td { padding: 8px 10px; border-bottom: 1px solid var(--line); text-align: start; vertical-align: top; }
.cyg-table th { font-weight: 600; color: var(--muted); white-space: nowrap; }
.cyg-table tbody tr { cursor: pointer; }
.cyg-table td small { display: block; color: var(--muted); }
.cyg-table td.hot { color: #b42318; font-weight: 600; }
.cga-sub td { background: #fbf6ef; cursor: default; }
.cga-acc { display: flex; gap: 10px; flex-wrap: wrap; padding: 2px 0; }
</style>
