package backend

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"io/fs"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/hieunyit/webkit/go/module"
)

const installTestVersion = "9.8.7"

// installTemplate reads the real installer template, so the test renders what the build embeds.
func installTestTemplate(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("../cmd/webkit-runner/packaging/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func installTestPackageNames(version string) []string {
	return []string{
		"webkit-runner_" + version + "-1_amd64.deb", "webkit-runner_" + version + "-1_arm64.deb",
		"webkit-runner-" + version + "-1.x86_64.rpm", "webkit-runner-" + version + "-1.aarch64.rpm",
	}
}

// installTestFS is a runnerdist with a small, distinct body per package. size is the body length of every package.
func installTestFS(t *testing.T, size int) fstest.MapFS {
	t.Helper()
	fsys := fstest.MapFS{"install.sh": {Data: installTestTemplate(t)}, ".keep": {Data: nil}}
	var sums strings.Builder
	fmt.Fprintf(&sums, "%s  install.sh\n", sha256Hex(fsys["install.sh"].Data))
	for i, name := range installTestPackageNames(installTestVersion) {
		body := bytes.Repeat([]byte{byte('a' + i)}, size)
		copy(body, name) // unique head, so a wrong file is noticed
		fsys[name] = &fstest.MapFile{Data: body}
		fmt.Fprintf(&sums, "%s  %s\n", sha256Hex(body), name)
	}
	fsys["SHA256SUMS"] = &fstest.MapFile{Data: []byte(sums.String())}
	return fsys
}

func installTestKit(t *testing.T, size int) *installKit {
	t.Helper()
	kit := loadInstallKit(installTestFS(t, size), installTestVersion)
	if !kit.Available() {
		t.Fatalf("kit unavailable: %s", kit.Why())
	}
	return kit
}

// fakeSettings stands in for Deps.Settings.
type fakeSettings struct {
	values map[string]any
	err    error
}

func (f *fakeSettings) Get(_ context.Context, key string) (json.RawMessage, error) {
	if f.err != nil {
		return nil, f.err
	}
	v, ok := f.values[key]
	if !ok {
		switch key {
		case settingInstallPublic:
			v = true
		default:
			v = ""
		}
	}
	return json.Marshal(v)
}

func (f *fakeSettings) GetInto(ctx context.Context, key string, into any) error {
	raw, err := f.Get(ctx, key)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

// installMux registers the install routes like the host does (relative to /api/v1) and returns the specs.
type installRouter struct {
	module.Router
	mux   *http.ServeMux
	specs map[string]module.RouteSpec
}

func (r *installRouter) GET(path string, h http.HandlerFunc, opts ...module.RouteOption) {
	var spec module.RouteSpec
	for _, o := range opts {
		o(&spec)
	}
	r.specs[path] = spec
	r.mux.Handle("GET /api/v1"+path, h)
}

func installTestPlugin(t *testing.T, kit *installKit, values map[string]any) (*Plugin, *http.ServeMux, map[string]module.RouteSpec) {
	t.Helper()
	p := &Plugin{install: kit}
	p.deps.Settings = &fakeSettings{values: values}
	rt := &installRouter{mux: http.NewServeMux(), specs: map[string]module.RouteSpec{}}
	p.installRoutes(rt)
	return p, rt.mux, rt.specs
}

// installGet serves one GET through the mux with a writer that accepts write deadlines, like a connection does.
func installGet(mux http.Handler, path string, hdr ...string) *deadlineRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder(), set: func(time.Time) {}}
	mux.ServeHTTP(w, r)
	return w
}

const (
	pathScript = "/api/v1/cronhub/install.sh"
	pathCA     = "/api/v1/cronhub/install/ca.pem"
	pathPkgs   = "/api/v1/cronhub/install/packages/"
)

func TestInstallRoutesAreThePublicOnesOfThePluginManifest(t *testing.T) {
	_, _, specs := installTestPlugin(t, nil, nil)
	manifest, err := module.ParseManifest((&Plugin{}).Manifest())
	if err != nil {
		t.Fatal(err)
	}
	var public []string
	for path, spec := range specs {
		if spec.Public {
			public = append(public, "GET "+path)
			if len(spec.Perms) != 0 {
				t.Errorf("%s is public and has permissions %v", path, spec.Perms)
			}
			if !manifest.Capabilities.AllowsPublicRoute("GET", path) || !manifest.Capabilities.AllowsRoute(path) {
				t.Errorf("%s is not declared in capabilities.public_routes", path)
			}
		}
	}
	slices.Sort(public)
	want := []string{"GET /cronhub/install.sh", "GET /cronhub/install/ca.pem", "GET /cronhub/install/packages/{name}"}
	if !slices.Equal(public, want) {
		t.Fatalf("public routes = %v, want %v", public, want)
	}
	if len(manifest.Capabilities.PublicRoutes) != 3 {
		t.Fatalf("public_routes has %d entries, want 3", len(manifest.Capabilities.PublicRoutes))
	}
	for _, pr := range manifest.Capabilities.PublicRoutes {
		if strings.TrimSpace(pr.Reason) == "" || pr.Method != "GET" {
			t.Errorf("public route %+v needs GET and a reason", pr)
		}
	}
	if !specs["/cronhub/install/packages/{name}"].Streaming {
		t.Error("the package route must be Streaming()")
	}
	for path, spec := range specs {
		if path != "/cronhub/install/packages/{name}" && spec.Streaming {
			t.Errorf("%s must not be Streaming()", path)
		}
	}
	info := specs["/cronhub/install/info"]
	if info.Public || !slices.Equal(info.Perms, []string{"cronhub:manage"}) || info.AnyScopeKind != "cronhub."+cronhubScopeKind {
		t.Fatalf("info route spec = %+v", info)
	}
}

func TestInstallSettingsMatchTheManifestOneByOne(t *testing.T) {
	manifest, err := module.ParseManifest((&Plugin{}).Manifest())
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, d := range installSettings() {
		keys = append(keys, d.Key)
		var schema, def any
		if json.Unmarshal(d.Schema, &schema) != nil || json.Unmarshal(d.Default, &def) != nil || d.Label["en"] == "" || d.Label["vi"] == "" {
			t.Errorf("%s: schema, default or label is broken", d.Key)
		}
	}
	want := []string{"cronhub.install_public", "cronhub.install_origin", "cronhub.install_ca_pem"}
	if !slices.Equal(keys, want) || !slices.Equal(manifest.Capabilities.Settings, want) {
		t.Fatalf("settings %v, capabilities.settings %v, want %v", keys, manifest.Capabilities.Settings, want)
	}
	if got := (&Plugin{}).Settings(); len(got) != 3 {
		t.Fatalf("Plugin.Settings() = %d defs", len(got))
	}
	if string(installSettings()[0].Default) != "true" {
		t.Fatal("install_public must default to true")
	}
}

func TestInstallKitRendersTheScript(t *testing.T) {
	kit := installTestKit(t, 64)
	script := string(kit.script)
	if m := installPlaceholderRe.FindString(script); m != "" {
		t.Fatalf("placeholder %s left in the rendered script", m)
	}
	if strings.Contains(script, "@VERSION@") || strings.Contains(script, "@SHA256_") {
		t.Fatal("placeholder left in the rendered script")
	}
	fsys := installTestFS(t, 64)
	sums := map[string]string{}
	for _, name := range installTestPackageNames(installTestVersion) {
		sums[name] = sha256Hex(fsys[name].Data)
	}
	for _, line := range []string{
		`version="` + installTestVersion + `"`,
		`sha_deb_amd64="` + sums["webkit-runner_9.8.7-1_amd64.deb"] + `"`,
		`sha_deb_arm64="` + sums["webkit-runner_9.8.7-1_arm64.deb"] + `"`,
		`sha_rpm_x86_64="` + sums["webkit-runner-9.8.7-1.x86_64.rpm"] + `"`,
		`sha_rpm_aarch64="` + sums["webkit-runner-9.8.7-1.aarch64.rpm"] + `"`,
	} {
		if strings.Count(script, line+"\n") != 1 {
			t.Errorf("rendered script lacks %q exactly once", line)
		}
	}
	if kit.Version() != installTestVersion {
		t.Fatalf("Version() = %q", kit.Version())
	}
	// The rendered script is well-formed shell.
	cmd := exec.Command("sh", "-n")
	cmd.Stdin = bytes.NewReader(kit.script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sh -n: %v\n%s", err, out)
	}
}

func TestInstallKitWithoutThePackagesIsUnavailable(t *testing.T) {
	good := func() fstest.MapFS { return installTestFS(t, 64) }
	pkg0 := installTestPackageNames(installTestVersion)[0]
	cases := map[string]func(fstest.MapFS) fstest.MapFS{
		"empty directory":       func(fstest.MapFS) fstest.MapFS { return fstest.MapFS{} },
		"only .keep":            func(fstest.MapFS) fstest.MapFS { return fstest.MapFS{".keep": {}} },
		"no SHA256SUMS":         func(m fstest.MapFS) fstest.MapFS { delete(m, "SHA256SUMS"); return m },
		"no template":           func(m fstest.MapFS) fstest.MapFS { delete(m, "install.sh"); return m },
		"a package is missing":  func(m fstest.MapFS) fstest.MapFS { delete(m, pkg0); return m },
		"a package is empty":    func(m fstest.MapFS) fstest.MapFS { m[pkg0] = &fstest.MapFile{}; return m },
		"a package was changed": func(m fstest.MapFS) fstest.MapFS { m[pkg0] = &fstest.MapFile{Data: []byte("other")}; return m },
		"the template was changed": func(m fstest.MapFS) fstest.MapFS {
			m["install.sh"] = &fstest.MapFile{Data: append([]byte("# x\n"), m["install.sh"].Data...)}
			return m
		},
		"SHA256SUMS does not list a package": func(m fstest.MapFS) fstest.MapFS {
			m["SHA256SUMS"] = &fstest.MapFile{Data: []byte(strings.Join(slices.DeleteFunc(strings.Split(string(m["SHA256SUMS"].Data), "\n"), func(l string) bool { return strings.HasSuffix(l, pkg0) }), "\n"))}
			return m
		},
		"an unlisted file": func(m fstest.MapFS) fstest.MapFS {
			m["webkit-runner_9.8.6-1_amd64.deb"] = &fstest.MapFile{Data: []byte("stale")}
			return m
		},
		"an unlisted extra":     func(m fstest.MapFS) fstest.MapFS { m["notes.txt"] = &fstest.MapFile{Data: []byte("x")}; return m },
		"SHA256SUMS is garbage": func(m fstest.MapFS) fstest.MapFS { m["SHA256SUMS"] = &fstest.MapFile{Data: []byte("nope\n")}; return m },
		"SHA256SUMS path inside": func(m fstest.MapFS) fstest.MapFS {
			m["SHA256SUMS"] = &fstest.MapFile{Data: []byte(strings.Repeat("a", 64) + "  ../x\n")}
			return m
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			kit := loadInstallKit(mutate(good()), installTestVersion)
			if kit.Available() || kit.Why() == "" || kit.Version() != "" || kit.pkg(pkg0) != nil {
				t.Fatalf("available=%v why=%q", kit.Available(), kit.Why())
			}
		})
	}
	t.Run("a version that is not a package version", func(t *testing.T) {
		for _, v := range []string{"", "1.2", "v1.2.3", "1.2.3; rm", "1.2.3-rc1"} {
			if loadInstallKit(good(), v).Available() {
				t.Errorf("version %q accepted", v)
			}
		}
	})
	t.Run("the package names follow the version", func(t *testing.T) {
		if loadInstallKit(good(), "9.8.8").Available() {
			t.Fatal("packages of another version accepted")
		}
	})
	var nilKit *installKit
	if nilKit.Available() || nilKit.Version() != "" || nilKit.Why() == "" || nilKit.pkg(pkg0) != nil {
		t.Fatal("a nil kit must be unavailable")
	}
}

func TestInstallKitRefusesAWrongTemplate(t *testing.T) {
	withTemplate := func(tmpl string) *installKit {
		fsys := installTestFS(t, 64)
		fsys["install.sh"] = &fstest.MapFile{Data: []byte(tmpl)}
		fsys["SHA256SUMS"] = &fstest.MapFile{Data: []byte(strings.Replace(string(fsys["SHA256SUMS"].Data), strings.Fields(string(fsys["SHA256SUMS"].Data))[0], sha256Hex([]byte(tmpl)), 1))}
		return loadInstallKit(fsys, installTestVersion)
	}
	real := string(installTestTemplate(t))
	for name, tmpl := range map[string]string{
		"an unknown placeholder":  real + "\nx=@SOMETHING_ELSE@\n",
		"a repeated placeholder":  real + "\nx=@VERSION@\n",
		"a missing placeholder":   strings.Replace(real, `sha_rpm_aarch64="@SHA256_RPM_AARCH64@"`, `sha_rpm_aarch64=""`, 1),
		"a misspelled one":        strings.Replace(real, "@SHA256_DEB_ARM64@", "@SHA256_DEB_ARM@", 1),
		"no placeholder at all":   "#!/bin/sh\nexit 0\n",
		"lower-case is not known": real + "\n# @version@\n",
	} {
		k := withTemplate(tmpl)
		switch name {
		case "lower-case is not known":
			if !k.Available() {
				t.Errorf("%s: %s", name, k.Why()) // only upper-case names are placeholders
			}
		default:
			if k.Available() {
				t.Errorf("%s: the kit is available", name)
			}
		}
	}
	if k := withTemplate(real); !k.Available() {
		t.Fatalf("the real template is refused: %s", k.Why())
	}
}

// The build embeds whatever scripts/build-runner-packages.sh copied. An empty runnerdist (a fresh checkout) is
// unavailable; a populated one must be complete and match plugin.yaml, or the build is broken.
func TestEmbeddedKitIsEmptyOrComplete(t *testing.T) {
	sub, err := fs.Sub(runnerDistFS, "runnerdist")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := fs.ReadDir(sub, ".")
	if err != nil {
		t.Fatal(err)
	}
	real := 0
	for _, e := range entries {
		if e.Name() != ".keep" {
			real++
		}
	}
	kit := loadEmbeddedInstallKit()
	switch {
	case real == 0 && kit.Available():
		t.Fatal("an empty runnerdist must give an unavailable kit")
	case real > 0 && !kit.Available():
		t.Fatalf("runnerdist holds files and the kit is unavailable: %s", kit.Why())
	}
	if p, ok := New().(*Plugin); !ok || p.install == nil {
		t.Fatal("New() must load the embedded kit")
	}
}

func TestInstallPublicRoutesNeedNoSession(t *testing.T) {
	kit := installTestKit(t, 2048)
	ca := string(installTestCA(t, "root.pem"))
	_, mux, _ := installTestPlugin(t, kit, map[string]any{settingInstallCAPEM: ca})
	// No actor, no cookie, no token: the handlers ask nothing of the request.
	w := installGet(mux, pathScript)
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), kit.script) {
		t.Fatalf("install.sh: %d", w.Code)
	}
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/x-shellscript") || w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("install.sh headers = %v", w.Header())
	}
	w = installGet(mux, pathCA)
	if w.Code != 200 || !strings.HasPrefix(w.Body.String(), "-----BEGIN CERTIFICATE-----\n") {
		t.Fatalf("ca.pem: %d", w.Code)
	}
	for i, name := range installTestPackageNames(installTestVersion) {
		w = installGet(mux, pathPkgs+name)
		want := installTestFS(t, 2048)[name].Data
		if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), want) {
			t.Fatalf("package %d %s: %d", i, name, w.Code)
		}
		h := w.Header()
		if h.Get("Content-Type") != "application/octet-stream" || h.Get("X-Content-Type-Options") != "nosniff" ||
			h.Get("Cache-Control") != "public, max-age=31536000, immutable" || h.Get("Accept-Ranges") != "bytes" ||
			h.Get("Content-Disposition") != `attachment; filename="`+name+`"` || h.Get("ETag") != `"`+sha256Hex(want)+`"` {
			t.Fatalf("package headers = %v", h)
		}
	}
}

func TestInstallPackageRouteServesAllowlistedNamesOnly(t *testing.T) {
	kit := installTestKit(t, 256)
	p, mux, _ := installTestPlugin(t, kit, nil)
	names := []string{
		"", "install.sh", "SHA256SUMS", ".keep", "..", "../SHA256SUMS", "../../etc/passwd", "/etc/passwd", "runnerdist/install.sh",
		"webkit-runner_9.8.7-1_amd64.deb/", "/webkit-runner_9.8.7-1_amd64.deb", "webkit-runner_9.8.7-1_amd64.deb\x00",
		"WEBKIT-RUNNER_9.8.7-1_AMD64.DEB", "webkit-runner_9.8.7-1_amd64.deb.sig", "webkit-runner_9.8.6-1_amd64.deb", "webkit-runner_9.8.7-1_i386.deb",
		"webkit-runner_9.8.7-1_amd64.deb%2f..%2fSHA256SUMS", "*", "webkit-runner*",
	}
	for _, name := range names {
		// Straight into the handler, so no mux cleaning hides a name.
		r := httptest.NewRequest(http.MethodGet, pathPkgs+"x", nil)
		r.SetPathValue("name", name)
		w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder(), set: func(time.Time) {}}
		p.serveInstallPackage(w, r)
		if w.Code != 404 {
			t.Errorf("handler: name %q answered %d", name, w.Code)
		}
		// And through the router, where an encoded name reaches the handler as one segment.
		if w := installGet(mux, pathPkgs+strings.ReplaceAll(strings.ReplaceAll(name, "/", "%2f"), "\x00", "%00")); w.Code == 200 {
			t.Errorf("router: name %q answered 200", name)
		}
	}
	for _, path := range []string{"/api/v1/cronhub/install/packages", "/api/v1/cronhub/install/packages/", "/api/v1/cronhub/install/", "/api/v1/cronhub/install/SHA256SUMS", "/api/v1/cronhub/install/install.sh"} {
		if w := installGet(mux, path); w.Code == 200 {
			t.Errorf("%s answered 200", path)
		}
	}
	var problem struct{ Code string }
	w := installGet(mux, pathPkgs+"SHA256SUMS")
	if w.Code != 404 || json.Unmarshal(w.Body.Bytes(), &problem) != nil {
		t.Fatalf("a refused name must answer the 404 problem, got %d %q", w.Code, w.Body.String())
	}
}

func TestInstallETagAndRange(t *testing.T) {
	kit := installTestKit(t, 4096)
	ca := string(installTestCA(t, "root.pem"))
	_, mux, _ := installTestPlugin(t, kit, map[string]any{settingInstallCAPEM: ca})
	pkgName := installTestPackageNames(installTestVersion)[0]
	body := installTestFS(t, 4096)[pkgName].Data
	for _, path := range []string{pathScript, pathCA, pathPkgs + pkgName} {
		w := installGet(mux, path)
		etag := w.Header().Get("ETag")
		if w.Code != 200 || !regexp.MustCompile(`^"[0-9a-f]{64}"$`).MatchString(etag) {
			t.Fatalf("%s: %d etag %q", path, w.Code, etag)
		}
		if w := installGet(mux, path, "If-None-Match", etag); w.Code != http.StatusNotModified || w.Body.Len() != 0 {
			t.Errorf("%s: If-None-Match gave %d with %d bytes", path, w.Code, w.Body.Len())
		}
		if w := installGet(mux, path, "If-None-Match", `"other"`); w.Code != 200 {
			t.Errorf("%s: a different ETag gave %d", path, w.Code)
		}
		full := w.Body.Bytes()
		w = installGet(mux, path, "Range", "bytes=5-14")
		if w.Code != http.StatusPartialContent || !bytes.Equal(w.Body.Bytes(), full[5:15]) || w.Header().Get("Content-Range") != fmt.Sprintf("bytes 5-14/%d", len(full)) {
			t.Errorf("%s: range gave %d %q %q", path, w.Code, w.Header().Get("Content-Range"), w.Body.String())
		}
		w = installGet(mux, path, "Range", "bytes=-4")
		if w.Code != http.StatusPartialContent || !bytes.Equal(w.Body.Bytes(), full[len(full)-4:]) {
			t.Errorf("%s: suffix range gave %d", path, w.Code)
		}
		if w = installGet(mux, path, "Range", "bytes=999999999-"); w.Code != http.StatusRequestedRangeNotSatisfiable {
			t.Errorf("%s: an unsatisfiable range gave %d", path, w.Code)
		}
		// If-Range with the current ETag resumes; with another one the whole body is sent again.
		if w = installGet(mux, path, "Range", "bytes=0-3", "If-Range", etag); w.Code != http.StatusPartialContent {
			t.Errorf("%s: If-Range with the ETag gave %d", path, w.Code)
		}
		if w = installGet(mux, path, "Range", "bytes=0-3", "If-Range", `"stale"`); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), full) {
			t.Errorf("%s: If-Range with a stale ETag gave %d", path, w.Code)
		}
		head := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder(), set: func(time.Time) {}}
		mux.ServeHTTP(head, httptest.NewRequest(http.MethodHead, path, nil))
		if head.Code != 200 || head.Body.Len() != 0 || head.Header().Get("ETag") != etag {
			t.Errorf("%s: HEAD gave %d with %d bytes", path, head.Code, head.Body.Len())
		}
	}
	// The ETag of a package is its SHA-256: the one the script carries.
	if got := installGet(mux, pathPkgs+pkgName).Header().Get("ETag"); got != `"`+sha256Hex(body)+`"` || !strings.Contains(string(kit.script), sha256Hex(body)) {
		t.Fatalf("ETag %s is not the package hash of the script", got)
	}
}

func TestInstallPublicSettingOffAnswers404OnAllThreeRoutes(t *testing.T) {
	kit := installTestKit(t, 64)
	ca := string(installTestCA(t, "root.pem"))
	name := installTestPackageNames(installTestVersion)[0]
	for _, path := range []string{pathScript, pathCA, pathPkgs + name} {
		_, on, _ := installTestPlugin(t, kit, map[string]any{settingInstallCAPEM: ca})
		if w := installGet(on, path); w.Code != 200 {
			t.Fatalf("%s with install_public=true: %d", path, w.Code)
		}
		_, off, _ := installTestPlugin(t, kit, map[string]any{settingInstallCAPEM: ca, settingInstallPublic: false})
		for _, hdr := range [][]string{nil, {"Range", "bytes=0-3"}, {"If-None-Match", `"x"`}} {
			if w := installGet(off, path, hdr...); w.Code != 404 {
				t.Errorf("%s with install_public=false: %d", path, w.Code)
			}
		}
		// The setting is read on every request: switching it on again takes effect at once.
		p, mux, _ := installTestPlugin(t, kit, map[string]any{settingInstallCAPEM: ca, settingInstallPublic: false})
		fs := p.deps.Settings.(*fakeSettings)
		if installGet(mux, path).Code != 404 {
			t.Fatal("off")
		}
		fs.values[settingInstallPublic] = true
		if w := installGet(mux, path); w.Code != 200 {
			t.Errorf("%s after switching on: %d", path, w.Code)
		}
	}
}

func TestInstallSettingsFailureAnswers503(t *testing.T) {
	kit := installTestKit(t, 64)
	name := installTestPackageNames(installTestVersion)[0]
	for _, path := range []string{pathScript, pathCA, pathPkgs + name} {
		p, mux, _ := installTestPlugin(t, kit, nil)
		p.deps.Settings = &fakeSettings{err: io.ErrUnexpectedEOF}
		if w := installGet(mux, path); w.Code != 503 {
			t.Errorf("%s with a failing settings read: %d", path, w.Code)
		}
		p.deps.Settings = nil
		if w := installGet(mux, path); w.Code != 503 {
			t.Errorf("%s without a settings dependency: %d", path, w.Code)
		}
	}
}

// An empty runnerdist: the installer and the packages are 404, the CA does not depend on them, and nothing else stops.
func TestInstallWithoutPackagesKeepsServing(t *testing.T) {
	ca := string(installTestCA(t, "root.pem"))
	for name, kit := range map[string]*installKit{"empty": loadInstallKit(fstest.MapFS{".keep": {}}, installTestVersion), "nil": nil} {
		t.Run(name, func(t *testing.T) {
			p, mux, _ := installTestPlugin(t, kit, map[string]any{settingInstallCAPEM: ca})
			if w := installGet(mux, pathScript); w.Code != 404 {
				t.Errorf("install.sh: %d", w.Code)
			}
			for _, n := range installTestPackageNames(installTestVersion) {
				if w := installGet(mux, pathPkgs+n); w.Code != 404 {
					t.Errorf("%s: %d", n, w.Code)
				}
			}
			if w := installGet(mux, pathCA); w.Code != 200 {
				t.Errorf("ca.pem: %d", w.Code)
			}
			rec := httptest.NewRecorder()
			p.handleStatus(rec, httptest.NewRequest(http.MethodGet, "/cronhub/status", nil))
			if rec.Code != 200 {
				t.Errorf("status: %d", rec.Code)
			}
			p.install = kit
			if err := p.Init(t.Context(), module.Deps{}); err != nil {
				t.Errorf("Init with an unavailable kit: %v", err)
			}
		})
	}
}

// installTestServer serves the install routes on a real connection behind a pool of the given number of slots (the
// host's is 64). A package of 32 MiB is far more than the socket buffers hold, so a reader that does not read makes the
// server's write block; both ends get small buffers so that it blocks early.
func installTestServer(t *testing.T, p *Plugin, slots int) (url string, inFlight *atomic.Int32, returned chan struct{}) {
	t.Helper()
	inFlight, returned = &atomic.Int32{}, make(chan struct{}, 16)
	sem := make(chan struct{}, slots)
	_, mux, _ := func() (*Plugin, *http.ServeMux, any) {
		rt := &installRouter{mux: http.NewServeMux(), specs: map[string]module.RouteSpec{}}
		p.installRoutes(rt)
		return p, rt.mux, nil
	}()
	// The plugin's concurrency pool of the host, reduced to the slots given.
	pool := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case sem <- struct{}{}:
		default:
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		inFlight.Add(1)
		defer func() {
			inFlight.Add(-1)
			<-sem
			returned <- struct{}{}
		}()
		mux.ServeHTTP(w, r)
	})
	srv := httptest.NewUnstartedServer(pool)
	srv.Config.ConnContext = func(ctx context.Context, c net.Conn) context.Context {
		if tc, ok := c.(*net.TCPConn); ok {
			_ = tc.SetWriteBuffer(64 << 10)
		}
		return ctx
	}
	srv.Start()
	t.Cleanup(srv.Close)
	return srv.URL, inFlight, returned
}

func installRawRequest(t *testing.T, url, name string) net.Conn {
	t.Helper()
	conn, err := net.Dial("tcp", strings.TrimPrefix(url, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetReadBuffer(64 << 10)
	}
	fmt.Fprintf(conn, "GET %s%s HTTP/1.1\r\nHost: install.test\r\nConnection: close\r\n\r\n", pathPkgs, name)
	return conn
}

func TestInstallStalledReaderIsDroppedAndFreesItsSlot(t *testing.T) {
	old := installIdle
	installIdle = 2 * time.Second
	t.Cleanup(func() { installIdle = old })
	p, _, _ := installTestPlugin(t, installTestKit(t, 32<<20), nil)
	url, inFlight, returned := installTestServer(t, p, 1)
	name := installTestPackageNames(installTestVersion)[0]

	conn := installRawRequest(t, url, name)
	first := make([]byte, 1)
	if _, err := io.ReadFull(conn, first); err != nil { // the response started; from here the client reads nothing
		t.Fatal(err)
	}
	if inFlight.Load() != 1 {
		t.Fatalf("in flight = %d", inFlight.Load())
	}
	// The one slot is held by the stalled reader: another request finds the pool full.
	resp, err := http.Get(url + pathPkgs + name)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("while the slot is held: %d, want 503", resp.StatusCode)
	}
	select {
	case <-returned: // the stalled download's handler returned: the idle deadline dropped it
	case <-time.After(60 * time.Second):
		t.Fatal("the stalled reader was never dropped")
	}
	if inFlight.Load() != 0 {
		t.Fatalf("in flight = %d after the drop", inFlight.Load())
	}
	// The slot is free again.
	req, _ := http.NewRequest(http.MethodGet, url+pathPkgs+name, nil)
	req.Header.Set("Range", "bytes=0-9")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("after the drop: %d", resp.StatusCode)
	}
}

func TestInstallSlowReaderThatKeepsReadingCompletes(t *testing.T) {
	old := installIdle
	installIdle = 500 * time.Millisecond
	t.Cleanup(func() { installIdle = old })
	const size = 2 << 20
	kit := installTestKit(t, size)
	p, _, _ := installTestPlugin(t, kit, nil)
	url, _, _ := installTestServer(t, p, 1)
	name := installTestPackageNames(installTestVersion)[0]
	want := installTestFS(t, size)[name].Data

	conn := installRawRequest(t, url, name)
	started := time.Now()
	var got bytes.Buffer
	buf := make([]byte, 16<<10)
	for {
		// Each pause is a twentieth of the idle deadline: the reader is slow but never stops.
		n, err := conn.Read(buf)
		got.Write(buf[:n])
		if err != nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	elapsed := time.Since(started)
	_, body, ok := bytes.Cut(got.Bytes(), []byte("\r\n\r\n"))
	if !ok || !bytes.Equal(body, want) {
		t.Fatalf("the slow reader got %d body bytes of %d", len(body), len(want))
	}
	if elapsed < 3*installIdle {
		t.Fatalf("the download took %v: too quick to show that the deadline is not a duration cap", elapsed)
	}
}

func TestInstallPackageRefusesWithoutAWriteDeadline(t *testing.T) {
	kit := installTestKit(t, 64)
	p, _, _ := installTestPlugin(t, kit, nil)
	r := httptest.NewRequest(http.MethodGet, pathPkgs+"x", nil)
	r.SetPathValue("name", installTestPackageNames(installTestVersion)[0])
	w := httptest.NewRecorder() // a ResponseRecorder has no deadline support, like a wrapper without Unwrap
	p.serveInstallPackage(w, r)
	if w.Code != http.StatusServiceUnavailable || w.Body.Len() > 2048 {
		t.Fatalf("without a write deadline the package must not stream: %d", w.Code)
	}
}

func TestInstallIdleWriterSetsADeadlinePerWrite(t *testing.T) {
	var deadlines []time.Time
	w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder(), set: func(d time.Time) { deadlines = append(deadlines, d) }}
	iw := &idleWriter{ResponseWriter: w, rc: http.NewResponseController(w), idle: time.Minute}
	if _, ok := any(iw).(io.ReaderFrom); ok {
		t.Fatal("idleWriter must not implement io.ReaderFrom: io.Copy would skip its per-write deadline")
	}
	for range 3 {
		if _, err := iw.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	if len(deadlines) != 3 || deadlines[2].Before(deadlines[0]) {
		t.Fatalf("deadlines = %v", deadlines)
	}
	for _, d := range deadlines {
		if time.Until(d) > time.Minute || time.Until(d) < 50*time.Second {
			t.Fatalf("deadline %v is not about one idle period ahead", d)
		}
	}
}

type deadlineRecorder struct {
	*httptest.ResponseRecorder
	set func(time.Time)
}

func (d *deadlineRecorder) SetWriteDeadline(t time.Time) error { d.set(t); return nil }

// ---- the CA ----

func installTestCA(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/install/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// What `openssl x509 -in testdata/install/root.pem -noout -fingerprint -sha256` prints, as lower-case hex without
// colons. The fixtures hold public certificates only.
const (
	installRootSHA256 = "34d1cd53ade4ea34de4def1c73e77aefdcdbc9b7d117ab6f41ee1cb8792d16ea"
	installIntSHA256  = "d190775e12842671a2973a8d2c86da008d6f2e805f7b121729022219a1009917"
)

// shellCheck runs the inline check of the command (docs section 5) over the bytes that were served.
func installShellFingerprint(t *testing.T, served []byte) string {
	t.Helper()
	cmd := exec.Command("sh", "-c", `sed '/^-----/d' | base64 -d | sha256sum | cut -c1-64`)
	cmd.Stdin = bytes.NewReader(served)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("the shell check failed: %v", err)
	}
	return strings.TrimSpace(string(out))
}

func TestInstallCAServedFileMatchesTheFingerprint(t *testing.T) {
	root, inter := string(installTestCA(t, "root.pem")), string(installTestCA(t, "int.pem"))
	intSum := installIntSHA256
	crlf := func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }
	cases := []struct {
		name, setting, want string
	}{
		{"plain", root, installRootSHA256},
		{"leading and trailing text", "Server CA of the demo stack\nexpires 2099\n\n" + root + "\nsee the wiki\n", installRootSHA256},
		{"CRLF line endings", crlf(root), installRootSHA256},
		{"surrounding blank space", "\n\n  \n" + root + "\n\n\n", installRootSHA256},
		{"the same certificate twice", root + root, installRootSHA256},
		{"a chain, root last", inter + root, installRootSHA256},
		{"a chain, root first", root + "junk\n" + inter, installRootSHA256},
		{"a chain with CRLF", crlf(inter + root), installRootSHA256},
		{"an intermediate alone", inter, intSum},
	}
	kit := installTestKit(t, 64)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, mux, _ := installTestPlugin(t, kit, map[string]any{settingInstallCAPEM: tc.setting})
			w := installGet(mux, pathCA)
			if w.Code != 200 {
				t.Fatalf("ca.pem: %d", w.Code)
			}
			served := w.Body.Bytes()
			// Exactly one certificate, canonical: LF only, 64-character lines, nothing else.
			if bytes.Count(served, []byte("-----BEGIN")) != 1 || bytes.Count(served, []byte("-----END")) != 1 || bytes.Contains(served, []byte("\r")) {
				t.Fatalf("served file is not one canonical certificate:\n%s", served)
			}
			lines := strings.Split(strings.TrimSuffix(string(served), "\n"), "\n")
			for i, l := range lines[1 : len(lines)-1] {
				if len(l) > 64 || (len(l) < 64 && i != len(lines)-3) {
					t.Fatalf("line %d has %d characters", i, len(l))
				}
			}
			if lines[0] != "-----BEGIN CERTIFICATE-----" || lines[len(lines)-1] != "-----END CERTIFICATE-----" || !bytes.HasSuffix(served, []byte("\n")) {
				t.Fatalf("armor:\n%s", served)
			}
			if got := installShellFingerprint(t, served); got != tc.want {
				t.Fatalf("shell fingerprint %s, want %s", got, tc.want)
			}
			p := &Plugin{deps: module.Deps{Settings: &fakeSettings{values: map[string]any{settingInstallCAPEM: tc.setting}}}}
			s, err := p.readInstallSettings(t.Context())
			if err != nil || s.ca == nil || s.ca.sha256 != tc.want || s.ca.sha256 != strings.ToLower(s.ca.sha256) || strings.Contains(s.ca.sha256, ":") {
				t.Fatalf("info's ca_sha256 = %+v, %v; want %s", s.ca, err, tc.want)
			}
		})
	}
}

func TestInstallCARefusedSettingsServeNothing(t *testing.T) {
	root, inter := string(installTestCA(t, "root.pem")), string(installTestCA(t, "int.pem"))
	key := "-----BEGIN PRIVATE KEY-----\nMIGHAgEAMBMGByqGSM49AgEGCCqGSM49AwEHBG0wawIBAQQg\n-----END PRIVATE KEY-----\n"
	broken := "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"
	cases := map[string]string{
		"empty":                        "",
		"only blanks":                  " \n\r\n ",
		"text without a certificate":   "this is not a certificate",
		"a private key":                key,
		"a key after the certificate":  root + key,
		"a key before it":              key + root,
		"a broken certificate":         broken,
		"a broken one after a good":    root + broken,
		"a header in the block":        strings.Replace(root, "-----BEGIN CERTIFICATE-----\n", "-----BEGIN CERTIFICATE-----\nProc-Type: 4,ENCRYPTED\n\n", 1),
		"a request, not a certificate": strings.ReplaceAll(root, "CERTIFICATE", "CERTIFICATE REQUEST"),
		"two intermediates, no root":   inter + installTestSecondIntermediate(t),
	}
	kit := installTestKit(t, 64)
	for name, setting := range cases {
		t.Run(name, func(t *testing.T) {
			_, mux, _ := installTestPlugin(t, kit, map[string]any{settingInstallCAPEM: setting})
			w := installGet(mux, pathCA)
			if w.Code != 404 {
				t.Fatalf("ca.pem: %d\n%s", w.Code, w.Body.String())
			}
			p := &Plugin{deps: module.Deps{Settings: &fakeSettings{values: map[string]any{settingInstallCAPEM: setting}}}}
			s, err := p.readInstallSettings(t.Context())
			if err != nil || s.ca != nil || s.caSet != (strings.TrimSpace(setting) != "") {
				t.Fatalf("settings = %+v, %v", s, err)
			}
		})
	}
	// Two self-signed certificates: no single CA to pin.
	two := root + installTestSelfSigned(t)
	if _, err := parseInstallCA(two); err != errInstallCAChain {
		t.Fatalf("two roots: %v", err)
	}
	if _, err := parseInstallCA(""); err != errInstallCANone {
		t.Fatalf("empty: %v", err)
	}
	if _, err := parseInstallCA(key); err != errInstallCAKind {
		t.Fatalf("key: %v", err)
	}
}

func TestInstallCAFingerprintIsTheOpenSSLOneOverTheDER(t *testing.T) {
	ca, err := parseInstallCA(string(installTestCA(t, "root.pem")))
	if err != nil || ca.sha256 != installRootSHA256 {
		t.Fatalf("root fingerprint = %+v, %v; openssl says %s", ca, err, installRootSHA256)
	}
	ca, err = parseInstallCA(string(installTestCA(t, "int.pem")))
	if err != nil || ca.sha256 != installIntSHA256 {
		t.Fatalf("intermediate fingerprint = %+v, %v; openssl says %s", ca, err, installIntSHA256)
	}
	// The same DER in any armor has the same fingerprint, so it is the DER and not the text that is hashed.
	b64 := regexp.MustCompile(`(?s)-----BEGIN CERTIFICATE-----(.*)-----END CERTIFICATE-----`).FindStringSubmatch(string(installTestCA(t, "root.pem")))[1]
	b64 = strings.Join(strings.Fields(b64), "")
	rewrapped := "-----BEGIN CERTIFICATE-----\r\n" + regexp.MustCompile(`.{1,20}`).ReplaceAllStringFunc(b64, func(s string) string { return s + "\r\n" }) + "-----END CERTIFICATE-----\r\n"
	if ca, err := parseInstallCA(rewrapped); err != nil || ca.sha256 != installRootSHA256 {
		t.Fatalf("rewrapped = %+v, %v", ca, err)
	}
}

// installTestCert builds a CA certificate in memory, signed by parent (itself when nil).
func installTestCert(t *testing.T, cn string, parent *x509.Certificate, parentKey *ecdsa.PrivateKey) (pemText string, cert *x509.Certificate, key *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serial, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	tmpl := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: cn}, NotBefore: time.Unix(1, 0), NotAfter: time.Unix(1<<33, 0),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	signer, signerKey := tmpl, key
	if parent != nil {
		signer, signerKey = parent, parentKey
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, signer, &key.PublicKey, signerKey)
	if err != nil {
		t.Fatal(err)
	}
	cert, err = x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), cert, key
}

func installTestSelfSigned(t *testing.T) string {
	t.Helper()
	text, _, _ := installTestCert(t, "another root", nil, nil)
	return text
}

// installTestSecondIntermediate is a CA signed by a root that is not part of the result.
func installTestSecondIntermediate(t *testing.T) string {
	t.Helper()
	_, root, rootKey := installTestCert(t, "hidden root", nil, nil)
	text, _, _ := installTestCert(t, "second intermediate", root, rootKey)
	return text
}

// The last thing a package response does is the final flush, and it needs a deadline too; the connection is closed
// afterwards, so no deadline is left behind for the next request whatever http.write_timeout is.
func TestInstallPackageEndsWithADeadlineAndClosesTheConnection(t *testing.T) {
	kit := installTestKit(t, 256)
	p, _, _ := installTestPlugin(t, kit, nil)
	var deadlines []time.Time
	r := httptest.NewRequest(http.MethodGet, pathPkgs+"x", nil)
	r.SetPathValue("name", installTestPackageNames(installTestVersion)[0])
	w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder(), set: func(d time.Time) { deadlines = append(deadlines, d) }}
	p.serveInstallPackage(w, r)
	if w.Code != 200 || w.Header().Get("Connection") != "close" {
		t.Fatalf("%d, Connection=%q", w.Code, w.Header().Get("Connection"))
	}
	if n := len(deadlines); n < 3 || deadlines[n-1].IsZero() || time.Until(deadlines[n-1]) <= 0 || time.Until(deadlines[n-1]) > installIdle {
		t.Fatalf("deadlines = %v: the last must be a future idle deadline, not zero", deadlines)
	}
}

// HTTP/2 forbids the Connection header, so an h2 package response must not carry it (a deadline is still set).
func TestInstallPackageSendsConnectionCloseOnlyOnHTTP1(t *testing.T) {
	kit := installTestKit(t, 256)
	p, _, _ := installTestPlugin(t, kit, nil)
	for _, tc := range []struct {
		major int
		want  string
	}{{1, "close"}, {2, ""}} {
		r := httptest.NewRequest(http.MethodGet, pathPkgs+"x", nil)
		r.ProtoMajor, r.Proto = tc.major, fmt.Sprintf("HTTP/%d.0", tc.major)
		r.SetPathValue("name", installTestPackageNames(installTestVersion)[0])
		w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder(), set: func(time.Time) {}}
		p.serveInstallPackage(w, r)
		if w.Code != 200 || w.Header().Get("Connection") != tc.want {
			t.Errorf("HTTP/%d: %d, Connection=%q, want %q", tc.major, w.Code, w.Header().Get("Connection"), tc.want)
		}
	}
}

// A stray dotfile (.DS_Store, an editor swap file) makes the kit unavailable with a message that says to remove it,
// not to rebuild; .keep stays allowed.
func TestInstallKitNamesAStrayDotfile(t *testing.T) {
	m := installTestFS(t, 64)
	m[".DS_Store"] = &fstest.MapFile{Data: []byte("x")}
	kit := loadInstallKit(m, installTestVersion)
	if kit.Available() || !strings.Contains(kit.Why(), "stray file .DS_Store") || !strings.Contains(kit.Why(), "remove it") {
		t.Fatalf("available=%v why=%q", kit.Available(), kit.Why())
	}
	m2 := installTestFS(t, 64)
	m2[".keep"] = &fstest.MapFile{}
	if !loadInstallKit(m2, installTestVersion).Available() {
		t.Fatal(".keep must stay allowed")
	}
}

// net/http answers 416 to an unsatisfiable Range on the installer and the CA as well as on the packages (the handler
// test TestInstallETagAndRange pins the behaviour); the contract must say so.
func TestOpenAPIDocumentsTheRange416OnTheInstallRoutes(t *testing.T) {
	var spec struct {
		Paths map[string]struct {
			Get struct {
				Responses map[string]struct {
					Content map[string]any `yaml:"content"`
				} `yaml:"responses"`
			} `yaml:"get"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal((&Plugin{}).OpenAPI(), &spec); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/cronhub/install.sh", "/cronhub/install/ca.pem", "/cronhub/install/packages/{name}"} {
		r, ok := spec.Paths[path].Get.Responses["416"]
		if !ok {
			t.Errorf("%s: no 416 response", path)
			continue
		}
		if _, ok := r.Content["text/plain"]; !ok {
			t.Errorf("%s: 416 must be text/plain", path)
		}
	}
}
