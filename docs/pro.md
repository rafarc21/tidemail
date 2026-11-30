# Pro licence (maintainers)

TideMail is one app. Some optional features (activities, tasks, projects,
pipelines and insights) are part of **Pro**, which a licence switches on. Those
features, and installing and checking the licence, live entirely in the separate,
private TideContacts program. TideMail has no Pro commands, settings or checks;
this page documents the shared licence package that TideContacts imports.

## One list, one check

`github.com/allisonhere/tidemail/pro` is a small public package with only
standard-library dependencies, so every Pro program can import the same
verifier. It owns the list of features:

```go
pro.Activities, pro.Tasks, pro.Projects, pro.Pipelines, pro.Insights

e := pro.Load(path, time.Now())     // never fails; see e.State(), e.Err()
if e.Has(pro.Pipelines) { ... }     // the only question a feature asks
pro.Reason(pro.Pipelines)           // text for a disabled row: "Pipelines is a Pro feature"

lic, err := pro.Install(path, token, time.Now())   // checks first, then stores 0600
pro.Remove(path)
```

A new Pro feature adds one constant to `pro/pro.go`. Gates call `Has`; they never
test a licence themselves. A missing, invalid or expired licence licenses
nothing, and a feature the licence does not list is not licensed. Errors never
contain the licence text, and `Install` replaces an existing licence only with a
good one, atomically. Where the licence file lives is up to the program that uses
the package: every function takes the path.

## Licence format

`TM1.<kid>.<payload>.<signature>`

- `kid`: a short key id (`[a-z0-9]{1,8}`) choosing the public key, so keys can be
  rotated.
- `payload`: base64url (no padding) of JSON
  `{"v":1,"id":"lic_…","product":"tidemail","holder":"…","features":[…],"issued":<unix>,"expires":<unix, optional>}`.
- `signature`: Ed25519 over the ASCII text `TM1.<kid>.<payload>`, so the version
  and key id are signed too. A licence relabelled with another key id fails.

The payload is trusted only after the signature checks. Limits: the token is at
most 4096 bytes and the payload at most 2048; the holder is at most 80 plain
printable characters (a display name, never an email address); at most 32
features, each `[a-z][a-z0-9_]{0,31}`. Features this build does not know are
kept and ignored, so an older program runs a newer licence. A change an old
verifier cannot read gets a new prefix (`TM2`), and old programs say "needs a
newer version".

Checking is offline: no network, and a licence without an expiry never runs out.
Expiry uses the system clock.

## Keys

The package embeds only **public** keys (`pro/keys.go`). The private key is never
in this repository. To rotate, generate a new pair, add the public key under a new
id in `builtinKeys`, and sign new licences with the new id; remove an id to stop
trusting its licences. Licences are issued by a small tool that lives next to the
private key in the private Pro repository, built on `pro.Sign`.

## What this does and does not protect

The licence is a commercial key, not copy protection. In an open source tree the
check can be removed by anyone who builds their own copy. What keeps Pro features
Pro is that their code lives in the private TideContacts program, which checks the
licence. There is no revocation without a server; if that ever matters, a signed
list can ship inside releases.

## How Pro reaches TideMail users

TideContacts is launched by TideMail through the [plugin API](plugins/ui.md):
screens drawn by TideMail, or a terminal hand-over. The upgrade teaser and
buying a licence belong in TideContacts. Anything that needs a hook inside
TideMail itself lands here first as a generic extension point, and the private
side uses it.
