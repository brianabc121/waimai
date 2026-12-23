<script setup lang="ts">
// 管理日志 (docs/USER_GROUP_DESIGN.md §8): what happened in a group customers
// made over the last 30 days, for its owner and admins: who came and went
// (leaving is said nowhere else), who was muted, removed or banned and by
// whom, which messages were deleted, which settings changed, what the
// platform did. The newest first, by day.
import { computed, onMounted, ref } from 'vue'
import { intlTag, t } from '../../i18n'
import { dayLabel } from '../../im/msgs'
import { ownError, ownLog, ownLogLine, type OwnLogLine } from '../../ownGroups'
import MePage from '../me/MePage.vue'
import './own.css'

const props = defineProps<{ id: string }>()
const gid = computed(() => Number(props.id) || 0)
const lines = ref<OwnLogLine[] | null>(null), days = ref(30), error = ref('')

onMounted(async () => {
  try { const r = await ownLog(gid.value); lines.value = r.log ?? []; days.value = r.days } catch (e) { error.value = ownError(e) }
})
const byDay = computed(() => {
  const out: { day: string; lines: OwnLogLine[] }[] = []
  for (const l of lines.value ?? []) {
    const day = dayLabel(l.at)
    if (out[out.length - 1]?.day !== day) out.push({ day, lines: [] })
    out[out.length - 1].lines.push(l)
  }
  return out
})
const timeOf = (at: string) => new Date(at).toLocaleTimeString(intlTag(), { hour: '2-digit', minute: '2-digit' })
// a red dot for what took someone out or something away, a blue one for the platform's doing
const tone = (l: OwnLogLine) => l.platform ? 'pf' : ['remove', 'ban', 'mute', 'mute_all', 'delete', 'dissolve', 'link_revoke', 'link_reset', 'reject'].includes(l.action) ? 'hard' : ''
</script>

<template>
  <MePage class="ug-page" :title="t('ug.log.title')" :back="`/groups/${id}/settings`" active="messages" layout="narrow">
    <div v-if="error" class="banner bad" data-testid="ugl-error">{{ error }}</div>
    <template v-if="lines">
      <p class="note">{{ t('ug.log.hint', { n: days }) }}</p>
      <div v-for="d in byDay" :key="d.day" class="card ugl" data-testid="ug-log-day">
        <div class="ugl-day">{{ d.day }}</div>
        <div v-for="(l, i) in d.lines" :key="i" class="ugl-one" :class="tone(l)" data-testid="ugl-line" :data-action="l.action">
          <i class="ugl-dot"></i><span class="ugl-text">{{ ownLogLine(l) }}</span><small class="muted">{{ timeOf(l.at) }}</small>
        </div>
      </div>
      <div v-if="!lines.length" class="card empty" data-testid="ugl-none">{{ t('ug.log.none', { n: days }) }}</div>
    </template>
  </MePage>
</template>

<style>
.ugl { display: grid; gap: 0; }
.ugl-day { font-size: 12px; color: var(--muted); padding-bottom: 6px; }
.ugl-one { display: flex; align-items: baseline; gap: 8px; padding: 9px 0; border-top: 1px solid var(--line); }
.ugl-dot { flex: none; width: 7px; height: 7px; border-radius: 50%; background: #c9b79f; transform: translateY(-1px); }
.ugl-one.hard .ugl-dot { background: var(--red); }
.ugl-one.pf .ugl-dot { background: #2f6ea3; }
.ugl-text { flex: 1; min-width: 0; overflow-wrap: anywhere; }
.ugl-one small { flex: none; font-variant-numeric: tabular-nums; }
</style>
