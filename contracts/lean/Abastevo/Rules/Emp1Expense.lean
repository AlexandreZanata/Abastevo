import Abastevo.Rules.Money
import Abastevo.Rules.MoneyDay

/-! One company cost: its origin, its amounts, its category, its day and the totals of a period
(`docs/enterprise/contract.md`, B-BR-EMP-180 to 184). -/

namespace Abastevo.Emp1Expense

open Lean
open Money (parse maxTotal)
open MoneyDay (Zone attributed)

/-! ### Origin (B-BR-EMP-180) -/

inductive Kind | fueling | workOrder | direct
  deriving DecidableEq, Repr

def Kind.code : Kind → String | fueling => "FUELING" | workOrder => "WORK_ORDER" | direct => "DIRECT"

/-- What settles, proves or moves a cost, and so is never a cost of its own. -/
def settlements : List String :=
  ["PAYMENT", "REIMBURSEMENT", "CARD_STATEMENT", "ADVANCE", "PAYABLE", "DOCUMENT", "STOCK_PURCHASE", "STOCK_TRANSFER"]

inductive Error | invalid | scope | notCostOrigin | companyExceedsPaid | duplicate | outOfPeriod
  deriving DecidableEq, Repr

def Error.code : Error → String
  | invalid => "INVALID" | scope => "SCOPE" | notCostOrigin => "NOT_COST_ORIGIN"
  | companyExceedsPaid => "COMPANY_EXCEEDS_PAID" | duplicate => "DUPLICATE_COST" | outOfPeriod => "OUT_OF_PERIOD"

/-- `ParseOriginKind`. -/
def readKind (raw : String) : Except Error Kind :=
  if raw = "FUELING" then .ok .fueling else if raw = "WORK_ORDER" then .ok .workOrder
  else if raw = "DIRECT" then .ok .direct
  else .error (if settlements.contains raw then .notCostOrigin else .invalid)

/-- An identifier of an organization. -/
structure Ref where
  org : Nat
  id : Nat
  deriving DecidableEq, Repr

/-- `NewOrigin`: the kind and the source, in the organization of the request. -/
def origin (org : Nat) (raw : String) (source : Option Ref) : Except Error (Kind × Option Nat) :=
  match readKind raw with
  | .error e => .error e
  | .ok .direct => if source.isSome then .error .invalid else .ok (.direct, none)
  | .ok k => match source with
    | none => .error .invalid
    | some s => if s.org = org then .ok (k, some s.id) else .error .scope

/-- The identity of one economic cost: a direct cost is its own source. -/
def key (id : Nat) (o : Kind × Option Nat) : Kind × Nat := (o.1, o.2.getD id)

theorem readKind_ok {raw : String} {k : Kind} (h : readKind raw = .ok k) : raw = k.code := by
  unfold readKind at h
  repeat (split at h; · rename_i e; cases h; exact e)
  simp at h

/-- A payment, a reimbursement, a card statement or a stock movement is never the origin of a cost, whatever source it
brings. -/
@[rule "B-BR-EMP-180"]
theorem a_settlement_is_never_a_cost (org : Nat) (raw : String) (source : Option Ref) (h : raw ∈ settlements) :
    origin org raw source = .error .notCostOrigin := by
  simp only [settlements, List.mem_cons, List.not_mem_nil, or_false] at h
  rcases h with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> rfl

/-- An accepted origin says exactly where the cost comes from: a fueling or a work order of the same organization, or
nothing for a direct cost. -/
@[rule "B-BR-EMP-180"]
theorem an_origin_is_of_the_same_organization (org : Nat) (raw : String) (source : Option Ref) (o : Kind × Option Nat)
    (h : origin org raw source = .ok o) :
    raw = o.1.code ∧ (o.1 = .direct ↔ source = none) ∧ ∀ s, source = some s → s.org = org ∧ o.2 = some s.id := by
  unfold origin at h
  split at h
  · simp at h
  · rename_i read
    split at h
    · simp at h
    · rename_i no
      cases h
      have : source = none := by simpa using no
      subst this
      exact ⟨readKind_ok read, by simp, by simp⟩
  · rename_i k other read
    split at h
    · simp at h
    · rename_i s
      split at h
      · rename_i mine
        cases h
        exact ⟨readKind_ok read, by simpa using other, by simpa using mine⟩
      · simp at h

/-- Two accepted costs have the same identity exactly when they are of the same kind and of the same source, whatever
their expense numbers are; for a direct cost its own number is the source. A fueling and a work order with the same
number stay two costs. -/
@[rule "B-BR-EMP-180"]
theorem one_source_has_one_cost_identity (org a b : Nat) (raw raw' : String) (s s' : Option Ref)
    (o o' : Kind × Option Nat) (h : origin org raw s = .ok o) (h' : origin org raw' s' = .ok o') :
    key a o = key b o' ↔ raw = raw' ∧ s.map (·.id) = s'.map (·.id) ∧ (s = none → a = b) := by
  have same : ∀ {raw : String} {s : Option Ref} {o : Kind × Option Nat}, origin org raw s = .ok o →
      raw = o.1.code ∧ (o.1 = .direct ↔ s = none) ∧ o.2 = s.map (·.id) := by
    intro raw s o h
    have m := an_origin_is_of_the_same_organization org raw s o h
    refine ⟨m.1, m.2.1, ?_⟩
    cases s with
    | some s => exact (m.2.2 s rfl).2
    | none =>
      unfold origin at h
      split at h
      · simp at h
      · cases h; rfl
      · simp at h
  have x := same h
  have y := same h'
  have codes : ∀ k k' : Kind, k.code = k'.code ↔ k = k' := by
    intro k k'; cases k <;> cases k' <;> decide
  rw [x.1, y.1, codes]
  simp only [key, Prod.mk.injEq, x.2.2, y.2.2]
  refine and_congr_right fun k => ?_
  have none_ : s = none ↔ s' = none := by rw [← x.2.1, ← y.2.1, k]
  cases s <;> cases s' <;> simp at none_ ⊢

/-! ### Amounts (B-BR-EMP-181) -/

/-- `NewAmounts`: what was paid and what the company bears, in centavos. -/
def amounts (paid company : Option (List Char)) : Except Error (Nat × Nat) :=
  match paid, company with
  | some p, some c => match parse 0 maxTotal p, parse 0 maxTotal c with
    | some p, some c => if p < c then .error .companyExceedsPaid else .ok (p, c)
    | _, _ => .error .invalid
  | _, _ => .error .invalid

theorem amounts_ok {paid company : Option (List Char)} {a : Nat × Nat} (h : amounts paid company = .ok a) :
    ∃ p c, paid = some p ∧ company = some c ∧ parse 0 maxTotal p = some a.1 ∧ parse 0 maxTotal c = some a.2
      ∧ a.2 ≤ a.1 := by
  unfold amounts at h
  split at h
  · rename_i p c
    split at h
    · rename_i hp hc
      split at h
      · simp at h
      · cases h; exact ⟨p, c, rfl, rfl, hp, hc, by omega⟩
    · simp at h
  · simp at h

/-- The company never bears more than was paid, and no amount passes the ceiling of one record. -/
@[rule "B-BR-EMP-181"]
theorem the_company_never_bears_more_than_was_paid (paid company : Option (List Char)) (a : Nat × Nat)
    (h : amounts paid company = .ok a) : a.2 ≤ a.1 ∧ a.1 ≤ maxTotal := by
  obtain ⟨p, c, _, _, hp, _, le⟩ := amounts_ok h
  exact ⟨le, (Money.an_accepted_value_is_inside_its_bounds _ _ _ _ hp).2⟩

/-- Both amounts must be there, and the stored numbers are the ones that were written: two texts with the same numbers
are the same texts, so nothing was rounded, cut or taken from the other amount. -/
@[rule "B-BR-EMP-181"]
theorem the_stored_amounts_are_the_written_ones (paid company paid' company' : Option (List Char)) (a : Nat × Nat)
    (h : amounts paid company = .ok a) (h' : amounts paid' company' = .ok a) :
    paid.isSome = true ∧ company.isSome = true ∧ paid = paid' ∧ company = company' := by
  obtain ⟨p, c, rfl, rfl, hp, hc, _⟩ := amounts_ok h
  obtain ⟨p', c', rfl, rfl, hp', hc', _⟩ := amounts_ok h'
  exact ⟨rfl, rfl, congrArg some (Money.one_value_has_one_spelling _ _ _ _ _ hp hp'),
    congrArg some (Money.one_value_has_one_spelling _ _ _ _ _ hc hc')⟩

/-! ### Category (B-BR-EMP-182) -/

def capital (c : Char) : Bool := decide (65 ≤ c.toNat) && decide (c.toNat ≤ 90)

/-- `ParseCategory`. -/
def category : List Char → Bool
  | [] => false
  | c :: rest => capital c && decide (rest.length ≤ 63) && rest.all fun d => capital d || d.isDigit || d == '_'

theorem capital_is_upper (c : Char) (h : capital c = true) : c.toLower.toUpper = c ∧ c.toUpper = c := by
  simp only [capital, Bool.and_eq_true, decide_eq_true_eq] at h
  have all : ∀ n : Fin 26, (Char.ofNat (65 + n.val)).toLower.toUpper = Char.ofNat (65 + n.val)
      ∧ (Char.ofNat (65 + n.val)).toUpper = Char.ofNat (65 + n.val) := by decide
  have r := all ⟨c.toNat - 65, by omega⟩
  have : Char.ofNat (65 + (c.toNat - 65)) = c := by
    rw [show 65 + (c.toNat - 65) = c.toNat by omega]; exact Char.ofNat_toNat c
  simpa only [this] using r

theorem other_is_upper (c : Char) (h : (c.isDigit || c == '_') = true) : c.toUpper = c := by
  simp only [Bool.or_eq_true, beq_iff_eq] at h
  rcases h with h | rfl
  · simp only [Char.isDigit, Bool.and_eq_true, decide_eq_true_eq, ge_iff_le, UInt32.le_iff_toNat_le] at h
    have low : 48 ≤ c.toNat := h.1
    have high : c.toNat ≤ 57 := h.2
    have all : ∀ n : Fin 10, (Char.ofNat (48 + n.val)).toUpper = Char.ofNat (48 + n.val) := by decide
    have r := all ⟨c.toNat - 48, by omega⟩
    have : Char.ofNat (48 + (c.toNat - 48)) = c := by
      rw [show 48 + (c.toNat - 48) = c.toNat by omega]; exact Char.ofNat_toNat c
    simpa only [this] using r
  · decide

/-- Two different accepted codes are never the same word in other letters: no code has to be folded or repaired. -/
@[rule "B-BR-EMP-182"]
theorem two_codes_never_differ_only_in_their_letters (a b : List Char) (ha : category a = true) (hb : category b = true)
    (same : a.map Char.toUpper = b.map Char.toUpper) : a = b := by
  have fixed : ∀ t : List Char, category t = true → t.map Char.toUpper = t := by
    intro t h
    cases t with
    | nil => rfl
    | cons c rest =>
      simp only [category, Bool.and_eq_true, List.all_eq_true] at h
      have one : ∀ d ∈ c :: rest, d.toUpper = d := by
        intro d mem
        rcases List.mem_cons.mp mem with rfl | mem
        · exact (capital_is_upper _ h.1.1).2
        · have := h.2 d mem
          simp only [Bool.or_assoc] at this
          rcases Bool.or_eq_true_iff.mp this with u | o
          · exact (capital_is_upper d u).2
          · exact other_is_upper d o
      calc (c :: rest).map Char.toUpper = (c :: rest).map id := List.map_congr_left (by simpa using one)
        _ = c :: rest := by simp
  rw [← fixed a ha, ← fixed b hb, same]

/-! ### The day (B-BR-EMP-183) -/

/-- When the person says that the cost happened, and the zone that the phone was in. -/
structure Competence where
  at_ : Int
  entry : Zone

/-- `Expense.Reporting`. The zone of the phone is kept, and it decides nothing. -/
def reportingDay (organization : Zone) (unit : Option Zone) (c : Competence) : Int :=
  (attributed organization unit c.at_).day

/-- A cost is in one day only: the one that holds its instant between two midnights of the unit, or of the organization
when it has no unit. -/
@[rule "B-BR-EMP-183"]
theorem a_cost_is_in_the_day_of_its_competence (organization : Zone) (unit : Option Zone) (c : Competence) (day : Int) :
    reportingDay organization unit c = day ↔
      (unit.getD organization).start day ≤ c.at_ ∧ c.at_ < (unit.getD organization).start (day + 1) :=
  MoneyDay.a_record_is_in_the_local_day_that_holds_its_instant organization unit c.at_ day

/-! ### Totals (B-BR-EMP-184) -/

inductive State | draft | submitted | inReview | approved | returned | rejected | cancelled | voided | unknown
  deriving DecidableEq, Repr

namespace State
def all : List State :=
  [.draft, .submitted, .inReview, .approved, .returned, .rejected, .cancelled, .voided, .unknown]
def code : State → String
  | draft => "DRAFT" | submitted => "SUBMITTED" | inReview => "IN_REVIEW" | approved => "APPROVED"
  | returned => "RETURNED" | rejected => "REJECTED" | cancelled => "CANCELLED" | voided => "VOIDED"
  | unknown => "PAID"
def pending : State → Bool | submitted | inReview => true | _ => false
end State

structure Entry where
  id : Nat
  org : Nat := 1
  kind : Kind := .fueling
  source : Nat
  day : Nat
  company : Nat
  state : State := .approved
  deriving Repr

def Entry.key (e : Entry) : Kind × Nat := (e.kind, if e.kind = .direct then e.id else e.source)

structure Totals where
  approved : Nat := 0
  pending : Nat := 0
  approvedCount : Nat := 0
  pendingCount : Nat := 0
  excludedCount : Nat := 0
  deriving DecidableEq, Repr

def Totals.add (t : Totals) (e : Entry) : Totals :=
  if e.state = .approved then { t with approved := t.approved + e.company, approvedCount := t.approvedCount + 1 }
  else if e.state.pending then { t with pending := t.pending + e.company, pendingCount := t.pendingCount + 1 }
  else { t with excludedCount := t.excludedCount + 1 }

/-- One period, from its first day to the one after its last. -/
structure Scope where
  org : Nat := 1
  start : Nat
  stop : Nat
  deriving Repr

def Scope.holds (s : Scope) (day : Nat) : Bool := decide (s.start ≤ day) && decide (day < s.stop)

def walk (s : Scope) (seen : List Entry) (t : Totals) : List Entry → Except Error Totals
  | [] => .ok t
  | e :: rest =>
    if e.state = .unknown then .error .invalid
    else if e.org ≠ s.org then .error .scope
    else if !s.holds e.day then .error .outOfPeriod
    else if seen.any fun x => x.id == e.id || x.key == e.key then .error .duplicate
    else walk s (e :: seen) (t.add e) rest

/-- `NewReportingPeriod` and `Totals`. -/
def totals (s : Scope) (entries : List Entry) : Except Error Totals :=
  if s.stop ≤ s.start then .error .invalid else walk s [] {} entries

def Totals.figure (t : Totals) (withPending : Bool) : Nat := if withPending then t.approved + t.pending else t.approved

def Apart (a b : Entry) : Prop := a.id ≠ b.id ∧ a.key ≠ b.key

def amountOf (p : State → Bool) (entries : List Entry) : Nat :=
  ((entries.filter fun e => p e.state).map (·.company)).sum

theorem walk_ok (s : Scope) (entries seen : List Entry) (t t' : Totals) (h : walk s seen t entries = .ok t') :
    (∀ e ∈ entries, e.org = s.org ∧ s.holds e.day = true ∧ ∀ x ∈ seen, Apart x e) ∧ entries.Pairwise Apart
      ∧ t'.approved = t.approved + amountOf (· == .approved) entries
      ∧ t'.pending = t.pending + amountOf State.pending entries
      ∧ t'.approvedCount + t'.pendingCount + t'.excludedCount
          = t.approvedCount + t.pendingCount + t.excludedCount + entries.length := by
  induction entries generalizing seen t with
  | nil => simp only [walk, Except.ok.injEq] at h; subst h; simp [amountOf]
  | cons e rest ih =>
    simp only [walk] at h
    iterate 4 (split at h; · simp at h)
    rename_i _ org day fresh
    have r := ih _ _ h
    have org : e.org = s.org := by simpa using org
    have day : s.holds e.day = true := by simpa using day
    have apart : ∀ x ∈ seen, Apart x e := by
      intro x mem
      simp only [List.any_eq_true, Bool.or_eq_true, beq_iff_eq, not_exists, not_and, not_or] at fresh
      exact fresh x mem
    refine ⟨?_, ?_, ?_, ?_, ?_⟩
    · intro x mem
      rcases List.mem_cons.mp mem with rfl | mem
      · exact ⟨org, day, apart⟩
      · have q := r.1 x mem
        exact ⟨q.1, q.2.1, fun y my => q.2.2 y (List.mem_cons_of_mem _ my)⟩
    · exact List.pairwise_cons.mpr ⟨fun x mem => (r.1 x mem).2.2 e List.mem_cons_self, r.2.1⟩
    · rw [r.2.2.1]
      cases k : e.state <;> simp [Totals.add, amountOf, State.pending, k, Nat.add_assoc]
    · rw [r.2.2.2.1]
      cases k : e.state <;> simp [Totals.add, amountOf, State.pending, k, Nat.add_assoc]
    · rw [r.2.2.2.2]
      cases k : e.state <;> simp [Totals.add, State.pending, k] <;> omega

theorem totals_ok {s : Scope} {entries : List Entry} {t : Totals} (h : totals s entries = .ok t) :
    walk s [] {} entries = .ok t := by
  unfold totals at h; split at h
  · simp at h
  · exact h

/-- No fueling, work order or expense number is in one total twice, whatever the states: the same money is not a cost
two times. -/
@[rule "B-BR-EMP-180" "B-BR-EMP-184"]
theorem no_cost_is_counted_twice (s : Scope) (entries : List Entry) (t : Totals) (h : totals s entries = .ok t) :
    entries.Pairwise fun a b => a.id ≠ b.id ∧ a.key ≠ b.key :=
  (walk_ok _ _ _ _ _ (totals_ok h)).2.1

/-- The cost is the sum of what was approved, to the centavo. What waits for a review is in another number, and no
record is left out of the three counts. -/
@[rule "B-BR-EMP-184"]
theorem the_cost_is_only_what_was_approved (s : Scope) (entries : List Entry) (t : Totals)
    (h : totals s entries = .ok t) :
    t.figure false = amountOf (· == .approved) entries
      ∧ t.figure true = amountOf (· == .approved) entries + amountOf State.pending entries
      ∧ t.approvedCount + t.pendingCount + t.excludedCount = entries.length := by
  have r := walk_ok _ _ _ _ _ (totals_ok h)
  simp only [Nat.zero_add] at r
  simp [Totals.figure, r.2.2.1, r.2.2.2.1, r.2.2.2.2]

/-- No cost of another organization or of another period enters a total. -/
@[rule "B-BR-EMP-184"]
theorem a_total_has_only_its_own_costs (s : Scope) (entries : List Entry) (t : Totals) (h : totals s entries = .ok t)
    (e : Entry) (mem : e ∈ entries) : e.org = s.org ∧ s.start ≤ e.day ∧ e.day < s.stop := by
  have r := (walk_ok _ _ _ _ _ (totals_ok h)).1 e mem
  simp only [Scope.holds, Bool.and_eq_true, decide_eq_true_eq] at r
  exact ⟨r.1, r.2.1.1, r.2.1.2⟩

/-- Two periods that follow each other share no day and lose none. -/
@[rule "B-BR-EMP-184"]
theorem two_months_in_a_row_share_no_day (org a b c day : Nat) (first : a ≤ b) (second : b ≤ c) :
    ((⟨org, a, b⟩ : Scope).holds day && (⟨org, b, c⟩ : Scope).holds day) = false
      ∧ ((⟨org, a, b⟩ : Scope).holds day || (⟨org, b, c⟩ : Scope).holds day) = (⟨org, a, c⟩ : Scope).holds day := by
  by_cases x : a ≤ day <;> by_cases y : day < b <;> by_cases z : b ≤ day <;> by_cases w : day < c <;>
    simp [Scope.holds, x, y, z, w] <;> omega

/-! ### Cases for the code -/

def result (e : Except Error Json) (nothing : Json) : List (String × Json) := match e with
  | .error e => [("error", e.code), ("value", nothing)]
  | .ok v => [("error", ""), ("value", v)]

def originCase (raw : String) (source : Option Ref) : Json :=
  vector (Json.mkObj [("kind", raw), ("sourceOrg", (source.map (·.org)).getD 0),
      ("source", (source.map (·.id)).getD 0)])
    (Json.mkObj (result ((origin 1 raw source).map fun o => (s!"{(key 7 o).1.code} {(key 7 o).2}" : Json)) ""))

def originCases : Array Json :=
  let others := ["", "fueling", " FUELING", "DIRECT ", "TOLL"]
  (([Kind.fueling, .workOrder, .direct].map Kind.code ++ settlements ++ others).flatMap fun raw =>
    ([none, some ⟨1, 5⟩, some ⟨2, 5⟩] : List (Option Ref)).map (originCase raw)).toArray

def amountCase (paid company : Option String) : Json :=
  let text := fun (t : Option String) => match t with | none => Json.null | some t => Json.str t
  vector (Json.mkObj [("paid", text paid), ("company", text company)])
    (Json.mkObj (result ((amounts (paid.map String.toList) (company.map String.toList)).map fun a =>
      (s!"{a.1} {a.2}" : Json)) ""))

def amountCases : Array Json :=
  let pairs := [(some "97350", some "97350"), (some "97350", some "97349"), (some "97350", some "97351"),
    (some "97350", some "0"), (some "0", some "0"), (some "0", some "1"), (none, some "0"), (some "10", none),
    (none, none), (some "1000000000000", some "1000000000000"), (some "1000000000001", some "1"),
    (some "1000000000000", some "1000000000001")]
  let wrong := ["", "-1", "+1", "1.0", "1,00", "1e3", " 1", "1 ", "01", "00", "1 000", "0.0", "99999999999999999999"]
  (pairs.map (fun p => amountCase p.1 p.2) ++ wrong.flatMap (fun w =>
    [amountCase (some w) (some "0"), amountCase (some "97350") (some w)])).toArray

def categoryCases : Array Json :=
  (["", "A", "Z", "FUEL", "FUEL_2", "F_", "A9", "9A", "_A", "fuel", "Fuel", "FUEl", "FUEL-2", "FUEL ", " FUEL",
    "FUEL\n", "PEDÁGIO", "@", "[", "A@", "A[", "A`", "A/", "A:", String.ofList (List.replicate 64 'A'),
    String.ofList (List.replicate 65 'A')].map fun (t : String) =>
      vector (Json.mkObj [("text", t)]) (category t.toList)).toArray

def dayCases : Array Json :=
  let zones : List (Zone × Option Zone) := [(MoneyDay.saoPaulo, none), (MoneyDay.saoPaulo, some MoneyDay.rioBranco),
    (MoneyDay.cuiaba, some MoneyDay.noronha)]
  -- 2026-10-31: the last day of a month, a second before, at and after each midnight.
  (zones.flatMap fun (organization, unit) => [MoneyDay.utc, MoneyDay.rioBranco].flatMap fun entry =>
    let midnight := (unit.getD organization).start 20757
    [midnight - 1, midnight, midnight + 86399, midnight + 86400, 20757 * 86400].map fun at_ =>
      vector (Json.mkObj [("organization", organization.name), ("at", toJson at_), ("entry", entry.name),
        ("unit", match unit with | some u => Json.str u.name | none => Json.null)])
        (toJson (reportingDay organization unit ⟨at_, entry⟩))).toArray

def totalsJson (t : Totals) : Json := Json.mkObj [("approved", toString (t.figure false)),
  ("pending", toString t.pending), ("both", toString (t.figure true)),
  ("approvedCount", t.approvedCount), ("pendingCount", t.pendingCount),
  ("excludedCount", t.excludedCount)]

def Entry.json (e : Entry) : Json := Json.mkObj [("id", e.id), ("org", e.org), ("kind", e.kind.code),
  ("source", e.source), ("day", e.day), ("company", e.company), ("state", e.state.code)]

def totalCase (s : Scope) (entries : List Entry) : Json :=
  vector (Json.mkObj [("start", s.start), ("stop", s.stop), ("entries", toJson (entries.map Entry.json))])
    (Json.mkObj (result ((totals s entries).map totalsJson) Json.null))

def totalCases : Array Json :=
  let month : Scope := { start := 5, stop := 20 }
  let a : Entry := { id := 1, source := 101, day := 7, company := 97350 }
  let b : Entry := { id := 2, source := 102, day := 9, company := 60000, state := .inReview }
  let c : Entry := { id := 3, source := 103, day := 11, company := 12345, state := .rejected }
  let big : Entry := { id := 4, source := 104, day := 12, company := 1000000000000 }
  ([totalCase month [], totalCase month [a], totalCase month [a, b, c], totalCase month [c, b, a],
      totalCase month [a, big, { big with id := 5, source := 105 },
        { big with id := 6, source := 106, state := .submitted }]]
    ++ State.all.map (fun state => totalCase month [a, { b with state }])
    ++ State.all.map (fun state => totalCase month [{ a with state }, { a with id := 2 }])
    ++ [4, 5, 19, 20].map (fun day => totalCase month [{ a with day }])
    ++ [(5, 5), (6, 5), (7, 8), (8, 9), (6, 7)].map (fun p => totalCase { start := p.1, stop := p.2 } [a])
    ++ [ totalCase month [a, { a with id := 2 }], totalCase month [a, { b with id := 1 }],
      totalCase month [a, { a with id := 2, kind := .workOrder }],
      totalCase month [{ a with kind := .direct }, { a with id := 2, kind := .direct }],
      totalCase month [{ a with kind := .direct }, { a with id := 2, source := 1 }],
      totalCase month [a, { a with id := 2, source := 201, org := 2 }], totalCase month [{ a with org := 2 }],
      -- The first failure in the order of the list decides.
      totalCase month [{ a with day := 30 }, { a with org := 2 }],
      totalCase month [{ a with org := 2 }, { a with day := 30 }],
      totalCase month [a, { a with day := 30 }], totalCase month [{ a with org := 2, day := 30, state := .unknown }],
      totalCase month [{ a with org := 2, day := 30 }], totalCase month [{ a with company := 0 }] ]).toArray

def vectors : List Vectors :=
  [ ⟨"emp1/expense-origin", ["B-BR-EMP-180"], originCases⟩, ⟨"emp1/expense-amounts", ["B-BR-EMP-181"], amountCases⟩,
    ⟨"emp1/expense-category", ["B-BR-EMP-182"], categoryCases⟩, ⟨"emp1/expense-day", ["B-BR-EMP-183"], dayCases⟩,
    ⟨"emp1/expense-totals", ["B-BR-EMP-180", "B-BR-EMP-184"], totalCases⟩ ]

end Abastevo.Emp1Expense
