// The name of "我的闲置" in the lists of "me" (docs/SECONDHAND_JOBS_DESIGN.md
// §5.3), apart from market.ts so that every page of "me" does not load it.
import { extend } from '../../i18n'

extend({ 'me.listings': ['我的闲置', 'My listings'] })
