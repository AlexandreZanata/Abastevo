import Abastevo.Rules.AccessExpiry

/-! What enters a company from outside, and who of the staff may look inside (`docs/enterprise/contract.md`,
B-BR-EMP-620, 622 and 634). The consent of a support session is the one of `AccessExpiry`. -/

namespace Abastevo.Emp6Connector

open Lean
open AccessExpiry (Session Move life asked)

/-! ### A connection (`State.Allows`, `Approval.Check`) -/

inductive State | configured | active | degraded | disabled
  deriving DecidableEq, Repr

namespace State
def all : List State := [configured, active, degraded, disabled]
def code : State → String
  | configured => "CONFIGURED" | active => "ACTIVE" | degraded => "DEGRADED" | disabled => "DISABLED"
end State

def allows : State → State → Bool
  | .configured, .active | .degraded, .active | .disabled, .active => true
  | .configured, .disabled | .active, .disabled | .degraded, .disabled => true
  | .active, .degraded => true
  | _, _ => false

/-- The states that a connection goes through; a step that is not allowed changes nothing. -/
def through (steps : List State) (s : State) : State :=
  steps.foldl (fun s next => if allows s next then next else s) s

/-- A connection that is switched off stays off, whatever its health says, until somebody activates it. -/
@[rule "B-BR-EMP-620"]
theorem a_disabled_connection_waits_for_an_activation (steps : List State) (h : .active ∉ steps) :
    through steps .disabled = .disabled := by
  induction steps with
  | nil => rfl
  | cons next rest ih =>
    simp only [List.mem_cons, not_or] at h
    have : allows .disabled next = false := by cases next <;> first | rfl | exact absurd rfl h.1
    simp only [through, List.foldl_cons, this] at ih ⊢
    exact ih h.2

/-- A connection can be switched off from every state in which it exists. -/
@[rule "B-BR-EMP-620"]
theorem a_connection_can_always_be_switched_off (s : State) : through [.disabled] s = .disabled := by cases s <;> rfl

def kinds : List String := ["TELEMATICS", "FUEL_CARD_STATEMENT", "FISCAL_LOOKUP", "DOCUMENT_EXTRACTION",
  "OUTBOUND_WEBHOOK", "ACCOUNTING_EXPORT"]

/-- The reviewed input. Resources are numbers, zero is none; `ready` is the instant of the readiness, zero is none. -/
structure Approval where
  known : Bool := true
  revision : Int := 1
  kind : String := "TELEMATICS"
  resource : Nat := 0
  decision : String := "APPROVED"
  credential : Bool := true
  bytes : Int := 1000
  items : Int := 10
  ready : Nat := 100
  deriving DecidableEq, Repr

inductive Verdict | allowed | denied | notReady
  deriving DecidableEq, Repr

def Verdict.code : Verdict → String | allowed => "" | denied => "DENIED" | notReady => "NOT_READY"

def check (a : Approval) (kind : String) (resource now : Nat) (requireReady : Bool) : Verdict :=
  if a.known = false ∨ a.revision < 1 ∨ kind ∉ kinds ∨ a.bytes < 1 ∨ a.items < 1 ∨ now = 0 ∨ a.kind ≠ kind ∨
      a.resource ≠ resource ∨ a.decision ≠ "APPROVED" then .denied
  else if requireReady = true ∧ (a.ready = 0 ∨ now < a.ready ∨ kind ≠ "FUEL_CARD_STATEMENT" ∧ a.credential = false)
    then .notReady
  else .allowed

/-- An approval serves its own adapter and its own resource, and only while it stands: a withdrawn one, one of
another kind and one of another record authorize nothing. -/
@[rule "B-BR-EMP-620"]
theorem an_approval_serves_only_what_it_names (a : Approval) (kind : String) (resource now : Nat) (ready : Bool)
    (h : check a kind resource now ready = .allowed) :
    a.decision = "APPROVED" ∧ a.kind = kind ∧ a.resource = resource ∧ 1 ≤ a.bytes ∧ 1 ≤ a.items := by
  unfold check at h
  split at h
  · cases h
  · rename_i ok
    simp only [not_or, Decidable.not_not] at ok
    exact ⟨ok.2.2.2.2.2.2.2.2, ok.2.2.2.2.2.2.1, ok.2.2.2.2.2.2.2.1, by omega, by omega⟩

/-- Nothing is activated before its readiness, nor without a credential, except a sheet that a person brings. -/
@[rule "B-BR-EMP-620"]
theorem nothing_is_activated_before_it_is_ready (a : Approval) (kind : String) (resource now : Nat)
    (h : check a kind resource now true = .allowed) :
    a.ready ≠ 0 ∧ a.ready ≤ now ∧ (kind = "FUEL_CARD_STATEMENT" ∨ a.credential = true) := by
  unfold check at h
  split at h
  · cases h
  · split at h
    · cases h
    · rename_i ok
      simp only [true_and, not_or, not_and, Bool.not_eq_false] at ok
      exact ⟨ok.1, by omega, Decidable.or_iff_not_imp_left.mpr ok.2.2⟩

/-! ### A fuel card statement (`ReadFuelCardStatement`) -/

/-- One line. Identifiers and instants are numbers and zero is a malformed one; an empty `fueling` names none. -/
structure Row where
  source : Nat
  fueling : Option Nat := none
  instant : Nat := 5
  currency : String := "BRL"
  amount : Option Nat := some 4567
  deriving DecidableEq, Repr

inductive Problem | invalid | conflict
  deriving DecidableEq, Repr

/-- The most that one amount may be, in centavos. -/
def ceiling : Nat := 1000000000000

/-- The rest of the file after the lines that were read. -/
def readRows (most : Nat) (done : List Row) : List Row → Except Problem (List Row)
  | [] => .ok done
  | r :: rest =>
    if done.length = most ∨ r.source = 0 ∨ r.fueling = some 0 ∨ r.currency ≠ "BRL" then .error .invalid
    else if done.any (fun d => d.source == r.source) then .error .conflict
    else if r.fueling.isSome ∧ done.any (fun d => d.fueling == r.fueling) then .error .conflict
    else if r.instant = 0 ∨ r.amount.all (fun a => a = 0 ∨ ceiling < a) then .error .invalid
    else readRows most (done ++ [r]) rest

structure File where
  inBudget : Bool := true
  header : Bool := true
  most : Int := 10
  rows : List Row
  deriving Repr

def statement (f : File) : Except Problem (List Row) :=
  if f.inBudget = false ∨ f.most < 1 ∨ f.header = false then .error .invalid
  else match readRows f.most.toNat [] f.rows with
    | .ok [] => .error .invalid
    | answer => answer

/-- What is true of every list of accepted lines. -/
def Sound (most : Nat) (l : List Row) : Prop :=
  l.length ≤ most ∧ (∀ r ∈ l, r.currency = "BRL" ∧ ∃ a, r.amount = some a ∧ 0 < a ∧ a ≤ ceiling) ∧
    l.Pairwise (fun a b => a.source ≠ b.source ∧ (b.fueling.isSome = true → a.fueling ≠ b.fueling))

theorem rows_sound (most : Nat) (done rows out : List Row) (h : readRows most done rows = .ok out)
    (so_far : Sound most done) : Sound most out ∧ out = done ++ rows := by
  induction rows generalizing done with
  | nil => simp only [readRows, Except.ok.injEq] at h; subst h; exact ⟨so_far, by simp⟩
  | cons r rest ih =>
    unfold readRows at h
    split at h
    · cases h
    · rename_i shape
      split at h
      · cases h
      · rename_i new
        split at h
        · cases h
        · rename_i free
          split at h
          · cases h
          · rename_i value
            simp only [not_or, Decidable.not_not] at shape value
            have paid : ∃ a, r.amount = some a ∧ 0 < a ∧ a ≤ ceiling := by
              cases k : r.amount with
              | none => simp [k] at value
              | some a => simp [k] at value; exact ⟨a, rfl, by omega, by omega⟩
            obtain ⟨size, each, apart⟩ := so_far
            have next : Sound most (done ++ [r]) := by
              refine ⟨by simp only [List.length_append, List.length_singleton]; omega, fun x m => ?_, ?_⟩
              · rcases List.mem_append.mp m with m | m
                · exact each x m
                · obtain rfl := List.mem_singleton.mp m; exact ⟨shape.2.2.2, paid⟩
              · refine List.pairwise_append.mpr ⟨apart, List.pairwise_singleton .., fun a m b k => ?_⟩
                obtain rfl := List.mem_singleton.mp k
                refine ⟨fun e => new (List.any_eq_true.mpr ⟨a, m, by simp [e]⟩), fun some_ e => ?_⟩
                exact free ⟨some_, List.any_eq_true.mpr ⟨a, m, by simp [e]⟩⟩
            obtain ⟨sound, all⟩ := ih _ h next
            exact ⟨sound, by simp [all]⟩

theorem stated {f : File} {lines : List Row} (h : statement f = .ok lines) :
    Sound f.most.toNat lines ∧ lines = f.rows ∧ lines ≠ [] := by
  unfold statement at h
  split at h
  · cases h
  · split at h
    · cases h
    · rename_i answer not_empty
      have := rows_sound _ [] _ _ h ⟨by simp, by simp, .nil⟩
      exact ⟨this.1, by simpa using this.2, fun e => not_empty (e ▸ h)⟩

/-- A statement is read whole or not at all: no line is dropped, added or changed. -/
@[rule "B-BR-EMP-622"]
theorem a_statement_is_read_whole_or_refused (f : File) (lines : List Row) (h : statement f = .ok lines) :
    lines = f.rows ∧ 1 ≤ lines.length ∧ (lines.length : Int) ≤ f.most := by
  obtain ⟨⟨size, _⟩, all, some_⟩ := stated h
  have : 0 < f.most.toNat := by
    have := List.length_pos_iff.mpr some_; omega
  exact ⟨all, List.length_pos_iff.mpr some_, by omega⟩

/-- No payment of the card is counted twice and no fueling answers for two of them. -/
@[rule "B-BR-EMP-622"]
theorem no_line_and_no_fueling_is_used_twice (f : File) (lines : List Row) (h : statement f = .ok lines) :
    lines.Pairwise fun a b => a.source ≠ b.source ∧ (b.fueling.isSome = true → a.fueling ≠ b.fueling) :=
  (stated h).1.2.2

/-- Every line is an exact and positive amount in reais. -/
@[rule "B-BR-EMP-622"]
theorem every_line_is_money_in_reais (f : File) (lines : List Row) (h : statement f = .ok lines) :
    ∀ r ∈ lines, r.currency = "BRL" ∧ ∃ a, r.amount = some a ∧ 0 < a := fun r m => by
  obtain ⟨real, a, is, positive, _⟩ := (stated h).1.2.1 r m
  exact ⟨real, a, is, positive⟩

/-! ### A support session of one statement -/

/-- `ValidScope`: the only thing that an operator may ask for. -/
def scope (category : String) (minutes : Int) : Bool := category == "FUEL_CARD_IMPORT" && minutes == 120

theorem closed_stays (moves : List Move) (s : Session) (h : s.state = .denied ∨ s.state = .ended) :
    life moves s = s := by
  induction moves with
  | nil => rfl
  | cons m rest ih =>
    have : (match s.decide m with | .ok next => next | .error _ => s) = s := by
      split
      · rename_i next ok
        unfold Session.decide at ok
        repeat' split at ok
        all_goals first | cases ok | skip
        all_goals rcases h with h | h <;> simp_all
      · rfl
    have step : life (m :: rest) s = life rest (match s.decide m with | .ok next => next | .error _ => s) := rfl
    rw [step, this]
    exact ih

/-- What the company denied or ended is closed for good: no later decision opens it, and nothing is read. -/
@[rule "B-BR-EMP-634"]
theorem a_denied_or_ended_consent_never_opens_again (moves : List Move) (s : Session) (now : Nat) (same live : Bool)
    (h : s.state = .denied ∨ s.state = .ended) : (life moves s).permits now same live = false := by
  rw [closed_stays moves s h]
  rcases h with h | h <;> simp [Session.permits, Session.at, h]

/-- A company that ends the access before the two hours is obeyed at once. -/
@[rule "B-BR-EMP-634"]
theorem the_company_ends_the_access_early (s : Session) (now : Nat) (open_ : s.permits now true true = true) :
    ∃ next, s.decide ⟨.end_, s.revision, now, false⟩ = .ok next ∧
      ∀ (later : Nat) (same live : Bool), next.permits later same live = false := by
  simp only [Session.permits, Bool.and_eq_true, Bool.or_eq_true, beq_iff_eq, true_and] at open_
  obtain ⟨second, state⟩ := open_
  have standing : s.state = .approved ∨ s.state = .active := by
    have : s.at now = s.state ∨ s.at now = .expired := by
      unfold Session.at; split
      · exact .inl rfl
      · split
        · exact .inr rfl
        · exact .inl rfl
    rcases this with e | e <;> rw [e] at state
    · exact state.symm
    · simp at state
  have alive : s.at now ≠ .expired := by rcases state with e | e <;> simp [e]
  refine ⟨⟨.ended, s.revision + 1, s.expires⟩, ?_, fun later same live => by
    simp [Session.permits, Session.at]⟩
  have : ¬(s.state ≠ .approved ∧ s.state ≠ .active) := fun ⟨a, b⟩ => by rcases standing with x | x <;> contradiction
  simp [Session.decide, alive, second, this]

/-! ### Cases for the code -/

def stateCases : Array Json :=
  (State.all.flatMap fun a => State.all.map fun b =>
    vector (Json.mkObj [("from", a.code), ("to", b.code)]) (allows a b)).toArray

def approvalCases : Array Json :=
  let one (a : Approval) (kind : String) (resource now : Nat) :=
    [true, false].map fun (ready : Bool) =>
      vector (Json.mkObj [("known", a.known), ("revision", a.revision), ("kind", a.kind), ("resource", a.resource),
        ("decision", a.decision), ("credential", a.credential), ("bytes", a.bytes), ("items", a.items),
        ("ready", a.ready),
        ("asked", kind), ("record", resource), ("now", now), ("require_ready", ready)])
        (check a kind resource now ready).code
  let own (a : Approval) := one a a.kind a.resource 150
  ((kinds ++ ["", "telematics", "OTHER"]).flatMap (fun k => own { kind := k } ++
      own { kind := k, credential := false } ++
      one { kind := "TELEMATICS" } k 0 150) ++
    ["REQUESTED", "WITHDRAWN", "", "approved"].flatMap (fun d => own { decision := d }) ++
    [0, 99, 100, 101].flatMap (fun n => one {} "TELEMATICS" 0 n) ++
    own { known := false } ++ own { revision := 0 } ++ own { bytes := 0 } ++ own { bytes := 1 } ++ own { items := 0 } ++
    own { items := 1 } ++ own { ready := 0 } ++ own { resource := 7 } ++ one { resource := 7 } "TELEMATICS" 8 150 ++
    one { resource := 7 } "TELEMATICS" 0 150 ++ one {} "TELEMATICS" 7 150).toArray

def rowJson (r : Row) : Json := Json.mkObj [("source", r.source), ("fueling", toJson r.fueling),
  ("instant", r.instant), ("currency", r.currency), ("amount", toJson r.amount)]

def statementCases : Array Json :=
  let one (f : File) := vector (Json.mkObj [("in_budget", f.inBudget), ("header", f.header), ("most", f.most),
      ("rows", Json.arr (f.rows.map rowJson).toArray)])
    (match statement f with
      | .ok lines => Json.mkObj [("answer", ""), ("lines", Json.arr (lines.map rowJson).toArray)]
      | .error .invalid => Json.mkObj [("answer", "INVALID"), ("lines", .null)]
      | .error .conflict => Json.mkObj [("answer", "CONFLICT"), ("lines", .null)])
  let a : Row := ⟨1, none, 5, "BRL", some 4567⟩
  let b : Row := ⟨2, some 11, 6, "BRL", some 1⟩
  let c : Row := ⟨3, some 12, 6, "BRL", some ceiling⟩
  let odd : List Row := [{ a with source := 0 }, { a with fueling := some 0 }, { a with instant := 0 },
    { a with currency := "USD" }, { a with currency := "" }, { a with amount := none }, { a with amount := some 0 },
    { a with amount := some (ceiling + 1) }]
  let lists := [[], [a], [a, b, c], [a, a], [b, { c with fueling := some 11 }], [a, { b with fueling := none }],
    [a, { b with source := 1 }], [b, { c with fueling := some 11, amount := none }],
    [b, { c with source := 2, instant := 0 }]] ++
    odd.map (fun r => [r]) ++ odd.map (fun r => [b, r]) ++ odd.map fun r => [r, a]
  ((lists.map fun l => one { rows := l }) ++ [one { rows := [a], inBudget := false },
      one { rows := [a], header := false },
    one { rows := [a], most := 0 }, one { rows := [a], most := 1 }, one { rows := [a, b], most := 1 },
    one { rows := [a, b], most := 2 }, one { rows := [a, b, c], most := 2 },
    one { rows := [], header := false }]).toArray

def scopeCases : Array Json :=
  (["FUEL_CARD_IMPORT", "fuel_card_import", "DOCUMENTS", ""].flatMap fun (c : String) =>
  [(0 : Int), -120, 119, 120, 121, 240].map
    fun (m : Int) => vector (Json.mkObj [("category", c), ("minutes", m)]) (scope c m)).toArray

def vectors : List Vectors :=
  [ ⟨"emp6/connection-state", ["B-BR-EMP-620"], stateCases⟩,
    ⟨"emp6/connection-approval", ["B-BR-EMP-620"], approvalCases⟩,
    ⟨"emp6/card-statement", ["B-BR-EMP-622"], statementCases⟩,
    ⟨"emp6/support-scope", ["B-BR-EMP-634"], scopeCases⟩ ]

end Abastevo.Emp6Connector
