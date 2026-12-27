package main

import (
	"errors"

	accountmail "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters/mail"
	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

// newAccountMail builds the sender of account codes, or none while the mode is
// off. The outbox in memory delivers to nobody, so it starts only in
// development. The check is here and not in config.Load because the other
// programs read the same variables and send no account mail.
func newAccountMail(cfg config.Config) (accountdomain.MailSender, error) {
	switch cfg.MailMode {
	case "memory":
		if cfg.Env != config.EnvDevelopment {
			return nil, errors.New("api: ANPFUEL_MAIL_MODE selects the local outbox, which is only for development")
		}
		return accountmail.NewOutbox(unixClock{}, accountmail.DefaultMaxRetained), nil
	case "smtp":
		sender, err := accountmail.NewSMTP(accountmail.SMTPConfig{
			Host: cfg.SMTP.Host, Port: cfg.SMTP.Port, TLS: cfg.SMTP.TLS, Username: cfg.SMTP.Username,
			Password: cfg.SMTP.Password, From: cfg.SMTP.From, FromName: cfg.SMTP.FromName,
		})
		if err != nil {
			return nil, errors.New("api: account SMTP configuration unavailable")
		}
		return sender, nil
	default:
		return nil, nil
	}
}
