#!/usr/bin/env bash
# Scenery user-space toolchain bootstrap (no root required).
#
# Installs into $HOME/.local:
#   - Go 1.27.5                       -> ~/.local/go
#   - pnpm (via corepack)             -> ~/.local/bin
#   - gcc/binutils/make/pkgconf +     -> ~/.local/sysroot (extracted Debian .debs)
#     libvips-dev + libglib2.0-dev +
#     libvips42 runtime closure
#
# The container we build in has no root, no apt install rights, no Go, no
# compiler and no libvips. This script works around that by:
#   1. downloading the official Go tarball,
#   2. activating pnpm through corepack,
#   3. running apt in user space (own lists/cache/status copies) and
#      extracting the resolved .deb closure with dpkg-deb -x into a sysroot.
#
# Fallback path (documented in docs/ARCHITECTURE.md): if the extracted gcc
# toolchain fails to link cgo, switch CC to `zig cc -target x86_64-linux-gnu`
# (single official tarball, no root needed). Not needed so far.
#
# Usage:  bash scripts/bootstrap/toolchain.sh
# Then:   source scripts/bootstrap/env.sh

set -euo pipefail

PREFIX="${HOME}/.local"
SYSROOT="${PREFIX}/sysroot"
APTROOT="${PREFIX}/apt"
GO_VERSION="1.27.5"
GO_TARBALL="https://go.dev/dl/go${GO_VERSION}.linux-amd64.tar.gz"

log() { printf '\033[1;34m[toolchain]\033[0m %s\n' "$*"; }
die() { printf '\033[1;31m[toolchain] ERROR:\033[0m %s\n' "$*" >&2; exit 1; }

mkdir -p "${PREFIX}/bin" "${SYSROOT}" "${APTROOT}/lists/partial" \
         "${APTROOT}/cache/archives/partial" "${APTROOT}/picked"

# ---------------------------------------------------------------- Go ------
if [ ! -x "${PREFIX}/go/bin/go" ]; then
  log "Downloading Go ${GO_VERSION} ..."
  curl -fsSL "${GO_TARBALL}" -o "${APTROOT}/go.tar.gz"
  tar -C "${PREFIX}" -xzf "${APTROOT}/go.tar.gz"
  rm -f "${APTROOT}/go.tar.gz"
fi
log "Go: $(${PREFIX}/go/bin/go version)"

# -------------------------------------------------------------- pnpm ------
export PATH="${PREFIX}/go/bin:${PREFIX}/bin:${PATH}"
if ! command -v pnpm >/dev/null 2>&1; then
  log "Activating pnpm via corepack ..."
  corepack enable --install-directory "${PREFIX}/bin"
  corepack prepare pnpm@latest --activate
fi
log "pnpm: $(pnpm --version)"

# ------------------------------------------------------- apt in userspace --
APT_OPTS=(
  -o Dir::State="${APTROOT}"
  -o Dir::Cache="${APTROOT}"
  -o Dir::Cache::archives="${APTROOT}/archives"
  -o Dir::State::status="${APTROOT}/status"
  -o Debug::NoLock=true
  -o APT::Get::AllowUnauthenticated=false
)

log "Refreshing apt package lists (user space) ..."
cp /var/lib/dpkg/status "${APTROOT}/status"
apt-get "${APT_OPTS[@]}" update >/dev/null

# Hand-picked packages downloaded WITHOUT dependency resolution (their full
# dev closure - imagemagick/poppler/rsvg/... - is policy noise we do not need
# to compile the cgo binding; the vips headers only include glib).
log "Downloading hand-picked dev packages ..."
( cd "${APTROOT}/picked" && apt-get "${APT_OPTS[@]}" download libvips-dev )

# Everything else is resolved properly against the system dpkg status, so
# already-installed packages (libc6, libstdc++6, ...) are skipped.
log "Resolving + downloading compiler and libvips runtime closure ..."
# The dev packages below are pulled in because vips.pc `Requires:` all of
# them and cgo resolves cflags via pkg-config (headers land in the sysroot
# even where the binding never includes them).
apt-get "${APT_OPTS[@]}" -y -d --no-install-recommends --no-install-suggests \
  install gcc libc6-dev binutils pkgconf make libglib2.0-dev libvips42 \
  libexpat1-dev libgsf-1-dev libfftw3-dev libcfitsio-dev libimagequant-dev \
  libcgif-dev libexif-dev libjpeg-dev libpng-dev libwebp-dev \
  libpango1.0-dev libtiff-dev libfontconfig-dev librsvg2-dev \
  libcairo2-dev libmatio-dev liblcms2-dev libopenexr-dev \
  libopenjp2-7-dev liborc-0.4-dev \
  >/dev/null

log "Extracting $(ls -1 "${APTROOT}/archives"/*.deb 2>/dev/null | wc -l) resolved packages + picked packages into sysroot ..."
shopt -s nullglob
for deb in "${APTROOT}/archives"/*.deb "${APTROOT}/picked"/*.deb; do
  dpkg-deb -x "$deb" "${SYSROOT}"
done

# dpkg-deb -x does not run postinst, so alternatives-provided symlinks that
# Debian normally creates are missing. Recreate the ones we need.
ln -sf gcc-12  "${SYSROOT}/usr/bin/gcc"
ln -sf g++-12  "${SYSROOT}/usr/bin/g++"
[ -x "${SYSROOT}/usr/bin/pkg-config" ] || ln -sf pkgconf "${SYSROOT}/usr/bin/pkg-config"

# The extracted runtime must never shadow the system glibc/ld.so with a
# different build (mixed ld.so/libc crashes). The system provides bookworm
# libc already; drop the core runtime copies, keep linker scripts & headers.
SYS_LIBC="$(dpkg-query -W -f '${Version}' libc6 2>/dev/null || true)"
APT_LIBC="$(apt-cache "${APT_OPTS[@]}" show libc6 | awk '/^Version:/{print $2; exit}')"
if [ -n "${SYS_LIBC}" ] && [ "${SYS_LIBC}" != "${APT_LIBC}" ]; then
  log "System libc ${SYS_LIBC} != apt libc ${APT_LIBC}: dropping extracted glibc runtime"
  rm -f "${SYSROOT}/usr/lib/x86_64-linux-gnu"/{libc.so.6,libm.so.6,libpthread.so.0,libdl.so.2,librt.so.1,libresolv.so.2,libutil.so.1}
  rm -f "${SYSROOT}/lib/x86_64-linux-gnu"/ld-linux-x86-64.so.2
  rm -f "${SYSROOT}/lib64/ld-linux-x86-64.so.2"
fi

# The extracted libc6-dev linker scripts reference absolute system paths for
# dev-only archives (libc_nonshared.a, ...) that the container lacks. Point
# those at the sysroot; the runtime .so.6 files stay on the system paths.
log "Patching ld scripts to sysroot paths ..."
for so in libc.so libm.so libpthread.so libdl.so librt.so libresolv.so libutil.so; do
  p="${SYSROOT}/usr/lib/x86_64-linux-gnu/${so}"
  [ -f "$p" ] && sed -i "s|/usr/lib/x86_64-linux-gnu/|${SYSROOT}/usr/lib/x86_64-linux-gnu/|g" "$p"
done

log "Toolchain ready under ${PREFIX} (source scripts/bootstrap/env.sh)"
