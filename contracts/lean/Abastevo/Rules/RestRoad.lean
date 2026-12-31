import Abastevo.Kernel.Contract

/-! The toll pages of a state name the sources that its data has (`docs/product/landing/content.md`). -/

namespace Abastevo.RestRoad

open Lean (Json toJson)

/-- How ANTT is behind one toll of the file: it is not, its price is of the table of ANTT, or its plaza is of the
list. -/
inductive Origin | map | price | list
  deriving DecidableEq, Repr
def Origin.code : Origin → String | map => "map" | price => "price" | list => "list"

/-- A toll; nobody identified its state, or its operator, when the field is none. -/
structure Toll where
  state : Option String
  operator : Option String
  origin : Origin
  deriving DecidableEq, Repr

def Toll.listed (t : Toll) : Bool := decide (t.origin ≠ .map)

/-- `concessions`: the table of ANTT covers a concession when one of its tolls anywhere in the file is of ANTT. -/
def covers (file : List Toll) (operator : String) : Bool :=
  file.any fun t => t.listed && decide (t.operator = some operator)

/-- `loadRoadData(...).states[...].antt`. -/
def antt (file : List Toll) (state : String) : Bool :=
  file.any fun t => decide (t.state = some state) && (t.listed || t.operator.any (covers file))

theorem covers_iff (file : List Toll) (operator : String) :
    covers file operator = true ↔ ∃ t ∈ file, t.origin ≠ .map ∧ t.operator = some operator := by
  simp [covers, Toll.listed]

/-- ANTT is a source of a state exactly when the file has, in that state, a plaza of its list, a price of its table or a
toll of a concession that the table covers. -/
@[rule "B-BR-LH12-07"]
theorem antt_is_named_only_with_data_of_antt (file : List Toll) (state : String) :
    antt file state = true ↔ ∃ t ∈ file, t.state = some state ∧
      (t.origin ≠ .map ∨ ∃ operator, t.operator = some operator ∧
        ∃ s ∈ file, s.origin ≠ .map ∧ s.operator = some operator) := by
  simp only [antt, List.any_eq_true, Bool.and_eq_true, decide_eq_true_eq, Bool.or_eq_true]
  constructor
  · rintro ⟨t, m, s, h⟩
    refine ⟨t, m, s, ?_⟩
    rcases h with h | h
    · exact .inl (by simpa [Toll.listed] using h)
    · cases o : t.operator with
      | none => rw [o] at h; cases h
      | some operator => rw [o] at h; exact .inr ⟨operator, rfl, (covers_iff file operator).mp h⟩
  · rintro ⟨t, m, s, h⟩
    refine ⟨t, m, s, ?_⟩
    rcases h with h | ⟨operator, o, h⟩
    · exact .inl (by simpa [Toll.listed] using h)
    · exact .inr (by rw [o]; exact (covers_iff file operator).mpr h)

/-- A toll that only the map gives changes no other state: it never brings the name of ANTT there. -/
@[rule "B-BR-LH12-07"]
theorem a_toll_of_the_map_changes_no_other_state (file : List Toll) (extra : Toll) (state : String)
    (map : extra.origin = .map) (away : extra.state ≠ some state) : antt (extra :: file) state = antt file state := by
  rw [Bool.eq_iff_iff, antt_is_named_only_with_data_of_antt, antt_is_named_only_with_data_of_antt]
  constructor
  · rintro ⟨t, m, s, h⟩
    rcases List.mem_cons.mp m with rfl | m
    · exact absurd s away
    · refine ⟨t, m, s, h.imp id ?_⟩
      rintro ⟨operator, o, u, mu, l, e⟩
      rcases List.mem_cons.mp mu with rfl | mu
      · exact absurd map l
      · exact ⟨operator, o, u, mu, l, e⟩
  · rintro ⟨t, m, s, h⟩
    refine ⟨t, .tail _ m, s, h.imp id ?_⟩
    rintro ⟨operator, o, u, mu, l, e⟩
    exact ⟨operator, o, u, .tail _ mu, l, e⟩

/-! ### Cases -/

def tolls : List Toll := [some "SP", some "BA", none].flatMap fun state =>
  [none, some "norte", some "sul"].flatMap fun operator => [Origin.map, .price, .list].map fun origin =>
    ⟨state, operator, origin⟩

def others : List Toll := [⟨some "BA", some "norte", .map⟩, ⟨some "BA", some "norte", .price⟩, ⟨none, some "norte",
  .list⟩,
  ⟨some "PE", some "sul", .map⟩, ⟨some "PE", none, .list⟩]

def files : List (List Toll) := (tolls.map fun t => [t]) ++ (tolls.flatMap fun t => others.map fun u => [t, u]) ++
  [[⟨some "SP", some "norte", .map⟩, ⟨some "BA", some "sul", .map⟩, ⟨some "PE", some "sul", .price⟩],
   [⟨some "PE", some "sul", .price⟩, ⟨some "BA", some "sul", .map⟩, ⟨some "SP", some "norte", .map⟩]]

def sources : Vectors where
  name := "rest/toll-sources"
  rules := ["B-BR-LH12-07"]
  cases := (files.map fun file =>
    let states := (file.filterMap (·.state)).eraseDups
    vector (toJson (file.map fun t => Json.mkObj [("uf", toJson t.state), ("operator", toJson t.operator),
        ("origin", toJson t.origin.code)]))
      (Json.mkObj (states.map fun s => (s, toJson (antt file s))))).toArray

def vectors : List Vectors := [sources]

end Abastevo.RestRoad
