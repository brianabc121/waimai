<script setup lang="ts">
// Reporting a group's message, or the group (§8.7): a reason and a line;
// it goes to the platform's community queue.
import { ref } from 'vue'
import { t } from '../../i18n'
import { GROUP_REPORT_REASONS, groupError } from '../../groups'

const props = defineProps<{ title: string; send: (reason: string, note: string) => Promise<unknown> }>()
const emit = defineEmits<{ close: []; done: [] }>()
const reason = ref(''), note = ref(''), busy = ref(false), error = ref('')
async function go() {
  if (!reason.value || busy.value) return
  busy.value = true; error.value = ''
  try { await props.send(reason.value, note.value.trim()); emit('done') } catch (e) { error.value = groupError(e) } finally { busy.value = false }
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <form class="sheet grp-report" data-testid="grp-report" @submit.prevent="go">
      <div class="sheet-head row between"><b>{{ title }}</b><button type="button" class="btn link" @click="emit('close')">{{ t('close') }}</button></div>
      <div class="grp-report-body">
        <label v-for="r in GROUP_REPORT_REASONS" :key="r" class="grp-reason" :class="{ on: reason === r }">
          <input v-model="reason" type="radio" :value="r" :data-reason="r" /> {{ t('fd.r.' + r) }}</label>
        <textarea v-model="note" rows="2" maxlength="300" :placeholder="t('fd.report_note')" data-testid="grp-report-note"></textarea>
        <div v-if="error" class="banner bad small">{{ error }}</div>
        <button class="btn primary block" :disabled="!reason || busy" data-testid="grp-report-send">{{ t('fd.report_send') }}</button>
      </div>
    </form>
  </div>
</template>

<style>
.grp-report-body { display: grid; gap: 8px; padding: 12px 16px 18px; }
.grp-reason { display: flex; gap: 8px; align-items: center; padding: 8px 10px; border: 1px solid var(--line, #e6d8c4); border-radius: 10px; cursor: pointer; }
.grp-reason.on { border-color: var(--red, #a02c20); background: #fff4ef; }
.grp-report-body textarea { font: inherit; padding: 8px 10px; border: 1px solid var(--line, #e6d8c4); border-radius: 8px; width: 100%; }
</style>
