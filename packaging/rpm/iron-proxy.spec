Name:           iron-proxy
Version:        0.45.0
Release:        1%{?dist}
Summary:        Enterprise-grade secure egress proxy with secret injection and policy enforcement

License:        Apache-2.0
URL:            https://github.com/ironsh/iron-proxy
# Source tarball must include vendored Go modules.
# Generate with: packaging/rpm/build-srpm.sh
Source0:        %{name}-%{version}-vendor.tar.gz
Source1:        iron-proxy.service
Source2:        iron-proxy.logrotate

# Go 1.26+ is required. On AL3 you may need to install it from https://go.dev/dl/
# or enable a supplemental repo (e.g. golang-1.26 COPR or AWS SDK extra repo).
BuildRequires:  golang >= 1.21
BuildRequires:  systemd-rpm-macros

Requires(pre):  shadow-utils
%{?systemd_requires}

%description
iron-proxy is an enterprise-grade secure egress proxy. It intercepts outbound
traffic, enforces egress rules, injects secrets (AWS, GCP, 1Password, …),
transforms HTTP/HTTPS requests and responses, and provides a built-in DNS
server for transparent proxying.

%prep
%autosetup -n %{name}-%{version}

%build
export CGO_ENABLED=0
export GOFLAGS="-mod=vendor"
go build \
    -ldflags "-s -w -X github.com/ironsh/iron-proxy/internal/version.Version=%{version}" \
    -o %{name} \
    ./cmd/iron-proxy

%install
# Binary
install -D -m 0755 %{name} %{buildroot}%{_bindir}/%{name}

# Systemd unit
install -D -m 0644 %{SOURCE1} %{buildroot}%{_unitdir}/%{name}.service

# Default configuration (from example, marked noreplace so upgrades don't clobber edits)
install -D -m 0640 iron-proxy.example.yaml %{buildroot}%{_sysconfdir}/%{name}/%{name}.yaml

# Runtime directories
install -d -m 0750 %{buildroot}%{_localstatedir}/lib/%{name}
install -d -m 0750 %{buildroot}%{_localstatedir}/log/%{name}

# Log rotation
install -D -m 0644 %{SOURCE2} %{buildroot}%{_sysconfdir}/logrotate.d/%{name}

%pre
getent group  ironpx >/dev/null || groupadd -r ironpx
getent passwd ironpx >/dev/null || \
    useradd -r -g ironpx \
            -d %{_localstatedir}/lib/%{name} \
            -s /sbin/nologin \
            -c "iron-proxy service account" \
            ironpx
exit 0

%post
%systemd_post %{name}.service

%preun
%systemd_preun %{name}.service

%postun
%systemd_postun_with_restart %{name}.service

%files
%license LICENSE
%doc README.md iron-proxy.example.yaml
%{_bindir}/%{name}
%{_unitdir}/%{name}.service
%dir %{_sysconfdir}/%{name}
%config(noreplace) %{_sysconfdir}/%{name}/%{name}.yaml
%attr(0750,ironpx,ironpx) %dir %{_localstatedir}/lib/%{name}
%attr(0750,ironpx,ironpx) %dir %{_localstatedir}/log/%{name}
%config(noreplace) %{_sysconfdir}/logrotate.d/%{name}

%changelog
* Tue Jun 24 2026 iron-proxy maintainers <maintainers@ironsh.io> - 0.0.0-1
- Initial RPM package for Amazon Linux 3
