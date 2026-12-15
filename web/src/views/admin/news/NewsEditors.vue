<script setup lang="ts">
// 新闻编辑 (docs/NEWS_DESIGN.md §6.10, Q5): the people who write the news.
// Only a platform administrator adds them: a sign-in name and a byline, an
// author page, whether they may review. Their first password is shown once.
// An administrator who writes gives themselves a byline here too.
import { computed, onMounted, reactive, ref } from 'vue'
import { post } from '../../../api'
import { extend, t } from '../../../i18n'
import { session } from '../../../session'
import { fmtDateTime } from '../util'
import { avatarPicture, createEditor, deskError, newsEditors, resetEditorPassword, saveEditor, type NewsEditor, type NewsEditorIn } from './newsAdmin'

extend({
  'ad.nw.e.two_step_off': ['未设两步验证', 'No two-step yet'],
  'ad.nw.e.two_step_reset': ['重置两步验证', 'Reset two-step'],
  'ad.nw.e.two_step_ask': ['重置后，{name} 下次登录要重新设置验证器（手机丢了才这么做）。确定？', '{name} will set up the authenticator again at the next sign-in (only when the phone was lost). Go ahead?'],
  'ad.nw.e.two_step_done': ['已重置，{name} 下次登录重新设置', 'Reset: {name} sets it up again at the next sign-in'],
  'ad.nw.e.reset_ask': ['给 {name} 换一个新密码？旧密码马上不能用，新密码要你转告。', 'Give {name} a new password? The old one stops working at once, and you pass the new one on.'],
})

const list = ref<NewsEditor[]>([])
const error = ref(''), busy = ref(false), password = ref('')
const edit = reactive<{ uid: number; row: NewsEditorIn | null }>({ uid: 0, row: null })
const mine = computed(() => list.value.some(e => e.user_id === session.user?.id))

async function load() {
  try { list.value = await newsEditors() } catch (e) { error.value = deskError(e) }
}
onMounted(load)
function open(e?: NewsEditor, self = false) {
  password.value = ''
  edit.uid = e?.user_id ?? 0
  edit.row = e ? { name: e.name, slug: e.slug, bio: e.bio, avatar: e.avatar, can_review: e.can_review, active: e.active }
    : { username: '', self, name: self ? session.user?.display_name ?? '' : '', slug: '', bio: '', avatar: '', can_review: self }
}
async function pickAvatar(ev: Event) {
  const file = (ev.target as HTMLInputElement).files?.[0]
  ;(ev.target as HTMLInputElement).value = ''
  if (!file || !edit.row) return
  try { edit.row.avatar = await avatarPicture(file) } catch (e) { error.value = deskError(e) }
}
async function save() {
  const r = edit.row
  if (!r) return
  busy.value = true; error.value = ''
  try {
    if (edit.uid) await saveEditor(edit.uid, r)
    else {
      const out = await createEditor(r)
      if (out.password) password.value = t('ad.nw.e.password', { name: out.editor.username, password: out.password })
    }
    edit.row = null
    await load()
  } catch (e) { error.value = deskError(e) }
  busy.value = false
}
// an editor who lost their phone and backup codes (docs/SECURITY_DESIGN.md SEC-6)
async function resetTwoStep(e: NewsEditor) {
  if (!window.confirm(t('ad.nw.e.two_step_ask', { name: e.name }))) return
  try { await post(`/admin/users/${e.user_id}/two-step/reset`, {}); password.value = t('ad.nw.e.two_step_done', { name: e.name }); await load() } catch (err) { error.value = deskError(err) }
}
// asked first, like the two-step reset, and once at a time (review 5b80f72 F07b-12)
const resetting = ref(0)
async function reset(e: NewsEditor) {
  if (resetting.value || !window.confirm(t('ad.nw.e.reset_ask', { name: e.name }))) return
  resetting.value = e.user_id
  try { const r = await resetEditorPassword(e.user_id); password.value = t('ad.nw.e.password', { name: e.username, password: r.password }) } catch (err) { error.value = deskError(err) }
  resetting.value = 0
}
</script>

<template>
  <div class="page nwed" data-testid="news-editors">
    <div class="row between">
      <p class="muted small" style="margin:0">{{ t('ad.nw.e.intro') }}</p>
      <span class="row">
        <button v-if="!mine" type="button" class="btn" data-testid="editor-self" @click="open(undefined, true)">{{ t('ad.nw.e.self') }}</button>
        <button type="button" class="btn primary" data-testid="editor-new" @click="open()">{{ t('ad.nw.e.new') }}</button></span>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="password" class="banner warn" data-testid="editor-password">{{ password }}</div>
    <section v-if="edit.row" class="card form" data-testid="editor-form">
      <label v-if="!edit.uid && !edit.row.self">{{ t('ad.nw.e.username') }}<input v-model="edit.row.username" autocomplete="off" data-testid="editor-username" /></label>
      <label>{{ t('ad.nw.e.name') }}<input v-model="edit.row.name" maxlength="30" data-testid="editor-name" /></label>
      <label>{{ t('ad.nw.e.slug') }}<input v-model="edit.row.slug" maxlength="40" placeholder="lin-xiao" data-testid="editor-slug" /><small>{{ t('ad.nw.e.slug_hint') }}</small></label>
      <label class="full">{{ t('ad.nw.e.bio') }}<textarea v-model="edit.row.bio" rows="2" maxlength="300"></textarea></label>
      <div class="row full">
        <img v-if="edit.row.avatar" :src="edit.row.avatar" alt="" class="av" />
        <label class="btn sm">{{ t('ad.nw.e.avatar') }}<input type="file" accept="image/*" hidden @change="pickAvatar" /></label>
        <label class="chk"><input v-model="edit.row.can_review" type="checkbox" :disabled="edit.row.self" data-testid="editor-review" /> {{ t('ad.nw.e.review') }}</label>
        <label v-if="edit.uid" class="chk"><input v-model="edit.row.active" type="checkbox" /> {{ t('ad.nw.e.active') }}</label>
        <small v-if="edit.uid" class="muted">{{ t('ad.nw.e.off_hint') }}</small>
      </div>
      <div class="row full"><button type="button" class="btn primary" :disabled="busy || !edit.row.name.trim() || !edit.row.slug.trim()" data-testid="editor-save" @click="save">{{ t('ad.nw.save_changes') }}</button>
        <button type="button" class="btn" @click="edit.row = null">{{ t('cancel') }}</button></div>
    </section>
    <div class="card tbl-wrap">
      <table class="data">
        <thead><tr><th>{{ t('ad.nw.e.name') }}</th><th>{{ t('ad.nw.e.username') }}</th><th>{{ t('ad.nw.e.review') }}</th><th>{{ t('ad.nw.e.articles') }}</th>
          <th>{{ t('ad.nw.e.last') }}</th><th>{{ t('ad.nw.e.page') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="e in list" :key="e.user_id" data-testid="editor-row" :data-slug="e.slug" :class="{ off: !e.active }">
            <td><b>{{ e.name }}</b><small v-if="e.admin" class="tag">{{ t('ad.nw.e.admin') }}</small><small v-if="!e.active" class="muted"> · {{ t('ad.nw.s.off') }}</small></td>
            <td>{{ e.username }}</td><td>{{ e.can_review ? '✓' : '' }}</td><td>{{ e.articles }}</td>
            <td class="small">{{ fmtDateTime(e.last_login_at ?? null) }}<div v-if="!e.two_step" class="muted">{{ t('ad.nw.e.two_step_off') }}</div></td>
            <td><a :href="`/news/author/${e.slug}`" target="_blank" rel="noopener" class="small">/news/author/{{ e.slug }}</a></td>
            <td class="ops"><button type="button" class="btn sm" @click="open(e)">{{ t('ad.nw.edit_row') }}</button>
              <button v-if="!e.admin" type="button" class="btn sm" :disabled="resetting !== 0" data-testid="editor-reset" @click="reset(e)">{{ t('ad.nw.e.reset') }}</button>
              <button v-if="e.two_step && e.user_id !== session.user?.id" type="button" class="btn sm" data-testid="editor-two-step-reset" @click="resetTwoStep(e)">{{ t('ad.nw.e.two_step_reset') }}</button></td>
          </tr>
          <tr v-if="!list.length"><td colspan="7" class="muted">—</td></tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.nwed { display: grid; gap: 12px; }
.row { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.between { justify-content: space-between; }
.form { display: grid; grid-template-columns: repeat(auto-fill, minmax(200px, 1fr)); gap: 10px; }
.form label { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.form label.chk { display: inline-flex; color: var(--ink); }
.form input, .form textarea { width: 100%; color: var(--ink); }
.form small { font-size: 11px; }
.full { grid-column: 1 / -1; }
.av { width: 48px; height: 48px; border-radius: 50%; object-fit: cover; }
.tbl-wrap { overflow-x: auto; padding: 0; }

.tag { margin-inline-start: 6px; }
tr.off { opacity: .55; }
.ops { white-space: nowrap; }
.ops .btn + .btn { margin-inline-start: 6px; }
</style>
