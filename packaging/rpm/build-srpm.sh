#!/usr/bin/env bash
# Build a source RPM (SRPM) for iron-proxy.
#
# Usage:
#   packaging/rpm/build-srpm.sh [VERSION]
#
# If VERSION is omitted the latest git tag is used (v-prefix stripped).
# After running, build the binary RPM on an Amazon Linux 3 host with:
#   rpmbuild --rebuild iron-proxy-<VERSION>-1.amzn3.src.rpm
#
# Prerequisites (on the build machine):
#   go >= 1.26   (https://go.dev/dl/ if not in distro repos)
#   rpm-build, rpmdevtools
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
SPEC="${REPO_ROOT}/packaging/rpm/iron-proxy.spec"

# Determine version
VERSION="${1:-}"
if [[ -z "${VERSION}" ]]; then
    VERSION="$(git -C "${REPO_ROOT}" describe --tags --abbrev=0 2>/dev/null | sed 's/^v//')"
fi
if [[ -z "${VERSION}" ]]; then
    echo "ERROR: could not determine version. Pass it explicitly: $0 1.2.3" >&2
    exit 1
fi

PACKAGE="iron-proxy"
TARNAME="${PACKAGE}-${VERSION}-vendor.tar.gz"
WORKDIR="$(mktemp -d)"
STAGEDIR="${WORKDIR}/${PACKAGE}-${VERSION}"

echo "==> Staging sources for ${PACKAGE}-${VERSION} ..."
mkdir -p "${STAGEDIR}"
# Copy repository contents (exclude build artifacts and git data)
rsync -a --exclude='.git/' --exclude='dist/' --exclude='tmp/' \
         --exclude='packaging/rpm/*.tar.gz' \
         "${REPO_ROOT}/" "${STAGEDIR}/"

echo "==> Vendoring Go modules ..."
(cd "${STAGEDIR}" && go mod vendor)

echo "==> Creating source tarball ${TARNAME} ..."
tar -czf "${REPO_ROOT}/packaging/rpm/${TARNAME}" \
    -C "${WORKDIR}" "${PACKAGE}-${VERSION}"
rm -rf "${WORKDIR}"
echo "    Created: packaging/rpm/${TARNAME}"

# Stamp the version into the spec so rpmbuild picks it up
VERSIONED_SPEC="${WORKDIR_CLEANUP:=$(mktemp)}"
sed "s/^Version:.*/Version:        ${VERSION}/" "${SPEC}" > "${VERSIONED_SPEC}"

echo "==> Setting up rpmbuild tree ..."
rpmdev-setuptree 2>/dev/null || true
RPMBASE="$(rpm --eval '%{_topdir}')"
cp "${REPO_ROOT}/packaging/rpm/${TARNAME}"             "${RPMBASE}/SOURCES/"
cp "${REPO_ROOT}/packaging/rpm/iron-proxy.service"    "${RPMBASE}/SOURCES/"
cp "${REPO_ROOT}/packaging/rpm/iron-proxy.logrotate"  "${RPMBASE}/SOURCES/"
cp "${VERSIONED_SPEC}"                         "${RPMBASE}/SPECS/iron-proxy.spec"
rm -f "${VERSIONED_SPEC}"

echo "==> Building SRPM ..."
rpmbuild -bs \
    --define "dist .amzn3" \
    "${RPMBASE}/SPECS/iron-proxy.spec"

echo ""
echo "Done. SRPM is in ${RPMBASE}/SRPMS/"
echo "To build the binary RPM:"
echo "  rpmbuild --rebuild --define 'dist .amzn3' ${RPMBASE}/SRPMS/${PACKAGE}-${VERSION}-1.amzn3.src.rpm"
