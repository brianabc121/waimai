// The picture of who wrote something: a brand's logo, a customer's picture
// when they have one. Apart from posts.ts, whose words the inbox and the
// groups' pictures do without (docs/IM_PERF_DESIGN.md LT14).
import type { PostFace } from './posts'

export const avatarOf = (f: PostFace) => f.kind === 'brand' ? f.logo ?? '' : f.avatar && f.handle ? `/api/v1/people/${f.handle}/avatar` : ''
