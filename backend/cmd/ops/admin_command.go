package main

import (
	"encoding/json"
	"errors"
	"flag"
	"io"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	admin "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	ent "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/entitlement/domain"
	affiliate "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/domain"
	usagehttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/adapters/http"
)

type adminCommand struct {
	path      string
	body      []byte
	viaOrigin bool
}

func parseAdminCommand(args []string) (adminCommand, error) {
	invalid := errors.New("invalid admin command (see ops admin help)")
	var cmd adminCommand
	if len(args) == 0 {
		return cmd, invalid
	}
	flags := flag.NewFlagSet("admin", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.BoolVar(&cmd.viaOrigin, "via-origin", false, "use the configured HTTPS origin")
	var accountID, grantID, reason, replaceID string
	var code, rate, status, revision string
	var days int
	parseDays := func(raw string) error {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return invalid
		}
		days = n
		return nil
	}
	query := url.Values{}
	add := func(names ...string) {
		for _, name := range names {
			flags.Func(name, "filter", func(value string) error {
				value = strings.TrimSpace(value)
				if value == "" || len(value) > 2048 || strings.ContainsFunc(value, unicode.IsControl) {
					return invalid
				}
				query.Set(strings.ReplaceAll(name, "-", "_"), value)
				return nil
			})
		}
	}
	switch args[0] {
	case "accounts":
		add("q", "status", "access", "limit", "cursor")
	case "account":
		flags.StringVar(&accountID, "account", "", "account UUID")
	case "grants":
		add("tier", "state", "limit", "cursor")
	case "audit":
		add("action", "target-id", "limit", "cursor")
	case "overview", "usage":
		days = 30
		flags.Func("days", "reporting period", parseDays)
	case "affiliates":
		add("after", "live")
	case "affiliate-set":
		flags.StringVar(&accountID, "account", "", "partner account UUID")
		flags.StringVar(&code, "code", "", "partner code")
		flags.StringVar(&rate, "bps", "", "commission basis points")
		flags.StringVar(&status, "status", "", "active or suspended")
		flags.StringVar(&revision, "revision", "", "expected revision")
		flags.StringVar(&reason, "reason", "", "reference")
	case "grant":
		flags.StringVar(&accountID, "account", "", "account UUID")
		flags.StringVar(&replaceID, "replace", "", "current grant UUID")
		flags.Func("days", "Premium duration", parseDays)
		flags.StringVar(&reason, "reason", "", "reference")
	case "revoke":
		flags.StringVar(&grantID, "grant", "", "grant UUID")
		flags.StringVar(&reason, "reason", "", "reference")
	default:
		return cmd, invalid
	}
	// Refuse ambiguous commands, including duplicate target/duration flags.
	seen := map[string]bool{}
	for _, arg := range args[1:] {
		if strings.HasPrefix(arg, "-") {
			name, _, _ := strings.Cut(strings.TrimLeft(arg, "-"), "=")
			if seen[name] {
				return cmd, invalid
			}
			seen[name] = true
		}
	}
	if flags.Parse(args[1:]) != nil || flags.NArg() != 0 {
		return cmd, invalid
	}
	if query.Has("limit") {
		limit, err := strconv.Atoi(query.Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			return cmd, invalid
		}
	}
	if args[0] == "grant" || args[0] == "revoke" || args[0] == "affiliate-set" {
		reason = strings.TrimSpace(reason)
		if !admin.ValidReason(reason) || !utf8.ValidString(reason) || strings.ContainsFunc(reason, unicode.IsControl) || strings.Contains(reason, admin.KeyPrefix) {
			return cmd, invalid
		}
	}
	cmd.path = "/v1/admin/" + args[0]
	switch args[0] {
	case "accounts":
		if q := query.Get("q"); q != "" && (len(q) > 254 || utf8.RuneCountInString(q) < 3 || strings.Contains(q, "@")) {
			return cmd, invalid
		}
		switch query.Get("status") {
		case "", "active", "suspended", "deleted":
		default:
			return cmd, invalid
		}
		switch query.Get("access") {
		case "", "paid", "granted", "none":
		default:
			return cmd, invalid
		}
	case "account":
		if !admin.ValidUUID(accountID) {
			return cmd, invalid
		}
		cmd.path = "/v1/admin/accounts/" + accountID
	case "grants":
		if tier := query.Get("tier"); tier != "" && !ent.ValidTier(ent.Tier(tier)) {
			return cmd, invalid
		}
		if state := query.Get("state"); state != "" && state != "ACTIVE" && state != "REVOKED" {
			return cmd, invalid
		}
	case "overview", "usage":
		if days < 1 || days > 400 {
			return cmd, invalid
		}
		if args[0] == "overview" {
			cmd.path = usagehttp.OwnerOverviewPath
		}
		query.Set("days", strconv.Itoa(days))
	case "affiliates":
		if live := query.Get("live"); live != "" && live != "true" && live != "false" {
			return cmd, invalid
		}
		if after := query.Get("after"); after != "" {
			if code, err := affiliate.Code(after); err != nil || code != after {
				return cmd, invalid
			}
		}
		cmd.path = "/v1/admin/pauta/affiliates"
	case "affiliate-set":
		normalized, err := affiliate.Code(code)
		bps, rateErr := strconv.ParseUint(rate, 10, 31)
		expected, revErr := strconv.ParseUint(revision, 10, 63)
		if err != nil || !validPautaUUID(accountID) || rateErr != nil || !affiliate.ValidRate(int32(bps)) ||
			revErr != nil || (status != "active" && status != "suspended") {
			return cmd, invalid
		}
		cmd.path = "/v1/admin/pauta/affiliates"
		cmd.body, _ = json.Marshal(map[string]any{
			"code": normalized, "partner_id": accountID, "bps": bps, "active": status == "active",
			"revision": expected, "reason": reason,
		})
	case "grant":
		if !admin.ValidUUID(accountID) || days < 1 || days > 1825 || (seen["replace"] && !admin.ValidUUID(replaceID)) {
			return cmd, invalid
		}
		cmd.path = "/v1/admin/accounts/" + accountID + "/grants"
		body := map[string]any{"tier": "PRO", "days": days, "reason": reason}
		if replaceID != "" {
			body["replace"] = true
			body["replace_id"] = replaceID
		}
		cmd.body, _ = json.Marshal(body)
	case "revoke":
		if !admin.ValidUUID(grantID) {
			return cmd, invalid
		}
		cmd.path = "/v1/admin/grants/" + grantID + "/revoke"
		cmd.body, _ = json.Marshal(map[string]string{"reason": reason})
	}
	if len(query) > 0 {
		cmd.path += "?" + query.Encode()
	}
	return cmd, nil
}
