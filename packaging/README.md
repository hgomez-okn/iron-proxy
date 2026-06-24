# iron-proxy — Linux packaging

This directory contains packaging metadata for distributing iron-proxy as a
native Linux package.

| Target | Format | Directory |
|--------|--------|-----------|
| Amazon Linux 3 | RPM | `rpm/` |
| Debian 13 (Trixie) | DEB | `deb/` |

Both packages install the same artifacts:

| Path | Description |
|------|-------------|
| `/usr/bin/iron-proxy` | Binary |
| `/etc/iron-proxy/iron-proxy.yaml` | Default configuration (edit-safe) |
| `/etc/logrotate.d/iron-proxy` | Log rotation configuration |
| `/var/lib/iron-proxy/` | Runtime data directory |
| `/var/log/iron-proxy/` | Log directory |
| systemd unit | `iron-proxy.service` enabled on install |

A dedicated system user and group (`ironpx`) are created automatically.

---

## Prerequisites

### Go toolchain

Both builds require **Go 1.26+**. Check your installed version:

```sh
go version
```

If your distro ships an older version, download a recent toolchain from
<https://go.dev/dl/> and make sure it is first on your `PATH`.

### Build tools

**Amazon Linux 3**

```sh
dnf install -y rpm-build rpmdevtools rsync
```

**Debian 13**

```sh
apt-get install -y debhelper devscripts adduser rsync
```

---

## Building the RPM (Amazon Linux 3)

The spec uses vendored Go modules so no internet access is required during
`rpmbuild`.

### 1 — Generate the source tarball and SRPM

Run the helper script from the repository root. Pass the release version
explicitly or let it be inferred from the latest git tag.

```sh
# Using the latest git tag
./packaging/rpm/build-srpm.sh

# Or with an explicit version
./packaging/rpm/build-srpm.sh 0.45.0
```

This script:
1. Copies the repository source into a temporary staging directory.
2. Runs `go mod vendor` to bundle all Go dependencies.
3. Creates `packaging/rpm/iron-proxy-<VERSION>-vendor.tar.gz`.
4. Calls `rpmbuild -bs` to produce the SRPM in `~/rpmbuild/SRPMS/`.

### 2 — Build the binary RPM

```sh
rpmbuild --rebuild \
    --define "dist .amzn3" \
    ~/rpmbuild/SRPMS/iron-proxy-0.45.0-1.amzn3.src.rpm
```

The resulting `.rpm` is written to `~/rpmbuild/RPMS/<arch>/`.

### 3 — Install

```sh
dnf install ~/rpmbuild/RPMS/x86_64/iron-proxy-0.45.0-1.amzn3.x86_64.rpm
```

### Post-install (RPM)

```sh
# Edit the configuration before starting the service
vi /etc/iron-proxy/iron-proxy.yaml

systemctl enable --now iron-proxy
systemctl status iron-proxy
```

---

## Building the DEB (Debian 13 Trixie)

### 1 — Build the binary package

Run the helper script from the repository root.

```sh
# Using the latest git tag
./packaging/deb/build-deb.sh

# Or with an explicit version
./packaging/deb/build-deb.sh 0.45.0
```

This script:
1. Stages the repository source into a temporary directory.
2. Runs `go mod vendor` to bundle all Go dependencies.
3. Copies `packaging/deb/debian/` into the staged tree.
4. Calls `dpkg-buildpackage -us -uc -b` to produce the `.deb`.
5. Copies the resulting package to the current working directory.

### 2 — Install

```sh
sudo dpkg -i iron-proxy_0.45.0-1_amd64.deb
```

### Post-install (DEB)

```sh
# Edit the configuration before starting the service
vi /etc/iron-proxy/iron-proxy.yaml

sudo systemctl enable --now iron-proxy
sudo systemctl status iron-proxy
```

To fully remove the package including configuration and runtime data:

```sh
sudo dpkg --purge iron-proxy
```

---

## Log rotation

Logs under `/var/log/iron-proxy/` are rotated daily by `logrotate`
(`/etc/logrotate.d/iron-proxy`). The configuration is installed automatically
by both packages.

| Setting | Value | Effect |
|---------|-------|--------|
| `daily` | — | Rotation triggered once a day |
| `rotate 30` | 30 files | 30 days of history kept |
| `compress` + `delaycompress` | gzip | Previous log compressed on the rotation after next |
| `dateext` / `dateformat -%Y%m%d` | — | Rotated files named `iron-proxy.log-20260624.gz` |
| `copytruncate` | — | Log file copied then truncated; the process does not need to reopen it |
| `missingok` + `notifempty` | — | No error if the log file is absent or empty |
| `create 0640 ironpx ironpx` | — | New log file created with correct ownership after rotation |

To test the configuration without actually rotating:

```sh
logrotate --debug /etc/logrotate.d/iron-proxy
```

To force an immediate rotation:

```sh
logrotate --force /etc/logrotate.d/iron-proxy
```

---

## Updating the package version

1. **RPM** — edit the `Version:` field in `rpm/iron-proxy.spec`.
2. **DEB** — edit the first line of `deb/debian/changelog` (or pass the
   version to the build script; it patches the changelog automatically).

Both build scripts also accept a version argument that overrides the git tag,
which is the recommended approach in a CI pipeline:

```sh
VERSION=$(git describe --tags --abbrev=0 | sed 's/^v//')
./packaging/rpm/build-srpm.sh "$VERSION"
./packaging/deb/build-deb.sh  "$VERSION"
```
