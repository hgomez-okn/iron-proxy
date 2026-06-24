#!/usr/bin/env bash
# Build a Debian binary package (.deb) for iron-proxy targeting Debian 13 (Trixie).
#
# Usage:
#   packaging/deb/build-deb.sh [VERSION]
#
# If VERSION is omitted the latest git tag is used (v-prefix stripped).
# The produced .deb is left in the directory where the script is run.
#
# Prerequisites on the build machine (Debian 13):
#   apt-get install -y debhelper devscripts adduser rsync
#   # golang-go must be >= 1.26; if not, install from https://go.dev/dl/
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"

VERSION="${1:-}"
if [[ -z "${VERSION}" ]]; then
    VERSION="$(git -C "${REPO_ROOT}" describe --tags --abbrev=0 2>/dev/null | sed 's/^v//')"
fi
if [[ -z "${VERSION}" ]]; then
    echo "ERROR: could not determine version. Pass it explicitly: $0 1.2.3" >&2
    exit 1
fi

PACKAGE="iron-proxy"
OUTPUT_DIR="${PWD}"
WORKDIR="$(mktemp -d)"
SRCDIR="${WORKDIR}/${PACKAGE}-${VERSION}"
trap 'rm -rf "${WORKDIR}"' EXIT

echo "==> Staging sources for ${PACKAGE}-${VERSION} ..."
mkdir -p "${SRCDIR}"
rsync -a \
    --exclude='.git/' \
    --exclude='dist/' \
    --exclude='tmp/' \
    --exclude='packaging/' \
    "${REPO_ROOT}/" "${SRCDIR}/"

echo "==> Vendoring Go modules ..."
(cd "${SRCDIR}" && go mod vendor)

echo "==> Copying Debian packaging metadata ..."
cp -r "${REPO_ROOT}/packaging/deb/debian" "${SRCDIR}/debian"

# Stamp version into changelog so dpkg-buildpackage uses the right version
sed -i "s/^iron-proxy ([^)]*)/iron-proxy (${VERSION}-1)/" \
    "${SRCDIR}/debian/changelog"

echo "==> Building Debian package (binary only) ..."
(cd "${SRCDIR}" && dpkg-buildpackage -us -uc -b)

echo ""
echo "Done. Package(s):"
ls "${WORKDIR}"/*.deb
cp "${WORKDIR}"/*.deb "${OUTPUT_DIR}/"
echo ""
echo "Copied to: ${OUTPUT_DIR}/"
echo "To install:  sudo dpkg -i ${OUTPUT_DIR}/${PACKAGE}_${VERSION}-1_*.deb"
