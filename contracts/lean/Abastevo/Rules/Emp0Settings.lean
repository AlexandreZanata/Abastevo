import Abastevo.Kernel.Contract

/-! Settings, designated people and the transfer of a company (`docs/enterprise/contract.md`, B-BR-EMP-67, 68, 72). -/

namespace Abastevo.Emp0Settings

open Lean

/-! ### Values -/

/-- The first and the second person of one responsibility. -/
structure Pair where
  first : Option Nat := none
  second : Option Nat := none
  deriving DecidableEq, Repr

structure Duties where
  review : Pair := {}
  notices : Pair := {}
  privacy : Pair := {}
  billing : Pair := {}
  deriving DecidableEq, Repr

structure Values where
  levels : Int := 1
  closureDays : Int := 30
  intakeDays : Int := 15
  skewSeconds : Int := 300
  delegationDays : Int := 90
  invitationDays : Int := 7
  activationHours : Int := 48
  duties : Duties := {}
  deriving DecidableEq, Repr

def Pair.distinct (p : Pair) : Bool := p.second.isNone || p.first != p.second

/-- `SettingsValues.Validate`: the first field that is refused, or nothing. -/
def refusedField (v : Values) : String :=
  if v.levels < 1 ∨ 3 < v.levels then "approval_levels_default"
  else if v.closureDays < 7 ∨ 90 < v.closureDays then "closure_period_days"
  else if v.intakeDays < 0 ∨ 60 < v.intakeDays then "policies.intake_window_days"
  else if v.skewSeconds < 0 then "policies.clock_skew_limit_seconds"
  else if v.delegationDays < 1 ∨ 180 < v.delegationDays then "policies.delegation_maximum_days"
  else if v.invitationDays < 1 ∨ 30 < v.invitationDays then "policies.invitation_validity_days"
  else if v.activationHours < 1 ∨ 168 < v.activationHours then "policies.activation_validity_hours"
  else if v.duties.review.distinct = false then "responsibilities.review_fallback.substitute"
  else if v.duties.notices.distinct = false then "responsibilities.platform_notices.substitute"
  else if v.duties.privacy.distinct = false then "responsibilities.data_protection.substitute"
  else if v.duties.billing.distinct = false then "responsibilities.billing.substitute"
  else ""

/-! ### Versions -/

/-- One stored version. Times are seconds. -/
structure Version where
  revision : Nat := 4
  since : Nat := 1000
  values : Values := {}
  deriving DecidableEq, Repr

inductive Refusal | scope | conflict | exhausted | conditions | invalid
  deriving DecidableEq, Repr

def Refusal.code : Refusal → String
  | scope => "scope" | conflict => "conflict" | exhausted => "revision" | conditions => "conditions"
  | invalid => "invalid"

def lastRevision : Nat := 2 ^ 63 - 1

structure Change where
  own : Bool := true
  expected : Nat := 4
  values : Values := {}
  reason : Bool := true
  at_ : Nat := 1000
  deriving Repr

/-- `Settings.Change`. -/
def change (v : Version) (c : Change) : Except Refusal Version :=
  if c.own = false then .error .scope
  else if c.expected < 1 ∨ c.expected ≠ v.revision then .error .conflict
  else if v.revision = lastRevision then .error .exhausted
  else if c.at_ < v.since then .error .conditions
  else if refusedField c.values ≠ "" ∨ c.reason = false then .error .invalid
  else .ok ⟨v.revision + 1, c.at_, c.values⟩

/-- The versions of a company, the newest first: a change adds one, a refusal adds none. -/
def record (history : List Version) (c : Change) : List Version :=
  match history with
  | [] => []
  | v :: older => match change v c with
    | .ok next => next :: v :: older
    | .error _ => v :: older

theorem change_ok {v next : Version} {c : Change} (h : change v c = .ok next) :
    c.expected = v.revision ∧ v.since ≤ c.at_ ∧ refusedField c.values = "" ∧ c.reason = true
      ∧ next = ⟨v.revision + 1, c.at_, c.values⟩ := by
  unfold change at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  · rename_i same _ late good
    simp only [not_or, Decidable.not_not, Bool.not_eq_false] at good
    simp only [Except.ok.injEq] at h
    exact ⟨by omega, by omega, good.1, good.2, h.symm⟩

/-- Newer versions have a higher revision and never an earlier start. -/
def newer (a b : Version) : Prop := b.revision < a.revision ∧ b.since ≤ a.since

/-- Whatever arrives, in any order, the history stays ordered by revision and by time, and nothing old is rewritten. -/
@[rule "B-BR-EMP-67"]
theorem the_history_stays_ordered_and_whole (changes : List Change) (history : List Version)
    (h : history.Pairwise newer) :
    (changes.foldl record history).Pairwise newer ∧ history <:+ changes.foldl record history := by
  induction changes generalizing history with
  | nil => exact ⟨h, List.suffix_refl _⟩
  | cons c rest ih =>
    have one : (record history c).Pairwise newer ∧ history <:+ record history c := by
      cases history with
      | nil => exact ⟨h, List.suffix_refl _⟩
      | cons v older =>
        simp only [record]
        split
        · rename_i next ok
          obtain ⟨_, later, _, _, e⟩ := change_ok ok
          subst e
          refine ⟨List.pairwise_cons.mpr ⟨?_, h⟩, List.suffix_cons _ _⟩
          intro old mem
          rcases List.mem_cons.mp mem with e | mem
          · subst e; exact ⟨Nat.lt_succ_self _, later⟩
          · have := (List.pairwise_cons.mp h).1 old mem
            exact ⟨Nat.lt_succ_of_lt this.1, Nat.le_trans this.2 later⟩
        · exact ⟨h, List.suffix_refl _⟩
    have := ih (record history c) one.1
    exact ⟨this.1, one.2.trans this.2⟩

/-- A change that arrives twice is recorded once. -/
@[rule "B-BR-EMP-67"]
theorem a_repeated_change_is_recorded_once (v : Version) (older : List Version) (c : Change) :
    record (record (v :: older) c) c = record (v :: older) c := by
  simp only [record]
  cases first : change v c with
  | error e => simp [first]
  | ok next =>
    simp only
    cases second : change next c with
    | error e => rfl
    | ok again =>
      have a := (change_ok first)
      have b := (change_ok second).1
      rw [a.2.2.2.2] at b
      simp only at b
      omega

/-- No stored version leaves the limits of the owners of each period, and no one replaces himself. -/
@[rule "B-BR-EMP-67" "B-BR-EMP-68"]
theorem a_stored_version_is_inside_every_limit (v next : Version) (c : Change) (h : change v c = .ok next) :
    (1 ≤ next.values.levels ∧ next.values.levels ≤ 3) ∧ (7 ≤ next.values.closureDays ∧ next.values.closureDays ≤ 90)
      ∧ (0 ≤ next.values.intakeDays ∧ next.values.intakeDays ≤ 60) ∧ 0 ≤ next.values.skewSeconds
      ∧ (1 ≤ next.values.delegationDays ∧ next.values.delegationDays ≤ 180)
      ∧ (1 ≤ next.values.invitationDays ∧ next.values.invitationDays ≤ 30)
      ∧ (1 ≤ next.values.activationHours ∧ next.values.activationHours ≤ 168)
      ∧ ∀ p ∈ [next.values.duties.review, next.values.duties.notices, next.values.duties.privacy,
          next.values.duties.billing], p.second ≠ none → p.first ≠ p.second := by
  obtain ⟨_, _, good, _, e⟩ := change_ok h
  subst e
  simp only
  unfold refusedField at good
  repeat' split at good
  all_goals try exact absurd good (by decide)
  rename_i a b c d e f g review notices privacy billing
  refine ⟨by omega, by omega, by omega, by omega, by omega, by omega, by omega, ?_⟩
  simp only [Bool.not_eq_false, Pair.distinct, Bool.or_eq_true, bne_iff_ne] at review notices privacy billing
  intro p mem set
  simp only [List.mem_cons, List.not_mem_nil, or_false] at mem
  rcases mem with m | m | m | m <;> subst m <;> simp_all

/-! ### Somebody leaves -/

def Pair.without (p : Pair) (who : Nat) : Pair :=
  ⟨if p.first = some who then none else p.first, if p.second = some who then none else p.second⟩

def Pair.slots (p : Pair) : List (Option Nat) := [p.first, p.second]

def Duties.slots (d : Duties) : List (Option Nat) :=
  d.review.slots ++ d.notices.slots ++ d.privacy.slots ++ d.billing.slots

def Duties.without (d : Duties) (who : Nat) : Duties :=
  ⟨d.review.without who, d.notices.without who, d.privacy.without who, d.billing.without who⟩

/-- `Settings.ClearMember`: the new version and how many places it left empty. -/
def leave (v : Version) (own : Bool) (who memberRevision at_ : Nat) : Except Refusal (Version × Nat) :=
  let count := v.values.duties.slots.countP (· == some who)
  if own = false then .error .scope
  else if memberRevision < 2 then .error .invalid
  else if count = 0 then .ok (v, 0)
  else if v.revision = lastRevision then .error .exhausted
  else if at_ < v.since then .error .conditions
  else .ok (⟨v.revision + 1, at_, { v.values with duties := v.values.duties.without who }⟩, count)

theorem slots_without (d : Duties) (who : Nat) :
    (d.without who).slots = d.slots.map fun s => if s = some who then none else s := rfl

/-- After somebody leaves no responsibility names that person, and every other name is where it was. -/
@[rule "B-BR-EMP-68"]
theorem only_the_person_who_left_loses_places (v next : Version) (own : Bool) (who memberRevision at_ count : Nat)
    (h : leave v own who memberRevision at_ = .ok (next, count)) :
    some who ∉ next.values.duties.slots ∧
      ∀ i other : Nat, other ≠ who → v.values.duties.slots[i]? = some (some other) →
        next.values.duties.slots[i]? = some (some other) := by
  unfold leave at h
  simp only at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · rename_i empty
    simp only [Except.ok.injEq, Prod.mk.injEq] at h
    rw [← h.1]
    refine ⟨fun mem => ?_, fun _ _ _ e => e⟩
    have := List.countP_eq_zero.mp empty _ mem
    simp at this
  split at h
  · simp at h
  split at h
  · simp at h
  · simp only [Except.ok.injEq, Prod.mk.injEq] at h
    rw [← h.1]
    simp only [slots_without]
    constructor
    · intro mem
      obtain ⟨s, _, e⟩ := List.mem_map.mp mem
      split at e
      · simp at e
      · rename_i different; exact different e
    · intro i other different e
      have : ¬ (some other = some who) := by simpa using different
      simp [List.getElem?_map, e, this]

/-- A second notice of the same exit changes nothing and writes no version. -/
@[rule "B-BR-EMP-68"]
theorem a_repeated_exit_writes_no_version (v next : Version) (own : Bool) (who memberRevision at_ later count : Nat)
    (h : leave v own who memberRevision at_ = .ok (next, count)) :
    leave next own who memberRevision later = .ok (next, 0) := by
  have gone := (only_the_person_who_left_loses_places v next own who memberRevision at_ count h).1
  have none_ : next.values.duties.slots.countP (· == some who) = 0 := by
    apply List.countP_eq_zero.mpr
    intro s mem same
    rw [beq_iff_eq] at same
    exact gone (same ▸ mem)
  have start : own ≠ false ∧ ¬ memberRevision < 2 := by
    unfold leave at h
    simp only at h
    split at h
    · simp at h
    split at h
    · simp at h
    · rename_i a b; exact ⟨a, b⟩
  unfold leave
  simp [none_, start.1, start.2]

/-! ### The transfer of a company -/

structure Proposal where
  sameMember : Bool := false
  active : Bool := true
  employed : Bool := true
  /-- The account belongs to the organization and not to the person. -/
  managed : Bool := false
  owner : Bool := false
  deriving Repr

/-- `ValidateTransferProposal`: why it is refused, or nothing. -/
def proposalRefusal (p : Proposal) : String :=
  if p.sameMember then "self"
  else if p.active = false then "not-active"
  else if p.employed = false then "employee-not-active"
  else if p.managed then "managed"
  else if p.owner then "already-owner"
  else ""

/-- A company passes only to another active person of the company, with a personal account, who is not an owner. -/
@[rule "B-BR-EMP-72"]
theorem a_company_passes_only_to_another_active_personal_member (p : Proposal) :
    proposalRefusal p = "" ↔
      p.sameMember = false ∧ p.active = true ∧ p.employed = true ∧ p.managed = false ∧ p.owner = false := by
  unfold proposalRefusal
  cases p.sameMember <;> cases p.active <;> cases p.employed <;> cases p.managed <;> cases p.owner <;> simp

inductive State | pending | accepted | cancelled | declined | expired | unknown
  deriving DecidableEq, Repr

namespace State
def all : List State := [.pending, .accepted, .cancelled, .declined, .expired, .unknown]
def code : State → String
  | pending => "PENDING" | accepted => "ACCEPTED" | cancelled => "CANCELLED" | declined => "DECLINED"
  | expired => "EXPIRED" | unknown => "OPEN"
end State

structure Transfer where
  state : State := .pending
  created : Nat := 1000
  expires : Nat := 605800
  accepted : Option Nat := none
  cancelled : Option Nat := none
  declined : Option Nat := none
  deriving DecidableEq, Repr

def validity : Nat := 168 * 60 * 60

def Transfer.notBefore (t : Transfer) : Option Nat → Bool
  | none => true
  | some at_ => decide (t.created ≤ at_)

/-- `OwnershipTransfer.Validate`. -/
def Transfer.valid (t : Transfer) : Bool :=
  t.expires == t.created + validity && t.notBefore t.accepted && t.notBefore t.cancelled && t.notBefore t.declined &&
    match t.state with
    | .pending | .expired => t.accepted.isNone && t.cancelled.isNone && t.declined.isNone
    | .accepted => t.cancelled.isNone && t.declined.isNone &&
        (match t.accepted with | none => false | some at_ => decide (at_ < t.expires))
    | .cancelled => t.cancelled.isSome && t.accepted.isNone && t.declined.isNone
    | .declined => t.declined.isSome && t.accepted.isNone && t.cancelled.isNone
    | .unknown => false

/-- `IsPendingAt`. -/
def Transfer.open_ (t : Transfer) (now : Nat) : Bool := t.state == .pending && decide (now < t.expires)

/-- An acceptance happened in the seven days, before the last instant, and nothing else happened to it. -/
@[rule "B-BR-EMP-72"]
theorem an_accepted_transfer_was_accepted_in_seven_days (t : Transfer) (h : t.valid = true)
    (state : t.state = .accepted) :
    ∃ at_, t.accepted = some at_ ∧ t.created ≤ at_ ∧ at_ < t.created + 604800 ∧ t.cancelled = none
      ∧ t.declined = none := by
  unfold Transfer.valid at h
  simp only [state, Bool.and_eq_true, beq_iff_eq] at h
  obtain ⟨⟨⟨⟨limit, start⟩, _⟩, _⟩, ⟨cancelled, declined⟩, inside⟩ := h
  cases a : t.accepted with
  | none => simp [a] at inside
  | some at_ =>
    simp only [a, Transfer.notBefore, decide_eq_true_eq] at inside start
    unfold validity at limit
    exact ⟨at_, rfl, start, by omega, by simpa using cancelled, by simpa using declined⟩

/-- An answer after seven days, or a second answer, changes nothing. -/
@[rule "B-BR-EMP-72"]
theorem a_late_or_second_answer_changes_nothing (t : Transfer) (now : Nat) (valid : t.valid = true)
    (h : t.state ≠ .pending ∨ t.created + 604800 ≤ now) : t.open_ now = false := by
  unfold Transfer.valid at valid
  simp only [Bool.and_eq_true, beq_iff_eq] at valid
  have limit := valid.1.1.1.1
  unfold validity at limit
  rcases h with h | h
  · simp [Transfer.open_, h]
  · have : ¬ now < t.expires := by omega
    simp [Transfer.open_, this]

/-- The record of an acceptance is valid exactly while the proposal is open: the two checks of the server agree. -/
@[rule "B-BR-EMP-72"]
theorem the_two_checks_of_an_acceptance_agree (t : Transfer) (at_ : Nat) (valid : t.valid = true)
    (waiting : t.state = .pending) (after : t.created ≤ at_) :
    ({ t with state := .accepted, accepted := some at_ } : Transfer).valid = t.open_ at_ := by
  simp only [Transfer.valid, waiting, Bool.and_eq_true, Option.isNone_iff_eq_none] at valid
  obtain ⟨⟨⟨⟨limit, _⟩, _⟩, _⟩, ⟨_, cancelled⟩, declined⟩ := valid
  simp [Transfer.valid, Transfer.open_, Transfer.notBefore, waiting, after, cancelled, declined, limit]

/-! ### Cases -/

def optional (value : Option Nat) : Json := match value with | none => .null | some n => toJson n

def Values.json (v : Values) : List (String × Json) :=
  [("levels", toJson v.levels), ("closureDays", toJson v.closureDays), ("intakeDays", toJson v.intakeDays),
   ("skewSeconds", toJson v.skewSeconds), ("delegationDays", toJson v.delegationDays),
   ("invitationDays", toJson v.invitationDays), ("activationHours", toJson v.activationHours),
   ("slots", Json.arr (v.duties.slots.map optional).toArray)]

def Version.json (v : Version) (refusal : String) (count : Nat) : Json :=
  Json.mkObj [("refusal", refusal), ("revision", v.revision), ("since", v.since), ("count", count),
    ("slots", Json.arr (v.values.duties.slots.map optional).toArray)]

def refusedJson (e : Refusal) : Json := ({ revision := 0, since := 0 } : Version).json e.code 0

def valuesCases : Array Json := Id.run do
  let mut out := #[]
  let v : Values := {}
  let tries : List Values :=
    [v] ++ ([0, 1, 3, 4] : List Int).map ({ v with levels := · })
      ++ ([6, 7, 90, 91] : List Int).map ({ v with closureDays := · })
      ++ ([-1, 0, 60, 61] : List Int).map ({ v with intakeDays := · })
      ++ ([-1, 0, 4102444800] : List Int).map ({ v with skewSeconds := · })
      ++ ([0, 1, 180, 181] : List Int).map ({ v with delegationDays := · })
      ++ ([0, 1, 30, 31] : List Int).map ({ v with invitationDays := · })
      ++ ([0, 1, 168, 169] : List Int).map ({ v with activationHours := · })
      ++ [{ v with levels := 9, closureDays := 1 }, { v with closureDays := 1, intakeDays := -1 },
          { v with activationHours := 0, duties := { billing := ⟨some 1, some 1⟩ } }]
  for value in tries do
    out := out.push (vector (Json.mkObj value.json) (refusedField value))
  for pair in [(⟨none, none⟩ : Pair), ⟨some 1, none⟩, ⟨none, some 1⟩, ⟨some 1, some 1⟩, ⟨some 1, some 2⟩] do
    for duties in [({ review := pair } : Duties), { notices := pair }, { privacy := pair }, { billing := pair }] do
      let value := { v with duties }
      out := out.push (vector (Json.mkObj value.json) (refusedField value))
  return out

def changeCases : Array Json := Id.run do
  let mut out := #[]
  let add (v : Version) (c : Change) : Json :=
    vector (Json.mkObj ([("revision", toJson v.revision), ("since", toJson v.since), ("own", toJson c.own),
        ("expected", toJson c.expected), ("reason", toJson c.reason), ("at", toJson c.at_)] ++ c.values.json))
      (match change v c with | .ok next => next.json "" 0 | .error e => refusedJson e)
  let wrong : Values := { levels := 4 }
  let named : Values := { duties := { review := ⟨some 1, some 2⟩ } }
  for expected in [0, 3, 4, 5] do
    for at_ in [999, 1000, 1001] do
      for values in [({} : Values), named, wrong] do
        for reason in [true, false] do
          out := out.push (add {} { expected, at_, values, reason })
  out := out.push (add {} { own := false })
  out := out.push (add { revision := lastRevision } { expected := lastRevision })
  return out

def leaveCases : Array Json := Id.run do
  let mut out := #[]
  let add (v : Version) (own : Bool) (who memberRevision at_ : Nat) : Json :=
    vector (Json.mkObj [("revision", v.revision), ("since", v.since), ("own", own), ("who", who),
        ("memberRevision", memberRevision), ("at", at_),
        ("slots", Json.arr (v.values.duties.slots.map optional).toArray)])
      (match leave v own who memberRevision at_ with
        | .ok (next, count) => next.json "" count
        | .error e => refusedJson e)
  let full : Duties := ⟨⟨some 1, some 2⟩, ⟨some 2, some 1⟩, ⟨some 3, none⟩, ⟨some 1, some 3⟩⟩
  let plain : Duties := { notices := ⟨some 1, none⟩, privacy := ⟨some 1, none⟩, billing := ⟨some 1, none⟩ }
  for duties in [full, plain, {}] do
    let v : Version := { values := { duties } }
    for who in [1, 2, 3, 4] do
      for at_ in [999, 1000, 1001] do
        out := out.push (add v true who 2 at_)
      out := out.push (add v true who 1 1000)
      out := out.push (add v false who 2 1000)
      out := out.push (add { v with revision := lastRevision } true who 2 1000)
  return out

def proposalCases : Array Json := Id.run do
  let mut out := #[]
  for sameMember in [true, false] do
    for active in [true, false] do
      for employed in [true, false] do
        for managed in [true, false] do
          for owner in [true, false] do
            let p : Proposal := { sameMember, active, employed, managed, owner }
            out := out.push (vector (Json.mkObj [("sameMember", sameMember), ("active", active), ("employed", employed),
              ("managed", managed), ("owner", owner)]) (proposalRefusal p))
  return out

def transferCases : Array Json := Id.run do
  let mut out := #[]
  let add (t : Transfer) (now : Nat) : Json :=
    vector (Json.mkObj [("state", t.state.code), ("created", t.created), ("expires", t.expires),
        ("accepted", optional t.accepted), ("cancelled", optional t.cancelled), ("declined", optional t.declined),
        ("now", now)]) (Json.mkObj [("valid", t.valid), ("open", t.open_ now)])
  let last := 1000 + validity
  for state in State.all do
    for now in [1000, last - 1, last, last + 1] do
      out := out.push (add { state } now)
    for at_ in [999, 1000, last - 1, last] do
      out := out.push (add { state, accepted := some at_ } 1000)
      out := out.push (add { state, cancelled := some at_ } 1000)
      out := out.push (add { state, declined := some at_ } 1000)
    out := out.push (add { state, accepted := some 1000, cancelled := some 1001 } 1000)
    out := out.push (add { state, accepted := some 1000, declined := some 1001 } 1000)
    out := out.push (add { state, cancelled := some 1000, declined := some 1001 } 1000)
  for expires in [last - 1, last + 1] do
    out := out.push (add { expires } 1000)
    out := out.push (add { state := .accepted, accepted := some 1000, expires } 1000)
  return out

def vectors : List Vectors :=
  [⟨"emp0/settings-values", ["B-BR-EMP-67", "B-BR-EMP-68"], valuesCases⟩,
   ⟨"emp0/settings-change", ["B-BR-EMP-67"], changeCases⟩, ⟨"emp0/settings-leave", ["B-BR-EMP-68"], leaveCases⟩,
   ⟨"emp0/transfer-proposal", ["B-BR-EMP-72"], proposalCases⟩, ⟨"emp0/transfer", ["B-BR-EMP-72"], transferCases⟩]

end Abastevo.Emp0Settings
