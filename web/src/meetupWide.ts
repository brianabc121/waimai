// widerThan says who may see a meetup changed now: as many as saw it, or more
// (HZ12; the server refuses fewer: MEETUP_NARROWER, review d70f746 B47a-10).
// A file of its own so that the unit tests load it without the texts.
export type Audience = 'groups' | 'link' | 'public'
const WIDTH: Record<Audience, number> = { groups: 0, link: 1, public: 2 }
export const widerThan = (was: Audience | '', now: Audience) => !was || WIDTH[now] >= WIDTH[was]
