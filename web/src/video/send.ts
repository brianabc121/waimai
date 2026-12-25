// The post's long video (docs/PLAZA_VIDEO_DESIGN.md §6): one at a time, and
// it belongs to the site rather than to the page it was picked on. How it is
// made and sent is sender.ts, which a chat's videos use too (chatSend.ts).
import { watch } from 'vue'
import { get } from '../api'
import { askedSecs, awake, leaving, mediaOf, net, newSender, onCellular, onItsWay as goingOn, outOf, PERSON, toGo, toSend, watchJob, working as busy, type Job } from './sender'
import { videoMoved, videoOn } from './shown'
import { ofWho, onSignedOut } from '../signedOut'
import { isWifi } from './rules'
import type { Room } from './plan'

export type { Candidate, Cover, Job, Step } from './sender'
export { askedSecs, mediaOf, onCellular, outOf, PERSON, toGo, toSend }

export const plaza = newSender()
export const job: Job = plaza.job
export const { pick, oncemore, cutTo, sendRaw, takeOver, pause, holdForWifi, drop, clear, adopt, again, strip, fileUrl, frameAt, coverAt, coverOf, coverAgain } = plaza
export const working = () => busy(job)
export const onItsWay = () => goingOn(job)

export const roomOf = (base: string, plaza = 0) => get<Room>(`${base}/videos${plaza ? `?plaza_id=${plaza}` : ''}`)

// signed out: it does not stay for whoever signs in next
onSignedOut(who => { if (job.step && ofWho(job.base) === who) clear() })

// ---- while it goes on: the screen stays on, and leaving asks first ----
if (typeof window !== 'undefined') {
  watchJob(job)
  watch(() => !!job.step, on => { videoOn.value = on })
  watch(() => job.used ? `${job.step} ${job.way?.state ?? ''}` : '', now => { if (now) videoMoved.value++ })
  watch(() => [job.step, job.paused], () => { void awake(); leaving() })
  document.addEventListener('visibilitychange', () => { void awake() })
  net()?.addEventListener?.('change', () => { if (job.hold && isWifi(net()?.type)) holdForWifi(false) })
}
