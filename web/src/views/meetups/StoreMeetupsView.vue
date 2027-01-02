<script setup lang="ts">
// 市场营销 → 活动召集 (docs/MEETUP_DESIGN.md HZ44, HZ49, 效果图 07): the
// store's meetups by tab, taking sign-ups, on, over, called off, and those
// customers hold at the store, where the store looks, comments in its
// brand's name or reports, and cannot change them. Opening that tab clears
// the dot on the menu.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../../i18n'
import { catLook, countText, feeText, meetupPath, ownMeetup, phaseText, placeText, progressText, whenText, type MeetupCard } from '../../meetups'
import { meetupError } from '../../meetupError'
import { communityError, REPORT_REASONS, storeReply } from '../../posts'
import { latest } from '../../retry'
import { session } from '../../session'
import { STORE_MEETUP_TABS, storeMeetups, storeMeetupsSeen, storeReportMeetup, type StoreMeetupTab } from '../../storeMeetups'
import { clearBadge } from '../../badges'
import { meetupsHereNew } from '../../officeNav'
import '../../officeStrings'

const bid = session.branchId!
const route = useRoute(), router = useRouter()
const tab = ref<StoreMeetupTab>(STORE_MEETUP_TABS.includes(route.query.tab as StoreMeetupTab) ? route.query.tab as StoreMeetupTab : 'open')
const list = ref<MeetupCard[] | null>(null), error = ref(''), note = ref(''), bad = ref(false), busy = ref(false)

// tabs tapped fast: the last one's answer is shown (review d70f746 F20-9)
const turn = latest()
async function load() {
  const mine = turn.next()
  error.value = ''; list.value = null
  try {
    const r = await storeMeetups(bid, tab.value)
    if (!mine()) return
    list.value = r.meetups
    meetupsHereNew.value = r.here_new
    if (tab.value === 'here' && r.here_new) clearBadge('meetups', meetupsHereNew, storeMeetupsSeen(bid))
  } catch (e) { if (mine()) error.value = meetupError(e) }
}
onMounted(load)
watch(tab, v => { void router.replace({ query: v === 'open' ? {} : { tab: v } }); void load() })

function say(s: string, wrong = false) { note.value = s; bad.value = wrong; window.setTimeout(() => { if (note.value === s) note.value = '' }, wrong ? 8000 : 3000) }
const look = (m: MeetupCard) => catLook(m.category)
const line = (m: MeetupCard) => [countText(m), phaseText(m) || progressText(m)].filter(Boolean).join(' · ')

// a customer's meetup here: a comment under its post, or a report
const open = reactive({ id: 0, what: '' as '' | 'comment' | 'report', body: '', reason: '', note: '' })
function start(m: MeetupCard, what: 'comment' | 'report') { Object.assign(open, { id: m.id, what, body: '', reason: '', note: '' }) }
async function send(m: MeetupCard) {
  if (busy.value) return
  busy.value = true
  try {
    if (open.what === 'comment') {
      const pg = await ownMeetup(m.id, bid)
      if (!pg.post) throw new Error(t('hz.e.post'))
      await storeReply(bid, pg.post.id, open.body.trim())
      say(t('hz.sm.comment_done'))
    } else {
      await storeReportMeetup(bid, m.id, open.reason, open.note.trim())
      say(t('hz.sm.report_done'))
    }
    open.id = 0
  } catch (e) { say(open.what === 'comment' ? communityError(e) : meetupError(e), true) }
  busy.value = false
}
const mineTab = computed(() => tab.value !== 'here')
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="store-meetups-page">
    <div class="ox-head">
      <div><h1>{{ t('hz.sm.nav') }}</h1><p class="ox-sub">{{ t('hz.sm.intro') }}</p></div>
      <div class="ox-acts"><router-link to="/merchant/meetups/new" class="btn primary" data-testid="store-meetup-new">＋ {{ t('hz.sm.new') }}</router-link></div>
    </div>
    <div v-if="note" class="banner" :class="bad ? 'bad' : 'ok'" data-testid="store-meetups-note">{{ note }}</div>
    <div v-if="error" class="banner bad">{{ error }}</div>

    <div class="ox-tabs" role="tablist">
      <button v-for="k in STORE_MEETUP_TABS" :key="k" type="button" role="tab" :class="{ on: tab === k }" :aria-selected="tab === k" :data-tab="k" @click="tab = k">
        {{ t('hz.sm.tab.' + k) }}<span v-if="k === 'here' && meetupsHereNew" class="nn" data-testid="store-meetups-here-new">{{ meetupsHereNew }}</span></button>
    </div>
    <p v-if="tab === 'here'" class="ox-tip">{{ t('hz.sm.here_note') }}</p>

    <section class="ox-panel">
      <div v-if="!list && !error" class="muted">{{ t('loading') }}</div>
      <div v-else-if="list && !list.length" class="ox-empty" data-testid="store-meetups-empty">{{ t('hz.sm.none.' + tab) }}</div>
      <div v-for="m in list ?? []" :key="m.id" class="mrow" data-testid="store-meetup" :data-id="m.id" :data-code="m.code" :data-phase="m.phase">
        <span class="cv" :style="m.cover ? {} : { background: look(m).bg }"><img v-if="m.cover" v-small="72" :src="m.cover" alt="" loading="lazy" /><i v-else>{{ look(m).icon }}</i></span>
        <div class="main">
          <small class="when">{{ whenText(m) }}</small>
          <b class="tt">{{ m.title }}</b>
          <small class="muted">{{ placeText(m) }}<template v-if="!mineTab"> · {{ t('hz.sm.by', { name: m.host.name }) }}</template></small>
          <span class="sub"><span class="ox-pill plain" :class="{ ok: m.on, warn: !m.on && m.phase === 'signing' }" data-testid="store-meetup-line">{{ line(m) }}</span>
            <span class="muted small">{{ feeText(m) }}</span></span>
          <div v-if="open.id === m.id" class="say" data-testid="store-meetup-say">
            <template v-if="open.what === 'comment'">
              <input v-model="open.body" maxlength="300" :placeholder="t('hz.sm.comment_ph')" data-testid="store-meetup-comment-text" />
              <button type="button" class="btn small primary" :disabled="busy || !open.body.trim()" data-testid="store-meetup-comment-send" @click="send(m)">{{ t('hz.sm.comment_send') }}</button>
            </template>
            <template v-else>
              <select v-model="open.reason" data-testid="store-meetup-report-reason"><option value="" disabled>{{ t('fd.report') }}</option>
                <option v-for="r in REPORT_REASONS" :key="r" :value="r">{{ t('fd.r.' + r) }}</option></select>
              <input v-model="open.note" maxlength="300" :placeholder="t('fd.report_note')" />
              <button type="button" class="btn small primary" :disabled="busy || !open.reason" data-testid="store-meetup-report-send" @click="send(m)">{{ t('hz.sm.report_send') }}</button>
            </template>
            <button type="button" class="btn small link" @click="open.id = 0">{{ t('hz.sm.f.cancel') }}</button>
          </div>
        </div>
        <span class="ox-ops">
          <template v-if="mineTab">
            <router-link :to="`/merchant/meetups/${m.id}`" class="op red" data-testid="store-meetup-manage">{{ t('hz.sm.manage') }}</router-link>
            <router-link v-if="(tab === 'open' || tab === 'on') && m.phase !== 'started'" :to="`/merchant/meetups/${m.id}/edit`" class="op" data-testid="store-meetup-edit">{{ t('ps.do_edit') }}</router-link>
            <router-link :to="`/merchant/meetups/new?copy=${m.id}`" class="op" data-testid="store-meetup-copy">{{ t('hz.sm.copy') }}</router-link>
          </template>
          <template v-else>
            <a :href="meetupPath(m)" target="_blank" rel="noopener" class="op" data-testid="store-meetup-look">{{ t('hz.sm.look') }}</a>
            <button type="button" class="op red" data-testid="store-meetup-comment" @click="start(m, 'comment')">{{ t('hz.sm.comment') }}</button>
            <button type="button" class="op bad" data-testid="store-meetup-report" @click="start(m, 'report')">{{ t('hz.sm.report') }}</button>
          </template>
        </span>
      </div>
    </section>
  </div>
  </div>
</template>

<style scoped>
.mrow { display: flex; gap: 12px; align-items: flex-start; padding: 12px 0; border-bottom: 1px solid var(--line); }
.mrow:last-child { border-bottom: 0; }
.cv { flex: none; width: 72px; height: 72px; border-radius: 10px; overflow: hidden; display: grid; place-items: center; }
.cv img { width: 100%; height: 100%; object-fit: cover; }
.cv i { font-style: normal; font-size: 30px; }
.main { flex: 1; min-width: 0; display: grid; gap: 3px; }
.when { color: var(--brand, #9b1c1c); font-weight: 600; font-size: 13px; }
.tt { font-size: 15px; overflow-wrap: anywhere; }
.sub { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.small { font-size: 12.5px; }
.say { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; margin-top: 6px; }
.say input, .say select { font: inherit; font-size: 14px; border: 1px solid var(--line); border-radius: 8px; padding: 6px 10px; flex: 1; min-width: 160px; }
.nn { margin-inline-start: 6px; display: inline-block; min-width: 18px; padding: 0 5px; border-radius: 9px; background: #d93a2b; color: #fff; font-size: 12px; line-height: 18px; text-align: center; }
.ox-ops { flex: none; align-self: center; }
@media (max-width: 720px) { .mrow { flex-wrap: wrap; } .ox-ops { width: 100%; justify-content: flex-end; } }
</style>
