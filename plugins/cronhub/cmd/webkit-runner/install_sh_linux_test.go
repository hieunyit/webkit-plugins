package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The harness of packaging/install.sh (docs/architecture/runner-oneline-install.md 11.4), in the style of
// postinst_linux_test.go. The script is rendered like the server renders it, its absolute paths are rewritten into a
// temporary root, and it runs as `sh -s -- ARGS < script` (its standard input is the script, as in `curl | sh`) with a
// PATH of stubs (curl, wget, apt-get, dnf, dpkg, dpkg-query, rpm, systemctl, id, uname, sleep, webkit-runner) and the
// real text and hash tools (sha256sum, base64, sed, ...), so the fingerprint and checksum checks really check.

const (
	installRunnerID = "1b0e3f9a-5c1d-4b7e-9a20-3d5f6a7b8c9d"
	installGroupID  = "7c41d2e8-0f3a-4a6b-8c1d-9e2f3a4b5c6d"
	installURL      = "https://cronhub.example.invalid"
	installVersion  = "0.6.0"
)

// installToken is a well-formed enrollment token with a recognisable body: it must appear nowhere but enroll's stdin.
var installToken = ("wken_" + "Tok3nSecret-" + strings.Repeat("xyz123", 8))[:5+43]

var installPlaceholders = []string{"@VERSION@", "@SHA256_DEB_AMD64@", "@SHA256_DEB_ARM64@", "@SHA256_RPM_X86_64@", "@SHA256_RPM_AARCH64@"}

type installPkg struct {
	name string
	data []byte
	sha  string
}

type installRun struct {
	t      *testing.T
	dir    string
	script string
	env    map[string]string
	pkgs   map[string]installPkg // by placeholder
	caPEM  []byte
	caSHA  string
}

func installSum(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

func installTestCA(t *testing.T) (pemBytes []byte, fingerprint string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "install.sh test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), installSum(der)
}

const installStubHead = `chk() { case "$(readlink /proc/self/fd/0)" in /dev/null) ;; *) echo "STDIN-NOT-NULL $1" >> "$LOG" ;; esac; }
envdump() { { echo "== $1"; export -p; } >> "$ENVLOG"; }
`

// installPackageStub is apt-get and dnf: it records what the script had written before the package, then "installs".
func installPackageStub(name, version string) string {
	return installStubHead + `chk ` + name + `; envdump ` + name + `
echo "` + name + ` $*" >> "$LOG"
for a; do last=$a; done
m=no; [ -e "$D/etc/fresh-install" ] && m=yes
c=no; [ -e "$D/etc/runner.json" ] && c=yes
k=no; [ -e "$D/etc/server-ca.pem" ] && k=yes
echo "pkg-state marker=$m config=$c ca=$k" >> "$LOG"
if [ "$c" = yes ]; then
	t=0; grep -q report.health "$D/etc/runner.json" && t=1
	echo "pkg-config smoke-task=$t" >> "$LOG"
fi
if [ "$m" = yes ]; then
	set -- $(ls -ln "$D/etc/fresh-install")
	echo "marker-mode $1 owner $3" >> "$LOG"
	echo "marker-body $(cat "$D/etc/fresh-install")" >> "$LOG"
fi
[ -z "$STUB_PKG_FAIL" ] || exit 100
f=${last##*/}
` + version + `
echo "$v" > "$D/pkgdb"
mkdir -p "$D/state" "$D/examples"
chmod 700 "$D/state"
[ -n "$STUB_NO_EXAMPLE" ] || echo report > "$D/examples/report-v1"
if [ "$STUB_PHASE" = 3 ]; then
	mkdir -p "$D/units/webkit-runner.service.d"
	: > "$D/units/webkit-runner.service.d/20-runner-user.conf"
elif [ "$STUB_PHASE" = 2 ]; then
	mkdir -p "$D/units/webkit-runner.service.d"
	: > "$D/units/webkit-runner.service.d/10-catalog-launcher.conf"
fi
[ -z "$STUB_RPM_POSTINST_FAIL" ] || echo 1 > "$D/failed"
exit 0
`
}

func newInstallRun(t *testing.T) *installRun {
	t.Helper()
	dir := t.TempDir()
	// The directory stands for /usr/local: only root writes it (a umask of 002 would make it group writable).
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r := &installRun{t: t, dir: dir, env: map[string]string{}, pkgs: map[string]installPkg{}}
	for _, d := range []string{"bin", "sys", "usr/local", "www/packages", "tmp", "run/systemd/system", "run/dbus", "proc"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tool := range []string{"sha256sum", "base64", "sed", "tr", "mktemp", "grep", "cat", "ls", "rm", "mkdir", "mv", "chmod", "readlink", "cp", "find", "sort"} {
		real, err := exec.LookPath(tool)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, filepath.Join(dir, "sys", tool)); err != nil {
			t.Fatal(err)
		}
	}
	stub := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	bin := func(n string) string { return filepath.Join(dir, "bin", n) }
	stub(bin("id"), `case "$1 $2" in
"-u ") echo "${STUB_EUID:-0}" ;;
"-u "*) echo 990 ;;
"-g "*) echo 990 ;;
*) exit 1 ;;
esac
`)
	stub(bin("uname"), `echo "${STUB_ARCH:-x86_64}"
`)
	stub(bin("sleep"), installStubHead+`chk sleep; echo "sleep $*" >> "$LOG"
`)
	stub(bin("dpkg"), installStubHead+`chk dpkg; echo "dpkg $*" >> "$LOG"
if [ "$1" = --compare-versions ] && [ "$3" = gt ]; then
	[ "$2" != "$4" ] && [ "$(printf '%s\n%s\n' "$2" "$4" | sort -V | sed -n '$p')" = "$2" ]
	exit $?
fi
`)
	stub(bin("dpkg-query"), installStubHead+`chk dpkg-query
[ -f "$D/pkgdb" ] || exit 1
echo "ii |$(cat "$D/pkgdb")"
`)
	stub(bin("rpm"), installStubHead+`chk rpm
[ -f "$D/pkgdb" ] || exit 1
cat "$D/pkgdb"
`)
	stub(bin("systemctl"), installStubHead+`chk systemctl; envdump systemctl
echo "systemctl $*" >> "$LOG"
case "$1" in
is-active) exit "${STUB_ACTIVE_RC:-0}" ;;
show) echo "${STUB_MAINPID-4242}" ;;
esac
exit 0
`)
	stub(bin("apt-get"), installPackageStub("apt-get", `v=${f#webkit-runner_}; v=${v%_*}`))
	stub(bin("dnf"), installPackageStub("dnf", `v=${f#webkit-runner-}; v=${v%.rpm}; v=${v%.*}`))
	// The downloaders serve $D/www (ca.pem and packages/NAME). STUB_SELFSIGNED makes them refuse a server whose
	// certificate they were told neither to ignore nor to trust.
	stub(bin("curl"), installStubHead+`chk curl; envdump curl
echo "curl $*" >> "$LOG"
out= url= trust=0
while [ $# -gt 0 ]; do
	case "$1" in
	-o) out=$2; shift ;;
	--cacert) trust=1; shift ;;
	--proto|--proto-redir) shift ;;
	-fsSLk) trust=1 ;;
	-*) ;;
	*) url=$1 ;;
	esac
	shift
done
[ -z "$STUB_SELFSIGNED" ] || [ "$trust" = 1 ] || exit 60
[ -z "$STUB_DL_FAIL" ] || exit 22
p=${url#*/api/v1/cronhub/install/}
[ -f "$WWW/$p" ] || exit 22
cp "$WWW/$p" "$out"
`)
	stub(bin("wget"), installStubHead+`chk wget; envdump wget
echo "wget $*" >> "$LOG"
out= url= trust=0
for a; do
	case "$a" in
	--ca-certificate=*|--no-check-certificate) trust=1 ;;
	esac
done
while [ $# -gt 0 ]; do
	case "$1" in
	-O) out=$2; shift ;;
	-*) ;;
	*) url=$1 ;;
	esac
	shift
done
[ -z "$STUB_SELFSIGNED" ] || [ "$trust" = 1 ] || exit 5
[ -z "$STUB_DL_FAIL" ] || exit 8
p=${url#*/api/v1/cronhub/install/}
[ -f "$WWW/$p" ] || exit 8
cp "$WWW/$p" "$out"
`)
	stub(filepath.Join(dir, "webkit-runner"), `echo "runner $*" >> "$LOG"
{ echo "== runner $1"; export -p; } >> "$ENVLOG"
case "$1" in
enroll)
	t=0; grep -q report.health "$D/etc/runner.json" && t=1
	x=no; [ -f "$D/usr/local/libexec/cronhub/report-v1" ] && x=yes
	echo "enroll-state smoke-task=$t report-v1=$x" >> "$LOG"
	cat > "$D/enroll-stdin"
	[ -z "$STUB_ENROLL_FAIL" ] || { echo "enrollment refused" >&2; exit 1; }
	: > "$D/state/credentials.json"
	;;
drain) echo "probe"; exit "${STUB_DRAIN_RC:-0}" ;;
esac
exit 0
`)
	if err := os.WriteFile(filepath.Join(dir, "machine-id"), []byte(testMachineID+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.setDistro("ubuntu", "22.04")

	// The rendered script: real hashes of small fixture files, served by the downloader stubs.
	repl := []string{"@VERSION@", installVersion}
	for ph, name := range map[string]string{
		"@SHA256_DEB_AMD64@":   "webkit-runner_" + installVersion + "-1_amd64.deb",
		"@SHA256_DEB_ARM64@":   "webkit-runner_" + installVersion + "-1_arm64.deb",
		"@SHA256_RPM_X86_64@":  "webkit-runner-" + installVersion + "-1.x86_64.rpm",
		"@SHA256_RPM_AARCH64@": "webkit-runner-" + installVersion + "-1.aarch64.rpm",
	} {
		data := []byte("fixture package " + name + "\n")
		r.pkgs[ph] = installPkg{name: name, data: data, sha: installSum(data)}
		r.servePackage(name, data)
		repl = append(repl, ph, installSum(data))
	}
	r.caPEM, r.caSHA = installTestCA(t)
	if err := os.WriteFile(filepath.Join(dir, "www", "ca.pem"), r.caPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	r.script = r.render(installTemplate(t), strings.NewReplacer(repl...))
	return r
}

func installTemplate(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("packaging/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func (r *installRun) servePackage(name string, data []byte) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, "www", "packages", name), data, 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// render fills the placeholders and rewrites the script's absolute paths into the temporary root.
func (r *installRun) render(template string, placeholders *strings.Replacer) string {
	r.t.Helper()
	script := placeholders.Replace(template)
	d := r.dir
	for old, repl := range map[string]string{
		"confdir=/etc/webkit-runner\n":                                "confdir=" + d + "/etc\n",
		"config=/etc/webkit-runner/runner.json\n":                     "config=" + d + "/etc/runner.json\n",
		"ca_file=/etc/webkit-runner/server-ca.pem\n":                  "ca_file=" + d + "/etc/server-ca.pem\n",
		"fresh_marker=/etc/webkit-runner/fresh-install\n":             "fresh_marker=" + d + "/etc/fresh-install\n",
		"statedir=/var/lib/webkit-runner\n":                           "statedir=" + d + "/state\n",
		"credentials=/var/lib/webkit-runner/credentials.json\n":       "credentials=" + d + "/state/credentials.json\n",
		"binary=/usr/local/bin/webkit-runner\n":                       "binary=" + d + "/webkit-runner\n",
		"unitdir=/etc/systemd/system\n":                               "unitdir=" + d + "/units\n",
		"osrelease=/etc/os-release\n":                                 "osrelease=" + d + "/os-release\n",
		"machine_id_file=/etc/machine-id\n":                           "machine_id_file=" + d + "/machine-id\n",
		"systemd_run=/run/systemd/system\n":                           "systemd_run=" + d + "/run/systemd/system\n",
		"dbus_run=/run/dbus\n":                                        "dbus_run=" + d + "/run/dbus\n",
		"tmpbase=/tmp\n":                                              "tmpbase=" + d + "/tmp\n",
		"localdir=/usr/local\n":                                       "localdir=" + d + "/usr/local\n",
		"libexec=/usr/local/libexec/cronhub\n":                        "libexec=" + d + "/usr/local/libexec/cronhub\n",
		"smoke_src=/usr/share/doc/webkit-runner/examples/report-v1\n": "smoke_src=" + d + "/examples/report-v1\n",
		"failed_marker=/run/webkit-runner-postinst.failed\n":          "failed_marker=" + d + "/failed\n",
		"proc_root=/proc\n":                                           "proc_root=" + d + "/proc\n",
	} {
		if !strings.Contains(script, old) {
			r.t.Fatalf("install.sh no longer has %q: update the harness", old)
		}
		script = strings.Replace(script, old, repl, 1)
	}
	// Every path must go through the variables above (or a stub): a literal path would touch the machine that runs the tests.
	absolute := regexp.MustCompile(`(^|[\s"'=(])/(usr|bin|sbin|lib|etc|opt|run|var|proc|tmp|home|root)/`)
	for n, line := range strings.Split(script, "\n") {
		if code := strings.TrimSpace(line); strings.HasPrefix(code, "#") || strings.HasPrefix(line, "confdir=") {
			continue
		}
		if absolute.MatchString(line) && !strings.HasPrefix(line, d) && !regexp.MustCompile(`^[a-z_]+=`+regexp.QuoteMeta(d)).MatchString(line) {
			r.t.Fatalf("install.sh line %d uses an absolute path the harness does not rewrite: %q", n+1, line)
		}
	}
	return script
}

func (r *installRun) setDistro(id, version string) {
	r.t.Helper()
	text := "ID=" + id + "\nVERSION_ID=\"" + version + "\"\n"
	if err := os.WriteFile(filepath.Join(r.dir, "os-release"), []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *installRun) removeTool(names ...string) {
	r.t.Helper()
	for _, n := range names {
		if err := os.Remove(filepath.Join(r.dir, "bin", n)); err != nil {
			r.t.Fatal(err)
		}
	}
}

func (r *installRun) path(rel string) string { return filepath.Join(r.dir, rel) }

func (r *installRun) write(rel, text string) {
	r.t.Helper()
	p := r.path(rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *installRun) exists(rel string) bool {
	_, err := os.Lstat(r.path(rel))
	return err == nil
}

func (r *installRun) read(rel string) string {
	r.t.Helper()
	data, err := os.ReadFile(r.path(rel))
	if err != nil {
		r.t.Fatal(err)
	}
	return string(data)
}

// seedHost makes a host that has this runner installed: the package at the served version, runner.json, and (with
// credential) an enrollment.
func (r *installRun) seedHost(credential bool) {
	r.t.Helper()
	r.write("pkgdb", installVersion+"-1\n")
	r.write("etc/runner.json", r.canonicalConfig())
	if err := os.MkdirAll(r.path("state"), 0o700); err != nil {
		r.t.Fatal(err)
	}
	if credential {
		r.write("state/credentials.json", "{}")
	}
}

// canonicalConfig is installedRunnerJSON with the temporary root's paths (the server is the one of installArgs).
func (r *installRun) canonicalConfig() string {
	return strings.ReplaceAll(installedRunnerJSON, `/var/lib/webkit-runner`, r.dir+"/state")
}

func installArgs(extra ...string) []string {
	return append([]string{"--url", installURL, "--token", installToken, "--runner", installRunnerID, "--group", installGroupID, "--env", "prod"}, extra...)
}

type installResult struct {
	rc     int
	stdout string
	stderr string
	calls  []string
}

// run feeds the script to `sh -s -- args` on standard input, as `curl | sudo sh -s -- args` does.
func (r *installRun) run(args ...string) installResult { return r.runScript(r.script, args...) }

func (r *installRun) runScript(script string, args ...string) installResult {
	r.t.Helper()
	os.Remove(r.path("log"))
	os.Remove(r.path("envlog"))
	cmd := exec.Command("sh", append([]string{"-s", "--"}, args...)...)
	cmd.Stdin = strings.NewReader(script)
	env := []string{"PATH=" + r.path("bin") + ":" + r.path("sys"), "D=" + r.dir, "LOG=" + r.path("log"), "ENVLOG=" + r.path("envlog"),
		"WWW=" + r.path("www"), "TMPDIR=" + r.path("nowhere")}
	for k, v := range r.env {
		env = append(env, k+"="+v)
	}
	cmd.Env = env
	var out, errBuf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errBuf
	res := installResult{}
	if err := cmd.Run(); err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			r.t.Fatal(err)
		}
		res.rc = ee.ExitCode()
	}
	clean := func(s string) string { return strings.ReplaceAll(s, r.dir+"/", "") }
	res.stdout, res.stderr = clean(out.String()), clean(errBuf.String())
	logText, _ := os.ReadFile(r.path("log"))
	for _, line := range strings.Split(strings.TrimSpace(string(logText)), "\n") {
		if line != "" {
			res.calls = append(res.calls, clean(line))
		}
	}
	// In every run: the token is nowhere, in the output, the calls or the environment of a child, and every child but
	// `enroll` has /dev/null for standard input (the script itself is the standard input of the shell).
	envLog, _ := os.ReadFile(r.path("envlog"))
	for _, b := range []struct{ what, text string }{{"stdout", res.stdout}, {"stderr", res.stderr}, {"the calls", strings.Join(res.calls, "\n")}, {"a child's environment", string(envLog)}} {
		if strings.Contains(b.text, installToken) || strings.Contains(b.text, installToken[5:]) {
			r.t.Fatalf("the token appears in %s:\n%s", b.what, b.text)
		}
	}
	for _, c := range res.calls {
		if strings.HasPrefix(c, "STDIN-NOT-NULL") {
			r.t.Fatalf("a child inherited the script's standard input: %s", c)
		}
	}
	// No file of the host holds the token (enroll's stdin is captured by the stub on purpose).
	_ = filepath.WalkDir(r.dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !d.Type().IsRegular() || path == r.path("enroll-stdin") {
			return nil
		}
		if data, rerr := os.ReadFile(path); rerr == nil && bytes.Contains(data, []byte(installToken[5:])) {
			r.t.Fatalf("the token is in the file %s", strings.TrimPrefix(path, r.dir+"/"))
		}
		return nil
	})
	if left, _ := os.ReadDir(r.path("tmp")); len(left) != 0 {
		r.t.Fatalf("temporary files left behind: %v", left)
	}
	if r.exists("etc/fresh-install") {
		r.t.Fatal("the fresh-install marker was not removed")
	}
	return res
}

func (res installResult) index(prefix string) int {
	for i, c := range res.calls {
		if strings.HasPrefix(c, prefix) {
			return i
		}
	}
	return -1
}

func (res installResult) count(prefix string) int {
	n := 0
	for _, c := range res.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func (res installResult) noCalls(t *testing.T) {
	t.Helper()
	if len(res.calls) != 0 {
		t.Fatalf("calls = %v, want none", res.calls)
	}
}

func (res installResult) ok(t *testing.T) {
	t.Helper()
	if res.rc != 0 {
		t.Fatalf("rc = %d\nstdout: %s\nstderr: %s\ncalls: %v", res.rc, res.stdout, res.stderr, res.calls)
	}
}

func (res installResult) fails(t *testing.T, rc int, stderr ...string) {
	t.Helper()
	if res.rc != rc {
		t.Fatalf("rc = %d, want %d\nstdout: %s\nstderr: %s\ncalls: %v", res.rc, rc, res.stdout, res.stderr, res.calls)
	}
	for _, s := range stderr {
		if !strings.Contains(res.stderr, s) {
			t.Fatalf("stderr lacks %q:\n%s", s, res.stderr)
		}
	}
}

func (res installResult) want(t *testing.T, calls ...string) {
	t.Helper()
	last := -1
	for _, c := range calls {
		i := res.index(c)
		if i < 0 {
			t.Fatalf("no call starting %q in %v", c, res.calls)
		}
		if i <= last {
			t.Fatalf("call %q is out of order in %v", c, res.calls)
		}
		last = i
	}
}

func TestInstallShPlaceholders(t *testing.T) {
	template := installTemplate(t)
	for _, ph := range installPlaceholders {
		if n := strings.Count(template, ph); n != 1 {
			t.Errorf("%s appears %d times, want exactly once", ph, n)
		}
	}
	found := regexp.MustCompile(`@[A-Z0-9_]+@`).FindAllString(template, -1)
	if len(found) != len(installPlaceholders) {
		t.Errorf("placeholders found %v, want %v", found, installPlaceholders)
	}
	if !strings.HasSuffix(strings.TrimSpace(template), "\nmain \"$@\"") {
		t.Error("main \"$@\" must be the last line, so that a truncated download runs nothing")
	}
}

func TestInstallShUnrenderedTemplateRefuses(t *testing.T) {
	r := newInstallRun(t)
	template := r.render(installTemplate(t), strings.NewReplacer())
	r.runScript(template, installArgs()...).fails(t, 1, "not rendered")
	if r.exists("etc") || r.exists("pkgdb") {
		t.Fatal("the host was changed")
	}
}

func TestInstallShTruncatedDownloadRunsNothing(t *testing.T) {
	r := newInstallRun(t)
	lines := strings.Split(r.script, "\n")
	for _, cut := range []int{len(lines) / 4, len(lines) / 2, len(lines) - 3} {
		res := r.runScript(strings.Join(lines[:cut], "\n"), installArgs()...)
		res.noCalls(t)
		if r.exists("etc") || r.exists("pkgdb") {
			t.Fatalf("a script cut at line %d changed the host", cut)
		}
	}
	// Cut in the middle of the last line.
	res := r.runScript(strings.TrimSuffix(strings.TrimSpace(r.script), ` "$@"`), installArgs()...)
	res.noCalls(t)
	if res.rc == 0 {
		t.Fatal("main without its arguments must not succeed")
	}
}

func TestInstallShRejectsBadArguments(t *testing.T) {
	r := newInstallRun(t)
	secret := "wken_SECRETSECRETSECRETSECRETSECRETSECRETSECR"
	good := map[string]string{"--url": installURL, "--token": installToken, "--runner": installRunnerID, "--group": installGroupID, "--env": "prod"}
	with := func(opt, value string) []string {
		var args []string
		for _, k := range []string{"--url", "--token", "--runner", "--group", "--env"} {
			v := good[k]
			if k == opt {
				v = value
			}
			args = append(args, k, v)
		}
		return args
	}
	cases := map[string][]string{
		"http url":              with("--url", "http://cronhub.example"),
		"url with a path":       with("--url", installURL+"/api"),
		"url with userinfo":     with("--url", "https://user@cronhub.example"),
		"url without host":      with("--url", "https://"),
		"url with a query":      with("--url", installURL+"?a=b"),
		"url with a newline":    with("--url", installURL+"\nx"),
		"runner uppercase":      with("--runner", strings.ToUpper(installRunnerID)),
		"runner short":          with("--runner", installRunnerID[:30]),
		"runner nil uuid":       with("--runner", "00000000-0000-0000-0000-000000000000"),
		"group not a uuid":      with("--group", "workspace"),
		"group with a newline":  with("--group", installGroupID+"\n"+installGroupID),
		"env leading dash":      with("--env", "-prod"),
		"env with a space":      with("--env", "pro d"),
		"env too long":          with("--env", strings.Repeat("a", 129)),
		"token wrong prefix":    with("--token", "wkmt_"+secret[5:]),
		"token too short":       with("--token", secret[:40]),
		"token too long":        with("--token", secret+"A"),
		"token bad characters":  with("--token", secret[:44]+"$?"),
		"missing token":         {"--url", installURL, "--runner", installRunnerID, "--group", installGroupID, "--env", "prod"},
		"missing value":         {"--url"},
		"unknown option":        append(with("--env", "prod"), "--tokn", secret),
		"bad pin":               append(with("--env", "prod"), "--ca-sha256", "abc"),
		"upgrade with a token":  {"--upgrade", "--url", installURL, "--token", installToken},
		"upgrade with a runner": {"--upgrade", "--url", installURL, "--runner", installRunnerID},
		"upgrade with reenroll": {"--upgrade", "--url", installURL, "--reenroll"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			res := r.run(args...)
			res.fails(t, 2, "usage:")
			res.noCalls(t)
			if strings.Contains(res.stderr, secret) || strings.Contains(res.stdout, secret) {
				t.Fatalf("a rejected value was echoed: %s", res.stderr)
			}
			if r.exists("etc") || r.exists("pkgdb") {
				t.Fatal("the host was changed")
			}
		})
	}
}

func TestInstallShRefusesUnsupportedHosts(t *testing.T) {
	cases := map[string]func(r *installRun){
		"not root":             func(r *installRun) { r.env["STUB_EUID"] = "1000" },
		"unlisted distro":      func(r *installRun) { r.setDistro("fedora", "40") },
		"ubuntu 18.04":         func(r *installRun) { r.setDistro("ubuntu", "18.04") },
		"debian 10":            func(r *installRun) { r.setDistro("debian", "10") },
		"unsupported cpu":      func(r *installRun) { r.env["STUB_ARCH"] = "armv7l" },
		"no systemd":           func(r *installRun) { _ = os.RemoveAll(r.path("run/systemd")) },
		"no system bus":        func(r *installRun) { _ = os.RemoveAll(r.path("run/dbus")) },
		"no downloader":        func(r *installRun) { r.removeTool("curl", "wget") },
		"no apt-get on ubuntu": func(r *installRun) { r.removeTool("apt-get") },
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			r := newInstallRun(t)
			setup(r)
			res := r.run(installArgs()...)
			res.fails(t, 1)
			for _, c := range []string{"apt-get", "dnf", "curl", "wget", "runner", "systemctl"} {
				if res.count(c) != 0 {
					t.Fatalf("%s was called: %v", c, res.calls)
				}
			}
			if r.exists("etc") || r.exists("pkgdb") {
				t.Fatal("the host was changed")
			}
		})
	}
}

func TestInstallShFreshInstall(t *testing.T) {
	r := newInstallRun(t)
	res := r.run(installArgs()...)
	res.ok(t)
	pkg := "webkit-runner_" + installVersion + "-1_amd64.deb"
	res.want(t, "curl -q -fsSL --proto =https --proto-redir =https -o", "apt-get install -y", "runner enroll --token - --config etc/runner.json", "systemctl enable --now webkit-runner.service", "systemctl is-active")
	if i := res.index("curl "); !strings.HasSuffix(res.calls[i], installURL+"/api/v1/cronhub/install/packages/"+pkg) {
		t.Fatalf("download call %q", res.calls[i])
	}
	if res.count("curl") != 1 || res.count("wget") != 0 {
		t.Fatalf("calls = %v", res.calls)
	}
	// runner.json (and the marker) are written before the package; nothing is pinned, so no CA file.
	res.want(t, "pkg-state marker=yes config=yes ca=no")
	if got := r.read("etc/runner.json"); got != r.canonicalConfig() {
		t.Fatalf("runner.json =\n%s\nwant\n%s", got, r.canonicalConfig())
	}
	if info, _ := os.Stat(r.path("etc/runner.json")); info.Mode().Perm() != 0o644 {
		t.Fatalf("runner.json mode %v", info.Mode().Perm())
	}
	// The token reaches enroll on standard input only, with a newline.
	if got := r.read("enroll-stdin"); got != installToken+"\n" {
		t.Fatalf("enroll stdin = %q", got)
	}
	if !strings.Contains(res.stdout, "privilege phase 1") || !strings.Contains(res.stdout, "Online") {
		t.Fatalf("summary: %s", res.stdout)
	}
	if !strings.Contains(r.read("envlog"), "== runner enroll") {
		t.Fatal("enroll was not run")
	}
	if !strings.HasSuffix(strings.TrimSpace(strings.Join(res.calls, "\n")), "systemctl is-active --quiet webkit-runner.service") {
		t.Fatalf("calls = %v", res.calls)
	}
	// The same configuration is what the runner accepts (see protocol_floor_linux_test.go).
}

func TestInstallShWgetPath(t *testing.T) {
	r := newInstallRun(t)
	r.removeTool("curl")
	res := r.run(installArgs()...)
	res.ok(t)
	if res.count("wget") != 1 || res.count("curl") != 0 {
		t.Fatalf("calls = %v", res.calls)
	}
	res.want(t, "wget --no-config -q -O", "apt-get", "runner enroll")
}

func TestInstallShPinnedCA(t *testing.T) {
	for name, pin := range map[string]func(string) string{
		"lower hex": func(s string) string { return s },
		"upper hex": strings.ToUpper,
		"colons": func(s string) string {
			var parts []string
			for i := 0; i < len(s); i += 2 {
				parts = append(parts, s[i:i+2])
			}
			return strings.ToUpper(strings.Join(parts, ":"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newInstallRun(t)
			r.env["STUB_SELFSIGNED"] = "1"
			res := r.run(installArgs("--ca-sha256", pin(r.caSHA))...)
			res.ok(t)
			// The CA is fetched without checking the server; every download after it trusts the pinned CA only.
			first, second := res.calls[res.index("curl")], ""
			for _, c := range res.calls[res.index("curl")+1:] {
				if strings.HasPrefix(c, "curl") {
					second = c
					break
				}
			}
			if !strings.Contains(first, "-q -fsSLk") || !strings.HasSuffix(first, "/install/ca.pem") {
				t.Fatalf("first fetch %q", first)
			}
			if !strings.Contains(second, "--cacert") || strings.Contains(second, "-k") || !strings.Contains(second, "/install/packages/") {
				t.Fatalf("package fetch %q", second)
			}
			res.want(t, "pkg-state marker=yes config=yes ca=yes")
			if r.read("etc/server-ca.pem") != string(r.caPEM) {
				t.Fatal("the CA file is not the pinned certificate")
			}
			if info, _ := os.Stat(r.path("etc/server-ca.pem")); info.Mode().Perm() != 0o644 {
				t.Fatalf("server-ca.pem mode %v", info.Mode().Perm())
			}
			// ca_file goes before tasks, after log_limit_bytes.
			want := strings.Replace(r.canonicalConfig(), "  \"tasks\": []", "  \"ca_file\": \""+r.dir+"/etc/server-ca.pem\",\n  \"tasks\": []", 1)
			if got := r.read("etc/runner.json"); got != want {
				t.Fatalf("runner.json =\n%s\nwant\n%s", got, want)
			}
		})
	}
}

func TestInstallShPinnedCAWithWget(t *testing.T) {
	r := newInstallRun(t)
	r.removeTool("curl")
	r.env["STUB_SELFSIGNED"] = "1"
	res := r.run(installArgs("--ca-sha256", r.caSHA)...)
	res.ok(t)
	first := res.index("wget")
	if !strings.Contains(res.calls[first], "--no-check-certificate") || !strings.HasSuffix(res.calls[first], "/install/ca.pem") {
		t.Fatalf("first fetch %q", res.calls[first])
	}
	packages := 0
	for _, c := range res.calls[first+1:] {
		if !strings.HasPrefix(c, "wget") {
			continue
		}
		if strings.Contains(c, "--no-check-certificate") {
			t.Fatalf("a fetch after ca.pem ignores the certificate: %q", c)
		}
		if strings.Contains(c, "/install/packages/") {
			packages++
			if !strings.Contains(c, "--ca-certificate=") {
				t.Fatalf("the package fetch does not use the pinned CA: %q", c)
			}
		}
	}
	if packages != 1 {
		t.Fatalf("package fetches = %d: %v", packages, res.calls)
	}
}

func TestInstallShPinMismatchInstallsNothing(t *testing.T) {
	r := newInstallRun(t)
	wrong := strings.Repeat("0", 64)
	res := r.run(installArgs("--ca-sha256", wrong)...)
	res.fails(t, 1, "does not match --ca-sha256")
	if res.count("apt-get") != 0 || r.exists("etc") || r.exists("pkgdb") {
		t.Fatalf("calls %v, etc exists %v", res.calls, r.exists("etc"))
	}
	// A CA file with two certificates is not the pinned one either.
	r.write("www/ca.pem", string(r.caPEM)+string(r.caPEM))
	r.run(installArgs("--ca-sha256", r.caSHA)...).fails(t, 1, "does not match --ca-sha256")
}

func TestInstallShPackageHashMismatchInstallsNothing(t *testing.T) {
	r := newInstallRun(t)
	r.servePackage("webkit-runner_"+installVersion+"-1_amd64.deb", []byte("tampered\n"))
	res := r.run(installArgs()...)
	res.fails(t, 1, "checksum")
	if res.count("apt-get") != 0 || res.count("runner") != 0 || r.exists("etc") || r.exists("pkgdb") {
		t.Fatalf("calls %v", res.calls)
	}
}

func TestInstallShDownloadFailureInstallsNothing(t *testing.T) {
	r := newInstallRun(t)
	r.env["STUB_DL_FAIL"] = "1"
	res := r.run(installArgs()...)
	res.fails(t, 1, "could not download")
	if res.count("apt-get") != 0 || r.exists("etc") {
		t.Fatalf("calls %v", res.calls)
	}
}

func TestInstallShRerunWithALocalCredentialExitsZeroWithoutEnrolling(t *testing.T) {
	r := newInstallRun(t)
	r.seedHost(true)
	r.write("etc/fresh-install", "stale\n")
	res := r.run(installArgs()...)
	res.ok(t)
	if !strings.Contains(res.stdout, "already enrolled as this runner") || !strings.Contains(res.stdout, "Re-enroll") {
		t.Fatalf("stdout: %s", res.stdout)
	}
	res.noCalls(t)
}

func TestInstallShRefusesAForeignBinding(t *testing.T) {
	steps := []string{"drain --wait --config", "systemctl disable --now webkit-runner.service", "sudo rm ", "etc/runner.json", "credentials.json"}
	otherID := "2c1f4a0b-6d2e-4c8f-8b31-4e6a7b8c9dae"
	cases := map[string]func(r *installRun) []string{
		"another runner id":   func(r *installRun) []string { return []string{"--runner", otherID} },
		"another workspace":   func(r *installRun) []string { return []string{"--group", otherID} },
		"another environment": func(r *installRun) []string { return []string{"--env", "staging"} },
		"unreadable ids": func(r *installRun) []string {
			r.write("etc/runner.json", "{}")
			return nil
		},
		"credential without runner.json": func(r *installRun) []string {
			_ = os.Remove(r.path("etc/runner.json"))
			return nil
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			r := newInstallRun(t)
			r.seedHost(true)
			override := setup(r)
			args := installArgs()
			for i := 0; i+1 < len(override); i += 2 {
				for j := range args {
					if args[j] == override[i] {
						args[j+1] = override[i+1]
					}
				}
			}
			res := r.run(args...)
			res.fails(t, 1, steps...)
			res.noCalls(t)
		})
	}
}

func TestInstallShReenroll(t *testing.T) {
	t.Run("probe 0 stops the service and goes on", func(t *testing.T) {
		r := newInstallRun(t)
		r.seedHost(true)
		res := r.run(installArgs("--reenroll")...)
		res.ok(t)
		res.want(t, "runner drain --wait --timeout 0 --config etc/runner.json", "systemctl stop webkit-runner.service", "runner enroll", "systemctl enable --now")
		if res.count("apt-get") != 0 || res.count("curl") != 0 {
			t.Fatalf("the package is at the served version already: %v", res.calls)
		}
		if strings.Contains(res.stderr, "WARNING") {
			t.Fatalf("stderr: %s", res.stderr)
		}
		if r.read("enroll-stdin") != installToken+"\n" {
			t.Fatal("enroll did not get the token")
		}
	})
	t.Run("probe 4 warns and goes on", func(t *testing.T) {
		r := newInstallRun(t)
		r.seedHost(true)
		r.env["STUB_DRAIN_RC"] = "4"
		res := r.run(installArgs("--reenroll")...)
		res.ok(t)
		for _, s := range []string{"WARNING", "unknown", "reconciles it in CronHub"} {
			if !strings.Contains(res.stderr, s) {
				t.Fatalf("stderr lacks %q: %s", s, res.stderr)
			}
		}
		res.want(t, "runner drain", "systemctl stop webkit-runner.service", "runner enroll", "systemctl enable --now")
	})
	t.Run("any other status changes nothing", func(t *testing.T) {
		r := newInstallRun(t)
		r.seedHost(true)
		r.env["STUB_DRAIN_RC"] = "3"
		res := r.run(installArgs("--reenroll")...)
		res.fails(t, 1, "exit status 3", "nothing was changed")
		if len(res.calls) != 1 || !strings.HasPrefix(res.calls[0], "runner drain") {
			t.Fatalf("calls = %v", res.calls)
		}
	})
	t.Run("without a local install it is a plain install", func(t *testing.T) {
		r := newInstallRun(t)
		res := r.run(installArgs("--reenroll")...)
		res.ok(t)
		if res.count("runner drain") != 0 || res.count("systemctl stop") != 0 {
			t.Fatalf("calls = %v", res.calls)
		}
	})
}

func TestInstallShEnrollmentFailureKeepsTheInstallAndCanBeRepeated(t *testing.T) {
	r := newInstallRun(t)
	r.env["STUB_ENROLL_FAIL"] = "1"
	res := r.run(installArgs()...)
	res.fails(t, 1, "enrollment failed", "expired", "already used", "revoked", "workspace was deleted", "pending approval", "TLS endpoint", "Re-enroll")
	if !r.exists("pkgdb") || r.read("etc/runner.json") != r.canonicalConfig() {
		t.Fatal("the package and runner.json must stay")
	}
	if res.count("systemctl enable") != 0 || res.count("systemctl start") != 0 {
		t.Fatalf("the service must not be enabled or started: %v", res.calls)
	}
	// Every step can be repeated: the package is there, runner.json is kept as it is (even edited), and enrollment is retried.
	edited := strings.Replace(r.canonicalConfig(), `"tasks": []`, `"local_schedule": true, "tasks": []`, 1)
	r.write("etc/runner.json", edited)
	delete(r.env, "STUB_ENROLL_FAIL")
	res = r.run(installArgs()...)
	res.ok(t)
	if res.count("apt-get") != 0 || res.count("curl") != 0 {
		t.Fatalf("the installed package must not be downloaded again: %v", res.calls)
	}
	if r.read("etc/runner.json") != edited {
		t.Fatal("runner.json was rewritten")
	}
	res.want(t, "runner enroll", "systemctl enable --now")
}

func TestInstallShFreshHostMarker(t *testing.T) {
	cases := map[string]struct {
		setup  func(r *installRun)
		marker string
	}{
		"fresh host":                {func(r *installRun) {}, "yes"},
		"empty configuration dir":   {func(r *installRun) { _ = os.MkdirAll(r.path("etc"), 0o755) }, "yes"},
		"state directory exists":    {func(r *installRun) { _ = os.MkdirAll(r.path("state"), 0o700) }, "no"},
		"configuration not empty":   {func(r *installRun) { r.write("etc/other", "x") }, "no"},
		"another version installed": {func(r *installRun) { r.write("pkgdb", "0.5.0-1\n") }, "no"},
		"no machine id":             {func(r *installRun) { _ = os.Remove(r.path("machine-id")) }, "no"},
		"empty machine id":          {func(r *installRun) { r.write("machine-id", "") }, "no"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := newInstallRun(t)
			c.setup(r)
			res := r.run(installArgs()...)
			res.ok(t)
			res.want(t, "pkg-state marker="+c.marker)
			if c.marker == "yes" {
				// A regular file of mode 0644 whose first line is the machine id; the harness is not root, so the
				// owner is the caller.
				res.want(t, "marker-mode -rw-r--r-- owner ", "marker-body "+testMachineID)
			}
		})
	}
}

func TestInstallShRemovesTheMarkerOnEveryPath(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"package install fails": {"STUB_PKG_FAIL": "1"},
		"enroll fails":          {"STUB_ENROLL_FAIL": "1"},
		"service not active":    {"STUB_ACTIVE_RC": "3"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newInstallRun(t)
			for k, v := range env {
				r.env[k] = v
			}
			res := r.run(installArgs()...)
			res.fails(t, 1)
			res.want(t, "pkg-state marker=yes") // run() checks that it is gone afterwards
		})
	}
}

func TestInstallShPhase3VerifiesTheRunnerProcess(t *testing.T) {
	status := func(uid, cap, groups string) string {
		return "Name:\twebkit-runner\nUid:\t" + uid + "\nGid:\t990\t990\t990\t990\nCapEff:\t" + cap + "\nGroups:\t" + groups + "\n"
	}
	u990 := "990\t990\t990\t990"
	good := map[string]string{"no groups": status(u990, "0000000000000000", ""), "its own group": status(u990, "0", "990")}
	for name, text := range good {
		t.Run("accepts/"+name, func(t *testing.T) {
			r := newInstallRun(t)
			r.env["STUB_PHASE"] = "3"
			r.write("proc/4242/status", text)
			res := r.run(installArgs()...)
			res.ok(t)
			if !strings.Contains(res.stdout, "privilege phase 3") {
				t.Fatalf("stdout: %s", res.stdout)
			}
			res.want(t, "systemctl enable --now", "systemctl is-active", "systemctl show -p MainPID --value webkit-runner.service")
			if res.count("systemctl stop") != 0 {
				t.Fatalf("calls = %v", res.calls)
			}
		})
	}
	bad := map[string]struct{ text, why string }{
		"runs as root":     {status("0\t0\t0\t0", "0", ""), "uid"},
		"one id differs":   {status("990\t990\t990\t0", "0", ""), "uid"},
		"has a capability": {status(u990, "0000000000000400", ""), "effective capabilities"},
		"extra group":      {status(u990, "0", "990 999"), "supplementary group 999"},
		"no groups line":   {"Uid:\t" + u990 + "\nCapEff:\t0\n", "no Groups line"},
	}
	for name, c := range bad {
		t.Run("stops/"+name, func(t *testing.T) {
			r := newInstallRun(t)
			r.env["STUB_PHASE"] = "3"
			r.write("proc/4242/status", c.text)
			res := r.run(installArgs()...)
			res.fails(t, 1, c.why, "stopped and disabled webkit-runner.service")
			res.want(t, "systemctl enable --now", "systemctl show", "systemctl disable --now webkit-runner.service")
		})
	}
	t.Run("stops/no status file", func(t *testing.T) {
		r := newInstallRun(t)
		r.env["STUB_PHASE"] = "3"
		res := r.run(installArgs()...)
		res.fails(t, 1, "runner process is gone")
		res.want(t, "systemctl enable --now", "systemctl disable --now webkit-runner.service")
	})
	t.Run("stops/no main pid", func(t *testing.T) {
		r := newInstallRun(t)
		r.env["STUB_PHASE"] = "3"
		r.env["STUB_MAINPID"] = "0"
		res := r.run(installArgs()...)
		res.fails(t, 1, "no main process")
		res.want(t, "systemctl disable --now webkit-runner.service")
	})
	t.Run("phase 2 and phase 1 are not checked", func(t *testing.T) {
		for _, phase := range []string{"2", ""} {
			r := newInstallRun(t)
			r.env["STUB_PHASE"] = phase
			res := r.run(installArgs()...)
			res.ok(t)
			if res.count("systemctl show") != 0 {
				t.Fatalf("calls = %v", res.calls)
			}
		}
	})
}

func TestInstallShDistributionsAndArchitectures(t *testing.T) {
	cases := []struct {
		id, version, arch, pkg, tool string
	}{
		{"ubuntu", "20.04", "x86_64", "webkit-runner_0.6.0-1_amd64.deb", "apt-get"},
		{"debian", "12", "aarch64", "webkit-runner_0.6.0-1_arm64.deb", "apt-get"},
		{"rocky", "9.3", "x86_64", "webkit-runner-0.6.0-1.x86_64.rpm", "dnf"},
		{"rocky", "8", "aarch64", "webkit-runner-0.6.0-1.aarch64.rpm", "dnf"},
	}
	for _, c := range cases {
		t.Run(c.id+c.version+"/"+c.arch, func(t *testing.T) {
			r := newInstallRun(t)
			r.setDistro(c.id, c.version)
			r.env["STUB_ARCH"] = c.arch
			res := r.run(installArgs()...)
			res.ok(t)
			if i := res.index("curl"); !strings.HasSuffix(res.calls[i], "/packages/"+c.pkg) {
				t.Fatalf("download %q", res.calls[i])
			}
			if res.count(c.tool+" install -y") != 1 {
				t.Fatalf("calls = %v", res.calls)
			}
		})
	}
}

func TestInstallShRpmPostinstFailureStopsTheInstall(t *testing.T) {
	r := newInstallRun(t)
	r.setDistro("rocky", "9")
	r.env["STUB_RPM_POSTINST_FAIL"] = "1"
	res := r.run(installArgs()...)
	res.fails(t, 1, "post-install script failed")
	if res.count("runner enroll") != 0 || res.count("systemctl enable") != 0 {
		t.Fatalf("calls = %v", res.calls)
	}
}

func TestInstallShSELinuxContexts(t *testing.T) {
	for mode, restored := range map[string]bool{"Enforcing": true, "Permissive": true, "Disabled": false} {
		t.Run(mode, func(t *testing.T) {
			r := newInstallRun(t)
			if err := os.WriteFile(r.path("bin/getenforce"), []byte("#!/bin/sh\necho "+mode+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(r.path("bin/restorecon"), []byte("#!/bin/sh\necho \"restorecon $*\" >> \"$LOG\"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			res := r.run(installArgs()...)
			res.ok(t)
			if restored {
				res.want(t, "apt-get", "restorecon -RF etc/runner.json", "runner enroll")
			} else if res.count("restorecon") != 0 {
				t.Fatalf("calls = %v", res.calls)
			}
		})
	}
}

func TestInstallShSmokeTask(t *testing.T) {
	r := newInstallRun(t)
	res := r.run(installArgs("--smoke-task")...)
	res.ok(t)
	// The package is installed while runner.json names no task (postinst's Phase 3 check refuses a task whose executable
	// is missing); report-v1 is copied, then runner.json gets the task, and only then is the runner enrolled.
	res.want(t, "pkg-config smoke-task=0", "enroll-state smoke-task=1 report-v1=yes")
	text := strings.ReplaceAll(r.read("etc/runner.json"), r.dir, "")
	for _, s := range []string{`"catalog_exec": "launcher"`, `"id": "report.health"`, `"policy_id": "report-readonly"`, `/usr/local/libexec/cronhub/report-v1"`} {
		if !strings.Contains(text, s) {
			t.Fatalf("runner.json lacks %s:\n%s", s, text)
		}
	}
	var cfg config
	if err := decodeJSON(strings.NewReader(strings.ReplaceAll(r.read("etc/runner.json"), r.dir+"/usr/local/libexec/cronhub", "/usr/local/libexec/cronhub")), &cfg); err != nil {
		t.Fatal(err)
	}
	cfg.StateDir = "/var/lib/webkit-runner"
	if err := cfg.validate(); err != nil {
		t.Fatalf("the smoke configuration does not validate: %v", err)
	}
	info, err := os.Stat(r.path("usr/local/libexec/cronhub/report-v1"))
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("report-v1: %v, %v", info, err)
	}
}

func TestInstallShSmokeTaskNeedsTheInstalledFile(t *testing.T) {
	r := newInstallRun(t)
	r.env["STUB_NO_EXAMPLE"] = "1"
	res := r.run(installArgs("--smoke-task")...)
	res.fails(t, 1, "report-v1", "runner.json was not changed")
	if r.read("etc/runner.json") != r.canonicalConfig() || res.count("runner enroll") != 0 || r.exists("usr/local/libexec") {
		t.Fatalf("the configuration must still name no task: %v", res.calls)
	}
	// A re-run with the file present finishes the job, though runner.json exists already.
	delete(r.env, "STUB_NO_EXAMPLE")
	r.write("examples/report-v1", "report\n")
	res = r.run(installArgs("--smoke-task")...)
	res.ok(t)
	res.want(t, "enroll-state smoke-task=1 report-v1=yes")
	// An edited runner.json is never rewritten.
	r2 := newInstallRun(t)
	r2.seedHost(false)
	edited := strings.Replace(r2.canonicalConfig(), `"tasks": []`, `"local_schedule": true, "tasks": []`, 1)
	r2.write("etc/runner.json", edited)
	res = r2.run(installArgs("--smoke-task")...)
	res.ok(t)
	if r2.read("etc/runner.json") != edited || !strings.Contains(res.stderr, "--smoke-task ignored") {
		t.Fatal("an edited runner.json must be kept")
	}
}

func TestInstallShUpgrade(t *testing.T) {
	up := []string{"--upgrade", "--url", installURL}
	t.Run("installs the served version, enrolls and starts nothing", func(t *testing.T) {
		r := newInstallRun(t)
		r.seedHost(true)
		r.write("pkgdb", "0.5.0-1\n")
		res := r.run(up...)
		res.ok(t)
		res.want(t, "curl", "apt-get install -y")
		for _, c := range []string{"runner", "systemctl"} {
			if res.count(c) != 0 {
				t.Fatalf("calls = %v", res.calls)
			}
		}
		if r.read("etc/runner.json") != r.canonicalConfig() {
			t.Fatal("runner.json changed")
		}
	})
	t.Run("already current", func(t *testing.T) {
		r := newInstallRun(t)
		r.seedHost(true)
		res := r.run(up...)
		res.ok(t)
		res.noCalls(t)
	})
	t.Run("not installed", func(t *testing.T) {
		r := newInstallRun(t)
		r.run(up...).fails(t, 1, "not installed")
	})
	t.Run("pinned CA", func(t *testing.T) {
		r := newInstallRun(t)
		r.seedHost(true)
		r.write("pkgdb", "0.5.0-1\n")
		r.env["STUB_SELFSIGNED"] = "1"
		res := r.run(append(up, "--ca-sha256", r.caSHA)...)
		res.ok(t)
		res.want(t, "curl -q -fsSLk", "curl -q -fsSL --proto =https --proto-redir =https --cacert", "apt-get")
	})
	t.Run("existing CA file", func(t *testing.T) {
		r := newInstallRun(t)
		r.seedHost(true)
		r.write("pkgdb", "0.5.0-1\n")
		r.write("etc/server-ca.pem", string(r.caPEM))
		r.env["STUB_SELFSIGNED"] = "1"
		res := r.run(up...)
		res.ok(t)
		if !strings.Contains(res.calls[res.index("curl")], "--cacert etc/server-ca.pem") {
			t.Fatalf("calls = %v", res.calls)
		}
	})
}

func TestInstallShRpmReRunAfterAFailedPostinst(t *testing.T) {
	for _, family := range []string{"rocky", "ubuntu"} {
		r := newInstallRun(t)
		if family == "rocky" {
			r.setDistro("rocky", "9")
		}
		r.seedHost(false)
		r.write("failed", "1\n")
		res := r.run(installArgs()...)
		res.fails(t, 1, "failed earlier", "reinstall ./webkit-runner", "cannot find it", "/api/v1/cronhub/install/packages/webkit-runner")
		if res.count("runner enroll") != 0 || res.count("systemctl enable") != 0 {
			t.Fatalf("calls = %v", res.calls)
		}
	}
}

func TestInstallShDisablesTheServiceWhenItMustStopIt(t *testing.T) {
	t.Run("failed Phase 3 check", func(t *testing.T) {
		r := newInstallRun(t)
		r.env["STUB_PHASE"] = "3"
		r.write("proc/4242/status", "Uid:\t0\t0\t0\t0\nCapEff:\t0\nGroups:\t\n")
		res := r.run(installArgs()...)
		res.fails(t, 1, "stopped and disabled")
		res.want(t, "systemctl enable --now", "systemctl disable --now webkit-runner.service")
	})
	t.Run("enrollment fails on a re-enroll", func(t *testing.T) {
		r := newInstallRun(t)
		r.seedHost(true)
		r.env["STUB_ENROLL_FAIL"] = "1"
		res := r.run(installArgs("--reenroll")...)
		res.fails(t, 1, "enrollment failed")
		res.want(t, "systemctl stop webkit-runner.service", "runner enroll", "systemctl disable --now webkit-runner.service")
	})
	t.Run("a first install never enabled it", func(t *testing.T) {
		r := newInstallRun(t)
		r.env["STUB_ENROLL_FAIL"] = "1"
		res := r.run(installArgs()...)
		res.fails(t, 1)
		if res.count("systemctl") != 0 {
			t.Fatalf("calls = %v", res.calls)
		}
	})
}

func TestInstallShRefusesAnUnsafeConfigurationDirectory(t *testing.T) {
	cases := map[string]func(r *installRun){
		"a link": func(r *installRun) {
			r.write("elsewhere/x", "")
			_ = os.Remove(r.path("elsewhere/x"))
			if err := os.Symlink(r.path("elsewhere"), r.path("etc")); err != nil {
				t.Fatal(err)
			}
		},
		"group writable": func(r *installRun) {
			_ = os.MkdirAll(r.path("etc"), 0o755)
			_ = os.Chmod(r.path("etc"), 0o775)
		},
		"world writable": func(r *installRun) {
			_ = os.MkdirAll(r.path("etc"), 0o755)
			_ = os.Chmod(r.path("etc"), 0o757)
		},
		"a file": func(r *installRun) { r.write("etc", "x") },
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			r := newInstallRun(t)
			setup(r)
			res := r.run(installArgs()...)
			res.fails(t, 1, "only root can write")
			if res.count("apt-get") != 0 || r.exists("pkgdb") || r.exists("elsewhere/runner.json") {
				t.Fatalf("calls = %v", res.calls)
			}
			if entries, _ := os.ReadDir(r.path("etc")); len(entries) != 0 && name != "a file" {
				t.Fatalf("files written into the directory: %v", entries)
			}
		})
	}
}

func TestInstallShRefusesAnUnsafeSmokeDirectory(t *testing.T) {
	const lib = "usr/local/libexec" // the parent of libexec; usr/local is the first directory that exists on a stock host
	mk := func(r *installRun, dir string, mode os.FileMode) {
		_ = os.MkdirAll(r.path(dir), 0o755)
		if err := os.Chmod(r.path(dir), mode); err != nil {
			t.Fatal(err)
		}
	}
	cases := map[string]func(r *installRun){
		"usr/local group writable, libexec absent": func(r *installRun) { mk(r, "usr/local", 0o775) },
		"usr/local world writable, libexec absent": func(r *installRun) { mk(r, "usr/local", 0o757) },
		"usr/local a link": func(r *installRun) {
			r.write("elsewhere/x", "")
			_ = os.Remove(r.path("usr/local"))
			if err := os.Symlink(r.path("elsewhere"), r.path("usr/local")); err != nil {
				t.Fatal(err)
			}
		},
		"libexec parent group writable": func(r *installRun) { mk(r, lib, 0o775) },
		"libexec parent world writable": func(r *installRun) { mk(r, lib, 0o757) },
		"libexec group writable":        func(r *installRun) { mk(r, lib+"/cronhub", 0o775) },
		"libexec world writable":        func(r *installRun) { mk(r, lib+"/cronhub", 0o757) },
		"libexec a link": func(r *installRun) {
			r.write("elsewhere/x", "")
			mk(r, lib, 0o755)
			if err := os.Symlink(r.path("elsewhere"), r.path(lib+"/cronhub")); err != nil {
				t.Fatal(err)
			}
		},
		"libexec a file": func(r *installRun) { mk(r, lib, 0o755); r.write(lib+"/cronhub", "x") },
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			r := newInstallRun(t)
			setup(r)
			res := r.run(installArgs("--smoke-task")...)
			res.fails(t, 1, "only root can write")
			// Refused before anything is installed, enrolled or written.
			if res.count("apt-get") != 0 || res.count("runner enroll") != 0 || r.exists("pkgdb") || r.exists("etc/runner.json") || r.exists(lib+"/cronhub/report-v1") {
				t.Fatalf("calls = %v", res.calls)
			}
		})
	}
	t.Run("without --smoke-task the smoke directories are not looked at", func(t *testing.T) {
		r := newInstallRun(t)
		mk(r, "usr/local", 0o777)
		r.run(installArgs()...).ok(t)
	})
	t.Run("a stock layout passes", func(t *testing.T) {
		r := newInstallRun(t)
		r.run(installArgs("--smoke-task")...).ok(t)
	})
}

func TestInstallShDoesNotFollowPlantedLinks(t *testing.T) {
	r := newInstallRun(t)
	victim := r.path("victim")
	r.write("victim", "keep\n")
	if err := os.MkdirAll(r.path("etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"runner.json.new", "server-ca.pem.new"} {
		if err := os.Symlink(victim, r.path("etc/"+n)); err != nil {
			t.Fatal(err)
		}
	}
	res := r.run(installArgs()...)
	res.ok(t)
	if got, _ := os.ReadFile(victim); string(got) != "keep\n" {
		t.Fatalf("a planted link was followed: %q", got)
	}
	if r.read("etc/runner.json") != r.canonicalConfig() {
		t.Fatal("runner.json is wrong")
	}
}

func TestInstallShRefusesToDowngrade(t *testing.T) {
	for _, family := range []string{"ubuntu", "rocky"} {
		for _, args := range [][]string{installArgs(), {"--upgrade", "--url", installURL}} {
			r := newInstallRun(t)
			if family == "rocky" {
				r.setDistro("rocky", "9")
			}
			r.seedHost(true)
			r.write("pkgdb", "0.10.0-1\n")
			res := r.run(args...)
			res.fails(t, 1, "newer than the 0.6.0-1")
			if res.count("apt-get") != 0 || res.count("dnf") != 0 || res.count("curl") != 0 {
				t.Fatalf("calls = %v", res.calls)
			}
		}
	}
	// An older one is upgraded (0.5.0-1 < 0.6.0-1; 0.6.0~rc1-1 < 0.6.0-1 too).
	for _, old := range []string{"0.5.0-1", "0.6.0~rc1-1", "0.2.0-1"} {
		r := newInstallRun(t)
		r.seedHost(true)
		r.write("pkgdb", old+"\n")
		r.run("--upgrade", "--url", installURL).ok(t)
	}
}
