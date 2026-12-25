<script setup lang="ts">
// The store's pay codes (docs/MERCHANT_GROUP_ORDER_DESIGN.md §8.1 SJ43): one
// picture for each online way the store has open, with the holder's name and
// the account. Group orders paid first show them to customers who still owe;
// nobody else sees them, so the pictures are read with the session.
import { onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { ApiError, blob } from '../../api'
import { sendFile } from '../../directUpload'
import '../../addresses'
import { shrinkTo, unreadable } from '../../photo'
import { t } from '../../i18n'
import { codeName, payCodes, payFilePath, removePayCode, runError, savePayCode, type PayCode } from '../../groupRuns'

const props = defineProps<{ branchId: number }>()
const codes = ref<PayCode[]>([])
const error = ref(''), busy = ref(0), saved = ref(0), loaded = ref(false)
// each way's form: the picture chosen (its file, and what it shows) and the words
const ed = reactive<Record<number, { file: number; holder: string; account: string; pic: string }>>({})
const pics: string[] = []

// only: the one just saved or removed. What was typed or chosen for the
// others and is not saved yet stays (review d70f746 F19-18).
async function show(list: PayCode[], only = 0) {
  codes.value = list
  for (const c of list) {
    const old = ed[c.channel_id]
    if (only && old && c.channel_id !== only) continue
    ed[c.channel_id] = { file: c.file_id, holder: c.holder, account: c.account, pic: old?.file === c.file_id ? old.pic : '' }
    if (c.file_id && !ed[c.channel_id].pic) {
      try { const u = await blob(payFilePath(props.branchId, c.file_id)); pics.push(u); ed[c.channel_id].pic = u } catch { /* the words still show */ }
    }
  }
  loaded.value = true
}
onMounted(async () => { try { await show(await payCodes(props.branchId)) } catch (e) { error.value = runError(e) } })
onBeforeUnmount(() => pics.forEach(u => URL.revokeObjectURL(u)))

// a picture chosen: made a JPEG small enough, sent, kept until saved
async function choose(c: PayCode, ev: Event) {
  const input = ev.target as HTMLInputElement
  const f = input.files?.[0]
  input.value = ''
  if (!f) return
  error.value = ''; busy.value = c.channel_id
  try {
    const jpeg = await shrinkTo(f, 1600, 590 << 10)
    const { id } = await sendFile<{ id: number }>(`/merchant/branches/${props.branchId}/pay-codes/files`, 'pay_code', jpeg)
    const u = URL.createObjectURL(jpeg); pics.push(u)
    Object.assign(ed[c.channel_id], { file: id, pic: u })
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'FILE_TOO_LARGE' ? t('gr.pk.big') : unreadable(e) ? t('ad.e.photo_read') : runError(e)
  } finally { busy.value = 0 }
}
async function save(c: PayCode) {
  const x = ed[c.channel_id]
  error.value = ''; saved.value = 0; busy.value = c.channel_id
  try {
    await show(await savePayCode(props.branchId, c.channel_id, { file_id: x.file, holder: x.holder.trim(), account: x.account.trim() }), c.channel_id)
    saved.value = c.channel_id
  } catch (e) { error.value = runError(e) } finally { busy.value = 0 }
}
async function remove(c: PayCode) {
  if (!confirm(t('gr.pk.remove_ask'))) return
  error.value = ''; busy.value = c.channel_id
  try {
    await show(await removePayCode(props.branchId, c.channel_id), c.channel_id)
  } catch (e) { error.value = runError(e) } finally { busy.value = 0 }
}
</script>

<template>
  <section class="card stack" data-testid="pay-codes">
    <h2>{{ t('gr.pk.title') }}</h2>
    <p class="muted small" style="margin:0">{{ t('gr.pk.h') }}</p>
    <p v-if="loaded && !codes.length" class="small ox-tip" style="margin:0" data-testid="pay-codes-none">{{ t('gr.pk.none') }}</p>
    <div v-for="c in codes" :key="c.channel_id" class="pkc" data-testid="pay-code" :data-channel="c.channel_id" :data-has="!!c.file_id">
      <div class="pkc-pic">
        <img v-if="ed[c.channel_id]?.pic" :src="ed[c.channel_id].pic" alt="" data-testid="pay-code-img" />
        <span v-else class="muted small">{{ t('gr.pk.no_pic') }}</span>
      </div>
      <div class="pkc-b" v-if="ed[c.channel_id]">
        <div class="row" style="gap:8px;align-items:center">
          <img v-small="40" v-if="c.icon_url" :src="c.icon_url" alt="" class="pkc-icon" /><b>{{ codeName(c) }}</b>
          <span v-if="saved === c.channel_id" class="tag ok">{{ t('gr.pk.saved') }}</span>
        </div>
        <label class="btn small pkc-up">{{ ed[c.channel_id].file ? t('gr.pk.change') : t('gr.pk.up') }}
          <input type="file" accept="image/*" hidden data-testid="pay-code-file" :disabled="!!busy" @change="choose(c, $event)" /></label>
        <small class="muted">{{ t('gr.pk.pic_h') }}</small>
        <div class="pkc-f">
          <input v-model="ed[c.channel_id].holder" maxlength="30" :placeholder="t('gr.pk.holder')" data-testid="pay-code-holder" />
          <input v-model="ed[c.channel_id].account" maxlength="40" :placeholder="t('gr.pk.account')" data-testid="pay-code-account" />
        </div>
        <div class="row" style="gap:8px">
          <button type="button" class="btn primary small" :disabled="!!busy || !ed[c.channel_id].file" data-testid="pay-code-save" @click="save(c)">{{ t('gr.pk.save') }}</button>
          <button v-if="c.file_id" type="button" class="btn small" :disabled="!!busy" data-testid="pay-code-remove" @click="remove(c)">{{ t('gr.pk.remove') }}</button>
        </div>
      </div>
    </div>
    <div v-if="error" class="banner bad small" data-testid="pay-codes-error">{{ error }}</div>
  </section>
</template>

<style scoped>
.pkc { display: grid; grid-template-columns: 120px minmax(0, 1fr); gap: 14px; padding: 12px 0; border-top: 1px solid var(--line); }
.pkc-pic { width: 120px; height: 120px; border-radius: 10px; background: #f6efe4; display: grid; place-items: center; overflow: hidden; }
.pkc-pic img { width: 100%; height: 100%; object-fit: contain; background: #fff; }
.pkc-b { display: grid; gap: 6px; align-content: start; min-width: 0; }
.pkc-b small { display: block; }
.pkc-icon { width: 22px; height: 22px; border-radius: 5px; }
.pkc-up { justify-self: start; cursor: pointer; }
.pkc-f { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
@media (max-width: 560px) { .pkc { grid-template-columns: 1fr; } .pkc-f { grid-template-columns: 1fr; } }
</style>
