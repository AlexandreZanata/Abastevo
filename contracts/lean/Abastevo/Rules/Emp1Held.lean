import Abastevo.Rules.Emp2Intake

/-! What the clock of a phone can and cannot do for a reading that arrives late (`docs/enterprise/contract.md`,
B-BR-EMP-160). The model and its cases are those of `Emp2Intake`. -/

namespace Abastevo.Emp1Held

open Emp2Intake

theorem base_answer (r : Rule) (declared received : Int) (held : List Held) (assigned : Option (List Span))
    (x : Answer) (label : x ≠ .heldByDisposal) (hold : x ≠ .held) :
    classify r declared received held assigned = x ↔
      disposition declared received (held.flatMap (·.covers r assigned false))
        (held.any (·.unsupported r assigned received)) = x := by
  unfold classify
  dsimp only
  split
  · rename_i both; rw [both.1]
    exact ⟨fun h => absurd h.symm label, fun h => absurd h.symm hold⟩
  · rfl

/-- A right that nobody gave before the receipt stays refused whatever instant the phone declares, and a reading that
applies for one declared instant had the right at the receipt itself: a declared clock never gives a right. -/
@[rule "B-BR-EMP-160"]
theorem a_declared_clock_never_gives_a_right (r : Rule) (declared received : Int) (held : List Held)
    (assigned : Option (List Span)) :
    (classify r declared received held assigned = .forbidden → ∀ other,
      classify r other received held assigned = .forbidden) ∧
    (classify r declared received held assigned = .apply → ∃ h ∈ held, h.gives r assigned false received) := by
  constructor
  · intro h other
    rw [base_answer _ _ _ _ _ _ (by decide) (by decide)] at h ⊢
    exact (forbidden_iff_never _ _ _ _).1.mpr ((forbidden_iff_never _ _ _ _).1.mp h)
  · exact fun h => (a_fact_is_applied_only_under_an_uninterrupted_right r declared received held assigned).mp h received
      (by omega) (by omega)

/-- A right that was in force and is gone at the receipt allows a hold and nothing else, also when the phone declares
an instant after the end: the reading is neither applied nor refused. -/
@[rule "B-BR-EMP-160"]
theorem a_former_right_allows_only_a_hold (r : Rule) (declared received : Int) (held : List Held)
    (assigned : Option (List Span)) (h : Held) (mem : h ∈ held) (p : Period) (once : p ∈ h.covers r assigned false)
    (began : p.start ≤ received) (gone : ∀ g ∈ held, ¬ g.gives r assigned false received) :
    classify r declared received held assigned = .held ∨
      classify r declared received held assigned = .heldByDisposal := by
  have some_ : ¬ ∀ q ∈ held.flatMap (·.covers r assigned false), received < q.start := fun all => by
    have := all p (List.mem_flatMap.mpr ⟨h, mem, once⟩)
    omega
  have base := base_answer r declared received held assigned
  have never := forbidden_iff_never declared received (held.flatMap (·.covers r assigned false))
    (held.any (·.unsupported r assigned received))
  cases a : classify r declared received held assigned with
  | held => exact Or.inl rfl
  | heldByDisposal => exact Or.inr rfl
  | apply =>
    obtain ⟨g, hg, gives⟩ := (a_declared_clock_never_gives_a_right r declared received held assigned).2 a
    exact absurd gives (gone g hg)
  | forbidden => exact absurd (never.1.mp ((base _ (by decide) (by decide)).mp a)).2 some_
  | unavailable => exact absurd (never.2.mp ((base _ (by decide) (by decide)).mp a)).2 some_

/-- The cases that run against the code are those of `emp2/intake-right`. -/
def vectors : List Vectors := []

end Abastevo.Emp1Held
