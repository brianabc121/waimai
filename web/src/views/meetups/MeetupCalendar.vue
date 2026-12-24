<script setup lang="ts">
// 加到日历 (docs/MEETUP_DESIGN.md HZ24): a calendar file, which Apple's,
// Outlook's and most calendars open, or Google Calendar. The file keeps the
// meetup's own UID and counts its moves, so adding it again after a change
// updates the one in the calendar (meetupCal.ts).
import { computed } from 'vue'
import { t } from '../../i18n'
import { googleCalUrl, icsOf, type CalMeetup } from '../../meetupCal'
import { meetupPath, type MeetupPage } from '../../meetups'

const props = defineProps<{ m: MeetupPage }>()
const emit = defineEmits<{ close: [] }>()
const url = computed(() => location.origin + meetupPath(props.m))
// where, as the one looking may see it: a private place's address once let in, else its area
const cal = computed<CalMeetup>(() => {
  const x = props.m
  const place = x.place_kind === 'private' ? (x.place_line || x.area) : [x.place_name, x.place_line || x.area].filter(Boolean).join(', ')
  return { id: x.id, code: x.code, title: x.title, starts_at: x.starts_at, ends_at: x.ends_at, moves: x.moves, place,
    cancelled: x.phase === 'cancelled' || x.phase === 'removed' }
})
const google = computed(() => googleCalUrl(cal.value, url.value))
function download() {
  const blob = new Blob([icsOf(cal.value, url.value, location.hostname)], { type: 'text/calendar;charset=utf-8' })
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob); a.download = `event-${props.m.code}.ics`; a.click()
  window.setTimeout(() => URL.revokeObjectURL(a.href), 10000)
  emit('close')
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet" data-testid="meetup-cal">
      <div class="sheet-head"><b>{{ t('hz.cal') }}</b></div>
      <div class="sheet-body cal">
        <button type="button" class="btn block" data-testid="meetup-cal-ics" @click="download">📅 {{ t('hz.cal.ics') }}</button>
        <a class="btn block" :href="google" target="_blank" rel="noopener" data-testid="meetup-cal-google" @click="emit('close')">🗓️ {{ t('hz.cal.google') }}</a>
        <small class="muted">{{ t('hz.cal.note') }}</small>
      </div>
    </div>
  </div>
</template>

<style scoped>
.cal { display: grid; gap: 10px; }
.cal .btn { text-decoration: none; text-align: center; }
</style>
