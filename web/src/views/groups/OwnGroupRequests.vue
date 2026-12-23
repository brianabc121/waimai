<script setup lang="ts">
// 进群申请 (docs/USER_GROUP_DESIGN.md §6.3, mockup 02): who asks to come into
// a group that looks at who comes, for its owner and admins: their name, the
// line they wrote, whose link they used and whether the account is a few
// days old. Yes puts them in; no says nothing to them, and they cannot ask
// this group again for some days. One not answered in two days runs out.
import { computed, onMounted, ref } from 'vue'
import { whenShort } from '../../groups'
import { t } from '../../i18n'
import { decideOwnRequest, ownError, ownRequests, type OwnRequest } from '../../ownGroups'
import MePage from '../me/MePage.vue'
import './own.css'

const props = defineProps<{ id: string }>()
const gid = computed(() => Number(props.id) || 0)
const list = ref<OwnRequest[] | null>(null), error = ref(''), note = ref(''), busy = ref(0)

async function load() {
  error.value = ''
  try { list.value = (await ownRequests(gid.value)).requests } catch (e) { error.value = ownError(e) }
}
onMounted(load)
function say(s: string) { note.value = s; window.setTimeout(() => { if (note.value === s) note.value = '' }, 2500) }
async function decide(r: OwnRequest, approve: boolean) {
  if (busy.value) return
  busy.value = r.id
  try { await decideOwnRequest(gid.value, r.id, approve); say(t(approve ? 'ug.req_in' : 'ug.req_no')) } catch (e) { say(ownError(e)) } finally { busy.value = 0; await load() }
}
</script>

<template>
  <MePage class="ug-page" :title="t('ug.requests')" :back="`/groups/${id}/settings`" active="messages" layout="narrow">
    <div v-if="error" class="banner bad" data-testid="ugr-error">{{ error }}</div>
    <template v-if="list">
      <div class="card ugr" data-testid="ug-requests">
        <div class="row between ugr-h"><b>{{ t('ug.req_n', { n: list.length }) }}</b><small class="muted">{{ t('ug.req_expire') }}</small></div>
        <div v-for="r in list" :key="r.id" class="ugr-one" data-testid="ugr-one" :data-id="r.id">
          <span class="ug-face">{{ [...r.who.name][0] }}</span>
          <div class="ugr-body">
            <b>{{ r.who.name }}<i v-if="r.new" class="ug-tag new" data-testid="ugr-new">{{ t('ug.newbie') }}</i></b>
            <small class="muted">{{ r.inviter ? t('ug.req_by', { name: r.inviter }) + ' · ' : '' }}{{ whenShort(r.at) }}</small>
            <p v-if="r.note" class="ugr-note" data-testid="ugr-note">{{ r.note }}</p>
            <div class="row" style="gap:8px">
              <button type="button" class="btn small primary" :disabled="!!busy" data-testid="ugr-yes" @click="decide(r, true)">{{ t('ug.req_yes') }}</button>
              <button type="button" class="btn small" :disabled="!!busy" data-testid="ugr-no" @click="decide(r, false)">{{ t('ug.req_refuse') }}</button>
            </div>
          </div>
        </div>
        <div v-if="!list.length" class="empty" data-testid="ugr-none">{{ t('ug.req_none') }}</div>
      </div>
      <p class="note">{{ t('ug.req_note') }}</p>
    </template>
    <div v-if="note" class="me-toast" role="status" data-testid="ug-toast">{{ note }}</div>
  </MePage>
</template>

<style>
.ugr { display: grid; gap: 4px; }
.ugr-h { padding-bottom: 6px; }
.ugr-one { display: flex; gap: 10px; padding: 12px 0; border-top: 1px solid var(--line); }
.ugr-body { display: grid; gap: 5px; min-width: 0; flex: 1; }
.ugr-body b { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.ugr-note { margin: 0; background: #fff; border: 1px solid var(--line); border-radius: 10px; padding: 7px 10px; white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
