<script setup lang="ts">
// A customer's own 常用备注 (docs/NOTE_MEMORY_DESIGN.md §7, 效果图 04): the
// switch 记住我写的备注 on top (Q10: off clears what was kept), the phrases
// by note with ✕, and 清空全部 at the bottom, asked once more in place.
import { computed, ref } from 'vue'
import { t } from '../i18n'
import { customerMemory, clearCustomerNotes, forgetCustomerNote, setRememberNotes } from '../customerMemory'
import { memSections, type MemField } from '../noteMemory'
import NoteMemoryManage from './NoteMemoryManage.vue'
import '../noteMemoryStrings'

const props = defineProps<{ fields: MemField[]; itemId?: number; itemName?: string }>()
const emit = defineEmits<{ close: [] }>()
const on = computed(() => customerMemory.value?.remember !== false)
const sections = computed(() => memSections(customerMemory.value, props.fields, props.itemId))
const asking = ref(false)
const busy = ref(false)
// said when the switch could not be saved: it stays where it was, and the notes go on being kept (or not)
const failed = ref(false)
async function flip() {
  if (busy.value) return
  busy.value = true; failed.value = false
  failed.value = !(await setRememberNotes(!on.value))
  busy.value = false
}
async function clearAll() { asking.value = false; await clearCustomerNotes() }
</script>

<template>
  <NoteMemoryManage :title="t('nm.c.title')" :sub="t('nm.c.sub')" :foot="t('nm.c.foot')" :sections="sections" :item-name="itemName"
    :empty="on ? '' : t('nm.c.off')" bottom @close="emit('close')" @forget="forgetCustomerNote">
    <div class="sw"><span><b>{{ t('nm.c.keep') }}</b><small>{{ t('nm.c.keep_sub') }}</small></span>
      <button type="button" role="switch" class="tg" :class="{ on }" :aria-checked="on" :aria-label="t('nm.c.keep')" :disabled="busy"
        data-testid="nm-keep" @click="flip"><i></i></button></div>
    <div v-if="failed" class="sw-bad" role="alert" data-testid="nm-keep-failed">{{ t('nm.c.save_failed') }}</div>
    <template #foot>
      <div v-if="sections.length" class="clr">
        <template v-if="asking">
          <span class="ask">{{ t('nm.c.clear_ask') }}</span>
          <button type="button" class="b red" data-testid="nm-clear-yes" @click="clearAll">{{ t('nm.c.clear_yes') }}</button>
          <button type="button" class="b" @click="asking = false">{{ t('cancel') }}</button>
        </template>
        <button v-else type="button" class="b" data-testid="nm-clear" @click="asking = true">{{ t('nm.c.clear') }}</button>
      </div>
    </template>
  </NoteMemoryManage>
</template>

<style scoped>
.sw { display: flex; justify-content: space-between; align-items: center; gap: 12px; padding: 12px 0; border-bottom: 1px dashed #eadcc8; }
.sw b { display: block; font-size: 15px; }
.sw-bad { color: #b42318; font-size: 13px; padding: 6px 0 0; }
.sw small { color: #8a7362; font-size: 12.5px; }
.tg { width: 48px; height: 28px; border-radius: 999px; border: 0; background: #cdbfae; position: relative; flex: none; cursor: pointer; }
.tg i { position: absolute; top: 3px; inset-inline-start: 3px; width: 22px; height: 22px; border-radius: 50%; background: #fff; transition: inset-inline-start .15s; }
.tg.on { background: #a02c20; }
.tg.on i { inset-inline-start: 23px; }
.clr { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-top: 10px; }
.ask { font-size: 13.5px; color: #3b1f14; }
.b { border: 1px solid #a02c20; color: #a02c20; background: #fff; border-radius: 999px; padding: 7px 16px; font: inherit; font-size: 13.5px; cursor: pointer; }
.b.red { background: #a02c20; color: #fff; }
</style>
