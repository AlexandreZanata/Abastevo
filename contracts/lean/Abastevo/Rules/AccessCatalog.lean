import Abastevo.Kernel.Contract

/-! Access: the fixed roles and what each one may do (`docs/enterprise/permissions.md`, 7.3 and 7.4). -/

namespace Abastevo.AccessCatalog

open Lean

inductive Role
  | owner | admin | fleetManager | supervisor | finance | approver | driver | operationsStaff | auditor
  | stationAdmin | stationManager | stationAttendant | dataManager
  deriving DecidableEq, Repr

namespace Role
def all : List Role :=
  [.owner, .admin, .fleetManager, .supervisor, .finance, .approver, .driver, .operationsStaff, .auditor,
   .stationAdmin, .stationManager, .stationAttendant, .dataManager]
def code : Role → String
  | owner => "OWNER" | admin => "ADMIN" | fleetManager => "FLEET_MANAGER" | supervisor => "SUPERVISOR"
  | finance => "FINANCE" | approver => "APPROVER" | driver => "DRIVER" | operationsStaff => "OPERATIONS_STAFF"
  | auditor => "AUDITOR" | stationAdmin => "STATION_ADMIN" | stationManager => "STATION_MANAGER"
  | stationAttendant => "STATION_ATTENDANT" | dataManager => "DATA_MANAGER"
def station : Role → Bool
  | stationAdmin | stationManager | stationAttendant => true
  | _ => false
theorem mem_all (r : Role) : r ∈ all := by cases r <;> decide
end Role

/-- What a role still owes, besides the four conditions of BR-AUTH-001. -/
inductive Need | notOwnerRole | ownTrip | liveStation | fleetSide | stationSide
  deriving DecidableEq, Repr

namespace Need
def code : Need → String
  | notOwnerRole => "CANNOT_ASSIGN_OWNER" | ownTrip => "OWN_TRIPS_ONLY" | liveStation => "LIVE_STATION_AUTHORITY"
  | fleetSide => "FLEET_SIDE_ONLY" | stationSide => "STATION_SIDE_ONLY"
end Need

inductive Coverage | denied | assigned | own
  deriving DecidableEq, Repr

namespace Coverage
def code : Coverage → String | denied => "DENIED" | assigned => "ASSIGNED_SCOPE" | own => "OWN_RECORDS"
end Coverage

/-- One cell of the matrix. -/
structure Cell where
  coverage : Coverage
  needs : List Need
  deriving DecidableEq, Repr

structure Row where
  permission : String
  /-- The right may pass by delegation (B-BR-EMP-721). -/
  delegable : Bool
  cells : List Cell
  deriving Repr

/-- No cell is a refusal. -/
def Row.cell (row : Row) (role : Role) : Cell :=
  match (Role.all.zip row.cells).find? (·.1 == role) with
  | some (_, c) => c
  | none => ⟨.denied, []⟩

section Table
private abbrev x : Cell := ⟨.denied, []⟩
private abbrev o : Cell := ⟨.assigned, []⟩
private abbrev s : Cell := ⟨.own, []⟩
private abbrev n : Cell := ⟨.assigned, [.notOwnerRole]⟩
private abbrev t : Cell := ⟨.own, [.ownTrip]⟩
private abbrev l : Cell := ⟨.assigned, [.liveStation]⟩
private abbrev f : Cell := ⟨.assigned, [.fleetSide]⟩
private abbrev b : Cell := ⟨.assigned, [.liveStation, .stationSide]⟩
private abbrev yes := true
private abbrev not := false

/-- `org-permissions-v12`, in the order of `Role.all`. -/
def table : List Row := [
  ⟨"agree.agreement.manage", not, [f, f, f, x, f, x, x, x, x, b, x, x, x]⟩,
  ⟨"agree.authorization.issue", yes, [o, o, o, o, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"agree.redemption.confirm", not, [x, x, x, x, x, x, x, x, x, l, l, l, x]⟩,
  ⟨"appr.policy.manage", not, [x, x, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"audit.event.read", not, [o, o, x, x, x, x, x, x, o, x, x, x, x]⟩,
  ⟨"auth.delegation.manage", not, [o, o, o, o, o, o, x, x, x, x, x, x, x]⟩,
  ⟨"auth.role.assign", not, [o, n, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"auth.role.read", not, [x, x, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"back.support.approve", not, [o, o, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"budg.budget.manage", yes, [o, o, x, x, o, x, x, x, x, x, x, x, x]⟩,
  ⟨"budg.budget.read", yes, [x, x, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"check.checklist.execute", not, [s, s, s, s, x, x, s, s, x, x, x, x, x]⟩,
  ⟨"check.incident.manage", yes, [o, o, o, o, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"check.incident.report", not, [s, s, s, s, x, x, s, s, x, x, x, x, x]⟩,
  ⟨"check.template.manage", yes, [o, o, o, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"claim.claim.submit", not, [o, o, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"data.key.manage", not, [o, o, x, x, x, x, x, x, x, x, x, x, o]⟩,
  ⟨"data.usage.read", not, [o, o, x, x, x, x, x, x, x, x, x, x, o]⟩,
  ⟨"doc.document.allocate", yes, [x, x, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"doc.document.attach", not, [s, s, s, s, o, x, s, s, x, x, x, x, x]⟩,
  ⟨"doc.document.confer", yes, [o, o, x, x, o, x, x, x, x, x, x, x, x]⟩,
  ⟨"doc.document.read", yes, [x, x, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"doc.document.view_content", yes, [o, o, o, x, o, o, s, s, x, x, x, x, x]⟩,
  ⟨"exp.category.manage", yes, [x, x, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"exp.expense.read", yes, [o, o, o, o, o, o, s, s, x, x, x, x, x]⟩,
  ⟨"exp.expense.record", not, [s, s, s, s, s, x, s, s, x, x, x, x, x]⟩,
  ⟨"exp.expense.review", yes, [o, o, x, x, o, o, x, x, x, x, x, x, x]⟩,
  ⟨"fin.payable.read", yes, [x, x, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"fin.payment.record", yes, [o, x, x, x, o, x, x, x, x, x, x, x, x]⟩,
  ⟨"fin.period.close", yes, [o, x, x, x, o, x, x, x, x, x, x, x, x]⟩,
  ⟨"fin.period.reopen", not, [o, x, x, x, o, x, x, x, x, x, x, x, x]⟩,
  ⟨"find.finding.read", yes, [o, o, o, x, o, x, x, x, x, x, x, x, x]⟩,
  ⟨"find.finding.resolve", yes, [o, o, o, x, o, x, x, x, x, x, x, x, x]⟩,
  ⟨"fiscal.document.approve", not, [o, o, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"fiscal.document.cancel", not, [x, x, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"fiscal.document.export", not, [o, o, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"fiscal.document.issue", not, [x, x, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"fiscal.document.prepare", not, [o, o, x, x, o, x, x, x, x, x, x, x, x]⟩,
  ⟨"fiscal.document.read", not, [o, o, x, x, o, x, x, x, x, x, x, x, x]⟩,
  ⟨"fiscal.ledger.manage", not, [o, o, x, x, o, x, x, x, x, x, x, x, x]⟩,
  ⟨"fiscal.ledger.read", not, [o, o, x, x, o, x, x, x, x, x, x, x, x]⟩,
  ⟨"fleet.asset.assign", yes, [o, o, o, o, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"fleet.asset.manage", yes, [o, o, o, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"fleet.asset.read", yes, [o, o, o, o, o, o, s, s, x, x, x, x, x]⟩,
  ⟨"fleet.reservation.manage", yes, [o, o, o, o, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"fleet.supplier.manage", yes, [o, o, o, x, o, x, x, x, x, x, x, x, x]⟩,
  ⟨"fuel.fueling.amend", yes, [o, o, o, x, o, x, x, x, x, x, x, x, x]⟩,
  ⟨"fuel.fueling.read", yes, [o, o, o, o, o, o, s, s, x, x, x, x, x]⟩,
  ⟨"fuel.fueling.record", not, [s, s, s, s, x, x, s, s, x, x, x, x, x]⟩,
  ⟨"fuel.fueling.review", yes, [o, o, o, x, o, o, x, x, x, x, x, x, x]⟩,
  ⟨"gps.geofence.manage", yes, [o, o, o, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"gps.location.read_live", yes, [o, o, o, o, x, x, t, x, x, x, x, x, x]⟩,
  ⟨"gps.track.read", yes, [o, o, o, o, x, x, t, x, x, x, x, x, x]⟩,
  ⟨"idn.credential.manage", not, [o, o, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"idn.employee.manage", not, [o, o, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"idn.employee.read", yes, [o, o, o, o, o, o, x, x, x, x, x, x, x]⟩,
  ⟨"idn.invitation.manage", not, [o, o, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"idn.membership.manage", not, [o, o, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"import.batch.run", not, [o, o, o, x, o, x, x, x, x, x, x, x, x]⟩,
  ⟨"integ.connection.manage", not, [o, o, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"kpi.dashboard.read", yes, [o, o, o, o, o, x, x, x, x, x, x, x, x]⟩,
  ⟨"maint.plan.manage", yes, [o, o, o, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"maint.request.create", not, [s, s, o, o, x, x, s, s, x, x, x, x, x]⟩,
  ⟨"maint.workorder.manage", yes, [o, o, o, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"maint.workorder.review", yes, [o, o, x, x, o, o, x, x, x, x, x, x, x]⟩,
  ⟨"meter.reading.correct", yes, [o, o, o, o, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"meter.reading.record", not, [o, o, o, o, x, x, s, s, x, x, x, x, x]⟩,
  ⟨"notif.rule.manage", not, [x, x, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"org.group.manage", not, [o, x, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"org.legal_entity.manage", not, [o, o, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"org.lifecycle.manage", not, [o, x, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"org.ownership.transfer", not, [o, x, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"org.settings.manage", not, [o, o, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"org.settings.read", yes, [o, o, o, o, o, o, x, x, x, x, x, x, x]⟩,
  ⟨"org.structure.manage", not, [o, o, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"route.plan.manage", yes, [o, o, o, o, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"rpt.export.run", not, [o, o, o, x, o, x, x, x, x, x, x, x, x]⟩,
  ⟨"stn.metrics.read", not, [x, x, x, x, x, x, x, x, x, l, l, x, x]⟩,
  ⟨"stn.price.publish", not, [x, x, x, x, x, x, x, x, x, l, l, x, x]⟩,
  ⟨"stn.profile.edit", not, [x, x, x, x, x, x, x, x, x, l, l, x, x]⟩,
  ⟨"stn.reply.official", not, [x, x, x, x, x, x, x, x, x, l, l, x, x]⟩,
  ⟨"stn.team.manage", not, [x, x, x, x, x, x, x, x, x, l, x, x, x]⟩,
  ⟨"stock.movement.record", yes, [o, o, o, x, x, x, x, o, x, x, x, x, x]⟩,
  ⟨"stock.reconcile", yes, [x, x, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"stock.tank.manage", yes, [o, o, o, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"subs.plan.manage", not, [o, x, x, x, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"subs.plan.read", not, [o, o, x, x, o, x, x, x, x, x, x, x, x]⟩,
  ⟨"trip.mission.manage", yes, [o, o, o, o, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"trip.trip.close_for_other", yes, [o, o, o, o, x, x, x, x, x, x, x, x, x]⟩,
  ⟨"trip.trip.read", yes, [o, o, o, o, o, o, s, s, x, x, x, x, x]⟩,
  ⟨"trip.trip.review", yes, [o, o, o, o, x, o, x, x, x, x, x, x, x]⟩,
  ⟨"trip.trip.start", not, [s, s, s, s, x, x, s, x, x, x, x, x, x]⟩,
  ⟨"org.ownership.respond", not, [o, o, o, o, o, o, o, o, o, l, l, l, o]⟩
]
end Table

def stationRowSafe (row : Row) : Bool :=
  Role.all.all fun role =>
    !role.station || row.cell role == ⟨.denied, []⟩ || (row.cell role).needs.contains .liveStation

/-- Whatever a station role may do, it owes a live authority of the station. -/
@[rule "BR-AUTH-015"]
theorem every_station_right_needs_a_live_authority (row : Row) (known : row ∈ table) (role : Role)
    (station : role.station = true) (allowed : (row.cell role).coverage ≠ .denied) :
    Need.liveStation ∈ (row.cell role).needs := by
  have checked : table.all stationRowSafe = true := by decide +kernel
  have here := List.all_eq_true.mp checked row known
  have cell := List.all_eq_true.mp here role role.mem_all
  simp only [station, Bool.not_true, Bool.false_or, Bool.or_eq_true, beq_iff_eq] at cell
  rcases cell with refused | owes
  · exact absurd (by rw [refused]) allowed
  · simpa using owes

/-- The administrator's right to give roles never carries the role of owner. -/
@[rule "BR-AUTH-007"]
theorem only_the_owner_gives_roles_without_a_limit (role : Role) (row : Row) (known : row ∈ table)
    (assign : row.permission = "auth.role.assign") (allowed : (row.cell role).coverage ≠ .denied) :
    role = .owner ∨ Need.notOwnerRole ∈ (row.cell role).needs := by
  have checked : table.all (fun row => !(row.permission == "auth.role.assign") ||
      Role.all.all fun role => role == .owner || (row.cell role).coverage == .denied ||
        (row.cell role).needs.contains .notOwnerRole) = true := by decide +kernel
  have here := List.all_eq_true.mp checked row known
  simp only [assign, beq_self_eq_true, Bool.not_true, Bool.false_or] at here
  have cell := List.all_eq_true.mp here role role.mem_all
  simp only [Bool.or_eq_true, beq_iff_eq] at cell
  rcases cell with (isOwner | refused) | owes
  · exact Or.inl isOwner
  · exact absurd refused allowed
  · exact Or.inr (by simpa using owes)

/-! ### Cases -/

def catalogCases : Array Json := (table.map fun row =>
  vector (Json.mkObj [("permission", row.permission)]) (Json.mkObj [
    ("delegable", row.delegable),
    ("cells", Json.arr (Role.all.map fun role =>
      let cell := row.cell role
      Json.mkObj [("role", role.code), ("coverage", cell.coverage.code),
        ("needs", Json.arr (cell.needs.map (toJson ·.code)).toArray)]).toArray)])).toArray

def vectors : List Vectors :=
  [⟨"access/catalog", ["BR-AUTH-007", "BR-AUTH-015"], catalogCases⟩]

end Abastevo.AccessCatalog
