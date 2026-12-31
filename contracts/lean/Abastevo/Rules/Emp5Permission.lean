import Abastevo.Rules.AccessCatalog

/-! Who may manage stock, maintenance, findings and agreements (`docs/enterprise/contract.md`, B-BR-EMP-571, 572 and
597). The table is the one of `AccessCatalog`, which is replayed against the catalog of the server; here are the
properties that these rules ask of it. -/

namespace Abastevo.Emp5Permission

open AccessCatalog

/-- The keys that B-BR-EMP-571 activated. -/
def management : List String :=
  ["stock.tank.manage", "stock.movement.record", "maint.plan.manage", "maint.workorder.manage",
      "maint.workorder.review",
    "maint.request.create", "kpi.dashboard.read", "find.finding.read", "find.finding.resolve", "audit.event.read",
    "org.group.manage"]

/-- What `role` may do with `permission`: nothing when the table does not know it. -/
def coverage (permission : String) (role : Role) : Coverage :=
  match table.find? (·.permission == permission) with
  | some row => (row.cell role).coverage
  | none => .denied

/-- The eleven keys are in the table, and none of them is given to nobody. -/
theorem every_management_key_has_a_holder (p : String) (h : p ∈ management) : ∃ role, coverage p role ≠ .denied := by
  have checked : management.all (fun p => Role.all.any fun r => coverage p r != .denied) = true := by decide +kernel
  have := List.all_eq_true.mp checked p h
  obtain ⟨r, _, ok⟩ := List.any_eq_true.mp this
  exact ⟨r, by simpa using ok⟩

/-- A station role and the data manager have no right over the stock, the maintenance, the figures, the findings, the
trail or the group of a company. -/
@[rule "B-BR-EMP-571"]
theorem stations_and_the_data_manager_manage_nothing (p : String) (h : p ∈ management) (role : Role)
    (outside : role.station = true ∨ role = .dataManager) : coverage p role = .denied := by
  have checked : management.all (fun p => Role.all.all fun r =>
      !(r.station || r == .dataManager) || coverage p r == .denied) = true := by decide +kernel
  have := List.all_eq_true.mp (List.all_eq_true.mp checked p h) role role.mem_all
  rcases outside with s | s <;> simp_all

/-- Who drives or works in the field only asks for a repair, for their own records; the one other right is to record
the stock, of the operations staff. Neither sees a figure, a finding or the trail. -/
@[rule "B-BR-EMP-571"]
theorem the_field_only_asks_for_repairs (p : String) (h : p ∈ management) (role : Role)
    (field : role = .driver ∨ role = .operationsStaff) (allowed : coverage p role ≠ .denied) :
    (p = "maint.request.create" ∧ coverage p role = .own) ∨
    (p = "stock.movement.record" ∧ role = .operationsStaff) := by
  have checked : management.all (fun p => [Role.driver, .operationsStaff].all fun r => coverage p r == .denied ||
      (p == "maint.request.create" && coverage p r == .own) ||
      (p == "stock.movement.record" && r == .operationsStaff)) = true := by decide +kernel
  have := List.all_eq_true.mp (List.all_eq_true.mp checked p h) role (by simp [field])
  simp only [Bool.or_eq_true, beq_iff_eq, Bool.and_eq_true] at this
  rcases this with (a | a) | a
  · exact absurd a allowed
  · exact .inl a
  · exact .inr a

/-- The auditor reads the trail and nothing else of these keys: the role changes nothing. -/
@[rule "B-BR-EMP-571"]
theorem the_auditor_only_reads_the_trail (p : String) (h : p ∈ management) (allowed : coverage p .auditor ≠ .denied) :
    p = "audit.event.read" := by
  have checked : management.all (fun p => coverage p .auditor == .denied || p == "audit.event.read") = true := by
    decide +kernel
  have := List.all_eq_true.mp checked p h
  simp only [Bool.or_eq_true, beq_iff_eq] at this
  rcases this with a | a
  · exact absurd a allowed
  · exact a

/-- Whoever may correct the balance of a tank may also record its movements, but not the other way round: the staff that
records the stock cannot hide a difference. -/
theorem recording_the_stock_does_not_correct_it :
    (∀ role, coverage "stock.tank.manage" role ≠ .denied → coverage "stock.movement.record" role ≠ .denied) ∧
      ∀ role, coverage "stock.tank.manage" role ≠ .denied ↔ role = .owner ∨ role = .admin ∨ role = .fleetManager := by
  constructor <;> intro role <;> cases role <;> decide +kernel

/-- Nobody issues an authorization and confirms it with the same role: the company issues, the station confirms. -/
@[rule "B-BR-EMP-597"]
theorem nobody_issues_and_redeems (role : Role) :
    coverage "agree.authorization.issue" role = .denied ∨ coverage "agree.redemption.confirm" role = .denied := by
  cases role <;> decide +kernel

/-- An agreement is managed by the company only as its fleet side, and by a station only with a live authority and as
its station side. -/
@[rule "B-BR-EMP-597"]
theorem each_party_manages_only_its_side (row : Row) (known : row ∈ table)
    (p : row.permission = "agree.agreement.manage")
    (role : Role) (allowed : (row.cell role).coverage ≠ .denied) :
    if role.station then Need.liveStation ∈ (row.cell role).needs ∧ Need.stationSide ∈ (row.cell role).needs
    else Need.fleetSide ∈ (row.cell role).needs := by
  have checked : table.all (fun row => !(row.permission == "agree.agreement.manage") || Role.all.all fun role =>
      (row.cell role).coverage == .denied || (if role.station then (row.cell role).needs.contains .liveStation &&
        (row.cell role).needs.contains .stationSide else (row.cell role).needs.contains .fleetSide)) = true := by
    decide +kernel
  have here := List.all_eq_true.mp checked row known
  simp only [p, beq_self_eq_true, Bool.not_true, Bool.false_or] at here
  have cell := List.all_eq_true.mp here role role.mem_all
  simp only [Bool.or_eq_true, beq_iff_eq] at cell
  rcases cell with refused | owes
  · exact absurd refused allowed
  · split at owes <;> simp_all

/-- The keys of a station give a company role nothing. -/
@[rule "B-BR-EMP-597"]
theorem a_company_role_has_no_station_right (p : String) (role : Role) (company : role.station = false)
    (key : p ∈ ["agree.redemption.confirm", "stn.metrics.read", "stn.price.publish", "stn.profile.edit",
      "stn.reply.official", "stn.team.manage"]) : coverage p role = .denied := by
  revert company
  simp only [List.mem_cons, List.not_mem_nil, or_false] at key
  rcases key with rfl | rfl | rfl | rfl | rfl | rfl <;> cases role <;> decide +kernel

def vectors : List Vectors := []

end Abastevo.Emp5Permission
