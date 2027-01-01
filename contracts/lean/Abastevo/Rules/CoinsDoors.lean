import Abastevo.Rules.CoinsVisit

/-! The switches of Abastevo Coins and of the rewarded ads: what still runs when one is off, and what each request
needs before the database is asked (`docs/product/community/coins.md`, B-BR-COIN-01, -03, -19;
`docs/product/payments/rewarded-ads.md`, B-BR-ADS-02, -05, -11). -/

namespace Abastevo.CoinsDoors

open Lean CoinsVisit

/-! ### The service of the program -/

inductive Who | nobody | session | signed
  deriving DecidableEq, Repr

inductive Action
  | wallet | ledger | visits | join | leave | guardian | redeem
  | record | postponed | decide | suspend | settle | release | forget
  deriving DecidableEq, Repr

namespace Action
def all : List Action := [.wallet, .ledger, .visits, .join, .leave, .guardian, .redeem, .record, .postponed, .decide,
  .suspend, .settle, .release, .forget]
def code : Action → String
  | wallet => "wallet" | ledger => "ledger" | visits => "visits" | join => "join" | leave => "leave"
  | guardian => "guardian" | redeem => "redeem" | record => "record" | postponed => "postponed"
  | decide => "decide" | suspend => "suspend" | settle => "settle" | release => "release" | forget => "forget"
end Action

structure Program where
  store : Bool
  enabled : Bool
  /-- A version of the terms is configured. -/
  terms : Bool
  deriving Repr

/-- `Service.On`. -/
def Program.on (p : Program) : Bool := p.enabled && p.store && p.terms

/-- The version that the phone sends when it joins. -/
inductive Version | current | old | malformed
  deriving DecidableEq, Repr

inductive Answer | unauthorized | invalid | unavailable | off | outdated | nothing | stored
  deriving DecidableEq, Repr

def Answer.code : Answer → String
  | unauthorized => "unauthorized" | invalid => "invalid" | unavailable => "unavailable" | off => "off"
  | outdated => "outdated" | nothing => "nothing" | stored => "stored"

/-- The use cases of `coins/application.Service` up to the moment when the store is asked. -/
def answer (p : Program) (a : Action) (who : Who) (good : Bool) (v : Version) : Answer :=
  match a with
  | .wallet => if who = .nobody then .unauthorized else if p.store = false then .unavailable else .stored
  | .ledger | .visits =>
    if who = .nobody then .unauthorized else if good = false then .invalid
    else if p.store = false then .unavailable else .stored
  | .leave | .guardian => if who ≠ .signed then .unauthorized else if p.store = false then .unavailable else .stored
  | .join =>
    if who ≠ .signed then .unauthorized else if good = false ∨ v = .malformed then .invalid
    else if p.on = false then .off else if v = .old then .outdated else .stored
  | .redeem =>
    if who ≠ .signed then .unauthorized else if good = false then .invalid
    else if p.on = false then .off else .stored
  | .record => if p.on = false then .nothing else if good = false then .invalid else .stored
  | .postponed | .decide | .suspend | .settle | .release | .forget =>
    if p.store = false then .unavailable else if good = false then .invalid else .stored

/-- While the program is off nobody joins, nothing is exchanged and no visit is created. -/
@[rule "B-BR-COIN-19"]
theorem nothing_new_starts_while_the_program_is_off (p : Program) (off : p.on = false) (who : Who) (good : Bool)
    (v : Version) : answer p .join who good v ≠ .stored ∧ answer p .redeem who good v ≠ .stored ∧
      answer p .record who good v = .nothing := by
  refine ⟨?_, ?_, by simp [answer, off]⟩ <;> simp only [answer, off] <;> repeat' split
  all_goals simp_all

/-- Every other action answers the same with the program on or off: reading, leaving, deciding, crediting and
forgetting what was already made. -/
@[rule "B-BR-COIN-19" "B-BR-COIN-01"]
theorem what_was_made_still_finishes (a : Action) (h : a ≠ .join ∧ a ≠ .redeem ∧ a ≠ .record) (store e f t u : Bool)
    (who : Who) (good : Bool) (v : Version) :
    answer ⟨store, e, t⟩ a who good v = answer ⟨store, f, u⟩ a who good v := by
  cases a <;> simp_all [answer]

/-- An account joins only by its own signed command and with the version of the terms that is in force. -/
@[rule "B-BR-COIN-01"]
theorem joining_is_a_signed_choice_of_the_terms_in_force (p : Program) (who : Who) (good : Bool) (v : Version) :
    answer p .join who good v = .stored ↔ who = .signed ∧ good = true ∧ v = .current ∧ p.on = true := by
  simp only [answer]
  repeat' split
  all_goals (cases v <;> simp_all)

/-! ### The location of a photo receipt -/

inductive Measure | absent | fails | noPin | metres (quarters : Int)
  deriving DecidableEq, Repr

structure Receipt where
  /-- What the receipt keeps; none keeps nothing. -/
  band : Option Presence
  failed : Bool
  /-- The distance to the station was measured. -/
  measured : Bool
  deriving DecidableEq, Repr

/-- `Service.Presence`. `joined` is none when the membership cannot be read. -/
def receipt (p : Program) (ids : Bool) (joined : Option Bool) (verified : Bool) (accuracy : Int) (m : Measure) :
    Receipt :=
  if p.on = false then ⟨none, false, false⟩
  else if ids = false then ⟨none, true, false⟩
  else match joined with
  | none => ⟨none, true, false⟩
  | some false => ⟨none, false, false⟩
  | some true =>
    if ¬ (verified = true ∧ 0 ≤ accuracy ∧ accuracy ≤ maxAccuracy) then ⟨some .unknown, false, false⟩
    else match m with
    | .absent => ⟨some .unknown, true, false⟩
    | .fails => ⟨some .unknown, true, true⟩
    | .noPin => ⟨some (band verified accuracy false 0), false, true⟩
    | .metres d => ⟨some (band verified accuracy true d), false, true⟩

/-- No band is stored and no location is looked at while the program is off or for who did not join or left. -/
@[rule "B-BR-COIN-19" "B-BR-COIN-01"]
theorem no_location_check_without_the_program_or_the_choice (p : Program) (ids : Bool) (joined : Option Bool)
    (verified : Bool) (accuracy : Int) (m : Measure) (h : p.on = false ∨ joined ≠ some true) :
    (receipt p ids joined verified accuracy m).band = none ∧
    (receipt p ids joined verified accuracy m).measured = false := by
  unfold receipt
  split
  · exact ⟨rfl, rfl⟩
  · rename_i on
    split
    · exact ⟨rfl, rfl⟩
    · rcases h with h | h
      · exact absurd h on
      · split
        · exact ⟨rfl, rfl⟩
        · exact ⟨rfl, rfl⟩
        · exact absurd rfl h

/-- A failure never puts a driver near the station. -/
@[rule "B-BR-COIN-03"]
theorem a_failure_is_never_near (p : Program) (ids : Bool) (joined : Option Bool) (verified : Bool) (accuracy : Int)
    (m : Measure) (h : (receipt p ids joined verified accuracy m).failed = true) :
    (receipt p ids joined verified accuracy m).band ≠ some .near := by
  unfold receipt at h ⊢
  repeat' split
  all_goals simp_all

/-! ### The callback of AdMob -/

inductive Unit_ | android | iphone | other
  deriving DecidableEq, Repr

def Unit_.code : Unit_ → String | android => "android" | iphone => "iphone" | other => "other"

inductive Signature | keysMissing | bad | good
  deriving DecidableEq, Repr

def Signature.code : Signature → String | keysMissing => "keys-missing" | bad => "bad" | good => "good"

structure Callback where
  /-- The channel has its unit, its rule and its keys. -/
  configured : Bool
  /-- The iPhone app has a unit of its own. -/
  iphone : Bool
  signature : Signature
  unit : Unit_
  ticket : Bool
  transaction : Bool
  /-- What the store decides about this ticket and transaction; none is a failure of the database. -/
  store : Option String
  deriving Repr

structure Reply where
  status : Nat
  outcome : String
  /-- The store was asked to credit. -/
  asked : Bool
  deriving DecidableEq, Repr

/-- The callback is about a unit of this configuration. -/
abbrev Callback.ours (c : Callback) : Prop := c.unit = .android ∨ (c.unit = .iphone ∧ c.iphone = true)

/-- `AdRewards.Callback` with the status that the route gives to it. -/
def reply (c : Callback) : Reply :=
  if c.configured = false then ⟨503, "", false⟩
  else match c.signature with
  | .keysMissing => ⟨503, "", false⟩
  | .bad => ⟨400, "", false⟩
  | .good =>
    if ¬ c.ours then ⟨200, "wrong-unit", false⟩
    else if c.ticket = false ∨ c.transaction = false then ⟨200, "no-ticket", false⟩
    else match c.store with
    | none => ⟨503, "", true⟩
    | some outcome => ⟨200, outcome, true⟩

/-- A credit is asked for only when the channel is configured, the signature of AdMob is good, the unit is ours and a
ticket and a transaction are named. -/
@[rule "B-BR-ADS-02" "B-BR-ADS-11"]
theorem only_a_verified_callback_can_credit (c : Callback) (h : (reply c).asked = true) :
    c.configured = true ∧ c.signature = .good ∧ c.ours ∧
    c.ticket = true ∧ c.transaction = true := by
  unfold reply at h
  split at h
  · contradiction
  · rename_i on
    split at h
    · contradiction
    · contradiction
    · rename_i sign
      split at h
      · contradiction
      · rename_i unit
        split at h
        · contradiction
        · rename_i named
          simp only [not_or, Bool.not_eq_false] at on named
          exact ⟨on, sign, Decidable.not_not.mp unit, named⟩

/-- Every callback that AdMob really signed gets 200, credited or not, unless something of ours is off or fails; a bad
signature gets 400. -/
@[rule "B-BR-ADS-05"]
theorem admob_repeats_only_what_can_still_change (c : Callback) :
    ((reply c).status = 200 ∨ (reply c).status = 400 ∨ (reply c).status = 503) ∧
    ((reply c).status = 400 ↔ c.configured = true ∧ c.signature = .bad) ∧
    ((reply c).status = 503 → c.configured = false ∨ c.signature = .keysMissing ∨ c.store = none) := by
  unfold reply; repeat' split
  all_goals simp_all

/-! ### Cases for the code -/

def Who.code : Who → String | .nobody => "nobody" | .session => "session" | .signed => "signed"
def Version.code : Version → String | .current => "current" | .old => "old" | .malformed => "malformed"
def Measure.code : Measure → String
  | .absent => "absent" | .fails => "fails" | .noPin => "no-pin" | .metres _ => "metres"

def programJson (p : Program) (rest : List (String × Json)) : Json :=
  Json.mkObj ([("store", toJson p.store), ("enabled", toJson p.enabled), ("terms", toJson p.terms)] ++ rest)

def programs : List Program :=
  [⟨true, true, true⟩, ⟨true, false, true⟩, ⟨true, true, false⟩, ⟨false, true, true⟩, ⟨false, false, true⟩]

def doorCase (p : Program) (a : Action) (w : Who) (good : Bool) (v : Version) : Json :=
  vector (programJson p [("action", a.code), ("who", w.code), ("good", good), ("version", v.code)])
    (answer p a w good v).code

def doorCases : Array Json :=
  (programs.flatMap fun p => Action.all.flatMap fun a =>
    [Who.nobody, .session, .signed].map (doorCase p a · true .current) ++ [doorCase p a .signed false .current] ++
      (if a = .join then [doorCase p a .signed true .old, doorCase p a .signed true .malformed] else [])).toArray

def receiptCase (p : Program) (ids : Bool) (joined : Option Bool) (verified : Bool) (accuracy : Int) (m : Measure) :
    Json :=
  let r := receipt p ids joined verified accuracy m
  vector (programJson p [("ids", ids), ("joined", toJson joined), ("verified", verified),
      ("accuracy", toJson accuracy), ("measure", m.code),
      ("distance", match m with | .metres d => toJson d | _ => toJson (0 : Int))])
    (Json.mkObj [("band", (r.band.map Presence.code).getD ""), ("failed", r.failed), ("measured", r.measured)])

def receiptCases : Array Json :=
  let measures := [Measure.absent, .fails, .noPin, .metres 0, .metres 640, .metres 641, .metres (-1)]
  let doors := programs.flatMap fun p => [true, false].flatMap fun ids => [none, some false, some true].flatMap fun j =>
    [receiptCase p ids j true 40 (.metres 80), receiptCase p ids j true 40 .fails]
  let places := measures.flatMap fun m => [(true, (40 : Int)), (false, 40), (true, 400), (true, 401), (true, -1)].map
    fun (v, a) => receiptCase ⟨true, true, true⟩ true (some true) v a m
  (doors ++ places).toArray

def callbackCases : Array Json :=
  let stores := [none, some "credited", some "duplicate", some "expired"]
  ([true, false].flatMap fun on => [true, false].flatMap fun phone =>
    [Signature.keysMissing, .bad, .good].flatMap fun s => [Unit_.android, .iphone, .other].flatMap fun u =>
      ([(true, true), (false, true), (true, false)].flatMap fun (t, x) =>
        (if s = .good ∧ t = true ∧ x = true then stores else [some "credited"]).map fun o =>
          let c : Callback := ⟨on, phone, s, u, t, x, o⟩
          let r := reply c
          vector (Json.mkObj [("configured", on), ("iphone", phone), ("signature", s.code), ("unit", u.code),
              ("ticket", t), ("transaction", x), ("store", toJson o)])
            (Json.mkObj [("status", r.status), ("outcome", r.outcome), ("asked", r.asked)]))).toArray

def vectors : List Vectors :=
  [ ⟨"coins/program-door", ["B-BR-COIN-01", "B-BR-COIN-19"], doorCases⟩,
    ⟨"coins/presence-door", ["B-BR-COIN-01", "B-BR-COIN-03", "B-BR-COIN-19"], receiptCases⟩,
    ⟨"coins/ad-callback", ["B-BR-ADS-02", "B-BR-ADS-05", "B-BR-ADS-11"], callbackCases⟩ ]

end Abastevo.CoinsDoors
