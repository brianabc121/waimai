<script setup lang="ts">
// The side's "设置" tab (docs/NEWS_DESK_DESIGN.md §7): what is not the
// story's words, in five groups — where it goes, how it shows, readers,
// whether it is reviewed (and why), AI. When it goes out (now or at a time)
// is chosen in the publishing panel. Each field on a line of its own: the
// pinned time no longer runs over the language at 1440 wide.
import { computed } from 'vue'
import { t } from '../../../i18n'
import { countryName } from '../../../coupons'
import { KINDS, MODES, SCOPES, SENSITIVE, WEIGHTS, type NewsDeskArticle, type NewsDeskInfo, type NewsIn, type NewsLicense, type NewsSection } from './newsAdmin'

const props = defineProps<{
  f: NewsIn; info: NewsDeskInfo | null; a: NewsDeskArticle | null; out: boolean; editable: boolean; licenses: NewsLicense[]
  section?: NewsSection; why: string[]
}>()
// section: another one picked here, which brings its comments and its place
const emit = defineEmits<{ section: [] }>()
const sections = computed(() => props.info?.sections.filter(s => s.active || s.id === props.f.section_id) ?? [])
const places = computed(() => (props.info?.places ?? []).filter(p => !props.f.country || p.country === props.f.country))
const topics = computed(() => (props.info?.topics ?? []).filter(x => x.active || x.id === props.f.topic_id))
const fullLicenses = computed(() => props.licenses.filter(l => l.scope === 'full' && (l.usable || l.id === props.f.license_id)))
function local(iso: string | null): string {
  if (!iso) return ''
  const d = new Date(iso), p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}
const pinnedUntil = computed({ get: () => local(props.f.pinned_until), set: v => { props.f.pinned_until = v ? new Date(v).toISOString() : null } })
// a brief may hold until a time (docs/NEWS_DESK_DESIGN.md §12.3)
const expiresAt = computed({ get: () => local(props.f.expires_at ?? null), set: v => { props.f.expires_at = v ? new Date(v).toISOString() : null } })
function toggle(list: string[], v: string) { const i = list.indexOf(v); if (i >= 0) list.splice(i, 1); else list.push(v) }
// once saved with AI's help it stays said (readers were told)
const aiFixed = computed(() => !!props.a?.used_ai || !!props.a?.pending?.used_ai)
</script>

<template>
  <fieldset class="set" :disabled="!editable" data-testid="side-settings">
    <section data-group="where">
      <h4>{{ t('ad.nw.d.s.where') }}</h4>
      <label>{{ t('ad.nw.f.kind') }}<select v-model="f.kind" :disabled="out" data-testid="nf-kind"><option v-for="k in KINDS" :key="k" :value="k">{{ t('ad.nw.k.' + k) }}</option></select></label>
      <label>{{ t('ad.nw.f.section') }}<select v-model.number="f.section_id" data-testid="nf-section" @change="emit('section')">
        <option v-for="s in sections" :key="s.id" :value="s.id">{{ s.name }}</option></select>
        <small v-if="section && (section.review || section.alert)" class="warnc">{{ t('ad.nw.d.why.section', { name: section.name }) }}</small></label>
      <div class="two">
        <label>{{ t('ad.nw.f.scope') }}<select v-model="f.scope" data-testid="nf-scope"><option v-for="s in SCOPES" :key="s" :value="s">{{ t('ad.nw.sc.' + s) }}</option></select></label>
        <label v-if="f.scope !== 'global'">{{ t('ad.nw.f.country') }}<select v-model="f.country" data-testid="nf-country">
          <option value="">—</option><option v-for="c in info?.countries ?? []" :key="c" :value="c">{{ countryName(c) }} {{ c }}</option></select></label>
      </div>
      <label v-if="f.scope === 'city'">{{ t('ad.nw.f.city') }}<select v-model.number="f.plaza_id" data-testid="nf-city">
        <option :value="0">—</option><option v-for="p in places" :key="p.id" :value="p.id">{{ p.name }}</option></select></label>
      <div class="two">
        <label>{{ t('ad.nw.f.topic') }}<select v-model.number="f.topic_id" data-testid="nf-topic"><option :value="0">—</option>
          <option v-for="x in topics" :key="x.id" :value="x.id">{{ x.name }}</option></select></label>
        <label>{{ t('ad.nw.f.lang') }}<select v-model="f.lang" :disabled="out"><option value="zh">中文</option><option value="en">English</option></select></label>
      </div>
      <template v-if="f.kind === 'repost'">
        <label>{{ t('ad.nw.f.license') }}<select v-model.number="f.license_id" data-testid="nf-license"><option :value="0">—</option>
          <option v-for="l in fullLicenses" :key="l.id" :value="l.id">{{ l.source }} · {{ l.starts_on }} – {{ l.ends_on || t('ad.nw.s.no_end') }}</option></select></label>
        <small v-if="!fullLicenses.length" class="warnc">{{ t('ad.nw.f.license_none') }}</small>
        <small class="muted">{{ t('ad.nw.f.repost_hint') }}</small>
      </template>
    </section>

    <section data-group="show">
      <h4>{{ t('ad.nw.d.s.show') }}</h4>
      <div class="two">
        <label>{{ t('ad.nw.f.weight') }}<select v-model="f.weight" data-testid="nf-weight"><option v-for="w in WEIGHTS" :key="w" :value="w">{{ t('ad.nw.w.' + w) }}</option></select></label>
        <label>{{ t('ad.nw.f.pin') }}<input v-model="pinnedUntil" type="datetime-local" data-testid="nf-pin" /></label>
      </div>
      <label v-if="f.kind === 'brief'" class="one">{{ t('ad.nw.d.s.expires') }}<input v-model="expiresAt" type="datetime-local" data-testid="nf-expires" />
        <small class="muted">{{ t('ad.nw.d.s.expires_hint') }}</small></label>
      <small class="muted">{{ t('ad.nw.d.s.time_hint') }}</small>
    </section>

    <section data-group="talk">
      <h4>{{ t('ad.nw.d.s.talk') }}</h4>
      <div class="two">
        <label>{{ t('ad.nw.f.comments') }}<select v-model="f.comment_mode"><option value="">{{ section ? t('ad.nw.mode.' + section.comment_mode) + ' · ' + t('ad.nw.by_section') : '—' }}</option>
          <option v-for="m in MODES" :key="m" :value="m">{{ t('ad.nw.mode.' + m) }}</option></select></label>
        <label>{{ t('ad.nw.f.comment_days') }}<input v-model.number="f.comment_days" type="number" min="0" max="365" /></label>
      </div>
      <!-- 推送 (NEWS_DESIGN §5.7): a safety alert, ticked by one who may review; another reviews it before it goes -->
      <label v-if="f.push || section?.alert && (info?.admin || info?.can_review)" class="tick"><input v-model="f.push" type="checkbox" data-testid="nf-push"
        :disabled="!info?.admin && !info?.can_review" /> <span>{{ t('ad.nw.f.push') }}</span></label>
    </section>

    <section data-group="review">
      <h4>{{ t('ad.nw.d.s.review') }}</h4>
      <span class="muted small">{{ t('ad.nw.f.sensitive') }}</span>
      <div class="sens"><label v-for="s in SENSITIVE" :key="s" class="tick"><input type="checkbox" :checked="f.sensitive.includes(s)" :data-sens="s" @change="toggle(f.sensitive, s)" />
        <span>{{ t('ad.nw.sens.' + s) }}</span></label></div>
      <p class="why" :class="{ yes: why.length }" data-testid="nf-review-why">{{ why.length ? t('ad.nw.d.s.review_yes', { why: why.join('；') }) : t('ad.nw.d.s.review_no') }}</p>
    </section>

    <section data-group="ai">
      <h4>{{ t('ad.nw.d.s.ai') }}</h4>
      <label class="tick"><input v-model="f.used_ai" type="checkbox" :disabled="aiFixed && f.used_ai" data-testid="nf-used-ai" /> <span>{{ t('ad.nw.f.used_ai') }}</span></label>
      <small class="muted">{{ t('ad.nw.d.s.used_ai_hint') }}</small>
    </section>
  </fieldset>
</template>

<style scoped>
.set { border: 0; padding: 0; margin: 0; min-width: 0; display: grid; gap: 18px; }
section { display: grid; gap: 8px; scroll-margin-top: 120px; }
section.hl { animation: hl 1.6s ease-out; }
@keyframes hl { 0%, 50% { background: #fff4d6; } 100% { background: transparent; } }
h4 { margin: 0; font-size: 13px; color: #3d3027; padding-bottom: 4px; border-bottom: 1px solid var(--line); }
label { display: grid; gap: 4px; font-size: 12.5px; color: var(--muted); min-width: 0; }
label select, label input:not([type=checkbox]) { width: 100%; color: var(--ink); min-width: 0; }
.two { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.tick { display: grid; grid-template-columns: 18px 1fr; gap: 8px; align-items: start; font-size: 13px; color: var(--ink); line-height: 1.5; }
.tick input { margin-top: 3px; }
.sens { display: grid; grid-template-columns: 1fr 1fr; gap: 4px 8px; }
.why { margin: 0; font-size: 13px; line-height: 1.5; padding: 8px 10px; border-radius: 8px; background: #eef7ee; color: #2f6b2f; }
.why.yes { background: #fff4e0; color: #8a5300; }
.warnc { color: #9a5b00; }
.small { font-size: 12.5px; }
</style>
