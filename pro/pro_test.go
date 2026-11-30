package pro

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

type keyset struct {
	pub  ed25519.PublicKey
	priv ed25519.PrivateKey
	v    *Verifier
}

func newKeyset(t testing.TB) keyset {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return keyset{pub, priv, NewVerifier(map[string]ed25519.PublicKey{"k1": pub})}
}

func lic(features ...Feature) Licence {
	return Licence{ID: "lic_abc123", Holder: "Ada Lovelace", Features: features, Issued: t0.Add(-time.Hour)}
}

func sign(t testing.TB, k keyset, l Licence) string {
	t.Helper()
	tok, err := Sign(k.priv, "k1", l)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// signRaw signs an arbitrary payload, so tests can build tokens the issuing
// code would refuse to create.
func signRaw(t testing.TB, k keyset, kid string, p any) string {
	t.Helper()
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding.EncodeToString(raw)
	sig := ed25519.Sign(k.priv, []byte("TM1."+kid+"."+enc))
	return "TM1." + kid + "." + enc + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestRoundTrip(t *testing.T) {
	k := newKeyset(t)
	l := lic(Activities, Pipelines)
	l.Expires = t0.Add(24 * time.Hour)
	got, err := k.v.Verify("  "+sign(t, k, l)+"\n", t0)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != l.ID || got.Holder != l.Holder || !got.Issued.Equal(l.Issued) || !got.Expires.Equal(l.Expires) {
		t.Fatalf("licence changed in transit: %+v", got)
	}
	if len(got.Features) != 2 || got.Features[0] != Activities || got.Features[1] != Pipelines {
		t.Fatalf("features = %v", got.Features)
	}
	e := k.v.FromToken(sign(t, k, l), t0)
	if e.State() != StateValid || !e.Has(Activities) || !e.Has(Pipelines) || e.Has(Tasks) {
		t.Fatalf("entitlements wrong: state %v", e.State())
	}
}

func TestPerpetualLicenceNeverExpires(t *testing.T) {
	k := newKeyset(t)
	tok := sign(t, k, lic(Insights))
	if e := k.v.FromToken(tok, t0.AddDate(50, 0, 0)); !e.Has(Insights) {
		t.Fatal("a licence without an expiry must stay valid")
	}
}

func TestExpiryBoundary(t *testing.T) {
	k := newKeyset(t)
	l := lic(Tasks)
	l.Expires = t0
	tok := sign(t, k, l)
	if e := k.v.FromToken(tok, t0); !e.Has(Tasks) {
		t.Fatal("valid up to and including the expiry second")
	}
	got, err := k.v.Verify(tok, t0.Add(time.Second))
	if !errors.Is(err, ErrExpired) || got.ID == "" {
		t.Fatalf("want ErrExpired with the licence, got %v %+v", err, got)
	}
	e := k.v.FromToken(tok, t0.Add(time.Second))
	if e.Has(Tasks) || e.State() != StateExpired {
		t.Fatal("an expired licence grants nothing")
	}
	if l, ok := e.Licence(); !ok || l.Expires.IsZero() {
		t.Fatal("an expired licence is still reported, so the app can say when it ended")
	}
}

func TestTamperingIsRejected(t *testing.T) {
	k := newKeyset(t)
	tok := sign(t, k, lic(Tasks))
	parts := strings.Split(tok, ".")

	// A different payload under the original signature.
	forged := signRaw(t, newKeyset(t), "k1", payload{V: 1, ID: "lic_abc123", Product: Product, Features: []string{"tasks", "pipelines"}, Issued: 1})
	fp := strings.Split(forged, ".")
	for name, bad := range map[string]string{
		"swapped payload":   strings.Join([]string{parts[0], parts[1], fp[2], parts[3]}, "."),
		"signed by another": forged,
		"flipped sig char":  tok[:len(tok)-2] + flip(tok[len(tok)-2]) + tok[len(tok)-1:],
		"flipped payload":   parts[0] + "." + parts[1] + "." + flipAt(parts[2], 5) + "." + parts[3],
	} {
		if _, err := k.v.Verify(bad, t0); !errors.Is(err, ErrSignature) && !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: err = %v", name, err)
		}
		if k.v.FromToken(bad, t0).Has(Tasks) || k.v.FromToken(bad, t0).Has(Pipelines) {
			t.Errorf("%s: tampered token granted a feature", name)
		}
	}
}

func flip(c byte) string {
	if c == 'A' {
		return "B"
	}
	return "A"
}

func flipAt(s string, i int) string { return s[:i] + flip(s[i]) + s[i+1:] }

func TestKeyIDIsPartOfTheSignature(t *testing.T) {
	a, b := newKeyset(t), newKeyset(t)
	v := NewVerifier(map[string]ed25519.PublicKey{"k1": a.pub, "k2": a.pub, "k3": b.pub})
	tok := sign(t, a, lic(Tasks))
	if _, err := v.Verify(tok, t0); err != nil {
		t.Fatal(err)
	}
	// Relabelling the token with another key id, even one with the same key,
	// breaks the signature because the id is signed.
	relabel := strings.Replace(tok, "TM1.k1.", "TM1.k2.", 1)
	if _, err := v.Verify(relabel, t0); !errors.Is(err, ErrSignature) {
		t.Fatalf("relabelled token: %v", err)
	}
	if _, err := v.Verify(strings.Replace(tok, "TM1.k1.", "TM1.k9.", 1), t0); !errors.Is(err, ErrSignature) {
		t.Fatal("an unknown key id must fail the signature check")
	}
}

func TestMalformedTokens(t *testing.T) {
	k := newKeyset(t)
	good := sign(t, k, lic(Tasks))
	for name, tok := range map[string]string{
		"empty":         "",
		"spaces":        "   ",
		"garbage":       "hello world",
		"three parts":   "TM1.k1.abc",
		"five parts":    good + ".x",
		"bad kid":       strings.Replace(good, "TM1.k1.", "TM1.K!.", 1),
		"bad base64":    "TM1.k1.@@@.@@@",
		"short sig":     "TM1.k1." + strings.Split(good, ".")[2] + ".AAAA",
		"truncated":     good[:len(good)/2],
		"oversized":     "TM1.k1." + strings.Repeat("A", 5000) + ".AAAA",
		"empty payload": "TM1.k1..AAAA",
	} {
		if _, err := k.v.Verify(tok, t0); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: err = %v, want ErrMalformed", name, err)
		}
		if e := k.v.FromToken(tok, t0); e.Has(Tasks) || e.Has(Activities) {
			t.Errorf("%s granted a feature", name)
		}
	}
	if _, err := k.v.Verify("TM2.k1.abc.def", t0); !errors.Is(err, ErrVersion) {
		t.Fatalf("a newer version prefix must say so, got %v", err)
	}
}

func TestSignedButInvalidPayloadsAreRejected(t *testing.T) {
	k := newKeyset(t)
	ok := payload{V: 1, ID: "lic_1", Product: Product, Features: []string{"tasks"}, Issued: 100}
	mod := func(f func(p *payload)) payload { p := ok; f(&p); return p }
	for name, p := range map[string]payload{
		"other product":    mod(func(p *payload) { p.Product = "other" }),
		"bad id":           mod(func(p *payload) { p.ID = "has space" }),
		"no issue time":    mod(func(p *payload) { p.Issued = 0 }),
		"expires first":    mod(func(p *payload) { p.Expires = 50 }),
		"control in name":  mod(func(p *payload) { p.Holder = "A\x1b[31mB" }),
		"bidi in name":     mod(func(p *payload) { p.Holder = "A\u202eB" }),
		"long name":        mod(func(p *payload) { p.Holder = strings.Repeat("x", 81) }),
		"bad feature name": mod(func(p *payload) { p.Features = []string{"Tasks!"} }),
		"many features": mod(func(p *payload) {
			p.Features = make([]string, 33)
			for i := range p.Features {
				p.Features[i] = "f"
			}
		}),
	} {
		if _, err := k.v.Verify(signRaw(t, k, "k1", p), t0); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: err = %v, want ErrMalformed", name, err)
		}
	}
	if _, err := k.v.Verify(signRaw(t, k, "k1", mod(func(p *payload) { p.V = 2 })), t0); !errors.Is(err, ErrVersion) {
		t.Fatal("payload version 2 must be ErrVersion")
	}
	if _, err := k.v.Verify(signRaw(t, k, "k1", ok), t0); err != nil {
		t.Fatalf("the baseline payload must verify: %v", err)
	}
}

func TestUnknownFeaturesAreIgnoredAndDuplicatesCollapse(t *testing.T) {
	k := newKeyset(t)
	p := payload{V: 1, ID: "lic_1", Product: Product, Features: []string{"tasks", "tasks", "from_the_future"}, Issued: 100}
	e := k.v.FromToken(signRaw(t, k, "k1", p), t0)
	if e.State() != StateValid || !e.Has(Tasks) || e.Has(Pipelines) {
		t.Fatal("a newer licence must still work in this build")
	}
	if l, _ := e.Licence(); len(l.Features) != 3-1 {
		t.Fatalf("features = %v", l.Features)
	}
	if e.Has(Feature("")) || e.Has(Feature("nope")) {
		t.Fatal("unlisted features are never licensed")
	}
}

func TestSignRefusesInvalidLicences(t *testing.T) {
	k := newKeyset(t)
	bad := lic(Tasks)
	bad.ID = ""
	if _, err := Sign(k.priv, "k1", bad); err == nil {
		t.Fatal("empty id")
	}
	if _, err := Sign(k.priv, "BAD KID", lic(Tasks)); err == nil {
		t.Fatal("bad key id")
	}
	e := lic(Tasks)
	e.Expires = e.Issued
	if _, err := Sign(k.priv, "k1", e); err == nil {
		t.Fatal("expiry must follow the issue time")
	}
}

func TestZeroValueAndNoKeys(t *testing.T) {
	var e Entitlements
	if e.State() != StateNone || e.Has(Tasks) {
		t.Fatal("the zero value licenses nothing")
	}
	k := newKeyset(t)
	tok := sign(t, k, lic(Tasks))
	var none *Verifier
	if _, err := none.Verify(tok, t0); !errors.Is(err, ErrNoKeys) {
		t.Fatalf("a build without keys: %v", err)
	}
	if _, err := NewVerifier(nil).Verify(tok, t0); !errors.Is(err, ErrNoKeys) {
		t.Fatalf("empty key set: %v", err)
	}
}

func TestBuiltinKeysParseAndRejectForeignLicences(t *testing.T) {
	if len(defaultVerifier.keys) == 0 {
		t.Fatal("the build must embed a public key")
	}
	other := newKeyset(t)
	if _, err := Verify(sign(t, other, lic(Tasks)), t0); !errors.Is(err, ErrSignature) {
		t.Fatalf("a licence signed by an unknown key must not verify, got %v", err)
	}
}

func TestInstallLoadRemove(t *testing.T) {
	k := newKeyset(t)
	path := filepath.Join(t.TempDir(), "nested", "licence")

	if e := k.v.Load(path, t0); e.State() != StateNone {
		t.Fatalf("missing file: %v", e.State())
	}
	l, err := k.v.Install(path, "  "+sign(t, k, lic(Tasks))+"  \n", t0)
	if err != nil || l.ID != "lic_abc123" {
		t.Fatalf("install: %v %+v", err, l)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("licence file mode = %v", info.Mode().Perm())
	}
	if e := k.v.Load(path, t0); !e.Has(Tasks) {
		t.Fatal("an installed licence must load")
	}

	// A bad or expired token never replaces a good licence.
	before, _ := os.ReadFile(path)
	exp := lic(Pipelines)
	exp.Expires = t0.Add(-time.Minute)
	for name, tok := range map[string]string{"garbage": "nonsense", "expired": sign(t, k, exp), "foreign": sign(t, newKeyset(t), lic(Pipelines))} {
		if _, err := k.v.Install(path, tok, t0); err == nil {
			t.Fatalf("%s was installed", name)
		}
		if after, _ := os.ReadFile(path); string(after) != string(before) {
			t.Fatalf("%s replaced the good licence", name)
		}
	}
	if ents, _ := os.ReadDir(filepath.Dir(path)); len(ents) != 1 {
		t.Fatalf("temporary files left behind: %v", ents)
	}

	if err := Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := Remove(path); err != nil {
		t.Fatal("removing a missing licence is not an error")
	}
	if e := k.v.Load(path, t0); e.State() != StateNone {
		t.Fatal("removed")
	}
}

func TestLoadNeverEchoesTheFileAndNeverFails(t *testing.T) {
	k := newKeyset(t)
	dir := t.TempDir()
	secret := "TM1.k1.supersecrettokenbody.AAAA"
	garbage := filepath.Join(dir, "garbage")
	os.WriteFile(garbage, []byte(secret), 0o600)
	e := k.v.Load(garbage, t0)
	if e.State() != StateInvalid || e.Err() == nil || strings.Contains(e.Err().Error(), "supersecret") || e.Has(Tasks) {
		t.Fatalf("garbage file: state %v err %v", e.State(), e.Err())
	}
	big := filepath.Join(dir, "big")
	os.WriteFile(big, []byte(strings.Repeat("A", 10000)), 0o600)
	if e := k.v.Load(big, t0); e.State() != StateInvalid {
		t.Fatal("an oversized file is invalid, not read whole")
	}
	if e := k.v.Load(dir, t0); e.State() != StateInvalid {
		t.Fatalf("a directory in place of the file: %v", e.State())
	}
}

func TestReasons(t *testing.T) {
	for _, f := range Features {
		if f.Label() == "" || !strings.Contains(Reason(f), f.Label()) {
			t.Errorf("%s has no label or reason", f)
		}
	}
	if Reason(Feature("x")) == "" {
		t.Fatal("an unknown feature still gets a reason")
	}
}

func FuzzVerify(f *testing.F) {
	k := newKeyset(f)
	good, _ := Sign(k.priv, "k1", lic(Tasks, Insights))
	for _, s := range []string{good, "", "TM1.k1..", "TM1.k1.e30.AAAA", "TM2.x.y.z", good[:20], strings.ToUpper(good)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		e := k.v.FromToken(s, t0)
		if e.State() != StateValid && (e.Has(Tasks) || e.Has(Insights)) {
			t.Fatal("a token that is not valid granted a feature")
		}
		if err := e.Err(); err != nil && len(s) > 12 && strings.Contains(err.Error(), s) {
			t.Fatal("an error echoed the token")
		}
		if e.State() == StateValid && strings.TrimSpace(s) != good {
			// Only the original (modulo whitespace) may verify: nothing in the
			// fuzzer holds the private key.
			t.Fatalf("a forged token verified: %q", s)
		}
	})
}
