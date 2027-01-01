//go:build integration || fiscalrestore

package nfe

// SyntheticEventGate opens the event dispatcher against a loopback authority
// in database tests (B-BR-FIS-220). No released binary has this build tag.
func SyntheticEventGate() EventGate { return EventGate{synthetic: true} }
