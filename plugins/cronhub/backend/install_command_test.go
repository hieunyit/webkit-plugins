package backend

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The one-line commands are built in the browser (frontend/src/lib/installCommand.ts). Its vitest asserts these exact
// strings; this test hands the same strings to a real POSIX shell: they parse, a matching pin reaches install.sh
// through the verified CA, and a wrong pin stops silently with status 1 before install.sh is fetched or anything runs
// as root. install.sh is downloaded to a file that sudo then runs (no pipe), so a failed download, including a server
// that serves another CA, ends the command with a non-zero status and sudo never runs. curl, wget and sudo are stubs.

type installCommandFixture struct {
	Pin      string            `json:"pin"`
	Commands map[string]string `json:"commands"`
}

func loadInstallCommandFixture(t *testing.T) installCommandFixture {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "frontend", "src", "testing", "installCommands.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f installCommandFixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestInstallCommandsParseInPOSIXShells(t *testing.T) {
	f := loadInstallCommandFixture(t)
	for _, shell := range []string{"sh", "dash"} {
		bin, err := exec.LookPath(shell)
		if err != nil {
			t.Logf("%s not installed, skipped", shell)
			continue
		}
		for name, cmd := range f.Commands {
			if out, err := exec.Command(bin, "-n", "-c", cmd).CombinedOutput(); err != nil {
				t.Errorf("%s -n on %s: %v\n%s", shell, name, err, out)
			}
		}
	}
}

func TestInstallPinnedCommandStopsBeforeInstallShOnAWrongPin(t *testing.T) {
	f := loadInstallCommandFixture(t)
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	for _, tool := range []string{"sed", "base64", "sha256sum", "cut", "mktemp"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("no %s", tool)
		}
	}
	der := []byte("not really a certificate, only its DER bytes matter")
	sum := sha256.Sum256(der)
	goodPin := hex.EncodeToString(sum[:])
	caPEM := "-----BEGIN CERTIFICATE-----\n" + base64.StdEncoding.EncodeToString(der) + "\n-----END CERTIFICATE-----\n"

	setup := func(t *testing.T) string {
		dir := t.TempDir()
		write := func(name, body string, mode os.FileMode) {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), mode); err != nil {
				t.Fatal(err)
			}
		}
		write("ca.pem", caPEM, 0o644)
		// A request for ca.pem copies the fixture to the -o/-O target. One for install.sh is recorded and served as an
		// installer that writes its arguments to a file, or fails like curl -f when the fail-install file exists.
		stub := `#!/bin/sh
out=""; prev=""; ca=""; inst=""
for a in "$@"; do
  case "$prev" in -o|-O) out="$a" ;; esac
  prev="$a"
  case "$a" in */install/ca.pem) ca=1 ;; */install.sh) inst=1 ;; esac
done
if [ -n "$ca" ]; then [ -n "$out" ] && cp "` + dir + `/ca.pem" "$out"; exit 0; fi
if [ -n "$inst" ]; then
  echo "$0 $*" >> "` + dir + `/installsh-fetched"
  [ -e "` + dir + `/fail-install" ] && exit 22
  echo 'echo "$@" > "` + dir + `/installer-ran"' > "$out"; exit 0
fi
exit 9
`
		write("curl", stub, 0o755)
		write("wget", stub, 0o755)
		write("sudo", "#!/bin/sh\necho \"$*\" > \""+dir+"/sudo-args\"\nexec \"$@\"\n", 0o755)
		return dir
	}
	run := func(dir, cmd string) (int, string) {
		c := exec.Command(sh, "-c", cmd)
		c.Env = []string{"PATH=" + dir + ":/usr/bin:/bin", "TMPDIR=" + dir}
		out, err := c.CombinedOutput()
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode(), string(out)
		}
		if err != nil {
			t.Fatal(err)
		}
		return 0, string(out)
	}
	exists := func(dir, name string) bool { _, err := os.Stat(filepath.Join(dir, name)); return err == nil }

	for _, name := range []string{"curlPinned", "wgetPinned", "curlPinnedReenroll"} {
		t.Run(name+" with a matching pin installs through the verified CA", func(t *testing.T) {
			dir := setup(t)
			code, out := run(dir, strings.ReplaceAll(f.Commands[name], f.Pin, goodPin))
			if code != 0 || out != "" {
				t.Fatalf("exit %d, output %q", code, out)
			}
			if _, err := os.Stat(filepath.Join(dir, "installer-ran")); err != nil {
				t.Fatalf("the downloaded installer was not run: %v", err)
			}
			got, err := os.ReadFile(filepath.Join(dir, "installsh-fetched"))
			if err != nil || !(strings.Contains(string(got), "--cacert") || strings.Contains(string(got), "--ca-certificate=")) {
				t.Fatalf("install.sh was not fetched with the CA: %q %v", got, err)
			}
			args, _ := os.ReadFile(filepath.Join(dir, "sudo-args"))
			if strings.HasSuffix(name, "Reenroll") && !strings.Contains(string(args), "--reenroll") {
				t.Fatalf("--reenroll did not reach the installer: %q", args)
			}
			if !strings.Contains(string(args), "--ca-sha256 "+goodPin) {
				t.Fatalf("sudo args %q", args)
			}
		})
		t.Run(name+" with a wrong pin stops with status 1 before install.sh", func(t *testing.T) {
			dir := setup(t)
			code, out := run(dir, f.Commands[name])
			if code != 1 || out != "" {
				t.Fatalf("exit %d, output %q: want a silent status 1", code, out)
			}
			if exists(dir, "installsh-fetched") || exists(dir, "sudo-args") {
				t.Fatal("install.sh was fetched, or something ran as root, after a failed check")
			}
		})
	}
}

// The server serves another CA: ca.pem still matches the pin (the attacker cannot forge that), but the TLS handshake of the
// install.sh fetch fails. Both downloaders, pinned or not, must end non-zero with sudo never run. The stub makes the
// install.sh request fail like curl -f and wget do.
func TestInstallCommandFailedDownloadNeverRunsSudo(t *testing.T) {
	f := loadInstallCommandFixture(t)
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	der := []byte("not really a certificate, only its DER bytes matter")
	sum := sha256.Sum256(der)
	goodPin := hex.EncodeToString(sum[:])
	caPEM := "-----BEGIN CERTIFICATE-----\n" + base64.StdEncoding.EncodeToString(der) + "\n-----END CERTIFICATE-----\n"
	for _, name := range []string{"curl", "wget", "curlPinned", "wgetPinned", "curlPinnedReenroll"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(n, body string, mode os.FileMode) {
				if err := os.WriteFile(filepath.Join(dir, n), []byte(body), mode); err != nil {
					t.Fatal(err)
				}
			}
			write("ca.pem", caPEM, 0o644)
			write("fail-install", "", 0o644)
			stub := `#!/bin/sh
out=""; prev=""; ca=""; inst=""
for a in "$@"; do
  case "$prev" in -o|-O) out="$a" ;; esac
  prev="$a"
  case "$a" in */install/ca.pem) ca=1 ;; */install.sh) inst=1 ;; esac
done
if [ -n "$ca" ]; then cp "` + dir + `/ca.pem" "$out"; exit 0; fi
if [ -n "$inst" ]; then exit 22; fi
exit 9
`
			write("curl", stub, 0o755)
			write("wget", stub, 0o755)
			write("sudo", "#!/bin/sh\necho \"$*\" > \""+dir+"/sudo-args\"\nexec \"$@\"\n", 0o755)
			c := exec.Command(sh, "-c", strings.ReplaceAll(f.Commands[name], f.Pin, goodPin))
			c.Env = []string{"PATH=" + dir + ":/usr/bin:/bin", "TMPDIR=" + dir}
			err := c.Run()
			ee, ok := err.(*exec.ExitError)
			if !ok || ee.ExitCode() != 22 {
				t.Fatalf("want exit status 22 (the failed download), got %v", err)
			}
			for _, n := range []string{"sudo-args", "installer-ran"} {
				if _, err := os.Stat(filepath.Join(dir, n)); err == nil {
					t.Fatalf("%s exists: something ran as root after a failed download", n)
				}
			}
		})
	}
}
