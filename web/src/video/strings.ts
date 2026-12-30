// What a long video's card, its dialogs, its player and the pill say
// (docs/PLAZA_VIDEO_DESIGN.md §6, §9).
import { extend, intlTag, t } from '../i18n'
import { ApiError } from '../api'
import { plazaError } from '../plaza'
import type { Way, Why } from './plan'

extend({
 
  'vdo.any': ['原片多大都能选，会先在这台设备上统一格式再上传，拍摄位置自动去掉。', 'Pick a file of any size: it is made to one format on this device before it is sent, and where it was filmed is left out.'],
  'vdo.own': ['只发自己拍的。电影、电视剧、直播录像和别人的视频会被删掉。', 'Post only what you filmed yourself. Films, series, recorded streams and other people\'s videos are taken down.'],
  'vdo.short_only': ['现在只能发 {n} 秒以内的视频。平台配好文件存放位置后，最长能发 30 分钟。', 'Only videos of up to {n} seconds for now. Once the platform has set up its file storage, they may be up to 30 minutes.'],
  'vdo.off': ['平台暂停了发视频，过一会儿再来。', 'The platform takes no videos for now. Try again later.'],
  // why somebody sends none now
  'vdo.no.limited': ['你的账号现在受限，发不了视频，文字和照片照常能发。之后没有违规，过一段时间自动恢复。', 'Your account is limited and cannot post videos for now. Words and pictures still work, and videos come back by themselves after some time without breaking the rules.'],
  'vdo.no.copied': ['你有视频因为不是自己拍的被删掉过，{day} 之前不能发视频。文字和照片照常能发。', 'Videos of yours were taken down because you did not film them. You can post videos again after {day}; words and pictures still work.'],
  'vdo.no.country': ['这个国家的广场暂时不收视频，文字和照片照常能发。', 'The plaza of this country takes no videos for now. Words and pictures still work.'],
  // some are looked at before they go out
  'vdo.first': ['前 {n} 条视频平台看过才公开，一般当天看完。', 'Your first {n} videos are looked at by the platform before they go out, mostly the same day.'],
  'vdo.unseen': ['视频平台看过才公开，一般当天看完。', 'The platform looks at your video before it goes out, mostly the same day.'],
  'vdo.long': ['这条超过 {n} 分钟，平台看过才公开，一般当天看完。', 'It is longer than {n} minutes, so the platform looks at it before it goes out, mostly the same day.'],
  'vdo.other': ['上一条视频还在传（{p}%），传完再加下一条。', 'Your last video is still being sent ({p}%). Add the next one when it is done.'],
  'vdo.s.look': ['正在看这个视频…', 'Reading the video…'],
  'vdo.s.cut': ['先选一段', 'Choose a part first'],
  'vdo.s.try': ['正在试这台设备处理得多快…', 'Trying how fast this device is…'],
  'vdo.s.ask': ['要传原片', 'The file itself has to be sent'],
  'vdo.s.busy': ['还有一条视频没传完', 'Another video is still on its way'],
  'vdo.s.run': ['正在处理并上传', 'Making and sending it'],
  'vdo.s.raw': ['正在上传', 'Sending it'],
  'vdo.s.paused': ['已暂停', 'Paused'],
  'vdo.s.hold': ['等连上 Wi-Fi 再传', 'Waiting for Wi-Fi'],
  'vdo.s.off': ['网络断了，等连上', 'No connection, waiting for it'],
  'vdo.s.left': ['上次还没传完', 'Not all sent last time'],
  'vdo.s.sent': ['传完了，服务器在接起来', 'All sent, the server is joining it'],
  'vdo.s.rendering': ['传完了，服务器在统一格式', 'All sent, the server is converting it'],
  'vdo.s.checking': ['传完了，正在检查画面', 'All sent, being checked'],
  'vdo.s.ready': ['视频好了', 'The video is ready'],
  'vdo.s.failed': ['视频没有成功', 'The video did not work'],
  'vdo.cut_why': ['这个视频 {all}，一条最长 {most}，要选一段。', 'This video is {all}; one post takes up to {most}. Choose a part.'],
  'vdo.cut_day': ['这个视频 {all}，今天还能发 {most}，要选一段。', 'This video is {all}; {most} are left for today. Choose a part.'],
  'vdo.ask': ['这台设备处理不了这个视频，要传原片 {size}，大约 {time}。建议连 Wi-Fi，或者换电脑发。', 'This device cannot make this video, so the file itself has to be sent: {size}, about {time}. Use Wi-Fi, or post it from a computer.'],
  'vdo.ask_go': ['传原片 {size}', 'Send the file, {size}'],
  'vdo.busy': ['“{name}”还没传完，一次只能传一条。要换成现在这条吗？', '"{name}" is not all sent, and only one goes at a time. Send this one instead?'],
  'vdo.busy_go': ['换成这一条', 'Send this one instead'],
  'vdo.never': ['算了', 'Never mind'],
  'vdo.what': ['{name} · 原片 {size} · 发出去约 {out}', '{name} · file {size} · goes out as about {out}'],
  'vdo.what_raw': ['{name} · {size}', '{name} · {size}'],
  'vdo.sent': ['已传 {a} / 约 {b}', '{a} of about {b} sent'],
  'vdo.togo': ['还要约 {time}', 'About {time} left'],
  'vdo.togo1': ['不到 1 分钟就好', 'Less than a minute left'],
  'vdo.off_note': ['连上以后自己接着传，不用管。写好的文字一直存着。', 'It goes on by itself once you are connected. What you wrote is kept.'],
  'vdo.go_on': ['可以换到别的页面接单，视频会接着传。别关掉浏览器，屏幕会保持亮着。', 'You can go to other pages and take orders, the video goes on. Do not close the browser; the screen stays on.'],
  'vdo.go_on_me': ['可以去看别的，视频会接着传。别关掉浏览器，屏幕会保持亮着。', 'You can look around, the video goes on. Do not close the browser; the screen stays on.'],
  'vdo.may_close': ['可以关掉页面了，好了自动发出去。', 'You may close the page now; it goes out by itself when ready.'],
  'vdo.first_post': ['现在就能按“发布”，传完自动发出去。', 'You can press "Publish" now: it goes out once the video is there.'],
  'vdo.ahead': ['前面还有 {n} 条在排队。', '{n} ahead of it in the queue.'],
  'vdo.held': ['视频要平台先看一下，看过就发出去。', 'The platform looks at the video first, then it goes out.'],
  'vdo.cell': ['现在用的是手机流量，约 {size}。', 'You are on mobile data: about {size}.'],
  'vdo.cell_wait': ['等连上 Wi-Fi 再传', 'Wait for Wi-Fi'],
  'vdo.cell_go': ['现在就传', 'Send it now'],
  'vdo.left': ['已传 {a}，还差 {b}。传好的保留到 {at}。', '{a} sent, {b} to go. What was sent is kept until {at}.'],
  'vdo.left_go': ['重新选这个视频，接着传', 'Pick this video again and go on'],
  'vdo.left_drop': ['不要了，删掉', 'Drop it'],
  'vdo.left_why': ['浏览器关掉以后不能自己再打开相册里的视频，所以要你再选一次。选同一个就从断的地方接着来，选错了会提醒。', 'A closed browser cannot open your video again by itself, so pick it once more. The same one goes on where it stopped; you are told if it is another.'],
  'vdo.wrong': ['不是同一个视频，请选“{name}”。', 'That is another video. Pick "{name}".'],
  'vdo.b.pause': ['暂停', 'Pause'],
  'vdo.b.go': ['继续', 'Go on'],
  'vdo.b.cut': ['选一段', 'Choose a part'],
  'vdo.b.cover': ['换封面', 'Change the cover'],
  'vdo.b.drop': ['删掉', 'Remove'],
  'vdo.b.again': ['换一个视频', 'Another video'],
  'vdo.b.test': ['试一下这台设备处理视频有多快', 'Try how fast this device makes a video'],
  'vdo.drop_ask': ['删掉这个视频吗？已经传的也会删掉。', 'Remove this video? What was sent is removed too.'],
  'vdo.cut_ask': ['换一段要重新处理和上传，继续吗？', 'Another part is made and sent anew. Go on?'],
  'vdo.t.min': ['{n} 分钟', '{n} min'],
  'vdo.t.less': ['不到 1 分钟', 'less than a minute'],
  'vdo.t.hour': ['{h} 小时 {m} 分', '{h} h {m} min'],
  // what went wrong
  'vdo.e.BAD': ['读不出这个视频，换一个试试。', 'This video cannot be read. Try another one.'],
  'vdo.e.VIDEO_SHORT': ['视频太短，至少 1 秒。', 'The video is too short: at least 1 second.'],
  'vdo.e.VIDEO_LONG': ['视频太长，最长 {mins} 分钟。', 'The video is too long: up to {mins} minutes.'],
  'vdo.e.CANNOT': ['这台设备处理不了这个视频，原片又太大，不能直接传。换电脑发，或者换一个视频。', 'This device cannot make this video, and the file is too large to be sent as it is. Use a computer, or another video.'],
  'vdo.e.day_count': ['今天已经发了 {limit} 条视频，明天再发。', '{limit} videos were posted today already. Go on tomorrow.'],
  'vdo.e.day_mins': ['今天的视频一共最多 {limit} 分钟，已经用完，明天再发。', 'A day takes {limit} minutes of video in all, and they are used up. Go on tomorrow.'],
  'vdo.e.day_bytes': ['今天传得太多了，明天再来。', 'Too much was sent today. Go on tomorrow.'],
  'vdo.e.VIDEO_STATE': ['这条视频已经取消或者过期了。', 'This video was cancelled or has expired.'],
  'vdo.e.VIDEO_NO_STORE': ['平台还没配好文件存放位置，暂时不能发长视频。', 'The platform has not set up its file storage: no long videos for now.'],
  'vdo.e.COMMUNITY_GATE': ['第一次发要先确认年龄和社区规则，确认完接着传。', 'The first time, confirm your age and the community rules; the video goes on after that.'],
  'vdo.e.STAYS': ['已经发出去的视频不能换，可以删掉重新发。', 'The video of a post that is out cannot be changed. Delete the post and write a new one.'],
  'vdo.e.WAY_bad': ['服务器读不出这个视频，换一个试试。', 'The server cannot read this video. Try another one.'],
  'vdo.e.WAY_expired': ['24 小时没有传完，已经清掉了，重新选一次。', 'Not all sent within 24 hours, so it was removed. Pick it again.'],
  'vdo.e.WAY_cancelled': ['这条视频已经取消了。', 'This video was cancelled.'],
  'vdo.e.WAY_server': ['服务器处理时出了错，平台会看到。你也可以重新传一次。', 'The server had trouble with it, and the platform is told. You can also send it again.'],
  'vdo.e.TAKEN_DOWN': ['带这个视频的动态被平台下架过，不能再发这个视频；申诉通过以后可以', 'The platform took down a post with this video, so it is not posted again unless your appeal is accepted'],
  'vdo.e.OTHER': ['出了点问题，再试一次。', 'Something went wrong. Try again.'],
  // choosing a part
  'vdo.c.title': ['选一段', 'Choose a part'],
  'vdo.c.next': ['就用这一段', 'Use this part'],
  'vdo.c.cancel': ['取消', 'Cancel'],
  'vdo.c.picked': ['已选', 'Chosen'],
  'vdo.c.range': ['{a} 到 {b}', '{a} to {b}'],
  'vdo.c.hint': ['拖两头，或者按住中间整段挪。', 'Drag either end, or hold the middle to move it all.'],
  'vdo.c.from': ['开头', 'Start'],
  'vdo.c.to': ['结尾', 'End'],
  'vdo.c.file': ['原片', 'The file'],
  'vdo.c.out': ['发出去', 'Goes out as'],
  'vdo.c.out_v': ['{side}p · {fps} 帧 · 约 {size}', '{side}p · {fps} fps · about {size}'],
  'vdo.c.file_v': ['{w}×{h} · {fps} 帧 · {size}', '{w}×{h} · {fps} fps · {size}'],
  'vdo.c.play': ['播放', 'Play'],
  // the cover
  'vdo.k.title': ['选封面', 'Choose the cover'],
  'vdo.k.auto': ['自动挑了 {n} 张清楚的，点一张当封面。', '{n} clear ones were picked: tap one for the cover.'],
  'vdo.k.none': ['这个浏览器看不了视频里的画面，从相册选一张，或者用服务器自动截的。', 'This browser cannot draw the frames: pick a picture, or keep the one the server takes.'],
  'vdo.k.slide': ['从视频里挑一帧', 'Pick any frame'],
  'vdo.k.album': ['从相册选一张', 'Pick a picture'],
  'vdo.k.done': ['完成', 'Done'],
  'vdo.k.saving': ['封面上传中，传好才能发布…', 'Sending the cover. It can be posted once that is done…'],
  'vdo.k.bad': ['封面没传上去。再试一次，不然会用自动截的一帧。', 'The cover was not sent. Try again, or a frame is taken by itself.'],
  // the pill
  'vdo.p.run': ['视频上传中', 'Sending the video'],
  'vdo.p.out': ['视频好了，已经发出去', 'The video is ready and out'],
  'vdo.p.ready': ['视频好了，去发布', 'The video is ready: publish it'],
  'vdo.p.close': ['关掉', 'Dismiss'],
  // the player
  'vdo.y.play': ['播放', 'Play'],
  'vdo.y.pause': ['暂停', 'Pause'],
  'vdo.y.speed': ['播放速度', 'Speed'],
  'vdo.y.full': ['全屏', 'Full screen'],
  'vdo.y.mute': ['静音', 'Mute'],
  'vdo.y.sound': ['打开声音', 'Sound on'],
  'vdo.y.seek': ['拖动进度', 'Seek'],
  'vdo.y.from': ['从上次看到的 {at} 接着看', 'Going on from {at}, where you stopped'],
  'vdo.y.start': ['从头看', 'From the start'],
  // the comments flying over it (弹幕, docs/VIDEO_DANMAKU_DESIGN.md)
  'vdo.d': ['弹幕', 'Comments over the video'],
  'vdo.d.at': ['会在 {at} 飘过', 'Flies over at {at}'], 'vdo.d.only': ['只留在评论区', 'In the comments only'],
  'vdo.d.say': ['说点什么，会从这里飘过…', 'Say something, it flies over from here…'],
  // which file is watched
  'vdo.q': ['清晰度', 'Quality'],
  'vdo.q.auto': ['自动', 'Auto'],
  'vdo.q.now': ['现在 {p}', 'now {p}'],
  'vdo.q.full': ['高清 {p}', 'Sharp {p}'],
  'vdo.q.small': ['流畅 {p}', 'Light {p}'],
  'vdo.q.about': ['约 {size}', 'about {size}'],
  'vdo.q.down': ['网络慢，换成 {p} 接着放', 'Slow network: going on at {p}'],
  'vdo.jump': ['跳到 {at}', 'Go to {at}'],
  'vdo.y.bad': ['视频放不出来，检查一下网络再试。', 'The video cannot be played. Check your connection and try again.'],
  'vdo.y.again': ['再试一次', 'Try again'],
})

const CODES = ['COMMUNITY_GATE', 'BAD', 'VIDEO_SHORT', 'VIDEO_LONG', 'CANNOT', 'VIDEO_STATE', 'VIDEO_NO_STORE', 'WAY_bad', 'WAY_expired', 'WAY_cancelled', 'WAY_server']
// videoWhy says why somebody sends no videos now.
export function videoWhy(why: Why, until?: string | null): string {
  return t('vdo.no.' + (why === 'limited' || why === 'copied' ? why : 'country'), { day: until ? new Date(until).toLocaleDateString(intlTag()) : '' })
}
export function videoError(code: string, d?: any): string {
  if (code === 'VIDEO_WHY') return videoWhy(d?.why, d?.until)
  if (code === 'VIDEO_STAYS') return t('vdo.e.STAYS')
  if (code === 'VIDEO_FAILED') code = 'WAY_' + (d?.error || 'server')
  if (code === 'VIDEO_OFF') return t('vdo.off')
  if (code === 'VIDEO_TAKEN_DOWN') return t('vdo.e.TAKEN_DOWN')
  if (code === 'VIDEO_DAY') return t('vdo.e.day_' + (d?.what === 'count' || d?.what === 'mins' ? d.what : 'bytes'), { limit: d?.limit ?? 0 })
  if (code === 'VIDEO_NOT_FOUND') code = 'VIDEO_STATE'
  if (code === 'UPLOAD_LIMIT') return t('vdo.e.day_bytes')
  // what the server found once it read the file itself (review d70f746 F22-30)
  if (code === 'WAY_short') code = 'VIDEO_SHORT'
  if (code === 'WAY_long') code = 'VIDEO_LONG'
  if (CODES.includes(code)) return t('vdo.e.' + code, { mins: d?.mins ?? 30 })
  // what stops a customer's post stops their video too: a rule of the
  // community, of the city they write in
  return plazaError(new ApiError(0, code, '', d)) || t('vdo.e.OTHER')
}
// wayText is where the video of a post not out yet is, for the one who wrote it.
export function wayText(w: Way): string {
  if (w.state === 'failed') return videoError('WAY_' + w.error)
  if (w.state === 'uploading') return t('ps.way_sent', { a: w.got.length, b: w.parts })
  return t(w.state === 'joining' ? 'vdo.s.sent' : 'vdo.s.' + w.state) + (w.ahead ? ' · ' + t('vdo.ahead', { n: w.ahead }) : '')
}
export function timeText(secs: number): string {
  const m = Math.round(secs / 60)
  if (m < 1) return t('vdo.t.less')
  return m < 60 ? t('vdo.t.min', { n: m }) : t('vdo.t.hour', { h: Math.floor(m / 60), m: m % 60 })
}
