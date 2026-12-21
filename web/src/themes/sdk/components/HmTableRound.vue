<script setup lang="ts">
// A table's round before it goes to the kitchen (the cart sheet of the qr and
// ipad channels): its lines with their choices and prices, the notes for the
// whole round, and "confirm and send". HmPage shows it; a template opens it
// with useCart().show() or checkout(). The sums are the platform's.
// inline (SDK 1.1, <HmCartBar place="side"> at a table): the same round as a
// card beside the goods, always open, empty or not.
import { computed } from 'vue'
import { cartRows } from '../../../itemWords'
import { mn, money, t } from '../../../i18n'
import NotePicker from '../../../views/NotePicker.vue'
import ItemRows from '../../../views/ItemRows.vue'
import { useShell } from '../shell'

defineProps<{ inline?: boolean }>()
const sh = useShell()
const tb = sh.table!
const cur = computed(() => sh.currency.value)
const total = computed(() => sh.sums.value.now)
</script>

<template>
  <div :class="inline ? 'hm-round-side' : 'sheet-mask'" @click.self="!inline && (sh.ui.cart = false)">
    <div :class="inline ? 'hm-round-card' : 'sheet'" data-hm="round">
      <div class="sheet-head row between"><h2>{{ t('this_round') }}</h2><button v-if="tb.lines.length" class="btn link" @click="tb.clear()">{{ t('clear') }}</button></div>
      <div class="sheet-body stack">
        <p v-if="!tb.lines.length" class="muted">{{ t('cart_empty') }}</p>
        <div v-for="(l, i) in tb.lines" :key="l.key" class="row top between">
          <div class="grow">
            <div class="bold">{{ tb.item(l.item_id) ? mn(tb.item(l.item_id)!) : '—' }}</div>
            <ItemRows :rows="cartRows(tb.item(l.item_id), l.option_ids, l.note_tags, l.note, cur)" />
            <div v-if="tb.bad(l)" class="small" style="color:var(--bad)">{{ t('unavailable') }}</div>
            <div v-else class="price small">{{ money(tb.unit(l)! * l.qty, cur) }}</div>
          </div>
          <span class="stepper"><button @click="tb.changeQty(i, -1)">−</button><span>{{ l.qty }}</span><button class="fill" @click="tb.changeQty(i, 1)">+</button></span>
        </div>
        <div v-if="tb.lines.length && tb.orderNotes.value.length" class="dm-notes" data-testid="dine-order-notes">
          <NotePicker :groups="tb.orderNotes.value" :model-value="tb.tagIds.value" @update:model-value="tb.setTags($event)" />
        </div>
        <div v-if="tb.error.value" class="banner bad">{{ tb.error.value }}</div>
      </div>
      <div class="sheet-foot row between">
        <span>{{ t('subtotal') }} <b class="price">{{ money(total, cur) }}</b></span>
        <button class="btn primary" data-test="send-batch" :disabled="tb.busy.value || sh.hasUnavailable.value || !tb.lines.length" @click="tb.send()">{{ tb.busy.value ? t('placing') : inline ? t('send_to_kitchen') : t('confirm_send') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.dm-notes { border-top: 1px solid var(--line); padding-top: 10px; }
/* beside the goods: a card as tall as the screen allows, its lines scrolling */
.hm-round-card { display: flex; flex-direction: column; max-height: calc(100vh - 24px); overflow: hidden; background: #fff; color: var(--ink); border: 1px solid var(--line); border-radius: 14px; box-shadow: 0 2px 12px rgba(59, 31, 20, .05); }
.hm-round-card .sheet-body { flex: 1; min-height: 120px; overflow-y: auto; }
</style>
