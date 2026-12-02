// The name of "我的求职" in the lists of "me" (docs/SECONDHAND_JOBS_DESIGN.md
// §5.3), apart from jobs.ts so that every page of "me" does not load it.
import { extend } from '../../i18n'

extend({ 'me.jobs': ['我的求职', 'My jobs'], 'me.hiring': ['我的招聘', 'My hiring'] })
