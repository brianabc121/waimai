// Reading the kitchen screen's alerts out loud with the browser's own voice
// (docs/KITCHEN_SCREEN_DESIGN.md KS22, Q9): off at first; once the screen is
// touched (browsers ask for that) each line goes to the device's voice of the
// screen's language, one after the other.
import { pickVoice, VOICE_LANG } from '../../kitchenScreen'

const synth = (): SpeechSynthesis | null => (typeof window !== 'undefined' && 'speechSynthesis' in window ? window.speechSynthesis : null)
export const canSpeak = () => !!synth() && typeof SpeechSynthesisUtterance !== 'undefined'

export function say(text: string, lang: string) {
  const s = synth()
  if (!s || !text || typeof SpeechSynthesisUtterance === 'undefined') return
  const u = new SpeechSynthesisUtterance(text)
  u.lang = VOICE_LANG[lang] ?? lang
  const v = pickVoice(s.getVoices(), lang)
  if (v) u.voice = v
  u.rate = 0.95
  s.speak(u)
}

// unlockVoice: the first touch of the screen lets it speak later
export function unlockVoice() {
  const s = synth()
  if (!s || typeof SpeechSynthesisUtterance === 'undefined') return
  const u = new SpeechSynthesisUtterance('')
  u.volume = 0
  s.speak(u)
}
