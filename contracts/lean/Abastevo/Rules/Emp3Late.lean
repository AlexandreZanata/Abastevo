import Abastevo.Rules.Emp0Organization

/-! Work that arrives after the access of its author ended, or after the company lost a part of the product
(`docs/enterprise/contract.md`, B-BR-EMP-303, 309 and 311). Times are seconds. -/

namespace Abastevo.Emp3Late

open Lean

/-! ### After the end of an access (B-BR-EMP-303) -/

inductive End | membership | device
  deriving DecidableEq

def End.code : End → String | membership => "MEMBERSHIP" | device => "DEVICE"

structure Evidence where
  end_ : End
  endedAt : Nat
  /-- The window of the settings that were in force at the end. -/
  days : Int := 15
  revision : Int := 1

inductive Late | holdClaim | holdDeclared | ended | closed
  deriving DecidableEq

def Late.code : Late → String
  | holdClaim => "HOLD_CLAIM" | holdDeclared => "HOLD_DECLARED" | ended => "ENDED" | closed => "CLOSED"

def Late.holds : Late → Bool | .holdClaim | .holdDeclared => true | _ => false

def day : Nat := 86400

/-- `application.DecideLate`; none when the evidence itself cannot be true. -/
def late (e : Evidence) (declared claimed : Option Nat) (received : Nat) : Option Late :=
  if e.days < 0 ∨ 60 < e.days ∨ e.revision < 0 then none
  else match declared with
    | none => none
    | some declared =>
      if received < e.endedAt then none
      else if e.endedAt + e.days.toNat * day < received then some .closed
      else if claimed.any (fun c => decide (c < e.endedAt)) = true then some .holdClaim
      else if declared < e.endedAt then some .holdDeclared
      else some .ended

/-- What the device is told. -/
def answer (e : Evidence) : Late → String × String
  | .closed => ("REJECTED", "INTAKE_WINDOW_CLOSED")
  | .holdClaim | .holdDeclared => ("ACCEPTED_FOR_REVIEW", "ACCESS_ENDED_BEFORE_RECEIPT")
  | .ended => ("REJECTED", match e.end_ with | .device => "DEVICE_REVOKED" | .membership => "MEMBERSHIP_ENDED")

/-- The evidence of a decision: a window of 0 to 60 days and a receipt that is not before the end. -/
def Evidence.fits (e : Evidence) (received : Nat) : Prop :=
  0 ≤ e.days ∧ e.days ≤ 60 ∧ 0 ≤ e.revision ∧ e.endedAt ≤ received

theorem known_iff (claimed : Option Nat) (end_ : Nat) :
    claimed.any (fun c => decide (c < end_)) = true ↔ ∃ c, claimed = some c ∧ c < end_ := by
  cases claimed <;> simp

/-- Late work waits for a person exactly when it arrives inside the window, its last second included, and it is from
before the end: the server had already met it then, or the device says so. Everything else is refused for good. -/
@[rule "B-BR-EMP-303"]
theorem late_work_waits_only_inside_the_window_and_from_before_the_end (e : Evidence) (declared received : Nat)
    (claimed : Option Nat) (fits : e.fits received) :
    ∃ d, late e (some declared) claimed received = some d ∧
      (d = .closed ↔ e.endedAt + e.days.toNat * 86400 < received) ∧
      (d.holds = true ↔ received ≤ e.endedAt + e.days.toNat * 86400 ∧
        ((∃ c, claimed = some c ∧ c < e.endedAt) ∨ declared < e.endedAt)) := by
  obtain ⟨a, b, c, r⟩ := fits
  have day_ : day = 86400 := rfl
  simp only [late, day_]
  rw [ite_eq_right (by omega), ite_eq_right (by omega)]
  by_cases past : e.endedAt + e.days.toNat * 86400 < received
  · refine ⟨.closed, by simp [past], by simp [past], ?_⟩
    simp only [Late.holds, Bool.false_eq_true, false_iff]; omega
  · by_cases known : claimed.any (fun c => decide (c < e.endedAt)) = true
    · have := (known_iff claimed e.endedAt).mp known
      refine ⟨.holdClaim, by simp [past, known], by simp [past], ?_⟩
      simp only [Late.holds, true_iff]; exact ⟨by omega, .inl this⟩
    · have no := mt (known_iff claimed e.endedAt).mpr known
      by_cases early : declared < e.endedAt
      · refine ⟨.holdDeclared, by simp [past, known, early], by simp [past], ?_⟩
        simp only [Late.holds, true_iff]; exact ⟨by omega, .inr early⟩
      · refine ⟨.ended, by simp [past, known, early], by simp [past], ?_⟩
        simp only [Late.holds, Bool.false_eq_true, no, early, or_self, and_false]

/-- What the device declares never moves the window and never decides when the server already met the work; its only
effect is to let a person look at work that would be refused. -/
@[rule "B-BR-EMP-303" "B-BR-EMP-311"]
theorem the_device_clock_only_asks_for_a_look (e : Evidence) (one other received : Nat) (claimed : Option Nat)
    (differ : late e (some one) claimed received ≠ late e (some other) claimed received) :
    (late e (some one) claimed received = some .holdDeclared ∧ late e (some other) claimed received = some .ended) ∨
      (late e (some one) claimed received = some .ended ∧
        late e (some other) claimed received = some .holdDeclared) := by
  simp only [late] at differ ⊢
  by_cases a : e.days < 0 ∨ 60 < e.days ∨ e.revision < 0
  · simp [a] at differ
  by_cases b : received < e.endedAt
  · simp [b] at differ
  by_cases c : e.endedAt + e.days.toNat * day < received
  · simp [c] at differ
  by_cases d : claimed.any (fun c => decide (c < e.endedAt)) = true
  · simp [d] at differ
  by_cases f : one < e.endedAt <;> by_cases g : other < e.endedAt <;>
    simp only [a, b, c, d, f, g, ite_true, ite_false] at differ ⊢ <;> simp at differ ⊢

/-! ### After a change of the plan (B-BR-EMP-309) -/

inductive Capability | absent | enabled | disabled
  deriving DecidableEq

def Capability.code : Capability → String | absent => "ABSENT" | enabled => "ENABLED" | disabled => "DISABLED"

structure Plan where
  state : Capability
  revision : Int
  /-- When the state was set; none for a capability that never existed. -/
  changedAt : Option Nat

inductive Verdict | apply | hold | deny
  deriving DecidableEq

def Verdict.code : Verdict → String | apply => "APPLY" | hold => "HOLD" | deny => "DENY"

/-- `application.DecidePlan`; none when the row cannot be true. -/
def plan (p : Plan) (declared : Option Nat) (received : Nat) : Option Verdict := match declared with
  | none => none
  | some declared => match p.state, p.changedAt with
    | .absent, none => if p.revision = 0 then some .deny else none
    | .absent, some _ | _, none => none
    | state, some changed =>
      if p.revision < 1 ∨ received < changed then none
      else if state = .enabled then some .apply
      else if 1 < p.revision ∧ declared < changed then some .hold
      else some .deny

/-- What the company has now is what counts: work applies exactly when it is on. When it is off, only work from before
the change waits for a person; under a capability that was never on there was no such change. -/
@[rule "B-BR-EMP-309"]
theorem the_recorded_state_decides_the_plan (p : Plan) (declared received changed : Nat)
    (real : p.state ≠ .absent) (at_ : p.changedAt = some changed) (row : 1 ≤ p.revision ∧ changed ≤ received) :
    (plan p (some declared) received = some .apply ↔ p.state = .enabled) ∧
    (plan p (some declared) received = some .hold ↔
      p.state = .disabled ∧ 1 < p.revision ∧ declared < changed) ∧
    (plan p (some declared) received = some .deny ↔ p.state = .disabled ∧ ¬(1 < p.revision ∧ declared < changed)) := by
  have valid : ¬(p.revision < 1 ∨ received < changed) := by omega
  cases s : p.state with
  | absent => exact absurd s real
  | enabled => simp [plan, s, at_, valid]
  | disabled =>
    by_cases before : 1 < p.revision ∧ declared < changed <;> simp [plan, s, at_, valid, before]
    all_goals simp_all

/-- A company that never had the capability is refused new work whatever the device declares. -/
@[rule "B-BR-EMP-309"]
theorem without_the_capability_nothing_enters (p : Plan) (declared : Option Nat) (received : Nat)
    (absent : p.state = .absent) : plan p declared received = none ∨ plan p declared received = some .deny := by
  unfold plan
  cases declared with
  | none => exact .inl rfl
  | some d =>
    cases c : p.changedAt with
    | none => simp only [absent]; split <;> simp
    | some _ => simp [absent]

/-! ### The clock of the device never opens a door (B-BR-EMP-311) -/

/-- No declared instant applies work that another one would not apply, not after a downgrade and not under a suspension;
and new work that arrives after the seven days of a suspension is refused whatever its instant says. -/
@[rule "B-BR-EMP-311"]
theorem no_declared_instant_bypasses_a_block (p : Plan) (one other received : Nat)
    (periods : List Emp0Organization.Period) (q : Emp0Organization.Period) (known : q ∈ periods)
    (open_ : q.stop = none) (arrived opened : Nat) :
    (plan p (some one) received = some .apply → plan p (some other) received = some .apply) ∧
    Emp0Organization.assess .suspended periods { declared := one, received := arrived, opened := some opened } ≠
      .allow ∧
    (q.start + 604800 < arrived →
      Emp0Organization.assess .suspended periods { declared := one, received := arrived } ≠ .allow ∧
      Emp0Organization.assess .suspended periods { declared := one, received := arrived } ≠ .review) := by
  refine ⟨fun h => ?_, Emp0Organization.nothing_passes_alone_while_suspended _ _, fun late => ?_⟩
  · unfold plan at h ⊢
    cases s : p.state <;> cases c : p.changedAt <;> simp only [s, c] at h ⊢ <;> repeat' split at h
    all_goals simp_all
  · have never (h : Emp0Organization.assess .suspended periods { declared := one, received := arrived } = .allow ∨
        Emp0Organization.assess .suspended periods { declared := one, received := arrived } = .review) : False := by
      have := (Emp0Organization.new_work_needs_an_earlier_time_and_the_seven_days periods _ q known open_ rfl
        .suspended h).2
      simp only at this; omega
    exact ⟨fun h => never (.inl h), fun h => never (.inr h)⟩

/-! ### Cases for the code -/

def number (n : Option Nat) : Json := match n with | none => Json.null | some n => toJson n

def lateCase (e : Evidence) (declared claimed : Option Nat) (received : Nat) : Json :=
  vector (Json.mkObj [("end", e.end_.code), ("endedAt", e.endedAt), ("days", toJson e.days),
      ("revision", toJson e.revision), ("declared", number declared), ("claimed", number claimed),
      ("received", received)])
    (match late e declared claimed received with
      | none => Json.mkObj [("disposition", ""), ("result", ""), ("code", "")]
      | some d => Json.mkObj [("disposition", d.code), ("result", (answer e d).1), ("code", (answer e d).2)])

def lateCases : Array Json := Id.run do
  let mut out := #[]
  let ended := 10000000
  for end_ in [End.membership, .device] do
    for days in [0, 1, 15, 60] do
      let last := ended + days * day
      for received in [ended, last - 1, last, last + 1] do
        for declared in [ended - 1, ended, ended + 1] do
          for claimed in [none, some (ended - 1), some ended] do
            out := out.push (lateCase { end_, endedAt := ended, days } (some declared) claimed received)
    -- A receipt before the end, no declaration, a window or a revision that the settings cannot hold.
    for received in [ended - 1, ended + 5] do
      out := out.push (lateCase { end_, endedAt := ended } (some 5) none received)
      out := out.push (lateCase { end_, endedAt := ended } none none received)
    for days in [-1, 61] do out := out.push (lateCase { end_, endedAt := ended, days } (some 5) none (ended + 5))
    for revision in [-1, 0] do
      out := out.push (lateCase { end_, endedAt := ended, revision } (some 5) none (ended + 5))
  return out

def planCases : Array Json := Id.run do
  let mut out := #[]
  for state in [Capability.absent, .enabled, .disabled] do
    for revision in [-1, 0, 1, 2, 3] do
      for changedAt in [none, some 1000] do
        for declared in [none, some 999, some 1000, some 1001] do
          for received in [(999 : Nat), 1000, 5000] do
            let p : Plan := { state, revision, changedAt }
            out := out.push (vector (Json.mkObj [("state", state.code), ("revision", toJson p.revision),
                ("changedAt", number changedAt), ("declared", number declared), ("received", received)])
              (((plan p declared received).map Verdict.code).getD ""))
  return out

def vectors : List Vectors :=
  [⟨"emp3/late-intake", ["B-BR-EMP-303", "B-BR-EMP-311"], lateCases⟩,
   ⟨"emp3/plan-intake", ["B-BR-EMP-309", "B-BR-EMP-311"], planCases⟩]

end Abastevo.Emp3Late
