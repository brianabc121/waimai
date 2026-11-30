<script setup lang="ts">
// Reporting a job or a message of a conversation (docs/SECONDHAND_JOBS_DESIGN.md §8.5).
import { reactive } from 'vue'
import { t } from '../../i18n'
import { jobError } from '../../jobs'

const props = withDefaults(defineProps<{ reasons: readonly string[]; send: (reason: string, note: string) => Promise<unknown>; prefix?: string; title?: string; after?: string }>(), { prefix: 'jb.r.', title: '', after: '' })
const emit = defineEmits<{ close: []; done: [] }>()
const rep = reactive({ reason: '', note: '', busy: false, error: '' })
async function go() {
  rep.busy = true; rep.error = ''
  try { await props.send(rep.reason, rep.note.trim()); emit('done') } catch (e) { rep.error = jobError(e) }
  rep.busy = false
}
</script>

<template>
  <div class="sheet-mask jrep" @click.self="emit('close')">
    <form class="sheet" data-testid="job-report" @submit.prevent="go">
      <div class="sheet-head"><b>{{ title || t('jb.r.title') }}</b></div>
      <div class="sheet-body">
        <div class="reasons">
          <label v-for="r in reasons" :key="r" :class="{ on: rep.reason === r }"><input v-model="rep.reason" type="radio" :value="r" :data-reason="r" /> {{ t(prefix + r) }}</label>
        </div>
        <textarea v-model="rep.note" rows="2" maxlength="300" :placeholder="t('jb.r.note_ph')" data-testid="job-report-note"></textarea>
        <div v-if="rep.error" class="banner bad small">{{ rep.error }}</div>
      </div>
      <div class="sheet-foot"><button class="btn primary block" :disabled="!rep.reason || rep.busy" data-testid="job-report-send">{{ t('jb.r.send') }}</button>
        <p v-if="after" class="after small muted">{{ after }}</p></div>
    </form>
  </div>
</template>

<style scoped>
.jrep { z-index: 85; }
.reasons { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; margin-bottom: 10px; }
.reasons label { display: flex; align-items: center; gap: 6px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; cursor: pointer; font-size: 14px; }
.reasons label.on { border-color: var(--red, #9b1c1c); color: var(--red, #9b1c1c); }
textarea { width: 100%; box-sizing: border-box; resize: vertical; font: inherit; font-size: 15px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; }
.banner { margin-top: 8px; }
.after { margin: 8px 0 0; text-align: center; }
</style>
