package registrysync

// Refusal holds a whole edition: it is not published, and the last good one
// stays. Reason is a code of contracts/testdata/anp-source.
type Refusal struct{ Reason string }

func (r Refusal) Error() string { return "registry edition held: " + r.Reason }
