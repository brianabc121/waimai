<script setup lang="ts">
// 约看房 (docs/HOMES_DESIGN.md FY35): when, how many, a line. It goes to the
// lister as a card in the home's conversation (opened if this is the first
// word); the sheet stays open with what was filled in until the server
// takes it. The address is given in the conversation once it is confirmed.
import { ref } from 'vue'
import { t } from '../../i18n'
import { askViewing, localInput, moreError } from '../../homesMore'
import { clientId } from '../../riderChat'

const props = defineProps<{ code: string; viewTimes?: string }>()
const emit = defineEmits<{ close: []; done: [thread: number] }>()
const d = new Date(Date.now() + 24 * 3600000)
d.setHours(10, 0, 0, 0)
const at = ref(localInput(d)), people = ref(1), note = ref('')
const error = ref(''), busy = ref(false)
// one ask however many times it is sent (a retry after a cut line); another
// time or other words are another ask, which the server would take for the
// first (review bea0966 F26a-25)
let cid = clientId(), sent = ''
const min = localInput(new Date(Date.now() + 3600000)), max = localInput(new Date(Date.now() + 30 * 86400000))
async function send() {
  if (!at.value || busy.value) return
  busy.value = true; error.value = ''
  const what = JSON.stringify([at.value, people.value, note.value.trim()])
  if (sent && sent !== what) cid = clientId()
  sent = what
  try {
    const r = await askViewing(props.code, new Date(at.value).toISOString(), people.value, note.value.trim(), cid)
    emit('done', r.id)
  } catch (e) { error.value = moreError(e) } finally { busy.value = false }
}
</script>

<template>
  <div class="sheet-mask hv-mask" @click.self="emit('close')">
    <form class="sheet" data-testid="viewing-sheet" @submit.prevent="send">
      <div class="sheet-head"><b>🏠 {{ t('fy.v.h') }}</b></div>
      <div class="sheet-body hv">
        <p v-if="viewTimes" class="small times" data-testid="viewing-times">{{ t('fy.v.times', { t: viewTimes }) }}</p>
        <label class="fld"><span>{{ t('fy.v.at') }}</span><input v-model="at" type="datetime-local" :min="min" :max="max" required data-testid="viewing-at" /></label>
        <label class="fld"><span>{{ t('fy.v.people') }}</span>
          <select v-model.number="people" data-testid="viewing-people"><option v-for="n in 6" :key="n" :value="n">{{ n }}</option></select></label>
        <label class="fld"><span>{{ t('fy.v.note') }}</span><input v-model="note" maxlength="100" data-testid="viewing-note" /></label>
        <p class="small muted">{{ t('fy.v.rule') }}</p>
        <div v-if="error" class="banner bad small" data-testid="viewing-error">{{ error }}</div>
      </div>
      <div class="sheet-foot"><button class="btn primary block" :disabled="!at || busy" data-testid="viewing-send">{{ t('fy.v.send') }}</button></div>
    </form>
  </div>
</template>

<style scoped>
.hv-mask { z-index: 80; }
.hv { display: grid; gap: 12px; }
.hv .fld { display: grid; gap: 4px; font-size: 14px; }
.hv .fld span { color: var(--muted); font-size: 13px; }
.hv input, .hv select { font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 8px 10px; background: #fff; }
.times { margin: 0; background: #fff8e6; border-radius: 8px; padding: 8px 10px; color: #8a5a24; }
</style>
