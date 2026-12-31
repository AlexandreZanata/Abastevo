import Abastevo.Rules.Access

/-! What a member of one part of the company sees in a list, and what the panel is told about it
(`docs/enterprise/contract.md`, B-BR-EMP-700 and 701). Assignments and records are the ones of `Access`. -/

namespace Abastevo.Emp7Reach

open Lean AccessCatalog Access

/-- One list of the company, before any row of it is looked at. -/
def theList : Record := { list := true }

/-- The company as a whole. -/
def theCompany : Record := {}

/-- Numbers in order, once each. -/
def tidy (l : List Nat) : List Nat := (l.mergeSort (· ≤ ·)).eraseDups

theorem mem_tidy (x : Nat) (l : List Nat) : x ∈ tidy l ↔ x ∈ l := by
  simp [tidy, List.mem_eraseDups, List.mem_mergeSort]

/-- `Reach`: the rows that a member may see in one list. -/
structure Reach where
  all : Bool := false
  units : List Nat := []
  costCentres : List Nat := []
  assets : List Nat := []
  teams : List Nat := []
  deriving DecidableEq, Repr

def Reach.empty (r : Reach) : Bool :=
  !r.all && r.units.isEmpty && r.costCentres.isEmpty && r.assets.isEmpty && r.teams.isEmpty

/-- The parts of one kind that the open assignments name. -/
def parts (scope : Scope) (open_ : List Grant) : List Nat :=
  tidy ((open_.filter fun g => decide (g.scope = scope)).map (·.target))

/-- `CollectionReach`. No answer is a refusal. -/
def reach (row : Row) (member now : Nat) (grants : List Grant) : Option Reach :=
  let open_ := grants.filter (·.opens row member now theList)
  if open_.any fun g => decide (g.scope = .org) then some { all := true }
  else
    let r : Reach := { units := parts .unit open_, costCentres := parts .costCentre open_,
                       assets := parts .asset open_, teams := parts .team open_ }
    if r.empty then none else some r

/-- The filter that the owner of the list applies to each row. A part that the row does not have matches nothing. -/
def Reach.holds (reach : Reach) (r : Record) : Bool :=
  reach.all || (r.unit != 0 && reach.units.contains r.unit)
    || (r.costCentre != 0 && reach.costCentres.contains r.costCentre)
    || (r.asset != 0 && reach.assets.contains r.asset) || r.teams.any reach.teams.contains

def listed (row : Row) (member now : Nat) (grants : List Grant) (r : Record) : Bool :=
  match reach row member now grants with
  | some x => x.holds r
  | none => false

/-- The rights that open the lists of B-BR-EMP-700, and whether they also change something. -/
def listRights : List (String × Bool) := [
  ("fleet.asset.read", false), ("fleet.asset.manage", true), ("fleet.asset.assign", true),
  ("fleet.reservation.manage", true), ("meter.reading.correct", true), ("trip.mission.manage", false),
  ("trip.trip.read", false), ("trip.trip.review", false), ("trip.trip.close_for_other", false),
  ("fuel.fueling.review", false), ("exp.expense.review", false), ("check.incident.manage", false),
  ("auth.delegation.manage", true)]

theorem needs_of_a_list_right (right : String × Bool) (known : right ∈ listRights) (g : Grant) :
    (g.cell (rowOf right.1)).needs = [] := by
  have checked : listRights.all (fun right => Role.all.all fun role =>
      ((rowOf right.1).cell role).needs == []) = true := by decide +kernel
  have plain : ∀ role, ((rowOf right.1).cell role).needs = [] := fun role => by
    simpa using List.all_eq_true.mp (List.all_eq_true.mp checked right known) role role.mem_all
  unfold Grant.cell
  split
  · unfold delegatedCell
    dsimp only
    split
    · exact plain _
    · rfl
  · exact plain _

/-- What one assignment has to do with the list and with one row that somebody else recorded. -/
theorem one_assignment (row : Row) (member now : Nat) (r : Record) (g : Grant) (free : (g.cell row).needs = [])
    (person : member ≠ 0) (single : r.list = false) (other : r.own member = false) :
    g.opens row member now r = true ↔ g.opens row member now theList = true ∧ (g.scope = .org
      ∨ (g.scope = .unit ∧ r.unit ≠ 0 ∧ r.unit = g.target)
      ∨ (g.scope = .costCentre ∧ r.costCentre ≠ 0 ∧ r.costCentre = g.target)
      ∨ (g.scope = .asset ∧ r.asset ≠ 0 ∧ r.asset = g.target) ∨ (g.scope = .team ∧ g.target ∈ r.teams)) := by
  have nobody : ({ list := true } : Record).own member = false := by simp [Record.own, Ne.symm person]
  cases s : g.scope <;> simp [Grant.opens, Grant.reaches, free, single, other, nobody, s, Scope.structural, theList]
  all_goals grind

theorem mem_parts (scope : Scope) (x : Nat) (open_ : List Grant) :
    x ∈ parts scope open_ ↔ ∃ g ∈ open_, g.scope = scope ∧ g.target = x := by
  simp [parts, mem_tidy, and_assoc]

/-- The rows that a reach holds are the rows that one of the open assignments names. -/
theorem listed_iff (row : Row) (member now : Nat) (grants : List Grant) (r : Record) :
    listed row member now grants r = true ↔ ∃ g ∈ grants, g.opens row member now theList = true ∧ (g.scope = .org
      ∨ (g.scope = .unit ∧ r.unit ≠ 0 ∧ r.unit = g.target)
      ∨ (g.scope = .costCentre ∧ r.costCentre ≠ 0 ∧ r.costCentre = g.target)
      ∨ (g.scope = .asset ∧ r.asset ≠ 0 ∧ r.asset = g.target) ∨ (g.scope = .team ∧ g.target ∈ r.teams)) := by
  unfold listed reach
  by_cases whole : (grants.filter (·.opens row member now theList)).any fun g => decide (g.scope = .org)
  · simp only [whole, ↓reduceIte, Reach.holds, Bool.true_or, true_iff]
    obtain ⟨g, mem, s⟩ := List.any_eq_true.mp whole
    obtain ⟨mem, opens⟩ := List.mem_filter.mp mem
    exact ⟨g, mem, opens, Or.inl (by simpa using s)⟩
  · simp only [whole, Bool.false_eq_true, ↓reduceIte]
    have noOrg : ∀ g ∈ grants, g.opens row member now theList = true → g.scope ≠ .org := by
      intro g mem opens s
      exact whole (List.any_eq_true.mpr ⟨g, List.mem_filter.mpr ⟨mem, opens⟩, by simpa using s⟩)
    have holds : ∀ u c a t : List Nat, (Reach.holds { units := u, costCentres := c, assets := a, teams := t } r = true
        ↔ (r.unit ≠ 0 ∧ r.unit ∈ u) ∨ (r.costCentre ≠ 0 ∧ r.costCentre ∈ c) ∨ (r.asset ≠ 0 ∧ r.asset ∈ a)
          ∨ ∃ x ∈ r.teams, x ∈ t) := by
      intro u c a t
      simp [Reach.holds, or_assoc]
    have same : (Reach.holds
        { units := parts .unit (grants.filter (·.opens row member now theList))
          costCentres := parts .costCentre (grants.filter (·.opens row member now theList))
          assets := parts .asset (grants.filter (·.opens row member now theList))
          teams := parts .team (grants.filter (·.opens row member now theList)) } r = true) ↔ _ := holds _ _ _ _
    simp only [mem_parts, List.mem_filter] at same
    constructor
    · intro h
      split at h
      · rename_i x e
        split at e
        · simp at e
        · simp only [Option.some.injEq] at e
          subst e
          rcases same.mp h with ⟨n, g, ⟨m, o⟩, s, e⟩ | ⟨n, g, ⟨m, o⟩, s, e⟩ | ⟨n, g, ⟨m, o⟩, s, e⟩ |
              ⟨x, n, g, ⟨m, o⟩, s, e⟩
          · exact ⟨g, m, o, Or.inr (Or.inl ⟨s, n, e.symm⟩)⟩
          · exact ⟨g, m, o, Or.inr (Or.inr (Or.inl ⟨s, n, e.symm⟩))⟩
          · exact ⟨g, m, o, Or.inr (Or.inr (Or.inr (Or.inl ⟨s, n, e.symm⟩)))⟩
          · exact ⟨g, m, o, Or.inr (Or.inr (Or.inr (Or.inr ⟨s, e ▸ n⟩)))⟩
      · simp at h
    · rintro ⟨g, m, o, s | ⟨s, n, e⟩ | ⟨s, n, e⟩ | ⟨s, n, e⟩ | ⟨s, n⟩⟩
      · exact absurd s (noOrg g m o)
      all_goals
        have held := same.mpr (by
          first
          | exact Or.inl ⟨n, g, ⟨m, o⟩, s, e.symm⟩
          | exact Or.inr (Or.inl ⟨n, g, ⟨m, o⟩, s, e.symm⟩)
          | exact Or.inr (Or.inr (Or.inl ⟨n, g, ⟨m, o⟩, s, e.symm⟩))
          | exact Or.inr (Or.inr (Or.inr ⟨g.target, n, g, ⟨m, o⟩, s, rfl⟩)))
        have named : Reach.empty
            { units := parts .unit (grants.filter (·.opens row member now theList))
              costCentres := parts .costCentre (grants.filter (·.opens row member now theList))
              assets := parts .asset (grants.filter (·.opens row member now theList))
              teams := parts .team (grants.filter (·.opens row member now theList)) } = false := by
          have mem := (mem_parts _ g.target (grants.filter (·.opens row member now theList))).mpr
            ⟨g, List.mem_filter.mpr ⟨m, o⟩, s, rfl⟩
          have some_ : ∀ l : List Nat, g.target ∈ l → l.isEmpty = false := by
            intro l h; cases l <;> simp_all
          simp [Reach.empty, some_ _ mem]
        simp only [named, Bool.false_eq_true, ↓reduceIte]
        exact held

/-- A row that somebody else recorded is listed exactly when the same assignments open that one record. No list shows
what the member cannot open, and none hides what he can. -/
@[rule "B-BR-EMP-700"]
theorem a_row_is_listed_exactly_when_the_same_roles_open_the_record (right : String × Bool)
    (known : right ∈ listRights) (member now : Nat) (r : Record) (grants : List Grant) (person : member ≠ 0)
    (home : r.company = 1) (here : ∀ g ∈ grants, g.company = 1) (single : r.list = false)
    (other : r.own member = false) :
    listed (rowOf right.1) member now grants r = true ↔ allows (rowOf right.1) member now r grants := by
  rw [listed_iff, allows_iff]
  constructor
  · rintro ⟨g, m, h⟩
    exact ⟨home, here, g, m, (one_assignment _ _ _ _ _ (needs_of_a_list_right right known g) person single other).mpr h⟩
  · rintro ⟨_, _, g, m, h⟩
    exact ⟨g, m, (one_assignment _ _ _ _ _ (needs_of_a_list_right right known g) person single other).mp h⟩

/-- A right over own records opens no list at all, not even for the rows that the member recorded. -/
@[rule "B-BR-EMP-700"]
theorem a_right_over_own_records_opens_no_list (row : Row) (member now : Nat) (grants : List Grant)
    (person : member ≠ 0) (own : ∀ g ∈ grants, g.scope = .self ∨ (g.cell row).coverage = .own) :
    reach row member now grants = none := by
  have nobody : ({ list := true } : Record).own member = false := by simp [Record.own, Ne.symm person]
  have nothing : grants.filter (·.opens row member now theList) = [] := by
    apply List.filter_eq_nil_iff.mpr
    intro g m
    rcases own g m with s | c
    · simp [Grant.opens, Grant.reaches, s, Scope.structural, theList, nobody]
    · simp [Grant.opens, c, theList, nobody]
  simp [reach, nothing, parts, tidy, Reach.empty]

/-- One role over the whole company lists every row, whatever else the member holds. -/
@[rule "B-BR-EMP-700"]
theorem a_role_over_the_company_lists_every_row (row : Row) (member now : Nat) (grants : List Grant) (g : Grant)
    (mem : g ∈ grants) (org : g.scope = .org) (opens : g.opens row member now theList = true) (r : Record) :
    listed row member now grants r = true :=
  (listed_iff ..).mpr ⟨g, mem, opens, Or.inl org⟩

/-! ### What the panel is told (B-BR-EMP-701) -/

/-- The member may use the right over the whole company. A right that changes something is shown with fresh proof. -/
def whole (right : String × Bool) (fresh : Bool) (member now : Nat) (grants : List Grant) : Bool :=
  (fresh || !right.2) && grants.any (·.opens (rowOf right.1) member now theCompany)

/-- The member may use the right over a part of the company only: `ScopedHints`. -/
def partly (right : String × Bool) (fresh : Bool) (member now : Nat) (grants : List Grant) : Bool :=
  (fresh || !right.2) && match reach (rowOf right.1) member now grants with
    | some r => !r.all
    | none => false

/-- Over the whole company means over every row: with a role for the company, and only then. -/
theorem whole_means_every_row (right : String × Bool) (known : right ∈ listRights) (member now : Nat)
    (grants : List Grant) (person : member ≠ 0) :
    grants.any (·.opens (rowOf right.1) member now theCompany) = true ↔
      ∃ r, reach (rowOf right.1) member now grants = some r ∧ r.all = true := by
  have same : ∀ g : Grant, g.opens (rowOf right.1) member now theCompany = true ↔
      g.opens (rowOf right.1) member now theList = true ∧ g.scope = .org := by
    intro g
    have := one_assignment (rowOf right.1) member now theCompany g (needs_of_a_list_right right known g) person rfl
      (by simp [theCompany, Record.own, Ne.symm person])
    simpa [theCompany] using this
  constructor
  · intro h
    obtain ⟨g, m, o⟩ := List.any_eq_true.mp h
    obtain ⟨o, s⟩ := (same g).mp o
    refine ⟨{ all := true }, ?_, rfl⟩
    unfold reach
    dsimp only
    rw [ite_eq_left (List.any_eq_true.mpr ⟨g, List.mem_filter.mpr ⟨m, o⟩, by simpa using s⟩)]
  · rintro ⟨r, e, a⟩
    unfold reach at e
    dsimp only at e
    split at e
    · rename_i h
      obtain ⟨g, m, s⟩ := List.any_eq_true.mp h
      obtain ⟨m, o⟩ := List.mem_filter.mp m
      exact List.any_eq_true.mpr ⟨g, m, (same g).mpr ⟨o, by simpa using s⟩⟩
    · split at e
      · simp at e
      · simp only [Option.some.injEq] at e
        subst e
        simp at a

/-- A right is told once: over the company or over a part, never both. -/
@[rule "B-BR-EMP-701"]
theorem a_right_is_never_told_as_whole_and_as_partial (right : String × Bool) (known : right ∈ listRights)
    (fresh : Bool) (member now : Nat) (grants : List Grant) (person : member ≠ 0) :
    ¬ (whole right fresh member now grants = true ∧ partly right fresh member now grants = true) := by
  rintro ⟨w, p⟩
  simp only [whole, partly, Bool.and_eq_true] at w p
  obtain ⟨r, e, a⟩ := (whole_means_every_row right known member now grants person).mp w.2
  simp [e, a] at p

/-- With fresh proof the panel is told of a right exactly when one of its lists opens, so a list is never offered to
somebody who is refused, nor kept from somebody who may read it. -/
@[rule "B-BR-EMP-701"]
theorem the_panel_is_told_of_every_list_that_opens (right : String × Bool) (known : right ∈ listRights)
    (member now : Nat) (grants : List Grant) (person : member ≠ 0) :
    (whole right true member now grants = true ∨ partly right true member now grants = true) ↔
      (reach (rowOf right.1) member now grants).isSome = true := by
  simp only [whole, partly, Bool.true_or, Bool.true_and, whole_means_every_row right known member now grants person]
  cases e : reach (rowOf right.1) member now grants with
  | none => simp
  | some r => cases a : r.all <;> simp [a]

/-- A right that changes something is not offered to somebody who has to sign in again, whole or partial. -/
@[rule "B-BR-EMP-701"]
theorem no_change_is_offered_without_fresh_proof (right : String × Bool) (change : right.2 = true)
    (member now : Nat) (grants : List Grant) :
    whole right false member now grants = false ∧ partly right false member now grants = false := by
  simp [whole, partly, change]

/-! ### Cases -/

def reachJson : Option Reach → Json
  | none => Json.mkObj [("answer", "DENIED"), ("units", toJson ([] : List Nat)),
      ("costCentres", toJson ([] : List Nat)), ("assets", toJson ([] : List Nat)), ("teams", toJson ([] : List Nat))]
  | some r => Json.mkObj [("answer", if r.all then "ALL" else "PART"), ("units", toJson r.units),
      ("costCentres", toJson r.costCentres), ("assets", toJson r.assets), ("teams", toJson r.teams)]

def grantsJson (grants : List Grant) : Json := Json.arr (grants.map (·.json)).toArray

def reachCase (permission : String) (now : Nat) (grants : List Grant) : Json :=
  vector (Json.mkObj [("permission", permission), ("now", now), ("grants", grantsJson grants)])
    (reachJson (reach (rowOf permission) 1 now grants))

/-- A role over part `target` of one kind. -/
def part (role : Role) (scope : Scope) (target : Nat) : Grant := { member := 1, role, scope, target }

def passed (role from_ : Role) (scope : Scope) (target : Nat) : Grant :=
  { part role scope target with until_ := some 300, source := some ⟨from_, .org, 0⟩ }

/-- What members hold: nothing, one role, parts that repeat, roles that stopped or belong to somebody else. -/
def holdings : List (List Grant) := [
  [], [grant .supervisor], [grant .supervisor .unit], [grant .supervisor .costCentre], [grant .supervisor .team],
  [grant .supervisor .asset], [grant .driver .self], [grant .supervisor .self], [grant .driver .unit],
  [grant .auditor], [grant .approver .unit],
  [part .admin .unit 22, part .supervisor .unit 21, part .fleetManager .unit 22],
  [part .approver .unit 21, part .supervisor .team 42, part .finance .costCentre 31, part .admin .asset 52],
  [part .finance .unit 21, grant .supervisor], [grant .driver .self, part .approver .costCentre 32],
  [{ part .admin .unit 21 with until_ := some 200 }], [{ part .admin .unit 21 with until_ := some 201 }],
  [{ part .admin .unit 21 with ended := some 200 }, part .admin .unit 22], [{ grant .admin with since := 201 }],
  [{ grant .owner with member := 2 }, part .supervisor .unit 21], [passed .approver .owner .unit 21],
  [passed .supervisor .fleetManager .org 0, part .approver .unit 21]]

def reachCases : Array Json := (listRights.flatMap fun right =>
  holdings.map fun grants => reachCase right.1 200 grants).toArray

def panelCases : Array Json := (holdings.flatMap fun grants => [true, false].map fun (fresh : Bool) =>
  vector (Json.mkObj [("fresh", fresh), ("now", (200 : Nat)), ("grants", grantsJson grants)]) (Json.mkObj [
    ("whole", toJson ((listRights.filter (whole · fresh 1 200 grants)).map (·.1))),
    ("partial", toJson ((listRights.filter (partly · fresh 1 200 grants)).map (·.1)))])).toArray

def vectors : List Vectors := [
  ⟨"emp7/list-reach", ["B-BR-EMP-700"], reachCases⟩,
  ⟨"emp7/panel-rights", ["B-BR-EMP-701"], panelCases⟩]

end Abastevo.Emp7Reach
