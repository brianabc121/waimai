<script setup lang="ts">
// 投诉 (docs/NEWS_DESIGN.md §4.6, §6.9, 效果图 10): what readers and rights
// holders sent from the foot of a news. Each is rejected (with why),
// answered with a correction on the news, or answered by taking the news
// down; open ones older than two working days are red.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { t } from '../../../i18n'
import { fmtDateTime } from '../util'
import { deskError, handleComplaint, loadDeskCounts, newsComplaints, type NewsComplaint } from './newsAdmin'

const status = ref('open'), pageNo = ref(1)
const list = ref<NewsComplaint[]>([]), total = ref(0)
const error = ref(''), busy = ref(false)
const doing = reactive<{ c: NewsComplaint | null; action: 'reject' | 'correct' | 'remove'; result: string; correction: string }>({ c: null, action: 'reject', result: '', correction: '' })

async function load() {
  error.value = ''
  try {
    const r = await newsComplaints(status.value, pageNo.value); list.value = r.items; total.value = r.total
    // the last one of the last page handled: that page is gone, the one before is read (review 5b80f72 F07b-23)
    const last = Math.max(1, Math.ceil(r.total / 50))
    if (pageNo.value > last) { pageNo.value = last; await load() }
  } catch (e) { error.value = deskError(e) }
}
onMounted(load)
watch(status, () => { pageNo.value = 1; void load() })
const pages = computed(() => Math.max(1, Math.ceil(total.value / 50)))
const late = computed(() => list.value.filter(c => c.overdue).length)

function start(c: NewsComplaint, action: 'reject' | 'correct' | 'remove') { Object.assign(doing, { c, action, result: '', correction: '' }) }
async function go() {
  const c = doing.c
  if (!c || !doing.result.trim() || (doing.action === 'correct' && !doing.correction.trim())) return
  busy.value = true; error.value = ''
  try {
    await handleComplaint(c.id, { action: doing.action, result: doing.result.trim(), correction: doing.correction.trim() || undefined })
    doing.c = null
    await load(); void loadDeskCounts().catch(() => null)
  } catch (e) { error.value = deskError(e) }
  busy.value = false
}
</script>

<template>
  <div class="page nwc" data-testid="news-complaints">
    <p class="muted small" style="margin:0">{{ t('ad.nw.cp.intro') }}</p>
    <div class="row between">
      <div class="seg light">
        <button v-for="s in ['open', 'done', '']" :key="s" type="button" :class="{ on: status === s }" :data-st="s || 'all'" @click="status = s">{{ t('ad.nw.cp.st.' + (s || 'all')) }}</button>
      </div>
      <span v-if="late" class="late" data-testid="complaints-late">{{ t('ad.nw.cp.late_n', { n: late }) }}</span>
    </div>
    <div v-if="error" class="banner bad" data-testid="complaints-error">{{ error }}</div>

    <section v-if="doing.c" class="card form" data-testid="complaint-form">
      <b>{{ t('ad.nw.cp.' + doing.action) }} · {{ doing.c.title }}</b>
      <label v-if="doing.action === 'correct'">{{ t('ad.nw.cp.correction') }}<textarea v-model="doing.correction" rows="2" maxlength="300" data-testid="complaint-correction"></textarea></label>
      <label>{{ t('ad.nw.cp.result') }}<textarea v-model="doing.result" rows="3" maxlength="1000" data-testid="complaint-result"></textarea></label>
      <div class="row"><button type="button" class="btn" :class="doing.action === 'remove' ? 'danger' : 'primary'"
        :disabled="busy || !doing.result.trim() || (doing.action === 'correct' && !doing.correction.trim())" data-testid="complaint-go" @click="go">{{ t('ad.nw.cp.go') }}</button>
        <button type="button" class="btn" @click="doing.c = null">{{ t('cancel') }}</button></div>
    </section>

    <div class="card tbl-wrap">
      <table class="data">
        <thead><tr><th>{{ t('ad.nw.cp.news') }}</th><th>{{ t('ad.nw.cp.reason') }}</th><th>{{ t('ad.nw.cp.body') }}</th><th>{{ t('ad.nw.cp.email') }}</th>
          <th>{{ t('ad.nw.cp.at') }}</th><th>{{ t('ad.nw.cp.status') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="c in list" :key="c.id" data-testid="complaint-row" :data-id="c.id" :class="{ overdue: c.overdue }">
            <td><router-link :to="`/admin/news/${c.article_id}`">{{ c.title }}</router-link><br /><small class="muted">{{ t('ad.nw.st.' + c.article_status) }}</small></td>
            <td>{{ t('ad.nw.cp.r.' + c.reason) }}</td>
            <td class="body">{{ c.body }}</td>
            <td>{{ c.email }}<br /><small v-if="c.signed_in" class="muted">{{ t('ad.nw.cp.signed') }}</small></td>
            <td>{{ fmtDateTime(c.created_at) }}<br /><small v-if="c.overdue" class="bad">{{ t('ad.nw.cp.overdue') }}</small></td>
            <td>{{ t('ad.nw.cp.st.' + c.status) }}<template v-if="c.status !== 'open'"><br /><small class="muted">{{ c.handled_by }} · {{ c.handled_at ? fmtDateTime(c.handled_at) : '' }}</small>
              <br /><small>{{ c.result }}</small></template></td>
            <td class="acts"><template v-if="c.status === 'open'">
              <button type="button" class="btn sm" data-testid="complaint-reject" @click="start(c, 'reject')">{{ t('ad.nw.cp.reject') }}</button>
              <button type="button" class="btn sm" data-testid="complaint-correct" @click="start(c, 'correct')">{{ t('ad.nw.cp.correct') }}</button>
              <button type="button" class="btn sm danger" data-testid="complaint-remove" @click="start(c, 'remove')">{{ t('ad.nw.cp.remove') }}</button></template></td>
          </tr>
          <tr v-if="!list.length"><td colspan="7" class="muted">{{ t('ad.nw.cp.none') }}</td></tr>
        </tbody>
      </table>
    </div>
    <div v-if="pages > 1" class="row pager">
      <button type="button" class="btn sm" :disabled="pageNo <= 1" @click="pageNo--; load()">‹</button>
      <span>{{ pageNo }} / {{ pages }}</span>
      <button type="button" class="btn sm" :disabled="pageNo >= pages" @click="pageNo++; load()">›</button>
    </div>
  </div>
</template>

<style scoped>
.nwc { display: grid; gap: 12px; }
.row { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.between { justify-content: space-between; }
.late { color: #fff; background: #c62828; border-radius: 10px; padding: 1px 8px; font-size: 12px; font-weight: 700; }
.form { display: grid; gap: 10px; }
.form label { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.form textarea { width: 100%; color: var(--ink); }
.tbl-wrap { overflow-x: auto; padding: 0; }
table.data td { vertical-align: top; }
td.body { max-width: 320px; white-space: pre-wrap; font-size: 13px; }
td.acts { white-space: nowrap; }
tr.overdue { background: #fdecea; }
.bad { color: #c62828; }
.pager { justify-content: center; }
</style>
