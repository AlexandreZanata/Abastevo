import Abastevo.Kernel.Contract

/-! The stored list of the contributors of the repository (`docs/product/admin-tiers.md`, CTB-01).
Times are seconds. -/

namespace Abastevo.DefenseSnapshot

open Lean

/-- `full` is the list with every commit; the other one is the shorter list that GitHub offers while it calculates. -/
structure Snapshot where
  full : Bool
  people : Nat
  taken : Int
  deriving DecidableEq, Repr

structure Cache where
  now : Int := 0
  stored : Option Snapshot := none
  /-- The end of the last question of this process. -/
  asked : Option Int := none
  deriving DecidableEq, Repr

/-- What GitHub answers; `unsaved` is a full list that the database refuses. -/
inductive Answer | fails | full (people : Nat) | short (people : Nat) | unsaved (people : Nat)
  deriving DecidableEq, Repr

structure Read where
  wait : Nat
  /-- The administrator asks for a new list. -/
  refresh : Bool := false
  /-- The public page is of use only with somebody in the list. -/
  people : Bool := false
  answer : Answer := .fails
  deriving DecidableEq, Repr

/-- What the reader gets: the list, or nothing (`503`). -/
structure Shown where
  list : Option Snapshot
  stale : Bool := false
  asked : Bool := false
  deriving DecidableEq, Repr

def usable (c : Cache) (r : Read) : Bool :=
  match c.stored with | none => false | some s => !r.people || decide (0 < s.people)
def life (s : Snapshot) (r : Read) : Int := if r.refresh then 60 else if s.full then 3600 else 300
def fresh (c : Cache) (r : Read) (now : Int) : Bool :=
  usable c r && match c.stored with | none => false | some s => decide (now - s.taken < life s r)
def pause (c : Cache) (r : Read) : Int := if r.refresh = true ∨ usable c r = false then 60 else 300
def due (c : Cache) (r : Read) (now : Int) : Bool :=
  match c.asked with | none => true | some a => decide (pause c r ≤ now - a)

/-- `keepsFullList`: the full list of the last day is better than a shorter one. -/
def keeps (c : Cache) (now : Int) : Bool :=
  match c.stored with | none => false | some s => s.full && decide (0 < s.people) && decide (now - s.taken < 86400)

def old (c : Cache) (asked : Bool) : Shown := ⟨c.stored, c.stored.isSome, asked⟩

/-- `Service.fetchSnapshot`. -/
def step (c : Cache) (r : Read) : Cache × Shown :=
  let now := c.now + r.wait
  if fresh c r now = true then ({ c with now }, ⟨c.stored, false, false⟩)
  else if due c r now = false then ({ c with now }, old c false)
  else
    let kept : Cache := { c with now, asked := some now }
    let save (s : Snapshot) : Cache × Shown := ({ kept with stored := some s }, ⟨some s, false, true⟩)
    match r.answer with
    | .fails => (kept, old c true)
    | .unsaved _ => (kept, ⟨none, false, true⟩)
    | .full n => save ⟨true, n, now⟩
    | .short n => if keeps c now = true then (kept, old c true) else save ⟨false, n, now⟩

theorem step_now (c : Cache) (r : Read) : (step c r).1.now = c.now + r.wait := by
  unfold step
  simp only
  repeat' split
  all_goals rfl

theorem step_asked (c : Cache) (r : Read) : ((step c r).2.asked = true → (step c r).1.asked = some (c.now + r.wait) ∧
    due c r (c.now + r.wait) = true ∧ fresh c r (c.now + r.wait) = false) ∧
    ((step c r).2.asked = false → (step c r).1.asked = c.asked) := by
  unfold step
  simp only
  split
  · simp
  · rename_i a
    split
    · simp [old]
    · rename_i b
      have f : fresh c r (c.now + r.wait) = false := by simpa using a
      have d : due c r (c.now + r.wait) = true := by simpa using b
      repeat' split
      all_goals simp [old, f, d]

/-- The times of all questions to GitHub in a history. -/
def questions (c : Cache) : List Read → List Int
  | [] => []
  | r :: rest => (if (step c r).2.asked then [c.now + r.wait] else []) ++ questions (step c r).1 rest

/-- Whatever happens — many readers, an administrator who insists, a GitHub that fails — there is a minute between two
questions of one server. -/
@[rule "CTB-01"]
theorem a_minute_between_two_questions (reads : List Read) (c : Cache) :
    (∀ t ∈ questions c reads, ∀ a, c.asked = some a → a + 60 ≤ t) ∧
      (questions c reads).Pairwise (fun a b => a + 60 ≤ b) := by
  induction reads generalizing c with
  | nil => simp [questions]
  | cons r rest ih =>
    have next := ih (step c r).1
    have q := step_asked c r
    unfold questions
    cases asked : (step c r).2.asked with
    | false =>
      have e := q.2 asked
      rw [e] at next
      simpa using next
    | true =>
      have e := q.1 asked
      rw [e.1] at next
      simp only [ite_true, List.singleton_append, List.mem_cons, List.pairwise_cons]
      have first : ∀ a, c.asked = some a → a + 60 ≤ c.now + r.wait := by
        intro a h
        have d := e.2.1
        simp only [due, h, decide_eq_true_eq] at d
        have : 60 ≤ pause c r := by unfold pause; split <;> decide
        omega
      refine ⟨fun t m a h => ?_, fun t m => next.1 t m _ rfl, next.2⟩
      rcases m with rfl | m
      · exact first a h
      · have := first a h
        have := next.1 t m _ rfl
        omega

/-- A reader who is not the administrator waits longer: five minutes between two questions once there is a list, and a
full list is not asked for again in its first hour. -/
@[rule "CTB-01"]
theorem readers_ask_less (c : Cache) (r : Read) (s : Snapshot) (reader : r.refresh = false) (h : c.stored = some s)
    (somebody : 0 < s.people) (asked : (step c r).2.asked = true) :
    (∀ a, c.asked = some a → a + 300 ≤ c.now + r.wait) ∧ (s.full = true → s.taken + 3600 ≤ c.now + r.wait) ∧
      s.taken + 300 ≤ c.now + r.wait := by
  have e := (step_asked c r).1 asked
  have u : usable c r = true := by simp [usable, h, somebody]
  refine ⟨fun a k => ?_, ?_⟩
  · have d := e.2.1
    simp only [due, k, pause, reader, u, decide_eq_true_eq] at d
    simp at d; omega
  · have f := e.2.2
    simp only [fresh, u, h, life, reader, Bool.true_and, decide_eq_false_iff_not] at f
    cases full : s.full <;> simp [full] at f ⊢ <;> omega

/-- While GitHub calculates it offers a shorter list. It never takes the place of a full list of the last 24 hours. -/
@[rule "CTB-01"]
theorem a_short_list_never_replaces_a_full_one (c : Cache) (r : Read) (s : Snapshot) (h : c.stored = some s)
    (full : s.full = true) (somebody : 0 < s.people) (day : c.now + r.wait < s.taken + 86400) :
    ∃ after, (step c r).1.stored = some after ∧ after.full = true ∧ (after = s ∨ after.taken = c.now + r.wait) := by
  have k : keeps c (c.now + r.wait) = true := by simp [keeps, h, full, somebody]; omega
  unfold step
  simp only [k, ite_true]
  repeat' split
  all_goals first
    | exact ⟨s, h, full, Or.inl rfl⟩
    | exact ⟨_, rfl, rfl, Or.inr rfl⟩

/-- A list that was stored is never lost, and a question that fails gives the reader that list, marked as old. -/
@[rule "CTB-01"]
theorem the_stored_list_answers_a_failure (c : Cache) (r : Read) (s : Snapshot) (h : c.stored = some s) :
    (step c r).1.stored.isSome = true ∧
      (r.answer = .fails → (step c r).1.stored = some s ∧ (step c r).2.list = some s ∧
        ((step c r).2.asked = true → (step c r).2.stale = true)) := by
  unfold step
  simp only
  constructor
  · repeat' split
    all_goals simp [h]
  · intro f
    rw [f]
    split
    · simp [h]
    · split <;> simp [old, h]

/-! ### Cases for the code -/

def Answer.json : Answer → List (String × Json)
  | .fails => [("answer", "fails"), ("found", 0)]
  | .full n => [("answer", "full"), ("found", n)]
  | .short n => [("answer", "short"), ("found", n)]
  | .unsaved n => [("answer", "unsaved"), ("found", n)]

def Read.json (r : Read) : Json :=
  Json.mkObj ([("wait", (r.wait : Json)), ("refresh", r.refresh), ("people", r.people)] ++ r.answer.json)

def Shown.json (s : Shown) : Json := Json.mkObj
  [("found", s.list.isSome), ("full", (s.list.map Snapshot.full).getD false),
    ("people", (s.list.map Snapshot.people).getD 0),
    ("stale", s.stale), ("asked", s.asked)]

def shown (c : Cache) : List Read → List Shown
  | [] => []
  | r :: rest => (step c r).2 :: shown (step c r).1 rest

def answers : List Answer := [.fails, .full 3, .short 1, .full 0, .short 0, .unsaved 2]
def waits : List Nat := [0, 1, 59, 60, 61, 239, 240, 299, 300, 301, 3299, 3300, 3599, 3600, 82800, 86399, 86400]

def written : List (List Read) :=
  answers.flatMap fun first => [true, false].flatMap fun people =>
    [ (waits.map fun w => { wait := w, people, answer := .short 1 }),
      [{ wait := 0, people, answer := first }, { wait := 59, people, answer := .full 3 },
        { wait := 1, people, answer := .full 3 }, { wait := 299, people, answer := .short 1 },
        { wait := 1, people, answer := .short 1 }, { wait := 3300, people, answer := .short 1 },
        { wait := 299, people, answer := .full 4 }, { wait := 1, people, answer := .fails },
        { wait := 59, refresh := true, people, answer := .full 5 },
        { wait := 1, refresh := true, people, answer := .full 5 }],
      [{ wait := 0, people, answer := .full 3 }, { wait := 60, refresh := true, people, answer := first },
        { wait := 59, refresh := true, people, answer := .full 2 }, { wait := 1, people, answer := .full 2 },
        { wait := 86278, people, answer := .fails }, { wait := 1, refresh := true, people, answer := .short 1 },
        { wait := 60, refresh := true, people, answer := .short 1 }, { wait := 300, people, answer := .full 6 }],
      [{ wait := 0, people, answer := .full 3 }, { wait := 86400, people, answer := first },
        { wait := 60, people, answer := .short 2 }, { wait := 240, people, answer := .fails },
        { wait := 300, people, answer := .full 2 }] ]

/-- Histories that nobody chose. -/
def random (seed : Nat) (length : Nat) : List Read :=
  (List.range length).map fun i =>
    let n := (seed * 7919 + i * 104729 + seed * i * 31) % 100003
    { wait := waits.getD (n % 17) 0, refresh := n / 17 % 3 == 0, people := n / 51 % 2 == 0,
      answer := answers.getD (n / 102 % 6) .fails }

def cases : Array Json :=
  ((written ++ (List.range 40).map fun seed => random (seed + 1) 12).map fun reads =>
    vector (.arr (reads.map Read.json).toArray) (.arr ((shown {} reads).map Shown.json).toArray)).toArray

def vectors : List Vectors := [⟨"defense/contributor-list", ["CTB-01"], cases⟩]

end Abastevo.DefenseSnapshot
