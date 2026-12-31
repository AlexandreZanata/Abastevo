import Abastevo.Rules.CommunityDevice

/-! Prices, reminders and weather that the phone announces (`docs/product/notifications.md`), in Kotlin `:domain`. -/

namespace Abastevo.CommunityAlerts

open Lean
open Abastevo.CommunityDevice (firsts firsts_from firsts_cover take_keeps_the_best)

/-! ### Price target of a favourite station (B-BR-NOTIF-08). Prices are thousandths, times are seconds. -/

/-- A community price as the server sent it. -/
structure Report where
  availability : String
  freshness : String
  price : Nat
  received : Nat
  expires : Nat
  observation : Option Nat
  deriving DecidableEq

structure Group where
  station : Nat
  product : String
  unit : String
  condition : String
  community : Option Report
  deriving DecidableEq

structure Target where
  station : Nat
  product : String
  limit : Nat

def Target.fits (t : Target) (g : Group) : Bool :=
  g.station == t.station && g.product == t.product && g.unit == "L" && g.condition == "STANDARD"

/-- `FavoriteTarget.match`: the observation to announce. -/
def Target.hit (t : Target) (groups : List Group) (now : Nat) : Option Nat :=
  match groups.filter t.fits with
  | [g] => g.community.bind fun r =>
    if r.availability = "AVAILABLE" ∧ r.freshness = "FRESH" ∧ r.price ≤ t.limit ∧ r.received ≤ now ∧ now < r.expires
    then r.observation else none
  | _ => none

/-- A target only announces a price that the station has now: one group of the exact fuel in litres without
condition, available and fresh, within the limit, already received and not expired. -/
@[rule "B-BR-NOTIF-08"]
theorem target_announces_only_a_current_price (t : Target) (groups : List Group) (now observation : Nat)
    (h : t.hit groups now = some observation) : ∃ g ∈ groups, ∃ r, g.community = some r ∧
      g.station = t.station ∧ g.product = t.product ∧ g.unit = "L" ∧ g.condition = "STANDARD" ∧
      r.availability = "AVAILABLE" ∧ r.freshness = "FRESH" ∧ r.price ≤ t.limit ∧ r.received ≤ now ∧ now < r.expires ∧
      r.observation = some observation := by
  unfold Target.hit at h
  split at h
  · next g only =>
    have ⟨member, fits⟩ := List.mem_filter.mp (only ▸ List.mem_singleton.mpr rfl : g ∈ groups.filter t.fits)
    simp only [Target.fits, Bool.and_eq_true, beq_iff_eq] at fits
    obtain ⟨r, some_, h⟩ := Option.bind_eq_some_iff.mp h
    split at h
    · next ok =>
      exact ⟨g, member, r, some_, fits.1.1.1, fits.1.1.2, fits.1.2, fits.2, ok.1, ok.2.1, ok.2.2.1, ok.2.2.2.1,
        ok.2.2.2.2, h⟩
    · simp at h
  · simp at h

/-- Two answers for the same station and fuel are ambiguous: the driver hears nothing. -/
@[rule "B-BR-NOTIF-08"]
theorem ambiguous_price_is_silent (t : Target) (a b : Group) (before middle after : List Group) (now : Nat)
    (fa : t.fits a = true) (fb : t.fits b = true) :
    t.hit (before ++ a :: middle ++ b :: after) now = none := by
  have : 2 ≤ ((before ++ a :: middle ++ b :: after).filter t.fits).length := by
    simp only [List.filter_append, List.filter_cons, fa, fb, ite_true, List.length_append, List.length_cons]; omega
  unfold Target.hit; split
  · next g e => rw [e] at this; simp at this
  · rfl

/-- A higher limit never loses an announcement. -/
@[rule "B-BR-NOTIF-08"]
theorem higher_limit_keeps_the_notice (station : Nat) (product : String) (low high : Nat) (le : low ≤ high)
    (groups : List Group) (now observation : Nat)
    (h : (Target.mk station product low).hit groups now = some observation) :
    (Target.mk station product high).hit groups now = some observation := by
  have same : (Target.mk station product high).fits = (Target.mk station product low).fits := rfl
  unfold Target.hit at h ⊢; rw [same]
  split at h
  · next g _ =>
    obtain ⟨r, some_, h⟩ := Option.bind_eq_some_iff.mp h
    split at h
    · next ok =>
      simp only [some_, Option.bind_some]
      rw [ite_eq_left ⟨ok.1, ok.2.1, Nat.le_trans ok.2.2.1 le, ok.2.2.2⟩]
      exact h
    · simp at h
  · simp at h

/-! ### Ethanol or gasoline (B-BR-NOTIF-09). Prices per litre and kilometres per litre are whole thousandths. -/

structure Car where
  ethanol : Nat
  gasoline : Nat

/-- `DriverEfficiency.ethanolWins`. -/
def Car.ethanolWins (c : Car) (ethanol gasoline : Nat) : Bool :=
  decide (0 < ethanol ∧ 0 < gasoline ∧ ethanol * c.gasoline < gasoline * c.ethanol)

/-- The reminder compares the exact cost of one kilometre: no rounded percentage, and a tie is not a win. -/
@[rule "B-BR-NOTIF-09"]
theorem ethanol_wins_when_each_kilometre_is_cheaper (c : Car) (ethanol gasoline : Nat) (e : 0 < c.ethanol)
    (g : 0 < c.gasoline) (pe : 0 < ethanol) (pg : 0 < gasoline) :
    c.ethanolWins ethanol gasoline = true ↔ (ethanol : Rat) / c.ethanol < (gasoline : Rat) / c.gasoline := by
  have e' : (0 : Rat) < c.ethanol := Rat.natCast_lt_natCast.mpr e
  have g' : (0 : Rat) < c.gasoline := Rat.natCast_lt_natCast.mpr g
  have ne : (c.gasoline : Rat) ≠ 0 := fun h => by rw [h] at g'; exact Rat.lt_irrefl g'
  rw [Rat.div_lt_iff e', ← Rat.mul_lt_mul_right g', Rat.mul_assoc, Rat.mul_comm (c.ethanol : Rat), ← Rat.mul_assoc,
    Rat.div_mul_cancel ne, ← Rat.natCast_mul, ← Rat.natCast_mul, Rat.natCast_lt_natCast]
  simp [Car.ethanolWins, pe, pg]

/-- `DriverEfficiency.eligible`. Dates are days. -/
def eligible (today surveyEnd : Nat) (last : Option Nat) : Bool :=
  decide (surveyEnd ≤ today ∧ today < surveyEnd + 7) && last.all (· < surveyEnd)

/-- One look at a survey: `(today, end of the survey)`. -/
def look (told : List Nat) (one : Nat × Nat) : List Nat :=
  if eligible one.1 one.2 told.head? then one.2 :: told else told

/-- However often the job runs, a survey is told once, only in the week after it ended, and never after a newer one. -/
@[rule "B-BR-NOTIF-09"]
theorem reminder_once_for_each_survey (looks : List (Nat × Nat)) :
    (looks.foldl look []).Pairwise (· > ·) ∧
    ∀ survey ∈ looks.foldl look [], ∃ one ∈ looks, one.2 = survey ∧ survey ≤ one.1 ∧ one.1 < survey + 7 := by
  have key : ∀ (looks : List (Nat × Nat)) (told : List Nat), told.Pairwise (· > ·) →
      (looks.foldl look told).Pairwise (· > ·) ∧ ∀ survey ∈ looks.foldl look told,
        survey ∈ told ∨ ∃ one ∈ looks, one.2 = survey ∧ survey ≤ one.1 ∧ one.1 < survey + 7 := by
    intro looks
    induction looks with
    | nil => exact fun told h => ⟨h, fun s m => Or.inl m⟩
    | cons one rest ih =>
      intro told sorted
      by_cases may : eligible one.1 one.2 told.head? = true
      · have now : one.2 ≤ one.1 ∧ one.1 < one.2 + 7 := by
          simp only [eligible, Bool.and_eq_true, decide_eq_true_eq] at may; exact may.1
        have older : ∀ s ∈ told, s < one.2 := by
          cases told with
          | nil => simp
          | cons last others =>
            have : last < one.2 := by simpa [eligible, now] using may
            intro s m
            rcases List.mem_cons.mp m with rfl | m
            · exact this
            · have := (List.pairwise_cons.mp sorted).1 s m; omega
        have ⟨a, b⟩ := ih (one.2 :: told) (List.pairwise_cons.mpr ⟨older, sorted⟩)
        simp only [List.foldl_cons, look, may, ite_true]
        refine ⟨a, fun s m => ?_⟩
        rcases b s m with h | ⟨o, om, r⟩
        · rcases List.mem_cons.mp h with rfl | h
          · exact Or.inr ⟨one, List.mem_cons_self .., rfl, now⟩
          · exact Or.inl h
        · exact Or.inr ⟨o, List.mem_cons_of_mem _ om, r⟩
      · have ⟨a, b⟩ := ih told sorted
        simp only [Bool.not_eq_true] at may
        simp only [List.foldl_cons, look, may, Bool.false_eq_true, ite_false]
        exact ⟨a, fun s m => (b s m).imp id fun ⟨o, om, r⟩ => ⟨o, List.mem_cons_of_mem _ om, r⟩⟩
  have ⟨a, b⟩ := key looks [] List.Pairwise.nil
  exact ⟨a, fun s m => (b s m).resolve_left (by simp)⟩

/-! ### Weather alerts (B-BR-NOTIF-10) -/

structure Alert where
  id : Nat
  severity : Nat
  starts : Nat
  ends : Nat
  deriving DecidableEq, Repr

def worst (a b : Alert) : Bool := decide (b.severity < a.severity ∨
  a.severity = b.severity ∧ (a.starts < b.starts ∨ a.starts = b.starts ∧ a.id ≤ b.id))

/-- `WeatherAlertRule.toNotify`. -/
def warn (alerts : List Alert) (known : List Nat) (now : Nat) : List Alert :=
  (firsts Alert.id [] (alerts.filter fun a => decide (now < a.ends) && !known.contains a.id)).mergeSort worst

theorem worst_trans (a b c : Alert) (h : worst a b = true) (k : worst b c = true) : worst a c = true := by
  simp only [worst, decide_eq_true_eq] at *; omega

theorem worst_total (a b : Alert) : (worst a b || worst b a) = true := by
  simp only [worst, Bool.or_eq_true, decide_eq_true_eq]; omega

/-- The most severe alert is told first. -/
@[rule "B-BR-NOTIF-10"]
theorem most_severe_first (alerts : List Alert) (known : List Nat) (now : Nat) :
    (warn alerts known now).Pairwise (fun a b => b.severity ≤ a.severity) :=
  (List.pairwise_mergeSort worst_trans worst_total _).imp (by simp only [worst, decide_eq_true_eq]; omega)

/-- An alert that ended or that the phone already knows never rings, and no identifier rings twice in a run. -/
@[rule "B-BR-NOTIF-10"]
theorem ended_and_known_alerts_are_silent (alerts : List Alert) (known : List Nat) (now : Nat) :
    (warn alerts known now).Pairwise (fun a b => a.id ≠ b.id) ∧
    ∀ a ∈ warn alerts known now, a ∈ alerts ∧ now < a.ends ∧ a.id ∉ known := by
  have ⟨once, from_⟩ := firsts_from Alert.id
    (alerts.filter fun a => decide (now < a.ends) && !known.contains a.id) []
  refine ⟨((List.mergeSort_perm _ _).pairwise_iff (fun h => Ne.symm h)).mpr once, fun a h => ?_⟩
  have ⟨m, r⟩ := List.mem_filter.mp (from_ a (List.mem_mergeSort.mp h)).1
  exact ⟨m, by simpa using r⟩

/-- Every current alert is either known or told in this run. -/
@[rule "B-BR-NOTIF-10"]
theorem no_current_alert_is_lost (alerts : List Alert) (known : List Nat) (now : Nat) (a : Alert) (h : a ∈ alerts)
    (current : now < a.ends) : a.id ∈ known ++ (warn alerts known now).map Alert.id := by
  by_cases k : a.id ∈ known
  · exact List.mem_append_left _ k
  · have ⟨b, m, e⟩ := firsts_cover Alert.id (alerts.filter fun a => decide (now < a.ends) && !known.contains a.id) [] a
      (List.mem_filter.mpr ⟨h, by simp [current, k]⟩) (by simp)
    exact List.mem_append_right _ (List.mem_map.mpr ⟨b, List.mem_mergeSort.mpr m, e⟩)

/-! ### City price radar (B-BR-NOTIF-11) -/

/-- A price of a station. The reported ones have the times. -/
structure Price where
  station : Nat
  amount : Nat
  reported : Nat := 0
  expires : Nat := 0
  deriving DecidableEq, Repr

def cheapest (a b : Price) : Bool := decide (a.amount ≤ b.amount)

def within (limit : Nat) (prices : List Price) : List Price :=
  (prices.filter fun p => decide (1 ≤ p.amount ∧ p.amount ≤ limit)).mergeSort cheapest

theorem within_sorted (limit : Nat) (prices : List Price) :
    (within limit prices).Pairwise (fun a b => a.amount ≤ b.amount) :=
  (List.pairwise_mergeSort (by simp only [cheapest, decide_eq_true_eq]; omega)
    (by simp only [cheapest, Bool.or_eq_true, decide_eq_true_eq]; omega) _).imp (by simp [cheapest])

theorem within_mem (limit : Nat) (prices : List Price) (p : Price) :
    p ∈ within limit prices ↔ p ∈ prices ∧ 1 ≤ p.amount ∧ p.amount ≤ limit := by
  simp [within, List.mem_mergeSort]

/-- `PriceRadarRule.official`. Dates are days. -/
def official (limit today surveyEnd : Nat) (last : Option Nat) (prices : List Price) : List Price :=
  if last.any (surveyEnd ≤ ·) then [] else if surveyEnd + 14 < today then [] else (within limit prices).take 10

/-- A notice of the ANP survey names up to ten stations, all within the limit of the driver, and leaves out no
cheaper one. -/
@[rule "B-BR-NOTIF-11"]
theorem radar_names_the_cheapest_within_the_limit (limit today surveyEnd : Nat) (last : Option Nat)
    (prices : List Price) :
    (official limit today surveyEnd last prices).length ≤ 10 ∧
    (∀ p ∈ official limit today surveyEnd last prices, p ∈ prices ∧ p.amount ≤ limit ∧ today ≤ surveyEnd + 14) ∧
    (official limit today surveyEnd last prices ≠ [] → ∀ p ∈ prices, 1 ≤ p.amount → p.amount ≤ limit →
      p ∉ official limit today surveyEnd last prices →
      ∀ named ∈ official limit today surveyEnd last prices, named.amount ≤ p.amount) := by
  unfold official; split
  · simp
  · split
    · simp
    · next fresh =>
      refine ⟨by simp only [List.length_take]; omega, fun p h => ?_, fun _ p m low high out => ?_⟩
      · have ⟨a, _, b⟩ := (within_mem ..).mp (List.mem_of_mem_take h)
        exact ⟨a, b, by omega⟩
      · exact (take_keeps_the_best _ _ _ (within_sorted limit prices) p ((within_mem ..).mpr ⟨m, low, high⟩) out).2

/-- One check of a city: the survey counts as told only when something was named. -/
def tellSurvey (limit : Nat) (told : List Nat) (c : Nat × Nat × List Price) : List Nat :=
  if official limit c.1 c.2.1 told.head? c.2.2 = [] then told else c.2.1 :: told

/-- The same survey never rings twice, whatever the phone reads later. -/
@[rule "B-BR-NOTIF-11"]
theorem survey_is_told_once (limit : Nat) (checks : List (Nat × Nat × List Price)) :
    (checks.foldl (tellSurvey limit) []).Pairwise (· > ·) := by
  have key : ∀ (checks : List (Nat × Nat × List Price)) (told : List Nat), told.Pairwise (· > ·) →
      (checks.foldl (tellSurvey limit) told).Pairwise (· > ·) := by
    intro checks
    induction checks with
    | nil => exact fun _ h => h
    | cons c rest ih =>
      intro told sorted
      refine ih _ ?_
      unfold tellSurvey; split
      · exact sorted
      · next some_ =>
        refine List.pairwise_cons.mpr ⟨?_, sorted⟩
        cases told with
        | nil => simp
        | cons last others =>
          have newer : last < c.2.1 := by
            by_cases old : c.2.1 ≤ last
            · simp [official, old] at some_
            · omega
          intro s m
          rcases List.mem_cons.mp m with rfl | m
          · exact newer
          · have := (List.pairwise_cons.mp sorted).1 s m; omega
  exact key checks [] List.Pairwise.nil

/-- `PriceRadarRule.community`; `told` are pairs of station and price. -/
def community (limit now : Nat) (told : List (Nat × Nat)) (reports : List Price) : List Price :=
  within limit (reports.filter fun r =>
    decide (r.reported ≤ now ∧ now < r.expires) && !told.contains (r.station, r.amount))

/-- A community price is told only while it is valid and within the limit. -/
@[rule "B-BR-NOTIF-11"]
theorem community_price_is_current (limit now : Nat) (told : List (Nat × Nat)) (reports : List Price) (r : Price) :
    r ∈ community limit now told reports ↔ r ∈ reports ∧ 1 ≤ r.amount ∧ r.amount ≤ limit ∧ r.reported ≤ now ∧
      now < r.expires ∧ (r.station, r.amount) ∉ told := by
  simp only [community, within_mem, List.mem_filter, Bool.and_eq_true, decide_eq_true_eq, Bool.not_eq_true',
    List.contains_eq_mem, decide_eq_false_iff_not]
  constructor
  · rintro ⟨⟨a, ⟨b, c⟩, d⟩, e, f⟩; exact ⟨a, e, f, b, c, d⟩
  · rintro ⟨a, e, f, b, c, d⟩; exact ⟨⟨a, ⟨b, c⟩, d⟩, e, f⟩

/-- Once the prices of a run are remembered, another report of the same station and price is silent, also with
another limit. -/
@[rule "B-BR-NOTIF-11"]
theorem same_price_is_told_once (limit other now later : Nat) (told : List (Nat × Nat)) (reports next : List Price)
    (r : Price) (h : r ∈ community limit now told reports) :
    ∀ again ∈
      community other later (told ++ (community limit now told reports).map fun p => (p.station, p.amount)) next,
      (again.station, again.amount) ≠ (r.station, r.amount) := by
  intro again m e
  refine ((community_price_is_current ..).mp m).2.2.2.2.2 (List.mem_append_right _ (List.mem_map.mpr ⟨r, h, e.symm⟩))

/-- `PriceRadarRule.stillAnnounced`, in seconds. -/
def remembered (told now : Nat) : Bool := decide (now < told + 30 * 24 * 3600)

/-- A radar of one city and fuel. -/
structure Radar where
  city : Nat
  fuel : Nat
  limit : Nat
  deriving DecidableEq, Repr

def Radar.pair (r : Radar) : Nat × Nat := (r.city, r.fuel)

/-- The radar with the same city and fuel, and the one that is being edited, give their place. -/
def leaves (new : Radar) (edited : Option Radar) (r : Radar) : Bool :=
  r.pair == new.pair || edited.any fun e => e.pair == r.pair

/-- `PriceRadarRule.saved`. -/
def save (radars : List Radar) (new : Radar) (edited : Option Radar) : Option (List Radar) :=
  let kept := radars.filter fun r => !leaves new edited r
  if 5 ≤ kept.length then none
  else
    let place := (radars.findIdx? (leaves new edited)).getD kept.length
    some (kept.take place ++ new :: kept.drop place)

theorem save_spec (radars : List Radar) (new : Radar) (edited : Option Radar) (after : List Radar)
    (h : save radars new edited = some after) :
    (after.Perm (new :: radars.filter fun r => !leaves new edited r)) ∧
    (radars.filter fun r => !leaves new edited r).length ≤ 4 := by
  simp only [save] at h
  split at h
  · simp at h
  · simp only [Option.some.injEq] at h
    refine ⟨?_, by omega⟩
    rw [← h]
    refine List.perm_middle.trans (List.Perm.cons _ ?_)
    rw [List.take_append_drop]

/-- An account has at most five radars, one for each city and fuel, and saving never drops another pair. -/
@[rule "B-BR-NOTIF-11"]
theorem five_radars_one_for_each_pair (radars : List Radar) (new : Radar) (edited : Option Radar) (after : List Radar)
    (once : radars.Pairwise (fun a b => a.pair ≠ b.pair)) (h : save radars new edited = some after) :
    after.length ≤ 5 ∧ after.Pairwise (fun a b => a.pair ≠ b.pair) ∧ new ∈ after ∧
    ∀ r ∈ radars, r.pair = new.pair ∨ (∃ e, edited = some e ∧ e.pair = r.pair) ∨ r ∈ after := by
  have ⟨perm, few⟩ := save_spec radars new edited after h
  refine ⟨by rw [perm.length_eq]; simp only [List.length_cons]; omega, ?_, perm.mem_iff.mpr (List.mem_cons_self ..), ?_⟩
  · rw [perm.pairwise_iff (fun h => Ne.symm h)]
    refine List.pairwise_cons.mpr ⟨fun r m => ?_, once.sublist List.filter_sublist⟩
    have := (List.mem_filter.mp m).2
    simp only [leaves, Bool.not_eq_true', Bool.or_eq_false_iff, beq_eq_false_iff_ne] at this
    exact Ne.symm this.1
  · intro r m
    by_cases same : r.pair = new.pair
    · exact Or.inl same
    · by_cases ed : ∃ e, edited = some e ∧ e.pair = r.pair
      · exact Or.inr (Or.inl ed)
      · refine Or.inr (Or.inr (perm.mem_iff.mpr (List.mem_cons_of_mem _ (List.mem_filter.mpr ⟨m, ?_⟩))))
        cases edited with
        | none => simp [leaves, same]
        | some e => simp only [Option.some.injEq, exists_eq_left'] at ed; simp [leaves, same, ed]

/-! ### Cases for the code -/

def Report.json (r : Report) : Json := Json.mkObj [("availability", r.availability), ("freshness", r.freshness),
  ("price", r.price), ("received", r.received), ("expires", r.expires), ("observation", toJson r.observation)]
def Group.json (g : Group) : Json := Json.mkObj [("station", g.station), ("product", g.product), ("unit", g.unit),
  ("condition", g.condition), ("community", (g.community.map Report.json).getD Json.null)]

def targetCases : Array Json :=
  let r : Report := ⟨"AVAILABLE", "FRESH", 4190, 1000, 2000, some 5⟩
  let g : Group := ⟨1, "ETHANOL", "L", "STANDARD", some r⟩
  let others : List Group := [{ g with station := 2 }, { g with product := "GASOLINE_REGULAR" },
    { g with unit := "M3" },
    { g with condition := "APP" }]
  let reports : List Report := ["UNKNOWN", "DISPUTED"].map ({ r with availability := · }) ++
    ["UNKNOWN", "AGING", "STALE"].map ({ r with freshness := · }) ++
    [r, { r with price := 1 }, { r with price := 4191 }, { r with observation := none }]
  let lists := [[], [g], others, others ++ [g], [g, g], [g, { g with community := none }],
    [{ g with community := none }]] ++
    others.map ([·]) ++ reports.map (fun r => [{ g with community := some r }])
  (lists.flatMap fun groups => [999, 1000, 1500, 1999, 2000].map fun (now : Nat) =>
    vector (Json.mkObj [("station", 1), ("product", "ETHANOL"), ("limit", 4190), ("now", now),
        ("groups", Json.arr (groups.map Group.json).toArray)])
      (toJson ((Target.mk 1 "ETHANOL" 4190).hit groups now))).toArray

def efficiencyCases : Array Json :=
  ([(7500, 10000), (7000, 10000), (10000, 10000), (333, 1000), (12345, 12346)].flatMap fun ((e, g) : Nat × Nat) =>
    [(4490, 6000), (4500, 6000), (4510, 6000), (0, 6000), (4500, 0), (4200, 6000), (4199, 6000),
      (1998, 6000), (1997, 6000),
      (6000, 6000), (5999, 6000), (1, 1000000)].map fun ((pe, pg) : Nat × Nat) =>
      vector (Json.mkObj [("ethanolKm", e), ("gasolineKm", g), ("ethanol", pe), ("gasoline", pg)])
        ((Car.mk e g).ethanolWins pe pg)).toArray

def eligibleCases : Array Json := ([499, 500, 501, 503, 505, 506, 507, 508].flatMap fun (today : Nat) =>
  [none, some 493, some 499, some 500, some 501].map fun (last : Option Nat) =>
    vector (Json.mkObj [("today", today), ("survey", 500), ("last", toJson last)]) (eligible today 500 last)).toArray

def weatherCases : Array Json :=
  let alerts : List Alert := [⟨1, 0, 50, 200⟩, ⟨2, 2, 90, 200⟩, ⟨3, 1, 60, 200⟩, ⟨4, 1, 40, 200⟩, ⟨6, 1, 40, 200⟩,
    ⟨5, 1, 40, 200⟩, ⟨7, 2, 10, 100⟩, ⟨8, 2, 10, 101⟩, ⟨3, 2, 10, 150⟩, ⟨9, 0, 10, 99⟩]
  let lists := [alerts, alerts.reverse, alerts.take 4, []]
  (lists.flatMap fun list => [[], [2], [3, 8], [1, 2, 3, 4, 5, 6, 8]].map fun (known : List Nat) =>
    vector (Json.mkObj [("alerts", Json.arr (list.map fun a => toJson [a.id, a.severity, a.starts, a.ends]).toArray),
      ("known", toJson known), ("now", 100)]) (toJson ((warn list known 100).map (·.id)))).toArray

def priceJson (p : Price) : Json := toJson [p.station, p.amount]

def surveyCases : Array Json :=
  let few : List Price := [⟨1, 5000, 0, 0⟩, ⟨2, 4990, 0, 0⟩, ⟨3, 5001, 0, 0⟩, ⟨4, 4990, 0, 0⟩,
    ⟨5, 0, 0, 0⟩, ⟨6, 1, 0, 0⟩]
  let many : List Price := (List.range 12).map fun i => ⟨i + 1, 4000 + (i * 7) % 12, 0, 0⟩
  ([few, many, []].flatMap fun prices => [499, 500, 514, 515].flatMap fun (today : Nat) =>
    [none, some 499, some 500, some 501].map fun (last : Option Nat) =>
      vector (Json.mkObj [("limit", 5000), ("today", today), ("survey", 500), ("last", toJson last),
        ("prices", Json.arr (prices.map priceJson).toArray)])
        (toJson ((official 5000 today 500 last prices).map (·.station)))).toArray

def communityCases : Array Json :=
  let reports : List Price := [⟨1, 5000, 100, 200⟩, ⟨2, 4990, 100, 101⟩, ⟨3, 4980, 101, 200⟩, ⟨4, 5001, 1, 200⟩,
    ⟨5, 4970, 1, 100⟩, ⟨6, 4970, 1, 200⟩, ⟨6, 4960, 1, 200⟩, ⟨7, 4970, 1, 200⟩] ++
    (List.range 12).map (fun i => ⟨20 + i, 4900, 1, 150⟩)
  ([[], [(6, 4970)], [(6, 4960), (1, 5000)], [(1, 4990), (2, 5000)]].flatMap fun (told : List (Nat × Nat)) =>
    [1, 99, 100, 101, 149, 150, 200].map fun (now : Nat) =>
      vector (Json.mkObj [("limit", 5000), ("now", now), ("told", toJson (told.map fun p => [p.1, p.2])),
        ("reports", Json.arr (reports.map fun r => toJson [r.station, r.amount, r.reported, r.expires]).toArray)])
        (toJson ((community 5000 now told reports).map fun p => [p.station, p.amount]))).toArray

def rememberedCases : Array Json :=
  let month := 30 * 24 * 3600
  ([0, 1000].flatMap fun (told : Nat) => [told, told + month - 1, told + month, told + month + 1].map fun (now : Nat) =>
    vector (Json.mkObj [("told", told), ("now", now)]) (remembered told now)).toArray

def Radar.json (r : Radar) : Json := toJson [r.city, r.fuel, r.limit]

def saveCases : Array Json :=
  let all : List Radar := [⟨1, 0, 4000⟩, ⟨1, 1, 5000⟩, ⟨2, 0, 4100⟩, ⟨3, 4, 6000⟩, ⟨4, 3, 6100⟩]
  let edits : List (Radar × Option Radar) := [(⟨1, 0, 3900⟩, none), (⟨2, 0, 3900⟩, none), (⟨9, 0, 3900⟩, none),
    (⟨9, 0, 3900⟩, some ⟨1, 1, 5000⟩), (⟨3, 4, 3900⟩, some ⟨1, 0, 4000⟩), (⟨1, 0, 3900⟩, some ⟨3, 4, 6000⟩),
    (⟨9, 0, 3900⟩, some ⟨8, 0, 4000⟩), (⟨1, 1, 1⟩, some ⟨1, 1, 5000⟩)]
  ([all, all.take 4, all.take 1, []].flatMap fun radars => edits.map fun (new, edited) =>
    vector (Json.mkObj [("radars", Json.arr (radars.map Radar.json).toArray), ("new", new.json),
        ("edited", (edited.map Radar.json).getD Json.null)])
      (((save radars new edited).map fun after => Json.arr (after.map Radar.json).toArray).getD Json.null)).toArray

def vectors : List Vectors :=
  [ ⟨"community/alert-target", ["B-BR-NOTIF-08"], targetCases⟩,
    ⟨"community/alert-efficiency", ["B-BR-NOTIF-09"], efficiencyCases⟩,
    ⟨"community/alert-survey-day", ["B-BR-NOTIF-09"], eligibleCases⟩,
    ⟨"community/alert-weather", ["B-BR-NOTIF-10"], weatherCases⟩,
    ⟨"community/radar-survey", ["B-BR-NOTIF-11"], surveyCases⟩,
    ⟨"community/radar-community", ["B-BR-NOTIF-11"], communityCases⟩,
    ⟨"community/radar-memory", ["B-BR-NOTIF-11"], rememberedCases⟩,
    ⟨"community/radar-saved", ["B-BR-NOTIF-11"], saveCases⟩ ]

end Abastevo.CommunityAlerts
