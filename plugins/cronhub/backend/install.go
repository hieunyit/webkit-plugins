package backend

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub"
	"github.com/hieunyit/webkit/go/module"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
)

// The one-line runner install (docs/architecture/runner-oneline-install.md, sections 3 and 4): the server embeds the
// four runner packages and the installer template, renders the template with the package hashes, and serves them on
// public routes. Only runnerdist/.keep is committed; scripts/build-runner-packages.sh fills the rest. Do not rename the
// directory to dist: Webkit's .dockerignore drops **/dist.
//
//go:embed all:runnerdist
var runnerDistFS embed.FS

const (
	installTemplate = "install.sh"
	installSumsFile = "SHA256SUMS"
	// installIdleWrite is how long one write of a package may wait for the reader. It is not a size, rate or duration
	// cap: a download that keeps moving never reaches it, a reader that stops is dropped and frees its slot of the
	// plugin's 64-request pool.
	installIdleWrite = 30 * time.Second
)

// installIdle is installIdleWrite; tests shorten it.
var installIdle = installIdleWrite

// installPlaceholders maps each placeholder of the template to the package whose SHA-256 it takes.
var (
	installPlaceholderRe = regexp.MustCompile(`@[A-Z][A-Z0-9_]*@`)
	installVersionRe     = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(~[a-z0-9.]+)?$`)
	manifestVersionRe    = regexp.MustCompile(`(?m)^version:\s*"?([^"\s#]+)"?\s*(#.*)?$`)
)

// installPackage is one served package.
type installPackage struct {
	name        string
	placeholder string
	size        int64
	sum         string // lowercase hex SHA-256
}

// installKit is what the build embeds: the rendered installer and the allowlisted packages. A nil or unavailable kit
// serves nothing, and the rest of the plugin is unaffected.
type installKit struct {
	fsys    fs.FS
	version string
	script  []byte
	pkgs    map[string]*installPackage
	why     string
}

// loadEmbeddedInstallKit is the kit of this build: runnerdist against the version of plugin.yaml.
func loadEmbeddedInstallKit() *installKit {
	sub, err := fs.Sub(runnerDistFS, "runnerdist")
	if err != nil {
		return &installKit{why: err.Error()}
	}
	var version string
	if m := manifestVersionRe.FindSubmatch(cronhub.Manifest); m != nil {
		version = string(m[1])
	}
	return loadInstallKit(sub, version)
}

// Available reports whether the installer and all four packages are present and consistent.
func (k *installKit) Available() bool { return k != nil && k.script != nil }

// Why says why the kit is unavailable.
func (k *installKit) Why() string {
	if k == nil {
		return "no kit"
	}
	return k.why
}

// pkg returns the allowlisted package of that exact name, or nil.
func (k *installKit) pkg(name string) *installPackage {
	if !k.Available() {
		return nil
	}
	return k.pkgs[name]
}

// Version is the runner package version the kit serves, empty when it is unavailable.
func (k *installKit) Version() string {
	if !k.Available() {
		return ""
	}
	return k.version
}

// loadInstallKit checks fsys (the contents of runnerdist) against SHA256SUMS and the version of plugin.yaml, and
// renders the template. Anything missing or inconsistent gives an unavailable kit, never an error: the plugin keeps
// running without the one-line install.
func loadInstallKit(fsys fs.FS, version string) *installKit {
	bad := func(format string, a ...any) *installKit {
		return &installKit{why: fmt.Sprintf(format, a...)}
	}
	if fsys == nil {
		return bad("no runnerdist")
	}
	if !installVersionRe.MatchString(version) {
		return bad("plugin version %q is not a package version", version)
	}
	pkgs := []*installPackage{
		{name: "webkit-runner_" + version + "-1_amd64.deb", placeholder: "@SHA256_DEB_AMD64@"},
		{name: "webkit-runner_" + version + "-1_arm64.deb", placeholder: "@SHA256_DEB_ARM64@"},
		{name: "webkit-runner-" + version + "-1.x86_64.rpm", placeholder: "@SHA256_RPM_X86_64@"},
		{name: "webkit-runner-" + version + "-1.aarch64.rpm", placeholder: "@SHA256_RPM_AARCH64@"},
	}
	// Nothing else may sit in runnerdist: a package of an older build left behind by the build script must not ship.
	allowed := map[string]bool{".keep": true, installSumsFile: true, installTemplate: true}
	for _, pkg := range pkgs {
		allowed[pkg.name] = true
	}
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return bad("runnerdist: %v", err)
	}
	for _, e := range entries {
		if !allowed[e.Name()] {
			if strings.HasPrefix(e.Name(), ".") {
				return bad("runnerdist holds the stray file %s (remove it; only .keep may start with a dot)", e.Name())
			}
			return bad("runnerdist holds the unlisted file %s (rebuild it with scripts/build-runner-packages.sh)", e.Name())
		}
	}
	sums, err := readInstallSums(fsys)
	if err != nil {
		return bad("%s: %v", installSumsFile, err)
	}
	template, err := fs.ReadFile(fsys, installTemplate)
	if err != nil {
		return bad("%s: %v", installTemplate, err)
	}
	if got := sha256Hex(template); sums[installTemplate] != got {
		return bad("%s does not match %s", installTemplate, installSumsFile)
	}
	byName := make(map[string]*installPackage, len(pkgs))
	for _, pkg := range pkgs {
		f, err := fsys.Open(pkg.name)
		if err != nil {
			return bad("%s: %v", pkg.name, err)
		}
		h := sha256.New()
		n, err := io.Copy(h, f)
		_ = f.Close()
		if err != nil {
			return bad("%s: %v", pkg.name, err)
		}
		pkg.size, pkg.sum = n, hex.EncodeToString(h.Sum(nil))
		if n == 0 || sums[pkg.name] != pkg.sum {
			return bad("%s does not match %s", pkg.name, installSumsFile)
		}
		byName[pkg.name] = pkg
	}
	script, err := renderInstallScript(template, version, pkgs)
	if err != nil {
		return bad("%v", err)
	}
	return &installKit{fsys: fsys, version: version, script: script, pkgs: byName}
}

// renderInstallScript fills @VERSION@ and the four @SHA256_…@ placeholders, each of which must appear exactly once, and
// refuses a template with any other placeholder or with one left over.
func renderInstallScript(template []byte, version string, pkgs []*installPackage) ([]byte, error) {
	values := map[string]string{"@VERSION@": version}
	for _, pkg := range pkgs {
		values[pkg.placeholder] = pkg.sum
	}
	for _, found := range installPlaceholderRe.FindAll(template, -1) {
		if _, known := values[string(found)]; !known {
			return nil, fmt.Errorf("the template has the unknown placeholder %s", found)
		}
	}
	out := template
	for placeholder, value := range values {
		if n := bytes.Count(out, []byte(placeholder)); n != 1 {
			return nil, fmt.Errorf("the template has %s %d times, want once", placeholder, n)
		}
		out = bytes.Replace(out, []byte(placeholder), []byte(value), 1)
	}
	if left := installPlaceholderRe.Find(out); left != nil {
		return nil, fmt.Errorf("the rendered installer still has %s", left)
	}
	return out, nil
}

// readInstallSums parses SHA256SUMS ("HEX  NAME", as sha256sum writes it) into name -> lowercase hex.
func readInstallSums(fsys fs.FS) (map[string]string, error) {
	f, err := fsys.Open(installSumsFile)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	sums := map[string]string{}
	sc := bufio.NewScanner(io.LimitReader(f, 64<<10))
	for sc.Scan() {
		sum, name, ok := strings.Cut(sc.Text(), " ")
		name = strings.TrimPrefix(strings.TrimPrefix(name, " "), "*")
		if !ok || len(sum) != 64 || name == "" || strings.ContainsAny(name, "/\\") {
			return nil, fmt.Errorf("unreadable line %q", sc.Text())
		}
		if _, err := hex.DecodeString(sum); err != nil || sum != strings.ToLower(sum) {
			return nil, fmt.Errorf("unreadable checksum for %s", name)
		}
		sums[name] = sum
	}
	return sums, sc.Err()
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// installSettingsNow is what one request reads from the settings. They change at runtime, so nothing is cached.
type installSettingsNow struct {
	public    bool
	origin    string
	originSet bool // the setting is not empty (origin is empty when it was refused)
	ca        *installCA
	caSet     bool // the setting is not empty (ca is nil when it was refused)
}

// readInstallSettings reads the three settings. A value that breaks its rule (a stored origin that is not a bare https
// origin, a CA that does not reduce to one certificate) counts as unset. A missing Settings dependency or a read error
// is errUnavailable: the public routes then answer 503 and never serve on a guess.
func (p *Plugin) readInstallSettings(ctx context.Context) (installSettingsNow, error) {
	s := installSettingsNow{public: true}
	if p.deps.Settings == nil {
		return s, errUnavailable
	}
	var origin, caText string
	for _, read := range []struct {
		key  string
		into any
	}{{settingInstallPublic, &s.public}, {settingInstallOrigin, &origin}, {settingInstallCAPEM, &caText}} {
		if err := p.deps.Settings.GetInto(ctx, read.key, read.into); err != nil {
			return s, fmt.Errorf("%w: setting %s: %v", errUnavailable, read.key, err)
		}
	}
	s.originSet = origin != ""
	if validInstallOrigin(origin) {
		s.origin = origin
	}
	if strings.TrimSpace(caText) != "" {
		s.caSet = true
		if ca, err := parseInstallCA(caText); err == nil {
			s.ca = ca
		}
	}
	return s, nil
}

// installRoutes registers the three public routes and the authenticated info route.
func (p *Plugin) installRoutes(r module.Router) {
	r.GET("/cronhub/install.sh", p.serveInstallScript, module.Public(), module.Summary("Download the runner installer"))
	r.GET("/cronhub/install/ca.pem", p.serveInstallCA, module.Public(), module.Summary("Download the CA certificate of the server"))
	r.GET("/cronhub/install/packages/{name}", p.serveInstallPackage, module.Public(), module.Streaming(), module.Summary("Download a runner package"))
	r.GET("/cronhub/install/info", p.installInfo, module.Require("cronhub:manage"), module.AnyScope("cronhub."+cronhubScopeKind), module.Summary("Get the one-line install parameters"))
}

// publicInstall answers the settings gate of a public route: it returns the settings, or writes the answer (404 when
// the routes are switched off, 503 when the settings cannot be read) and returns false.
func (p *Plugin) publicInstall(w http.ResponseWriter, r *http.Request) (installSettingsNow, bool) {
	s, err := p.readInstallSettings(r.Context())
	if err != nil {
		controlError(w, r, err)
		return s, false
	}
	if !s.public {
		controlError(w, r, apierr.NotFound())
		return s, false
	}
	return s, true
}

func setInstallHeaders(w http.ResponseWriter, contentType, etag, cacheControl string) {
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", cacheControl)
	h.Set("ETag", `"`+etag+`"`)
}

func (p *Plugin) serveInstallScript(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.publicInstall(w, r); !ok {
		return
	}
	if !p.install.Available() {
		controlError(w, r, apierr.NotFound())
		return
	}
	setInstallHeaders(w, "text/x-shellscript; charset=utf-8", sha256Hex(p.install.script), "no-cache")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(p.install.script))
}

func (p *Plugin) serveInstallCA(w http.ResponseWriter, r *http.Request) {
	s, ok := p.publicInstall(w, r)
	if !ok {
		return
	}
	if s.ca == nil {
		controlError(w, r, apierr.NotFound())
		return
	}
	setInstallHeaders(w, "application/x-pem-file", s.ca.sha256, "no-cache")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(s.ca.pem))
}

func (p *Plugin) serveInstallPackage(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.publicInstall(w, r); !ok {
		return
	}
	// The allowlist is the four names of this build: never a path, never a directory listing.
	pkg := p.install.pkg(r.PathValue("name"))
	if pkg == nil {
		controlError(w, r, apierr.NotFound())
		return
	}
	f, err := p.install.fsys.Open(pkg.name)
	if err != nil {
		controlError(w, r, fmt.Errorf("%w: open %s: %v", errUnavailable, pkg.name, err))
		return
	}
	defer func() { _ = f.Close() }()
	content, ok := f.(io.ReadSeeker)
	if !ok {
		controlError(w, r, fmt.Errorf("%w: %s is not seekable", errUnavailable, pkg.name))
		return
	}
	// The route is Streaming(): the host sets no write deadline, so a reader that stops reading would hold one of the
	// plugin's 64 slots for ever. Each write gets its own idle deadline instead. Without a way to set one, refuse.
	rc := http.NewResponseController(w)
	if err := rc.SetWriteDeadline(time.Now().Add(installIdle)); err != nil {
		controlError(w, r, fmt.Errorf("%w: no write deadline on this connection: %v", errUnavailable, err))
		return
	}
	// The final flush after the handler returns also needs a bound, so the deferred call sets one instead of clearing it.
	// The host's http.write_timeout (default 30 s) re-arms the deadline for the next request on a kept-alive connection,
	// but it may be 0; a stale deadline would then break the next response. So the connection is closed after a package
	// whatever the setting: a download is not a request that benefits from keep-alive. RFC 9113 forbids connection-specific
	// headers such as Connection in HTTP/2, so only an HTTP/1 response carries it; over HTTP/2 the per-write idle deadline
	// above is what frees the slot.
	defer func() { _ = rc.SetWriteDeadline(time.Now().Add(installIdle)) }()
	if r.ProtoMajor == 1 {
		w.Header().Set("Connection", "close")
	}
	setInstallHeaders(w, "application/octet-stream", pkg.sum, "public, max-age=31536000, immutable")
	w.Header().Set("Content-Disposition", `attachment; filename="`+pkg.name+`"`)
	http.ServeContent(&idleWriter{ResponseWriter: w, rc: rc, idle: installIdle}, r, "", time.Time{}, content)
}

// idleWriter gives every write its own deadline. It does not implement io.ReaderFrom on purpose: io.Copy would then
// hand the whole body to the connection in one call and skip the per-write deadline.
type idleWriter struct {
	http.ResponseWriter
	rc   *http.ResponseController
	idle time.Duration
}

func (w *idleWriter) Write(b []byte) (int, error) {
	if err := w.rc.SetWriteDeadline(time.Now().Add(w.idle)); err != nil {
		return 0, err
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the connection through this writer.
func (w *idleWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// installInfoBody is the reply of GET /cronhub/install/info.
type installInfoBody struct {
	Available     bool   `json:"available"`
	Public        bool   `json:"public"`
	RunnerVersion string `json:"runner_version,omitempty"`
	Origin        string `json:"origin,omitempty"`
	CASHA256      string `json:"ca_sha256,omitempty"`
	CAInvalid     bool   `json:"ca_invalid,omitempty"`
	OriginInvalid bool   `json:"origin_invalid,omitempty"`
}

// installInfo tells the dialog what it may put in the command. It needs cronhub:manage on exactly that workspace (the
// permission of bind and re-enroll), and a deleted workspace answers 404 like the writes do, though it is a read.
func (p *Plugin) installInfo(w http.ResponseWriter, r *http.Request) {
	scope, err := exactScope(r)
	if err == nil {
		err = p.authorize(r.Context(), "cronhub:manage", scope)
	}
	if err == nil {
		err = p.liveScope(r.Context(), scope.ID)
	}
	var s installSettingsNow
	if err == nil {
		s, err = p.readInstallSettings(r.Context())
	}
	if err != nil {
		controlError(w, r, err)
		return
	}
	body := installInfoBody{Available: p.install.Available(), Public: s.public, RunnerVersion: p.install.Version(), Origin: s.origin}
	if s.ca != nil {
		body.CASHA256 = s.ca.sha256
	}
	body.CAInvalid = s.caSet && s.ca == nil
	body.OriginInvalid = s.originSet && s.origin == ""
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, body)
}

// liveScope is requireLiveScope for a read.
func (p *Plugin) liveScope(ctx context.Context, scope uuid.UUID) error {
	if p.deps.DB == nil {
		return errUnavailable
	}
	return requireLiveScope(ctx, p.deps.DB, scope)
}
