package pro

import (
	"crypto/ed25519"
	"encoding/base64"
)

// builtinKeys are the public keys that licences are checked against, by key
// id. To rotate: generate a new pair, add its public key under a new id here,
// and sign new licences with it; remove an id to stop trusting its licences.
// The private keys are never kept in this repository.
var builtinKeys = map[string]string{
	"1": "zNpaiiAp2UXAMLe0U2LzftJLXK2/5oZYI9sGsK6PcG0=",
}

var defaultVerifier = func() *Verifier {
	keys := make(map[string]ed25519.PublicKey, len(builtinKeys))
	for kid, enc := range builtinKeys {
		raw, err := base64.StdEncoding.DecodeString(enc)
		if err != nil || len(raw) != ed25519.PublicKeySize {
			panic("pro: built-in public key " + kid + " is malformed")
		}
		keys[kid] = ed25519.PublicKey(raw)
	}
	return NewVerifier(keys)
}()
