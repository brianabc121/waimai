// A code is texted to a number again a minute after the last one: how long is
// left, by the number it went to (another number may have one at once).
import { onBeforeUnmount, reactive, ref } from 'vue'

const AGAIN_MS = 60_000

export function useCodeWait() {
  const until = reactive<Record<string, number>>({})
  const now = ref(Date.now())
  let timer = 0
  function sent(to: string | number) {
    now.value = Date.now()
    until[to] = now.value + AGAIN_MS
    clearInterval(timer)
    timer = window.setInterval(() => {
      now.value = Date.now()
      if (!Object.values(until).some(x => x > now.value)) clearInterval(timer)
    }, 1000)
  }
  // the seconds left before another goes to it; 0: at once
  const left = (to: string | number) => Math.max(0, Math.ceil(((until[to] ?? 0) - now.value) / 1000))
  onBeforeUnmount(() => clearInterval(timer))
  return { sent, left }
}
