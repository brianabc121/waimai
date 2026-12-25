<script setup lang="ts">
// A group order's invitation (docs/MERCHANT_GROUP_ORDER_DESIGN.md FX3, FX4,
// mockup 07): its link and QR, on the address it was started on, to send or
// to show; 发到我的群聊 puts the same group order in one of the starter's
// groups as its card. Its starter turns the link off or gives it a new one.
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { clientId, myGroups, sendToGroup, type MyGroup } from '../../groups'
import { t } from '../../i18n'
import { tick } from '../../tick'
import { whenShort } from '../../groups'
import { gorderError, goLinkUrl, groupOrder, resetGroupLink, setGroupLink, type GOrderView } from '../../groupOrders'
import { drawInvite, inviteQR } from '../../ownGroups'
import MePage from '../me/MePage.vue'
import GroupAva from './GroupAva.vue'
import './own.css'
import { canPostToPlaza, plazaWritePath } from '../../plazaRuns'

const props = defineProps<{ id: string }>()
const route = useRoute(), router = useRouter()
const gid = computed(() => Number(props.id) || 0)
const v = ref<GOrderView | null>(null)
const qr = ref(''), error = ref(''), note = ref(''), busy = ref(false)
const url = computed(() => v.value?.code ? goLinkUrl(v.value.code) : '')
const open = computed(() => v.value?.state === 'open')
const words = computed(() => v.value ? t('ug.go.inv_words', { store: v.value.store, time: whenShort(v.value.closes_at) }) : '')

async function load() {
  error.value = ''
  try {
    const g = await groupOrder(gid.value)
    if (!g.starter) { void router.replace(`/group-orders/${gid.value}`); return }
    v.value = g
    qr.value = g.code && g.link_on ? await inviteQR(url.value, 440) : ''
  } catch (e) { error.value = gorderError(e) }
}
onMounted(load)

function say(s: string) { note.value = s; window.setTimeout(() => { if (note.value === s) note.value = '' }, 2500) }
async function copy() {
  try { await navigator.clipboard.writeText(`${words.value} ${url.value}`); say(t('gsh.copied')) } catch { say(url.value) }
}
const canShare = typeof navigator !== 'undefined' && typeof navigator.share === 'function'
async function share() {
  try { await navigator.share({ text: words.value, url: url.value }) } catch (e) { if ((e as DOMException)?.name !== 'AbortError') await copy() }
}
async function save() {
  if (!v.value?.code) return
  try {
    const a = document.createElement('a')
    a.href = await drawInvite({ name: v.value.store, line: words.value, link: url.value, until: t('ug.go.inv_scan') })
    a.download = `group-order-${v.value.code}.png`; a.click()
    say(t('gsh.saved'))
  } catch { say(t('gsh.failed')) }
}

// the link's switch, and a new link
async function act(fn: () => Promise<GOrderView>, done = '') {
  if (busy.value) return
  busy.value = true
  try { await fn(); await load(); if (done) say(done) } catch (e) { say(gorderError(e)) } finally { busy.value = false }
}
const toggle = (on: boolean) => act(() => setGroupLink(gid.value, on))
async function reset() {
  if (window.confirm(t('ug.go.link_reset_ask'))) await act(() => resetGroupLink(gid.value), t('ug.go.link_reset_done'))
}

// 发到我的群聊: the starter's own groups, one open group order in each at a time
const groups = ref<MyGroup[] | null>(null), picking = ref(false)
async function pickGroup() {
  picking.value = true
  if (groups.value) return
  try { groups.value = (await myGroups()).groups.filter(g => g.kind === 'own' && g.status === 'active') } catch (e) { groups.value = []; say(gorderError(e)) }
}
async function sendTo(g: MyGroup) {
  if (busy.value) return
  busy.value = true
  try {
    await sendToGroup(g.id, { kind: 'gorder', gorder: { cart: gid.value }, client_id: clientId() })
    picking.value = false
    say(t('ug.go.inv_sent'))
    await load()
  } catch (e) { say(gorderError(e)) } finally { busy.value = false }
}
</script>

<template>
  <MePage class="ug-page" :title="t('ug.go.inv_title')" :back="`/group-orders/${id}`" active="messages" layout="narrow">
    <div v-if="route.query.new" class="banner ok" data-testid="goi-new">{{ t('ug.go.inv_new') }}</div>
    <div v-if="error" class="banner bad" data-testid="goi-error">{{ error }}</div>
    <template v-if="v">
      <div class="card ugi-card" data-testid="go-invite" :data-code="v.code" :data-link="url" :data-on="v.link_on ? 1 : 0">
        <img v-if="v.logo" class="goi-logo" :src="v.logo" alt="" />
        <b class="ugi-name">{{ v.store }}</b>
        <small class="muted">{{ words }}</small>
        <img v-if="qr && open" class="ugi-qr" :src="qr" :alt="t('ug.go.inv_scan')" data-testid="goi-qr" />
        <small v-if="open && v.link_on" class="muted">{{ t('ug.go.inv_scan') }}</small>
        <small v-else-if="!v.link_on" class="muted" data-testid="goi-off">{{ t('ug.go.e.GORDER_LINK_OFF') }}</small>
        <small v-else class="muted">{{ t('ug.go.e.GORDER_CLOSED') }}</small>
      </div>
      <div v-if="open && v.link_on" class="ugi-acts">
        <button v-if="canShare" type="button" class="btn primary" data-testid="goi-share" @click="share">{{ t('ug.inv_share') }}</button>
        <button type="button" class="btn" :class="{ primary: !canShare }" data-testid="goi-copy" @click="copy">{{ t('gsh.copy') }}</button>
        <button type="button" class="btn" data-testid="goi-save" @click="save">{{ t('gsh.save') }}</button>
      </div>
      <button v-if="open && !v.group_id" type="button" class="btn block goi-group" :disabled="busy" data-testid="goi-to-group" @click="pickGroup">💬 {{ t('ug.go.inv_to_group') }}</button>
      <!-- the starter passes it on to the plaza (docs/MERCHANT_GROUP_ORDER_DESIGN.md GC4) -->
      <router-link v-if="open && v.link_on && v.code && canPostToPlaza()" class="btn block goi-group" :to="plazaWritePath(v.code)" data-testid="goi-to-plaza">📣 {{ t('gc.to_plaza') }}</router-link>

      <template v-if="open">
        <div class="card me-rows" data-testid="goi-set">
          <label><span class="ugs-two"><b>{{ t('ug.go.link_on') }}</b><small>{{ t('ug.go.link_on_h') }}</small></span>
            <input class="v" type="checkbox" :checked="!!v.link_on" :disabled="busy" data-testid="goi-link-on" @change="tick($event, toggle, () => !!v?.link_on)" /></label>
          <button type="button" class="ugs-red" :disabled="busy" data-testid="goi-reset" @click="reset">{{ t('ug.go.link_reset') }}</button>
        </div>
      </template>
      <router-link class="btn primary block" :to="`/group-orders/${id}`" data-testid="goi-page">{{ t('ug.go.to_page') }}</router-link>
    </template>

    <div v-if="picking" class="sheet-mask" @click.self="picking = false">
      <div class="sheet" role="dialog" :aria-label="t('ug.go.inv_groups')" data-testid="goi-groups">
        <div class="sheet-head row between"><b>{{ t('ug.go.inv_groups') }}</b><button type="button" class="btn link" @click="picking = false">{{ t('close') }}</button></div>
        <div class="sheet-body goi-list">
          <p v-if="groups === null" class="muted small">{{ t('loading') }}</p>
          <p v-else-if="!groups.length" class="muted small" data-testid="goi-groups-none">{{ t('ug.go.inv_groups_none') }}</p>
          <button v-for="g in groups ?? []" :key="g.id" type="button" class="goi-g" :disabled="busy" data-testid="goi-group" @click="sendTo(g)">
            <GroupAva :name="g.name" :avatar="g.avatar" :faces="g.faces" :size="36" /><span>{{ g.name }}</span>
          </button>
        </div>
      </div>
    </div>
    <div v-if="note" class="me-toast" role="status" data-testid="goi-toast">{{ note }}</div>
  </MePage>
</template>

<style>
.goi-logo { width: 56px; height: 56px; border-radius: 12px; object-fit: cover; }
.goi-group { margin-top: 2px; }
.goi-list { display: grid; gap: 6px; }
.goi-g { display: flex; align-items: center; gap: 10px; padding: 8px; border: 1px solid var(--line); border-radius: 10px; background: #fff; text-align: start; cursor: pointer; font: inherit; }
.goi-g span { overflow-wrap: anywhere; }
</style>
