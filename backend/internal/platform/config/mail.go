package config

import (
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"unicode"

	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

const (
	keyMailMode            = "ANPFUEL_MAIL_MODE"
	keyMailMaxCodesPerHour = "ANPFUEL_MAIL_MAX_CODES_PER_HOUR"
	keyMaxAccountsPerHour  = "ANPFUEL_ACCOUNT_MAX_CREATIONS_PER_HOUR"
	keySMTPHost            = "ANPFUEL_SMTP_HOST"
	keySMTPPort            = "ANPFUEL_SMTP_PORT"
	keySMTPTLS             = "ANPFUEL_SMTP_TLS"
	keySMTPUsername        = "ANPFUEL_SMTP_USERNAME"
	keySMTPPasswordFile    = "ANPFUEL_SMTP_PASSWORD_FILE"
	keySMTPFrom            = "ANPFUEL_SMTP_FROM"
	keySMTPFromName        = "ANPFUEL_SMTP_FROM_NAME"
	maxSMTPSecretBytes     = 4096
)

// SMTPConfig holds startup-validated settings. It is excluded from LogValue.
type SMTPConfig struct {
	Host     string
	Port     int
	TLS      string
	Username string
	Password string
	From     string
	FromName string
}

func loadMail(cfg *Config, getenv func(string) (string, bool)) error {
	mode, _ := getenv(keyMailMode)
	switch mode {
	case "":
		mode = "off"
	case "off", "memory", "smtp":
	default:
		return fmt.Errorf("%s must be off, memory or smtp", keyMailMode)
	}
	cfg.MailMode = mode
	var err error
	if cfg.MailMaxCodesPerHour, err = hourlyBudget(getenv, keyMailMaxCodesPerHour, account.MaxAggregateCodesPerHour,
		account.MinAggregateCodesPerHour, account.MaxConfiguredAggregateCodesPerHour); err != nil {
		return err
	}
	if cfg.MaxAccountsPerHour, err = hourlyBudget(getenv, keyMaxAccountsPerHour, account.MaxKeyAccountsPerHour,
		account.MinKeyAccountsPerHour, account.MaxConfiguredKeyAccountsPerHour); err != nil {
		return err
	}
	if mode != "smtp" {
		return nil
	}
	values := make(map[string]string)
	for _, key := range []string{keySMTPHost, keySMTPPort, keySMTPTLS, keySMTPUsername, keySMTPPasswordFile, keySMTPFrom} {
		raw, _ := getenv(key)
		if strings.TrimSpace(raw) == "" || strings.ContainsFunc(raw, unicode.IsControl) {
			return fmt.Errorf("%s must be set and contain no controls when %s is smtp", key, keyMailMode)
		}
		values[key] = raw
	}
	host := values[keySMTPHost]
	if strings.ContainsFunc(host, unicode.IsSpace) || strings.ContainsAny(host, "/@[]") || (strings.Contains(host, ":") && net.ParseIP(host) == nil) {
		return fmt.Errorf("%s must be a hostname or IP address", keySMTPHost)
	}
	port, err := strconv.Atoi(values[keySMTPPort])
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("%s must be a TCP port", keySMTPPort)
	}
	tlsMode := values[keySMTPTLS]
	if tlsMode != "implicit" && tlsMode != "starttls" {
		return fmt.Errorf("%s must be implicit or starttls", keySMTPTLS)
	}
	if !account.ValidEmail(values[keySMTPFrom]) {
		return fmt.Errorf("%s must be one bare email address", keySMTPFrom)
	}
	fromName, _ := getenv(keySMTPFromName)
	if !account.ValidSenderName(fromName) {
		return fmt.Errorf("%s must be a valid display name up to 80 characters", keySMTPFromName)
	}
	password, err := readSMTPPassword(values[keySMTPPasswordFile])
	if err != nil {
		return err
	}
	cfg.SMTP = SMTPConfig{
		Host: host, Port: port, TLS: tlsMode, Username: values[keySMTPUsername],
		Password: password, From: strings.TrimSpace(values[keySMTPFrom]), FromName: strings.TrimSpace(fromName),
	}
	return nil
}

// hourlyBudget reads a budget that the whole country shares. A value outside
// its range stops the start instead of closing or opening sign-up silently.
func hourlyBudget(getenv func(string) (string, bool), key string, standard, lowest, highest int) (int, error) {
	raw, _ := getenv(key)
	if raw == "" {
		return standard, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < lowest || value > highest {
		return 0, fmt.Errorf("%s must be %d..%d", key, lowest, highest)
	}
	return value, nil
}

func readSMTPPassword(path string) (string, error) {
	unavailable := fmt.Errorf("%s must name a readable nonempty password file", keySMTPPasswordFile)
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", unavailable
	}
	file, err := os.Open(path)
	if err != nil {
		return "", unavailable
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxSMTPSecretBytes+1))
	if err != nil || len(data) > maxSMTPSecretBytes {
		return "", unavailable
	}
	secret := strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	if strings.TrimSpace(secret) == "" || strings.ContainsFunc(secret, unicode.IsControl) {
		return "", unavailable
	}
	return secret, nil
}
