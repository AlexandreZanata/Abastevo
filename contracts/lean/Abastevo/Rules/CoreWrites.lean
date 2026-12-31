import Abastevo.Kernel.Contract

/-! A signed write and what becomes of it (`docs/backend/domain-model.md`): repeated requests (B-BR-005), the photo of
a price (B-BR-010), the place (B-BR-014), the moderation (B-BR-012) and the answer of a stored price (B-BR-008). -/

namespace Abastevo.CoreWrites

open Lean

/-! ### Repeated requests (B-BR-005) -/

inductive Action | execute | replay | conflict | reserve
  deriving DecidableEq, Repr

def Action.code : Action → String
  | execute => "execute" | replay => "replay" | conflict => "conflict" | reserve => "reserve"

/-- `application.Decide`. -/
def decideRetry (found completed expired sameHash : Bool) : Action :=
  if !found then .execute else if expired || !completed then .reserve else if !sameHash then .conflict else .replay

/-- What is kept for one key: the digest of the body and whether the write finished. -/
structure Attempt where
  body : Nat
  completed : Bool
  expires : Nat

structure Request where
  body : Nat
  now : Nat
  /-- The process can stop in the middle of the write. -/
  finishes : Bool

/-- One request with this key. The number counts the writes that happened. -/
def serve (life : Nat) (s : Option Attempt × Nat) (r : Request) : Option Attempt × Nat :=
  let action := match s.1 with
    | none => decideRetry false false false false
    | some a => decideRetry true a.completed (decide (a.expires ≤ r.now)) (decide (a.body = r.body))
  match action with
  | .execute | .reserve => (some ⟨r.body, r.finishes, r.now + life⟩, s.2 + if r.finishes then 1 else 0)
  | .replay | .conflict => s

/-- After the write finished, no number of retries, in any order and with any body, writes again while the answer
is kept. -/
@[rule "B-BR-005"]
theorem a_finished_write_is_never_repeated (life : Nat) (a : Attempt) (writes : Nat) (done : a.completed = true)
    (later : List Request) (kept : ∀ r ∈ later, r.now < a.expires) :
    later.foldl (serve life) (some a, writes) = (some a, writes) := by
  induction later with
  | nil => rfl
  | cons r rest ih =>
    have alive : ¬ a.expires ≤ r.now := by have := kept r (by simp); omega
    have same : serve life (some a, writes) r = (some a, writes) := by
      by_cases body : a.body = r.body <;> simp [serve, decideRetry, done, alive, body]
    rw [List.foldl_cons, same]
    exact ih fun q inside => kept q (by simp [inside])

/-- The kept answer goes only to the same body; another body with the same key is a conflict. -/
@[rule "B-BR-005"]
theorem another_body_never_gets_the_answer (completed expired same : Bool)
    (h : decideRetry true completed expired same = .replay) : same = true ∧ completed = true ∧ expired = false := by
  cases completed <;> cases expired <;> cases same <;> simp_all [decideRetry]

/-! ### The checks of one received price (B-BR-010). Times are minutes. -/

inductive Link | none | self | own | foreign
  deriving DecidableEq, Repr

def Link.code : Link → String
  | none => "" | self => "self" | own => "own" | foreign => "foreign"

/-- The photo that a price names. -/
structure Photo where
  found : Bool
  ready : Bool
  mine : Bool
  /-- When the copy is deleted, 0 when it is not known. -/
  expires : Nat
  /-- It already belongs to another price. -/
  taken : Bool
  deriving DecidableEq

structure Received where
  now : Nat
  received : Nat
  blocked : Bool
  station : Bool
  link : Link
  photo : Option Photo

inductive Outcome | admitted | waiting | rejected (reason : String)
  deriving DecidableEq

def day : Nat := 24 * 60

/-- `application.Validate`, from the first check to the last. -/
def validate (r : Received) : Outcome :=
  if r.blocked then .rejected "contributor-blocked"
  else if !r.station then .rejected "invalid-station"
  else if r.link = .self ∨ r.link = .foreign then .rejected "invalid-supersedes"
  else match r.photo with
    | none => .admitted
    | some p =>
      if p.expires ≠ 0 ∧ p.expires ≤ r.now then .rejected "evidence-timeout"
      else if !p.found || !p.ready then
        if r.received + day < r.now then .rejected "evidence-timeout" else .waiting
      else if !p.mine then .rejected "evidence-owner-mismatch"
      else if p.taken then .rejected "evidence-reused"
      else .admitted

/-- A photo supports a price only when the sender owns it, it is ready and it supports no other price. -/
@[rule "B-BR-010"]
theorem an_admitted_photo_is_owned_ready_and_free (r : Received) (p : Photo) (named : r.photo = some p)
    (ok : validate r = .admitted) :
    p.found = true ∧ p.ready = true ∧ p.mine = true ∧ p.taken = false ∧ (p.expires = 0 ∨ r.now < p.expires) := by
  unfold validate at ok
  rw [named] at ok
  simp only at ok
  repeat' split at ok
  all_goals simp_all
  omega

/-- A photo that does not come is waited for one day, not for ever. -/
@[rule "B-BR-010"]
theorem nothing_waits_more_than_a_day (r : Received) (wait : validate r = .waiting) : r.now ≤ r.received + day := by
  unfold validate at wait
  repeat' split at wait
  all_goals simp_all

/-! ### The place (B-BR-014). Distances are metres. -/

inductive Site | unknown | centroid | precise
  deriving DecidableEq, Repr

def Site.code : Site → String
  | unknown => "UNKNOWN" | centroid => "CENTROID" | precise => "PRECISE"

/-- `deriveProximity`: the band and what goes to the review. -/
def proximity (site : Site) (claim : Option (Int × Int)) : String × List String :=
  if site ≠ .precise then ("UNKNOWN", ["unknown-station-point"])
  else match claim with
    | none => ("UNKNOWN", ["missing-claim"])
    | some (accuracy, distance) =>
      if accuracy < 0 ∨ distance < 0 then ("UNKNOWN", ["missing-claim"])
      else
        let coarse := if 100 < accuracy then ["poor-gps-accuracy"] else []
        if 300 + accuracy < distance then ("FAR", coarse ++ ["far-from-station"]) else ("NEAR", coarse)

/-- Without a reviewed point, also with only the centre of the city, the answer is unknown whatever the phone says,
and the review is told. -/
@[rule "B-BR-014"]
theorem only_a_reviewed_point_places_a_station (site : Site) (claim : Option (Int × Int))
    (judged : (proximity site claim).1 ≠ "UNKNOWN") : site = .precise ∧ claim.isSome = true := by
  unfold proximity at judged
  repeat' split at judged
  all_goals simp_all

/-- "Near" is never said of a phone outside the tolerance and its own error. -/
@[rule "B-BR-014"]
theorem near_is_inside_the_tolerance (site : Site) (accuracy distance : Int)
    (near : (proximity site (some (accuracy, distance))).1 = "NEAR") : 0 ≤ distance ∧ distance ≤ 300 + accuracy := by
  unfold proximity at near
  simp only at near
  repeat' split at near
  all_goals simp_all
  all_goals omega

/-! ### Moderation (B-BR-012) -/

inductive Deed | review | invalidate | block | resolve | dismiss | unknown
  deriving DecidableEq, Repr

def Deed.code : Deed → String
  | review => "REVIEW" | invalidate => "INVALIDATE" | block => "BLOCK" | resolve => "RESOLVE" | dismiss => "DISMISS"
  | unknown => "ERASE"

def Deed.all : List Deed := [.review, .invalidate, .block, .resolve, .dismiss, .unknown]

inductive Target
  | observation | dispute | contributor | evidence | comment | stationClaim | contribution | qualityReport
  | forumPost | forumComment | communityAccount | driverPhoto | chargingObservation
  deriving DecidableEq, Repr

def Target.code : Target → String
  | observation => "OBSERVATION" | dispute => "DISPUTE" | contributor => "CONTRIBUTOR" | evidence => "EVIDENCE"
  | comment => "COMMENT" | stationClaim => "STATION_CLAIM" | contribution => "CONTRIBUTION"
  | qualityReport => "QUALITY_REPORT" | forumPost => "FORUM_POST" | forumComment => "FORUM_COMMENT"
  | communityAccount => "COMMUNITY_ACCOUNT" | driverPhoto => "DRIVER_PHOTO"
  | chargingObservation => "CHARGING_OBSERVATION"

def Target.all : List Target :=
  [ .observation, .dispute, .contributor, .evidence, .comment, .stationClaim, .contribution, .qualityReport,
    .forumPost, .forumComment, .communityAccount, .driverPhoto, .chargingObservation ]

inductive Status | open | inReview | resolved | rejected
  deriving DecidableEq, Repr

def Status.code : Status → String
  | .open => "OPEN" | .inReview => "IN_REVIEW" | .resolved => "RESOLVED" | .rejected => "REJECTED"

def Status.all : List Status := [.open, .inReview, .resolved, .rejected]
def Status.closed : Status → Bool | .resolved | .rejected => true | _ => false

/-- `domain.AllowedForTarget`. -/
def allowed : Deed → Target → Bool
  | .invalidate, .contributor | .invalidate, .stationClaim | .invalidate, .communityAccount => false
  | .invalidate, _ => true
  | .block, t => decide (t = .contributor)
  | .unknown, _ => false
  | _, _ => true

/-- `domain.NextStatus`. -/
def next : Deed → Status → Except String Status
  | _, .resolved | _, .rejected => .error "closed"
  | .review, .open => .ok .inReview
  | .review, .inReview => .error "transition"
  | .invalidate, _ | .block, _ | .resolve, _ => .ok .resolved
  | .dismiss, _ => .ok .rejected
  | .unknown, _ => .error "unknown-action"

/-- `actionJob`: the work that follows, and nothing when no worker reads it. -/
def job (d : Deed) (t : Target) : String :=
  match t, d with
  | .qualityReport, _ => "quality-report-reviewed"
  | .forumPost, _ | .forumComment, _ => "forum-moderation-applied"
  | .observation, .invalidate | .contribution, .invalidate => "community-consensus"
  | .contributor, .block => "trust-affected-recompute"
  | _, _ => ""

def maxReason : Nat := 200

/-- `application.Act`: the new status and the job, or the reason of the refusal. -/
def act (operator : Bool) (reason : Nat) (d : Deed) (t : Target) (s : Status) : Except String (Status × String) :=
  if !operator then .error "unauthorized"
  else if d = .unknown then .error "unknown-action"
  else if reason = 0 ∨ maxReason < reason then .error "bad-reason"
  else if !allowed d t then .error "forbidden"
  else match next d s with
    | .error e => .error e
    | .ok to => .ok (to, job d t)

/-- Every decision that changes something has its operator and its reason. -/
@[rule "B-BR-012"]
theorem a_decision_has_its_operator_and_reason (operator : Bool) (reason : Nat) (d : Deed) (t : Target) (s : Status)
    (r : Status × String) (h : act operator reason d t s = .ok r) :
    operator = true ∧ 1 ≤ reason ∧ reason ≤ maxReason := by
  unfold act at h
  repeat' split at h
  all_goals simp_all
  all_goals omega

/-- One case under any decisions of any operators. -/
def decided (t : Target) (s : Status) (all : List (Bool × Nat × Deed)) : Status :=
  all.foldl (fun s (operator, reason, d) => match act operator reason d t s with | .ok r => r.1 | .error _ => s) s

/-- A closed case stays closed as it was: an appeal is a new case. -/
@[rule "B-BR-012"]
theorem a_closed_case_never_changes (t : Target) (s : Status) (closed : s.closed = true)
    (all : List (Bool × Nat × Deed)) : decided t s all = s := by
  have refused : ∀ d, ∃ e, next d s = .error e := by
    intro d; cases s <;> cases d <;> simp_all [Status.closed, next]
  induction all with
  | nil => rfl
  | cons one rest ih =>
    obtain ⟨operator, reason, d⟩ := one
    have stopped : ∃ e, act operator reason d t s = .error e := by
      obtain ⟨e, bad⟩ := refused d
      simp only [act, bad]
      repeat (split; · exact ⟨_, rfl⟩)
      exact ⟨_, rfl⟩
    have same : (match act operator reason d t s with | .ok r => r.1 | .error _ => s) = s := by
      obtain ⟨e, bad⟩ := stopped; rw [bad]
    unfold decided at ih ⊢
    rw [List.foldl_cons]; simp only [same]; exact ih

/-- Triage and closure leave only the audit row, except for the two reports whose author is told. -/
@[rule "B-BR-012"]
theorem a_decision_without_effect_queues_nothing (d : Deed) (t : Target)
    (quiet : d = .review ∨ d = .resolve ∨ d = .dismiss)
    (other : t ≠ .qualityReport ∧ t ≠ .forumPost ∧ t ≠ .forumComment) : job d t = "" := by
  rcases quiet with rfl | rfl | rfl <;> cases t <;> simp_all [job]

/-- A price or a person that loses its place always leaves work behind, and only a person can be blocked. -/
@[rule "B-BR-012"]
theorem lost_eligibility_is_always_recalculated (operator : Bool) (reason : Nat) (d : Deed) (t : Target) (s : Status)
    (r : Status × String) (h : act operator reason d t s = .ok r) :
    (d = .block → t = .contributor ∧ r.2 = "trust-affected-recompute") ∧
    (d = .invalidate ∧ (t = .observation ∨ t = .contribution) → r.2 = "community-consensus") := by
  unfold act at h
  repeat' split at h
  all_goals simp only [reduceCtorEq, Except.ok.injEq] at h
  subst h
  rename_i permitted _ _ _
  refine ⟨?_, ?_⟩
  · rintro rfl
    have person : t = .contributor := by simpa [allowed] using permitted
    subst person; exact ⟨rfl, rfl⟩
  · rintro ⟨rfl, rfl | rfl⟩ <;> rfl

/-! ### The answer of a stored price (B-BR-008). Times are minutes. -/

structure Stored where
  availability : String
  confidence : String
  amount : Option Nat
  anchor : Option Nat
  expires : Option Nat

structure Shown where
  availability : String
  confidence : String
  freshness : String
  amount : Option Nat
  deriving DecidableEq

def expired (now : Nat) (s : Stored) : Bool := match s.expires with | some e => decide (e ≤ now) | none => false
def recent (now : Nat) (s : Stored) : Bool := match s.anchor with | some a => decide (now - a ≤ 6 * 60) | none => false

/-- `mapView`: what a reader gets now, whether the worker runs or not. -/
def view (now : Nat) (s : Stored) : Shown :=
  let freshness := match s.anchor with
    | none => "UNKNOWN"
    | some a => if now - a ≤ 6 * 60 then "FRESH" else if now - a ≤ 48 * 60 then "AGING" else "STALE"
  if expired now s then ⟨"UNKNOWN", "", "STALE", none⟩
  else
    ⟨s.availability, if s.confidence = "HIGH" ∧ recent now s = false then "MEDIUM" else s.confidence, freshness,
      s.amount⟩

/-- An expired price has no amount for any reader, so no list can rank it. -/
@[rule "B-BR-008"]
theorem an_expired_price_has_no_amount (now e : Nat) (s : Stored) (stored : s.expires = some e) (old : e ≤ now) :
    (view now s).amount = none ∧ (view now s).availability = "UNKNOWN" ∧ (view now s).freshness = "STALE" := by
  simp [view, expired, stored, old]

/-- High confidence ends six hours after the last observation, without waiting for the worker. -/
@[rule "B-BR-008"]
theorem high_confidence_is_recent (now : Nat) (s : Stored) (high : (view now s).confidence = "HIGH") :
    ∃ a, s.anchor = some a ∧ now ≤ a + 6 * 60 := by
  unfold view at high
  simp only at high
  split at high
  · simp at high
  · split at high
    · simp at high
    · rename_i fine
      have lately : recent now s = true := by
        cases r : recent now s with
        | true => rfl
        | false => exact absurd ⟨high, r⟩ fine
      unfold recent at lately
      split at lately
      · rename_i a seen
        exact ⟨a, seen, by have := of_decide_eq_true lately; omega⟩
      · simp at lately

/-! ### Cases for the code -/

def bools : List Bool := [false, true]

def retryCases : Array Json :=
  (bools.flatMap fun (found : Bool) => bools.flatMap fun (completed : Bool) => bools.flatMap fun (expired : Bool) =>
    bools.map fun (same : Bool) =>
    vector (Json.mkObj [("found", found), ("completed", completed), ("expired", expired), ("same", same)])
      (decideRetry found completed expired same).code).toArray

def Photo.json (p : Photo) : Json := Json.mkObj
  [("found", p.found), ("ready", p.ready), ("mine", p.mine), ("expires", p.expires), ("taken", p.taken)]

def Outcome.json : Outcome → Json
  | .admitted => Json.mkObj [("state", "VALIDATED"), ("jobs", 1)]
  | .waiting => Json.mkObj [("state", "VALIDATING"), ("jobs", 0)]
  | .rejected r => Json.mkObj [("state", "REJECTED"), ("reason", r), ("jobs", 0)]

def validateCase (r : Received) (site : Site) : Json :=
  vector (Json.mkObj <|
    [("now", toJson r.now), ("received", toJson r.received), ("blocked", toJson r.blocked),
      ("station", toJson r.station), ("link", Json.str r.link.code), ("site", Json.str site.code)] ++
      match r.photo with | some p => [("photo", p.json)] | none => [])
    (validate r).json

def validateCases : Array Json :=
  let sent := 10000
  let good : Received :=
    { now := sent + 10, received := sent, blocked := false, station := true, link := .none, photo := none }
  let photo : Photo := { found := true, ready := true, mine := true, expires := 0, taken := false }
  let sites := [Site.unknown, .centroid, .precise]
  let people := bools.flatMap fun blocked => bools.flatMap fun station =>
    [Link.none, .self, .own, .foreign].flatMap fun link => sites.map fun site =>
      validateCase { good with blocked, station, link } site
  let photos := bools.flatMap fun found => bools.flatMap fun ready => bools.flatMap fun mine =>
    bools.flatMap fun taken => [0, sent + 9, sent + 10, sent + 11].map fun expires =>
      validateCase { good with photo := some { found, ready, mine, taken, expires } } .precise
  let waits := [0, 1, day - 1, day, day + 1, 2 * day].flatMap fun age =>
    [ { photo with ready := false }, { photo with found := false, ready := false }, photo ].map fun p =>
      validateCase { good with now := sent + age, photo := some p } .centroid
  let order := [ { good with blocked := true, photo := some { photo with mine := false } },
    { good with link := .foreign, photo := some { photo with ready := false } } ].map fun r => validateCase r .precise
  (people ++ photos ++ waits ++ order).toArray

def proximityCases : Array Json :=
  ([Site.unknown, .centroid, .precise].flatMap fun site =>
    (none :: ([-1, 0, 50, 100, 101, 5000].flatMap fun (accuracy : Int) =>
      [-1, 0, 299 + accuracy, 300, 300 + accuracy, 301 + accuracy, 100000].map fun distance =>
        some (accuracy, distance))).map fun claim =>
        let (band, risks) := proximity site claim
        vector (Json.mkObj <| [("site", Json.str site.code)] ++ match claim with
            | some (a, d) => [("claim", Json.mkObj [("accuracy", a), ("distance", d)])] | none => [])
          (Json.mkObj [("band", band), ("risks", toJson risks)])).toArray

def actCase (operator : Bool) (reason : Nat) (d : Deed) (t : Target) (s : Status) : Json :=
  vector (Json.mkObj [("operator", operator), ("reason", reason), ("action", d.code), ("target", t.code),
      ("status", s.code)])
    (match act operator reason d t s with
      | .ok (to, work) => Json.mkObj [("status", to.code), ("job", work)]
      | .error e => Json.mkObj [("refused", e)])

def actCases : Array Json :=
  ((Deed.all.flatMap fun d => Target.all.flatMap fun t => Status.all.map fun s => actCase true 1 d t s) ++
    (bools.flatMap fun operator => [0, 1, maxReason, maxReason + 1].flatMap fun reason =>
      [Deed.review, .unknown].map fun d => actCase operator reason d .dispute .open)).toArray

def optional (key : String) : Option Nat → List (String × Json)
  | some n => [(key, toJson n)]
  | none => []

def viewCase (now : Nat) (s : Stored) : Json :=
  let v := view now s
  vector (Json.mkObj <| [("now", toJson now), ("availability", Json.str s.availability),
      ("confidence", Json.str s.confidence)] ++ optional "amount" s.amount ++ optional "anchor" s.anchor ++
      optional "expires" s.expires)
    (Json.mkObj <| [("availability", Json.str v.availability), ("confidence", Json.str v.confidence),
      ("freshness", Json.str v.freshness)] ++ optional "amount" v.amount)

def viewCases : Array Json :=
  let seen := 10000
  let ages := [0, 359, 360, 361, 2879, 2880, 2881]
  let kinds : List (String × String × Option Nat) :=
    [("AVAILABLE", "HIGH", some 5990), ("AVAILABLE", "MEDIUM", some 5990), ("AVAILABLE", "LOW", some 5990),
     ("DISPUTED", "", none), ("UNKNOWN", "", none)]
  (kinds.flatMap fun (availability, confidence, amount) =>
    (ages.flatMap fun age => [some (seen + 2880), some (seen + age), some (seen + age + 1), none].map fun expires =>
      viewCase (seen + age) { availability, confidence, amount, anchor := some seen, expires }) ++
    [viewCase seen { availability, confidence, amount, anchor := none, expires := none },
     viewCase seen { availability, confidence, amount, anchor := some (seen + 5), expires := some (seen + 2885) }]
    ).toArray

def vectors : List Vectors :=
  [ ⟨"core/idempotency", ["B-BR-005"], retryCases⟩,
    ⟨"core/validate-observation", ["B-BR-010", "B-BR-014"], validateCases⟩,
    ⟨"core/proximity", ["B-BR-014"], proximityCases⟩,
    ⟨"core/moderation-act", ["B-BR-012"], actCases⟩,
    ⟨"core/current-price", ["B-BR-008"], viewCases⟩ ]

end Abastevo.CoreWrites
