import Abastevo.Rules.Access

/-! EMP-AUTH-005, 011, EMP-FLEET-006 and the catalog of 2026-11-15: scopes that name one part of a company,
own assets, the auditor and exports (`docs/enterprise/contract.md`). The decision is the one of `Access`. -/

namespace Abastevo.Emp2Access

open Lean AccessCatalog Access

theorem allowed_by_one (row : Row) (member now : Nat) (r : Record) (g : Grant) (company : r.company = 1)
    (here : g.company = 1) : allows row member now r [g] ↔ g.opens row member now r = true := by
  rw [allows_iff]; simp [company, here]

/-! ### One unit, cost centre, team or asset (B-BR-EMP-236, 237, 238) -/

/-- A role for one part opens a record exactly when the record itself carries that part, whatever else it carries. -/
@[rule "B-BR-EMP-236" "B-BR-EMP-237"]
theorem a_structural_role_opens_exactly_what_carries_its_part (row : Row) (member now : Nat) (r : Record) (g : Grant)
    (record : r.company = 1 ∧ r.list = false) (mine : g.company = 1 ∧ g.member = member ∧ g.live now = true)
    (part : g.scope.structural = true) (named : g.target ≠ 0) (whole : g.cell row = ⟨.assigned, []⟩) :
    allows row member now r [g] ↔ r.carries g.scope g.target := by
  rw [allowed_by_one _ _ _ _ _ record.1 mine.1]
  simp only [Grant.opens, mine.2.1, mine.2.2, whole, beq_self_eq_true, Bool.true_and, List.all_nil, Bool.and_true,
    show (Coverage.assigned != Coverage.denied) = true from rfl,
    show (Coverage.assigned != Coverage.own) = true from rfl, Bool.true_or]
  cases s : g.scope <;> simp only [s, Scope.structural, Bool.false_eq_true] at part <;>
    simp only [Grant.reaches, s, record.2, Bool.false_and, Bool.false_eq_true, ite_false, Record.carries,
      Bool.and_eq_true, bne_iff_ne, ne_eq, beq_iff_eq, List.contains_iff_mem]
  all_goals exact ⟨fun h => h.2, fun h => ⟨by omega, h⟩⟩

/-- What a record does not say is no match: a record without parts is closed to every role for one part. -/
@[rule "B-BR-EMP-236"]
theorem a_record_without_parts_is_closed_to_structural_roles (row : Row) (member now : Nat) (r : Record)
    (grants : List Grant) (list : r.list = false) (bare : r.unit = 0 ∧ r.costCentre = 0 ∧ r.asset = 0 ∧ r.teams = [])
    (structural : ∀ g ∈ grants, g.scope.structural = true) : ¬ allows row member now r grants := by
  intro h
  obtain ⟨g, mem, _, _, _, reach⟩ := allowed_only_by_a_live_assignment_of_the_person _ _ _ _ _ h
  have part := structural g mem
  cases s : g.scope <;> simp_all [Grant.reaches, Scope.structural]

/-- Being in a team opens nothing. Only an assignment that names the team does. -/
@[rule "B-BR-EMP-237"]
theorem a_team_alone_opens_nothing (row : Row) (member now : Nat) (r : Record) (grants : List Grant)
    (teams : List Nat) (none_ : ∀ g ∈ grants, g.scope ≠ .team) :
    allows row member now { r with teams } grants ↔ allows row member now r grants := by
  have same : ∀ g ∈ grants, g.opens row member now { r with teams } = g.opens row member now r := by
    intro g mem
    have other := none_ g mem
    have needs (n : Need) : Need.met { r with teams } member n = Need.met r member n := by cases n <;> rfl
    simp only [Grant.opens, Grant.reaches, Record.own, funext needs]
    cases s : g.scope <;> simp_all
  simp only [allows_iff]
  constructor <;> rintro ⟨a, b, g, mem, opens⟩ <;> refine ⟨a, b, g, mem, ?_⟩
  · rw [← same g mem]; exact opens
  · rw [same g mem]; exact opens

/-- To give a role for one part, a person needs the same rights as to give it for the whole company. -/
@[rule "B-BR-EMP-238"]
theorem a_smaller_part_does_not_lower_what_the_giver_needs (catalog : List Row) (giver : List Role) (role : Role)
    (scope : Scope) (part : scope.structural = true) (h : canAssign catalog giver role scope = true) :
    role ≠ .owner ∧ canAssign catalog giver role .org = true := by
  cases scope <;> simp only [Scope.structural, Bool.false_eq_true] at part <;>
    cases role <;> simp_all [canAssign, Role.station] <;> exact h.2

/-- `ScopeWithin`. -/
def scopeWithin (outer : Scope) (outerTarget : Nat) (inner : Scope) (innerTarget : Nat) : Bool :=
  outer == .org || (outer == inner && outerTarget == innerTarget)

/-- An owner who reduces an own role never reaches a record that was out of reach before. -/
@[rule "B-BR-EMP-238"]
theorem a_reduced_scope_opens_no_new_record (row : Row) (member now : Nat) (r : Record) (g : Grant) (scope : Scope)
    (target : Nat) (within_ : scopeWithin g.scope g.target scope target = true)
    (h : ({ g with scope, target } : Grant).opens row member now r = true) : g.opens row member now r = true := by
  simp only [scopeWithin, Bool.or_eq_true, Bool.and_eq_true, beq_iff_eq] at within_
  rcases within_ with whole | ⟨same, there⟩
  · have cell : ({ g with scope, target } : Grant).cell row = g.cell row := rfl
    have live : ({ g with scope, target } : Grant).live now = g.live now := rfl
    simp only [Grant.opens, cell, live] at h ⊢
    have reaches : g.reaches member r = true := by simp [Grant.reaches, whole]
    simp only [Bool.and_eq_true] at h ⊢
    exact ⟨⟨⟨h.1.1.1, reaches⟩, h.1.2⟩, h.2⟩
  · subst same; subst there; exact h

/-! ### The assets of the member (B-BR-EMP-246) -/

/-- With a role over own records an asset is open exactly while it is assigned to the person. -/
@[rule "B-BR-EMP-246"]
theorem a_self_role_opens_an_asset_only_while_it_is_assigned (row : Row) (member now asset assignee : Nat) (g : Grant)
    (mine : g.company = 1 ∧ g.member = member ∧ g.live now = true) (self : g.scope = .self) (someone : member ≠ 0)
    (right : (g.cell row).coverage ≠ .denied) (plain : (g.cell row).needs = []) :
    allows row member now { asset, assignee } [g] ↔ assignee = member := by
  rw [allowed_by_one _ _ _ _ _ rfl mine.1]
  have nobody : ((0 : Nat) == member) = false := by simp; omega
  have positive : ((g.cell row).coverage != .denied) = true := by simpa using right
  simp only [Grant.opens, mine.2.1, mine.2.2, beq_self_eq_true, Bool.true_and, positive, Grant.reaches, self,
    Scope.structural, Bool.false_and, Bool.false_eq_true, ite_false, Record.own, nobody, Bool.false_or, plain,
    List.all_nil, Bool.and_true, Bool.and_eq_true, Bool.or_eq_true, beq_iff_eq]
  exact ⟨fun h => h.1, fun h => ⟨h, .inr h⟩⟩

/-- For every other role the assignment of the asset changes nothing: it gives no right by itself. -/
@[rule "B-BR-EMP-246"]
theorem an_assignment_gives_no_right_by_itself (row : Row) (member now : Nat) (r : Record) (grants : List Grant)
    (assignee : Nat) (wide : ∀ g ∈ grants, g.scope ≠ .self ∧ (g.cell row).coverage ≠ .own) :
    allows row member now { r with assignee } grants ↔ allows row member now r grants := by
  have same : ∀ g ∈ grants, g.opens row member now { r with assignee } = g.opens row member now r := by
    intro g mem
    obtain ⟨other, whole⟩ := wide g mem
    have needs (n : Need) : Need.met { r with assignee } member n = Need.met r member n := by cases n <;> rfl
    have own : ((g.cell row).coverage != .own) = true := by simpa using whole
    simp only [Grant.opens, Grant.reaches, own, Bool.true_or, funext needs]
    cases s : g.scope <;> simp_all
  simp only [allows_iff]
  constructor <;> rintro ⟨a, b, g, mem, opens⟩ <;> refine ⟨a, b, g, mem, ?_⟩
  · rw [← same g mem]; exact opens
  · rw [same g mem]; exact opens

/-- `SelfCandidate`: only then the server asks who the asset is assigned to. -/
def selfCandidate (row : Row) (member now : Nat) (grants : List Grant) : Bool :=
  grants.any fun g => g.member == member && g.scope == .self && g.live now && (g.cell row).coverage != .denied

/-! ### The auditor (B-BR-EMP-247) and the roles of reservations and checklists (B-BR-EMP-292) -/

/-- Whoever is only an auditor passes for the audit trail, and for the answer to a transfer sent to them. -/
@[rule "B-BR-EMP-247"]
theorem the_auditor_reads_the_trail_and_changes_nothing (row : Row) (known : row ∈ table) (member now : Nat)
    (r : Record) (grants : List Grant) (only : ∀ g ∈ grants, g.role = .auditor)
    (h : allows row member now r grants) :
    row.permission = "audit.event.read" ∨ row.permission = "org.ownership.respond" := by
  obtain ⟨g, mem, _, _, right, _⟩ := allowed_only_by_a_live_assignment_of_the_person _ _ _ _ _ h
  have checked : table.all (fun row => (row.cell .auditor).coverage == .denied ||
      row.permission == "audit.event.read" || row.permission == "org.ownership.respond") = true := by decide +kernel
  have cell := List.all_eq_true.mp checked row known
  have role := only g mem
  have own : (row.cell .auditor).coverage ≠ .denied := by
    cases s : g.source with
    | none => simpa only [Grant.cell, s, role] using right
    | some from_ =>
      have out : delegableRoles.contains Role.auditor = false := by decide
      simp only [Grant.cell, s, role, delegatedCell, out, Bool.and_false, Bool.false_and, Bool.false_eq_true,
        ite_false, ne_eq, not_true_eq_false] at right
  simp only [Bool.or_eq_true, beq_iff_eq, own, false_or] at cell
  exact cell

/-- Who may do each of the three acts, over the part of the company that the assignment names, and nobody else. -/
def named : List (String × List Role) := [
  ("fleet.reservation.manage", [.owner, .admin, .fleetManager, .supervisor]),
  ("check.template.manage", [.owner, .admin, .fleetManager]),
  ("check.incident.manage", [.owner, .admin, .fleetManager, .supervisor])]

@[rule "B-BR-EMP-292"]
theorem reservations_and_checklists_have_exactly_these_roles (permission : String) (roles : List Role)
    (known : (permission, roles) ∈ named) (role : Role) :
    ∃ row ∈ table, row.permission = permission ∧
      row.cell role = if role ∈ roles then ⟨.assigned, []⟩ else ⟨.denied, []⟩ := by
  have checked : named.all (fun (permission, roles) => table.any fun row => row.permission == permission &&
      Role.all.all fun role => row.cell role == if role ∈ roles then ⟨.assigned, []⟩ else ⟨.denied, []⟩) = true := by
    decide +kernel
  have here := List.all_eq_true.mp checked _ known
  simp only [List.any_eq_true, Bool.and_eq_true, beq_iff_eq] at here
  obtain ⟨row, mem, name, all_⟩ := here
  exact ⟨row, mem, name, by simpa using List.all_eq_true.mp all_ role role.mem_all⟩

/-- A person whose only role is for one part of the company reserves only the assets of that part. -/
@[rule "B-BR-EMP-292"]
theorem a_reservation_right_stays_inside_the_assigned_part (row : Row) (member now : Nat) (r : Record)
    (grants : List Grant) (record : r.list = false) (part : ∀ g ∈ grants, g.scope.structural = true)
    (h : allows row member now r grants) : ∃ g ∈ grants, g.member = member ∧ r.carries g.scope g.target :=
  a_structural_role_stays_inside_its_part row member now r grants record h part

/-! ### Exports (B-BR-EMP-248) -/

/-- The company as the target of an export: it is no record of a person and carries no part. -/
def company : Record := {}

/-- What `ExportAuthority` asks for each of the two rights: the roles that the person holds, not those received. -/
def holds (row : Row) (member now : Nat) (grants : List Grant) : Bool :=
  (grants.filter fun g => g.source.isNone).any (·.opens row member now company)

def mayExport (run read : Row) (member now : Nat) (grants : List Grant) : Bool :=
  holds run member now grants && holds read member now grants

theorem held_for_the_whole_company (row : Row) (member now : Nat) (grants : List Grant) (someone : member ≠ 0)
    (h : holds row member now grants = true) : ∃ g ∈ grants, g.member = member ∧ g.live now = true ∧
      g.scope = .org ∧ g.source = none ∧ (g.cell row).coverage = .assigned := by
  simp only [holds, List.any_eq_true, List.mem_filter, Option.isNone_iff_eq_none] at h
  obtain ⟨g, ⟨mem, own⟩, opens⟩ := h
  have nobody : ((0 : Nat) == member) = false := by simp; omega
  simp only [Grant.opens, Bool.and_eq_true, beq_iff_eq, bne_iff_ne, Bool.or_eq_true] at opens
  obtain ⟨⟨⟨⟨⟨who, live⟩, right⟩, reach⟩, records⟩, _⟩ := opens
  refine ⟨g, mem, who, live, ?_, own, ?_⟩
  · cases s : g.scope <;> simp_all [Grant.reaches, company, Record.own, Scope.structural]
  · simp only [Record.own, company, nobody, Bool.or_self, Bool.false_eq_true, or_false] at records
    cases c : (g.cell row).coverage <;> simp_all

/-- A file leaves the company only for a person who holds both rights, each for the whole company and as an own
role: a right for one part, for own records or by delegation is not enough, and one right does not bring the other. -/
@[rule "B-BR-EMP-248"]
theorem an_export_needs_both_rights_for_the_whole_company (run read : Row) (member now : Nat) (grants : List Grant)
    (someone : member ≠ 0) (h : mayExport run read member now grants = true) :
    (∃ g ∈ grants, g.scope = .org ∧ g.source = none ∧ (g.cell run).coverage = .assigned) ∧
      ∃ g ∈ grants, g.scope = .org ∧ g.source = none ∧ (g.cell read).coverage = .assigned := by
  simp only [mayExport, Bool.and_eq_true] at h
  obtain ⟨g, mem, _, _, scope, own, right⟩ := held_for_the_whole_company run member now grants someone h.1
  obtain ⟨k, mem2, _, _, scope2, own2, right2⟩ := held_for_the_whole_company read member now grants someone h.2
  exact ⟨⟨g, mem, scope, own, right⟩, ⟨k, mem2, scope2, own2, right2⟩⟩

/-- `ExportableRead`: a registered right with three parts that ends in `read` and is no location. -/
def exportable (permission : String) : Bool :=
  table.any (·.permission == permission) &&
    match permission.splitOn "." with
    | [area, _, act] => area != "gps" && act == "read"
    | _ => false

/-! ### Cases -/

def optionalPermissions : List String := ["fleet.asset.read", "fleet.asset.assign", "fleet.asset.manage"]

def assetCases : Array Json := Id.run do
  let mut out := #[]
  let one (permission : String) (assignee now : Nat) (grants : List Grant) :=
    let r : Record := { asset := 51, assignee }
    vector (Json.mkObj [("permission", permission), ("assignee", assignee), ("now", now),
        ("grants", Json.arr (grants.map (·.json)).toArray)])
      (Json.mkObj [("candidate", selfCandidate (rowOf permission) 1 now grants),
        ("covered", grants.any (·.opens (rowOf permission) 1 now r))])
  for permission in optionalPermissions do
    for assignee in [0, 1, 2] do
      for role in [Role.driver, .operationsStaff, .supervisor, .auditor] do
        for scope in [Scope.self, .org, .unit, .asset] do
          out := out.push (one permission assignee 200 [grant role scope])
  for now in [99, 100, 149, 150] do
    out := out.push (one "fleet.asset.read" 1 now [{ grant .driver .self with until_ := some 150 }])
    out := out.push (one "fleet.asset.read" 1 now [{ grant .driver .self with ended := some 150 }])
  out := out.push (one "fleet.asset.read" 1 200 [{ grant .driver .self with member := 2, target := 2 }])
  return out

def withinCases : Array Json :=
  let places : List (Scope × Nat) :=
    [(Scope.org, 0), (.self, 1), (.unit, 21), (.unit, 22), (.costCentre, 21), (.team, 21), (.asset, 21)]
  (places.flatMap fun (outer, a) => places.map fun (inner, b) =>
    vector (Json.mkObj [("outer", outer.code), ("outerTarget", a), ("inner", inner.code), ("innerTarget", b)])
      (scopeWithin outer a inner b)).toArray

def exportCases : Array Json := Id.run do
  let mut out := #[]
  let one (read : String) (now : Nat) (grants : List Grant) :=
    vector (Json.mkObj [("read", read), ("now", now), ("grants", Json.arr (grants.map (·.json)).toArray)])
      (Json.mkObj [("run", holds (rowOf "rpt.export.run") 1 now grants), ("read", holds (rowOf read) 1 now grants)])
  for role in Role.all do
    unless role.station do
      for read in ["fuel.fueling.read", "subs.plan.read", "audit.event.read"] do
        out := out.push (one read 200 [grant role])
  for scope in [Scope.self, .unit, .costCentre, .team, .asset] do
    out := out.push (one "fuel.fueling.read" 200 [grant .fleetManager scope])
    out := out.push (one "fuel.fueling.read" 200 [grant .approver, grant .fleetManager scope])
    out := out.push (one "subs.plan.read" 200 [grant .fleetManager, grant .finance scope])
  -- Two roles that have one right each, and a role that was only received.
  out := out.push (one "data.usage.read" 200 [grant .fleetManager, grant .dataManager])
  let received : Grant := { grant .finance with source := some ⟨.finance, .org, 0⟩, until_ := some 300 }
  out := out.push (one "exp.expense.read" 200 [received])
  out := out.push (one "exp.expense.read" 200 [received, grant .fleetManager])
  for now in [99, 100, 149, 150] do
    out := out.push (one "fuel.fueling.read" now [{ grant .fleetManager with until_ := some 150 }])
    out := out.push (one "fuel.fueling.read" now [grant .fleetManager, { grant .admin with ended := some 150 }])
  return out

def exportableCases : Array Json :=
  let keys : List String := table.map (·.permission) ++
    ["", "read", "a.read", "invented.record.read", "Fleet.asset.read", "fleet.asset.read ",
      "fleet.asset.read.all", "gps.track.read "]
  (keys.map fun (permission : String) => vector permission (exportable permission)).toArray

def vectors : List Vectors :=
  [ ⟨"emp2/self-asset", ["B-BR-EMP-246"], assetCases⟩,
    ⟨"emp2/scope-within", ["B-BR-EMP-238"], withinCases⟩,
    ⟨"emp2/export-rights", ["B-BR-EMP-248"], exportCases⟩,
    ⟨"emp2/exportable-read", ["B-BR-EMP-248"], exportableCases⟩ ]

end Abastevo.Emp2Access
