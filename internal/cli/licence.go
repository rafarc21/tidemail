package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/allisonhere/tidemail/internal/config"
	"github.com/allisonhere/tidemail/pro"
)

// maxLicenceInput bounds a licence read from standard input.
const maxLicenceInput = 8 << 10

// licenceVerifier checks licences against the keys built into this program.
// Tests replace it with their own key.
var licenceVerifier = pro.Default()

// RunLicence handles the arguments after the top-level "licence" command:
// install, show and remove the Pro licence file. It never touches mail or the
// cache, and it never prints the licence token back.
func RunLicence(args []string, in io.Reader, out, errOut io.Writer) int {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		printLicenceHelp(out)
		return 0
	}
	path, err := config.LicencePath()
	if err != nil {
		_, _ = fmt.Fprintln(errOut, "cannot find the TideMail configuration directory")
		return 1
	}
	switch args[0] {
	case "install":
		return licenceInstall(args[1:], path, in, out, errOut)
	case "show":
		return licenceShow(args[1:], path, out, errOut)
	case "remove":
		if err := pro.Remove(path); err != nil {
			_, _ = fmt.Fprintln(errOut, "could not remove the licence:", err)
			return 1
		}
		_, _ = fmt.Fprintln(out, "Licence removed. Pro features are off.")
		return 0
	default:
		_, _ = fmt.Fprintf(errOut, "unknown licence command %q\n\n", args[0])
		printLicenceHelp(errOut)
		return 2
	}
}

func printLicenceHelp(w io.Writer) {
	_, _ = fmt.Fprintln(w, "Usage: tidemail licence <command>")
	_, _ = fmt.Fprintln(w)
	_, _ = fmt.Fprintln(w, "Commands:")
	_, _ = fmt.Fprintln(w, "  install <licence>|-   check a licence and store it (use - to read it from stdin)")
	_, _ = fmt.Fprintln(w, "  show [--json]         show which Pro features the installed licence unlocks")
	_, _ = fmt.Fprintln(w, "  remove                delete the installed licence")
	_, _ = fmt.Fprintln(w)
	_, _ = fmt.Fprintln(w, "The licence is a file in the TideMail configuration folder (next to config.toml).")
	_, _ = fmt.Fprintln(w, "It is checked on this computer; nothing is sent anywhere. \"license\" also works.")
}

func licenceInstall(args []string, path string, in io.Reader, out, errOut io.Writer) int {
	if len(args) != 1 {
		_, _ = fmt.Fprintln(errOut, "usage: tidemail licence install <licence>|-")
		return 2
	}
	token := args[0]
	if token == "-" {
		data, err := io.ReadAll(io.LimitReader(in, maxLicenceInput+1))
		if err != nil || len(data) > maxLicenceInput {
			_, _ = fmt.Fprintln(errOut, "could not read a licence from standard input")
			return 1
		}
		token = string(data)
	}
	lic, err := licenceVerifier.Install(path, token, time.Now())
	if err != nil {
		_, _ = fmt.Fprintln(errOut, "Not installed:", licenceProblem(err, lic))
		return 1
	}
	_, _ = fmt.Fprintln(out, "Licence installed.")
	printLicence(out, licenceVerifier.FromToken(token, time.Now()))
	return 0
}

// licenceProblem turns a verification error into a plain sentence. It never
// includes the licence text.
func licenceProblem(err error, lic pro.Licence) string {
	switch {
	case errors.Is(err, pro.ErrExpired):
		return "this licence expired on " + lic.Expires.Format("2006-01-02") + "."
	case errors.Is(err, pro.ErrSignature):
		return "this licence was not issued for this app, or it was changed."
	case errors.Is(err, pro.ErrVersion):
		return "this licence needs a newer version of TideMail."
	case errors.Is(err, pro.ErrNoKeys):
		return "this build of TideMail cannot check licences."
	case errors.Is(err, pro.ErrMalformed):
		return "that is not a licence. Copy it again, in one piece."
	}
	return err.Error()
}

type licenceFeatureJSON struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Licensed bool   `json:"licensed"`
}

type licenceJSON struct {
	State    string               `json:"state"`
	Problem  string               `json:"problem,omitempty"`
	ID       string               `json:"id,omitempty"`
	Holder   string               `json:"holder,omitempty"`
	Issued   string               `json:"issued,omitempty"`
	Expires  string               `json:"expires,omitempty"`
	Features []licenceFeatureJSON `json:"features"`
}

func licenceStateName(s pro.State) string {
	switch s {
	case pro.StateValid:
		return "valid"
	case pro.StateExpired:
		return "expired"
	case pro.StateInvalid:
		return "invalid"
	}
	return "none"
}

func licenceReport(e pro.Entitlements) licenceJSON {
	r := licenceJSON{State: licenceStateName(e.State())}
	if err := e.Err(); err != nil {
		lic, _ := e.Licence()
		r.Problem = licenceProblem(err, lic)
	}
	if lic, ok := e.Licence(); ok {
		r.ID, r.Holder = lic.ID, lic.Holder
		r.Issued = lic.Issued.Format("2006-01-02")
		if !lic.Expires.IsZero() {
			r.Expires = lic.Expires.Format("2006-01-02")
		}
	}
	for _, f := range pro.Features {
		r.Features = append(r.Features, licenceFeatureJSON{Name: string(f), Label: f.Label(), Licensed: e.Has(f)})
	}
	return r
}

func licenceShow(args []string, path string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("tidemail licence show", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "print machine-readable JSON")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		_, _ = fmt.Fprintln(errOut, "usage: tidemail licence show [--json]")
		return 2
	}
	e := licenceVerifier.Load(path, time.Now())
	if *asJSON {
		return writeJSONResult(out, licenceReport(e), false)
	}
	printLicence(out, e)
	return 0
}

func printLicence(out io.Writer, e pro.Entitlements) {
	switch e.State() {
	case pro.StateNone:
		_, _ = fmt.Fprintln(out, "No licence installed. Pro features are off.")
		return
	case pro.StateInvalid:
		lic, _ := e.Licence()
		_, _ = fmt.Fprintln(out, "The installed licence cannot be used:", licenceProblem(e.Err(), lic))
		_, _ = fmt.Fprintln(out, "Install a new one with: tidemail licence install <licence>")
		return
	}
	lic, _ := e.Licence()
	if e.State() == pro.StateExpired {
		_, _ = fmt.Fprintln(out, "Licence expired on", lic.Expires.Format("2006-01-02")+". Pro features are off.")
	} else {
		_, _ = fmt.Fprintln(out, "Licence valid.")
	}
	if lic.Holder != "" {
		_, _ = fmt.Fprintln(out, "Licensed to:", lic.Holder)
	}
	_, _ = fmt.Fprintln(out, "Licence ID:", lic.ID)
	if lic.Expires.IsZero() {
		_, _ = fmt.Fprintln(out, "Expires: never")
	} else if e.State() == pro.StateValid {
		_, _ = fmt.Fprintln(out, "Expires:", lic.Expires.Format("2006-01-02"))
	}
	_, _ = fmt.Fprintln(out, "Features:")
	for _, f := range pro.Features {
		mark := "–"
		if e.Has(f) {
			mark = "✓"
		}
		_, _ = fmt.Fprintf(out, "  %s %s\n", mark, strings.ToLower(f.Label()))
	}
}
