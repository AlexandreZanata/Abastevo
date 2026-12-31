import Abastevo.Rules.Access
import Abastevo.Rules.Emp0Membership
import Abastevo.Rules.Emp3Late

/-! Rules of trips and tracking that rest on models that were written for other rules (`docs/enterprise/contract.md`,
B-BR-EMP-404, 406, 435, 467, 469 and 495). The cases of those models are replayed where they were made. -/

namespace Abastevo.Emp4Reuse

open AccessCatalog Access

/-! ### Open trips when an access ends (B-BR-EMP-404 and 406) -/

/-- An open trip is one of the items that a manager reads before an access ends: while it is there, the access does not
end without its own flag; and a trip that started, ended or closed after the reading makes the reading old. -/
@[rule "B-BR-EMP-404"]
theorem an_open_trip_stops_the_end_until_it_is_flagged (e : Emp0Membership.Exit) (trip revision : Nat) :
    ((trip, revision) ∈ e.now.items → trip ∉ e.flags → ∀ why, Emp0Membership.exit_ e ≠ .ok why) ∧
      (e.seen.items ≠ e.now.items → ∀ why, Emp0Membership.exit_ e ≠ .ok why) := by
  constructor
  · intro there missing why h
    have flags := (Emp0Membership.an_access_ends_only_with_every_item_confirmed e why h).2.1
    exact missing (flags ▸ List.mem_map_of_mem (f := Prod.fst) there)
  · intro changed why h
    exact changed (congrArg _ (Emp0Membership.an_access_ends_only_with_every_item_confirmed e why h).1)

/-- The finish of somebody whose access ended is never applied: it waits for a person when it is from before the end and
arrives inside the window, and is refused for good in every other case, with the reason. -/
@[rule "B-BR-EMP-406"]
theorem a_late_finish_waits_or_is_refused (e : Emp3Late.Evidence) (declared received : Nat) (claimed : Option Nat)
    (fits : e.fits received) (member : e.end_ = .membership) :
    ∃ d, Emp3Late.late e (some declared) claimed received = some d ∧
      Emp3Late.answer e d = if e.endedAt + e.days.toNat * 86400 < received then ("REJECTED", "INTAKE_WINDOW_CLOSED")
        else if (∃ c, claimed = some c ∧ c < e.endedAt) ∨ declared < e.endedAt then
          ("ACCEPTED_FOR_REVIEW", "ACCESS_ENDED_BEFORE_RECEIPT")
        else ("REJECTED", "MEMBERSHIP_ENDED") := by
  obtain ⟨d, is, closed, holds⟩ :=
    Emp3Late.late_work_waits_only_inside_the_window_and_from_before_the_end e declared received claimed fits
  refine ⟨d, is, ?_⟩
  by_cases past : e.endedAt + e.days.toNat * 86400 < received
  · rw [ite_eq_left past, closed.mpr past]; rfl
  · rw [ite_eq_right past]
    have open_ : d ≠ .closed := fun x => past (closed.mp x)
    split
    · rename_i before
      have := holds.mpr ⟨by omega, before⟩
      cases d <;> simp_all [Emp3Late.Late.holds, Emp3Late.answer]
    · rename_i before
      have : ¬d.holds = true := fun x => before (holds.mp x).2
      cases d <;> simp_all [Emp3Late.Late.holds, Emp3Late.answer]

/-! ### Who reads a track and who changes the policy (B-BR-EMP-435, 467, 469 and 495) -/

/-- What a live assignment holds, the matrix gives to its role. -/
theorem role_of_an_allowed_act (row : Row) (roles : List Role) (member now : Nat) (r : Record) (grants : List Grant)
    (only : ∀ role ∈ Role.all, (row.cell role).coverage ≠ .denied → role ∈ roles)
    (h : allows row member now r grants) :
    ∃ g ∈ grants, g.company = r.company ∧ g.member = member ∧ g.live now = true ∧ g.reaches member r = true ∧
      g.role ∈ roles ∧ (row.delegable = false → g.source = none) ∧ g.opens row member now r = true := by
  obtain ⟨company, here, g, mem, opens⟩ := (allows_iff ..).mp h
  have parts := opens
  simp only [Grant.opens, Bool.and_eq_true, beq_iff_eq, bne_iff_ne] at parts
  have given : (row.cell g.role).coverage ≠ .denied := by
    intro none_
    apply parts.1.1.1.2
    unfold Grant.cell
    split
    · simp [delegatedCell, none_]
    · exact none_
  refine ⟨g, mem, by rw [here g mem, company], parts.1.1.1.1.1, parts.1.1.1.1.2, parts.1.1.2,
    only g.role g.role.mem_all given, fun closed => ?_, opens⟩
  cases from_ : g.source with
  | none => rfl
  | some s =>
    have : (g.cell row).coverage = .denied := by simp [Grant.cell, from_, delegatedCell, closed]
    exact absurd this parts.1.1.1.2

/-- A recorded track opens only through a live assignment of this person, in the company of the trip, that reaches the
trip and holds the right of the tracks: that of an owner, an administrator, a fleet manager or a supervisor, or that of
the driver for a trip that he drives and that is his own. No auditor, finance or station role reads one, whatever else
it may read of the trip. -/
@[rule "B-BR-EMP-435"]
theorem a_track_opens_only_with_its_own_right (row : Row) (known : row ∈ table)
    (track : row.permission = "gps.track.read") (member now : Nat) (r : Record) (grants : List Grant)
    (h : allows row member now r grants) :
    ∃ g ∈ grants, g.company = r.company ∧ g.member = member ∧ g.live now = true ∧ g.reaches member r = true ∧
      g.role ∈ [Role.owner, .admin, .fleetManager, .supervisor, .driver] ∧
      (g.role = .driver → r.driver = member ∧ (r.author = member ∨ r.assignee = member)) := by
  have rows : ∀ row ∈ table, row.permission = "gps.track.read" →
      (∀ role ∈ Role.all, (row.cell role).coverage ≠ .denied →
        role ∈ [Role.owner, .admin, .fleetManager, .supervisor, .driver]) ∧
        row.cell .driver = ⟨.own, [.ownTrip]⟩ := by decide +kernel
  obtain ⟨only, own⟩ := rows row known track
  obtain ⟨g, mem, company, mine, live, reach, role, _, opens⟩ := role_of_an_allowed_act row _ member now r grants only h
  refine ⟨g, mem, company, mine, live, reach, role, fun driver => ?_⟩
  unfold Grant.opens at opens
  have cell : g.cell row = ⟨.own, [.ownTrip]⟩ ∨ (g.cell row).coverage = .denied := by
    unfold Grant.cell
    rw [driver]
    split
    · right; simp [delegatedCell, delegableRoles]
    · left; exact own
  rcases cell with e | e
  · simp only [e, Bool.and_eq_true, List.all_cons, List.all_nil, Need.met, Record.own, bne_self_eq_false,
      Bool.false_or, Bool.or_eq_true, beq_iff_eq, Bool.and_true] at opens
    exact ⟨opens.2, opens.1.2⟩
  · simp [e] at opens

/-- Only an owner or an administrator changes the settings, the tracking policy among them, by an assignment of their
own that is live and reaches the company; the right does not pass by delegation. -/
@[rule "B-BR-EMP-467"]
theorem only_an_owner_or_an_administrator_changes_the_policy (row : Row) (known : row ∈ table)
    (manage : row.permission = "org.settings.manage") (member now : Nat) (r : Record) (grants : List Grant)
    (h : allows row member now r grants) :
    ∃ g ∈ grants, g.company = r.company ∧ g.member = member ∧ g.live now = true ∧ g.reaches member r = true ∧
      g.source = none ∧ (g.role = .owner ∨ g.role = .admin) := by
  have rows : ∀ row ∈ table, row.permission = "org.settings.manage" → row.delegable = false ∧
      ∀ role ∈ Role.all, (row.cell role).coverage ≠ .denied → role ∈ [Role.owner, .admin] := by decide +kernel
  obtain ⟨closed, only⟩ := rows row known manage
  obtain ⟨g, mem, company, mine, live, reach, role, direct, _⟩ :=
    role_of_an_allowed_act row _ member now r grants only h
  exact ⟨g, mem, company, mine, live, reach, direct closed, by simpa using role⟩

/-- The policy is read by an owner, an administrator, a fleet manager, a supervisor, finance or an approver, and by no
driver, auditor or station role. -/
@[rule "B-BR-EMP-469"]
theorem the_policy_is_read_by_six_roles (row : Row) (known : row ∈ table) (read : row.permission = "org.settings.read")
    (member now : Nat) (r : Record) (grants : List Grant) (h : allows row member now r grants) :
    ∃ g ∈ grants, g.company = r.company ∧ g.member = member ∧ g.live now = true ∧ g.reaches member r = true ∧
      g.role ∈ [Role.owner, .admin, .fleetManager, .supervisor, .finance, .approver] := by
  have rows : ∀ row ∈ table, row.permission = "org.settings.read" →
      ∀ role ∈ Role.all, (row.cell role).coverage ≠ .denied →
        role ∈ [Role.owner, .admin, .fleetManager, .supervisor, .finance, .approver] := by decide +kernel
  obtain ⟨g, mem, company, mine, live, reach, role, _⟩ :=
    role_of_an_allowed_act row _ member now r grants (rows row known read) h
  exact ⟨g, mem, company, mine, live, reach, role⟩

/-- The policy in force is shown, for their own record only, to who may start a trip: an owner, an administrator, a
fleet manager, a supervisor or a driver, by an assignment of their own; to no auditor, finance or approver. -/
@[rule "B-BR-EMP-495"]
theorem the_policy_in_force_is_shown_to_who_may_start_a_trip (row : Row) (known : row ∈ table)
    (start : row.permission = "trip.trip.start") (member now : Nat) (r : Record) (grants : List Grant)
    (h : allows row member now r grants) :
    (r.author = member ∨ r.assignee = member) ∧
      ∃ g ∈ grants, g.company = r.company ∧ g.member = member ∧ g.live now = true ∧ g.source = none ∧
        g.role ∈ [Role.owner, .admin, .fleetManager, .supervisor, .driver] := by
  have rows : ∀ row ∈ table, row.permission = "trip.trip.start" → row.delegable = false ∧
      ∀ role ∈ Role.all, (row.cell role).coverage ≠ .assigned ∧ ((row.cell role).coverage ≠ .denied →
        role ∈ [Role.owner, .admin, .fleetManager, .supervisor, .driver]) := by decide +kernel
  obtain ⟨closed, cells⟩ := rows row known start
  obtain ⟨g, mem, company, mine, live, _, role, direct, opens⟩ :=
    role_of_an_allowed_act row _ member now r grants (fun role m => (cells role m).2) h
  refine ⟨?_, g, mem, company, mine, live, direct closed, role⟩
  have own := (cells g.role g.role.mem_all).1
  simp only [Grant.opens, Grant.cell, direct closed, Bool.and_eq_true, Bool.or_eq_true, bne_iff_ne] at opens
  cases c : (row.cell g.role).coverage with
  | denied => exact absurd c opens.1.1.1.2
  | assigned => exact absurd c own
  | own => simpa [c, Record.own] using opens.1.2

def vectors : List Vectors := []

end Abastevo.Emp4Reuse
