import Abastevo.Rules.AccessCatalog

/-! Access: who may touch one record of a company (`docs/enterprise/permissions.md`, 2 and 7). -/

namespace Abastevo.Access

open Lean AccessCatalog

/-! ### Role assignments and the records that they open -/

inductive Scope | org | self | unit | costCentre | team | asset
  deriving DecidableEq, Repr

namespace Scope
def all : List Scope := [.org, .self, .unit, .costCentre, .team, .asset]
def code : Scope → String
  | org => "ORG" | self => "SELF" | unit => "UNIT" | costCentre => "COST_CENTRE" | team => "TEAM" | asset => "ASSET"
/-- One unit, cost centre, team or asset of the company. -/
def structural : Scope → Bool
  | org | self => false
  | _ => true
end Scope

/-- The assignment that a delegated one comes from. -/
structure Source where
  role : Role
  scope : Scope
  target : Nat
  deriving DecidableEq, Repr

/-- A role assignment. Times are seconds; no `until` and no `ended` is an open end. -/
structure Grant where
  /-- The company that the assignment is of. The company of the request is 1. -/
  company : Nat := 1
  member : Nat
  role : Role
  scope : Scope := .org
  target : Nat := 0
  since : Nat := 100
  until_ : Option Nat := none
  ended : Option Nat := none
  source : Option Source := none
  deriving Repr

/-- What the server read about the record. Zero is "none". -/
structure Record where
  company : Nat := 1
  author : Nat := 0
  assignee : Nat := 0
  driver : Nat := 0
  fleetSide : Option Bool := none
  stationLive : Bool := false
  givenRole : Option Role := none
  unit : Nat := 0
  costCentre : Nat := 0
  asset : Nat := 0
  teams : List Nat := []
  /-- One list of the company; its owner filters every row. -/
  list : Bool := false
  deriving Repr

def before (now : Nat) : Option Nat → Bool
  | none => true
  | some end_ => decide (now < end_)

/-- `Assignment.ValidAt`. -/
def Grant.live (g : Grant) (now : Nat) : Bool :=
  decide (g.since ≤ now) && before now g.until_ && before now g.ended

def delegableRoles : List Role := [.fleetManager, .supervisor, .finance, .approver]

/-- `delegatedRule`: a delegation passes only what the source also has, with no restriction lost. -/
def delegatedCell (row : Row) (role from_ : Role) : Cell :=
  let given := row.cell role
  let held := row.cell from_
  if row.delegable && delegableRoles.contains role && given.coverage == .assigned && held.coverage == .assigned
      && held.needs.all given.needs.contains then given
  else ⟨.denied, []⟩

/-- `Assignment.Rule`. -/
def Grant.cell (g : Grant) (row : Row) : Cell :=
  match g.source with
  | some s => delegatedCell row g.role s.role
  | none => row.cell g.role

def Record.own (r : Record) (member : Nat) : Bool := r.author == member || r.assignee == member

/-- `scopeCovers` (BR-AUTH-004). -/
def Grant.reaches (g : Grant) (member : Nat) (r : Record) : Bool :=
  if r.list && g.scope.structural then true
  else match g.scope with
    | .org => true
    | .self => r.own member
    | .unit => r.unit != 0 && r.unit == g.target
    | .costCentre => r.costCentre != 0 && r.costCentre == g.target
    | .asset => r.asset != 0 && r.asset == g.target
    | .team => r.teams.contains g.target

/-- `restrictionsCover`. -/
def Need.met (r : Record) (member : Nat) : Need → Bool
  | .notOwnerRole => r.givenRole.isSome && r.givenRole != some .owner
  | .ownTrip => r.driver == member
  | .liveStation => r.stationLive
  | .fleetSide => r.fleetSide == some true
  | .stationSide => r.fleetSide == some false

/-- One assignment opens the record for this right, now. -/
def Grant.opens (g : Grant) (row : Row) (member now : Nat) (r : Record) : Bool :=
  let cell := g.cell row
  g.member == member && g.live now && cell.coverage != .denied && g.reaches member r
    && (cell.coverage != .own || r.own member) && cell.needs.all (Need.met r member)

inductive Answer | notFound | broken | denied | roles (l : List Role)
  deriving DecidableEq, Repr

/-- `CoveringRules`. An assignment of another company among the facts stops the decision. -/
def answer (row : Row) (member now : Nat) (r : Record) (grants : List Grant) : Answer :=
  if r.company ≠ 1 then .notFound
  else if grants.any (·.company != 1) then .broken
  else match grants.filter (·.opens row member now r) with
    | [] => .denied
    | open_ => .roles (open_.map (·.role))

/-- The person may do it. -/
def allows (row : Row) (member now : Nat) (r : Record) (grants : List Grant) : Prop :=
  ∃ l, answer row member now r grants = .roles l

theorem allows_iff (row : Row) (member now : Nat) (r : Record) (grants : List Grant) :
    allows row member now r grants ↔ r.company = 1 ∧ (∀ g ∈ grants, g.company = 1)
      ∧ ∃ g ∈ grants, g.opens row member now r = true := by
  unfold allows answer
  by_cases h : r.company = 1
  · by_cases here : ∀ g ∈ grants, g.company = 1
    case neg =>
      have foreign : grants.any (·.company != 1) = true := by
        simpa using here
      simp [h, here, foreign]
    have foreign : grants.any (·.company != 1) = false := by
      simpa using here
    simp only [h, foreign, ne_eq, not_true_eq_false, ↓reduceIte, true_and, Bool.false_eq_true]
    cases e : grants.filter (·.opens row member now r) with
    | nil =>
      simp only [reduceCtorEq, exists_false, false_iff, not_exists, not_and, Bool.not_eq_true]
      intro _ g mem
      have := List.filter_eq_nil_iff.mp e g mem
      simpa using this
    | cons g rest =>
      have mem : g ∈ grants.filter (·.opens row member now r) := by rw [e]; exact List.mem_cons_self
      have := List.mem_filter.mp mem
      simp only [Answer.roles.injEq, exists_eq', true_iff]
      exact ⟨here, g, this.1, this.2⟩
  · simp [h]

/-- Access has one origin: a live assignment of that person in the company of the record. -/
@[rule "BR-TEN-002"]
theorem access_only_comes_from_a_membership_in_the_company_of_the_record (row : Row) (member now : Nat) (r : Record)
    (grants : List Grant) (h : allows row member now r grants) :
    ∃ g ∈ grants, g.company = r.company ∧ g.member = member ∧ g.live now = true := by
  obtain ⟨company, here, g, mem, opens⟩ := (allows_iff ..).mp h
  simp only [Grant.opens, Bool.and_eq_true, beq_iff_eq] at opens
  exact ⟨g, mem, by rw [here g mem, company], opens.1.1.1.1.1, opens.1.1.1.1.2⟩

/-- An allowed act rests on a live assignment of that person which holds the right. -/
@[rule "BR-AUTH-001"]
theorem allowed_only_by_a_live_assignment_of_the_person (row : Row) (member now : Nat) (r : Record)
    (grants : List Grant) (h : allows row member now r grants) :
    ∃ g ∈ grants, g.member = member ∧ g.live now = true ∧ (g.cell row).coverage ≠ .denied
      ∧ g.reaches member r = true := by
  obtain ⟨_, _, g, mem, opens⟩ := (allows_iff ..).mp h
  refine ⟨g, mem, ?_⟩
  simp only [Grant.opens, Bool.and_eq_true, beq_iff_eq, bne_iff_ne] at opens
  exact ⟨opens.1.1.1.1.1, opens.1.1.1.1.2, opens.1.1.1.2, opens.1.1.2⟩

/-- Several roles add up: the person may do what any part of the roles allows, and nothing else. -/
@[rule "BR-AUTH-003"]
theorem roles_add_up (row : Row) (member now : Nat) (r : Record) (some_ others : List Grant)
    (here : ∀ g ∈ some_ ++ others, g.company = 1) :
    allows row member now r (some_ ++ others) ↔
      allows row member now r some_ ∨ allows row member now r others := by
  have a : ∀ g ∈ some_, g.company = 1 := fun g mem => here g (List.mem_append.mpr (Or.inl mem))
  have b : ∀ g ∈ others, g.company = 1 := fun g mem => here g (List.mem_append.mpr (Or.inr mem))
  simp only [allows_iff]
  constructor
  · rintro ⟨c, _, g, mem, opens⟩
    rcases List.mem_append.mp mem with mem | mem
    · exact Or.inl ⟨c, a, g, mem, opens⟩
    · exact Or.inr ⟨c, b, g, mem, opens⟩
  · rintro (⟨c, _, g, mem, opens⟩ | ⟨c, _, g, mem, opens⟩)
    · exact ⟨c, here, g, List.mem_append.mpr (Or.inl mem), opens⟩
    · exact ⟨c, here, g, List.mem_append.mpr (Or.inr mem), opens⟩

/-- The assignments of a colleague change nothing for this person. -/
@[rule "BR-AUTH-003"]
theorem a_colleagues_roles_do_not_count (row : Row) (member now : Nat) (r : Record) (mine theirs : List Grant)
    (here : ∀ g ∈ mine ++ theirs, g.company = 1) (other : ∀ g ∈ theirs, g.member ≠ member) :
    allows row member now r (mine ++ theirs) ↔ allows row member now r mine := by
  rw [roles_add_up _ _ _ _ _ _ here]
  refine ⟨fun h => h.elim id fun h => ?_, Or.inl⟩
  obtain ⟨g, mem, same, _⟩ := allowed_only_by_a_live_assignment_of_the_person _ _ _ _ _ h
  exact absurd same (other g mem)

/-- An assignment that stopped never works again, also for a request that waited in a queue. -/
@[rule "BR-AUTH-014"]
theorem a_stopped_assignment_never_works_again (g : Grant) (stopped later : Nat) (started : g.since ≤ stopped)
    (h : g.live stopped = false) (after : stopped ≤ later) : g.live later = false := by
  have over : ∀ e : Option Nat, before stopped e = false → before later e = false := by
    intro e he
    cases e with
    | none => simp [before] at he
    | some n => simp only [before, decide_eq_false_iff_not] at he ⊢; omega
  simp only [Grant.live, started, decide_true, Bool.true_and, Bool.and_eq_false_iff] at h ⊢
  rcases h with h | h
  · exact Or.inl (Or.inr (over _ h))
  · exact Or.inr (over _ h)

/-- With every assignment stopped the next request is refused. -/
@[rule "BR-AUTH-014"]
theorem without_a_live_assignment_the_answer_is_a_refusal (row : Row) (member now : Nat) (r : Record)
    (grants : List Grant) (company : r.company = 1) (here : ∀ g ∈ grants, g.company = 1)
    (stopped : ∀ g ∈ grants, g.live now = false) : answer row member now r grants = .denied := by
  have foreign : grants.any (·.company != 1) = false := by simpa using here
  have none_ : grants.filter (·.opens row member now r) = [] := by
    apply List.filter_eq_nil_iff.mpr
    intro g mem
    simp [Grant.opens, stopped g mem]
  simp [answer, company, foreign, none_]

/-- The value of the record that a structural scope compares. -/
def Record.carries (r : Record) (scope : Scope) (target : Nat) : Prop :=
  match scope with
  | .unit => r.unit = target
  | .costCentre => r.costCentre = target
  | .asset => r.asset = target
  | .team => target ∈ r.teams
  | _ => False

/-- A role for one unit, cost centre, team or asset opens no record outside it. -/
@[rule "BR-AUTH-004"]
theorem a_structural_role_stays_inside_its_part (row : Row) (member now : Nat) (r : Record) (grants : List Grant)
    (record : r.list = false) (h : allows row member now r grants)
    (structural : ∀ g ∈ grants, g.scope.structural = true) :
    ∃ g ∈ grants, g.member = member ∧ r.carries g.scope g.target := by
  obtain ⟨g, mem, who, _, _, reach⟩ := allowed_only_by_a_live_assignment_of_the_person _ _ _ _ _ h
  refine ⟨g, mem, who, ?_⟩
  have part := structural g mem
  cases e : g.scope <;> simp_all [Grant.reaches, Record.carries, Scope.structural]

/-- With the scope SELF, or a right over own records, only the author and the assignee pass. -/
@[rule "BR-AUTH-004"]
theorem own_records_only (row : Row) (member now : Nat) (r : Record) (grants : List Grant)
    (h : allows row member now r grants)
    (narrow : ∀ g ∈ grants, g.scope = .self ∨ (g.cell row).coverage = .own) :
    r.author = member ∨ r.assignee = member := by
  obtain ⟨_, _, g, mem, opens⟩ := (allows_iff ..).mp h
  simp only [Grant.opens, Bool.and_eq_true, Bool.or_eq_true, bne_iff_ne] at opens
  rcases narrow g mem with self | own
  · have := opens.1.1.2
    simp only [Grant.reaches, self, Scope.structural, Bool.and_false, Bool.false_eq_true, ↓reduceIte, Record.own,
      Bool.or_eq_true, beq_iff_eq] at this
    exact this
  · have := opens.1.2
    simp only [own, ne_eq, not_true_eq_false, false_or, Record.own, Bool.or_eq_true, beq_iff_eq] at this
    exact this

/-! ### Nobody gives what they do not have (BR-AUTH-007) -/

/-- `entryKey`: rights that only add a request or a document (B-BR-EMP-740). -/
def entryKey (permission : String) : Bool :=
  permission == "maint.request.create" || permission == "doc.document.attach"

/-- One role of the giver contains the right that the new role needs. -/
def contains (row : Row) (held needed : Cell) (selfOnly : Bool) : Bool :=
  let wanted := if selfOnly then .own else needed.coverage
  held.coverage != .denied && !(held.coverage == .own && wanted == .assigned && !entryKey row.permission)
    && held.needs.all needed.needs.contains

/-- `PermissionsWithin`. -/
def within (catalog : List Row) (giver : List Role) (role : Role) (selfOnly : Bool) : Bool :=
  catalog.all fun row =>
    (row.cell role).coverage == .denied || giver.any fun held => contains row (row.cell held) (row.cell role) selfOnly

def mayAssign (catalog : List Row) (giver : List Role) : Bool :=
  catalog.any fun row => row.permission == "auth.role.assign" && giver.any fun r => (row.cell r).coverage != .denied

/-- `CanAssignScopedRole`. -/
def canAssign (catalog : List Row) (giver : List Role) (role : Role) (scope : Scope) : Bool :=
  !(role.station || role == .owner && scope != .org) && mayAssign catalog giver
    && !(role == .owner && !giver.contains .owner) && within catalog giver role (scope == .self)

/-- Only an owner names an owner. -/
@[rule "BR-AUTH-007"]
theorem only_an_owner_names_an_owner (catalog : List Row) (giver : List Role) (scope : Scope)
    (h : canAssign catalog giver .owner scope = true) : Role.owner ∈ giver := by
  simp only [canAssign, Bool.and_eq_true, Bool.not_eq_true', Bool.and_eq_false_iff, Bool.not_eq_false'] at h
  simpa using h.1.2

/-- Every right of the new role is a right that the giver has, over the same records. -/
@[rule "BR-AUTH-007"]
theorem nobody_gives_what_they_do_not_have (catalog : List Row) (giver : List Role) (role : Role) (scope : Scope)
    (h : canAssign catalog giver role scope = true) (row : Row) (known : row ∈ catalog)
    (right : (row.cell role).coverage ≠ .denied) :
    ∃ held ∈ giver, (row.cell held).coverage ≠ .denied := by
  simp only [canAssign, Bool.and_eq_true] at h
  have all_ := List.all_eq_true.mp h.2 row known
  simp only [Bool.or_eq_true, beq_iff_eq, right, false_or, List.any_eq_true] at all_
  obtain ⟨held, mem, fits⟩ := all_
  simp only [contains, Bool.and_eq_true, bne_iff_ne] at fits
  exact ⟨held, mem, fits.1.1⟩

/-- People who give company-wide roles one after the other: each new role comes from the roles already there. -/
inductive Chain (catalog : List Row) : List Role → List Role → Prop
  | start (roles : List Role) : Chain catalog roles roles
  | give {first pool : List Role} (role : Role) (giver : List Role) (so_far : Chain catalog first pool)
      (from_ : ∀ r ∈ giver, r ∈ pool) (ok : canAssign catalog giver role .org = true) :
      Chain catalog first (role :: pool)

/-- However many assignments follow one another, no right over everybody's records appears from nothing. -/
@[rule "BR-AUTH-007"]
theorem no_chain_of_assignments_creates_a_right (catalog : List Row) (first pool : List Role)
    (chain : Chain catalog first pool) (row : Row) (known : row ∈ catalog) (plain : entryKey row.permission = false)
    (role : Role) (mem : role ∈ pool) (right : (row.cell role).coverage = .assigned) :
    ∃ held ∈ first, (row.cell held).coverage = .assigned := by
  induction chain generalizing role with
  | start => exact ⟨role, mem, right⟩
  | @give pool' new giver so_far from_ ok ih =>
    rcases List.mem_cons.mp mem with same | old
    · subst same
      simp only [canAssign, Bool.and_eq_true] at ok
      have all_ := List.all_eq_true.mp ok.2 row known
      simp only [right, show (Coverage.assigned == Coverage.denied) = false from rfl, Bool.false_or,
        List.any_eq_true] at all_
      obtain ⟨held, inGiver, fits⟩ := all_
      simp only [contains, right, plain, show (Scope.org == Scope.self) = false from rfl, Bool.false_eq_true,
        ↓reduceIte, Bool.and_eq_true, bne_iff_ne, Bool.not_eq_true', Bool.not_false, Bool.and_true,
        show (Coverage.assigned == Coverage.assigned) = true from rfl, beq_eq_false_iff_ne] at fits
      have : (row.cell held).coverage = .assigned := by
        cases e : (row.cell held).coverage <;> simp_all
      exact ih held (from_ held inGiver) this
    · exact ih role old right

/-- `CanModifyAssignment`. -/
def canModify (actor target : Nat) (actorRoles : List Role) (reduction : Bool) : Bool :=
  if actor ≠ target then true else actorRoles.contains .owner && reduction

/-- Nobody changes their own roles, except an owner who gives some up. -/
@[rule "BR-AUTH-007"]
theorem own_roles_change_only_by_an_owner_giving_up (me : Nat) (roles : List Role) (reduction : Bool)
    (h : canModify me me roles reduction = true) : Role.owner ∈ roles ∧ reduction = true := by
  simpa [canModify] using h

/-! ### Delegation is bounded (BR-AUTH-008) -/

def day : Nat := 24 * 3600
def longest : Nat := 180

inductive Period | ok | invalid | tooLong
  deriving DecidableEq, Repr

/-- `DelegationPeriod`. Zero is "no date". -/
def period (from_ to_ now days : Nat) : Period :=
  if from_ = 0 ∨ to_ = 0 ∨ now = 0 ∨ to_ ≤ from_ ∨ to_ ≤ now ∨ days < 1 then .invalid
  else if min days longest * day < to_ - from_ then .tooLong
  else .ok

/-- A delegation has an end ahead, and no company setting makes it longer than 180 days. -/
@[rule "BR-AUTH-008"]
theorem a_delegation_ends_within_the_limit (from_ to_ now days : Nat) (h : period from_ to_ now days = .ok) :
    from_ < to_ ∧ now < to_ ∧ to_ ≤ from_ + 180 * day ∧ to_ ≤ from_ + days * day := by
  unfold period at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · rename_i valid short
      simp only [longest] at short
      have a : min days 180 * day ≤ 180 * day := Nat.mul_le_mul_right _ (Nat.min_le_right ..)
      have b : min days 180 * day ≤ days * day := Nat.mul_le_mul_right _ (Nat.min_le_left ..)
      omega

/-- What a delegation gives is a right that the person who gave it has, over the same coverage. -/
@[rule "BR-AUTH-008"]
theorem a_delegation_gives_nothing_more (row : Row) (role from_ : Role)
    (h : (delegatedCell row role from_).coverage ≠ .denied) :
    row.delegable = true ∧ (row.cell from_).coverage = .assigned
      ∧ (∀ need ∈ (row.cell from_).needs, need ∈ (delegatedCell row role from_).needs) := by
  simp only [delegatedCell] at h ⊢
  split at h
  · rename_i ok
    simp only [Bool.and_eq_true, beq_iff_eq, List.all_eq_true] at ok
    rw [ite_eq_left (by simp only [Bool.and_eq_true, beq_iff_eq, List.all_eq_true]; exact ok)]
    exact ⟨ok.1.1.1.1, ok.1.2, fun need mem => by simpa using ok.2 need mem⟩
  · simp at h

/-- A record that a delegation opens is one that the source role holds the right for. -/
@[rule "BR-AUTH-008"]
theorem acting_for_somebody_never_passes_their_rights (row : Row) (member now : Nat) (r : Record)
    (grants : List Grant) (passed : ∀ g ∈ grants, ∃ s, g.source = some s)
    (h : allows row member now r grants) :
    ∃ g ∈ grants, ∃ s, g.source = some s ∧ (row.cell s.role).coverage = .assigned := by
  obtain ⟨g, mem, _, _, right, _⟩ := allowed_only_by_a_live_assignment_of_the_person _ _ _ _ _ h
  obtain ⟨s, from_⟩ := passed g mem
  simp only [Grant.cell, from_] at right
  exact ⟨g, mem, s, from_, (a_delegation_gives_nothing_more row g.role s.role right).2.1⟩

/-! ### An owner's access (BR-AUTH-016) -/

/-- One member of the company: whether they own it, and whether they have access. -/
structure Member where
  id : Nat
  owner : Bool
  access : Bool
  deriving DecidableEq, Repr

/-- `CheckOwnerProtection`. -/
def ownerProtected (actorOwner targetOwner : Bool) : Bool := targetOwner && !actorOwner

/-- A manager suspends, reactivates or offboards somebody. -/
def setAccess (actorOwner : Bool) (target : Nat) (access : Bool) (people : List Member) : List Member :=
  people.map fun m => if m.id = target ∧ ownerProtected actorOwner m.owner = false then { m with access } else m

/-- However many changes an administrator asks for, the owners keep their access. -/
@[rule "BR-AUTH-016"]
theorem an_administrator_never_changes_an_owner (changes : List (Nat × Bool)) (people : List Member) :
    (changes.foldl (fun p c => setAccess false c.1 c.2 p) people).filter (·.owner) = people.filter (·.owner) := by
  induction changes generalizing people with
  | nil => rfl
  | cons c rest ih =>
    simp only [List.foldl_cons]
    rw [ih]
    induction people with
    | nil => rfl
    | cons m others inner =>
      simp only [setAccess, List.map_cons] at inner ⊢
      cases own : m.owner
      · by_cases t : m.id = c.1 <;> simp_all [ownerProtected]
      · simp_all [ownerProtected]

/-! ### Cases -/

def roleJson (r : Role) : Json := r.code
def optRole : Option Role → Json | none => "" | some r => r.code
def optNat : Option Nat → Json | none => 0 | some n => n

def Grant.json (g : Grant) : Json :=
  let own : List (String × Json) := [("company", g.company), ("member", g.member), ("role", g.role.code),
    ("scope", g.scope.code), ("target", g.target), ("since", g.since),
    ("until", optNat g.until_), ("ended", optNat g.ended)]
  Json.mkObj (match g.source with
    | none => own
    | some s =>
      own ++ [("source", Json.mkObj [("role", s.role.code), ("scope", s.scope.code), ("target", s.target)])])

def Record.json (r : Record) : Json := Json.mkObj [
  ("company", r.company), ("author", r.author), ("assignee", r.assignee), ("driver", r.driver),
  ("side", match r.fleetSide with | none => "" | some true => "FLEET" | some false => "STATION"),
  ("stationLive", r.stationLive), ("givenRole", optRole r.givenRole), ("unit", r.unit), ("costCentre", r.costCentre),
  ("asset", r.asset), ("teams", toJson r.teams), ("list", r.list)]

def Answer.json : Answer → Json
  | .notFound => Json.mkObj [("answer", "NOT_FOUND"), ("roles", Json.arr #[])]
  | .broken => Json.mkObj [("answer", "BROKEN"), ("roles", Json.arr #[])]
  | .denied => Json.mkObj [("answer", "DENIED"), ("roles", Json.arr #[])]
  | .roles l => Json.mkObj [("answer", "COVERED"), ("roles", Json.arr (l.map roleJson).toArray)]

def rowOf (permission : String) : Row := (table.find? (·.permission == permission)).getD ⟨permission, false, []⟩

def coverCase (permission : String) (now : Nat) (r : Record) (grants : List Grant) : Json :=
  vector (Json.mkObj [("permission", permission), ("now", now), ("record", r.json),
    ("grants", Json.arr (grants.map (·.json)).toArray)]) (answer (rowOf permission) 1 now r grants).json

/-- A target that the storage accepts for each scope. The company is 0 here and the member is 1. -/
def targetOf : Scope → Nat | .org => 0 | .self => 1 | .unit => 21 | .costCentre => 31 | .team => 41 | .asset => 51

def grant (role : Role) (scope : Scope := .org) : Grant := { member := 1, role, scope, target := targetOf scope }

def sampleRecords : List Record := [
  {}, { company := 2 }, { author := 1 }, { assignee := 1 }, { author := 2, assignee := 3 },
  { unit := 21 }, { unit := 22 }, { costCentre := 31 }, { costCentre := 32 }, { asset := 51 }, { asset := 52 },
  { teams := [40, 41] }, { teams := [42] }, { list := true },
  { author := 1, unit := 22, costCentre := 32, asset := 52, teams := [42] }]

def coveringCases : Array Json := Id.run do
  let mut out := #[]
  -- Every scope against every kind of record, for a whole right and for a right over own records.
  for r in sampleRecords do
    for scope in Scope.all do
      out := out.push (coverCase "fuel.fueling.read" 200 r [grant .fleetManager scope])
      out := out.push (coverCase "fuel.fueling.read" 200 r [grant .driver scope])
  -- Both limits of the period, and an end that came before.
  for now in [99, 100, 149, 150, 151, 199, 200] do
    for (until_, ended) in
        [(none, none), (some 200, none), (none, some 150), (some 200, some 150), (some 150, some 200)] do
      out := out.push (coverCase "trip.trip.review" now {} [{ grant .supervisor with until_, ended }])
  -- The restrictions of a role.
  for role in Role.all do
    unless role.station do
      for given in [none, some .owner, some .driver] do
        out := out.push (coverCase "auth.role.assign" 200 { givenRole := given } [grant role])
      for driver in [0, 1, 2] do
        out := out.push (coverCase "gps.location.read_live" 200 { author := 1, driver } [grant role])
      for side in [none, some true, some false] do
        out := out.push (coverCase "agree.agreement.manage" 200 { fleetSide := side } [grant role])
  -- Several roles and the roles of a colleague.
  for permission in ["exp.expense.review", "fleet.asset.manage", "doc.document.view_content"] do
    for r in [({} : Record), { author := 1 }, { unit := 21 }] do
      out := out.push (coverCase permission 200 r [grant .driver, grant .approver .unit])
      out := out.push (coverCase permission 200 r [grant .auditor, { grant .owner with member := 2 }])
      out := out.push (coverCase permission 200 r [grant .admin, grant .driver, grant .finance])
      out := out.push (coverCase permission 200 r [grant .admin, { grant .owner with company := 2 }])
      out := out.push (coverCase permission 200 r [])
  -- A role that a colleague passed on.
  for role in delegableRoles do
    for from_ in Role.all do
      if !from_.station then
        let source : Source := ⟨from_, .org, 0⟩
        for permission in ["fleet.asset.manage", "auth.delegation.manage"] do
          let passed := table.filter fun row => row.delegable && (row.cell role).coverage == .assigned
          if within passed [from_] role false then
            let given := { grant role with until_ := some 300, source := some source }
            out := out.push (coverCase permission 200 {} [given])
  return out

def assignCase (giver : List Role) (scope : Scope) : Json :=
  vector (Json.mkObj [("giver", Json.arr (giver.map roleJson).toArray), ("scope", scope.code)])
    (Json.arr ((Role.all.filter fun role => canAssign table giver role scope).map roleJson).toArray)

def pairs : List (List Role) :=
  Role.all.flatMap fun a => Role.all.filterMap fun b => if a.code < b.code then some [a, b] else none

def assignCases : Array Json :=
  (Scope.all.flatMap (fun scope => assignCase [] scope :: Role.all.map fun r => assignCase [r] scope)
    ++ pairs.map (assignCase · .org) ++ [assignCase [.admin, .fleetManager, .finance] .self]).toArray

def ownChangeCases : Array Json :=
  ((([] : List Role) :: Role.all.map ([·])).flatMap fun roles =>
    [1, 2].flatMap fun (target : Nat) => [true, false].map fun (red : Bool) =>
    vector (Json.mkObj [("actor", 1), ("target", target), ("roles", Json.arr (roles.map roleJson).toArray),
      ("reduction", red)]) (toJson (canModify 1 target roles red))).toArray

def periodCases : Array Json := Id.run do
  let mut out := #[]
  let now := 1000 * day
  for days in [0, 1, 90, 179, 180, 181, 400] do
    for length in [0, 1, day, day + 1, 90 * day, 90 * day + 1, 180 * day, 180 * day + 1, 400 * day] do
      for start in [now - day, now, now + 10] do
        let answer := match period start (start + length) now days with
          | .ok => "OK" | .invalid => "INVALID" | .tooLong => "TOO_LONG"
        let input := Json.mkObj [("from", start), ("to", start + length), ("now", now), ("days", days)]
        out := out.push (vector input answer)
  for (a, b, c) in [(0, now, now - 1), (now, 0, now), (now, now + 5, 0), (now + 5, now, now)] do
    out := out.push (vector (Json.mkObj [("from", a), ("to", b), ("now", c), ("days", 90)])
      (match period a b c 90 with | .ok => "OK" | .invalid => "INVALID" | .tooLong => "TOO_LONG"))
  return out

/-- `WithinDelegation`: the roles that may pass from one assignment to a scope. -/
def passes (source : Source) (role : Role) (scope : Scope) (target : Nat) : Bool :=
  delegableRoles.contains role && source.scope != .self && scope != .self
    && (source.scope == .org || source.scope == scope && source.target == target)
    && table.all fun row => !(row.delegable && (row.cell role).coverage == .assigned)
      || (delegatedCell row role source.role).coverage == .assigned

def delegationCases : Array Json := Id.run do
  let mut out := #[]
  for from_ in Role.all do
    for (scope, target, inner, innerTarget) in ([(.org, 0, .org, 0), (.org, 0, .unit, 21), (.unit, 21, .org, 0),
        (.unit, 21, .unit, 21), (.unit, 21, .unit, 22), (.unit, 21, .asset, 21), (.self, 1, .org, 0),
        (.org, 0, .self, 1)] : List (Scope × Nat × Scope × Nat)) do
      let source : Source := ⟨from_, scope, target⟩
      out := out.push (vector (Json.mkObj [("role", from_.code), ("sourceScope", scope.code), ("sourceTarget", target),
          ("scope", inner.code), ("target", innerTarget)])
        (Json.arr ((Role.all.filter fun role => passes source role inner innerTarget).map roleJson).toArray))
  return out

def ownerCases : Array Json := ([true, false].flatMap fun (actor : Bool) => [true, false].map fun (target : Bool) =>
  vector (Json.mkObj [("actorOwner", actor), ("targetOwner", target)]) (toJson (ownerProtected actor target))).toArray

def vectors : List Vectors := [
  ⟨"access/covering", ["BR-AUTH-001", "BR-AUTH-003", "BR-AUTH-004", "BR-AUTH-008", "BR-AUTH-014", "BR-TEN-002"],
    coveringCases⟩,
  ⟨"access/assign", ["BR-AUTH-007"], assignCases⟩,
  ⟨"access/own-roles", ["BR-AUTH-007"], ownChangeCases⟩,
  ⟨"access/delegation-period", ["BR-AUTH-008"], periodCases⟩,
  ⟨"access/delegation-within", ["BR-AUTH-008"], delegationCases⟩,
  ⟨"access/owner-protection", ["BR-AUTH-016"], ownerCases⟩]

end Abastevo.Access
