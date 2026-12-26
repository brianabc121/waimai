// Pages search engines must keep out of: ordering, orders, sign-in, the back
// offices, anything with a token in its address. internal/app/seo.go and
// deploy/nginx.conf have the same list (tests/review_r12_b3.test.mjs compares
// the three).
const privatePage = /^\/(merchant|admin|kitchen|work|rider|login|signup|account|me|messages|orders|checkout|o|t|q|screen|ipad|chat|g|j|groups|ticket|go|group-orders)(\/|$)|^\/(mall\/)?s\/[^/]+\/checkout|^\/market\/(new|\d+\/edit)(\/|$)|^\/plaza\/(write|edit)(\/|$)|^\/events\/(new|[A-Za-z0-9]{8}\/(edit|manage))(\/|$)|^\/news\/preview\//
export const isPrivatePage = (path: string) => privatePage.test(path)
