import Abastevo.Kernel.Contract

/-! The four distances of a trip (`docs/enterprise/modules/gps-navigation.md`, BR-GPS-027 to 029): planned, estimated by
the engine, recorded by the phone and read on the odometer. `Emp4Distance` proves how the odometer and the track are
read from a trip; here the four sources arrive ready, each in its own place, and any of them can be wrong. -/

namespace Abastevo.TrackingDistance

open Lean (Json toJson)

inductive Kind | odometer | gps | planned | estimate
  deriving DecidableEq, Repr

def Kind.code : Kind → String
  | odometer => "ODOMETER" | gps => "GPS" | planned => "PLANNED" | estimate => "ESTIMATE"

inductive Status | ok | insufficient | withheld | unknown
  deriving DecidableEq, Repr

def Status.code : Status → String
  | ok => "OK" | insufficient => "INSUFFICIENT_DATA" | withheld => "WITHHELD" | unknown => "GUESSED"

inductive Quality | none | precise | approximate | insufficient | unknown
  deriving DecidableEq, Repr

def Quality.code : Quality → String
  | none => "" | precise => "PRECISE" | approximate => "APPROXIMATE" | insufficient => "INSUFFICIENT"
  | unknown => "GOOD"

/-- `DistanceSource`, with every field as the caller wrote it. -/
structure Source where
  kind : Kind
  status : Status := .ok
  reason : String := ""
  metres : Int := 0
  quality : Quality := .none
  deriving DecidableEq, Repr

def ceiling : Int := 1000000000000

def reasons : Kind → List String
  | .odometer => ["TRIP_NOT_FINISHED", "TRIP_CANCELLED", "NO_METER", "NO_START_READING", "NO_FINAL_READING",
      "NO_READING_BEFORE", "METER_GAP", "METER_UNAVAILABLE"]
  | .gps => ["NO_TRACK", "NOT_PROCESSED", "NO_GPS_DISTANCE"]
  | .planned => ["NO_ROUTE_PLAN"]
  | .estimate => ["NO_ROUTE_COMPUTATION"]

/-- `DistanceSource.valid`. -/
def Source.valid (s : Source) (k : Kind) : Bool :=
  if s.kind ≠ k ∨ s.metres < 0 ∨ ceiling < s.metres then false
  else if s.quality = .unknown ∨ (k ≠ .gps ∧ s.quality ≠ .none) then false
  else match s.status with
    | .ok => decide (s.reason = "" ∧ (k = .gps → s.quality = .precise ∨ s.quality = .approximate))
    | .insufficient =>
      decide (s.metres = 0 ∧ ¬(k = .gps ∧ s.reason ≠ "NO_GPS_DISTANCE" ∧ s.quality ≠ .none) ∧ s.reason ∈ reasons k)
    | .withheld => decide (k = .gps ∧ s.reason = "" ∧ s.metres = 0 ∧ s.quality = .none)
    | .unknown => false

inductive Travelled
  | by_ (basis : Kind) (metres : Int)
  | unknown (reason : String)
  deriving DecidableEq, Repr

inductive Signal
  | raised (difference : Int)
  | quiet (difference : Int)
  | notEvaluated (reason : String)
  deriving DecidableEq, Repr

structure Answer where
  odometer : Source
  gps : Source
  planned : Source
  estimate : Source
  travelled : Travelled
  signal : Signal

def Source.precise (s : Source) : Bool := decide (s.status = .ok ∧ s.quality = .precise)

def travelled (o g : Source) : Travelled :=
  if o.status = .ok then .by_ .odometer o.metres
  else if g.precise then .by_ .gps g.metres
  else .unknown o.reason

def signal (o g : Source) (metres percent : Int) : Signal :=
  if o.status ≠ .ok then .notEvaluated "NO_ODOMETER_DISTANCE"
  else if g.status = .withheld then .notEvaluated "GPS_WITHHELD"
  else if g.status ≠ .ok then .notEvaluated "NO_GPS_DISTANCE"
  else if ¬g.precise then .notEvaluated "GPS_NOT_PRECISE"
  else
    let difference : Int := (g.metres - o.metres).natAbs
    if metres < difference ∧ percent * o.metres < difference * 100 then .raised difference else .quiet difference

/-- `EvaluateDistances`: `none` when one source or one limit is not acceptable. -/
def evaluate (o g p e : Source) (metres percent : Int) : Option Answer :=
  if o.valid .odometer = false ∨ g.valid .gps = false ∨ p.valid .planned = false ∨ e.valid .estimate = false ∨
      metres < 500 ∨ 10000 < metres ∨ percent < 5 ∨ 30 < percent then none
  else some ⟨o, g, p, e, travelled o g, signal o g metres percent⟩

theorem evaluated {o g p e : Source} {metres percent : Int} {a : Answer}
    (h : evaluate o g p e metres percent = some a) :
    (o.valid .odometer = true ∧ g.valid .gps = true ∧ p.valid .planned = true ∧ e.valid .estimate = true) ∧
      (500 ≤ metres ∧ metres ≤ 10000 ∧ 5 ≤ percent ∧ percent ≤ 30) ∧
      a = ⟨o, g, p, e, travelled o g, signal o g metres percent⟩ := by
  unfold evaluate at h
  split at h
  · simp at h
  · rename_i good
    simp only [not_or, Bool.not_eq_false] at good
    exact ⟨⟨good.1, good.2.1, good.2.2.1, good.2.2.2.1⟩, by omega, (Option.some.inj h).symm⟩

theorem valid_kind {s : Source} {k : Kind} (h : s.valid k = true) : s.kind = k := by
  unfold Source.valid at h
  split at h
  · simp at h
  · rename_i good; simp only [not_or, Decidable.not_not] at good; exact good.1

/-- The four distances come back exactly as they were given, each of its own kind, so a planned distance can never be
passed as the odometer. Another plan or another estimate, whatever their figures, changes neither the travelled distance
nor the signal: they are never added, averaged or put in the place of a measured one. -/
@[rule "BR-GPS-027"]
theorem the_four_distances_stay_apart (o g p e p' e' : Source) (metres percent : Int) (a b : Answer)
    (is : evaluate o g p e metres percent = some a) (other : evaluate o g p' e' metres percent = some b) :
    (a.odometer = o ∧ a.gps = g ∧ a.planned = p ∧ a.estimate = e) ∧
      (o.kind = .odometer ∧ g.kind = .gps ∧ p.kind = .planned ∧ e.kind = .estimate) ∧
      a.travelled = b.travelled ∧ a.signal = b.signal := by
  obtain ⟨⟨v1, v2, v3, v4⟩, _, rfl⟩ := evaluated is
  obtain ⟨_, _, rfl⟩ := evaluated other
  exact ⟨⟨rfl, rfl, rfl, rfl⟩, ⟨valid_kind v1, valid_kind v2, valid_kind v3, valid_kind v4⟩, rfl, rfl⟩

/-- A travelled distance is the one of the odometer whenever the odometer has one. Only without it a track may stand in,
only a precise one, and the figure says so. In every other case there is no figure, and the reason is a known one of the
odometer. It is never the plan nor the estimate. -/
@[rule "BR-GPS-028"]
theorem the_travelled_distance_is_measured (o g p e : Source) (metres percent : Int) (a : Answer)
    (is : evaluate o g p e metres percent = some a) :
    (∀ k m, a.travelled = .by_ k m ↔
      (k = .odometer ∧ o.status = .ok ∧ m = o.metres) ∨
        (k = .gps ∧ o.status ≠ .ok ∧ g.status = .ok ∧ g.quality = .precise ∧ m = g.metres)) ∧
      (∀ r, a.travelled = .unknown r → r ∈ reasons .odometer ∧ (g.status = .ok → g.quality ≠ .precise)) := by
  obtain ⟨⟨v1, _, _, _⟩, _, rfl⟩ := evaluated is
  constructor
  · intro k m
    simp only [travelled, Source.precise, decide_eq_true_eq]
    by_cases x : o.status = .ok
    · simp only [x, ite_true, Travelled.by_.injEq, true_and, ne_eq, not_true_eq_false, false_and, and_false, or_false]
      constructor <;> rintro ⟨rfl, rfl⟩ <;> exact ⟨rfl, rfl⟩
    · by_cases y : g.status = .ok ∧ g.quality = .precise
      · simp only [x, y, and_self, ite_false, ite_true, Travelled.by_.injEq, false_and, and_false, false_or, ne_eq,
          not_false_eq_true, true_and]
        constructor <;> rintro ⟨rfl, rfl⟩ <;> exact ⟨rfl, rfl⟩
      · simp only [x, y, ite_false, reduceCtorEq, false_iff, false_and, and_false, false_or, not_and]
        exact fun _ _ a b _ => y ⟨a, b⟩
  · intro r
    simp only [travelled, Source.precise, decide_eq_true_eq]
    by_cases x : o.status = .ok
    · simp [x]
    · by_cases y : g.status = .ok ∧ g.quality = .precise
      · simp [x, y]
      · simp only [x, y, ite_false, Travelled.unknown.injEq]
        rintro rfl
        refine ⟨?_, fun a b => y ⟨a, b⟩⟩
        unfold Source.valid at v1
        split at v1
        · simp at v1
        split at v1
        · simp at v1
        cases st : o.status <;> simp [st] at v1 x
        exact v1.2

/-- The signal is raised exactly when both measured distances exist, the track is precise and their difference is over
both limits of the company, which are inside the ranges of the rule. The difference counts in both directions, and a
difference equal to a limit raises nothing. -/
@[rule "BR-GPS-029"]
theorem the_signal_needs_both_limits (o g p e : Source) (metres percent d : Int) (a : Answer)
    (is : evaluate o g p e metres percent = some a) :
    (500 ≤ metres ∧ metres ≤ 10000 ∧ 5 ≤ percent ∧ percent ≤ 30) ∧
      (a.signal = .raised d ↔ o.status = .ok ∧ g.status = .ok ∧ g.quality = .precise ∧
        (d = g.metres - o.metres ∨ d = o.metres - g.metres) ∧ 0 ≤ d ∧ metres < d ∧ percent * o.metres < d * 100) := by
  obtain ⟨_, limits, rfl⟩ := evaluated is
  refine ⟨limits, ?_⟩
  simp only [signal, Source.precise, decide_eq_true_eq]
  by_cases x : o.status = .ok
  · by_cases w : g.status = .withheld
    · simp [x, w]
    · by_cases y : g.status = .ok
      · by_cases q : g.quality = .precise
        · simp only [x, y, q, ne_eq, not_true_eq_false, ite_false, and_self, reduceCtorEq, true_and]
          split
          · rename_i over; simp only [Signal.raised.injEq]
            constructor
            · rintro rfl; exact ⟨by omega, by omega, over⟩
            · rintro ⟨eq, pos, _⟩; omega
          · rename_i under; simp only [reduceCtorEq, false_iff]
            rintro ⟨eq, pos, over⟩
            have same : ((g.metres - o.metres).natAbs : Int) = d := by omega
            exact under (by rw [same]; exact over)
        · simp [x, y, q]
      · simp [x, w, y]
  · simp [x]

/-! ### Cases for the code -/

def Source.json (s : Source) : Json := Json.mkObj [("kind", s.kind.code), ("status", s.status.code),
  ("reason", s.reason), ("metres", toJson s.metres), ("quality", s.quality.code)]

def Answer.json (a : Answer) : Json := Json.mkObj <|
  [("apart", toJson [a.odometer.metres, a.gps.metres, a.planned.metres, a.estimate.metres])] ++
  (match a.travelled with
    | .by_ k m => [("basis", Json.str k.code), ("travelled", toJson m)]
    | .unknown r => [("basis", Json.str r), ("travelled", Json.null)]) ++
  (match a.signal with
    | .raised d => [("signal", Json.str "RAISED"), ("difference", toJson d)]
    | .quiet d => [("signal", Json.str "NOT_RAISED"), ("difference", toJson d)]
    | .notEvaluated r => [("signal", Json.str r), ("difference", Json.null)])

def fourCases : Array Json := Id.run do
  let o : Source := { kind := .odometer, metres := 290000 }
  let g : Source := { kind := .gps, metres := 262000, quality := .precise }
  let p : Source := { kind := .planned, metres := 300000 }
  let e : Source := { kind := .estimate, metres := 295000 }
  let noO : Source := { kind := .odometer, status := .insufficient, reason := "NO_METER" }
  let noP : Source := { kind := .planned, status := .insufficient, reason := "NO_ROUTE_PLAN" }
  let noE : Source := { kind := .estimate, status := .insufficient, reason := "NO_ROUTE_COMPUTATION" }
  let mut all : List (Source × Source × Source × Source × Int × Int) := []
  -- Each absent reason, in its own place and in every other place.
  for k in [Kind.odometer, .gps, .planned, .estimate] do
    for r in ["", "MADE_UP"] ++ (([Kind.odometer, .gps, .planned, .estimate].map reasons).flatten) do
      let s : Source := { kind := k, status := .insufficient, reason := r }
      let four : Source × Source × Source × Source := match k with
        | .odometer => (s, g, p, e) | .gps => (o, s, p, e) | .planned => (noO, g, s, e) | .estimate => (noO, g, p, s)
      all := all ++ [(four.1, four.2.1, four.2.2.1, four.2.2.2, 2000, 10)]
  -- A source in the place of another one.
  let swapped : List (Source × Source × Source × Source) :=
    [(p, g, p, e), (o, o, p, e), (o, g, e, e), (o, g, p, p), (e, g, p, o), (g, o, p, e)]
  all := all ++ swapped.map fun (a, b, c, d) => (a, b, c, d, (2000 : Int), (10 : Int))
  -- Every state and quality of the track, with and without an odometer; the plan and the estimate change.
  for o' in [o, noO] do
    for status in [Status.ok, .insufficient, .withheld, .unknown] do
      for quality in [Quality.none, .precise, .approximate, .insufficient, .unknown] do
        for reason in (if status = .insufficient then ["NO_TRACK", "NO_GPS_DISTANCE"] else [""]) do
          let m := if status = .ok then 262000 else 0
          all := all ++ [(o', { kind := .gps, status, reason, metres := m, quality }, p, e, 2000, 10)]
  for (p', e') in [(p, e), (noP, e), (p, noE), (noP, noE), ({ p with metres := 0 }, { e with metres := 1 })] do
    for o' in [o, noO] do
      for g' in [g, { g with quality := .approximate }] do
        all := all ++ [(o', g', p', e', 2000, 10)]
  -- A quality where there is none, a value where there is a reason, and the bounds of a distance.
  let bounds : List (Source × Source × Source × Source) := [({ o with quality := .precise }, g, p, e),
    (o, g, { p with quality := .precise }, e), ({ noO with metres := 1 }, g, p, e), (o, g, { noP with metres := 1 }, e),
    ({ o with reason := "NO_METER" }, g, p, e), ({ o with status := .withheld, metres := 0 }, g, p, e),
    (o, { kind := .gps, status := .withheld, metres := 5 }, p, e), ({ o with metres := -1 }, g, p, e),
    ({ o with metres := ceiling }, g, p, e), ({ o with metres := ceiling + 1 }, g, p, e),
    ({ o with metres := 0 }, { g with metres := 0 }, p, e), (o, g, { p with metres := ceiling + 1 }, e),
    (o, g, p, { e with metres := -1 })]
  all := all ++ bounds.map fun (a, b, c, d) => (a, b, c, d, (2000 : Int), (10 : Int))
  -- Both limits of the signal, each side, above and below the odometer.
  for (o', g', metres, percent) in ([(20000, 22000, 2000, 10), (20000, 22001, 2000, 10), (20000, 18000, 2000, 10),
      (20000, 17999, 2000, 10), (30000, 33000, 2000, 10), (30000, 33001, 2000, 10), (30000, 27000, 2000, 10),
      (30000, 26999, 2000, 10), (10000, 10500, 500, 5), (10000, 10501, 500, 5), (100000, 130000, 10000, 30),
      (100000, 130001, 10000, 30), (0, 501, 500, 5), (0, 500, 500, 5), (290000, 262000, 499, 10),
      (290000, 262000, 10001, 10), (290000, 262000, 2000, 4), (290000, 262000, 2000, 31),
      (290000, 290000, 2000, 10)] : List (Int × Int × Int × Int)) do
    all := all ++ [({ o with metres := o' }, { g with metres := g' }, p, e, metres, percent)]
  return (all.map fun (o, g, p, e, metres, percent) =>
    vector (Json.mkObj [("odometer", o.json), ("gps", g.json), ("planned", p.json), ("estimate", e.json),
      ("metres", toJson metres), ("percent", toJson percent)])
      (((evaluate o g p e metres percent).map Answer.json).getD .null)).toArray

def vectors : List Vectors :=
  [⟨"tracking/four-distances", ["BR-GPS-027", "BR-GPS-028", "BR-GPS-029"], fourCases⟩]

end Abastevo.TrackingDistance
