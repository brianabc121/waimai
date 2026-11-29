<script setup lang="ts">
// The line under a customer's chat header while the message assistant is on
// it, or has handed the request on (docs/MESSAGE_ASSISTANT_DESIGN.md §6.1).
import { computed } from 'vue'
import { t } from '../../i18n'
import type { AssistState } from '../../chat'
import '../../assist'

const props = defineProps<{ state?: AssistState | null; support?: boolean; blocked?: boolean }>()
const emit = defineEmits<{ staff: [] }>()
const on = computed(() => props.state?.state === 'active' || props.state?.state === 'confirming')
</script>

<template>
  <div v-if="on" class="ast-bar" data-testid="assist-bar" data-state="on">
    <i class="dot"></i><span class="grow">{{ t(support ? 'ast.bar_on_support' : 'ast.bar_on') }}</span>
    <button v-if="!blocked" type="button" data-testid="assist-to-staff" @click="emit('staff')">{{ t(support ? 'ast.to_support' : 'ast.to_staff') }}</button>
  </div>
  <div v-else-if="state?.state === 'pending'" class="ast-bar handed" data-testid="assist-bar" data-state="handed">
    <i class="dot"></i><span class="grow">{{ t(support ? 'ast.bar_handed_support' : 'ast.bar_handed') }}</span>
  </div>
</template>

<style>
.ast-bar { display: flex; gap: 10px; align-items: center; padding: 8px 14px; background: #fff7e0; color: #6b4a00; font-size: 13.5px; border-bottom: 1px solid #f1e3b5; flex: none; }
.ast-bar .dot { width: 8px; height: 8px; border-radius: 50%; background: #e0a800; flex: none; }
.ast-bar .grow { flex: 1; min-width: 0; }
.ast-bar button { flex: none; border: 1px solid var(--brand, #a02c20); color: var(--brand, #a02c20); background: #fff; border-radius: 14px; padding: 3px 12px; font: inherit; font-size: 13px; cursor: pointer; }
.ast-bar.handed { background: #e8f5ee; color: #1d6b42; border-bottom-color: #cfe8da; }
.ast-bar.handed .dot { background: #23a35a; }
</style>
