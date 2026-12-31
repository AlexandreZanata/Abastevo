import Abastevo.Kernel.Contract

/-! Contributors: what a person may write in the public profile and how a claim is decided
(`docs/product/admin-tiers.md` §4, CTB-03 to CTB-08 and CTB-12). Times are seconds. -/

namespace Abastevo.DefenseContributor

open Lean

def letter (c : Char) : Bool := (decide ('a' ≤ c) && decide (c ≤ 'z')) || (decide ('A' ≤ c) && decide (c ≤ 'Z'))
def digit (c : Char) : Bool := decide ('0' ≤ c) && decide (c ≤ '9')
def hex (c : Char) : Bool :=
  digit c || (decide ('a' ≤ c) && decide (c ≤ 'f')) || (decide ('A' ≤ c) && decide (c ≤ 'F'))
def sized (s : List Char) (least most : Nat) : Bool := decide (least ≤ s.length) && decide (s.length ≤ most)

def doubled : List Char → Bool
  | [] => false
  | c :: rest => (c == '-' && rest.head? == some '-') || doubled rest

/-- `domain.ValidGitHubLogin`. -/
def login (s : List Char) : Bool :=
  sized s 1 39 && s.head? != some '-' && s.getLast? != some '-' && !doubled s &&
    s.all fun c => letter c || digit c || c == '-'

theorem doubled_iff (s : List Char) : doubled s = true ↔ ∃ i, s[i]? = some '-' ∧ s[i + 1]? = some '-' := by
  induction s with
  | nil => simp [doubled]
  | cons c rest ih =>
    simp only [doubled, Bool.or_eq_true, Bool.and_eq_true, beq_iff_eq, ih]
    constructor
    · rintro (⟨rfl, h⟩ | ⟨i, h⟩)
      · exact ⟨0, rfl, by simpa [List.head?_eq_getElem?] using h⟩
      · exact ⟨i + 1, by simpa using h⟩
    · rintro ⟨i, h⟩
      cases i with
      | zero => exact Or.inl ⟨by simpa using h.1, by simpa [List.head?_eq_getElem?] using h.2⟩
      | succ i => exact Or.inr ⟨i, by simpa using h⟩

/-- A login has 1 to 39 letters, digits and hyphens, and no hyphen at an end or beside another. -/
@[rule "CTB-03"]
theorem a_login_follows_the_rule_of_github (s : List Char) : login s = true ↔
    (1 ≤ s.length ∧ s.length ≤ 39) ∧ (∀ c ∈ s, letter c = true ∨ digit c = true ∨ c = '-') ∧
      s.head? ≠ some '-' ∧ s.getLast? ≠ some '-' ∧ ∀ i, s[i]? = some '-' → s[i + 1]? ≠ some '-' := by
  have d : doubled s = false ↔ ∀ i, s[i]? = some '-' → s[i + 1]? ≠ some '-' := by
    rw [← Bool.not_eq_true, doubled_iff]; simp
  simp only [login, sized, Bool.and_eq_true, decide_eq_true_eq, bne_iff_ne, Bool.not_eq_true', List.all_eq_true,
    Bool.or_eq_true, beq_iff_eq, d, or_assoc]
  constructor
  · rintro ⟨⟨⟨⟨a, b⟩, c⟩, e⟩, f⟩; exact ⟨a, f, b, c, e⟩
  · rintro ⟨a, f, b, c, e⟩; exact ⟨⟨⟨⟨a, b⟩, c⟩, e⟩, f⟩

/-- `domain.ValidGistID`. -/
def gist (s : List Char) : Bool := sized s 1 64 && s.all hex

/-! ### Links -/

inductive Platform | github | gitlab | linkedin | x | instagram | youtube | bluesky | other
  deriving DecidableEq, Repr

def Platform.all : List Platform := [.github, .gitlab, .linkedin, .x, .instagram, .youtube, .bluesky, .other]

def Platform.text : Platform → String
  | github => "github" | gitlab => "gitlab" | linkedin => "linkedin" | x => "x" | instagram => "instagram"
  | youtube => "youtube" | bluesky => "bluesky" | other => "tiktok"

def Platform.address : Platform → String
  | github => "https://github.com/" | gitlab => "https://gitlab.com/" | linkedin => "https://www.linkedin.com/in/"
  | x => "https://x.com/" | instagram => "https://www.instagram.com/" | youtube => "https://www.youtube.com/@"
  | bluesky => "https://bsky.app/profile/" | other => ""

def handle (p : Platform) (h : List Char) : Bool :=
  let only (more : List Char) := h.all fun c => letter c || digit c || more.contains c
  match p with
  | .github => login h
  | .gitlab => sized h 2 255 && only ['_', '.', '-']
  | .linkedin => sized h 3 100 && only ['-']
  | .x => sized h 1 15 && only ['_']
  | .instagram => sized h 1 30 && only ['_', '.']
  | .youtube => sized h 3 30 && only ['_', '.', '-']
  | .bluesky =>
      sized h 3 253 && (h.all fun c => (decide ('a' ≤ c) && decide (c ≤ 'z')) || digit c || c == '.' || c == '-') &&
        h.contains '.'
  | .other => false

def fits (seen : List Platform) : List (Platform × List Char) → Bool
  | [] => true
  | (p, h) :: rest => handle p h && !seen.contains p && fits (p :: seen) rest

def url (l : Platform × List Char) : String := l.1.address ++ String.ofList l.2

/-- `domain.ValidateLinks` and then `domain.PublicLinks`: the addresses that other people see. -/
def links (l : List (Platform × List Char)) : Option (List String) :=
  if l.length ≤ 2 ∧ fits [] l = true then some (l.map url) else none

def plain (c : Char) : Bool := letter c || digit c || ['_', '.', '-'].contains c

theorem plain_handles (p : Platform) (h : List Char) (ok : handle p h = true) : ∀ c ∈ h, plain c = true := by
  intro c m
  have only (more : List Char) (sub : ∀ x ∈ more, x ∈ ['_', '.', '-'])
      (k : (h.all fun c => letter c || digit c || more.contains c) = true) : plain c = true := by
    have := List.all_eq_true.mp k c m
    simp only [Bool.or_eq_true, List.contains_iff_mem] at this
    simp only [plain, Bool.or_eq_true, List.contains_iff_mem]
    rcases this with t | t
    · exact Or.inl t
    · exact Or.inr (sub c t)
  cases p <;> simp only [handle, Bool.and_eq_true] at ok
  · rcases (a_login_follows_the_rule_of_github h |>.mp ok).2.1 c m with t | t | t <;> simp [plain, t]
  · exact only _ (by simp) ok.2
  · exact only _ (by simp) ok.2
  · exact only _ (by simp) ok.2
  · exact only _ (by simp) ok.2
  · exact only _ (by simp) ok.2
  · have t := List.all_eq_true.mp ok.1.2 c m
    simp only [Bool.or_eq_true, Bool.and_eq_true, beq_iff_eq] at t
    simp only [plain, letter, Bool.or_eq_true, Bool.and_eq_true, List.contains_iff_mem, List.mem_cons]
    rcases t with ((t | t) | t) | t
    · exact Or.inl (Or.inl (Or.inl t))
    · exact Or.inl (Or.inr t)
    · exact Or.inr (Or.inr (Or.inl t))
    · exact Or.inr (Or.inr (Or.inr (Or.inl t)))
  · cases ok

theorem fits_parts (l : List (Platform × List Char)) (seen : List Platform) (ok : fits seen l = true) :
    (∀ a ∈ l, handle a.1 a.2 = true ∧ a.1 ∉ seen) ∧ (l.map Prod.fst).Nodup := by
  induction l generalizing seen with
  | nil => simp
  | cons a rest ih =>
    obtain ⟨p, h⟩ := a
    simp only [fits, Bool.and_eq_true, Bool.not_eq_true', ← Bool.not_eq_true, List.contains_iff_mem] at ok
    have r := ih (p :: seen) ok.2
    refine ⟨fun a m => ?_, List.nodup_cons.mpr ⟨fun m => ?_, r.2⟩⟩
    · rcases List.mem_cons.mp m with rfl | m
      · exact ⟨ok.1.1, ok.1.2⟩
      · exact ⟨(r.1 a m).1, fun k => (r.1 a m).2 (List.mem_cons_of_mem _ k)⟩
    · obtain ⟨b, m, e⟩ := List.mem_map.mp m
      exact (r.1 b m).2 (by rw [e]; exact List.mem_cons_self)

/-- At most two links, one for each platform. Every address is one that the server wrote and a handle made of letters,
digits, `_`, `.` and `-`: no colon, slash or `@` of a person can lead to another place. -/
@[rule "CTB-08"]
theorem only_addresses_of_the_server (l : List (Platform × List Char)) (urls : List String) (ok : links l = some urls) :
    l.length ≤ 2 ∧ (l.map Prod.fst).Nodup ∧ .other ∉ l.map Prod.fst ∧
      urls = l.map (fun a => a.1.address ++ String.ofList a.2) ∧
      ∀ a ∈ l, handle a.1 a.2 = true ∧ ∀ c ∈ a.2, plain c = true ∧ c ≠ ':' ∧ c ≠ '/' ∧ c ≠ '@' := by
  unfold links at ok
  split at ok
  · rename_i h
    have r := fits_parts l [] h.2
    refine ⟨h.1, r.2, fun m => ?_, (Option.some.inj ok).symm, fun a m => ⟨(r.1 a m).1, fun c k => ?_⟩⟩
    · obtain ⟨b, m, e⟩ := List.mem_map.mp m
      have := (r.1 b m).1
      rw [e] at this; cases this
    · have t := plain_handles _ _ (r.1 a m).1 c k
      refine ⟨t, ?_, ?_, ?_⟩ <;> (rintro rfl; revert t; decide)
  · cases ok

/-! ### Saving the profile -/

inductive Visibility | absent | shown | hidden | unknown
  deriving DecidableEq, Repr

inductive Saved | invalid | forbidden | quota | hidden | shown
  deriving DecidableEq, Repr

structure Edit where
  name : Bool
  links : Bool
  visibility : Visibility
  consent : Bool
  /-- The account has `contributor.profile` now. -/
  capable : Bool
  /-- Saved in the last 24 hours. -/
  edits : Nat
  deriving Repr

/-- `Service.UpsertProfile`. -/
def save (e : Edit) : Saved :=
  if e.name = false ∨ e.links = false ∨ e.visibility = .unknown ∨ (e.visibility = .shown ∧ e.consent = false) then
    .invalid
  else if e.capable = false then .forbidden
  else if 10 ≤ e.edits then .quota
  else if e.visibility = .shown then .shown
  else .hidden

/-- Nobody appears without asking for it: a public profile needs the choice, the consent and the capability. -/
@[rule "CTB-08"]
theorem public_only_with_consent (e : Edit) (s : save e = .shown) :
    e.visibility = .shown ∧ e.consent = true ∧ e.capable = true ∧ e.name = true ∧ e.links = true := by
  unfold save at s
  split at s
  · cases s
  · rename_i a
    split at s
    · cases s
    · rename_i b
      split at s
      · cases s
      · split at s
        · rename_i v
          simp only [not_or, Bool.not_eq_false, not_and] at a b
          exact ⟨v, a.2.2.2 v, b, a.1, a.2.1⟩
        · cases s

/-- Ten edits in a day and no more, for a good profile too. -/
@[rule "CTB-12"]
theorem ten_edits_a_day (e : Edit) (s : save e = .shown ∨ save e = .hidden) : e.edits < 10 := by
  rcases Nat.lt_or_ge e.edits 10 with h | h
  · exact h
  · exfalso
    unfold save at s
    simp only [h, ite_true] at s
    split at s
    · simp at s
    · split at s <;> simp at s

/-! ### A claim -/

inductive State | pending | approved | rejected | withdrawn | expired
  deriving DecidableEq, Repr

def State.all : List State := [.pending, .approved, .rejected, .withdrawn, .expired]
def State.text : State → String
  | pending => "PENDING" | approved => "APPROVED" | rejected => "REJECTED" | withdrawn => "WITHDRAWN"
  | expired => "EXPIRED"

structure Claim where
  state : State := .pending
  /-- Seconds until the end. -/
  left : Int := 3600
  verified : Bool := false
  deriving DecidableEq, Repr

def Claim.open (c : Claim) : Bool := decide (c.state = .pending) && decide (0 < c.left)

inductive Opened | invalid | replayed | conflict | quota | created
  deriving DecidableEq, Repr

/-- `Service.CreateClaim`. `before` is the login that the same operation asked for already. -/
def create (name : List Char) (before : Option (List Char)) (day : Nat) (another : Bool) : Opened :=
  if login name = false then .invalid
  else match before with
    | some b => if b = name then .replayed else .conflict
    | none => if 3 ≤ day then .quota else if another = true then .conflict else .created

/-- One open claim and three in 24 hours: a new one needs a good login, no other one open and at most two before. -/
@[rule "CTB-03"]
theorem one_open_claim_and_three_a_day (name : List Char) (before : Option (List Char)) (day : Nat) (another : Bool)
    (h : create name before day another = .created) :
    login name = true ∧ before = none ∧ day + 1 ≤ 3 ∧ another = false := by
  unfold create at h
  split at h
  · cases h
  · rename_i a
    split at h
    · split at h <;> cases h
    · split at h
      · cases h
      · split at h
        · cases h
        · rename_i c d
          exact ⟨by simpa using a, rfl, by omega, by simpa using d⟩

/-- What GitHub says about a gist. -/
structure Gist where
  owner : List Char
  /-- For each file, whether the code of the claim is in it. -/
  files : List Bool
  deriving Repr

inductive Proof | invalid | notFound | closed | unverified | verified
  deriving DecidableEq, Repr

/-- `Service.SetClaimProof`: the answer and whether GitHub was asked. -/
def prove (c : Claim) (own : Bool) (name id : List Char) (answer : Option Gist) : Proof × Bool :=
  if gist id = false then (.invalid, false)
  else if own = false then (.notFound, false)
  else if c.open = false then (.closed, false)
  else match answer with
    | none => (.unverified, true)
    | some g => (if g.owner = name ∧ true ∈ g.files then .verified else .unverified, true)

/-- A proof is verified only by an open claim of the same person, a gist of the claimed login and the code inside. -/
@[rule "CTB-04"]
theorem verified_only_by_the_owner_and_the_code (c : Claim) (own : Bool) (name id : List Char) (answer : Option Gist) :
    (prove c own name id answer).1 = .verified ↔ gist id = true ∧ own = true ∧ c.open = true ∧
      ∃ g, answer = some g ∧ g.owner = name ∧ true ∈ g.files := by
  unfold prove
  cases gist id <;> cases own <;> cases c.open <;> simp
  cases answer with
  | none => simp
  | some g => simp

/-- Text that is not 1 to 64 hexadecimal digits never reaches GitHub, so an identifier cannot name another path. -/
@[rule "CTB-04"]
theorem only_a_gist_is_a_question (c : Claim) (own : Bool) (name id : List Char) (answer : Option Gist)
    (h : (prove c own name id answer).2 = true) : 1 ≤ id.length ∧ id.length ≤ 64 ∧ ∀ x ∈ id, hex x = true := by
  unfold prove at h
  split at h
  · cases h
  · rename_i g
    simp only [Bool.not_eq_false, gist, sized, Bool.and_eq_true, decide_eq_true_eq, List.all_eq_true] at g
    exact ⟨g.1.1, g.1.2, g.2⟩

/-- The CONTRIBUTOR grant that the account has: `lapsed` is one whose end passed. -/
inductive Held | none | active | lapsed
  deriving DecidableEq, Repr

inductive Outcome | forbidden | closed | unavailable | overrideRequired | ineligible | conflict | done
  deriving DecidableEq, Repr

structure Decision where
  outcome : Outcome
  /-- The state that is written, if any. -/
  written : Option State := Option.none
  /-- A grant without an end is made. -/
  granted : Bool := false
  linked : Bool := false
  /-- What the audit says, in order. -/
  audit : List String := []
  overridden : Bool := false
  deriving DecidableEq, Repr

structure Review where
  claim : Claim
  /-- The login is in the list of the repository; `none` when there is no list. -/
  listed : Option Bool
  override : Bool
  eligible : Bool
  held : Held
  /-- The login or the account has another link. -/
  taken : Bool
  /-- The claim is of the app account that is linked to the person who decides. -/
  own : Bool := false
  deriving Repr

/-- `Service.ApproveClaim`. A refusal inside the transaction takes everything back. -/
def approve (r : Review) : Decision :=
  if r.own = true then { outcome := .forbidden }
  else if r.claim.open = false then { outcome := .closed }
  else if (r.listed ≠ some true ∨ r.claim.verified = false) ∧ r.override = false then
    { outcome := if r.listed = none then .unavailable else .overrideRequired }
  else if r.eligible = false then { outcome := .ineligible }
  else if r.taken = true then { outcome := .conflict }
  else
    { outcome := .done, written := some .approved, granted := decide (r.held ≠ .active), linked := true,
      overridden := r.override
      audit := ["contributor.claim.approve"] ++ (if r.held = .lapsed then ["admin.grant.revoke"] else []) ++
        (if r.held ≠ .active then ["admin.grant.create"] else []) ++ ["contributor.github.link"] }

/-- `Service.RejectClaim`. -/
def reject (own : Bool) (c : Claim) : Decision :=
  if own = true then { outcome := .forbidden }
  else if c.open = false then { outcome := .closed }
  else { outcome := .done, written := some .rejected, audit := ["contributor.claim.reject"] }

/-- An approval makes the account a contributor and links the login, or does nothing. Without the owner's explicit
override it needs a verified proof and a login of the repository, and the record tells when there was one. -/
@[rule "CTB-05"]
theorem an_approval_is_complete_and_proved (r : Review) :
    ((approve r).outcome = .done →
        (approve r).linked = true ∧ ((approve r).granted = true ∨ r.held = .active) ∧
        (approve r).overridden = r.override ∧
        (r.override = false → r.claim.verified = true ∧ r.listed = some true)) ∧
      ((approve r).outcome ≠ .done →
        (approve r).written = none ∧ (approve r).granted = false ∧ (approve r).linked = false ∧
          (approve r).audit = []) := by
  unfold approve
  split
  · simp
  split
  · simp
  · split
    · constructor
      · intro h; simp only at h; split at h <;> cases h
      · intro _; exact ⟨rfl, rfl, rfl, rfl⟩
    · rename_i b
      split
      · simp
      · split
        · simp
        · refine ⟨fun _ => ⟨rfl, ?_, rfl, fun o => ?_⟩, fun h => absurd rfl h⟩
          · cases h : r.held <;> simp
          · have this : ¬ (r.listed ≠ some true ∨ r.claim.verified = false) := fun k => b ⟨k, o⟩
            simp only [not_or, Decidable.not_not, Bool.not_eq_false] at this
            exact ⟨this.2, this.1⟩

/-- A claim that is decided, withdrawn or over is never decided again, not even with an override. -/
@[rule "CTB-07"]
theorem a_terminal_claim_stays (r : Review) (name id : List Char) (own mine : Bool) (answer : Option Gist)
    (h : r.claim.state ≠ .pending ∨ r.claim.left ≤ 0) :
    (approve r).written = none ∧ (reject mine r.claim).written = none ∧
      (prove r.claim own name id answer).1 ≠ .verified ∧ (prove r.claim own name id answer).1 ≠ .unverified := by
  have c : r.claim.open = false := by
    unfold Claim.open
    rcases h with h | h
    · simp [h]
    · have : ¬ 0 < r.claim.left := by omega
      simp [this]
  unfold approve reject prove
  simp only [c, ite_true]
  refine ⟨by split <;> rfl, by split <;> rfl, ?_⟩
  split
  · simp
  · split <;> simp

/-- An open claim can only be approved or rejected here. -/
@[rule "CTB-07"]
theorem a_decision_is_one_of_two (r : Review) :
    ((approve r).written = none ∨ (approve r).written = some .approved) ∧
      ((reject r.own r.claim).written = none ∨ (reject r.own r.claim).written = some .rejected) := by
  unfold approve reject
  constructor
  · repeat' split
    all_goals simp
  · repeat' split
    all_goals simp

/-! ### The own account (CTB-15) -/

/-- What a person of the panel decides for an app account: its claim, its GitHub link, and whether its profile
shows. -/
inductive Command | approve | reject | link | hide | show_
  deriving DecidableEq, Repr

def Command.all : List Command := [.approve, .reject, .link, .hide, .show_]

/-- `Service.refuseOwn` before every one of them: `linked` is the app account of the person, if there is one. The
answer is the refusal, or how many records of the audit the command left. -/
def decideFor (linked : Option Nat) (account : Nat) (command : Command) : Outcome × Nat :=
  if linked = some account then (.forbidden, 0)
  else match command with
    | .approve => let d := approve ⟨{ verified := true }, some true, false, true, .none, false, false⟩
      (d.outcome, d.audit.length)
    | .reject => let d := reject false {}
      (d.outcome, d.audit.length)
    | .link | .hide | .show_ => (.done, 1)

/-- A good claim, an override and an owner's right do not open the door: whoever has the account linked changes
nothing about it, by no command and for no state of the claim. -/
@[rule "CTB-15"]
theorem nobody_decides_for_the_own_account (r : Review) (c : Claim) (account : Nat) (command : Command)
    (mine : r.own = true) :
    ((approve r).outcome = .forbidden ∧ (approve r).written = none ∧ (approve r).granted = false ∧
      (approve r).linked = false ∧ (approve r).audit = []) ∧
    ((reject r.own c).outcome = .forbidden ∧ (reject r.own c).written = none ∧ (reject r.own c).audit = []) ∧
    decideFor (some account) account command = (.forbidden, 0) := by
  simp [approve, reject, decideFor, mine]

/-- Nobody else is stopped by this rule: neither the owner, who has no linked account, nor a person with another
one. -/
@[rule "CTB-15"]
theorem others_still_decide (linked : Option Nat) (account : Nat) (command : Command) (other : linked ≠ some account) :
    (decideFor linked account command).1 = .done ∧ 0 < (decideFor linked account command).2 := by
  cases command <;> simp [decideFor, other] <;> decide

/-! ### Cases for the code -/

def many (c : Char) (n : Nat) : String := String.ofList (List.replicate n c)

def logins : List String :=
  ["", "a", "-", "--", "octocat", "OctoCat", "a-b", "a--b", "a-b-c", "-a", "a-", "a---b", "a_b", "a.b", "a b", "a/b",
    "a@b", "a:b", "é", "аbc", "0", "9-0", "Z", "[", "`", "{", "@", many 'a' 38, many 'a' 39, many 'a' 40, many '1' 39,
    "a-" ++ many 'z' 37, "a-" ++ many 'z' 38, many 'z' 38 ++ "-"]

def loginCases : Array Json := (logins.map fun s => vector (.str s) (login s.toList)).toArray

def gistCases : Array Json :=
  (["", "0", "9", "a", "f", "g", "A", "F", "G", "/", ":", "@", "`", ".", "..", "public", "aa/bb", "aa ", "\naa",
      "deadbeef", "DEADBEEF09", many 'a' 63, many 'a' 64, many 'a' 65, many 'é' 32].map fun s =>
    vector (.str s) (gist s.toList)).toArray

def linkJson (l : Platform × String) : Json := Json.mkObj [("platform", l.1.text), ("handle", l.2)]

def linkCase (l : List (Platform × String)) : Json :=
  vector (.arr (l.map linkJson).toArray) (match links (l.map fun a => (a.1, a.2.toList)) with
    | none => .null
    | some urls => .arr (urls.map Json.str).toArray)

def handles : List String :=
  ["", "a", "ab", "abc", "a_b", "a.b", "a-b", "a--b", "-ab", "ab-", "A.B", "a b", "a/b", "a:b", "a@b", "a?b", "a#b",
    "ab\n", "https://x.com/a", "аbc"]

def limits : List (Platform × Nat) :=
  [(.gitlab, 255), (.linkedin, 100), (.x, 15), (.instagram, 30), (.youtube, 30), (.github, 39)]

def linkCases : Array Json :=
  ([[]] ++ (Platform.all.flatMap fun p => handles.map fun h => [(p, h)]) ++
    (limits.flatMap fun (p, n) => [[(p, many 'a' n)], [(p, many 'a' (n + 1))]]) ++
    [[(.bluesky, many 'a' 252 ++ ".")], [(.bluesky, many 'a' 253 ++ ".")], [(.bluesky, many 'a' 253)],
      [(.x, "a"), (.x, "b")], [(.x, "a"), (.gitlab, "aa")], [(.github, "a"), (.x, "b"), (.gitlab, "cc")],
      [(.x, "a"), (.gitlab, "a")], [(.x, "a"), (.other, "a")], [(.github, "octocat"), (.bluesky, "a.bsky.social")]] :
    List (List (Platform × String))).map linkCase |>.toArray

def Visibility.text : Visibility → String
  | absent => "" | shown => "PUBLIC" | hidden => "HIDDEN" | unknown => "public"
def Saved.text : Saved → String
  | invalid => "invalid" | forbidden => "forbidden" | quota => "quota" | hidden => "HIDDEN" | shown => "PUBLIC"

def saveCase (e : Edit) : Json :=
  vector (Json.mkObj [("name", e.name), ("links", e.links), ("visibility", e.visibility.text), ("consent", e.consent),
    ("capable", e.capable), ("edits", e.edits)]) (.str (save e).text)

def saveCases : Array Json :=
  let choices : List Visibility := [.absent, .shown, .hidden, .unknown]
  ((choices.flatMap fun v => [true, false].flatMap fun c => [true, false].flatMap fun k => [0, 9, 10, 11].map fun n =>
      (⟨true, true, v, c, k, n⟩ : Edit)) ++
    ([⟨false, true, .hidden, true, true, 0⟩, ⟨true, false, .hidden, true, true, 0⟩,
      ⟨false, false, .shown, true, false, 10⟩] : List Edit)).map saveCase |>.toArray

def Opened.text : Opened → String
  | invalid => "invalid" | replayed => "replayed" | conflict => "conflict" | quota => "quota" | created => "created"

def createCase (name : String) (before : Option String) (day : Nat) (another : Bool) : Json :=
  vector (Json.mkObj [("login", name), ("before", match before with | some b => .str b | none => .null),
    ("day", day), ("another", another)]) (.str (create name.toList (before.map String.toList) day another).text)

def createCases : Array Json :=
  (["octocat", "-octocat"].flatMap fun n => [none, some "octocat", some "hubot"].flatMap fun b =>
    [0, 1, 2, 3, 4].flatMap fun d => [true, false].map fun a => createCase n b d a).toArray

def Proof.text : Proof → String
  | invalid => "invalid" | notFound => "not-found" | closed => "claim-state" | unverified => "UNVERIFIED"
  | verified => "VERIFIED"

def claimJson (c : Claim) : List (String × Json) :=
  [("state", c.state.text), ("left", c.left), ("verified", c.verified)]

def proveCase (c : Claim) (own : Bool) (id : String) (g : Option (String × List Bool)) : Json :=
  let r := prove c own "octocat".toList id.toList (g.map fun a => ⟨a.1.toList, a.2⟩)
  vector (Json.mkObj (claimJson c ++ ([("own", own), ("gist", id), ("answer", match g with
    | none => .null
    | some a => Json.mkObj [("owner", a.1), ("files", .arr (a.2.map Json.bool).toArray)])] : List (String × Json))))
    (Json.mkObj [("result", r.1.text), ("asked", r.2)])

def answers : List (Option (String × List Bool)) :=
  [none, some ("octocat", [true]), some ("octocat", [false, true]), some ("octocat", [false]), some ("octocat", []),
    some ("hubot", [true]), some ("", [true])]

def proveCases : Array Json :=
  ((answers.flatMap fun a => [true, false].flatMap fun own => ["a1", "public", ""].map fun id =>
      proveCase {} own id a) ++
    (State.all.flatMap fun s => [-1, 0, 1].map fun (left : Int) =>
      proveCase { state := s, left := left, verified := true } true "a1" (some ("octocat", [true])))).toArray

def Held.text : Held → String | none => "none" | active => "active" | lapsed => "lapsed"
def Outcome.text : Outcome → String
  | forbidden => "forbidden" | closed => "claim-state" | unavailable => "unavailable"
  | overrideRequired => "override-required"
  | ineligible => "ineligible" | conflict => "conflict" | done => "done"

def Decision.json (d : Decision) : Json := Json.mkObj
  [("outcome", d.outcome.text), ("written", match d.written with | some s => .str s.text | none => .str ""),
    ("granted", d.granted), ("linked", d.linked), ("audit", .arr (d.audit.map Json.str).toArray),
    ("overridden", d.overridden)]

def decideCase (approved : Bool) (r : Review) : Json :=
  vector (Json.mkObj (claimJson r.claim ++ ([("approve", approved),
    ("listed", match r.listed with | none => .null | some b => .bool b), ("override", r.override),
    ("eligible", r.eligible), ("held", r.held.text), ("taken", r.taken), ("own", r.own)] : List (String × Json))))
    (if approved then approve r else reject r.own r.claim).json

def decideCases : Array Json :=
  let lists : List (Option Bool) := [none, some false, some true]
  ((lists.flatMap fun l => [true, false].flatMap fun v => [true, false].flatMap fun o => [true, false].flatMap fun e =>
      [Held.none, .active, .lapsed].flatMap fun h => [true, false].map fun t =>
        decideCase true ⟨{ verified := v }, l, o, e, h, t, false⟩) ++
    (State.all.flatMap fun s => [-1, 0, 1].flatMap fun (left : Int) => [true, false].map fun a =>
      decideCase a ⟨{ state := s, left := left, verified := true }, some true, true, true, .none, false, false⟩) ++
    (State.all.flatMap fun s => [0, 1].flatMap fun (left : Int) => [true, false].map fun a =>
      decideCase a ⟨{ state := s, left := left, verified := true }, some true, true, true, .none, false, true⟩) ++
    [decideCase true ⟨{}, none, false, false, .active, true, true⟩]).toArray

def Command.text : Command → String
  | approve => "approve" | reject => "reject" | link => "link" | hide => "hide" | show_ => "show"

/-- The app account of the person: none, the account of the case, or another one. -/
def ownCases : Array Json :=
  (Command.all.flatMap fun c => [none, some 1, some 2].map fun linked =>
    vector (Json.mkObj [("command", c.text), ("linked", match linked with | none => (0 : Nat) | some n => n)])
      (let d := decideFor linked 1 c
       Json.mkObj [("outcome", d.1.text), ("audit", d.2)])).toArray

def vectors : List Vectors :=
  [⟨"defense/github-login", ["CTB-03"], loginCases⟩, ⟨"defense/gist-id", ["CTB-04"], gistCases⟩,
    ⟨"defense/profile-links", ["CTB-08"], linkCases⟩, ⟨"defense/profile-save", ["CTB-08", "CTB-12"], saveCases⟩,
    ⟨"defense/claim-create", ["CTB-03"], createCases⟩, ⟨"defense/claim-proof", ["CTB-04", "CTB-07"], proveCases⟩,
    ⟨"defense/claim-decide", ["CTB-05", "CTB-07", "CTB-15"], decideCases⟩,
    ⟨"defense/own-account", ["CTB-15"], ownCases⟩]

end Abastevo.DefenseContributor
