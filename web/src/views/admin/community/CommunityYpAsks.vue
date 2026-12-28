<script setup lang="ts">
// 黄页's 号码投诉 and 认领申请 (docs/YELLOW_PAGES_DESIGN.md HY34, HY40, HY43,
// HY58): a number someone proved is their private one, hidden already,
// taken off or shown again; a claim with photos or an appeal, the photos
// and proof in 平台客服 beside each person's chat, agreed or refused with
// why. Everyone is told.
import { ref, watch } from 'vue'
import { ApiError } from '../../../api'
import { t } from '../../../i18n'
import { catName, whereText } from '../../../yp'
import { fmtDate } from '../util'
import { adminYpClaims, adminYpNumbers, decideYpClaim, decideYpNumber, type AdminYpClaim, type AdminYpNumber, type AdminYpWho } from './ypAdmin'

const props = defineProps<{ kind: 'claims' | 'numbers' }>()
const emit = defineEmits<{ changed: [] }>()
const status = ref(props.kind === 'claims' ? 'pending' : 'open')
const claims = ref<AdminYpClaim[]>([]), numbers = ref<AdminYpNumber[]>([])
const why = ref<Record<number, string>>({}), busy = ref(0), error = ref(''), note = ref('')
const STATUSES = props.kind === 'claims' ? ['pending', 'approved', 'rejected', 'gone'] : ['open', 'upheld', 'rejected']
// one who may not keep it by now: why, in the platform's words
const say = (e: unknown) => {
  if (!(e instanceof ApiError)) return String(e)
  if (e.code !== 'YP_CLAIMER_CANT') return e.message
  const k = 'ad.yp.cant.' + String((e.details as { why?: string } | undefined)?.why ?? ''), s = t(k)
  return t('ad.yp.claimer_cant', { why: s === k ? e.message : s })
}
const whoLine = (w?: AdminYpWho | null) => w ? `${w.nickname} @${w.handle}` + (w.removed ? ' · ' + t('ad.yp.who_line', { n: w.removed }) : '') : '—'

async function load() {
  error.value = ''
  try {
    if (props.kind === 'claims') claims.value = await adminYpClaims(status.value)
    else numbers.value = await adminYpNumbers(status.value)
  } catch (e) { error.value = say(e) }
}
watch(status, load, { immediate: true })
async function decide(id: number, yes: boolean) {
  const w = (why.value[id] ?? '').trim()
  if (props.kind === 'claims' && !yes && !w) { error.value = t('ad.yp.need_why'); return }
  busy.value = id; error.value = ''
  try {
    if (props.kind === 'claims') await decideYpClaim(id, yes, w)
    else await decideYpNumber(id, yes, w)
    note.value = t('ad.yp.done')
    emit('changed')
    await load()
  } catch (e) { error.value = say(e) }
  busy.value = 0
}
</script>

<template>
  <div class="card cyq" :data-testid="'cyy-' + kind">
    <p class="small muted">{{ kind === 'claims' ? t('ad.yp.claims_h') : t('ad.yp.numbers_h') }}</p>
    <label class="small">{{ t('ad.yp.status') }}
      <select v-model="status" :data-testid="'cyy-' + kind + '-status'"><option v-for="s in STATUSES" :key="s" :value="s">{{ t((kind === 'claims' ? 'ad.yp.cs.' : 'ad.yp.ns.') + s) }}</option></select></label>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="note" class="banner ok" @click="note = ''">{{ note }}</div>

    <template v-if="kind === 'claims'">
      <p v-if="!claims.length" class="muted small">{{ t('ad.yp.claims_none') }}</p>
      <div v-for="c in claims" :key="c.id" class="cyq-row" data-testid="cyy-claim" :data-id="c.id" :data-code="c.entry.code" :data-kind="c.kind">
        <div class="cyq-h"><b>{{ t('ad.yp.ck.' + c.kind) }}</b> · {{ c.entry.name }} <small class="muted">{{ catName(c.entry.category) }} · {{ whereText(c.entry) }} · {{ c.entry.code }}</small>
          <span v-if="c.state === 'deleted' || c.state === 'removed'" class="tag bad" data-testid="cyy-claim-state">{{ t('ad.yp.st.' + c.state) }}</span>
          <span class="grow" /><small class="muted">{{ fmtDate(c.created_at) }}</small></div>
        <div class="cyq-cols">
          <dl>
            <dt>{{ t('ad.yp.claimant') }}</dt><dd>{{ whoLine(c.who) }} · {{ t('ad.yp.role.' + c.role) }}</dd>
            <template v-if="c.phone"><dt>{{ t('ad.yp.claim_phone') }}</dt><dd>{{ c.phone }}</dd></template>
            <template v-if="c.note"><dt>{{ t('ad.yp.claim_note') }}</dt><dd>{{ c.note }}</dd></template>
          </dl>
          <dl>
            <dt>{{ t('ad.yp.entry_phones') }}</dt><dd>{{ c.phones.join('、') || '—' }}</dd>
            <template v-if="c.address"><dt>{{ t('ad.yp.d.where') }}</dt><dd>{{ c.address }}</dd></template>
            <template v-if="c.keeper"><dt>{{ t('ad.yp.keeper') }}</dt><dd>{{ t('ad.yp.kept_by', { who: whoLine(c.keeper), d: c.kept_from ? fmtDate(c.kept_from) : '—' }) }}
              <template v-if="c.kept_by"><br /><small>{{ t('ad.yp.kept_how', { how: t('ad.yp.ck_how.' + c.kept_by.kind) + (c.kept_by.phone ? ' ' + c.kept_by.phone : '') }) }}</small></template></dd></template>
          </dl>
        </div>
        <p v-if="c.why" class="small muted">{{ c.why }}</p>
        <div class="cyq-acts">
          <a class="btn small" :href="`/directory/${c.entry.code}`" target="_blank" rel="noopener">{{ t('ad.yp.to_page') }} ↗</a>
          <router-link v-if="c.who" class="btn small" :to="`/admin/support?party=c_${c.who.id}`" data-testid="cyy-claim-support">{{ t('ad.yp.to_support') }} ›</router-link>
          <template v-if="c.status === 'pending'">
            <input v-model="why[c.id]" maxlength="200" :placeholder="t('ad.yp.claim_why')" data-testid="cyy-claim-why" />
            <button type="button" class="btn small primary" :disabled="busy === c.id" data-testid="cyy-claim-ok" @click="decide(c.id, true)">{{ t('ad.yp.approve') }}</button>
            <button type="button" class="btn small bad" :disabled="busy === c.id" data-testid="cyy-claim-no" @click="decide(c.id, false)">{{ t('ad.yp.reject') }}</button>
          </template>
        </div>
      </div>
    </template>

    <template v-else>
      <p v-if="!numbers.length" class="muted small">{{ t('ad.yp.numbers_none') }}</p>
      <div v-for="n in numbers" :key="n.id" class="cyq-row" data-testid="cyy-number" :data-id="n.id" :data-code="n.entry.code">
        <div class="cyq-h"><b>{{ n.phone }}</b> · {{ n.entry.name }} <small class="muted">{{ catName(n.entry.category) }} · {{ n.entry.code }}</small>
          <span class="grow" /><small class="muted">{{ fmtDate(n.created_at) }}</small></div>
        <dl>
          <dt>{{ t('ad.yp.num_who') }}</dt><dd>{{ whoLine(n.who) }}</dd>
          <dt>{{ n.keeper ? t('ad.yp.keeper') : t('ad.yp.adder') }}</dt><dd>{{ whoLine(n.keeper ?? n.adder) }}</dd>
        </dl>
        <p v-if="n.verified" class="small warn-text">⚠ {{ t('ad.yp.num_verified') }}</p>
        <p v-if="n.why" class="small muted">{{ n.why }}</p>
        <div class="cyq-acts">
          <a class="btn small" :href="`/directory/${n.entry.code}`" target="_blank" rel="noopener">{{ t('ad.yp.to_page') }} ↗</a>
          <template v-if="n.status === 'open'">
            <input v-model="why[n.id]" maxlength="200" :placeholder="t('ad.yp.num_why')" data-testid="cyy-number-why" />
            <button type="button" class="btn small primary" :disabled="busy === n.id" data-testid="cyy-number-off" @click="decide(n.id, true)">{{ t('ad.yp.uphold') }}</button>
            <button type="button" class="btn small" :disabled="busy === n.id" data-testid="cyy-number-keep" @click="decide(n.id, false)">{{ t('ad.yp.keep_num') }}</button>
          </template>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.cyq { display: grid; gap: 10px; }
.cyq p { margin: 0; }
.cyq select { margin-inline-start: 6px; }
.cyq-row { display: grid; gap: 6px; padding: 10px 0; border-top: 1px solid var(--line); }
.cyq-h { display: flex; flex-wrap: wrap; align-items: baseline; gap: 6px; }
.cyq-h .grow { flex: 1 1 auto; }
.cyq-cols { display: grid; grid-template-columns: repeat(auto-fit, minmax(260px, 1fr)); gap: 8px 20px; }
.cyq dl { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 4px 10px; margin: 0; font-size: 13.5px; }
.cyq dt { color: var(--muted); }
.cyq dd { margin: 0; overflow-wrap: anywhere; }
.cyq-acts { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.cyq-acts input { min-width: 200px; flex: 1 1 200px; }
.warn-text { color: #a15c07; }
</style>
