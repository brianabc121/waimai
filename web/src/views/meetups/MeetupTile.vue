<script setup lang="ts">
// One meetup as a card of the channel's grid on a computer (docs/MEETUP_DESIGN.md
// HZ28, 效果图 03; brian 2026-12-29 asked the page to look better and the map
// to stay away until asked for): its cover on top (or its kind's colour and
// sign) with the kind, "商家" for a store's and the one looking's place in it;
// then when, the title, where, the cost, how far it got on a bar (the mark
// is the fewest it needs), and who hosts it with the first few going.
// There are no headings by day in that grid: the card says "今天" or "明天".
// A phone keeps the row of MeetupItem under its day (效果图 04).
import { computed } from 'vue'
import { t } from '../../i18n'
import { avatarOf, type PostFace } from '../../posts'
import { catLook, catName, countText, feeText, meetupPath, mineText, phaseText, placeText, progressText, soonText, whenText, type MeetupCard } from '../../meetups'
import { soonOf } from '../../meetupWhen'

const props = defineProps<{ m: MeetupCard }>()
const look = computed(() => catLook(props.m.category))
const stopped = computed(() => ['done', 'cancelled', 'removed', 'folded'].includes(props.m.phase))
const brand = computed(() => props.m.host_kind === 'brand')
const kind = computed(() => brand.value ? `${t('hz.store_mark')} · ${catName(props.m.category)}` : catName(props.m.category))
// on the cover's corner: the one looking's place in it, and under it what
// stops it taking sign-ups, as the phone's row says both (HZ28; brian
// 2027-01-01: who signed up is told too that it is closed or on)
const phase = computed(() => props.m.phase === 'full' ? t('hz.ph.full') : phaseText(props.m))
const badges = computed(() => [{ text: mineText(props.m), mine: true }, { text: phase.value, mine: false }].filter(b => b.text))
// under the bar: how far it got; once over, how many went
const note = computed(() => props.m.phase === 'done'
  ? [props.m.went ? t('hz.went', { n: props.m.went }) : '', props.m.shot_count ? t('hz.see_shots') : ''].filter(Boolean).join(' · ')
  : stopped.value ? '' : progressText(props.m))
const bar = computed(() => props.m.max_people ? Math.min(100, Math.round(props.m.going / props.m.max_people * 100)) : 0)
const minMark = computed(() => props.m.min_people && props.m.max_people && props.m.min_people < props.m.max_people ? Math.round(props.m.min_people / props.m.max_people * 100) : 0)
// the grid has no headings by day: "今天", "明天" or "进行中" before its time, for those to come
const soon = computed(() => !stopped.value && soonOf(props.m).k !== 'days' ? soonText(props.m) : '')
const faces = computed(() => (props.m.faces ?? []).slice(0, 3))
const initial = (f: PostFace) => [...(f.name ?? '')][0] ?? ''
const tint = (f: PostFace) => f.color && !avatarOf(f) ? { background: f.color } : {}
</script>

<template>
  <RouterLink :to="meetupPath(m)" class="mt" :class="{ stopped }" data-testid="meetup-item" :data-code="m.code" :data-phase="m.phase">
    <span class="cv" :style="m.cover ? {} : { background: look.bg }">
      <img v-small="300" v-if="m.cover" :src="m.cover" alt="" loading="lazy" decoding="async" /><i v-else aria-hidden="true">{{ look.icon }}</i>
      <em class="kind" :class="{ store: brand }">{{ kind }}</em>
      <span v-if="badges.length" class="bs"><em v-for="b in badges" :key="b.text" class="badge" :class="{ mine: b.mine }" :data-testid="b.mine ? 'meetup-item-mine' : 'meetup-item-badge'">{{ b.text }}</em></span>
    </span>
    <span class="bd">
      <small class="when"><b v-if="soon" class="soon">{{ soon }}</b>{{ whenText(m) }}</small>
      <b class="tt">{{ m.title }}</b>
      <small class="ln"><svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linejoin="round" aria-hidden="true"><path d="M12 21.5s7-6.2 7-11.5a7 7 0 1 0-14 0c0 5.3 7 11.5 7 11.5z" /><circle cx="12" cy="10" r="2.6" /></svg><span>{{ placeText(m) }}</span></small>
      <small class="ln"><svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.9" aria-hidden="true"><circle cx="12" cy="12" r="8.5" /><path d="M9.5 9.5h4a1.8 1.8 0 0 1 0 3.6h-3a1.8 1.8 0 0 0 0 3.6h4M12 7.5v1.8M12 16.7v1.8" /></svg><span>{{ feeText(m) }}</span></small>
      <span class="bar" :class="{ on: m.on, full: m.phase === 'full' }"><span :style="{ width: bar + '%' }" /><i v-if="minMark && !m.on" :style="{ insetInlineStart: minMark + '%' }" /></span>
      <span class="cnt"><span>{{ countText(m) }}<template v-if="m.min_people && !m.on && !stopped"> · {{ t('hz.at_least', { n: m.min_people }) }}</template></span>
        <span v-if="note" class="note" :class="{ on: m.on, need: !m.on && !stopped }" data-testid="meetup-item-note">{{ note }}</span></span>
      <span class="ft">
        <span class="av" :style="tint(m.host)"><img v-if="avatarOf(m.host)" :src="avatarOf(m.host)" alt="" loading="lazy" /><template v-else>{{ initial(m.host) }}</template></span>
        <span class="hn">{{ m.host?.name }}</span>
        <small v-if="!brand && m.host_held" class="held">{{ t('hz.held_n', { n: m.host_held }) }}</small>
        <span v-if="faces.length" class="faces"><span v-for="f in faces" :key="f.handle ?? f.name" class="av sm" :style="tint(f)"><img v-if="avatarOf(f)" :src="avatarOf(f)" alt="" loading="lazy" /><template v-else>{{ initial(f) }}</template></span></span>
      </span>
    </span>
  </RouterLink>
</template>

<style scoped>
.mt { display: flex; flex-direction: column; min-width: 0; background: var(--paper); border-radius: 14px; overflow: hidden; color: var(--ink); text-decoration: none;
  box-shadow: 0 2px 10px rgba(90, 40, 15, .07), inset 0 0 0 1px rgba(236, 220, 196, .6); transition: box-shadow .15s, transform .15s; }
.mt:hover { box-shadow: 0 8px 22px rgba(90, 40, 15, .14), inset 0 0 0 1px #e3cfb3; transform: translateY(-2px); }
.mt:focus-visible { outline: 2px solid var(--red); outline-offset: 2px; }
.cv { position: relative; aspect-ratio: 2 / 1; display: grid; place-items: center; background: #f1e3cf; overflow: hidden;
  background-image: radial-gradient(rgba(255, 255, 255, .16) 1.2px, transparent 1.3px); background-size: 14px 14px; }
.cv img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; display: block; }
.cv i { font-style: normal; font-size: 52px; line-height: 1; filter: drop-shadow(0 3px 5px rgba(0, 0, 0, .22)); }
.cv em { font-style: normal; font-size: 12px; font-weight: 700; line-height: 22px; padding: 0 8px; border-radius: 6px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.cv .kind { position: absolute; top: 10px; inset-inline-start: 10px; max-width: calc(50% - 14px); }
.bs { position: absolute; top: 10px; inset-inline-end: 10px; max-width: calc(50% - 14px); display: flex; flex-direction: column; align-items: flex-end; gap: 5px; }
.bs em { max-width: 100%; box-sizing: border-box; }
.kind { color: var(--red-deep, #7a1f17); background: rgba(255, 250, 242, .94); box-shadow: 0 1px 3px rgba(0, 0, 0, .12); }
.kind.store { background: var(--gold, #f4cf73); }
.badge { color: #fff; background: rgba(40, 28, 20, .62); }
.badge.mine { background: #23784b; }
.bd { flex: 1; display: flex; flex-direction: column; gap: 5px; padding: 12px 14px 12px; min-width: 0; }
.when { display: flex; align-items: center; gap: 6px; color: var(--red); font-weight: 700; font-size: 13px; min-width: 0; white-space: nowrap; overflow: hidden; }
.soon { flex: none; font-size: 11.5px; line-height: 18px; padding: 0 6px; border-radius: 5px; background: #fdeae4; color: var(--red); }
.tt { font-size: 16px; line-height: 1.4; overflow: hidden; text-overflow: ellipsis; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow-wrap: anywhere; }
.ln { display: flex; align-items: center; gap: 5px; color: var(--muted); font-size: 13px; min-width: 0; }
.ln svg { flex: none; color: #b39a82; }
.ln span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.bar { position: relative; height: 6px; border-radius: 3px; background: #efe3d0; margin-top: 6px; }
.bar > span { position: absolute; inset-block: 0; inset-inline-start: 0; border-radius: 3px; background: var(--red); }
.bar.on > span { background: #2f8a5a; }
.bar.full > span { background: #8a7462; }
.bar i { position: absolute; top: -3px; width: 2px; height: 12px; margin-inline-start: -1px; border-radius: 1px; background: var(--ink); }
.cnt { display: flex; justify-content: space-between; align-items: baseline; gap: 8px; font-size: 12.5px; color: #6f5a4b; min-width: 0; }
.cnt > span:first-child { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.note { flex: none; font-weight: 600; }
.note.need { color: var(--red); }
.note.on { color: #23784b; }
.ft { display: flex; align-items: center; gap: 6px; margin-top: auto; padding-top: 9px; border-top: 1px solid #f2e8da; font-size: 13px; min-width: 0; }
.hn { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 500; }
.held { flex: none; color: var(--muted); font-size: 12px; }
.faces { display: flex; margin-inline-start: auto; flex: none; }
.faces .av + .av { margin-inline-start: -7px; }
.av { flex: none; width: 24px; height: 24px; border-radius: 50%; background: #c8b39a; color: #fff; display: grid; place-items: center; font-size: 11px; overflow: hidden; }
.av.sm { width: 22px; height: 22px; font-size: 10.5px; border: 2px solid var(--paper); box-sizing: content-box; }
.av img { width: 100%; height: 100%; object-fit: cover; }
.stopped .cv { filter: grayscale(.65); opacity: .82; }
.stopped .when { color: var(--muted); }
</style>
