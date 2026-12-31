import Abastevo.Rules.Emp3Mission

/-! The planned stops of a mission and the stops and legs of its trip (`docs/enterprise/contract.md`, B-BR-EMP-475, 476
and 477). Instants are minutes; the identity 0 is a missing one. -/

namespace Abastevo.Emp4Stops

open Lean (Json toJson)
open Emp3Mission (planText)

/-! ### The planned stops (B-BR-EMP-475) -/

/-- `NewPlannedStops`: no list is a plan without stops; a list has 1 to 20 places. -/
def planned : Option (List String) → Option (List String)
  | none => some []
  | some places => if places = [] ∨ 20 < places.length ∨ ¬(∀ p ∈ places, planText p = true) then none else some places

inductive Point | start | stop (n : Nat) | destination
  deriving DecidableEq

/-- `PlannedStops.Legs` from a point, with the number of the next stop. -/
def legsFrom (from_ : Point) (next : Nat) : List String → List (Point × Point)
  | [] => [(from_, .destination)]
  | _ :: rest => (from_, .stop next) :: legsFrom (.stop next) (next + 1) rest

def plannedLegs (places : List String) : List (Point × Point) := legsFrom .start 1 places

/-- A plan has no stop, or 1 to 20 of them that keep the text and the order that were asked for; every place says
something, in at most 280 characters, and holds no number with the shape of a CPF. An empty list is refused. -/
@[rule "B-BR-EMP-475"]
theorem the_stops_of_a_plan_are_bounded_places (asked : Option (List String)) (stops : List String)
    (h : planned asked = some stops) :
    (asked = none ∧ stops = []) ∨ (asked = some stops ∧ 1 ≤ stops.length ∧ stops.length ≤ 20 ∧
      ∀ p ∈ stops, planText p = true) := by
  unfold planned at h
  split at h
  · exact .inl ⟨rfl, by simpa using h.symm⟩
  · split at h
    · simp at h
    · rename_i places right
      simp only [Option.some.injEq] at h; subst h
      simp only [not_or, Decidable.not_not] at right
      refine .inr ⟨rfl, ?_, by omega, right.2.2⟩
      have := List.length_pos_iff.mpr right.1; omega

theorem legsFrom_shape (from_ : Point) (next : Nat) (places : List String) :
    legsFrom from_ next places = (from_ :: (List.range places.length).map fun n => Point.stop (next + n)).zip
      ((List.range places.length).map (fun n => Point.stop (next + n)) ++ [.destination]) := by
  induction places generalizing from_ next with
  | nil => simp [legsFrom]
  | cons _ rest ih =>
    have shift : (List.range (rest.length + 1)).map (fun n => Point.stop (next + n)) =
        Point.stop next :: (List.range rest.length).map fun n => Point.stop (next + 1 + n) := by
      rw [List.range_succ_eq_map, List.map_cons, List.map_map, Nat.add_zero, List.cons.injEq]
      refine ⟨rfl, List.map_congr_left fun n _ => ?_⟩
      simp only [Function.comp, Point.stop.injEq]; omega
    rw [legsFrom, ih, List.length_cons, shift]
    simp

/-- The legs of a plan join the start, every stop in its order and the destination: each one begins where the one before
it ended, and there is one more than there are stops. -/
@[rule "B-BR-EMP-475"]
theorem the_planned_legs_join_the_start_the_stops_and_the_destination (places : List String) :
    let stops := (List.range places.length).map fun n => Point.stop (n + 1)
    (plannedLegs places).map (·.1) = .start :: stops ∧ (plannedLegs places).map (·.2) = stops ++ [.destination] ∧
      (plannedLegs places).length = places.length + 1 := by
  have shift : (List.range places.length).map (fun n => Point.stop (1 + n)) =
      (List.range places.length).map fun n => Point.stop (n + 1) :=
    List.map_congr_left fun n _ => by rw [Nat.add_comm]
  dsimp only
  rw [plannedLegs, legsFrom_shape, shift]
  refine ⟨?_, ?_, by simp⟩
  · rw [List.map_fst_zip]; simp
  · rw [List.map_snd_zip]; simp

/-! ### The observed stops and legs (B-BR-EMP-476 and 477) -/

inductive Mark | start | stop | arrival | departure | finish | cancel | unknown
  deriving DecidableEq

def Mark.code : Mark → String
  | start => "START" | stop => "STOP" | arrival => "ARRIVAL" | departure => "DEPARTURE" | finish => "FINISH"
  | cancel => "CANCEL" | unknown => "NOTE"

structure Fact where
  mark : Mark
  id : Nat
  at_ : Int
  deriving DecidableEq

inductive Issue | arrivalMissing | departureMissing
  deriving DecidableEq

def Issue.code : Issue → String | arrivalMissing => "ARRIVAL_MISSING" | departureMissing => "DEPARTURE_MISSING"

structure Stop where
  arrival : Option Fact
  departure : Option Fact
  issue : Option Issue
  deriving DecidableEq

structure Leg where
  departure : Option Fact
  arrival : Option Fact
  issue : Option Issue
  deriving DecidableEq

structure Observation where
  stops : List Stop
  legs : List Leg
  /-- What was declared after the recorded end. -/
  after : List Fact
  deriving DecidableEq

/-- Where the vehicle is: on a leg that a fact began, or at the stop that a fact opened. -/
inductive Where | moving (since : Fact) | stopped (at_ : Fact)

def Fact.opens (f : Fact) : Bool := decide (f.mark = .stop) || decide (f.mark = .arrival)

/-- The walk over the facts in their order. -/
def walk (end_ : Option Fact) : Where → List Fact → List Stop × List Leg
  | .moving f, [] => ([], [⟨some f, end_, none⟩])
  | .stopped a, [] => ([⟨some a, none, none⟩], [])
  | .moving f, x :: rest =>
    if x.opens then ((walk end_ (.stopped x) rest).1, ⟨some f, some x, none⟩ :: (walk end_ (.stopped x) rest).2)
    else (⟨none, some x, some .arrivalMissing⟩ :: (walk end_ (.moving x) rest).1,
      ⟨some f, none, some .arrivalMissing⟩ :: (walk end_ (.moving x) rest).2)
  | .stopped a, x :: rest =>
    if x.opens then (⟨some a, none, some .departureMissing⟩ :: (walk end_ (.stopped x) rest).1,
      ⟨none, some x, some .departureMissing⟩ :: (walk end_ (.stopped x) rest).2)
    else (⟨some a, some x, none⟩ :: (walk end_ (.moving x) rest).1, (walk end_ (.moving x) rest).2)

/-- The shared order of the timeline: the declared instant, then the identity. -/
def Fact.le (a b : Fact) : Bool := if a.at_ ≠ b.at_ then decide (a.at_ < b.at_) else decide (a.id ≤ b.id)

def fits (start : Fact) (end_ : Option Fact) (facts : List Fact) : Bool :=
  decide (start.mark = .start) && decide (start.id ≠ 0) &&
    end_.all (fun e => (decide (e.mark = .finish) || decide (e.mark = .cancel)) && decide (e.id ≠ 0) &&
      decide (start.at_ ≤ e.at_)) &&
    facts.all (fun f => (f.opens || decide (f.mark = .departure)) && decide (f.id ≠ 0) && decide (start.at_ ≤ f.at_)) &&
    decide ((facts.map (·.id)).Nodup)

/-- What was declared until the recorded end, and what was declared after it, each in the order of the timeline. -/
def inside (end_ : Option Fact) (facts : List Fact) : List Fact :=
  (facts.filter fun f => end_.all fun e => decide (f.at_ ≤ e.at_)).mergeSort Fact.le
def outside (end_ : Option Fact) (facts : List Fact) : List Fact :=
  (facts.filter fun f => !end_.all fun e => decide (f.at_ ≤ e.at_)).mergeSort Fact.le

/-- `ObserveStops`. -/
def observe (start : Fact) (end_ : Option Fact) (facts : List Fact) : Option Observation :=
  if fits start end_ facts then
    let found := walk end_ (.moving start) (inside end_ facts)
    some ⟨found.1, found.2, outside end_ facts⟩
  else none

theorem Fact.le_iff (a b : Fact) : a.le b = true ↔ a.at_ < b.at_ ∨ (a.at_ = b.at_ ∧ a.id ≤ b.id) := by
  unfold Fact.le; by_cases h : a.at_ = b.at_ <;> simp [h]

theorem Fact.trans (a b c : Fact) (h : a.le b = true) (g : b.le c = true) : a.le c = true := by
  rw [Fact.le_iff] at *; omega

theorem Fact.total (a b : Fact) : (a.le b || b.le a) = true := by
  rw [Bool.or_eq_true, Fact.le_iff, Fact.le_iff]; omega

theorem one_fact_of_an_identity (facts : List Fact) (once : (facts.map (·.id)).Nodup) (a b : Fact) (ma : a ∈ facts)
    (mb : b ∈ facts) (same : a.id = b.id) : a = b := by
  induction facts with
  | nil => simp at ma
  | cons x rest ih =>
    rw [List.map_cons, List.nodup_cons] at once
    rcases List.mem_cons.mp ma with ea | ia <;> rcases List.mem_cons.mp mb with eb | ib
    · rw [ea, eb]
    · subst ea; exact absurd (same ▸ List.mem_map_of_mem ib) once.1
    · subst eb; exact absurd (same ▸ List.mem_map_of_mem ia) once.1
    · exact ih once.2 ia ib

theorem one_order (first second : List Fact) (same : first.Perm second) (once : (first.map (·.id)).Nodup) :
    first.mergeSort Fact.le = second.mergeSort Fact.le := by
  refine List.Perm.eq_of_pairwise (le := fun a b => a.le b = true) (fun a b ma mb h g => ?_)
    (List.pairwise_mergeSort Fact.trans Fact.total first) (List.pairwise_mergeSort Fact.trans Fact.total second)
    ((List.mergeSort_perm _ _).trans (same.trans (List.mergeSort_perm _ _).symm))
  have ia : a ∈ first := List.mem_mergeSort.mp ma
  have ib : b ∈ first := same.mem_iff.mpr (List.mem_mergeSort.mp mb)
  rw [Fact.le_iff] at h g
  exact one_fact_of_an_identity first once a b ia ib (by omega)

/-- The order in which the facts arrived never shows. -/
@[rule "B-BR-EMP-476"]
theorem the_order_of_delivery_never_shows (start : Fact) (end_ : Option Fact) (first second : List Fact)
    (same : first.Perm second) : observe start end_ first = observe start end_ second := by
  have ids : (first.map (·.id)).Perm (second.map (·.id)) := same.map _
  have fit : fits start end_ first = fits start end_ second := by
    unfold fits
    rw [same.all_eq, decide_eq_decide.mpr ids.nodup_iff]
  unfold observe
  rw [fit]
  split
  · rename_i ok
    have once : (first.map (·.id)).Nodup := by
      rw [← fit] at ok; simp only [fits, Bool.and_eq_true, decide_eq_true_eq] at ok; exact ok.2
    have sub (p : Fact → Bool) : ((first.filter p).map (·.id)).Nodup := once.sublist (List.filter_sublist.map _)
    rw [inside, inside, outside, outside, one_order _ _ (same.filter _) (sub _), one_order _ _ (same.filter _) (sub _)]
  · rfl

/-! What a walk leaves behind. -/

def Stop.facts (s : Stop) : List Fact := s.arrival.toList ++ s.departure.toList

def Where.pending : Where → List Fact | .moving _ => [] | .stopped a => [a]
def Where.began : Where → List Fact | .moving f => [f] | .stopped _ => []

theorem walk_facts (end_ : Option Fact) (w : Where) (facts : List Fact) :
    (walk end_ w facts).1.flatMap Stop.facts = w.pending ++ facts := by
  induction facts generalizing w with
  | nil => cases w <;> simp [walk, Stop.facts, Where.pending]
  | cons x rest ih =>
    cases w <;> simp only [walk] <;> split <;> simp [ih, Stop.facts, Where.pending]

theorem walk_departures (end_ : Option Fact) (w : Where) (facts : List Fact) :
    (walk end_ w facts).2.filterMap (·.departure) = w.began ++ facts.filter (fun f => !f.opens) := by
  induction facts generalizing w with
  | nil => cases w <;> simp [walk, Where.began]
  | cons x rest ih =>
    cases w <;> simp only [walk] <;> split <;> rename_i o <;> simp [ih, Where.began, o]

/-- Whether the vehicle is at a stop when the facts end. -/
def Where.ends (w : Where) (facts : List Fact) : Bool := match facts.getLast? with
  | some last => last.opens
  | none => match w with | .moving _ => false | .stopped _ => true

theorem ends_cons (w v : Where) (x : Fact) (rest : List Fact)
    (now : x.opens = match v with | .moving _ => false | .stopped _ => true) : w.ends (x :: rest) = v.ends rest := by
  unfold Where.ends
  cases rest with
  | nil => simp [now]
  | cons y more =>
    rw [List.getLast?_cons_cons]
    cases last : (y :: more).getLast? with
    | none => simp at last
    | some _ => rfl

theorem walk_arrivals (end_ : Option Fact) (w : Where) (facts : List Fact) :
    (walk end_ w facts).2.filterMap (·.arrival) =
      facts.filter Fact.opens ++ (if w.ends facts then [] else end_.toList) := by
  induction facts generalizing w with
  | nil => cases w <;> cases end_ <;> simp [walk, Where.ends]
  | cons x rest ih =>
    cases w <;> simp only [walk] <;> split <;> rename_i o
    · rw [ends_cons _ (.stopped x) x rest (by simp [o])]; simp [ih, o]
    · rw [ends_cons _ (.moving x) x rest (by simp [o])]; simp [ih, o]
    · rw [ends_cons _ (.stopped x) x rest (by simp [o])]; simp [ih, o]
    · rw [ends_cons _ (.moving x) x rest (by simp [o])]; simp [ih, o]

theorem observe_parts {start : Fact} {end_ : Option Fact} {facts : List Fact} {o : Observation}
    (h : observe start end_ facts = some o) : fits start end_ facts = true ∧
      o.stops = (walk end_ (.moving start) (inside end_ facts)).1 ∧
      o.legs = (walk end_ (.moving start) (inside end_ facts)).2 ∧ o.after = outside end_ facts := by
  unfold observe at h
  split at h
  · rename_i ok; simp only [Option.some.injEq] at h; subst h; exact ⟨ok, rfl, rfl, rfl⟩
  · simp at h

/-- The start opens the first leg and each departure opens one more; each stop or arrival ends one, and the end of the
trip closes the last one, unless the vehicle was at a stop: then the trip ends there. -/
@[rule "B-BR-EMP-476"]
theorem every_leg_runs_between_its_facts (start : Fact) (end_ : Option Fact) (facts : List Fact) (o : Observation)
    (h : observe start end_ facts = some o) :
    let trip := inside end_ facts
    o.legs.filterMap (·.departure) = start :: trip.filter (fun f => decide (f.mark = .departure)) ∧
      o.legs.filterMap (·.arrival) = trip.filter Fact.opens ++
        (if (trip.getLast?.any Fact.opens) = true then [] else end_.toList) := by
  obtain ⟨ok, _, legs, _⟩ := observe_parts h
  dsimp only
  rw [legs, walk_departures, walk_arrivals]
  refine ⟨?_, ?_⟩
  · refine congrArg (start :: ·) (List.filter_congr fun f m => ?_)
    have m := (List.mem_filter.mp (List.mem_mergeSort.mp m)).1
    simp only [fits, Bool.and_eq_true, List.all_eq_true, Bool.or_eq_true, decide_eq_true_eq] at ok
    have := (ok.1.2 f m).1.1
    cases mark : f.mark <;> simp_all [Fact.opens]
  · unfold Where.ends
    cases (inside end_ facts).getLast? <;> simp

/-- Nothing is dropped, joined or put in another order: the boundaries of the stops, one after the other, are exactly
the facts of the trip in the order of the timeline; and what was declared after the recorded end is listed apart. -/
@[rule "B-BR-EMP-477"]
theorem no_observation_is_lost_or_moved (start : Fact) (end_ : Option Fact) (facts : List Fact) (o : Observation)
    (h : observe start end_ facts = some o) :
    o.stops.flatMap Stop.facts = inside end_ facts ∧ (o.stops.flatMap Stop.facts ++ o.after).Perm facts ∧
      (∀ f ∈ o.stops.flatMap Stop.facts, ∀ e, end_ = some e → f.at_ ≤ e.at_) ∧
      ∀ f ∈ o.after, ∃ e, end_ = some e ∧ e.at_ < f.at_ := by
  obtain ⟨_, stops, _, after⟩ := observe_parts h
  have all : o.stops.flatMap Stop.facts = inside end_ facts := by rw [stops, walk_facts]; simp [Where.pending]
  refine ⟨all, ?_, fun f m e is => ?_, fun f m => ?_⟩
  · rw [all, after, inside, outside]
    exact (List.Perm.append (List.mergeSort_perm _ _) (List.mergeSort_perm _ _)).trans (List.filter_append_perm _ _)
  · rw [all, inside, List.mem_mergeSort, List.mem_filter, is] at m; simpa using m.2
  · rw [after, outside, List.mem_mergeSort, List.mem_filter] at m
    cases end_ with
    | none => simp at m
    | some e => exact ⟨e, rfl, by simpa using m.2⟩

/-- A missing boundary is always said, and never filled: a stop without its arrival says so; one without its departure
says so when another stop follows, and the last one is only where the trip still is; and a leg that nothing began, or
that nothing ended before the next fact, says the same as its stop. -/
def Stop.honest (last : Bool) (s : Stop) : Prop :=
  (s.issue = some .arrivalMissing ↔ s.arrival = none) ∧
    (s.issue = some .departureMissing ↔ s.departure = none ∧ last = false) ∧ (s.arrival ≠ none ∨ s.departure ≠ none)

theorem walk_honest (end_ : Option Fact) (w : Where) (facts : List Fact) :
    (∀ s ∈ (walk end_ w facts).1.dropLast, s.honest false) ∧
      (∀ s, (walk end_ w facts).1.getLast? = some s → s.honest false ∨ s.honest true) ∧
      ((walk end_ w facts).1.map (·.issue)).filter Option.isSome =
        ((walk end_ w facts).2.map (·.issue)).filter Option.isSome := by
  induction facts generalizing w with
  | nil => cases w <;> simp [walk, Stop.honest]
  | cons x rest ih =>
    have front (s : Stop) (list : List Stop) (good : s.honest false)
        (old : (∀ t ∈ list.dropLast, t.honest false) ∧ ∀ t, list.getLast? = some t → t.honest false ∨ t.honest true) :
        (∀ t ∈ (s :: list).dropLast, t.honest false) ∧
          ∀ t, (s :: list).getLast? = some t → t.honest false ∨ t.honest true := by
      cases list with
      | nil => simp [good]
      | cons y more =>
        rw [List.dropLast_cons_cons, List.getLast?_cons_cons]
        exact ⟨fun t m => (List.mem_cons.mp m).elim (fun e => e ▸ good) (old.1 t), old.2⟩
    cases w <;> simp only [walk] <;> split
    · exact ⟨(ih (.stopped x)).1, (ih (.stopped x)).2.1, by simpa using (ih (.stopped x)).2.2⟩
    · have f := front ⟨none, some x, some .arrivalMissing⟩ _ (by simp [Stop.honest])
        ⟨(ih (.moving x)).1, (ih (.moving x)).2.1⟩
      exact ⟨f.1, f.2, by simpa using (ih (.moving x)).2.2⟩
    · rename_i a _
      have f := front ⟨some a, none, some .departureMissing⟩ _ (by simp [Stop.honest])
        ⟨(ih (.stopped x)).1, (ih (.stopped x)).2.1⟩
      exact ⟨f.1, f.2, by simpa using (ih (.stopped x)).2.2⟩
    · rename_i a _
      have f := front ⟨some a, some x, none⟩ _ (by simp [Stop.honest]) ⟨(ih (.moving x)).1, (ih (.moving x)).2.1⟩
      exact ⟨f.1, f.2, by simpa using (ih (.moving x)).2.2⟩

/-- A missing boundary is said and never filled. Every stop but the last says that its arrival or its departure is
missing exactly when it is; the last one may also be without a departure because the trip is, or ended, there. The legs
say the same problems, in the same order. -/
@[rule "B-BR-EMP-477"]
theorem a_missing_boundary_is_said (start : Fact) (end_ : Option Fact) (facts : List Fact) (o : Observation)
    (h : observe start end_ facts = some o) :
    (∀ s ∈ o.stops.dropLast, (s.issue = some .arrivalMissing ↔ s.arrival = none) ∧
        (s.issue = some .departureMissing ↔ s.departure = none)) ∧
      (∀ s, o.stops.getLast? = some s → (s.issue = some .arrivalMissing ↔ s.arrival = none)) ∧
      (o.stops.map (·.issue)).filter Option.isSome = (o.legs.map (·.issue)).filter Option.isSome := by
  obtain ⟨_, stops, legs, _⟩ := observe_parts h
  have w := walk_honest end_ (.moving start) (inside end_ facts)
  rw [stops, legs]
  exact ⟨fun s m => ⟨(w.1 s m).1, by simpa using (w.1 s m).2.1⟩, fun s m => (w.2.1 s m).elim (·.1) (·.1), w.2.2⟩

/-! ### Cases for the code -/

def Point.code : Point → String
  | start => "START" | stop n => s!"STOP{n}" | destination => "DESTINATION"

def plannedCases : Array Json :=
  let text (n : Nat) : String := String.join (List.replicate n "a")
  let lists : List (Option (List String)) := [none, some [], some ["Client A"], some ["Client B", "Client A"],
    some ["Client A", "Client A"], some [""], some [" "], some ["Client A", " "], some [text 280], some [text 281],
    some ["a\nb"], some ["12345678909"], some ["Client A", "Call 123.456.789-09"], some ["1234567890"]] ++
    [19, 20, 21].map fun n => some ((List.range n).map fun i => s!"Stop {i + 1}")
  (lists.map fun list => vector (Json.mkObj [("stops", toJson list)]) (match planned list with
    | none => Json.mkObj [("ok", false)]
    | some stops => Json.mkObj [("ok", true), ("stops", toJson stops), ("legs", Json.arr
        ((plannedLegs stops).map fun leg => toJson [leg.1.code, leg.2.code]).toArray)])).toArray

def Fact.json (f : Fact) : Json := Json.mkObj [("mark", f.mark.code), ("id", f.id), ("at", toJson f.at_)]
def named (f : Option Fact) : Json := toJson ((f.map (·.id)).getD 0)
def said (i : Option Issue) : Json := (i.map Issue.code).getD ""

def observeCase (start : Fact) (end_ : Option Fact) (facts : List Fact) : Json :=
  vector (Json.mkObj [("start", start.json), ("end", match end_ with | some e => e.json | none => Json.null),
      ("facts", Json.arr (facts.map Fact.json).toArray)])
    (match observe start end_ facts with
      | none => Json.mkObj [("ok", false)]
      | some o => Json.mkObj [("ok", true),
          ("stops", Json.arr (o.stops.map fun s => Json.mkObj [("arrival", named s.arrival),
            ("departure", named s.departure), ("issue", said s.issue)]).toArray),
          ("legs", Json.arr (o.legs.map fun l => Json.mkObj [("departure", named l.departure),
            ("arrival", named l.arrival), ("issue", said l.issue)]).toArray),
          ("after", toJson (o.after.map (·.id)))])

def sequences : Nat → List (List Mark)
  | 0 => [[]]
  | n + 1 => [Mark.stop, .arrival, .departure].flatMap fun m => (sequences n).map (m :: ·)

def observeCases : Array Json := Id.run do
  let start : Fact := ⟨.start, 90, 0⟩
  let finish : Fact := ⟨.finish, 90, 60⟩
  let cancel : Fact := ⟨.cancel, 91, 60⟩
  let row (marks : List Mark) : List Fact := marks.zipIdx.map fun (mark, n) => ⟨mark, n + 1, 10 * ((n : Int) + 1)⟩
  let mut all : Array Json := #[]
  for n in [0, 1, 2, 3] do
    for marks in sequences n do
      all := all.push (observeCase start (some finish) (row marks))
      if n ≤ 2 then
        all := all.push (observeCase start none (row marks))
        all := all.push (observeCase start (some cancel) (row marks).reverse)
  for marks in sequences 4 do all := all.push (observeCase start (some finish) (row marks).reverse)
  -- Two facts of one instant: the identity gives the order.
  for (a, b) in [(1, 2), (2, 1)] do
    all := all.push (observeCase start none [⟨.stop, a, 10⟩, ⟨.departure, b, 10⟩])
    all := all.push (observeCase start none [⟨.departure, b, 10⟩, ⟨.stop, a, 10⟩])
  -- Around the start and the end.
  for minute in ([-1, 0, 1, 59, 60, 61, 90] : List Int) do
    for end_ in [none, some finish, some cancel] do
      all := all.push (observeCase start end_ [⟨.arrival, 1, 5⟩, ⟨.departure, 2, minute⟩])
  all := all.push (observeCase start (some finish) [⟨.departure, 3, 80⟩, ⟨.arrival, 2, 70⟩, ⟨.stop, 1, 60⟩])
  for at_ in ([-1, 0, 1] : List Int) do
    all := all.push (observeCase start (some { finish with at_ }) [])
    all := all.push (observeCase start (some { cancel with at_ }) [⟨.stop, 1, 0⟩])
  -- What is not a fact of the walk.
  for mark in [Mark.start, .stop, .arrival, .departure, .finish, .cancel, .unknown] do
    all := all.push (observeCase { start with mark } none [])
    all := all.push (observeCase start (some { finish with mark }) [])
    all := all.push (observeCase start none [⟨mark, 1, 10⟩])
  all := all.push (observeCase { start with id := 0 } none [])
  all := all.push (observeCase start (some { finish with id := 0 }) [])
  all := all.push (observeCase start none [⟨.stop, 0, 10⟩])
  all := all.push (observeCase start none [⟨.stop, 1, 10⟩, ⟨.departure, 1, 20⟩])
  return all

def vectors : List Vectors :=
  [⟨"emp4/stops-planned", ["B-BR-EMP-475"], plannedCases⟩,
   ⟨"emp4/stops-observed", ["B-BR-EMP-476", "B-BR-EMP-477"], observeCases⟩]

end Abastevo.Emp4Stops
