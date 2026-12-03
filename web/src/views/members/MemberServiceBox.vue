<script setup lang="ts">
// A member's service side on the member's page (docs/BOOKING_DESIGN.md
// §10.1): their bookings, what was done for them each time (with the photos
// they agreed to), and their cards. The store's alone.
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { blob, del, get } from '../../api'
import { money, t } from '../../i18n'
import { dateTime } from '../me/me'
import { answerText, svcStatusText, type MemberService, type ProfileCard, type RecordPhoto } from '../../service'
import { session } from '../../session'
import '../service/svcStrings'
import '../service/svcStrings2'

const props = defineProps<{ no: number; brand: number; currency: string }>()
const data = ref<MemberService | null>(null), error = ref('')
const base = () => `/merchant/branches/${session.branchId}`
async function load() {
  try { data.value = await get<MemberService>(`${base()}/members/${props.no}/service${props.brand ? '?brand=' + props.brand : ''}`) }
  catch (e) { error.value = (e as Error).message }
}
onMounted(load)
const formOf = (c: ProfileCard) => c.form ?? data.value?.cards.forms.find(f => f.subject === c.subject) ?? null
const answered = (c: ProfileCard) => (formOf(c)?.questions ?? []).map(q => ({ q, a: answerText(q, c.answers[q.id]) })).filter(x => x.a)
async function drop(c: ProfileCard) {
  if (!confirm(t('bk.pf.delete_q', { name: c.name }))) return
  try { await del(`${base()}/profile-cards/${c.id}`); await load() } catch (e) { error.value = (e as Error).message }
}
// photos: from their own address, as the signed-in staff
const urls = ref<Record<number, string>>({})
async function show(p: RecordPhoto) {
  if (urls.value[p.id]) return
  try { urls.value = { ...urls.value, [p.id]: await blob(`${base()}/record-photos/${p.id}`) } } catch { /* gone */ }
}
onBeforeUnmount(() => { for (const u of Object.values(urls.value)) URL.revokeObjectURL(u) })
</script>

<template>
  <div class="msb" data-testid="member-service">
    <div v-if="error" class="banner bad small">{{ error }}</div>
    <template v-if="data">
      <h3>{{ t('bk.mb.bookings') }}</h3>
      <div v-if="!data.bookings.length" class="muted small">{{ t('bk.mb.no_bookings') }}</div>
      <div v-for="b in data.bookings" :key="b.order_id" class="row wrap small bk" data-testid="member-booking">
        <b class="mono">{{ b.public_no }}</b><span class="muted">{{ dateTime(b.starts_at) }}</span>
        <span>{{ b.services.join('、') }}</span><span v-if="b.staff.length" class="muted">· {{ b.staff.join('、') }}</span>
        <span class="grow"></span><span class="tag">{{ svcStatusText(b.status) }}</span><b>{{ money(b.total, currency) }}</b>
      </div>

      <h3>{{ t('bk.rc.title') }}</h3>
      <div v-if="!data.records.length" class="muted small">{{ t('bk.mb.no_records') }}</div>
      <div v-for="r in data.records" :key="r.id" class="rec" data-testid="member-record">
        <div class="row wrap small"><b>{{ r.service }}</b><span v-if="r.staff" class="muted">· {{ r.staff }}</span><span class="grow"></span><span class="muted">{{ dateTime(r.at) }}</span></div>
        <div v-if="r.note" class="small pre">{{ r.note }}</div>
        <div v-if="r.photos.length" class="ph">
          <button v-for="p in r.photos" :key="p.id" type="button" class="phb" :title="t('bk.rc.' + p.stage)" @click="show(p)">
            <img v-if="urls[p.id]" :src="urls[p.id]" alt="" /><span v-else>{{ t('bk.rc.' + p.stage) }}</span></button>
        </div>
      </div>

      <h3>{{ t('bk.pf.title') }}</h3>
      <div v-if="!data.cards.cards.length" class="muted small">{{ t('bk.mb.no_cards') }}</div>
      <div v-for="c in data.cards.cards" :key="c.id" class="rec" data-testid="member-card">
        <div class="row wrap small"><b>{{ c.name }}</b><span class="muted">{{ t('bk.pf.subject_' + c.subject) }}</span>
          <span v-if="c.expired" class="tag warn">{{ t('bk.pf.expired') }}</span><span class="grow"></span>
          <button class="btn small" data-testid="member-card-delete" @click="drop(c)">{{ t('bk.pf.delete') }}</button></div>
        <div v-for="a in c.alerts" :key="a" class="alert small">⚠ {{ a }}</div>
        <div v-for="x in answered(c)" :key="x.q.id" class="small"><span class="muted">{{ x.q.text }}：</span>{{ x.a }}</div>
        <div class="muted small">{{ t('bk.pf.updated', { time: dateTime(c.updated_at) }) }}</div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.msb { display: grid; gap: 6px; }
.msb h3 { margin: 8px 0 2px; }
.bk, .rec { border-bottom: 1px dashed var(--line); padding: 4px 0; }
.rec { display: grid; gap: 3px; }
.pre { white-space: pre-wrap; }
.ph { display: flex; gap: 6px; flex-wrap: wrap; }
.phb { width: 64px; height: 64px; border: 1px solid var(--line); border-radius: 8px; background: #f3ece2; padding: 0; overflow: hidden; font-size: 11px; color: var(--muted); cursor: pointer; }
.phb img { width: 100%; height: 100%; object-fit: cover; display: block; }
.alert { background: #fff4cc; color: #7a5a00; border-radius: 6px; padding: 2px 8px; }
</style>
