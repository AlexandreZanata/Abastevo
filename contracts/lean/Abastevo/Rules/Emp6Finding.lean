import Abastevo.Rules.Emp5Insight
import Abastevo.Rules.Emp6Fleet

/-! The limits of the findings and who answers one (`docs/enterprise/contract.md`, B-BR-EMP-665 and 670). The facts,
the ranges and the decision are those of `Emp5Insight`. -/

namespace Abastevo.Emp6Finding

open Lean
open Emp5Insight (limits settingsOk refuse State)
open Emp6Fleet (ordered ordered_keeps)

/-- `DefaultFindingSettings`, in the order of the limits. -/
def defaults : List Int := [30, 150, 5, 20, 1, 1, 5, 1000, 7]

/-- What a person reads before changing anything: the name, the value and the accepted range of each limit. -/
def shown (values : List Int) : List (String × Int × Int × Int) :=
  (limits.zip values).map fun (l, v) => (l.1, v, l.2.1, l.2.2)

/-- Values are saved exactly when each one is inside the range that the person read beside it. -/
@[rule "B-BR-EMP-670"]
theorem what_is_saved_is_inside_the_range_shown (values : List Int) (all : values.length = limits.length) :
    settingsOk values = true ↔ ∀ r ∈ shown values, r.2.2.1 ≤ r.2.1 ∧ r.2.1 ≤ r.2.2.2 := by
  simp only [settingsOk, shown, all, List.all_eq_true, List.mem_map, forall_exists_index, and_imp, Bool.and_eq_true,
    decide_eq_true_eq, true_and, BEq.rfl]
  constructor
  · rintro h r ⟨l, v⟩ m rfl
    have := h (l, v) m
    simpa using this
  · intro h x m
    have := h _ x m rfl
    simpa using this

/-- Before any change the person reads the documented values, and they can be saved as they are. -/
@[rule "B-BR-EMP-670"]
theorem the_defaults_can_be_saved_as_they_are :
    settingsOk defaults = true ∧ (shown defaults).map (·.1) = limits.map (·.1) := by decide

def types : List String := ["FT-001", "FT-002", "FT-003", "FT-004", "FT-005", "FT-006"]

/-- `EnabledFindingTypes`: no choice means every type. -/
def enabled (chosen : List String) : Option (List String) :=
  if chosen = [] then some types else ordered types chosen

/-- The types that run are exactly the chosen ones: an unknown one refuses the whole change, and none is added. -/
@[rule "B-BR-EMP-670"]
theorem only_the_chosen_types_run (chosen running : List String) (some_ : chosen ≠ [])
    (h : enabled chosen = some running) : (∀ t, t ∈ running ↔ t ∈ chosen) ∧ ∀ t ∈ chosen, t ∈ types := by
  simp only [enabled, some_, ite_false] at h
  exact ordered_keeps _ _ _ (by decide) h

/-- A type written twice refuses the change as well. -/
@[rule "B-BR-EMP-670"]
theorem a_repeated_type_is_refused (chosen : List String) (twice : ¬chosen.Nodup) : enabled chosen = none := by
  have some_ : chosen ≠ [] := by rintro rfl; exact twice .nil
  cases h : enabled chosen with
  | none => rfl
  | some running =>
    exfalso
    simp only [enabled, some_, ite_false] at h
    have same := ordered_keeps _ _ _ (by decide) h
    have long : running.length = chosen.length ∧ running.Nodup := by
      unfold ordered at h
      simp only at h
      split at h
      · rename_i e
        simp only [Option.some.injEq] at h
        subst h
        exact ⟨e, (by decide : types.Nodup).sublist List.filter_sublist⟩
      · cases h
    exact twice (nodup_of_covered chosen running long.2 (fun t m => (same.1 t).mp m) (by omega))
where
  /-- A list that is no longer than its different members has no repeated one. -/
  nodup_of_covered (chosen running : List String) (once : running.Nodup) (inside : ∀ t ∈ running, t ∈ chosen)
      (long : chosen.length ≤ running.length) : chosen.Nodup := by
    induction chosen generalizing running with
    | nil => exact .nil
    | cons c rest ih =>
      have here : c ∈ running := Emp6Fleet.inside_and_as_long running (c :: rest) once inside long c (by simp)
      have less : (running.erase c).length = running.length - 1 := List.length_erase_of_mem here
      have others : ∀ t ∈ running.erase c, t ∈ rest := fun t m => by
        have ⟨other, was⟩ := (List.Nodup.mem_erase_iff once).mp m
        rcases List.mem_cons.mp (inside t was) with e | e
        · exact absurd e other
        · exact e
      simp only [List.length_cons] at long
      refine List.nodup_cons.mpr ⟨fun again => ?_, ih _ (once.erase c) others (by omega)⟩
      have back := Emp6Fleet.inside_and_as_long (running.erase c) rest (once.erase c) others (by omega) c again
      exact ((List.Nodup.mem_erase_iff once).mp back).1 rfl

/-- Whoever has a part in the record never answers its finding, and nobody answers one without writing why. -/
@[rule "B-BR-EMP-665"]
theorem a_finding_is_answered_by_another_person_in_writing (s : State) (author actor : Nat) (reasoned : Bool)
    (h : refuse s author actor reasoned = none) :
    s.closed = false ∧ (author = 0 ∨ author ≠ actor) ∧ reasoned = true := by
  unfold refuse at h
  split at h
  · cases h
  · split at h
    · cases h
    · rename_i open_ other
      split at h
      · cases h
      · rename_i why
        refine ⟨by simpa using open_, ?_, by simpa using why⟩
        by_cases z : author = 0
        · exact .inl z
        · exact .inr fun same => other ⟨z, same⟩

/-! ### Cases for the code -/

def shownCases : Array Json :=
  let one (values : List Int) := vector (toJson values)
    (Json.arr ((shown values).map fun (n, v, a, b) => toJson [n, toString v, toString a, toString b]).toArray)
  #[one defaults, one [5, 80, 0, 10, 0, 0, 1, 0, 0], one [1440, 200, 20, 50, 5, 7, 30, 50000, 90],
    one [1, 2, 3, 4, 5, 6, 7, 8, 9]]

def typeCases : Array Json :=
  let pairs := types.flatMap fun a => types.map fun b => [a, b]
  ((pairs ++ types.map (fun a => [a]) ++ [[], types, types.reverse, types ++ ["FT-001"], ["FT-007"], ["ft-001"], [""],
    ["FT-001", "FT-007"], ["FT-004", "FT-003", "FT-002", "FT-001"]]).map fun c =>
      vector (toJson c) (toJson (enabled c))).toArray

def vectors : List Vectors :=
  [ ⟨"emp6/finding-limits", ["B-BR-EMP-670"], shownCases⟩, ⟨"emp6/finding-types", ["B-BR-EMP-670"], typeCases⟩ ]

end Abastevo.Emp6Finding
