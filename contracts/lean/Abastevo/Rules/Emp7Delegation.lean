import Abastevo.Rules.Access

/-! A role that one member passes to another for a time, and who may give roles
(`docs/enterprise/contract.md`, B-BR-EMP-720 to 728 and 740). Assignments and records are the ones of `Access`: an
assignment with a source is a delegation, and its source is the assignment of the person who passed it. -/

namespace Abastevo.Emp7Delegation

open Lean AccessCatalog Access

/-! ### A new delegation: `DelegationFacts.Admit` -/

/-- What a manager asks for. Times are seconds; a start of zero is now. -/
structure Ask where
  /-- The position of the own assignment that the role comes from. -/
  assignment : Nat
  substitute : Nat
  role : Role
  scope : Scope
  target : Nat
  since : Nat
  until_ : Nat

inductive Admission | self | exceeds | invalid | tooLong | starts (since : Nat)
  deriving DecidableEq, Repr

/-- The assignments that the member may pass something of: live, his own, and not received from somebody. -/
def mayPass (g : Grant) (member now : Nat) : Bool :=
  g.live now && g.source.isNone && g.member == member

def start (ask : Ask) (now : Nat) : Nat :=
  if ask.since = 0 ∨ (ask.since < now ∧ now - ask.since ≤ 300) then now else ask.since

def admit (held : List Grant) (member now days : Nat) (ask : Ask) : Admission :=
  if ask.substitute = member then .self
  else match held[ask.assignment]? with
    | none => .exceeds
    | some g =>
      if !(mayPass g member now && passes ⟨g.role, g.scope, g.target⟩ ask.role ask.scope ask.target) then .exceeds
      else if start ask now < now then .invalid
      else match period (start ask now) ask.until_ now days with
        | .invalid => .invalid
        | .tooLong => .tooLong
        | .ok => .starts (start ask now)

theorem admitted {held : List Grant} {member now days : Nat} {ask : Ask} {since : Nat}
    (h : admit held member now days ask = .starts since) :
    ask.substitute ≠ member ∧ since = start ask now ∧ now ≤ since ∧ period since ask.until_ now days = .ok
      ∧ ∃ g ∈ held, mayPass g member now = true
        ∧ passes ⟨g.role, g.scope, g.target⟩ ask.role ask.scope ask.target = true := by
  unfold admit at h
  split at h
  · simp at h
  · rename_i other
    split at h
    · simp at h
    · rename_i g found
      split at h
      · simp at h
      · rename_i fits
        split at h
        · simp at h
        · rename_i late
          split at h
          · simp at h
          · simp at h
          · rename_i ok
            simp only [Admission.starts.injEq] at h
            subst h
            simp only [Bool.not_eq_true, Bool.not_eq_false', Bool.and_eq_true] at fits
            exact ⟨other, rfl, by omega, ok, g, List.mem_of_getElem? found, fits.1, fits.2⟩

/-- A delegation starts now or later, has an end, and is never longer than the company allows, nor than 180 days. -/
@[rule "B-BR-EMP-720"]
theorem a_delegation_starts_now_or_later_and_ends_within_the_limit (held : List Grant) (member now days : Nat)
    (ask : Ask) (since : Nat) (h : admit held member now days ask = .starts since) :
    now ≤ since ∧ since < ask.until_ ∧ ask.until_ ≤ since + days * day ∧ ask.until_ ≤ since + 180 * day := by
  obtain ⟨_, _, later, ok, _⟩ := admitted h
  obtain ⟨a, _, c, d⟩ := a_delegation_ends_within_the_limit since ask.until_ now days ok
  exact ⟨later, a, d, c⟩

/-- What passes is one of four roles, from one live assignment that the member holds himself, over the same part of the
company or a smaller one, and every right that it passes is in that assignment. Ownership and administration stay. -/
@[rule "B-BR-EMP-720"]
theorem what_passes_is_inside_one_own_assignment (held : List Grant) (member now days : Nat) (ask : Ask)
    (since : Nat) (h : admit held member now days ask = .starts since) :
    ask.role ∉ [Role.owner, .admin] ∧ ∃ g ∈ held, g.member = member ∧ g.live now = true ∧ g.source = none
      ∧ (g.scope = .org ∨ (g.scope = ask.scope ∧ g.target = ask.target))
      ∧ ∀ row ∈ table, row.delegable = true → (row.cell ask.role).coverage = .assigned →
          (row.cell g.role).coverage = .assigned := by
  obtain ⟨_, _, _, _, g, mem, may, fits⟩ := admitted h
  simp only [mayPass, Bool.and_eq_true, beq_iff_eq, Option.isNone_iff_eq_none] at may
  simp only [passes, Bool.and_eq_true, Bool.or_eq_true, beq_iff_eq, List.all_eq_true, Bool.not_eq_true',
    Bool.and_eq_false_iff] at fits
  refine ⟨?_, g, mem, may.2, may.1.1, may.1.2, fits.1.2, ?_⟩
  · intro bad
    have := fits.1.1.1.1
    simp only [List.mem_cons, List.not_mem_nil, or_false] at bad
    rcases bad with e | e <;> simp [e, delegableRoles] at this
  · intro row known may_ whole
    rcases fits.2 row known with no | cell
    · rcases no with no | no
      · simp [may_] at no
      · simp [whole] at no
    · exact (a_delegation_gives_nothing_more row ask.role g.role (by simp [cell])).2.1

/-- Nobody is his own substitute. -/
@[rule "B-BR-EMP-722"]
theorem nobody_is_his_own_substitute (held : List Grant) (member now days : Nat) (ask : Ask)
    (h : ask.substitute = member) : admit held member now days ask = .self := by simp [admit, h]

/-- A role that was received is not passed on, whoever asks and for however short a time. -/
@[rule "B-BR-EMP-722"]
theorem what_was_received_is_not_passed_on (held : List Grant) (member now days : Nat) (ask : Ask) (g : Grant)
    (named : held[ask.assignment]? = some g) (received : g.source ≠ none) (since : Nat) :
    admit held member now days ask ≠ .starts since := by
  have no : mayPass g member now = false := by
    cases e : g.source with
    | none => exact absurd e received
    | some s => simp [mayPass, e]
  unfold admit
  split
  · simp
  · simp [named, no]

/-! ### What a delegation opens -/

/-- A right over everybody's records that may pass never asks who drove the trip. -/
theorem a_right_that_passes_does_not_ask_for_the_own_trip (row : Row) (known : row ∈ table) (role : Role)
    (whole : (row.cell role).coverage = .assigned) : Need.ownTrip ∉ (row.cell role).needs := by
  have checked : table.all (fun row => Role.all.all fun role =>
      !((row.cell role).coverage == .assigned) || !(row.cell role).needs.contains .ownTrip) = true := by
    decide +kernel
  have here := List.all_eq_true.mp (List.all_eq_true.mp checked row known) role role.mem_all
  simpa [whole] using here

/-- Whatever a delegation opens for the substitute, the assignment that it comes from opens for the person who passed
it. No right is gained by passing it. -/
@[rule "B-BR-EMP-720"]
theorem a_substitute_never_does_more_than_the_giver (row : Row) (known : row ∈ table) (now : Nat)
    (source received : Grant) (r : Record) (held : source.source = none) (stands : source.live now = true)
    (from_ : received.source = some ⟨source.role, source.scope, source.target⟩)
    (fits : passes ⟨source.role, source.scope, source.target⟩ received.role received.scope received.target = true)
    (h : received.opens row received.member now r = true) : source.opens row source.member now r = true := by
  simp only [Grant.opens, Bool.and_eq_true, bne_iff_ne] at h
  obtain ⟨⟨⟨_, right⟩, reach⟩, _⟩ := h.1
  have needs := h.2
  have cell : received.cell row = delegatedCell row received.role source.role := by simp [Grant.cell, from_]
  rw [cell] at right needs
  obtain ⟨_, whole, kept⟩ := a_delegation_gives_nothing_more row received.role source.role right
  have noTrip := a_right_that_passes_does_not_ask_for_the_own_trip row known source.role whole
  have mine : source.cell row = row.cell source.role := by simp [Grant.cell, held]
  simp only [passes, Bool.and_eq_true, Bool.or_eq_true, beq_iff_eq, bne_iff_ne] at fits
  obtain ⟨⟨⟨⟨_, ofAll⟩, toAll⟩, within_⟩, _⟩ := fits
  have reach_ : source.reaches source.member r = true := by
    rcases within_ with org | ⟨same, target⟩
    · simp [Grant.reaches, org, Scope.structural]
    · have scope : received.scope = source.scope := same.symm
      have part : received.target = source.target := target.symm
      unfold Grant.reaches at reach ⊢
      rw [scope, part] at reach
      cases s : source.scope <;> simp only [s] at reach ⊢ <;> first | exact absurd s ofAll | exact reach
  have met : (row.cell source.role).needs.all (Need.met r source.member) = true := by
    apply List.all_eq_true.mpr
    intro need mem
    have ok := List.all_eq_true.mp needs need (kept need mem)
    cases need <;> simp_all [Need.met]
  simp [Grant.opens, mine, whole, stands, reach_, met]

/-- The rights that stay with their holder: ownership, closure and groups, the subscription, roles, invitations,
memberships, credentials, keys and integrations, delegation itself, settings, structure and legal entities, the
employee register, exports, the trail, support, agreements with stations and reopening a month. -/
def kept : List String := ["org.ownership.transfer", "org.ownership.respond", "org.lifecycle.manage",
  "org.group.manage", "subs.plan.manage", "subs.plan.read", "auth.role.assign", "idn.invitation.manage",
  "idn.membership.manage", "idn.credential.manage", "data.key.manage", "integ.connection.manage",
  "auth.delegation.manage", "org.settings.manage", "org.structure.manage", "org.legal_entity.manage",
  "idn.employee.manage", "rpt.export.run", "audit.event.read", "back.support.approve", "agree.agreement.manage",
  "fin.period.reopen"]

theorem received_needs_a_right_that_passes (row : Row) (member now : Nat) (r : Record) (g : Grant)
    (received : g.source ≠ none) (h : g.opens row member now r = true) :
    row.delegable = true ∧ (g.cell row).coverage = .assigned := by
  cases s : g.source with
  | none => exact absurd s received
  | some source =>
    have cell : g.cell row = delegatedCell row g.role source.role := by simp [Grant.cell, s]
    simp only [Grant.opens, Bool.and_eq_true, bne_iff_ne] at h
    have right := h.1.1.1.2
    rw [cell] at right ⊢
    refine ⟨(a_delegation_gives_nothing_more row g.role source.role right).1, ?_⟩
    unfold delegatedCell at right ⊢
    dsimp only at right ⊢
    split at right
    · rename_i ok
      simp only [Bool.and_eq_true, beq_iff_eq] at ok
      split
      · exact ok.1.1.2
      · rename_i no; exact absurd (by simpa [Bool.and_eq_true] using ok) no
    · simp at right

/-- However many roles somebody received, none of them opens one of the rights that stay with their holder. -/
@[rule "B-BR-EMP-721"]
theorem a_right_that_stays_with_its_holder_never_passes (permission : String) (stays : permission ∈ kept)
    (member now : Nat) (r : Record) (grants : List Grant) (received : ∀ g ∈ grants, g.source ≠ none) :
    ¬ allows (rowOf permission) member now r grants := by
  intro h
  obtain ⟨_, _, g, mem, opens⟩ := (allows_iff ..).mp h
  have checked : kept.all (fun p => !(rowOf p).delegable) = true := by decide +kernel
  have no := List.all_eq_true.mp checked permission stays
  simp [(received_needs_a_right_that_passes _ _ _ _ _ (received g mem) opens).1] at no

/-- What somebody has over the own records alone does not pass: a record that opens by a received role opens for the
rights over everybody's records, so who recorded it changes nothing. -/
@[rule "B-BR-EMP-721"]
theorem the_right_over_own_records_never_passes (row : Row) (member now : Nat) (r : Record) (g : Grant)
    (received : g.source ≠ none) (part : g.scope ≠ .self) (author assignee : Nat) :
    g.opens row member now { r with author, assignee } = g.opens row member now r := by
  have cell : (g.cell row).coverage ≠ .own := by
    cases s : g.source with
    | none => exact absurd s received
    | some source =>
      simp only [Grant.cell, s, delegatedCell]
      split
      · rename_i ok
        simp only [Bool.and_eq_true, beq_iff_eq] at ok
        simp [ok.1.1.2]
      · simp
  have reach : g.reaches member { r with author, assignee } = g.reaches member r := by
    unfold Grant.reaches
    cases s : g.scope <;> simp_all
  have own : ((g.cell row).coverage != .own) = true := by simpa using cell
  have all_ : (g.cell row).needs.all (Need.met { r with author, assignee } member)
      = (g.cell row).needs.all (Need.met r member) := by
    congr 1
  simp only [Grant.opens, reach, own, Bool.true_or, all_]

/-! ### Own rights and received ones: `CoveringDelegations` and `WholeCompany` -/

def own (grants : List Grant) : List Grant := grants.filter (·.source.isNone)

/-- The delegations that an action uses, each with its position: none when the own rights are enough. -/
def used (row : Row) (member now : Nat) (r : Record) (grants : List Grant) : List (Grant × Nat) :=
  if (own grants).any (·.opens row member now r) then []
  else grants.zipIdx.filter fun g => g.1.source.isSome && g.1.opens row member now r

theorem split (grants : List Grant) (p : Grant → Bool) :
    (∃ g ∈ grants, p g = true) ↔ (own grants).any p = true ∨ ∃ g ∈ grants, g.source.isSome = true ∧ p g = true := by
  constructor
  · rintro ⟨g, mem, ok⟩
    cases s : g.source with
    | none => exact Or.inl (List.any_eq_true.mpr ⟨g, List.mem_filter.mpr ⟨mem, by simp [s]⟩, ok⟩)
    | some _ => exact Or.inr ⟨g, mem, by simp [s], ok⟩
  · rintro (h | ⟨g, mem, _, ok⟩)
    · obtain ⟨g, mem, ok⟩ := List.any_eq_true.mp h
      exact ⟨g, (List.mem_filter.mp mem).1, ok⟩
    · exact ⟨g, mem, ok⟩

theorem mem_used (row : Row) (member now : Nat) (r : Record) (grants : List Grant) (g : Grant) :
    (∃ i, (g, i) ∈ used row member now r grants) ↔ (own grants).any (·.opens row member now r) = false ∧ g ∈ grants
      ∧ g.source.isSome = true ∧ g.opens row member now r = true := by
  unfold used
  split
  · rename_i h; simp [h]
  · rename_i h
    simp only [List.mem_filter, Bool.and_eq_true, h, true_and]
    constructor
    · rintro ⟨i, mem, ok⟩
      exact ⟨List.fst_mem_of_mem_zipIdx mem, ok⟩
    · rintro ⟨mem, ok⟩
      obtain ⟨i, bound, e⟩ := List.mem_iff_getElem.mp mem
      exact ⟨i, List.mk_mem_zipIdx_iff_getElem?.mpr (by simp [bound, e]), ok⟩

/-- A substitute may do what the own roles allow and what the received ones allow, and nothing else; and whenever the
own roles are not what allows it, a delegation is named. -/
@[rule "B-BR-EMP-724" "B-BR-EMP-726"]
theorem an_action_is_allowed_by_own_rights_or_names_a_delegation (row : Row) (member now : Nat) (r : Record)
    (grants : List Grant) (home : r.company = 1) (here : ∀ g ∈ grants, g.company = 1) :
    allows row member now r grants ↔ allows row member now r (own grants) ∨ used row member now r grants ≠ [] := by
  have mine : ∀ g ∈ own grants, g.company = 1 := fun g mem => here g (List.mem_filter.mp mem).1
  have own_ : allows row member now r (own grants) ↔ (own grants).any (·.opens row member now r) = true := by
    rw [allows_iff, List.any_eq_true]; exact ⟨fun h => h.2.2, fun h => ⟨home, mine, h⟩⟩
  rw [own_, allows_iff, split grants (·.opens row member now r)]
  rw [and_iff_right home, and_iff_right here]
  by_cases enough : (own grants).any (·.opens row member now r) = true
  · simp [enough]
  · simp only [enough, false_or, Bool.false_eq_true]
    constructor
    · rintro ⟨g, mem, received, opens⟩ nothing
      obtain ⟨i, there⟩ := (mem_used row member now r grants g).mpr ⟨by simpa using enough, mem, received, opens⟩
      simp [nothing] at there
    · intro some_
      obtain ⟨p, mem⟩ := List.exists_mem_of_ne_nil _ some_
      have := (mem_used row member now r grants p.1).mp ⟨p.2, mem⟩
      exact ⟨p.1, this.2⟩

/-- An action that the member could do alone names no delegation. -/
@[rule "B-BR-EMP-726"]
theorem what_the_member_could_do_alone_names_no_delegation (row : Row) (member now : Nat) (r : Record)
    (grants : List Grant) (alone : allows row member now r (own grants)) : used row member now r grants = [] := by
  obtain ⟨_, _, g, mem, opens⟩ := (allows_iff ..).mp alone
  have enough : (own grants).any (·.opens row member now r) = true := List.any_eq_true.mpr ⟨g, mem, opens⟩
  simp [used, enough]

/-- Each delegation that the trail can name is live, was given to this member and allows the action by itself. -/
@[rule "B-BR-EMP-726"]
theorem a_named_delegation_allows_the_action_by_itself (row : Row) (member now : Nat) (r : Record)
    (grants : List Grant) (g : Grant) (i : Nat) (home : r.company = 1) (here : ∀ g ∈ grants, g.company = 1)
    (h : (g, i) ∈ used row member now r grants) :
    g.source ≠ none ∧ g.member = member ∧ g.live now = true ∧ allows row member now r [g] := by
  obtain ⟨_, mem, received, opens⟩ := (mem_used row member now r grants g).mp ⟨i, h⟩
  have parts := opens
  simp only [Grant.opens, Bool.and_eq_true, beq_iff_eq] at parts
  refine ⟨by intro e; simp [e] at received, parts.1.1.1.1.1, parts.1.1.1.1.2, ?_⟩
  exact (allows_iff ..).mpr ⟨home, by simpa using here g mem, g, by simp, opens⟩

/-- `WholeCompany`: over every record by an own role, or only by these delegations. -/
def wholeCompany (row : Row) (member now : Nat) (grants : List Grant) : Bool × List (Grant × Nat) :=
  ((own grants).any (·.opens row member now {}), used row member now {} grants)

/-- The roles that a member may give, for the whole company or for own records: the hints of an invitation. -/
def held (member now : Nat) (grants : List Grant) : List Role :=
  ((own grants).filter fun g => g.live now && g.member == member && decide (g.scope = .org)).map (·.role)

def canGive (member now : Nat) (grants : List Grant) : List (Role × Scope) :=
  if grants.any (·.opens (rowOf "idn.invitation.manage") member now {}) then
    (Role.all.flatMap fun role => [Scope.org, .self].map fun scope => (role, scope)).filter fun x =>
      canAssign table (held member now grants) x.1 x.2
  else []

/-- A received role is not a held one: with any number of them the member gives the same roles as without. -/
@[rule "B-BR-EMP-724"]
theorem a_received_role_lets_nobody_give_a_role (member now : Nat) (grants : List Grant) :
    canGive member now grants = canGive member now (own grants) := by
  have twice : own (own grants) = own grants := by simp [own, List.filter_filter]
  have asks : grants.any (·.opens (rowOf "idn.invitation.manage") member now {})
      = (own grants).any (·.opens (rowOf "idn.invitation.manage") member now {}) := by
    apply Bool.eq_iff_iff.mpr
    rw [List.any_eq_true, split grants]
    constructor
    · rintro (h | ⟨g, _, received, opens⟩)
      · exact h
      · have stays : (rowOf "idn.invitation.manage").delegable = false := by decide +kernel
        have := (received_needs_a_right_that_passes _ _ _ _ g (by intro e; simp [e] at received) opens).1
        simp [stays] at this
    · exact Or.inl
  unfold canGive held
  rw [asks, twice]

/-! ### Who sees and who ends (B-BR-EMP-728) -/

/-- `AssignsRoles`: who sees and ends the delegations of other people. -/
def assignsRoles (member now : Nat) (grants : List Grant) : Bool :=
  (own grants).any (·.opens (rowOf "auth.role.assign") member now { givenRole := some .admin })

/-- Only an owner or an administrator of the whole company ends a delegation of other people, by a role of his own. -/
@[rule "B-BR-EMP-728"]
theorem only_who_assigns_roles_in_the_whole_company_ends_what_others_gave (member now : Nat) (grants : List Grant)
    (person : member ≠ 0) (h : assignsRoles member now grants = true) :
    ∃ g ∈ grants, g.source = none ∧ g.member = member ∧ g.live now = true ∧ g.scope = .org
      ∧ (g.role = .owner ∨ g.role = .admin) := by
  obtain ⟨g, mem, opens⟩ := List.any_eq_true.mp h
  obtain ⟨mem, mine⟩ := List.mem_filter.mp mem
  have source : g.source = none := by simpa using mine
  simp only [Grant.opens, Bool.and_eq_true, beq_iff_eq, bne_iff_ne] at opens
  obtain ⟨⟨⟨⟨⟨who, live⟩, right⟩, reach⟩, wide⟩, _⟩ := opens
  have cell : g.cell (rowOf "auth.role.assign") = (rowOf "auth.role.assign").cell g.role := by
    simp [Grant.cell, source]
  rw [cell] at right wide
  have roles : ∀ role, ((rowOf "auth.role.assign").cell role).coverage ≠ .denied →
      ((rowOf "auth.role.assign").cell role).coverage = .assigned ∧ (role = .owner ∨ role = .admin) := by
    intro role; cases role <;> decide +kernel
  refine ⟨g, mem, source, who, live, ?_, (roles g.role right).2⟩
  have nobody : (0 == member) = false := by simpa using Ne.symm person
  unfold Grant.reaches at reach
  cases s : g.scope <;> simp [s, Record.own, nobody] at reach ⊢

inductive Shown | scheduled | active | ineffective | ended
  deriving DecidableEq, Repr

def Shown.code : Shown → String
  | scheduled => "SCHEDULED" | active => "ACTIVE" | ineffective => "INEFFECTIVE" | ended => "ENDED"

/-- `StateAt`: `standing` says that the assignment behind it and both people stand now. -/
def shown (since until_ : Nat) (stopped : Option Nat) (now : Nat) (standing : Bool) : Shown :=
  if stopped.isSome || decide (until_ ≤ now) then .ended
  else if !standing then .ineffective
  else if now < since then .scheduled
  else .active

/-- A delegation reads as active exactly while it has effect: started, not over, not ended, with everything behind it
standing. -/
@[rule "B-BR-EMP-728"]
theorem active_means_that_it_has_effect_now (since until_ : Nat) (stopped : Option Nat) (now : Nat) (standing : Bool) :
    shown since until_ stopped now standing = .active ↔
      since ≤ now ∧ now < until_ ∧ stopped = none ∧ standing = true := by
  unfold shown
  cases stopped <;> cases standing <;> simp <;> (repeat' split) <;> simp <;> omega

/-- What has ended reads as ended for ever, whoever is suspended or comes back. -/
@[rule "B-BR-EMP-728"]
theorem an_ended_delegation_never_comes_back (since until_ : Nat) (stopped : Option Nat) (now later : Nat)
    (before after : Bool) (time : now ≤ later) (h : shown since until_ stopped now before = .ended) :
    shown since until_ stopped later after = .ended := by
  have over : stopped.isSome = true ∨ until_ ≤ now := by
    unfold shown at h
    split at h
    · rename_i e; simpa using e
    · split at h
      · simp at h
      · split at h <;> simp at h
  have : (stopped.isSome || decide (until_ ≤ later)) = true := by
    rcases over with e | e
    · simp [e]
    · have : until_ ≤ later := by omega
      simp [this]
  simp [shown, this]

/-! ### Every company role can be given (B-BR-EMP-740) -/

/-- The roles of a company, without the ones of a fuel station. -/
def companyRoles : List Role := Role.all.filter fun r => !r.station

/-- An owner gives every other company role, in the whole company or in one part of it. -/
@[rule "B-BR-EMP-740"]
theorem an_owner_gives_every_company_role (role : Role) (company : role.station = false) (scope : Scope)
    (place : role = .owner → scope = .org) : canAssign table [.owner] role scope = true := by
  have checked : (companyRoles.all fun role => Scope.all.all fun scope =>
      (role == .owner && scope != .org) || canAssign table [.owner] role scope) = true := by decide +kernel
  have r := List.all_eq_true.mp checked role (by simp [companyRoles, Role.mem_all, company])
  have s := List.all_eq_true.mp r scope (by cases scope <;> decide)
  simp only [Bool.or_eq_true, Bool.and_eq_true, beq_iff_eq, bne_iff_ne] at s
  rcases s with ⟨o, n⟩ | ok
  · exact absurd (place o) n
  · exact ok

/-- An administrator gives every company role except ownership and finance, in the whole company or in one part. -/
@[rule "B-BR-EMP-740"]
theorem an_administrator_gives_every_role_except_owner_and_finance (role : Role) (company : role.station = false)
    (scope : Scope) : canAssign table [.admin] role scope = true ↔ role ≠ .owner ∧ role ≠ .finance := by
  have checked : (companyRoles.all fun role => Scope.all.all fun scope =>
      canAssign table [.admin] role scope == (role != .owner && role != .finance)) = true := by decide +kernel
  have r := List.all_eq_true.mp checked role (by simp [companyRoles, Role.mem_all, company])
  have s := List.all_eq_true.mp r scope (by cases scope <;> decide)
  simp only [beq_iff_eq] at s
  simp [s]

/-- Holding a right over the own records never lets somebody give it over the records of others, except for adding a
request or a document. -/
@[rule "B-BR-EMP-740"]
theorem own_records_never_become_the_records_of_others (giver : List Role) (role : Role) (scope : Scope)
    (h : canAssign table giver role scope = true) (wide : scope ≠ .self) (row : Row) (known : row ∈ table)
    (right : (row.cell role).coverage = .assigned)
    (plain : row.permission ≠ "maint.request.create" ∧ row.permission ≠ "doc.document.attach") :
    ∃ g ∈ giver, (row.cell g).coverage = .assigned := by
  simp only [canAssign, Bool.and_eq_true] at h
  have all_ := List.all_eq_true.mp h.2 row known
  have key : entryKey row.permission = false := by simp [entryKey, plain.1, plain.2]
  have self_ : (scope == Scope.self) = false := by simpa using wide
  simp only [right, show (Coverage.assigned == Coverage.denied) = false from rfl, Bool.false_or, List.any_eq_true,
    contains, self_, Bool.false_eq_true, ↓reduceIte, key, Bool.not_false, Bool.and_true, Bool.and_eq_true,
    bne_iff_ne, Bool.not_eq_true', show (Coverage.assigned == Coverage.assigned) = true from rfl,
    beq_eq_false_iff_ne] at all_
  obtain ⟨g, mem, ⟨some_, wide_⟩, _⟩ := all_
  refine ⟨g, mem, ?_⟩
  cases e : (row.cell g).coverage <;> simp_all

/-! ### Cases. The company is 1 and the member is 1; an assignment is named by its position. -/

def grantsJson (grants : List Grant) : Json := Json.arr (grants.map (·.json)).toArray

/-- The record of `Access`, as its replay reads it. -/
def useCase (permission : String) (r : Record) (grants : List Grant) : Json :=
  let row := rowOf permission
  let company := wholeCompany row 1 200 grants
  vector (Json.mkObj [("permission", permission), ("now", (200 : Nat)), ("record", r.json),
      ("grants", grantsJson grants)])
    (Json.mkObj [("own", (own grants).any (·.opens row 1 200 r)),
      ("used", toJson ((used row 1 200 r grants).map (·.2))),
      ("ownCompany", company.1), ("usedCompany", toJson (company.2.map (·.2)))])

/-- `role` passed by somebody who holds `from_` over the whole company. -/
def passed (role from_ : Role) (scope : Scope := .org) (target : Nat := 0) : Grant :=
  { member := 1, role, scope, target, until_ := some 300, source := some ⟨from_, .org, 0⟩ }

def part (role : Role) (scope : Scope) (target : Nat) : Grant := { member := 1, role, scope, target }

def everyRole : List Grant := delegableRoles.map (passed · .owner)

def mixes : List (List Grant) := [
  [], [grant .supervisor], [passed .supervisor .owner],
  [passed .supervisor .fleetManager .unit 21, part .supervisor .unit 22],
  [part .approver .unit 21, passed .approver .admin, passed .finance .owner .costCentre 31],
  [grant .driver .self, passed .supervisor .admin .asset 51, passed .finance .finance],
  [{ passed .supervisor .owner with until_ := some 200 }], [{ passed .supervisor .owner with until_ := some 201 }],
  [{ passed .supervisor .owner with since := 201 }, passed .approver .owner .unit 21],
  [{ passed .supervisor .owner with member := 2 }, grant .auditor], everyRole, everyRole ++ [grant .owner]]

def useCases : Array Json := Id.run do
  let mut out := #[]
  for grants in mixes do
    for permission in ["trip.trip.review", "exp.expense.review", "fleet.asset.manage", "gps.location.read_live"] do
      for r in [({} : Record), { unit := 21 }, { unit := 22, costCentre := 31 },
          { author := 1, driver := 1, asset := 51 }] do
        out := out.push (useCase permission r grants)
  for permission in kept do
    out := out.push (useCase permission { givenRole := some .driver, fleetSide := some true } everyRole)
  return out

def giveCases : Array Json := ((mixes ++ [[grant .admin], [grant .admin, passed .finance .owner],
    [grant .owner, grant .driver .self], [{ grant .owner with ended := some 150 }, grant .admin],
    [part .admin .unit 21, passed .fleetManager .owner]]).map fun grants =>
  vector (Json.mkObj [("now", (200 : Nat)), ("grants", grantsJson grants)]) (Json.mkObj [
    ("gives", Json.arr ((canGive 1 200 grants).map fun x => toJson (x.1.code ++ "/" ++ x.2.code)).toArray),
    ("ends", assignsRoles 1 200 grants)])).toArray

def Ask.json (a : Ask) : Json := Json.mkObj [("assignment", a.assignment), ("substitute", a.substitute),
  ("role", a.role.code), ("scope", a.scope.code), ("target", a.target), ("since", a.since), ("until", a.until_)]

def Admission.json : Admission → Json
  | .self => Json.mkObj [("answer", "SELF"), ("since", (0 : Nat))]
  | .exceeds => Json.mkObj [("answer", "EXCEEDS"), ("since", (0 : Nat))]
  | .invalid => Json.mkObj [("answer", "INVALID"), ("since", (0 : Nat))]
  | .tooLong => Json.mkObj [("answer", "TOO_LONG"), ("since", (0 : Nat))]
  | .starts since => Json.mkObj [("answer", "STARTS"), ("since", since)]

def admitCases : Array Json := Id.run do
  let now := 1000 * day
  let of (held : List Grant) (days : Nat) (ask : Ask) : Json :=
    vector (Json.mkObj [("now", now), ("days", days), ("held", grantsJson held), ("ask", ask.json)])
      (admit held 1 now days ask).json
  let held : List Grant := [grant .owner, grant .admin, part .fleetManager .unit 21, grant .supervisor, grant .finance,
    grant .auditor, { passed .supervisor .owner with until_ := some (now + 5 * day) },
    { grant .approver with member := 2 },
    { grant .approver with until_ := some now }, { grant .approver with until_ := some (now + 1) }]
  let plain : Ask := { assignment := 0, substitute := 2, role := .supervisor, scope := .org, target := 0,
                       since := 0, until_ := now + day }
  let mut out := #[]
  -- Every assignment and every role, over the company and over parts of it.
  for g in held do
    for role in delegableRoles ++ [.admin, .driver] do
      out := out.push (of [g] 90 { plain with role })
    for (scope, target) in [(Scope.unit, 21), (.unit, 22), (.asset, 21)] do
      out := out.push (of [g] 90 { plain with scope, target })
  -- The one that the request names decides, and not another one that would do.
  for assignment in List.range 11 do
    out := out.push (of held 90 { plain with assignment })
  out := out.push (of held 90 { plain with substitute := 1 })
  -- Both sides of the start and of the longest time.
  for since in [0, now - 301, now - 300, now - 1, now, now + 1, now + day] do
    let from_ := start { plain with since } now
    for days in [0, 1, 90, 180, 400] do
      for until_ in [now, from_, from_ + 1, from_ + min days 180 * day, from_ + min days 180 * day + 1] do
        out := out.push (of [grant .owner] days { plain with since, until_ })
  return out

def shownCases : Array Json := ([99, 100, 149, 150, 199, 200].flatMap fun (now : Nat) =>
  [none, some 150].flatMap fun (stopped : Option Nat) => [true, false].map fun (standing : Bool) =>
    vector (Json.mkObj [("since", (100 : Nat)), ("until", (200 : Nat)), ("ended", optNat stopped), ("now", now),
      ("standing", standing)]) (shown 100 200 stopped now standing).code).toArray

def vectors : List Vectors := [
  ⟨"emp7/delegation-admit", ["B-BR-EMP-720", "B-BR-EMP-722"], admitCases⟩,
  ⟨"emp7/delegation-use", ["B-BR-EMP-720", "B-BR-EMP-721", "B-BR-EMP-724", "B-BR-EMP-726"], useCases⟩,
  ⟨"emp7/roles-to-give", ["B-BR-EMP-724", "B-BR-EMP-728"], giveCases⟩,
  ⟨"emp7/delegation-state", ["B-BR-EMP-728"], shownCases⟩]

end Abastevo.Emp7Delegation
