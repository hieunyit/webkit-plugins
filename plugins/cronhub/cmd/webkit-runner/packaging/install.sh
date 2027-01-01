#!/bin/sh
# One-line installer of the CronHub runner (docs/architecture/runner-oneline-install.md, section 6).
#
#   s=$(mktemp) && curl -fsSL https://HOST/api/v1/cronhub/install.sh -o "$s" && sudo sh "$s" --url https://HOST \
#       --token wken_... --runner RUNNER_UUID --group WORKSPACE_UUID --env ENVIRONMENT [--ca-sha256 HEX] [--reenroll] [--smoke-task]
#   s=$(mktemp) && curl -fsSL https://HOST/api/v1/cronhub/install.sh -o "$s" && sudo sh "$s" --upgrade --url https://HOST [--ca-sha256 HEX]
#
# It is downloaded to a file first, so a failed download runs nothing. With a self-signed server (pinned variant) the
# command first fetches install/ca.pem, checks its SHA-256 against --ca-sha256, and only then fetches this script with
# --cacert; see docs/architecture/runner-oneline-install.md section 5 and frontend/src/lib/installCommand.ts.
#
# This file is a TEMPLATE. The CronHub server renders it: it replaces the five placeholders (a name between two at-signs;
# each appears exactly once, in the assignments below) and serves the result:
#   VERSION             the package version, X.Y.Z or X.Y.Z~suffix (the package release is always 1)
#   SHA256_DEB_AMD64    SHA-256 of webkit-runner_VERSION-1_amd64.deb
#   SHA256_DEB_ARM64    SHA-256 of webkit-runner_VERSION-1_arm64.deb
#   SHA256_RPM_X86_64   SHA-256 of webkit-runner-VERSION-1.x86_64.rpm
#   SHA256_RPM_AARCH64  SHA-256 of webkit-runner-VERSION-1.aarch64.rpm
#
# All code is in functions and `main "$@"` is the last line, so a truncated download runs nothing. The enrollment token
# is a shell variable that is never exported and never printed; it reaches `webkit-runner enroll` on standard input only.
set -eu

version="@VERSION@"
sha_deb_amd64="@SHA256_DEB_AMD64@"
sha_deb_arm64="@SHA256_DEB_ARM64@"
sha_rpm_x86_64="@SHA256_RPM_X86_64@"
sha_rpm_aarch64="@SHA256_RPM_AARCH64@"

# Every absolute path of the host sits here (the test harness rewrites these lines).
confdir=/etc/webkit-runner
config=/etc/webkit-runner/runner.json
ca_file=/etc/webkit-runner/server-ca.pem
fresh_marker=/etc/webkit-runner/fresh-install
statedir=/var/lib/webkit-runner
credentials=/var/lib/webkit-runner/credentials.json
binary=/usr/local/bin/webkit-runner
unitdir=/etc/systemd/system
osrelease=/etc/os-release
machine_id_file=/etc/machine-id
systemd_run=/run/systemd/system
dbus_run=/run/dbus
localdir=/usr/local
libexec=/usr/local/libexec/cronhub
smoke_src=/usr/share/webkit-runner/examples/report-v1
failed_marker=/run/webkit-runner-postinst.failed
proc_root=/proc
tmpbase=/tmp
unit=webkit-runner.service
runner_user=webkit-runner

say() { printf '%s\n' "install.sh: $*"; }
warn() { printf '%s\n' "install.sh: $*" >&2; }
die() { warn "$*"; exit 1; }

usage() {
	cat >&2 <<'MSG'
usage: install.sh --url https://HOST[:PORT] --token wken_... --runner UUID --group UUID --env NAME
                  [--ca-sha256 HEX] [--reenroll] [--smoke-task]
       install.sh --upgrade --url https://HOST[:PORT] [--ca-sha256 HEX]
MSG
}

usage_error() {
	warn "$*"
	usage
	exit 2
}

# matches VALUE REGEX: a value with a newline never matches (grep works line by line). The value goes to grep on
# standard input, never as an argument.
matches() {
	case $1 in
	*'
'*) return 1 ;;
	esac
	printf '%s\n' "$1" | grep -Eq "$2"
}

parse_args() {
	url= token= runner= group= envname= ca_sha= reenroll=0 upgrade=0 smoke=0
	argn=0
	while [ $# -gt 0 ]; do
		argn=$((argn + 1))
		case $1 in
		--url | --token | --runner | --group | --env | --ca-sha256)
			[ $# -ge 2 ] || usage_error "$1 needs a value"
			case $1 in
			--url) url=$2 ;;
			--token) token=$2 ;;
			--runner) runner=$2 ;;
			--group) group=$2 ;;
			--env) envname=$2 ;;
			--ca-sha256) ca_sha=$2 ;;
			esac
			shift 2
			argn=$((argn + 1))
			;;
		--reenroll) reenroll=1; shift ;;
		--upgrade) upgrade=1; shift ;;
		--smoke-task) smoke=1; shift ;;
		-h | --help) usage; exit 0 ;;
		*)
			# Never echoed: a mistyped option name would make its value (the token) the next unknown argument.
			usage_error "unknown argument number $argn"
			;;
		esac
	done
}

validate_args() {
	uuid_re='^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
	matches "$url" '^https://([A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?|\[[0-9A-Fa-f:.]+\])(:[0-9]{1,5})?/?$' ||
		usage_error "--url must be an https origin: https://HOST[:PORT]"
	url=${url%/}
	if [ -n "$ca_sha" ]; then
		if matches "$ca_sha" '^([0-9A-Fa-f]{2}:){31}[0-9A-Fa-f]{2}$'; then
			ca_sha=$(printf '%s' "$ca_sha" | tr -d ':')
		fi
		matches "$ca_sha" '^[0-9A-Fa-f]{64}$' || usage_error "--ca-sha256 must be 64 hex digits (colons allowed)"
		ca_sha=$(printf '%s' "$ca_sha" | tr 'A-F' 'a-f')
	fi
	if [ "$upgrade" = 1 ]; then
		if [ -n "$token$runner$group$envname" ] || [ "$reenroll" = 1 ] || [ "$smoke" = 1 ]; then
			usage_error "--upgrade takes only --url and --ca-sha256"
		fi
		return 0
	fi
	matches "$token" '^wken_[A-Za-z0-9_-]{43}$' || usage_error "--token must be an enrollment token (wken_ and 43 characters)"
	matches "$runner" "$uuid_re" && [ "$runner" != 00000000-0000-0000-0000-000000000000 ] || usage_error "--runner must be a lower-case UUID"
	matches "$group" "$uuid_re" && [ "$group" != 00000000-0000-0000-0000-000000000000 ] || usage_error "--group must be a lower-case UUID"
	matches "$envname" '^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$' || usage_error "--env must be an environment name (letters, digits, . _ -)"
}

# A template that the server did not render must not run.
check_rendered() {
	matches "$version" '^[0-9]+\.[0-9]+\.[0-9]+(~[a-z0-9.]+)?$' || die "this script was not rendered by a CronHub server (no package version); download it from the server"
}

preflight() {
	[ "$(id -u)" = 0 ] || die "this installer must run as root: pipe it to 'sudo sh'"
	[ -d "$systemd_run" ] || die "systemd is not the init system of this host; refused"
	[ -d "$dbus_run" ] || die "the system bus directory $dbus_run does not exist (install dbus); refused"
	machine=$(uname -m)
	case $machine in
	x86_64) deb_arch=amd64 rpm_arch=x86_64 ;;
	aarch64) deb_arch=arm64 rpm_arch=aarch64 ;;
	*) die "unsupported CPU architecture $machine (x86_64 and aarch64 only); refused" ;;
	esac
	distro=unknown:unknown
	if [ -r "$osrelease" ]; then
		distro=$( . "$osrelease" >/dev/null 2>&1; echo "${ID:-unknown}:${VERSION_ID:-unknown}" ) || distro=unknown:unknown
	fi
	case $distro in
	ubuntu:20.04 | ubuntu:22.04 | ubuntu:24.04 | debian:11 | debian:12) family=deb ;;
	rocky:8 | rocky:8.* | rocky:9 | rocky:9.*) family=rpm ;;
	*) die "$distro is not a supported distribution (ubuntu 20.04/22.04/24.04, debian 11/12, rocky 8/9); refused" ;;
	esac
	for tool in systemctl sha256sum base64 sed grep tr mktemp find; do
		command -v "$tool" >/dev/null 2>&1 || die "$tool is required but not installed"
	done
	if command -v curl >/dev/null 2>&1; then
		dl=curl
	elif command -v wget >/dev/null 2>&1; then
		dl=wget
	else
		die "curl or wget is required but neither is installed"
	fi
	if [ "$family" = deb ]; then
		command -v apt-get >/dev/null 2>&1 || die "apt-get is required but not installed"
		pkgname=webkit-runner_${version}-1_${deb_arch}.deb
		want_sha=$( case $deb_arch in amd64) echo "$sha_deb_amd64" ;; *) echo "$sha_deb_arm64" ;; esac )
	else
		command -v dnf >/dev/null 2>&1 || die "dnf is required but not installed"
		pkgname=webkit-runner-${version}-1.${rpm_arch}.rpm
		want_sha=$( case $rpm_arch in x86_64) echo "$sha_rpm_x86_64" ;; *) echo "$sha_rpm_aarch64" ;; esac )
	fi
	want_version=${version}-1
	installed_version=$(pkg_version)
	if [ -n "$installed_version" ] && [ "$installed_version" != "$want_version" ] && installed_is_newer; then
		die "webkit-runner $installed_version is installed, which is newer than the $want_version this server serves; refused (upgrade the server, or remove the package first)"
	fi
}

installed_is_newer() {
	if [ "$family" = deb ]; then
		dpkg --compare-versions "$installed_version" gt "$want_version" </dev/null
	else
		[ "$(printf '%s\n%s\n' "$installed_version" "$want_version" | sort -V | sed -n '$p')" = "$installed_version" ]
	fi
}

# pkg_version prints the installed version-release of webkit-runner, nothing when it is not installed.
pkg_version() {
	if [ "$family" = deb ]; then
		st=$(dpkg-query -W -f='${db:Status-Abbrev}|${Version}\n' webkit-runner 2>/dev/null </dev/null) || return 0
		case ${st%%|*} in
		ii*) printf '%s\n' "${st#*|}" ;;
		esac
	else
		out=$(rpm -q --qf '%{VERSION}-%{RELEASE}\n' webkit-runner 2>/dev/null </dev/null) || return 0
		printf '%s\n' "$out"
	fi
}

cleanup() {
	rc=$?
	trap - EXIT
	rm -f "$fresh_marker" 2>/dev/null || true
	if [ -n "${tmp:-}" ]; then
		rm -rf "$tmp"
	fi
	exit "$rc"
}

# fetch URL OUT downloads over HTTPS with the pinned CA when there is one. fetch_insecure does not check the server
# certificate: it is used only for the CA certificate, whose fingerprint is then checked.
fetch() {
	if [ "$dl" = curl ]; then
		if [ -n "$cacert" ]; then
			curl -q -fsSL --proto '=https' --proto-redir '=https' --cacert "$cacert" -o "$2" "$1" </dev/null
		else
			curl -q -fsSL --proto '=https' --proto-redir '=https' -o "$2" "$1" </dev/null
		fi
	elif [ -n "$cacert" ]; then
		wget --no-config -q --ca-certificate="$cacert" -O "$2" "$1" </dev/null
	else
		wget --no-config -q -O "$2" "$1" </dev/null
	fi
}

fetch_insecure() {
	if [ "$dl" = curl ]; then
		curl -q -fsSLk --proto '=https' --proto-redir '=https' -o "$2" "$1" </dev/null
	else
		wget --no-config -q --no-check-certificate -O "$2" "$1" </dev/null
	fi
}

json_str() {
	grep -o "\"$2\"[[:space:]]*:[[:space:]]*\"[^\"]*\"" "$1" 2>/dev/null | sed -n '1s/^[^:]*:[[:space:]]*"\(.*\)"$/\1/p' || true
}

print_reset_steps() {
	cat >&2 <<MSG

To move this host to another binding, reset it by hand, then run the new command:

    sudo $binary drain --wait --config $config   # or: systemctl stop $unit, when the credential is gone
    sudo systemctl disable --now $unit
    sudo rm $config $credentials

Undelivered results in $statedir belong to the old binding and can never be delivered: remove them too, after a look.
The package stays installed, so only runner.json and the enrollment are new.
MSG
}

refuse_foreign() {
	warn "$*"
	print_reset_steps
	exit 1
}

# Fresh host: the package is not installed, the state directory does not exist, and the configuration directory is
# absent or empty. Decided before this script writes anything.
decide_fresh() {
	fresh=0
	[ -z "$installed_version" ] || return 0
	if [ -e "$statedir" ] || [ -L "$statedir" ]; then
		return 0
	fi
	if [ -e "$confdir" ] || [ -L "$confdir" ]; then
		[ -d "$confdir" ] && [ ! -L "$confdir" ] || return 0
		[ -z "$(ls -A "$confdir" 2>/dev/null)" ] || return 0
	fi
	fresh=1
}

check_existing() {
	have_cfg=0 same=0
	if [ -e "$config" ]; then
		have_cfg=1
		cfg_runner=$(json_str "$config" runner_id)
		cfg_scope=$(json_str "$config" scope_id)
		cfg_env=$(json_str "$config" environment)
		if [ -z "$cfg_runner" ] || [ -z "$cfg_scope" ]; then
			refuse_foreign "$config exists, but its runner_id and scope_id cannot be read: this host belongs to an unknown binding"
		fi
		if [ "$cfg_runner" != "$runner" ] || [ "$cfg_scope" != "$group" ] || [ "$cfg_env" != "$envname" ]; then
			refuse_foreign "this host is already configured for another runner, workspace or environment ($config); refused"
		fi
		same=1
	elif [ -e "$credentials" ] || [ -L "$credentials" ]; then
		refuse_foreign "$credentials exists but $config does not: this host belongs to an unknown binding"
	fi
	if [ "$same" = 1 ] && [ "$reenroll" = 0 ] && { [ -e "$credentials" ] || [ -L "$credentials" ]; }; then
		say "already enrolled as this runner (credential present locally); if CronHub shows it Offline, use Re-enroll"
		exit 0
	fi
}

# Re-enroll: the old credential is revoked by the re-enroll already, so a drain cannot finish. Probe, then stop.
prepare_reenroll() {
	[ "$reenroll" = 1 ] && [ "$have_cfg" = 1 ] || return 0
	if [ -x "$binary" ]; then
		probe_rc=0
		"$binary" drain --wait --timeout 0 --config "$config" </dev/null || probe_rc=$?
		case $probe_rc in
		0) ;;
		4)
			warn "WARNING: attempts are in flight. The old credential is revoked, so their results cannot be delivered: those runs end 'unknown' on the server when their lease expires, and an 'unknown' attempt blocks its runner until a manager reconciles it in CronHub. Stopping the runner anyway."
			;;
		*) die "the in-flight check failed with exit status $probe_rc; nothing was changed" ;;
		esac
	fi
	systemctl stop "$unit" </dev/null || die "could not stop $unit"
}

# Trust: with --ca-sha256 the CA certificate is fetched without checking the server, and its DER fingerprint must match.
setup_trust() {
	cacert=
	write_ca=0
	if [ -n "$ca_sha" ]; then
		fetch_insecure "$url/api/v1/cronhub/install/ca.pem" "$tmp/ca.pem" || die "could not download the CA certificate from $url"
		verify_ca "$tmp/ca.pem" || die "the CA certificate of $url does not match --ca-sha256; nothing was installed"
		cacert=$tmp/ca.pem
		write_ca=1
	elif [ "$upgrade" = 1 ] && [ -e "$ca_file" ]; then
		cacert=$ca_file
	fi
}

verify_ca() {
	[ "$(grep -c '^-----BEGIN CERTIFICATE-----' "$1" || true)" = 1 ] || return 1
	[ "$(grep -c '^-----END CERTIFICATE-----' "$1" || true)" = 1 ] || return 1
	ca_sum=$(grep -v '^-----' "$1" | tr -d '\r\n ' | base64 -d 2>/dev/null | sha256sum) || return 1
	set -- $ca_sum
	[ "${1:-}" = "$ca_sha" ]
}

download_package() {
	case $want_sha in
	*[!0-9a-f]* | '') die "this script was not rendered by a CronHub server (no package checksum); download it from the server" ;;
	esac
	[ "${#want_sha}" = 64 ] || die "this script was not rendered by a CronHub server (bad package checksum)"
	say "downloading $pkgname"
	fetch "$url/api/v1/cronhub/install/packages/$pkgname" "$tmp/$pkgname" || die "could not download $pkgname from $url"
	pkg_sum=$(sha256sum "$tmp/$pkgname") || die "could not checksum $pkgname"
	set -- $pkg_sum
	if [ "${1:-}" != "$want_sha" ]; then
		rm -f "$tmp/$pkgname"
		die "the checksum of $pkgname does not match this script; the file was discarded and nothing was installed"
	fi
	chmod 0644 "$tmp/$pkgname"
}

# check_dir: an existing directory this script writes into as root must be a real directory that only root can write.
check_dir() {
	[ -e "$1" ] || [ -L "$1" ] || return 0
	if [ -L "$1" ] || [ ! -d "$1" ] || [ ! -O "$1" ] ||
		[ -n "$(find "$1" -prune \( -perm -020 -o -perm -002 \) -print 2>/dev/null)" ]; then
		die "$1 is not a real directory that only root can write (a link, another owner, or writable by others); refused"
	fi
}

check_confdir() {
	check_dir "$confdir"
}

# check_libexec: --smoke-task writes report-v1 into $libexec, and the catalog then runs it. Every existing directory from
# there up to and including $localdir is checked, because whoever can write to one of them can replace what is below it
# ($libexec often does not exist yet, so the first one that does is usually /usr/local). This runs before anything is
# installed.
check_libexec() {
	[ "$smoke" = 1 ] || return 0
	cl_dir=$libexec
	while [ -n "$cl_dir" ] && [ "$cl_dir" != "$localdir" ] && [ "$cl_dir" != / ]; do
		check_dir "$cl_dir"
		cl_dir=${cl_dir%/*}
	done
	check_dir "$localdir"
}

ensure_confdir() {
	[ -d "$confdir" ] || mkdir -m 0755 "$confdir" || die "could not create $confdir"
}

# safe_write DEST MODE writes standard input to DEST through DEST.new without following a link planted there: the old
# name is removed and the new one is created exclusively (noclobber), then renamed over DEST.
safe_write() {
	sw_tmp=$1.new
	rm -f "$sw_tmp"
	( set -C; cat > "$sw_tmp" ) || die "could not write $sw_tmp"
	chmod "$2" "$sw_tmp"
	mv -f "$sw_tmp" "$1"
}

write_ca_file() {
	[ "$write_ca" = 1 ] || return 0
	ensure_confdir
	safe_write "$ca_file" 0644 < "$tmp/ca.pem"
	wrote_ca=1
}

# config_text SMOKE prints runner.json; SMOKE=1 adds the bundled smoke task.
config_text() {
	printf '{\n'
	printf '  "server": "%s",\n' "$url"
	printf '  "runner_id": "%s",\n' "$runner"
	printf '  "scope_id": "%s",\n' "$group"
	printf '  "environment": "%s",\n' "$envname"
	printf '  "state_dir": "%s",\n' "$statedir"
	printf '  "poll_seconds": 2,\n'
	printf '  "log_limit_bytes": 16384,\n'
	if [ "$write_ca" = 1 ]; then
		printf '  "ca_file": "%s",\n' "$ca_file"
	fi
	# Always the launcher model: `setup` (postinst step 1) installs the task launcher units only when runner.json asks for
	# the launcher (catalog entries, managed scripts or root, or catalog_exec), and the Phase 2 flip that Phase 3 builds
	# on refuses a host without them. With tasks: [] and no pin, a fresh host stayed on Phase 1.
	printf '  "execution": {\n    "catalog_exec": "launcher"\n  },\n'
	if [ "$1" = 1 ]; then
		printf '  "tasks": [\n    {\n'
		printf '      "id": "report.health",\n      "version": "1.0.0",\n      "policy_id": "report-readonly",\n      "policy_version": "1.0.0",\n'
		printf '      "executable": "%s/report-v1",\n      "working_directory": "/",\n      "uid": 65534,\n      "gid": 65534,\n' "$libexec"
		printf '      "timeout_seconds": 5,\n      "capture_output": true\n    }\n  ]\n'
	else
		printf '  "tasks": []\n'
	fi
	printf '}\n'
}

# runner.json: kept as it is when the host already has one for this runner. The smoke task is added later (see
# install_smoke): postinst's Phase 3 check refuses a catalog entry whose executable is not installed yet, so the file
# is written with tasks: [] first. A re-run that finds exactly that file finishes the job.
write_config() {
	smoke_pending=0
	if [ "$have_cfg" = 1 ]; then
		say "keeping the existing $config"
		if [ "$smoke" = 1 ]; then
			if [ "$(cat "$config")" = "$(config_text 0)" ]; then
				smoke_pending=1
			else
				warn "--smoke-task ignored: $config already exists"
			fi
		fi
		return 0
	fi
	ensure_confdir
	config_text 0 | safe_write "$config" 0644
	wrote_config=1
	smoke_pending=$smoke
}

# The marker that tells the package's post-install script this host is fresh: the machine id on its first line.
write_marker() {
	[ "$fresh" = 1 ] || return 0
	mid=$(sed -n 1p "$machine_id_file" 2>/dev/null || true)
	[ -n "$mid" ] || return 0
	ensure_confdir
	printf '%s\n' "$mid" | safe_write "$fresh_marker" 0644
}

install_package() {
	if [ "$installed_version" = "$want_version" ]; then
		if [ -e "$failed_marker" ]; then
			die "the post-install script of the installed package failed earlier (status $(cat "$failed_marker" 2>/dev/null || echo unknown)); fix the cause, then reinstall from the package file (download $pkgname again from $url/api/v1/cronhub/install/packages/$pkgname, then 'dnf reinstall ./$pkgname' or 'apt-get install --reinstall ./$pkgname'; a package installed from a local file is in no repository, so 'dnf reinstall webkit-runner' cannot find it) or run the installed post-install script, then run this command again"
		fi
		say "webkit-runner $want_version is already installed"
		return 0
	fi
	say "installing $pkgname"
	rm -f "$failed_marker" 2>/dev/null || true
	if [ "$family" = deb ]; then
		DEBIAN_FRONTEND=noninteractive apt-get install -y "$tmp/$pkgname" </dev/null || die "apt-get could not install $pkgname; a retry is no longer a fresh host, so it takes one privilege phase per release"
	else
		dnf install -y "$tmp/$pkgname" </dev/null || die "dnf could not install $pkgname; a retry is no longer a fresh host, so it takes one privilege phase per release"
	fi
	# rpm reports success when the post-install script fails; the script leaves this marker.
	if [ -e "$failed_marker" ]; then
		die "the package's post-install script failed (status $(cat "$failed_marker" 2>/dev/null || echo unknown)); see the output above. Nothing was enrolled or started"
	fi
}

selinux_contexts() {
	command -v getenforce >/dev/null 2>&1 || return 0
	mode=$(getenforce 2>/dev/null </dev/null) || return 0
	case $mode in
	Enforcing | Permissive) ;;
	*) return 0 ;;
	esac
	command -v restorecon >/dev/null 2>&1 || { warn "SELinux is enabled but restorecon is missing; check the contexts of $confdir"; return 0; }
	for f in "${wrote_config:+$config}" "${wrote_ca:+$ca_file}" "${wrote_smoke:+$libexec}"; do
		[ -z "$f" ] || restorecon -RF "$f" </dev/null || warn "restorecon failed for $f"
	done
}

# install_smoke copies report-v1, and only then rewrites runner.json with the task, so that a missing file leaves a
# configuration that names no task (a re-run with --smoke-task then tries again).
install_smoke() {
	[ "$smoke_pending" = 1 ] || return 0
	[ -f "$smoke_src" ] || die "the package did not install $smoke_src (--smoke-task); runner.json was not changed"
	mkdir -p "$libexec" || die "could not create $libexec"
	safe_write "$libexec/report-v1" 0755 < "$smoke_src"
	config_text 1 | safe_write "$config" 0644
	wrote_smoke=1
	wrote_config=1
}

enroll() {
	say "enrolling runner $runner"
	enroll_rc=0
	printf '%s\n' "$token" | "$binary" enroll --token - --config "$config" || enroll_rc=$?
	token=
	if [ "$enroll_rc" != 0 ]; then
		cat >&2 <<MSG
install.sh: enrollment failed (exit status $enroll_rc). The server answers every refusal the same way, so the cause is one of:
  - the token expired (it is valid for 10 minutes) or was already used;
  - the binding was revoked or re-enrolled since this command was made, or the workspace was deleted;
  - the plugin is disabled or pending approval;
  - --url is not the TLS endpoint of the Webkit server itself (a proxy that ends TLS does not work).
The package and $config stay in place and the runner was not started. Use Re-enroll in CronHub (or register the runner
again if the workspace is gone) and run the new command.
MSG
		if [ "$reenroll" = 1 ]; then
			systemctl disable --now "$unit" </dev/null || true
		fi
		exit 1
	fi
}

# The Phase 3 promise, checked on the running process (the same rule as the package's post-install script): the uid of
# the runner user in all four ids, no capability, and no group but its own.
verify_runner_process() {
	want_uid=$(id -u "$runner_user" 2>/dev/null) || want_uid=
	want_gid=$(id -g "$runner_user" 2>/dev/null) || want_gid=
	case $want_uid in
	'' | *[!0-9]*) warn "cannot verify the runner process: the user $runner_user has no uid"; return 1 ;;
	esac
	pid=$(systemctl show -p MainPID --value "$unit" 2>/dev/null </dev/null) || pid=
	case $pid in
	'' | 0 | *[!0-9]*) warn "$unit has no main process, so the runner process cannot be verified"; return 1 ;;
	esac
	if [ ! -r "$proc_root/$pid/status" ]; then
		warn "cannot read $proc_root/$pid/status: the runner process is gone"
		return 1
	fi
	got_uid= got_cap= got_groups= seen_groups=0
	while read -r key rest; do
		case $key in
		Uid:) got_uid=$rest ;;
		CapEff:) got_cap=$rest ;;
		Groups:) got_groups=$rest; seen_groups=1 ;;
		esac
	done < "$proc_root/$pid/status" || true
	bad=
	# shellcheck disable=SC2086
	set -- $got_uid
	if [ "$#" != 4 ] || [ "$1" != "$want_uid" ] || [ "$2" != "$want_uid" ] || [ "$3" != "$want_uid" ] || [ "$4" != "$want_uid" ]; then
		bad="${bad}the process has uid '$got_uid' instead of $want_uid; "
	fi
	case $got_cap in
	'' | *[!0-9a-fA-F]* | *[1-9a-fA-F]*) bad="${bad}the process has the effective capabilities '$got_cap' instead of 0; " ;;
	esac
	if [ "$seen_groups" != 1 ]; then
		bad="${bad}the process has no Groups line; "
	else
		for g in $got_groups; do
			if [ "$g" != "$want_gid" ]; then
				bad="${bad}the process has the supplementary group $g (only $want_gid is allowed); "
			fi
		done
	fi
	if [ -n "$bad" ]; then
		warn "the runner (pid $pid) is not the unprivileged process that Phase 3 requires: $bad"
		warn "check the groups of $runner_user ('id $runner_user'; sssd or LDAP may add some)"
		return 1
	fi
	return 0
}

start_service() {
	systemctl enable --now "$unit" </dev/null || die "could not enable and start $unit; see 'systemctl status $unit'"
	tries=0
	until systemctl is-active --quiet "$unit" </dev/null; do
		tries=$((tries + 1))
		if [ "$tries" -ge 5 ]; then
			die "$unit did not stay active; see 'journalctl -u $unit'"
		fi
		sleep 1
	done
	phase=1
	if [ -e "$unitdir/$unit.d/20-runner-user.conf" ]; then
		phase=3
		if ! verify_runner_process; then
			systemctl disable --now "$unit" </dev/null || true
			die "stopped and disabled $unit: fix the cause, then start it again (or undo with '$binary setup --runner-user --undo --config $config')"
		fi
	elif [ -e "$unitdir/$unit.d/10-catalog-launcher.conf" ]; then
		phase=2
	fi
}

run_install() {
	decide_fresh
	check_existing
	check_confdir
	check_libexec
	prepare_reenroll
	setup_trust
	if [ "$installed_version" != "$want_version" ]; then
		download_package
	fi
	write_ca_file
	write_config
	write_marker
	install_package
	install_smoke
	selinux_contexts
	enroll
	start_service
	say "webkit-runner $want_version is running: runner $runner, privilege phase $phase"
	say "it shows Online in CronHub after its first accepted heartbeat"
}

run_upgrade() {
	[ -n "$installed_version" ] || die "webkit-runner is not installed on this host; use the install command of CronHub"
	if [ "$installed_version" = "$want_version" ]; then
		say "webkit-runner $want_version is already installed; nothing to do"
		return 0
	fi
	setup_trust
	download_package
	install_package
	say "webkit-runner is now $want_version; the runner restarts only when nothing is in flight (see the package output)"
}

main() {
	set +x
	tmp=
	wrote_config= wrote_ca= wrote_smoke=
	smoke_pending=0 phase=1
	exec </dev/null
	parse_args "$@"
	validate_args
	check_rendered
	umask 022
	preflight
	trap cleanup EXIT
	trap 'exit 129' HUP
	trap 'exit 130' INT
	trap 'exit 143' TERM
	tmp=$(mktemp -d "$tmpbase/webkit-runner.XXXXXX") || die "could not create a temporary directory"
	chmod 0755 "$tmp"
	if [ "$upgrade" = 1 ]; then
		run_upgrade
	else
		run_install
	fi
}

main "$@"
