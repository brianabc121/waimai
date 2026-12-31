<script setup lang="ts">
// The day, for one going (docs/MEETUP_DESIGN.md HZ34, HZ35, 效果图 02 ③):
// their own check-in code, which the host scans or types; "我到了" when they
// opened the page from the host's code (?ci=); checked in at; and, after
// it, being marked 没来 and saying why, once, within 7 days.
import { computed, onMounted, ref, watch } from 'vue'
import { intlTag, t } from '../../i18n'
import { checkIn, sayNoShow, whenText, type MeetupPage } from '../../meetups'
import { meetupError } from '../../meetupError'
import { clockOf } from '../../meetupWhen'
import { meetupQR } from './meetupPoster'

const props = defineProps<{ m: MeetupPage; token: string }>()
const emit = defineEmits<{ changed: [note: string] }>()
const qr = ref(''), busy = ref(false), error = ref(''), why = ref('')
const going = computed(() => props.m.mine === 'going')
const live = computed(() => !['cancelled', 'removed'].includes(props.m.phase))
const showPass = computed(() => going.value && live.value && props.m.checkin && !props.m.arrived_at && !!props.m.pass && props.m.phase !== 'done')
const opensAt = computed(() => whenText({ starts_at: new Date(Date.parse(props.m.starts_at) - 3600e3).toISOString(), tz: props.m.tz }))
const here = computed(() => props.m.arrived_at ? clockOf(props.m.arrived_at, props.m.tz, intlTag()) : '')
const ns = computed(() => props.m.noshow)
const sayOpen = computed(() => !!ns.value && ns.value.state === '' && Date.parse(ns.value.say_until) > Date.now())
const sayUntil = computed(() => ns.value ? new Date(ns.value.say_until).toLocaleDateString(intlTag()) : '')

async function drawQR() { qr.value = props.m.pass ? await meetupQR(props.m.pass).catch(() => '') : '' }
onMounted(drawQR)
watch(() => props.m.pass, drawQR)

async function imHere() {
  if (busy.value) return
  busy.value = true; error.value = ''
  try { await checkIn(props.m.id, props.token); emit('changed', t('hz.ci.done')) } catch (e) { error.value = meetupError(e) }
  busy.value = false
}
async function say() {
  if (busy.value || !why.value.trim()) return
  busy.value = true; error.value = ''
  try { await sayNoShow(props.m.id, why.value.trim()); emit('changed', t('hz.ns.said')) } catch (e) { error.value = meetupError(e) }
  busy.value = false
}
</script>

<template>
  <div class="day" data-testid="meetup-day">
    <div v-if="token && going && m.checkin_open && !m.arrived_at" class="here">
      <small>{{ t('hz.ci.scanned') }}</small>
      <button type="button" class="btn primary block" :disabled="busy" data-testid="meetup-im-here" @click="imHere">{{ t('hz.ci.im_here') }}</button>
    </div>
    <p v-else-if="token && !going && live" class="muted small" data-testid="meetup-not-going">{{ t('hz.ci.not_going') }}</p>
    <div v-if="m.arrived_at" class="ok" data-testid="meetup-arrived">✓ {{ t('hz.ci.here', { time: here }) }}</div>
    <div v-else-if="showPass" class="pass" data-testid="meetup-pass">
      <img v-if="qr" :src="qr" alt="" />
      <span><small>{{ t('hz.ci.my') }}</small><b data-testid="meetup-pass-code">{{ (m.pass ?? '').split('').join(' ') }}</b>
        <small>{{ t('hz.ci.my_note', { name: m.host.name }) }}</small>
        <small v-if="!m.checkin_open">{{ t('hz.ci.from', { when: opensAt }) }}</small></span>
    </div>
    <div v-if="ns" class="ns" data-testid="meetup-noshow" :data-state="ns.state">
      <b>{{ t('hz.ns.you') }}</b>
      <template v-if="ns.state === ''">
        <template v-if="sayOpen">
          <textarea v-model="why" rows="2" maxlength="300" :placeholder="t('hz.ns.say_ph')" data-testid="meetup-noshow-note" />
          <small class="muted">{{ t('hz.ns.say_until', { day: sayUntil }) }}</small>
          <button type="button" class="btn small primary" :disabled="busy || !why.trim()" data-testid="meetup-noshow-say" @click="say">{{ t('hz.ns.say_go') }}</button>
        </template>
        <small v-else class="muted">{{ t('hz.ns.late') }}</small>
      </template>
      <small v-else>{{ t('hz.ns.' + ns.state) }}</small>
      <p v-if="ns.note" class="said">“{{ ns.note }}”</p>
    </div>
    <div v-if="error" class="banner bad small">{{ error }}</div>
  </div>
</template>

<style scoped>
.day { display: grid; gap: 8px; }
.day:empty { display: none; }
.here { display: grid; gap: 6px; background: #e6f3ea; border-radius: 12px; padding: 10px; }
.here small { color: #23784b; }
.ok { color: #23784b; font-weight: 600; font-size: 14px; }
.pass { display: flex; gap: 12px; align-items: center; border: 1px solid var(--line); border-radius: 12px; padding: 10px; background: #fff; }
.pass img { width: 96px; height: 96px; flex: none; image-rendering: pixelated; }
.pass span { display: grid; gap: 2px; }
.pass b { font-size: 26px; letter-spacing: 4px; font-variant-numeric: tabular-nums; }
.pass small { color: var(--muted); font-size: 12px; line-height: 1.5; }
.ns { display: grid; gap: 6px; background: #fff8e8; border: 1px solid #f0d49a; border-radius: 12px; padding: 10px; }
.ns textarea { font: inherit; font-size: 14px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; resize: vertical; }
.ns .btn { justify-self: start; }
.said { margin: 0; color: var(--muted); font-size: 13px; }
</style>
