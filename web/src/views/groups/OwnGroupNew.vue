<script setup lang="ts">
// 新建群聊 (docs/USER_GROUP_DESIGN.md §5, mockup 01): a name, a line about
// the group if they like, and the first time what a group's owner answers
// for (ZQ4). Nobody is put in: once made, the page goes on to the invitation
// (its link and QR), which is the only way in. What the customer may make
// (how many, how large, or why not now) is read before anything is typed.
import { onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError } from '../../api'
import { t } from '../../i18n'
import { blockedLine, createOwnGroup, OWN_INTRO_MAX, OWN_NAME_MAX, ownError, ownQuota, type OwnQuota } from '../../ownGroups'
import { communityError, joinCommunity, myCommunity } from '../../posts'
import MePage from '../me/MePage.vue'
import './own.css'

const router = useRouter()
const quota = ref<OwnQuota | null>(null)
const name = ref(''), intro = ref(''), error = ref(''), busy = ref(false), notes = ref(false)

async function load() {
  try { quota.value = await ownQuota() } catch (e) { error.value = ownError(e) }
}
onMounted(load)

// why none can be made now, in words
function whyNot(q: OwnQuota): string {
  switch (q.why) {
    case 'muted': return t('ug.new_muted')
    case 'off': return t('ug.new_off')
    case 'closed': return t('ug.e.GROUPS_CLOSED')
    case 'limit': return t(q.newbie ? 'ug.e.limit_new' : 'ug.e.limit', { n: q.max })
    case 'blocked': return blockedLine(q.blocked_until)
  }
  return ''
}

// the first words of the community, asked here as anywhere a customer first writes
const gate = reactive({ open: false, age: false, rules: false, nickname: '', age_min: 16, error: '' })
async function openGate() {
  const c = await myCommunity().catch(() => null)
  Object.assign(gate, { open: true, age: !!c?.age_ok, rules: !!c?.rules_ok, nickname: c?.nickname ?? '', age_min: c?.age_min || 16, error: '' })
}
async function passGate() {
  if (!gate.age || !gate.rules) return
  try {
    await joinCommunity(gate.nickname.trim())
    gate.open = false
    await load()
  } catch (e) { gate.error = communityError(e) }
}

async function make(notesOK = false, anyway = false) {
  const q = quota.value
  if (!q || busy.value || !name.value.trim()) return
  if (q.why === 'gate') { await openGate(); return }
  if (q.need_notes && !notesOK) { notes.value = true; return }
  busy.value = true; error.value = ''
  try {
    const r = await createOwnGroup({ name: name.value.trim(), intro: intro.value.trim(), notes_ok: notesOK || !q.need_notes, anyway })
    await router.replace(`/groups/${r.id}/invite?new=1`)
  } catch (e) {
    notes.value = false
    if (e instanceof ApiError && e.code === 'COMMUNITY_GATE') await openGate()
    else if (e instanceof ApiError && e.code === 'OWNER_NOTES') notes.value = true
    // a name that reads like a store's: asked once, then made as named (ZQ6)
    else if (e instanceof ApiError && e.code === 'LIKE_BRAND' && !anyway) {
      busy.value = false
      if (window.confirm(t('ug.like_brand', { brand: String(e.details?.brand ?? '') }))) await make(true, true)
    } else error.value = ownError(e)
  } finally { busy.value = false }
}
</script>

<template>
  <MePage class="ug-page" :title="t('ug.new_title')" back="/messages" active="messages" layout="narrow">
    <div v-if="quota" class="ugp" data-testid="ug-new" :data-why="quota.why || null">
      <div v-if="whyNot(quota)" class="banner warn" data-testid="ug-new-why">{{ whyNot(quota) }}</div>
      <router-link v-if="quota.why === 'blocked'" to="/me/community" class="btn block" data-testid="ug-new-appeal">{{ t('me.community') }}</router-link>
      <template v-else>
        <form class="card ug-form ugp-card" @submit.prevent="make()">
          <label class="field"><span>{{ t('ug.name') }} <small class="muted">{{ [...name].length }}/{{ OWN_NAME_MAX }}</small></span>
            <input v-model="name" :maxlength="OWN_NAME_MAX" :placeholder="t('ug.name_ph')" required data-testid="ug-name" /></label>
          <p class="note">{{ t('ug.name_hint') }}</p>
          <label class="field"><span>{{ t('ug.intro') }} <small class="muted">{{ t('ug.optional') }}</small></span>
            <textarea v-model="intro" rows="3" :maxlength="OWN_INTRO_MAX" :placeholder="t('ug.intro_ph')" data-testid="ug-intro"></textarea></label>
          <p class="note" data-testid="ug-new-size">{{ t(quota.newbie ? 'ug.new_size_new' : 'ug.new_size', { n: quota.max_members, max: quota.max, owned: quota.owned }) }}</p>
          <div v-if="error" class="banner bad" data-testid="ug-new-error">{{ error }}</div>
          <button class="btn primary big block" :disabled="busy || !name.trim()" data-testid="ug-create">{{ t('ug.create') }}</button>
        </form>
        <p class="note ugp-nopull">ⓘ {{ t('ug.no_pull') }}</p>
      </template>
    </div>
    <div v-else-if="error" class="banner bad">{{ error }}</div>

    <!-- what a group's owner answers for, read once (ZQ4) -->
    <div v-if="notes" class="sheet-mask" @click.self="notes = false">
      <div class="sheet" role="dialog" :aria-label="t('ug.notes_title')" data-testid="ug-notes">
        <div class="sheet-head"><b>{{ t('ug.notes_title') }}</b></div>
        <div class="ug-form">
          <ol><li>{{ t('ug.notes_1') }}</li><li>{{ t('ug.notes_2') }}</li><li>{{ t('ug.notes_3') }}</li></ol>
          <p class="ugp-info">ⓘ {{ t('ug.no_pull') }}</p>
          <button type="button" class="btn primary big block" :disabled="busy" data-testid="ug-notes-ok" @click="make(true)">{{ t('ug.notes_ok') }}</button>
        </div>
      </div>
    </div>

    <div v-if="gate.open" class="sheet-mask" @click.self="gate.open = false">
      <form class="sheet" data-testid="community-gate" @submit.prevent="passGate">
        <div class="sheet-head"><b>{{ t('fd.gate_title') }}</b></div>
        <div class="ug-form">
          <label class="row"><input v-model="gate.age" type="checkbox" data-testid="gate-age" /> {{ t('fd.gate_age', { n: gate.age_min }) }}</label>
          <label class="row"><input v-model="gate.rules" type="checkbox" data-testid="gate-rules" /> {{ t('fd.gate_rules') }}</label>
          <label class="field"><span class="small">{{ t('fd.gate_name') }}</span>
            <input v-model="gate.nickname" maxlength="20" :placeholder="t('fd.gate_name_ph')" data-testid="gate-name" /></label>
          <div v-if="gate.error" class="banner bad small">{{ gate.error }}</div>
          <button class="btn primary block" :disabled="!gate.age || !gate.rules" data-testid="gate-ok">{{ t('fd.gate_ok') }}</button>
        </div>
      </form>
    </div>
  </MePage>
</template>

<style>
.ugp { display: grid; gap: 10px; }
.mepage .card.ugp-card { padding: 14px; }
.ugp .note { margin: 0; }
.ugp-nopull { padding: 0 4px; }
.ugp-info { margin: 0; background: #eef4fb; border: 1px solid #cfdff0; color: #2c4a6b; border-radius: 10px; padding: 8px 12px; font-size: 13px; line-height: 1.5; }
</style>
