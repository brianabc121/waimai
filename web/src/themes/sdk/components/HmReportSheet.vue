<script setup lang="ts">
// Reporting the store to the platform. Drawn only while it is open: each
// time starts with an empty form.
import { reactive } from 'vue'
import { post } from '../../../api'
import { t } from '../../../i18n'
import { useShell } from '../shell'

const sh = useShell()
const ui = sh.ui
const reasons = ['food_safety', 'wrong_info', 'bad_service', 'fraud', 'other']
const report = reactive({ reason: '', detail: '', contact: '', busy: false, error: '', done: false })
async function sendReport() {
  report.busy = true; report.error = ''
  try {
    await post(`/stores/${sh.slug}/reports`, { reason: report.reason, detail: report.detail, contact: report.contact })
    report.done = true
  } catch (e) { report.error = (e as Error).message }
  report.busy = false
}
</script>

<template>
<div class="sheet-mask" @click.self="ui.report = false">
  <form class="sheet" data-testid="report-sheet" @submit.prevent="sendReport">
    <div class="sheet-head"><h2>{{ t('sf.report') }}</h2></div>
    <div class="sheet-body stack" v-if="report.done"><div class="banner ok">{{ t('sf.report_done') }}</div></div>
    <div class="sheet-body stack" v-else>
      <div v-if="report.error" class="banner bad">{{ report.error }}</div>
      <div><div class="muted small" style="margin-bottom:4px">{{ t('sf.report_reason') }}</div>
        <label v-for="r in reasons" :key="r" class="opt"><input type="radio" name="reason" :value="r" v-model="report.reason" /><span class="grow">{{ t('rr.' + r) }}</span></label></div>
      <label class="field"><span>{{ t('sf.report_detail') }}</span><textarea v-model="report.detail" rows="3" maxlength="500"></textarea></label>
      <label class="field"><span>{{ t('sf.report_contact') }}</span><input v-model="report.contact" maxlength="80" /></label>
    </div>
    <div class="sheet-foot row">
      <button type="button" class="btn grow" @click="ui.report = false">{{ report.done ? t('close') : t('cancel') }}</button>
      <button v-if="!report.done" class="btn primary grow" :disabled="report.busy || !report.reason || (report.reason === 'other' && !report.detail.trim())">{{ t('sf.report_send') }}</button>
    </div>
  </form>
</div>
</template>
