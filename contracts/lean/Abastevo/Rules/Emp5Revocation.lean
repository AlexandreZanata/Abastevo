import Abastevo.Rules.Emp1Queue

/-! What a phone does with the records of a company after its access ended, and in which order it sends records that
name each other (`docs/enterprise/contract.md`, B-BR-EMP-538, 539 and 541). -/

namespace Abastevo.Emp5Revocation

open Lean (Json toJson)

/-! ### After the access ended (B-BR-EMP-538 and 539) -/

inductive Class | lost | ended | expired
  deriving DecidableEq

/-- The final answer of one record; `window` is the refusal that says that the time to send is over. -/
inductive Answer | accepted | review | refused | window
  deriving DecidableEq

/-- One stored record: `none` while the server gave no final answer. -/
abbrev Entry := Option Answer

inductive Action | deliver | erase
  deriving DecidableEq

def unsent (l : List Entry) : Nat := l.countP Option.isNone
def closed (l : List Entry) : Bool := l.any (· == some .window)

/-- `RevocationCleanup.facts` and `decide`. -/
def decide_ (c : Class) (l : List Entry) : Action :=
  match c with
  | .lost | .expired => .erase
  | .ended => if unsent l = 0 ∨ closed l = true then .erase else .deliver

inductive Shown | intakeOnly | pending | cleaned
  deriving DecidableEq

/-- `RevocationCleanup.state`; `none` is a combination that the code refuses. -/
def shown (c : Class) (l : List Entry) (verified : Bool) : Option Shown :=
  match decide_ c l with
  | .deliver => if verified then none else some .intakeOnly
  | .erase => some (if verified then .cleaned else .pending)

/-- When the access only ended, a record that waits is never thrown away: the records are erased only when each has its
final answer or the server closed the window, and the other two classes erase at once. -/
@[rule "B-BR-EMP-538"]
theorem nothing_that_waits_is_thrown_away (c : Class) (l : List Entry) :
    decide_ c l = .erase ↔ c ≠ .ended ∨ (∀ e ∈ l, e ≠ none) ∨ some .window ∈ l := by
  cases c with
  | lost | expired => simp [decide_]
  | ended =>
    have a : unsent l = 0 ↔ ∀ e ∈ l, e ≠ none := by
      simp [unsent, List.countP_eq_zero, Option.isNone_iff_eq_none]
    have b : closed l = true ↔ some .window ∈ l := by simp [closed]
    unfold decide_
    by_cases h : unsent l = 0 ∨ closed l = true
    · simp only [h, ite_true, true_iff]; rcases h with h | h
      · exact .inr (.inl (a.mp h))
      · exact .inr (.inr (b.mp h))
    · simp only [h, ite_false, reduceCtorEq, false_iff, not_or]
      simp only [not_or] at h
      exact ⟨by simp, fun x => h.1 (a.mpr x), fun x => h.2 (b.mpr x)⟩

/-- `new` is `old` with more final answers; an answer that was given never changes. -/
def Answered : List Entry → List Entry → Prop
  | [], [] => True
  | a :: old, b :: new => (a ≠ none → b = a) ∧ Answered old new
  | _, _ => False

/-- The decision to erase is final: no later answer of the server brings the records back to delivery. -/
@[rule "B-BR-EMP-538"]
theorem the_decision_to_erase_never_goes_back (c : Class) (old new : List Entry) (more : Answered old new)
    (h : decide_ c old = .erase) : decide_ c new = .erase := by
  rw [nothing_that_waits_is_thrown_away] at h ⊢
  have all : ∀ old new : List Entry, Answered old new →
      ((∀ e ∈ old, e ≠ none) → ∀ e ∈ new, e ≠ none) ∧ (some .window ∈ old → some .window ∈ new) := by
    intro old
    induction old with
    | nil => intro new m; cases new <;> simp_all [Answered]
    | cons a rest ih =>
      intro new m
      cases new with
      | nil => simp [Answered] at m
      | cons b more =>
        obtain ⟨same, m⟩ := m
        obtain ⟨x, y⟩ := ih more m
        constructor
        · intro h e is
          have first := h a (by simp)
          rcases List.mem_cons.mp is with rfl | is
          · rw [same first]; exact first
          · exact x (fun e m => h e (by simp [m])) e is
        · intro is
          rcases List.mem_cons.mp is with is | is
          · rw [same (by rw [← is]; simp), ← is]; simp
          · simp [y is]
  rcases h with h | h | h
  · exact .inl h
  · exact .inr (.inl ((all old new more).1 h))
  · exact .inr (.inr ((all old new more).2 h))

/-- "Removed" is only said after every key and file was checked, and never while a record still goes to the company. -/
@[rule "B-BR-EMP-539"]
theorem removed_is_said_only_after_the_check (c : Class) (l : List Entry) (verified : Bool) :
    (shown c l verified = some .cleaned → verified = true ∧ decide_ c l = .erase) ∧
      (verified = false → shown c l verified = some .intakeOnly ∨ shown c l verified = some .pending) ∧
      (shown c l verified = some .intakeOnly → c = .ended ∧ 0 < unsent l ∧ closed l = false) := by
  unfold shown
  cases d : decide_ c l with
  | erase => cases verified <;> simp
  | deliver =>
    refine ⟨by cases verified <;> simp, by cases verified <;> simp, fun _ => ?_⟩
    cases c with
    | lost | expired => simp [decide_] at d
    | ended =>
      by_cases h : unsent l = 0 ∨ closed l = true
      · simp [decide_, h] at d
      · simp only [not_or, Bool.not_eq_true] at h; exact ⟨rfl, by omega, h.2⟩

/-! ### Records that name each other (B-BR-EMP-541) -/

/-- A record with what it creates and the records that it names; both are numbers. -/
structure Op where
  id : Nat
  creates : Nat
  names : List Nat := []
  depends : List Nat := []
  deriving DecidableEq

/-- `EnterpriseQueueOrdering.localReferences`: who else in the phone creates what this one names. -/
def near (l : List Op) (o : Op) : List Nat :=
  (l.filter fun p => p.id != o.id && o.names.contains p.creates).map (·.id)

def queue (l : List Op) : Emp1Queue.Queue := l.map fun o => ⟨o.id, o.depends, near l o⟩

/-- The trip that names its checklist is never sent before the checklist, whatever the order in which the phone wrote
them: what an operation names is sent first, while the phone still has it. -/
@[rule "B-BR-EMP-541"]
theorem what_is_named_goes_first (l : List Op) (unique : (l.map (·.id)).Nodup) (o p : Op) (ho : o ∈ l) (hp : p ∈ l)
    (other : p.id ≠ o.id) (named : p.creates ∈ o.names) (before after : List Nat)
    (sent : Emp1Queue.order (queue l) = before ++ o.id :: after) : p.id ∈ before := by
  have ids : Emp1Queue.ids (queue l) = l.map (·.id) := by simp [Emp1Queue.ids, queue]
  refine Emp1Queue.a_parent_goes_before_its_child (queue l) (by rw [ids]; exact unique) before after
    ⟨o.id, o.depends, near l o⟩ (List.mem_map.mpr ⟨o, ho, rfl⟩) sent p.id ?_
  have inside : p.id ∈ near l o := List.mem_map.mpr ⟨p, List.mem_filter.mpr ⟨hp, by simp [other, named]⟩, rfl⟩
  have known : p.id ∈ Emp1Queue.ids (queue l) := by rw [ids]; exact List.mem_map.mpr ⟨p, hp, rfl⟩
  simp only [Emp1Queue.parents, List.mem_filter, List.mem_append]
  exact ⟨.inr inside, by simp [other, known]⟩

/-- Two operations that name each other wait for the person; they are never tried again and again. -/
@[rule "B-BR-EMP-541"]
theorem two_that_name_each_other_are_shown_as_blocked (l : List Op) (unique : (l.map (·.id)).Nodup) (o p : Op)
    (ho : o ∈ l) (hp : p ∈ l) (other : p.id ≠ o.id) (a : p.creates ∈ o.names) (b : o.creates ∈ p.names) :
    o.id ∈ Emp1Queue.blocked (queue l) ∧ p.id ∈ Emp1Queue.blocked (queue l) := by
  have once : (Emp1Queue.order (queue l)).Nodup := by
    have ids : Emp1Queue.ids (queue l) = l.map (·.id) := by simp [Emp1Queue.ids, queue]
    simpa using (Emp1Queue.order_sound (q := queue l) (by rw [ids]; exact unique)).once
  have never : ∀ x y : Op, x ∈ l → y ∈ l → y.id ≠ x.id → y.creates ∈ x.names → x.creates ∈ y.names →
      x.id ∉ Emp1Queue.order (queue l) := by
    intro x y hx hy ne xy yx sent
    obtain ⟨before, after, split_⟩ := List.append_of_mem sent
    have first := what_is_named_goes_first l unique x y hx hy ne xy before after split_
    obtain ⟨before', after', split'⟩ := List.append_of_mem first
    have second := what_is_named_goes_first l unique y x hy hx (fun e => ne e.symm) yx before' (after' ++ x.id :: after)
      (by rw [split_, split']; simp)
    rw [split_, split', List.append_assoc] at once
    have := (List.nodup_append.mp once).2.2 x.id second x.id (by simp)
    exact this rfl
  have known : ∀ x ∈ l, x.id ∈ Emp1Queue.ids (queue l) := fun x m => by
    simp only [Emp1Queue.ids, queue, List.map_map, List.mem_map]; exact ⟨x, m, rfl⟩
  constructor
  · exact List.mem_filter.mpr ⟨known o ho, by simpa using never o p ho hp other a b⟩
  · exact List.mem_filter.mpr ⟨known p hp, by simpa using never p o hp ho (fun e => other e.symm) b a⟩

/-! ### Cases for the code -/

def Class.code : Class → String | lost => "LOST_OR_COMPROMISED" | ended => "ACCESS_ENDED" | expired => "OFFLINE_EXPIRED"
def Answer.code : Answer → String
  | accepted => "ACCEPTED" | review => "ACCEPTED_FOR_REVIEW" | refused => "MALFORMED" | window => "INTAKE_WINDOW_CLOSED"
def Shown.code : Shown → String | intakeOnly => "INTAKE_ONLY" | pending => "CLEANUP_PENDING" | cleaned => "CLEANED"

def revocationCases : Array Json := Id.run do
  let mut out := #[]
  let some_ : List Entry := [none, some .accepted, some .review, some .refused, some .window]
  let mut lists : List (List Entry) := [[], [none, none, none], [some .accepted, some .review, some .refused, none],
    [none, some .window, none], [some .accepted, some .accepted, some .review]]
  for a in some_ do
    lists := lists ++ [[a]]
    for b in some_ do lists := lists ++ [[a, b]]
  for c in [Class.lost, .ended, .expired] do
    for l in lists do
      for verified in [false, true] do
        out := out.push (vector (Json.mkObj [("class", c.code), ("entries", Json.arr (l.map fun e =>
            match e with | none => Json.null | some a => a.code).toArray), ("verified", verified)])
          (Json.mkObj [("unsent", unsent l), ("closed", closed l), ("state", match shown c l verified with
            | none => "REFUSED" | some s => s.code)]))
  return out

def orderCases : Array Json :=
  let list : List (List Op) := [[⟨1, 11, [], []⟩], [⟨1, 11, [12], []⟩, ⟨2, 12, [], []⟩],
      [⟨1, 11, [], []⟩, ⟨2, 12, [11], []⟩],
    [⟨1, 11, [12, 13], []⟩, ⟨2, 12, [13], []⟩, ⟨3, 13, [], []⟩], [⟨1, 11, [99], []⟩,
        ⟨2, 12, [], []⟩], [⟨1, 11, [11], []⟩],
    [⟨1, 11, [12], []⟩, ⟨2, 12, [11], []⟩], [⟨1, 11, [12], []⟩, ⟨2, 12, [], [1]⟩, ⟨3, 13, [], []⟩],
    [⟨1, 11, [12], []⟩, ⟨2, 12, [13], []⟩, ⟨3, 13, [11], []⟩, ⟨4, 14, [], [3]⟩, ⟨5, 15, [], []⟩],
    [⟨1, 11, [12], []⟩, ⟨2, 12, [], []⟩, ⟨3, 12, [], []⟩], [⟨3, 13, [12], [1]⟩, ⟨2, 12, [], [1]⟩, ⟨1, 11, [], []⟩],
    [⟨1, 11, [12], [2]⟩, ⟨2, 12, [], []⟩], [⟨1, 11, [12], []⟩, ⟨2, 12, [12], []⟩, ⟨3, 12, [12], []⟩]]
  (list.map fun l => vector (Json.mkObj [("operations", Json.arr (l.map fun o => Json.mkObj [("id", o.id),
      ("creates", o.creates), ("names", toJson o.names), ("depends", toJson o.depends)]).toArray)])
    (Json.mkObj [("order", toJson (Emp1Queue.order (queue l))),
        ("blocked", toJson (Emp1Queue.blocked (queue l)))])).toArray

def vectors : List Vectors :=
  [⟨"emp5/revocation", ["B-BR-EMP-538", "B-BR-EMP-539"], revocationCases⟩,
    ⟨"emp5/reference-order", ["B-BR-EMP-541"], orderCases⟩]

end Abastevo.Emp5Revocation
