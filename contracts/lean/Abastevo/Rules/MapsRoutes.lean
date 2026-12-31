import Abastevo.Rules.MapsPhone

/-! What a driver may ask of the native engine (B-BR-MAP22-01) and what moves a trip that is under way (B-BR-MAP23-01).
The roads belong to the engine. The phone decides which points it receives, which route may start, which position may
move the car and when a lost road is given up. -/

namespace Abastevo.MapsRoutes

open Lean (Json toJson)
open Abastevo.MapsPhone (Fix)

/-! ### The points of a route -/

/-- `RoutePoint`, in millionths of a degree. `none` is a coordinate that is not a number. -/
structure Point where
  lat : Option Int
  lon : Option Int
  /-- The length of the name. -/
  name : Nat := 5
  deriving Repr, DecidableEq

def Point.place (p : Point) : Option Int × Option Int := (p.lat, p.lon)

def within (limit : Int) : Option Int → Bool
  | none => false
  | some value => decide (-limit ≤ value ∧ value ≤ limit)

def Point.real (p : Point) : Bool := within 90000000 p.lat && within 180000000 p.lon && decide (p.name ≤ 512)

/-- `distinct()`: every value once. -/
def once {α : Type} [DecidableEq α] : List α → List α
  | [] => []
  | a :: rest => if a ∈ once rest then once rest else a :: once rest

def low (c : Char) : Bool := decide ('a' ≤ c ∧ c ≤ 'z')
def letter (c : Char) : Bool := low c || decide ('A' ≤ c ∧ c ≤ 'Z')

/-- `[a-z]{2}(-[A-Za-z]{2,4})?`, the language of the instructions. -/
def tongue : List Char → Bool
  | a :: b :: rest => low a && low b && match rest with
    | [] => true
    | dash :: region => dash == '-' && decide (2 ≤ region.length ∧ region.length ≤ 4) && region.all letter
  | _ => false

/-- `NativeRouteRequest`. The roads to avoid are one number, a bit for each kind. -/
structure Request where
  points : List Point
  avoid : Nat := 0
  language : String := "pt"

/-- `NativeRouteRequest.validate`. -/
def Request.valid (r : Request) : Bool :=
  decide (2 ≤ r.points.length ∧ r.points.length ≤ 102) && r.points.all Point.real &&
    (once (r.points.map Point.place)).length == r.points.length && tongue r.language.toList

theorem once_short {α : Type} [DecidableEq α] (l : List α) : (once l).length ≤ l.length := by
  induction l with
  | nil => exact Nat.le_refl 0
  | cons a rest ih => simp only [once]; split <;> simp only [List.length_cons] <;> omega

theorem mem_once {α : Type} [DecidableEq α] {l : List α} {x : α} (h : x ∈ l) : x ∈ once l := by
  induction l with
  | nil => exact h
  | cons a rest ih =>
    simp only [once]
    rcases List.mem_cons.mp h with rfl | h
    · split
      · assumption
      · exact List.mem_cons_self
    · split
      · exact ih h
      · exact List.mem_cons_of_mem _ (ih h)

theorem nodup_of_once {α : Type} [DecidableEq α] {l : List α} (h : (once l).length = l.length) : l.Nodup := by
  induction l with
  | nil => exact List.nodup_nil
  | cons a rest ih =>
    have short := once_short rest
    simp only [once] at h
    split at h
    · simp only [List.length_cons] at h; omega
    · rename_i new
      simp only [List.length_cons] at h
      exact List.nodup_cons.mpr ⟨fun old => new (mem_once old), ih (by omega)⟩

/-- The engine only receives points that exist: from 2 to 102 of them, each with a latitude and a longitude of the
Earth, and no place twice. So a route never ends where it starts, and a missing origin gives no route. -/
@[rule "B-BR-MAP22-01"]
theorem a_route_joins_different_real_places (r : Request) (h : r.valid = true) :
    2 ≤ r.points.length ∧ r.points.length ≤ 102 ∧
      (∀ p ∈ r.points, ∃ lat lon, p.place = (some lat, some lon) ∧ -90000000 ≤ lat ∧ lat ≤ 90000000 ∧
        -180000000 ≤ lon ∧ lon ≤ 180000000) ∧
      ∀ origin rest, r.points = origin :: rest → rest ≠ [] ∧ ∀ p ∈ rest, p.place ≠ origin.place := by
  simp only [Request.valid, Bool.and_eq_true, decide_eq_true_eq, beq_iff_eq, List.all_eq_true] at h
  obtain ⟨⟨⟨many, real⟩, single⟩, _⟩ := h
  refine ⟨many.1, many.2, fun p hp => ?_, fun origin rest is => ?_⟩
  · have ok := real p hp
    obtain ⟨lat, lon, name⟩ := p
    cases lat <;> cases lon <;> simp [Point.real, within] at ok
    rename_i lat lon
    exact ⟨lat, lon, rfl, ok.1.1.1, ok.1.1.2, ok.1.2.1, ok.1.2.2⟩
  · have all : (r.points.map Point.place).Nodup := nodup_of_once (by simpa using single)
    rw [is] at all many
    refine ⟨fun none_ => ?_, fun p hp same => ?_⟩
    · subst none_; simp at many
    · exact (List.nodup_cons.mp all).1 (same ▸ List.mem_map_of_mem hp)

/-! ### The route that starts -/

/-- `GuidancePolicy.sameRoute`: the calculated route against the one that the driver starts. -/
def sameRoute (ready asked : Request) : Bool :=
  if ready.points.length ≠ asked.points.length then false
  else if ready.avoid ≠ asked.avoid then false
  else (ready.points.zip asked.points).all fun (a, b) => a.place == b.place

/-- Only the calculated route starts: the same places in the same order, with the same roads to avoid. One more stop,
another order or another restriction needs a new calculation; a new name or language does not. -/
@[rule "B-BR-MAP23-01"]
theorem only_the_calculated_route_starts (ready asked : Request) :
    sameRoute ready asked = true ↔
      ready.points.map Point.place = asked.points.map Point.place ∧ ready.avoid = asked.avoid := by
  have zipped : ∀ a b : List Point, a.length = b.length →
      ((a.zip b).all (fun (x, y) => x.place == y.place) = true ↔ a.map Point.place = b.map Point.place) := by
    intro a
    induction a with
    | nil => intro b h; cases b <;> simp_all
    | cons x rest ih =>
      intro b h
      cases b with
      | nil => simp at h
      | cons y more => simp [ih more (by simpa using h)]
  unfold sameRoute
  split
  · rename_i other
    exact ⟨fun h => by simp at h, fun h => absurd (by simpa using congrArg List.length h.1) other⟩
  · rename_i long
    split
    · rename_i other
      exact ⟨fun h => by simp at h, fun h => absurd h.2 other⟩
    · rename_i avoid
      rw [zipped _ _ (Decidable.not_not.mp long)]
      exact ⟨fun h => ⟨h, Decidable.not_not.mp avoid⟩, fun h => h.1⟩

/-! ### The position that moves the trip -/

def second : Int := 1000000000

/-- `NavigationFixPolicy.acceptsGuidance`. `moved` is the way from the last position, in decimetres. -/
def guides (f : Fix) (now : Int) (previous : Option Fix) (moved : Nat) : Bool :=
  f.accepted now && decide (f.speed ≤ 900) && match previous with
    | none => true
    | some p => decide (p.at_ < f.at_) && p.accepted p.at_ &&
      decide (moved * second ≤ 900 * (f.at_ - p.at_) + (p.accuracy + f.accuracy + 50) * second)

/-- The trip only moves with a position known within 50 metres, at most 15 seconds old and newer than the last one. It
is never farther from the last one than 90 metres for each second and 105 metres of doubt, so a jump of the signal does
not move the car, and one position never counts twice. -/
@[rule "B-BR-MAP23-01"]
theorem a_doubtful_position_never_moves_the_trip (f : Fix) (now : Int) (previous : Option Fix) (moved : Nat)
    (h : guides f now previous moved = true) :
    f.accuracy ≤ 500 ∧ now - f.at_ ≤ 15000000000 ∧ f.at_ ≤ now ∧ f.speed ≤ 900 ∧ previous ≠ some f ∧
      ∀ p, previous = some p → p.at_ < f.at_ ∧
        (moved : Int) * 1000000000 ≤ 900 * (f.at_ - p.at_) + 1050 * 1000000000 := by
  have limits : second = 1000000000 := rfl
  simp only [guides, Bool.and_eq_true, decide_eq_true_eq] at h
  obtain ⟨⟨good, speed⟩, last⟩ := h
  obtain ⟨_, precise, _, fresh, _⟩ := MapsPhone.a_recorded_position_is_precise_and_fresh f now good
  have past : f.at_ ≤ now := by
    have := (MapsPhone.a_recorded_position_is_precise_and_fresh f now good).2.2.1
    omega
  refine ⟨precise, fresh, past, speed, fun same => ?_, fun p is => ?_⟩
  · subst same
    simp at last
  · subst is
    simp only [Bool.and_eq_true, decide_eq_true_eq, limits] at last
    have before := (MapsPhone.a_recorded_position_is_precise_and_fresh p p.at_ last.1.2).2.1
    exact ⟨last.1.1, by omega⟩

/-! ### The road that is lost -/

/-- `GuidancePolicy.isRerouteExpired`, in nanoseconds of the clock of the phone. -/
def givenUp (since now : Int) : Bool := decide (since ≤ now) && decide (now - since > 60 * second)

/-- A new road is waited for during a whole minute. After it the trip says that it failed, and a later look never says
again that it is still waiting. -/
@[rule "B-BR-MAP23-01"]
theorem a_lost_road_is_given_up_after_a_minute (since now later : Int) (after : now ≤ later) :
    (now ≤ since + 60000000000 → givenUp since now = false) ∧
      (since + 60000000000 < now → givenUp since now = true) ∧
      (givenUp since now = true → givenUp since later = true) := by
  have limits : second = 1000000000 := rfl
  simp only [givenUp, limits, Bool.and_eq_true, decide_eq_true_eq, Bool.and_eq_false_iff, decide_eq_false_iff_not]
  refine ⟨fun h => ?_, fun h => ?_, fun h => ?_⟩ <;> omega

/-! ### Cases for the code -/

def opt (value : Option Int) : Json := match value with
  | some v => toJson v
  | none => Json.null

def pointsJson (points : List Point) : Json :=
  Json.arr (points.toArray.map fun p => Json.mkObj [("lat", opt p.lat), ("lon", opt p.lon), ("name", toJson p.name)])

def at_ (lat lon : Int) : Point := { lat := some lat, lon := some lon }

def requestCases : Array Json :=
  let one (r : Request) := vector
    (Json.mkObj [("points", pointsJson r.points), ("avoid", toJson r.avoid), ("language", r.language)]) (r.valid)
  let row (n : Nat) := (List.range n).map fun i => at_ (Int.ofNat i * 1000) 0
  let a := at_ (-25430000) (-49270000)
  let b := at_ (-25420000) (-49260000)
  let c := at_ (-25425000) (-49265000)
  let counts := [0, 1, 2, 3, 101, 102, 103].map fun n => one { points := row n }
  let places := [[a, a], [a, b, a], [a, b, c, b], [a, { a with name := 9 }], [a, b, c], [b, a],
    [a, at_ (-25430000) (-49270001)], [a, at_ (-25430001) (-49270000)], [at_ 1 2, at_ 2 1]].map fun points =>
      one { points }
  let ends := ([90000000, 90000001, -90000000, -90000001].map fun lat => at_ lat 0) ++
    ([180000000, 180000001, -180000000, -180000001, 90000001].map fun lon => at_ 0 lon) ++
    [{ lat := none, lon := some 0 }, { lat := some 0, lon := none }, { lat := none, lon := none }] ++
    ([0, 511, 512, 513].map fun name => { a with name })
  let tongues := ["pt", "pt-BR", "zh-Hans", "en-USA", "en-U", "en-Hansa", "", "p", "por", "PT", "pT", "pt-", "pt-B1",
    "pt_BR", "pt-BR-x", " pt", "pt ", "p1", "pt-br", "é1", "pé", "pt-Bé"].map fun language =>
      one { points := [a, b], language }
  (counts ++ places ++ ends.map (fun e => one { points := [b, e] }) ++ tongues ++
    (List.range 16).map fun avoid => one { points := [a, b], avoid }).toArray

def sameCases : Array Json :=
  let one (ready asked : Request) := vector
    (Json.mkObj [("ready", pointsJson ready.points), ("asked", pointsJson asked.points),
      ("readyAvoid", toJson ready.avoid), ("askedAvoid", toJson asked.avoid)]) (sameRoute ready asked)
  let a := at_ (-25430000) (-49270000)
  let b := at_ (-25420000) (-49260000)
  let c := at_ (-25425000) (-49265000)
  let ways := [[a, b], [b, a], [a, c, b], [a, b, c], [a, { b with name := 9 }], [a, at_ (-25420000) (-49260001)],
    [a, at_ (-25420001) (-49260000)], [a]]
  (ways.flatMap (fun x => ways.map fun y => one { points := x } { points := y }) ++
    [0, 1, 2, 3, 8, 15].flatMap fun x => [0, 1, 2, 3, 8, 15].map fun y =>
      one { points := [a, b], avoid := x } { points := [a, b], avoid := y }).toArray

def fixJson (f : Fix) : Json :=
  Json.mkObj [("accuracy", toJson f.accuracy), ("at", toJson f.at_), ("speed", toJson f.speed)]

/-- The exact limit of the way is left out: the phone measures it on the round Earth, with a rounding of its own. -/
def guideCases : Array Json :=
  let one (f : Fix) (age : Int) (previous : Option Fix) (moved : Nat) := vector
    (Json.mkObj [("fix", fixJson f), ("now", toJson (f.at_ + age)), ("moved", toJson moved),
      ("previous", match previous with | some p => fixJson p | none => Json.null)])
    (guides f (f.at_ + age) previous moved)
  let base : Fix := {}
  let older (nanos : Int) : Option Fix := some { base with at_ := base.at_ - nanos }
  let speeds := [0, 899, 900, 901, 5000].flatMap fun speed =>
    [one { base with speed } 0 none 0, one { base with speed } 0 (older second) 0]
  let ages := [-1, 0, 15000000000, 15000000001].flatMap fun age => [one base age none 0, one base age (older second) 0]
  let order := [-second, -1, 0, 1, second].map fun nanos => one base 0 (older nanos) 0
  let ways := [1, second, 2 * second, 10 * second].flatMap fun nanos =>
    let limit := (900 * nanos / second + 150).toNat
    [limit - 5, limit + 5, 2 * limit].map fun moved => one base 0 (older nanos) moved
  let doubts := [1, 499, 500, 501].flatMap fun (accuracy : Int) => [1, 500, 501].flatMap fun (last : Int) =>
    let limit := (900 + last + accuracy + 50).toNat
    [limit - 5, limit + 5].map fun moved =>
      one { base with accuracy } 0 (some { base with at_ := base.at_ - second, accuracy := last }) moved
  (speeds ++ ages ++ order ++ ways ++ doubts ++ [one base 0 none 1000000]).toArray

def waitCases : Array Json :=
  let starts : List Int := [0, 1, 1000000000000]
  let waits : List Int := [-60000000001, -1, 0, 1, 59999999999, 60000000000, 60000000001, 3600000000000]
  (starts.flatMap fun since => waits.map fun wait =>
    let now := since + wait
    vector (Json.mkObj [("since", toJson since), ("now", toJson now)]) (givenUp since now)).toArray

def vectors : List Vectors :=
  [ ⟨"maps/route-request", ["B-BR-MAP22-01"], requestCases⟩,
    ⟨"maps/route-start", ["B-BR-MAP23-01"], sameCases⟩,
    ⟨"maps/guidance-fix", ["B-BR-MAP23-01"], guideCases⟩,
    ⟨"maps/lost-road", ["B-BR-MAP23-01"], waitCases⟩ ]

end Abastevo.MapsRoutes
