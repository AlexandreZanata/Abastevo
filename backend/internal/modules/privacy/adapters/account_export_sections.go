package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/application"
)

// accountList is one list of the account export. owner must restrict the rows
// to the account $1, key is a unique order within those rows, and fields is
// the whole allowlist: a column not written here never leaves the database
// (EXP-08, EXP-09).
type accountList struct {
	section, name string
	fields        string
	from          string
	owner         string
	key           []string // "column::type"
}

const ownerColumn = `account_id = $1::uuid`

// boundContributor restricts contributor data to identities currently bound
// to the account.
const boundContributor = `b.account_id = $1::uuid`

// onlyHolder keeps out the first day and the trust of an identity that another
// account also held: both tell about that account too. An erased identity
// answers neither, as the history of its holders ends after the erasure.
const onlyHolder = `c.status <> 'deleted' AND NOT EXISTS (SELECT 1 FROM account_binding_audit h
			WHERE h.contributor_id = b.contributor_id AND h.account_id <> b.account_id)`

// heldBindings lists the identities bound to the account, each with the moment
// from which what it sent is this account's: an earlier holder's prices stay
// out. It is computed once per binding, not once per observation.
//
// With no other account in the audit that moment is the beginning. Otherwise
// it is this account's first bind at or after the last release by another one;
// the deletion of an account releases too, and before it wrote an audit row
// only its erasure intent tells when. bound_at does not say any of that: every
// later bind rewrites it. Where an earlier holder has no recorded release at
// all, only this account's latest bind is certain. The audit holds whole
// seconds, so the order inside one second is unknown and nothing counts before
// the second after the other account's last entry. Without a qualifying bind
// there is no moment and nothing counts.
const heldBindings = `(WITH held AS MATERIALIZED (
	SELECT b.contributor_id, c.attribution_token, CASE WHEN others.last IS NULL THEN '-infinity'::timestamptz ELSE (
		SELECT GREATEST(CASE WHEN others.unknown THEN max(m.occurred_at) ELSE min(m.occurred_at) END,
				others.last + interval '1 second')
		FROM account_binding_audit m
		WHERE m.contributor_id = b.contributor_id AND m.account_id = $1::uuid AND m.action = 'bind'
			AND m.occurred_at >= others.last
		HAVING count(*) > 0) END AS since
	FROM account_contributor_bindings b
	JOIN identity_contributors c ON c.id = CASE WHEN b.contributor_id ~ '^[0-9a-f-]{36}$' THEN b.contributor_id::uuid END
	CROSS JOIN LATERAL (
		SELECT max(GREATEST(h.seen, i.created_at)) AS last,
			bool_or(i.created_at IS NULL AND h.bound IS NOT NULL AND (h.released IS NULL OR h.released <= h.bound)) AS unknown
		FROM (SELECT a.account_id, max(a.occurred_at) AS seen,
				max(a.occurred_at) FILTER (WHERE a.action = 'bind') AS bound,
				max(a.occurred_at) FILTER (WHERE a.action = 'unbind') AS released
			FROM account_binding_audit a
			WHERE a.contributor_id = b.contributor_id AND a.account_id <> $1::uuid
			GROUP BY a.account_id) h
		LEFT JOIN account_erasure_intents i ON i.account_id = h.account_id AND i.contributor_id = b.contributor_id
	) others
	WHERE b.account_id = $1::uuid
) SELECT * FROM held) b`

// suspensionInForce is the coin suspension that still holds.
const suspensionInForce = `(suspended_at IS NOT NULL AND (suspended_until IS NULL OR suspended_until > now()))`

var accountLists = []accountList{
	{"profile", "account", `'account_id', id, 'alias', alias, 'public_name', display_name, 'status', status, 'created_at', created_at`,
		`accounts`, `id = $1::uuid`, []string{"id::uuid"}},
	{"profile", "recovery_addresses", `'email_hint', email_hint, 'linked_at', linked_at`,
		`account_addresses`, ownerColumn, []string{"address_hash::text"}},

	{"sign_in_methods", "providers", `'provider', provider, 'issuer', issuer, 'subject', subject, 'email', email, 'linked_at', linked_at`,
		`account_provider_links`, ownerColumn, []string{"provider::text"}},
	{"sign_in_methods", "account_key", `'created_at', to_timestamp(created_at)`,
		`account_key_credentials`, ownerColumn, []string{"account_id::uuid"}},
	{"sign_in_methods", "sessions", `'session_id', id, 'issued_at', issued_at, 'access_expires', access_expires, 'revoked_at', revoked_at`,
		`account_session_families`, ownerColumn, []string{"id::uuid"}},
	{"sign_in_methods", "recovery_events", `'action', action, 'occurred_at', occurred_at`,
		`account_recovery_audit`, ownerColumn, []string{"occurred_at::timestamptz", "id::uuid"}},

	{"contributor_links", "bindings", `'contributor_id', b.contributor_id, 'bound_at', b.bound_at, 'status', i.status, 'created_at', c.created_at, 'trust_tier', t.tier`,
		`account_contributor_bindings b
		LEFT JOIN identity_contributors i ON i.id = CASE WHEN b.contributor_id ~ '^[0-9a-f-]{36}$' THEN b.contributor_id::uuid END
		LEFT JOIN identity_contributors c ON c.id = i.id AND ` + onlyHolder + `
		LEFT JOIN trust_current t ON t.contributor_ref = c.attribution_token`, boundContributor, []string{"b.contributor_id::text"}},
	{"contributor_links", "binding_events", `'contributor_id', contributor_id, 'action', action, 'occurred_at', occurred_at`,
		`account_binding_audit`, ownerColumn, []string{"occurred_at::timestamptz", "id::uuid"}},
	{"contributor_links", "observations", `'observation_id', o.id, 'contributor_id', b.contributor_id, 'station_id', o.station_id,
		'product', o.fuel_product, 'unit', o.unit, 'amount_milli_brl', o.amount_milli_brl, 'condition', o.condition_kind,
		'validation_state', COALESCE((SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id = o.id ORDER BY d.sequence DESC LIMIT 1), 'RECEIVED'),
		'received_at', o.received_at, 'hidden', o.hidden_at IS NOT NULL, 'deleted', o.deleted_at IS NOT NULL`,
		heldBindings + `
		JOIN community_observations o ON o.contributor_ref = b.attribution_token`, `o.received_at >= b.since`,
		[]string{"o.received_at::timestamptz", "o.id::uuid"}},

	{"forum", "posts", `'id', id, 'kind', kind, 'category', category, 'title', title, 'body', body_text, 'signature', public_alias,
		'state', publication_state, 'visibility', visibility, 'created_at', local_created_at, 'updated_at', local_updated_at`,
		`forum_posts`, `author_account_id = $1::uuid`, []string{"local_created_at::timestamptz", "id::uuid"}},
	{"forum", "comments", `'id', id, 'post_id', post_id, 'parent_id', parent_id, 'body', body_text, 'signature', public_alias,
		'state', publication_state, 'visibility', visibility, 'created_at', created_at, 'updated_at', updated_at`,
		`forum_comments`, `author_account_id = $1::uuid`, []string{"created_at::timestamptz", "id::uuid"}},
	{"forum", "post_reactions", `'post_id', post_id, 'value', value, 'updated_at', updated_at`,
		`forum_post_reactions`, ownerColumn, []string{"post_id::uuid"}},
	{"forum", "comment_reactions", `'post_id', post_id, 'comment_id', comment_id, 'value', value, 'updated_at', updated_at`,
		`forum_comment_reactions`, ownerColumn, []string{"post_id::uuid", "comment_id::uuid"}},
	{"forum", "reports", `'target_type', target_type, 'target_id', target_id, 'reason', reason, 'detail', detail, 'status', status, 'created_at', created_at`,
		`forum_reports`, ownerColumn, []string{"created_at::timestamptz", "id::uuid"}},

	{"ledger", "consent", `'mask', mask, 'revision', revision, 'updated_at', updated_at`,
		`ledger_consent`, ownerColumn, []string{"account_id::uuid"}},
	{"ledger", "records", `'dataset', dataset, 'id', id, 'vehicle_id', vehicle_id, 'occurred_at', occurred_at, 'segment', segment_no,
		'revision', revision, 'voided', voided, 'deleted', deleted, 'updated_at', updated_at, 'record', payload`,
		`ledger_records`, ownerColumn, []string{"dataset::text", "id::uuid"}},
	{"ledger", "segments", `'vehicle_id', vehicle_id, 'segment', segment_no, 'reason', reason, 'created_at', created_at`,
		`ledger_segments`, ownerColumn, []string{"vehicle_id::uuid", "segment_no::bigint"}},
	{"ledger", "gaps", `'id', gap_id, 'vehicle_id', vehicle_id, 'after_id', after_id, 'before_id', before_id, 'note', note, 'created_at', created_at`,
		`ledger_gaps`, ownerColumn, []string{"gap_id::uuid"}},
	{"ledger", "reports", `'year', year, 'month', month, 'timezone', timezone, 'totals', totals - '_source_fingerprint' - '_projection_version', 'generated_at', generated_at`,
		`ledger_reports`, ownerColumn, []string{"year::int", "month::int", "timezone::text"}},

	{"cloud", "consent", `'mask', consent_mask, 'revision', consent_revision`,
		`cloud_state`, ownerColumn, []string{"account_id::uuid"}},
	{"cloud", "records", `'dataset', dataset, 'id', id, 'revision', revision, 'deleted', deleted, 'updated_at', updated_at, 'record', payload`,
		`cloud_records`, ownerColumn, []string{"dataset::text", "id::uuid"}},
	{"cloud", "devices", `'id', id, 'created_at', created_at, 'last_success_at', last_success_at, 'revoked_at', revoked_at`,
		`cloud_devices`, ownerColumn, []string{"id::uuid"}},
	{"cloud", "backups", `'id', snapshot_id, 'status', status, 'bytes', byte_size, 'created_at', created_at, 'verified_at', verified_at`,
		`cloud_snapshots`, ownerColumn, []string{"snapshot_id::uuid"}},

	{"subscription", "purchases", `'provider', provider, 'product_id', product_id, 'base_plan_id', base_plan_id, 'environment', environment,
		'state', state, 'valid_until', valid_until, 'verified_at', verified_at, 'retired', retired`,
		`subscription_purchases`, ownerColumn, []string{"token_digest::text"}},
	{"subscription", "grants", `'tier', tier, 'state', state, 'start_at', start_at, 'end_at', end_at, 'revoked_at', revoked_at`,
		`entitlement_grants`, ownerColumn, []string{"id::uuid"}},
	{"subscription", "ad_balance", `'valid_until', valid_until, 'updated_at', updated_at`,
		`premium_ad_balances`, ownerColumn, []string{"account_id::uuid"}},
	{"subscription", "coin_balance", `'valid_until', valid_until, 'updated_at', updated_at`,
		`premium_coin_balances`, ownerColumn, []string{"account_id::uuid"}},

	{"alerts", "rules", `'id', rule_id, 'revision', revision, 'enabled', enabled, 'deleted', deleted, 'updated_at', updated_at, 'rule', payload`,
		`alert_rules`, ownerColumn, []string{"rule_id::uuid"}},
	{"alerts", "inbox", `'id', inbox_id, 'rule_id', rule_id, 'status', status, 'created_at', created_at, 'alert', payload`,
		`alert_inbox`, ownerColumn, []string{"inbox_id::uuid"}},
	{"alerts", "push_registrations", `'created_at', created_at, 'revoked_at', revoked_at`,
		`alert_push_tokens`, ownerColumn, []string{"token::text"}},

	// B-BR-COIN-20: what the coins export of a contributor gives, so no
	// installation digest, review flag or reviewer. The digest orders the
	// installations and stays on the server.
	{"coins", "membership", `'joined_at', CASE WHEN left_at IS NULL THEN joined_at END, 'left_at', left_at,
		'terms_version', terms_version, 'terms_accepted_at', terms_accepted_at, 'show_guardian', show_guardian, 'balance', balance,
		'suspended', ` + suspensionInForce + `, 'suspended_until', CASE WHEN ` + suspensionInForce + ` THEN suspended_until END`,
		`coin_accounts`, ownerColumn, []string{"account_id::uuid"}},
	{"coins", "installations", `'first_seen_at', first_seen_at`,
		`coin_installations`, ownerColumn, []string{"installation_digest::text"}},
	{"coins", "ledger", `'sequence', sequence, 'kind', kind, 'coins', coins, 'balance_after', balance_after, 'visit_id', visit_id,
		'offer', offer, 'premium_until', premium_until, 'at', created_at`,
		`coin_ledger`, ownerColumn, []string{"sequence::bigint"}},
	{"coins", "visits", `'id', v.id, 'station_id', v.station_id, 'station_name', s.display_name, 'received_at', v.received_at,
		'state', v.state, 'coins', v.coins, 'reason', v.reason, 'in_review', v.review_state = 'WAITING',
		'release_at', CASE WHEN v.state = 'PENDING' THEN v.release_at END, 'closed_at', v.closed_at,
		'presence', v.presence, 'external_camera', v.external_camera`,
		`coin_visits v LEFT JOIN directory_stations s ON s.id = v.station_id`, `v.account_id = $1::uuid`,
		[]string{"v.received_at::timestamptz", "v.id::uuid"}},

	// B-BR-HELP-10: reports and their messages, without the attachment bytes
	// or who of support answered.
	{"helpdesk", "reports", `'id', id, 'number', number, 'category', category, 'subject', subject, 'status', status,
		'app_version', app_version, 'os_version', os_version, 'device_model', device_model,
		'created_at', created_at, 'closed_at', closed_at`,
		`helpdesk_reports`, ownerColumn, []string{"created_at::timestamptz", "id::uuid"}},
	{"helpdesk", "messages", `'id', id, 'report_id', report_id, 'author', author, 'body', body, 'created_at', created_at`,
		`helpdesk_messages`, ownerColumn, []string{"created_at::timestamptz", "id::uuid"}},
}

// AccountSource reads the export lists of one account in keyset pages.
type AccountSource struct{ Pool *pgxpool.Pool }

// Sections groups the lists in their document order.
func (AccountSource) Sections() []application.AccountSection {
	var out []application.AccountSection
	for _, l := range accountLists {
		if len(out) == 0 || out[len(out)-1].Name != l.section {
			out = append(out, application.AccountSection{Name: l.section})
		}
		last := &out[len(out)-1]
		last.Lists = append(last.Lists, l.name)
	}
	return out
}

// query builds the page statement. $1 is the owner, $2 the limit and the rest
// the cursor.
func (l accountList) query(after bool) string {
	columns := make([]string, len(l.key))
	texts := make([]string, len(l.key))
	values := make([]string, len(l.key))
	for i, key := range l.key {
		column, kind, _ := strings.Cut(key, "::")
		columns[i], texts[i], values[i] = column, column+"::text", fmt.Sprintf("$%d::text::%s", i+3, kind)
	}
	where := l.owner
	if after {
		where += " AND (" + strings.Join(columns, ",") + ") > (" + strings.Join(values, ",") + ")"
	}
	return "SELECT json_build_object(" + l.fields + ")::text, ARRAY[" + strings.Join(texts, ",") + "] FROM " + l.from +
		" WHERE " + where + " ORDER BY " + strings.Join(columns, ",") + " LIMIT $2"
}

// Page returns up to limit rows after the cursor.
func (s AccountSource) Page(ctx context.Context, accountID, section, list string, after []string, limit int) ([]json.RawMessage, []string, error) {
	for _, l := range accountLists {
		if l.section != section || l.name != list {
			continue
		}
		args := []any{accountID, limit}
		for _, value := range after {
			args = append(args, value)
		}
		rows, err := s.Pool.Query(ctx, l.query(after != nil), args...)
		if err != nil {
			return nil, nil, fmt.Errorf("account export %s.%s: %w", section, list, err)
		}
		var out []json.RawMessage
		var next []string
		var doc []byte
		_, err = pgx.ForEachRow(rows, []any{&doc, &next}, func() error {
			out = append(out, append(json.RawMessage(nil), doc...))
			return nil
		})
		if err != nil {
			return nil, nil, fmt.Errorf("account export %s.%s: %w", section, list, err)
		}
		return out, next, nil
	}
	return nil, nil, errors.New("account export: unknown list")
}
