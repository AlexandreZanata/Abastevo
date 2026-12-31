import Abastevo.Kernel.Contract

/-! Market data for companies: the sources that may be used, the keys that read them, and what may be said about two
surveys (`docs/enterprise/contract.md`, B-BR-EMP-612, 613, 615, 626 and 627). -/

namespace Abastevo.Emp6Data

open Lean

/-! ### Keys. Times are seconds. -/

inductive KeyState | active | rotating | revoked | expired
  deriving DecidableEq, Repr

namespace KeyState
def all : List KeyState := [.active, .rotating, .revoked, .expired]
def code : KeyState → String
  | active => "ACTIVE" | rotating => "ROTATING" | revoked => "REVOKED" | expired => "EXPIRED"
end KeyState

structure Key where
  state : KeyState := .active
  scopes : List String := ["regional.read"]
  issued : Nat := 100
  expires : Nat := 200
  overlap : Nat := 0
  deriving DecidableEq, Repr

/-- `Key.LiveAt`. -/
def live (k : Key) (now : Nat) (need : String) : Bool :=
  now ≠ 0 && decide (k.issued ≤ now) && decide (now < k.expires) && k.scopes.contains need &&
    (k.state == .active || k.state == .rotating && decide (now < k.overlap))

/-- `Key.DisplayStateAt`: what the panel says of a key. -/
def shown (k : Key) (now : Nat) : KeyState :=
  if k.state ≠ .revoked ∧ (k.expires ≤ now ∨ k.state = .rotating ∧ k.overlap ≤ now) then .expired else k.state

inductive KeyRefusal | conflict | denied
  deriving DecidableEq, Repr

/-- `Key.CanRotate`: nothing is the answer that lets the new key in. -/
def rotation (k : Key) (scopes : List String) (overlap expires now : Nat) : Option KeyRefusal :=
  if k.state ≠ .active ∨ now < k.issued ∨ k.expires ≤ now ∨ expires ≤ now ∨ overlap < now ∨ k.expires < overlap ∨
      expires < overlap then some .conflict
  else if scopes.all k.scopes.contains then none else some .denied

/-- The old key and the new one after a rotation. -/
def old (k : Key) (overlap : Nat) : Key := { k with state := .rotating, overlap }
def new (scopes : List String) (expires now : Nat) : Key := { scopes, issued := now, expires }

/-- A key reads only inside its own time and scope, and a revoked one never reads again. -/
@[rule "B-BR-EMP-613"]
theorem a_key_reads_only_its_scope_and_time (k : Key) (now : Nat) (need : String) (h : live k now need = true) :
    need ∈ k.scopes ∧ k.issued ≤ now ∧ now < k.expires ∧ k.state ≠ .revoked ∧
      (k.state = .rotating → now < k.overlap) := by
  simp only [live, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq, beq_iff_eq, List.contains_iff_mem] at h
  obtain ⟨⟨⟨⟨_, from_⟩, to⟩, scope⟩, state⟩ := h
  refine ⟨scope, from_, to, ?_, fun r => ?_⟩
  · intro r; rcases state with s | s <;> simp_all
  · rcases state with s | s
    · simp_all
    · exact s.2

/-- A rotation gives no scope that the old key did not have. -/
@[rule "B-BR-EMP-613"]
theorem a_rotation_never_widens_the_scope (k : Key) (scopes : List String) (overlap expires now later : Nat)
    (need : String) (h : rotation k scopes overlap expires now = none)
    (reads : live (new scopes expires now) later need = true) : need ∈ k.scopes := by
  simp only [rotation] at h
  split at h
  · cases h
  · split at h
    · rename_i _ inside
      have := (a_key_reads_only_its_scope_and_time _ _ _ reads).1
      simp only [new] at this
      simpa using List.all_eq_true.mp inside need this
    · cases h

/-- The old key ends with the recorded overlap, which is never after its own end, and until then the new key already
reads the same scope: a partner that changes the key in that time loses no request. -/
@[rule "B-BR-EMP-613"]
theorem the_overlap_has_both_keys_and_then_one (k : Key) (scopes : List String) (overlap expires now later : Nat)
    (need : String) (h : rotation k scopes overlap expires now = none) (after : now ≤ later) :
    (live (old k overlap) later need = true → later < overlap ∧ later < k.expires) ∧
    (live (old k overlap) later need = true → need ∈ scopes → live (new scopes expires now) later need = true) := by
  simp only [rotation] at h
  split at h
  · cases h
  · rename_i ok
    have reads := a_key_reads_only_its_scope_and_time (old k overlap) later need
    simp only [old] at reads
    refine ⟨fun l => ⟨(reads l).2.2.2.2 trivial, (reads l).2.2.1⟩, fun l m => ?_⟩
    have := (reads l).2.2.2.2 trivial
    have := (reads l).2.1
    simp only [live, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq, beq_iff_eq, List.contains_iff_mem]
    simp only [new]
    have some_time : later ≠ 0 := by intro z; simp [live, z] at l
    refine ⟨⟨⟨⟨some_time, after⟩, ?_⟩, m⟩, .inl trivial⟩; omega

/-- Only a live key can be rotated, so a revoked or replaced one never gives birth to another. -/
@[rule "B-BR-EMP-613"]
theorem only_a_live_key_is_rotated (k : Key) (scopes : List String) (overlap expires now : Nat) (born : k.issued ≠ 0)
    (h : rotation k scopes overlap expires now = none) (need : String) (m : need ∈ k.scopes) :
    live k now need = true := by
  simp only [rotation] at h
  split at h
  · cases h
  · rename_i ok
    simp only [not_or, Decidable.not_not] at ok
    simp only [live, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq, beq_iff_eq, List.contains_iff_mem]
    exact ⟨⟨⟨⟨by omega, by omega⟩, by omega⟩, m⟩, .inl ok.1⟩

/-- The panel says that a key works exactly when it does. -/
@[rule "B-BR-EMP-613"]
theorem the_panel_tells_the_truth_about_a_key (k : Key) (now : Nat) (need : String) (m : need ∈ k.scopes)
    (born : k.issued ≤ now) (some_time : now ≠ 0) :
    live k now need = true ↔ shown k now = .active ∨ shown k now = .rotating := by
  have scope : k.scopes.contains need = true := by simpa using m
  obtain ⟨state, scopes, issued, expires, overlap⟩ := k
  simp only at scope born
  cases state <;> simp only [live, shown, scope, born] <;> by_cases a : expires ≤ now <;>
    by_cases b : overlap ≤ now <;> simp [a, b] <;> omega

/-! ### Sources. Digests and identifiers are numbers, and zero is a malformed one. -/

structure Pin where
  source : Nat
  digest : Nat
  revision : Int
  deriving DecidableEq, Repr

inductive Rights | pending | approved | withdrawn
  deriving DecidableEq, Repr

namespace Rights
def all : List Rights := [.pending, .approved, .withdrawn]
def code : Rights → String | pending => "RIGHTS_PENDING" | approved => "APPROVED" | withdrawn => "WITHDRAWN"
end Rights

structure Review where
  pin : Pin
  rights : Rights := .approved
  licence : Bool := true
  attribution : Bool := true
  deriving DecidableEq, Repr

def states : List String := ["AC", "AL", "AP", "AM", "BA", "CE", "DF", "ES", "GO", "MA", "MT", "MS", "MG", "PA", "PB",
  "PR", "PE", "PI", "RJ", "RN", "RS", "RO", "RR", "SC", "SP", "SE", "TO"]

/-- Source 1 is the public registry of stations and source 2 the official prices. -/
structure Dataset where
  revision : Int := 1
  state : String := "MT"
  stations : Int := 5
  method : Bool := true
  snapshot : Nat := 9
  official : Nat := 3
  registry : Pin := ⟨1, 11, 1⟩
  prices : Pin := ⟨2, 12, 1⟩
  deriving DecidableEq, Repr

def Pin.complete (p : Pin) (source : Nat) : Bool := p.source == source && p.digest ≠ 0 && decide (1 ≤ p.revision)

/-- `Definition.Validate`. -/
def Dataset.complete (d : Dataset) : Bool :=
  decide (1 ≤ d.revision) && states.contains d.state && decide (5 ≤ d.stations) && d.method && d.snapshot ≠ 0 &&
    d.official ≠ 0 && d.registry.complete 1 && d.prices.complete 2

inductive Admission | admitted | invalid | pending
  deriving DecidableEq, Repr

def Admission.code : Admission → String | admitted => "" | invalid => "INVALID" | pending => "PENDING"

/-- `Definition.CheckAdmission`, with the latest review of each input. -/
def admission (d : Dataset) (reviews : List Review) : Admission :=
  if d.complete = false then .invalid
  else if reviews.length = 2 ∧ (∀ r ∈ reviews, r.rights = .approved ∧ r.licence = true ∧ r.attribution = true ∧
      (r.pin = d.registry ∨ r.pin = d.prices)) ∧ (∃ r ∈ reviews, r.pin = d.registry) ∧ ∃ r ∈ reviews, r.pin = d.prices
    then .admitted else .pending

/-- A dataset is used only when each of its two inputs has its own approval, with a licence and a source to name. -/
@[rule "B-BR-EMP-612"]
theorem each_input_needs_its_own_approval (d : Dataset) (reviews : List Review)
    (h : admission d reviews = .admitted) : ∀ pin, pin = d.registry ∨ pin = d.prices → ∃ r ∈ reviews, r.pin = pin ∧
      r.rights = .approved ∧ r.licence = true ∧ r.attribution = true := by
  simp only [admission] at h
  split at h
  · cases h
  · split at h
    · rename_i ok
      obtain ⟨_, all, ⟨a, am, ap⟩, b, bm, bp⟩ := ok
      rintro pin (rfl | rfl)
      · exact ⟨a, am, ap, (all a am).1, (all a am).2.1, (all a am).2.2.1⟩
      · exact ⟨b, bm, bp, (all b bm).1, (all b bm).2.1, (all b bm).2.2.1⟩
    · cases h

/-- One withdrawn or pending review, or a review of any other file, keeps the dataset held. -/
@[rule "B-BR-EMP-612"]
theorem one_withdrawn_or_foreign_review_holds_the_dataset (d : Dataset) (reviews : List Review) (r : Review)
    (m : r ∈ reviews) (bad : r.rights ≠ .approved ∨ r.pin ≠ d.registry ∧ r.pin ≠ d.prices) :
    admission d reviews ≠ .admitted := by
  simp only [admission]
  split
  · simp
  · split
    · rename_i ok
      obtain ⟨_, all, _⟩ := ok
      have := all r m
      rcases bad with b | ⟨b, c⟩
      · exact absurd this.1 b
      · rcases this.2.2.2 with e | e
        · exact absurd e b
        · exact absurd e c
    · simp

/-- What the public export says that it is made of. -/
structure Manifest where
  known : Bool := true
  snapshot : Nat := 9
  directory : Bool := true
  forum : Bool := false
  posts : Int := 0
  files : List (String × Nat) := [("stations.jsonl", 11), ("revisions.jsonl", 21), ("prices.jsonl", 22)]
  official : List (Nat × Nat) := [(3, 12)]

def fileNames : List String := ["stations.jsonl", "revisions.jsonl", "prices.jsonl"]

/-- `Definition.MatchManifest`: nothing is a definition that is not complete. -/
def bound (d : Dataset) (m : Manifest) : Option Bool :=
  if d.complete = false then none
  else some (m.known && m.snapshot == d.snapshot && m.directory && !m.forum && m.posts == 0 && m.files.length == 3 &&
    decide (m.files.map (·.1)).Nodup && m.files.all (fun f => fileNames.contains f.1 && f.2 ≠ 0 &&
      (f.1 ≠ "stations.jsonl" || f.2 == d.registry.digest)) &&
    m.official.all (fun o => o.1 ≠ d.official || o.2 == d.prices.digest) &&
    (m.official.filter (fun o => o.1 == d.official)).length == 1)

theorem inside_and_as_long {α : Type} [DecidableEq α] (a b : List α) (once : a.Nodup) (inside : ∀ x ∈ a, x ∈ b)
    (long : b.length ≤ a.length) : ∀ x ∈ b, x ∈ a := by
  induction a generalizing b with
  | nil => intro x h; have : b = [] := List.length_eq_zero_iff.mp (by simpa using long); simp [this] at h
  | cons y rest ih =>
    simp only [List.nodup_cons] at once
    have here : y ∈ b := inside y (by simp)
    intro x h
    by_cases e : x = y
    · simp [e]
    · refine List.mem_cons_of_mem _ (ih (b.erase y) once.2 (fun z hz => ?_) ?_ x ?_)
      · have other : z ≠ y := fun e => once.1 (e ▸ hz)
        exact (List.mem_erase_of_ne other).mpr (inside z (by simp [hz]))
      · rw [List.length_erase_of_mem here]; simp only [List.length_cons] at long; omega
      · exact (List.mem_erase_of_ne e).mpr h

/-- The export behind a dataset has the three official files and nothing else, no text of the forum, the reviewed
registry, and one price revision whose content is the reviewed one. -/
@[rule "B-BR-EMP-612" "B-BR-EMP-615"]
theorem only_the_reviewed_official_files_are_read (d : Dataset) (m : Manifest) (h : bound d m = some true) :
    m.forum = false ∧ m.posts = 0 ∧ (∀ f ∈ m.files, f.1 ∈ fileNames) ∧ (∀ n ∈ fileNames, ∃ f ∈ m.files, f.1 = n) ∧
      ("stations.jsonl", d.registry.digest) ∈ m.files ∧ (d.official, d.prices.digest) ∈ m.official ∧
      ∀ o ∈ m.official, o.1 = d.official → o.2 = d.prices.digest := by
  simp only [bound] at h
  split at h
  · cases h
  · simp only [Option.some.injEq, Bool.and_eq_true, beq_iff_eq, decide_eq_true_eq, List.all_eq_true, Bool.or_eq_true,
      Bool.not_eq_eq_eq_not, Bool.not_true, List.contains_iff_mem] at h
    obtain ⟨⟨⟨⟨⟨⟨⟨_, forum⟩, posts⟩, three⟩, once⟩, files⟩, official⟩, single⟩ := h
    have names : ∀ n ∈ fileNames, n ∈ m.files.map (·.1) := inside_and_as_long _ _ once
      (fun n k => by obtain ⟨f, fm, rfl⟩ := List.mem_map.mp k; exact (files f fm).1.1) (by simp [three, fileNames])
    have named : ∀ n ∈ fileNames, ∃ f ∈ m.files, f.1 = n := fun n k => List.mem_map.mp (names n k)
    refine ⟨forum, posts, fun f fm => (files f fm).1.1, named, ?_, ?_, fun o om n => ?_⟩
    · obtain ⟨f, fm, n⟩ := named "stations.jsonl" (by simp [fileNames])
      have := (files f fm).2
      simp only [n, ne_eq, not_true_eq_false, false_or] at this
      have same : f = ("stations.jsonl", d.registry.digest) := Prod.ext n this
      exact same ▸ fm
    · obtain ⟨o, only⟩ := List.length_eq_one_iff.mp single
      have om := List.mem_filter.mp (only ▸ List.mem_singleton_self o : o ∈ m.official.filter _)
      simp only [beq_iff_eq] at om
      have := official o om.1
      simp only [om.2, ne_eq, not_true_eq_false, false_or] at this
      have same : o = (d.official, d.prices.digest) := Prod.ext om.2 this
      exact same ▸ om.1
    · have := official o om
      simpa [n] using this

/-! ### Samples and what they say. Days are numbers and zero is a malformed one. -/

structure Sample where
  fuel : String := "DIESEL_S10"
  unit : String := "L"
  stations : Int := 10
  observations : Int := 12
  sum : Int := 60000
  low : Int := 5000
  high : Int := 7000
  deriving DecidableEq, Repr

def unitOf : String → Option String
  | "ETHANOL" | "GASOLINE_REGULAR" | "GASOLINE_ADDITIVED" | "GASOLINE_PREMIUM_GRADE" | "DIESEL_S500"
  | "DIESEL_S10" => some "L"
  | "CNG" => some "M3" | "LPG_P13" => some "KG_13" | _ => none

/-- `Sample.Valid`. -/
def Sample.valid (s : Sample) (threshold : Int) : Bool :=
  unitOf s.fuel == some s.unit && decide (threshold ≤ s.stations) && decide (s.stations ≤ s.observations) &&
    decide (1 ≤ s.low) && decide (s.high ≤ 1000000) && decide (s.low ≤ s.high) &&
    decide (s.stations * s.low ≤ s.sum) && decide (s.sum ≤ s.stations * s.high)

/-- `Series.Validate`; the dates and the address of the source are two answers. -/
def published (dates source : Bool) (samples : List Sample) (threshold : Int) : Bool :=
  dates && source && decide (samples.map (·.fuel)).Nodup && samples.all (·.valid threshold)

/-- What is published has, for each fuel once, enough stations and a mean between its own lowest and highest price. -/
@[rule "B-BR-EMP-615"]
theorem no_small_or_impossible_sample_is_published (dates source : Bool) (samples : List Sample) (threshold : Int)
    (h : published dates source samples threshold = true) : (samples.map (·.fuel)).Nodup ∧ ∀ s ∈ samples,
      threshold ≤ s.stations ∧ s.stations * s.low ≤ s.sum ∧ s.sum ≤ s.stations * s.high := by
  simp only [published, Bool.and_eq_true, decide_eq_true_eq, List.all_eq_true] at h
  refine ⟨h.1.2, fun s m => ?_⟩
  have := h.2 s m
  simp only [Sample.valid, Bool.and_eq_true, decide_eq_true_eq] at this
  exact ⟨this.1.1.1.1.1.1.2, this.1.2, this.2⟩

structure Survey where
  revision : Int := 1
  region : String := "MT"
  method : String := "m1"
  start : Nat := 10
  stop : Nat := 16
  minimum : Int := 5
  sample : Sample := {}
  deriving DecidableEq, Repr

inductive Move | unavailable | unchanged | increase | decrease
  deriving DecidableEq, Repr

def Move.code : Move → String
  | unavailable => "UNAVAILABLE" | unchanged => "UNCHANGED" | increase => "INCREASE" | decrease => "DECREASE"

/-- The two surveys of a watch can be compared. -/
def follows (b n : Survey) : Bool :=
  b.stop ≠ 0 && n.stop ≠ 0 && decide (b.stop < n.stop) && decide (1 ≤ b.revision) && decide (b.revision < n.revision) &&
    states.contains b.region && b.region == n.region && b.method ≠ "" && b.method == n.method &&
    decide (5 ≤ b.minimum) && decide (5 ≤ n.minimum) && b.sample.fuel == n.sample.fuel &&
    b.sample.unit == n.sample.unit && b.sample.valid b.minimum && n.sample.valid n.minimum

/-- The mean of `b` is below the mean of `n`; both have stations. -/
def below (b n : Sample) : Prop := b.sum * n.stations < n.sum * b.stations

instance (b n : Sample) : Decidable (below b n) := inferInstanceAs (Decidable (_ < _))

/-- `CompareWatchObservations`. -/
def move (b n : Survey) : Move :=
  if follows b n = false then .unavailable
  else if below b.sample n.sample then .increase
  else if below n.sample b.sample then .decrease
  else .unchanged

/-- A change is told only between two surveys of the same place, method, fuel and unit, both with enough stations, and
only about the later one. -/
@[rule "B-BR-EMP-626"]
theorem a_change_compares_like_with_like (b n : Survey) (h : move b n ≠ .unavailable) :
    b.region = n.region ∧ b.method = n.method ∧ b.sample.fuel = n.sample.fuel ∧ b.sample.unit = n.sample.unit ∧
      b.stop < n.stop ∧ b.revision < n.revision ∧ 5 ≤ b.sample.stations ∧ 5 ≤ n.sample.stations := by
  have f : follows b n = true := by
    cases e : follows b n
    · simp [move, e] at h
    · rfl
  simp only [follows, Sample.valid, Bool.and_eq_true, decide_eq_true_eq, beq_iff_eq] at f
  obtain ⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨_, _⟩, later⟩, _⟩, newer⟩, _⟩, region⟩, _⟩, method⟩, bm⟩, nm⟩, fuel⟩, unit⟩, bs⟩, ns⟩ := f
  exact ⟨region, method, fuel, unit, later, newer, by have := bs.1.1.1.1.1.1.2; omega,
    by have := ns.1.1.1.1.1.1.2; omega⟩

/-- What is told is the direction of the mean: a rise is told only when the later mean is higher and a fall only when
it is lower, whatever the number of stations. -/
@[rule "B-BR-EMP-626"]
theorem a_change_tells_the_direction_of_the_mean (b n : Survey) :
    (move b n = .increase → below b.sample n.sample) ∧ (move b n = .decrease → below n.sample b.sample) ∧
    (move b n = .unchanged → b.sample.sum * n.sample.stations = n.sample.sum * b.sample.stations) := by
  simp only [move]
  split
  · simp
  · split
    · rename_i up; simp [up]
    · split
      · rename_i down; simp [down]
      · rename_i up down; simp only [below] at up down; simp; omega

/-- The same survey again, or the pair in the other order, tells nothing: one change is never told twice. -/
@[rule "B-BR-EMP-626"]
theorem a_repeated_or_older_survey_tells_nothing (b n : Survey) :
    move b b = .unavailable ∧ (move b n ≠ .unavailable → move n b = .unavailable) := by
  constructor
  · simp [move, follows]
  · intro h
    have := (a_change_compares_like_with_like b n h).2.2.2.2.1
    have : ¬n.stop < b.stop := by omega
    simp [move, follows, this]

inductive Readiness | available | incomparable | insufficient
  deriving DecidableEq, Repr

def Readiness.code : Readiness → String
  | available => "AVAILABLE" | incomparable => "INCOMPARABLE_BASIS" | insufficient => "INSUFFICIENT_COVERAGE"

/-- A fraction in its lowest terms. -/
def lowest (num : Int) (den : Nat) : Int × Nat :=
  let g := Nat.gcd num.natAbs den
  (num / (g : Int), den / g)

/-- Same place and one period after the other, or two places in the same period. -/
def comparable (b r : Survey) : Bool :=
  states.contains b.region && states.contains r.region && b.method ≠ "" && b.method == r.method &&
    b.sample.fuel == r.sample.fuel && b.sample.unit == r.sample.unit && b.start ≠ 0 && decide (b.start ≤ b.stop) &&
    r.start ≠ 0 && decide (r.start ≤ r.stop) &&
    if b.region = r.region then decide (b.stop < r.start) else b.start == r.start && b.stop == r.stop

/-- `CompareMarket`: the difference of the two means, in thousandths of real for each unit. -/
def market (b r : Survey) : Readiness × Option (Int × Nat) :=
  if (decide (5 ≤ b.minimum) && decide (5 ≤ r.minimum) && b.sample.valid b.minimum && r.sample.valid r.minimum) = false
    then (.insufficient, none)
  else if comparable b r = false then (.incomparable, none)
  else (.available, some (lowest (r.sample.sum * b.sample.stations - b.sample.sum * r.sample.stations)
    (b.sample.stations * r.sample.stations).toNat))

theorem lowest_exact (num : Int) (den : Nat) : (lowest num den).1 * den = num * (lowest num den).2 := by
  simp only [lowest]
  have a : ((Nat.gcd num.natAbs den : Nat) : Int) ∣ num := Int.ofNat_dvd_left.mpr (Nat.gcd_dvd_left ..)
  have b : Nat.gcd num.natAbs den ∣ den := Nat.gcd_dvd_right ..
  generalize Nat.gcd num.natAbs den = g at a b
  obtain ⟨x, hx⟩ := a
  obtain ⟨y, hy⟩ := b
  by_cases z : g = 0
  · subst z; simp at hx hy; simp [hx, hy]
  · have p : 0 < g := Nat.pos_of_ne_zero z
    have i : (g : Int) ≠ 0 := by omega
    rw [hx, hy, Int.mul_ediv_cancel_left _ i, Nat.mul_div_cancel_left _ p, Int.natCast_mul]
    rw [← Int.mul_assoc, Int.mul_comm x]

/-- A difference is given only between comparable surveys with enough stations: one place in two periods that do not
overlap, or two places in the same period, always with the same method, fuel and unit. -/
@[rule "B-BR-EMP-627"]
theorem a_difference_needs_a_comparable_basis (b r : Survey) (d : Int × Nat) (h : (market b r).2 = some d) :
    (market b r).1 = .available ∧ b.method = r.method ∧ b.sample.fuel = r.sample.fuel ∧
      b.sample.unit = r.sample.unit ∧ 5 ≤ b.sample.stations ∧ 5 ≤ r.sample.stations ∧
      (b.region = r.region ∧ b.stop < r.start ∨ b.region ≠ r.region ∧ b.start = r.start ∧ b.stop = r.stop) := by
  have ready : (market b r).1 = .available := by
    simp only [market] at h ⊢
    split at h
    · cases h
    · split at h
      · cases h
      · rename_i enough basis; simp only [enough, basis, Bool.true_eq_false, ite_false]
  refine ⟨ready, ?_⟩
  simp only [market] at h
  split at h
  · cases h
  · split at h
    · cases h
    · rename_i enough basis
      simp only [Bool.not_eq_false] at enough basis
      simp only [Sample.valid, Bool.and_eq_true, decide_eq_true_eq] at enough
      simp only [comparable, Bool.and_eq_true, beq_iff_eq, decide_eq_true_eq] at basis
      obtain ⟨⟨⟨⟨⟨⟨⟨⟨_, method⟩, fuel⟩, unit⟩, _⟩, _⟩, _⟩, _⟩, place⟩ := basis
      refine ⟨method, fuel, unit, by have := enough.1.2.1.1.1.1.1.1.2; omega,
        by have := enough.2.1.1.1.1.1.1.2; omega, ?_⟩
      split at place
      · rename_i same; exact .inl ⟨same, by simpa using place⟩
      · rename_i other; exact .inr ⟨other, by simpa using place⟩

/-- The difference is exact, never rounded: times the stations of both, it is the difference of the two sums. -/
@[rule "B-BR-EMP-627"]
theorem a_difference_is_exact (b r : Survey) (d : Int × Nat) (h : (market b r).2 = some d) :
    d.1 * (b.sample.stations * r.sample.stations) =
      (r.sample.sum * b.sample.stations - b.sample.sum * r.sample.stations) * d.2 := by
  have basis := a_difference_needs_a_comparable_basis b r d h
  have positive : 0 ≤ b.sample.stations * r.sample.stations := Int.mul_nonneg (by omega) (by omega)
  simp only [market] at h
  split at h
  · cases h
  · split at h
    · cases h
    · simp only [Option.some.injEq] at h
      subst h
      have := lowest_exact (r.sample.sum * b.sample.stations - b.sample.sum * r.sample.stations)
        (b.sample.stations * r.sample.stations).toNat
      rwa [Int.toNat_of_nonneg positive] at this

/-- Two places compared in the other order give the opposite difference, so no order hides or invents one. -/
@[rule "B-BR-EMP-627"]
theorem two_places_in_the_other_order_give_the_opposite (b r : Survey) (d e : Int × Nat)
    (h : (market b r).2 = some d) (k : (market r b).2 = some e) : e.1 = -d.1 ∧ e.2 = d.2 := by
  simp only [market] at h k
  split at h
  · cases h
  · split at h
    · cases h
    · split at k
      · cases k
      · split at k
        · cases k
        · simp only [Option.some.injEq] at h k
          subst h; subst k
          have turned : b.sample.sum * r.sample.stations - r.sample.sum * b.sample.stations =
              -(r.sample.sum * b.sample.stations - b.sample.sum * r.sample.stations) := by omega
          rw [turned, Int.mul_comm r.sample.stations b.sample.stations]
          simp only [lowest, Int.natAbs_neg]
          exact ⟨Int.neg_ediv_of_dvd (Int.ofNat_dvd_left.mpr (Nat.gcd_dvd_left ..)), trivial⟩

/-! ### Cases for the code -/

def keyJson (k : Key) : Json := Json.mkObj [("state", k.state.code), ("scopes", toJson k.scopes),
  ("issued", k.issued), ("expires", k.expires), ("overlap", k.overlap)]

def liveCases : Array Json :=
  let keys := KeyState.all.flatMap fun s => [0, 150, 200, 250].map fun o => { state := s, overlap := o : Key }
  let one (k : Key) (need : String) (now : Nat) :=
    vector (Json.mkObj [("key", keyJson k), ("need", need), ("now", now)])
      (Json.mkObj [("live", live k now need), ("shown", (shown k now).code)])
  let times := keys.flatMap fun k => [0, 99, 100, 149, 150, 199, 200].map (one k "regional.read")
  (times ++ [one {} "station.read" 150, one {} "" 150, one { scopes := [] } "regional.read" 150,
    one { scopes := ["station.read", "regional.read"] } "regional.read" 150]).toArray

def rotationCases : Array Json :=
  let one (k : Key) (scopes : List String) (overlap expires now : Nat) :=
    vector (Json.mkObj [("key", keyJson k), ("scopes", toJson scopes), ("overlap", overlap), ("expires", expires),
        ("now", now)])
      (match rotation k scopes overlap expires now with
        | none => "" | some .conflict => "CONFLICT" | some .denied => "DENIED")
  let same := ["regional.read"]
  let states := KeyState.all.map fun s => one { state := s, overlap := 180 } same 150 300 150
  let times := [(150, 300, 99), (150, 300, 100), (199, 300, 199), (200, 300, 200), (200, 300, 150), (201, 300, 150),
    (149, 300, 150), (150, 150, 150), (150, 151, 150), (170, 170, 150), (170, 169, 150)].map
    fun (o, e, n) => one {} same o e n
  let scopes := [one {} [] 150 300 150, one {} ["station.read"] 150 300 150,
    one {} ["regional.read", "station.read"] 150 300 150,
    one { scopes := ["regional.read", "station.read"] } same 150 300 150]
  (states ++ times ++ scopes).toArray

def pinJson (p : Pin) : Json := Json.mkObj [("source", p.source), ("digest", p.digest), ("revision", p.revision)]

def datasetJson (d : Dataset) : Json := Json.mkObj [("revision", d.revision), ("state", d.state),
  ("stations", d.stations), ("method", d.method), ("snapshot", d.snapshot), ("official", d.official),
  ("registry", pinJson d.registry), ("prices", pinJson d.prices)]

def odd : List Dataset :=
  [{ revision := 0 }, { state := "" }, { state := "XX" }, { state := "mt" }, { stations := 4 }, { stations := 6 },
   { method := false }, { snapshot := 0 }, { official := 0 }, { registry := ⟨2, 11, 1⟩ }, { registry := ⟨1, 0, 1⟩ },
   { registry := ⟨1, 11, 0⟩ }, { prices := ⟨1, 12, 1⟩ }, { prices := ⟨2, 0, 1⟩ }, { prices := ⟨2, 12, 0⟩ }] ++
  states.map fun s => { state := s }

def admissionCases : Array Json :=
  let one (d : Dataset) (rs : List Review) :=
    vector (Json.mkObj [("dataset", datasetJson d), ("reviews", Json.arr (rs.map fun r => Json.mkObj
        [("pin", pinJson r.pin), ("rights", r.rights.code), ("licence", r.licence), ("attribution", r.attribution)]
          ).toArray)]) (admission d rs).code
  let d : Dataset := {}
  let a : Review := { pin := d.registry }
  let b : Review := { pin := d.prices }
  let rights := Rights.all.flatMap fun x => Rights.all.map fun y =>
      one d [{ a with rights := x }, { b with rights := y }]
  let lists := [[], [a], [b], [b, a], [a, a], [b, b], [a, b, b], [a, b, { a with rights := .withdrawn }],
    [{ a with licence := false }, b], [a, { b with attribution := false }],
    [{ a with pin := ⟨1, 11, 2⟩ }, b], [{ a with pin := ⟨1, 13, 1⟩ }, b], [a, { b with pin := ⟨3, 12, 1⟩ }]].map (one d)
  (rights ++ lists ++ odd.map fun d => one d [{ pin := d.registry }, { pin := d.prices }]).toArray

def manifestCases : Array Json :=
  let one (d : Dataset) (m : Manifest) :=
    vector (Json.mkObj [("dataset", datasetJson d), ("known", m.known), ("snapshot", m.snapshot),
        ("directory", m.directory), ("forum", m.forum), ("posts", m.posts),
        ("files", Json.arr (m.files.map fun f => Json.mkObj [("name", f.1), ("digest", f.2)]).toArray),
        ("official", toJson (m.official.map fun o => [o.1, o.2]))])
      (match bound d m with | none => "INVALID" | some true => "" | some false => "BINDING")
  let s := ("stations.jsonl", 11); let r := ("revisions.jsonl", 21); let p := ("prices.jsonl", 22)
  let files := [[p, r, s], [s, r], [s, r, p, p], [s, r, r], [s, s, p], [("stations.jsonl", 12), r, p],
    [s, ("revisions.jsonl", 0), p], [s, r, ("forum.jsonl", 23)], [s, r, p, ("forum.jsonl", 23)], []]
  let official := [[], [(3, 13)], [(4, 12)], [(4, 12), (3, 12)], [(3, 12), (4, 99)], [(3, 12), (3, 12)],
    [(3, 12), (3, 13)]]
  ([one {} {}, one {} { known := false }, one {} { snapshot := 8 }, one {} { directory := false },
    one {} { forum := true }, one {} { posts := 1 }, one { stations := 4 } {}] ++
    (files.map fun f => one {} { files := f }) ++ official.map fun o => one {} { official := o }).toArray

def sampleJson (s : Sample) : Json := Json.mkObj [("fuel", s.fuel), ("unit", s.unit), ("stations", s.stations),
  ("observations", s.observations), ("sum_milli_brl", s.sum), ("min_milli_brl", s.low), ("max_milli_brl", s.high)]

def samples : List Sample :=
  [{}, { stations := 4, sum := 24000 }, { stations := 5, sum := 30000 }, { observations := 9 }, { observations := 10 },
   { sum := 50000 }, { sum := 49999 }, { sum := 70000 }, { sum := 70001 }, { low := 0 }, { low := 1 },
   { low := 7001 }, { low := 6000, high := 6000 }, { high := 1000000 }, { high := 1000001 }, { unit := "M3" },
   { fuel := "CNG" }, { fuel := "CNG", unit := "M3" }, { fuel := "LPG_P13", unit := "KG_13" }, { fuel := "COAL" },
   { fuel := "ETHANOL" }, { fuel := "GASOLINE_REGULAR" }, { fuel := "GASOLINE_ADDITIVED" },
   { fuel := "GASOLINE_PREMIUM_GRADE" }, { fuel := "DIESEL_S500" }]

def publishedCases : Array Json :=
  let one (dates source : Bool) (ss : List Sample) (threshold : Int) :=
    vector (Json.mkObj [("dates", dates), ("source", source), ("samples", Json.arr (ss.map sampleJson).toArray),
      ("threshold", threshold)]) (published dates source ss threshold)
  ((samples.map fun s => one true true [s] 5) ++ [one true true [] 5, one false true [{}] 5, one true false [{}] 5,
    one true true [{}, {}] 5, one true true [{}, { fuel := "ETHANOL" }] 5, one true true [{}] 10,
    one true true [{}] 11, one true true [{}, { fuel := "ETHANOL", stations := 4, sum := 24000 }] 5]).toArray

def surveyJson (s : Survey) : Json := Json.mkObj [("revision", s.revision), ("region", s.region), ("method", s.method),
  ("start", s.start), ("stop", s.stop), ("minimum", s.minimum), ("sample", sampleJson s.sample)]

/-- One change of the later survey at a time. -/
def changes (n : Survey) : List Survey :=
  [n, { n with region := "GO" }, { n with region := "XX" }, { n with method := "m2" }, { n with method := "" },
   { n with minimum := 4 }, { n with minimum := 10 }, { n with minimum := 11 },
   { n with sample := { n.sample with fuel := "ETHANOL" } }, { n with sample := { n.sample with unit := "M3" } }] ++
  (samples.map fun s => { n with sample := s }) ++
  [60001, 59999, 60010, 59990].map fun s => { n with sample := { n.sample with sum := s } }

def pair (b n : Survey) (answer : Json) : Json :=
  vector (Json.mkObj [("before", surveyJson b), ("next", surveyJson n)]) answer

def means : List (Survey × Survey) :=
  [(6, 36000), (6, 36001), (6, 35999), (7, 42000), (20, 120000), (20, 120001), (20, 119999)].map fun (c, s) =>
    ({}, { revision := 2, start := 17, stop := 23, sample := { stations := c, observations := 30, sum := s } })

def moveCases : Array Json :=
  let one (b n : Survey) := pair b n (move b n).code
  let next : Survey := { revision := 2, start := 17, stop := 23 }
  ((changes next).map (one {}) ++ (means.map fun (b, n) => one b n) ++
    [one {} {}, one next {}, one {} { next with stop := 16 }, one {} { next with stop := 17 },
    one {} { next with stop := 0 },
     one { stop := 0 } next, one {} { next with revision := 1 }, one { revision := 0 } next,
     one { region := "XX" } { next with region := "XX" }, one { method := "" } { next with method := "" },
     one { minimum := 4 } next, one { sample := { stations := 4, sum := 24000 } } next]).toArray

def marketCases : Array Json :=
  let one (b n : Survey) :=
    let (state, difference) := market b n
    pair b n (Json.mkObj [("readiness", state.code), ("difference",
      match difference with
      | none => "" | some (num, 1) => toString num | some (num, den) => s!"{num}/{den}")])
  let next : Survey := { revision := 2, start := 17, stop := 23 }
  let beside : Survey := { region := "GO", sample := { stations := 7, observations := 9, sum := 40000 } }
  ((changes next).map (one {}) ++ (means.map fun (b, n) => one b n) ++
    [one {} {}, one next {}, one {} { next with start := 16 }, one {} { next with start := 0 },
     one {} { next with start := 24 }, one {} { next with start := 23 }, one { start := 0 } next,
     one { start := 17 } next,
     one {} beside, one beside {}, one {} { beside with start := 11 }, one {} { beside with stop := 17 },
     one { minimum := 4 } next, one { region := "XX" } beside, one { method := "" } { next with method := "" }]).toArray

def vectors : List Vectors :=
  [ ⟨"emp6/data-key", ["B-BR-EMP-613"], liveCases⟩,
    ⟨"emp6/data-rotation", ["B-BR-EMP-613"], rotationCases⟩,
    ⟨"emp6/data-rights", ["B-BR-EMP-612"], admissionCases⟩,
    ⟨"emp6/data-manifest", ["B-BR-EMP-612", "B-BR-EMP-615"], manifestCases⟩,
    ⟨"emp6/data-series", ["B-BR-EMP-615"], publishedCases⟩,
    ⟨"emp6/data-watch", ["B-BR-EMP-626"], moveCases⟩,
    ⟨"emp6/data-market", ["B-BR-EMP-627"], marketCases⟩ ]

end Abastevo.Emp6Data
