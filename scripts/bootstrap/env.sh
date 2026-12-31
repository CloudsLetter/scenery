# Scenery toolchain environment. Source this file before any Go/pnpm work:
#   source scripts/bootstrap/env.sh
# Generated/maintained by scripts/bootstrap/toolchain.sh.

export SCENERY_PREFIX="${HOME}/.local"
export SCENERY_SYSROOT="${SCENERY_PREFIX}/sysroot"

export PATH="${SCENERY_PREFIX}/go/bin:${SCENERY_PREFIX}/bin:${SCENERY_SYSROOT}/usr/bin:${PATH}"

export CGO_ENABLED=1

# Only wire the user-space sysroot when it was bootstrapped. On CI or developer
# machines with system libvips/pkg-config installed, keep the system toolchain.
if [ -d "${SCENERY_SYSROOT}/usr/lib/x86_64-linux-gnu/pkgconfig" ]; then
  export LD_LIBRARY_PATH="${SCENERY_SYSROOT}/usr/lib/x86_64-linux-gnu:${SCENERY_SYSROOT}/usr/lib${LD_LIBRARY_PATH:+:${LD_LIBRARY_PATH}}"
  export LIBRARY_PATH="${SCENERY_SYSROOT}/usr/lib/x86_64-linux-gnu${LIBRARY_PATH:+:${LIBRARY_PATH}}"
  export PKG_CONFIG_PATH="${SCENERY_SYSROOT}/usr/lib/x86_64-linux-gnu/pkgconfig:${SCENERY_SYSROOT}/usr/share/pkgconfig"
  # Rewrites the absolute /usr/... paths inside the extracted .pc files onto the
  # user-space sysroot, so `pkg-config --cflags vips` emits usable -I/-L flags.
  export PKG_CONFIG_SYSROOT_DIR="${SCENERY_SYSROOT}"
  export CGO_CFLAGS="-I${SCENERY_SYSROOT}/usr/include -I${SCENERY_SYSROOT}/usr/include/x86_64-linux-gnu"
  export CGO_LDFLAGS="-L${SCENERY_SYSROOT}/usr/lib/x86_64-linux-gnu"
fi
