import Abastevo.Rules.DefenseShare

/-! Active defence: what the private policy may say (`docs/security/active-defense.md`, DEF-04, DEF-07 and DEF-09).
A policy that is refused leaves the defence off. -/

namespace Abastevo.DefensePolicy

open Lean
open DefenseShare (Allowance Share)

structure Threshold where
  limit : Nat
  minutes : Nat
  clients : Nat := 0

structure Policy where
  flood : Threshold := ⟨600, 1, 0⟩
  harvest : Threshold := ⟨100, 60, 0⟩
  guessing : Threshold := ⟨10, 60, 0⟩
  /-- `write_abuse`, for all of the rules that only watch. -/
  other : Threshold := ⟨20, 60, 0⟩
  /-- `guessing_spread`, the one that counts different clients. -/
  spread : Threshold := ⟨100, 60, 5⟩
  alone : List String := ["flood"]
  reads : Allowance := ⟨200, 100⟩
  proofs : Allowance := ⟨10000, 5⟩
  first : Nat := 5
  longest : Nat := 45
  grace : Nat := 90
  atOnce : Nat := 12
  perHour : Nat := 25

def inside (low n high : Nat) : Bool := decide (low ≤ n) && decide (n ≤ high)

def Threshold.sound (t : Threshold) (mostClients : Nat) : Bool :=
  inside 1 t.limit 10000000 && inside 1 t.minutes 60 && inside 0 t.clients mostClients

/-- `domain.ParsePolicy`, for a text that has every field and no other. -/
def accepted (p : Policy) : Bool :=
  p.flood.sound 0 && p.harvest.sound 0 && p.guessing.sound 0 && p.other.sound 0 && p.spread.sound 1000 &&
  -- per minute for a flood, per hour for the other two that can slow somebody
  decide (600 * p.flood.minutes ≤ p.flood.limit) && decide (100 * p.harvest.minutes ≤ p.harvest.limit * 60) &&
  decide (10 * p.guessing.minutes ≤ p.guessing.limit * 60) &&
  p.alone.all (["flood", "harvest", "guessing"].contains ·) &&
  inside 1 p.reads.every 500 && inside 30 p.reads.burst 10000 && inside 1 p.proofs.every 60000 &&
  inside 3 p.proofs.burst 1000 && inside 1 p.first p.longest && inside 1 p.longest 360 && inside 10 p.grace 1440 &&
  inside 1 p.atOnce 100 && inside 1 p.perHour 200

theorem parts (p : Policy) (ok : accepted p = true) :
    600 * p.flood.minutes ≤ p.flood.limit ∧ p.reads.every ≤ 500 ∧ 30 ≤ p.reads.burst ∧ p.proofs.every ≤ 60000 ∧
      3 ≤ p.proofs.burst := by
  simp only [accepted, inside, Bool.and_eq_true, decide_eq_true_eq] at ok
  omega

/-- Under every policy that the code accepts, a slowed reader still opens a normal screen: thirty requests of one
program at once, and after that one more for each half second of waiting. -/
@[rule "DEF-04"]
theorem a_slowed_reader_still_opens_a_screen (p : Policy) (ok : accepted p = true) (s : Share)
    (whole : s.tokens = p.reads.burst * p.reads.every) (times : List Nat) (screen : times.length ≤ 30) (now : Nat) :
    DefenseShare.passed p.reads s times = times.length ∧
      ((DefenseShare.takes p.reads s times).filled + 500 ≤ now →
        (DefenseShare.take p.reads now (DefenseShare.takes p.reads s times)).2 = none) := by
  have := parts p ok
  refine ⟨DefenseShare.a_whole_share_opens_a_screen _ s times (by omega) ?_, fun waited => ?_⟩
  · rw [whole]; exact Nat.mul_le_mul_right _ (by omega)
  · exact DefenseShare.one_step_of_waiting_is_enough _ now _ (by omega) (by omega)

/-- And who types a key or a code still has three attempts at once and one more for each minute. -/
@[rule "DEF-04"]
theorem a_slowed_person_still_proves_who_it_is (p : Policy) (ok : accepted p = true) (s : Share)
    (whole : s.tokens = p.proofs.burst * p.proofs.every) (times : List Nat) (few : times.length ≤ 3) (now : Nat) :
    DefenseShare.passed p.proofs s times = times.length ∧
      ((DefenseShare.takes p.proofs s times).filled + 60000 ≤ now →
        (DefenseShare.take p.proofs now (DefenseShare.takes p.proofs s times)).2 = none) := by
  have := parts p ok
  refine ⟨DefenseShare.a_whole_share_opens_a_screen _ s times (by omega) ?_, fun waited => ?_⟩
  · rw [whole]; exact Nat.mul_le_mul_right _ (by omega)
  · exact DefenseShare.one_step_of_waiting_is_enough _ now _ (by omega) (by omega)

/-- No policy can call a crowd a flood: whoever reads less than ten times a second, over the whole window, stays below
the threshold. -/
@[rule "DEF-09"]
theorem ten_reads_a_second_are_no_flood (p : Policy) (ok : accepted p = true) (reads : Nat)
    (crowd : reads < 10 * 60 * p.flood.minutes) : reads < p.flood.limit := by
  have := (parts p ok).1
  omega

/-! ### Cases for the code: each number at its limits, one at a time -/

def Threshold.json (t : Threshold) : Json := .arr #[t.limit, t.minutes, t.clients]
def allowance (a : Allowance) : Json := .arr #[a.every, a.burst]

def variants : List Policy :=
  let base : Policy := {}
  [base] ++
  ([⟨0, 1, 0⟩, ⟨599, 1, 0⟩, ⟨600, 1, 0⟩, ⟨600, 0, 0⟩, ⟨1199, 2, 0⟩, ⟨1200, 2, 0⟩, ⟨36000, 60, 0⟩, ⟨35999, 60, 0⟩,
    ⟨36600, 61, 0⟩, ⟨10000000, 1, 0⟩, ⟨10000001, 1, 0⟩, ⟨600, 1, 1⟩].map fun t => { base with flood := t }) ++
  ([⟨99, 60, 0⟩, ⟨100, 60, 0⟩, ⟨50, 30, 0⟩, ⟨49, 30, 0⟩, ⟨1, 1, 0⟩, ⟨2, 1, 0⟩].map fun t =>
    { base with harvest := t }) ++
  ([⟨9, 60, 0⟩, ⟨10, 60, 0⟩, ⟨5, 30, 0⟩, ⟨4, 30, 0⟩, ⟨1, 6, 0⟩, ⟨1, 7, 0⟩].map fun t => { base with guessing := t }) ++
  ([⟨0, 60, 0⟩, ⟨1, 60, 0⟩, ⟨1, 61, 0⟩, ⟨1, 0, 0⟩, ⟨1, 60, 1⟩].map fun t => { base with other := t }) ++
  ([⟨1, 60, 0⟩, ⟨1, 60, 1000⟩, ⟨1, 60, 1001⟩].map fun t => { base with spread := t }) ++
  ([[], ["guessing"], ["flood", "harvest", "guessing"], ["write_abuse"], ["flood", "overload"], ["guessing_spread"],
    ["unknown"]].map fun a => { base with alone := a }) ++
  ([⟨0, 100⟩, ⟨1, 100⟩, ⟨500, 100⟩, ⟨501, 100⟩, ⟨200, 29⟩, ⟨200, 30⟩, ⟨200, 10000⟩, ⟨200, 10001⟩].map fun a =>
    { base with reads := a }) ++
  ([⟨0, 5⟩, ⟨1, 5⟩, ⟨60000, 5⟩, ⟨60001, 5⟩, ⟨10000, 2⟩, ⟨10000, 3⟩, ⟨10000, 1000⟩, ⟨10000, 1001⟩].map fun a =>
    { base with proofs := a }) ++
  ([(0, 45), (1, 45), (45, 45), (46, 45), (5, 360), (360, 360), (5, 361), (0, 0)].map fun (f, l) =>
    { base with first := f, longest := l }) ++
  ([9, 10, 1440, 1441].map fun g => { base with grace := g }) ++
  ([0, 1, 100, 101].map fun n => { base with atOnce := n }) ++
  ([0, 1, 200, 201].map fun n => { base with perHour := n })

def cases : Array Json :=
  (variants.map fun p => vector (Json.mkObj [("flood", p.flood.json), ("harvest", p.harvest.json),
    ("guessing", p.guessing.json), ("other", p.other.json), ("spread", p.spread.json), ("alone", toJson p.alone),
    ("reads", allowance p.reads), ("proofs", allowance p.proofs), ("first", p.first), ("longest", p.longest),
    ("grace", p.grace), ("at_once", p.atOnce), ("per_hour", p.perHour)]) (accepted p)).toArray

def vectors : List Vectors := [⟨"defense/policy", ["DEF-04", "DEF-07", "DEF-09"], cases⟩]

end Abastevo.DefensePolicy
