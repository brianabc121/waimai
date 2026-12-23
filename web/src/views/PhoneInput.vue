<script setup lang="ts">
// A phone number box (docs/PHONE_CHECK_DESIGN.md §6): a calling-code button
// and one box for the rest. v-model is the number as it is kept, E.164
// (+639668029171); "" when the box is empty.
//
// - While typing, the digits are grouped the way the country writes them
//   (966 802 9171) and nothing is said; a number typed or pasted with its code
//   (+86 138…, 0086 138…) moves the code to the button.
// - On leaving the box the number is checked (phone.ts, the same rules as the
//   server) and the line under it says what is wrong (red), what to look at
//   again (yellow) or what was tidied (grey). A box that was red is checked
//   again as it is typed, and turns green once right.
// - check() is what a form calls before it sends: it shows the line and
//   says whether the number can be sent (yellow can).
import { computed, nextTick, ref, shallowRef, watch } from 'vue'
import DialPicker from './DialPicker.vue'
import { CODES, dialOf } from '../dial'
import { asciiDigits, checkPhone, groupDigits, groupTyped, mainCountry, plainDigits, samplePhone, splitE164 } from '../phone'
import type { PhoneResult, PhoneUse } from '../phone'
import { phoneLines, phoneOkText, tookText } from '../phoneMsg'
import type { PhoneLine } from '../phoneMsg'
import { isZh } from '../i18n'

const props = withDefaults(defineProps<{
  modelValue: string
  // what the number is for: sms (receives a code), contact, whatsapp, business (may have an extension)
  use?: PhoneUse
  // a business number's extension, kept on its own (v-model:ext): shown after the number
  ext?: string
  // the country the box starts on when there is no number yet (ISO, "PH")
  country?: string
  // the country first in the picker's list
  first?: string
  required?: boolean
  label?: string
  dialLabel?: string
  placeholder?: string
  testid?: string
  dialTestid?: string
  disabled?: boolean
  autofocus?: boolean
  // more for the box itself: id, role, aria-*, autocomplete, listeners (onFocus, onKeydown …)
  inputAttrs?: Record<string, unknown>
}>(), { use: 'contact', country: '' })
const emit = defineEmits<{
  'update:modelValue': [e164: string]
  'update:ext': [ext: string]
  result: [r: PhoneResult | null]
  blur: []
  enter: []
}>()

const box = ref<HTMLInputElement | null>(null)
const dial = ref(dialOf(props.country))
const region = ref((props.country || mainCountry(dial.value)).toUpperCase())
const text = ref('')
// the line under the box: set when the box is left or the form is sent. Kept
// as the result itself (not a reactive copy), so the green tick's timer can
// tell it is still the one shown (review 21f1e0c F12-5).
const shown = shallowRef<PhoneResult | null>(null)
const took = ref('')
const good = ref('')
let emitted: string | null = null
// synced: the number the form holds as far as the box knows (loaded or sent).
// Leaving the box sends only a change, so a number the form set just before
// (a pick from a list that also blurs the box) is not put back to the old one.
let synced: string | null = null
let goodTimer = 0

// The country of a code: the one picked or given when it has that code.
function regionFor(d: string, cc?: string): string {
  if (cc && CODES[cc] === d) return cc
  if (CODES[region.value] === d) return region.value
  return mainCountry(d) || Object.keys(CODES).find(c => CODES[c] === d) || ''
}

// A business number's extension, written after it ("2 8123 4567 ext. 12").
const withExt = (num: string, ext?: string) => num + (ext ? (isZh() ? ' 转 ' : ' ext. ') + ext : '')

// load shows a number set from outside (a saved one, or "" to clear).
function load(v: string) {
  took.value = ''; good.value = ''; shown.value = null
  const s = (v || '').trim()
  if (!s) {
    text.value = ''
    if (props.country) { region.value = props.country.toUpperCase(); dial.value = dialOf(props.country) }
    return
  }
  const sp = s.startsWith('+') ? splitE164(s) : null
  if (sp) {
    dial.value = sp.dial; region.value = regionFor(sp.dial, sp.country)
    text.value = withExt(groupDigits(sp.dial, sp.national), props.ext)
    return
  }
  // something kept before numbers were tidied: shown as it is, checked when left
  text.value = s
}
const result = computed(() => text.value.trim() ? checkPhone(text.value, region.value, props.use) : null)

// (the form hears what the number loaded is, so a bad one kept before stops its save)
// (what the box sent coming back is not loaded again, once: the same number
// set later from outside, a member found after the form was cleared, is)
watch(() => props.modelValue, v => {
  synced = v
  if (v === emitted) { emitted = null; return }
  load(v); emit('result', result.value)
}, { immediate: true })
// the store's country may come after the box is shown
watch(() => props.country, c => {
  if (!c || text.value) return
  region.value = c.toUpperCase(); dial.value = dialOf(c)
})

// What the form holds for what is in the box. Text with no digits to keep
// ("0", "abc") is that text, not "": the form then holds something while the
// box shows something, so a form that clears its number clears the box too,
// and one that sends without check() is told by the server (review 21f1e0c
// F12-9).
function value(r: PhoneResult | null): string {
  if (!r) return ''
  if (r.e164) return r.e164
  const d = asciiDigits(text.value).replace(/^0+/, '')
  return d ? '+' + dial.value + d : text.value.trim()
}

function send() {
  const r = result.value
  const v = value(r)
  if (v !== synced) { emitted = v; synced = v; emit('update:modelValue', v) }
  if (props.use === 'business') emit('update:ext', r?.ext ?? '')
  emit('result', r)
}

// A number with its code: the code goes to the button and the rest stays.
function takeCode(raw: string): boolean {
  if (!/^\s*(\+|＋|00)/.test(raw) && !/^\s*[0０]{2}/.test(raw)) return false
  const r = checkPhone(raw, region.value, props.use)
  if (!r.dial || !r.e164) return false
  const sp = splitE164(r.e164)
  if (!sp) return false
  const before = dial.value
  dial.value = sp.dial; region.value = regionFor(sp.dial, r.country)
  // the extension pasted with it stays (review 21f1e0c F12-1)
  text.value = withExt(groupDigits(sp.dial, sp.national), r.ext)
  took.value = before !== sp.dial && region.value ? tookText(region.value, sp.dial) : ''
  return true
}

function onInput(e: Event) {
  const el = e.target as HTMLInputElement
  let raw = el.value
  const ie = e as InputEvent
  // the digits before this key: those of the text as it was shown, whoever
  // set it (a number loaded, tidied on leaving or fixed, review 21f1e0c F12-8)
  const lastDigits = asciiDigits(text.value)
  if (takeCode(raw)) {
    el.value = text.value
    after()
    return
  }
  took.value = ''
  if (!plainDigits(raw)) { text.value = raw; after(); return }
  const caret = el.selectionStart ?? raw.length
  let before = asciiDigits(raw.slice(0, caret)).length
  let digits = asciiDigits(raw)
  // a space taken out with backspace takes the digit before it with it
  if (ie.inputType === 'deleteContentBackward' && digits === lastDigits && before > 0) {
    digits = digits.slice(0, before - 1) + digits.slice(before)
    before--
  }
  const shownText = /^\s*\+/.test(raw) ? '+' + groupTyped(dial.value, region.value, digits).trim() : groupTyped(dial.value, region.value, digits)
  text.value = shownText
  el.value = shownText
  // the caret after as many digits as before it
  let pos = 0, n = 0
  while (pos < shownText.length && n < before) { if (/\d/.test(shownText[pos])) n++; pos++ }
  el.setSelectionRange(pos, pos)
  after()
}

// After a change: a box that showed a problem is checked as it is typed.
function after() {
  send()
  if (!shown.value) return
  const wasBad = !!(shown.value.error || shown.value.warn)
  // a box that was right says nothing while it is typed in again: what it
  // said was about the number as it was left (review 21f1e0c F12-6)
  if (!wasBad) { shown.value = null; good.value = ''; clearTimeout(goodTimer); return }
  const r = result.value
  shown.value = r
  if (wasBad && r && !r.error && !r.warn) {
    good.value = phoneOkText(r)
    clearTimeout(goodTimer)
    goodTimer = window.setTimeout(() => { good.value = ''; if (shown.value === r) shown.value = null }, 2000)
  } else good.value = ''
}

function pickDial(d: string) { dial.value = d; region.value = regionFor(d); took.value = ''; refresh() }
function pickCountry(cc: string) { region.value = cc; refresh() }
function refresh() {
  if (!text.value) { send(); return }
  const d = asciiDigits(text.value)
  if (plainDigits(text.value)) text.value = groupTyped(dial.value, region.value, d)
  send()
  if (shown.value) shown.value = result.value
}

// Leaving the box: tidy the number and say what there is to say.
function onBlur() {
  emit('blur')
  if (!text.value.trim()) { shown.value = props.required && shown.value ? result.value ?? { error: 'EMPTY' } : null; send(); return }
  // what was typed is what the grey lines speak of (the 0 taken out, the digits changed)
  const r = result.value
  if (r?.e164 && !r.error) {
    const sp = splitE164(r.e164)
    if (sp) {
      const changed = sp.dial !== dial.value
      dial.value = sp.dial; region.value = regionFor(sp.dial, r.country)
      if (changed && region.value) took.value = tookText(region.value, sp.dial)
      if (plainDigits(text.value) || r.ext) text.value = withExt(groupDigits(sp.dial, sp.national), r.ext)
    }
  }
  send()
  shown.value = r
  good.value = ''
}

// The button on "this looks like a Chinese number": move it there.
function applyFix(f: NonNullable<PhoneLine['fix']>) {
  const sp = splitE164(f.e164)
  if (!sp) return
  dial.value = sp.dial; region.value = f.country
  text.value = groupDigits(sp.dial, sp.national)
  took.value = ''
  send()
  shown.value = result.value
  void nextTick(() => box.value?.focus())
}

const lines = computed<PhoneLine[]>(() => {
  const out = phoneLines(shown.value, props.use, region.value)
  if (took.value && !out.some(l => l.tone === 'bad')) out.push({ tone: 'fix', text: took.value })
  return out
})
const state = computed(() => good.value ? 'good' : lines.value.some(l => l.tone === 'bad') ? 'bad' : lines.value.some(l => l.tone === 'warn') ? 'warn' : '')
const hint = computed(() => props.placeholder ?? samplePhone(region.value))

// check: for the form, before it sends. Shows the line; false when red. The
// form is given the number as it is kept first: one loaded in an older
// writing ("09668029171") and never touched is otherwise sent as it was
// (review 21f1e0c F12-7). stay: the page is not moved to the box, for a form
// that goes to another field first (F12-17).
function check(stay = false): boolean {
  if (text.value.trim()) send()
  const r = text.value.trim() ? result.value : props.required ? { error: 'EMPTY' as const } : null
  shown.value = r
  good.value = ''
  if (r?.error && !stay) void nextTick(() => { box.value?.scrollIntoView({ block: 'center', behavior: 'smooth' }); box.value?.focus() })
  return !r?.error
}
// showError: a number the server refused, with the words for its code.
function showError(code: string, details?: { need?: number; country?: string; suggest?: string; suggest_country?: string }) {
  shown.value = { error: code.replace(/^PHONE_/, '') as PhoneResult['error'], need: details?.need, country: details?.country || region.value,
    suggest: details?.suggest, suggest_country: details?.suggest_country, dial: dial.value }
  good.value = ''
}
function focus() { box.value?.focus() }
defineExpose({ check, showError, focus, result })
</script>

<template>
  <div class="pi" :class="state">
    <div class="pi-row">
      <DialPicker :model-value="dial" :country="region" :first="first || country" :label="dialLabel" :testid="dialTestid || (testid ? testid + '-dial' : undefined)"
        :disabled="disabled" @update:model-value="pickDial" @pick="pickCountry" />
      <input ref="box" :value="text" type="tel" inputmode="tel" autocomplete="tel-national" maxlength="32" :placeholder="hint" :aria-label="label" v-bind="inputAttrs"
        :aria-invalid="state === 'bad'" :disabled="disabled" :autofocus="autofocus" :data-testid="testid" :data-e164="value(result)"
        @input="onInput" @blur="onBlur" @keydown.enter="emit('enter')" />
      <slot name="end" />
    </div>
    <div class="pi-msgs" aria-live="polite">
      <div v-if="good" class="pi-msg good" :data-testid="testid ? testid + '-ok' : undefined">✓ {{ good }}</div>
      <template v-else>
        <div v-for="(l, i) in lines" :key="i" class="pi-msg" :class="l.tone" :data-testid="testid ? testid + '-' + l.tone : undefined">
          <span>{{ l.text }}</span>
          <button v-if="l.fix" type="button" class="pi-fix" :data-testid="testid ? testid + '-fix' : undefined" @click="applyFix(l.fix)">{{ l.fix.label }}</button>
        </div>
      </template>
    </div>
  </div>
</template>

<style scoped>
.pi { min-width: 0; }
.pi-row { display: flex; align-items: center; gap: 8px; min-height: 44px; border: 1px solid #cfd4da; border-radius: 10px; background: #fff; padding: 0 8px 0 6px; box-sizing: border-box; }
.pi-row:focus-within { border-color: var(--brand); }
.pi.bad .pi-row { border-color: #b42318; background: #fffafa; }
.pi.warn .pi-row { border-color: #efc66a; }
.pi.good .pi-row { border-color: #9ccbb0; }
.pi-row input { flex: 1; min-width: 0; border: 0; outline: none; background: transparent; font: inherit; font-size: 16px; letter-spacing: .02em; height: 40px; padding: 0; color: inherit; }
.pi-msgs:empty { display: none; }
.pi-msg { font-size: 12.5px; line-height: 1.45; margin-top: 6px; display: flex; flex-wrap: wrap; align-items: center; gap: 4px 8px; }
.pi-msg.bad { color: #b42318; }
.pi-msg.warn { color: #9a5b00; }
.pi-msg.fix { color: var(--muted, #7b6657); }
.pi-msg.good { color: #2f7d4f; font-weight: 600; }
.pi-fix { border: 1px solid currentColor; color: inherit; background: #fff; border-radius: 14px; padding: 2px 11px; font: inherit; font-weight: 700; font-size: 12.5px; cursor: pointer; }
</style>
