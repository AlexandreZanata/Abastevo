import Abastevo.Kernel.Contract

/-! The page of the back office that shows which modules work (`docs/product/backoffice.md`). -/

namespace Abastevo.RestPanel

open Lean (Json toJson)

/-- A level is a word of the server; `other` is one that the page does not know yet. -/
inductive Level | healthy | degraded | broken | other
  deriving DecidableEq, Repr

namespace Level
def all : List Level := [healthy, degraded, broken, other]
def code : Level → String | healthy => "HEALTHY" | degraded => "DEGRADED" | broken => "BROKEN" | other => "STUCK"
end Level

/-- One module: its name in the case, its level and how many of its checks had no answer in the last look. -/
structure Module where
  name : Nat
  level : Level
  silent : Nat
  deriving DecidableEq, Repr

/-- `troubled`: the sort of the page is stable, so it puts the broken ones first and keeps the order of the rest. -/
def troubled (modules : List Module) : List Module :=
  let bad := modules.filter fun m => m.level ≠ .healthy
  bad.filter (·.level = .broken) ++ bad.filter fun m => m.level ≠ .broken

/-- Twenty minutes in milliseconds: three missed rounds of the worker. -/
def limit : Int := 20 * 60 * 1000

/-- `unwatched`: `age` is the time since the last look, or none when nobody has ever looked. -/
def unwatched : Option Int → Bool
  | none => true
  | some age => decide (age > limit)

/-- The first sentence of the page. -/
inductive Says | never | old | problems | nothingFound | works
  deriving DecidableEq, Repr
def Says.code : Says → String
  | never => "never" | old => "old" | problems => "problems" | nothingFound => "nothing found" | works => "works"

def silent (modules : List Module) : Nat := (modules.map (·.silent)).sum

/-- `summary`. -/
def says (age : Option Int) (modules : List Module) : Says :=
  if age = none then .never
  else if unwatched age then .old
  else if troubled modules ≠ [] then .problems
  else if silent modules > 0 then .nothingFound
  else .works

theorem mem_troubled (modules : List Module) (m : Module) :
    m ∈ troubled modules ↔ m ∈ modules ∧ m.level ≠ .healthy := by
  simp only [troubled, List.mem_append, List.mem_filter, decide_eq_true_eq]
  constructor
  · rintro (⟨h, _⟩ | ⟨h, _⟩) <;> exact h
  · intro h
    by_cases b : m.level = .broken
    · exact .inl ⟨h, b⟩
    · exact .inr ⟨h, b⟩

/-- Each module with a problem is listed, no other one is, and no broken module comes after one that is not broken. -/
@[rule "BO-118"]
theorem every_problem_is_listed_with_the_worst_first (modules : List Module) :
    (∀ m, m ∈ troubled modules ↔ m ∈ modules ∧ m.level ≠ .healthy) ∧
      (troubled modules).Pairwise fun a b => b.level = .broken → a.level = .broken := by
  refine ⟨mem_troubled modules, ?_⟩
  simp only [troubled, List.pairwise_append]
  refine ⟨?_, ?_, ?_⟩
  · rw [List.pairwise_iff_forall_sublist]; intro a b s _
    exact of_decide_eq_true (List.mem_filter.mp (s.subset (by simp : a ∈ [a, b]))).2
  · rw [List.pairwise_iff_forall_sublist]; intro a b s h
    have := of_decide_eq_true (List.mem_filter.mp (s.subset (by simp : b ∈ [a, b]))).2
    exact absurd h this
  · intro a ma b _ _
    exact of_decide_eq_true (List.mem_filter.mp ma).2

/-- The page says that everything works only when somebody looked in the last 20 minutes, no module has a problem and
every check had an answer. -/
@[rule "BO-118"]
theorem works_needs_a_fresh_look_without_a_gap (age : Option Int) (modules : List Module) :
    says age modules = .works ↔
      (∃ a, age = some a ∧ a ≤ limit) ∧ (∀ m ∈ modules, m.level = .healthy) ∧ silent modules = 0 := by
  have empty : troubled modules = [] ↔ ∀ m ∈ modules, m.level = .healthy := by
    rw [List.eq_nil_iff_forall_not_mem]
    constructor
    · intro h m i
      by_cases e : m.level = .healthy
      · exact e
      · exact absurd ((mem_troubled modules m).mpr ⟨i, e⟩) (h m)
    · intro h m i
      have := (mem_troubled modules m).mp i
      exact this.2 (h m this.1)
  cases age with
  | none => simp [says]
  | some a =>
    simp only [says, unwatched, reduceCtorEq, ite_false, Option.some.injEq, exists_eq_left', ← empty]
    by_cases o : a > limit
    · have : ¬ a ≤ limit := by omega
      simp [o, this]
    · have f : a ≤ limit := by omega
      by_cases t : troubled modules = []
      · by_cases s : silent modules > 0
        · have : silent modules ≠ 0 := by omega
          simp [o, t, s, this]
        · have : silent modules = 0 := by omega
          simp [o, f, t, this]
      · simp [o, t]

/-- Without a look in the last 20 minutes the page says that first, whatever the modules below show. -/
@[rule "BO-118"]
theorem an_old_look_is_said_first (age : Option Int) (modules : List Module) :
    (says age modules = .never ∨ says age modules = .old) ↔ ∀ a, age = some a → a > limit := by
  cases age with
  | none => simp [says]
  | some a =>
    by_cases o : a > limit
    · simp [says, unwatched, o]
    · simp only [says, unwatched, o]
      by_cases t : troubled modules = [] <;> by_cases s : silent modules > 0 <;> simp [t, s, o]

/-! ### Cases -/

def ages : List (Option Int) := [none, some 0, some (limit - 1), some limit, some (limit + 1), some (3 * limit),
  some (-60000)]

def sets : List (List (Level × Nat)) :=
  [] :: (Level.all.flatMap fun l => [[(l, 0)], [(l, 2)]]) ++
    [[(.degraded, 0), (.broken, 0)], [(.broken, 0), (.degraded, 0)], [(.healthy, 0), (.healthy, 0)],
     [(.healthy, 1), (.healthy, 1)], [(.other, 0), (.broken, 1)],
     [(.degraded, 0), (.healthy, 0), (.broken, 0), (.other, 3), (.broken, 0), (.degraded, 0)]]

def page : Vectors where
  name := "rest/module-page"
  rules := ["BO-118"]
  cases := (ages.flatMap fun age => sets.map fun set =>
    let modules := set.zipIdx.map fun ((level, silent), i) => (⟨i, level, silent⟩ : Module)
    vector (Json.mkObj [("age", toJson age), ("modules", toJson (modules.map fun m =>
        Json.mkObj [("level", toJson m.level.code), ("silent", toJson m.silent)]))])
      (Json.mkObj [("says", toJson (says age modules).code), ("problems",
        toJson ((troubled modules).map (·.name)))])).toArray

def vectors : List Vectors := [page]

end Abastevo.RestPanel
