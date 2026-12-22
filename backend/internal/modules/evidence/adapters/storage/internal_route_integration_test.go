//go:build integration

package storage

import (
	"bytes"
	"context"
	"testing"
	"time"
)

// The public host does not exist, so only the internal route can reach the
// real server, and the server accepts signatures made for the public host.
func TestInternalEndpointAgainstRealStorage(t *testing.T) {
	const bucket = "internal-route"
	service, cred := startMinIO(t, bucket), testCreds()
	const public = "https://photos.example.invalid"
	in := PresignInput{Endpoint: public, Bucket: bucket, Key: "q/internal route", Namespace: "q/",
		ContentType: "image/jpeg", MaxBytes: 1024, TTL: time.Minute, Region: "us-east-1", Now: time.Now()}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	put, err := PresignPUT(in, cred)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte("synthetic non-photo fixture")
	if err := Put(ctx, nil, put.URL, in.ContentType, body); err == nil {
		t.Fatal("the unreachable public host answered")
	}
	routeInternally(t, public, service)
	if err := Put(ctx, nil, put.URL, in.ContentType, body); err != nil {
		t.Fatal(err)
	}
	if created, err := PutIfAbsent(ctx, nil, put.URL, in.ContentType, []byte("other")); err != nil || created {
		t.Fatal("conditional create replaced the object", created, err)
	}
	get, err := PresignGET(in, cred)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Get(ctx, nil, get.URL, 1024); err != nil || !bytes.Equal(got, body) {
		t.Fatalf("read %q, %v", got, err)
	}
	if err := DeleteConfirmed(ctx, nil, in, cred); err != nil {
		t.Fatal(err)
	}
	forged := Credentials{AccessKeyID: cred.AccessKeyID, SecretAccessKey: "other"}
	bad, err := PresignGET(in, forged)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Get(ctx, nil, bad.URL, 1024); err == nil {
		t.Fatal("storage stopped checking signatures")
	}
}
