<script setup lang="ts">
// The back office's daily checklists (docs/CHECKLIST_DESIGN.md §9): today's
// board, the checklists and their editor, and the store's settings.
import { computed, onMounted, ref } from 'vue'
import { del, get, post, put } from '../../api'
import { t } from '../../i18n'
import { can, session } from '../../session'
import { ckError, whenText, whoText, type Checklist, type CkPage, type PostName } from '../../checklist'
import ChecklistBoard from './ChecklistBoard.vue'
import ChecklistEditor from './ChecklistEditor.vue'
import '../../officeStrings'
import './strings'

const bid = session.branchId!
const base = `/merchant/branches/${bid}`
const tab = ref<'today' | 'lists' | 'settings'>('today')
const page = ref<CkPage | null>(null)
const error = ref('')
const notice = ref('')
const editing = ref<Checklist | null>(null)
const manage = computed(() => !!page.value?.manage)

async function load() {
  try { page.value = await get<CkPage>(`${base}/checklists`); error.value = '' } catch (e) { error.value = ckError(e) }
}
onMounted(load)

function blank(): Checklist {
  return { id: 0, branch_id: bid, name: '', icon: '', status: 'on', split: 'shared', days_kind: 'daily', weekdays: [], monthdays: [], once_day: '',
    start_anchor: 'fixed', start_at: '09:00', start_offset: 0, start_shift: '', times: [], every_min: 0, every_until: '', due_min: 30, due_anchor: false,
    close_min: 120, grace_min: 10, remind_start: false, remind_at: true, remind_before: 10, remind_late: true, escalate_min: 15,
    branches: [bid], targets: [], items: [{ id: 0, name: '', note: '', at_min: null, method: 'tick', min_photos: 1, max_photos: 3, album: false, selfie: false, refs: [] }] }
}
const edit = (c: Checklist | null) => { notice.value = ''; editing.value = c ? JSON.parse(JSON.stringify(c)) : blank() }
async function saved(c: Checklist) {
  editing.value = null; notice.value = t('dk.saved', { name: c.name }); tab.value = 'lists'; await load()
}
async function toggle(c: Checklist) {
  try { await post(`${base}/checklists/${c.id}/status`, { on: c.status !== 'on' }); await load() } catch (e) { error.value = ckError(e) }
}
async function remove(c: Checklist) {
  if (!confirm(t('dk.delete_confirm', { name: c.name }))) return
  try { await del(`${base}/checklists/${c.id}`); await load() } catch (e) { error.value = ckError(e) }
}
const lists = computed(() => page.value?.lists ?? [])
const onCount = computed(() => lists.value.filter(c => c.status === 'on').length)

// ---- settings: how long photos are kept, the store's other posts ----
const photoDays = ref(90), objects = ref(true)
async function loadSettings() {
  try { const s = await get<{ photo_days: number; objects: boolean }>(`${base}/checklist-settings`); photoDays.value = s.photo_days; objects.value = s.objects } catch (e) { error.value = ckError(e) }
}
async function saveDays(d: number) {
  try { await put(`${base}/checklist-settings`, { photo_days: d }); photoDays.value = d; notice.value = t('dk.set.saved') } catch (e) { error.value = ckError(e) }
}
const newPost = ref('')
const posts = computed<PostName[]>(() => page.value?.custom_posts ?? [])
async function addPost() {
  if (!newPost.value.trim()) return
  try { await post(`${base}/post-names`, { name: newPost.value }); newPost.value = ''; await load() } catch (e) { error.value = ckError(e) }
}
async function renamePost(p: PostName) {
  const name = prompt(t('dk.post.rename'), p.name)
  if (!name || name === p.name) return
  try { await put(`${base}/post-names/${p.id}`, { name }); await load() } catch (e) { error.value = ckError(e) }
}
async function dropPost(p: PostName) {
  if (!confirm(t('dk.post.delete_confirm', { name: p.name, n: p.people }))) return
  try { await del(`${base}/post-names/${p.id}`); await load() } catch (e) { error.value = ckError(e) }
}
function open(which: typeof tab.value) { tab.value = which; error.value = ''; notice.value = ''; if (which === 'settings') void loadSettings() }
</script>

<template>
  <div class="ox warm">
    <div class="page ox-page ckpage" data-testid="checklists">
      <ChecklistEditor v-if="editing && page" :list="editing" :page="page" @close="editing = null" @saved="saved" @changed="load" />
      <template v-else>
        <div class="ox-head">
          <div><h1>{{ t('dk.nav') }}</h1><p class="ox-sub">{{ t('dk.sub') }}</p></div>
          <div class="ox-acts"><button v-if="manage" class="btn primary" data-testid="ck-new" @click="edit(null)">＋ {{ t('dk.new') }}</button></div>
        </div>
        <nav class="ox-tabs">
          <button :class="{ on: tab === 'today' }" data-tab="today" @click="open('today')">{{ t('dk.tab.today') }}</button>
          <button :class="{ on: tab === 'lists' }" data-tab="lists" @click="open('lists')">{{ t('dk.tab.lists') }} <span class="n muted">{{ lists.length }}</span></button>
          <button v-if="manage" :class="{ on: tab === 'settings' }" data-tab="settings" @click="open('settings')">{{ t('dk.tab.settings') }}</button>
        </nav>
        <div v-if="error" class="banner bad" data-testid="ck-error">{{ error }}</div>
        <div v-if="notice" class="banner ok" data-testid="ck-notice">{{ notice }}</div>

        <ChecklistBoard v-if="tab === 'today'" :staff="page?.staff ?? []" @new="edit(null)" />

        <section v-else-if="tab === 'lists'" class="ox-panel flush">
          <div class="ox-scroll">
            <table class="data cklists">
              <thead><tr><th>{{ t('dk.col.name') }}</th><th>{{ t('dk.col.when') }}</th><th>{{ t('dk.col.who') }}</th><th class="num">{{ t('dk.col.items') }}</th>
                <th>{{ t('dk.col.status') }}</th><th class="right">{{ t('ox.ops') }}</th></tr></thead>
              <tbody>
                <tr v-for="c in lists" :key="c.id" :data-list="c.name">
                  <td><b>{{ c.icon }} {{ c.name }}</b><div class="small muted">{{ t('dk.split.' + c.split) }}</div></td>
                  <td>{{ whenText(c) }}</td>
                  <td>{{ whoText(c, page?.staff ?? []) }}</td>
                  <td class="num">{{ c.items.length }}</td>
                  <td><span class="ox-pill" :class="c.status === 'on' ? 'ok' : 'plain'">{{ t(c.status === 'on' ? 'dk.on' : 'dk.off') }}</span></td>
                  <td class="right"><span class="ox-ops">
                    <button v-if="c.editable && manage" class="op red" data-act="edit" @click="edit(c)">{{ t('dk.edit') }}</button>
                    <button v-if="c.editable && manage" class="op" data-act="toggle" @click="toggle(c)">{{ t(c.status === 'on' ? 'dk.turn_off' : 'dk.turn_on') }}</button>
                    <button v-if="c.editable && manage" class="op bad" data-act="delete" @click="remove(c)">{{ t('dk.delete') }}</button>
                  </span></td>
                </tr>
                <tr v-if="page && !lists.length"><td colspan="6" class="ox-empty">{{ t('dk.no_lists') }}</td></tr>
              </tbody>
            </table>
          </div>
          <p class="small muted ckfoot">{{ t('dk.lists_foot', { on: onCount }) }}</p>
        </section>

        <section v-else class="ox-split">
          <div class="ox-panel" data-testid="ck-photo-days">
            <div class="ox-panel-h"><h2>{{ t('dk.set.photos') }}</h2></div>
            <div class="ox-chips">
              <button v-for="d in [30, 90, 180, 365]" :key="d" :class="{ on: photoDays === d }" :data-days="d" @click="saveDays(d)">{{ t('dk.set.days', { n: d }) }}</button>
            </div>
            <p class="small muted">{{ t('dk.set.photos_hint') }}</p>
            <p v-if="!objects" class="small muted">{{ t('dk.set.no_objects') }}</p>
          </div>
          <div class="ox-panel" data-testid="ck-posts">
            <div class="ox-panel-h"><h2>{{ t('dk.post.title') }}</h2></div>
            <p class="small muted">{{ t('dk.post.hint') }}</p>
            <div v-for="p in posts" :key="p.id" class="row between ckpost" :data-post="p.name">
              <span><b>{{ p.name }}</b> <span class="small muted">{{ t('dk.post.people', { n: p.people }) }}</span></span>
              <span v-if="can('staff.manage') || manage" class="ox-ops"><button class="op" @click="renamePost(p)">{{ t('dk.post.rename_btn') }}</button>
                <button class="op bad" @click="dropPost(p)">{{ t('dk.delete') }}</button></span>
            </div>
            <form class="row ckpostnew" @submit.prevent="addPost">
              <input v-model="newPost" maxlength="20" :placeholder="t('dk.post.placeholder')" data-testid="ck-post-name" />
              <button class="btn" :disabled="!newPost.trim()" data-testid="ck-post-add">{{ t('dk.post.add') }}</button>
            </form>
          </div>
        </section>
      </template>
    </div>
  </div>
</template>

<style scoped>
.ckpage { padding-bottom: 40px; }
.cklists td { vertical-align: top; }
.ckfoot { padding: 10px 14px; margin: 0; }
.ckpost { padding: 8px 0; border-bottom: 1px solid #f0e6d8; }
.ckpostnew { margin-top: 10px; gap: 8px; }
.ckpostnew input { flex: 1; }
</style>
