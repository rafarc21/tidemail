// Package pro decides which optional ("Pro") features a licence unlocks.
//
// A licence is one pasteable token signed with an Ed25519 key. TideMail and the
// separate TideContacts program embed only the public key, so checking needs no
// server and no network, and nothing here can create a licence without the
// private key (which is never in this repository).
//
// The package uses only the standard library so every Pro program can import
// the same verifier. This check is a commercial key, not copy protection: in an
// open tree it can be removed, so the code of Pro features is kept in private
// programs, and this package only answers "is this feature licensed".
//
// Token format: TM1.<kid>.<payload>.<signature>
//
//	kid        short key id, selects the public key (allows key rotation)
//	payload    base64url (no padding) of a JSON object, see payload
//	signature  base64url of the Ed25519 signature over the ASCII text
//	           "TM1.<kid>.<payload>", so the version and key id are signed too
//
// Unknown features in a licence are ignored, so an older app can run a newer
// licence. A change that an old verifier cannot read gets a new version prefix.
package pro

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Feature names one optional capability.
type Feature string

// The features Pro can unlock. Add a constant here, never an ad-hoc string
// somewhere else, so one list says what exists.
const (
	Activities Feature = "activities"
	Tasks      Feature = "tasks"
	Projects   Feature = "projects"
	Pipelines  Feature = "pipelines"
	Insights   Feature = "insights"
)

// Features lists every feature this build knows, in display order.
var Features = []Feature{Activities, Tasks, Projects, Pipelines, Insights}

var featureLabels = map[Feature]string{
	Activities: "Activities",
	Tasks:      "Tasks",
	Projects:   "Projects",
	Pipelines:  "Pipelines",
	Insights:   "Insights",
}

// Label is the feature's display name ("" for an unknown feature).
func (f Feature) Label() string { return featureLabels[f] }

// Reason is the text to show next to a feature that is not licensed.
func Reason(f Feature) string {
	if l := f.Label(); l != "" {
		return l + " is a Pro feature"
	}
	return "This is a Pro feature"
}

const (
	// Product is the product name a licence must carry.
	Product = "tidemail"

	versionPrefix = "TM1"
	maxTokenBytes = 4096
	maxPayload    = 2048
	maxHolderLen  = 80
	maxFeatures   = 32
)

var (
	// ErrMalformed means the text is not a licence token.
	ErrMalformed = errors.New("not a valid licence")
	// ErrSignature means the token was not signed by a key this build trusts.
	ErrSignature = errors.New("licence signature is not valid")
	// ErrExpired means the licence has run out. Verify still returns it.
	ErrExpired = errors.New("licence has expired")
	// ErrVersion means the token needs a newer version of the app.
	ErrVersion = errors.New("licence needs a newer version of this app")
	// ErrNoKeys means this build has no signing key to check against.
	ErrNoKeys = errors.New("this build has no licence key")
)

var (
	kidPattern     = regexp.MustCompile(`^[a-z0-9]{1,8}$`)
	idPattern      = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)
	featurePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
)

// Licence is a verified licence.
type Licence struct {
	ID       string
	Holder   string // optional display name; never an email address
	Features []Feature
	Issued   time.Time
	Expires  time.Time // zero means it never expires
}

// payload is the signed JSON. Times are Unix seconds.
type payload struct {
	V        int      `json:"v"`
	ID       string   `json:"id"`
	Product  string   `json:"product"`
	Holder   string   `json:"holder,omitempty"`
	Features []string `json:"features"`
	Issued   int64    `json:"issued"`
	Expires  int64    `json:"expires,omitempty"`
}

// Verifier checks tokens against a set of public keys.
type Verifier struct{ keys map[string]ed25519.PublicKey }

// NewVerifier returns a verifier for the given key ids and public keys. The
// application uses the embedded keys through the package-level functions; tests
// and issuing tools build their own.
func NewVerifier(keys map[string]ed25519.PublicKey) *Verifier {
	return &Verifier{keys: keys}
}

// Verify checks a token and returns the licence it carries. A licence whose
// expiry has passed is returned together with ErrExpired so a caller can say
// when it ended; it grants nothing.
func (v *Verifier) Verify(token string, now time.Time) (Licence, error) {
	token = strings.TrimSpace(token)
	if len(token) == 0 || len(token) > maxTokenBytes {
		return Licence{}, ErrMalformed
	}
	parts := strings.Split(token, ".")
	if len(parts) != 4 || parts[0] != versionPrefix {
		if len(parts) == 4 && strings.HasPrefix(parts[0], "TM") && parts[0] > versionPrefix {
			return Licence{}, ErrVersion
		}
		return Licence{}, ErrMalformed
	}
	kid, enc, encSig := parts[1], parts[2], parts[3]
	if !kidPattern.MatchString(kid) {
		return Licence{}, ErrMalformed
	}
	sig, err := base64.RawURLEncoding.DecodeString(encSig)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return Licence{}, ErrMalformed
	}
	if len(enc) == 0 || base64.RawURLEncoding.DecodedLen(len(enc)) > maxPayload {
		return Licence{}, ErrMalformed
	}
	raw, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil {
		return Licence{}, ErrMalformed
	}
	if v == nil || len(v.keys) == 0 {
		return Licence{}, ErrNoKeys
	}
	pub, ok := v.keys[kid]
	if !ok || !ed25519.Verify(pub, []byte(versionPrefix+"."+kid+"."+enc), sig) {
		return Licence{}, ErrSignature
	}

	// Only now is the payload trusted.
	var p payload
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&p); err != nil || dec.More() {
		return Licence{}, ErrMalformed
	}
	if p.V != 1 {
		return Licence{}, ErrVersion
	}
	lic, err := p.licence()
	if err != nil {
		return Licence{}, err
	}
	if !lic.Expires.IsZero() && now.After(lic.Expires) {
		return lic, ErrExpired
	}
	return lic, nil
}

func (p payload) licence() (Licence, error) {
	if p.Product != Product || !idPattern.MatchString(p.ID) || p.Issued <= 0 || len(p.Features) > maxFeatures {
		return Licence{}, ErrMalformed
	}
	if !plainHolder(p.Holder) || (p.Expires != 0 && p.Expires <= p.Issued) {
		return Licence{}, ErrMalformed
	}
	lic := Licence{ID: p.ID, Holder: p.Holder, Issued: time.Unix(p.Issued, 0).UTC()}
	if p.Expires != 0 {
		lic.Expires = time.Unix(p.Expires, 0).UTC()
	}
	seen := map[string]bool{}
	for _, name := range p.Features {
		if !featurePattern.MatchString(name) {
			return Licence{}, ErrMalformed
		}
		if !seen[name] {
			seen[name] = true
			lic.Features = append(lic.Features, Feature(name))
		}
	}
	return lic, nil
}

func plainHolder(s string) bool {
	if utf8.RuneCountInString(s) > maxHolderLen || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

// Sign builds a token for lic with a private key. It exists for the issuing
// tool (which lives with the private key, outside this repository) and for
// tests; without the private key it is of no use.
func Sign(priv ed25519.PrivateKey, kid string, lic Licence) (string, error) {
	p := payload{V: 1, ID: lic.ID, Product: Product, Holder: lic.Holder, Issued: lic.Issued.Unix()}
	if !lic.Expires.IsZero() {
		p.Expires = lic.Expires.Unix()
	}
	for _, f := range lic.Features {
		p.Features = append(p.Features, string(f))
	}
	if p.Features == nil {
		p.Features = []string{}
	}
	if !kidPattern.MatchString(kid) {
		return "", fmt.Errorf("key id %q must be 1-8 characters of a-z, 0-9", kid)
	}
	if _, err := p.licence(); err != nil {
		return "", fmt.Errorf("licence fields are invalid: %w", err)
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding.EncodeToString(raw)
	sig := ed25519.Sign(priv, []byte(versionPrefix+"."+kid+"."+enc))
	return versionPrefix + "." + kid + "." + enc + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// State is what a loaded licence amounts to.
type State int

const (
	// StateNone: no licence is installed.
	StateNone State = iota
	// StateValid: a good licence is installed.
	StateValid
	// StateExpired: a good licence is installed but has run out.
	StateExpired
	// StateInvalid: something is installed that is not a good licence.
	StateInvalid
)

// Entitlements is an immutable snapshot of what is licensed. The zero value
// licenses nothing.
type Entitlements struct {
	state State
	lic   Licence
	err   error
	has   map[Feature]bool
}

// FromToken checks a token and returns what it entitles.
func (v *Verifier) FromToken(token string, now time.Time) Entitlements {
	lic, err := v.Verify(token, now)
	switch {
	case err == nil:
		has := make(map[Feature]bool, len(lic.Features))
		for _, f := range lic.Features {
			has[f] = true
		}
		return Entitlements{state: StateValid, lic: lic, has: has}
	case errors.Is(err, ErrExpired):
		return Entitlements{state: StateExpired, lic: lic, err: err}
	default:
		return Entitlements{state: StateInvalid, err: err}
	}
}

// Load reads the licence file at path and returns what it entitles. It never
// fails: a missing file is StateNone, and anything unreadable or wrong is
// StateInvalid with the reason in Err. The file is at most a few KiB.
func (v *Verifier) Load(path string, now time.Time) Entitlements {
	data, err := readLicenceFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return Entitlements{}
	case err != nil:
		return Entitlements{state: StateInvalid, err: err}
	}
	return v.FromToken(string(data), now)
}

func readLicenceFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxTokenBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxTokenBytes {
		return nil, ErrMalformed
	}
	return data, nil
}

// Install verifies token and, only if it is good, writes it to path (mode 0600,
// replacing any earlier licence atomically). An expired licence is refused.
func (v *Verifier) Install(path, token string, now time.Time) (Licence, error) {
	lic, err := v.Verify(token, now)
	if err != nil {
		return lic, err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Licence{}, err
	}
	tmp, err := os.CreateTemp(dir, ".licence-*")
	if err != nil {
		return Licence{}, err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.WriteString(strings.TrimSpace(token) + "\n"); err != nil {
		tmp.Close()
		return Licence{}, err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return Licence{}, err
	}
	if err := tmp.Close(); err != nil {
		return Licence{}, err
	}
	if err := os.Rename(name, path); err != nil {
		return Licence{}, err
	}
	return lic, nil
}

// Remove deletes the licence file. A missing file is not an error.
func Remove(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Has reports whether f is licensed: the licence is valid and lists f. An
// expired, invalid or missing licence licenses nothing.
func (e Entitlements) Has(f Feature) bool { return e.state == StateValid && e.has[f] }

// State is the licence's state.
func (e Entitlements) State() State { return e.state }

// Licence returns the installed licence when it is valid or expired.
func (e Entitlements) Licence() (Licence, bool) {
	return e.lic, e.state == StateValid || e.state == StateExpired
}

// Err explains StateExpired and StateInvalid. It never contains the token.
func (e Entitlements) Err() error { return e.err }

// Default returns the verifier for the keys built into this program.
func Default() *Verifier { return defaultVerifier }

// Verify checks a token against the built-in keys.
func Verify(token string, now time.Time) (Licence, error) {
	return defaultVerifier.Verify(token, now)
}

// Load reads path and checks it against the built-in keys.
func Load(path string, now time.Time) Entitlements { return defaultVerifier.Load(path, now) }

// Install checks token against the built-in keys and stores it at path.
func Install(path, token string, now time.Time) (Licence, error) {
	return defaultVerifier.Install(path, token, now)
}
