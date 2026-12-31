import Abastevo.Kernel.Contract
import Abastevo.Rules.BackofficeAccess

/-! Active defence: what each route is, what its answers say and which of them can be slowed down
(`docs/security/active-defense.md`, DEF-05 and DEF-06), and who opens its area of the back office (DEF-17). -/

namespace Abastevo.DefenseRoute

open Lean

/-- `http.Kind`. -/
inductive Kind
  | ignored | watched | read | record | proof | code | signUp | codeSignUp | write | webhook | entry
  deriving DecidableEq, Repr

namespace Kind
def all : List Kind := [ignored, watched, read, record, proof, code, signUp, codeSignUp, write, webhook, entry]
def text : Kind → String
  | ignored => "ignored" | watched => "watched" | read => "read" | record => "record" | proof => "proof"
  | code => "code" | signUp => "sign_up" | codeSignUp => "code_sign_up" | write => "write" | webhook => "webhook"
  | entry => "entry"
end Kind

inductive Group | none | reads | proofs
  deriving DecidableEq, Repr

def Group.text : Group → String | none => "none" | reads => "reads" | proofs => "proofs"

/-- `Kind.group`: what can be slowed down. -/
def group : Kind → Group
  | .read | .record => .reads
  | .proof | .code | .codeSignUp => .proofs
  | _ => .none

/-! ### The routes: `defenseKind` in `cmd/api`. A path is the list of its parts. -/

inductive Method | get | head | post | put | patch | delete | options
  deriving DecidableEq, Repr

def Method.text : Method → String
  | get => "GET" | head => "HEAD" | post => "POST" | put => "PUT" | patch => "PATCH" | delete => "DELETE"
  | options => "OPTIONS"

abbrev Path := List String

/-- Every route where somebody proves who it is: login, recovery, codes and invitations. -/
def identity : List Path :=
  [ ["v1", "accounts", "keys", "login"], ["v1", "accounts", "recovery"], ["v1", "accounts", "providers", "login"],
    ["v1", "accounts", "email", "consume"], ["v1", "org-access", "session", "login"],
    ["v1", "org-access", "invitations", "preview"], ["v1", "org-access", "invitations", "accept"],
    ["v1", "org-access", "invitations", "decline"], ["v1", "helpdesk", "web-sessions"],
    ["v1", "accounts", "email", "codes"], ["v1", "accounts", "keys", "signup"] ]

/-- `defenseRoutes`. -/
def posts : List (Path × Kind) :=
  [ (["v1", "accounts", "keys", "login"], .proof), (["v1", "accounts", "recovery"], .proof),
    (["v1", "accounts", "providers", "login"], .proof), (["v1", "accounts", "email", "consume"], .proof),
    (["v1", "org-access", "session", "login"], .proof), (["v1", "org-access", "invitations", "preview"], .proof),
    (["v1", "org-access", "invitations", "accept"], .proof), (["v1", "org-access", "invitations", "decline"], .proof),
    (["v1", "helpdesk", "web-sessions"], .proof), (["v1", "accounts", "email", "codes"], .code),
    (["v1", "accounts", "keys", "signup"], .codeSignUp), (["v1", "accounts", "keys"], .signUp),
    (["v1", "contributors"], .signUp), (["v1", "premium", "provider-notifications"], .webhook),
    (["v1", "premium", "app-store-notifications"], .webhook), (["v1", "admin", "session"], .entry),
    (["v1", "admin", "team", "accept"], .entry), (["v1", "usage", "web"], .watched),
    (["v1", "identity", "challenges"], .watched), (["v1", "accounts", "sessions", "refresh"], .watched) ]

/-- The path goes on after these parts. -/
def under (start path : Path) : Bool := start.isPrefixOf path && decide (start.length < path.length)
def endsWith (path : Path) (last : String) : Bool := path.getLast? = some last

/-- Areas with keys, sessions and limits of their own, and what is not the API. -/
def apart (path : Path) : Bool :=
  !under ["v1"] path || under ["v1", "admin"] path || under ["v1", "orgs"] path || under ["v1", "org-access"] path ||
    under ["v1", "data"] path || under ["v1", "developer"] path

def isWebhook (method : Method) (path : Path) : Bool :=
  path = ["v1", "premium", "ad-rewards", "verify"] || method = .post && endsWith path "webhook"

/-- Reads of an owner or by a signed address, and the live stream. -/
def ownRead (path : Path) : Bool :=
  path = ["v1", "contributors", "me", "observations"] || path = ["v1", "privacy", "training-consent"] ||
    under ["v1", "uploads"] path || under ["v1", "helpdesk"] path ||
    under ["v1", "observations"] path && !endsWith path "helpfulness" || endsWith path "stream"

def publicRead (path : Path) : Kind :=
  if path = ["v1", "stations", "nearby"] ∨ path = ["v1", "community", "drivers", "ranking"] ∨
      path = ["v1", "community", "drivers", "monthly"] then .read
  else if under ["v1", "stations"] path ∨ under ["v1", "charging", "places"] path ∨
      under ["v1", "community", "drivers"] path then .record
  else .read

def kind (method : Method) (path : Path) : Kind :=
  if under ["health"] path ∨ method = .options then .ignored
  else if isWebhook method path then .webhook
  else match (if method = .post then posts.lookup path else none) with
    | some k => k
    | none =>
      if apart path then .watched
      else if method ≠ .get ∧ method ≠ .head then .write
      else if ownRead path then .watched
      else publicRead path

theorem public_read_reads (path : Path) : group (publicRead path) = .reads := by
  unfold publicRead
  split
  · rfl
  · split <;> rfl

theorem listed {path : Path} {k : Kind} (h : posts.lookup path = some k) : (path, k) ∈ posts := by
  have go : ∀ l : List (Path × Kind), l.lookup path = some k → (path, k) ∈ l := by
    intro l
    induction l with
    | nil => intro h; simp at h
    | cons e rest ih =>
      intro h
      obtain ⟨p, q⟩ := e
      by_cases same : path = p
      · subst same; simp at h; simp [h]
      · have : (path == p) = false := by simpa using same
        rw [List.lookup_cons, this] at h
        exact List.mem_cons_of_mem _ (ih h)
  exact go posts h

/-- What can be slowed as a proof of identity is a post to one of eleven routes, and nothing else. -/
@[rule "DEF-05"]
theorem only_these_posts_are_proofs (method : Method) (path : Path) (slow : group (kind method path) = .proofs) :
    method = .post ∧ path ∈ identity := by
  unfold kind at slow
  split at slow
  · cases slow
  · split at slow
    · cases slow
    · split at slow
      · rename_i k found
        by_cases post : method = .post
        · rw [ite_eq_left post] at found
          have m := listed found
          refine ⟨post, ?_⟩
          simp only [posts, List.mem_cons, Prod.mk.injEq, List.not_mem_nil, or_false] at m
          rcases m with ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ |
            ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ |
            ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ <;>
              first | (cases slow; done) | simp [identity]
        · rw [ite_eq_right post] at found; cases found
      · split at slow
        · cases slow
        · split at slow
          · cases slow
          · split at slow
            · cases slow
            · rw [public_read_reads] at slow; cases slow

/-- What can be slowed as a read is a read of the public API without an owner. -/
@[rule "DEF-05" "DEF-06"]
theorem only_anonymous_public_reads_are_reads (method : Method) (path : Path)
    (slow : group (kind method path) = .reads) :
    (method = .get ∨ method = .head) ∧ apart path = false ∧ ownRead path = false ∧ isWebhook method path = false ∧
      under ["health"] path = false := by
  unfold kind at slow
  split at slow
  · cases slow
  · rename_i well
    split at slow
    · cases slow
    · rename_i hook
      split at slow
      · rename_i k found
        by_cases post : method = .post
        · rw [ite_eq_left post] at found
          have m := listed found
          simp only [posts, List.mem_cons, Prod.mk.injEq, List.not_mem_nil, or_false] at m
          rcases m with ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ |
            ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ |
            ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ <;> cases slow
        · rw [ite_eq_right post] at found; cases found
      · split at slow
        · cases slow
        · rename_i api
          split at slow
          · cases slow
          · rename_i reading
            split at slow
            · cases slow
            · rename_i own
              refine ⟨?_, by simpa using api, by simpa using own, by simpa using hook, ?_⟩
              rotate_left
              · simpa using (not_or.mp well).1
              cases method <;> simp_all

/-- Health, the backoffice, companies, the commercial API and every webhook are never slowed. The one exception inside
the company area is the entry of a person: login and invitation. -/
@[rule "DEF-06"]
theorem protected_areas_are_never_slowed (method : Method) (path : Path)
    (protected_ : under ["health"] path = true ∨ isWebhook method path = true ∨ under ["v1", "admin"] path = true ∨
      under ["v1", "orgs"] path = true ∨ under ["v1", "data"] path = true ∨ under ["v1", "developer"] path = true) :
    group (kind method path) = .none := by
  cases g : group (kind method path) with
  | none => rfl
  | reads =>
    have := only_anonymous_public_reads_are_reads method path g
    have area := this.2.1
    simp only [apart, Bool.or_eq_false_iff] at area
    simp_all
  | proofs =>
    exfalso
    have mine := (only_these_posts_are_proofs method path g).2
    have post := (only_these_posts_are_proofs method path g).1
    subst post
    simp only [identity, List.mem_cons, List.not_mem_nil, or_false] at mine
    rcases mine with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> revert protected_ <;> decide

/-- A signed change and the renewal of a session are never slowed. -/
@[rule "DEF-05" "DEF-06"]
theorem renewals_and_signed_writes_are_never_slowed :
    group (kind .post ["v1", "accounts", "sessions", "refresh"]) = .none ∧
    group (kind .post ["v1", "identity", "challenges"]) = .none ∧
    ∀ (method : Method) (path : Path), method ≠ .get → method ≠ .head → path ∉ identity →
      group (kind method path) = .none := by
  refine ⟨by decide, by decide, fun method path get head other => ?_⟩
  cases g : group (kind method path) with
  | none => rfl
  | reads => rcases (only_anonymous_public_reads_are_reads method path g).1 with h | h <;> contradiction
  | proofs => exact absurd (only_these_posts_are_proofs method path g).2 other

/-! ### What an answer says: `Kind.signals` -/

inductive Signal
  | read | recordRead | proofRefused | writeRefused | unknownRoute | roomFull | accountMade | webhookRefused
  | adminRefused | serverFailed
  deriving DecidableEq, Repr

namespace Signal
def all : List Signal := [read, recordRead, proofRefused, writeRefused, unknownRoute, roomFull, accountMade,
  webhookRefused, adminRefused, serverFailed]
/-- The position of the bit. -/
def bit : Signal → Nat
  | read => 0 | recordRead => 1 | proofRefused => 2 | writeRefused => 3 | unknownRoute => 4 | roomFull => 5
  | accountMade => 6 | webhookRefused => 7 | adminRefused => 8 | serverFailed => 9
end Signal

/-- A refusal for lack of room, inside the process only. -/
def full : Nat := 599
def good (status : Nat) : Bool := decide (200 ≤ status) && decide (status < 300)
def fault (status : Nat) : Bool := decide (500 ≤ status) && decide (status ≠ 503) && decide (status ≠ full)

def said (k : Kind) (status : Nat) : List Signal :=
  match k with
  | .ignored | .watched => []
  | .read => .read :: (if status = full then [.roomFull] else [])
  | .record => .read :: ((if status = 200 then [.recordRead] else []) ++ if status = full then [.roomFull] else [])
  | .proof => if [401, 403, 404, 429].contains status then [.proofRefused] else []
  | .code => (if [401, 403, 404, 429].contains status then [.proofRefused] else []) ++
      if good status then [.accountMade] else []
  | .signUp => if good status then [.accountMade] else []
  | .codeSignUp =>
    if good status then [.accountMade] else if [401, 403].contains status then [.proofRefused] else []
  | .write => if [400, 403, 413, 415, 422, 429].contains status then [.writeRefused] else []
  | .webhook => if 400 ≤ status ∧ status < 500 then [.webhookRefused] else []
  | .entry => if [401, 403, 429].contains status then [.adminRefused] else []

/-- `matched` says that the router knew the address. -/
def signals (k : Kind) (status : Nat) (matched : Bool) : List Signal :=
  if k = .ignored then []
  else if matched = false ∧ (status = 404 ∨ status = 405) then [.unknownRoute]
  else said k status ++ if fault status then [.serverFailed] else []

/-- Who is slowed is slowed for what it did: a count that slows reads takes only answers of public reads, and a count
that slows proofs only refused proofs. Errors, writes, webhooks and the backoffice add to none of them. -/
@[rule "DEF-05"]
theorem a_measure_answers_its_own_group (k : Kind) (status : Nat) (matched : Bool) :
    ((Signal.read ∈ signals k status matched ∨ Signal.recordRead ∈ signals k status matched) → group k = .reads) ∧
      (Signal.proofRefused ∈ signals k status matched → group k = .proofs) := by
  unfold signals
  split
  · simp
  · split
    · simp
    · cases k <;> simp only [said, group] <;> (repeat' split) <;> simp

/-- An honest client meets a conflict, something that expired or a part that is switched off: none counts against it. -/
@[rule "DEF-05"]
theorem an_honest_refusal_counts_nothing (k : Kind) (status : Nat) (h : status = 409 ∨ status = 410 ∨ status = 503)
    (not_a_webhook : k ≠ .webhook) (matched : Bool) :
    ∀ s ∈ signals k status matched, s = .read := by
  rcases h with rfl | rfl | rfl <;> cases k <;> cases matched <;> first | contradiction | decide

/-! ### The area of the back office: the table is the model of `BackofficeAccess` -/

/-- Every route of the defence opens to the owner and to nobody else: no set of powers replaces the owner's key. -/
@[rule "DEF-17"]
theorem only_the_owner_opens_the_defence (owner : Bool) (held : List BackofficeAccess.Power)
    (r : BackofficeAccess.Route) (h : r ∈ BackofficeAccess.routes) (a : r.area = "defense") :
    BackofficeAccess.allowed owner held r.need = owner := by
  have closed : ∀ r ∈ BackofficeAccess.routes, r.area = "defense" → r.need = .owner := by decide
  rw [closed r h a]; rfl

/-- And a route that somebody adds without saying who may use it opens to the owner only. -/
@[rule "DEF-17"]
theorem a_new_route_starts_as_the_owners (method pattern : String) (owner : Bool) (held : List BackofficeAccess.Power)
    (h : (BackofficeAccess.needOf method pattern).2 = false) :
    BackofficeAccess.allowed owner held (BackofficeAccess.needOf method pattern).1 = owner := by
  unfold BackofficeAccess.needOf at h ⊢
  split at h
  · cases h
  · rfl

/-! ### Cases for the code -/

def mask (signals : List Signal) : Nat := signals.foldl (fun n s => n + 2 ^ s.bit) 0

def signalCases : Array Json :=
  let statuses := [200, 201, 304, 400, 401, 403, 404, 405, 409, 410, 413, 415, 422, 429, 499, 500, 503, full]
  (Kind.all.flatMap fun k => statuses.flatMap fun (status : Nat) =>
      [true, false].map fun (matched : Bool) =>
        vector (Json.mkObj [("kind", k.text), ("status", status), ("matched", matched)])
          (Json.mkObj [("group", (group k).text),
            ("signals", mask (signals k status matched))])).toArray

def Path.text (p : Path) : String := "/" ++ "/".intercalate p

def routeCases : Array Json :=
  let paths : List Path := posts.map Prod.fst ++
    [ ["health", "live"], ["health"], ["healthy", "x"], ["v1", "premium", "ad-rewards", "verify"],
      ["v1", "payments", "stripe", "webhook"], ["v1", "orgs", "x", "webhook"], ["v1", "webhooks"], ["v1", "admin", "x"],
      ["v1", "admin"], ["v1", "administrators", "x"], ["v1", "orgs", "x", "stations"], ["v1", "orgs"],
      ["v1", "org-access", "x"],
      ["v1", "data", "x"], ["v1", "database"], ["v1", "developer", "keys"], ["v2", "stations", "x"], ["metrics"],
      ["v1"], ["v1", ""], ["v1", "contributors", "me", "observations"], ["v1", "contributors", "me"],
      ["v1", "privacy", "training-consent"], ["v1", "privacy", "x"], ["v1", "uploads", "x"], ["v1", "uploads"],
      ["v1", "helpdesk", "content", "x"], ["v1", "observations", "x"], ["v1", "observations", "x", "helpfulness"],
      ["v1", "observations"], ["v1", "forum", "posts", "x", "stream"], ["v1", "forum", "posts", "x"],
      ["v1", "stations", "nearby"], ["v1", "stations", "x"], ["v1", "stations", "x", "prices"], ["v1", "stations"],
      ["v1", "charging", "places", "x"], ["v1", "charging", "places"], ["v1", "community", "drivers", "ranking"],
      ["v1", "community", "drivers", "monthly"], ["v1", "community", "drivers", "x"], ["v1", "community", "drivers"] ]
  (paths.flatMap fun path => [Method.get, .post, .delete].map fun m => (m, path)) ++
    [(Method.head, ["v1", "stations", "x"]), (.put, ["v1", "stations", "x"]), (.patch, ["v1", "admin", "session"]),
      (.options, ["v1", "stations", "x"]), (.options, ["v1", "admin", "session"]), (.head, ["v1", "prices"])]
  |>.map (fun (m, path) => vector (Json.mkObj [("method", m.text), ("path", Path.text path)])
      (Json.str (kind m path).text)) |>.toArray

def vectors : List Vectors :=
  [⟨"defense/signals", ["DEF-05", "DEF-06"], signalCases⟩, ⟨"defense/route", ["DEF-05", "DEF-06"], routeCases⟩]

end Abastevo.DefenseRoute
