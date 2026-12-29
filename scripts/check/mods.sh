# The packages of web/, kept from run to run in $MODS until package-lock.json or Node changes; read in by web.sh,
# pages.sh and dev.sh, in web/. Those of the lock file before stay a few days: a development server may have them open.
key=$( (node -v; cat package-lock.json) | sha256sum | cut -c1-16)
exec 8> "$MODS/.lock"; flock 8  # one at a time, the next finds them there
if [ ! -f "$MODS/$key/ok" ]; then
  echo "安装前端的包（package-lock.json 变了才装）……"
  find "$MODS" -mindepth 1 -maxdepth 1 ! -name .lock \( -mtime +3 -o -name "$key" \) -exec rm -rf {} +
  mkdir -p "$MODS/$key" && cp package.json package-lock.json "$MODS/$key/" || exit 1
  (cd "$MODS/$key" && npm ci --no-audit --no-fund > /tmp/web-install.log 2>&1) || { tail -20 /tmp/web-install.log; echo "前端的包没装好"; exit 1; }
  touch "$MODS/$key/ok"
fi
touch "$MODS/$key"; exec 8>&-
ln -sfn "$MODS/$key/node_modules" node_modules
