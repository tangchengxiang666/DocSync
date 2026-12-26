#!/bin/sh
# Offline installer smoke test. Only use a synthetic archive under a private directory.
set -eu
installer="$(pwd)/install.sh"
fixture="$(mktemp -d)"
trap 'rm -rf "$fixture"' EXIT
cd "$fixture"
export DOCSYNC_INSTALL_DIR="$fixture/dest" DOCSYNC_VERSION=v0.0.1
export PATH="$fixture:$PATH" fixture
cat > uname <<'SH'
#!/bin/sh
case "$1" in
  -s) echo Linux ;;
  -m) echo x86_64 ;;
  *) exit 1 ;;
esac
SH
cat > curl <<'SH'
#!/bin/sh
set -eu
cp "$fixture/$(basename "$2")" "$4"
SH
chmod +x uname curl

archive=docsync_v0.0.1_linux_amd64.tar.gz
echo "offline test" > docsync
tar -czf "$archive" docsync
sha256sum "$archive" > valid
for scenario in missing duplicate mismatch suffix valid; do
  case "$scenario" in
    missing) : > checksums.txt ;;
    duplicate) cat valid valid > checksums.txt ;;
    mismatch) printf '%064d  %s\n' 0 "$archive" > checksums.txt ;;
    suffix) sed 's/docsync_/alt_docsync_/' valid > checksums.txt ;;
    valid) cp valid checksums.txt ;;
  esac
  if sh "$installer" > result 2>&1; then
    test "$scenario" = valid
    cmp "$DOCSYNC_INSTALL_DIR/docsync" docsync
  else
    test "$scenario" != valid && grep -qi checksum result || { cat result; exit 1; }
    test ! -e "$DOCSYNC_INSTALL_DIR/docsync"
  fi
  echo "$scenario passed"
done
