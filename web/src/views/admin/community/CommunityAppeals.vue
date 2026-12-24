<script setup lang="ts">
// "申诉" (docs/FEED_PLAZA_DESIGN.md §11.5): the writer said a decision was
// wrong; another administrator looks again and keeps it or undoes it.
// Undone, the words are shown again, a mute is lifted and it no longer counts.
import { onMounted, reactive, ref, watch } from 'vue'
import { t } from '../../../i18n'
import { communityError, type ModAction } from '../../../posts'
import { clock } from '../../../video/plan'
import { fmtDateTime } from '../util'
import { appeals, decideAppeal } from './community'

const status = ref<'open' | 'done'>('open')
const list = ref<ModAction[]>([]), error = ref(''), busy = ref(false)
const notes = reactive<Record<number, string>>({})
async function load() {
  error.value = ''
  try { list.value = (await appeals(status.value)).appeals } catch (e) { error.value = communityError(e) }
}
onMounted(load)
watch(status, load)
async function answer(a: ModAction, overturn: boolean) {
  busy.value = true; error.value = ''
  try { await decideAppeal(a.id, overturn, (notes[a.id] ?? '').trim()); await load() } catch (e) { error.value = communityError(e) } finally { busy.value = false }
}
const who = (a: ModAction) => a.branch_id && !a.customer_id ? t('cy.who_store', { name: a.who ?? '' }) : a.who || '—'
</script>

<template>
  <div class="page cya" data-testid="community-appeals">
    <div class="seg">
      <button type="button" :class="{ on: status === 'open' }" @click="status = 'open'">{{ t('cy.ap.open') }}</button>
      <button type="button" :class="{ on: status === 'done' }" data-testid="cya-done" @click="status = 'done'">{{ t('cy.ap.done') }}</button>
    </div>
    <p class="small muted" style="margin:0">{{ t('cy.ap.same') }}</p>
    <div v-if="error" class="banner bad" data-testid="cya-error">{{ error }}</div>
    <div v-if="!list.length" class="card muted small" style="text-align:center">{{ t('cy.ap.none') }}</div>
    <div v-for="a in list" :key="a.id" class="card ap" data-testid="cya-appeal" :data-id="a.id">
      <div class="row between"><b>{{ who(a) }}</b><small class="muted">{{ fmtDateTime(a.appeal_at ?? a.at) }}</small></div>
      <div class="small">
        <span class="tag">{{ t('cy.a.' + a.kind) }}</span> {{ a.rule ? t('cy.ai_rule', { rule: a.rule }) : t('cy.ai_why', { why: a.note ?? '' }) }} · {{ fmtDateTime(a.at) }} · {{ t('cy.ap.by', { who: a.by || '—' }) }}
        <template v-if="a.copied"> · {{ t('fd.a_copied') }}</template><template v-if="a.at_secs != null"> · {{ t('fd.a_at', { at: clock(a.at_secs) }) }}</template>
        <RouterLink v-if="a.case_id" :to="`/admin/community?case=${a.case_id}`" data-testid="cya-case">{{ t('cy.ap.case') }}</RouterLink>
      </div>
      <div v-if="a.excerpt" class="ex">“{{ a.excerpt }}”</div>
      <div class="why"><b class="small">{{ t('cy.ap.text') }}</b><div>{{ a.appeal_text }}</div></div>
      <template v-if="a.appeal === 'open'">
        <input v-model="notes[a.id]" maxlength="500" :placeholder="t('cy.ap.note')" data-testid="cya-note" />
        <div class="row ops">
          <button class="btn small" :disabled="busy" data-testid="cya-uphold" @click="answer(a, false)">{{ t('cy.ap.uphold') }}</button>
          <button class="btn small primary" :disabled="busy" data-testid="cya-overturn" @click="answer(a, true)">{{ t('cy.ap.overturn') }}</button>
        </div>
      </template>
      <div v-else class="small"><span class="tag" :class="a.appeal === 'overturned' ? 'ok' : ''">{{ t('cy.ap.' + a.appeal) }}</span>
        {{ a.appeal_by }}<template v-if="a.appeal_note"> · {{ a.appeal_note }}</template></div>
    </div>
  </div>
</template>

<style scoped>
.cya { display: grid; gap: 12px; max-width: 860px; }
.seg { display: inline-flex; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; background: #fff; justify-self: start; }
.seg button { border: 0; border-inline-end: 1px solid var(--line); background: none; color: var(--ink); padding: 5px 14px; cursor: pointer; font: inherit; }
.seg button:last-child { border-inline-end: 0; }
.seg button.on { background: var(--brand); color: #fff; }
.ap { display: grid; gap: 8px; }
.row.between { display: flex; justify-content: space-between; gap: 8px; }
.ex { background: #fbf5ec; border-radius: 6px; padding: 6px 10px; white-space: pre-wrap; overflow-wrap: anywhere; }
.why { border-inline-start: 3px solid var(--line); padding-inline-start: 10px; white-space: pre-wrap; }
.ap input { font: inherit; padding: 6px 8px; border: 1px solid var(--line); border-radius: 6px; }
.ops { display: flex; gap: 8px; justify-content: flex-end; }
</style>
