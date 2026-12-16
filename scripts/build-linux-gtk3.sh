#!/usr/bin/env bash
# Build the Linux app with the legacy GTK3 + WebKit2GTK 4.0 stack
# (for example Debian 10 buster on armhf, which ships GTK 3.24.5,
# WebKit2GTK 4.0 / 2.38.x and libsoup 2.4 / 2.64.x).
#
# Wails v3.0.0-beta.34's gtk3 tag targets WebKit2GTK 4.1 (pkg-config
# webkit2gtk-4.1, libsoup-3.0) and WebKitGTK 2.40+ APIs. On older distros
# this script:
#   1. provides temp pkg-config aliases webkit2gtk-4.1 -> webkit2gtk-4.0 and
#      libsoup-3.0 -> libsoup-2.4 when the newer .pc files are missing;
#   2. idempotently patches the local Wails module cache for API/ABI
#      differences (evaluate_javascript -> run_javascript, get_http_body ->
#      x-wails-body-b64 header decoding, C.ulong -> C.gsize in icon/dialog
#      calls);
#   3. builds with -tags "production,gtk3".
#
# Only the Go module cache is modified; go.mod / go.sum stay untouched.
# Build the frontend first: (cd frontend && npm ci && npm run build).
set -euo pipefail

cd "$(dirname "$0")/.."

GO_BIN="${GO_BIN:-go}"
WAILS_MODULE="github.com/wailsapp/wails/v3"
WAILS_VERSION="v3.0.0-beta.34"

if [ ! -f frontend/dist/index.html ]; then
  echo "error: frontend/dist/index.html missing; run (cd frontend && npm ci && npm run build) first" >&2
  exit 1
fi

for pc in gtk+-3.0 gdk-x11-3.0 x11; do
  if ! pkg-config --exists "$pc"; then
    echo "error: pkg-config cannot find $pc (install libgtk-3-dev)" >&2
    exit 1
  fi
done

# 1. pkg-config aliases for GTK3 + WebKit2GTK 4.0 distros.
PC_CACHE="${XDG_CACHE_HOME:-$HOME/.cache}/nowqs-gtk3-pc"
mkdir -p "$PC_CACHE"

if ! pkg-config --exists webkit2gtk-4.1 2>/dev/null; then
  if ! pkg-config --exists webkit2gtk-4.0; then
    echo "error: neither webkit2gtk-4.1 nor webkit2gtk-4.0 found (install libwebkit2gtk-4.0-dev)" >&2
    exit 1
  fi
  WPC="$(pkg-config --variable=pcfiledir webkit2gtk-4.0)/webkit2gtk-4.0.pc"
  sed 's/^Name:.*/Name: webkit2gtk-4.1/' "$WPC" > "$PC_CACHE/webkit2gtk-4.1.pc"
fi

if ! pkg-config --exists libsoup-3.0 2>/dev/null; then
  if ! pkg-config --exists libsoup-2.4; then
    echo "error: neither libsoup-3.0 nor libsoup-2.4 found (install libsoup2.4-dev)" >&2
    exit 1
  fi
  SPC="$(pkg-config --variable=pcfiledir libsoup-2.4)/libsoup-2.4.pc"
  sed 's/^Name:.*/Name: libsoup-3.0/' "$SPC" > "$PC_CACHE/libsoup-3.0.pc"
fi

export PKG_CONFIG_PATH="$PC_CACHE${PKG_CONFIG_PATH:+:$PKG_CONFIG_PATH}"
echo "pkg-config: gtk+-3.0=$(pkg-config --modversion gtk+-3.0) webkit2gtk-4.1=$(pkg-config --modversion webkit2gtk-4.1) libsoup-3.0=$(pkg-config --modversion libsoup-3.0)"

# 2. Patch the Wails beta.34 module cache for WebKitGTK 2.38 / 32-bit ABI.
GOMODCACHE="$("$GO_BIN" env GOMODCACHE)"
MOD_DIR="$GOMODCACHE/$WAILS_MODULE@$WAILS_VERSION"
if [ ! -d "$MOD_DIR" ]; then
  "$GO_BIN" mod download "$WAILS_MODULE"
fi
if [ ! -d "$MOD_DIR" ]; then
  echo "error: Wails module not found at $MOD_DIR" >&2
  exit 1
fi

chmod -R u+w "$MOD_DIR"
python3 - "$MOD_DIR" <<'PY'
import os
import re
import sys

mod = sys.argv[1]

def write_if_changed(path, old, new):
    if old != new:
        with open(path, "w", encoding="utf-8", newline="\n") as f:
            f.write(new)

# (a) gtk3 backend: WebKitGTK 2.40+ evaluate_javascript -> 2.38 run_javascript;
#     C.ulong -> C.gsize fixes uint32 vs gsize on 32-bit ARM (ulong == gsize on 64-bit).
p = os.path.join(mod, "pkg/application/linux_cgo_gtk3.go")
with open(p, encoding="utf-8") as f:
    s = f.read()
orig = s
s = s.replace("C.ulong(len(", "C.gsize(len(")
s, n = re.subn(
    r"C\.webkit_web_view_evaluate_javascript\(\s*w\.webKitWebView\(\),\s*"
    r"([A-Za-z_][A-Za-z0-9_]*)\s*,\s*C\.long\([^\n]*?\)\s*,\s*nil\s*,\s*"
    r"emptyWorldName\s*,\s*nil\s*,\s*nil\s*,\s*nil\s*\)",
    r"C.webkit_web_view_run_javascript(w.webKitWebView(), \1, nil, nil, nil)",
    s,
    flags=re.S,
)
if "webkit_web_view_evaluate_javascript" in s:
    raise SystemExit("error: unpatched webkit_web_view_evaluate_javascript call remains in " + p)
if s.count("C.webkit_web_view_run_javascript(w.webKitWebView(), ") < 2:
    raise SystemExit("error: expected two run_javascript call sites in " + p)
write_if_changed(p, orig, s)
print("patched gtk3 backend:", "changed" if orig != s else "already patched", f"({n} JS call(s) rewritten)")

# (b) assetserver: WebKitGTK 2.40+ get_http_body -> x-wails-body-b64 header.
#     WebKitGTK 2.38 has no API to read a custom-scheme POST body, so the
#     frontend (frontend/src/wailsTransport.ts) mirrors each request body in
#     the x-wails-body-b64 header and we decode it here.
p2 = os.path.join(mod, "internal/assetserver/webview/webkit_linux_gtk3.go")
with open(p2, encoding="utf-8") as f:
    s = f.read()
orig = s
if "func webkit_uri_scheme_request_get_http_body(" in s and "type webkitRequestBody struct" in s:
    start = s.index("func webkit_uri_scheme_request_get_http_body(")
    end = s.index("type webkitRequestBody struct", start)
    newfn = '''func webkit_uri_scheme_request_get_http_body(req *C.WebKitURISchemeRequest) io.ReadCloser {
\t// WebKitGTK 2.38 (WebKit2GTK 4.0, e.g. Debian 10 buster) lacks
\t// webkit_uri_scheme_request_get_http_body (added in 2.40). The frontend
\t// mirrors the POST body in the x-wails-body-b64 header (base64), so decode
\t// that instead; /wails/runtime RPCs (JS -> Go) rely on it.
\traw := webkit_uri_scheme_request_get_http_headers(req).Get("X-Wails-Body-B64")
\tif raw == "" {
\t\treturn http.NoBody
\t}
\tdecoded, ok := gtk3DecodeBodyB64(raw)
\tif !ok {
\t\treturn http.NoBody
\t}
\treturn &gtk3HeaderBody{data: decoded}
}

func gtk3DecodeBodyB64(s string) ([]byte, bool) {
\tout := make([]byte, 0, len(s)*3/4)
\tval := 0
\tbits := 0
\tfor i := 0; i < len(s); i++ {
\t\tc := s[i]
\t\tvar d int
\t\tswitch {
\t\tcase c >= 'A' && c <= 'Z':
\t\t\td = int(c - 'A')
\t\tcase c >= 'a' && c <= 'z':
\t\t\td = int(c-'a') + 26
\t\tcase c >= '0' && c <= '9':
\t\t\td = int(c-'0') + 52
\t\tcase c == '+':
\t\t\td = 62
\t\tcase c == '/':
\t\t\td = 63
\t\tcase c == '=':
\t\t\tcontinue
\t\tdefault:
\t\t\treturn nil, false
\t\t}
\t\tval = (val << 6) | d
\t\tbits += 6
\t\tif bits >= 8 {
\t\t\tbits -= 8
\t\t\tout = append(out, byte(val>>bits))
\t\t\tval &= (1 << bits) - 1
\t\t}
\t}
\treturn out, true
}

type gtk3HeaderBody struct {
\tdata []byte
\tpos  int
}

func (b *gtk3HeaderBody) Read(p []byte) (int, error) {
\tif b.pos >= len(b.data) {
\t\treturn 0, io.EOF
\t}
\tn := copy(p, b.data[b.pos:])
\tb.pos += n
\treturn n, nil
}

func (b *gtk3HeaderBody) Close() error { return nil }

'''
    s = s[:start] + newfn + s[end:]
else:
    raise SystemExit("error: webkit_uri_scheme_request_get_http_body not found in " + p2)
if "C.webkit_uri_scheme_request_get_http_body" in s:
    raise SystemExit("error: unpatched get_http_body call remains in " + p2)
# Undo the bytes/base64 imports an earlier revision of this script added.
s = s.replace('\t"bytes"\n\t"encoding/base64"\n', '', 1)
write_if_changed(p2, orig, s)
print("patched assetserver:", "changed" if orig != s else "already patched")
PY

# 3. Build with the GTK3 tag (same production flags as build/linux/Taskfile.yml).
mkdir -p bin
CGO_ENABLED=1 "$GO_BIN" build -tags "production,gtk3" -trimpath -buildvcs=false -ldflags="-w -s" -o bin/NowQsVRMCompanion "$@"
echo "built bin/NowQsVRMCompanion with GTK3 stack"
