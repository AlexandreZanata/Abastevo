import Abastevo.Kernel.Contract

/-! Access: the order of the questions of every company request (`docs/enterprise/permissions.md`, 2 and 10). -/

namespace Abastevo.AccessGate

open Lean

inductive Membership | absent | invited | active | suspended | ended
  deriving DecidableEq, Repr

namespace Membership
def all : List Membership := [.absent, .invited, .active, .suspended, .ended]
def code : Membership → String
  | absent => "" | invited => "INVITED" | active => "ACTIVE" | suspended => "SUSPENDED" | ended => "ENDED"
end Membership

inductive Company | pendingSetup | active | suspended | archived | closed
  deriving DecidableEq, Repr

namespace Company
def all : List Company := [.pendingSetup, .active, .suspended, .archived, .closed]
def code : Company → String
  | pendingSetup => "PENDING_SETUP" | active => "ACTIVE" | suspended => "SUSPENDED" | archived => "ARCHIVED"
  | closed => "CLOSED"
end Company

inductive Effect
  | read | operationalWrite | configurationWrite | reduceAccess | regularizePlan | restore | retainedExport
  deriving DecidableEq, Repr

namespace Effect
def all : List Effect :=
  [.read, .operationalWrite, .configurationWrite, .reduceAccess, .regularizePlan, .restore, .retainedExport]
def code : Effect → String
  | read => "READ" | operationalWrite => "OPERATIONAL_WRITE" | configurationWrite => "CONFIGURATION_WRITE"
  | reduceAccess => "REDUCE_ACCESS" | regularizePlan => "REGULARIZE_PLAN" | restore => "RESTORE_ORGANIZATION"
  | retainedExport => "RETAINED_EXPORT"
end Effect

/-- The record, as the server finds it. -/
inductive Target | missing | foreign | outside | covered
  deriving DecidableEq, Repr

namespace Target
def all : List Target := [.missing, .foreign, .outside, .covered]
def code : Target → String
  | missing => "MISSING" | foreign => "FOREIGN" | outside => "OUTSIDE" | covered => "COVERED"
end Target

inductive Answer
  | allowed | unauthenticated | notFound | membershipSuspended | setupIncomplete | companySuspended
  | companyArchived | forbidden | recordNotFound | freshRequired | entitlementRequired | limitReached
  | selfApproval | periodLocked
  deriving DecidableEq, Repr

namespace Answer
def code : Answer → String
  | allowed => "ALLOWED" | unauthenticated => "UNAUTHENTICATED" | notFound => "NOT_FOUND"
  | membershipSuspended => "MEMBERSHIP_SUSPENDED" | setupIncomplete => "ORG_SETUP_INCOMPLETE"
  | companySuspended => "ORG_SUSPENDED" | companyArchived => "ORG_ARCHIVED" | forbidden => "FORBIDDEN"
  | recordNotFound => "RECORD_NOT_FOUND" | freshRequired => "FRESH_AUTH_REQUIRED"
  | entitlementRequired => "ENTITLEMENT_REQUIRED" | limitReached => "LIMIT_REACHED"
  | selfApproval => "SELF_APPROVAL" | periodLocked => "PERIOD_LOCKED"
end Answer

structure Request where
  signedIn : Bool := true
  membership : Membership := .active
  employed : Bool := true
  /-- A phone-only access that arrives from the browser. -/
  managedOnWeb : Bool := false
  company : Company := .active
  effect : Effect := .read
  /-- A live role of the person holds the right somewhere. -/
  right : Bool := true
  target : Target := .covered
  /-- What each later gate answers; `allowed` lets the request go on. -/
  proof : Answer := .allowed
  plan : Answer := .allowed
  record : Answer := .allowed
  deriving Repr

/-- `organizationAllows`. -/
def companyGate : Company → Effect → Answer
  | .active, _ => .allowed
  | .pendingSetup, .operationalWrite => .setupIncomplete
  | .pendingSetup, _ => .allowed
  | .suspended, .operationalWrite | .suspended, .configurationWrite | .suspended, .restore => .companySuspended
  | .suspended, _ => .allowed
  | .archived, .operationalWrite | .archived, .configurationWrite => .companyArchived
  | .archived, _ => .allowed
  | .closed, _ => .notFound

/-- The next question, only after a yes. -/
def Answer.then_ (first : Answer) (next : Answer) : Answer := if first = .allowed then next else first

def membershipGate (q : Request) : Answer :=
  match q.membership with
  | .suspended => .membershipSuspended
  | .absent | .invited | .ended => .notFound
  | .active => if q.employed && !q.managedOnWeb then .allowed else .notFound

def targetGate : Target → Answer
  | .missing | .foreign => .recordNotFound
  | .outside => .forbidden
  | .covered => .allowed

/-- `Authorization.Prepare` and then `Authorization.Complete`. -/
def gate (q : Request) : Answer :=
  (if q.signedIn then .allowed else .unauthenticated : Answer).then_ <|
  (membershipGate q).then_ <| (companyGate q.company q.effect).then_ <|
  (if q.right then .allowed else .forbidden : Answer).then_ <|
  (targetGate q.target).then_ <| q.proof.then_ <| q.plan.then_ q.record

theorem then_allowed (a b : Answer) : a.then_ b = .allowed ↔ a = .allowed ∧ b = .allowed := by
  unfold Answer.then_; split <;> simp_all

/-- Yes needs all four conditions, and they are enough: membership, role over the record, company and plan, record. -/
@[rule "BR-AUTH-001"]
theorem allowed_exactly_when_the_four_conditions_hold (q : Request) :
    gate q = .allowed ↔ q.signedIn = true
      ∧ (q.membership = .active ∧ q.employed = true ∧ q.managedOnWeb = false)
      ∧ (q.right = true ∧ q.target = .covered)
      ∧ (companyGate q.company q.effect = .allowed ∧ q.plan = .allowed)
      ∧ q.proof = .allowed ∧ q.record = .allowed := by
  have membership : membershipGate q = .allowed ↔
      q.membership = .active ∧ q.employed = true ∧ q.managedOnWeb = false := by
    unfold membershipGate; cases q.membership <;> simp
  have target : targetGate q.target = .allowed ↔ q.target = .covered := by cases q.target <;> simp [targetGate]
  simp only [gate, then_allowed, membership, target]
  cases q.signedIn <;> cases q.right <;> simp
  intros; constructor <;> intro h <;> simp_all

/-- Somebody without access to the company. -/
def Request.outsider (q : Request) : Prop :=
  q.membership = .absent ∨ q.membership = .invited ∨ q.membership = .ended

/-- Outsiders get one answer, so it tells nothing: not the state of the company, not whether the record exists. -/
@[rule "BR-AUTH-013" "BR-TEN-006"]
theorem outsiders_cannot_tell_two_requests_apart (q other : Request) (a : q.signedIn = true) (b : other.signedIn = true)
    (h : q.outsider) (h' : other.outsider) : gate q = gate other := by
  have same : ∀ r : Request, r.signedIn = true → r.outsider → gate r = .notFound := by
    intro r signed out
    rcases out with out | out | out <;> simp [gate, membershipGate, signed, out, Answer.then_]
  rw [same q a h, same other b h']

/-- A record of another company and a record that never existed have the same answer. -/
@[rule "BR-TEN-006"]
theorem another_companys_record_looks_like_no_record (q : Request) :
    gate { q with target := .foreign } = gate { q with target := .missing } := by
  simp [gate, targetGate, membershipGate]

/-- Without the right the answer comes before the record is read, so it cannot carry anything of it. -/
@[rule "BR-AUTH-013"]
theorem a_refusal_does_not_depend_on_the_record (q : Request) (h : q.right = false) (target : Target)
    (proof plan record : Answer) : gate { q with target, proof, plan, record } = gate q := by
  simp [gate, h, membershipGate, Answer.then_]

/-- No plan turns a refusal into a yes, and losing one takes away no role. -/
@[rule "BR-AUTH-009"]
theorem a_plan_never_gives_a_right (q : Request) (plan : Answer) (h : q.right = false) :
    gate { q with plan } = gate q := by
  simp [gate, h, membershipGate, Answer.then_]

/-- What the plan refuses is refused for the owner too, and only after every question about the person. -/
@[rule "BR-AUTH-009"]
theorem the_plan_is_asked_last_about_the_company (q : Request) (h : gate q = .entitlementRequired)
    (proof : q.proof = .allowed) (record : q.record = .allowed) :
    gate { q with plan := .allowed } = .allowed := by
  have membership : membershipGate q = .allowed ∨ membershipGate q = .membershipSuspended ∨
      membershipGate q = .notFound := by
    unfold membershipGate; cases q.membership <;> simp
    cases q.employed <;> cases q.managedOnWeb <;> simp
  have company : companyGate q.company q.effect ≠ .entitlementRequired := by
    cases q.company <;> cases q.effect <;> simp [companyGate]
  have same : membershipGate { q with plan := .allowed } = membershipGate q := rfl
  simp only [gate, same] at h ⊢
  cases s : q.signedIn <;> cases r : q.right <;> cases t : q.target <;>
    rcases membership with m | m | m <;>
    by_cases c : companyGate q.company q.effect = .allowed <;>
    simp_all [Answer.then_, targetGate]

/-- The suspension of the company takes away no right to what it already has: reading, exporting, taking an access away
and putting the plan in order answer, for everybody and for every record, what they answer in a company in use. -/
@[rule "BR-ORG-030" "B-BR-EMP-70"]
theorem a_suspended_company_keeps_what_is_not_new_work (q : Request) (effect : Effect)
    (kept : effect = .read ∨ effect = .retainedExport ∨ effect = .reduceAccess ∨ effect = .regularizePlan) :
    gate { q with company := .suspended, effect } = gate { q with company := .active, effect } := by
  rcases kept with rfl | rfl | rfl | rfl <;> rfl

/-- New work and new settings are never served in a suspended company, whatever the role, the plan and the sign-in, and
a current member hears that the suspension is the reason. -/
@[rule "BR-ORG-030" "B-BR-EMP-70"]
theorem a_suspended_company_takes_no_new_work (q : Request) (effect : Effect)
    (work : effect = .operationalWrite ∨ effect = .configurationWrite) :
    gate { q with company := .suspended, effect } ≠ .allowed ∧
      (q.signedIn = true → q.membership = .active ∧ q.employed = true ∧ q.managedOnWeb = false →
        gate { q with company := .suspended, effect } = .companySuspended) := by
  constructor
  · intro yes
    have := ((allowed_exactly_when_the_four_conditions_hold _).mp yes).2.2.2.1.1
    rcases work with rfl | rfl <;> simp [companyGate] at this
  · intro signed member
    rcases work with rfl | rfl <;> simp [gate, membershipGate, signed, member, companyGate, Answer.then_]

/-! ### Sensitive acts need a recent sign-in (BR-AUTH-010). Times are seconds. -/

def window : Nat := 15 * 60

/-- `companysession` `domain.Fresh`; zero is "never signed in". -/
def fresh (signedInAt now : Nat) : Bool :=
  signedInAt != 0 && decide (signedInAt ≤ now) && decide (now < signedInAt + window)

/-- The rights over roles, ownership, credentials, keys, full exports and the life of the company. -/
def sensitive : List String :=
  ["auth.role.assign", "auth.delegation.manage", "org.ownership.transfer", "org.ownership.respond",
   "idn.invitation.manage", "idn.credential.manage", "idn.membership.manage", "data.key.manage", "rpt.export.run",
   "org.lifecycle.manage", "org.group.manage"]

/-- `Policy.Validate`: a route of a sensitive right that does not ask for a recent sign-in is not served. -/
def policyServes (permission : String) (asksFresh : Bool) : Bool := !sensitive.contains permission || asksFresh

/-- The whole path of one request: the route's own policy, then the gates with the age of the session. -/
def serve (permission : String) (asksFresh : Bool) (signedInAt now : Nat) (q : Request) : Option Answer :=
  if policyServes permission asksFresh then
    some (gate { q with proof := if asksFresh && !fresh signedInAt now then .freshRequired else q.proof })
  else none

/-- No route of a sensitive right does its work with a sign-in of 15 minutes or more, however it was written. -/
@[rule "BR-AUTH-010"]
theorem a_sensitive_act_never_happens_with_an_old_sign_in (permission : String) (asksFresh : Bool)
    (signedInAt now : Nat) (q : Request) (kind : permission ∈ sensitive) (old : signedInAt + 15 * 60 ≤ now) :
    serve permission asksFresh signedInAt now q ≠ some .allowed := by
  have stale : fresh signedInAt now = false := by
    simp only [fresh, window, Bool.and_eq_false_iff]
    exact Or.inr (decide_eq_false (by omega))
  unfold serve policyServes
  cases asksFresh with
  | false => simp [kind]
  | true =>
    simp only [Bool.or_true, ↓reduceIte, stale, Bool.not_false, Bool.and_self, ne_eq, Option.some.injEq]
    intro h
    have := (allowed_exactly_when_the_four_conditions_hold _).mp h
    simp at this

/-- A sign-in with a date in the future is not a recent one. -/
@[rule "BR-AUTH-010"]
theorem a_future_sign_in_is_not_fresh (signedInAt now : Nat) (h : fresh signedInAt now = true) :
    signedInAt ≤ now ∧ now - signedInAt < 15 * 60 := by
  simp only [fresh, window, Bool.and_eq_true] at h
  have early := of_decide_eq_true h.1.2
  have late := of_decide_eq_true h.2
  omega

/-! ### Cases -/

def Request.json (q : Request) : Json := Json.mkObj [
  ("signedIn", q.signedIn), ("membership", q.membership.code), ("employed", q.employed),
  ("managedOnWeb", q.managedOnWeb), ("company", q.company.code), ("effect", q.effect.code), ("right", q.right),
  ("target", q.target.code), ("proof", q.proof.code), ("plan", q.plan.code), ("record", q.record.code)]

def gateCase (q : Request) : Json := vector q.json (gate q).code

def gateCases : Array Json := Id.run do
  let mut out := #[]
  for membership in Membership.all do
    for company in Company.all do
      for effect in Effect.all do
        out := out.push (gateCase { membership, company, effect })
  for right in [true, false] do
    for target in Target.all do
      for proof in [Answer.allowed, .unauthenticated, .freshRequired] do
        for plan in [Answer.allowed, .entitlementRequired, .limitReached] do
          out := out.push (gateCase { right, target, proof, plan })
  for record in [Answer.selfApproval, .periodLocked, .recordNotFound] do
    for proof in [Answer.allowed, .freshRequired] do
      for plan in [Answer.allowed, .limitReached] do
        out := out.push (gateCase { proof, plan, record })
  for membership in Membership.all do
    for target in Target.all do
      out := out.push (gateCase { membership, target, right := false, plan := .limitReached })
    out := out.push (gateCase { membership, signedIn := false })
    out := out.push (gateCase { membership, employed := false })
    out := out.push (gateCase { membership, managedOnWeb := true })
  return out

def freshCases : Array Json := Id.run do
  let mut out := #[]
  for (signedInAt, now) in [(0, 5), (1000, 999), (1000, 1000), (1000, 1001), (1000, 1899), (1000, 1900), (1000, 1901),
      (1000, 90000)] do
    out := out.push (vector (Json.mkObj [("signedInAt", (signedInAt : Nat)), ("now", (now : Nat))])
      (toJson (fresh signedInAt now)))
  return out

def policyCases : Array Json :=
  ((sensitive ++ ["org.settings.read", "fleet.asset.manage", "audit.event.read", "doc.document.view_content",
    "org.settings.manage", "gps.location.read_live"]).flatMap fun (p : String) =>
    [true, false].map fun (asks : Bool) =>
    vector (Json.mkObj [("permission", p), ("asksFresh", asks)]) (toJson (policyServes p asks))).toArray

def vectors : List Vectors := [
  ⟨"access/gate", ["BR-AUTH-001", "BR-AUTH-009", "BR-AUTH-010", "BR-AUTH-013", "BR-TEN-006", "BR-ORG-030",
    "B-BR-EMP-70"], gateCases⟩,
  ⟨"access/fresh", ["BR-AUTH-010"], freshCases⟩,
  ⟨"access/fresh-policy", ["BR-AUTH-010"], policyCases⟩]

end Abastevo.AccessGate
