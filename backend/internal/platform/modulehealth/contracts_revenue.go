package modulehealth

import "time"

func revenue() []Contract {
	return []Contract{
		premiumContract(), adsContract(), paymentsContract(), coinsContract(), pautaContract(), revendasContract(), commercialAPIContract(),
	}
}

func premiumContract() Contract {
	return Contract{
		Module: "premium", Label: "Premium e lojas de aplicativo",
		Paths: []string{"/v1/premium", "/v1/metrics", "/v1/admin/grants", "/v1/admin/accounts/{id}/grants"},
		Jobs:  []string{"subscription-refresh", "subscription-acknowledge"},
		Checks: []Check{{
			// Access needs a proof of the last minutes and each purchase is asked again
			// every five. One that ended days ago has no access to lose; subscription_reconcile_due_idx.
			Name: "purchase-unverified", Rule: "B-BR-STORE-03", Level: Broken, Every: 15 * time.Minute,
			Says: "Assinaturas da loja não são confirmadas há mais de uma hora. Quem paga o Premium pode ficar sem ele.",
			Count: `SELECT count(*) FROM subscription_purchases p JOIN accounts a ON a.id = p.account_id AND a.status = 'active'
WHERE NOT p.retired AND p.token_cipher IS NOT NULL AND p.environment = 'production'
  AND p.state IN ('ACTIVE', 'CANCELED', 'GRACE') AND p.verified_at < now() - interval '1 hour'
  AND p.valid_until > now() - interval '3 days'`,
		}, {
			// The store gives the money back three days after the payment, which can come
			// after the purchase: the job starts with it. The same index, then
			// subscription_operations_admission_idx and the unique name of the job.
			Name: "purchase-unconfirmed", Rule: "B-BR-STORE-08", Level: Broken, Every: time.Hour,
			Says: "Uma assinatura nova não foi confirmada ao Google há mais de um dia. Em três dias o Google cancela e devolve o dinheiro.",
			Count: `SELECT count(*) FROM subscription_purchases p JOIN accounts a ON a.id = p.account_id AND a.status = 'active'
WHERE p.provider = 'play' AND NOT p.retired AND p.token_cipher IS NOT NULL AND p.environment = 'production'
  AND p.state IN ('ACTIVE', 'CANCELED', 'GRACE') AND NOT p.acknowledged
  AND EXISTS (SELECT 1 FROM subscription_operations o WHERE o.account_id = p.account_id AND o.token_digest = p.token_digest
    AND o.status = 'accepted' AND o.created_at < now() - interval '1 day')
  AND NOT EXISTS (SELECT 1 FROM job_queue j WHERE j.dedupe_key = 'subscription-ack:' || p.token_digest AND j.created_at > now() - interval '1 day')`,
		}},
		Probes: []Probe{{Path: "/v1/premium/catalog"}},
	}
}

func adsContract() Contract {
	return Contract{
		Module: "ads", Label: "Premium por anúncios",
		Paths: []string{"/v1/premium/ad-rewards"},
		Checks: []Check{{
			// Both rows are written together, and the limit of stored days never leaves
			// less than one ad. premium_ad_balances_pkey.
			Name: "reward-missing", Rule: "B-BR-ADS-05", Level: Broken, Every: time.Hour,
			Says: "Alguém viu um anúncio até o fim e não recebeu o tempo de Premium prometido.",
			Count: `SELECT count(*) FROM premium_ad_tickets t LEFT JOIN premium_ad_balances b ON b.account_id = t.account_id
WHERE t.state = 'credited' AND t.settled_at > now() - interval '30 days'
  AND (b.valid_until IS NULL OR b.valid_until < t.settled_at + t.credited_minutes * interval '1 minute' - interval '1 minute')`,
		}, {
			// The largest limit that the server accepts is 31 days.
			Name: "reward-too-long", Rule: "B-BR-ADS-03", Level: Degraded, Every: 24 * time.Hour,
			Says:  "Alguém juntou com anúncios mais dias de Premium do que o limite permite.",
			Count: `SELECT count(*) FROM premium_ad_balances WHERE valid_until > now() + interval '32 days'`,
		}},
	}
}

func paymentsContract() Contract {
	return Contract{
		Module: "payments", Label: "Pagamentos por cartão e Pix",
		Paths: []string{"/v1/payments"},
		Jobs:  []string{"payment-inbox", "payment-settlement", "payment-billing-exit"},
		Checks: []Check{{
			// A notice about a later month waits for its day on purpose, and a new try is
			// never more than two minutes away; payment_inbox_pending_idx.
			Name: "notice-waiting", Rule: "B-BR-PAY-12", Level: Broken, Every: time.Hour,
			Says: "Avisos de pagamento do banco esperam há mais de seis horas. Quem pagou pode estar sem acesso.",
			Count: `SELECT count(*) FROM payment_inbox
WHERE state = 'PENDING' AND environment = 'production' AND received_at < now() - interval '6 hours'
  AND (deferred_until IS NULL OR deferred_until < now() + interval '3 minutes')`,
		}, {
			// Nothing asks about a refused notice again, so it is told until the payment is
			// accepted or for a month; payment_inbox_conflict_idx.
			Name: "notice-refused", Rule: "B-BR-PAY-14", Level: Degraded, Every: time.Hour,
			Says: "O provedor recebeu um pagamento e o sistema recusou o aviso. Quem pagou pode estar sem acesso: confira o pagamento na página do provedor.",
			Count: `SELECT count(DISTINCT (i.provider, i.merchant, i.resource_id)) FROM payment_inbox i
WHERE i.state = 'CONFLICT' AND i.environment = 'production' AND i.event_type IN ('invoice.paid', 'PAYMENT_RECEIVED')
  AND i.received_at > now() - interval '30 days'
  AND NOT EXISTS (SELECT 1 FROM payment_settlements s WHERE s.provider = i.provider AND s.environment = i.environment
    AND s.merchant = i.merchant AND s.remote_payment_id = i.resource_id)`,
		}, {
			// One row for each payment, here and below; payment_grants_settlement_id_key.
			Name: "paid-without-access", Rule: "B-BR-PAY-14", Level: Broken, Every: time.Hour,
			Says: "Um pagamento foi aceito e a pessoa não recebeu o que comprou.",
			Count: `SELECT count(*) FROM payment_settlements s
WHERE s.environment = 'production' AND s.outcome = 'GRANTED' AND s.created_at < now() - interval '15 minutes'
  AND NOT EXISTS (SELECT 1 FROM payment_grants g WHERE g.settlement_id = s.id)`,
		}, {
			Name: "refunded-with-access", Rule: "B-BR-PAY-16", Level: Broken, Every: time.Hour,
			Says: "O dinheiro foi devolvido e a pessoa continua com o acesso pago.",
			Count: `SELECT count(*) FROM payment_grants g JOIN payment_settlements s ON s.id = g.settlement_id
WHERE g.state = 'ACTIVE' AND g.end_at > now() AND s.environment = 'production' AND s.state IN ('REFUNDED', 'REVERSED')`,
		}, {
			// Money given back on the page of the bank leaves no mark here, so the notice
			// ends by itself after a month.
			Name: "paid-twice", Rule: "B-BR-PAY-14", Level: Degraded, Every: time.Hour,
			Says: "Alguém pagou uma compra que já estava paga ou cancelada, e depois de três dias não consta aqui a devolução do dinheiro.",
			Count: `SELECT count(*) FROM payment_settlements
WHERE environment = 'production' AND outcome = 'EXCESS' AND state = 'SETTLED'
  AND settled_at BETWEEN now() - interval '30 days' AND now() - interval '3 days'`,
		}, {
			Name: "refund-waiting", Rule: "B-BR-PAY-16", Level: Broken, Every: time.Hour,
			Says: "Uma devolução de dinheiro foi pedida há mais de sete dias e não terminou.",
			Count: `SELECT count(*) FROM payment_refunds
WHERE environment = 'production' AND state IN ('REQUESTED', 'PENDING') AND requested_at < now() - interval '7 days'`,
		}, {
			// What the bank said last decides, and a request that worked later replaces an
			// older one. One row for each running subscription; payment_billing_exits_owner_idx.
			Name: "charged-after-leaving", Rule: "B-BR-PAY-19", Level: Broken, Every: time.Hour,
			Says: "Alguém pediu para parar a cobrança ou apagou a conta há mais de um dia, e continua sendo cobrado.",
			Count: `SELECT count(*) FROM (
  SELECT account_id, provider, merchant, remote_subscription_id AS remote_id, created_at FROM payment_contracts
  WHERE environment = 'production' AND provider_status IN ('active', 'trialing', 'past_due') AND NOT cancel_at_period_end
  UNION ALL
  SELECT account_id, provider, merchant, remote_authorization_id, created_at FROM payment_mandates
  WHERE environment = 'production' AND status = 'ACTIVE'
) s WHERE s.created_at < now() - interval '1 day' AND (EXISTS (SELECT 1 FROM accounts a WHERE a.id = s.account_id AND a.status = 'deleted'
    AND NOT EXISTS (SELECT 1 FROM payment_billing_exits e WHERE e.account_id = a.id AND e.requested_at > now() - interval '1 day'))
  OR EXISTS (SELECT 1 FROM payment_billing_exits e JOIN payment_billing_exit_sources x ON x.exit_id = e.id
    WHERE e.account_id = s.account_id AND e.requested_at < now() - interval '1 day' AND x.environment = 'production'
      AND x.state <> 'DONE' AND x.provider = s.provider AND x.merchant = s.merchant AND x.remote_id = s.remote_id
      AND NOT EXISTS (SELECT 1 FROM payment_billing_exit_sources y WHERE y.account_id = s.account_id AND y.remote_id = s.remote_id
        AND y.provider = s.provider AND y.merchant = s.merchant AND y.state = 'DONE' AND y.created_at > x.created_at)))`,
		}, {
			// Seven tries fit in the first day, so an open request that is older says that
			// nobody tries or that the bank refuses; payment_billing_exit_sources_pending_idx.
			Name: "leaving-stuck", Rule: "B-BR-PAY-19", Level: Degraded, Every: time.Hour,
			Says: "Pessoas pediram para parar a cobrança e o sistema não conseguiu em um dia, ou desistiu. Cancele a assinatura na página do provedor de pagamento.",
			Count: `SELECT count(*) FROM payment_billing_exit_sources x
WHERE x.environment = 'production' AND x.state IN ('PENDING', 'CANCELING', 'REVIEW')
  AND (x.state = 'REVIEW' OR x.created_at < now() - interval '1 day')
  AND (EXISTS (SELECT 1 FROM payment_contracts c WHERE c.provider = x.provider AND c.environment = x.environment AND c.merchant = x.merchant
      AND c.remote_subscription_id = x.remote_id AND c.provider_status IN ('active', 'trialing', 'past_due') AND NOT c.cancel_at_period_end)
    OR EXISTS (SELECT 1 FROM payment_mandates m WHERE m.provider = x.provider AND m.environment = x.environment AND m.merchant = x.merchant
      AND m.remote_authorization_id = x.remote_id AND m.status = 'ACTIVE'))`,
		}, {
			// Only a dispute about an unknown payment makes a hold, and no page closes one
			// yet: the notice ends with the dispute or after a month; payment_provider_holds_open_idx.
			Name: "hold-waiting", Rule: "B-BR-PAY-17", Level: Degraded, Every: time.Hour,
			Says: "Alguém contestou no banco um pagamento que o sistema não reconhece. É preciso conferir a contestação na página do banco.",
			Count: `SELECT count(*) FROM payment_provider_holds h
WHERE h.state = 'OPEN' AND h.environment = 'production' AND h.observed_at > now() - interval '30 days'
  AND NOT EXISTS (SELECT 1 FROM payment_inbox i WHERE i.provider = h.provider AND i.environment = h.environment AND i.merchant = h.merchant
    AND i.event_type = 'charge.dispute.closed' AND h.remote_hold_id = 'unmatched:' || i.resource_id)`,
		}},
	}
}

func coinsContract() Contract {
	return Contract{
		Module: "coins", Label: "Abastevo Coins",
		Paths: []string{"/v1/coins", "/v1/admin/coins", "/v1/stations/{station_id}/guardian"},
		Jobs:  []string{"coins-sweep", "coins-visit"},
		Checks: []Check{{
			// coin_ledger_pk, in the order of the entries of each account.
			Name: "balance-differs", Rule: "B-BR-COIN-14", Level: Broken, Every: time.Hour,
			Says: "O saldo de moedas de alguém não bate com o que ganhou e gastou.",
			Count: `SELECT count(*) FROM coin_accounts c
LEFT JOIN (SELECT account_id, sum(coins) AS total, max(sequence) AS newest FROM coin_ledger GROUP BY account_id) l
  ON l.account_id = c.account_id
LEFT JOIN coin_ledger e ON e.account_id = l.account_id AND e.sequence = l.newest
WHERE c.balance <> coalesce(l.total, 0) OR c.balance <> coalesce(e.balance_after, 0)`,
		}, {
			// coin_ledger_visit_credit_unique.
			Name: "visit-not-paid", Rule: "B-BR-COIN-14", Level: Broken, Every: time.Hour,
			Says: "Uma visita aparece como paga e as moedas não entraram, ou entraram moedas de uma visita que não foi paga.",
			Count: `SELECT (SELECT count(*) FROM coin_visits v WHERE v.state = 'CREDITED'
    AND NOT EXISTS (SELECT 1 FROM coin_ledger e WHERE e.visit_id = v.id AND e.kind = 'EARN' AND e.coins = v.coins))
  + (SELECT count(*) FROM coin_ledger e LEFT JOIN coin_visits v ON v.id = e.visit_id
    WHERE e.kind = 'EARN' AND v.state IS DISTINCT FROM 'CREDITED')`,
		}, {
			// Entry and time are written together; premium_coin_balances_pkey.
			Name: "exchange-without-premium", Rule: "B-BR-COIN-16", Level: Broken, Every: time.Hour,
			Says: "Alguém trocou moedas por Premium e não recebeu os dias.",
			Count: `SELECT count(*) FROM coin_ledger e LEFT JOIN premium_coin_balances b ON b.account_id = e.account_id
WHERE e.kind = 'REDEEM' AND e.premium_until > now() AND (b.valid_until IS NULL OR b.valid_until < e.premium_until)`,
		}, {
			// The pass of every minute runs also while the program is off;
			// coin_visits_open_idx and coin_visits_review_idx.
			Name: "visit-stuck", Rule: "B-BR-COIN-08", Level: Broken, Every: 15 * time.Minute,
			Says: "Visitas a postos esperam há mais de duas horas o cálculo das moedas, ou passaram do prazo de conferência sem resposta.",
			Count: `SELECT (SELECT count(*) FROM coin_visits v JOIN accounts a ON a.id = v.account_id AND a.status = 'active'
    WHERE v.state = 'OPEN' AND v.settle_after < now() - interval '2 hours')
  + (SELECT count(*) FROM coin_visits v JOIN accounts a ON a.id = v.account_id AND a.status = 'active'
    WHERE v.review_state = 'WAITING' AND v.review_deadline < now() - interval '2 hours')`,
		}, {
			// A complaint about the price or a suspension holds the coins on purpose;
			// coin_visits_pending_idx.
			Name: "coins-held", Rule: "B-BR-COIN-12", Level: Degraded, Every: time.Hour,
			Says: "Moedas que já deviam estar liberadas continuam presas há mais de seis horas.",
			Count: `SELECT count(*) FROM coin_visits v
JOIN accounts a ON a.id = v.account_id AND a.status = 'active' JOIN coin_accounts c ON c.account_id = v.account_id
WHERE v.state = 'PENDING' AND v.review_state <> 'WAITING' AND v.release_at < now() - interval '6 hours'
  AND (c.suspended_at IS NULL OR c.suspended_until < now() - interval '6 hours')
  AND NOT EXISTS (SELECT 1 FROM community_observations o JOIN community_disputes d ON d.target_observation_id = o.id
    WHERE o.photo_capture_id = v.capture_id AND d.status = 'OPEN')`,
		}, {
			// A visit remembers its receipt for ninety days: coin_visits_forget_idx.
			Name: "limit-passed", Rule: "B-BR-COIN-09", Level: Broken, Every: time.Hour,
			Says: "Alguém ganhou mais moedas numa semana do que o limite permite.",
			Count: `SELECT count(*) FROM (SELECT 1 FROM coin_visits
  WHERE state IN ('PENDING', 'CREDITED') AND capture_id IS NOT NULL AND received_at > now() - interval '30 days'
  GROUP BY account_id, coin_week HAVING sum(coins) > 100) over_limit`,
		}, {
			// Ninety days are kept; coin_visits_forget_idx.
			Name: "places-kept", Rule: "B-BR-COIN-20", Level: Broken, Every: 24 * time.Hour,
			Says:  "O registro de quais postos cada pessoa visitou passou dos 90 dias prometidos e não foi apagado.",
			Count: `SELECT count(*) FROM coin_visits WHERE capture_id IS NOT NULL AND received_at < now() - interval '92 days'`,
		}},
	}
}

func pautaContract() Contract {
	return Contract{
		Module: "pauta", Label: "Pauta",
		Paths: []string{"/v1/pauta", "/v1/admin/pauta"},
		Checks: []Check{{
			// One row for each payment, here and below. Money that went back, by a refund
			// or by a dispute that ended against us, gives no access on purpose. Only the
			// price of a real sale counts, because a test payment is not marked.
			Name: "paid-without-access", Rule: "B-BR-PAUTA-PAY-08", Level: Broken, Every: time.Hour,
			Says: "Alguém pagou a Pauta e não recebeu o acesso.",
			Count: `SELECT count(*) FROM pauta_invoices i
LEFT JOIN pauta_intents p ON p.invoice_digest = i.invoice_digest
LEFT JOIN pauta_reversals r ON r.intent_digest = p.intent_digest
WHERE i.paid_at < now() - interval '1 hour' AND i.price IN (SELECT c.price FROM pauta_checkouts c WHERE c.live)
  AND coalesce(r.refunded, 0) < 4990 AND NOT coalesce(r.disputed AND r.dispute_closed, false)
  AND NOT EXISTS (SELECT 1 FROM pauta_paid_terms t WHERE t.invoice_digest = i.invoice_digest)`,
		}, {
			Name: "refund-ignored", Rule: "B-BR-PAUTA-PAY-08", Level: Broken, Every: time.Hour,
			Says: "Um pagamento da Pauta foi devolvido ou contestado e o acesso da pessoa não mudou.",
			Count: `SELECT count(*) FROM pauta_paid_terms t JOIN pauta_reversals r ON r.intent_digest = t.intent_digest
WHERE t.refunded <> CASE WHEN r.disputed THEN t.amount ELSE least(t.amount, r.refunded) END`,
		}, {
			// The payment page still lets a person take back the cancellation.
			Name: "charged-after-leaving", Rule: "B-BR-PAUTA-PAY-07", Level: Broken, Every: time.Hour,
			Says: "Alguém apagou a conta e continua sendo cobrado pela Pauta.",
			Count: `SELECT count(*) FROM pauta_checkouts c JOIN accounts a ON a.id = c.account_id AND a.status = 'deleted'
JOIN pauta_contracts s ON s.subscription_digest = c.subscription_digest AND s.customer_digest = c.customer_digest AND s.price = c.price
WHERE c.live AND NOT c.archived AND s.state IN ('active', 'past_due') AND NOT s.cancelling`,
		}, {
			// A payment that the card refuses changes the state first, and before the first
			// payment the last news of the subscription counts. The unique index of the
			// payments of one subscription.
			Name: "renewal-missing", Rule: "B-BR-PAUTA-PAY-08", Level: Broken, Every: time.Hour,
			Says: "Uma assinatura da Pauta está ativa, mas o pagamento do mês não chegou aqui. O assinante está sem acesso.",
			Count: `SELECT count(*) FROM pauta_checkouts c
JOIN pauta_contracts s ON s.subscription_digest = c.subscription_digest AND s.customer_digest = c.customer_digest AND s.price = c.price
WHERE c.live AND NOT c.archived AND s.state = 'active' AND NOT s.cancelling
  AND coalesce((SELECT max(i.ends_at) FROM pauta_invoices i WHERE i.subscription_digest = c.subscription_digest),
    to_timestamp(s.observed)) < now() - interval '3 days'`,
		}, {
			// The two sides name a payment in different ways, so the sums of a whole
			// subscription are compared, and only when both know the same payments.
			Name: "commission-too-high", Rule: "B-BR-PAF-05", Level: Broken, Every: time.Hour,
			Says: "Um parceiro da Pauta ainda ganha comissão de uma venda que foi devolvida.",
			Count: `SELECT count(*) FROM (
  SELECT c.checkout_id, count(*) AS payments, sum(coalesce(
    (SELECT max(r.refunded) FROM pauta_affiliate_reversals r WHERE r.invoice_digest = c.invoice_digest), 0)) AS refunded
  FROM pauta_affiliate_credits c GROUP BY c.checkout_id
) partner JOIN (
  SELECT t.checkout_id, count(*) AS payments, sum(t.refunded) AS refunded FROM pauta_paid_terms t GROUP BY t.checkout_id
) sale ON sale.checkout_id = partner.checkout_id AND sale.payments = partner.payments
WHERE partner.refunded < sale.refunded`,
		}},
		Probes: []Probe{{Path: "/v1/pauta/catalog"}},
	}
}

func revendasContract() Contract {
	return Contract{
		Module: "revendas", Label: "Revendas",
		Paths: []string{"/v1/revendas"},
		Checks: []Check{{
			// One row for each payment, as in the Pauta.
			Name: "paid-without-access", Rule: "B-BR-REV-WEB-03", Level: Broken, Every: time.Hour,
			Says: "Alguém pagou a assinatura de Revendas e não recebeu o acesso.",
			Count: `SELECT count(*) FROM revendas_invoices i
LEFT JOIN revendas_intents p ON p.invoice_digest = i.invoice_digest
LEFT JOIN revendas_reversals r ON r.intent_digest = p.intent_digest
WHERE i.paid_at < now() - interval '1 hour' AND i.price IN (SELECT c.price FROM revendas_checkouts c WHERE c.live)
  AND coalesce(r.refunded, 0) < 7990 AND NOT coalesce(r.disputed AND r.dispute_closed, false)
  AND NOT EXISTS (SELECT 1 FROM revendas_paid_terms t WHERE t.invoice_digest = i.invoice_digest)`,
		}, {
			Name: "refund-ignored", Rule: "B-BR-REV-WEB-03", Level: Broken, Every: time.Hour,
			Says: "Um pagamento de Revendas foi devolvido ou contestado e o acesso da pessoa não mudou.",
			Count: `SELECT count(*) FROM revendas_paid_terms t JOIN revendas_reversals r ON r.intent_digest = t.intent_digest
WHERE t.refunded <> CASE WHEN r.disputed THEN t.amount ELSE least(t.amount, r.refunded) END`,
		}, {
			Name: "charged-after-leaving", Rule: "B-BR-REV-WEB-03", Level: Broken, Every: time.Hour,
			Says: "Alguém apagou a conta e continua sendo cobrado pela assinatura de Revendas.",
			Count: `SELECT count(*) FROM revendas_checkouts c JOIN accounts a ON a.id = c.account_id AND a.status = 'deleted'
JOIN revendas_contracts s ON s.subscription_digest = c.subscription_digest AND s.customer_digest = c.customer_digest AND s.price = c.price
WHERE c.live AND NOT c.archived AND s.state IN ('active', 'past_due') AND NOT s.cancelling`,
		}, {
			Name: "renewal-missing", Rule: "B-BR-REV-WEB-03", Level: Broken, Every: time.Hour,
			Says: "Uma assinatura de Revendas está ativa, mas o pagamento do mês não chegou aqui. O assinante está sem acesso.",
			Count: `SELECT count(*) FROM revendas_checkouts c
JOIN revendas_contracts s ON s.subscription_digest = c.subscription_digest AND s.customer_digest = c.customer_digest AND s.price = c.price
WHERE c.live AND NOT c.archived AND s.state = 'active' AND NOT s.cancelling
  AND coalesce((SELECT max(i.ends_at) FROM revendas_invoices i WHERE i.subscription_digest = c.subscription_digest),
    to_timestamp(s.observed)) < now() - interval '3 days'`,
		}, {
			// The minute job of the deleted accounts also clears these; revendas_expiry.
			Name: "proposals-kept", Rule: "B-BR-REV-WEB-02", Level: Degraded, Every: 24 * time.Hour,
			Says:  "Propostas de Revendas que venceram há mais de uma semana continuam guardadas.",
			Count: `SELECT count(*) FROM revendas_proposals WHERE expires_at < now() - interval '7 days'`,
		}},
		Probes: []Probe{{Path: "/v1/revendas/catalog"}},
	}
}

func commercialAPIContract() Contract {
	return Contract{
		Module: "commercial-api", Label: "API comercial",
		Paths: []string{"/v1/data", "/v1/developer"},
		Checks: []Check{{
			// One row for each payment, as in the Pauta. The plans have several prices, and
			// a refund of any size shows that a person is already taking care of it.
			Name: "paid-without-access", Rule: "BR-API-011", Level: Broken, Every: time.Hour,
			Says: "Uma empresa pagou a API comercial e não recebeu o plano.",
			Count: `SELECT count(*) FROM commercial_api_invoices i
LEFT JOIN commercial_api_intents p ON p.invoice_digest = i.invoice_digest
LEFT JOIN commercial_api_reversals r ON r.intent_digest = p.intent_digest
WHERE i.paid_at < now() - interval '1 hour' AND i.price_id IN (SELECT c.price_id FROM commercial_api_checkouts c WHERE c.live)
  AND coalesce(r.refunded, 0) = 0 AND NOT coalesce(r.disputed AND r.dispute_closed, false)
  AND NOT EXISTS (SELECT 1 FROM commercial_api_paid_terms t WHERE t.invoice_digest = i.invoice_digest)`,
		}, {
			Name: "refund-ignored", Rule: "BR-API-011", Level: Broken, Every: time.Hour,
			Says: "Um pagamento da API comercial foi devolvido ou contestado e o plano da empresa não mudou.",
			Count: `SELECT count(*) FROM commercial_api_paid_terms t JOIN commercial_api_reversals r ON r.intent_digest = t.intent_digest
WHERE t.refunded <> CASE WHEN r.disputed THEN t.amount ELSE least(t.amount, r.refunded) END`,
		}, {
			Name: "charged-after-leaving", Rule: "BR-API-011", Level: Broken, Every: time.Hour,
			Says: "Alguém apagou a conta e continua sendo cobrado pela API comercial.",
			Count: `SELECT count(*) FROM commercial_api_checkouts c JOIN accounts a ON a.id = c.account_id AND a.status = 'deleted'
JOIN commercial_api_contracts s ON s.subscription_digest = c.subscription_digest AND s.customer_digest = c.customer_digest AND s.price_id = c.price_id
WHERE c.live AND NOT c.archived AND s.state IN ('active', 'past_due') AND NOT s.cancelling`,
		}, {
			Name: "renewal-missing", Rule: "BR-API-011", Level: Broken, Every: time.Hour,
			Says: "Uma assinatura da API comercial está ativa, mas o pagamento do mês não chegou aqui. A empresa está sem o plano.",
			Count: `SELECT count(*) FROM commercial_api_checkouts c
JOIN commercial_api_contracts s ON s.subscription_digest = c.subscription_digest AND s.customer_digest = c.customer_digest AND s.price_id = c.price_id
WHERE c.live AND NOT c.archived AND s.state = 'active' AND NOT s.cancelling
  AND coalesce((SELECT max(i.ends_at) FROM commercial_api_invoices i WHERE i.subscription_digest = c.subscription_digest),
    to_timestamp(s.observed)) < now() - interval '3 days'`,
		}},
	}
}
