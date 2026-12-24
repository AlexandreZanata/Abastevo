package e2e

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Values that the API needs and that name nothing real.
const (
	GoogleAudience = "e2e.apps.example.invalid"
	googleKeyID    = "e2e-google"
	PlayPackage    = "com.abastevo"
	PlayProduct    = "abastevo_premium"
	PlayPlan       = "monthly"

	// Google pushes the notices of Play as this account to this audience.
	playSubscription = "projects/abastevo-e2e/subscriptions/play"
	playPushAudience = "https://test.invalid/v1/premium/provider-notifications"
	playPushAccount  = "play-push@abastevo-e2e.iam.gserviceaccount.com"
	AdUnit           = "ca-app-pub-0000000000000000/0000000000"
	pushProject      = "abastevo-e2e"

	// shopOrigin is fixed in the product code: Pauta and Revendas accept their
	// own pages only. It is a header value here, never an address.
	shopOrigin = "https://abastevo.com.br"
)

// StackOptions describes the machine that runs the API and the worker.
type StackOptions struct {
	ProviderOptions
	// Host is the canonical host of the API, test.invalid unless set.
	Host string
	// Proxies are the networks from which the API sees the runner's calls,
	// loopback unless set.
	Proxies string
	// The object store login and region, with ProviderOptions.Storage.
	StorageAccess, StorageSecret, StorageRegion string
}

// Stack is everything that surrounds the API in a run: the simulated
// providers and every secret, made fresh for this run.
type Stack struct {
	Host         string
	Provider     *Provider
	AdminOrigin  string
	PortalOrigin string
	Commercial   map[string]Shop // by plan code
	Pauta        Shop
	Revendas     Shop

	adminKey   string
	bindingKey []byte
	dir        string
	options    StackOptions
	fetch      *http.Client
}

// NewStack starts the simulators and writes their certificates and key files
// into dir, which the API and the worker must be able to read.
func NewStack(ctx context.Context, dir string, options StackOptions) (*Stack, error) {
	if options.Host == "" {
		options.Host = "test.invalid"
	}
	if options.Proxies == "" {
		options.Proxies = "127.0.0.1/32"
	}
	if err := CheckHost(options.Host); err != nil {
		return nil, err
	}
	provider, err := StartProvider(ctx, options.ProviderOptions)
	if err != nil {
		return nil, err
	}
	s := &Stack{Host: options.Host, Provider: provider, AdminOrigin: "https://admin." + options.Host, PortalOrigin: "https://developers." + options.Host,
		adminKey: secret(), bindingKey: []byte(secret()[:32]), dir: dir, options: options}
	s.Commercial = map[string]Shop{}
	billing := secret()
	for plan, amount := range map[string]int64{"starter": 9990, "business": 29990, "scale": 99990} {
		s.Commercial[plan] = newShop("/v1/developer/billing/webhook", "commercial_api", "api_"+plan, "whsec_"+billing, amount)
	}
	s.Pauta = newShop("/v1/pauta/webhook", "pauta", "pauta", "whsec_"+secret(), 4990)
	s.Revendas = newShop("/v1/revendas/webhook", "revendas", "revendas", "whsec_"+secret(), 7990)

	if err := os.Mkdir(filepath.Join(dir, "no-certificates"), 0o755); err != nil && !os.IsExist(err) {
		return nil, err
	}
	account, err := x509.MarshalPKCS8PrivateKey(provider.accountKey)
	if err != nil {
		return nil, err
	}
	serviceAccount, err := json.Marshal(map[string]string{
		"type": "service_account", "project_id": pushProject, "private_key_id": "e2e",
		"client_email": "e2e@" + pushProject + ".iam.gserviceaccount.com",
		"private_key":  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: account})),
	})
	if err != nil {
		return nil, err
	}
	for name, content := range map[string][]byte{
		"authority.pem": provider.authority, "mail-password": []byte(provider.mailPassword), "service-account.json": serviceAccount,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
			return nil, err
		}
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(provider.authority)
	s.fetch = &http.Client{Timeout: requestTimeout, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}}
	return s, nil
}

// secret returns 256 random bits as text. rand.Read never fails.
func secret() string {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw)
}

// Env returns the settings of the API and the worker, without the database
// and the listening address. Every outside call goes to the simulator, and the
// processes trust only its authority: SSL_CERT_DIR names an empty directory
// because Go otherwise adds the certificates of the machine. The side service
// is reached without the proxy: Go does that by itself only for a loopback
// name, and containers use another one.
func (s *Stack) Env() []string {
	at := func(name string) string { return filepath.Join(s.dir, name) }
	mailHost, mailPort, _ := net.SplitHostPort(s.Provider.mailAddr)
	proxy := "http://" + s.Provider.proxyAddr
	adminHash := sha256.Sum256([]byte(s.adminKey))
	values := map[string]string{
		"SSL_CERT_FILE": at("authority.pem"), "SSL_CERT_DIR": at("no-certificates"),
		"HTTPS_PROXY": proxy, "https_proxy": proxy, "HTTP_PROXY": proxy, "http_proxy": proxy,
		"NO_PROXY": s.Provider.sideAddr, "no_proxy": s.Provider.sideAddr,

		"ANPFUEL_ENV":                    "development",
		"ANPFUEL_SHUTDOWN_DRAIN_DELAY":   "0s", // no load balancer to wait for
		"ANPFUEL_METRICS_ADDR":           "",
		"ANPFUEL_CANONICAL_HOST":         s.Host,
		"ANPFUEL_CURSOR_SECRET":          secret(),
		"ANPFUEL_TRUSTED_PROXIES":        s.options.Proxies,
		"ANPFUEL_ANP_DISCOVERY_ENABLED":  "false",
		"ANPFUEL_FORUM_ENABLED":          "true",
		"ANPFUEL_COINS_ENABLED":          "true",
		"ANPFUEL_ROAD_COSTS_ENABLED":     "true",
		"ANPFUEL_ENTERPRISE_ENABLED":     "true",
		"ANPFUEL_ADMIN_KEY_SHA256":       hex.EncodeToString(adminHash[:]),
		"ANPFUEL_ADMIN_ORIGIN":           s.AdminOrigin,
		"ANPFUEL_ADMIN_ALLOWED_CIDRS":    fence + "0/24",
		"ANPFUEL_GOOGLE_NATIVE_AUDIENCE": GoogleAudience,

		"ANPFUEL_MAIL_MODE":          "smtp",
		"ANPFUEL_SMTP_HOST":          mailHost,
		"ANPFUEL_SMTP_PORT":          mailPort,
		"ANPFUEL_SMTP_TLS":           "implicit",
		"ANPFUEL_SMTP_USERNAME":      MailUser,
		"ANPFUEL_SMTP_PASSWORD_FILE": at("mail-password"),
		"ANPFUEL_SMTP_FROM":          "no-reply@test.invalid",

		"ANPFUEL_ADS_REWARDED_AD_UNIT": AdUnit,
		"ANPFUEL_ADS_SSV_KEYS_URL":     "https://" + s.Provider.sideAddr + adKeysPath,

		// The production rules on a simulated Google: the test environment
		// sells only to accounts that a file names before the API starts.
		"ANPFUEL_STORE_ENVIRONMENT":         "production",
		"ANPFUEL_STORE_TOKEN_KEY":           base64.StdEncoding.EncodeToString([]byte(secret()[:32])),
		"ANPFUEL_STORE_BINDING_KEY":         base64.StdEncoding.EncodeToString(s.bindingKey),
		"ANPFUEL_PLAY_PACKAGE_NAME":         PlayPackage,
		"ANPFUEL_PLAY_PRODUCTS":             PlayProduct + ":" + PlayPlan,
		"ANPFUEL_PLAY_SERVICE_ACCOUNT_FILE": at("service-account.json"),
		"ANPFUEL_PLAY_PUSH_SUBSCRIPTION":    playSubscription,
		"ANPFUEL_PLAY_PUSH_AUDIENCE":        playPushAudience,
		"ANPFUEL_PLAY_PUSH_SERVICE_ACCOUNT": playPushAccount,
		"ANPFUEL_FCM_SERVICE_ACCOUNT_FILE":  at("service-account.json"),

		"ANPFUEL_DATA_API_ENABLED":               "true",
		"ANPFUEL_DATA_API_FREE_SIGNUP_ENABLED":   "true",
		"ANPFUEL_DATA_API_SALES":                 "true",
		"ANPFUEL_DATA_API_BILLING_MODE":          "test",
		"ANPFUEL_DATA_API_PORTAL_ORIGIN":         s.PortalOrigin,
		"ANPFUEL_DATA_KEY_VERIFIER_SECRET":       secret(),
		"ANPFUEL_DATA_API_STRIPE_WEBHOOK_SECRET": s.Commercial["starter"].secret,
		"ANPFUEL_DATA_API_STRIPE_PORTAL_URL":     "https://billing.stripe.com/p/login/test_api",
	}
	for plan, shop := range s.Commercial {
		shop.env(values, "ANPFUEL_DATA_API_"+strings.ToUpper(plan)+"_")
	}
	for prefix, shop := range map[string]Shop{"ANPFUEL_PAUTA_": s.Pauta, "ANPFUEL_REVENDAS_": s.Revendas} {
		shop.env(values, prefix)
		values[prefix+"MODE"], values[prefix+"SALES"], values[prefix+"WEBHOOK_SECRET"] = "test", "true", shop.secret
		values[prefix+"PORTAL_URL"] = "https://billing.stripe.com/p/login/test_" + shop.name
	}
	if s.options.Storage != "" {
		values["ANPFUEL_R2_ENDPOINT"] = "https://" + s.Provider.sideAddr
		values["ANPFUEL_R2_BUCKET"] = s.options.Bucket
		values["ANPFUEL_R2_REGION"] = s.options.StorageRegion
		values["ANPFUEL_R2_ACCESS_KEY_ID"] = s.options.StorageAccess
		values["ANPFUEL_R2_SECRET_ACCESS_KEY"] = s.options.StorageSecret
		values["ANPFUEL_EVIDENCE_MAX_PENDING_PHOTOS"] = "20"
	}
	env := make([]string, 0, len(values))
	for name, value := range values {
		env = append(env, name+"="+value)
	}
	return env
}

// playAccount is the identifier that the app gives to Play for an account.
func (s *Stack) playAccount(account string) string {
	mac := hmac.New(sha256.New, s.bindingKey)
	fmt.Fprintf(mac, "premium-account-v1\x00production\x00%s\x00%s", PlayPackage, account)
	return hex.EncodeToString(mac.Sum(nil))
}
