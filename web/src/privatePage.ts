// Pages search engines must keep out of: ordering, orders, sign-in, the back
// offices, anything with a token in its address. internal/app/seo.go and
// deploy/nginx.conf have the same list (tests/privatepage.test.mjs asks the
// three about the same addresses).
const privatePage = /^\/(merchant|admin|kitchen|work|rider|login|signup|account|me|messages|orders|checkout|o|t|q|screen|ipad|chat|g|j|groups|ticket|go|group-orders|pay|tg)(\/|$)|^\/(mall\/)?s\/[^/]+\/checkout|^\/market\/(new|\d+\/edit)(\/|$)|^\/plaza\/(write|edit|following)(\/|$)|^\/events\/(new|[A-Za-z0-9]{8}\/(edit|manage))(\/|$)|^\/homes\/(new|wanted|[A-Za-z0-9]{8}\/edit)(\/|$)|^\/u\/[^/]+\/follows(\/|$)|^\/news\/preview\/|^\/directory\/(new|search|[A-Za-z0-9]{8}\/edit)(\/|$)/
export const isPrivatePage = (path: string) => privatePage.test(path)
