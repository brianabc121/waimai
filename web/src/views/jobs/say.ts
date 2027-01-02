// What a page of the jobs says for a moment at its foot ("已收藏").
import { ref } from 'vue'

export function useSay() {
  const note = ref('')
  let timer = 0
  const say = (words: string) => {
    note.value = words
    window.clearTimeout(timer)
    timer = window.setTimeout(() => { note.value = '' }, 2600)
  }
  return { note, say }
}
