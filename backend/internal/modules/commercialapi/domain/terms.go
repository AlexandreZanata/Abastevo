package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"time"
)

// AccessStatus describes the evaluated subscription state for a workspace.
type AccessStatus struct {
	PlanCode   string
	Active     bool
	Cancelling bool
	CanManage  bool
	State      string
	Start      time.Time
	End        time.Time
}

// SubscriptionAccess mirrors Revendas' strict settlement policy across the
// three paid tiers. Only a bound provider contract with a verified, unrefunded
// paid term unlocks a paid tier; redirects or unpaid subscriptions never do.
func SubscriptionAccess(state, planCode string, bound, cancelling bool, start, end time.Time, refunded, price int64, now time.Time) AccessStatus {
	s := AccessStatus{
		PlanCode:   PlanDeveloper,
		State:      state,
		CanManage:  bound,
		Cancelling: bound && cancelling,
		Start:      start,
		End:        end,
	}
	if !IsPaidPlan(planCode) || price <= 0 {
		return s
	}
	switch state {
	case "active", "past_due", "cancelled":
		if !bound || start.IsZero() || now.Before(start) || !now.Before(end) {
			if state == "active" {
				s.State = "processing"
			}
		} else if refunded >= price {
			if state != "cancelled" {
				s.State = "reversed"
			}
		} else if refunded >= 0 {
			s.Active = true
			s.PlanCode = planCode
		}
	}
	return s
}

// TermsVersion identifies the current customer-facing Commercial API Terms.
const TermsVersion = "2026-12-20.v1"

// TermsTextPTBR is the exact bundled terms text hashed into TermsDigest.
// Keep this versioned draft synchronized with /developers/terms/.
const TermsTextPTBR = `TERMOS DE USO — ABASTEVO API (Versão 2026-12-20.v1 — Minuta Pré-Jurídica)

1. Objeto: Acesso gerenciado via API REST aos dados cadastrais e séries históricas de preços oficiais de combustíveis (ANP), organizados e normalizados pelo Abastevo. Os dados públicos do site abastevo.com.br e dos aplicativos permanecem gratuitos.
2. Atribuição obrigatória: O cliente deve exibir "Fonte: ANP", link para a fonte oficial e período de referência onde preços ou indicadores derivados forem apresentados.
3. Restrições: É proibido revender arquivos brutos da ANP, criar réplica integral para redistribuição em massa, sugerir endosso da ANP ou contornar cotas e limites técnicos.
4. Cotas e planos: Apenas respostas HTTP 200 faturáveis consomem cota. Respostas 304 Not Modified, 4xx, 429, 5xx, /v1/data/usage e /v1/data/sandbox não consomem cota. Ao atingir 100% da cota mensal, a API retorna HTTP 429 até a renovação do ciclo ou upgrade.
5. Disponibilidade: Enquanto o serviço operar em infraestrutura beta/v1, aplica-se meta operacional de melhor esforço de 99,5%, sem garantia de preço em tempo real na bomba nem multa contratual.
6. Dados e privacidade: A API comercial não fornece dados pessoais, fotos ou localização de motoristas. Coordenadas enviadas em consultas de proximidade não são registradas em logs nem armazenadas.
7. Retirada de fonte: Caso uma fonte oficial restrinja ou objete o uso de determinado conjunto de dados, o Abastevo poderá suspender o acesso afetado imediatamente, preservando registros de auditoria.
8. Credenciais: Chaves de API são pessoais ao workspace do cliente, exibidas uma única vez na emissão e devem ser protegidas. Em caso de suspeita de vazamento, revogue a chave imediatamente no console.
9. Cancelamento e exclusão: O cancelamento interrompe a próxima renovação e preserva o acesso até o fim do período pago. Reembolso integral ou disputa encerra imediatamente o acesso ao plano pago.`

// TermsDigest returns the lowercase SHA-256 hex digest of TermsTextPTBR.
func TermsDigest() string {
	sum := sha256.Sum256([]byte(TermsTextPTBR))
	return hex.EncodeToString(sum[:])
}
