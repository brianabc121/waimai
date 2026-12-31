<script setup lang="ts">
// The bar on top of a meetup's group (docs/MEETUP_DESIGN.md HZ40–HZ42): its
// meetup, and when the group closes. Once the meetup is over its host may
// keep the group; then every member is asked whether they stay, and who does
// not is let go when the week is out. One not signed up sees how long they
// stay and "报名" (docs/MEETUP_GROUP_DESIGN.md HZ83, HZ85), with a grey line
// for them alone of when they came in; its host sees how many have not
// signed up, and not to put a private place's address here (HZ86).
import { computed, ref } from 'vue'
import { intlTag, t } from '../../i18n'
import { keepMeetupGroup, leftText, stayInMeetupGroup } from '../../meetups'
import { meetupError } from '../../meetupError'
import { leaveGroup } from '../../groups'
import type { OwnMeetupInfo } from '../../ownGroups'

const props = defineProps<{ gid: number; info: OwnMeetupInfo; owner: boolean }>()
const emit = defineEmits<{ changed: []; left: []; say: [text: string] }>()
const busy = ref(false)
const day = computed(() => props.info.until ? new Date(props.info.until).toLocaleDateString(intlTag(), { month: 'short', day: 'numeric', weekday: 'short' }) : '')
const at = (iso: string) => new Date(iso).toLocaleString(intlTag(), { month: 'short', day: 'numeric', weekday: 'short', hour: '2-digit', minute: '2-digit' })
const pre = computed(() => props.info.state === 'live' && !!props.info.pre_until)
const host = computed(() => props.info.state === 'live' && props.owner && (props.info.pre > 0 || !!props.info.asks))

async function run(f: () => Promise<unknown>, after: 'changed' | 'left' = 'changed') {
  if (busy.value) return
  busy.value = true
  try { await f(); if (after === 'left') emit('left'); else emit('changed') } catch (e) { emit('say', meetupError(e)) } finally { busy.value = false }
}
const keep = () => { if (window.confirm(t('hz.m.group_keep_ok'))) void run(() => keepMeetupGroup(props.info.id)) }
const stay = () => run(() => stayInMeetupGroup(props.gid, true))
const go = () => { if (window.confirm(t('ug.mt.go_ok'))) void run(() => leaveGroup(props.gid), 'left') }
</script>

<template>
  <div class="gc-own-bar mgb" data-testid="gc-meetup" :data-state="info.state">
    <router-link :to="`/events/${info.code}`" class="mgb-ttl" data-testid="gc-meetup-link">
      <b>{{ t('ug.mt.bar', { title: info.title }) }}</b>
      <small v-if="info.state === 'live'">{{ day ? t('ug.mt.until', { day }) : t('ug.mt.live') }}</small>
      <small v-else-if="owner">{{ t('ug.mt.kept', { day }) }}</small>
      <small v-else-if="info.stay" data-testid="gc-meetup-staying">{{ t('ug.mt.staying', { day }) }}</small>
      <small v-else>{{ t('ug.mt.ask', { day }) }}</small>
    </router-link>
    <button v-if="info.may_keep" type="button" class="btn small primary" :disabled="busy" data-testid="gc-meetup-keep" @click="keep">{{ t('ug.mt.keep') }}</button>
    <template v-if="info.state === 'keep' && !owner && !info.stay">
      <button type="button" class="btn small primary" :disabled="busy" data-testid="gc-meetup-stay" @click="stay">{{ t('ug.mt.stay') }}</button>
      <button type="button" class="btn small" :disabled="busy" data-testid="gc-meetup-go" @click="go">{{ t('ug.mt.go') }}</button>
    </template>
  </div>
  <div v-if="pre" class="gc-own-bar mgb pre" data-testid="gc-meetup-pre">
    <span class="mgb-clock" aria-hidden="true">🕒</span>
    <span class="mgb-ttl"><b data-testid="gc-meetup-left">{{ t('ug.mt.pre', { left: leftText(info.pre_until) }) }}</b>
      <small>{{ t('ug.mt.pre_sub', { until: at(info.pre_until!) }) }}</small></span>
    <router-link :to="`/events/${info.code}?join=1`" class="btn small primary" data-testid="gc-meetup-sign-up">{{ t('ug.mt.pre_go') }}</router-link>
  </div>
  <div v-else-if="host" class="gc-own-bar mgb host" data-testid="gc-meetup-host">
    <span class="mgb-ttl"><b>{{ t('ug.mt.host', { pre: info.pre, asks: info.asks ?? 0 }) }}</b>
      <small v-if="info.private">{{ t('ug.mt.private') }}</small></span>
    <router-link :to="`/events/${info.code}/manage`" class="btn small">{{ t('ug.mt.host_go') }}</router-link>
  </div>
</template>

<style scoped>
.mgb { align-items: center; }
.mgb-ttl { flex: 1; min-width: 0; display: grid; gap: 1px; color: inherit; text-decoration: none; }
.mgb-ttl b { font-size: 13.5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mgb-ttl small { font-size: 12px; opacity: .8; line-height: 1.4; }
.mgb .btn { flex: none; text-decoration: none; }
.mgb.pre { background: #fdeee8; }
.mgb.pre .mgb-ttl b { color: var(--red, #9b1c1c); }
.mgb-clock { flex: none; font-size: 18px; }
</style>
