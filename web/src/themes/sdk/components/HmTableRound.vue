<script setup lang="ts">
// A table's round before it goes to the kitchen (the cart sheet of the qr and
// ipad channels): its lines with their choices and prices, the notes for the
// whole round, and "confirm and send". HmPage shows it; a template opens it
// with useCart().show() or checkout(). The sums are the platform's.
import { computed } from 'vue'
import { cartRows } from '../../../itemWords'
import { mn, money, t } from '../../../i18n'
import NotePicker from '../../../views/NotePicker.vue'
import ItemRows from '../../../views/ItemRows.vue'
import { useShell } from '../shell'

const sh = useShell()
const tb = sh.table!
const cur = computed(() => sh.currency.value)
const total = computed(() => sh.sums.value.now)
</script>

<template>
  <div class="sheet-mask" @click.self="sh.ui.cart = false">
    <div class="sheet" data-hm="round">
      <div class="sheet-head row between"><h2>{{ t('this_round') }}</h2><button class="btn link" @click="tb.clear()">{{ t('clear') }}</button></div>
      <div class="sheet-body stack">
        <div v-for="(l, i) in tb.lines" :key="l.key" class="row top between">
          <div class="grow">
            <div class="bold">{{ tb.item(l.item_id) ? mn(tb.item(l.item_id)!) : '—' }}</div>
            <ItemRows :rows="cartRows(tb.item(l.item_id), l.option_ids, l.note_tags, l.note, cur)" />
            <div v-if="tb.bad(l)" class="small" style="color:var(--bad)">{{ t('unavailable') }}</div>
            <div v-else class="price small">{{ money(tb.unit(l)! * l.qty, cur) }}</div>
          </div>
          <span class="stepper"><button @click="tb.changeQty(i, -1)">−</button><span>{{ l.qty }}</span><button class="fill" @click="tb.changeQty(i, 1)">+</button></span>
        </div>
        <div v-if="tb.orderNotes.value.length" class="dm-notes" data-testid="dine-order-notes">
          <NotePicker :groups="tb.orderNotes.value" :model-value="tb.tagIds.value" @update:model-value="tb.setTags($event)" />
        </div>
        <div v-if="tb.error.value" class="banner bad">{{ tb.error.value }}</div>
      </div>
      <div class="sheet-foot row between">
        <span>{{ t('subtotal') }} <b class="price">{{ money(total, cur) }}</b></span>
        <button class="btn primary" data-test="send-batch" :disabled="tb.busy.value || sh.hasUnavailable.value" @click="tb.send()">{{ tb.busy.value ? t('placing') : t('confirm_send') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.dm-notes { border-top: 1px solid var(--line); padding-top: 10px; }
</style>
