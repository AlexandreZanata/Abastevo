import Abastevo.Kernel.Contract

/-! Backoffice: decisions about station requests, representations and moderation cases
(`docs/product/backoffice.md` §2). -/

namespace Abastevo.BackofficeReview

open Lean

/-! ### A request to represent a station (B-BR-BO-33, B-BR-BO-35) -/

inductive Claim
  | draft | awaitingProof | checking | needsInformation | inReview | approved | denied | cancelled | expired
  deriving DecidableEq, Repr

namespace Claim
def all : List Claim :=
  [draft, awaitingProof, checking, needsInformation, inReview, approved, denied, cancelled, expired]
def code : Claim → String
  | draft => "draft" | awaitingProof => "awaiting_proof" | checking => "checking"
  | needsInformation => "needs_information" | inReview => "in_review" | approved => "approved"
  | denied => "denied" | cancelled => "cancelled" | expired => "expired"
/-- `domain.ClaimOpen`. -/
def isOpen : Claim → Bool
  | approved | denied | cancelled | expired => false
  | _ => true
end Claim

inductive Decision | approve | deny | ask | unknown
  deriving DecidableEq, Repr

def Decision.code : Decision → String
  | approve => "approved" | deny => "denied" | ask => "needs_information" | unknown => "maybe"

/-- The facts read under the locks of the decision, and what the reviewer says was checked.
A company is a number; `none` is a company that nobody knows. -/
structure Facts where
  state : Claim
  own : Bool
  identity : Bool
  authority : Bool
  registry : Bool
  active : Bool
  documents : Nat
  requested : Option Nat
  registered : Option Nat

inductive Answer | accepted | input | closed | own | checks | account | document | company
  deriving DecidableEq, Repr

def Answer.code : Answer → String
  | accepted => "accepted" | input => "input" | closed => "closed" | own => "own" | checks => "checks"
  | account => "account" | document => "document" | company => "registry"

/-- `domain.CheckReview`, in the order of the code. -/
def check (d : Decision) (f : Facts) : Answer :=
  if d = .unknown then .input
  else if f.state.isOpen = false then .closed
  else if f.own = true then .own
  else if d ≠ .approve then .accepted
  else if f.identity = false ∨ f.authority = false ∨ f.registry = false then .checks
  else if f.active = false then .account
  else if f.documents = 0 then .document
  else if f.registered = none ∨ (f.requested ≠ none ∧ f.requested ≠ f.registered) then .company
  else .accepted

/-- An approval always had the three checks, an open request of somebody else, an active account,
a document that still exists and a known company that did not change since the request. -/
@[rule "BO-33"]
theorem an_approval_had_everything (f : Facts) (h : check .approve f = .accepted) :
    f.state.isOpen = true ∧ f.own = false ∧ (f.identity = true ∧ f.authority = true ∧ f.registry = true) ∧
      f.active = true ∧ 0 < f.documents ∧
      ∃ company, f.registered = some company ∧ (f.requested = none ∨ f.requested = some company) := by
  obtain ⟨state, own, identity, authority, registry, active, documents, requested, registered⟩ := f
  unfold check at h
  simp only [reduceCtorEq, ite_false, ne_eq, not_true_eq_false] at h
  split at h; · cases h
  split at h; · cases h
  split at h; · cases h
  split at h; · cases h
  split at h; · cases h
  split at h; · cases h
  rename_i a b c d e g
  cases registered with
  | none => simp at g
  | some company =>
    refine ⟨by simpa using a, by simpa using b, by simpa using c, by simpa using d, Nat.pos_of_ne_zero e, ?_⟩
    refine ⟨company, rfl, ?_⟩
    cases requested with
    | none => exact .inl rfl
    | some other => simp at g; exact .inr (by simp [g])

/-- A company that changed after the request is never approved, whatever the reviewer states. -/
@[rule "BO-33"]
theorem a_changed_company_is_never_approved (f : Facts) (asked now : Nat) (a : f.requested = some asked)
    (b : f.registered = some now) (changed : asked ≠ now) : check .approve f ≠ .accepted := by
  intro h
  obtain ⟨_, _, _, _, _, company, e, r⟩ := an_approval_had_everything f h
  rw [b] at e
  injection e with e
  rcases r with r | r
  · rw [a] at r; cases r
  · rw [a] at r; injection r with r; omega

/-- Nobody decides the request of the account linked to them: not even a denial or a question. -/
@[rule "BO-35"]
theorem nobody_decides_the_own_request (d : Decision) (f : Facts) (own : f.own = true) : check d f ≠ .accepted := by
  unfold check
  split; · decide
  split; · decide
  decide

/-- A decided, cancelled or expired request takes no other decision. -/
@[rule "BO-33"]
theorem a_closed_request_takes_no_decision (d : Decision) (f : Facts) (closed : f.state.isOpen = false) :
    check d f ≠ .accepted := by
  unfold check
  split; · decide
  decide

/-- `Suite.allowedDecisions`: the buttons of the screen, for a person with or without `claims.decide`. -/
def offered (decides : Bool) (f : Facts) : List Decision :=
  if decides = false then []
  else [.approve, .ask, .deny].filter fun d =>
    decide (check d { f with identity := true, authority := true, registry := true } = .accepted)

/-- The screen offers nothing on the own request, to anybody. -/
@[rule "BO-35"]
theorem the_own_request_has_no_button (decides : Bool) (f : Facts) (own : f.own = true) : offered decides f = [] := by
  unfold offered
  split
  · rfl
  · apply List.filter_eq_nil_iff.mpr
    intro d _
    simpa using nobody_decides_the_own_request d { f with identity := true, authority := true, registry := true } own

/-! ### A representation (B-BR-BO-36) -/

inductive Grant | active | suspended | revoked | expired
  deriving DecidableEq, Repr

namespace Grant
def all : List Grant := [active, suspended, revoked, expired]
def code : Grant → String
  | active => "active" | suspended => "suspended" | revoked => "revoked" | expired => "expired"
end Grant

inductive Change | suspend | reactivate | finish | unknown
  deriving DecidableEq, Repr

namespace Change
def all : List Change := [suspend, reactivate, finish, unknown]
def code : Change → String | suspend => "suspend" | reactivate => "reactivate" | finish => "end" | unknown => "delete"
end Change

/-- `domain.NextGrantStatus`. -/
def nextGrant : Grant → Change → Option Grant
  | .active, .suspend => some .suspended
  | .suspended, .reactivate => some .active
  | .active, .finish | .suspended, .finish => some .revoked
  | _, _ => none

/-- Any number of commands; a refused one changes nothing. -/
def grantAfter (start : Grant) (changes : List Change) : Grant :=
  changes.foldl (fun g c => (nextGrant g c).getD g) start

/-- Once ended, no sequence of commands gives the representation back. -/
@[rule "BO-36"]
theorem ended_is_final (before after : List Change) (start : Grant) (h : grantAfter start before = .revoked) :
    grantAfter start (before ++ after) = .revoked := by
  unfold grantAfter at h ⊢
  rw [List.foldl_append, h]
  induction after with
  | nil => rfl
  | cons c rest ih => cases c <;> exact ih

/-- A suspension ends only by a reactivation or by the end of the representation. -/
@[rule "BO-36"]
theorem a_suspension_stays_until_somebody_lifts_it (changes : List Change)
    (none_ : ∀ c ∈ changes, c ≠ .reactivate ∧ c ≠ .finish) : grantAfter .suspended changes = .suspended := by
  unfold grantAfter
  induction changes with
  | nil => rfl
  | cons c rest ih =>
    have others := ih fun x m => none_ x (List.mem_cons_of_mem _ m)
    have ⟨a, b⟩ := none_ c List.mem_cons_self
    cases c <;> first | exact others | contradiction

/-! ### A moderation case (B-BR-BO-21, B-BR-BO-23) -/

inductive Case | opened | inReview | resolved | rejected
  deriving DecidableEq, Repr

namespace Case
def all : List Case := [opened, inReview, resolved, rejected]
def code : Case → String
  | opened => "OPEN" | inReview => "IN_REVIEW" | resolved => "RESOLVED" | rejected => "REJECTED"
def closed : Case → Bool | resolved | rejected => true | _ => false
end Case

inductive Act | review | invalidate | block | resolve | dismiss
  deriving DecidableEq, Repr

namespace Act
def all : List Act := [review, invalidate, block, resolve, dismiss]
def code : Act → String
  | review => "REVIEW" | invalidate => "INVALIDATE" | block => "BLOCK" | resolve => "RESOLVE" | dismiss => "DISMISS"
end Act

/-- What was reported. -/
inductive Target
  | observation | dispute | evidence | comment | contribution | qualityReport | forumPost | forumComment
  | driverPhoto | chargingObservation | contributor | stationClaim | communityAccount
  deriving DecidableEq, Repr

namespace Target
def all : List Target :=
  [observation, dispute, evidence, comment, contribution, qualityReport, forumPost, forumComment, driverPhoto,
    chargingObservation, contributor, stationClaim, communityAccount]
def code : Target → String
  | observation => "OBSERVATION" | dispute => "DISPUTE" | evidence => "EVIDENCE" | comment => "COMMENT"
  | contribution => "CONTRIBUTION" | qualityReport => "QUALITY_REPORT" | forumPost => "FORUM_POST"
  | forumComment => "FORUM_COMMENT" | driverPhoto => "DRIVER_PHOTO"
  | chargingObservation => "CHARGING_OBSERVATION" | contributor => "CONTRIBUTOR"
  | stationClaim => "STATION_CLAIM" | communityAccount => "COMMUNITY_ACCOUNT"
end Target

/-- `domain.NextStatus`. -/
def nextCase : Case → Act → Option Case
  | .resolved, _ | .rejected, _ => none
  | .opened, .review => some .inReview
  | .inReview, .review => none
  | _, .dismiss => some .rejected
  | _, _ => some .resolved

/-- `domain.AllowedForTarget`. -/
def fits : Act → Target → Bool
  | .invalidate, t => t ≠ .contributor ∧ t ≠ .stationClaim ∧ t ≠ .communityAccount
  | .block, t => t = .contributor
  | _, _ => true

/-- `allowedActions`: what this person may do with the case now. -/
def actions (decides blocks : Bool) (c : Case) (t : Target) : List Act :=
  Act.all.filter fun a => (nextCase c a).isSome && fits a t && (if a = .block then blocks else decides)

/-- Blocking is offered only with its own power and only for a person: deciding is not enough. -/
@[rule "BO-21"]
theorem blocking_needs_its_own_power (decides blocks : Bool) (c : Case) (t : Target)
    (h : .block ∈ actions decides blocks c t) : blocks = true ∧ t = .contributor := by
  simp only [actions, List.mem_filter, ite_true, Bool.and_eq_true] at h
  exact ⟨h.2.2, by simpa [fits] using h.2.1.2⟩

/-- Who only blocks decides nothing else. -/
@[rule "BO-21"]
theorem the_power_to_block_decides_nothing_else (c : Case) (t : Target) (a : Act)
    (h : a ∈ actions false true c t) : a = .block := by
  simp only [actions, List.mem_filter, Bool.and_eq_true] at h
  have last := h.2.2
  split at last
  · assumption
  · cases last

/-- How many decisions of a sequence were accepted as the closing one, and the state they leave. -/
def closings : Case → List Act → Nat
  | _, [] => 0
  | c, a :: rest =>
    match nextCase c a with
    | some next => (if next.closed then 1 else 0) + closings next rest
    | none => closings c rest

theorem closed_stays (c : Case) (h : c.closed = true) (acts : List Act) : closings c acts = 0 := by
  induction acts with
  | nil => rfl
  | cons a rest ih => cases c <;> first | (cases h; done) | (unfold closings; exact ih)

/-- However many people decide, one decision closes the case and every later one is refused. -/
@[rule "BO-23"]
theorem one_decision_closes_a_case (c : Case) (acts : List Act) : closings c acts ≤ 1 := by
  induction acts generalizing c with
  | nil => exact Nat.zero_le 1
  | cons a rest ih =>
    unfold closings
    split
    · rename_i next _
      by_cases shut : next.closed = true
      · rw [closed_stays next shut rest]; simp [shut]
      · have := ih next; simp [shut]; exact this
    · exact ih c

/-- A closed case offers no button. -/
@[rule "BO-23"]
theorem a_closed_case_offers_nothing (decides blocks : Bool) (c : Case) (t : Target) (h : c.closed = true) :
    actions decides blocks c t = [] := by
  apply List.filter_eq_nil_iff.mpr
  intro a _
  cases c <;> first | cases h; done | simp [nextCase]

/-! ### Cases for the code -/

def company : Option Nat → String | none => "" | some n => s!"1122233300{n}"

def claimJson (f : Facts) : List (String × Json) :=
  [("state", f.state.code), ("own", f.own), ("active", f.active), ("documents", f.documents),
    ("requested", company f.requested), ("registered", company f.registered)]

def good : Facts := ⟨.inReview, false, true, true, true, true, 1, some 1081, some 1081⟩

/-- One change at a time to a request that would be approved, and some together. -/
def facts : List Facts :=
  (Claim.all.map fun s => { good with state := s }) ++
  [{ good with own := true }, { good with active := false }, { good with documents := 0 },
    { good with documents := 6 }, { good with requested := none }, { good with registered := none },
    { good with requested := none, registered := none }, { good with registered := some 2050 },
    { good with own := true, state := .denied }, { good with own := true, documents := 0 },
    { good with active := false, documents := 0 }, { good with documents := 0, registered := none }]

def checkCases : Array Json :=
  let checks :=
    [(true, true, true), (false, true, true), (true, false, true), (true, true, false), (false, false, false)]
  ([Decision.approve, .deny, .ask, .unknown].flatMap fun d => facts.flatMap fun f =>
    (if d = .approve then checks else [(true, true, true), (false, false, false)]).map fun (i, a, r) =>
      vector (Json.mkObj ([("decision", (d.code : Json)), ("identity", i), ("authority", a), ("registry", r)] ++
          claimJson f))
        (check d { f with identity := i, authority := a, registry := r }).code).toArray

def offeredCases : Array Json :=
  (([true, false] : List Bool).flatMap fun d => facts.map fun f =>
    vector (Json.mkObj ([("decides", toJson d)] ++ claimJson f)) (toJson ((offered d f).map Decision.code))).toArray

def grantCases : Array Json :=
  (Grant.all.flatMap fun g => Change.all.map fun c =>
    vector (Json.mkObj [("from", g.code), ("change", c.code)]) (((nextGrant g c).map Grant.code).getD "")).toArray

def actionCases : Array Json :=
  ([(true, true), (true, false), (false, true), (false, false)].flatMap fun (decides, blocks) =>
    Case.all.flatMap fun c => Target.all.map fun t =>
      vector (Json.mkObj [("decides", decides), ("blocks", blocks), ("status", c.code), ("target", t.code)])
        (toJson ((actions decides blocks c t).map Act.code))).toArray

def moveCases : Array Json :=
  (Case.all.flatMap fun c => Act.all.map fun a =>
    vector (Json.mkObj [("from", c.code), ("action", a.code)]) (((nextCase c a).map Case.code).getD "")).toArray

def vectors : List Vectors :=
  [ ⟨"backoffice/claim-decision", ["BO-33", "BO-35"], checkCases⟩,
    ⟨"backoffice/claim-buttons", ["BO-35"], offeredCases⟩,
    ⟨"backoffice/representation", ["BO-36"], grantCases⟩,
    ⟨"backoffice/case-actions", ["BO-21", "BO-23"], actionCases⟩,
    ⟨"backoffice/case-move", ["BO-23"], moveCases⟩ ]

end Abastevo.BackofficeReview
