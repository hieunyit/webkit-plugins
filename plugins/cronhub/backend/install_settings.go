package backend

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/hieunyit/webkit/go/module"
)

// The plugin-wide install settings (docs/architecture/runner-oneline-install.md, section 4). They are declared one by
// one in plugin.yaml capabilities.settings, because a pattern would admit every later setting without an approval.
const (
	settingInstallPublic = "cronhub.install_public"
	settingInstallOrigin = "cronhub.install_origin"
	settingInstallCAPEM  = "cronhub.install_ca_pem"
)

// installOriginSchemaPattern is the JSON Schema twin of validInstallOrigin. The core validates a PATCH against it, and
// the plugin has no hook of its own on that write, so the schema is the first gate and validInstallOrigin the second.
const installOriginSchemaPattern = `^$|^https://[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*(:[0-9]{1,5})?$`

func installSettings() []module.SettingDef {
	return []module.SettingDef{{
		Key:     settingInstallPublic,
		Label:   module.I18n{"vi": "Cho phép cài runner bằng một dòng lệnh (tuyến công khai)", "en": "Serve the one-line runner install on public routes"},
		Schema:  []byte(`{"type":"boolean"}`),
		Default: []byte(`true`),
	}, {
		Key:     settingInstallOrigin,
		Label:   module.I18n{"vi": "Origin HTTPS mà runner dùng (https://host[:cổng])", "en": "HTTPS origin runners use (https://host[:port])"},
		Schema:  []byte(`{"type":"string","maxLength":270,"pattern":"` + installOriginSchemaPattern + `"}`),
		Default: []byte(`""`),
	}, {
		Key:     settingInstallCAPEM,
		Label:   module.I18n{"vi": "Chứng chỉ CA của máy chủ (một chứng chỉ PEM)", "en": "Server CA certificate (one PEM certificate)"},
		Schema:  []byte(`{"type":"string","maxLength":65536}`),
		Default: []byte(`""`),
	}}
}

var installOriginRe = regexp.MustCompile(`^https://[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*(:[0-9]{1,5})?$`)

// validInstallOrigin reports whether s is a bare https://host[:port]: a DNS name or an IPv4 address, and no path, query,
// fragment, user info, bracket, quote, space or control character. The browser pastes it into a command that a root
// shell runs, so nothing but letters, digits, dots, hyphens and one colon may get through. An IPv6 literal needs
// brackets, which a shell treats as a glob, so it is refused: use a host name.
func validInstallOrigin(s string) bool {
	if len(s) > 270 || !installOriginRe.MatchString(s) {
		return false
	}
	host := strings.TrimPrefix(s, "https://")
	if i := strings.IndexByte(host, ':'); i >= 0 {
		port, err := strconv.Atoi(host[i+1:])
		if err != nil || port < 1 || port > 65535 || strconv.Itoa(port) != host[i+1:] {
			return false
		}
		host = host[:i]
	}
	return len(host) <= 253
}

var (
	errInstallCANone  = errors.New("no certificate in the setting")
	errInstallCAKind  = errors.New("the setting holds something other than certificates")
	errInstallCAChain = errors.New("the setting holds several certificates and not exactly one self-signed CA")
)

// installCA is the one CA certificate the install serves.
type installCA struct {
	pem    []byte // canonical PEM: one CERTIFICATE block, LF line endings, 64-character lines, nothing else
	sha256 string // lowercase hex of SHA-256 over the DER: what `openssl x509 -fingerprint -sha256` prints, without colons
}

// parseInstallCA reduces the setting to exactly one certificate and re-encodes it from its DER.
//
// Text outside the PEM blocks and CRLF line endings are ignored. A block that is not a CERTIFICATE (a private key pasted
// by mistake), or that carries headers, or whose DER does not parse, is refused. A chain is reduced to its one
// self-signed CA, and refused when it has none or several: the pin must name the certificate the runner will trust.
func parseInstallCA(text string) (*installCA, error) {
	rest := []byte(text)
	var certs []*x509.Certificate
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" || len(block.Headers) > 0 {
			return nil, errInstallCAKind
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, err
		}
		if !hasCert(certs, cert) {
			certs = append(certs, cert)
		}
	}
	switch len(certs) {
	case 0:
		return nil, errInstallCANone
	case 1:
		return newInstallCA(certs[0]), nil
	}
	var roots []*x509.Certificate
	for _, c := range certs {
		if bytes.Equal(c.RawSubject, c.RawIssuer) && c.CheckSignatureFrom(c) == nil {
			roots = append(roots, c)
		}
	}
	if len(roots) != 1 {
		return nil, errInstallCAChain
	}
	return newInstallCA(roots[0]), nil
}

func hasCert(list []*x509.Certificate, c *x509.Certificate) bool {
	for _, have := range list {
		if bytes.Equal(have.Raw, c.Raw) {
			return true
		}
	}
	return false
}

func newInstallCA(c *x509.Certificate) *installCA {
	sum := sha256.Sum256(c.Raw)
	return &installCA{
		pem:    pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw}),
		sha256: hex.EncodeToString(sum[:]),
	}
}
