<script setup lang="ts">
// 请求删除运营号的内容 (docs/OPS_API_DESIGN.md YY92): which post, comment or
// account, one's information or one's work, what and where, an email for
// the answer. Open to anyone; the "⋯" of a post or comment of an account
// fills in which one. A field people never see keeps robots out.
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ApiError, post } from '../../api'
import { t } from '../../i18n'
import { pageTitle } from '../../seo'
import { takedownTarget, type TakedownKind } from '../../opsTakedown'
import { opsAboutPath } from '../../ops'
import MePage from '../me/MePage.vue'

const route = useRoute()
const KINDS: TakedownKind[] = ['post', 'comment', 'account']
const q = route.query
const f = reactive({
  kind: (KINDS.includes(q.kind as TakedownKind) ? q.kind : 'post') as TakedownKind,
  what: String(q.handle ?? q.id ?? ''), reason: '' as '' | 'mine' | 'work', body: '', email: '', website: '',
})
const busy = ref(false), error = ref(''), sent = ref('')
const target = computed(() => takedownTarget(f.kind, f.what))
const ready = computed(() => !!target.value && !!f.reason && f.body.trim().length > 0 && /.+@.+\..+/.test(f.email.trim()))
onMounted(() => { pageTitle(t('ops.td.title')) })

async function send() {
  if (!target.value) { error.value = t('ops.td.bad_link'); return }
  busy.value = true; error.value = ''
  try {
    await post('/ops-takedowns', { kind: f.kind, ...target.value, reason: f.reason, body: f.body.trim(), email: f.email.trim(), website: f.website })
    sent.value = f.email.trim()
  } catch (e) {
    const code = e instanceof ApiError ? e.code : ''
    error.value = code === 'NOT_FOUND' ? t('ops.td.not_found') : code === 'TOO_MANY' || code === 'RATE_LIMITED' ? t('ops.td.too_many') : (e as Error).message
  }
  busy.value = false
}
</script>

<template>
  <MePage :title="t('ops.td.title')" open :back="opsAboutPath" active="plaza" layout="narrow">
    <div v-if="sent" class="card otd-done" data-testid="ops-td-sent">{{ t('ops.td.sent', { email: sent }) }}
      <router-link :to="opsAboutPath" class="go">{{ t('ops.about_link') }} ›</router-link></div>
    <form v-else class="card otd" data-testid="ops-td-form" @submit.prevent="send">
      <p class="intro">{{ t('ops.td.intro') }}</p>
      <fieldset>
        <legend>{{ t('ops.td.kind') }}</legend>
        <div class="seg">
          <button v-for="k in KINDS" :key="k" type="button" :class="{ on: f.kind === k }" :data-kind="k" @click="f.kind = k">{{ t('ops.td.k.' + k) }}</button></div>
        <label>{{ t('ops.td.link') }}
          <input v-model="f.what" maxlength="300" :placeholder="t('ops.td.link_' + f.kind)" autocomplete="off" data-testid="ops-td-what" /></label>
        <small v-if="f.what.trim() && !target" class="bad">{{ t('ops.td.bad_link') }}</small>
      </fieldset>
      <fieldset>
        <legend>{{ t('ops.td.reason') }}</legend>
        <label v-for="r in (['mine', 'work'] as const)" :key="r" class="radio"><input v-model="f.reason" type="radio" :value="r" :data-reason="r" /> {{ t('ops.td.r.' + r) }}</label>
      </fieldset>
      <label>{{ t('ops.td.body') }}
        <textarea v-model="f.body" rows="4" maxlength="2000" :placeholder="t('ops.td.body_ph')" data-testid="ops-td-body"></textarea></label>
      <label>{{ t('ops.td.email') }} <small>{{ t('ops.td.email_hint') }}</small>
        <input v-model="f.email" type="email" maxlength="200" autocomplete="email" data-testid="ops-td-email" /></label>
      <!-- people never see it; robots fill it in -->
      <input v-model="f.website" class="hp" name="website" tabindex="-1" autocomplete="off" aria-hidden="true" />
      <div v-if="error" class="err" data-testid="ops-td-error">{{ error }}</div>
      <button class="btn-main" :disabled="busy || !ready" data-testid="ops-td-send">{{ t('ops.td.send') }}</button>
    </form>
  </MePage>
</template>

<style scoped>
.otd { display: grid; gap: 14px; }
.intro { margin: 0; font-size: 14px; line-height: 1.65; }
fieldset { border: 0; margin: 0; padding: 0; display: grid; gap: 8px; }
legend, label { font-size: 13px; font-weight: 600; }
label { display: grid; gap: 5px; }
label small { font-weight: 400; color: var(--muted); }
label.radio { display: flex; gap: 8px; align-items: center; font-weight: 400; font-size: 14px; }
input:not([type=radio]), textarea { font: inherit; font-weight: 400; padding: 9px 11px; border: 1px solid var(--line, #e5d8c8); border-radius: 8px; background: #fff; }
.seg { display: flex; gap: 6px; flex-wrap: wrap; }
.seg button { border: 1px solid var(--red); color: var(--red); background: #fff; border-radius: 999px; padding: 5px 14px; font-size: 13px; cursor: pointer; }
.seg button.on { background: var(--red); color: #fff; }
.bad, .err { color: var(--red); font-size: 13px; }
.hp { position: absolute; left: -9999px; width: 1px; height: 1px; opacity: 0; }
.btn-main { justify-self: stretch; background: var(--red); color: #fff; border: 0; border-radius: 999px; padding: 11px; font-size: 15px; font-weight: 600; cursor: pointer; }
.btn-main:disabled { opacity: .5; cursor: default; }
.otd-done { display: grid; gap: 10px; font-size: 14px; line-height: 1.65; }
.go { color: var(--red); font-weight: 600; font-size: 13px; }
</style>
