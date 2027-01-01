import Abastevo.Rules.Emp2Access

/-! Who reads the trail, who takes the complete export and who the trail says that acted
(`docs/enterprise/contract.md`, B-BR-EMP-865, 867, 868). The decision about a right is the one of `Access`. -/

namespace Abastevo.Emp8Trail

open Lean AccessCatalog Access Emp2Access

/-! ### The auditor (B-BR-EMP-865) -/

def auditorKeys : List String := ["audit.event.read", "org.ownership.respond"]

/-- A person who is also an auditor may do what the other roles allow, and nothing more, outside the trail and the
answer to a transfer: the role opens no record, setting or file, and takes nothing away. -/
@[rule "B-BR-EMP-865"]
theorem an_auditor_role_opens_nothing_else_and_takes_nothing (row : Row) (known : row ∈ table) (member now : Nat)
    (r : Record) (others audits : List Grant) (here : ∀ g ∈ others ++ audits, g.company = 1)
    (only : ∀ g ∈ audits, g.role = .auditor) (another : row.permission ∉ auditorKeys) :
    allows row member now r (others ++ audits) ↔ allows row member now r others := by
  rw [roles_add_up _ _ _ _ _ _ here]
  refine ⟨fun h => h.elim id fun h => ?_, Or.inl⟩
  have trail := the_auditor_reads_the_trail_and_changes_nothing row known member now r audits only h
  exact absurd (by simpa [auditorKeys] using trail) another

/-- With any number of auditor roles and no other, a person asks for no file. -/
@[rule "B-BR-EMP-865"]
theorem an_auditor_alone_asks_for_no_export (read : Row) (member now : Nat) (grants : List Grant)
    (someone : member ≠ 0) (only : ∀ g ∈ grants, g.role = .auditor) :
    mayExport (rowOf "rpt.export.run") read member now grants = false := by
  cases h : mayExport (rowOf "rpt.export.run") read member now grants with
  | false => rfl
  | true =>
    obtain ⟨⟨g, mem, _, own, right⟩, _⟩ :=
      an_export_needs_both_rights_for_the_whole_company _ _ member now grants someone h
    have none_ : ((rowOf "rpt.export.run").cell .auditor).coverage = .denied := by decide +kernel
    simp only [Grant.cell, own, only g mem, none_, reduceCtorEq] at right

/-- The trail is of the company: an auditor of one part of it, or of own records, reads none. -/
@[rule "B-BR-EMP-865"]
theorem the_trail_opens_only_to_an_auditor_of_the_whole_company (member now : Nat) (g : Grant) (someone : member ≠ 0)
    (role : g.role = .auditor) (own : g.source = none)
    (mine : g.company = 1 ∧ g.member = member ∧ g.live now = true) :
    allows (rowOf "audit.event.read") member now company [g] ↔ g.scope = .org := by
  rw [allowed_by_one _ _ _ _ _ rfl mine.1]
  have nobody : ((0 : Nat) == member) = false := by simp; omega
  have cell : (rowOf "audit.event.read").cell .auditor = ⟨.assigned, []⟩ := by decide +kernel
  simp only [Grant.opens, Grant.cell, own, role, cell, mine.2.1, mine.2.2, beq_self_eq_true, Bool.true_and,
    List.all_nil, Bool.and_true, show (Coverage.assigned != Coverage.denied) = true from rfl,
    show (Coverage.assigned != Coverage.own) = true from rfl, Bool.true_or]
  cases s : g.scope <;> simp [Grant.reaches, s, company, Record.own, Scope.structural, nobody]

/-! ### The complete export (B-BR-EMP-867) -/

/-- `CompleteExportPermission`: the second right of the complete export of the company. -/
def completeKey : String := "org.settings.manage"

/-- `ExportableSecond`: the closed list of second rights. The other two are of the monthly package of stored fiscal
documents (B-BR-FIS-254) and of the files of the accountant that show cash (B-BR-FIS-256). -/
def secondKeys : List String := [completeKey, "fiscal.document.export", "fin.payment.record"]

/-- `NewRegistry`, as far as the rights of a format go. No second right is the empty text. -/
def admitted (read second : String) : Bool := exportable read && (second == "" || secondKeys.contains second)

/-- `DataPermissions`: what a file asks for besides `rpt.export.run`. -/
def asks (read second : String) : List String :=
  if read = "" then [] else if second = "" then [read] else [read, second]

/-- What the request, the worker and each step of the delivery check. -/
def mayTake (read second : String) (member now : Nat) (grants : List Grant) : Bool :=
  ("rpt.export.run" :: asks read second).all fun p => holds (rowOf p) member now grants

/-- `Command.Complete`: the file whose request is told to every owner. -/
def isComplete (second : String) : Bool := second == completeKey

/-- A second right is asked besides the first one and never in its place, and only by a format that the server
admits: whoever takes the file holds it for the whole company, in a role of their own that is live now. -/
theorem a_second_right_is_held (read second : String) (member now : Nat) (grants : List Grant)
    (ok : admitted read second = true) (asked : second ≠ "") (someone : member ≠ 0)
    (h : mayTake read second member now grants = true) : second ∈ secondKeys ∧
    ∃ g ∈ grants, g.member = member ∧ g.live now = true ∧ g.scope = .org ∧ g.source = none ∧
      ((rowOf second).cell g.role).coverage = .assigned := by
  simp only [admitted, Bool.and_eq_true, Bool.or_eq_true, beq_iff_eq, asked, false_or,
    List.contains_iff_mem] at ok
  have named : read ≠ "" := by
    intro empty
    have : exportable "" = false := by decide +kernel
    simp [empty, this] at ok
  have last := List.all_eq_true.mp h second (by simp [asks, named, asked])
  obtain ⟨g, mem, who, live, scope, own, right⟩ := held_for_the_whole_company _ member now grants someone last
  exact ⟨ok.2, g, mem, who, live, scope, own, by simpa only [Grant.cell, own] using right⟩

/-- Whatever other roles a person adds up, the complete export goes only to an owner or an administrator of the
whole company, in a role of their own that is live now. -/
@[rule "B-BR-EMP-867"]
theorem a_complete_export_reaches_only_owners_and_administrators (read second : String) (member now : Nat)
    (grants : List Grant) (ok : admitted read second = true) (complete : isComplete second = true)
    (someone : member ≠ 0) (h : mayTake read second member now grants = true) :
    ∃ g ∈ grants, g.member = member ∧ g.live now = true ∧ g.scope = .org ∧ g.source = none ∧
      (g.role = .owner ∨ g.role = .admin) := by
  simp only [isComplete, beq_iff_eq] at complete
  obtain ⟨_, g, mem, who, live, scope, own, right⟩ :=
    a_second_right_is_held read second member now grants ok (by rw [complete]; decide) someone h
  refine ⟨g, mem, who, live, scope, own, ?_⟩
  have checked : Role.all.all (fun role => ((rowOf completeKey).cell role).coverage != .assigned ||
      role == .owner || role == .admin) = true := by decide +kernel
  have cell := List.all_eq_true.mp checked g.role g.role.mem_all
  rw [complete] at right
  simpa [right] using cell

/-- No other file with a second right reaches the field or the auditor either: besides owners and administrators, only
the finance role of the whole company takes one. -/
@[rule "B-BR-EMP-867"]
theorem a_file_with_a_second_right_stays_with_who_manages_or_pays (read second : String) (member now : Nat)
    (grants : List Grant) (ok : admitted read second = true) (asked : second ≠ "") (someone : member ≠ 0)
    (h : mayTake read second member now grants = true) :
    ∃ g ∈ grants, g.member = member ∧ g.live now = true ∧ g.scope = .org ∧ g.source = none ∧
      (g.role = .owner ∨ g.role = .admin ∨ g.role = .finance) := by
  obtain ⟨listed, g, mem, who, live, scope, own, right⟩ :=
    a_second_right_is_held read second member now grants ok asked someone h
  refine ⟨g, mem, who, live, scope, own, ?_⟩
  have checked : secondKeys.all (fun key => Role.all.all fun role =>
      ((rowOf key).cell role).coverage != .assigned || role == .owner || role == .admin || role == .finance)
      = true := by
    decide +kernel
  have cell := List.all_eq_true.mp (List.all_eq_true.mp checked second listed) g.role g.role.mem_all
  simp only [right, bne_self_eq_false, Bool.false_or, Bool.or_eq_true, beq_iff_eq] at cell
  rcases cell with (x | x) | x <;> simp [x]

/-- And each of them takes it, whatever else they hold. -/
@[rule "B-BR-EMP-867"]
theorem an_owner_or_an_administrator_takes_the_complete_export (member now : Nat) (grants : List Grant) (g : Grant)
    (mem : g ∈ grants) (mine : g.member = member ∧ g.live now = true) (whole : g.scope = .org) (own : g.source = none)
    (role : g.role = .owner ∨ g.role = .admin) :
    mayTake "audit.event.read" "org.settings.manage" member now grants = true := by
  have checked : ["rpt.export.run", "audit.event.read", "org.settings.manage"].all (fun p =>
      (rowOf p).cell .owner == ⟨.assigned, []⟩ && (rowOf p).cell .admin == ⟨.assigned, []⟩) = true := by
    decide +kernel
  have keys : "rpt.export.run" :: asks "audit.event.read" "org.settings.manage" =
      ["rpt.export.run", "audit.event.read", "org.settings.manage"] := by decide +kernel
  rw [mayTake, keys]
  refine List.all_eq_true.mpr fun p known => ?_
  have cells := List.all_eq_true.mp checked p known
  simp only [Bool.and_eq_true, beq_iff_eq] at cells
  have cell : g.cell (rowOf p) = ⟨.assigned, []⟩ := by
    rcases role with r | r <;> simp only [Grant.cell, own, r, cells]
  refine List.any_eq_true.mpr ⟨g, List.mem_filter.mpr ⟨mem, by simp [own]⟩, ?_⟩
  simp [Grant.opens, mine, cell, Grant.reaches, whole, company, Scope.structural]

/-! ### Who acted (B-BR-EMP-868) -/

inductive Origin | person | automatic | platform
  deriving DecidableEq, Repr

def Origin.code : Origin → String | person => "PERSON" | automatic => "AUTOMATIC" | platform => "PLATFORM"

/-- What a job, a check of a file or a passed instant writes. -/
def automaticActions : List String := [
  "data.watch.observe", "document.upload.failed", "document.upload.quarantined", "document.upload.stored",
  "find.escalation.notified", "find.run.scheduled", "fleet.reservation.expired", "fleet.reservation.missed",
  "idn.invitation.locked",
  "fleet.tenure.end_notified",
  "rpt.export.scheduled", "rpt.schedule.delivered", "rpt.schedule.paused", "rpt.schedule.skipped"]

/-- What a command of the Abastevo team writes. -/
def platformActions : List String := [
  "billing.trial.started", "capability.disabled", "capability.enabled", "data.watch.replayed",
  "org.lifecycle.closure_replayed", "org.organization.reactivated", "org.organization.suspended",
  "subs.adjustment.posted", "subs.billing.charge.bound", "subs.billing.suspended",
  "subs.station.admitted", "support.import.requested", "support.import.view"]

/-- The only action that a person and a job both write, and the reason of the job. -/
def sharedAction : String := "data.watch.disable"
def retired : String := "watch.retired"

/-- `OriginOf`. -/
def originOf (action reason : String) : Origin :=
  if action ∈ automaticActions then .automatic
  else if action ∈ platformActions then .platform
  else if action = sharedAction ∧ reason = retired then .automatic
  else .person

/-- The reason decides only for a Data watch that ended: for every other action the kind of author is in the action. -/
@[rule "B-BR-EMP-868"]
theorem only_the_end_of_a_watch_needs_its_reason (action reason other : String)
    (differ : originOf action reason ≠ originOf action other) :
    action = sharedAction ∧ (reason = retired ↔ other ≠ retired) := by
  unfold originOf at differ
  by_cases a : action ∈ automaticActions
  · simp [a] at differ
  by_cases p : action ∈ platformActions
  · simp [a, p] at differ
  simp only [a, p, ite_false] at differ
  by_cases s : action = sharedAction
  · refine ⟨s, ?_⟩
    by_cases r : reason = retired <;> by_cases o : other = retired <;> simp_all
  · simp [s] at differ

/-- An entry reads as a person's exactly when its action is outside the closed list, and no action of the list is
both of a job and of the platform. -/
@[rule "B-BR-EMP-868"]
theorem outside_the_closed_list_a_person_acted (action reason : String) :
    (originOf action reason = .person ↔
      action ∉ automaticActions ++ platformActions ∧ ¬(action = sharedAction ∧ reason = retired)) ∧
    (originOf action reason = .platform ↔ action ∈ platformActions) := by
  have apart : ∀ x ∈ platformActions, x ∉ automaticActions := by decide +kernel
  unfold originOf
  by_cases a : action ∈ automaticActions
  · have p : action ∉ platformActions := fun p => apart _ p a
    simp [a, p]
  by_cases p : action ∈ platformActions
  · simp [a, p]
  by_cases s : action = sharedAction ∧ reason = retired
  · rw [ite_eq_right a, ite_eq_right p, ite_eq_left s]
    simpa [s] using s.1 ▸ p
  · simp [a, p, s]

/-! ### Cases -/

/-- Sets of roles: each alone, every pair of the roles that manage no company, all of them, and the edges. -/
def people : List (List Grant) :=
  let staff : List Role := [.fleetManager, .supervisor, .finance, .approver, .driver, .operationsStaff, .auditor,
    .dataManager]
  let parts : List Scope := [.self, .unit, .costCentre, .team, .asset]
  (staff.map fun a => [grant a]) ++ [[grant .owner], [grant .admin]] ++
    (staff.flatMap fun a => (staff.filter fun b => decide (a.code < b.code)).map fun b => [grant a, grant b]) ++
    [staff.map (grant ·)] ++ (parts.flatMap fun s => [[grant .auditor s], [grant .admin s],
      [grant .auditor, grant .finance, grant .admin s]]) ++
    [[grant .auditor, grant .finance, { grant .admin with ended := some 200 }],
     [grant .auditor, grant .finance, { grant .admin with ended := some 201 }],
     [{ grant .owner with since := 201 }], [{ grant .owner with since := 200 }],
     [{ grant .owner with member := 2 }, grant .auditor],
     [grant .auditor, { grant .finance with source := some ⟨.finance, .org, 0⟩, until_ := some 300 }]]

/-- The rights that the cases ask about: those of the complete export, the answer to a transfer and other reads. -/
def askedFor : List String := ["rpt.export.run", "audit.event.read", "org.settings.manage", "org.ownership.respond",
  "org.settings.read", "exp.expense.read", "idn.employee.read", "find.finding.read"]

def rightCases : Array Json := (people.map fun grants =>
  vector (Json.mkObj [("grants", Json.arr (grants.map (·.json)).toArray), ("now", 200), ("asked", toJson askedFor)])
    (Json.mkObj [("held", toJson (askedFor.filter fun p => holds (rowOf p) 1 200 grants)),
      ("complete", mayTake "audit.event.read" "org.settings.manage" 1 200 grants)])).toArray

def formatCases : Array Json :=
  let one (read second : String) := vector (Json.mkObj [("read", read), ("second", second)])
    (Json.mkObj [("admitted", admitted read second), ("asks", toJson (asks read second)),
      ("complete", admitted read second && isComplete second)])
  ((table.map fun row => one "audit.event.read" row.permission) ++
    (["", "org.settings.manage", "fiscal.document.export", "fin.payment.record", "org.settings.read",
        "invented.record.manage"].flatMap fun second =>
      ["", "audit.event.read", "exp.expense.read", "org.settings.manage", "rpt.export.run", "gps.track.read",
        "invented.record.read"].map fun read => one read second)).toArray

def originCases : Array Json :=
  let actions := automaticActions ++ platformActions ++ [sharedAction, "data.watch.create", "document.upload.created",
    "document.upload.received", "find.finding.decided", "fleet.reservation.requested", "fleet.reservation.cancelled",
    "rpt.export.requested", "rpt.schedule.saved", "org.lifecycle.closure_requested", "subs.plan.vehicles_selected",
    "support.import.approved", "support.import.denied", "support.import.ended", "unknown.action", "",
    "data.watch.disabled", "Data.watch.observe"]
  (actions.flatMap fun (action : String) => ["", retired, "watch.retire", "cause_fixed"].map fun (reason : String) =>
    vector (Json.mkObj [("action", action), ("reason", reason)]) (originOf action reason).code).toArray

def vectors : List Vectors := [
  ⟨"emp8/company-rights", ["B-BR-EMP-865", "B-BR-EMP-867"], rightCases⟩,
  ⟨"emp8/export-second", ["B-BR-EMP-867"], formatCases⟩,
  ⟨"emp8/entry-origin", ["B-BR-EMP-868"], originCases⟩]

end Abastevo.Emp8Trail
