<script setup lang="ts">
// The back office's daily checklists (docs/CHECKLIST_DESIGN.md §9): today's
// board, the checklists and their editor, the records and the numbers
// (§9.3, §9.4), all stores at once (§9.5), the platform's templates (§5.5)
// and the store's settings.
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { del, get, post, put } from '../../api'
import { t } from '../../i18n'
import { can, officeRoles, session } from '../../session'
import { blankItem, ckError, whenText, whoText, type Checklist, type CkPage, type CkSettings, type CkTemplate, type PostName } from '../../checklist'
import ChecklistBoard from './ChecklistBoard.vue'
import ChecklistEditor from './ChecklistEditor.vue'
import CkRecords from './CkRecords.vue'
import CkStats from './CkStats.vue'
import CkStores from './CkStores.vue'
import './strings3'
import '../../officeStrings'
import './strings'
import './strings2'

const bid = session.branchId!
const base = `/merchant/branches/${bid}`
const route = useRoute()
type Tab = 'today' | 'lists' | 'records' | 'stats' | 'templates' | 'settings'
const tab = ref<Tab>('today')
const page = ref<CkPage | null>(null)
const error = ref('')
const notice = ref('')
const editing = ref<Checklist | null>(null)
const manage = computed(() => !!page.value?.manage)

async function load() {
  try { page.value = await get<CkPage>(`${base}/checklists`); error.value = '' } catch (e) { error.value = ckError(e) }
}
onMounted(async () => {
  await load()
  const q = route.query.tab
  if ((q === 'templates' || q === 'lists' || q === 'settings') && (q === 'lists' || manage.value)) open(q)
  if (q === 'records' || q === 'stats') open(q)
})
// several stores: "today" and the numbers of all of them in one table (§9.5)
const multi = computed(() => officeRoles().length > 1)
// the head office's "每日清单" opens it on every store (docs/CHAIN_DESIGN.md §5.3)
const allStores = ref(route.query.scope === 'all')

function blank(): Checklist {
  return { id: 0, branch_id: bid, name: '', icon: '', status: 'on', split: 'shared', days_kind: 'daily', weekdays: [], monthdays: [], once_day: '',
    start_anchor: 'fixed', start_at: '09:00', start_offset: 0, start_shift: '', times: [], every_min: 0, every_until: '', due_min: 30, due_anchor: false,
    close_min: 120, grace_min: 10, remind_start: false, remind_at: true, remind_before: 10, remind_late: true, escalate_min: 15,
    branches: [bid], targets: [], items: [blankItem()] }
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

// ---- templates: a starting point by the kind of store (§5.5) ----
const templates = ref<CkTemplate[] | null>(null)
async function loadTemplates() {
  if (templates.value) return
  try { templates.value = (await get<{ templates: CkTemplate[] }>(`${base}/checklist-templates`)).templates } catch (e) { error.value = ckError(e) }
}
const fitting = computed(() => (templates.value ?? []).filter(x => x.fits))
const others = computed(() => (templates.value ?? []).filter(x => !x.fits))
// a template copied: the store's own from then on, in this store
function useTemplate(x: CkTemplate) {
  notice.value = ''
  const c: Checklist = JSON.parse(JSON.stringify(x.list))
  editing.value = { ...c, id: 0, branch_id: bid, branches: [bid], status: 'on', items: c.items.map(it => ({ ...blankItem(), ...it, id: 0, refs: [] })) }
}
const tplWho = (x: CkTemplate) => whoText(x.list, page.value?.staff ?? []) || t('dk.who.all')

// ---- settings: how long photos are kept, the kitchen bar, the evening summary, the store's other posts ----
const photoDays = ref(90), objects = ref(true), kitchenBar = ref(true), summary = ref(true), awayM = ref(300)
async function loadSettings() {
  try {
    const s = await get<CkSettings>(`${base}/checklist-settings`)
    photoDays.value = s.photo_days; objects.value = s.objects; kitchenBar.value = s.kitchen_bar; summary.value = s.summary; awayM.value = s.away_m
  } catch (e) { error.value = ckError(e) }
}
// setKey: the boxes drawn again after a refusal, so that they show what is
// saved, not what was tried (review 5b80f72 F09b-11)
const setKey = ref(0)
async function saveSettings(body: Partial<CkSettings>) {
  try {
    const s = await put<CkSettings>(`${base}/checklist-settings`, body)
    photoDays.value = s.photo_days; kitchenBar.value = s.kitchen_bar; summary.value = s.summary; awayM.value = s.away_m; notice.value = t('dk.set.saved')
  } catch (e) { error.value = ckError(e); setKey.value++ }
}
const saveDays = (d: number) => saveSettings({ photo_days: d })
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
function open(which: Tab) {
  tab.value = which; error.value = ''; notice.value = ''
  if (which === 'settings') void loadSettings()
  if (which === 'templates') void loadTemplates()
}
</script>

<template>
  <div class="ox warm">
    <div class="page ox-page ckpage" data-testid="checklists">
      <ChecklistEditor v-if="editing && page" :list="editing" :page="page" @close="editing = null" @saved="saved" @changed="load" />
      <template v-else>
        <div class="ox-head">
          <div><h1>{{ t('dk.nav') }}</h1><p class="ox-sub">{{ t('dk.sub') }}</p></div>
          <div class="ox-acts"><button data-help="ck-from-tpl" v-if="manage" class="btn" data-testid="ck-from-tpl" @click="open('templates')">{{ t('dk.tpl.from') }}</button>
            <button data-help="ck-new" v-if="manage" class="btn primary" data-testid="ck-new" @click="edit(null)">＋ {{ t('dk.new') }}</button></div>
        </div>
        <nav class="ox-tabs">
          <button :class="{ on: tab === 'today' }" data-tab="today" @click="open('today')">{{ t('dk.tab.today') }}</button>
          <button :class="{ on: tab === 'lists' }" data-tab="lists" @click="open('lists')">{{ t('dk.tab.lists') }} <span class="n muted">{{ lists.length }}</span></button>
          <button :class="{ on: tab === 'records' }" data-tab="records" @click="open('records')">{{ t('dk.tab.records') }}</button>
          <button :class="{ on: tab === 'stats' }" data-tab="stats" @click="open('stats')">{{ t('dk.tab.stats') }}</button>
          <button v-if="manage" :class="{ on: tab === 'templates' }" data-tab="templates" @click="open('templates')">{{ t('dk.tab.templates') }}</button>
          <button v-if="manage" :class="{ on: tab === 'settings' }" data-tab="settings" @click="open('settings')">{{ t('dk.tab.settings') }}</button>
        </nav>
        <div v-if="error" class="banner bad" data-testid="ck-error">{{ error }}</div>
        <div v-if="notice" class="banner ok" data-testid="ck-notice">{{ notice }}</div>

        <div v-if="multi && (tab === 'today' || tab === 'stats')" class="ox-chips scope" data-testid="ck-scope">
          <button :class="{ on: !allStores }" data-scope="here" @click="allStores = false">{{ t('dk.st2.here') }}</button>
          <button :class="{ on: allStores }" data-scope="all" @click="allStores = true">{{ t('dk.st2.all') }}</button></div>
        <CkStores v-if="allStores && multi && (tab === 'today' || tab === 'stats')" @here="allStores = false" />
        <ChecklistBoard v-else-if="tab === 'today'" :staff="page?.staff ?? []" :manage="manage" @new="manage ? open('templates') : undefined" />
        <CkRecords v-else-if="tab === 'records'" :manage="manage" />
        <CkStats v-else-if="tab === 'stats'" />

        <section v-else-if="tab === 'templates'" class="stack tpls" data-testid="ck-templates">
          <p class="small muted">{{ t('dk.tpl.hint') }}</p>
          <template v-for="grp in [{ k: 'fit', xs: fitting }, { k: 'other', xs: others }]" :key="grp.k">
            <h2 v-if="grp.xs.length" class="tplh">{{ t(grp.k === 'fit' ? 'dk.tpl.fit' : 'dk.tpl.other') }}</h2>
            <div v-if="grp.xs.length" class="tplgrid">
              <div v-for="x in grp.xs" :key="x.key" class="ox-panel tpl" :data-tpl="x.key">
                <div class="row between"><b>{{ x.list.icon }} {{ x.list.name }}</b><span class="ox-pill plain">{{ t('dk.tpl.kind.' + x.kind) }}</span></div>
                <div class="small muted">{{ whenText(x.list) }} · {{ tplWho(x) }} · {{ t('dk.split.' + x.list.split) }}</div>
                <ul class="small"><li v-for="(it, i) in x.list.items.slice(0, 5)" :key="i">{{ it.name }} <span class="muted">· {{ t('dk.m.' + it.method) }}</span></li>
                  <li v-if="x.list.items.length > 5" class="muted">{{ t('dk.tpl.more_n', { n: x.list.items.length - 5 }) }}</li></ul>
                <button class="btn primary small" data-act="use" @click="useTemplate(x)">{{ t('dk.tpl.use') }}</button>
              </div>
            </div>
          </template>
          <p v-if="templates && !templates.length" class="ox-empty">{{ t('dk.tpl.none') }}</p>
        </section>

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
          <div class="ox-panel" data-testid="ck-more-settings">
            <div class="ox-panel-h"><h2>{{ t('dk.set.more') }}</h2></div>
            <label class="chk setrow"><input :key="'kb' + setKey" type="checkbox" :checked="kitchenBar" data-set="kitchen_bar" @change="saveSettings({ kitchen_bar: ($event.target as HTMLInputElement).checked })" />
              <span><b>{{ t('dk.set.kitchen') }}</b><br /><span class="small muted">{{ t('dk.set.kitchen_hint') }}</span></span></label>
            <label class="chk setrow"><input :key="'sm' + setKey" type="checkbox" :checked="summary" data-set="summary" @change="saveSettings({ summary: ($event.target as HTMLInputElement).checked })" />
              <span><b>{{ t('dk.set.summary') }}</b><br /><span class="small muted">{{ t('dk.set.summary_hint') }}</span></span></label>
            <label class="setrow away"><span><b>{{ t('dk.set.away') }}</b><br /><span class="small muted">{{ t('dk.set.away_hint') }}</span></span>
              <span class="row gap"><input :key="'aw' + setKey" type="number" min="50" max="5000" step="50" :value="awayM" class="num" data-set="away_m"
                @change="saveSettings({ away_m: Number(($event.target as HTMLInputElement).value) })" /> {{ t('dk.set.metres') }}</span></label>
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
.tpls { display: grid; gap: 10px; }
.tplh { font-size: 15px; margin: 6px 0 0; }
.tplgrid { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 12px; }
.tpl { display: grid; gap: 6px; align-content: start; }
.tpl ul { margin: 0; padding-inline-start: 18px; display: grid; gap: 2px; }
.tpl .btn { justify-self: start; }
.setrow { display: flex; gap: 10px; align-items: flex-start; padding: 8px 0; border-bottom: 1px solid #f0e6d8; }
.setrow input { margin-top: 3px; }
.setrow.away { justify-content: space-between; align-items: center; }
.setrow.away input { width: 90px; margin: 0; }
.scope { margin: -4px 0 2px; }
</style>
