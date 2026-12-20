<script setup lang="ts">
// "录用 → 加为员工" (docs/SECONDHAND_JOBS_DESIGN.md §7.5, screen 10): the
// staff page's "new staff" form, filled in from the application: the name on
// the card, the phone if they gave it, the role and posts the kind of job
// suggests. The applicant is told; the account is given in person.
import { computed, onMounted, reactive, ref } from 'vue'
import { ApiError, get } from '../../api'
import { pick, t } from '../../i18n'
import { hireApplicant, hireDraft, hireError, type StaffPost, type StoreApplication } from '../../hiring'
import { catName } from '../../jobs'
import { can, currentRole, storeCountry } from '../../session'
import { isPhoneCheck } from '../../phoneMsg'
import PhoneInput from '../PhoneInput.vue'

const props = defineProps<{ bid: number; app: StoreApplication }>()
const emit = defineEmits<{ close: []; done: [] }>()

interface Station { id: number; name: string; name_en: string; active: boolean }
const stations = ref<Station[]>([])
const mayStaff = computed(() => can('staff.manage'))
const owner = computed(() => currentRole()?.role === 'owner')
const f = reactive({ add: true, username: '', password: '', display_name: '', phone: '', role: 'staff', stations: [] as number[], packing: false, rider: false, category: '' })
const busy = ref(false), error = ref(''), given = ref(false), loaded = ref(false)

onMounted(async () => {
  f.add = mayStaff.value
  try {
    const [d, s] = await Promise.all([hireDraft(props.bid, props.app.id), get<{ stations: Station[] }>(`/merchant/branches/${props.bid}/stations`).catch(() => ({ stations: [] }))])
    stations.value = s.stations.filter(x => x.active)
    f.display_name = d.display_name; f.phone = d.phone; given.value = !!d.phone
    f.role = d.role === 'manager' && !owner.value ? 'staff' : d.role || 'staff'
    f.category = d.category
    for (const p of d.posts) {
      if (p.kind === 'station' && p.station_id) f.stations.push(p.station_id)
      if (p.kind === 'packing') f.packing = true
      if (p.kind === 'rider') f.rider = true
    }
  } catch (e) { error.value = hireError(e) }
  loaded.value = true
})
const posts = computed<StaffPost[]>(() => [
  ...f.stations.map(id => ({ kind: 'station' as const, station_id: id })),
  ...(f.packing ? [{ kind: 'packing' as const }] : []),
  ...(f.rider ? [{ kind: 'rider' as const }] : []),
])
const ready = computed(() => !f.add || (!!f.display_name.trim() && /^[a-z0-9_.-]{3,32}$/.test(f.username.trim().toLowerCase()) && f.password.length >= 8))
function toggleStation(id: number) { const i = f.stations.indexOf(id); if (i >= 0) f.stations.splice(i, 1); else f.stations.push(id) }

// the new staff's number, checked as the server does (PhoneInput)
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null)
async function go() {
  if (f.add && f.phone && phoneBox.value && !phoneBox.value.check()) return
  busy.value = true; error.value = ''
  try {
    await hireApplicant(props.bid, props.app.id, f.add, f.add ? {
      username: f.username.trim().toLowerCase(), password: f.password, display_name: f.display_name.trim(), phone: f.phone, role: f.role, posts: posts.value,
    } : null)
    emit('done')
  } catch (e) {
    if (e instanceof ApiError && isPhoneCheck(e.code) && phoneBox.value) phoneBox.value.showError(e.code, e.details)
    else error.value = hireError(e)
  }
  busy.value = false
}
</script>

<template>
  <div class="sheet-mask hire" @click.self="emit('close')">
    <form class="sheet" data-testid="hire-sheet" :data-ready="loaded ? 1 : undefined" @submit.prevent="go">
      <div class="sheet-head"><b>{{ t('hr.h.title', { name: app.card?.name ?? '' }) }}</b></div>
      <div class="sheet-body fm">
        <p class="small muted">{{ t('hr.h.hint') }}</p>
        <p v-if="!mayStaff" class="banner info small">{{ t('hr.h.no_staff_perm') }}</p>
        <div v-else class="seg"><button type="button" :class="{ on: f.add }" data-testid="hire-add" @click="f.add = true">{{ t('hr.h.add') }}</button>
          <button type="button" :class="{ on: !f.add }" data-testid="hire-only" @click="f.add = false">{{ t('hr.h.only') }}</button></div>
        <template v-if="f.add">
          <div class="two">
            <label class="f"><span>{{ t('hr.h.name') }}</span><input v-model="f.display_name" maxlength="40" data-testid="hire-name" /></label>
            <div class="f"><span>{{ t('hr.h.phone') }} <small v-if="given" class="muted">{{ t('hr.h.phone_given') }}</small></span><PhoneInput ref="phoneBox" v-model="f.phone" :country="storeCountry()" :label="t('hr.h.phone')" testid="hire-phone" /></div>
          </div>
          <div class="f"><span>{{ t('hr.h.role') }} <small v-if="f.category" class="muted">{{ t('hr.h.role_hint', { cat: catName(f.category) }) }}</small></span>
            <div class="seg"><button v-for="r in ['staff', 'cashier', 'manager']" :key="r" type="button" :class="{ on: f.role === r }" :disabled="r === 'manager' && !owner" :data-role="r" @click="f.role = r">{{ t('role.' + r) }}</button></div>
            <small v-if="!owner" class="muted">{{ t('hr.h.owner_only') }}</small></div>
          <div class="f"><span>{{ t('hr.h.posts') }} <small class="muted">{{ t('hr.h.posts_hint') }}</small></span>
            <div class="checks">
              <label v-for="s in stations" :key="s.id"><input type="checkbox" :checked="f.stations.includes(s.id)" @change="toggleStation(s.id)" /> {{ pick(s.name, s.name_en) }}</label>
              <label><input v-model="f.packing" type="checkbox" /> {{ t('hr.h.packing') }}</label>
              <label><input v-model="f.rider" type="checkbox" data-testid="hire-rider" /> {{ t('rider') }}</label>
            </div></div>
          <div class="two">
            <label class="f"><span>{{ t('hr.h.username') }}</span><input v-model="f.username" maxlength="32" autocomplete="off" data-testid="hire-username" /></label>
            <label class="f"><span>{{ t('hr.h.password') }}</span><input v-model="f.password" type="password" maxlength="72" autocomplete="new-password" data-testid="hire-password" /></label>
          </div>
        </template>
        <p class="small muted">{{ t('hr.h.note', { name: app.card?.name ?? '' }) }}</p>
        <div v-if="error" class="banner bad small" data-testid="hire-error">{{ error }}</div>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn" @click="emit('close')">{{ t('hr.f.cancel') }}</button>
        <button class="btn primary" :disabled="busy || !ready" data-testid="hire-go">{{ f.add ? t('hr.h.go') : t('hr.h.go_only') }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.hire .sheet { max-width: 640px; }
.fm { display: grid; gap: 12px; }
.f { display: grid; gap: 4px; }
.f > span { font-weight: 600; }
.f input { font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 7px 10px; }
.two { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.seg { display: inline-flex; flex-wrap: wrap; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; background: #fff; justify-self: start; }
.seg button { border: 0; background: none; padding: 6px 14px; cursor: pointer; font: inherit; color: #5b4636; }
.seg button.on { background: var(--pink); color: var(--brand); font-weight: 700; }
.seg button:disabled { opacity: .4; cursor: default; }
.checks { display: flex; flex-wrap: wrap; gap: 8px 16px; }
.checks label { display: flex; align-items: center; gap: 6px; }
.sheet-foot.row { display: flex; justify-content: flex-end; gap: 10px; }
@media (max-width: 600px) { .two { grid-template-columns: 1fr; } }
</style>
