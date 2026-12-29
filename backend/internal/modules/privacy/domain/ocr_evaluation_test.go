package domain

import (
	"errors"
	"testing"
	"time"
)

func TestOCREvaluationConsentCannotAuthorizeTraining(t *testing.T) {
	const evaluationVersion = "training-terms-v2"
	const evaluationDigest = "evaluation-only"
	grantAt := time.Now()
	consent, _, err := GrantConsent(nil, ConsentParams{
		ContributorID: "owner", ContributorRef: "owner-reference",
		TermsVersion: evaluationVersion, TermsDigest: evaluationDigest,
		Revision: 1, DecidedAt: grantAt,
	}, evaluationVersion, evaluationDigest)
	if err != nil {
		t.Fatal(err)
	}
	img := ImageSelection{
		ImageID: "selected-photo", ContributorID: consent.ContributorID,
		ContributorRef: consent.ContributorRef, CapturedAt: grantAt.Add(time.Minute), PerImageAllowed: true,
	}
	if ok, err := AuthorizesImage(&consent, img, evaluationVersion, evaluationDigest); err != nil || ok {
		t.Fatalf("evaluation grant authorized training selection: %v, %v", ok, err)
	}
	candidate := PromotionCandidate{
		ImageID: img.ImageID, ContributorID: img.ContributorID,
		ContributorRef: img.ContributorRef, CapturedAt: img.CapturedAt,
		PerImageAllowed: true, SourceSHA256: "source-hash", QueuedAtConsentRevision: consent.Revision,
	}
	if _, _, err := ProposeDerivative(candidate, &consent, VerdictPass, "derivative-hash", grantAt.Add(time.Hour), evaluationVersion, evaluationDigest); !errors.Is(err, ErrTermsOutdated) {
		t.Fatalf("evaluation grant authorized training promotion: %v", err)
	}
	derivative := Derivative{
		ContributorID: img.ContributorID, ContributorRef: img.ContributorRef, CapturedAt: img.CapturedAt,
		TermsVersion: evaluationVersion, TermsDigest: evaluationDigest, ConsentRevision: consent.Revision,
		State: DerivativeActive, OutputState: OutputReady,
	}
	if SelectableForTraining(derivative, &consent, evaluationVersion, evaluationDigest) {
		t.Fatal("restored evaluation-only derivative is selectable for training")
	}
}
