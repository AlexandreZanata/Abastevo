import Abastevo.Kernel.Contract

/-! Access: the live authority of a person over a station (`docs/enterprise/permissions.md`, BR-AUTH-015).

`AccessCatalog` proves that every right of a station role owes a live authority. This file is about the function that
says whether there is one. -/

namespace Abastevo.AccessStation

open Lean

inductive Status | active | suspended | revoked | expired
  deriving DecidableEq, Repr

/-- One stored authority. Times are seconds; zero in `until_` means that it has no end. -/
structure Authority where
  status : Status := .active
  since : Nat := 100
  until_ : Nat := 0
  /-- The company that ran the station when the authority was given. -/
  operator : Nat := 1
  scopes : List String := []
  deriving DecidableEq, Repr

/-- The query `ActiveGrant`. It is SQL: the cases give its answer and do not compare it. -/
def Authority.live (a : Authority) (now : Nat) : Bool :=
  a.status == .active && decide (a.since ≤ now) && (a.until_ == 0 || decide (now < a.until_))

inductive Answer | ok | none_ | accountGone | operatorChanged
  deriving DecidableEq, Repr

def Answer.code : Answer → String
  | ok => "OK" | none_ => "NONE" | accountGone => "ACCOUNT_GONE" | operatorChanged => "OPERATOR_CHANGED"

/-- `StationAuthority.StationGrantTx` and `liveGrant`. The operator zero is a station that nobody runs now. -/
def decide_ (found : Option Authority) (accountLive : Bool) (operator : Nat) (scope : String) : Answer :=
  match found with
  | none => .none_
  | some a =>
    if accountLive = false then .accountGone
    else if operator = 0 ∨ operator ≠ a.operator then .operatorChanged
    else if a.scopes.contains scope then .ok else .none_

/-- One request at this moment. -/
def ask (stored : Option Authority) (accountLive : Bool) (operator : Nat) (scope : String) (now : Nat) : Answer :=
  decide_ (stored.filter (·.live now)) accountLive operator scope

/-- A station right is given only under an authority that is live now, to an account that is live now, for the company
that runs the station now, and for that right by name. -/
@[rule "BR-AUTH-015"]
theorem a_station_right_needs_a_live_authority (stored : Option Authority) (accountLive : Bool) (operator now : Nat)
    (scope : String) (h : ask stored accountLive operator scope now = .ok) :
    ∃ a, stored = some a ∧ a.status = .active ∧ a.since ≤ now ∧ (a.until_ = 0 ∨ now < a.until_)
      ∧ accountLive = true ∧ operator = a.operator ∧ scope ∈ a.scopes := by
  cases stored with
  | none => simp [ask, decide_] at h
  | some a =>
    cases alive : a.live now with
    | false => simp [ask, decide_, Option.filter, alive] at h
    | true =>
      simp only [ask, decide_, Option.filter, alive, ↓reduceIte] at h
      repeat (split at h; · simp at h)
      split at h
      · rename_i account same has
        simp only [Authority.live, Bool.and_eq_true, Bool.or_eq_true, beq_iff_eq, decide_eq_true_eq] at alive
        exact ⟨a, rfl, alive.1.1, alive.1.2, alive.2, by simpa using account, by omega, by simpa using has⟩
      · simp at h

/-- A suspended, revoked or expired authority denies every right, whatever it named before. -/
@[rule "BR-AUTH-015"]
theorem a_stopped_authority_denies_every_right (a : Authority) (accountLive : Bool) (operator now : Nat)
    (scope : String) (stopped : a.status ≠ .active ∨ (a.until_ ≠ 0 ∧ a.until_ ≤ now)) :
    ask (some a) accountLive operator scope now ≠ .ok := by
  intro h
  obtain ⟨_, same, active, _, window, _⟩ := a_station_right_needs_a_live_authority _ _ _ _ _ h
  cases same
  rcases stopped with s | s
  · exact s active
  · omega

def cases : Array Json := Id.run do
  let mut out := #[]
  for found in [true, false] do
    for accountLive in [true, false] do
      for operator in [0, 1, 2] do
        for scopes in [[], ["agreement.manage"], ["price.publish", "redemption.confirm"],
            ["agreement.manage", "redemption.confirm"]] do
          for scope in ["agreement.manage", "redemption.confirm"] do
            out := out.push (vector (Json.mkObj [("found", found), ("accountLive", accountLive), ("given", 1),
                ("operator", (operator : Nat)), ("scopes", Json.arr (scopes.map Json.str).toArray), ("scope", scope)])
              (decide_ (if found then some { scopes } else none) accountLive operator scope).code)
  return out

def vectors : List Vectors := [⟨"access/station-authority", ["BR-AUTH-015"], cases⟩]

end Abastevo.AccessStation
