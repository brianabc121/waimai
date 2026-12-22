<script setup lang="ts">
// 复核 (docs/NEWS_DESK_DESIGN.md §10.2): first for the reviewer of a story
// waiting for them. The checks as the writer sees them (a story not
// passing them is not sent, so they are green); why it is theirs to review;
// how the writer checked each fact, so a few are enough to look at; what
// changed since the last time it was sent ("第 2 次提交，和上次比改了 3
// 处"), or, for a published story's change, since what is out; then send it
// back with a reason (kept in the notes) or approve it, which opens the
// publishing panel.
import { ref } from 'vue'
import { t } from '../../../i18n'
import { fmtDateTime } from '../util'
import type { NewsFact } from './newsAdmin'

const props = defineProps<{
  left: number; why: string[]; facts: NewsFact[]; submits: number; changes: number | null; pendingReview: boolean
  correction?: string; busy: boolean
}>()
const emit = defineEmits<{ diff: []; return: [string]; approve: []; jump: [string] }>()
const reason = ref('')
const how = (x: NewsFact) => x.how === 'other' ? t('ad.nw.d.rv.how_other', { basis: x.basis ?? '' }) : t('ad.nw.d.rv.how_' + (x.how || 'ok'))
</script>

<template>
  <div class="srev" data-testid="nf-review">
    <section>
      <h4>{{ t('ad.nw.d.rv.checks') }}</h4>
      <p v-if="!props.left" class="okc">✓ {{ t('ad.nw.d.p.checks_ok') }}</p>
      <button v-else type="button" class="badc" @click="emit('jump', 'check')">! {{ t('ad.nw.d.rv.checks_bad', { n: props.left }) }} ›</button>
    </section>
    <section>
      <h4>{{ t('ad.nw.d.rv.why') }}</h4>
      <p v-if="pendingReview" class="warnc">{{ t('ad.nw.d.rv.why_fact') }}<template v-if="correction"><br />{{ t('ad.nw.d.rv.correction', { text: correction }) }}</template></p>
      <ul v-if="why.length"><li v-for="w in why" :key="w">{{ w }}</li></ul>
      <small class="muted">{{ t('ad.nw.d.rv.not_own') }}</small>
    </section>
    <section v-if="facts.length">
      <h4>{{ t('ad.nw.d.rv.facts') }}</h4>
      <div v-for="(x, i) in facts" :key="i" class="fact" data-testid="nf-review-fact">
        <b>{{ x.x }}</b>
        <small v-if="x.ok">{{ how(x) }}<template v-if="x.by"> · {{ x.by }}</template><template v-if="x.at"> · {{ fmtDateTime(x.at) }}</template></small>
        <small v-else class="badc">{{ t('ad.nw.d.rv.fact_open') }}</small>
      </div>
    </section>
    <section v-if="changes !== null">
      <h4>{{ t('ad.nw.d.rv.since') }}</h4>
      <p data-testid="nf-review-since">{{ pendingReview ? t('ad.nw.d.rv.since_live', { n: changes }) : t('ad.nw.d.rv.since_last', { k: submits, n: changes }) }}</p>
      <button v-if="changes" type="button" class="btn sm" data-testid="nf-review-diff" @click="emit('diff')">{{ t('ad.nw.d.rv.see') }}</button>
    </section>
    <section>
      <h4>{{ t('ad.nw.d.rv.decide') }}</h4>
      <textarea v-model="reason" rows="2" maxlength="300" :placeholder="t('ad.nw.d.rv.reason')" data-testid="nf-review-reason"></textarea>
      <div class="row">
        <button type="button" class="btn" :disabled="busy || !reason.trim()" data-testid="nf-review-return" @click="emit('return', reason.trim())">{{ t('ad.nw.d.return') }}</button>
        <button type="button" class="btn primary" :disabled="busy" data-testid="nf-review-approve" @click="emit('approve')">{{ t('ad.nw.d.approve') }}</button>
      </div>
      <small class="muted">{{ t('ad.nw.d.rv.reason_hint') }}</small>
    </section>
  </div>
</template>

<style scoped>
.srev { display: grid; gap: 16px; }
section { display: grid; gap: 6px; justify-items: start; }
h4 { margin: 0; font-size: 12.5px; color: #8a7767; font-weight: 600; }
section p { margin: 0; font-size: 14px; line-height: 1.5; }
ul { margin: 0; padding-inline-start: 18px; font-size: 14px; }
.okc { color: #2f6b2f; }
.badc { color: #9b1c1c; border: 0; background: none; padding: 0; font: inherit; cursor: pointer; text-align: start; }
.warnc { color: #8a5300; background: #fff4e0; border-radius: 8px; padding: 6px 10px; font-size: 13px; }
.fact { display: grid; gap: 2px; padding: 6px 0; border-top: 1px dashed #eee3d6; justify-self: stretch; }
.fact b { font-weight: 600; font-size: 14px; }
.fact small { color: #6f5a4b; }
textarea { width: 100%; font: inherit; justify-self: stretch; }
.row { display: flex; gap: 8px; }
</style>
