<script setup lang="ts">
import '../service/svcStrings2'
import LangButton from '../LangButton.vue'
// Profile and settings: the picture, the nickname, the language, logging out.
import { ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { customerLogout, prettyPhone } from '../../customer'
import { locale, setLocale, t } from '../../i18n'
import { shrink } from '../../photo'
import MePage from './MePage.vue'
import { avatarUrl, describe, me, removeAvatar, saveAvatar, saveNickname } from './me'
import '../../assist' // the texts of "店铺记得的信息"
import '../../cardSends' // the texts of "消息设置"
import '../../media' // the cropper's texts
import { myCommunity, type CommunityMe } from '../../posts'
import { postPhoto } from '../../plaza'
import { lookError, saveLook } from '../../profile'
import MediaCropper, { type CropResult } from '../MediaCropper.vue'

const router = useRouter()
const nickname = ref('')
const error = ref(''), saved = ref(false), busy = ref(false)
watch(() => me.profile, p => { if (p) nickname.value = p.nickname }, { immediate: true })

async function run(fn: () => Promise<void>) {
  error.value = ''; saved.value = false; busy.value = true
  try { await fn(); saved.value = true; setTimeout(() => { saved.value = false }, 2000) } catch (e) { error.value = describe(e) }
  busy.value = false
}
async function pickPhoto(ev: Event) {
  const input = ev.target as HTMLInputElement, file = input.files?.[0]
  input.value = ''
  if (!file) return
  let photo: Blob
  try { photo = await shrink(file) } catch { error.value = t('mp.photo_failed'); return }
  await run(() => saveAvatar(photo))
}
// the cover and the line of the community page (docs/PROFILE_MOMENTS_DESIGN.md §6.2)
const look = ref<CommunityMe | null>(null), bio = ref(''), lookErr = ref(''), lookSaved = ref(false), lookBusy = ref(false)
const crop = ref<{ src: string } | null>(null)
async function readLook() {
  try { look.value = await myCommunity(); bio.value = look.value.bio ?? '' } catch { look.value = null }
}
void readLook()
async function lookRun(fn: () => Promise<CommunityMe>) {
  lookErr.value = ''; lookSaved.value = false; lookBusy.value = true
  try {
    look.value = await fn(); bio.value = look.value.bio ?? ''
    lookSaved.value = true; setTimeout(() => { lookSaved.value = false }, 2000)
  } catch (e) { lookErr.value = lookError(e) }
  lookBusy.value = false
}
function pickCover(ev: Event) {
  const input = ev.target as HTMLInputElement, file = input.files?.[0]
  input.value = ''
  if (!file) return
  if (crop.value) URL.revokeObjectURL(crop.value.src)
  crop.value = { src: URL.createObjectURL(file) }
}
function dropCrop() { if (crop.value) URL.revokeObjectURL(crop.value.src); crop.value = null }
// the chosen part drawn at 1200 × 800 and sent as one of the customer's pictures
async function saveCover(r: CropResult) {
  const c = crop.value
  if (!c) return
  lookErr.value = ''; lookBusy.value = true
  try {
    const img = new Image()
    img.src = c.src
    await img.decode()
    const canvas = document.createElement('canvas')
    canvas.width = Math.round(Math.min(1200, r.crop.w * img.naturalWidth)); canvas.height = Math.round(canvas.width / 1.5)
    const g = canvas.getContext('2d')!
    g.fillStyle = '#fff'; g.fillRect(0, 0, canvas.width, canvas.height)
    g.drawImage(img, r.crop.x * img.naturalWidth, r.crop.y * img.naturalHeight, r.crop.w * img.naturalWidth, r.crop.h * img.naturalHeight, 0, 0, canvas.width, canvas.height)
    const blob = await new Promise<Blob | null>(done => canvas.toBlob(done, 'image/jpeg', 0.85))
    if (!blob) throw new Error(t('pf.e_cover'))
    const up = await postPhoto(new File([blob], 'cover.jpg', { type: 'image/jpeg' }))
    dropCrop()
    lookBusy.value = false
    await lookRun(() => saveLook({ cover: up.url }))
  } catch (e) { lookErr.value = lookError(e) || t('pf.e_cover'); lookBusy.value = false }
}
async function logout() {
  if (!confirm(t('mp.logout_confirm'))) return
  if (!(await customerLogout())) return
  me.profile = null
  await router.replace('/me')
}
</script>

<template>
  <MePage :title="t('mp.title')" layout="narrow">
    <template v-if="me.profile">
      <div v-if="error" class="banner bad" data-testid="profile-error">{{ error }}</div>
      <div class="card me-rows">
        <label data-testid="profile-avatar">
          <span>{{ t('mp.avatar') }}</span>
          <span class="v">
            <img v-if="avatarUrl(me.profile)" :src="avatarUrl(me.profile)" alt="" class="pic" data-testid="profile-avatar-img" />
            <span v-else class="pic ph"></span>
            <button v-if="me.profile.avatar_at" type="button" class="btn link small" data-testid="profile-avatar-remove" @click.prevent="run(removeAvatar)">{{ t('mp.remove') }}</button>
            <span class="btn small">{{ t('mp.change') }}</span>
            <input type="file" accept="image/*" hidden @change="pickPhoto" />
          </span>
        </label>
        <form style="cursor:default" @submit.prevent="run(() => saveNickname(nickname))">
          <span style="white-space:nowrap">{{ t('mp.nickname') }}</span>
          <input v-model="nickname" maxlength="20" :placeholder="t('mp.nickname_ph')" data-testid="profile-nickname" />
          <button class="btn small primary" :disabled="busy || nickname.trim() === me.profile.nickname" data-testid="profile-save">{{ t(saved ? 'mp.saved' : 'mp.save') }}</button>
        </form>
        <div style="cursor:default"><span>{{ t('mp.phone') }}</span><span class="v">{{ prettyPhone(me.profile.phone) }}</span></div>
        <div style="cursor:default"><span>{{ t('mp.member') }}</span><span class="v">{{ me.profile.member_no }}</span></div>
      </div>
      <p class="note" style="padding:0 6px">{{ t('mp.phone_hint') }}</p>

      <!-- the cover and the line of the community page (docs/PROFILE_MOMENTS_DESIGN.md §6.2) -->
      <template v-if="look">
        <div v-if="lookErr" class="banner bad" data-testid="look-error">{{ lookErr }}</div>
        <div class="card me-rows">
          <label data-testid="profile-cover">
            <span>{{ t('pf.cover') }}<small class="hint">{{ t('pf.cover_hint') }}</small></span>
            <span class="v">
              <img v-if="look.cover" :src="look.cover" alt="" class="cover" data-testid="profile-cover-img" />
              <span v-else class="cover ph"></span>
              <button v-if="look.cover" type="button" class="btn link small" :disabled="lookBusy" data-testid="profile-cover-remove" @click.prevent="lookRun(() => saveLook({ cover: '' }))">{{ t('mp.remove') }}</button>
              <span class="btn small">{{ t('mp.change') }}</span>
              <input type="file" accept="image/jpeg,image/png,image/webp" hidden data-testid="profile-cover-file" @change="pickCover" />
            </span>
          </label>
          <form style="cursor:default" @submit.prevent="lookRun(() => saveLook({ bio }))">
            <span style="white-space:nowrap">{{ t('pf.bio') }}</span>
            <input v-model="bio" maxlength="30" :placeholder="t('pf.bio_ph')" data-testid="profile-bio" />
            <button class="btn small primary" :disabled="lookBusy || bio.trim() === (look.bio ?? '')" data-testid="profile-bio-save">{{ t(lookSaved ? 'mp.saved' : 'mp.save') }}</button>
          </form>
        </div>
        <p class="note" style="padding:0 6px">{{ t('pf.look_note') }}<template v-if="look.bio_left != null && look.bio_left < 3"> · {{ t('pf.bio_left', { n: look.bio_left }) }}</template>
          <router-link v-if="look.handle" :to="`/u/${look.handle}`" style="margin-inline-start:8px;white-space:nowrap" data-testid="profile-see-page">{{ t('pf.see_mine') }} ›</router-link></p>
      </template>

      <div class="card me-rows">
        <div style="cursor:default"><span>{{ t('mp.language') }}</span>
          <span class="v"><LangButton data-help="pf-lang" class="btn small" /></span></div>
        <a href="/terms.html" target="_blank"><span>{{ t('mp.terms') }}</span><span class="v chev"><span class="rtl-flip">›</span></span></a>
        <a href="/privacy.html" target="_blank"><span>{{ t('mp.privacy') }}</span><span class="v chev"><span class="rtl-flip">›</span></span></a>
        <router-link to="/me/message-settings" data-testid="profile-msg-settings"><span>{{ t('mst.title') }}</span><span class="v chev"><span class="rtl-flip">›</span></span></router-link>
        <router-link to="/me/memories" data-testid="profile-memories"><span>{{ t('memo.title') }}</span><span class="v chev"><span class="rtl-flip">›</span></span></router-link>
        <router-link to="/me/cards" data-testid="profile-cards"><span>{{ t('bk.pf.mine') }}</span><span class="v chev"><span class="rtl-flip">›</span></span></router-link>
      </div>
      <button data-help="pf-logout" class="btn block big" style="color:var(--bad)" data-testid="profile-logout" @click="logout">{{ t('mp.logout') }}</button>
    </template>
    <MediaCropper v-if="crop" kind="image" :src="crop.src" :ratio="1.5" plain :busy="lookBusy" :error="lookErr" @save="saveCover" @cancel="dropCrop" />
  </MePage>
</template>

<style scoped>
.pic { width: 44px; height: 44px; border-radius: 50%; object-fit: cover; background: #eceef1; }
.me-rows form input { flex: 1; min-width: 0; }
.hint { display: block; color: var(--muted, #8a7f72); font-size: 12px; font-weight: 400; }
.cover { width: 66px; height: 44px; border-radius: 6px; object-fit: cover; background: var(--red-bg, #eceef1); }
</style>
