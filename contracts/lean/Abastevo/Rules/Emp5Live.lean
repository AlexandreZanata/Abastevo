import Abastevo.Kernel.Contract

/-! The last known place of a vehicle and the end of its raw track (`docs/enterprise/contract.md`, B-BR-EMP-565 and
566). `CoreFleet` follows only the instants of the fixes; here each fix has its place, the trip has an end and the
reader
an instant. Times are seconds. -/

namespace Abastevo.Emp5Live

open Lean

structure Fix where
  /-- Latitude and longitude, as one number. -/
  place : Nat
  collected : Nat
  received : Nat
  deriving DecidableEq, Repr

structure Live where
  fix : Option Fix := none
  contact : Option Nat := none
  revision : Nat := 0
  deriving DecidableEq

/-- `AdvanceLivePosition`. -/
def advance (l : Live) (f : Fix) : Live where
  fix := match l.fix with | some old => if old.collected < f.collected then some f else some old | none => some f
  contact := some (match l.contact with | some c => max c f.received | none => f.received)
  revision := l.revision + 1

def follow (fixes : List Fix) (l : Live := {}) : Live := fixes.foldl advance l

inductive Freshness | current | stale | noSignal
  deriving DecidableEq, Repr

def Freshness.age : Freshness → Nat | current => 0 | stale => 1 | noSignal => 2

/-- `EvaluateFreshness` with limits that the company chose. -/
def freshness (l : Live) (now fresh old : Nat) : Freshness :=
  match l.fix with
  | none => .noSignal
  | some f => if now - f.collected ≤ fresh then .current else if now - f.collected ≤ old then .stale else .noSignal

/-- `LivePositionExpired`. -/
def gone (ended : Option Nat) (now : Nat) : Bool :=
  match ended with | none => false | some e => decide (e + 86400 ≤ now)

/-- What a reader sees: nothing after the day that follows the trip, else the place and how old it is. -/
def read (l : Live) (ended : Option Nat) (now fresh old : Nat) : Option (Option Fix × Freshness) :=
  if gone ended now then none else some (l.fix, freshness l now fresh old)

theorem newest (fixes : List Fix) (l : Live) (f : Fix) (inside : f ∈ fixes ∨ l.fix = some f) :
    ∃ g, (follow fixes l).fix = some g ∧ (g ∈ fixes ∨ l.fix = some g) ∧ f.collected ≤ g.collected := by
  induction fixes generalizing l f with
  | nil =>
    rcases inside with h | h
    · simp at h
    · exact ⟨f, h, .inr h, Nat.le_refl _⟩
  | cons h rest ih =>
    have here : ∃ m, (advance l h).fix = some m ∧ (m = h ∨ l.fix = some m) ∧ h.collected ≤ m.collected ∧
        ∀ o, l.fix = some o → o.collected ≤ m.collected := by
      cases was : l.fix with
      | none => exact ⟨h, by simp [advance, was], .inl rfl, Nat.le_refl _, by simp⟩
      | some o =>
        by_cases later : o.collected < h.collected
        · exact ⟨h, by simp [advance, was, later], .inl rfl, Nat.le_refl _, by simp; omega⟩
        · exact ⟨o, by simp [advance, was, later], .inr rfl, by omega, by simp⟩
    obtain ⟨m, is, origin, a, b⟩ := here
    have low : f.collected ≤ m.collected ∨ f ∈ rest := by
      rcases inside with x | x
      · rcases List.mem_cons.mp x with rfl | x
        · exact .inl a
        · exact .inr x
      · exact .inl (b f x)
    have lift : ∀ g, (g ∈ rest ∨ (advance l h).fix = some g) → g ∈ h :: rest ∨ l.fix = some g := by
      intro g x
      rcases x with x | x
      · exact .inl (List.mem_cons_of_mem _ x)
      · rw [is, Option.some.injEq] at x; subst x
        rcases origin with o | o
        · exact .inl (by simp [o])
        · exact .inr o
    rcases low with low | low
    · obtain ⟨g, eq, from_, le⟩ := ih (advance l h) m (.inr is)
      exact ⟨g, eq, lift g from_, by omega⟩
    · obtain ⟨g, eq, from_, le⟩ := ih (advance l h) f (.inl low)
      exact ⟨g, eq, lift g from_, le⟩

/-- The place on the map is always the one of the newest fix, with the instant of that same fix: a batch that fills an
old gap moves neither. -/
@[rule "B-BR-EMP-565"]
theorem the_place_is_the_one_of_the_newest_fix (fixes : List Fix) (f : Fix) (inside : f ∈ fixes) :
    ∃ g ∈ fixes, (follow fixes).fix = some g ∧ ∀ h ∈ fixes, h.collected ≤ g.collected := by
  obtain ⟨g, is, origin, _⟩ := newest fixes {} f (.inl inside)
  have mine : g ∈ fixes := by simpa using origin
  refine ⟨g, mine, is, fun h other => ?_⟩
  obtain ⟨g', is', _, le⟩ := newest fixes {} h (.inl other)
  rw [is, Option.some.injEq] at is'
  subst is'; exact le

/-- The order in which the batches arrive changes nothing on the map. -/
@[rule "B-BR-EMP-565"]
theorem the_order_of_arrival_changes_no_place (a b : List Fix) (same : a.Perm b)
    (distinct : ∀ f ∈ a, ∀ g ∈ a, f.collected = g.collected → f = g) : (follow a).fix = (follow b).fix := by
  cases a with
  | nil => simp [List.nil_perm.mp same]
  | cons f rest =>
    obtain ⟨g, inA, isA, topA⟩ := the_place_is_the_one_of_the_newest_fix (f :: rest) f (by simp)
    obtain ⟨h, inB, isB, topB⟩ := the_place_is_the_one_of_the_newest_fix b f (same.mem_iff.mp (by simp))
    have inA' := same.mem_iff.mpr inB
    have : g = h := distinct g inA h inA' (Nat.le_antisymm (topB g (same.mem_iff.mp inA)) (topA h inA'))
    rw [isA, isB, this]

/-- The last contact never goes back, and it is as late as every fix that arrived. -/
@[rule "B-BR-EMP-565"]
theorem the_last_contact_never_goes_back (fixes : List Fix) (l : Live) :
    (∀ c, l.contact = some c → ∃ d, (follow fixes l).contact = some d ∧ c ≤ d) ∧
      ∀ f ∈ fixes, ∃ d, (follow fixes l).contact = some d ∧ f.received ≤ d := by
  induction fixes generalizing l with
  | nil => exact ⟨fun c h => ⟨c, h, Nat.le_refl _⟩, by simp⟩
  | cons h rest ih =>
    obtain ⟨keep, all⟩ := ih (advance l h)
    cases was : l.contact with
    | none =>
      obtain ⟨d, is, le⟩ := keep h.received (by simp [advance, was])
      refine ⟨by simp, fun f x => ?_⟩
      rcases List.mem_cons.mp x with rfl | x
      · exact ⟨d, is, le⟩
      · exact all f x
    | some c =>
      obtain ⟨d, is, le⟩ := keep (max c h.received) (by simp [advance, was])
      refine ⟨fun e he => ⟨d, is, by simp at he; omega⟩, fun f x => ?_⟩
      rcases List.mem_cons.mp x with rfl | x
      · exact ⟨d, is, by omega⟩
      · exact all f x

/-- Without a new fix a place only gets older for the reader, and it is gone for good one day after the trip. -/
@[rule "B-BR-EMP-565"]
theorem waiting_never_makes_a_place_fresher (l : Live) (ended : Option Nat) (now later fresh old : Nat)
    (after : now ≤ later) :
    (read l ended now fresh old = none → read l ended later fresh old = none) ∧
      ∀ p q x y, read l ended now fresh old = some (p, x) → read l ended later fresh old = some (q, y) →
        p = q ∧ x.age ≤ y.age := by
  constructor
  · intro h
    cases ended with
    | none => simp [read, gone] at h
    | some e =>
      have : e + 86400 ≤ now := by simpa [read, gone] using h
      have : e + 86400 ≤ later := by omega
      simp [read, gone, this]
  · intro p q x y a b
    unfold read at a b
    split at a
    · simp at a
    · split at b
      · simp at b
      · simp only [Option.some.injEq, Prod.mk.injEq] at a b
        obtain ⟨rfl, rfl⟩ := a
        obtain ⟨rfl, rfl⟩ := b
        refine ⟨rfl, ?_⟩
        unfold freshness
        cases l.fix with
        | none => exact Nat.le_refl _
        | some f => simp only; repeat' split
                    all_goals simp [Freshness.age]
                    all_goals omega

/-! ### The raw track (B-BR-EMP-566) -/

/-- The seconds of a day. -/
def day : Nat := 86400

/-- `RawTrackExpired`: `none` when the company's number of days is outside the limits. -/
def rawExpired (ended : Option Nat) (days : Nat) (now : Nat) : Option Bool :=
  if days < 30 ∨ 365 < days then none
  else some (match ended with | none => false | some e => decide (e + days * day ≤ now))

/-- `TrimFixesAfterEnd`: the instants that stay and how many leave. -/
def trim (fixes : List Nat) (end_ : Option Nat) : List Nat × Nat :=
  match end_ with
  | none => (fixes, 0)
  | some e => (fixes.filter (· ≤ e), (fixes.filter (e < ·)).length)

theorem halves (e : Nat) (l : List Nat) : (l.filter (· ≤ e)).length + (l.filter (e < ·)).length = l.length := by
  induction l with
  | nil => rfl
  | cons f rest ih =>
    by_cases le : f ≤ e
    · have : ¬ e < f := by omega
      simp [le, this]; omega
    · have : e < f := by omega
      simp [le, this]; omega

/-- A trimmed track keeps every fix up to the end in its order, loses only later ones and counts them; trimming it
again takes nothing more, so a repeated job is harmless. -/
@[rule "B-BR-EMP-566"]
theorem trimming_takes_only_what_came_after_the_end (fixes : List Nat) (e : Nat) :
    let (kept, trimmed) := trim fixes (some e)
    kept.Sublist fixes ∧ (∀ f ∈ kept, f ≤ e) ∧ (∀ f ∈ fixes, f ≤ e → f ∈ kept) ∧
      kept.length + trimmed = fixes.length ∧ trim kept (some e) = (kept, 0) := by
  have small : ∀ f ∈ fixes.filter (· ≤ e), f ≤ e := by intro f h; simpa using (List.mem_filter.mp h).2
  refine ⟨List.filter_sublist, small, fun f h le => List.mem_filter.mpr ⟨h, by simpa using le⟩, halves e fixes, ?_⟩
  have none_ : (fixes.filter (· ≤ e)).filter (e < ·) = [] :=
    List.filter_eq_nil_iff.mpr fun f h => by have := small f h; simp; omega
  simp only [trim, none_, List.length_nil, Prod.mk.injEq, and_true]
  exact List.filter_eq_self.mpr fun f h => by simpa using small f h

theorem gone_after (e days now : Nat) :
    rawExpired (some e) days now = some true ↔ 30 ≤ days ∧ days ≤ 365 ∧ e + days * day ≤ now := by
  unfold rawExpired
  split
  · simp; omega
  · simp; omega

/-- A track leaves only after its trip ended and after at least thirty whole days, never while the trip is open; once
it may leave it stays so, and a company that keeps tracks longer never loses one earlier. -/
@[rule "B-BR-EMP-566"]
theorem a_raw_track_leaves_only_after_its_days (ended : Option Nat) (days now : Nat)
    (h : rawExpired ended days now = some true) :
    ∃ e, ended = some e ∧ e + 30 * day ≤ now ∧
      ∀ later shorter, now ≤ later → 30 ≤ shorter → shorter ≤ days → rawExpired ended shorter later = some true := by
  cases ended with
  | none => unfold rawExpired at h; split at h <;> simp at h
  | some e =>
    obtain ⟨low, high, past⟩ := (gone_after ..).mp h
    have more : ∀ n, n ≤ days → e + n * day ≤ now := fun n le =>
      Nat.le_trans (Nat.add_le_add_left (Nat.mul_le_mul_right day le) e) past
    exact ⟨e, rfl, more 30 low, fun later shorter a b c =>
      (gone_after ..).mpr ⟨b, by omega, Nat.le_trans (more shorter c) a⟩⟩

/-! ### Cases for the code -/

def Fix.json (f : Fix) : Json :=
  Json.mkObj [("place", f.place), ("collected", f.collected), ("received", f.received)]

def Freshness.code : Freshness → String | current => "CURRENT" | stale => "STALE" | noSignal => "NO_SIGNAL"

def optional : Option Nat → Json | none => .null | some n => toJson n

def liveCases : Array Json := Id.run do
  let mut out := #[]
  let a : Fix := ⟨1, 1000, 1010⟩
  let b : Fix := ⟨2, 1060, 1062⟩
  let late : Fix := ⟨3, 1030, 1300⟩
  let same : Fix := ⟨4, 1060, 1061⟩
  let histories : List (List Fix) := [[], [a], [a, b], [b, a], [a, b, late], [late, b, a], [b, late, a], [b, same],
    [same, b], [a, a]]
  for fixes in histories do
    let l := follow fixes
    let base := (l.fix.map (·.collected)).getD 1000
    for (ended, now) in ([(none, base), (none, base + 180), (none, base + 181), (none, base + 900), (none, base + 901),
        (none, base - 1), (some 1100, 1100), (some 1100, 1100 + 86399), (some 1100, 1100 + 86400),
        (some 1100, 1100 + 86401)] : List (Option Nat × Nat)) do
      out := out.push (vector (Json.mkObj [("fixes", Json.arr (fixes.map Fix.json).toArray), ("ended", optional ended),
          ("now", now), ("fresh", (180 : Nat)), ("old", (900 : Nat))])
        (Json.mkObj [("contact", optional l.contact), ("revision", l.revision),
          ("seen", match read l ended now 180 900 with
            | none => .null
            | some (fix, f) => Json.mkObj [("fix", (fix.map Fix.json).getD .null), ("freshness", f.code)])]))
  return out

def rawCases : Array Json := Id.run do
  let mut out := #[]
  for days in ([0, 29, 30, 31, 90, 365, 366] : List Nat) do
    for ended in [none, some 1000] do
      for now in ([1000, 1000 + days * 86400 - 1, 1000 + days * 86400, 1001 + days * 86400] : List Nat) do
        out := out.push (vector (Json.mkObj [("ended", optional ended), ("days", days), ("now", now)])
          (match rawExpired ended days now with | none => "REFUSED" | some true => "GONE" | some false => "KEPT"))
  return out

def trimCases : Array Json := Id.run do
  let mut out := #[]
  for fixes in [[], [10], [10, 20, 30], [30, 10, 20], [20, 20, 21]] do
    for end_ in [none, some 9, some 10, some 19, some 20, some 29, some 30, some 31] do
      let (kept, trimmed) := trim fixes end_
      out := out.push (vector (Json.mkObj [("fixes", toJson fixes), ("end", optional end_)])
        (Json.mkObj [("kept", toJson kept), ("trimmed", trimmed)]))
  return out

def vectors : List Vectors :=
  [⟨"emp5/live-place", ["B-BR-EMP-565"], liveCases⟩, ⟨"emp5/raw-expiry", ["B-BR-EMP-566"], rawCases⟩,
    ⟨"emp5/raw-trim", ["B-BR-EMP-566"], trimCases⟩]

end Abastevo.Emp5Live
