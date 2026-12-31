import Abastevo.Kernel.Contract

/-! Rewarded ads: amount, limits, tickets and offer (`docs/product/payments/rewarded-ads.md`). Times are seconds. -/

namespace Abastevo.CoinsAds

open Lean

/-- The rule of the server configuration. -/
structure Policy where
  minutes : Nat
  daily : Nat
  bankDays : Nat
  deriving Repr

def Policy.reward (p : Policy) : Int := p.minutes * 60
def Policy.bank (p : Policy) : Int := p.bankDays * 86400

/-- `AdRewardPolicy.Valid`. -/
def Policy.valid (p : Policy) : Bool :=
  decide (1 ≤ p.minutes) && decide (p.minutes ≤ 1440) && decide (1 ≤ p.daily) && decide (p.daily ≤ 48) &&
    decide (1 ≤ p.bankDays) && decide (p.bankDays ≤ 31) && decide (p.reward ≤ p.bank)

/-- What the store of the server reads for one account under its lock. -/
structure Ledger where
  creditedToday : Nat
  openTickets : Nat
  lastHour : Nat
  earned : Option Int
  deriving Repr

inductive Reason | ok | dailyLimit | bankFull | busy | off
  deriving DecidableEq, Repr

def Reason.code : Reason → String
  | ok => "ok" | dailyLimit => "daily-limit" | bankFull => "bank-full" | busy => "busy" | off => "off"

/-- The later of now and the earned end. -/
def start (earned : Option Int) (now : Int) : Int :=
  match earned with
  | none => now
  | some e => if now < e then e else now

/-- `AdRewardPolicy.Admission`: may a new ticket be issued? -/
def admission (p : Policy) (l : Ledger) (now : Int) : Reason :=
  if p.daily ≤ l.creditedToday then .dailyLimit
  else if 2 ≤ l.openTickets ∨ 20 ≤ l.lastHour ∨ p.daily ≤ l.creditedToday + l.openTickets then .busy
  else if now + p.bank < start l.earned now + (l.openTickets + 1) * p.reward then .bankFull
  else .ok

/-- `AdRewardPolicy.Credit`: the new earned end and the whole minutes of one verified ad, or a refusal. -/
def credit (p : Policy) (l : Ledger) (now : Int) : Except Reason (Int × Int) :=
  if p.daily ≤ l.creditedToday then .error .dailyLimit
  else
    let minutes := min p.reward (now + p.bank - start l.earned now) / 60
    if minutes < 1 then .error .bankFull else .ok (start l.earned now + minutes * 60, minutes)

/-- A credit is whole minutes of one ad at most, starts where the earned time ends and never passes the bank. -/
@[rule "B-BR-ADS-03"]
theorem a_credit_is_bounded (p : Policy) (l : Ledger) (now stop minutes : Int)
    (h : credit p l now = .ok (stop, minutes)) :
    1 ≤ minutes ∧ minutes ≤ p.minutes ∧ stop = start l.earned now + minutes * 60 ∧ stop ≤ now + p.bank ∧
    now < stop ∧ l.creditedToday < p.daily := by
  unfold credit at h
  split at h
  · contradiction
  · simp only at h
    split at h
    · contradiction
    · injection h with h
      injection h with a b
      have s : now ≤ start l.earned now := by unfold start; repeat' split
                                              all_goals omega
      rename_i few whole
      simp only [Policy.reward] at a b whole
      omega

/-- Time that was earned before is never lost by a new credit. -/
@[rule "B-BR-ADS-03"]
theorem a_credit_never_shortens (p : Policy) (l : Ledger) (now stop minutes e : Int)
    (h : credit p l now = .ok (stop, minutes)) (was : l.earned = some e) : e < stop := by
  have k := a_credit_is_bounded p l now stop minutes h
  have : e ≤ start l.earned now := by rw [was]; simp only [start]; split <;> omega
  omega

/-- A ticket is issued only when nothing can spoil it: after every other open ticket was credited, and at any later
moment of the same day, its ad still earns the whole time that the offer named. -/
@[rule "B-BR-ADS-03" "B-BR-ADS-07"]
theorem an_issued_ticket_earns_what_was_offered (p : Policy) (l after : Ledger) (now later : Int)
    (ok : admission p l now = .ok) (t : now ≤ later) (whole : 1 ≤ p.minutes)
    (others : after.creditedToday ≤ l.creditedToday + l.openTickets)
    (time : start after.earned now ≤ start l.earned now + l.openTickets * p.reward) :
    credit p after later = .ok (start after.earned later + p.minutes * 60, p.minutes) := by
  unfold admission at ok
  repeat (split at ok; · contradiction)
  rename_i a b c
  have e : (l.openTickets + 1 : Int) * p.reward = l.openTickets * p.reward + p.reward := by
    rw [Int.add_mul, Int.one_mul]
  rw [e] at c
  have s : start after.earned later - later ≤ start after.earned now - now := by
    unfold start; repeat' split
    all_goals omega
  have m : min p.reward (later + p.bank - start after.earned later) / 60 = p.minutes := by
    have : p.reward ≤ later + p.bank - start after.earned later := by omega
    rw [Int.min_eq_left this]; simp only [Policy.reward]; omega
  have d : ¬ p.daily ≤ after.creditedToday := by omega
  unfold credit
  rw [ite_eq_right d]
  simp only [m]
  have : ¬ (p.minutes : Int) < 1 := by omega
  rw [ite_eq_right this]

/-- An account that never watched an ad can start with every valid rule. -/
@[rule "B-BR-ADS-03"]
theorem a_new_account_can_start (p : Policy) (now : Int) (v : p.valid = true) :
    admission p ⟨0, 0, 0, none⟩ now = .ok := by
  simp only [Policy.valid, Bool.and_eq_true, decide_eq_true_eq] at v
  have a : ¬ p.daily ≤ 0 := by omega
  have b : ¬ now + p.bank < now + p.reward := by omega
  simp [admission, start, a, b]

/-- No account holds more than two open tickets, or gets more than twenty in an hour. -/
@[rule "B-BR-ADS-04"]
theorem tickets_are_few (p : Policy) (l : Ledger) (now : Int) (ok : admission p l now = .ok) :
    l.openTickets + 1 ≤ 2 ∧ l.lastHour + 1 ≤ 20 := by
  unfold admission at ok
  repeat (split at ok; · contradiction)
  omega

/-! ### One day of one account -/

structure Day where
  ledger : Ledger
  minutes : Int

/-- A verified ad arrives at `now`. -/
def watch (p : Policy) (d : Day) (now : Int) : Day :=
  match credit p d.ledger now with
  | .error _ => d
  | .ok (stop, m) => ⟨{ d.ledger with creditedToday := d.ledger.creditedToday + 1, earned := some stop }, d.minutes + m⟩

/-- However many verified ads arrive in a day, they earn the daily limit at most. -/
@[rule "B-BR-ADS-03"]
theorem no_day_earns_more_than_the_limit (p : Policy) (ads : List Int) (d : Day)
    (c : d.ledger.creditedToday ≤ p.daily) (m : d.minutes ≤ d.ledger.creditedToday * p.minutes) :
    (ads.foldl (watch p) d).ledger.creditedToday ≤ p.daily ∧
    (ads.foldl (watch p) d).minutes ≤ p.daily * p.minutes := by
  induction ads generalizing d with
  | nil =>
    refine ⟨c, Int.le_trans m ?_⟩
    exact Int.mul_le_mul_of_nonneg_right (by simpa using c) (by omega)
  | cons now rest ih =>
    rw [List.foldl_cons]
    cases k : credit p d.ledger now with
    | error e =>
      have : watch p d now = d := by simp [watch, k]
      rw [this]; exact ih d c m
    | ok r =>
      obtain ⟨stop, n⟩ := r
      have b := a_credit_is_bounded p d.ledger now stop n k
      have : watch p d now = ⟨{ d.ledger with creditedToday := d.ledger.creditedToday + 1, earned := some stop },
        d.minutes + n⟩ := by simp [watch, k]
      rw [this]
      refine ih _ (by simp only; omega) ?_
      simp only
      have e : ((d.ledger.creditedToday + 1 : Nat) : Int) * p.minutes =
          d.ledger.creditedToday * p.minutes + p.minutes := by
        rw [Int.natCast_add, Int.add_mul]; simp
      omega

/-! ### The calendar of the limit: Brasília is three hours behind UTC -/

def day (now : Int) : Int := (now - 10800) / 86400
/-- `AdDay` gives the day and the moment when the next one starts. -/
def reset (now : Int) : Int := (day now + 1) * 86400 + 10800

/-- The count starts again exactly at the moment that the offer names, within the next 24 hours. -/
@[rule "B-BR-ADS-03" "B-BR-ADS-07"]
theorem the_count_restarts_when_the_offer_says (now t : Int) (h : now ≤ t) :
    now < reset now ∧ reset now ≤ now + 86400 ∧ (day t = day now ↔ t < reset now) := by
  unfold reset day; omega

/-! ### The offer and the ticket -/

structure Offer where
  enabled : Bool
  can : Bool
  reason : Reason
  earned : Option Int

/-- `AdRewardPolicy.Offer`. -/
def offer (p : Policy) (l : Ledger) (now : Int) (enabled : Bool) : Offer :=
  let shown := match l.earned with | none => none | some e => if now < e then some e else none
  if enabled then ⟨true, decide (admission p l now = .ok), admission p l now, shown⟩ else ⟨false, false, .off, shown⟩

/-- The offer invites to an ad exactly when the channel is on and a ticket would be issued, and never shows an end that
passed. -/
@[rule "B-BR-ADS-07" "B-BR-ADS-11"]
theorem the_offer_tells_the_truth (p : Policy) (l : Ledger) (now : Int) (on : Bool) :
    ((offer p l now on).can = true ↔ on = true ∧ admission p l now = .ok) ∧
    ∀ e, (offer p l now on).earned = some e → now < e ∧ l.earned = some e := by
  constructor
  · cases on <;> simp [offer]
  · intro e h
    have : (match l.earned with | none => none | some e => if now < e then some e else none) = some e := by
      cases on <;> simpa [offer] using h
    cases k : l.earned with
    | none => simp [k] at this
    | some x =>
      simp only [k] at this
      split at this
      · injection this with this; subst this; exact ⟨by assumption, rfl⟩
      · contradiction

inductive Stored | openState | credited | refused | other
  deriving DecidableEq, Repr

def Stored.code : Stored → String
  | openState => "open" | credited => "credited" | refused => "refused" | other => "unexpected"

/-- `AdTicketRecord.View`: the state and the minutes that the owner sees. -/
def view (state : Stored) (stop : Int) (minutes : Nat) (now : Int) : String × Nat :=
  match state with
  | .credited => ("credited", minutes)
  | .openState => if stop ≤ now then ("expired", 0) else ("open", 0)
  | _ => ("refused", 0)

/-- Minutes are shown only for a ticket that was credited, and a ticket is open for its time only. -/
@[rule "B-BR-ADS-04" "B-BR-ADS-07"]
theorem a_ticket_promises_nothing_before_the_credit (state : Stored) (stop : Int) (minutes : Nat) (now : Int) :
    (0 < (view state stop minutes now).2 → state = .credited) ∧
    ((view state stop minutes now).1 = "open" → state = .openState ∧ now < stop) := by
  cases state <;> simp only [view]
  · split <;> simp; omega
  all_goals simp

/-! ### Cases for the code -/

def policyJson (p : Policy) : Json := toJson [p.minutes, p.daily, p.bankDays]

def offerCase (p : Policy) (l : Ledger) (now : Int) (on : Bool) : Json :=
  let o := offer p l now on
  let c := match credit p l now with
    | .error r => Json.mkObj [("reason", r.code), ("stop", Json.null), ("minutes", toJson (0 : Int))]
    | .ok (stop, m) => Json.mkObj [("reason", "ok"), ("stop", toJson stop), ("minutes", toJson m)]
  vector (Json.mkObj [("policy", policyJson p), ("credited", toJson l.creditedToday), ("open", toJson l.openTickets),
      ("hour", toJson l.lastHour), ("earned", toJson l.earned), ("now", toJson now), ("on", on)])
    (Json.mkObj [("can", o.can), ("reason", o.reason.code), ("earned", toJson o.earned), ("credit", c)])

def offerCases : Array Json :=
  let now : Int := 1000000
  let main : Policy := ⟨360, 4, 7⟩
  let bank := now + main.bank
  let ends : List (Option Int) := [none, some (now - 5), some now, some (now + 1), some (bank - 2 * main.reward),
    some (bank - 2 * main.reward + 1), some (bank - main.reward), some (bank - main.reward + 1), some (bank - 5430),
    some (bank - 60), some (bank - 59), some bank, some (bank + 7)]
  let time := ends.flatMap fun e => [0, 1].flatMap fun o => [0, 3].map fun c => offerCase main ⟨c, o, 0, e⟩ now true
  let counts := [0, 1, 2, 3, 4, 5].flatMap fun c => [0, 1, 2, 3].flatMap fun o => [0, 19, 20].map fun h =>
    offerCase main ⟨c, o, h, some (now + 60)⟩ now true
  let off := [0, 4].flatMap fun c => [none, some (now + 9)].map fun e => offerCase main ⟨c, 0, 0, e⟩ now false
  let others := [(⟨1440, 1, 1⟩ : Policy), ⟨60, 24, 7⟩, ⟨1, 48, 31⟩].flatMap fun p => [0, 1, 23, 47].flatMap fun c =>
    [none, some (now + p.bank - p.reward), some (now + p.bank - p.reward + 1)].map fun e =>
      offerCase p ⟨c, 0, 0, e⟩ now true
  (time ++ counts ++ off ++ others).toArray

def policyCases : Array Json :=
  ([(⟨360, 4, 7⟩ : Policy), ⟨0, 4, 7⟩, ⟨1, 4, 7⟩, ⟨1440, 4, 7⟩, ⟨1441, 4, 7⟩, ⟨360, 0, 7⟩, ⟨360, 1, 7⟩, ⟨360, 48, 7⟩,
      ⟨360, 49, 7⟩, ⟨360, 4, 0⟩, ⟨360, 4, 1⟩, ⟨360, 4, 31⟩, ⟨360, 4, 32⟩, ⟨1440, 1, 1⟩].map fun p =>
    vector (policyJson p) p.valid).toArray

/-- 1 797 649 200 is a midnight of Brasília in December 2026. -/
def dayCases : Array Json :=
  ([0, 1, 10799, 10800, 43200, 86399, 86400, 86401, 1209599, 1209600].map fun (t : Int) =>
    let now := 1797649200 + t
    vector (toJson now) (toJson [day now, reset now])).toArray

def ticketCases : Array Json :=
  ([Stored.openState, .credited, .refused, .other].flatMap fun s => [99, 100, 101].flatMap fun (now : Int) =>
    [0, 90].map fun m => vector (Json.mkObj [("state", s.code), ("stop", toJson (100 : Int)), ("minutes", toJson m),
      ("now", toJson now)]) (toJson (view s 100 m now))).toArray

def vectors : List Vectors :=
  [ ⟨"coins/ad-offer", ["B-BR-ADS-03", "B-BR-ADS-04", "B-BR-ADS-07", "B-BR-ADS-11"], offerCases⟩,
    ⟨"coins/ad-policy", ["B-BR-ADS-03"], policyCases⟩,
    ⟨"coins/ad-day", ["B-BR-ADS-03", "B-BR-ADS-07"], dayCases⟩,
    ⟨"coins/ad-ticket", ["B-BR-ADS-04", "B-BR-ADS-07"], ticketCases⟩ ]

end Abastevo.CoinsAds
