import Abastevo.Kernel.Contract

/-! What the server sells on the web: the catalog and the quote (`docs/product/payments/README.md`, B-BR-PAY-01).
Money is centavos, times are seconds. -/

namespace Abastevo.CoinsQuote

open Lean

inductive Channel | card | pix | pixAutomatic | other
  deriving DecidableEq, Repr

namespace Channel
def all : List Channel := [.card, .pix, .pixAutomatic, .other]
def code : Channel → String
  | card => "stripe_card" | pix => "asaas_pix_manual" | pixAutomatic => "asaas_pix_automatic" | other => "cash"
end Channel

/-- One offer of the catalog. Its capabilities are counted; the code compares their names. -/
structure Offer where
  price : Int
  channels : List (Channel × Bool)
  sale : Bool
  enterprise : Bool
  capabilities : Nat
  deriving Repr

def maxAmount : Int := 100000000000

/-- `Offer.Validate`: may this offer enter a catalog? -/
def Offer.valid (o : Offer) : Bool :=
  decide ((if o.sale then 1 else 0) ≤ o.price) && decide (o.price ≤ maxAmount) && !o.channels.isEmpty &&
  o.channels.all (fun c => decide (c.1 ≠ .other)) && !(o.enterprise && o.sale) &&
  (if o.enterprise then o.capabilities == 0 else decide (1 ≤ o.capabilities ∧ o.capabilities ≤ 16))

inductive Term | absent | monthly | other
  deriving DecidableEq, Repr

/-- Everything that a client can send. -/
structure Request where
  known : Bool
  channel : Channel
  /-- The amount that the client claims, and whether it is in BRL. -/
  amount : Option (Int × Bool)
  term : Term
  feature : Bool
  deriving Repr

inductive Refusal | invalid | unknown | disabled | unresolved | channel | term | feature | amount
  deriving DecidableEq, Repr

def Refusal.code : Refusal → String
  | invalid => "invalid" | unknown => "unknown" | disabled => "disabled" | unresolved => "unresolved"
  | channel => "channel" | term => "term" | feature => "feature" | amount => "amount"

structure Quote where
  amount : Int
  channel : Channel
  capabilities : Nat
  stop : Int
  deriving DecidableEq, Repr

/-- `Catalog.Quote` on a catalog that holds this offer. -/
def quote (o : Offer) (r : Request) (now : Int) : Except Refusal Quote :=
  if r.channel = .other then .error .channel
  else if r.feature = true then .error .feature
  else if r.known = false then .error .unknown
  else if o.sale = false then .error (if o.price = 0 then .unresolved else .disabled)
  else if o.price = 0 then .error .unresolved
  else if (r.channel, true) ∉ o.channels then .error .channel
  else if r.term = .other then .error .term
  else if r.amount ≠ none ∧ r.amount ≠ some (o.price, true) then .error .amount
  else .ok ⟨o.price, r.channel, o.capabilities, now + 900⟩

theorem quote_ok (o : Offer) (r : Request) (now : Int) (q : Quote) (h : quote o r now = .ok q) :
    o.sale = true ∧ o.price ≠ 0 ∧ (r.channel, true) ∈ o.channels ∧ r.feature = false ∧ r.term ≠ .other ∧
    (r.amount = none ∨ r.amount = some (o.price, true)) ∧ q = ⟨o.price, r.channel, o.capabilities, now + 900⟩ := by
  unfold quote at h
  split at h; · contradiction
  split at h; · contradiction
  split at h; · contradiction
  split at h; · contradiction
  split at h; · contradiction
  split at h; · contradiction
  split at h; · contradiction
  split at h; · contradiction
  rename_i f _ s p c t a
  injection h with h
  refine ⟨by simpa using s, p, Decidable.not_not.mp c, by simpa using f, t, ?_, h.symm⟩
  by_cases e : r.amount = none
  · exact .inl e
  · exact .inr (Decidable.not_not.mp fun k => a ⟨e, k⟩)

/-- Whatever a client sends, two accepted requests for the same offer and channel get the same quote: price, term and
capabilities come from the server alone. -/
@[rule "B-BR-PAY-01"]
theorem a_client_cannot_change_the_quote (o : Offer) (r s : Request) (now : Int) (p q : Quote)
    (h : quote o r now = .ok p) (k : quote o s now = .ok q) (same : r.channel = s.channel) :
    p = q ∧ p.amount = o.price ∧ p.capabilities = o.capabilities := by
  have x := (quote_ok o r now p h).2.2.2.2.2.2
  have y := (quote_ok o s now q k).2.2.2.2.2.2
  exact ⟨by rw [x, y, same], by rw [x], by rw [x]⟩

/-- A claimed price that is not the price of the server stops the sale; it is never corrected in silence. -/
@[rule "B-BR-PAY-01"]
theorem a_claimed_price_must_be_the_price (o : Offer) (r : Request) (now : Int) (q : Quote) (a : Int × Bool)
    (claim : r.amount = some a) (h : quote o r now = .ok q) : a = (o.price, true) := by
  rcases (quote_ok o r now q h).2.2.2.2.2.1 with e | e
  · rw [claim] at e; contradiction
  · rw [claim] at e; injection e

/-- An offer of the catalog that is incomplete, off sale or for companies is never sold. -/
@[rule "B-BR-PAY-01"]
theorem an_incomplete_offer_is_never_sold (o : Offer) (v : o.valid = true) (r : Request) (now : Int) (q : Quote)
    (h : quote o r now = .ok q) :
    o.sale = true ∧ 0 < q.amount ∧ q.amount ≤ maxAmount ∧ 0 < q.capabilities ∧ o.enterprise = false ∧
    (q.channel, true) ∈ o.channels := by
  obtain ⟨s, p, c, _, _, _, rfl⟩ := quote_ok o r now q h
  simp only [Offer.valid, Bool.and_eq_true, decide_eq_true_eq] at v
  obtain ⟨⟨⟨⟨⟨low, high⟩, _⟩, _⟩, company⟩, some_⟩ := v
  have e : o.enterprise = false := by cases k : o.enterprise <;> simp_all
  simp only [s, ite_true] at low
  simp only [e, Bool.false_eq_true, ite_false, decide_eq_true_eq] at some_
  exact ⟨s, by simp only; omega, high, some_.1, e, c⟩

/-- A complete offer on sale is sold: the checks do not close the shop. -/
@[rule "B-BR-PAY-01"]
theorem a_complete_offer_is_sold (o : Offer) (v : o.valid = true) (s : o.sale = true) (c : Channel)
    (e : (c, true) ∈ o.channels) (now : Int) :
    quote o ⟨true, c, none, .absent, false⟩ now = .ok ⟨o.price, c, o.capabilities, now + 900⟩ := by
  simp only [Offer.valid, Bool.and_eq_true, decide_eq_true_eq] at v
  obtain ⟨⟨⟨⟨⟨low, _⟩, _⟩, known⟩, _⟩, _⟩ := v
  have k : c ≠ .other := by simpa using List.all_eq_true.mp known _ e
  simp only [s, ite_true] at low
  have p : o.price ≠ 0 := by omega
  simp [quote, k, s, p, e]

/-! ### Cases for the code -/

/-- The answer for a catalog with this one offer: a catalog with a bad offer does not start. -/
def saleCase (o : Offer) (r : Request) : Json :=
  let now : Int := 1800000000
  let out := if o.valid = false then Json.mkObj [("refused", "catalog")] else match quote o r now with
    | .error e => Json.mkObj [("refused", e.code)]
    | .ok q => Json.mkObj [("refused", ""), ("amount", toJson q.amount), ("channel", q.channel.code),
        ("capabilities", q.capabilities), ("stop", toJson q.stop)]
  vector (Json.mkObj [("price", toJson o.price), ("sale", o.sale), ("enterprise", o.enterprise),
      ("on", toJson ((o.channels.filter (·.2)).map (·.1.code))),
      ("off", toJson ((o.channels.filter (!·.2)).map (·.1.code))), ("capabilities", o.capabilities),
      ("known", r.known), ("channel", r.channel.code), ("claim", toJson (r.amount.map (·.1))),
      ("brl", (r.amount.map (·.2)).getD true),
      ("term", (match r.term with | .absent => "" | .monthly => "P1M" | .other => "P1Y" : String)),
      ("feature", r.feature), ("now", toJson now)]) out

def saleCases : Array Json :=
  let o : Offer := ⟨990, [(.card, true), (.pix, true), (.pixAutomatic, false)], true, false, 7⟩
  let r : Request := ⟨true, .card, none, .absent, false⟩
  let offers := [-1, 0, 1, 990, maxAmount, maxAmount + 1].flatMap fun p => [true, false].flatMap fun s =>
    [true, false].flatMap fun e => [0, 1, 16, 17].map fun n =>
      saleCase { o with price := p, sale := s, enterprise := e, capabilities := n } r
  let channels := [[], [(Channel.card, false)], [(.card, true), (.other, true)], [(.pix, true)]].map fun l =>
    saleCase { o with channels := l } r
  let requests := Channel.all.flatMap fun c => [true, false].flatMap fun k => [true, false].flatMap fun f =>
    [Term.absent, .monthly, .other].map fun t => saleCase o ⟨k, c, none, t, f⟩
  let claims := [(990, true), (989, true), (991, true), (0, true), (-990, true), (990, false), (1, false)].flatMap
    fun a => [Channel.card, .pix].map fun c => saleCase o { r with amount := some a, channel := c }
  (offers ++ channels ++ requests ++ claims).toArray

def vectors : List Vectors := [⟨"coins/offer-quote", ["B-BR-PAY-01"], saleCases⟩]

end Abastevo.CoinsQuote
