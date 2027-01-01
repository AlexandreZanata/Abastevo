import Abastevo.Kernel.Contract

/-! Abastevo Coins: what one visit earns (`docs/product/community/coins.md`, B-BR-COIN-03 to -10). -/

namespace Abastevo.CoinsVisit

open Lean

/-! ### The band of the receipt (B-BR-COIN-03). Distances are quarters of a metre. -/

inductive Presence | near | far | unknown | noPin | missing
  deriving DecidableEq, Repr

namespace Presence
def all : List Presence := [.near, .far, .unknown, .noPin, .missing]
/-- `missing` is a receipt from before the band existed: the column is empty. -/
def code : Presence → String
  | near => "NEAR" | far => "FAR" | unknown => "UNKNOWN" | noPin => "NO_PIN" | missing => ""
end Presence

def metre : Int := 4
def nearRadius : Int := 150 * metre
def maxAccuracy : Int := 100 * metre

/-- `domain.Band`. -/
def band (verified : Bool) (accuracy : Int) (pinned : Bool) (distance : Int) : Presence :=
  if ¬ (verified = true ∧ 0 ≤ accuracy ∧ accuracy ≤ maxAccuracy) then .unknown
  else if pinned = false then .noPin
  else if distance < 0 then .unknown
  else if distance ≤ nearRadius + accuracy then .near
  else .far

/-- Nobody is near without a verified position, and never from more than 250 metres. -/
@[rule "B-BR-COIN-03"]
theorem near_needs_a_verified_position_within_250_metres (v p : Bool) (a d : Int) (h : band v a p d = .near) :
    v = true ∧ p = true ∧ a ≤ 100 * metre ∧ d ≤ 250 * metre := by
  unfold band at h
  split at h <;> try contradiction
  split at h <;> try contradiction
  split at h <;> try contradiction
  split at h <;> try contradiction
  rename_i ok pin _ close
  simp at ok pin
  simp only [nearRadius, maxAccuracy, metre] at *
  exact ⟨ok.1, pin, by omega, by omega⟩

/-- A position that proves nothing gives no band that can earn, also at a station without a pin. -/
@[rule "B-BR-COIN-03"]
theorem a_refused_position_is_always_unknown (p : Bool) (a d : Int) (v : Bool)
    (h : v = false ∨ a < 0 ∨ 100 * metre < a) : band v a p d = .unknown := by
  have : ¬ (v = true ∧ 0 ≤ a ∧ a ≤ maxAccuracy) := by
    intro ⟨hv, h0, h1⟩
    rcases h with h | h | h
    · simp [hv] at h
    · omega
    · simp only [maxAccuracy] at h1; omega
  simp only [band, ite_eq_left this]

/-- Going closer to the pin never loses the band. -/
@[rule "B-BR-COIN-03"]
theorem closer_stays_near (v p : Bool) (a d e : Int) (h : band v a p d = .near) (h0 : 0 ≤ e) (closer : e ≤ d) :
    band v a p e = .near := by
  unfold band at *
  split at h <;> try contradiction
  split at h <;> try contradiction
  split at h <;> try contradiction
  split at h <;> try contradiction
  rename_i ok pin _ close
  rw [ite_eq_right ok, ite_eq_right pin, ite_eq_right (by omega), ite_eq_left (by omega)]

/-! ### The amount (B-BR-COIN-08). Ages are seconds before the visit; the owner is reporter 0. -/

/-- The exact price: fuel and unit, payment condition, thousandths of a real. -/
structure Price where
  fuel : Nat
  condition : Nat
  milli : Nat
  deriving DecidableEq, Repr

/-- A validated price that another receipt sent. An age of zero or less is not earlier than the visit. -/
structure Report where
  price : Price
  age : Int
  reporter : Nat
  account : Bool
  photo : Bool
  deriving DecidableEq, Repr

def day : Int := 24 * 3600
def week : Int := 7 * day
def owner : Nat := 0

def Report.today (r : Report) : Bool := decide (0 < r.age) && decide (r.age ≤ day)
def Report.thisWeek (r : Report) : Bool := decide (0 < r.age) && decide (r.age < week)
/-- What the driver typed without a photo. -/
def Report.ownTyped (r : Report) : Bool := decide (r.reporter = owner) && !r.photo

def sameKey (p q : Price) : Bool := decide (p.fuel = q.fuel) && decide (p.condition = q.condition)

/-- The later of two reports; the first one of the list on a tie. -/
def later (seen : Option Report) (r : Report) : Option Report :=
  match seen with
  | none => some r
  | some s => if r.age < s.age then some r else some s

def last (p : Price) (rs : List Report) : Option Report :=
  (rs.filter fun r => decide (0 < r.age) && !r.ownTyped && sameKey r.price p).foldl later none

/-- The second line of the table: a new fuel, or a price that changed. -/
def isNew (rs : List Report) (p : Price) : Bool :=
  !(rs.any fun r => r.today && decide (r.price.fuel = p.fuel)) ||
  ((match last p rs with | some r => decide (r.price.milli ≠ p.milli) | none => false) &&
    !(rs.any fun r => r.today && decide (r.price = p)))

/-- Who reported this price in the last 24 hours. -/
def witnesses (rs : List Report) (p : Price) : List Report := rs.filter fun r => r.today && decide (r.price = p)

/-- `domain.firstConfirmation`. -/
def confirms (rs : List Report) (p : Price) : Bool :=
  match (witnesses rs p).getLast? with
  | none => false
  | some w => (witnesses rs p).all (fun r => decide (r.reporter = w.reporter)) && w.account &&
      decide (w.reporter ≠ owner)

/-- `domain.Amount`. -/
def amount (ps : List Price) (rs : List Report) : Nat :=
  if ps.isEmpty then 0
  else if !(rs.any Report.thisWeek) then 20
  else if ps.any (isNew rs) then 10
  else if ps.any (confirms rs) then 5
  else 0

@[rule "B-BR-COIN-08"]
theorem the_table_has_four_amounts (ps : List Price) (rs : List Report) :
    amount ps rs = 0 ∨ amount ps rs = 5 ∨ amount ps rs = 10 ∨ amount ps rs = 20 := by
  unfold amount; repeat' split
  all_goals simp

/-- The first line needs a station without any price in the last seven days, of any fuel or person. -/
@[rule "B-BR-COIN-08"]
theorem twenty_needs_a_silent_week (ps : List Price) (rs : List Report) (h : amount ps rs = 20) :
    ps ≠ [] ∧ ∀ r ∈ rs, ¬ (0 < r.age ∧ r.age < week) := by
  unfold amount at h
  split at h
  · simp at h
  · split at h
    · rename_i some silent
      refine ⟨by simpa using some, fun r hr ⟨h0, h1⟩ => ?_⟩
      simp only [Bool.not_eq_true', List.any_eq_false] at silent
      exact silent r hr (by simp [Report.thisWeek, h0, h1])
    · repeat' split at h
      all_goals simp at h

/-- A confirmation is paid only when one person reported that price in the last day: another account. -/
@[rule "B-BR-COIN-08"]
theorem five_needs_exactly_one_other_account (ps : List Price) (rs : List Report) (h : amount ps rs = 5) :
    ∃ p ∈ ps, ∃ w ∈ rs, w.today = true ∧ w.price = p ∧ w.account = true ∧ w.reporter ≠ owner ∧
      ∀ r ∈ rs, r.today = true → r.price = p → r.reporter = w.reporter := by
  unfold amount at h
  repeat' split at h
  all_goals try (simp at h; done)
  rename_i conf
  obtain ⟨p, hp, hc⟩ := List.any_eq_true.mp conf
  unfold confirms at hc
  split at hc
  · contradiction
  · rename_i w hw
    have mem : w ∈ witnesses rs p := List.mem_of_getLast? hw
    simp only [witnesses, List.mem_filter, Bool.and_eq_true, decide_eq_true_eq] at mem
    simp only [Bool.and_eq_true, List.all_eq_true, decide_eq_true_eq] at hc
    refine ⟨p, hp, w, mem.1, mem.2.1, mem.2.2, hc.1.2, hc.2, fun r hr ht he => ?_⟩
    exact hc.1.1 r (by simp [witnesses, hr, ht, he])

/-- Going back to a price that anybody reported in the last day is no change. -/
@[rule "B-BR-COIN-08"]
theorem back_to_a_price_of_today_is_no_change (ps : List Price) (rs : List Report)
    (h : ∀ p ∈ ps, ∃ r ∈ rs, r.today = true ∧ r.price = p) : amount ps rs ≤ 5 := by
  unfold amount
  split
  · omega
  · rename_i some
    have notNew : ps.any (isNew rs) = false := by
      simp only [List.any_eq_false]
      intro p hp
      obtain ⟨r, hr, ht, he⟩ := h p hp
      have a : (rs.any fun r => r.today && decide (r.price.fuel = p.fuel)) = true :=
        List.any_eq_true.mpr ⟨r, hr, by simp [ht, he]⟩
      have b : (rs.any fun r => r.today && decide (r.price = p)) = true :=
        List.any_eq_true.mpr ⟨r, hr, by simp [ht, he]⟩
      simp [isNew, a, b]
    have spoken : rs.any Report.thisWeek = true := by
      cases ps with
      | nil => simp at some
      | cons p rest =>
        obtain ⟨r, hr, ht, _⟩ := h p (by simp)
        refine List.any_eq_true.mpr ⟨r, hr, ?_⟩
        have t : 0 < r.age ∧ r.age ≤ day := by simpa [Report.today] using ht
        have : r.age < week := by unfold week; unfold day at t ⊢; omega
        simp [Report.thisWeek, t.1, this]
    simp only [spoken, notNew]
    simp only [Bool.not_true, Bool.false_eq_true, ite_false]
    split <;> omega

/-- What arrives with the visit or after it changes nothing. -/
@[rule "B-BR-COIN-08"]
theorem later_reports_do_not_count (ps : List Price) (before after : List Report) (r : Report) (h : r.age ≤ 0) :
    amount ps (before ++ r :: after) = amount ps (before ++ after) := by
  have g : decide (0 < r.age) = false := by simp; omega
  have t : r.today = false := by simp [Report.today, g]
  have w : r.thisWeek = false := by simp [Report.thisWeek, g]
  have n : isNew (before ++ r :: after) = isNew (before ++ after) := by
    funext p; simp [isNew, last, t, g]
  have c : confirms (before ++ r :: after) = confirms (before ++ after) := by
    funext p; simp [confirms, witnesses, t]
  simp [amount, w, n, c]

/-- A driver gains nothing by typing a price first, whatever the price and the moment. -/
@[rule "B-BR-COIN-08"]
theorem typing_a_price_first_never_pays_more (ps : List Price) (before after : List Report) (r : Report)
    (typed : r.ownTyped = true) : amount ps (before ++ r :: after) ≤ amount ps (before ++ after) := by
  have mine : r.reporter = owner := by
    simp only [Report.ownTyped, Bool.and_eq_true, decide_eq_true_eq] at typed; exact typed.1
  have new_le : ∀ p, isNew (before ++ r :: after) p = true → isNew (before ++ after) p = true := by
    intro p hp
    have l : last p (before ++ r :: after) = last p (before ++ after) := by simp [last, typed]
    simp only [isNew, l, List.any_append, List.any_cons, Bool.or_eq_true, Bool.and_eq_true, Bool.not_eq_true',
      Bool.or_eq_false_iff] at hp ⊢
    rcases hp with hp | ⟨hq, hp⟩
    · exact Or.inl ⟨hp.1, hp.2.2⟩
    · exact Or.inr ⟨hq, hp.1, hp.2.2⟩
  have conf_le : ∀ p, confirms (before ++ r :: after) p = true → confirms (before ++ after) p = true := by
    intro p hp
    by_cases m : (r.today && decide (r.price = p)) = true
    · exfalso
      unfold confirms at hp
      split at hp
      · contradiction
      · simp only [Bool.and_eq_true, List.all_eq_true, decide_eq_true_eq] at hp
        have : r ∈ witnesses (before ++ r :: after) p := by simp [witnesses, m]
        exact hp.2 ((hp.1.1 r this).symm.trans mine)
    · have : witnesses (before ++ r :: after) p = witnesses (before ++ after) p := by simp [witnesses, m]
      simpa [confirms, this] using hp
  have any_le : ∀ f g : Price → Bool, (∀ p, f p = true → g p = true) → ps.any f = true → ps.any g = true := by
    intro f g h hf
    obtain ⟨p, hp, hq⟩ := List.any_eq_true.mp hf
    exact List.any_eq_true.mpr ⟨p, hp, h p hq⟩
  have n := any_le _ _ new_le
  have c := any_le _ _ conf_le
  unfold amount
  by_cases e : ps.isEmpty = true
  · simp [e]
  · by_cases w : (before ++ after).any Report.thisWeek = true
    · have w' : (before ++ r :: after).any Report.thisWeek = true := by
        simp only [List.any_append, List.any_cons, Bool.or_eq_true] at w ⊢
        rcases w with w | w
        · exact Or.inl w
        · exact Or.inr (Or.inr w)
      simp only [e, w, w', Bool.not_true, Bool.false_eq_true, ite_false]
      by_cases a : ps.any (isNew (before ++ r :: after)) = true
      · simp [a, n a]
      · by_cases b : ps.any (confirms (before ++ r :: after)) = true
        · simp only [a, b, c b, Bool.false_eq_true, ite_false, ite_true]; split <;> omega
        · simp only [a, b, Bool.false_eq_true, ite_false]; split <;> omega
    · have t := the_table_has_four_amounts ps (before ++ r :: after)
      unfold amount at t
      simp only [e, w, Bool.false_eq_true, ite_false, Bool.not_false, ite_true] at t ⊢
      omega

/-! ### The settlement (B-BR-COIN-04 to -07, -09, -10) -/

inductive Reason
  | none | priceRemoved | suspended | blocked | ownStation | tooFar | noLocation | recentPrice
  | dailyLimit | stationLimit | weeklyLimit
  deriving DecidableEq, Repr

def Reason.code : Reason → String
  | none => "" | priceRemoved => "price-removed" | suspended => "suspended" | blocked => "blocked"
  | ownStation => "own-station" | tooFar => "too-far" | noLocation => "no-location"
  | recentPrice => "recent-price" | dailyLimit => "daily-limit" | stationLimit => "station-limit"
  | weeklyLimit => "weekly-limit"

inductive Flag | noStationPin | externalCamera | similarPhoto | unusualPrice | newMember | sample
  deriving DecidableEq, Repr

namespace Flag
def all : List Flag := [.noStationPin, .externalCamera, .similarPhoto, .unusualPrice, .newMember, .sample]
def code : Flag → String
  | noStationPin => "no-station-pin" | externalCamera => "external-camera" | similarPhoto => "similar-photo"
  | unusualPrice => "unusual-price" | newMember => "new-member" | sample => "sample"
end Flag

/-- Pending and credited visits that weigh on the limits. -/
structure Usage where
  day : Nat
  stationDay : Nat
  stationWeek : Nat
  weekCoins : Nat
  deriving DecidableEq, Repr

structure Facts where
  presence : Presence
  /-- At least one price is still validated and visible. -/
  priced : Bool
  /-- What the table gives for the prices of the visit. -/
  worth : Nat
  external : Bool
  similar : Bool
  unusual : Bool
  ownStation : Bool
  blocked : Bool
  suspended : Bool
  usage : Usage
  approved : Nat
  sampled : Bool
  deriving Repr

structure Settlement where
  coins : Nat
  reason : Reason
  flags : List Flag
  review : Bool
  deriving DecidableEq, Repr

def flagsOf (f : Facts) : List Flag :=
  (if f.presence = .noPin then [.noStationPin] else []) ++ (if f.external then [.externalCamera] else []) ++
  (if f.similar then [.similarPhoto] else []) ++ (if f.unusual then [.unusualPrice] else [])

def refusal (f : Facts) : Reason :=
  if f.priced = false then .priceRemoved
  else if f.suspended = true then .suspended
  else if f.blocked = true then .blocked
  else if f.ownStation = true then .ownStation
  else if f.presence = .far then .tooFar
  else if f.presence ≠ .near ∧ f.presence ≠ .noPin then .noLocation
  else if f.worth = 0 then .recentPrice
  else if 3 ≤ f.usage.day then .dailyLimit
  else if 1 ≤ f.usage.stationDay ∨ 2 ≤ f.usage.stationWeek then .stationLimit
  else if 100 ≤ f.usage.weekCoins then .weeklyLimit
  else .none

/-- `domain.Settle`. -/
def settle (f : Facts) : Settlement :=
  if refusal f = .none then
    let flags := flagsOf f ++ (if f.approved < 5 then [.newMember] else [])
    let flags := if flags = [] ∧ f.sampled = true then [Flag.sample] else flags
    ⟨min f.worth (100 - f.usage.weekCoins), .none, flags, !flags.isEmpty⟩
  else ⟨0, refusal f, flagsOf f, false⟩

theorem paid_means_no_refusal (f : Facts) (h : 0 < (settle f).coins) : refusal f = .none := by
  unfold settle at h; split at h
  · assumption
  · simp at h

/-- What a visit without a refusal has. -/
theorem open_visit (f : Facts) (h : refusal f = .none) :
    f.priced = true ∧ f.suspended = false ∧ f.blocked = false ∧ f.ownStation = false ∧
    (f.presence = .near ∨ f.presence = .noPin) ∧ 0 < f.worth ∧ f.usage.day < 3 ∧ f.usage.stationDay < 1 ∧
    f.usage.stationWeek < 2 ∧ f.usage.weekCoins < 100 := by
  unfold refusal at h
  repeat (split at h; · simp at h)
  rename_i a b c d e g i j k l
  refine ⟨by simpa using a, by simpa using b, by simpa using c, by simpa using d, ?_, by omega, by omega,
    by omega, by omega, by omega⟩
  by_cases n : f.presence = .near
  · exact Or.inl n
  · exact Or.inr (Classical.byContradiction fun m => g ⟨n, m⟩)

/-- Far from the station, or without a position that proves the place, nothing is paid. -/
@[rule "B-BR-COIN-04"]
theorem pay_needs_the_place_and_a_price (f : Facts) (h : 0 < (settle f).coins) :
    (f.presence = .near ∨ f.presence = .noPin) ∧ f.priced = true := by
  have := open_visit f (paid_means_no_refusal f h); exact ⟨this.2.2.2.2.1, this.1⟩

/-- What the photo or the place leaves in doubt is paid only after a review. -/
@[rule "B-BR-COIN-04" "B-BR-COIN-05" "B-BR-COIN-06"]
theorem doubtful_visits_wait_for_a_person (f : Facts) (h : 0 < (settle f).coins)
    (doubt : f.presence = .noPin ∨ f.external = true ∨ f.similar = true ∨ f.unusual = true) :
    (settle f).review = true := by
  have r := paid_means_no_refusal f h
  have flagged : flagsOf f ≠ [] := by
    unfold flagsOf
    rcases doubt with d | d | d | d <;> simp [d]
  simp [settle, r, flagged]

/-- A similar photo or an unusual price never refuses the visit nor changes its amount. -/
@[rule "B-BR-COIN-05" "B-BR-COIN-06"]
theorem a_doubt_never_changes_the_amount (f : Facts) (similar unusual external : Bool) :
    (settle { f with similar, unusual, external }).coins = (settle f).coins ∧
    (settle { f with similar, unusual, external }).reason = (settle f).reason := by
  have : refusal { f with similar, unusual, external } = refusal f := rfl
  unfold settle; rw [this]; split <;> simp_all

/-- The representative of a station, a suspended and a blocked driver earn nothing there. -/
@[rule "B-BR-COIN-07"]
theorem own_station_suspended_or_blocked_earns_nothing (f : Facts)
    (h : f.ownStation = true ∨ f.suspended = true ∨ f.blocked = true) : (settle f).coins = 0 := by
  apply Classical.byContradiction; intro c
  have o := open_visit f (paid_means_no_refusal f (by omega))
  rcases h with h | h | h <;> simp_all

/-- A zero always says why, and a paid visit has no reason against it. -/
@[rule "B-BR-COIN-08"]
theorem zero_has_a_reason (f : Facts) : (settle f).coins = 0 ↔ (settle f).reason ≠ .none := by
  constructor
  · intro h r
    have ok : refusal f = .none := by
      unfold settle at r; split at r
      · assumption
      · exact r
    have o := open_visit f ok
    simp only [settle, ok, ite_true] at h
    omega
  · intro h
    unfold settle at h ⊢; split
    · rename_i ok; simp [ok] at h
    · rfl

/-- A limit cuts and never adds. -/
@[rule "B-BR-COIN-08" "B-BR-COIN-09"]
theorem never_more_than_the_table (f : Facts) : (settle f).coins ≤ f.worth := by
  unfold settle; split
  · exact Nat.min_le_left _ _
  · exact Nat.zero_le _

/-- One paid visit of an account in one week. -/
structure Paid where
  day : Nat
  station : Nat
  coins : Nat

/-- The usage that the server counts under the account lock. -/
def usageOf (h : List Paid) (day station : Nat) : Usage where
  day := h.countP fun v => v.day = day
  stationDay := h.countP fun v => v.day = day ∧ v.station = station
  stationWeek := h.countP fun v => v.station = station
  weekCoins := (h.map Paid.coins).sum

def Facts.weigh (f : Facts) (usage : Usage) : Facts := { f with usage }

theorem the_week_cuts (f : Facts) : (settle f).coins ≤ 100 - f.usage.weekCoins := by
  unfold settle; split
  · exact Nat.min_le_right _ _
  · exact Nat.zero_le _

/-- One more visit of the week, with any facts; only the usage is not free. -/
def visit (h : List Paid) (v : Nat × Nat × Facts) : List Paid :=
  if (settle (v.2.2.weigh (usageOf h v.1 v.2.1))).coins = 0 then h
  else ⟨v.1, v.2.1, (settle (v.2.2.weigh (usageOf h v.1 v.2.1))).coins⟩ :: h

/-- The limits of B-BR-COIN-09 on what an account was paid in one week. -/
def WithinLimits (h : List Paid) : Prop :=
  (h.map Paid.coins).sum ≤ 100 ∧ (∀ d, (h.countP fun v => v.day = d) ≤ 3) ∧
  (∀ d s, (h.countP fun v => v.day = d ∧ v.station = s) ≤ 1) ∧ (∀ s, (h.countP fun v => v.station = s) ≤ 2)

theorem one_visit_keeps_the_limits (h : List Paid) (v : Nat × Nat × Facts) (w : WithinLimits h) :
    WithinLimits (visit h v) := by
  obtain ⟨coins, days, stationDays, stations⟩ := w
  unfold visit
  split
  · exact ⟨coins, days, stationDays, stations⟩
  · rename_i paid
    have o := open_visit _ (paid_means_no_refusal (v.2.2.weigh (usageOf h v.1 v.2.1)) (by omega))
    have c := the_week_cuts (v.2.2.weigh (usageOf h v.1 v.2.1))
    simp only [Facts.weigh, usageOf] at o
    obtain ⟨_, _, _, _, _, _, d, sd, sw, _⟩ := o
    refine ⟨?_, fun x => ?_, fun x s => ?_, fun s => ?_⟩
    · have u : (v.2.2.weigh (usageOf h v.1 v.2.1)).usage.weekCoins = (h.map Paid.coins).sum := rfl
      rw [u] at c
      simp only [List.map_cons, List.sum_cons]; omega
    · simp only [List.countP_cons]
      by_cases e : v.1 = x
      · subst e; simp; omega
      · simp [e]; exact days x
    · simp only [List.countP_cons]
      by_cases e : v.1 = x ∧ v.2.1 = s
      · obtain ⟨e, e'⟩ := e; subst e; subst e'; simp at sd ⊢; simpa using sd
      · have := stationDays x s
        simp only [e, decide_false, Bool.false_eq_true, ite_false]; simpa using this
    · simp only [List.countP_cons]
      by_cases e : v.2.1 = s
      · subst e; simp; omega
      · simp [e]; exact stations s

/-- However many visits a week brings, in any order, no limit is passed. -/
@[rule "B-BR-COIN-09"]
theorem no_number_of_visits_passes_a_limit (vs : List (Nat × Nat × Facts)) : WithinLimits (vs.foldl visit []) := by
  suffices ∀ h, WithinLimits h → WithinLimits (vs.foldl visit h) from this [] (by simp [WithinLimits])
  induction vs with
  | nil => exact fun _ w => w
  | cons v rest ih => exact fun h w => ih _ (one_visit_keeps_the_limits h v w)

/-- A visit that would earn is looked at while the account is new, and when the draw takes it. -/
@[rule "B-BR-COIN-10"]
theorem new_members_and_the_sample_are_reviewed (f : Facts) (h : 0 < (settle f).coins)
    (who : f.approved < 5 ∨ f.sampled = true) : (settle f).review = true := by
  have r := paid_means_no_refusal f h
  by_cases e : flagsOf f ++ (if f.approved < 5 then [Flag.newMember] else []) = []
  · rcases who with n | s
    · simp [n] at e
    · simp only [settle, r, ite_true, e, s, and_self, List.isEmpty_cons, Bool.not_false]
  · simp only [settle, r, ite_true, e, false_and, ite_false]
    simpa using e

/-- Nobody else is reviewed: a known member without a flag and outside the draw is not. -/
@[rule "B-BR-COIN-10"]
theorem a_review_has_a_cause (f : Facts) (h : (settle f).review = true) :
    f.approved < 5 ∨ f.sampled = true ∨ f.presence = .noPin ∨ f.external = true ∨ f.similar = true ∨
      f.unusual = true := by
  apply Classical.byContradiction; intro c
  simp only [not_or, Bool.not_eq_true] at c
  obtain ⟨a, b, d, e, g, i⟩ := c
  have : flagsOf f = [] := by simp [flagsOf, d, e, g, i]
  unfold settle at h
  split at h
  · simp [this, b] at h
  · simp at h

/-! ### Cases for the code -/

def bandCases : Array Json :=
  ([true, false].flatMap fun (v : Bool) => [true, false].flatMap fun (p : Bool) =>
    [-1, 0, 40, 399, 400, 401].flatMap fun (a : Int) =>
      [-1, 0, 600 + a - 1, 600 + a, 600 + a + 1, 360000].map fun (d : Int) =>
        vector (Json.mkObj [("verified", v), ("accuracy", toJson a), ("pinned", p), ("distance", toJson d)])
          (band v a p d).code).toArray

/-- One report as numbers: fuel, condition, thousandths, age, reporter, account, photo. -/
def Report.row (r : Report) : Json :=
  toJson [(r.price.fuel : Int), r.price.condition, r.price.milli, r.age, r.reporter, r.account.toNat, r.photo.toNat]

def amountCase (ps : List Price) (rs : List Report) : Json :=
  vector (Json.mkObj [("prices", toJson (ps.map fun p => [p.fuel, p.condition, p.milli])),
    ("reports", toJson (rs.map Report.row))]) (toJson (amount ps rs))

def amountCases : Array Json :=
  let p : Price := ⟨0, 0, 5990⟩
  let ages : List Int := [-1, 0, 1, 3600, day - 1, day, day + 1, week - 1, week, week + 1]
  let people : List (Nat × Bool × Bool) :=
    [(0, true, true), (0, true, false), (1, true, true), (1, true, false), (2, false, true)]
  let prices : List Price := [p, ⟨0, 0, 5980⟩, ⟨0, 1, 5990⟩, ⟨1, 0, 5990⟩, ⟨2, 0, 3990⟩]
  let one := ages.flatMap fun a => prices.flatMap fun q => people.map fun w =>
    amountCase [p] [⟨q, a, w.1, w.2.1, w.2.2⟩]
  let two := [(3600, 7200), (7200, 3600), (day, day + 1), (day + 1, 60)].flatMap fun (ages : Int × Int) =>
    [(p, p), (p, (⟨0, 0, 5980⟩ : Price)), ((⟨0, 0, 5980⟩ : Price), p)].flatMap fun (q : Price × Price) =>
      [((1, true, true), (1, true, true)), ((1, true, true), (2, false, true)), ((0, true, false), (1, true, true)),
        ((1, true, true), (3, true, false)), ((0, true, true), (1, true, true))].map
        fun (w : (Nat × Bool × Bool) × (Nat × Bool × Bool)) =>
          amountCase [p] [⟨q.1, ages.1, w.1.1, w.1.2.1, w.1.2.2⟩, ⟨q.2, ages.2, w.2.1, w.2.2.1, w.2.2.2⟩]
  let many := [amountCase [] [], amountCase [p] [], amountCase [] [⟨p, 60, 1, true, true⟩],
    amountCase [p, ⟨2, 0, 3990⟩] [⟨p, 60, 1, true, true⟩, ⟨⟨2, 0, 3980⟩, 60, 1, true, true⟩],
    amountCase [p, ⟨2, 0, 3990⟩] [⟨p, 60, 1, true, true⟩, ⟨⟨2, 0, 3990⟩, 60, 0, true, true⟩],
    amountCase [⟨2, 0, 3990⟩, p] [⟨p, 60, 1, true, true⟩, ⟨⟨2, 0, 3990⟩, 60, 0, true, true⟩]]
  (many ++ one ++ two).toArray

def Facts.json (f : Facts) : Json := Json.mkObj
  [("presence", f.presence.code), ("priced", f.priced), ("worth", toJson f.worth), ("external", f.external),
    ("similar", f.similar), ("unusual", f.unusual), ("own", f.ownStation), ("blocked", f.blocked),
    ("suspended", f.suspended), ("approved", toJson f.approved), ("sampled", f.sampled),
    ("usage", toJson [f.usage.day, f.usage.stationDay, f.usage.stationWeek, f.usage.weekCoins])]

def settleCase (f : Facts) : Json :=
  let s := settle f
  vector f.json (Json.mkObj [("coins", toJson s.coins), ("reason", s.reason.code),
    ("flags", toJson (s.flags.map Flag.code)), ("review", s.review)])

def settleCases : Array Json :=
  let base : Facts := ⟨.near, true, 20, false, false, false, false, false, false, ⟨0, 0, 0, 0⟩, 5, false⟩
  let bools := [false, true]
  let places := Presence.all.flatMap fun p => bools.flatMap fun a => bools.flatMap fun b => bools.map fun c =>
    settleCase { base with presence := p, ownStation := a, blocked := b, suspended := c }
  let flags := [Presence.near, .noPin, .far].flatMap fun p => bools.flatMap fun a => bools.flatMap fun b =>
    bools.flatMap fun c => bools.flatMap fun s => [4, 5].map fun n =>
      settleCase { base with presence := p, external := a, similar := b, unusual := c, sampled := s, approved := n }
  let limits := [0, 5, 10, 20].flatMap fun w =>
    [⟨2, 0, 0, 0⟩, ⟨3, 0, 0, 0⟩, ⟨4, 0, 0, 0⟩, ⟨1, 1, 1, 20⟩, ⟨0, 0, 1, 20⟩, ⟨0, 0, 2, 40⟩, ⟨0, 0, 0, 80⟩,
      ⟨0, 0, 0, 81⟩, ⟨0, 0, 0, 90⟩, ⟨0, 0, 0, 95⟩, ⟨0, 0, 0, 99⟩, ⟨0, 0, 0, 100⟩, ⟨0, 0, 0, 120⟩,
      ⟨3, 1, 2, 100⟩].map fun (u : Usage) =>
      settleCase { base with worth := w, usage := u }
  let unpriced := [Presence.near, .far, .noPin].map fun p =>
    settleCase { base with presence := p, priced := false, worth := 0, suspended := true }
  (places ++ flags ++ limits ++ unpriced).toArray

def vectors : List Vectors :=
  [ ⟨"coins/presence-band", ["B-BR-COIN-03"], bandCases⟩,
    ⟨"coins/visit-amount", ["B-BR-COIN-08"], amountCases⟩,
    ⟨"coins/visit-settlement", ["B-BR-COIN-04", "B-BR-COIN-05", "B-BR-COIN-06", "B-BR-COIN-07", "B-BR-COIN-09",
      "B-BR-COIN-10"], settleCases⟩ ]

end Abastevo.CoinsVisit
