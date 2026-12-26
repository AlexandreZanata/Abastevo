package adapters

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"maps"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
)

// B-BR-STORE-16: the review list reaches the App Store service and no other.
func TestStorefrontHandsTheReviewListToTheAppStore(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	list := map[string]struct{}{"77777777-7777-4777-8777-777777777777": {}}
	front := NewStorefront(nil, StoreChannels{
		Environment: "production", TokenKey: bytes.Repeat([]byte{1}, 32), BindingKey: bytes.Repeat([]byte{2}, 32),
		AppStore: &AppStoreChannel{BundleID: "com.anpfuel.app", IssuerID: "issuer", KeyID: "KEY", PrivateKeyPEM: pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}),
			Products: []string{"com.anpfuel.app.premium.monthly"}, SandboxFallback: true, TestAccounts: list},
	}, time.Now)
	if len(front.Issues) != 0 || len(front.Services) != 2 {
		t.Fatalf("services=%d issues=%v", len(front.Services), front.Issues)
	}
	for _, service := range front.Services {
		want := map[string]struct{}(nil)
		if service.StoreName == domain.ProviderAppStore {
			want = list
		}
		if !maps.Equal(service.SandboxAccounts, want) {
			t.Fatalf("%s: %v", service.StoreName, service.SandboxAccounts)
		}
	}
}
