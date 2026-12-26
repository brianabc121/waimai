// What the person has not done yet, as the pages already count it, for the
// hippo's first kind of tip (docs/HELPER_DESIGN.md ZS42 ①): the opening
// guide's steps left, the staff requests waiting for them, today's checklist
// tasks left. StaffLayout.vue keeps them; web/src/help/tips.ts reads them.
import { reactive } from 'vue'

export const todo = reactive({ guide: 0, requests: 0, checklists: 0 })
