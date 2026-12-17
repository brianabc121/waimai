<script setup lang="ts">
// Why the platform opens a conversation it is not part of
// (docs/SECURITY_DESIGN.md SEC-8). Asked once per conversation for half an
// hour; the answer and who asked are kept on the "查看记录" page.
import { computed, ref } from 'vue'
import { extend, t } from '../../i18n'
import { viewAsk, type ViewWhy } from '../../viewReason'

extend({
  'vr.title': ['为什么打开这段聊天？', 'Why do you open this conversation?'],
  'vr.hint': ['平台每次打开别人的聊天都会记下谁、什么时候、为什么，平台管理员能在“查看记录”里看到。', 'Every time the platform opens someone\'s conversation, who, when and why are kept on the "Views" page for the administrators.'],
  'vr.title_contacts': ['为什么看这位顾客的完整联系方式？', 'Why do you look at this customer\'s contacts in full?'],
  'vr.hint_contacts': ['平台每次看订单上完整的手机号和联系方式都会记下谁、什么时候、为什么，平台管理员能在“查看记录”里看到。', 'Every time the platform sees the whole phone and contacts on an order, who, when and why are kept on the "Views" page for the administrators.'],
  'vr.report': ['处理举报', 'Handling a report'],
  'vr.support': ['处理客服', 'Handling a support request'],
  'vr.dispute': ['处理纠纷', 'Handling a dispute'],
  'vr.other': ['其他', 'Something else'],
  'vr.note_ph': ['写一句为什么（其他必填）', 'Say why in a few words (needed for "something else")'],
  'vr.open': ['打开', 'Open'],
  'vr.cancel': ['不看了', 'Cancel'],
})

const reason = ref<ViewWhy['reason'] | ''>('')
const note = ref('')
const ok = computed(() => !!reason.value && (reason.value !== 'other' || note.value.trim() !== ''))
const answer = (w: ViewWhy | null) => viewAsk.answer?.(w)
</script>

<template>
  <div class="drawer-mask" @click="answer(null)"></div>
  <form class="reasonbox card stack" role="dialog" aria-modal="true" data-testid="view-reason" @submit.prevent="ok && answer({ reason: reason as ViewWhy['reason'], note: note.trim() })">
    <h2>{{ t(viewAsk.what === 'contacts' ? 'vr.title_contacts' : 'vr.title') }}</h2>
    <p class="muted small" style="margin:0">{{ t(viewAsk.what === 'contacts' ? 'vr.hint_contacts' : 'vr.hint') }}</p>
    <div class="reasons">
      <label v-for="r in ['report', 'support', 'dispute', 'other'] as const" :key="r" class="reason" :class="{ on: reason === r }">
        <input v-model="reason" type="radio" name="vr" :value="r" :data-testid="'view-reason-' + r" />{{ t('vr.' + r) }}</label>
    </div>
    <input v-model="note" maxlength="200" :placeholder="t('vr.note_ph')" data-testid="view-reason-note" />
    <div class="row" style="justify-content:flex-end;gap:8px">
      <button type="button" class="btn" @click="answer(null)">{{ t('vr.cancel') }}</button>
      <button class="btn primary" :disabled="!ok" data-testid="view-reason-open">{{ t('vr.open') }}</button>
    </div>
  </form>
</template>

<style scoped>
.drawer-mask { position: fixed; inset: 0; background: rgba(0,0,0,.35); z-index: 90; }
.reasonbox { position: fixed; left: 50%; top: 14vh; transform: translateX(-50%); width: min(420px, calc(100vw - 32px)); z-index: 91; }
.reasonbox h2 { margin: 0; font-size: 17px; }
.reasons { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.reason { display: flex; align-items: center; gap: 6px; border: 1px solid var(--line); border-radius: 8px; padding: 9px 10px; cursor: pointer; font-size: 14px; }
.reason.on { border-color: var(--brand); background: #fff6f0; }
.reason input { margin: 0; }
</style>
