import Abastevo.Rules.BackofficeReview
import Abastevo.Rules.Emp3Checklist

/-! The requests that an account opens for stations, and what a representative may change on the profile of a station
(`docs/enterprise/modules/station-claims.md` §4). Accounts, stations and keys are numbers; 0 is an empty one. -/

namespace Abastevo.ClaimsIntake

open Lean

/-! ### Open requests of one account (BR-CLAIM-007 and 008) -/

structure Request where
  account : Nat := 1
  station : Nat := 1
  role : String := "administrator"
  scopes : List String := ["profile.edit"]
  key : Nat := 1
  deriving DecidableEq

structure Claim where
  request : Request
  state : BackofficeReview.Claim := .draft
  /-- It has a declaration that can still be signed. -/
  declared : Bool := true
  deriving DecidableEq

inductive Answer | created | repeated | account | scopes | duplicate | quota | conflict | busy
  deriving DecidableEq, Repr

def Answer.code : Answer → String
  | created => "CREATED" | repeated => "REPEATED" | account => "ACCOUNT" | scopes => "SCOPES"
  | duplicate => "DUPLICATE" | quota => "QUOTA" | conflict => "CONFLICT" | busy => "BUSY"

/-- `validRoleScopes`: what each role may ask for, or nothing for a role that is not one. -/
def grants : String → List String
  | "administrator" => ["profile.edit", "reply.official", "invite.propose", "revoke.request"]
  | "manager" => ["profile.edit", "reply.official"]
  | _ => []

def limit : Nat := 3

def openWhere (p : Request → Bool) (store : List Claim) : Nat :=
  (store.filter fun c => p c.request && c.state.isOpen).length

/-- The open requests of one account, for any station. -/
def openOf (account : Nat) : List Claim → Nat := openWhere fun r => r.account == account

/-- The open requests of one account for one station, whatever the role, the scopes and the key. -/
def openAt (account station : Nat) : List Claim → Nat :=
  openWhere fun r => r.account == account && r.station == station

def byKey (r : Request) (c : Claim) : Bool := c.request.account == r.account && c.request.key == r.key

/-- `OpenClaim`, in the order of the code. -/
def ask (store : List Claim) (r : Request) : Answer × List Claim :=
  if r.account = 0 ∨ r.station = 0 then (.account, store)
  else if r.scopes = [] ∨ r.scopes.any (fun s => !(grants r.role).contains s) = true then (.scopes, store)
  else match store.find? (byKey r) with
    | some c =>
      if c.request ≠ r then (.conflict, store)
      else if c.declared = false then (.busy, store)
      else (.repeated, store)
    | none =>
      if 0 < openAt r.account r.station store then (.duplicate, store)
      else if limit ≤ openOf r.account store then (.quota, store)
      else (.created, store ++ [{ request := r }])

inductive Step
  | ask (r : Request)
  /-- An open request changes its state; an ended one stays. -/
  | move (account key : Nat) (to : BackofficeReview.Claim)
  /-- The declaration stops being one that can be signed. -/
  | retire (account key : Nat)
  deriving DecidableEq

def change (account key : Nat) (f : Claim → Claim) (store : List Claim) : List Claim :=
  store.map fun c => if c.request.account == account && c.request.key == key then f c else c

def move (to : BackofficeReview.Claim) (c : Claim) : Claim := if c.state.isOpen then { c with state := to } else c

def after (store : List Claim) : Step → List Claim
  | .ask r => (ask store r).2
  | .move account key to => change account key (move to) store
  | .retire account key => change account key (fun c => { c with declared := false }) store

def run (store : List Claim) (steps : List Step) : List Claim := steps.foldl after store

/-- Only a new request writes, and it writes one claim at the start of its way; every other answer leaves the claims of
everybody as they were. -/
@[rule "BR-CLAIM-007" "BR-CLAIM-008"]
theorem only_a_new_request_writes (store : List Claim) (r : Request) :
    (ask store r).2 = if (ask store r).1 = .created then store ++ [{ request := r }] else store := by
  unfold ask
  repeat' split
  all_goals simp_all

/-- A request is created exactly when it is well formed, its key is new, the account has nothing open for the station and
the limit has room. -/
@[rule "BR-CLAIM-007" "BR-CLAIM-008"]
theorem created_exactly_with_a_new_key_a_free_station_and_room (store : List Claim) (r : Request) :
    (ask store r).1 = .created ↔
      (r.account ≠ 0 ∧ r.station ≠ 0 ∧ r.scopes ≠ [] ∧ ∀ s ∈ r.scopes, s ∈ grants r.role) ∧
        store.find? (byKey r) = none ∧ openAt r.account r.station store = 0 ∧ openOf r.account store < limit := by
  unfold ask
  split
  · rename_i a; simp only [reduceCtorEq, false_iff]; intro h; rcases a with a | a <;> simp_all
  · rename_i a
    split
    · rename_i b; simp only [reduceCtorEq, false_iff]; intro h; rcases b with b | b
      · exact h.1.2.2.1 b
      · obtain ⟨x, m, out⟩ := List.any_eq_true.mp b
        have := h.1.2.2.2 x m
        simp_all
    · rename_i b
      have ok : r.account ≠ 0 ∧ r.station ≠ 0 ∧ r.scopes ≠ [] ∧ ∀ s ∈ r.scopes, s ∈ grants r.role := by
        simp only [not_or, Bool.not_eq_true, List.any_eq_false, Bool.not_eq_false', List.contains_iff_mem] at a b
        exact ⟨a.1, a.2, b.1, b.2⟩
      split
      · rename_i c found
        simp only [found, reduceCtorEq, false_and, and_false, iff_false]
        split; · simp
        split <;> simp
      · rename_i none_
        split
        · simp only [reduceCtorEq, false_iff]; intro h; have := h.2.2.1; omega
        · split
          · simp only [reduceCtorEq, false_iff]; intro h; have := h.2.2.2; omega
          · simp only [true_iff]; exact ⟨ok, none_, by omega, by omega⟩

/-- While an account has an open request for a station, another one for it is refused whatever its key, its role and its
scopes, also at the limit. -/
@[rule "BR-CLAIM-007"]
theorem a_second_open_request_for_a_station_is_refused (store : List Claim) (r : Request) (c : Claim) (inside : c ∈ store)
    (open_ : c.state.isOpen = true) (same : c.request.account = r.account ∧ c.request.station = r.station)
    (new : store.find? (byKey r) = none)
    (right : r.account ≠ 0 ∧ r.station ≠ 0 ∧ r.scopes ≠ [] ∧ ∀ s ∈ r.scopes, s ∈ grants r.role) :
    ask store r = (.duplicate, store) := by
  have taken : 0 < openAt r.account r.station store := by
    unfold openAt openWhere
    exact List.length_pos_of_mem (List.mem_filter.mpr ⟨inside, by simp [same, open_]⟩)
  have a : ¬(r.account = 0 ∨ r.station = 0) := by simp [right]
  have b : ¬(r.scopes = [] ∨ r.scopes.any (fun s => !(grants r.role).contains s) = true) := by
    simp only [right, false_or, Bool.not_eq_true, List.any_eq_false, Bool.not_eq_false', List.contains_iff_mem]
    exact right.2.2.2
  unfold ask
  rw [ite_eq_right a, ite_eq_right b, new]
  simp [taken]

theorem change_keeps_open (account key : Nat) (p : Request → Bool) (f : Claim → Claim) (store : List Claim)
    (same : ∀ c, (f c).request = c.request) (never : ∀ c, (f c).state.isOpen = true → c.state.isOpen = true) :
    openWhere p (change account key f store) ≤ openWhere p store := by
  simp only [openWhere, change, ← List.countP_eq_length_filter, List.countP_map]
  refine List.countP_mono_left fun c _ h => ?_
  simp only [Function.comp, Bool.and_eq_true] at h ⊢
  split at h
  · rw [same] at h; exact ⟨h.1, never c h.2⟩
  · exact h

/-- What is counted only grows by a new request, and only one at a time. -/
theorem run_stays_within (p : Request → Bool) (most : Nat)
    (room : ∀ store r, (ask store r).1 = .created → p r = true → openWhere p store < most) (steps : List Step)
    (store : List Claim) (start : openWhere p store ≤ most) : openWhere p (run store steps) ≤ most := by
  induction steps generalizing store with
  | nil => exact start
  | cons s rest ih =>
    apply ih
    cases s with
    | ask r =>
      show openWhere p (ask store r).2 ≤ most
      rw [only_a_new_request_writes]
      split
      · rename_i made
        cases mine : p r with
        | true =>
          have free := room store r made mine
          have one : openWhere p (store ++ [{ request := r }]) = openWhere p store + 1 := by
            simp [openWhere, List.filter_append, mine, BackofficeReview.Claim.isOpen]
          omega
        | false =>
          have other : openWhere p (store ++ [{ request := r }]) = openWhere p store := by
            simp [openWhere, List.filter_append, mine]
          omega
      · exact start
    | move a k to =>
      refine Nat.le_trans (change_keeps_open a k p (move to) store (fun c => ?_) (fun c h => ?_)) start
      · unfold move; split <;> rfl
      · unfold move at h
        split at h
        · assumption
        · exact h
    | retire a k => exact Nat.le_trans (change_keeps_open a k p _ store (fun _ => rfl) (fun _ h => h)) start

/-- Whatever is asked for and in whatever order, and however the requests go on, an account never has two open requests
for one station. -/
@[rule "BR-CLAIM-007"]
theorem a_station_never_has_two_open_requests_of_one_account (steps : List Step) (store : List Claim)
    (account station : Nat) (start : openAt account station store ≤ 1) :
    openAt account station (run store steps) ≤ 1 := by
  refine run_stays_within _ 1 (fun store r made mine => ?_) steps store start
  have free := ((created_exactly_with_a_new_key_a_free_station_and_room store r).mp made).2.2.1
  simp only [Bool.and_eq_true, beq_iff_eq] at mine
  unfold openAt at free
  rw [← mine.1, ← mine.2]
  omega

/-- The same for the limit: an account never has more than three open requests. The requests of the others neither
count nor are touched. -/
@[rule "BR-CLAIM-008"]
theorem an_account_never_has_more_than_three_open (steps : List Step) (store : List Claim) (account : Nat)
    (start : openOf account store ≤ limit) : openOf account (run store steps) ≤ limit := by
  refine run_stays_within _ limit (fun store r made mine => ?_) steps store start
  have free := ((created_exactly_with_a_new_key_a_free_station_and_room store r).mp made).2.2.2
  simp only [beq_iff_eq] at mine
  unfold openOf at free
  rw [← mine]
  exact free

theorem run_keeps_the_request (r : Request) (steps : List Step) (store : List Claim)
    (h : ∃ c, store.find? (byKey r) = some c ∧ c.request = r) :
    ∃ c, (run store steps).find? (byKey r) = some c ∧ c.request = r := by
  have changed (account key : Nat) (f : Claim → Claim) (same : ∀ c, (f c).request = c.request) (store : List Claim)
      (h : ∃ c, store.find? (byKey r) = some c ∧ c.request = r) :
      ∃ c, (change account key f store).find? (byKey r) = some c ∧ c.request = r := by
    obtain ⟨c, found, is⟩ := h
    refine ⟨if c.request.account == account && c.request.key == key then f c else c, ?_, ?_⟩
    · unfold change
      rw [List.find?_map]
      have : (byKey r ∘ fun c => if c.request.account == account && c.request.key == key then f c else c) =
          byKey r := by
        funext x; simp only [Function.comp, byKey]; split <;> simp [same]
      rw [this, found]; rfl
    · split
      · rw [same]; exact is
      · exact is
  induction steps generalizing store with
  | nil => exact h
  | cons s rest ih =>
    apply ih
    cases s with
    | ask q =>
      show ∃ c, (ask store q).2.find? (byKey r) = some c ∧ c.request = r
      rw [only_a_new_request_writes]
      split
      · obtain ⟨c, found, is⟩ := h
        exact ⟨c, by rw [List.find?_append, found]; rfl, is⟩
      · exact h
    | move a k to => exact changed a k (move to) (fun c => by unfold move; split <;> rfl) store h
    | retire a k => exact changed a k (fun c => { c with declared := false }) (fun _ => rfl) store h

/-- A request that was created is never created again: the same one, sent again at any later moment, finds what is
stored and writes nothing, also at the limit and after its end; and a changed one under the same key is refused. -/
@[rule "BR-CLAIM-007"]
theorem a_repeated_request_creates_nothing (store : List Claim) (r changed : Request) (steps : List Step)
    (first : (ask store r).1 = .created) (key : changed.account = r.account ∧ changed.key = r.key) :
    let later := run (ask store r).2 steps
    ((ask later r).1 = .repeated ∨ (ask later r).1 = .busy) ∧ (ask later r).2 = later ∧
      (changed ≠ r → (ask later changed).1 ≠ .created ∧ (ask later changed).1 ≠ .repeated ∧
        (ask later changed).2 = later) := by
  dsimp only
  have made := (created_exactly_with_a_new_key_a_free_station_and_room store r).mp first
  have asked : ¬(r.account = 0 ∨ r.station = 0) ∧
      ¬(r.scopes = [] ∨ r.scopes.any (fun s => !(grants r.role).contains s) = true) ∧ store.find? (byKey r) = none := by
    refine ⟨by simp [made.1.1, made.1.2.1], ?_, made.2.1⟩
    simp only [made.1.2.2.1, false_or, Bool.not_eq_true, List.any_eq_false, Bool.not_eq_false',
      List.contains_iff_mem]
    exact made.1.2.2.2
  have stored : ∃ c, (ask store r).2.find? (byKey r) = some c ∧ c.request = r := by
    rw [only_a_new_request_writes, ite_eq_left first]
    exact ⟨{ request := r }, by rw [List.find?_append, asked.2.2]; simp [byKey], rfl⟩
  obtain ⟨c, found, is⟩ := run_keeps_the_request r steps _ stored
  generalize run (ask store r).2 steps = later at found ⊢
  have again : ask later r = (if c.declared = false then .busy else .repeated, later) := by
    unfold ask
    rw [ite_eq_right asked.1, ite_eq_right asked.2.1, found]
    simp only [is, ne_eq, not_true_eq_false, ite_false]
    split <;> rfl
  refine ⟨?_, by rw [again], fun differs => ?_⟩
  · rw [again]; cases c.declared <;> simp
  · have found' : later.find? (byKey changed) = some c := by
      have : byKey changed = byKey r := by funext x; simp [byKey, key.1, key.2]
      rw [this]; exact found
    have : (ask later changed).1 = .account ∨ (ask later changed).1 = .scopes ∨ (ask later changed).1 = .conflict := by
      unfold ask
      split; · exact .inl rfl
      split; · exact .inr (.inl rfl)
      rw [found']
      simp [is, Ne.symm differs]
    have quiet : (ask later changed).1 ≠ .created := by rcases this with t | t | t <;> simp [t]
    refine ⟨quiet, by rcases this with t | t | t <;> simp [t], ?_⟩
    rw [only_a_new_request_writes, ite_eq_right quiet]

/-! ### The fields of a representative (BR-CLAIM-035) -/

/-- The parts of a value that is an address. -/
structure Address where
  scheme : String := "https"
  user : Bool := false
  host : String := "example.org"
  rest : String := ""
  deriving DecidableEq

def Address.text (a : Address) : String :=
  a.scheme ++ "://" ++ (if a.user then "me@" else "") ++ a.host ++ a.rest

structure Field where
  key : String
  value : String
  address : Option Address := none
  deriving DecidableEq

def owned : List String := ["opening_hours", "services", "phone", "website", "description"]

def services : List String :=
  ["fuel", "convenience", "carwash", "tire-service", "oil-change", "restaurant", "atm", "restroom", "wifi", "parking"]

def space (c : Char) : Bool :=
  Emp3Checklist.blank c || (decide (9 ≤ c.toNat) && decide (c.toNat ≤ 13)) || c.toNat == 0x85

/-- A character that nobody sees, or that changes the order in which the others are read. -/
def hidden (c : Char) : Bool :=
  Emp3Checklist.control c || [0x061C, 0x200E, 0x200F].contains c.toNat ||
    (decide (0x202A ≤ c.toNat) && decide (c.toNat ≤ 0x202E)) || (decide (0x2066 ≤ c.toNat) && decide (c.toNat ≤ 0x2069))

def trim (s : String) : String :=
  String.ofList ((s.toList.dropWhile space).reverse.dropWhile space).reverse

def fits (f : Field) : Bool :=
  let value := trim f.value
  value ≠ "" && match f.key with
    | "services" => (value.splitOn ",").all fun s => services.contains (trim s)
    | "description" => decide (value.length ≤ 280)
    | "phone" | "opening_hours" => decide (value.utf8ByteSize ≤ 256) && !value.toList.any hidden
    | "website" => decide (value.utf8ByteSize ≤ 256) && !value.toList.any hidden && !value.toList.any space &&
        f.address.any fun a => a.scheme == "https" && a.host ≠ "" && !a.user
    | _ => false

/-- `sanitizeBusinessFields`: what is saved, or nothing when any field is wrong. -/
def sanitize (fields : List Field) : Option (List (String × String)) :=
  if fields = [] ∨ fields.any (fun f => !(owned.contains f.key && fits f)) = true then none
  else some (fields.map fun f => (f.key, trim f.value))

/-- What is saved are fields of the business itself, and only those that were sent: the name, the address, the place,
the brand, the operator and the prices of a station are not among them. -/
@[rule "BR-CLAIM-035"]
theorem an_edit_saves_only_the_fields_of_the_business (fields : List Field) (saved : List (String × String))
    (h : sanitize fields = some saved) :
    saved ≠ [] ∧ ∀ p ∈ saved, p.1 ∈ owned ∧ p.2 ≠ "" ∧ ∃ f ∈ fields, f.key = p.1 ∧ trim f.value = p.2 := by
  unfold sanitize at h
  split at h
  · simp at h
  rename_i ok
  simp only [not_or, Bool.not_eq_true, List.any_eq_false, Bool.not_eq_false', Bool.and_eq_true,
    List.contains_iff_mem] at ok
  simp only [Option.some.injEq] at h; subst h
  refine ⟨by simpa using ok.1, fun p m => ?_⟩
  obtain ⟨f, inside, rfl⟩ := List.mem_map.mp m
  have right := ok.2 f inside
  refine ⟨right.1, ?_, f, inside, rfl, rfl⟩
  have full := right.2
  simp only [fits, Bool.and_eq_true, decide_eq_true_eq] at full
  exact full.1

/-- One fact of the public catalogue among the fields refuses all of them: nothing is saved in part. -/
@[rule "BR-CLAIM-035"]
theorem a_fact_of_the_catalogue_refuses_the_whole_edit (before after : List Field) (f : Field)
    (foreign : f.key ∉ owned) : sanitize (before ++ f :: after) = none := by
  unfold sanitize
  rw [ite_eq_left]
  refine .inr ?_
  simp only [List.any_append, List.any_cons, Bool.or_eq_true]
  exact .inr (.inl (by simp [foreign]))

/-! ### Cases for the code -/

def Request.json (r : Request) : List (String × Json) := [("account", r.account), ("station", r.station),
  ("role", r.role), ("scopes", toJson r.scopes), ("key", r.key)]

def Step.json : Step → Json
  | .ask r => Json.mkObj (("step", "ask") :: r.json)
  | .move account key to => Json.mkObj [("step", "move"), ("account", account), ("key", key), ("to", to.code)]
  | .retire account key => Json.mkObj [("step", "retire"), ("account", account), ("key", key)]

/-- The answer to every request of the steps, and how many open ones the accounts 1 and 2 have at the end. -/
def play (steps : List Step) : List String × List Claim :=
  steps.foldl (fun (said, store) s => (match s with | .ask r => said ++ [(ask store r).1.code] | _ => said,
    after store s)) ([], [])

def story (steps : List Step) : Json :=
  let (said, store) := play steps
  vector (Json.arr (steps.map Step.json).toArray) (Json.mkObj [("answers", toJson said),
    ("open", toJson [openOf 1 store, openOf 2 store]), ("claims", store.length)])

def intakeCases : Array Json :=
  let key (n : Nat) : Step := .ask { key := n, station := n }
  let three := [key 1, key 2, key 3]
  let scopes := [[], ["profile.edit"], ["profile.edit", "reply.official"], ["invite.propose"], ["revoke.request"],
    ["reply.official", "profile.edit"], ["profile.edit", "price.publish"], ["profile.edit", "profile.edit"]]
  let list : List (List Step) :=
    [[], [.ask { account := 0 }], [.ask { station := 0 }], three, three ++ [key 4],
      -- The limit is of one account and counts every station.
      three ++ [.ask { account := 2 }],
      -- One open request for each station: the key, the role and the scopes change nothing, and the limit is asked later.
      [key 1, .ask { key := 2 }, .ask { key := 3, role := "manager" }, .ask { key := 4, scopes := ["reply.official"] },
        key 1], three ++ [.ask { key := 4, station := 2 }, key 5],
      [key 1, .ask { account := 2, key := 2 }, .ask { account := 2, key := 3 }, .ask { key := 2, station := 2 }],
      [key 1, .ask { key := 2, scopes := [] }, .ask { key := 2, station := 0 }],
      -- An ended one gives the station back, and its own key still answers with what ended.
      [key 1, .move 1 1 .denied, .ask { key := 2 }, key 1, .ask { key := 3 }],
      -- A repeated request has its answer at the limit too; a changed one does not.
      three ++ [key 1, key 2, key 3], three ++ [.ask { key := 1, station := 2 }],
      [key 1, .ask { key := 1, role := "manager" }], [key 1, .ask { key := 1, scopes := ["reply.official"] }],
      [key 1, .ask { account := 2, key := 1 }], [key 1, .retire 1 1, key 1], three ++ [.retire 1 2, key 2, key 4],
      [.ask { scopes := ["profile.edit", "reply.official"] }, .ask { scopes := ["reply.official", "profile.edit"] }]] ++
    -- What ends gives its place back and never opens again.
    (BackofficeReview.Claim.all.map fun to => three ++ [.move 1 2 to, key 4, key 2]) ++
    (BackofficeReview.Claim.all.map fun to => [key 1, .move 1 1 to, .ask { key := 2 }, key 1]) ++
    (BackofficeReview.Claim.all.map fun to => three ++ [.move 1 1 .denied, .move 1 1 to, key 4, key 5, key 1]) ++
    [three ++ [.move 2 1 .denied, key 4], [.move 1 1 .denied, key 1],
      three ++ [.move 1 1 .approved, .move 1 2 .expired, .move 1 3 .cancelled, key 4, key 5, key 6, key 7]] ++
    (["administrator", "manager", "owner", ""].flatMap fun role => scopes.map fun scopes =>
      [.ask { role := role, scopes := scopes }])
  (list.map story).toArray

def fieldCases : Array Json :=
  let times (n : Nat) (s : String) : String := String.join (List.replicate n s)
  let site (a : Address) (before after : String := "") : Field :=
    { key := "website", value := before ++ a.text ++ after, address := some a }
  let phone : Field := { key := "phone", value := "(11) 5555-0100" }
  let foreign : List Field := ["name", "address", "city", "latitude", "location", "operator", "cnpj", "brand", "price",
    "fuel_quality", "", "Phone", "reviews"].map fun key => { key := key, value := "x" }
  let one : List Field := [phone, { key := "opening_hours", value := "06:00-22:00" },
    { key := "description", value := "Open every day" }, site {}] ++
    foreign ++
    (["", " ", "\t", "\u00a0", " a ", "a\nb", "a\u0085", "\u2003a", "a\u200eb", "a\u202eb", "a\u2069b", "a\u061cb",
        "a\u200bb", times 256 "a", times 257 "a", " " ++ times 256 "a", times 128 "é", times 128 "é" ++ "a"].flatMap
      fun value => ["phone", "opening_hours"].map fun key => { key := key, value := value }) ++
    (["", " ", "a", "a\nb", "a\u202eb", times 280 "é", times 281 "é", " " ++ times 280 "é" ++ " "].map fun value =>
      { key := "description", value }) ++
    (services.map fun value => { key := "services", value }) ++
    (["fuel,wifi", " fuel , wifi ", "fuel,", ",", "", "fuel,pharmacy", "Fuel", "fuel;wifi", "fuel,fuel"].map
      fun value => { key := "services", value }) ++
    [site { scheme := "http" }, site { scheme := "javascript" }, site { user := true }, site { host := "" },
      site { rest := "/a?b=c#d" }, site { rest := ":8443/a" }, site { rest := "/a b" }, site { rest := "/a\u00a0b" },
      site { rest := "/\u202ea" }, site {} " " " ", { key := "website", value := "example.org" },
      { key := "website", value := "//example.org" }, site { rest := "/" ++ times 236 "a" },
      site { rest := "/" ++ times 237 "a" }]
  let lists : List (List Field) := (one.map fun f => [f]) ++
    -- With a right field beside it, a wrong one is not left out in silence.
    (foreign.map fun f => [phone, f]) ++
    [[], [phone, site {}], [phone, { key := "description", value := " " }],
      [phone, { key := "opening_hours", value := "24 h" }, { key := "services", value := "atm" }, site {},
        { key := "description", value := "b" }]]
  let object (pairs : List (String × String)) : Json := Json.mkObj (pairs.map fun (k, v) => (k, Json.str v))
  (lists.map fun fields =>
    vector (object (fields.map fun f => (f.key, f.value))) (((sanitize fields).map object).getD .null)).toArray

def vectors : List Vectors :=
  [⟨"claims/intake", ["BR-CLAIM-007", "BR-CLAIM-008"], intakeCases⟩, ⟨"claims/business-fields", ["BR-CLAIM-035"], fieldCases⟩]

end Abastevo.ClaimsIntake
