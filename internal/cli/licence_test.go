package cli

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/allisonhere/tidemail/pro"
)

func licenceEnv(t *testing.T) string {
	t.Helper()
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	return filepath.Join(cfg, "tidemail", "licence")
}

func runLicence(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := RunLicence(args, strings.NewReader(stdin), &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestLicenceShowWithNothingInstalled(t *testing.T) {
	licenceEnv(t)
	code, out, _ := runLicence(t, "", "show")
	if code != 0 || !strings.Contains(out, "No licence installed") {
		t.Fatalf("%d %q", code, out)
	}
	code, out, _ = runLicence(t, "", "show", "--json")
	var rep licenceJSON
	if code != 0 || json.Unmarshal([]byte(out), &rep) != nil || rep.State != "none" || len(rep.Features) != len(pro.Features) {
		t.Fatalf("json: %d %q", code, out)
	}
	for _, f := range rep.Features {
		if f.Licensed {
			t.Fatalf("%s licensed with no licence", f.Name)
		}
	}
}

func TestLicenceInstallRefusesAndNeverEchoesTheToken(t *testing.T) {
	path := licenceEnv(t)
	// Signed by a key this build does not trust.
	_, priv, _ := ed25519.GenerateKey(nil)
	tok, err := pro.Sign(priv, "1", pro.Licence{ID: "lic_x", Features: []pro.Feature{pro.Tasks}, Issued: time.Now().Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	for name, arg := range map[string]string{"foreign": tok, "garbage": "not-a-licence-at-all-1234567890"} {
		code, out, errOut := runLicence(t, "", "install", arg)
		if code != 1 || !strings.Contains(errOut, "Not installed") || strings.Contains(out+errOut, arg) {
			t.Fatalf("%s: %d %q %q", name, code, out, errOut)
		}
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("a refused licence left a file behind")
	}
	if code, _, _ := runLicence(t, "", "install"); code != 2 {
		t.Fatalf("usage error code = %d", code)
	}
}

func TestLicenceShowReportsABrokenFileWithoutFailing(t *testing.T) {
	path := licenceEnv(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("TM1.1.secretbody.AAAA"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, _ := runLicence(t, "", "show")
	if code != 0 || !strings.Contains(out, "cannot be used") || strings.Contains(out, "secretbody") {
		t.Fatalf("%d %q", code, out)
	}
}

func TestLicenceRemoveIsIdempotent(t *testing.T) {
	path := licenceEnv(t)
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, []byte("x"), 0o600)
	for range 2 {
		if code, out, _ := runLicence(t, "", "remove"); code != 0 || !strings.Contains(out, "removed") {
			t.Fatalf("%d %q", code, out)
		}
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("still there")
	}
}

func TestLicenceHelpAndUnknown(t *testing.T) {
	licenceEnv(t)
	if code, out, _ := runLicence(t, "", "--help"); code != 0 || !strings.Contains(out, "install") {
		t.Fatalf("%d %q", code, out)
	}
	if code, _, errOut := runLicence(t, "", "bogus"); code != 2 || !strings.Contains(errOut, "unknown licence command") {
		t.Fatalf("%d %q", code, errOut)
	}
}

func TestLicenceInstallShowRemoveWithAValidLicence(t *testing.T) {
	path := licenceEnv(t)
	pub, priv, _ := ed25519.GenerateKey(nil)
	previous := licenceVerifier
	licenceVerifier = pro.NewVerifier(map[string]ed25519.PublicKey{"1": pub})
	t.Cleanup(func() { licenceVerifier = previous })

	tok, err := pro.Sign(priv, "1", pro.Licence{ID: "lic_ok", Holder: "Ada", Features: []pro.Feature{pro.Tasks, pro.Insights}, Issued: time.Now().Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	// Through stdin, so the token never appears in a process listing.
	code, out, errOut := runLicence(t, tok+"\n", "install", "-")
	if code != 0 || !strings.Contains(out, "Licence installed") || !strings.Contains(out, "✓ tasks") || !strings.Contains(out, "– pipelines") || strings.Contains(out+errOut, tok) {
		t.Fatalf("install: %d %q %q", code, out, errOut)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("licence file: %v %v", info, err)
	}

	code, out, _ = runLicence(t, "", "show", "--json")
	var rep licenceJSON
	if code != 0 || json.Unmarshal([]byte(out), &rep) != nil || rep.State != "valid" || rep.Holder != "Ada" || strings.Contains(out, tok) {
		t.Fatalf("show: %d %q", code, out)
	}
	licensed := map[string]bool{}
	for _, f := range rep.Features {
		licensed[f.Name] = f.Licensed
	}
	if !licensed["tasks"] || !licensed["insights"] || licensed["pipelines"] {
		t.Fatalf("features = %v", licensed)
	}

	if code, _, _ := runLicence(t, "", "remove"); code != 0 {
		t.Fatal("remove")
	}
	if code, out, _ := runLicence(t, "", "show"); code != 0 || !strings.Contains(out, "No licence installed") {
		t.Fatalf("after remove: %d %q", code, out)
	}
}
