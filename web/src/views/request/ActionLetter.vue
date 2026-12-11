<script setup lang="ts">
// The printed letter of a warning or praise (docs/STAFF_REQUEST_DESIGN.md
// §8.2, effect picture 08): A4, the store's name and the number, the person,
// the rule, the facts, what is expected, how long it counts; in the store's
// language and, if chosen, the person's. The store's own words in the second
// language are the machine translation asked for, when there is one.
import { computed } from 'vue'
import { money, tIn, type Locale } from '../../i18n'
import { levelText, markOn, markStart, markText, type ActionMark, type ActKind, type ActLevel, type ActionText } from '../../discipline'

export interface LetterData {
  no: string; store: string; kind: ActKind; level: ActLevel; person: string; role: string; date: string
  rule: { no: number; cat: string; body: string } | null; months: number | null; until: string | null
  facts: string; marks: ActionMark[]; expect: string; issued_by: string; issued_role: string; signed: string | null
  // a fine or bonus: how much, how it moves; a fine: what the local law says
  amount?: number; currency?: string; how?: string; law?: string
}
const props = defineProps<{ d: LetterData; langs: Locale[]; tr?: ActionText | null }>()
const first = computed(() => props.langs[0])
const second = computed(() => props.langs[1] ?? null)
// a label in one or both languages
const L = (key: string, vars: Record<string, string | number> = {}) => {
  const a = tIn(first.value, key, vars)
  const b = second.value ? tIn(second.value, key, vars) : ''
  return b && b !== a ? `${a} · ${b}` : a
}
const next = computed(() => props.d.level === 'note' ? 'written' : props.d.level === 'written' ? 'final' : '')
const again = (l: Locale) => next.value ? tIn(l, 'jg.l.again_text', { level: levelText(next.value, l) }) : tIn(l, 'jg.l.again_final')
const ruleLine = (l: Locale) => props.d.rule ? `${tIn(l, 'jg.rule_no', { n: props.d.rule.no })} · ${tIn(l, 'jg.cat.' + props.d.rule.cat)}` : ''
const praise = computed(() => props.d.kind === 'reward')
const money_ = computed(() => (props.d.level === 'fine' || props.d.level === 'bonus') && props.d.how ? props.d : null)
</script>

<template>
  <article class="jg-letter" data-testid="jg-letter" :data-langs="langs.join(',')">
    <header class="lt-head">
      <span class="lt-logo">{{ d.store.slice(0, 1) }}</span>
      <div class="grow"><b>{{ d.store }}</b></div>
      <span class="lt-no">{{ d.no }}</span>
    </header>
    <h2 class="lt-title">{{ levelText(d.level, first) }}<small v-if="second && levelText(d.level, second) !== levelText(d.level, first)">{{ levelText(d.level, second) }}</small></h2>
    <p v-if="praise" class="lt-thanks">{{ tIn(first, 'jg.l.thanks', { name: d.person }) }}<template v-if="second"><br />{{ tIn(second, 'jg.l.thanks', { name: d.person }) }}</template></p>
    <dl class="lt-meta">
      <dt>{{ L('jg.l.person') }}</dt><dd>{{ d.person }}<template v-if="d.role">（{{ tIn(first, 'role.' + d.role) }}）</template></dd>
      <dt>{{ L('jg.l.date') }}</dt><dd><b>{{ d.date }}</b></dd>
      <template v-if="d.rule"><dt>{{ L('jg.l.rule') }}</dt><dd>{{ ruleLine(first) }}<template v-if="second"> / {{ ruleLine(second) }}</template></dd></template>
      <template v-if="money_"><dt>{{ L('jg.d.amount') }}</dt><dd data-testid="jg-letter-amount"><b v-if="money_.how !== 'record'">{{ money(money_.amount ?? 0, money_.currency ?? '') }}</b>
        {{ L(`jg.how.${d.level}.${money_.how}`) }}</dd></template>
      <template v-if="d.months && !praise"><dt>{{ L('jg.l.valid') }}</dt><dd><b>{{ tIn(first, 'jg.l.valid_text', { n: d.months, day: d.until ?? '' }) }}</b></dd></template>
    </dl>
    <section v-if="d.rule" class="lt-sec">
      <h3>{{ L('jg.f.rule') }}</h3>
      <p>{{ d.rule.body }}</p>
      <p v-if="second && tr?.rule" class="lt-tr">{{ tr.rule }}</p>
    </section>
    <section class="lt-sec">
      <h3>{{ praise ? L('jg.l.praise_for') : L('jg.l.facts') }}</h3>
      <p class="pre">{{ d.facts }}</p>
      <p v-if="second && tr?.facts" class="lt-tr pre">{{ tr.facts }}</p>
      <table v-if="d.marks.length" class="lt-marks">
        <tr><th>{{ L('jg.m.day') }}</th><th>{{ L('jg.m.shift') }}</th><th>{{ L('jg.m.on') }}</th><th></th></tr>
        <tr v-for="m in d.marks" :key="m.day"><td>{{ m.day }}</td><td>{{ markStart(m) }}</td><td>{{ markOn(m) }}</td>
          <td>{{ markText(m, first) }}<template v-if="second"> / {{ markText(m, second) }}</template></td></tr>
      </table>
    </section>
    <section v-if="d.expect" class="lt-sec">
      <h3>{{ L('jg.l.expect') }}</h3>
      <p class="pre">{{ d.expect }}</p>
      <p v-if="second && tr?.expect" class="lt-tr pre">{{ tr.expect }}</p>
    </section>
    <section v-if="!praise" class="lt-sec">
      <h3>{{ L('jg.l.again') }}</h3>
      <p>{{ again(first) }}</p>
      <p v-if="second" class="lt-tr">{{ again(second) }}</p>
    </section>
    <p v-if="!praise" class="lt-note">{{ tIn(first, 'jg.l.sign_note') }}<template v-if="second"><br />{{ tIn(second, 'jg.l.sign_note') }}</template></p>
    <p v-if="d.level === 'fine' && d.law" class="lt-note" data-testid="jg-letter-law"><b>{{ L('jg.law.title') }}：</b>{{ d.law }}</p>
    <footer class="lt-sign">
      <div><span>{{ L('jg.l.issued') }}</span><b>{{ d.issued_by }}<template v-if="d.issued_role">（{{ tIn(first, 'role.' + d.issued_role) }}）</template> {{ d.date }}</b></div>
      <div v-if="!praise"><span>{{ L('jg.l.received') }}</span><b>{{ d.person }} {{ d.signed ?? '' }}</b></div>
    </footer>
  </article>
</template>

<style scoped>
.jg-letter { background: #fff; color: #1c1917; border-radius: 10px; box-shadow: 0 6px 24px rgba(28, 25, 23, .12); padding: 26px 28px; font-size: 13px; line-height: 1.55; }
.lt-head { display: flex; align-items: center; gap: 10px; padding-bottom: 10px; border-bottom: 2px solid #1c1917; }
.lt-logo { width: 34px; height: 34px; border-radius: 8px; background: #3f3a36; color: #fff; display: grid; place-items: center; font-weight: 700; }
.lt-no { color: #57534e; font-size: 12px; }
.lt-title { text-align: center; margin: 18px 0 8px; font-size: 22px; letter-spacing: .3em; }
.lt-title small { display: block; font-size: 11px; letter-spacing: .12em; text-transform: uppercase; color: #57534e; font-weight: 600; }
.lt-thanks { text-align: center; font-weight: 600; }
.lt-meta { display: grid; grid-template-columns: 110px 1fr; gap: 2px 10px; margin: 10px 0; }
.lt-meta dt { color: #57534e; }
.lt-meta dd { margin: 0; }
.lt-sec h3 { font-size: 12px; color: #57534e; margin: 10px 0 2px; font-weight: 600; }
.lt-sec p { margin: 0; }
.lt-tr { color: #57534e; }
.pre { white-space: pre-wrap; }
.lt-marks { width: 100%; border-collapse: collapse; margin-top: 6px; font-size: 12px; }
.lt-marks th, .lt-marks td { border-bottom: 1px solid #e7e5e4; padding: 3px 4px; text-align: start; }
.lt-note { background: #f5f5f4; border-radius: 6px; padding: 8px 10px; margin: 12px 0; font-size: 12px; color: #44403c; }
.lt-sign { display: grid; grid-template-columns: 1fr 1fr; gap: 16px; margin-top: 18px; font-size: 12px; }
.lt-sign div { border-top: 1px solid #a8a29e; padding-top: 6px; display: flex; flex-direction: column; }
.lt-sign span { color: #57534e; }
</style>

<style>
@media print {
  body.print-letter * { visibility: hidden !important; }
  body.print-letter .jg-letter, body.print-letter .jg-letter * { visibility: visible !important; }
  body.print-letter .jg-letter { position: fixed; inset: 0 auto auto 0; width: 190mm; box-shadow: none; border-radius: 0; padding: 10mm; }
  @page { size: A4; margin: 10mm; }
}
</style>
