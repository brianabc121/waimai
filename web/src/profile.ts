// Tapping a picture (docs/PROFILE_MOMENTS_DESIGN.md §5, §6): a card of who
// it is first, with their last posts as small squares, then their page.
import type { OpsProfile } from './ops'
import { ApiError, get, put } from './api'
import { albumDayKind } from './albumDay'
import { intlTag, locale, t } from './i18n'
import { mallSpot } from './mall'
import { communityError, type CommunityMe, type FeedPost, type PostFace } from './posts'
import type { PersonDM } from './dm'
import type { PersonContact } from './people'
import type { PersonFollow, StoreFollow } from './follows'
import './views/profile/pfStrings'

// a post as a small square: its first picture, a video's still (▶), or the start of its words
export interface MomentThumb { id: number; t: 'image' | 'video' | 'text'; url?: string; text?: string }

// A customer's card: what their page shows anyone; opened in a group,
// whether they are in it and whether the reader does not see their messages there.
export interface PersonCard {
  handle: string; name: string; avatar: boolean; city?: string; bio?: string; cover?: string
  posts: number; thumbs: MomentThumb[]; hidden: boolean; visibility?: 'month'
  blocked?: boolean; mine?: boolean; member?: boolean; hidden_here?: boolean
  dm?: PersonDM // writing to them in private, as a group mate (dm.ts)
  contact?: PersonContact // on the reader's contacts, and the name given to them; none for oneself and the platform's accounts (people.ts)
  groups?: string[] // some groups the two are both in
  lv?: number // their level as others see it (docs/USER_LEVEL_DESIGN.md §9.4); none shows nothing
  follow?: PersonFollow // their followers, and how the reader stands to them (docs/FOLLOW_DESIGN.md GS51)
  ops?: OpsProfile // an account of the platform: said on its card whatever its label (docs/OPS_API_DESIGN.md YY13)
}
export interface StoreGroupEntry { code: string; name: string; members: number; mine?: number }
// A store's card: the brand, open or not, rating, how far, its last posts, its fans' group.
export interface StoreCard {
  store: PostFace; brand_id: number; open_now: boolean; rating: number; reviews: number; km?: number
  posts: number; thumbs: MomentThumb[]; group?: StoreGroupEntry | null
  follow?: StoreFollow // its followers, and whether the reader follows it (docs/FOLLOW_DESIGN.md GS51)
}

const lang = () => `lang=${encodeURIComponent(locale.value)}`
export const personCard = (handle: string, group = 0) =>
  get<PersonCard>(`/people/${encodeURIComponent(handle)}/card?${lang()}` + (group ? `&group=${group}` : ''))
export function storeCard(slug: string, brand = 0) {
  const spot = mallSpot(), at = spot ? `&lat=${spot.lat}&lng=${spot.lng}` : ''
  return get<StoreCard>(`/stores/${encodeURIComponent(slug)}/card?${lang()}` + (brand ? `&brand=${brand}` : '') + at)
}
// the cover (an address of a picture the customer uploaded, '' for none) and the line of their page
export const saveLook = (look: { bio?: string; cover?: string }) => put<CommunityMe>('/customer/community/look', look)

export function lookError(e: unknown): string {
  if (e instanceof ApiError && e.code === 'BIO_TOO_SOON') {
    const next = e.details?.next ? new Date(String(e.details.next)).toLocaleDateString(intlTag()) : ''
    return t('pf.e_bio_soon', { day: next })
  }
  // saved from two places at the same moment, several times over (review 21f1e0c B38-9)
  if (e instanceof ApiError && e.code === 'LOOK_CHANGED') return t('pf.e_changed')
  return communityError(e)
}

// ---- the timeline of a page: by day, the newest first (§6.1) ----
export interface AlbumDay { key: string; big: string; small: string; posts: FeedPost[] }

function dayKey(d: Date) { return `${d.getFullYear()}-${d.getMonth() + 1}-${d.getDate()}` }

// albumDays groups posts by the day they went out: "今天", "昨天", else the
// day's number big and the month small, as WeChat's album shows them.
export function albumDays(posts: FeedPost[], now = new Date()): AlbumDay[] {
  const out: AlbumDay[] = []
  for (const p of posts) {
    const d = new Date(p.at), k = dayKey(d)
    let day = out[out.length - 1]
    if (!day || day.key !== k) {
      const kind = albumDayKind(d, now)
      const big = kind === 'today' ? t('pf.today') : kind === 'yesterday' ? t('pf.yesterday') : String(d.getDate())
      const small = kind === 'date' ? d.toLocaleDateString(intlTag(), { month: 'short' })
        : kind === 'date-year' ? d.toLocaleDateString(intlTag(), { year: 'numeric', month: 'short' }) : ''
      day = { key: k, big, small, posts: [] }
      out.push(day)
    }
    day.posts.push(p)
  }
  return out
}
