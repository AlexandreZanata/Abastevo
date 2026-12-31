import Abastevo.Kernel.Contract

/-! The files of the weekly survey on the phone (`docs/product/official-prices.md`, B-BR-APP-SURVEY-03 to 05 and
B-BR-WEEK-STATIONS-01): when a file is refused, which week each screen shows and what the driver is told. And the
analysis of one station (`docs/backend/anp-ingestion.md`, B-BR-HIST-21). -/

namespace Abastevo.PricesApp

open Lean (Json toJson)

/-! ### A file that is not what it seems to be -/

/-- The rows of one file: the ones that are certain, and the ones left out by their reason. -/
structure Rows where
  kept : Nat
  newFuel : Nat := 0
  outside : Nat := 0
  dateOrder : Nat := 0
  unit : Nat := 0
  ambiguous : Nat := 0
  price : Nat := 0
  priceOrder : Nat := 0
  deriving DecidableEq, Repr

/-- The rows that count against the file; `same` says that every known fuel keeps its usual size. -/
def leftOut (r : Rows) (same : Bool) : Nat :=
  (if same then 0 else r.newFuel) + r.outside + r.dateOrder + r.unit + r.ambiguous + r.price + r.priceOrder

def over (part percent total : Nat) : Bool := decide (total * percent < part * 100)

/-- `SurveyFileReviewRule.refusal`. -/
def refusal (r : Rows) (same : Bool) : Option String :=
  let total := r.kept + leftOut r same
  if over r.outside 50 total then some "other-week"
  else if over r.dateOrder 1 total then some "date-order"
  else if over r.unit 1 total then some "unit-mismatch"
  else if over r.ambiguous 1 total then some "ambiguous-product"
  else if over r.price 1 total then some "price-range"
  else if over r.priceOrder 1 total then some "price-order"
  else if over (leftOut r same) 1 total then some "quarantine-share"
  else if r.kept = 0 then some "empty"
  else none

/-- A file is stored exactly when it has a certain row and at most 1% of its rows are doubtful, whatever the reasons. -/
@[rule "B-BR-APP-SURVEY-03"]
theorem a_file_is_stored_only_with_few_doubtful_rows (r : Rows) (same : Bool) :
    refusal r same = none ↔ 0 < r.kept ∧ leftOut r same * 100 ≤ r.kept + leftOut r same := by
  have parts : r.outside ≤ leftOut r same ∧ r.dateOrder ≤ leftOut r same ∧ r.unit ≤ leftOut r same ∧
      r.ambiguous ≤ leftOut r same ∧ r.price ≤ leftOut r same ∧ r.priceOrder ≤ leftOut r same := by
    simp only [leftOut]; omega
  obtain ⟨a, b, c, d, e, f⟩ := parts
  simp only [refusal, over, decide_eq_true_eq]
  generalize leftOut r same = n at *
  repeat' split
  all_goals simp only [reduceCtorEq, false_iff, true_iff]
  all_goals omega

/-- More than 1% of the rows outside the week, or without a day, are enough to refuse the file. -/
@[rule "B-BR-WEEK-STATIONS-01"]
theorem rows_outside_the_week_refuse_the_file (r : Rows) (same : Bool)
    (h : r.kept + leftOut r same < r.outside * 100) : refusal r same ≠ none := by
  intro n
  have := (a_file_is_stored_only_with_few_doubtful_rows r same).1 n
  have : r.outside ≤ leftOut r same := by simp only [leftOut]; omega
  omega

/-- One fuel: whether the app knows it, its rows in the last stored week and its rows in the file. -/
structure Size where
  known : Bool
  stored : Nat
  file : Nat
  deriving DecidableEq, Repr

/-- `SurveyFileReviewRule.fuelsKeepTheirSize`. -/
def sameSize (l : List Size) : Bool :=
  let usual := l.filter fun s => decide (100 ≤ s.stored)
  if usual = [] then l.all fun s => !s.known || decide (0 < s.file)
  else usual.all fun s => decide (s.stored * 80 ≤ s.file * 100)

/-- When a fuel shrinks, the rows of a new name count against the file: the new name may be its own. -/
@[rule "B-BR-APP-SURVEY-03"]
theorem a_new_name_never_hides_a_fuel_that_shrank (l : List Size) (r : Rows) (s : Size) (m : s ∈ l)
    (u : 100 ≤ s.stored) (h : s.file * 100 < s.stored * 80) (n : r.kept + leftOut r false < r.newFuel * 100) :
    refusal r (sameSize l) ≠ none := by
  have f : sameSize l = false := by
    have i : s ∈ l.filter fun s => decide (100 ≤ s.stored) := List.mem_filter.2 ⟨m, by simp [u]⟩
    simp only [sameSize]
    rw [ite_eq_right (List.ne_nil_of_mem i)]
    exact List.all_eq_false.2 ⟨s, i, by simp only [decide_eq_true_eq]; omega⟩
  rw [f]; intro g
  have := (a_file_is_stored_only_with_few_doubtful_rows r false).1 g
  have : r.newFuel ≤ leftOut r false := by simp only [leftOut, Bool.false_eq_true, ite_false]; omega
  omega

/-- Without a usual week, every known fuel must be in the file. -/
@[rule "B-BR-APP-SURVEY-03"]
theorem the_first_file_needs_every_known_fuel (l : List Size) (f : ∀ s ∈ l, s.stored < 100) :
    sameSize l = true ↔ ∀ s ∈ l, s.known = true → 0 < s.file := by
  have e : (l.filter fun s => decide (100 ≤ s.stored)) = [] :=
    List.filter_eq_nil_iff.2 fun s m => by simpa using f s m
  simp only [sameSize, e, ite_true, List.all_eq_true, Bool.or_eq_true, Bool.not_eq_true', decide_eq_true_eq]
  exact ⟨fun h s m k => (h s m).elim (fun x => by simp [k] at x) id,
    fun h s m => by
      cases k : s.known
      · exact .inl rfl
      · exact .inr (h s m k)⟩

/-! ### The week of each screen -/

/-- One stored week. A greater number is a later week. -/
structure Survey where
  week : Nat
  averages : Bool
  stations : Bool
  deriving DecidableEq, Repr

/-- The latest week of a list. -/
def latest (l : List Nat) : Option Nat := l.max?

def withAverages (l : List Survey) : List Nat := (l.filter (·.averages)).map (·.week)
def withStations (l : List Survey) : List Nat := (l.filter (·.stations)).map (·.week)

/-- `ActiveSurveyWeekRule.resolveDisplayWeek`: the week of the averages. -/
def averagesWeek (active : Option Nat) (l : List Survey) : Option Nat :=
  match active with
  | some a => if a ∈ withAverages l then some a else latest (withAverages l)
  | none => latest (withAverages l)

/-- `ActiveSurveyWeekRule.resolveStationWeek`. -/
def stationWeek (active : Option Nat) (l : List Survey) : Option Nat :=
  match l.find? fun s => decide (some s.week = active) with
  | some c => if c.stations || decide (latest (l.map (·.week)) ≠ some c.week) then some c.week
    else (latest (withStations l)).orElse fun _ => averagesWeek active l
  | none => (latest (withStations l)).orElse fun _ => averagesWeek active l

/-- `ActiveSurveyWeekRule.resolveMapWeek`. -/
def mapWeek (active : Option Nat) (l : List Survey) : Option Nat :=
  match active with
  | some a => if a ∈ l.map (·.week) then some a else (averagesWeek active l).orElse fun _ => some a
  | none => averagesWeek active l

theorem latest_spec {l : List Nat} {a : Nat} (h : latest l = some a) : a ∈ l ∧ ∀ b ∈ l, b ≤ a :=
  List.max?_eq_some_iff.1 h

/-- The averages on the screen are of a week that has them: the chosen one, or the newest one. -/
@[rule "B-BR-APP-SURVEY-04"]
theorem averages_come_from_a_week_that_has_them (active : Option Nat) (l : List Survey) (w : Nat)
    (h : averagesWeek active l = some w) :
    w ∈ withAverages l ∧ (active = some w ∨ ∀ x ∈ withAverages l, x ≤ w) := by
  unfold averagesWeek at h
  split at h
  · split at h
    · next m => cases h; exact ⟨m, .inl rfl⟩
    · exact ⟨(latest_spec h).1, .inr (latest_spec h).2⟩
  · exact ⟨(latest_spec h).1, .inr (latest_spec h).2⟩

/-- When the newest week has no stations yet, the list keeps the last week that has them. -/
@[rule "B-BR-APP-SURVEY-04"]
theorem the_list_keeps_the_last_stations (a s : Nat) (l : List Survey) (n : latest (l.map (·.week)) = some a)
    (e : ∀ x ∈ l, x.week = a → x.stations = false) (h : latest (withStations l) = some s) :
    stationWeek (some a) l = some s := by
  unfold stationWeek
  split
  · next c f =>
    have w : c.week = a := by simpa using List.find?_some f
    have t := e c (List.mem_of_find?_eq_some f) w
    simp [t, w, n, h]
  · simp [h]

/-- An older week that the driver chose stays, also for the stations and on the map. -/
@[rule "B-BR-APP-SURVEY-04"]
theorem an_older_week_that_was_chosen_stays (a : Nat) (l : List Survey) (m : a ∈ l.map (·.week))
    (o : ∃ x ∈ l, a < x.week) : stationWeek (some a) l = some a ∧ mapWeek (some a) l = some a := by
  refine ⟨?_, by simp only [mapWeek, m, ite_true]⟩
  obtain ⟨x, mx, lt⟩ := o
  have n : latest (l.map (·.week)) ≠ some a := fun q => by
    have := (latest_spec q).2 _ (List.mem_map.2 ⟨x, mx, rfl⟩); omega
  unfold stationWeek
  split
  · next c f =>
    have w : c.week = a := by simpa using List.find?_some f
    rw [w]; simp [n]
  · next f =>
    obtain ⟨y, my, rfl⟩ := List.mem_map.1 m
    have := List.find?_eq_none.1 f y my
    simp at this

/-! ### What the driver is told -/

/-- `NewerSurveyWeekRule.find`: the newer week, and whether only its stations are here. `asked` are the weeks whose
averages were asked for. -/
def newer (active : Option Nat) (l : List Survey) (asked : List Nat) : Option (Nat × Bool) :=
  match latest (withAverages l) with
  | none => none
  | some shown =>
    if averagesWeek active l ≠ some shown then none
    else
      let only := (l.filter fun s => !s.averages).map (·.week)
      let all := asked ++ only ++ active.toList
      (latest (all.filter fun w => decide (shown < w))).map fun w =>
        (w, decide (w ∉ asked) && decide (w ∈ only))

/-- What is told is always a week after the averages on the screen, and never one that has averages itself. -/
@[rule "B-BR-APP-SURVEY-05"]
theorem only_a_week_after_the_shown_one_is_told (active : Option Nat) (l : List Survey) (asked : List Nat) (w : Nat)
    (o : Bool) (h : newer active l asked = some (w, o)) :
    ∃ shown, averagesWeek active l = some shown ∧ shown < w ∧ w ∉ withAverages l := by
  unfold newer at h
  split at h
  · cases h
  · next shown e =>
    split at h
    · cases h
    · next q =>
      obtain ⟨x, f, g⟩ := Option.map_eq_some_iff.1 h
      cases g
      have := (List.mem_filter.1 (latest_spec f).1).2
      simp only [decide_eq_true_eq] at this
      refine ⟨shown, Decidable.not_not.1 q, this, fun m => ?_⟩
      have := (latest_spec e).2 _ m; omega

/-- Nothing is said when the driver went back to an older week. -/
@[rule "B-BR-APP-SURVEY-05"]
theorem going_back_is_silent (a : Nat) (l : List Survey) (asked : List Nat) (m : a ∈ withAverages l)
    (o : ∃ x ∈ withAverages l, a < x) : newer (some a) l asked = none := by
  obtain ⟨x, mx, lt⟩ := o
  unfold newer
  split
  · rfl
  · next shown e =>
    have := (latest_spec e).2 x mx
    rw [ite_eq_left]
    simp only [averagesWeek, m, ite_true, ne_eq, Option.some.injEq]; omega

/-- A chosen week whose averages never came is told, also when nothing else is known of it. -/
@[rule "B-BR-APP-SURVEY-05"]
theorem a_week_that_did_not_come_is_told (a shown : Nat) (l : List Survey) (asked : List Nat)
    (e : latest (withAverages l) = some shown) (lt : shown < a) :
    ∃ w o, newer (some a) l asked = some (w, o) ∧ a ≤ w := by
  have n : a ∉ withAverages l := fun m => by have := (latest_spec e).2 _ m; omega
  unfold newer
  simp only [e, averagesWeek, n, ite_false, ne_eq, not_true_eq_false]
  generalize g : asked ++ _ ++ (some a).toList = all
  have i : a ∈ all.filter fun w => decide (shown < w) := List.mem_filter.2 ⟨by simp [← g], by simp [lt]⟩
  cases q : latest (all.filter fun w => decide (shown < w)) with
  | none => rw [List.max?_eq_none_iff.1 q] at i; cases i
  | some w => exact ⟨w, _, rfl, (latest_spec q).2 _ i⟩

/-! ### The analysis of one station -/

/-- Weeks of a period, and the surveys that it needs. -/
def samples : List (Nat × Nat) := [(4, 2), (12, 6), (52, 13)]

/-- The distinct surveys of the last 52 weeks, by their age in days. -/
def recent (ages : List Int) : List Nat :=
  ((ages.filter fun a => decide (0 ≤ a ∧ a ≤ 363)).map Int.toNat).eraseDups

/-- `ComparisonState.preview`: the age of the newest survey, and whether a sample is possible. -/
def preview (ages : List Int) : Option (Nat × Bool) :=
  (recent ages).min?.map fun latest =>
    (latest, samples.any fun p => decide (p.2 ≤ ((recent ages).filter fun a => decide (a < 7 * p.1)).length))

theorem nodup_eraseDups {α} [BEq α] [LawfulBEq α] : ∀ (n : Nat) (l : List α), l.length ≤ n → l.eraseDups.Nodup
  | _, [], _ => by simp
  | 0, _ :: _, h => by simp at h
  | n + 1, a :: l, h => by
    rw [List.eraseDups_cons, List.nodup_cons]
    refine ⟨fun m => ?_, nodup_eraseDups n _ ?_⟩
    · have := (List.mem_filter.1 (List.mem_eraseDups.1 m)).2
      simp at this
    · have := List.length_filter_le (fun b => !b == a) l
      simp only [List.length_cons] at h; omega

/-- Premium is explained only when one of the periods has all the different surveys that it needs. -/
@[rule "B-BR-HIST-21"]
theorem premium_is_explained_only_with_a_possible_sample (ages : List Int) (a : Nat)
    (h : preview ages = some (a, true)) :
    ∃ p ∈ samples, ∃ s : List Nat, s.Nodup ∧ p.2 ≤ s.length ∧ ∀ x ∈ s, (x : Int) ∈ ages ∧ x < 7 * p.1 := by
  obtain ⟨_, _, e⟩ := Option.map_eq_some_iff.1 h
  simp only [Prod.mk.injEq] at e
  obtain ⟨p, m, q⟩ := List.any_eq_true.1 e.2
  refine ⟨p, m, _, (nodup_eraseDups _ _ (Nat.le_refl _)).filter _, of_decide_eq_true q, fun x i => ?_⟩
  obtain ⟨i, w⟩ := List.mem_filter.1 i
  obtain ⟨y, g, r⟩ := List.mem_map.1 (List.mem_eraseDups.1 i)
  obtain ⟨g, b⟩ := List.mem_filter.1 g
  simp only [decide_eq_true_eq] at b w
  have : (x : Int) = y := by omega
  exact ⟨this ▸ g, w⟩

/-- One station beside its city. Days are ages; the mean is none while the city has too few sellers. -/
structure Beside where
  day : Nat
  station : Nat
  cityDay : Nat
  mean : Option Nat
  deriving DecidableEq, Repr

/-- `StationComparison.withRange`: the bounds of the city, when they can be right. -/
def range (b : Beside) (low high : Nat) : Option (Nat × Nat) :=
  match b.mean with
  | some m => if 0 < low ∧ (low ≤ m ∧ m ≤ high) ∧ (b.day ≠ b.cityDay ∨ (low ≤ b.station ∧ b.station ≤ high))
    then some (low, high) else none
  | none => none

/-- The place of the station on the ruler, as a share of it. -/
def marker (b : Beside) (low high : Nat) : Option (Nat × Nat) :=
  match range b low high with
  | some (l, h) => if b.day ≠ b.cityDay ∨ b.station < l ∨ h < b.station then none
    else if l = h then some (1, 2) else some (b.station - l, h - l)
  | none => none

/-- The station is on the ruler only with the prices of its own week, and always between the bounds. -/
@[rule "B-BR-HIST-21"]
theorem the_station_is_never_beside_another_week (b : Beside) (low high n d : Nat)
    (h : marker b low high = some (n, d)) : b.day = b.cityDay ∧ n ≤ d ∧ 0 < d := by
  unfold marker at h
  split at h
  · split at h
    · cases h
    · split at h
      · cases h; exact ⟨by omega, by omega, by omega⟩
      · cases h; exact ⟨by omega, by omega, by omega⟩
  · cases h

/-- Bounds that leave the mean of the city out, or the station of the same week, are not shown. -/
@[rule "B-BR-HIST-21"]
theorem bounds_that_cannot_be_right_are_not_shown (b : Beside) (low high : Nat) (r : Nat × Nat)
    (h : range b low high = some r) : ∃ m, b.mean = some m ∧ low ≤ m ∧ m ≤ high ∧
      (b.day = b.cityDay → low ≤ b.station ∧ b.station ≤ high) := by
  unfold range at h
  split at h
  · next m e =>
    split at h
    · next c => exact ⟨m, e, c.2.1.1, c.2.1.2, fun q => c.2.2.elim (fun x => absurd q x) id⟩
    · cases h
  · cases h

/-! ### Cases for the code -/

def codes (r : Rows) : List (String × Nat) := [("new-fuel", r.newFuel), ("outside-window", r.outside),
  ("date-order", r.dateOrder), ("unit-mismatch", r.unit), ("ambiguous-product", r.ambiguous),
  ("implausible-price", r.price), ("price-order", r.priceOrder)]

def fileCase (r : Rows) (same : Bool) : Json :=
  vector (Json.mkObj [("kept", r.kept), ("same", same),
      ("aside", Json.mkObj (((codes r).filter fun c => decide (c.2 > 0)).map fun (c : String × Nat) =>
        (c.1, toJson c.2)))])
    (match refusal r same with | some c => Json.mkObj [("code", c)] | none => Json.mkObj [])

def fileCases : Array Json :=
  let one : List (Nat → Nat → Rows) := [fun k n => { kept := k, newFuel := n }, fun k n => { kept := k, outside := n },
    fun k n => { kept := k, dateOrder := n }, fun k n => { kept := k, unit := n },
    fun k n => { kept := k, ambiguous := n },
    fun k n => { kept := k, price := n }, fun k n => { kept := k, priceOrder := n }]
  let edges : List (Nat × Nat) := [(0, 0), (0, 1), (98, 1), (99, 1), (197, 2), (198, 2), (50, 50), (50, 51), (51, 50)]
  let mixed : List Rows := [{ kept := 99, outside := 1 }, { kept := 198, price := 1, unit := 1 },
    { kept := 197, price := 1, unit := 1 }, { kept := 90, unit := 5, price := 5 },
    { kept := 10, outside := 11, unit := 1 },
    { kept := 90, newFuel := 9, outside := 1 }, { kept := 0, newFuel := 5 },
    { kept := 297, newFuel := 1, price := 1, dateOrder := 1 }]
  ((one.flatMap fun f => edges.flatMap fun (e : Nat × Nat) => [true, false].map fun s => fileCase (f e.1 e.2) s) ++
    mixed.flatMap fun r => [true, false].map fun s => fileCase r s).toArray

def sizeCase (l : List Size) : Json :=
  vector (Json.mkObj [("fuels", Json.arr (l.map fun (s : Size) => Json.mkObj [("known", s.known), ("stored", s.stored),
    ("file", s.file)]).toArray)]) (toJson (sameSize l))

def sizeCases : Array Json :=
  let k (stored file : Nat) : Size := ⟨true, stored, file⟩
  let sets : List (List Size) := [[], [k 0 0], [k 0 1], [k 0 1, k 0 0], [⟨false, 0, 0⟩, k 0 3], [k 99 0], [k 99 1],
      [k 100 79],
    [k 100 80], [k 101 80], [k 101 81], [k 1000 799], [k 1000 800], [k 1000 900, k 99 0], [k 1000 900, k 100 1],
    [k 1000 900, k 0 0], [k 500 400, k 500 399, k 500 500], [⟨false, 200, 10⟩, k 200 200], [⟨false, 200, 160⟩]]
  (sets.map sizeCase).toArray

def surveyJson (l : List Survey) : Json := Json.arr (l.map fun (s : Survey) => Json.mkObj [("week", s.week),
  ("averages", s.averages), ("stations", s.stations)]).toArray

def optional (name : String) (o : Option Nat) : List (String × Json) := o.toList.map fun (w : Nat) => (name, toJson w)

def weeksCase (active : Option Nat) (l : List Survey) : Json :=
  vector (Json.mkObj (("surveys", surveyJson l) :: optional "active" active))
    (Json.mkObj (optional "averages" (averagesWeek active l) ++ optional "stations" (stationWeek active l) ++
      optional "map" (mapWeek active l)))

def stores : List (List Survey) :=
  let both (n : Nat) : Survey := ⟨n, true, true⟩
  let av (n : Nat) : Survey := ⟨n, true, false⟩
  let st (n : Nat) : Survey := ⟨n, false, true⟩
  [[], [both 1], [av 1], [st 1], [both 1, both 2], [both 1, av 2], [both 1, st 2], [st 1, av 2], [av 1, st 2],
    [av 2, both 1], [both 1, av 2, st 3], [st 3, av 2, both 1], [both 1, both 2, av 3], [av 1, av 2, st 3],
      [st 1, st 2]]

def weeksCases : Array Json :=
  (stores.flatMap fun l => [none, some 1, some 2, some 3, some 4].map fun (a : Option Nat) => weeksCase a l).toArray

def newerCase (active : Option Nat) (l : List Survey) (asked other : List Nat) : Json :=
  vector (Json.mkObj ([("surveys", surveyJson l), ("asked", toJson asked), ("other", toJson other)] ++
      optional "active" active))
    (match newer active l asked with
      | some (w, only) => Json.mkObj [("week", w), ("only_stations", only)]
      | none => Json.mkObj [])

def newerCases : Array Json :=
  (stores.flatMap fun l => [none, some 1, some 3, some 4].flatMap fun (a : Option Nat) =>
    [([], []), ([2], [3]), ([3, 4], []), ([1, 3], [])].map fun (p : List Nat × List Nat) => newerCase a l p.1
      p.2).toArray

def previewCase (ages : List Int) : Json :=
  vector (Json.mkObj [("ages", Json.arr (ages.map fun (a : Int) => toJson a).toArray)])
    (match preview ages with
      | some (a, p) => Json.mkObj [("latest", a), ("possible", p)]
      | none => Json.mkObj [])

def previewCases : Array Json :=
  let every (n step first : Nat) : List Int := (List.range n).map fun (i : Nat) => ((first + step * i : Nat) : Int)
  let sets : List (List Int) := [[], [-1], [0], [363], [364], [0, 0], [0, 7], [20, 27], [20, 28], [21, 27], [-7, 3],
    [-7, 3, 10],
    [3, 3, 31], [3, 27, 27], every 5 14 13, every 6 14 13, every 6 14 14, every 6 7 48, every 6 7 49, every 12 27 40,
    every 13 27 39, every 13 27 40, every 13 20 100, every 13 21 100, every 12 21 100 ++ every 12 21 100, every 60 7 5]
  (sets.map previewCase).toArray

def pairJson (names : String × String) (p : Option (Nat × Nat)) : Json :=
  match p with
  | some (a, b) => Json.mkObj [(names.1, a), (names.2, b)]
  | none => Json.mkObj []

def rulerCase (b : Beside) (low high : Nat) : Json :=
  vector (Json.mkObj ([("day", toJson b.day), ("station", toJson b.station), ("city_day", toJson b.cityDay),
      ("low", toJson low), ("high", toJson high)] ++ optional "mean" b.mean))
    (Json.mkObj [("range", pairJson ("low", "high") (range b low high)),
      ("marker", pairJson ("at", "of") (marker b low high))])

def rulerCases : Array Json :=
  ([13, 20].flatMap fun (d : Nat) => [5499, 5500, 5550, 5600, 5601].flatMap fun (s : Nat) =>
    [none, some 5499, some 5500, some 5540, some 5600, some 5601].map fun (m : Option Nat) =>
      rulerCase ⟨d, s, 13, m⟩ 5500 5600).toArray ++
    #[rulerCase ⟨13, 5500, 13, some 5500⟩ 5500 5500, rulerCase ⟨13, 5501, 13, some 5500⟩ 5500 5500,
      rulerCase ⟨13, 1, 13, some 1⟩ 0 5, rulerCase ⟨13, 1, 13, some 1⟩ 1 5, rulerCase ⟨13, 3, 13, some 3⟩ 5 1]

def vectors : List Vectors :=
  [⟨"prices/app-file", ["B-BR-APP-SURVEY-03", "B-BR-WEEK-STATIONS-01"], fileCases⟩,
   ⟨"prices/app-fuels", ["B-BR-APP-SURVEY-03"], sizeCases⟩,
   ⟨"prices/app-weeks", ["B-BR-APP-SURVEY-04"], weeksCases⟩,
   ⟨"prices/app-newer-week", ["B-BR-APP-SURVEY-05"], newerCases⟩,
   ⟨"prices/app-analysis", ["B-BR-HIST-21"], previewCases⟩,
   ⟨"prices/app-ruler", ["B-BR-HIST-21"], rulerCases⟩]

end Abastevo.PricesApp
