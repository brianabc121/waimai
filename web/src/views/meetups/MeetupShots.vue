<script setup lang="ts">
// 活动照片 and 晒一晒 (docs/MEETUP_DESIGN.md HZ37): after it, those who went
// and its host post pictures and a line, newest first; in the feed too,
// with its card, when they say and it is public. The host folds one that
// does not fit: then only they and its writer see it.
import { computed, ref } from 'vue'
import { locale, t } from '../../i18n'
import { askedAgain, foldShot, shootMeetup, whenText, type MeetupPage, type MeetupPhoto, type MeetupShot } from '../../meetups'
import { meetupError } from '../../meetupError'
import { postPhoto } from '../../plaza'
import { avatarOf, type PostFace } from '../../posts'
import { newKey } from '../../api'

const props = defineProps<{ m: MeetupPage }>()
const emit = defineEmits<{ changed: [note: string] }>()
const host = computed(() => props.m.mine === 'host')
const open = ref(false), busy = ref(false), error = ref(''), uploading = ref(0), asked = ref(false)
const s = ref({ body: '', photos: [] as MeetupPhoto[], to_feed: true })
let key = newKey()
const MAX = 9
const initial = (f: PostFace) => [...f.name][0] ?? ''
const when = (x: MeetupShot) => whenText({ starts_at: x.at, tz: props.m.tz })

function start() { s.value = { body: '', photos: [], to_feed: !!props.m.shot_to_feed }; error.value = ''; asked.value = false; key = newKey(); open.value = true }
async function add(e: Event) {
  const input = e.target as HTMLInputElement
  const files = [...(input.files ?? [])].slice(0, Math.max(0, MAX - s.value.photos.length - uploading.value))
  input.value = ''
  uploading.value += files.length
  for (const f of files) {
    try { const p = await postPhoto(f); if (s.value.photos.length < MAX) s.value.photos.push(p) } catch { error.value = t('hz.f.photo_err') }
    uploading.value--
  }
}
async function send(anyway = false) {
  if (busy.value || !s.value.photos.length || uploading.value) return
  busy.value = true; error.value = ''; asked.value = false
  try {
    const r = await shootMeetup(props.m.id, { body: s.value.body.trim(), photos: s.value.photos, to_feed: !!props.m.shot_to_feed && s.value.to_feed, lang: locale.value, anyway }, key)
    open.value = false
    emit('changed', r.status === 'published' ? t('hz.sh.sent') : t('hz.sh.checking'))
  } catch (e) { error.value = meetupError(e); asked.value = askedAgain(e) }
  busy.value = false
}
async function fold(x: MeetupShot) {
  try { await foldShot(props.m.id, x.post_id, !x.folded); emit('changed', '') } catch (e) { emit('changed', meetupError(e)) }
}
</script>

<template>
  <section class="card shots" data-testid="meetup-shots">
    <h3>{{ t('hz.sh.title') }} <small>{{ m.shots.length || '' }}</small>
      <button v-if="m.may_shoot" type="button" class="btn small primary go" data-testid="meetup-shoot" @click="start">📷 {{ t('hz.sh.go') }}</button></h3>
    <p v-if="!m.shots.length" class="muted small">{{ m.may_shoot ? t('hz.sh.who') : t('hz.sh.none') }}</p>
    <div v-for="x in m.shots" :key="x.post_id" class="shot" :class="{ folded: x.folded }" data-testid="meetup-shot" :data-id="x.post_id">
      <div class="by"><span class="av" :style="x.face.color && !avatarOf(x.face) ? { background: x.face.color } : {}">
        <img v-if="avatarOf(x.face)" :src="avatarOf(x.face)" alt="" /><template v-else>{{ initial(x.face) }}</template></span>
        <span><b>{{ x.face.name }}</b><small>{{ when(x) }}<template v-if="x.status !== 'published'"> · {{ t('hz.sh.checking') }}</template></small></span>
        <button v-if="host" type="button" class="btn tiny" :data-testid="'meetup-shot-fold-' + x.post_id" @click="fold(x)">{{ x.folded ? t('hz.sh.unfold') : t('hz.sh.fold') }}</button></div>
      <router-link :to="`/p/${x.post_id}`" class="pics">
        <img v-for="p in x.media.slice(0, 3)" :key="p.url" :src="p.url" alt="" loading="lazy" /></router-link>
      <p v-if="x.body" class="body">{{ x.body }}</p>
      <small v-if="x.folded" class="muted">{{ t('hz.sh.folded') }}</small>
    </div>

    <div v-if="open" class="sheet-mask" @click.self="open = false">
      <form class="sheet" data-testid="meetup-shoot-sheet" @submit.prevent="send()">
        <div class="sheet-head"><b>{{ t('hz.sh.sheet', { title: m.title }) }}</b></div>
        <div class="sheet-body grid">
          <div class="phs">
            <img v-for="(p, i) in s.photos" :key="p.url" :src="p.url" alt="" @click="s.photos.splice(i, 1)" />
            <label v-if="s.photos.length + uploading < MAX" class="ph add"><input type="file" accept="image/*" multiple hidden data-testid="meetup-shoot-input" @change="add" />
              <span>📷</span><small>{{ uploading ? t('loading') : t('hz.f.photo_add') }}</small></label>
          </div>
          <textarea v-model="s.body" rows="3" maxlength="1000" :placeholder="t('hz.sh.body_ph')" data-testid="meetup-shoot-body" />
          <label v-if="m.shot_to_feed" class="ck"><input v-model="s.to_feed" type="checkbox" /><span>{{ t('hz.sh.feed') }}<small>{{ t('hz.sh.feed_sub') }}</small></span></label>
          <div v-if="error" class="banner bad small" data-testid="meetup-shoot-error">{{ error }}
            <button v-if="asked" type="button" class="btn small" :disabled="busy" data-testid="meetup-shoot-anyway" @click="send(true)">{{ t('hz.f.ask_anyway') }}</button></div>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="busy || uploading > 0 || !s.photos.length" data-testid="meetup-shoot-go">{{ t('hz.sh.send') }}</button></div>
      </form>
    </div>
  </section>
</template>

<style scoped>
h3 { margin: 0 0 8px; font-size: 15px; display: flex; align-items: center; gap: 6px; }
h3 small { color: var(--muted); font-weight: 400; font-size: 12.5px; }
h3 .go { margin-inline-start: auto; }
.shot { display: grid; gap: 6px; padding: 10px 0; border-top: 1px solid var(--line); }
.shot.folded { opacity: .55; }
.by { display: flex; gap: 8px; align-items: center; }
.by > span:nth-child(2) { display: grid; flex: 1; min-width: 0; }
.by small { color: var(--muted); font-size: 12px; }
.av { flex: none; width: 30px; height: 30px; border-radius: 50%; background: #c8b39a; color: #fff; display: grid; place-items: center; font-size: 12px; overflow: hidden; }
.av img { width: 100%; height: 100%; object-fit: cover; }
.pics { display: grid; grid-template-columns: repeat(3, 1fr); gap: 6px; }
.pics img { width: 100%; aspect-ratio: 1; object-fit: cover; border-radius: 8px; }
.body { margin: 0; font-size: 14px; white-space: pre-wrap; overflow-wrap: anywhere; }
.tiny { padding: 2px 10px; font-size: 12px; min-height: 0; }
.grid { display: grid; gap: 10px; }
.phs { display: grid; grid-template-columns: repeat(4, 1fr); gap: 6px; }
.phs img, .ph { width: 100%; aspect-ratio: 1; object-fit: cover; border-radius: 8px; }
.ph { display: grid; place-items: center; align-content: center; border: 1px dashed var(--line); cursor: pointer; color: var(--muted); font-size: 12px; }
textarea { font: inherit; font-size: 14px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; resize: vertical; }
.ck { display: flex; gap: 8px; align-items: flex-start; font-size: 14px; }
.ck span { display: grid; }
.ck small { color: var(--muted); font-size: 12px; }
.ck input { width: 18px; height: 18px; accent-color: var(--red, #9b1c1c); }
</style>
