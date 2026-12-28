// What a chat's video says (docs/CHAT_VIDEO_DESIGN.md §6, §7): the page it
// is looked at on before it goes, its bubble on its way, the one received,
// and the pill. The rest is the post's video's words (strings.ts).
import { extend, has, t } from '../i18n'
import { videoError } from './strings'

extend({
  'cv.title': ['发送视频', 'Send a video'],
  'cv.info': ['{p} · {secs} · 原片 {size}', '{p} · {secs} · file {size}'],
  'cv.out': ['发出去约 {size}，大约 {time}', 'Goes out as about {size}, in about {time}'],
  'cv.cell': ['用的是手机流量', 'You are on mobile data'],
  'cv.trim': ['剪两头', 'Trim'],
  'cv.cut_to': ['选了 {secs}', '{secs} chosen'],
  'cv.must_cut': ['这个视频 {all}，最长能发 {most}，先选一段。', 'This video is {all}; up to {most} can be sent. Choose a part first.'],
  'cv.plain': ['现在最长能发 1 分钟的视频。', 'Videos of up to a minute for now.'],
  'cv.send': ['发送', 'Send'],
  'cv.cancel': ['取消', 'Cancel'],
  'cv.ahead': ['发送以后排队，前面还有 {n} 条', 'Once sent, it waits: {n} before it'],
  'cv.full': ['已经有 {n} 条视频在排队，等前面的发完再选。', '{n} videos are waiting already. Pick the next once they are sent.'],
  'cv.off': ['这里暂时不能发视频。', 'Videos cannot be sent here for now.'],
  'cv.busy': ['还有一条视频没传完，一次只能传一条。', 'Another video is not all sent yet, and one goes at a time.'],
  // the bubble on its way
  'cv.s.look': ['正在读视频…', 'Reading the video…'],
  'cv.s.try': ['正在准备…', 'Getting it ready…'],
  'cv.s.wait': ['排队中，前面还有 {n} 条', 'Waiting: {n} before it'],
  'cv.s.run': ['压缩中 · 上传中 {p}%', 'Making it smaller · {p}% sent'],
  'cv.s.raw': ['上传中 {p}%', 'Sending · {p}%'],
  'cv.s.paused': ['已暂停 · {p}%', 'Paused · {p}%'],
  'cv.s.off': ['网络断了，连上自己接着传', 'No connection: it goes on by itself'],
  'cv.s.sent': ['传完了，正在发出…', 'All sent, going into the chat…'],
  'cv.s.left': ['还没传完：已传 {a}，共 {b}', 'Not all sent: {a} of {b}'],
  'cv.s.failed': ['视频没发出去', 'The video was not sent'],
  'cv.kept': ['传好的保留到 {at}', 'What was sent is kept until {at}'],
  'cv.raw_go': ['传原片', 'Send the file'],
  'cv.stop': ['不发了', 'Do not send'],
  'cv.stop_ask': ['不发这条视频了吗？传了的也会删掉。', 'Not send this video? What was sent is removed too.'],
  'cv.put_away': ['收起', 'Dismiss'],
  'cv.e.refused': ['会话已经关了，视频没发出去。', 'The chat is closed, so the video was not sent.'],
  'cv.e.DEAL_BLOCKED': ['对方不再接收这里的消息，视频没发出去。', 'They no longer take messages here, so the video was not sent.'],
  'cv.e.NOT_MEMBER': ['你已经不在这个群里，视频没发出去。', 'You are no longer in this group, so the video was not sent.'],
  'cv.e.GROUP_CANT_SPEAK': ['你现在不能在这个群里说话，视频没发出去。', 'You cannot speak in this group now, so the video was not sent.'],
  'cv.e.GROUP_GONE': ['这个群已经解散了，视频没发出去。', 'This group was closed, so the video was not sent.'],
  'cv.e.DM_WAIT': ['对方回复以前不能再发了，视频没发出去。', 'Nothing more can be sent until they answer, so the video was not sent.'],
  'cv.e.DAILY_LIMIT': ['今天在这里发的已经满了，视频没发出去，明天再发。', 'That is all you can send here today, so the video was not sent. Try again tomorrow.'],
  'cv.e.CHAT_TOO_FAST': ['这个聊天这一小时发的视频太多了，过一会儿再发。', 'Too many videos in this chat this hour. Wait a while.'],
  'cv.e.CHAT_VIDEO_SENT': ['这条视频已经发进聊天了，没有取消成。要收回就在聊天里撤回。', 'This video is in the chat already, so it was not cancelled. Recall it there to take it back.'],
  'cv.e.VIDEO_BIG': ['原片太大，不能直接传，最大 {size}。', 'The file is too large to be sent as it is: {size} at most.'],
  // the one received
  'cv.cell_ask': ['这条约 {size}，用的是手机流量，要播放吗？', 'This one is about {size}, and you are on mobile data. Play it?'],
  'cv.cell_today': ['今天不再问', 'Do not ask again today'],
  'cv.save': ['保存', 'Save'],
  'cv.save_bad': ['没存下来，检查一下网络再试。', 'Not saved. Check your connection and try again.'],
  'cv.gone': ['视频已过期', 'Video expired'],
  'cv.close': ['关闭', 'Close'],
  // covered: sent by someone the reader never wrote to (§11)
  'cv.b.title': ['对方发来一个视频（{len}）', 'A video from them ({len})'],
  'cv.b.why': ['你们还没聊过，所以先挡住了', 'You have not talked yet, so it is covered'],
  'cv.b.show': ['点了才显示', 'Tap to show'],
  // the pill at the bottom of other pages
  'cv.p.to': ['给 {name} 发视频', 'Sending a video to {name}'],
  'cv.p.failed': ['给 {name} 的视频没发出去', 'The video to {name} was not sent'],
})

// chatVideoError says why a chat's video did not go, in the chat's words
// where it has some.
export function chatVideoError(code: string, d?: any): string {
  if (code === 'CHAT_VIDEO_OFF') return t('cv.off')
  // what the conversation said no with, where it has words of its own
  if (code === 'WAY_refused') return d?.why && has('cv.e.' + d.why) ? t('cv.e.' + d.why) : t('cv.e.refused')
  if (code === 'VIDEO_BIG') return t('cv.e.VIDEO_BIG', { size: d?.mb ? d.mb + ' MB' : (d?.gb ?? 4) + ' GB' })
  if (has('cv.e.' + code)) return t('cv.e.' + code)
  if (has('rc.err_' + code) && code.startsWith('RIDER')) return t('rc.err_' + code)
  return videoError(code, d)
}
