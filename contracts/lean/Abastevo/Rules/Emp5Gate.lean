import Abastevo.Kernel.Contract

/-! The checklist that a trip names when it starts and when it finishes (`docs/enterprise/contract.md`,
B-BR-EMP-512 to 515). -/

namespace Abastevo.Emp5Gate

open Lean

inductive Context | departure | return_ | adHoc
  deriving DecidableEq, Repr

namespace Context
def all : List Context := [.departure, .return_, .adHoc]
def code : Context → String | departure => "DEPARTURE" | return_ => "RETURN" | adHoc => "AD_HOC"
end Context

/-- A stored run as the server reads it at the instant of the start. Identifiers are numbers, times are nanoseconds and
the validity is in seconds, as in the policy. -/
structure Run where
  id : Nat := 1
  asset : Nat := 1
  context : Context := .departure
  author : Nat := 1
  completed : Int := 0
  blocking : Bool := false
  validity : Int := 3600
  linked : Bool := false
  deriving DecidableEq, Repr

def second : Int := 1000000000

/-- `counts`: the member's own stored run, of the context and of the asset, that no trip has used. -/
def counts (named : Nat) (run : Option Run) (context : Context) (author asset : Nat) : Bool :=
  match run with
  | none => false
  | some r => r.id == named && r.context == context && r.asset == asset && r.author == author && !r.linked

inductive Reason | required | orphan | blocking | expired
  deriving DecidableEq, Repr

inductive Hold | unavailable | orphan
  deriving DecidableEq, Repr

inductive Gate | pass | link | held (reason : Reason) (code : Hold)
  deriving DecidableEq, Repr

/-- `DepartureGate`. -/
def gate (required : Bool) (named : Option Nat) (run : Option Run) (author asset : Nat) (at_ : Int) : Gate :=
  match named, run with
  | none, _ => if required then .held .required .unavailable else .pass
  | some n, run =>
    if counts n run .departure author asset = false then .held (if required then .required else .orphan) .orphan
    else match run with
      | none => .held .orphan .orphan
      | some r =>
        if r.blocking then .held .blocking .unavailable
        else if r.validity ≤ 0 ∨ at_ < r.completed ∨ r.completed + r.validity * second ≤ at_ then
          .held .expired .unavailable
        else .link

/-- `ReturnLinkable`. -/
def returnLinks (named : Nat) (run : Option Run) (author asset : Nat) (started finished : Int) : Bool :=
  match run with
  | none => false
  | some r => counts named (some r) .return_ author asset && decide (started ≤ r.completed) &&
      decide (r.completed ≤ finished)

/-- What the rule calls a run that counts. -/
def Counts (r : Run) (named : Nat) (context : Context) (author asset : Nat) : Prop :=
  r.id = named ∧ r.context = context ∧ r.asset = asset ∧ r.author = author ∧ r.linked = false

theorem counts_iff (n : Nat) (r : Run) (c : Context) (author asset : Nat) :
    counts n (some r) c author asset = true ↔ Counts r n c author asset := by
  simp [counts, Counts, and_assoc]

/-- A start is linked to its departure run exactly when the run counts, does not block and is inside its validity,
whose first instant is the completion and whose end is already outside. -/
@[rule "B-BR-EMP-512"]
theorem only_a_valid_own_run_opens_the_gate (required : Bool) (named : Option Nat) (run : Option Run)
    (author asset : Nat) (at_ : Int) :
    gate required named run author asset at_ = .link ↔ ∃ n r, named = some n ∧ run = some r ∧
      Counts r n .departure author asset ∧ r.blocking = false ∧
      r.completed ≤ at_ ∧ at_ < r.completed + r.validity * second := by
  cases named with
  | none => cases required <;> simp [gate]
  | some n =>
    cases run with
    | none => simp [gate, counts]
    | some r =>
      by_cases c : counts n (some r) .departure author asset = true
      · have own := (counts_iff ..).mp c
        cases b : r.blocking
        · simp only [gate, c, b, Bool.true_eq_false, Bool.false_eq_true, ite_false, Option.some.injEq,
            exists_eq_left', own, true_and, exists_and_left]
          have positive : r.completed ≤ at_ → at_ < r.completed + r.validity * second → 0 < r.validity := by
            simp only [second]; omega
          split
          · simp only [reduceCtorEq, false_iff]; intro ⟨x, y⟩; have := positive x y; omega
          · simp only [true_iff]; omega
        · simp [gate, c, b]
      · have other : ¬Counts r n .departure author asset := fun h => c ((counts_iff ..).mpr h)
        simp only [Bool.not_eq_true] at c
        simp [gate, c, other]

/-- Where the company asks for a checklist, no start goes through without a run that passed. -/
@[rule "B-BR-EMP-512"]
theorem a_required_checklist_is_never_skipped (named : Option Nat) (run : Option Run) (author asset : Nat)
    (at_ : Int) : gate true named run author asset at_ ≠ .pass := by
  cases named with
  | none => simp [gate]
  | some n =>
    cases run with
    | none => simp [gate, counts]
    | some r => simp only [gate]; repeat (split <;> try simp)

/-- Naming a run never helps a start that would be refused without one, and a named run is decided even when none is
required: only a start that names nothing passes unlinked. -/
@[rule "B-BR-EMP-512"]
theorem a_named_run_is_always_decided (required : Bool) (n : Nat) (run : Option Run) (author asset : Nat) (at_ : Int) :
    gate required (some n) run author asset at_ ≠ .pass := by
  cases run with
  | none => simp [gate, counts]
  | some r => simp only [gate]; repeat (split <;> try simp)

/-- The first failure answers: a run that does not count before one that blocks, and that before an expired one. -/
@[rule "B-BR-EMP-512"]
theorem the_first_failure_is_the_reason (required : Bool) (n : Nat) (r : Run) (author asset : Nat) (at_ : Int) :
    (¬Counts r n .departure author asset → gate required (some n) (some r) author asset at_ =
      .held (if required then .required else .orphan) .orphan) ∧
    (Counts r n .departure author asset → r.blocking = true →
      gate required (some n) (some r) author asset at_ = .held .blocking .unavailable) ∧
    (Counts r n .departure author asset → r.blocking = false →
      (at_ < r.completed ∨ r.completed + r.validity * second ≤ at_) →
      gate required (some n) (some r) author asset at_ = .held .expired .unavailable) := by
  refine ⟨fun h => ?_, fun h b => ?_, fun h b out => ?_⟩
  · have : counts n (some r) .departure author asset = false := by
      cases c : counts n (some r) .departure author asset
      · rfl
      · exact absurd ((counts_iff ..).mp c) h
    simp [gate, this]
  · simp [gate, (counts_iff ..).mpr h, b]
  · simp [gate, (counts_iff ..).mpr h, b, out]

/-- The device learns only two codes: the reference is an orphan exactly when a named run does not count; every other
failure makes the asset unavailable. -/
@[rule "B-BR-EMP-513"]
theorem the_code_says_orphan_only_for_a_run_that_does_not_count (required : Bool) (named : Option Nat)
    (run : Option Run) (author asset : Nat) (at_ : Int) (reason : Reason) (code : Hold)
    (h : gate required named run author asset at_ = .held reason code) :
    code = .orphan ↔ ∃ n, named = some n ∧ ∀ r, run = some r → ¬Counts r n .departure author asset := by
  cases named with
  | none =>
    cases required <;> simp only [gate, reduceCtorEq, ite_true, Bool.false_eq_true, ite_false, Gate.held.injEq] at h
    simp [← h.2]
  | some n =>
    cases run with
    | none =>
      have : code = .orphan := by simp [gate, counts] at h; exact h.2.symm
      simp [this]
    | some r =>
      by_cases c : counts n (some r) .departure author asset = true
      · have own := (counts_iff ..).mp c
        have : code = .unavailable := by
          simp only [gate, c, Bool.true_eq_false, ite_false] at h
          split at h
          · simp only [Gate.held.injEq] at h; exact h.2.symm
          · split at h
            · simp only [Gate.held.injEq] at h; exact h.2.symm
            · simp at h
        simp [this, own]
      · have other : ¬Counts r n .departure author asset := fun x => c ((counts_iff ..).mpr x)
        have : code = .orphan := by
          simp only [Bool.not_eq_true] at c
          simp only [gate, c, ite_true, Gate.held.injEq] at h; exact h.2.symm
        simp [this, other]

/-! ### One run opens one trip (B-BR-EMP-514) -/

/-- One start after another on the server: the run is read with whether a trip already used it. -/
def start (links : List (Nat × Nat)) (trip : Nat) (required : Bool) (named : Option Nat) (stored : Option Run)
    (author asset : Nat) (at_ : Int) : List (Nat × Nat) :=
  let run := stored.map fun r => { r with linked := links.any (·.2 == r.id) }
  match gate required named run author asset at_, run with
  | .link, some r => (trip, r.id) :: links
  | _, _ => links

structure Start where
  trip : Nat
  required : Bool := true
  named : Option Nat
  stored : Option Run
  author : Nat := 1
  asset : Nat := 1
  at_ : Int

def day (starts : List Start) (links : List (Nat × Nat)) : List (Nat × Nat) :=
  starts.foldl (fun l s => start l s.trip s.required s.named s.stored s.author s.asset s.at_) links

/-- Whatever starts arrive, and in whatever order, a run never opens two trips. -/
@[rule "B-BR-EMP-514"]
theorem a_run_opens_at_most_one_trip (starts : List Start) (links : List (Nat × Nat))
    (once : (links.map (·.2)).Nodup) : ((day starts links).map (·.2)).Nodup := by
  induction starts generalizing links with
  | nil => exact once
  | cons s rest ih =>
    apply ih
    simp only [start]
    split
    · rename_i r opened isRun
      obtain ⟨n, r', _, same, c, _⟩ := (only_a_valid_own_run_opens_the_gate ..).mp opened
      have eq : r = r' := by rw [isRun] at same; exact Option.some.inj same
      subst eq
      have fresh : r.linked = false := c.2.2.2.2
      cases st : s.stored with
      | none => simp [st] at isRun
      | some q =>
        simp only [st, Option.map_some, Option.some.injEq] at isRun
        have free : links.any (·.2 == q.id) = false := by rw [← isRun] at fresh; exact fresh
        have id_ : r.id = q.id := by rw [← isRun]
        simp only [List.map_cons, List.nodup_cons, once, and_true, id_]
        intro bad
        obtain ⟨p, inLinks, eq⟩ := List.mem_map.mp bad
        have := List.any_eq_false.mp free p inLinks
        simp [eq] at this
    · exact once

/-! ### The run of the finish (B-BR-EMP-515) -/

/-- The finish links its return run exactly when the run counts and lies between the start and the finish, both
included. Its outcome is not part of the answer, so a blocking return run is linked too. -/
@[rule "B-BR-EMP-515"]
theorem a_return_run_is_linked_whatever_its_outcome (n : Nat) (r : Run) (author asset : Nat) (started finished : Int) :
    returnLinks n (some r) author asset started finished = true ↔
      Counts r n .return_ author asset ∧ started ≤ r.completed ∧ r.completed ≤ finished := by
  simp [returnLinks, ← counts_iff, and_assoc]

/-- A departure run is never taken for a return run, nor a return run for a departure. -/
@[rule "B-BR-EMP-512" "B-BR-EMP-515"]
theorem one_run_never_serves_both_ends (required : Bool) (n m : Nat) (r : Run) (author asset : Nat)
    (at_ started finished : Int) (opened : gate required (some n) (some r) author asset at_ = .link) :
    returnLinks m (some r) author asset started finished = false := by
  obtain ⟨_, r', _, same, c, _⟩ := (only_a_valid_own_run_opens_the_gate ..).mp opened
  have eq : r = r' := Option.some.inj same
  subst eq
  simp [returnLinks, counts, c.2.1]

/-! ### Cases for the code -/

def optional : Option Nat → Json | none => .null | some v => toJson v

def Run.json (r : Run) : Json := Json.mkObj [("id", r.id), ("asset", r.asset), ("context", r.context.code),
  ("author", r.author), ("completed", toJson r.completed), ("blocking", r.blocking), ("validity", toJson r.validity),
  ("linked", r.linked)]

def Gate.json : Gate → Json
  | .pass => Json.mkObj [("reason", ""), ("code", ""), ("link", false)]
  | .link => Json.mkObj [("reason", ""), ("code", ""), ("link", true)]
  | .held reason code => Json.mkObj [
      ("reason", match reason with
        | .required => "CHECKLIST_REQUIRED" | .orphan => "ORPHAN_REFERENCE" | .blocking => "CHECKLIST_BLOCKING"
        | .expired => "CHECKLIST_EXPIRED"),
      ("code", match code with | .unavailable => "ASSET_UNAVAILABLE" | .orphan => "ORPHAN_REFERENCE"),
      ("link", false)]

def runs : List (Option Run) :=
  [none, some {}, some { id := 2 }, some { asset := 2 }, some { author := 2 }, some { linked := true },
    some { context := .return_ }, some { context := .adHoc }, some { blocking := true }, some { validity := 0 },
    some { validity := 1 }, some { blocking := true, linked := true }, some { blocking := true, validity := 1 }]

def gateCases : Array Json := Id.run do
  let mut out := #[]
  for required in [false, true] do
    for named in [none, some 1] do
      for run in runs do
        for at_ in [-1, 0, second - 1, second, 3600 * second - 1, 3600 * second] do
          out := out.push (vector (Json.mkObj [("required", required), ("named", optional named),
            ("run", (run.map Run.json).getD .null), ("author", (1 : Nat)), ("asset", (1 : Nat)), ("at", toJson at_)])
            (gate required named run 1 1 at_).json)
  return out

def returnCases : Array Json := Id.run do
  let mut out := #[]
  for run in ([none, some {}, some { context := .return_ }, some { context := .return_, id := 2 },
      some { context := .return_, asset := 2 }, some { context := .return_, author := 2 },
      some { context := .return_, linked := true }, some { context := .return_, blocking := true, validity := 0 },
      some { context := .adHoc }] : List (Option Run)) do
    for completed in [99, 100, 150, 200, 201] do
      let run : Option Run := run.map fun r => { r with completed }
      out := out.push (vector (Json.mkObj [("named", (1 : Nat)), ("run", (run.map Run.json).getD .null),
        ("author", (1 : Nat)), ("asset", (1 : Nat)), ("started", (100 : Nat)), ("finished", (200 : Nat))])
        (returnLinks 1 run 1 1 100 200))
  return out

/-- Three starts, one after another, that name the runs 1 and 2 in every order. -/
def dayCases : Array Json := Id.run do
  let mut out := #[]
  for a in [none, some 1, some 2] do
    for b in [none, some 1, some 2] do
      for c in [none, some 1, some 2] do
        let named := [a, b, c]
        let starts := (named.zip [1, 2, 3]).map fun (n, trip) =>
          ({ trip, named := n, stored := n.map fun id => { id }, at_ := second } : Start)
        out := out.push (vector (Json.mkObj [("named", Json.arr (named.map optional).toArray), ("at", toJson second)])
          (Json.arr ((day starts []).reverse.map fun (trip, run) => toJson [trip, run]).toArray))
  return out

def vectors : List Vectors :=
  [⟨"emp5/departure-gate", ["B-BR-EMP-512", "B-BR-EMP-513"], gateCases⟩,
    ⟨"emp5/departure-links", ["B-BR-EMP-514"], dayCases⟩,
    ⟨"emp5/return-run", ["B-BR-EMP-515"], returnCases⟩]

end Abastevo.Emp5Gate
