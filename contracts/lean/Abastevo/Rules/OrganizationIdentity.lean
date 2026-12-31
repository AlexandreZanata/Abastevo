import Abastevo.Rules.Access
import Abastevo.Rules.AccessGate
import Abastevo.Rules.Emp0Membership
import Abastevo.Rules.Emp3Late
import Abastevo.Rules.Emp6Fleet

/-! People of a company: the record, the access, the devices (`docs/enterprise/modules/identity.md`).

Accesses, codes, devices, requests and late work are the models of `AccessMembership`, `Emp0Membership`, `AccessGate`,
`Access`, `Emp3Late` and `Emp6Fleet`; their cases are replayed there. The text of a record is modelled here. -/

namespace Abastevo.OrganizationIdentity

open Lean AccessMembership Emp0Membership

/-! ### The record of an employee (BR-IDN-006) -/

/-- `unicode.IsSpace`. -/
def isSpace (c : Char) : Bool :=
  let n := c.toNat
  (9 ≤ n && n ≤ 13) || n == 32 || n == 0x85 || n == 0xa0 || n == 0x1680 || (0x2000 ≤ n && n ≤ 0x200a)
    || n == 0x2028 || n == 0x2029 || n == 0x202f || n == 0x205f || n == 0x3000

/-- A control character, a space that is not the plain one, or a mark that turns the direction of the text. -/
def hidden (c : Char) : Bool :=
  let n := c.toNat
  n < 32 || (127 ≤ n && n ≤ 159) || (isSpace c && c != ' ') || (0x202a ≤ n && n ≤ 0x202e)
    || (0x2066 ≤ n && n ≤ 0x2069)

def trim (s : List Char) : List Char := ((s.dropWhile isSpace).reverse.dropWhile isSpace).reverse

def bytes (s : List Char) : Nat := (s.map fun c => c.utf8Size).sum

/-- `profileText`. -/
def text (raw : List Char) (most : Nat) (required : Bool) : Option (List Char) :=
  let v := trim raw
  if most < bytes v ∨ (required = true ∧ v = []) ∨ v.any hidden = true then none else some v

def emailGood (v : List Char) : Bool :=
  v.length ≤ 254 && v.count '@' == 1 && v.head? != some '@' && v.getLast? != some '@'
    && v.all fun c => decide (33 ≤ c.toNat ∧ c.toNat ≤ 126)

def phoneGood : List Char → Bool
  | '+' :: first :: rest =>
    decide ('1' ≤ first ∧ first ≤ '9') && decide (7 ≤ rest.length ∧ rest.length ≤ 14) && rest.all Char.isDigit
  | _ => false

inductive Unit | none | known | malformed
  deriving DecidableEq, Repr

/-- Every field that a record has; there is no other one. -/
structure Profile where
  name : List Char := []
  registration : List Char := []
  email : List Char := []
  phone : List Char := []
  job : List Char := []
  unit : Unit := .none
  deriving DecidableEq, Repr

/-- `CanonicalEmployeeProfile`; nothing is a refusal. The small letters are those of ASCII: no other letter can stay
in an address. -/
def Profile.canonical (p : Profile) : Option Profile :=
  match text p.name 200 true, text p.registration 64 false, text p.job 120 false with
  | some name, some registration, some job =>
    let email := (trim p.email).map Char.toLower
    let phone := trim p.phone
    if (email = [] ∨ emailGood email = true) ∧ (phone = [] ∨ phoneGood phone = true) ∧ p.unit ≠ .malformed then
      some { name, registration, email, phone, job, unit := p.unit }
    else none
  | _, _, _ => none

theorem text_keeps {raw v : List Char} {most : Nat} {required : Bool} (h : text raw most required = some v) :
    v = trim raw ∧ (required = true → v ≠ []) := by
  unfold text at h
  simp only at h
  split at h
  · cases h
  · rename_i good
    simp only [Option.some.injEq] at h
    subst h
    simp only [not_or, not_and] at good
    exact ⟨rfl, good.2.1⟩

/-- What is stored is what was written, without the spaces around it: a field that was left empty stays empty, and no
field is filled from another one. -/
@[rule "BR-IDN-006"]
theorem nothing_is_added_to_what_was_written (p stored : Profile) (h : p.canonical = some stored) :
    stored = { name := trim p.name, registration := trim p.registration, email := (trim p.email).map Char.toLower,
               phone := trim p.phone, job := trim p.job, unit := p.unit } := by
  unfold Profile.canonical at h
  split at h
  · rename_i name registration job a b c
    simp only at h
    split at h
    · simp only [Option.some.injEq] at h
      rw [← h, (text_keeps a).1, (text_keeps b).1, (text_keeps c).1]
    · cases h
  · cases h

/-- Only the name is asked for: whatever else was accepted can be left out, and a record without a name is refused. -/
@[rule "BR-IDN-006"]
theorem only_the_name_is_required (p stored : Profile) (h : p.canonical = some stored) :
    stored.name ≠ [] ∧ ({ name := p.name } : Profile).canonical = some { name := stored.name } := by
  unfold Profile.canonical at h
  split at h
  · rename_i name registration job a b c
    simp only at h
    split at h
    · simp only [Option.some.injEq] at h
      subst h
      refine ⟨(text_keeps a).2 rfl, ?_⟩
      have e : text [] 64 false = some [] := by decide
      have f : text [] 120 false = some [] := by decide
      have g : trim [] = [] := by decide
      simp [Profile.canonical, a, e, f, g]
    · cases h
  · cases h

/-! ### The only door (BR-IDN-005 and 007) -/

open AccessGate in
/-- Who has no access hears the same answer whatever they know or ask for: a name, a number, a right, a plan or a
fresh sign-in never opens a company. -/
@[rule "BR-IDN-005"]
theorem knowing_a_company_opens_nothing (q : Request) (signedIn : q.signedIn = true) (h : q.outsider)
    (company : Company) (effect : Effect) (target : Target) (right : Bool) (proof plan record : Answer) :
    gate { q with company, effect, target, right, proof, plan, record } = .notFound := by
  unfold gate
  rcases h with h | h | h <;> simp [signedIn, membershipGate, h, Answer.then_]

open AccessGate in
/-- A sign-in and a registered device are not a right: without a live role over the record, or without an access that
works, the answer is never yes. -/
@[rule "BR-IDN-007"]
theorem a_sign_in_or_a_device_gives_no_right (q : Request) (proof plan record : Answer)
    (h : q.right = false ∨ q.membership ≠ .active) : gate { q with proof, plan, record } ≠ .allowed := by
  intro yes
  obtain ⟨_, member, right, _⟩ := (allowed_exactly_when_the_four_conditions_hold _).mp yes
  rcases h with h | h
  · simp [h] at right
  · exact h member.1

/-- Whatever the record is and whatever the roles of the colleagues are, a person without a role that counts now opens
nothing. -/
@[rule "BR-IDN-007"]
theorem only_a_role_that_counts_now_opens_a_record (row : AccessCatalog.Row) (member now : Nat) (r : Access.Record)
    (grants : List Access.Grant) (none_ : ∀ g ∈ grants, g.member = member → g.live now = false) :
    ¬ Access.allows row member now r grants := by
  intro yes
  obtain ⟨g, mem, mine, live, _⟩ := Access.allowed_only_by_a_live_assignment_of_the_person row member now r grants yes
  simp [none_ g mem mine] at live

/-! ### Codes and confirmations (BR-IDN-010 and 016) -/

/-- A waiting code works from the time of the server at its creation until the last second of its days, and the days
are between one and thirty. -/
@[rule "BR-IDN-010"]
theorem a_code_works_exactly_until_its_last_second (created now : Nat) (days : Int) :
    usable .pending created days 0 now = true ↔
      1 ≤ days ∧ days ≤ 30 ∧ created ≤ now ∧ now < created + days.toNat * 86400 := by
  have seconds : Emp0Membership.day = 86400 := by decide
  simp only [usable, seconds, Bool.and_eq_true, decide_eq_true_eq, beq_iff_eq]
  constructor
  · rintro ⟨⟨⟨⟨_, a, b⟩, _⟩, c⟩, d⟩; exact ⟨a, b, c, d⟩
  · rintro ⟨a, b, c, d⟩; exact ⟨⟨⟨⟨by decide, a, b⟩, trivial⟩, c⟩, d⟩

/-- Somebody enters without a manager only as a driver or as operations staff, in a company that asks for nothing
more. -/
@[rule "BR-IDN-016"]
theorem nobody_enters_with_another_role_without_a_manager (grants : List Given) (company : Bool)
    (h : needsManager grants company = some false) :
    company = false ∧ ∀ g ∈ grants, g.role = "DRIVER" ∨ g.role = "OPERATIONS_STAFF" := by
  cases company
  · refine ⟨rfl, fun g mem => ?_⟩
    by_cases a : g.role = "DRIVER"
    · exact Or.inl a
    · by_cases b : g.role = "OPERATIONS_STAFF"
      · exact Or.inr b
      · exact absurd h (any_other_role_waits_for_a_manager grants false g mem ⟨a, b⟩)
  · exact absurd h (the_company_can_ask_for_a_manager_always grants)

/-! ### Suspended, gone, back (BR-IDN-026, 031 and 032) -/

open AccessGate in
/-- A suspended access is told so and does nothing at all: no role, plan, fresh sign-in or kind of request changes the
answer. -/
@[rule "BR-IDN-026"]
theorem a_suspended_member_does_nothing (q : Request) (signedIn : q.signedIn = true)
    (suspended : q.membership = .suspended) : gate q = .membershipSuspended := by
  simp [gate, signedIn, membershipGate, suspended, Answer.then_]

/-- Who read the list and leaves is let go, from an access that works or is suspended, unless the company would stay
without an owner. -/
@[rule "BR-IDN-031"]
theorem a_member_leaves_unless_no_owner_stays (e : Exit) (own : e.self = true) (person : e.managed = false)
    (stays : e.terminate = false) (few : e.now.items.length ≤ 500) (order_ : ascending e.now.items = true)
    (versions : e.now.items.any (·.2 == 0) = false) (read : e.seen = e.now) (flags : e.flags = e.now.items.map (·.1))
    (same : e.expected = e.now.revision) (state : e.now.state = .active ∨ e.now.state = .suspended) :
    exit_ e = if e.owner then .ok .left else .error .conditions := by
  have a : ¬500 < e.now.items.length := by omega
  rcases state with state | state <;> cases owner : e.owner <;>
    simp [exit_, own, person, stays, a, order_, versions, read, flags, same, state, owner, refusal, ofMove]

structure Move where
  to : State
  held : Pause
  facts : Facts

/-- The life of one access; a refused command changes nothing. -/
def walk : State → List Move → State
  | s, [] => s
  | s, m :: rest => walk (if refusal s m.to m.held m.facts = none then m.to else s) rest

/-- A person comes back on the same record, only when no access is left alive, and an access that ended never moves
again: work starts from a new invitation. -/
@[rule "BR-IDN-032"]
theorem a_return_opens_the_record_and_revives_no_access (w next : Worker) (expected : Nat) (live : Int) (reason : Bool)
    (h : w.rehire expected live reason = .ok next) :
    w.state = .terminated ∧ w.merged = false ∧ live = 0 ∧ next.state = .active ∧ next.merged = false
      ∧ ∀ steps, walk .ended steps = .ended := by
  have facts : w.state = .terminated ∧ w.merged = false ∧ live = 0 ∧ next.state = .active ∧ next.merged = false := by
    unfold Worker.rehire at h
    split at h
    · cases h
    split at h
    · cases h
    split at h
    · cases h
    split at h
    · cases h
    split at h
    · cases h
    rename_i _ joined left low high
    have left : w.state = .terminated := by simpa using left
    have joined : w.merged = false := by simpa using joined
    unfold Worker.move at h
    simp only [left, joined] at h
    split at h
    · cases h
    split at h
    · cases h
    simp only [Bool.false_eq_true, ↓reduceIte, Except.ok.injEq] at h
    subst h
    exact ⟨left, joined, by omega, rfl, rfl⟩
  refine ⟨facts.1, facts.2.1, facts.2.2.1, facts.2.2.2.1, facts.2.2.2.2, fun steps => ?_⟩
  induction steps with
  | nil => rfl
  | cons m rest ih => simpa [walk, refusal] using ih

/-! ### Two records of one person (BR-IDN-035) -/

/-- The record that stays keeps its access and the other one ends with a pointer; two living accesses are never
joined, and an old pointer keeps leading to the record that stays. -/
@[rule "BR-IDN-035"]
theorem a_join_keeps_one_record_and_every_pointer (r : Register) (source survivor : Nat) (j : Join) (next : Worker)
    (h : join j = .ok next) :
    next.state = .terminated ∧ next.merged = true ∧ j.sourceLive = 0 ∧ j.survivorLive ≤ 1 ∧ j.same = false
      ∧ ∀ old to, r old = some to → r.join source survivor j old = some to := by
  refine ⟨?_, ?_, ?_, ?_, ?_, fun old to is => an_old_pointer_is_never_rewritten r source survivor old to j is⟩ <;>
    (unfold join at h; split at h; · cases h)
  all_goals (split at h; · cases h)
  all_goals rename_i good
  all_goals simp only [not_or, Bool.not_eq_true, Decidable.not_not] at good
  · split at h
    · cases h
    split at h
    · cases h
    simp only [Except.ok.injEq] at h; subst h; rfl
  · split at h
    · cases h
    split at h
    · cases h
    simp only [Except.ok.injEq] at h; subst h; rfl
  · exact good.2.2.2.1
  · omega
  · exact good.1

/-! ### Devices and late work (BR-IDN-029, 037 and 038) -/

/-- Work from before the end that arrives inside the window waits for a person: it is neither applied nor lost. No
late work of any kind is applied by itself. -/
@[rule "BR-IDN-029"]
theorem late_work_waits_for_a_person (e : Emp3Late.Evidence) (declared received : Nat) (claimed : Option Nat)
    (fits : e.fits received) (before : declared < e.endedAt) (inside : received ≤ e.endedAt + e.days.toNat * 86400) :
    (∃ d, Emp3Late.late e (some declared) claimed received = some d ∧ (Emp3Late.answer e d).1 = "ACCEPTED_FOR_REVIEW") ∧
      ∀ d, (Emp3Late.answer e d).1 ≠ "ACCEPTED" := by
  obtain ⟨low, high, revision, after⟩ := fits
  have bad : ¬(e.days < 0 ∨ 60 < e.days ∨ e.revision < 0) := by omega
  have early : ¬received < e.endedAt := by omega
  have open_ : ¬e.endedAt + e.days.toNat * Emp3Late.day < received := by unfold Emp3Late.day; omega
  constructor
  · simp only [Emp3Late.late, bad, early, open_, before, ite_false, ite_true]
    split
    · exact ⟨_, rfl, rfl⟩
    · exact ⟨_, rfl, rfl⟩
  · intro d; cases d <;> cases e.end_ <;> simp [Emp3Late.answer]

/-- A device is added only to an access that works, under a limit between one and five, and an access that belongs to
the company has one device. -/
@[rule "BR-IDN-037"]
theorem a_device_joins_a_working_access_under_its_limit (s : Slot) (count : Int) (h : enrols s count = true) :
    s.member = .active ∧ s.proof = true ∧ 1 ≤ s.limit ∧ s.limit ≤ 5 ∧ count + 1 ≤ s.limit
      ∧ (s.managed = true → count = 0) := by
  simp only [enrols, Bool.and_eq_true, decide_eq_true_eq, beq_iff_eq, Bool.or_eq_true, Bool.not_eq_true'] at h
  obtain ⟨⟨⟨⟨⟨⟨a, b⟩, c⟩, d⟩, e⟩, f⟩, g⟩ := h
  refine ⟨a, b, d, e, by omega, fun m => ?_⟩
  rcases g with g | g
  · rw [m] at g; cases g
  · omega

/-- A revocation always has one of the two reasons, and from then on no command makes the device work again or changes
the reason. -/
@[rule "BR-IDN-038"]
theorem a_revocation_has_a_reason_and_is_final (d next : Device) (expected : Nat) (enrolled : Bool) (why : Class)
    (h : d.move expected enrolled why = .ok next) (moves : List (Nat × Bool × Class)) :
    (next.revoked = some .lost ∨ next.revoked = some .accessEnded) ∧
      moves.foldl (fun d m => match d.move m.1 m.2.1 m.2.2 with | .ok n => n | .error _ => d) next = next := by
  have reason : next.revoked = some .lost ∨ next.revoked = some .accessEnded := by
    unfold Device.move at h
    split at h
    · cases h
    split at h
    · cases h
    split at h
    · cases h
    split at h
    · cases h
    split at h
    · cases h
    simp only [Except.ok.injEq] at h
    subst h
    cases why <;> simp_all
  exact ⟨reason, a_revoked_device_never_works_again next (by rcases reason with r | r <;> simp [r]) moves⟩

/-! ### Who may drive (BR-IDN-041) -/

/-- The answer comes from the stored facts and the day that is asked about: eligible with a category through the last
day, expired from the next day on, and never eligible while something is missing. -/
@[rule "BR-IDN-041"]
theorem who_may_drive_is_read_from_the_day (l : Emp6Fleet.Licence) (today : Nat) (day : today ≠ 0)
    (known : l.canonical.isSome = true) :
    (l.eligibility today = some .eligible ↔ l.held ≠ [] ∧ ∃ last, l.last = some last ∧ today ≤ last) ∧
      (l.eligibility today = some .expired ↔ ∃ last, l.last = some last ∧ last < today) := by
  have good : l.canonical ≠ none := by intro none_; simp [none_] at known
  refine ⟨⟨Emp6Fleet.unknown_is_never_eligible l today, ?_⟩, ?_, ?_⟩
  · rintro ⟨held, last, is, valid⟩
    have : ¬last < today := by omega
    simp [Emp6Fleet.Licence.eligibility, good, day, is, this, held]
  · intro h
    cases is : l.last with
    | none => simp [Emp6Fleet.Licence.eligibility, is] at h
    | some last => exact ⟨last, rfl, (Emp6Fleet.it_expires_the_day_after_the_last_one l last today known day is).mp h⟩
  · rintro ⟨last, is, passed⟩
    exact (Emp6Fleet.it_expires_the_day_after_the_last_one l last today known day is).mpr passed

/-! ### Cases for the code -/

def chars (c : Char) (n : Nat) : List Char := List.replicate n c

def Unit.text : Unit → String
  | none => "" | known => "7b0e2a54-0000-4000-8000-000000000007" | malformed => "foreign"

def Profile.json (p : Profile) : Json := Json.mkObj [("name", String.ofList p.name),
  ("registration", String.ofList p.registration), ("email", String.ofList p.email), ("phone", String.ofList p.phone),
  ("job", String.ofList p.job), ("unit", p.unit.text)]

def worker : List Char := "Worker A".toList

def marks : List Nat := [0, 9, 10, 31, 32, 127, 133, 159, 160, 0x200b, 0x2028, 0x202a, 0x202e, 0x202f, 0x2065, 0x2066,
  0x2069, 0x206a, 0x3000]

def profiles : List Profile :=
  let sized (most : Nat) : List (List Char) := [chars 'a' most, chars 'a' (most + 1), ' ' :: chars 'a' most ++ [' '],
    chars 'é' (most / 2), 'a' :: chars 'é' (most / 2)]
  let inside : List (List Char) := marks.map fun n => 'a' :: Char.ofNat n :: ['b']
  let around : List (List Char) := marks.map fun n => Char.ofNat n :: worker ++ [Char.ofNat n]
  let names := [[], [' '], ['\t', ' '], worker] ++ sized 200 ++ inside ++ around
  let emails : List String := ["", " ", "team@example.invalid", " TEAM@Example.invalid ", "a@b", "@b", "a@", "a@@b",
    "a@b@c", "a b@c", "ab", "@", "é@b", "a@b\u007f", "a@b~", "a!@b"]
  let phones : List String := ["", " ", "+12345678", " +12345678 ", "+1234567", "+123456789012345", "+1234567890123456",
    "+02345678", "12345678", "+1234567a", "+1234 5678", "+", "+1", "++2345678"]
  names.map ({ name := · })
    ++ (["", " ", " R-01 ", "R\n1"].map String.toList ++ sized 64).map ({ name := worker, registration := · })
    ++ (["", " ", " Role A ", "Role\tA"].map String.toList ++ sized 120).map ({ name := worker, job := · })
    ++ (emails.map String.toList ++ [chars 'a' 252 ++ ['@', 'b'], chars 'a' 253 ++ ['@', 'b']]).map
      ({ name := worker, email := · })
    ++ phones.map (fun s => { name := worker, phone := s.toList })
    ++ [.none, .known, .malformed].map ({ name := worker, unit := · })
    ++ [{ name := worker, registration := ['1'], email := "a@b".toList, phone := "+12345678".toList, job := ['x'],
          unit := .known },
        { registration := ['1'], email := "a@b".toList, phone := "+12345678".toList, job := ['x'], unit := .known }]

def profileCases : Array Json :=
  (profiles.map fun p => vector p.json (match p.canonical with | some v => v.json | none => Json.null)).toArray

/-- Each pair of counts of living accesses, for the same record or two, with none or one already joined. -/
def joinCases : Array Json := Id.run do
  let mut out := #[]
  for sourceLive in ([-1, 0, 1, 2] : List Int) do
    for survivorLive in ([-1, 0, 1, 2] : List Int) do
      for (same, sourceMerged, survivorMerged) in
          [(false, false, false), (true, false, false), (false, true, false), (false, false, true)] do
        let gone (merged : Bool) : Worker := { state := if merged then .terminated else .active, merged }
        let j : Join := { same, source := gone sourceMerged, survivor := gone survivorMerged, sourceLive, survivorLive }
        out := out.push (vector (Json.mkObj [("same", same), ("sourceMerged", sourceMerged),
          ("survivorMerged", survivorMerged), ("sourceLive", toJson sourceLive), ("survivorLive", toJson survivorLive)])
          (Json.mkObj [("joined", match join j with | .ok next => next.merged | .error _ => false)]))
  return out

def vectors : List Vectors := [⟨"organization/employee-profile", ["BR-IDN-006"], profileCases⟩,
  ⟨"organization/join", ["BR-IDN-035"], joinCases⟩]

end Abastevo.OrganizationIdentity
