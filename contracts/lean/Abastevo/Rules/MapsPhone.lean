import Abastevo.Kernel.Contract

/-! Decisions of the map on the phone: the fix that may become a point of a track (B-BR-MAP25-05), the entrance that a
route may use (B-BR-MAP-ROUTE-01) and the pins of a chosen city (B-BR-MAP-STATIC-01). -/

namespace Abastevo.MapsPhone

open Lean (Json toJson)

/-! ### A position that may be used -/

/-- `NavigationFix`. The precision is decimetres, the speed decimetres in a second, the clocks nanoseconds since the
phone started and the point whole degrees. -/
structure Fix where
  lat : Int := -23
  lon : Int := -46
  accuracy : Int := 50
  wall : Int := 1
  at_ : Int := 1000000000000
  speed : Int := 0
  bearing : Int := 0

def worstAccuracy : Int := 500
def oldest : Int := 15000000000

/-- `NavigationFixPolicy.accepts`, also the gate of `TrackRecordingPolicy`. -/
def Fix.accepted (f : Fix) (now : Int) : Bool :=
  decide (-90 ≤ f.lat ∧ f.lat ≤ 90 ∧ -180 ≤ f.lon ∧ f.lon ≤ 180) && decide (0 < f.accuracy ∧
      f.accuracy ≤ worstAccuracy) &&
    decide (0 < f.wall ∧ 0 < f.at_ ∧ f.at_ ≤ now ∧ now - f.at_ ≤ oldest) && decide (0 ≤ f.speed) &&
    decide (0 ≤ f.bearing ∧ f.bearing ≤ 360)

/-- A position is used only when the phone knows it within 50 metres and it is at most 15 seconds old, never one from
the future. A worse or an older one is refused too, so waiting never makes a refused position good. -/
@[rule "B-BR-MAP25-05"]
theorem a_recorded_position_is_precise_and_fresh (f : Fix) (now : Int) (h : f.accepted now = true) :
    0 < f.accuracy ∧ f.accuracy ≤ 500 ∧ 0 ≤ now - f.at_ ∧ now - f.at_ ≤ 15000000000 ∧
      -90 ≤ f.lat ∧ f.lat ≤ 90 ∧ -180 ≤ f.lon ∧ f.lon ≤ 180 ∧
      ∀ sooner, f.at_ ≤ sooner → sooner ≤ now → f.accepted sooner = true := by
  have limits : worstAccuracy = 500 ∧ oldest = 15000000000 := ⟨rfl, rfl⟩
  simp only [Fix.accepted, Bool.and_eq_true, decide_eq_true_eq] at h ⊢
  rw [limits.1, limits.2] at h ⊢
  refine ⟨by omega, by omega, by omega, by omega, by omega, by omega, by omega, by omega, fun sooner _ _ => ?_⟩
  refine ⟨⟨⟨⟨?_, ?_⟩, ?_⟩, ?_⟩, ?_⟩ <;> omega

/-! ### The entrance of a station -/

/-- What the server answers about one place, with coordinates in thousandths of a degree from the pin of the station. A
station can be drawn at its entrance; then its own point is the entrance. -/
structure Around where
  station : Nat := 1
  fuel : Bool := true
  reviewed : Bool := true
  drawnAtEntrance : Bool := false
  point : Int × Int := (0, 0)
  entrance : Option (Int × Int) := none

/-- The entrance that this answer gives to `station`. -/
def Around.entranceOf (a : Around) (station : Nat) : Option (Int × Int) :=
  if a.station = station ∧ a.fuel = true ∧ a.reviewed = true then
    match a.entrance with
    | some e => some e
    | none => if a.drawnAtEntrance then some a.point else none
  else none

def near (e : Int × Int) : Bool := decide (-5 ≤ e.1 ∧ e.1 ≤ 5 ∧ -5 ≤ e.2 ∧ e.2 ≤ 5)

/-- `RoutePoint.reviewedEntrance`. `none` keeps the pin of the station, marked as approximate. -/
def reviewedEntrance (station : Nat) (answers : List Around) : Option (Int × Int) :=
  match (answers.filterMap (·.entranceOf station)) with
  | [] => none
  | e :: rest => if rest.all (· == e) && near e then some e else none

/-- The driver is sent to an entrance only when it is a reviewed one of this very station, inside its small area, and no
other reviewed entrance of the station says something else. -/
@[rule "B-BR-MAP-ROUTE-01" "B-BR-MAP-01"]
theorem only_an_agreed_entrance_is_used (station : Nat) (answers : List Around) (e : Int × Int)
    (h : reviewedEntrance station answers = some e) :
    (∃ a ∈ answers, a.station = station ∧ a.reviewed = true ∧ a.entranceOf station = some e) ∧
      (∀ a ∈ answers, ∀ other, a.entranceOf station = some other → other = e) ∧
      -5 ≤ e.1 ∧ e.1 ≤ 5 ∧ -5 ≤ e.2 ∧ e.2 ≤ 5 := by
  unfold reviewedEntrance at h
  split at h
  · cases h
  · rename_i first rest found
    split at h
    · rename_i agreed
      simp only [Option.some.injEq] at h; subst h
      simp only [Bool.and_eq_true, List.all_eq_true, beq_iff_eq, near, decide_eq_true_eq] at agreed
      have member : first ∈ answers.filterMap (·.entranceOf station) := by rw [found]; exact List.mem_cons_self
      obtain ⟨a, ha, gives⟩ := List.mem_filterMap.mp member
      refine ⟨⟨a, ha, ?_, ?_, gives⟩, ?_, agreed.2⟩
      · unfold Around.entranceOf at gives; split at gives
        · rename_i right; exact right.1
        · cases gives
      · unfold Around.entranceOf at gives; split at gives
        · rename_i right; exact right.2.2
        · cases gives
      · intro b hb other says
        have : other ∈ first :: rest := by rw [← found]; exact List.mem_filterMap.mpr ⟨b, hb, says⟩
        rcases List.mem_cons.mp this with same | later
        · exact same
        · exact agreed.1 other later
    · cases h

/-- Two reviewed entrances that differ give none, in whatever order they come: the phone never picks one by itself. -/
@[rule "B-BR-MAP-ROUTE-01"]
theorem two_entrances_give_none (station : Nat) (answers : List Around) (a b : Around) (x y : Int × Int)
    (ha : a ∈ answers) (hb : b ∈ answers) (hx : a.entranceOf station = some x) (hy : b.entranceOf station = some y)
    (differ : x ≠ y) : reviewedEntrance station answers = none := by
  cases h : reviewedEntrance station answers with
  | none => rfl
  | some e =>
    have all := (only_an_agreed_entrance_is_used station answers e h).2.1
    exact absurd ((all a ha x hx).trans (all b hb y hy).symm) differ

/-! ### The pins of a chosen city -/

/-- A station of the file of a state. `rank` is the tier of its point: zero is not a pin. -/
structure Pin where
  id : Nat
  state : Nat := 41
  city : Nat := 1
  rank : Nat := 4
  point : Bool := true
  deriving DecidableEq

def ordered (a b : Pin) : Bool := decide (b.rank ≤ a.rank)

/-- `StationPinQuery.select` without a centre: the city that was chosen in the list. -/
def pinsOf (state city limit : Nat) (stations : List Pin) : List Pin :=
  ((stations.filter fun s => s.state == state && decide (0 < s.rank) && s.point && s.city == city).mergeSort
      ordered).take limit

/-- A city shows only its own stations that have a real point, at most as many as were asked for, and none with a better
point is left out for one with a worse point. -/
@[rule "B-BR-MAP-STATIC-01"]
theorem a_city_shows_its_best_points (state city limit : Nat) (stations : List Pin) :
    (pinsOf state city limit stations).length ≤ limit ∧
      (∀ s ∈ pinsOf state city limit stations, s ∈ stations ∧ s.state = state ∧ s.city = city ∧ 0 < s.rank ∧
          s.point = true) ∧
      ∀ s ∈ stations, s.state = state → s.city = city → 0 < s.rank → s.point = true →
        s ∈ pinsOf state city limit stations ∨ ∀ shown ∈ pinsOf state city limit stations, s.rank ≤ shown.rank := by
  let own := stations.filter fun s => s.state == state && decide (0 < s.rank) && s.point && s.city == city
  have trans : ∀ a b c : Pin, ordered a b = true → ordered b c = true → ordered a c = true := by
    intro a b c; simp only [ordered, decide_eq_true_eq]; omega
  have total : ∀ a b : Pin, (ordered a b || ordered b a) = true := by
    intro a b; simp only [ordered, Bool.or_eq_true, decide_eq_true_eq]; omega
  have sorted := List.pairwise_mergeSort trans total own
  have split_ := List.take_append_drop limit (own.mergeSort ordered)
  refine ⟨List.length_take_le _ _, ?_, ?_⟩
  · intro s hs
    have mem : s ∈ own := (List.mem_mergeSort).mp (List.mem_of_mem_take hs)
    have parts := List.mem_filter.mp mem
    simp only [Bool.and_eq_true, beq_iff_eq, decide_eq_true_eq] at parts
    exact ⟨parts.1, parts.2.1.1.1, parts.2.2, parts.2.1.1.2, parts.2.1.2⟩
  · intro s hs state_ city_ rank point
    have mem : s ∈ own.mergeSort ordered := (List.mem_mergeSort).mpr
      (List.mem_filter.mpr ⟨hs, by simp [state_, city_, rank, point]⟩)
    rw [← split_] at mem sorted
    rcases List.mem_append.mp mem with shown | left
    · exact .inl shown
    · refine .inr fun shown hshown => ?_
      have := (List.pairwise_append.mp sorted).2.2 shown hshown s left
      simpa [ordered] using this

/-! ### Cases for the code -/

def fixCases : Array Json :=
  let base : Fix := {}
  let one (f : Fix) (now : Int) :=
    vector (Json.mkObj [("lat", toJson f.lat), ("lon", toJson f.lon), ("accuracy", toJson f.accuracy),
      ("wall", toJson f.wall), ("at", toJson f.at_), ("speed", toJson f.speed), ("bearing", toJson f.bearing),
      ("now", toJson now)]) (f.accepted now)
  let start := base.at_
  let ages := [-15000000000, -1, 0, 1, 14999999999, 15000000000, 15000000001,
      60000000000].map fun age => one base (start + age)
  let precise := [-1, 0, 1, 499, 500, 501, 10000].map fun accuracy => one { base with accuracy } start
  let points := [-91, -90, 0, 90, 91].flatMap fun lat => [-181, -180, 0, 180, 181].map fun lon =>
    one { base with lat, lon } start
  let others := [one { base with wall := 0 } start, one { base with wall := -1 } start, one { base with at_ := 0 } 0,
    one { base with at_ := -5 } 0, one { base with at_ := 1 } 1, one { base with speed := -1 } start,
    one { base with speed := 5000 } start, one { base with bearing := -1 } start, one { base with bearing :=
        360 } start,
    one { base with bearing := 361 } start]
  (ages ++ precise ++ points ++ others).toArray

def pairJson (e : Int × Int) : Json := toJson [e.1, e.2]

def entranceCases : Array Json :=
  let one (answers : List Around) :=
    vector (Json.mkObj [("answers", Json.arr (answers.toArray.map fun a => Json.mkObj [("station", toJson a.station),
      ("fuel", toJson a.fuel), ("reviewed", toJson a.reviewed), ("drawnAtEntrance", toJson a.drawnAtEntrance),
      ("point", pairJson a.point), ("entrance", (a.entrance.map pairJson).getD Json.null)]))])
      (((reviewedEntrance 1 answers).map pairJson).getD Json.null)
  let base : Around := {}
  let edges := [-6, -5, 0, 5, 6].flatMap fun x => [-6, -5, 0, 5, 6].map fun y => [{ base with entrance := some (x, y) }]
  let kinds := [1, 2].flatMap fun station => [true, false].flatMap fun fuel => [true, false].flatMap fun reviewed =>
    [true, false].map fun drawnAtEntrance => [{ base with station, fuel, reviewed, drawnAtEntrance, point := (1, 2) }]
  let here : Around := { base with entrance := some (1, 2) }
  let drawn : Around := { base with drawnAtEntrance := true, point := (1, 2) }
  let other : Around := { base with station := 2, entrance := some (3, 3) }
  let far : Around := { base with entrance := some (9, 9) }
  let lists := [[], [base], [here, here], [here, drawn], [drawn, here], [here, { base with entrance := some (1, 3) }],
    [here, far], [far, here], [here, other], [other, here], [{ base with reviewed := false }, here], [base, here, base],
    [{ here with drawnAtEntrance := true, point := (4, 4) }], [here, { drawn with fuel := false, point := (3, 3) }]]
  (edges ++ kinds ++ lists).toArray.map one

def pinCases : Array Json :=
  let one (limit : Nat) (stations : List Pin) :=
    vector (Json.mkObj [("limit", toJson limit), ("stations", Json.arr (stations.toArray.map fun s =>
      Json.mkObj [("id", toJson s.id), ("state", toJson s.state), ("city", toJson s.city), ("rank", toJson s.rank),
        ("point", toJson s.point)]))]) (toJson ((pinsOf 41 1 limit stations).map Pin.id))
  let ranks := [0, 1, 2, 3, 4].flatMap fun rank => [true, false].map fun point => one 100 [{ id := 1, rank, point }]
  let places := [41, 42].flatMap fun state => [1, 2].map fun city => one 100 [{ id := 1, state, city }]
  let mixed : List Pin := [⟨1, 41, 1, 2, true⟩, ⟨2, 41, 1, 4, true⟩, ⟨3, 41, 2, 4, true⟩, ⟨4, 41, 1, 0, true⟩, ⟨5,
      41, 1, 4, true⟩,
    ⟨6, 41, 1, 1, true⟩, ⟨7, 41, 1, 3, false⟩, ⟨8, 41, 1, 3, true⟩, ⟨9, 42, 1, 4, true⟩, ⟨10, 41, 1, 2, true⟩]
  let limits := [1, 2, 3, 4, 5, 6, 7, 100].flatMap fun limit => [one limit mixed, one limit mixed.reverse]
  (one 100 [] :: ranks ++ places ++ limits).toArray

def vectors : List Vectors :=
  [ ⟨"maps/navigation-fix", ["B-BR-MAP25-05"], fixCases⟩,
    ⟨"maps/reviewed-entrance", ["B-BR-MAP-ROUTE-01", "B-BR-MAP-01"], entranceCases⟩,
    ⟨"maps/city-pins", ["B-BR-MAP-STATIC-01"], pinCases⟩ ]

end Abastevo.MapsPhone
