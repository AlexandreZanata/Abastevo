import Abastevo.Rules.Money
import Abastevo.Rules.MoneyDay
import Abastevo.Rules.AccessExpiry
import Abastevo.Rules.AccessTrail

/-! Identifiers, private files, times and amounts of a company
(`docs/enterprise/contract.md`, B-BR-EMP-08, 15, 16, 18, 21, 22, 31 and 32). -/

namespace Abastevo.Emp0Values

open Lean

/-! ### The identifier of a company. Characters are code points. -/

def lower (c : Nat) : Nat := if 65 ≤ c ∧ c ≤ 90 then c + 32 else c
def isHex (c : Nat) : Bool :=
  decide (48 ≤ c ∧ c ≤ 57) || decide (97 ≤ c ∧ c ≤ 102) || decide (65 ≤ c ∧ c ≤ 70)
def isDash (i : Nat) : Bool := i == 8 || i == 13 || i == 18 || i == 23

def shape : Nat → List Nat → Bool
  | _, [] => true
  | i, c :: rest => (if isDash i then c == 45 else isHex c) && shape (i + 1) rest

/-- `00000000-0000-0000-0000-000000000000`, which names nobody. -/
def nobody : List Nat := (List.range 36).map fun i => if isDash i then 45 else 48

/-- `ParseOrgID`. -/
def parse (raw : List Nat) : Option (List Nat) :=
  let small := raw.map lower
  if raw.length = 36 ∧ shape 0 raw = true ∧ small ≠ nobody then some small else none

theorem lower_facts (c : Nat) :
    lower (lower c) = lower c ∧ isHex (lower c) = isHex c ∧ (lower c == 45) = (c == 45) := by
  unfold lower isHex
  refine ⟨?_, ?_, ?_⟩
  · split
    · rename_i h; rw [ite_eq_right (by omega)]
    · rfl
  · split
    · rename_i h
      rw [Bool.eq_iff_iff]
      simp only [Bool.or_eq_true, decide_eq_true_eq]
      omega
    · rfl
  · split
    · rename_i h
      rw [Bool.eq_iff_iff]
      simp only [beq_iff_eq]
      omega
    · rfl

theorem shape_lower (raw : List Nat) (i : Nat) : shape i (raw.map lower) = shape i raw := by
  induction raw generalizing i with
  | nil => rfl
  | cons c rest ih =>
    simp only [List.map_cons, shape, ih, (lower_facts c).2.1, (lower_facts c).2.2]

theorem lower_twice (raw : List Nat) : (raw.map lower).map lower = raw.map lower := by
  simp only [List.map_map]
  exact List.map_congr_left fun c _ => (lower_facts c).1

/-- The stored identifier reads as itself, has thirty-six characters and is never the empty company. -/
@[rule "B-BR-EMP-08"]
theorem the_stored_identifier_reads_as_itself (raw id : List Nat) (h : parse raw = some id) :
    parse id = some id ∧ id.length = 36 ∧ id ≠ nobody := by
  unfold parse at h
  simp only at h
  split at h
  · rename_i good
    simp only [Option.some.injEq] at h
    subst h
    obtain ⟨long, shaped, somebody⟩ := good
    refine ⟨?_, by simp [long], somebody⟩
    simp only [parse, lower_twice, shape_lower, List.length_map]
    simp [long, shaped, somebody]
  · simp at h

/-- Two spellings are the same company exactly when only the case of the letters differs. -/
@[rule "B-BR-EMP-08"]
theorem only_the_case_of_the_letters_is_free (a b id : List Nat) (h : parse a = some id) :
    parse b = some id ↔ b.map lower = a.map lower := by
  unfold parse at h ⊢
  simp only at h ⊢
  split at h
  · rename_i good
    simp only [Option.some.injEq] at h
    subst h
    constructor
    · intro same
      split at same
      · simpa using same
      · simp at same
    · intro same
      have long : b.length = 36 := by
        have := congrArg List.length same
        simp only [List.length_map] at this
        omega
      have shaped : shape 0 b = true := by
        rw [← shape_lower b 0, same, shape_lower]; exact good.2.1
      simp [long, shaped, same, good.2.2]
  · simp at h

/-! ### The place of a private file -/

def codes (raw : String) : List Nat := raw.toList.map Char.toNat
def text (raw : List Nat) : String := String.ofList (raw.map Char.ofNat)

def canonical (raw : List Nat) : Bool := parse raw == some raw
def digest (raw : List Nat) : Bool :=
  decide (raw.length = 64) && raw.all fun c => decide (48 ≤ c ∧ c ≤ 57) || decide (97 ≤ c ∧ c ≤ 102)

structure File where
  company : List Nat
  document : List Nat
  sha256 : List Nat
  type : String := "image/jpeg"
  bytes : Nat := 1
  revision : Nat := 1
  synthetic : Bool := true
  deriving DecidableEq, Repr

/-- `Object.Key`, for a request of the company `scope`. -/
def File.place (f : File) (scope : List Nat) : Option (List Nat) :=
  if f.company = scope ∧ canonical f.company = true ∧ canonical f.document = true ∧ digest f.sha256 = true
      ∧ AccessTrail.fits f.type f.bytes = true ∧ 1 ≤ f.revision ∧ f.synthetic = true then
    some (codes "org/" ++ (f.company ++ (codes "/doc/" ++ (f.document ++ (codes "/" ++ f.sha256)))))
  else none

theorem canonical_length {raw : List Nat} (h : canonical raw = true) : raw.length = 36 := by
  simp only [canonical, beq_iff_eq] at h
  exact (the_stored_identifier_reads_as_itself raw raw h).2.1

/-- Two files never share a place: another company, another document or other bytes is always another place, so no
write can put one original over another one. -/
@[rule "B-BR-EMP-15"]
theorem two_originals_never_share_a_place (a b : File) (sa sb place : List Nat) (ha : a.place sa = some place)
    (hb : b.place sb = some place) : a.company = b.company ∧ a.document = b.document ∧ a.sha256 = b.sha256 := by
  unfold File.place at ha hb
  split at ha
  · split at hb
    · rename_i ga gb
      simp only [Option.some.injEq] at ha hb
      rw [← hb] at ha
      have one := List.append_inj (List.append_cancel_left ha)
        (by rw [canonical_length ga.2.1, canonical_length gb.2.1])
      have two := List.append_inj (List.append_cancel_left one.2)
        (by rw [canonical_length ga.2.2.1, canonical_length gb.2.2.1])
      exact ⟨one.1, two.1, List.append_cancel_left two.2⟩
    · simp at hb
  · simp at ha

/-- A place is given only inside the folder of the company that asks, and only for a listed type within its size. -/
@[rule "B-BR-EMP-15"]
theorem a_place_is_in_the_folder_of_the_company_that_asks (f : File) (scope place : List Nat)
    (h : f.place scope = some place) :
    codes "org/" ++ scope <+: place ∧ 1 ≤ f.bytes ∧ f.bytes ≤ 10485760
      ∧ (f.type = "application/xml" → f.bytes ≤ 1048576)
      ∧ (f.type = "image/jpeg" ∨ f.type = "image/png" → f.bytes ≤ 5242880) := by
  unfold File.place at h
  split at h
  · rename_i good
    simp only [Option.some.injEq] at h
    have size := (AccessTrail.an_original_has_a_listed_type_and_its_limit f.type f.bytes).mp good.2.2.2.2.1
    refine ⟨⟨_, by rw [← h, good.1, List.append_assoc]⟩, size.1, ?_, ?_, ?_⟩
    · rcases size.2 with h | h | h <;> omega
    · intro is; rcases size.2 with h | h | h <;> simp_all
    · intro is; rcases size.2 with h | h | h <;> rcases is with is | is <;> simp_all
  · simp at h

/-- The link of a file opens nothing for anybody else, for any other file or version, or after five minutes. -/
@[rule "B-BR-EMP-16"]
theorem a_link_opens_nothing_else_and_nothing_later (of ask : AccessExpiry.Ask) (issuedAt now : Nat)
    (h : of ≠ ask ∨ now < issuedAt ∨ issuedAt + 300 ≤ now) :
    AccessExpiry.opens (AccessExpiry.issue of issuedAt) ask now = false := by
  cases o : AccessExpiry.opens (AccessExpiry.issue of issuedAt) ask now with
  | false => rfl
  | true =>
    have time := AccessExpiry.no_link_lives_longer_than_five_minutes _ _ _ o
    have same := AccessExpiry.a_link_opens_only_for_its_member_and_document _ _ _ _ o
    simp only [AccessExpiry.issue] at time
    rcases h with h | h | h
    · exact absurd (by cases of; cases ask; simp_all) h
    · omega
    · omega

/-! ### The session of the company panel. Times are seconds; zero is no time. -/

structure Session where
  created : Nat := 1000
  seen : Nat := 1000
  expires : Nat := 1000 + 8 * 3600
  deriving DecidableEq, Repr

/-- `companysession.Live`. -/
def Session.live (s : Session) (now : Nat) : Bool :=
  s.created != 0 && decide (s.created ≤ s.seen) && decide (s.seen ≤ now) && decide (s.created < s.expires)
    && decide (s.expires ≤ s.created + 8 * 3600) && decide (now < s.expires) && decide (now - s.seen < 30 * 60)

/-- A request at `now`: a living session is seen again, a dead one stays as it was. -/
def Session.use (s : Session) (now : Nat) : Session := if s.live now then { s with seen := now } else s

/-- However busy the panel is, no session works eight hours after it began, or thirty minutes after its last use. -/
@[rule "B-BR-EMP-18"]
theorem no_activity_keeps_a_session_beyond_eight_hours (uses : List Nat) (s : Session) (now : Nat)
    (h : (uses.foldl Session.use s).live now = true) :
    now < s.created + 28800 ∧ now < (uses.foldl Session.use s).seen + 1800 := by
  have kept : ∀ (uses : List Nat) (s : Session),
      (uses.foldl Session.use s).created = s.created := by
    intro uses
    induction uses with
    | nil => intro s; rfl
    | cons u rest ih => intro s; rw [List.foldl_cons, ih]; unfold Session.use; split <;> rfl
  have start := kept uses s
  simp only [Session.live, Bool.and_eq_true, decide_eq_true_eq] at h
  omega

/-- A session that died is not woken up by using it. -/
@[rule "B-BR-EMP-18"]
theorem a_dead_session_stays_dead (s : Session) (dead later : Nat) (h : s.live dead = false) (seen : s.seen ≤ dead)
    (after : dead ≤ later) : (s.use dead).live later = false := by
  simp only [Session.use, h, Bool.false_eq_true, ↓reduceIte]
  cases l : s.live later with
  | false => rfl
  | true =>
    simp only [Session.live, Bool.and_eq_true, decide_eq_true_eq, bne_iff_ne] at l
    have : s.live dead = true := by
      simp only [Session.live, Bool.and_eq_true, decide_eq_true_eq, bne_iff_ne]
      omega
    rw [this] at h
    exact absurd h (by decide)

/-! ### Clocks and periods -/

structure Skew where
  seconds : Int
  nanos : Int
  flagged : Bool
  deriving DecidableEq, Repr

/-- `AssessClockSkew`: device minus server, as whole seconds and the nanoseconds that are left. -/
def skew (device deviceNanos server serverNanos limit : Int) : Option Skew :=
  if limit < 0 then none
  else
    let borrow := decide (deviceNanos < serverNanos)
    let seconds := device - server - (if borrow then 1 else 0)
    let nanos := deviceNanos - serverNanos + (if borrow then 1000000000 else 0)
    some ⟨seconds, nanos, decide (seconds < -limit) || decide (limit < seconds)
      || (decide (seconds = limit) && decide (0 < nanos))⟩

/-- Nothing of the difference is lost, and the flag says exactly that the clocks are further apart than the limit, in
either direction and to the nanosecond. -/
@[rule "B-BR-EMP-32"]
theorem flagged_exactly_beyond_the_limit (device deviceNanos server serverNanos limit : Int) (s : Skew)
    (dn : 0 ≤ deviceNanos ∧ deviceNanos < 1000000000) (sn : 0 ≤ serverNanos ∧ serverNanos < 1000000000)
    (h : skew device deviceNanos server serverNanos limit = some s) :
    let apart := (device * 1000000000 + deviceNanos) - (server * 1000000000 + serverNanos)
    s.seconds * 1000000000 + s.nanos = apart ∧ 0 ≤ s.nanos ∧ s.nanos < 1000000000
      ∧ (s.flagged = true ↔ limit * 1000000000 < apart ∨ apart < -(limit * 1000000000)) := by
  unfold skew at h
  split at h
  · simp at h
  · simp only [Option.some.injEq] at h
    subst h
    by_cases b : deviceNanos < serverNanos
    · simp only [b, decide_true, ↓reduceIte, Bool.or_eq_true, Bool.and_eq_true, decide_eq_true_eq]
      omega
    · simp only [b, decide_false, Bool.false_eq_true, ↓reduceIte, Bool.or_eq_true, Bool.and_eq_true,
        decide_eq_true_eq]
      omega

/-- `InPeriod`; nothing is a period that does not begin before it ends. -/
def inPeriod (at_ start end_ : Int) : Option Bool :=
  if start < end_ then some (decide (start ≤ at_) && decide (at_ < end_)) else none

/-- Two periods, one after the other: each instant of both is in exactly one, and the border is in the second. -/
@[rule "B-BR-EMP-31"]
theorem an_instant_is_in_one_of_two_periods_in_a_row (at_ start middle end_ : Int) (first : start < middle)
    (second : middle < end_) (inside : start ≤ at_ ∧ at_ < end_) :
    inPeriod at_ start middle = some (!decide (middle ≤ at_))
      ∧ inPeriod at_ middle end_ = some (decide (middle ≤ at_)) := by
  simp only [inPeriod, first, second, ↓reduceIte, Option.some.injEq, inside.1, inside.2, decide_true, Bool.true_and,
    Bool.and_true, and_true]
  by_cases h : at_ < middle
  · simp [h, Int.not_le.mpr h]
  · simp [h, Int.not_lt.mp h]

/-- The zone of the unit decides the day, whatever the zone of the company is, and the day is the local one that holds
the instant. -/
@[rule "B-BR-EMP-31"]
theorem the_unit_decides_the_day (company other unit : MoneyDay.Zone) (at_ : Int) :
    (MoneyDay.attributed company (some unit) at_).day = (MoneyDay.attributed other (some unit) at_).day
      ∧ unit.start (MoneyDay.attributed company (some unit) at_).day ≤ at_
      ∧ at_ < unit.start ((MoneyDay.attributed company (some unit) at_).day + 1) :=
  ⟨rfl, (MoneyDay.a_record_is_in_the_local_day_that_holds_its_instant company (some unit) at_ _).mp rfl⟩

/-! ### Amounts -/

/-- What was paid is given back as it was; what is known is calculated also when something else is missing; and a
difference is said only when both sides are known. -/
@[rule "B-BR-EMP-21"]
theorem what_is_known_is_kept_and_nothing_is_invented (r : Money.Record) (a : Money.Answer)
    (h : Money.reconcile r = some a) :
    a.paid = r.paid ∧ (∀ q u, r.quantity = some q → r.price = some u → a.expected = some (Money.expected q u))
      ∧ (a.difference.isSome = true ↔ a.gross.isSome = true ∧ a.expected.isSome = true)
      ∧ (a.warning = true → a.difference.isSome = true) ∧ (a.derived.isSome = true → r.price = none) := by
  simp only [Money.reconcile] at h
  split at h
  · simp only [Option.some.injEq] at h
    subst h
    cases hp : r.paid <;> cases hq : r.quantity <;> cases hu : r.price <;> cases hd : r.discount <;> simp_all
  · simp at h

/-- The warning begins at two centavos, in both directions. -/
@[rule "B-BR-EMP-21"]
theorem one_centavo_is_no_warning (r : Money.Record) (a : Money.Answer) (p q u d : Int)
    (h : Money.reconcile r = some a) (hp : r.paid = some p) (hq : r.quantity = some q) (hu : r.price = some u)
    (hd : r.discount = some d) :
    a.warning = true ↔ 2 ≤ p + d - Money.expected q u ∨ 2 ≤ Money.expected q u - (p + d) := by
  rw [Money.warned_exactly_beyond_one_centavo r a p q u d h hp hq hu hd]
  omega

/-- Every line is answered once, in the order of the lines, and the parts are exactly the amount. -/
@[rule "B-BR-EMP-22"]
theorem every_line_once_in_order_and_exactly_the_amount (source : Nat) (lines : List (Nat × Nat))
    (basis : 0 < Money.total (lines.map (·.2))) :
    (Money.divide source lines).Pairwise (fun a b => a.1 ≤ b.1)
      ∧ ((Money.divide source lines).map (·.1)).Perm (lines.map (·.1))
      ∧ ((Money.divide source lines).map (·.2)).sum = source := by
  refine ⟨?_, ?_, Money.the_parts_sum_exactly_to_the_amount source lines basis⟩
  · have := List.pairwise_mergeSort (le := fun (a b : Nat × Nat) => decide (a.1 ≤ b.1))
      (by intro a b c; simp only [decide_eq_true_eq]; omega)
      (by intro a b; simp only [Bool.or_eq_true, decide_eq_true_eq]; omega)
    simpa [Money.divide] using this _
  · unfold Money.divide
    refine ((List.mergeSort_perm _ _).map _).trans ?_
    simp only [Money.give, List.map_append, List.map_map, Function.comp_def]
    rw [← List.map_append, List.take_append_drop]
    refine ((List.mergeSort_perm _ _).map _).trans ?_
    simp [Money.shares, Function.comp_def]

/-- A known zero is divided into known zeros. -/
@[rule "B-BR-EMP-22"]
theorem a_known_zero_gives_known_zeros (lines : List (Nat × Nat)) (basis : 0 < Money.total (lines.map (·.2)))
    (part : Nat × Nat) (h : part ∈ Money.divide 0 lines) : part.2 = 0 := by
  have none_ := Money.the_parts_sum_exactly_to_the_amount 0 lines basis
  have small : ∀ (l : List Nat) (x : Nat), x ∈ l → l.sum = 0 → x = 0 := by
    intro l
    induction l with
    | nil => intro x h; simp at h
    | cons y rest ih =>
      intro x mem zero
      rw [List.sum_cons] at zero
      rcases List.mem_cons.mp mem with same | later
      · omega
      · exact ih x later (by omega)
  exact small _ _ (List.mem_map_of_mem h) none_

/-! ### Cases -/

def someone : String := "7b0e2a54-0000-4000-8000-000000000001"
def another : String := "7b0e2a54-0000-4000-8000-00000000000a"

def idCases : Array Json :=
  ([someone, "7B0E2A54-0000-4000-8000-00000000000A", "7b0E2a54-0000-4000-8000-00000000000A",
    "00000000-0000-0000-0000-000000000000", "00000000-0000-0000-0000-000000000001",
    "ffffffff-ffff-ffff-ffff-ffffffffffff", "FFFFFFFF-FFFF-FFFF-FFFF-FFFFFFFFFFFF", "",
    "7b0e2a54-0000-4000-8000-00000000001", "7b0e2a54-0000-4000-8000-0000000000001",
    "7b0e2a5400004000800000000000001", "7b0e2a54000040008000000000000001", " 7b0e2a54-0000-4000-8000-00000000000",
    "7b0e2a54-0000-4000-8000-00000000000 ", "{b0e2a54-0000-4000-8000-00000000000}",
    "7b0e2a5-40000-4000-8000-000000000001", "7b0e2a54-00004-000-8000-000000000001",
    "7b0e2a54-0000-40008-000-000000000001", "7b0e2a54-0000-4000-80000-00000000001",
    "7b0e2a54-0000-4000-8000-00000000000-", "7b0e2a54-0000-4000-8000--00000000001",
    "7b0e2a54-0000-4000-8000-0000000000--", "-b0e2a5--0000-4000-8000-000000000001",
    "gb0e2a54-0000-4000-8000-000000000001", "Gb0e2a54-0000-4000-8000-000000000001",
    "/b0e2a54-0000-4000-8000-000000000001", ":b0e2a54-0000-4000-8000-000000000001",
    "@b0e2a54-0000-4000-8000-000000000001", "`b0e2a54-0000-4000-8000-000000000001",
    "7b0e2a54_0000_4000_8000_000000000001", "7b0e2a54-0000-4000-8000-00000000000é",
    "7b0e2a54-0000-4000-8000-0000000000é", "0x0e2a54-0000-4000-8000-000000000001"] :
    List String).toArray.map fun (raw : String) =>
    vector (Json.str raw) (((parse (codes raw)).map text).getD "")

def sampleDigest : String := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

def placeCases : Array Json := Id.run do
  let mut out := #[]
  let base : File := { company := codes someone, document := codes another, sha256 := codes sampleDigest }
  let add (f : File) (scope : String := someone) : Json :=
    vector (Json.mkObj [("company", text f.company), ("document", text f.document), ("sha256", text f.sha256),
      ("type", f.type), ("bytes", f.bytes), ("revision", f.revision), ("synthetic", f.synthetic), ("scope", scope)])
      (((f.place (codes scope)).map text).getD "")
  for f in [base, { base with document := codes someone }, { base with company := codes another },
      { base with document := codes "7B0E2A54-0000-4000-8000-00000000000A" }, { base with document := [] },
      { base with document := codes "00000000-0000-0000-0000-000000000000" }, { base with document := codes "../x" },
      { base with sha256 := codes sampleDigest.toUpper }, { base with sha256 := (codes sampleDigest).drop 1 },
      { base with sha256 := 48 :: codes sampleDigest }, { base with revision := 0 }, { base with revision := 2 },
      { base with synthetic := false }] do
    out := out.push (add f)
  out := out.push (add base another)
  out := out.push (add { base with company := codes another } another)
  for (type, most) in [("image/jpeg", 5242880), ("image/png", 5242880), ("application/pdf", 10485760),
      ("application/xml", 1048576), ("image/webp", 1), ("", 1)] do
    for bytes in ([0, 1, most, most + 1] : List Nat) do
      out := out.push (add { base with type, bytes })
  return out

def sessionCases : Array Json := Id.run do
  let mut out := #[]
  let add (s : Session) (now : Nat) : Json :=
    vector (Json.mkObj [("created", s.created), ("seen", s.seen), ("expires", s.expires), ("now", now)])
      (toJson (s.live now))
  for seen in [999, 1000, 1001, 20000, 29000] do
    for now in ([seen - 1, seen, seen + 1, seen + 1799, seen + 1800, seen + 1801, 29799, 29800] : List Nat) do
      out := out.push (add { seen } now)
  for expires in [999, 1000, 1001, 1500, 29799, 29800, 29801] do
    for now in ([1000, expires - 1, expires] : List Nat) do
      out := out.push (add { expires } now)
  out := out.push (add { created := 0, seen := 0, expires := 100 } 1)
  return out

def skewCases : Array Json := Id.run do
  let mut out := #[]
  let add (device deviceNanos server serverNanos limit : Int) : Json :=
    vector (Json.mkObj [("device", toJson device), ("deviceNanos", toJson deviceNanos), ("server", toJson server),
      ("serverNanos", toJson serverNanos), ("limit", toJson limit)])
      (match skew device deviceNanos server serverNanos limit with
        | none => Json.mkObj [("refused", true), ("seconds", 0), ("nanos", 0), ("flagged", false)]
        | some s => Json.mkObj [("refused", false), ("seconds", toJson s.seconds), ("nanos", toJson s.nanos),
            ("flagged", s.flagged)])
  for limit in ([0, 1, 300] : List Int) do
    for away in ([-limit - 1, -limit, 0, limit, limit + 1] : List Int) do
      for (deviceNanos, serverNanos) in ([(0, 0), (1, 0), (0, 1), (999999999, 0), (0, 999999999), (5, 5)] :
          List (Int × Int)) do
        out := out.push (add (100000 + away) deviceNanos 100000 serverNanos limit)
  for limit in ([-1, -300] : List Int) do
    out := out.push (add 100000 0 100000 0 limit)
  return out

def periodCases : Array Json := Id.run do
  let mut out := #[]
  for (start, end_) in ([(100, 200), (200, 300), (100, 100), (200, 100), (-50, 50)] : List (Int × Int)) do
    for at_ in ([-51, -50, 0, 49, 50, 99, 100, 101, 199, 200, 201, 299, 300] : List Int) do
      out := out.push (vector (Json.mkObj [("at", toJson at_), ("start", toJson start), ("end", toJson end_)])
        (match inPeriod at_ start end_ with | none => "refused" | some true => "in" | some false => "out"))
  return out

def vectors : List Vectors :=
  [⟨"emp0/organization-id", ["B-BR-EMP-08"], idCases⟩, ⟨"emp0/private-place", ["B-BR-EMP-15"], placeCases⟩,
   ⟨"emp0/company-session", ["B-BR-EMP-18"], sessionCases⟩, ⟨"emp0/clock-skew", ["B-BR-EMP-32"], skewCases⟩,
   ⟨"emp0/period", ["B-BR-EMP-31"], periodCases⟩]

end Abastevo.Emp0Values
