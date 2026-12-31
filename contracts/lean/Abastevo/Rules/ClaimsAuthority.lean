import Abastevo.Rules.AccessCatalog
import Abastevo.Rules.BackofficeReview

/-! Who represents a station (`docs/enterprise/modules/station-claims.md` §4). The first part is new; the others say
what these rules ask of the models that the decision, the representation and the permission catalogue already have. -/

namespace Abastevo.ClaimsAuthority

open Lean
open BackofficeReview (Facts Decision Grant Change check grantAfter nextGrant offered)

/-! ### Powers over one establishment

No code of the product calls `authority.Verify` yet: a reviewer states what was checked. So no rule rests on this part;
its cases only keep the function as it is until it has a caller. -/

/-- What a company record says about one person. A document is a number and 0 is a blank one; times are seconds. -/
structure Holder where
  document : Nat := 1
  name : String := "A"
  role : String := "administrator"
  powers : List String := ["manage"]
  branches : List Nat := [1]
  until_ : Option Nat := none
  joint : Bool := false
  deriving DecidableEq

structure Query where
  document : Nat := 1
  name : String := "A"
  branch : Nat := 1
  role : String := "administrator"
  /-- The establishments that are known to be of the company. -/
  company : List Nat := [1]
  people : List Holder := [{}]
  now : Nat := 100

inductive Answer | sufficient | insufficient | denied
  deriving DecidableEq, Repr

def Answer.code : Answer → String
  | sufficient => "sufficient" | insufficient => "insufficient" | denied => "denied"

/-- `authority.Verify`, in the order of the code. -/
def verify (q : Query) : Answer :=
  if q.document = 0 then .denied
  else if q.branch ∉ q.company then .insufficient
  else match q.people.find? (·.document == q.document) with
    | none => .denied
    | some p =>
      if p.role ≠ "administrator" ∧ p.role ≠ "manager" then .denied
      else if "manage" ∉ p.powers then .denied
      else if q.branch ∉ p.branches then .denied
      else if p.until_.any (· < q.now) then .denied
      else if p.joint = true then .insufficient
      else if q.role = "administrator" ∧ p.role ≠ "administrator" then .denied
      else .sufficient

/-- Powers are established only by the record of this person, with management powers, alone, in force now, that names
this very establishment: knowing the number of the company, a certificate of it, a name that is the same, or a share in
it are all less than that. -/
theorem sufficient_powers_are_those_of_the_person_over_this_establishment (q : Query) (h : verify q = .sufficient) :
    ∃ p ∈ q.people, p.document = q.document ∧ q.document ≠ 0 ∧ (p.role = "administrator" ∨ p.role = "manager") ∧
      "manage" ∈ p.powers ∧ q.branch ∈ p.branches ∧ (∀ last, p.until_ = some last → q.now ≤ last) ∧
      p.joint = false ∧ (q.role = "administrator" → p.role = "administrator") := by
  unfold verify at h
  split at h; · cases h
  rename_i known
  split at h; · cases h
  split at h; · cases h
  rename_i p found
  have same := List.find?_some found
  repeat (split at h; · cases h)
  rename_i role powers branch mandate joint claimed
  refine ⟨p, List.mem_of_find?_eq_some found, by simpa using same, known, ?_, by simpa using powers,
    by simpa using branch, fun last is => ?_, by simpa using joint, fun a => ?_⟩
  · by_cases a : p.role = "administrator"
    · exact .inl a
    · exact .inr (Decidable.byContradiction fun b => role ⟨a, b⟩)
  · simp [is] at mandate; exact mandate
  · exact Decidable.byContradiction fun b => claimed ⟨a, b⟩

/-- Powers over one establishment never pass to another one of the same company: with any set of establishments that the
company has, the answer for one that the person's record does not name is never enough. -/
theorem powers_never_pass_to_another_establishment (q : Query) (other : Nat) (company : List Nat)
    (unnamed : ∀ p ∈ q.people, p.document = q.document → other ∉ p.branches) :
    verify { q with branch := other, company } ≠ .sufficient := by
  intro h
  obtain ⟨p, inside, same, _, _, _, covers, _⟩ :=
    sufficient_powers_are_those_of_the_person_over_this_establishment _ h
  exact unnamed p inside same covers

/-! ### The decision -/

/-- The right company is never enough: whatever the public registry says and however many documents there are, an
approval also had the identity and the powers of the person established by the reviewer. -/
@[rule "BR-CLAIM-004" "BR-CLAIM-011"]
theorem the_right_company_is_never_enough (f : Facts) (h : f.identity = false ∨ f.authority = false) :
    check .approve f ≠ .accepted := by
  intro ok
  obtain ⟨_, _, ⟨identity, authority, _⟩, _⟩ := BackofficeReview.an_approval_had_everything f ok
  rcases h with h | h
  · rw [identity] at h; cases h
  · rw [authority] at h; cases h

/-- The person who asked neither decides nor is offered a decision, whatever changes in the request. -/
@[rule "BR-CLAIM-014"]
theorem who_asked_never_decides (f : Facts) (own : f.own = true) (decides : Bool) :
    (∀ d, check d f ≠ .accepted) ∧ offered decides f = [] :=
  ⟨fun d => BackofficeReview.nobody_decides_the_own_request d f own,
    BackofficeReview.the_own_request_has_no_button decides f own⟩

/-! ### An ended representation -/

/-- A representation that was revoked or that expired never works again, whatever is asked for later. -/
@[rule "BR-CLAIM-024"]
theorem an_ended_representation_never_returns (g : Grant) (ended : g = .revoked ∨ g = .expired)
    (changes : List Change) : grantAfter g changes = g := by
  unfold grantAfter
  induction changes with
  | nil => rfl
  | cons c rest ih => rcases ended with rfl | rfl <;> cases c <;> exact ih

/-! ### Station permissions -/

/-- The rights over a station itself, and the confirmation of what a driver redeems there. An agreement has two sides,
and the company holds its own one. -/
def stationRight (permission : String) : Bool :=
  permission.startsWith "stn." || permission == "agree.redemption.confirm"

/-- No role of the company, the owner and the administrator included, has a permission over a station: only the three
station roles have one. -/
@[rule "BR-CLAIM-028"]
theorem no_company_role_has_a_station_permission (row : AccessCatalog.Row) (known : row ∈ AccessCatalog.table)
    (station : stationRight row.permission = true) (role : AccessCatalog.Role) (company : role.station = false) :
    (row.cell role).coverage = .denied := by
  have checked : (AccessCatalog.table.all fun row => !stationRight row.permission ||
      AccessCatalog.Role.all.all fun role => role.station || (row.cell role).coverage == .denied) = true := by
    decide +kernel
  have here := List.all_eq_true.mp checked row known
  simp only [station, Bool.not_true, Bool.false_or] at here
  have cell := List.all_eq_true.mp here role role.mem_all
  simpa [company] using cell

/-- The six permissions over a station are in the catalogue, so the rule above is about something. -/
theorem the_station_permissions :
    (AccessCatalog.table.filter fun row => stationRight row.permission).map (·.permission) =
      ["agree.redemption.confirm", "stn.metrics.read", "stn.price.publish", "stn.profile.edit",
        "stn.reply.official", "stn.team.manage"] := by
  decide +kernel

/-! ### Cases for the code -/

def Holder.json (p : Holder) : Json := Json.mkObj [("document", p.document), ("name", p.name), ("role", p.role),
  ("powers", toJson p.powers), ("branches", toJson p.branches), ("until", toJson p.until_), ("joint", p.joint)]

def Query.vector (q : Query) : Json := Abastevo.vector
  (Json.mkObj [("document", q.document), ("name", q.name), ("branch", q.branch), ("role", q.role),
    ("company", toJson q.company), ("people", Json.arr (q.people.map (·.json)).toArray), ("now", q.now)])
  (verify q).code

def cases : Array Json :=
  let roles := ["administrator", "manager", "shareholder", "custodian", ""]
  let one (p : Holder) : Query := { people := [p] }
  let list : List Query :=
    [({} : Query), { document := 0 }, { document := 0, people := [{ document := 0 }] }, { people := [] },
      { document := 2 }, { document := 2, name := "B" }, { name := "B" }, { company := [] },
      { company := [2, 3] }, { company := [2, 1] }] ++
    -- The role asked for against the one on record.
    (roles.flatMap fun asked => roles.map fun role => { role := asked, people := [{ role }] }) ++
    ([[], ["sign"], ["sign", "manage"], ["Manage"], ["manage "]].map fun powers => one { powers }) ++
    -- Establishments of the same company that the record names, or not.
    ([1, 2, 3].flatMap fun branch => [[], [1], [2], [1, 2]].map fun branches =>
      { branch, company := [1, 2], people := [{ branches }] }) ++
    ([some 0, some 99, some 100, some 101, none].map fun until_ => one { until_ }) ++
    ([true, false].flatMap fun joint => [some 99, some 100].flatMap fun until_ => roles.map fun role =>
      one { joint, until_, role }) ++
    -- Only the record of this document speaks, and the first of two.
    [{ people := [{ document := 2 }, {}] }, { people := [{ document := 2, role := "custodian" }, {}] },
      { people := [{ role := "custodian" }, {}] }, { people := [{}, { role := "custodian" }] },
      { people := [{ document := 2 }, { document := 3 }] }, { people := [{ branches := [2] }, {}] }]
  (list.map Query.vector).toArray

def vectors : List Vectors := [⟨"claims/corporate-authority", [], cases⟩]

end Abastevo.ClaimsAuthority
