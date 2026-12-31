import Abastevo.Kernel.Contract

/-! Weather alerts of INMET (`docs/product/road-costs.md`, B-BR-ROAD-09): which answer of the source is used, for how
long the last good one is shown and when the log hears about trouble. Times are seconds. -/

namespace Abastevo.VehiclesWeather

open Lean

/-! ### One published document -/

inductive Alert | good | closed | unreadable
  deriving DecidableEq, Repr

structure Reading where
  alerts : Nat
  leftOut : Nat
  deriving DecidableEq, Repr

def count (list : List Alert) (kind : Alert) : Nat := list.countP (· == kind)

/-- `inmet.Parse`, for alerts with different numbers: nothing is an answer that is refused. -/
def parse (list : List Alert) : Option Reading :=
  if count list .good < count list .unreadable then none else some ⟨count list .good, count list .unreadable⟩

/-- The answer is refused exactly when more alerts are unreadable than readable. -/
@[rule "B-BR-ROAD-09"]
theorem more_unreadable_than_readable_refuses_the_answer (list : List Alert) :
    parse list = none ↔ count list .good < count list .unreadable := by
  unfold parse; split <;> simp_all

/-- A closed alert is normal: with or without it the answer is the same, so it never makes the source look broken. -/
@[rule "B-BR-ROAD-09"]
theorem a_closed_alert_changes_nothing (a b : List Alert) : parse (a ++ .closed :: b) = parse (a ++ b) := by
  have same (k : Alert) (h : k ≠ .closed) : count (a ++ .closed :: b) k = count (a ++ b) k := by
    cases k <;> simp_all [count, List.countP_append]
  unfold parse; rw [same .good (by decide), same .unreadable (by decide)]

/-! ### The copy that is shown -/

def fresh : Nat := 900
def retry : Nat := 60
def longest : Nat := 10800
def reminder : Nat := 3600

inductive Source | works | leavesOut | down
  deriving DecidableEq, Repr

structure Cache where
  fetched : Option Nat := none
  tried : Option Nat := none
  told : Option Nat := none
  asked : Nat := 0
  spoken : Nat := 0
  deriving DecidableEq, Repr

def older (now limit : Nat) : Option Nat → Bool
  | none => true
  | some t => decide (limit ≤ now - t)

/-- `Weather.refresh` and `tell`, for one request at a time. -/
def Cache.refresh (c : Cache) (now : Nat) (s : Source) : Cache :=
  if !older now fresh c.fetched || !older now retry c.tried then c
  else
    let speaks := decide (s ≠ .works) && older now reminder c.told
    { fetched := if s = .down then c.fetched else some now
      tried := some now
      told := if s = .works then none else if speaks then some now else c.told
      asked := c.asked + 1
      spoken := c.spoken + if speaks then 1 else 0 }

inductive Shown | unavailable | current | stale
  deriving DecidableEq, Repr

/-- `Weather.ForMunicipality`, after the refresh. -/
def Cache.shown (c : Cache) (now : Nat) : Shown :=
  match c.fetched with
  | none => .unavailable
  | some t => if longest < now - t then .unavailable else if fresh + retry < now - t then .stale else .current

/-- A source that is down never takes away the last good answer: it is shown until it is three hours old, and a copy
that is late says so. -/
@[rule "B-BR-ROAD-09"]
theorem the_last_good_answer_stays_for_three_hours (c : Cache) (now t : Nat) (h : c.fetched = some t) :
    (c.refresh now .down).fetched = some t ∧
    ((c.refresh now .down).shown now = .unavailable ↔ 10800 < now - t) ∧
    ((c.refresh now .down).shown now = .current → now - t ≤ 960) := by
  have same : (c.refresh now .down).fetched = some t := by unfold Cache.refresh; split <;> simp [h]
  refine ⟨same, ?_, ?_⟩ <;> unfold Cache.shown <;> rw [same] <;> simp only [longest, fresh, retry]
  · by_cases a : 10800 < now - t
    · simp [a]
    · by_cases b : 960 < now - t <;> simp [a, b]
  · by_cases a : 10800 < now - t
    · simp [a]
    · by_cases b : 960 < now - t
      · simp [a, b]
      · omega

/-- While the trouble lasts it is told once and then not again before an hour. -/
@[rule "B-BR-ROAD-09"]
theorem a_lasting_trouble_is_told_once_an_hour (c : Cache) (now t : Nat) (s : Source) (h : c.told = some t)
    (k : now - t < 3600) : (c.refresh now s).spoken = c.spoken ∧ (s ≠ .works → (c.refresh now s).told = some t) := by
  have : older now reminder c.told = false := by rw [h]; simp only [older, reminder]; exact decide_eq_false (by omega)
  unfold Cache.refresh; split
  · exact ⟨rfl, fun _ => h⟩
  · simp only [this, Bool.and_false]; exact ⟨rfl, fun w => by simp [w, h]⟩

/-- A clean answer ends the trouble, so that the next one is told at once. -/
@[rule "B-BR-ROAD-09"]
theorem the_next_trouble_is_told_at_once (c : Cache) (now later : Nat) (s : Source) (w : s ≠ .works)
    (asked : (older now fresh c.fetched && older now retry c.tried) = true)
    (again : fresh ≤ later - now) : ((c.refresh now .works).refresh later s).spoken = c.spoken + 1 := by
  simp only [Bool.and_eq_true] at asked
  have clean : c.refresh now .works = ⟨some now, some now, none, c.asked + 1, c.spoken⟩ := by
    simp [Cache.refresh, asked.1, asked.2]
  have a : older later fresh (some now) = true := decide_eq_true again
  have b : older later retry (some now) = true := decide_eq_true (by unfold fresh at again; unfold retry; omega)
  rw [clean]; simp [Cache.refresh, a, b, w]; simp [older]

/-! ### Cases for the code -/

def Alert.code : Alert → String
  | good => "GOOD" | closed => "CLOSED" | unreadable => "UNREADABLE"
def Source.code : Source → String
  | works => "WORKS" | leavesOut => "LEAVES_OUT" | down => "DOWN"
def Shown.code : Shown → String
  | unavailable => "UNAVAILABLE" | current => "CURRENT" | stale => "STALE"

def parseCases : Array Json :=
  let one (list : List Alert) := vector (Json.arr (list.map fun a => (a.code : Json)).toArray)
    (match parse list with
      | none => Json.null
      | some r => Json.mkObj [("alerts", r.alerts), ("left_out", r.leftOut)])
  let g := Alert.good; let c := Alert.closed; let u := Alert.unreadable
  ([[], [g], [c], [u], [g, u], [u, u, g], [g, u, u, g], [c, c, c], [c, u], [c, u, g], [u, u, c, g, c, g, u],
    [g, g, u, c], [c, u, u, g, c, g], [u, u, u, g, g]].map one).toArray

/-- Each step waits some seconds and asks once; the answers are what is shown, the calls and the lines of the log. -/
def play : Cache → Nat → List (Nat × Source) → List (Shown × Nat × Nat)
  | _, _, [] => []
  | c, now, (wait, s) :: rest =>
    let next := c.refresh (now + wait) s
    (next.shown (now + wait), next.asked, next.spoken) :: play next (now + wait) rest

def playCases : Array Json :=
  let one (steps : List (Nat × Source)) := vector
    (Json.arr (steps.map fun s => Json.mkObj [("wait", s.1), ("source", s.2.code)]).toArray)
    (Json.arr ((play {} 100000 steps).map fun a => Json.mkObj
      [("shown", a.1.code), ("asked", a.2.1), ("spoken", a.2.2)]).toArray)
  let w := Source.works; let d := Source.down; let l := Source.leavesOut
  ([ [(0, w)], [(0, d)], [(0, l)], [(0, w), (899, w), (1, w)], [(0, d), (59, w), (1, w)],
     [(0, w), (900, d), (59, w), (1, d), (1, d)], [(0, w), (960, d), (1, d)], [(0, w), (10800, d), (1, d)],
     [(0, w), (900, d), (3599, d), (1, d), (3600, d)], [(0, w), (900, d), (3600, d), (60, d), (3540, d)],
     [(0, w), (900, d), (60, w), (900, d)], [(0, l), (900, l), (2700, l), (900, w), (900, l)],
     [(0, d), (60, d), (3540, d), (60, w), (900, w)], [(0, w), (20000, d), (60, w)] ].map one).toArray

def vectors : List Vectors :=
  [ ⟨"vehicles/weather-parse", ["B-BR-ROAD-09"], parseCases⟩,
    ⟨"vehicles/weather-copy", ["B-BR-ROAD-09"], playCases⟩ ]

end Abastevo.VehiclesWeather
