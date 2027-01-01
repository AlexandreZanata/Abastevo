import Abastevo.Rules.CoreFleet

/-! Price comparisons and findings of a company (`docs/enterprise/contract.md`, B-BR-EMP-581 to 583). The comparison is
the one of `CoreFleet`. -/

namespace Abastevo.Emp5Insight

open Lean
open CoreFleet (Comparison conditions)

/-! ### A paid price against a reference (B-BR-EMP-581) -/

/-- Two prices are compared exactly when the reference is of the same product, unit and known payment condition, is
recent, has a place and, when it is of a city, comes from enough stations. In every other case there is no amount. -/
@[rule "B-BR-EMP-581"]
theorem an_amount_is_given_only_for_a_like_reference (c : Comparison) :
    (∃ r, CoreFleet.compare c = .ok r) ↔ (∃ p,
        c.reference = some p ∧ p ≠ 0) ∧ c.sameProduct = true ∧ c.sameUnit = true ∧
      c.place = true ∧ c.age ≤ c.maxAge ∧ (c.city = true → c.minStations ≤ c.stations) ∧ c.condition ∈ conditions ∧
      c.condition = c.referenceCondition := by
  constructor
  · rintro ⟨r, h⟩
    unfold CoreFleet.compare at h
    split at h
    · simp at h
    · rename_i price is
      repeat' split at h
      all_goals first | (simp at h; done) | skip
      rename_i a b s l k m
      refine ⟨⟨price, is, by omega⟩, by simp_all, by simp_all, by simp_all, by omega, fun city => ?_, ?_, ?_⟩
      · have : ¬ c.stations < c.minStations := fun low => l ⟨city, low⟩
        omega
      · exact Classical.not_not.mp fun no => k (.inl no)
      · exact Classical.not_not.mp m
  · rintro ⟨⟨p, is, some_⟩, x, y, z, a, s, k, m⟩
    have l : ¬(c.city = true ∧ c.stations < c.minStations) := fun ⟨city, low⟩ => by have := s city; omega
    have k' : ¬(c.condition ∉ conditions ∨ c.referenceCondition ∉ conditions) := by rw [← m]; simp [k]
    refine ⟨(CoreFleet.halfUp (c.quantity * p) 10000, (c.paid : Int) - CoreFleet.halfUp (c.quantity * p) 10000), ?_⟩
    unfold CoreFleet.compare
    have same : ¬(c.condition ≠ c.referenceCondition) := fun no => no m
    have recent : ¬ c.maxAge < c.age := by omega
    simp only [is, some_, x, y, z, Bool.true_eq_false, or_false, ite_false, l, k', same, recent]

/-! ### The limits that a company may choose (B-BR-EMP-582) -/

/-- The nine thresholds with the least and the greatest value, in the order of `FindingSettings.Limits`. -/
def limits : List (String × Int × Int) :=
  [("duplicate_window_minutes", 5, 1440), ("max_speed_kmh", 80, 200), ("tank_tolerance_percent", 0, 20),
    ("outlier_threshold_percent", 10, 50), ("doc_quantity_tolerance_percent", 0, 5), ("doc_date_tolerance_days", 0, 7),
    ("price_threshold_percent", 1, 30), ("price_min_diff_cents", 0, 50000), ("late_entry_days", 0, 90)]

/-- `FindingSettings.Validate`. -/
def settingsOk (values : List Int) : Bool :=
  values.length == limits.length && (limits.zip values).all fun ((_, low, high), v) => decide (low ≤ v ∧ v ≤ high)

/-! ### The detectors -/

inductive Severity | low | medium | high
  deriving DecidableEq, Repr

def Severity.rank : Severity → Nat | low => 1 | medium => 2 | high => 3

inductive Facts
  | duplicate (minutes window : Int) (sameKey : Bool)
  | meter (decreased : Bool) (metres seconds speed : Int) (hours : Bool)
  | tank (quantity capacity tolerance : Int) (incompatible : Bool)
  | consumption (baseMetres baseFuel metres fuel threshold : Int)
  | document (recorded read : Int) (issuer : Bool)
  | price (paid reference difference threshold least : Int)
  deriving DecidableEq, Repr

def apart (a b : Int) : Int := (a - b).natAbs

/-- `EvaluateFT001` to `EvaluateFT006`: nothing, or a finding to review with its severity. -/
def detect : Facts → Option Severity
  | .duplicate minutes window sameKey =>
    if sameKey = false ∧ window < minutes then none else some (if sameKey then .high else .medium)
  | .meter decreased metres seconds speed hours =>
    let fast := decide (0 < seconds) && decide (0 < metres) && decide (speed * 1000 * seconds < metres * 3600)
    if decreased || fast || hours then some .medium else none
  | .tank quantity capacity tolerance incompatible =>
    if incompatible then some .high
    else if capacity ≤ 0 ∨ quantity ≤ capacity * (100 + tolerance) / 100 then none
    else some (if capacity * 120 < quantity * 100 then .high else .medium)
  | .consumption baseMetres baseFuel metres fuel threshold =>
    if baseMetres ≤ 0 ∨ baseFuel ≤ 0 ∨ metres ≤ 0 ∨ fuel ≤ 0 then none
    else
      let far := apart (metres * baseFuel) (fuel * baseMetres) * 100
      if far ≤ fuel * baseMetres * threshold then none
      else some (if fuel * baseMetres * (threshold * 2) < far then .high else .medium)
  | .document recorded read issuer =>
    if issuer = false ∧ apart recorded read ≤ 1 then none
    else some (if issuer = true ∨ (0 < recorded ∧ recorded * 5 < apart recorded read * 100) then .high else .medium)
  | .price paid reference difference threshold least =>
    if paid ≤ 0 ∨ reference ≤ 0 ∨ difference < least ∨ paid * 100 ≤ reference * (100 + threshold) then none
    else some (if reference * 120 ≤ paid * 100 then .high else if reference * 110 ≤ paid * 100 then .medium else .low)

/-- The same facts read with more tolerant limits. -/
def looser : Facts → Facts → Prop
  | .duplicate m w k, .duplicate m' w' k' => m = m' ∧ k = k' ∧ w' ≤ w
  | .meter d m s v h, .meter d' m' s' v' h' => d = d' ∧ m = m' ∧ s = s' ∧ h = h' ∧ v ≤ v'
  | .tank q c t i, .tank q' c' t' i' => q = q' ∧ c = c' ∧ i = i' ∧ t ≤ t'
  | .consumption a b m f t, .consumption a' b' m' f' t' => a = a' ∧ b = b' ∧ m = m' ∧ f = f' ∧ t ≤ t'
  | .price p r d t l, .price p' r' d' t' l' => p = p' ∧ r = r' ∧ d = d' ∧ t ≤ t' ∧ l ≤ l'
  | _, _ => False

/-- A more tolerant company never sees a finding that a stricter one does not see: no combination of limits makes an
alert out of facts that were in order. -/
@[rule "B-BR-EMP-582"]
theorem more_tolerance_never_adds_a_finding (a b : Facts) (h : looser a b) (quiet : detect a = none) :
    detect b = none := by
  cases a <;> cases b <;> simp only [looser] at h
  case duplicate =>
    obtain ⟨rfl, rfl, w⟩ := h
    simp only [detect] at quiet ⊢
    split at quiet
    · rename_i c; simp only [ite_eq_left_iff, not_and, reduceCtorEq, imp_false, Classical.not_imp]
      exact ⟨c.1, by omega⟩
    · simp at quiet
  case meter =>
    rename_i d m s v hh d' m' s' v' hh'
    obtain ⟨rfl, rfl, rfl, rfl, w⟩ := h
    simp only [detect] at quiet ⊢
    have slow : ¬ v * 1000 * s < m * 3600 ∨ s ≤ 0 ∨ m ≤ 0 → ¬ v' * 1000 * s < m * 3600 ∨ s ≤ 0 ∨ m ≤ 0 := by
      rintro (x | x | x)
      · by_cases p : s ≤ 0
        · exact .inr (.inl p)
        · have : v * 1000 * s ≤ v' * 1000 * s := Int.mul_le_mul_of_nonneg_right (by omega) (by omega)
          exact .inl (by omega)
      · exact .inr (.inl x)
      · exact .inr (.inr x)
    by_cases f : v * 1000 * s < m * 3600 ∧ 0 < s ∧ 0 < m
    · simp [f] at quiet
    · have g := slow (by omega)
      have g' : (decide (0 < s) && decide (0 < m) && decide (v' * 1000 * s < m * 3600)) = false := by
        simp only [Bool.and_eq_false_iff, decide_eq_false_iff_not]; omega
      have f' : (decide (0 < s) && decide (0 < m) && decide (v * 1000 * s < m * 3600)) = false := by
        simp only [Bool.and_eq_false_iff, decide_eq_false_iff_not]; omega
      rw [f'] at quiet; rw [g']; exact quiet
  case tank =>
    rename_i q c t i q' c' t' i'
    obtain ⟨rfl, rfl, rfl, w⟩ := h
    simp only [detect] at quiet ⊢
    split at quiet
    · simp at quiet
    · rename_i fits
      split at quiet
      · rename_i low
        have : c ≤ 0 ∨ q ≤ c * (100 + t') / 100 := by
          rcases low with x | x
          · exact .inl x
          · by_cases p : c ≤ 0
            · exact .inl p
            · have : c * (100 + t) ≤ c * (100 + t') := Int.mul_le_mul_of_nonneg_left (by omega) (by omega)
              exact .inr (by omega)
        simp [this, fits]
      · simp at quiet
  case consumption =>
    rename_i a b m f t a' b' m' f' t'
    obtain ⟨rfl, rfl, rfl, rfl, w⟩ := h
    simp only [detect] at quiet ⊢
    split at quiet
    · rename_i x; simp only [x, ite_true]
    · rename_i x
      split at quiet
      · rename_i near
        have pos : 0 ≤ f * a := Int.mul_nonneg (by omega) (by omega)
        have : f * a * t ≤ f * a * t' := Int.mul_le_mul_of_nonneg_left w pos
        simp only [x, ite_false, ite_eq_left_iff, reduceCtorEq, imp_false, Classical.not_not]; omega
      · simp at quiet
  case price =>
    rename_i p r d t l p' r' d' t' l'
    obtain ⟨rfl, rfl, rfl, w, z⟩ := h
    simp only [detect] at quiet ⊢
    split at quiet
    · rename_i x
      have : p ≤ 0 ∨ r ≤ 0 ∨ d < l' ∨ p * 100 ≤ r * (100 + t') := by
        rcases x with x | x | x | x
        · exact .inl x
        · exact .inr (.inl x)
        · exact .inr (.inr (.inl (by omega)))
        · by_cases q : r ≤ 0
          · exact .inr (.inl q)
          · have : r * (100 + t) ≤ r * (100 + t') := Int.mul_le_mul_of_nonneg_left (by omega) (by omega)
            exact .inr (.inr (.inr (by omega)))
      simp [this]
    · simp at quiet

/-- Facts that are in order raise nothing with any limits that a company may choose: a different moment, a full tank
up to its capacity, the usual consumption, a document of one centavo less and a price that is not above the reference.
-/
@[rule "B-BR-EMP-582"]
theorem facts_in_order_raise_nothing (values : List Int) (ok : settingsOk values = true)
    (quantity capacity metres fuel price : Int) (inside : quantity ≤ capacity) (m : 0 < metres) (f : 0 < fuel) :
    ∃ window speed tank outlier docs days percent least late,
      values = [window, speed, tank, outlier, docs, days, percent, least, late] ∧
      detect (.duplicate (window + 1) window false) = none ∧
      detect (.meter false (speed * 1000) 3600 speed false) = none ∧
      detect (.tank quantity capacity tank false) = none ∧
      detect (.consumption metres fuel metres fuel outlier) = none ∧
      detect (.document price (price - 1) false) = none ∧
      detect (.price price price least percent least) = none := by
  match values, ok with
  | [window, speed, tank, outlier, docs, days, percent, least, late], ok =>
    simp [settingsOk, limits] at ok
    refine ⟨window, speed, tank, outlier, docs, days, percent, least, late, rfl, ?_, ?_, ?_, ?_, ?_, ?_⟩
    · simp only [detect]; simp; omega
    · simp only [detect]; simp
    · simp only [detect, Bool.false_eq_true, ite_false, ite_eq_left_iff, reduceCtorEq, imp_false, Classical.not_not]
      by_cases c : capacity ≤ 0
      · exact .inl c
      · have : capacity * 100 ≤ capacity * (100 + tank) := Int.mul_le_mul_of_nonneg_left (by omega) (by omega)
        exact .inr (by omega)
    · have positive := Int.mul_pos f m
      have same : apart (metres * fuel) (fuel * metres) = 0 := by rw [Int.mul_comm]; simp [apart]
      have : 0 ≤ fuel * metres * outlier := Int.mul_nonneg (by omega) (by omega)
      simp only [detect, same]
      split
      · rfl
      · simp; omega
    · simp only [detect, apart, true_and, ite_eq_left_iff, reduceCtorEq, imp_false, Classical.not_not]; omega
    · simp only [detect, ite_eq_left_iff, reduceCtorEq, imp_false, Classical.not_not]
      by_cases z : price ≤ 0
      · exact .inl z
      · have : price * 100 ≤ price * (100 + percent) := Int.mul_le_mul_of_nonneg_left (by omega) (by omega)
        exact .inr (.inr (.inr this))

/-! ### Who decides a finding (B-BR-EMP-583) -/

inductive State | open_ | inReview | confirmed | explained | falsePositive | superseded
  deriving DecidableEq, Repr

namespace State
def all : List State := [.open_, .inReview, .confirmed, .explained, .falsePositive, .superseded]
def code : State → String
  | open_ => "OPEN" | inReview => "IN_REVIEW" | confirmed => "CONFIRMED" | explained => "EXPLAINED"
  | falsePositive => "FALSE_POSITIVE" | superseded => "SUPERSEDED"
def closed : State → Bool | open_ | inReview => false | _ => true
end State

inductive Refusal | closed | self | reason
  deriving DecidableEq, Repr

/-- `ValidateFindingDecision`: an author of 0 is the detector, not a person. -/
def refuse (s : State) (author actor : Nat) (reasoned : Bool) : Option Refusal :=
  if s.closed then some .closed
  else if author ≠ 0 ∧ author = actor then some .self
  else if reasoned = false then some .reason else none

structure Attempt where
  actor : Nat
  to_ : State
  reasoned : Bool

/-- A finding of `author` after one attempt; the second part is who changed it, last first. -/
def attempt (author : Nat) (s : State × List Attempt) (a : Attempt) : State × List Attempt :=
  match refuse s.1 author a.actor a.reasoned with | some _ => s | none => (a.to_, a :: s.2)

/-- Whatever is tried and by whomever, each change of a finding has a justification and another person than its author,
and at most the last one is a decision: what was decided is never decided again. -/
@[rule "B-BR-EMP-583"]
theorem a_decision_is_of_another_person_and_final (author : Nat) (attempts : List Attempt) (s : State)
    (isOpen : s.closed = false) (person : author ≠ 0) :
    let end_ := attempts.foldl (attempt author) (s, [])
    (∀ a ∈ end_.2, a.actor ≠ author ∧ a.reasoned = true) ∧ (∀ a ∈ end_.2.tail, a.to_.closed = false) ∧
      (end_.1.closed = true → ∃ a, end_.2.head? = some a ∧ end_.1 = a.to_) := by
  let Fine (x : State × List Attempt) : Prop := (∀ a ∈ x.2, a.actor ≠ author ∧ a.reasoned = true) ∧
    (∀ a ∈ x.2.tail, a.to_.closed = false) ∧ (x.2.head?.map (·.to_)).getD s = x.1
  have all : ∀ (l : List Attempt) (x : State × List Attempt), Fine x → Fine (l.foldl (attempt author) x) := by
    intro l
    induction l with
    | nil => intro x h; exact h
    | cons a rest ih =>
      intro x h
      refine ih _ ?_
      unfold attempt
      split
      · exact h
      · rename_i accepted
        obtain ⟨p, q, r⟩ := h
        unfold refuse at accepted
        split at accepted
        · simp at accepted
        · rename_i live
          split at accepted
          · simp at accepted
          · rename_i other
            split at accepted
            · simp at accepted
            · rename_i why
              refine ⟨?_, ?_, rfl⟩
              · intro b m
                rcases List.mem_cons.mp m with rfl | m
                · exact ⟨fun e => other ⟨person, e.symm⟩, by simpa using why⟩
                · exact p b m
              · intro b m
                simp only [List.tail_cons] at m
                cases before : x.2 with
                | nil => simp [before] at m
                | cons c more =>
                  rw [before] at m
                  rcases List.mem_cons.mp m with rfl | m
                  · simp only [before, List.head?_cons, Option.map_some, Option.getD_some] at r
                    rw [r]; simpa using live
                  · exact q b (by simp [before, m])
  obtain ⟨p, q, r⟩ := all attempts (s, []) ⟨by simp, by simp, rfl⟩
  refine ⟨p, q, fun closed => ?_⟩
  cases h : (attempts.foldl (attempt author) (s, [])).2 with
  | nil => simp only [h, List.head?_nil, Option.map_none, Option.getD_none] at r; rw [← r,
      isOpen] at closed; simp at closed
  | cons a more => simp only [h, List.head?_cons, Option.map_some, Option.getD_some] at r; exact ⟨a, rfl, r.symm⟩

/-- A closed finding answers `FINDING_CLOSED` to everybody, before any other reason. -/
@[rule "B-BR-EMP-583"]
theorem a_closed_finding_answers_first (s : State) (author actor : Nat) (reasoned : Bool) :
    refuse s author actor reasoned = some .closed ↔ s ≠ .open_ ∧ s ≠ .inReview := by
  by_cases p : author ≠ 0 ∧ author = actor
  · have q : (author ≠ 0 ∧ author = actor) = True := eq_true p
    cases s <;> simp only [refuse, State.closed, q] <;> simp
  · cases s <;> cases reasoned <;> simp only [refuse, State.closed, p] <;> simp

/-! ### Cases for the code -/

def settingsCases : Array Json := Id.run do
  let mut out := #[]
  let middle : List Int := [30, 150, 5, 20, 1, 1, 5, 1000, 7]
  out := out.push (vector (toJson middle) (settingsOk middle))
  let mut i := 0
  for (_, low, high) in limits do
    for v in [low - 1, low, high, high + 1] do
      let values := middle.set i v
      out := out.push (vector (toJson values) (settingsOk values))
    i := i + 1
  return out

def Severity.code : Severity → String | low => "LOW" | medium => "MEDIUM" | high => "HIGH"

def Facts.json : Facts → Json
  | .duplicate m w k => Json.mkObj [("type", "FT-001"), ("numbers", toJson [m, w]), ("flags", toJson [k])]
  | .meter d m s v h => Json.mkObj [("type", "FT-002"), ("numbers", toJson [m, s, v]), ("flags", toJson [d, h])]
  | .tank q c t i => Json.mkObj [("type", "FT-003"), ("numbers", toJson [q, c, t]), ("flags", toJson [i])]
  | .consumption a b m f t => Json.mkObj [("type", "FT-004"), ("numbers", toJson [a, b, m, f, t]),
      ("flags", toJson ([] : List Bool))]
  | .document r d i => Json.mkObj [("type", "FT-005"), ("numbers", toJson [r, d]), ("flags", toJson [i])]
  | .price p r d t l => Json.mkObj [("type", "FT-006"), ("numbers", toJson [p, r, d, t, l]),
      ("flags", toJson ([] : List Bool))]

def factCases : Array Json :=
  let bools := [false, true]
  let duplicates := ([0, 29, 30, 31] : List Int).flatMap fun m => bools.map fun k => Facts.duplicate m 30 k
  let meters := (([(150000, 3600), (150001, 3600), (149999, 3600), (-5, 3600), (10, 0), (0, 10), (1, 1), (42, 1)] :
    List (Int × Int)).flatMap fun (m, s) => bools.flatMap fun d => bools.map fun h => Facts.meter d m s 150 h)
  let tanks := (([(0, 5), (50, 5), (52, 5), (53, 5), (54, 5), (60, 5), (61, 5), (60, 20), (61, 20), (50, 0), (51, 0)] :
    List (Int × Int)).flatMap fun (q, t) => ([-1, 0,
        50] : List Int).flatMap fun c => bools.map fun i => Facts.tank q c t i)
  let consumptions := ([(0, 1, 1, 1, 20), (1, 0, 1, 1, 20), (1, 1, 0, 1, 20), (1, 1, 1, 0, 20), (100, 10, 100, 10, 20),
    (100, 10, 120, 10, 20), (100, 10, 121, 10, 20), (100, 10, 80, 10, 20), (100, 10, 79, 10, 20), (100, 10, 140, 10,
        20),
    (100, 10, 141, 10, 20), (100, 10, 60, 10, 20), (100, 10, 59, 10, 20), (100, 10, 110, 10, 10), (100, 10, 111, 10,
        10),
    (100, 10, 150, 10, 50), (100, 10, 151, 10, 50)] : List (Int × Int × Int × Int × Int)).map
      fun (a, b, m, f, t) => Facts.consumption a b m f t
  let documents := (([(1000, 1000), (1000, 999), (1000, 1001), (1000, 998), (1000, 1002), (1000, 950), (1000, 949),
      (1000, 1050),
    (1000, 1051), (0, 5), (0, 1), (-5, 5)] : List (Int × Int)).flatMap fun (r,
        d) => bools.map fun i => Facts.document r d i)
  let prices := ([(0, 5000, 1000), (5000, 0, 1000), (5250, 5000, 1000), (5251, 5000, 1000), (5251, 5000, 999),
    (5499, 5000, 1000), (5500, 5000, 1000), (5999, 5000, 1000), (6000, 5000, 1000), (6001, 5000, 5000), (4000, 5000,
        1000)] :
    List (Int × Int × Int)).flatMap fun (p, r, d) => [Facts.price p r d 5 1000, Facts.price p r d 30 0]
  ((duplicates ++ meters ++ tanks ++ consumptions ++ documents ++ prices).map fun f =>
    vector f.json (((detect f).map Severity.code).getD "NONE")).toArray

def Refusal.code : Refusal → String | closed => "FINDING_CLOSED" | self => "SELF_APPROVAL" | reason => "REASON"

def decisionCases : Array Json := Id.run do
  let mut out := #[]
  for s in State.all do
    for (author, actor) in ([(0, 1), (1, 1), (1, 2), (0, 0)] : List (Nat × Nat)) do
      for reasoned in [true, false] do
        let answer := ((refuse s author actor reasoned).map Refusal.code).getD ""
        out := out.push (vector (Json.mkObj [("state", s.code), ("author", author), ("actor", actor),
          ("reasoned", reasoned)]) answer)
  return out

def vectors : List Vectors :=
  [⟨"emp5/finding-settings", ["B-BR-EMP-582"], settingsCases⟩, ⟨"emp5/finding-signal", ["B-BR-EMP-582"], factCases⟩,
    ⟨"emp5/finding-decision", ["B-BR-EMP-583"], decisionCases⟩]

end Abastevo.Emp5Insight
