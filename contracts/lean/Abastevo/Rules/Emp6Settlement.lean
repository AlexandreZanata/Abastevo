import Abastevo.Kernel.Contract

/-! When a payment that the provider confirmed counts for the subscription of a company
(`docs/enterprise/contract.md`, B-BR-EMP-604, 617 and 618). -/

namespace Abastevo.Emp6Settlement

open Lean

inductive Channel | card | pixManual | pixAutomatic
  deriving DecidableEq, Repr

namespace Channel
def all : List Channel := [.card, .pixManual, .pixAutomatic]
def code : Channel → String
  | card => "stripe_card" | pixManual => "asaas_pix_manual" | pixAutomatic => "asaas_pix_automatic"
/-- The provider is Asaas; the other one is Stripe. -/
def pix : Channel → Bool | card => false | _ => true
end Channel

/-! Identifiers are numbers and zero is an empty one. Times are seconds and zero is the absence of an instant. -/

structure Term where
  start : Nat
  stop : Nat
  deriving DecidableEq, Repr

/-- What the reviewer approved. -/
structure Offer where
  approved : Bool := true
  channel : Channel
  environment : Nat := 1
  merchant : Nat := 1
  offer : Nat := 1
  price : Int := 1723
  deriving DecidableEq, Repr

/-- The text that Asaas keeps with a charge: the company and the checkout, or company zero for any other text. -/
abbrev Reference := Option (Nat × Nat)

structure Binding where
  org : Nat := 1
  subscription : Nat := 1
  offer : Offer
  customer : Nat := 1
  contract : Nat := 1
  reference : Reference := none
  term : Term := ⟨100, 200⟩
  deriving DecidableEq, Repr

structure Notice where
  pix : Bool
  environment : Nat := 1
  merchant : Nat := 1
  event : Nat := 1
  resource : Nat := 1
  deriving DecidableEq, Repr

/-- What the server read from the provider about the charge. -/
structure Fact where
  notice : Notice
  org : Nat := 1
  subscription : Nat := 1
  customer : Nat := 1
  contract : Nat := 1
  offer : Nat := 1
  reference : Reference := none
  paidOn : Nat := 0
  channel : Channel
  resource : Nat := 1
  charge : Nat := 1
  settled : Bool := true
  at_ : Nat := 120
  gross : Int := 1723
  brl : Bool := true
  term : Term := ⟨100, 200⟩
  deriving DecidableEq, Repr

def largest : Int := 100000000000

/-- `BillingOffer.Validate`, after the approval. -/
def Offer.complete (o : Offer) : Bool :=
  decide (1 ≤ o.price) && decide (o.price ≤ largest) && o.merchant ≠ 0 && o.offer ≠ 0

/-- `BillingBinding.MatchFact`, after the offer: every name on the charge is the one that was reviewed. -/
def exact (b : Binding) (n : Notice) (f : Fact) : Bool :=
  n.merchant ≠ 0 && n.event ≠ 0 && n.resource ≠ 0 && f.notice == n && n.pix == b.offer.channel.pix &&
  n.environment == b.offer.environment && n.merchant == b.offer.merchant && f.org == b.org &&
  f.subscription == b.subscription && f.channel == b.offer.channel && f.offer == b.offer.offer &&
  b.customer ≠ 0 && f.customer == b.customer && b.contract ≠ 0 && f.contract == b.contract &&
  f.resource == n.resource && f.charge ≠ 0 &&
  if n.pix then
    (match f.reference with | some (org, _) => org ≠ 0 && org == b.org | none => false) &&
      f.reference == b.reference && f.paidOn ≠ 0 && decide (f.paidOn ≤ f.at_)
  else b.reference == none && f.reference == none && f.paidOn == 0

inductive Refusal | unapproved | binding | unsettled | amount | future (from_ : Nat) | afterTerm
  deriving DecidableEq, Repr

/-- `BillingBinding.SettlementEvent`: the instant from which the payment counts. -/
def settle (b : Binding) (n : Notice) (f : Fact) (now : Nat) : Except Refusal Nat :=
  if b.offer.approved = false then .error .unapproved
  else if b.offer.complete = false then .error .binding
  else if exact b n f = false then .error .binding
  else if f.settled = false then .error .unsettled
  else if f.gross ≠ b.offer.price ∨ f.brl = false then .error .amount
  else if f.term ≠ b.term ∨ f.at_ = 0 ∨ now < f.at_ ∨ f.term.start = 0 ∨ f.term.stop ≤ f.term.start then .error .binding
  else if f.at_ < f.term.start ∧ now < f.term.start then .error (.future f.term.start)
  else if f.term.stop ≤ max f.at_ f.term.start then .error .afterTerm
  else .ok (max f.at_ f.term.start)

/-- What holds when a payment reaches the question of its term. -/
def Good (b : Binding) (n : Notice) (f : Fact) (now : Nat) : Prop :=
  b.offer.approved = true ∧ b.offer.complete = true ∧ exact b n f = true ∧ f.settled = true ∧
    (f.gross = b.offer.price ∧ f.brl = true) ∧ f.term = b.term ∧ f.at_ ≠ 0 ∧ f.at_ ≤ now ∧ f.term.start ≠ 0 ∧
    f.term.start < f.term.stop

theorem settle_good {b : Binding} {n : Notice} {f : Fact} {now : Nat} (g : Good b n f now) :
    settle b n f now = if f.at_ < f.term.start ∧ now < f.term.start then .error (.future f.term.start)
      else if f.term.stop ≤ max f.at_ f.term.start then .error .afterTerm else .ok (max f.at_ f.term.start) := by
  obtain ⟨a, c, e, s, ⟨p, r⟩, t, i, l, z, o⟩ := g
  have q : ¬(f.term ≠ b.term ∨ f.at_ = 0 ∨ now < f.at_ ∨ f.term.start = 0 ∨ f.term.stop ≤ f.term.start) := by
    simp only [t, ne_eq, not_true_eq_false, false_or]; rw [t] at z o; omega
  simp only [settle, a, c, e, s, p, r, q, Bool.true_eq_false, ne_eq, not_true_eq_false, or_self, ite_false]

theorem settle_reached {b : Binding} {n : Notice} {f : Fact} {now : Nat}
    (h : (∃ e, settle b n f now = .ok e) ∨ ∃ w, settle b n f now = .error (.future w)) : Good b n f now := by
  simp only [settle] at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · split at h
      · simp at h
      · split at h
        · simp at h
        · split at h
          · simp at h
          · split at h
            · simp at h
            · rename_i a c e s p t
              simp only [not_or, Decidable.not_not, Bool.not_eq_false] at a c e s p t
              exact ⟨a, c, e, s, p, t.1, t.2.1, by omega, t.2.2.2.1, by omega⟩

theorem exact_names {b : Binding} {n : Notice} {f : Fact} (h : exact b n f = true) :
    f.org = b.org ∧ f.subscription = b.subscription ∧ f.customer = b.customer ∧ f.contract = b.contract ∧
      f.offer = b.offer.offer ∧ f.channel = b.offer.channel ∧ n.merchant = b.offer.merchant ∧
      n.environment = b.offer.environment ∧ n.pix = b.offer.channel.pix ∧ f.notice = n := by
  simp only [exact, Bool.and_eq_true, beq_iff_eq] at h
  simp only [h, and_self]

/-- A payment counts only for the company, the customer, the contract and the offer that were reviewed, in the same
environment and account of the provider, when it is settled and has exactly the approved amount and term. -/
@[rule "B-BR-EMP-604"]
theorem only_the_reviewed_payment_counts {b : Binding} {n : Notice} {f : Fact} {now e : Nat}
    (h : settle b n f now = .ok e) : b.offer.approved = true ∧ f.org = b.org ∧ f.subscription = b.subscription ∧
      f.customer = b.customer ∧ f.contract = b.contract ∧ f.offer = b.offer.offer ∧
      n.merchant = b.offer.merchant ∧ n.environment = b.offer.environment ∧ f.settled = true ∧
      f.gross = b.offer.price ∧ f.brl = true ∧ f.term = b.term := by
  obtain ⟨a, _, x, s, ⟨p, r⟩, t, _⟩ := settle_reached (.inl ⟨e, h⟩)
  obtain ⟨o, u, c, k, i, _, m, v, _⟩ := exact_names x
  exact ⟨a, o, u, c, k, i, m, v, s, p, r, t⟩

/-- One payment never pays for two companies or for two subscriptions, whatever was bound. -/
@[rule "B-BR-EMP-604"]
theorem a_payment_never_serves_two_companies {b c : Binding} {n m : Notice} {f : Fact} {now later e g : Nat}
    (h : settle b n f now = .ok e) (k : settle c m f later = .ok g) :
    b.org = c.org ∧ b.subscription = c.subscription := by
  have x := only_the_reviewed_payment_counts h
  have y := only_the_reviewed_payment_counts k
  exact ⟨x.2.1.symm.trans y.2.1, x.2.2.1.symm.trans y.2.2.1⟩

/-- A payment counts from an instant inside its own term that has already come: no future term gives access today. -/
@[rule "B-BR-EMP-604" "B-BR-EMP-617"]
theorem nothing_counts_before_its_term {b : Binding} {n : Notice} {f : Fact} {now e : Nat}
    (h : settle b n f now = .ok e) : b.term.start ≤ e ∧ e < b.term.stop ∧ e ≤ now := by
  have g := settle_reached (.inl ⟨e, h⟩)
  rw [settle_good g] at h
  obtain ⟨_, _, _, _, _, t, _, l, _, o⟩ := g
  rw [← t]
  split at h
  · cases h
  · split at h
    · cases h
    · simp only [Except.ok.injEq] at h; omega

/-- A payment that came early waits exactly until its term starts: the server is told that instant, no attempt before
it counts, and the first one from it does. -/
@[rule "B-BR-EMP-617"]
theorem an_early_payment_counts_from_the_start_of_its_term {b : Binding} {n : Notice} {f : Fact} {now wake : Nat}
    (h : settle b n f now = .error (.future wake)) : wake = b.term.start ∧ now < wake ∧
      (∀ again, f.at_ ≤ again → again < wake → settle b n f again = .error (.future wake)) ∧
      ∀ again, wake ≤ again → settle b n f again = .ok wake := by
  have g := settle_reached (.inr ⟨wake, h⟩)
  have same := h
  rw [settle_good g] at same
  obtain ⟨a, c, x, s, p, t, i, l, z, o⟩ := g
  have early : f.at_ < f.term.start ∧ now < f.term.start ∧ wake = f.term.start := by
    split at same
    · rename_i k; cases same; exact ⟨k.1, k.2, rfl⟩
    · split at same <;> cases same
  obtain ⟨before, soon, rfl⟩ := early
  refine ⟨by rw [t], soon, fun again from_ to => ?_, fun again from_ => ?_⟩
  · rw [settle_good ⟨a, c, x, s, p, t, i, from_, z, o⟩]; simp [before, to]
  · have : ¬(f.at_ < f.term.start ∧ again < f.term.start) := by omega
    have top : max f.at_ f.term.start = f.term.start := by omega
    have inside : ¬f.term.stop ≤ f.term.start := by omega
    rw [settle_good ⟨a, c, x, s, p, t, i, by omega, z, o⟩]
    simp only [this, top, inside, ite_false]

/-- A Pix payment carries the text of the approved charge of this same company and the day on which it was paid, and
the server saw it after that day. -/
@[rule "B-BR-EMP-618"]
theorem a_pix_payment_names_its_company_and_charge {b : Binding} {n : Notice} {f : Fact} {now e : Nat}
    (h : settle b n f now = .ok e) (pix : b.offer.channel.pix = true) :
    f.reference = b.reference ∧ (∃ checkout, f.reference = some (b.org, checkout)) ∧ f.paidOn ≠ 0 ∧
      f.paidOn ≤ f.at_ := by
  have x := (settle_reached (.inl ⟨e, h⟩)).2.2.1
  have p : n.pix = true := (exact_names x).2.2.2.2.2.2.2.2.1.trans pix
  simp only [exact, p, ite_true, Bool.and_eq_true, beq_iff_eq, decide_eq_true_eq] at x
  obtain ⟨-, ⟨⟨company, same⟩, paid⟩, seen⟩ := x
  cases r : f.reference with
  | none => simp [r] at company
  | some pair =>
    obtain ⟨org, checkout⟩ := pair
    simp only [r, Bool.and_eq_true, beq_iff_eq] at company
    exact ⟨r ▸ same, ⟨checkout, by rw [company.2]⟩, paid, seen⟩

/-- A Pix purchase of a person, whose text names no company, never starts a plan of a company. -/
@[rule "B-BR-EMP-618"]
theorem a_personal_pix_never_pays_a_company {b : Binding} {n : Notice} {f : Fact} {now e : Nat}
    (pix : b.offer.channel.pix = true) (personal : f.reference = none ∨ ∃ order, f.reference = some (0, order))
    (company : b.org ≠ 0) : settle b n f now ≠ .ok e := by
  intro h
  obtain ⟨_, ⟨checkout, r⟩, _⟩ := a_pix_payment_names_its_company_and_charge h pix
  rcases personal with p | ⟨order, p⟩ <;> rw [p] at r <;> simp at r
  exact company r.1.symm

/-! ### Cases for the code -/

def refJson : Reference → Json | none => Json.null | some (org, checkout) => Json.arr #[org, checkout]

def noticeJson (n : Notice) : Json := Json.mkObj [("pix", n.pix), ("environment", n.environment),
  ("merchant", n.merchant), ("event", n.event), ("resource", n.resource)]

def bindingJson (b : Binding) : Json := Json.mkObj
  [("approved", b.offer.approved), ("channel", b.offer.channel.code), ("environment", b.offer.environment),
   ("merchant", b.offer.merchant), ("offer", b.offer.offer), ("price", b.offer.price), ("org", b.org),
   ("subscription", b.subscription), ("customer", b.customer), ("contract", b.contract),
   ("reference", refJson b.reference), ("start", b.term.start), ("stop", b.term.stop)]

def factJson (f : Fact) : Json := Json.mkObj
  [("notice", noticeJson f.notice), ("org", f.org), ("subscription", f.subscription), ("customer", f.customer),
   ("contract", f.contract), ("offer", f.offer), ("reference", refJson f.reference), ("paid_on", f.paidOn),
   ("channel", f.channel.code), ("resource", f.resource), ("charge", f.charge), ("settled", f.settled),
   ("at", f.at_), ("gross", f.gross), ("brl", f.brl), ("start", f.term.start), ("stop", f.term.stop)]

def answer : Except Refusal Nat → Json
  | .ok e => Json.mkObj [("error", ""), ("at", e)]
  | .error .unapproved => Json.mkObj [("error", "UNAPPROVED"), ("at", 0)]
  | .error .binding => Json.mkObj [("error", "BINDING"), ("at", 0)]
  | .error .unsettled => Json.mkObj [("error", "UNSETTLED"), ("at", 0)]
  | .error .amount => Json.mkObj [("error", "AMOUNT"), ("at", 0)]
  | .error (.future w) => Json.mkObj [("error", "FUTURE"), ("at", w)]
  | .error .afterTerm => Json.mkObj [("error", "AFTER_TERM"), ("at", 0)]

def cases : Array Json :=
  let one (b : Binding) (n : Notice) (f : Fact) (now : Nat) :=
    vector (Json.mkObj [("binding", bindingJson b), ("notice", noticeJson n), ("fact", factJson f), ("now", now)])
      (answer (settle b n f now))
  (Channel.all.flatMap fun channel =>
    let ref : Reference := if channel.pix then some (1, 7) else none
    let b : Binding := { offer := { channel }, reference := ref }
    let n : Notice := { pix := channel.pix }
    let f : Fact := { notice := n, channel, reference := ref, paidOn := if channel.pix then 90 else 0 }
    let times := [(99, 99), (99, 100), (99, 150), (100, 99), (100, 100), (120, 119), (120, 120), (120, 300), (199, 199),
      (200, 200), (201, 201), (90, 95), (0, 100)].map fun (seen, now) => one b n { f with at_ := seen } now
    let odd := [
      one { b with offer := { b.offer with approved := false } } n f 120,
      one { b with offer := { b.offer with price := 0 } } n { f with gross := 0 } 120,
      one { b with offer := { b.offer with price := largest } } n { f with gross := largest } 120,
      one { b with offer := { b.offer with price := largest + 1 } } n { f with gross := largest + 1 } 120,
      one { b with offer := { b.offer with merchant := 0 } } { n with merchant := 0 }
        { f with notice := { n with merchant := 0 } } 120,
      one { b with offer := { b.offer with merchant := 2 } } n f 120,
      one { b with offer := { b.offer with offer := 0 } } n { f with offer := 0 } 120,
      one { b with offer := { b.offer with environment := 2 } } n f 120,
      one { b with org := 2 } n f 120, one b n { f with org := 2 } 120,
      one { b with org := 2 } n { f with org := 2 } 120,
      one b n { f with subscription := 2 } 120, one b n { f with customer := 2 } 120,
      one { b with customer := 0 } n { f with customer := 0 } 120, one b n { f with contract := 2 } 120,
      one { b with contract := 0 } n { f with contract := 0 } 120, one b n { f with offer := 2 } 120,
      one b n { f with resource := 2 } 120, one b n { f with charge := 0 } 120,
      one b { n with event := 2 } f 120, one b { n with event := 0 } { f with notice := { n with event := 0 } } 120,
      one b { n with environment := 2 } { f with notice := { n with environment := 2 } } 120,
      one b { n with pix := !n.pix } { f with notice := { n with pix := !n.pix } } 120,
      one b n { f with settled := false } 120, one b n { f with gross := 1722 } 120,
      one b n { f with gross := 1724 } 120,
      one b n { f with brl := false } 120, one b n { f with settled := false, gross := 1722 } 120,
      one b n { f with term := ⟨100, 201⟩ } 120, one b n { f with term := ⟨101, 200⟩ } 120,
      one { b with term := ⟨200, 200⟩ } n { f with term := ⟨200, 200⟩ } 220,
      one { b with term := ⟨0, 200⟩ } n { f with term := ⟨0, 200⟩ } 120,
      one b n { f with paidOn := 0 } 120, one b n { f with paidOn := 120 } 120, one b n { f with paidOn := 121 } 121,
      one b n { f with reference := none } 120, one b n { f with reference := some (0, 7) } 120,
      one b n { f with reference := some (1, 8) } 120, one b n { f with reference := some (2, 7) } 120,
      one { b with reference := some (2, 7) } n { f with reference := some (2, 7) } 120,
      one { b with reference := some (0, 7) } n { f with reference := some (0, 7) } 120,
      one { b with reference := none } n { f with reference := none } 120]
    let channels := Channel.all.map fun other => one b n { f with channel := other } 120
    times ++ odd ++ channels).toArray

def vectors : List Vectors :=
  [ ⟨"emp6/settlement", ["B-BR-EMP-604", "B-BR-EMP-617", "B-BR-EMP-618"], cases⟩ ]

end Abastevo.Emp6Settlement
