#!/bin/sh
# The development server of web/ (npm run dev) in a container (docker-compose.check.yml, service dev): the code is the
# folder on this computer, read only, so a change there shows on http://localhost:5173 at once; the packages are the
# container's own. /api goes to the store on this computer. It stops by itself after 8 hours.
MODS=${MODS:-/mods}
cd /app/web || exit 1
tr -d '\r' < /check/mods.sh > /tmp/mods.sh && . /tmp/mods.sh
# Windows tells a container of no change to a file, so Vite looks at them itself
cat > vite.docker.config.ts <<'TS'
import { mergeConfig } from 'vite'
import base from './vite.config.ts'
export default mergeConfig(base, {
  // in an example a page shows, not a package of ours: looking for it stops Vite from preparing the others beforehand
  optimizeDeps: { exclude: ['standardwebhooks'] },
  server: { host: '0.0.0.0', port: 5173, strictPort: true, fs: { allow: ['/app', '/mods'] },
    watch: { usePolling: true, interval: 1000, binaryInterval: 5000, ignored: ['**/public/**'] } },
})
TS
exec timeout 28800 node --max-old-space-size=1400 node_modules/vite/bin/vite.js --config vite.docker.config.ts
