import { reactive } from 'vue'
import type { FeeLock } from './feeBar'

// A write the server refused because the merchant can only look for what it
// owes the platform (402 FEE_LOCKED, docs/PLATFORM_FEE_DESIGN.md §4.9):
// api.ts notes it here, and one dialog beside the pages says so
// (views/FeeLockDialog.vue), whichever page the write came from.
export const feeRefused = reactive<{ lock: Partial<FeeLock> | null }>({ lock: null })
