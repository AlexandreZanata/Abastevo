import Abastevo.Kernel.Contract

/-! Abastevo Coins: the exchange of coins for Premium days (`docs/product/community/coins.md`, B-BR-COIN-15, -16).
Times are seconds. -/

namespace Abastevo.CoinsExchange

open Lean

def days (n : Int) : Int := n * 24 * 3600

/-- The offer `premium-7d` of the policy `coins-v1`. -/
def price : Nat := 100
def offerTime : Int := days 7
def bank : Int := days 31

/-- What the server reads under the account lock. -/
structure Facts where
  balance : Nat
  created : Option Int
  visits : Nat
  creditedDays : Nat
  suspended : Bool
  /-- A store, the web, the team or an ad gives Premium now. -/
  otherPremium : Bool
  /-- Where the coin-earned time ends. -/
  coinUntil : Option Int
  deriving Repr

inductive Answer | ok | suspended | first | balance | premiumActive | bankFull
  deriving DecidableEq, Repr

def Answer.code : Answer → String
  | ok => "ok" | suspended => "suspended" | first => "first-exchange" | balance => "insufficient-balance"
  | premiumActive => "premium-active" | bankFull => "premium-bank-full"

/-- The later of now and an end, if there is one. -/
def laterOf (now : Int) (stop : Option Int) : Int :=
  match stop with
  | none => now
  | some e => if now < e then e else now

def firstReady (f : Facts) (now : Int) : Bool :=
  (match f.created with | none => false | some c => decide (c + days 14 ≤ now)) &&
    decide (5 ≤ f.visits) && decide (3 ≤ f.creditedDays)

/-- `domain.Offer.Admit`. -/
def admit (f : Facts) (now : Int) : Answer :=
  if f.suspended = true then .suspended
  else if firstReady f now = false then .first
  else if f.balance < price then .balance
  else if f.otherPremium = true then .premiumActive
  else if now + bank < laterOf now f.coinUntil + offerTime then .bankFull
  else .ok

inductive Extended | invalid | full | until (stop : Int)
  deriving DecidableEq, Repr

/-- `ExtendCoinEnd` of the subscription module, which owns the time and knows nothing of coins. -/
def extend (current : Option Int) (now duration limit : Int) : Extended :=
  if duration ≤ 0 ∨ limit < duration then .invalid
  else if now + limit < laterOf now current + duration then .full
  else .until (laterOf now current + duration)

/-- An exchange needs an old account, five visits on three days, the whole price and no other Premium. -/
@[rule "B-BR-COIN-15"]
theorem an_exchange_needs_every_condition (f : Facts) (now : Int) (h : admit f now = .ok) :
    f.suspended = false ∧ (∃ c, f.created = some c ∧ c + 14 * 86400 ≤ now) ∧ 5 ≤ f.visits ∧ 3 ≤ f.creditedDays ∧
    100 ≤ f.balance := by
  unfold admit at h
  repeat (split at h; · simp at h)
  rename_i a b c _ _
  have r : firstReady f now = true := by simpa using b
  unfold firstReady at r
  refine ⟨by simpa using a, ?_, ?_⟩
  · cases k : f.created with
    | none => simp [k] at r
    | some x =>
      simp [k, days] at r
      have old := of_decide_eq_true r.1.1
      exact ⟨x, rfl, by omega⟩
  · simp only [Bool.and_eq_true, decide_eq_true_eq] at r
    exact ⟨r.1.2, r.2, by unfold price at c; omega⟩

/-- Coins are not spent on days that the driver already has from another source. -/
@[rule "B-BR-COIN-16"]
theorem no_exchange_during_another_premium (f : Facts) (now : Int) (p : f.otherPremium = true) :
    admit f now ≠ .ok := by
  intro h; unfold admit at h
  repeat (split at h; · simp at h)
  contradiction

/-- Coins are never taken without the days: what the coins module admits, the Premium module gives, in full. -/
@[rule "B-BR-COIN-16"]
theorem an_admitted_exchange_gives_seven_whole_days (f : Facts) (now : Int) (h : admit f now = .ok) :
    extend f.coinUntil now offerTime bank = .until (laterOf now f.coinUntil + 7 * 86400) := by
  unfold admit at h
  repeat (split at h; · simp at h)
  rename_i room
  have v : ¬ (offerTime ≤ 0 ∨ bank < offerTime) := by simp only [offerTime, bank, days]; omega
  simp only [extend, ite_eq_right v, ite_eq_right room]
  simp only [offerTime, days]; congr 1

/-- New time never shortens what is there, starts now at the earliest and stays within the bank. -/
@[rule "B-BR-COIN-16"]
theorem new_time_is_added_and_bounded (current : Option Int) (now duration limit stop : Int)
    (h : extend current now duration limit = .until stop) :
    now + duration ≤ stop ∧ stop ≤ now + limit ∧ ∀ e, current = some e → e + duration ≤ stop := by
  unfold extend at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · simp only [Extended.until.injEq] at h
      refine ⟨?_, by omega, fun e he => ?_⟩
      · unfold laterOf at h; repeat' split at h
        all_goals omega
      · subst he; simp only [laterOf] at h; split at h <;> omega

/-! ### Many commands on one account -/

structure Wallet where
  balance : Nat
  coinUntil : Option Int
  /-- Days of Premium given since the start. -/
  given : Nat
  spent : Nat
  /-- The operations that have a ledger entry. -/
  finished : List Nat

/-- One signed command: its operation, its moment and what the server reads about the account then. -/
structure Command where
  operation : Nat
  now : Int
  facts : Facts

/-- `Store.Redeem`: a finished operation answers its first result and changes nothing. -/
def redeem (w : Wallet) (c : Command) : Wallet :=
  if c.operation ∈ w.finished then w
  else if admit { c.facts with balance := w.balance, coinUntil := w.coinUntil } c.now = .ok then
    match extend w.coinUntil c.now offerTime bank with
    | .until stop => ⟨w.balance - price, some stop, w.given + 7, w.spent + price, c.operation :: w.finished⟩
    | _ => w
  else w

/-- What one command does: nothing, or 100 coins for 7 days. -/
theorem one_command (w : Wallet) (c : Command) : redeem w c = w ∨
    (c.operation ∉ w.finished ∧ price ≤ w.balance ∧ ∃ stop, redeem w c =
      ⟨w.balance - price, some stop, w.given + 7, w.spent + price, c.operation :: w.finished⟩) := by
  unfold redeem
  split
  · exact Or.inl rfl
  · rename_i fresh
    split
    · rename_i ok
      have g := an_admitted_exchange_gives_seven_whole_days _ _ ok
      have n := (an_exchange_needs_every_condition _ _ ok).2.2.2.2
      simp only at g n
      rw [g]
      exact Or.inr ⟨fresh, n, _, rfl⟩
    · exact Or.inl rfl

/-- However many commands arrive, no coin is lost or made, the balance never goes below zero, and every
100 coins gave 7 days. -/
@[rule "B-BR-COIN-16"]
theorem coins_become_days_and_nothing_else (cs : List Command) (w : Wallet) :
    (cs.foldl redeem w).balance + (cs.foldl redeem w).spent = w.balance + w.spent ∧
    100 * (cs.foldl redeem w).given + 7 * w.spent = 100 * w.given + 7 * (cs.foldl redeem w).spent := by
  induction cs generalizing w with
  | nil => exact ⟨rfl, rfl⟩
  | cons c rest ih =>
    rw [List.foldl_cons]
    rcases one_command w c with e | ⟨_, n, stop, e⟩
    · rw [e]; exact ih w
    · have := ih (redeem w c)
      rw [e] at this ⊢
      simp only [price] at this n ⊢
      omega

/-- The same command sent twice has the effect of one. -/
@[rule "B-BR-COIN-16"]
theorem repeating_a_command_changes_nothing (w : Wallet) (c : Command) :
    redeem (redeem w c) c = redeem w c := by
  rcases one_command w c with e | ⟨_, _, stop, e⟩
  · rw [e, e]
  · rw [e]; simp [redeem]

/-! ### Cases for the code -/

def admitCase (f : Facts) (now : Int) : Json :=
  vector (Json.mkObj [("balance", toJson f.balance), ("created", toJson f.created), ("visits", toJson f.visits),
    ("days", toJson f.creditedDays), ("suspended", f.suspended), ("other_premium", f.otherPremium),
    ("coin_until", toJson f.coinUntil), ("now", toJson now)]) (admit f now).code

def admitCases : Array Json :=
  let now := days 100
  let base : Facts := ⟨100, some (now - days 14), 5, 3, false, false, none⟩
  let bools := [false, true]
  let ages := [none, some (now - days 14 - 1), some (now - days 14), some (now - days 14 + 1), some now].flatMap
    fun (c : Option Int) => [4, 5, 6].flatMap fun v => [2, 3].map fun d =>
      admitCase { base with created := c, visits := v, creditedDays := d } now
  let ends : List (Option Int) := [none, some (now - 1), some now, some (now + 1), some (now + days 24 - 1),
    some (now + days 24), some (now + days 24 + 1), some (now + days 31)]
  let wallets := [0, 99, 100, 101].flatMap fun b => ends.flatMap fun e => bools.flatMap fun s => bools.map fun p =>
    admitCase { base with balance := b, coinUntil := e, suspended := s, otherPremium := p } now
  (ages ++ wallets).toArray

/-- The answer is the error and the new end. -/
def extendCases : Array Json :=
  let now := days 100
  ([none, some (now - days 3), some now, some (now + 1), some (now + days 24), some (now + days 24 + 1),
      some (now + days 40)].flatMap fun (c : Option Int) =>
    [-1, 0, 1, days 7, days 31, days 31 + 1].flatMap fun (d : Int) => [days 7, days 31].map fun (l : Int) =>
      vector (Json.mkObj [("current", toJson c), ("now", toJson now), ("duration", toJson d), ("bank", toJson l)])
        (match extend c now d l with
          | .invalid => toJson ("invalid", (0 : Int)) | .full => toJson ("full", (0 : Int))
          | .until stop => toJson ("", stop))).toArray

def vectors : List Vectors :=
  [ ⟨"coins/exchange-admission", ["B-BR-COIN-15", "B-BR-COIN-16"], admitCases⟩,
    ⟨"coins/coin-time", ["B-BR-COIN-16"], extendCases⟩ ]

end Abastevo.CoinsExchange
