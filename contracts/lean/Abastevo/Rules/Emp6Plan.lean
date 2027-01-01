import Abastevo.Kernel.Contract

/-! The plan that a company buys: what a revision states, how much it lets the company use, which vehicles stay after a
smaller plan and how an account is corrected (`docs/enterprise/contract.md`, B-BR-EMP-601, 603, 607, 624, 628, 629 and
630). -/

namespace Abastevo.Emp6Plan

open Lean

/-! ### A measured resource -/

inductive Denied | usage | undefined | reached
  deriving DecidableEq, Repr

def Denied.code : Denied → String | usage => "USAGE" | undefined => "UNDEFINED" | reached => "REACHED"

/-- `Plan.CheckIncrease`: nothing is the answer that lets the increase in. -/
def increase (ceiling : Option Int) (used more : Int) : Option Denied :=
  if used < 0 ∨ more ≤ 0 then some .usage
  else match ceiling with
    | none => some .undefined
    | some c => if c - used < more then some .reached else none

/-- What is in use after one request. -/
def after (ceiling : Option Int) (used more : Int) : Int :=
  if increase ceiling used more = none then used + more else used

theorem free_iff (c used more : Int) :
    increase (some c) used more = none ↔ 0 ≤ used ∧ 1 ≤ more ∧ used + more ≤ c := by
  simp only [increase]
  split
  · simp; omega
  · split <;> simp <;> omega

/-- Whatever is asked and in whatever order, what is in use never passes the ceiling of the plan, and no request makes
it smaller. -/
@[rule "B-BR-EMP-603" "B-BR-EMP-607" "B-BR-EMP-624" "B-BR-EMP-630"]
theorem requests_never_pass_the_ceiling (c : Int) (asked : List Int) (used : Int) (start : used ≤ c) :
    asked.foldl (after (some c)) used ≤ c ∧ used ≤ asked.foldl (after (some c)) used := by
  induction asked generalizing used with
  | nil => exact ⟨start, Int.le_refl _⟩
  | cons more rest ih =>
    have one : after (some c) used more ≤ c ∧ used ≤ after (some c) used more := by
      simp only [after, free_iff]
      split <;> omega
    have := ih (after (some c) used more) one.1
    simp only [List.foldl_cons]; omega

/-- The last free unit goes to exactly one of two requests, and the one that lost can enter after a unit is free. -/
@[rule "B-BR-EMP-607" "B-BR-EMP-630"]
theorem the_last_unit_goes_to_one_request (c : Int) (positive : 1 ≤ c) :
    increase (some c) (c - 1) 1 = none ∧ increase (some c) (after (some c) (c - 1) 1) 1 = some .reached := by
  have first : increase (some c) (c - 1) 1 = none := (free_iff ..).mpr (by omega)
  refine ⟨first, ?_⟩
  have full : ¬(c - 1 + 1 < 0 ∨ (1 : Int) ≤ 0) := by omega
  have none_left : c - (c - 1 + 1) < 1 := by omega
  have used : after (some c) (c - 1) 1 = c - 1 + 1 := by simp only [after, first, ite_true]
  simp only [used, increase, full, none_left, ite_false, ite_true]

/-- A plan that says nothing about a resource, or that says zero, lets nothing in. -/
@[rule "B-BR-EMP-601" "B-BR-EMP-603" "B-BR-EMP-607"]
theorem silence_and_zero_let_nothing_in (used more : Int) :
    increase none used more ≠ none ∧ increase (some 0) used more ≠ none := by
  constructor <;> simp only [increase] <;> split <;> simp <;> omega

/-- The subtraction of the check stays inside 64 bits, so no overflow gives a unit. -/
@[rule "B-BR-EMP-603"]
theorem the_check_cannot_overflow (c used : Int) (hc : 0 ≤ c ∧ c < 2 ^ 63) (hu : 0 ≤ used ∧ used < 2 ^ 63) :
    -(2 ^ 63) ≤ c - used ∧ c - used < 2 ^ 63 := by omega

/-! ### A revision of a plan -/

def meters : List String := ["active_vehicles", "active_stations", "storage_bytes", "api_calls"]

/-- Lower case words with single hyphens, at most 64 characters, first a letter. -/
def slug (text : String) : Bool :=
  let words := text.splitOn "-"
  decide (text.length ≤ 64) && (text.toList.headD '-').isLower &&
    words.all fun w => !w.isEmpty && w.all fun c => c.isLower || c.isDigit

def control (c : Char) : Bool := decide (c.toNat < 32) || (decide (127 ≤ c.toNat) && decide (c.toNat < 160))

/-- A visible name of 1 to 120 bytes. -/
def named (text : String) : Bool :=
  let cs := text.toList
  !cs.isEmpty && decide (text.utf8ByteSize ≤ 120) && !(cs.headD ' ').isWhitespace && !(cs.getLastD ' ').isWhitespace &&
    !cs.any control

structure Draft where
  product : String := "fleet"
  plan : String := "one"
  revision : Int := 1
  name : String := "One"
  capabilities : List String := ["organizations"]
  limits : List (String × Int) := []

structure Plan where
  capabilities : List String
  limits : List (String × Int)

/-- `NewPlan`; `known` are the capabilities that the server registered. -/
def newPlan (known : List String) (d : Draft) : Option Plan :=
  if 1 ≤ d.revision ∧ slug d.product = true ∧ slug d.plan = true ∧ named d.name = true ∧
      (∀ c ∈ d.capabilities, c ∈ known) ∧ d.capabilities.Nodup ∧ ∀ l ∈ d.limits, l.1 ∈ meters ∧ 0 ≤ l.2 then
    some ⟨d.capabilities, d.limits⟩
  else none

def Plan.limit (p : Plan) (meter : String) : Option Int := (p.limits.find? (·.1 == meter)).map (·.2)

/-- A revision states only registered capabilities, each once, and ceilings of resources that the server measures. -/
@[rule "B-BR-EMP-601"]
theorem a_revision_states_only_known_facts (known : List String) (d : Draft) (p : Plan) (h : newPlan known d = some p) :
    1 ≤ d.revision ∧ p.capabilities.Nodup ∧ (∀ c ∈ p.capabilities, c ∈ known) ∧
      ∀ m c, p.limit m = some c → m ∈ meters ∧ 0 ≤ c := by
  simp only [newPlan, Option.ite_none_right_eq_some, Option.some.injEq] at h
  obtain ⟨⟨revision, _, _, _, registered, once, limits⟩, rfl⟩ := h
  refine ⟨revision, once, registered, fun m c found => ?_⟩
  simp only [Plan.limit, Option.map_eq_some_iff] at found
  obtain ⟨l, found, rfl⟩ := found
  have same := List.find?_some found
  simp only [beq_iff_eq] at same
  exact same ▸ limits l (List.mem_of_find?_eq_some found)

/-- Every use that is let in rests on a ceiling that the revision states and that is large enough for all of it. -/
@[rule "B-BR-EMP-601"]
theorem use_needs_a_stated_ceiling (known : List String) (d : Draft) (p : Plan) (h : newPlan known d = some p)
    (m : String) (used more : Int) (free : increase (p.limit m) used more = none) :
    ∃ c, (m, c) ∈ d.limits ∧ 0 ≤ used ∧ 1 ≤ more ∧ used + more ≤ c := by
  simp only [newPlan, Option.ite_none_right_eq_some, Option.some.injEq] at h
  obtain ⟨-, rfl⟩ := h
  cases e : Plan.limit ⟨d.capabilities, d.limits⟩ m with
  | none => simp only [e, increase] at free; split at free <;> cases free
  | some c =>
    simp only [e, increase] at free
    split at free
    · cases free
    · split at free
      · cases free
      · simp only [Plan.limit, Option.map_eq_some_iff] at e
        obtain ⟨l, found, rfl⟩ := e
        have same := List.find?_some found
        simp only [beq_iff_eq] at same
        exact ⟨l.2, same ▸ List.mem_of_find?_eq_some found, by omega, by omega, by omega⟩

/-! ### Which vehicles stay -/

/-- `SelectPlanArchives`: the active vehicles that leave, in the order of the fleet. -/
def select (active keep : List Nat) (limit : Int) : Option (List Nat) :=
  if limit < 0 ∨ (keep.length : Int) ≠ limit ∨ (active.length : Int) ≤ limit then none
  else if ¬keep.Nodup then none
  else
    let leave := active.filter fun v => decide (v ∉ keep)
    if leave.length = active.length - keep.length then some leave else none

/-- A list without repetition, inside another that is not longer, is all of it. -/
theorem inside_and_as_long (a b : List Nat) (once : a.Nodup) (inside : ∀ x ∈ a, x ∈ b) (long : b.length ≤ a.length) :
    ∀ x ∈ b, x ∈ a := by
  induction a generalizing b with
  | nil => intro x h; have : b = [] := List.length_eq_zero_iff.mp (by simpa using long); simp [this] at h
  | cons y rest ih =>
    simp only [List.nodup_cons] at once
    have here : y ∈ b := inside y (by simp)
    intro x h
    by_cases e : x = y
    · simp [e]
    · refine List.mem_cons_of_mem _ (ih (b.erase y) once.2 (fun z hz => ?_) ?_ x ?_)
      · have other : z ≠ y := fun e => once.1 (e ▸ hz)
        exact (List.mem_erase_of_ne other).mpr (inside z (by simp [hz]))
      · rw [List.length_erase_of_mem here]; simp only [List.length_cons] at long; omega
      · exact (List.mem_erase_of_ne e).mpr h

/-- An accepted selection names as many vehicles as the plan allows, all of them active, and each active vehicle
either stays or leaves: none is lost, doubled or taken from outside the fleet. -/
@[rule "B-BR-EMP-628"]
theorem every_active_vehicle_stays_or_leaves (active keep leave : List Nat) (limit : Int) (fleet : active.Nodup)
    (h : select active keep limit = some leave) :
    (keep.length : Int) = limit ∧ keep.Nodup ∧ (∀ v ∈ keep, v ∈ active) ∧
      (∀ v, v ∈ leave ↔ v ∈ active ∧ v ∉ keep) ∧ leave.length + keep.length = active.length := by
  simp only [select] at h
  split at h
  · cases h
  · rename_i size
    split at h
    · cases h
    · rename_i once
      split at h
      · rename_i count
        simp only [Option.some.injEq] at h
        subst h
        simp only [Decidable.not_not] at once
        have parts := List.length_eq_countP_add_countP (fun v => decide (v ∈ keep)) (l := active)
        simp only [List.countP_eq_length_filter] at parts
        have flip : (active.filter fun v => decide ¬(decide (v ∈ keep) = true)) =
            active.filter fun v => decide (v ∉ keep) := by simp
        rw [flip] at parts
        have all := inside_and_as_long (active.filter fun v => decide (v ∈ keep)) keep
          (List.Pairwise.filter _ fleet) (fun x h => by simpa using (List.mem_filter.mp h).2) (by omega)
        refine ⟨by omega, once, fun v h => (List.mem_filter.mp (all v h)).1, fun v => by simp, by omega⟩
      · cases h

/-- A selection of another size, with a repeated vehicle or with one that is not active changes nothing, and neither
does a company that is already inside the plan. -/
@[rule "B-BR-EMP-628"]
theorem a_wrong_selection_changes_nothing (active keep : List Nat) (limit : Int) (fleet : active.Nodup)
    (wrong : (keep.length : Int) ≠ limit ∨ ¬keep.Nodup ∨ (∃ v ∈ keep, v ∉ active) ∨ (active.length : Int) ≤ limit) :
    select active keep limit = none := by
  cases h : select active keep limit with
  | none => rfl
  | some leave =>
    obtain ⟨size, once, inside, _, count⟩ := every_active_vehicle_stays_or_leaves active keep leave limit fleet h
    rcases wrong with w | w | ⟨v, k, out⟩ | w
    · exact absurd size w
    · exact absurd once w
    · exact absurd (inside v k) out
    · simp only [select, w, or_true, ite_true] at h; cases h

/-! ### A reviewed correction of the account -/

inductive Correction | credit | debit
  deriving DecidableEq, Repr

def largest : Int := 100000000000

/-- `AdjustmentDelta`: what the account of the company gains or loses, in centavos. -/
def delta (kind : Option Correction) (centavos : Int) (brl : Bool) : Option Int :=
  if brl = true ∧ 1 ≤ centavos ∧ centavos ≤ largest then
    match kind with | some .credit => some (-centavos) | some .debit => some centavos | none => none
  else none

/-- The amount posted is the amount reviewed, and its direction is the one of its kind. -/
@[rule "B-BR-EMP-629"]
theorem a_correction_posts_the_reviewed_amount (kind : Option Correction) (centavos d : Int) (brl : Bool)
    (h : delta kind centavos brl = some d) : (d.natAbs : Int) = centavos ∧ 1 ≤ centavos ∧ brl = true ∧
      (kind = some .credit ∧ d < 0 ∨ kind = some .debit ∧ 0 < d) := by
  simp only [delta] at h
  split at h
  · rename_i ok
    cases kind with
    | none => cases h
    | some k =>
      cases k <;> simp only [Option.some.injEq] at h <;> subst h <;>
        simp only [ok, Option.some.injEq, reduceCtorEq, false_and, or_false, false_or, true_and] <;> omega
  · cases h

/-- A debit takes back exactly the credit of the same amount: the two together create no money. -/
@[rule "B-BR-EMP-629"]
theorem opposite_corrections_leave_nothing (centavos a b : Int) (brl : Bool)
    (credit : delta (some .credit) centavos brl = some a) (debit : delta (some .debit) centavos brl = some b) :
    a + b = 0 := by
  have x := a_correction_posts_the_reviewed_amount _ _ _ _ credit
  have y := a_correction_posts_the_reviewed_amount _ _ _ _ debit
  simp only [Option.some.injEq, reduceCtorEq, false_and, or_false, false_or, true_and] at x y
  omega

/-! ### Cases for the code -/

def int64Max : Int := 9223372036854775807

def increaseCases : Array Json :=
  let one (c : Option Int) (used more : Int) :=
    vector (Json.mkObj [("ceiling", (c.map toJson).getD Json.null), ("used", used), ("more", more)])
      (((increase c used more).map Denied.code).getD "")
  let small := [none, some 0, some 1, some 10].flatMap fun c =>
    [-1, 0, 1, 9, 10, 11].flatMap fun used => [-1, 0, 1, 2, 10].map (one c used)
  let large := [(int64Max, int64Max, 1), (int64Max, int64Max - 1, 1), (int64Max, 0, int64Max), (0, int64Max, int64Max),
    (0, int64Max, 1), (int64Max, 1, int64Max)].map fun (c, u, m) => one (some c) u m
  (small ++ large).toArray

def known : List String := ["organizations", "reports"]

def planCases : Array Json :=
  let one (d : Draft) := vector (Json.mkObj [("product", d.product), ("plan", d.plan), ("revision", d.revision),
      ("name", d.name), ("capabilities", toJson d.capabilities),
      ("limits", Json.arr (d.limits.map fun (m, c) => Json.mkObj [("meter", m), ("ceiling", c)]).toArray)])
    (match newPlan known d with
      | none => Json.null
      | some p => Json.mkObj [("capabilities", toJson p.capabilities),
          ("limits", Json.arr (meters.map fun m => ((p.limit m).map toJson).getD Json.null).toArray)])
  let long := String.ofList (List.replicate 64 'a')
  let codes := ["fleet", "f", "f1", "fleet-one", "fleet-1", "", "Fleet", "1fleet", "-fleet", "fleet-", "fleet--one",
    "fleet_one", "fleet one", long, long ++ "a"]
  let names := ["One", "", " One", "One ", "One\n", "O\tne", "Frota até 10", String.ofList (List.replicate 120 'n'),
    String.ofList (List.replicate 121 'n'), String.ofList (List.replicate 60 'é'),
    String.ofList (List.replicate 61 'é')]
  let sets := [[], ["organizations"], ["organizations", "reports"], ["organizations", "organizations"], ["fiscal"],
    ["organizations", "fiscal"], [""]]
  let limits := [[], [("active_vehicles", 0)], [("active_vehicles", 10)], [("active_vehicles", -1)],
    [("machines", 10)], [("active_vehicles", 10), ("active_stations", 0), ("storage_bytes", int64Max),
    ("api_calls", 5)],
    [("active_vehicles", 10), ("api_calls", -1)], [("", 1)]]
  ((codes.map fun c => one { product := c }) ++ (codes.map fun c => one { plan := c }) ++
    ([-1, 0, 1, 2].map fun r => one { revision := r }) ++ (names.map fun n => one { name := n }) ++
    (sets.map fun s => one { capabilities := s }) ++ limits.map fun l => one { limits := l }).toArray

def selectCases : Array Json :=
  let one (active keep : List Nat) (limit : Int) :=
    vector (Json.mkObj [("active", toJson active), ("keep", toJson keep), ("limit", limit)])
      ((select active keep limit).map toJson |>.getD Json.null)
  let fleet := [3, 1, 4, 2]
  let keeps := [[], [1], [9], [1, 2], [2, 1], [1, 1], [1, 9], [3, 4], [1, 2, 3], [1, 2, 2], [1, 2, 9], [1, 2, 3, 4],
    [1, 2, 3, 4, 5]]
  ((keeps.flatMap fun k => [-1, 0, 1, 2, 3, 4, 5].map (one fleet k)) ++
    [one [] [] 0, one [1] [] 0, one [1] [1] 1, one [1, 2] [2] 1]).toArray

def deltaCases : Array Json :=
  let kinds := [("SERVICE_CREDIT", some Correction.credit), ("DEBIT_CORRECTION", some .debit), ("SETTLE", none),
      ("", none)]
  (kinds.flatMap fun (code, k) => [("BRL", true), ("USD", false), ("", false)].flatMap fun (currency, brl) =>
    [-1, 0, 1, 1099, largest, largest + 1].map fun (amount : Int) =>
      vector (Json.mkObj [("kind", code), ("currency", currency), ("centavos", amount)])
        ((delta k amount brl).map toJson |>.getD Json.null)).toArray

def vectors : List Vectors :=
  [ ⟨"emp6/plan-increase", ["B-BR-EMP-603", "B-BR-EMP-607", "B-BR-EMP-624", "B-BR-EMP-630"], increaseCases⟩,
    ⟨"emp6/plan-revision", ["B-BR-EMP-601"], planCases⟩,
    ⟨"emp6/plan-selection", ["B-BR-EMP-628"], selectCases⟩,
    ⟨"emp6/plan-correction", ["B-BR-EMP-629"], deltaCases⟩ ]

end Abastevo.Emp6Plan
