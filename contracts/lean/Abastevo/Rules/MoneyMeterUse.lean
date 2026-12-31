import Abastevo.Rules.MoneyMeter

/-! Usage over the segments of a meter, and the boundaries between them
(`docs/enterprise/modules/fleet.md` §4 and §10.3). -/

namespace Abastevo.MoneyMeterUse

open Lean
open Abastevo.MoneyMeter (State Flag Entry Kind)

/-! ### Usage over segments (BR-METER-007, 018, 022) -/

structure Span where
  open_ : Int
  /-- `none` while the segment is open, and when nobody could read the last value. -/
  close : Option Int
  deriving Inhabited

/-- A reading that counts, with the position of its segment. -/
structure Anchor where
  id : Nat
  span : Nat
  value : Int
  occurred : Int

inductive Figure
  | noReading
  | gap
  | usage (value : Int)
  deriving DecidableEq

/-- The latest anchor at an instant. Anchors come in the order of the segments, then of the readings. -/
def anchorAt (anchors : List Anchor) (at_ : Int) : Option Anchor :=
  (anchors.filter fun a => decide (a.occurred ≤ at_)).getLast?

/-- The count of whole segments, unknown when one closing value is. -/
def closed : List Span → Option Int
  | [] => some 0
  | s :: rest => match s.close, closed rest with
    | some c, some n => some (c - s.open_ + n)
    | _, _ => none

def cumulative (spans : List Span) (anchors : List Anchor) (at_ : Int) : Figure :=
  match anchorAt anchors at_ with
  | none => .noReading
  | some a => match closed (spans.take a.span) with
    | none => .gap
    | some n => .usage (n + (a.value - (spans.getD a.span default).open_))

def between (spans : List Span) (anchors : List Anchor) (from_ to_ : Int) : Figure :=
  match anchorAt anchors from_, anchorAt anchors to_ with
  | some a, some b =>
    if a.span = b.span then .usage (b.value - a.value)
    else match (spans.getD a.span default).close, closed ((spans.take b.span).drop (a.span + 1)) with
      | some c, some n => .usage (c - a.value + n + (b.value - (spans.getD b.span default).open_))
      | _, _ => .gap
  | _, _ => .noReading

theorem closed_append (x y : List Span) (n : Int) :
    closed (x ++ y) = some n ↔ ∃ a b, closed x = some a ∧ closed y = some b ∧ n = a + b := by
  induction x generalizing n with
  | nil => simp [closed]
  | cons s rest ih =>
    simp only [List.cons_append, closed]
    cases hs : s.close with
    | none => simp
    | some c =>
      cases ha : closed (rest ++ y) with
      | none =>
        simp only [reduceCtorEq, false_iff]
        rintro ⟨a, b, h, k, _⟩
        cases hr : closed rest with
        | none => simp [hr] at h
        | some r => have := (ih (r + b)).mpr ⟨r, b, hr, k, rfl⟩; simp [ha] at this
      | some m =>
        obtain ⟨a, b, hr, hy, e⟩ := (ih m).mp ha
        simp only [hr, hy, Option.some.injEq]
        constructor
        · intro h; exact ⟨_, _, rfl, rfl, by omega⟩
        · rintro ⟨_, _, h, k, _⟩; omega

theorem later_anchor (anchors : List Anchor) (sorted : anchors.Pairwise fun a b => a.span ≤ b.span) (s t : Int)
    (le : s ≤ t) (a b : Anchor) (ha : anchorAt anchors s = some a) (hb : anchorAt anchors t = some b) :
    a.span ≤ b.span := by
  obtain ⟨front, whole⟩ := List.getLast?_eq_some_iff.mp hb
  have inside : a ∈ anchors.filter fun x => decide (x.occurred ≤ t) := by
    have := List.mem_filter.mp (List.mem_of_getLast? ha)
    simp only [decide_eq_true_eq] at this
    exact List.mem_filter.mpr ⟨this.1, by simp only [decide_eq_true_eq]; omega⟩
  have order := sorted.sublist (List.filter_sublist (p := fun x => decide (x.occurred ≤ t)))
  rw [whole] at order inside
  cases List.mem_append.mp inside with
  | inl f => exact (List.pairwise_append.mp order).2.2 a f b (by simp)
  | inr f => simp only [List.mem_singleton] at f; rw [f]; exact Nat.le_refl _

theorem split_at (spans : List Span) (i j : Nat) (lt : i < j) (fits : j ≤ spans.length) :
    spans.take j = spans.take i ++ spans.getD i default :: (spans.take j).drop (i + 1) := by
  have small : i < (spans.take j).length := by rw [List.length_take]; omega
  have head : (spans.take j)[i] = spans.getD i default := by
    rw [List.getElem_take, List.getD_eq_getElem?_getD, List.getElem?_eq_getElem (by omega)]; rfl
  have := (List.take_append_drop i (spans.take j)).symm
  rw [List.take_take, Nat.min_eq_left (by omega), List.drop_eq_getElem_cons small, head] at this
  exact this

/-- Usage between two instants is the difference of the running totals. So it adds up over
any division of the time, and never compares two displays of different segments. -/
@[rule "BR-METER-007"]
theorem usage_is_the_difference_of_the_running_totals (spans : List Span) (anchors : List Anchor)
    (sorted : anchors.Pairwise fun a b => a.span ≤ b.span) (known : ∀ a ∈ anchors, a.span < spans.length)
    (s t u v w : Int) (le : s ≤ t) (hu : cumulative spans anchors s = .usage u)
    (hv : cumulative spans anchors t = .usage v) (hw : between spans anchors s t = .usage w) : w = v - u := by
  simp only [cumulative] at hu hv
  cases ha : anchorAt anchors s with
  | none => simp [ha] at hu
  | some a =>
    cases hb : anchorAt anchors t with
    | none => simp [hb] at hv
    | some b =>
      have order := later_anchor anchors sorted s t le a b ha hb
      have inside : b.span < spans.length := known b (List.mem_filter.mp (List.mem_of_getLast? hb)).1
      simp only [ha, hb, between] at hu hv hw
      split at hu <;> simp only [Figure.usage.injEq, reduceCtorEq] at hu
      split at hv <;> simp only [Figure.usage.injEq, reduceCtorEq] at hv
      rename_i m hm _ n hn
      split at hw
      · rename_i e
        simp only [Figure.usage.injEq] at hw
        rw [e, hn] at hm; simp only [Option.some.injEq] at hm
        rw [e] at hu; omega
      · have lt : a.span < b.span := by omega
        rw [split_at spans a.span b.span lt (by omega), closed_append] at hn
        obtain ⟨x, y, hx, hy, sum⟩ := hn
        rw [hm] at hx; simp only [Option.some.injEq] at hx
        simp only [closed] at hy
        split at hw
        · rename_i c k hc hk
          simp only [hc, hk, Option.some.injEq, Figure.usage.injEq] at hy hw
          omega
        · simp at hw

/-- An unread last value makes the usage across it unknown. No number is invented for it. -/
@[rule "BR-METER-018" "BR-METER-022"]
theorem usage_across_an_unread_display_is_unknown (spans : List Span) (anchors : List Anchor) (s t : Int)
    (a b : Anchor) (k : Nat) (ha : anchorAt anchors s = some a) (hb : anchorAt anchors t = some b)
    (low : a.span ≤ k) (high : k < b.span) (fits : b.span ≤ spans.length)
    (unread : (spans.getD k default).close = none) : between spans anchors s t = .gap := by
  simp only [between, ha, hb]
  rw [ite_eq_right (by omega)]
  by_cases e : k = a.span
  · subst e; rw [unread]
  · have none_ : closed ((spans.take b.span).drop (a.span + 1)) = none := by
      cases h : closed ((spans.take b.span).drop (a.span + 1)) with
      | none => rfl
      | some n =>
        exfalso
        have cut := split_at spans k b.span high fits
        have drop : (spans.take b.span).drop (a.span + 1) =
            (spans.take k).drop (a.span + 1) ++ spans.getD k default :: (spans.take b.span).drop (k + 1) := by
          rw [cut, List.drop_append_of_le_length (by rw [List.length_take]; omega), ← cut]
        rw [drop, closed_append] at h
        obtain ⟨_, y, _, hy, _⟩ := h
        simp only [closed, unread] at hy
        simp at hy
    rw [none_]; split <;> simp_all

/-- Without a reading that counts at the start there is no figure at all. -/
@[rule "BR-METER-022"]
theorem without_a_reading_there_is_no_figure (spans : List Span) (anchors : List Anchor) (s t : Int)
    (h : ∀ a ∈ anchors, s < a.occurred) :
    between spans anchors s t = .noReading ∧ cumulative spans anchors s = .noReading := by
  have : anchorAt anchors s = none := by
    simp only [anchorAt, List.getLast?_eq_none_iff, List.filter_eq_nil_iff, decide_eq_true_eq]
    intro a m; have := h a m; omega
  simp [between, cumulative, this]

/-! ### Boundaries (BR-METER-018, 019, 020)

The code first refuses a series that is not possible: out of order, or with a value that its
display cannot show. The model starts from a possible one. -/

structure Boundary where
  previous : Nat
  close : Option Int
  open_ : Int
  /-- The usage since the previous reading, or `none` when it is not known. -/
  implied : Option Int

def fits (kind : Kind) (modulus : Option Int) (v : Int) : Bool :=
  decide (0 ≤ v) && decide (v ≤ (kind.bound : Int)) && modulus.all fun m => decide (v < m)

def lastBefore (series : List Entry) (at_ : Int) : Option Entry :=
  (series.filter fun e => decide (e.state = .valid) && decide (e.occurred < at_)).getLast?

def afterFirst (series : List Entry) (at_ : Int) : Bool := series.head?.any fun e => decide (e.occurred < at_)

/-- `meter.PlanReplacement`. -/
def replace (kind : Kind) (modulus : Option Int) (series : List Entry) (at_ : Int) (final newModulus : Option Int)
    (opening : Int) : Option Boundary :=
  if afterFirst series at_ && newModulus.all (fun m => decide (0 < m)) && fits kind newModulus opening &&
      series.all (fun e => decide (e.state = .voided) || decide (e.occurred < at_)) then
    match lastBefore series at_, final with
    | none, _ => none
    | some p, none => some ⟨p.id, none, opening, none⟩
    | some p, some v =>
      if fits kind modulus v && decide (p.value ≤ v) then some ⟨p.id, some v, opening, some (v - p.value)⟩ else none
  else none

/-- `meter.PlanReset`. -/
def reset (kind : Kind) (modulus : Option Int) (series : List Entry) (at_ old new : Int) : Option Boundary :=
  if afterFirst series at_ && fits kind modulus old && fits kind modulus new &&
      series.all (fun e => !(decide (e.state = .valid) && decide (at_ ≤ e.occurred)) &&
        !(decide (e.state ≠ .voided) && decide (e.occurred = at_))) then
    match lastBefore series at_ with
    | none => none
    | some p => if p.value ≤ old then some ⟨p.id, some old, new, some (old - p.value)⟩ else none
  else none

/-- `meter.PlanRollover`: `front` and `back` are the readings around the one that a person confirms. -/
def rollover (modulus : Option Int) (front : List Entry) (t : Entry) (back : List Entry) : Option Boundary :=
  match modulus, (front.filter fun e => decide (e.state = .valid)).getLast? with
  | some m, some p =>
    if t.state = .suspect ∧ .possibleRollover ∈ t.flags ∧ p.occurred < t.occurred ∧ t.value < p.value ∧
        back.all (fun e => decide (e.state ≠ .valid)) = true ∧
        (front ++ back).all (fun e => decide (e.state = .voided) || decide (e.occurred ≠ t.occurred)) = true then
      some ⟨p.id, some m, 0, some (m - p.value + t.value)⟩
    else none
  | _, _ => none

/-- A replacement never takes back what was counted; an unread display gives no number. -/
@[rule "BR-METER-018"]
theorem a_replacement_closes_at_or_after_the_last_reading (kind : Kind) (modulus new : Option Int) (series : List Entry)
    (at_ opening : Int) (final : Option Int) (b : Boundary)
    (h : replace kind modulus series at_ final new opening = some b) :
    ∃ p, lastBefore series at_ = some p ∧ b.previous = p.id ∧ b.open_ = opening ∧ b.close = final ∧
      (final = none → b.implied = none) ∧ ∀ v, final = some v → p.value ≤ v ∧ b.implied = some (v - p.value) := by
  simp only [replace] at h
  split at h
  · split at h
    · simp at h
    · rename_i p hp; simp only [Option.some.injEq] at h; subst h; exact ⟨p, hp, rfl, rfl, rfl, fun _ => rfl, by simp⟩
    · rename_i p v hp
      split at h
      · rename_i ok
        simp only [Bool.and_eq_true, decide_eq_true_eq] at ok
        simp only [Option.some.injEq] at h; subst h
        exact ⟨p, hp, rfl, rfl, rfl, by simp, fun w hw => by
          simp only [Option.some.injEq] at hw; subst hw; exact ⟨ok.2, rfl⟩⟩
      · simp at h
  · simp at h

/-- A reset keeps both values that were seen, and nothing that counts is on its other side. -/
@[rule "BR-METER-019"]
theorem a_reset_keeps_the_count_before_it (kind : Kind) (modulus : Option Int) (series : List Entry) (at_ old new : Int)
    (b : Boundary) (h : reset kind modulus series at_ old new = some b) :
    b.close = some old ∧ b.open_ = new ∧ (∀ e ∈ series, e.state = .valid → e.occurred < at_) ∧
    ∃ p, lastBefore series at_ = some p ∧ p.value ≤ old ∧ b.implied = some (old - p.value) := by
  simp only [reset] at h
  split at h
  · rename_i ok
    simp only [Bool.and_eq_true, List.all_eq_true, Bool.not_eq_true', Bool.and_eq_false_iff, decide_eq_false_iff_not,
      Int.not_le] at ok
    split at h
    · simp at h
    · rename_i p hp
      split at h
      · rename_i le
        simp only [Option.some.injEq] at h; subst h
        refine ⟨rfl, rfl, fun e m v => ?_, p, hp, le, rfl⟩
        cases (ok.2 e m).1 with
        | inl n => exact absurd v n
        | inr n => exact n
      · simp at h
  · simp at h

/-- A rollover needs a modulus and a suspect reading that a person confirms. It closes at the
modulus, opens at zero, and counts the way to the end of the display plus the way after it. -/
@[rule "BR-METER-020"]
theorem a_rollover_counts_up_to_the_modulus_and_from_zero (modulus : Option Int) (front back : List Entry) (t : Entry)
    (b : Boundary) (h : rollover modulus front t back = some b) :
    t.state = .suspect ∧ .possibleRollover ∈ t.flags ∧ ∃ m, modulus = some m ∧ b.close = some m ∧ b.open_ = 0 ∧
      ∃ p ∈ front, p.state = .valid ∧ t.value < p.value ∧ b.implied = some (m - p.value + t.value) := by
  simp only [rollover] at h
  split at h
  · rename_i m p hp
    split at h
    · rename_i ok
      simp only [Option.some.injEq] at h; subst h
      have inside := List.mem_filter.mp (List.mem_of_getLast? hp)
      simp only [decide_eq_true_eq] at inside
      exact ⟨ok.1, ok.2.1, m, rfl, rfl, rfl, p, inside.1, inside.2, ok.2.2.2.1, rfl⟩
    · simp at h
  · simp at h

/-! ### Cases for the code -/

def optional (value : Option Int) : Json := match value with
  | some n => toJson n
  | none => Json.null

/-- A segment with what the code needs to accept the chain. -/
structure Part where
  meter : String
  reason : String
  opened : Int
  closed : Option Int
  span : Span

def Figure.fields (label : String) : Figure → List (String × Json)
  | .noReading => [(label, "NO_READING_BEFORE"), (label ++ "Value", (0 : Nat))]
  | .gap => [(label, "METER_GAP"), (label ++ "Value", (0 : Nat))]
  | .usage v => [(label, ""), (label ++ "Value", toJson v)]

def usageCase (parts : List Part) (anchors : List Anchor) (from_ to_ : Int) : Json :=
  let spans := parts.map (·.span)
  let anchorId (at_ : Int) : Nat := ((anchorAt anchors at_).map (·.id)).getD 0
  vector (Json.mkObj [("from", toJson from_), ("to", toJson to_),
      ("spans", Json.arr (parts.map fun p => Json.mkObj [("meter", p.meter), ("reason", p.reason), ("opened",
        toJson p.opened),
        ("closed", optional p.closed), ("open", toJson p.span.open_), ("close", optional p.span.close)]).toArray),
      ("anchors", Json.arr (anchors.map fun a => Json.mkObj [("id", a.id), ("span", a.span), ("value", toJson a.value),
        ("occurred", toJson a.occurred)]).toArray)])
    (Json.mkObj ((between spans anchors from_ to_).fields "between" ++
      (cumulative spans anchors from_).fields "before" ++
      (cumulative spans anchors to_).fields "after" ++ [("from", Json.num (anchorId from_)), ("to",
        Json.num (anchorId to_))]))

def usageCases : Array Json :=
  let one := ([⟨"a", "INSTALLATION", 0, none, ⟨100, none⟩⟩], [⟨1, 0, 100, 0⟩, ⟨2, 0, 150, 10⟩, ⟨3, 0, 150, 10⟩, ⟨4, 0,
    400, 20⟩])
  let swap (close : Option Int) : List Part × List Anchor :=
    ([⟨"a", "INSTALLATION", 0, some 50, ⟨1000, close⟩⟩, ⟨"b", "INSTALLATION", 50, none, ⟨20, none⟩⟩],
      [⟨1, 0, 1000, 0⟩, ⟨2, 0, 4000, 40⟩, ⟨3, 1, 20, 50⟩, ⟨4, 1, 320, 60⟩])
  -- A display that wrapped, then was reset, then left the vehicle unread; the next one was read.
  let long : List Part × List Anchor :=
    ([⟨"a", "INSTALLATION", 0, some 10, ⟨999000, some 1000000⟩⟩, ⟨"a", "ROLLOVER", 10, some 20, ⟨0, some 700⟩⟩,
        ⟨"a", "RESET", 20, some 30, ⟨5, none⟩⟩, ⟨"b", "INSTALLATION", 35, some 50, ⟨70, some 90⟩⟩,
        ⟨"c", "INSTALLATION", 50, none, ⟨3, none⟩⟩],
      [⟨1, 0, 999000, 0⟩, ⟨2, 0, 999400, 5⟩, ⟨3, 1, 500, 12⟩, ⟨4, 2, 5, 20⟩, ⟨5, 2, 25, 25⟩, ⟨6, 3, 80, 40⟩, ⟨7, 4, 10,
        60⟩])
  let ask (c : List Part × List Anchor) (times : List (Int × Int)) := times.map fun (s, t) => usageCase c.1 c.2 s t
  (ask one [(-1, 0), (0, 0), (0, 9), (0, 10), (9, 25), (10, 25), (-5, -1)] ++
    ([some 5000, some 4000, none].flatMap fun close =>
      ask (swap close) [(0, 40), (0, 49), (40, 50), (39, 50), (40, 60), (0, 60), (50, 60), (-1, 60), (45, 49)]) ++
    ask long [(0, 5), (5, 12), (0, 12), (5, 20), (0, 25), (12, 25), (20, 25), (25, 40), (0, 40), (25, 60), (40, 60),
      (0, 60),
      (30, 34), (60, 61)]).toArray

/-- Points in seconds; the flags are the ones that the state allows. -/
def seen (id : Nat) (value occurred : Int) (state : State := .valid) (flags : List Flag := []) : Entry :=
  { id, value, occurred, received := occurred, state, flags }

structure Ask where
  plan : String
  kind : Kind := .odometer
  modulus : Option Int := none
  at_ : Int := 0
  final : Option Int := none
  newModulus : Option Int := none
  after : Int := 0
  target : Nat := 0

def Ask.answer (a : Ask) (series : List Entry) : Option Boundary :=
  match a.plan, a.final with
  | "REPLACEMENT", _ => replace a.kind a.modulus series a.at_ a.final a.newModulus a.after
  | "RESET", some old => reset a.kind a.modulus series a.at_ old a.after
  | "ROLLOVER", _ => match series.dropWhile (·.id != a.target) with
    | t :: back => rollover a.modulus (series.takeWhile (·.id != a.target)) t back
    | [] => none
  | _, _ => none

def boundaryCase (series : List Entry) (a : Ask) : Json :=
  let given := series.map fun e => Json.mkObj [("id", MoneyMeter.name e.id), ("value", toJson e.value),
    ("occurred", toJson e.occurred), ("received", toJson e.received), ("state", e.state.code),
    ("flags", toJson (e.flags.map (·.code)))]
  vector (Json.mkObj [("plan", a.plan), ("kind", a.kind.code), ("modulus", optional a.modulus), ("at", toJson a.at_),
      ("final", optional a.final), ("newModulus", optional a.newModulus), ("after", toJson a.after),
      ("target", MoneyMeter.name a.target), ("series", Json.arr given.toArray)]) <|
    match a.answer series with
    | none => Json.null
    | some b => Json.mkObj [("previous", MoneyMeter.name b.previous), ("close", optional b.close), ("open",
      toJson b.open_),
        ("implied", optional b.implied)]

def boundaryCases : Array Json :=
  let plain := [seen 1 1000 0, seen 2 5000 10, seen 3 4000 20 .suspect [.belowPrevious], seen 4 6000 30 .voided]
  let late := [seen 1 1000 0, seen 2 5000 10, seen 3 5100 20]
  let wrap (state : State) (flags : List Flag) (value : Int) (rest : List Entry) :=
    [seen 1 900 0, seen 2 950 10, seen 3 value 20 state flags] ++ rest
  let roll : List Flag := [.possibleRollover]
  let replacement (final : Option Int) (at_ after : Int) : Ask := { plan := "REPLACEMENT", final, at_, after }
  let reset_ (old at_ after : Int) : Ask := { plan := "RESET", final := some old, at_, after }
  let rollover_ (modulus : Option Int) (target : Nat) : Ask := { plan := "ROLLOVER", modulus, target }
  (([(some 4999, 25, 0), (some 5000, 25, 0), (some 5001, 25, 7), (none, 25, 7), (some 5000, 20, 0), (some 5000, 21, 0),
      (some 5000, 11, 0), (some 5000, 0, 0), (some 5000, 25, -1), (some 1000000000000, 25, 1000000000000),
      (some 1000000000001, 25, 0), (some 5000, 25, 1000000000001)] : List (Option Int × Int × Int)).map fun (f, t, o) =>
      boundaryCase plain (replacement f t o)) ++
  [ boundaryCase late (replacement (some 6000) 20 0), boundaryCase late (replacement (some 6000) 21 0),
    boundaryCase [seen 1 1000 0 .voided] (replacement none 5 0),
    boundaryCase (plain.take 3) { replacement (some 5999) 25 99 with modulus := some 6000, newModulus := some 100 },
    boundaryCase plain { replacement (some 6000) 25 0 with modulus := some 6001 },
    boundaryCase plain { replacement (some 6001) 25 0 with modulus := some 6001 },
    boundaryCase plain { replacement (some 5000) 25 100 with newModulus := some 100 },
    boundaryCase plain { replacement (some 5000) 25 0 with newModulus := some 0 },
    boundaryCase [seen 1 1000 0] { replacement (some 3600000000) 25 3600000000 with kind := .hours },
    boundaryCase [seen 1 1000 0] { replacement (some 3600000001) 25 0 with kind := .hours } ] ++
  (([(4999, 25, 0), (5000, 25, 0), (5001, 25, 7000), (5000, 20, 0), (5000, 19, 0), (5000, 30, 0), (5000, 10, 0), (5000,
    11, 3),
      (5000, 0, 0), (-1, 25, 0), (5000, 25, -1), (1000000000001, 25, 0), (5000, 25, 1000000000001)]
      : List (Int × Int × Int)).map fun (o, t, n) => boundaryCase plain (reset_ o t n)) ++
  [ boundaryCase late (reset_ 6000 15 0), boundaryCase late (reset_ 6000 20 0), boundaryCase late (reset_ 6000 21 0),
    boundaryCase (plain.take 3) { reset_ 6000 25 0 with modulus := some 6000 },
    boundaryCase (plain.take 3) { reset_ 5999 25 5999 with modulus := some 6000 } ] ++
  [ boundaryCase (wrap .suspect roll 40 []) (rollover_ (some 1000) 3),
    boundaryCase (wrap .suspect roll 0 []) (rollover_ (some 1000) 3),
    boundaryCase (wrap .suspect roll 949 []) (rollover_ (some 1000) 3),
    boundaryCase (wrap .suspect roll 950 []) (rollover_ (some 1000) 3),
    boundaryCase (wrap .suspect [.implausibleRate] 40 []) (rollover_ (some 1000) 3),
    boundaryCase (wrap .valid [] 980 []) (rollover_ (some 1000) 3),
      boundaryCase (wrap .voided [] 40 []) (rollover_ (some 1000) 3),
    boundaryCase (wrap .suspect roll 40 [seen 4 990 30]) (rollover_ (some 1000) 3),
    boundaryCase (wrap .suspect roll 40 [seen 4 60 30 .suspect roll]) (rollover_ (some 1000) 3),
    boundaryCase (wrap .suspect roll 40 [seen 4 60 20 .suspect roll]) (rollover_ (some 1000) 3),
    boundaryCase (wrap .suspect roll 40 [seen 4 60 20 .voided]) (rollover_ (some 1000) 3),
    boundaryCase (wrap .suspect roll 40 []) (rollover_ (some 1000) 1),
      boundaryCase (wrap .suspect roll 40 []) (rollover_ (some 1000) 7),
    boundaryCase (wrap .suspect [.belowPrevious] 40 []) (rollover_ none 3),
    boundaryCase [seen 1 900 0 .voided, seen 2 40 10 .suspect roll] (rollover_ (some 1000) 2),
    boundaryCase [seen 1 900 10, seen 2 40 10 .suspect roll] (rollover_ (some 1000) 2) ] |>.toArray

def vectors : List Vectors :=
  [ ⟨"money/meter-usage", ["BR-METER-007", "BR-METER-018", "BR-METER-022"], usageCases⟩,
    ⟨"money/meter-boundary", ["BR-METER-018", "BR-METER-019", "BR-METER-020"], boundaryCases⟩ ]

end Abastevo.MoneyMeterUse
