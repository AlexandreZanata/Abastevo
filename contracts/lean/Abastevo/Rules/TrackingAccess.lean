import Abastevo.Rules.Emp4Reuse

/-! Who opens the position and the track of a trip (`docs/enterprise/modules/gps-navigation.md`, BR-GPS-033). The matrix
of rights and its scopes are the models of `AccessCatalog` and `Access`; their cases are replayed where they were
made. -/

namespace Abastevo.TrackingAccess

open AccessCatalog Access

def rights : List String := ["gps.location.read_live", "gps.track.read"]

/-- A live position and a recorded track open only through a live assignment of this person, in the company of the trip,
that reaches the trip and whose role holds that very right. A driver opens only a trip that he drives and that is his
own. -/
@[rule "BR-GPS-033"]
theorem a_place_opens_only_with_its_own_right (permission : String) (h : permission ∈ rights) (member now : Nat)
    (r : Record) (grants : List Grant) (ok : allows (rowOf permission) member now r grants) :
    ∃ g ∈ grants, g.company = r.company ∧ g.member = member ∧ g.live now = true ∧ g.reaches member r = true ∧
      g.role ∈ [Role.owner, .admin, .fleetManager, .supervisor, .driver] ∧
      (g.role = .driver → r.driver = member ∧ (r.author = member ∨ r.assignee = member)) := by
  have rows : ∀ permission ∈ rights,
      (∀ role ∈ Role.all, ((rowOf permission).cell role).coverage ≠ .denied →
        role ∈ [Role.owner, .admin, .fleetManager, .supervisor, .driver]) ∧
        (rowOf permission).cell .driver = ⟨.own, [.ownTrip]⟩ := by decide +kernel
  obtain ⟨only, own⟩ := rows permission h
  obtain ⟨g, mem, company, mine, live, reach, role, _, opens⟩ :=
    Emp4Reuse.role_of_an_allowed_act (rowOf permission) _ member now r grants only ok
  refine ⟨g, mem, company, mine, live, reach, role, fun driver => ?_⟩
  unfold Grant.opens at opens
  have cell : g.cell (rowOf permission) = ⟨.own, [.ownTrip]⟩ ∨ (g.cell (rowOf permission)).coverage = .denied := by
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

/-- To read a trip opens neither its position nor its track: finance and the approver read the trips that their
assignment reaches, and whatever assignments of these two roles a person has, no place opens. -/
@[rule "BR-GPS-033"]
theorem to_read_a_trip_opens_no_place (permission : String) (h : permission ∈ rights) (member now : Nat) (r : Record)
    (grants : List Grant) (readers : ∀ g ∈ grants, g.role = .finance ∨ g.role = .approver) :
    (rowOf "trip.trip.read").cell .finance = ⟨.assigned, []⟩ ∧
      (rowOf "trip.trip.read").cell .approver = ⟨.assigned, []⟩ ∧ ¬ allows (rowOf permission) member now r grants := by
  refine ⟨by decide +kernel, by decide +kernel, fun ok => ?_⟩
  obtain ⟨g, mem, _, _, _, _, role, _⟩ := a_place_opens_only_with_its_own_right permission h member now r grants ok
  rcases readers g mem with e | e <;> simp [e] at role

def vectors : List Vectors := []

end Abastevo.TrackingAccess
