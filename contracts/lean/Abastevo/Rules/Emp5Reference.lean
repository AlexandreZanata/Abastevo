import Abastevo.Kernel.Contract

/-! Which checklist and which mission an operation of a trip may name (`docs/enterprise/contract.md`, B-BR-EMP-511). -/

namespace Abastevo.Emp5Reference

open Lean (Json toJson)

inductive Kind | checklist | mission | other
  deriving DecidableEq

structure Ref where
  kind : Kind
  id : Nat
  deriving DecidableEq

/-- `event` stands for every operation that names nothing: events, pause, resume and cancel. -/
inductive Op | start | finish | event | submit
  deriving DecidableEq

/-- What the server keeps of the references. -/
structure Named where
  checklist : Option Nat := none
  mission : Option Nat := none
  deriving DecidableEq

/-- `unsupported` is asked again later; `malformed` is final. Nothing is stored in both. -/
inductive Answer | unsupported | malformed | kept (n : Named)
  deriving DecidableEq

def add (n : Named) (r : Ref) : Option Named :=
  match r.kind with
  | .mission => if n.mission = none then some { n with mission := some r.id } else none
  | .checklist => if n.checklist = none then some { n with checklist := some r.id } else none
  | .other => none

def addAll (n : Named) : List Ref → Option Named
  | [] => some n
  | r :: rest => (add n r).bind (addAll · rest)

/-- `ParseStart`, `ParseFinish`, `ParseEvent`, `ParseTransition` and `ParseSubmit`, for the references. -/
def read (op : Op) (refs : List Ref) : Answer :=
  match op, refs with
  | .start, refs => if refs.length > 2 then .unsupported else
      match addAll {} refs with
      | some n => .kept n
      | none => .unsupported
  | _, [] => .kept {}
  | .finish, [r] => if r.kind = .checklist then .kept { checklist := some r.id } else .unsupported
  | .submit, _ => .malformed
  | _, _ => .unsupported

/-- How many references of one kind there are. -/
def count (k : Kind) (refs : List Ref) : Nat := refs.countP (·.kind = k)

theorem of_a_start (refs : List Ref) (n : Named) (h : read .start refs = .kept n) :
    refs.length ≤ 2 ∧ addAll {} refs = some n := by
  unfold read at h
  by_cases long : refs.length > 2
  · simp [long] at h
  · simp only [long, ite_false] at h
    refine ⟨by omega, ?_⟩
    cases e : addAll {} refs with
    | none => simp [e] at h
    | some m => simpa [e] using h

/-- An operation that is accepted keeps every reference that the phone wrote, and names nothing that the phone did not
write: no reference is left out in silence. -/
@[rule "B-BR-EMP-511"]
theorem no_reference_is_lost_or_invented (op : Op) (refs : List Ref) (n : Named) (h : read op refs = .kept n) :
    (∀ r ∈ refs, r.kind ≠ .other) ∧ (∀ id, n.checklist = some id ↔ ⟨.checklist, id⟩ ∈ refs) ∧
      (∀ id, n.mission = some id ↔ ⟨.mission, id⟩ ∈ refs) := by
  have small : (op = .start ∧ refs.length ≤ 2 ∧ addAll {} refs = some n) ∨ op ≠ .start := by
    by_cases s : op = .start
    · subst s; exact .inl ⟨rfl, of_a_start refs n h⟩
    · exact .inr s
  rcases small with ⟨-, short, all⟩ | s
  · match refs, short with
    | [], _ => simp [addAll] at all; subst all; simp
    | [⟨a, i⟩], _ => cases a <;> simp [addAll, add] at all <;> subst all <;> simp [eq_comm]
    | [⟨a, i⟩, ⟨b, j⟩], _ =>
      cases a <;> cases b <;> simp [addAll, add] at all <;> subst all <;> simp [eq_comm]
    | _ :: _ :: _ :: _, short => simp at short
  · match op, refs with
    | .start, _ => exact absurd rfl s
    | .finish, [] | .event, [] | .submit, [] => simp [read] at h; subst h; simp
    | .finish, [⟨a, i⟩] => cases a <;> simp [read] at h <;> subst h <;> simp [eq_comm]
    | .finish, _ :: _ :: _ | .event, _ :: _ | .submit, _ :: _ => simp [read] at h

/-- A start is accepted exactly with at most one checklist, at most one mission and nothing else, in any order. -/
@[rule "B-BR-EMP-511"]
theorem a_start_names_one_checklist_and_one_mission_at_most (refs : List Ref) :
    (∃ n, read .start refs = .kept n) ↔
      count .checklist refs ≤ 1 ∧ count .mission refs ≤ 1 ∧ count .other refs = 0 := by
  have total : ∀ l : List Ref, l.length = count .checklist l + count .mission l + count .other l := by
    intro l
    induction l with
    | nil => rfl
    | cons r rest ih =>
      obtain ⟨k, i⟩ := r
      simp only [count, List.countP_cons, List.length_cons] at ih ⊢
      cases k <;> simp <;> omega
  constructor
  · rintro ⟨n, h⟩
    obtain ⟨short, all⟩ := of_a_start refs n h
    match refs, short with
    | [], _ => simp [count]
    | [⟨a, i⟩], _ => cases a <;> simp [addAll, add] at all <;> simp [count]
    | [⟨a, i⟩, ⟨b, j⟩], _ => cases a <;> cases b <;> simp [addAll, add] at all <;> simp [count]
    | _ :: _ :: _ :: _, short => simp at short
  · rintro ⟨runs, missions, others⟩
    have short : refs.length ≤ 2 := by have := total refs; omega
    match refs, short with
    | [], _ => exact ⟨{}, rfl⟩
    | [⟨a, i⟩], _ => cases a <;> simp [count] at others <;> simp [read, addAll, add]
    | [⟨a, i⟩, ⟨b, j⟩], _ =>
      cases a <;> cases b <;> simp [count] at runs missions others <;> simp [read, addAll, add]
    | _ :: _ :: _ :: _, short => simp at short

/-- A finish names no mission, and the other operations of a trip name nothing at all. -/
@[rule "B-BR-EMP-511"]
theorem only_a_start_names_a_mission (op : Op) (refs : List Ref) (n : Named) (h : read op refs = .kept n) :
    (n.mission ≠ none → op = .start) ∧ (n.checklist ≠ none → op = .start ∨ op = .finish) := by
  cases op with
  | start => simp
  | finish =>
    match refs with
    | [] => simp [read] at h; subst h; simp
    | [⟨a, i⟩] => cases a <;> simp [read] at h; subst h; simp
    | _ :: _ :: _ => simp [read] at h
  | event => cases refs <;> simp [read] at h; subst h; simp
  | submit => cases refs <;> simp [read] at h; subst h; simp

/-! ### Cases -/

def Kind.code : Kind → String | checklist => "checklist_run" | mission => "mission" | other => "fueling"
def Op.code : Op → String | start => "START" | finish => "FINISH" | event => "EVENT" | submit => "SUBMIT"

def number : Option Nat → Json | none => (0 : Nat) | some n => n

def answerJson (state : String) (n : Named) : Json :=
  Json.mkObj [("answer", state), ("checklist", number n.checklist), ("mission", number n.mission)]

def Answer.json : Answer → Json
  | unsupported => answerJson "UNSUPPORTED" {}
  | malformed => answerJson "MALFORMED" {}
  | kept n => answerJson "KEPT" n

/-- Two checklists, two missions and one reference of another kind. -/
def known : List Ref := [⟨.checklist, 91⟩, ⟨.checklist, 92⟩, ⟨.mission, 93⟩, ⟨.mission, 94⟩, ⟨.other, 95⟩]

def refLists : List (List Ref) :=
  [[]] ++ known.map ([·]) ++ (known.flatMap fun a => (known.filter (· != a)).map fun b => [a, b]) ++
    [[⟨.checklist, 91⟩, ⟨.mission, 93⟩, ⟨.other, 95⟩], [⟨.checklist, 91⟩, ⟨.mission, 93⟩, ⟨.mission, 94⟩],
     [⟨.mission, 93⟩, ⟨.checklist, 91⟩, ⟨.checklist, 92⟩]]

def cases : Array Json := ([Op.start, .finish, .event, .submit].flatMap fun op => refLists.map fun refs =>
  vector (Json.mkObj [("op", op.code), ("refs", Json.arr (refs.map fun r =>
    Json.mkObj [("kind", r.kind.code), ("id", r.id)]).toArray)]) (read op refs).json).toArray

def vectors : List Vectors := [⟨"emp5/trip-reference", ["B-BR-EMP-511"], cases⟩]

end Abastevo.Emp5Reference
