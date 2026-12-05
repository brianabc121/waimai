<script setup lang="ts">
// The ten backup codes, shown once: each opens the account once when the
// phone with the authenticator app is not at hand (docs/SECURITY_DESIGN.md SEC-6).
import { ref } from 'vue'
import { t } from '../i18n'
import './twoStepStrings'

const props = defineProps<{ codes: string[]; first?: boolean }>()
const emit = defineEmits<{ (e: 'done'): void }>()
const copied = ref(false)

async function copy() {
  try { await navigator.clipboard.writeText(props.codes.join('\n')); copied.value = true } catch { copied.value = false }
}
function save() {
  const a = document.createElement('a')
  a.href = URL.createObjectURL(new Blob([props.codes.join('\n') + '\n'], { type: 'text/plain' }))
  a.download = 'backup-codes.txt'
  a.click()
  URL.revokeObjectURL(a.href)
}
</script>

<template>
  <div class="stack" data-testid="backup-codes">
    <h2 class="tsh">{{ t(first ? 'ts.on_title' : 'ts.backup_title') }}</h2>
    <p class="small muted" style="margin:0">{{ t('ts.backup_keep') }}</p>
    <ol class="bcodes">
      <li v-for="c in codes" :key="c"><code>{{ c }}</code></li>
    </ol>
    <div class="row" style="gap:8px">
      <button type="button" class="btn" @click="copy">{{ t(copied ? 'ts.copied' : 'ts.copy') }}</button>
      <button type="button" class="btn" @click="save">{{ t('ts.download') }}</button>
    </div>
    <button type="button" class="btn primary block big" data-testid="backup-codes-done" @click="emit('done')">{{ t('ts.saved_them') }}</button>
  </div>
</template>

<style scoped>
.tsh { margin: 0; font-size: 18px; }
.bcodes { display: grid; grid-template-columns: 1fr 1fr; gap: 6px 18px; margin: 0; padding: 12px 12px 12px 34px; background: #f6f7f9; border-radius: 10px; }
.bcodes code { font-size: 15px; letter-spacing: 1px; }
</style>
