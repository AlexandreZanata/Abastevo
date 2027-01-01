package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters/keyprover"
)

type syntheticAccountSession struct {
	AccountID   string `json:"account_id"`
	FamilyID    string `json:"family_id"`
	AccessToken string `json:"access_token"`
}

func (p *probe) createAccount(ctx context.Context, o *owner) (syntheticAccountSession, error) {
	var result syntheticAccountSession
	username := "ocrprobe" + o.fingerprint[3:15]
	issued, err := p.send(request(ctx, "POST", "/v1/accounts/keys", payload(map[string]string{"username": username})))
	if err != nil {
		return result, err
	}
	if err := require(issued, 201); err != nil {
		return result, err
	}
	var credentials struct {
		AccountKey string `json:"account_key"`
	}
	if err := json.Unmarshal(issued.body, &credentials); err != nil || credentials.AccountKey == "" {
		return result, errors.New("missing synthetic account credential")
	}
	login, err := p.send(request(ctx, "POST", "/v1/accounts/keys/login", payload(credentials)))
	if err != nil {
		return result, err
	}
	if err := require(login, 200); err != nil {
		return result, err
	}
	var loginResult struct {
		Session syntheticAccountSession `json:"session"`
	}
	if err := json.Unmarshal(login.body, &loginResult); err != nil || loginResult.Session.AccountID == "" ||
		loginResult.Session.FamilyID == "" || loginResult.Session.AccessToken == "" {
		return result, errors.New("missing synthetic account session")
	}
	return loginResult.Session, nil
}

func (p *probe) bindAccount(ctx context.Context, session syntheticAccountSession, o *owner) error {
	expires := time.Now().Add(time.Minute).Unix()
	digest := sha256.Sum256([]byte(keyprover.BindMessage(session.AccountID, o.contributorID, expires)))
	r, s, err := ecdsa.Sign(rand.Reader, o.key, digest[:])
	if err != nil {
		return err
	}
	bytes := append(r.FillBytes(make([]byte, 32)), s.FillBytes(make([]byte, 32))...)
	proof := o.fingerprint + "." + strconv.FormatInt(expires, 10) + "." + base64.RawURLEncoding.EncodeToString(bytes)
	body := payload(map[string]string{
		"family_id": session.FamilyID, "access_token": session.AccessToken,
		"contributor_id": o.contributorID, "proof": proof,
	})
	resp, err := p.send(request(ctx, "POST", "/v1/accounts/bindings/bind", body))
	if err != nil {
		return err
	}
	return require(resp, 200)
}

func (p *probe) deleteAccount(ctx context.Context, session syntheticAccountSession) error {
	body := payload(map[string]string{"family_id": session.FamilyID, "access_token": session.AccessToken})
	resp, err := p.send(request(ctx, "POST", "/v1/accounts/deletion", body))
	if err != nil {
		return errors.New("synthetic account deletion unavailable")
	}
	if err := require(resp, 200); err != nil {
		return errors.New("synthetic account deletion not acknowledged")
	}
	return nil
}
