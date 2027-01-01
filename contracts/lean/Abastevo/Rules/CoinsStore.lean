import Abastevo.Kernel.Contract

/-! Store channels: who may be offered and may send a purchase, and the retries of the acknowledgement
(`docs/product/payments/store-billing.md`, B-BR-STORE-08, -10, -11, -14, -16). -/

namespace Abastevo.CoinsStore

open Lean

/-! ### Acknowledgement (B-BR-STORE-08). Times are minutes. -/

/-- `AcknowledgementRetryDelay`: the wait after the attempt with this number, counted from 1. -/
def delay : Nat → Nat
  | 0 => 1
  | 1 => 1
  | n + 2 => min 60 (2 * delay (n + 1))

/-- When the attempt number k + 1 starts, counted from the first one. -/
def moment : Nat → Nat
  | 0 => 0
  | k + 1 => moment k + delay (k + 1)

/-- `AcknowledgementAttempts`. -/
def attempts : Nat := 80

theorem delay_bounds (n : Nat) : 1 ≤ delay n ∧ delay n ≤ 60 := by
  induction n using delay.induct with
  | case1 => simp [delay]
  | case2 => simp [delay]
  | case3 n ih => simp only [delay]; omega

/-- The first wait is one minute, each one doubles the one before, and none is longer than an hour. -/
@[rule "B-BR-STORE-08"]
theorem the_wait_doubles_up_to_an_hour (n : Nat) : delay (n + 1) = min 60 (2 ^ n) := by
  induction n with
  | zero => simp [delay]
  | succ n ih => simp only [delay, ih, Nat.pow_succ]; omega

/-- Google refunds after three days without an answer: at any minute of them, another attempt comes in an hour. -/
@[rule "B-BR-STORE-08"]
theorem no_hour_of_the_three_days_passes_without_an_attempt (minute : Nat) (h : minute < 3 * 24 * 60) :
    ∃ k, k < attempts ∧ minute < moment k ∧ moment k ≤ minute + 60 := by
  have step : ∀ k, minute < moment k → ∃ j, j ≤ k ∧ minute < moment j ∧ moment j ≤ minute + 60 := by
    intro k
    induction k with
    | zero => intro q; simp [moment] at q
    | succ k ih =>
      intro q
      by_cases c : minute < moment k
      · obtain ⟨j, a, b⟩ := ih c
        exact ⟨j, by omega, b⟩
      · have := (delay_bounds (k + 1)).2
        exact ⟨k + 1, by omega, q, by simp only [moment]; omega⟩
  have last : 3 * 24 * 60 ≤ moment (attempts - 1) := by decide
  obtain ⟨j, a, b⟩ := step (attempts - 1) (by omega)
  exact ⟨j, by simp only [attempts] at a ⊢; omega, b⟩

/-! ### The channel -/

inductive Shop | play | apple
  deriving DecidableEq, Repr

inductive Mode | test | production | other
  deriving DecidableEq, Repr

/-- What the server configuration gives to one store. -/
structure Channel where
  shop : Shop
  mode : Mode
  provider : Bool
  tokens : Bool
  binding : Bool
  package : Bool
  products : Nat
  deriving Repr

/-- One signed-in account, as this store sees it. -/
structure Account where
  valid : Bool
  /-- On the list of Google Play license testers. -/
  tester : Bool
  /-- On the App Store review list. -/
  reviewer : Bool
  /-- The secret key gives this account a binding. -/
  bound : Bool
  deriving Repr

/-- `Service.Configured`. -/
def configured (c : Channel) : Bool :=
  c.provider && c.tokens && c.binding && decide (c.mode ≠ .other) && c.package

/-- `Service.allowsOwnerCommands`. -/
def serves (c : Channel) (a : Account) : Bool :=
  if c.shop ≠ .play ∨ c.mode ≠ .test then true else a.tester

/-- `Service.PublicOffer`: what everybody may read. -/
def publicOffer (c : Channel) : Bool :=
  if configured c = false ∨ c.products = 0 ∨ (c.shop = .play ∧ c.mode = .test) then false else true

/-- `Service.Offer`: what the owner may buy, with the binding. -/
def ownerOffer (c : Channel) (a : Account) : Bool :=
  if configured c = false ∨ c.products = 0 ∨ a.valid = false ∨ serves c a = false then false else a.bound

inductive Answer
  | unauthorized | invalid | unavailable | denied
  /-- The store is asked, and may look in its sandbox. -/
  | asked (sandbox : Bool)
  deriving DecidableEq, Repr

/-- The start of `Service.Admit`: what must hold before the store is asked about a purchase. -/
def purchase (c : Channel) (a : Account) (wellFormed thisShop : Bool) : Answer :=
  if a.valid = false then .unauthorized
  else if wellFormed = false ∨ thisShop = false then .invalid
  else if configured c = false then .unavailable
  else if serves c a = false then .denied
  else .asked a.reviewer

/-- A channel that misses a credential offers nothing and asks no store. -/
@[rule "B-BR-STORE-10"]
theorem an_incomplete_channel_is_closed (c : Channel) (a : Account) (w t : Bool) (h : c.provider = false ∨
    c.tokens = false ∨ c.binding = false ∨ c.package = false ∨ c.mode = .other) :
    publicOffer c = false ∧ ownerOffer c a = false ∧ ∀ s, purchase c a w t ≠ .asked s := by
  have k : configured c = false := by unfold configured; rcases h with h | h | h | h | h <;> simp [h]
  refine ⟨by simp [publicOffer, k], by simp [ownerOffer, k], fun s => ?_⟩
  unfold purchase; repeat' split
  all_goals simp_all

/-- Whoever sees an offer, sees it from a store with every credential and with something to sell. -/
@[rule "B-BR-STORE-10"]
theorem an_offer_needs_credentials_and_a_catalog (c : Channel) (a : Account)
    (h : publicOffer c = true ∨ ownerOffer c a = true) :
    configured c = true ∧ 0 < c.products := by
  unfold publicOffer ownerOffer at h
  repeat' split at h
  all_goals simp_all
  all_goals omega

/-- In the test mode Google Play exists for the listed accounts only: nobody else sees an offer or gets a purchase
checked, and an empty list closes it for all. -/
@[rule "B-BR-STORE-11"]
theorem play_tests_are_for_the_listed_accounts (c : Channel) (a : Account) (p : c.shop = .play) (m : c.mode = .test)
    (l : a.tester = false) (w t : Bool) :
    publicOffer c = false ∧ ownerOffer c a = false ∧ ∀ s, purchase c a w t ≠ .asked s := by
  have k : serves c a = false := by simp [serves, p, m, l]
  refine ⟨by simp [publicOffer, p, m], by simp [ownerOffer, k], fun s => ?_⟩
  unfold purchase; repeat' split
  all_goals simp_all

/-- What everybody reads is what every signed-in account can buy: no price is shown and then refused. -/
@[rule "B-BR-STORE-14"]
theorem the_public_plans_are_for_everyone (c : Channel) (h : publicOffer c = true) (a : Account)
    (v : a.valid = true) (b : a.bound = true) : ownerOffer c a = true := by
  unfold publicOffer at h
  split at h
  · contradiction
  · rename_i n
    simp only [not_or, not_and] at n
    have s : serves c a = true := by
      unfold serves
      by_cases p : c.shop = .play
      · simp [n.2.2 p]
      · simp [p]
    simp [ownerOffer, n.1, n.2.1, v, s, b]

/-- Only a store that sells to a limited list has an offer that the public page does not show. -/
@[rule "B-BR-STORE-14"]
theorem only_a_test_offer_is_not_public (c : Channel) (a : Account) (h : ownerOffer c a = true)
    (p : publicOffer c = false) : c.shop = .play ∧ c.mode = .test ∧ a.tester = true := by
  unfold ownerOffer at h
  split at h
  · contradiction
  · rename_i n
    simp only [not_or] at n
    have t : c.shop = .play ∧ c.mode = .test := by
      by_cases q : c.shop = .play ∧ c.mode = .test
      · exact q
      · simp [publicOffer, n.1, n.2.1, q] at p
    refine ⟨t.1, t.2, ?_⟩
    have := n.2.2.2
    simpa [serves, t.1, t.2] using this

/-- The review list opens the sandbox and closes nothing else: every signed-in account has its purchase checked. -/
@[rule "B-BR-STORE-16"]
theorem the_review_list_decides_only_the_sandbox (c : Channel) (a : Account) (s : c.shop = .apple)
    (k : configured c = true) (v : a.valid = true) : purchase c a true true = .asked a.reviewer := by
  simp [purchase, v, k, serves, s]

/-! ### Cases for the code -/

def retryCases : Array Json :=
  ([1, 2, 3, 4, 5, 6, 7, 8, 9, 40, 79, 80, 81].map fun n =>
    vector (toJson n) (toJson [delay n, moment (n - 1)])).toArray

def Answer.json : Answer → Json
  | .unauthorized => "unauthorized" | .invalid => "invalid" | .unavailable => "unavailable" | .denied => "denied"
  | .asked s => if s then "asked with the sandbox" else "asked"

def channelCase (c : Channel) (a : Account) (w t : Bool) : Json :=
  vector (Json.mkObj [("apple", decide (c.shop = .apple)),
      ("mode", match c.mode with | .test => "test" | .production => "production" | .other => "staging"),
      ("provider", c.provider), ("tokens", c.tokens), ("binding", c.binding), ("package", c.package),
      ("products", toJson c.products), ("valid", a.valid), ("tester", a.tester), ("reviewer", a.reviewer),
      ("bound", a.bound), ("well_formed", w), ("this_shop", t)])
    (Json.mkObj [("public", publicOffer c), ("owner", ownerOffer c a), ("purchase", (purchase c a w t).json)])

def channelCases : Array Json :=
  let bools := [false, true]
  let shops := [Shop.play, .apple]
  let modes := [Mode.test, .production, .other]
  let full (s : Shop) (m : Mode) : Channel := ⟨s, m, true, true, true, true, 2⟩
  let me : Account := ⟨true, true, true, true⟩
  let lists := shops.flatMap fun s => modes.flatMap fun m => [0, 2].flatMap fun n => bools.flatMap fun t =>
    bools.flatMap fun r => bools.map fun v =>
      channelCase { full s m with products := n } { me with tester := t, reviewer := r, valid := v } true true
  let parts := shops.flatMap fun s => [Mode.test, .production].flatMap fun m =>
    [{ full s m with provider := false }, { full s m with tokens := false }, { full s m with binding := false },
      { full s m with package := false }].map fun c => channelCase c { me with bound := c.binding } true true
  let rest := shops.flatMap fun s => [Mode.test, .production].flatMap fun m =>
    [channelCase (full s m) { me with bound := false } true true, channelCase (full s m) me false true,
      channelCase (full s m) me true false, channelCase { full s m with provider := false } me false false,
      channelCase (full s m) { me with valid := false, tester := false } false true]
  (lists ++ parts ++ rest).toArray

def vectors : List Vectors :=
  [ ⟨"coins/acknowledgement-retry", ["B-BR-STORE-08"], retryCases⟩,
    ⟨"coins/store-channel", ["B-BR-STORE-10", "B-BR-STORE-11", "B-BR-STORE-14", "B-BR-STORE-16"], channelCases⟩ ]

end Abastevo.CoinsStore
