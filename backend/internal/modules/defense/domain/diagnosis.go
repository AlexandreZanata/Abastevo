package domain

import (
	"errors"
	"slices"
)

// Option is one answer the AI may choose (B-BR-DEF-13). ID is what crosses the
// wire; Meaning is written by us and explains the choice to the model.
type Option struct {
	ID      string
	Meaning string
}

// Causes lists what an incident can be. The backoffice has its own words for
// each ID, so no text of a model ever reaches a person.
var Causes = []Option{
	{"flood", "Many requests meant to exhaust the service, from few or many clients."},
	{"scraping", "Automated copying of public data, spread over many different records."},
	{"credential_guessing", "Repeated attempts to guess keys, codes or invitations."},
	{"signup_abuse", "Mass creation of accounts by a program."},
	{"content_abuse", "Abusive or false contributions sent in quantity."},
	{"payment_abuse", "Forged payment or store notifications."},
	{"vulnerability_search", "Search for weak points: unknown addresses, malformed requests, forced errors."},
	{"product_defect", "A fault of our own application or server that makes honest clients repeat requests."},
	{"normal_peak", "Many honest people at the same time."},
	{"unclear", "The numbers do not show a cause."},
}

// Advices lists what a person can do about it.
var Advices = []Option{
	{"watch", "Do nothing yet and look again later."},
	{"slow_clients", "Slow down the clients that stand out."},
	{"edge_challenge", "Ask for a rule at the content delivery network, on the site only."},
	{"end_sessions", "End the sessions of the account or person involved."},
	{"rotate_secret", "Replace the secret that is being used or guessed."},
	{"contact_provider", "Check the payment or store provider."},
	{"fix_product", "Correct a fault of our own application or server."},
}

// Answer is the whole of what an AI provider can say.
type Answer struct {
	Cause  string
	Advice string
	// Confidence is the provider's own number, 0 to 100. It orders nothing and
	// decides nothing.
	Confidence int
}

// ErrAnswer reports an answer outside the fixed lists.
var ErrAnswer = errors.New("defense: answer outside the fixed lists")

func knows(options []Option, id string) bool {
	return slices.ContainsFunc(options, func(o Option) bool { return o.ID == id })
}

// Valid refuses everything that is not one entry of each list.
func (a Answer) Valid() error {
	if !knows(Causes, a.Cause) || !knows(Advices, a.Advice) || a.Confidence < 0 || a.Confidence > 100 {
		return ErrAnswer
	}
	return nil
}
