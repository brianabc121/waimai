<script setup lang="ts">
// "让 TA 付款" in a chat's tools (docs/PAY_FOR_ME_DESIGN.md §4.2): which of the
// customer's orders a friend could pay, sent to the friend or the group this
// chat is with. One nobody was asked for yet is asked for first.
import { computed, onMounted, ref } from 'vue'
import { money, t } from '../../i18n'
import { whenShort } from '../../groups'
import { PAY_NOTE_MAX, askPay, goodsLine, payAskables, payForError, sendPayAsk, type PayAskable } from '../../payFor'

const props = defineProps<{ to: { handle?: string; group?: number }; name: string }>()
const emit = defineEmits<{ close: []; sent: [] }>()
const list = ref<PayAskable[] | null>(null)
const one = ref<PayAskable | null>(null)
const note = ref(''), busy = ref(false), error = ref('')
const pics = (o: PayAskable) => o.goods.filter(g => g.image_url).slice(0, 3)
const none = computed(() => !!list.value && !list.value.length)
async function read() {
  try {
    list.value = await payAskables()
    one.value = list.value.find(o => o.token === one.value?.token) ?? (list.value.length === 1 ? list.value[0] : null)
  } catch (e) { list.value ??= []; error.value = payForError(e) }
}
onMounted(read)
async function send() {
  const o = one.value
  if (!o || busy.value) return
  busy.value = true; error.value = ''
  try {
    if (!o.asked) { await askPay(o.token, note.value.trim()); o.asked = true }
    await sendPayAsk(o.token, props.to, note.value.trim())
    emit('sent'); emit('close')
  } catch (e) { error.value = payForError(e, o.currency); await read() } finally { busy.value = false }
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet pao" role="dialog" :aria-label="t('dfc.s.title')" data-testid="pay-orders">
      <div class="sheet-head row between"><b>{{ t('dfc.s.title') }}</b><button type="button" class="btn link" data-testid="pay-orders-close" @click="emit('close')">{{ t('close') }}</button></div>
      <div class="sheet-body">
        <p v-if="!list" class="muted small">{{ t('loading') }}</p>
        <p v-else-if="none && !error" class="muted small none" data-testid="pay-orders-none">{{ t('dfc.s.none') }}</p>
        <button v-for="o in list ?? []" :key="o.token" type="button" class="ord" role="radio" :aria-checked="one?.token === o.token" :class="{ on: one?.token === o.token }" data-testid="pay-order" @click="one = o">
          <span v-if="pics(o).length" class="pics"><img v-for="(g, i) in pics(o)" :key="i" v-small="40" :src="g.image_url" alt="" loading="lazy" /></span>
          <span class="grow"><b>{{ o.store }}</b><small>{{ goodsLine(o.goods, o.pieces) }} · {{ whenShort(o.created_at) }}</small></span>
          <b class="amt">{{ money(o.amount, o.currency) }}</b><i class="dot" aria-hidden="true"></i></button>
      </div>
      <div class="sheet-foot foot">
        <label v-if="!none" class="note"><input v-model="note" :maxlength="PAY_NOTE_MAX" :placeholder="t('dfc.to.note_ph')" data-testid="pay-orders-note" /><small>{{ [...note].length }}/{{ PAY_NOTE_MAX }}</small></label>
        <div v-if="error" class="banner bad small" data-testid="pay-orders-error">{{ error }}</div>
        <button v-if="!none" type="button" class="btn primary block" :disabled="!one || busy" data-testid="pay-orders-send" @click="send">{{ t('dfc.to.send', { n: name }) }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.pao { background: var(--paper, #fffdf8); } .pao .btn { border-radius: 999px; }
.none { line-height: 1.7; }
.ord { display: flex; align-items: center; gap: 10px; width: 100%; min-height: 58px; padding: 8px 2px; border: 0; border-bottom: 1px solid #f0e6d8; background: none; font: inherit; color: var(--ink); text-align: start; cursor: pointer; }
.pics { display: flex; flex: none; } .pics img { width: 40px; height: 40px; border-radius: 8px; object-fit: cover; border: 2px solid var(--paper, #fffdf8); box-sizing: border-box; } .pics img + img { margin-inline-start: -18px; }
.grow { flex: 1; min-width: 0; display: grid; gap: 1px; } .grow b { font-weight: 600; font-size: 15px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; } .grow small { color: var(--muted); font-size: 12px; }
.amt { flex: none; color: var(--red, #9f2a1f); font-size: 15px; }
.dot { flex: none; width: 20px; height: 20px; border-radius: 50%; border: 1.5px solid #cdbda8; background: #fff; box-sizing: border-box; } .on .dot { border: 6px solid var(--red, #9f2a1f); }
.foot { display: grid; gap: 10px; }
.note { display: flex; align-items: center; gap: 8px; border: 1px solid var(--line); border-radius: 10px; background: #fff; padding: 0 12px; }
.note input { flex: 1; min-width: 0; border: 0; outline: 0; background: none; padding: 10px 0; font: inherit; font-size: 15px; } .note small { color: var(--muted); font-size: 12px; }
</style>
