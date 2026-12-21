<script setup lang="ts">
// What a table has ordered this sitting (必用 on the qr and ipad channels):
// every round with what the kitchen did with it, the sums, and that the bill
// is paid at the counter. The order is the customer's: the platform draws it,
// a template places it (usually where useTable().view is "bill"). On a phone
// the guest signed in can pay it from their store balance (用余额买单,
// docs/BALANCE_FIRST_DESIGN.md §4.4).
import { computed } from 'vue'
import { t } from '../../../i18n'
import BillLines from '../../../views/BillLines.vue'
import TotalsTable from '../../../views/TotalsTable.vue'
import TableCreditBox from '../../../views/TableCreditBox.vue'
import { useShell } from '../shell'

const sh = useShell()
const tb = sh.table
const bill = computed(() => tb?.bill.value ?? null)
</script>

<template>
  <div v-if="tb && bill" class="section stack" style="max-width:720px;margin:0 auto" data-hm="bill">
    <div v-if="tb.notice.value" class="banner ok" data-test="sent">{{ tb.notice.value }}</div>
    <BillLines :order="bill.order" />
    <div class="card" v-if="bill.order.items.length"><TotalsTable :totals="bill.order.totals" :currency="sh.currency.value" :delivery="false" :credit-paid="bill.order.credit_paid" /></div>
    <TableCreditBox v-if="!tb.ipad && bill.order.items.length" :tb="tb" :currency="sh.currency.value" />
    <div v-if="!bill.order.credit_paid || bill.order.credit_paid < bill.order.totals.total" class="banner info">{{ t('pay_at_counter') }}</div>
  </div>
</template>
