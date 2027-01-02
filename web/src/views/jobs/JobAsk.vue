<script setup lang="ts">
// 先问一句 (docs/JOBS_RESEARCH_DESIGN.md §3): one who has not applied asks
// one of three ready questions, each once; the poster answers and they talk
// on. Pills in the card of who hires, or (btn) a button beside "投递" that
// opens them; once something is asked it goes to the conversation.
import { computed, ref } from 'vue'
import { t } from '../../i18n'
import { JOB_ASKS, type JobAskQ, type JobDetail } from '../../jobs'
import { usePop } from '../plaza/pop'

const props = defineProps<{ job: JobDetail; btn?: boolean; busy?: boolean }>()
const emit = defineEmits<{ ask: [q: JobAskQ]; chat: [] }>()
const root = ref<HTMLElement | null>(null), open = usePop(root)
const asked = computed(() => props.job.asked)
const had = (q: JobAskQ) => !!asked.value?.qs.includes(q)
// nothing to ask an applicant: they write in the conversation; a job that is
// not hiring takes no more questions, what was asked is still there to read
const shows = computed(() => !props.job.applied && (props.job.phase === 'open' || !!asked.value))
function press() { if (asked.value) emit('chat'); else open.value = !open.value }
</script>

<template>
  <div v-if="shows && btn" ref="root" class="askb">
    <button type="button" class="btn ab" :disabled="busy" :aria-expanded="asked ? undefined : open" :aria-haspopup="asked ? undefined : 'menu'" data-testid="job-ask-btn" data-help="job-ask" @click="press">{{ t(asked ? 'jb.ask_chat' : 'jb.ask') }}</button>
    <div v-if="open && !asked" class="menu" role="menu">
      <button v-for="q in JOB_ASKS" :key="q" type="button" role="menuitem" data-testid="job-ask-menu" :data-q="q" @click="open = false; emit('ask', q)">{{ t('jb.q.' + q) }}</button>
    </div>
  </div>
  <div v-else-if="shows" class="ask" data-testid="job-asks">
    <div v-if="job.phase === 'open'" class="qs">
      <button v-for="q in JOB_ASKS" :key="q" type="button" :class="{ had: had(q) }" :disabled="busy || had(q)" data-testid="job-ask" :data-q="q" @click="emit('ask', q)">{{ had(q) ? '✓ ' : '' }}{{ t('jb.q.' + q) }}</button></div>
    <small v-if="!asked">{{ t('jb.ask_tip') }}</small>
    <small v-else :class="{ yes: asked.answered }">{{ t(asked.answered ? 'jb.asked_ok' : 'jb.asked_wait') }}
      <button type="button" class="chat" data-testid="job-ask-chat" @click="emit('chat')">{{ t('jb.ask_chat') }} ›</button></small>
  </div>
</template>

<style scoped>
.ask { margin-top: 11px; padding-top: 11px; border-top: 1px dashed #ecdcc4; }
.qs { display: flex; flex-wrap: wrap; gap: 7px; margin-bottom: 7px; }
.qs button { min-height: 34px; padding: 5px 12px; border: 1px solid #e3cfb3; border-radius: 999px; background: #fff; color: #5b3a24; font: inherit; font-size: 13.5px; line-height: 1.35; text-align: start; cursor: pointer; }
.qs button:hover:not(:disabled) { border-color: var(--red); color: var(--red); }
.qs button.had { border-color: #cfe5d8; background: #eef6f0; color: #2f6a47; opacity: 1; cursor: default; }
small { display: block; font-size: 12.5px; line-height: 1.5; color: var(--muted); }
small.yes { color: #2f7d53; }
.chat { min-height: 0; margin-inline-start: 6px; padding: 2px 0; border: 0; background: none; color: var(--red); font: inherit; font-size: 13px; cursor: pointer; }
.askb { position: relative; flex: none; }
.ab { min-height: 46px; padding-inline: 12px; font-size: 15px; font-weight: 600; white-space: nowrap; }
.menu { position: absolute; bottom: calc(100% + 8px); inset-inline-end: 0; z-index: 20; display: grid; min-width: 168px; padding: 6px; border-radius: 12px; background: #fff; box-shadow: 0 12px 36px rgba(60, 30, 10, .22), 0 0 0 1px rgba(90, 40, 15, .06); }
@media (max-width: 767px) { .menu { inset-inline-end: auto; left: 50%; transform: translateX(-50%); } }
.menu button { min-height: 42px; padding: 7px 12px; border: 0; border-radius: 8px; background: none; color: var(--ink); font: inherit; font-size: 14.5px; text-align: start; white-space: nowrap; cursor: pointer; }
.menu button:hover { background: rgba(251, 231, 179, .45); }
</style>
