// What the number box says under a number (docs/PHONE_CHECK_DESIGN.md §7):
// red stops the form, yellow asks to look again but saves, grey says what was
// tidied, green says a number that was wrong is right now. The same words for
// a number the server refused (PHONE_TOO_SHORT …, with details).
import { countryName } from './dial'
import { extend, intlTag, t } from './i18n'
import { samplePhone, splitE164, trunkPrefix } from './phone'
import type { PhoneResult, PhoneUse } from './phone'

extend({
  'pn.empty.sms': ['请填写手机号', 'Enter a mobile number'],
  'pn.empty': ['请填写电话号码', 'Enter a phone number'],
  'pn.short': ['号码少了 {n} 位，{country}的号码例如 {sample}', 'The number is {n, plural, one {# digit} other {# digits}} short. A {country} number looks like {sample}'],
  'pn.short0': ['号码位数不够，{country}的号码例如 {sample}', 'The number is too short. A {country} number looks like {sample}'],
  'pn.long': ['号码多了 {n} 位，看看是不是多打了', 'The number has {n, plural, one {# digit} other {# digits}} too many. Check for an extra digit'],
  'pn.long0': ['号码太长了，看看是不是多打了', 'The number is too long. Check for extra digits'],
  'pn.badlen': ['号码位数不对，{country}的号码例如 {sample}', 'The number has the wrong number of digits. A {country} number looks like {sample}'],
  'pn.notnum': ['号码里只能有数字（空格、横线、括号可以留着）', 'Use digits only (spaces, dashes and brackets are fine)'],
  'pn.nocountry': ['没有这个国家或地区的区号，请点左边重新选', 'No country has this code. Pick one on the left'],
  'pn.notmobile': ['这是座机号码，收不到验证码短信，请换一个手机号', 'This is a landline and cannot receive a text. Use a mobile number'],
  // not a landline (an internet number, a pager, a free number)
  'pn.notmobile2': ['这个号码收不到验证码短信，请换一个手机号', 'This number cannot receive a text. Use a mobile number'],
  'pn.range': ['{country}好像没有 {prefix} 开头的号码，请再看一眼。没错的话可以直接保存', 'No {country} numbers seem to start with {prefix}. Please check it; if it is right, you can save it'],
  'pn.other': ['这像是{country}的手机号', 'This looks like a {country} mobile number'],
  'pn.other_btn': ['改成 +{dial}', 'Change to +{dial}'],
  'pn.landline': ['这是座机号码，骑手没法发短信或 WhatsApp', 'This is a landline: riders cannot text or WhatsApp it'],
  'pn.landline_wa': ['这是座机号码，请确认它开了 WhatsApp', 'This is a landline. Make sure it has WhatsApp'],
  'pn.fix.trunk': ['+{dial} 后面不用写 0，已去掉', 'No 0 is needed after +{dial}: removed'],
  'pn.fix.double': ['区号写了两遍，已去掉一个', 'The country code was written twice: one removed'],
  'pn.fix.intl': ['00 开头已改成 +', '00 at the start was changed to +'],
  'pn.fix.digits': ['已换成普通数字', 'Changed to plain digits'],
  'pn.took': ['已认出{country}号码，区号改成 +{dial}', 'A {country} number: the code is now +{dial}'],
  'pn.ok.mobile': ['{country}手机号', '{country} mobile number'],
  'pn.ok.landline': ['{country}座机号码', '{country} landline'],
  'pn.ok': ['{country}号码', '{country} number'],
})

export type PhoneTone = 'bad' | 'warn' | 'fix' | 'good'
export interface PhoneLine {
  tone: PhoneTone
  text: string
  // the button that moves the number to the country it looks like
  fix?: { e164: string; dial: string; country: string; label: string }
}

const name = (cc?: string) => cc ? countryName(cc, intlTag()) : ''

// prefix: how a number of the country starts, as written at home ("0901").
function prefixOf(r: PhoneResult): string {
  const sp = r.e164 ? splitE164(r.e164) : null
  if (!sp) return ''
  const p = r.country ? trunkPrefix(r.country) : ''
  const n = sp.national
  return p && !n.startsWith(p) ? p + n.slice(0, 3) : n.slice(0, 4)
}

// phoneLines: the lines under a number for the result of checkPhone. region
// is the country the box is on, used when the result names none.
export function phoneLines(r: PhoneResult | null, use: PhoneUse, region = ''): PhoneLine[] {
  if (!r) return []
  const out: PhoneLine[] = []
  const cc = r.country || region
  const vars = { country: name(cc), sample: samplePhone(cc) || '—', n: r.need ?? 0, dial: r.dial ?? '' }
  switch (r.error) {
    case 'EMPTY': out.push({ tone: 'bad', text: t(use === 'sms' ? 'pn.empty.sms' : 'pn.empty') }); break
    case 'TOO_SHORT': out.push({ tone: 'bad', text: r.need ? t('pn.short', vars) : t('pn.short0', vars) }); break
    case 'TOO_LONG': out.push({ tone: 'bad', text: r.need ? t('pn.long', vars) : t('pn.long0', vars) }); break
    case 'BAD_LENGTH': out.push({ tone: 'bad', text: t('pn.badlen', vars) }); break
    case 'NOT_NUMBER': out.push({ tone: 'bad', text: t('pn.notnum') }); break
    case 'NO_COUNTRY': out.push({ tone: 'bad', text: t('pn.nocountry') }); break
    case 'NOT_MOBILE': out.push({ tone: 'bad', text: t(!r.kind || r.kind === 'landline' ? 'pn.notmobile' : 'pn.notmobile2') }); break
  }
  if (r.suggest && r.suggest_country) {
    const sp = splitE164(r.suggest)
    out.push({
      tone: r.error ? 'bad' : 'warn', text: t('pn.other', { country: name(r.suggest_country) }),
      fix: sp ? { e164: r.suggest, dial: sp.dial, country: r.suggest_country, label: t('pn.other_btn', { dial: sp.dial }) } : undefined,
    })
  } else if (r.warn === 'UNKNOWN_RANGE') out.push({ tone: 'warn', text: t('pn.range', { country: name(cc), prefix: prefixOf(r) }) })
  else if (r.warn === 'LANDLINE') out.push({ tone: 'warn', text: t(use === 'whatsapp' ? 'pn.landline_wa' : 'pn.landline') })
  if (!r.error) {
    for (const f of r.fixes ?? []) {
      const key = { TRUNK_ZERO: 'pn.fix.trunk', DOUBLE_CODE: 'pn.fix.double', INTL_PREFIX: 'pn.fix.intl', DIGITS: 'pn.fix.digits' }[f]
      if (key) out.push({ tone: 'fix', text: t(key, vars) })
    }
  }
  return out
}

// The words for a number that is right (the green tick).
export function phoneOkText(r: PhoneResult): string {
  const v = { country: name(r.country) }
  return r.kind === 'mobile' ? t('pn.ok.mobile', v) : r.kind === 'landline' ? t('pn.ok.landline', v) : t('pn.ok', v)
}

// The codes of a number the server refused for how it is written
// (PHONE_TOO_SHORT …); other PHONE_ codes (PHONE_REGISTERED …) say something else.
const CHECK_CODES = new Set(['EMPTY', 'NOT_NUMBER', 'NO_COUNTRY', 'TOO_SHORT', 'TOO_LONG', 'BAD_LENGTH', 'NOT_MOBILE'])
export const isPhoneCheck = (code?: string) => !!code && code.startsWith('PHONE_') && CHECK_CODES.has(code.slice(6))

// The words for a number the server refused: its code is PHONE_<reason> and
// its details say the country and how many digits (internal/app/phone.go).
// '' when the error is not about how a number is written.
export function phoneApiText(e: unknown, use: PhoneUse = 'contact', region = ''): string {
  const x = e as { code?: string; details?: { country?: string; need?: number; suggest?: string; suggest_country?: string } }
  if (!isPhoneCheck(x?.code)) return ''
  const r: PhoneResult = { error: (x.code ?? '').slice(6) as PhoneResult['error'], country: x.details?.country, need: x.details?.need,
    suggest: x.details?.suggest, suggest_country: x.details?.suggest_country }
  return phoneLines(r, use, region).map(l => l.text).join(' ')
}

// "已认出中国号码，区号改成 +86"
export const tookText = (country: string, dial: string) => t('pn.took', { country: name(country), dial })
