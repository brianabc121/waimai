// HelperRoot, fetched by HelperStub the first time the helper is needed
// (docs/HELPER_DESIGN.md 18.1). A module of its own so that the list of
// HelperRoot's files, which the build puts beside each import() of it, is
// fetched with this one and not with the first screen.
export const loadRoot = () => import('./HelperRoot.vue')
