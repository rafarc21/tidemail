# Pro licence

TideMail is one app. Some optional features (activities, tasks, projects,
pipelines and insights) are part of **Pro**, which is switched on by a licence
you buy. Everything else stays free and complete. This page covers the licence
for users and the design for maintainers. The upgrade teaser in the interface is
not shown yet.

## For users

```sh
tidemail licence install <licence>      # or: tidemail licence install -   (reads stdin)
tidemail licence show [--json]
tidemail licence remove
```

A licence is one line of text, about 300 characters, starting `TM1.`. `install`
checks it, and only a good one is stored; a bad or expired licence never
replaces a working one. It is saved as `licence` next to `config.toml`
(`~/.config/tidemail/licence`, mode 0600). `show` lists the features it unlocks
and when it expires. `license` is accepted as a spelling.

The check happens on your computer. TideMail never sends the licence or
anything about you anywhere, and it works offline. A licence without an expiry
date never runs out. If one has an expiry and it passes, Pro features switch off
until you install a new licence; nothing else changes and no data is touched.

TideMail never prints your licence back, in errors or in logs.

## For maintainers

### One list, one check

`github.com/allisonhere/tidemail/pro` is a small public package with only
standard-library dependencies, so the separate TideContacts program and any other
Pro program import the same verifier. It owns the list of features:

```go
pro.Activities, pro.Tasks, pro.Projects, pro.Pipelines, pro.Insights

e := pro.Load(path, time.Now())     // never fails; see e.State(), e.Err()
if e.Has(pro.Pipelines) { ... }     // the only question a feature asks
pro.Reason(pro.Pipelines)           // text for a disabled row: "Pipelines is a Pro feature"
```

A new Pro feature adds one constant to `pro/pro.go`. Gates call `Has`; they never
test a licence themselves. A missing, invalid or expired licence licenses
nothing, and a feature the licence does not list is not licensed.

### Licence format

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
kept and ignored, so an older app runs a newer licence. A change an old verifier
cannot read gets a new prefix (`TM2`) and old apps say "needs a newer version".

### Keys

The app embeds only **public** keys (`pro/keys.go`). The private key is never in
this repository. To rotate, generate a new pair, add the public key under a new id
in `builtinKeys`, and sign new licences with the new id; remove an id to stop
trusting its licences. Licences are issued by a small tool that lives next to the
private key in the private Pro repository, built on `pro.Sign`.

### What this does and does not protect

The licence is a commercial key, not copy protection. In an open source tree the
check can be removed by anyone who builds their own copy. What keeps Pro features
Pro is that their code lives in the private Pro programs, which check the same
licence. There is no revocation without a server; if that ever matters, a signed
list can ship inside releases.

### Where Pro features live

Pro features are separate programs (TideContacts) that TideMail launches through
the [plugin API](plugins/ui.md): screens drawn by TideMail, or a terminal
hand-over. The public repository defines no Pro behaviour beyond this package.
Anything that needs a hook inside TideMail itself lands here first as a generic
extension point, and the private side uses it.
