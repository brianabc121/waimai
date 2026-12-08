// Texts of the order desk's addresses (docs/MANUAL_ADDRESS_DESIGN.md), [zh, en].
import { extend } from '../../i18n'

extend({
  'mad.find_map': ['在地图上找', 'Find on the map'],
  'mad.new_title': ['新地址，先定位置', 'New address: place it first'],
  'mad.paste_hint': ['顾客发了定位或谷歌地图链接？粘贴到地址框就行', 'Did the customer send a location or a Google Maps link? Paste it into the address box'],
  'mad.use_chat': ['用聊天里的定位（{n} 分钟前）', 'Use the location from the chat ({n} min ago)'],
  'mad.not_these': ['都不对？', 'None of these?'],
  'mad.here': ['就是这里', 'Here'],
  'mad.back_items': ['返回商品（Esc）', 'Back to items (Esc)'],
  'mad.move_off': ['先把图钉拖到顾客的位置', 'Drag the pin to where the customer is'],
  'mad.from_store': ['距店 {d}', '{d} from the store'],
  'mad.out_fee': ['不在配送区，要手动定配送费', 'Outside the delivery areas: set the delivery fee by hand'],
  'mad.out': ['不在配送区', 'Outside the delivery areas'],
  'mad.far': ['离店 {d}，是不是选错了城市？', '{d} from the store: is it the right town?'],
  'mad.uses': ['送过 {n} 次', 'Delivered {n}×'],
  'mad.pin.rider': ['骑手确认', 'Confirmed by the rider'],
  'mad.pin.sent': ['顾客发的定位', 'Sent by the customer'],
  'mad.pin.google': ['谷歌找到的，请核对', 'Found by Google, check it'],
  'mad.pin.staff': ['店员选的，请核对', 'Placed by staff, check it'],
  'mad.pin.compound': ['小区位置，楼栋待送达后记下', 'The compound’s location; the building’s is kept once delivered'],
  // a building of a compound placed at its compound (docs/ADDRESS_UNIT_DESIGN.md §20)
  'mad.pinned_compound': ['已定位到小区，{b}的位置送到后记下', 'Placed at the compound; where {b} is will be kept once delivered'],
  'mad.got': ['认出了：{s}', 'Read: {s}'], 'mad.sep': ['、', ', '],
  'mad.got.link': ['地图链接（已定位）', 'map link (placed)'],
  'mad.got.plus': ['Plus Code（已定位）', 'Plus Code (placed)'],
  'mad.got.point': ['坐标（已定位）', 'coordinates (placed)'],
  'mad.got.phone': ['电话', 'phone'], 'mad.got.name': ['称呼', 'name'], 'mad.got.unit': ['门牌号', 'unit'],
  // the unit typed in the address (docs/ADDRESS_UNIT_DESIGN.md)
  'mad.unit_got': ['已识别', 'Filled in'], 'mad.unit_mark': ['门牌，点一下取消', 'Unit number. Click to undo'],
  'mad.link_no_point': ['链接里没有坐标，请在下面的推荐里选', 'The link has no point: choose from the list below'],
  // the message pasted, read by the server (docs/ADDRESS_PASTE_DESIGN.md §7)
  'mad.reading': ['正在识别…', 'Reading…'], 'mad.paste_failed': ['识别失败，请重新粘贴', 'Could not read it. Paste it again.'],
  'mad.model_done': ['AI 帮忙看过了，已更新：请核对姓名和地址', 'AI had a look and updated the boxes: check the name and address'],
  'mad.paste_often': ['粘贴识别太频繁了，请稍等一下', 'Too many pastes in a row. Wait a moment.'],
  'mad.alt': ['备用电话', 'Other number:'], 'mad.got.saved': ['会员存过的地址', 'the member’s saved address'],
  'mad.member_saved': ['会员 {no} 存过这个地址', 'Member {no} saved this address'],
  // the rider's drop (§11)
  'mad.drop': ['上次骑手送到的地方离图钉 {d}', 'Last time the rider handed it over {d} from the pin'],
  'mad.use_drop': ['改用送达点', 'Use that spot'],
})
