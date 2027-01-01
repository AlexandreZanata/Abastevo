import Abastevo.Kernel.Contract

/-! Fiscal test subscription: reopening a checkout and the unbroken chain of paid months
(`docs/enterprise/fiscal/stripe-operations.md`; `replayLink` in `adapters/billing/service.go` and
`settlement.Resolve` in `domain/settlement`). Accounts, links and invoices are numbers. -/

namespace Abastevo.Fis1Billing

open Lean

/-! ### Resume a pending checkout (B-BR-FIS-026 and 040) -/

structure Link where
  id : Nat
  url : Nat
  deriving DecidableEq, Repr

/-- The reservation as it was written, with whether its random reference is still whole. -/
structure Pending where
  operation : Nat
  member : Nat
  plan : String
  link : Link
  nonce : Bool := true
  reference : Bool := true
  deriving DecidableEq, Repr

/-- What the evidence says about the company at this moment. -/
structure Status where
  state : String
  plan : String
  sales : Bool := false
  canWrite : Bool := false
  deriving DecidableEq, Repr

inductive Refusal | unavailable | conflict
  deriving DecidableEq, Repr

def Pending.fits (p : Pending) (l : Link) : Bool :=
  p.nonce && p.reference && decide (l.id ≠ 0) && decide (l.url ≠ 0) && decide (l = p.link)

/-- `replayLink`, with the links that the configuration has now for the requested plan. -/
def resume (salesOn : Bool) (links : List Link) (now : Status) (pending : Option Pending) (member operation : Nat)
    (plan : String) : Except Refusal Link :=
  if salesOn = false then .error .unavailable
  else match pending with
    | none => .error .conflict
    | some p =>
      if (now.state ≠ "UNPAID" ∧ now.state ≠ "ENDED") ∨ now.sales = true ∨ now.canWrite = true ∨ now.plan ≠ plan ∨
          p.operation ≠ operation ∨ p.member ≠ member ∨ p.plan ≠ plan then .error .conflict
      else match links.find? p.fits with
        | some l => .ok l
        | none => .error .unavailable

/-- A checkout reopens at its original address or not at all: for the member who started it, with the same operation
and plan, while sales are on, nothing was paid and no new purchase is offered. -/
@[rule "B-BR-FIS-040" "B-BR-FIS-026"]
theorem only_the_original_address_reopens (salesOn : Bool) (links : List Link) (now : Status)
    (pending : Option Pending) (member operation : Nat) (plan : String) (l : Link)
    (h : resume salesOn links now pending member operation plan = .ok l) :
    salesOn = true ∧ l ∈ links ∧ now.sales = false ∧ now.canWrite = false ∧
        (now.state = "UNPAID" ∨ now.state = "ENDED") ∧
      ∃ p, pending = some p ∧ p.link = l ∧ p.member = member ∧ p.operation = operation ∧ p.plan = plan ∧
        p.reference = true := by
  unfold resume at h
  split at h
  · cases h
  · rename_i on
    split at h
    · cases h
    · rename_i p
      split at h
      · cases h
      · rename_i x
        split at h
        · rename_i found
          injection h with h; subst h
          have fits := List.find?_some found
          simp only [Pending.fits, Bool.and_eq_true, decide_eq_true_eq] at fits
          simp only [not_or, Bool.not_eq_true, ne_eq, Classical.not_not, not_and] at x
          refine ⟨by simpa using on, List.mem_of_find?_eq_some found, x.2.1, x.2.2.1, ?_,
            p, rfl, fits.2.symm, x.2.2.2.2.2.1, x.2.2.2.2.1, x.2.2.2.2.2.2, fits.1.1.1.2⟩
          by_cases s : now.state = "UNPAID"
          · exact .inl s
          · exact .inr (x.1 s)
        · cases h

/-- A link that was replaced in the configuration is never answered in the place of the assigned one. -/
@[rule "B-BR-FIS-040" "B-BR-FIS-026"]
theorem a_replaced_link_is_not_offered (salesOn : Bool) (links : List Link) (now : Status) (p : Pending)
    (member operation : Nat) (plan : String) (gone : p.link ∉ links) :
    ∀ l, resume salesOn links now (some p) member operation plan ≠ .ok l := by
  intro l h
  obtain ⟨_, mem, _, _, _, q, e, same, _⟩ := only_the_original_address_reopens _ _ _ _ _ _ _ _ h
  injection e with e; subst e; subst same; exact gone mem

/-! ### The chain of paid months (B-BR-FIS-BILL-003) -/

inductive Adjustment | none | partRefund | openDispute | lostDispute | wonDispute
  deriving DecidableEq, Repr

namespace Adjustment
def code : Adjustment → String
  | none => "" | partRefund => "PART_REFUND" | openDispute => "OPEN" | lostDispute => "LOST" | wonDispute => "WON"
def clear : Adjustment → Bool | none | wonDispute => true | _ => false
end Adjustment

/-- One month of the subscription and which of its signed facts arrived. The gap is the distance, in seconds, from the
end of the month before. -/
structure Month where
  days : Int := 30
  gap : Int := 0
  /-- The snapshot of the subscription that names the invoice of this month. -/
  snapshot : Bool := true
  invoice : Bool := true
  paid : Bool := true
  /-- The payment that settled the invoice, and what happened to it later. -/
  linked : Bool := true
  adjustment : Adjustment := .none
  deriving DecidableEq, Repr

def Month.settled (m : Month) : Bool := m.invoice && m.paid && m.linked && m.adjustment.clear && decide (m.days ≤ 32)

/-- The start of each month, from the start of the first one. -/
def starts (from_ : Int) : List Month → List Int
  | [] => []
  | m :: rest => (from_ + m.gap) :: starts (from_ + m.gap + m.days * 86400) rest

def chained (first : Month) (rest : List Month) : Bool :=
  first.settled && rest.all fun m => m.settled && decide (m.gap = 0)

/-- `settlement.ResolveTerm` for a completed checkout whose latest snapshot names the last month, read `into` seconds
after that month began. The six hours after the end of a paid term have a grace of their own (B-BR-FIS-112, in
`Fis2Checkout`), so this model does not speak about the first six hours of a month nor about the six that follow the
last one. The answer is the paid term, or nothing while the evidence needs a review. -/
def term (first : Month) (rest : List Month) (into : Int) : Option (Int × Int) :=
  let last := rest.getLastD first
  if chained first rest && decide (into < last.days * 86400) then
    let start := (starts 0 (first :: rest)).getLastD 0
    some (start, start + last.days * 86400)
  else none

/-- Access exists only over a chain without a hole: every month has its invoice, that invoice is paid and linked to its
payment, nothing adverse hangs on the payment, and each month starts at the exact second where the one before ended. -/
@[rule "B-BR-FIS-BILL-003"]
theorem access_needs_every_month (first : Month) (rest : List Month) (into : Int) (t : Int × Int)
    (h : term first rest into = some t) :
    (∀ m ∈ first :: rest, m.invoice = true ∧ m.paid = true ∧ m.linked = true ∧ m.adjustment.clear = true) ∧
      (∀ m ∈ rest, m.gap = 0) ∧ into < (rest.getLastD first).days * 86400 := by
  simp only [term] at h
  split at h
  · rename_i ok
    simp only [chained, Bool.and_eq_true, decide_eq_true_eq, List.all_eq_true] at ok
    obtain ⟨⟨a, b⟩, c⟩ := ok
    refine ⟨fun m mem => ?_, fun m mem => (b m mem).2, c⟩
    have : m.settled = true := by
      rcases List.mem_cons.1 mem with e | mem
      · subst e; exact a
      · exact (b m mem).1
    simp only [Month.settled, Bool.and_eq_true] at this
    exact ⟨this.1.1.1.1, this.1.1.1.2, this.1.1.2, this.1.2⟩
  · cases h

/-- One absent invoice, even of an old month, one missing payment, one refund or dispute that is not won, or one gap is
enough to stop access, whatever the later months say. -/
@[rule "B-BR-FIS-BILL-003"]
theorem one_hole_stops_access (first : Month) (before after : List Month) (m : Month) (into : Int)
    (hole : m.invoice = false ∨ m.paid = false ∨ m.linked = false ∨ m.adjustment.clear = false ∨ m.gap ≠ 0) :
    term first (before ++ m :: after) into = none := by
  cases h : term first (before ++ m :: after) into with
  | none => rfl
  | some t =>
    obtain ⟨all, gaps, _⟩ := access_needs_every_month _ _ _ _ h
    have mem : m ∈ before ++ m :: after := by simp
    have := all m (List.mem_cons_of_mem _ mem)
    have := gaps m mem
    rcases hole with e | e | e | e | e <;> simp_all

/-- Nothing else is asked: a chain whose months are all invoiced, paid and linked gives the last month as the paid term.
Which snapshots of the subscription arrived is no condition, and a won dispute does not stop it. -/
@[rule "B-BR-FIS-BILL-003"]
theorem a_whole_chain_gives_access (first : Month) (rest : List Month) (into : Int)
    (all : ∀ m ∈ first :: rest, m.invoice = true ∧ m.paid = true ∧ m.linked = true ∧ m.days ≤ 32 ∧
      (m.adjustment = .none ∨ m.adjustment = .wonDispute))
    (gaps : ∀ m ∈ rest, m.gap = 0) (now : into < (rest.getLastD first).days * 86400) :
    ∃ start, term first rest into = some (start, start + (rest.getLastD first).days * 86400) := by
  have settled : ∀ m ∈ first :: rest, m.settled = true := by
    intro m mem
    obtain ⟨a, b, c, d, e⟩ := all m mem
    rcases e with e | e <;> simp [Month.settled, a, b, c, d, e, Adjustment.clear]
  have chain : chained first rest = true := by
    simp only [chained, Bool.and_eq_true, List.all_eq_true, decide_eq_true_eq]
    exact ⟨settled first (by simp), fun m mem => ⟨settled m (List.mem_cons_of_mem _ mem), gaps m mem⟩⟩
  exact ⟨(starts 0 (first :: rest)).getLastD 0,
    by simp only [term, chain, now, decide_true, Bool.and_true, ite_true]⟩

/-! ### Cases for the code -/

def resumeCases : List Json :=
  let slot : Link := ⟨2, 2⟩
  let links : List Link := [⟨1, 1⟩, slot]
  let p : Pending := { operation := 1, member := 1, plan := "STARTER", link := slot }
  let now : Status := { state := "UNPAID", plan := "STARTER" }
  let one (salesOn : Bool) (links : List Link) (now : Status) (p : Option Pending)
      (member operation : Nat) (plan : String) : Json :=
    let linkJson (l : Link) : Json := toJson [l.id, l.url]
    vector (Json.mkObj [("sales_on", salesOn), ("links", toJson (links.map linkJson)), ("state", now.state),
      ("state_plan", now.plan), ("state_sales", now.sales), ("can_write", now.canWrite),
      ("pending", p.elim Json.null fun p => Json.mkObj [("operation", p.operation), ("member", p.member),
          ("plan", p.plan),
        ("link", linkJson p.link), ("nonce", p.nonce), ("reference", p.reference)]),
      ("member", member), ("operation", operation), ("plan", plan)])
      (match resume salesOn links now p member operation plan with
        | .ok l => Json.mkObj [("refused", ""), ("link", linkJson l)]
        | .error .unavailable => Json.mkObj [("refused", "unavailable"), ("link", Json.null)]
        | .error .conflict => Json.mkObj [("refused", "conflict"), ("link", Json.null)])
  (["UNPAID", "ENDED", "ACTIVE", "GRACE", "REVIEW", "ABANDONED", "DISABLED", ""].flatMap fun state =>
    [one true links { now with state := state } (some p) 1 1 "STARTER",
        one false links { now with state := state } (some p) 1 1 "STARTER"]) ++
  [ one true links now none 1 1 "STARTER", one true links now (some p) 2 1 "STARTER",
      one true links now (some p) 1 2 "STARTER",
    one true links now (some p) 1 1 "BUSINESS", one true links { now with plan := "BUSINESS" } (some p) 1 1 "BUSINESS",
    one true links now (some { p with plan := "BUSINESS" }) 1 1 "STARTER",
        one true links { now with sales := true } (some p) 1 1 "STARTER",
    one true links { now with canWrite := true } (some p) 1 1 "STARTER",
        one true links now (some { p with nonce := false }) 1 1 "STARTER",
    one true links now (some { p with reference := false }) 1 1 "STARTER",
        one true links now (some { p with link := ⟨2, 1⟩ }) 1 1 "STARTER",
    one true links now (some { p with link := ⟨1, 2⟩ }) 1 1 "STARTER",
        one true links now (some { p with link := ⟨3, 3⟩ }) 1 1 "STARTER",
    one true links now (some { p with link := ⟨1, 1⟩ }) 1 1 "STARTER", one true [⟨1, 1⟩] now (some p) 1 1 "STARTER",
    one true [⟨2, 3⟩, ⟨3, 2⟩] now (some p) 1 1 "STARTER", one true [] now (some p) 1 1 "STARTER",
    one true [⟨0, 0⟩] now (some { p with link := ⟨0, 0⟩ }) 1 1 "STARTER" ]

def day : Int := 86400

def termCases : List Json :=
  let case (first : Month) (rest : List Month) (into : Int) : Json :=
    let monthJson (m : Month) : Json := Json.mkObj [("days", m.days), ("gap", m.gap), ("snapshot", m.snapshot),
      ("invoice", m.invoice), ("paid", m.paid), ("linked", m.linked), ("adjustment", m.adjustment.code)]
    vector (Json.mkObj [("months", toJson ((first :: rest).map monthJson)), ("into", into)])
      (toJson ((term first rest into).elim ([] : List Int) fun t => [t.1, t.2]))
  let m : Month := {}
  let edits : List Month :=
    [ m, { m with days := 28 }, { m with days := 32 }, { m with days := 33 }, { m with gap := 1 }, { m with gap := -1 },
      { m with gap := 3 * day }, { m with invoice := false }, { m with invoice := false, linked := false },
          { m with paid := false },
      { m with linked := false }, { m with adjustment := .partRefund }, { m with adjustment := .openDispute },
      { m with adjustment := .lostDispute }, { m with adjustment := .wonDispute } ]
  let hidden : List Month := [{ m with snapshot := false }, { m with snapshot := false, invoice := false },
    { m with snapshot := false, invoice := false, linked := false }, { m with snapshot := false, gap := 1 }]
  (edits.filter (·.gap = 0)).map (fun x => case x [] (10 * day)) ++ edits.map (fun x => case m [x] (10 * day)) ++
  (edits ++ hidden).map (fun x => case m [x, m] (10 * day)) ++ (edits ++
      hidden).map (fun x => case m [m, x, m] (10 * day)) ++
  (edits.filter (·.gap = 0) ++ hidden.filter (·.gap = 0)).map (fun x => case x [m, m] (10 * day)) ++
  [ case m [] (6 * 3600), case m [] (30 * day - 1), case m [] (30 * day + 6 * 3600), case m [] (31 * day),
      case m [m] (30 * day - 1), case m [m] (30 * day + 6 * 3600),
    case { m with days := 31 } [{ m with days := 28 }, { m with days := 31 }] (30 * day),
    case { m with days := 31 } [{ m with days := 28 }] (28 * day + 6 * 3600), case m [{ m with snapshot := false },
        { m with snapshot := false }, m] (10 * day) ]

def vectors : List Vectors :=
  [ ⟨"fis1/billing-resume", ["B-BR-FIS-026", "B-BR-FIS-040"], resumeCases.toArray⟩,
    ⟨"fis1/billing-chain", ["B-BR-FIS-BILL-003"], termCases.toArray⟩ ]

end Abastevo.Fis1Billing
