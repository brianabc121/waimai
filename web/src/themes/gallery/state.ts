// What the page and its blocks share: the words searched for, from the
// cover's search button or the shelf's own.
import { reactive } from 'vue'

export const shelf = reactive({ q: '', searching: false })
