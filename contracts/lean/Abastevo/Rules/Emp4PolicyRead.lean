import Abastevo.Rules.Emp4Policy

/-! What an answer about the tracking policy says (`docs/enterprise/contract.md`, B-BR-EMP-469 and 495): the stored and
the effective policy for who manages the company, and the policy in force for the driver. The service refuses to serve
an answer of any other form. -/

namespace Abastevo.Emp4PolicyRead

open Lean (Json toJson)
open Emp4Policy (Instant isVersion)

def known (policy : String) : Bool := policy == "OFF" || policy == "OPTIONAL" || policy == "EXPECTED"

/-- What the panel reads. -/
structure View where
  revision : Int := 0
  policy : String := "OFF"
  notice : String := ""
  /-- The instant from which the notice is in force is there. -/
  since : Bool := false
  /-- The instant from which the stored version counts. -/
  effective : Instant := .absent
  inForce : String := "OFF"
  inForceRevision : Int := 0
  deriving DecidableEq

/-- `validView`. -/
def View.served (v : View) : Bool :=
  let on := v.policy != "OFF"
  known v.policy && known v.inForce &&
    if v.revision = 0 then
      !on && v.notice == "" && !v.since && v.effective == .absent && v.inForce == "OFF" && v.inForceRevision == 0
    else decide (1 ≤ v.revision) && v.effective == .valid && on == (v.notice != "") && on == v.since &&
      decide (1 ≤ v.inForceRevision) && decide (v.inForceRevision ≤ v.revision) &&
      (v.inForceRevision != v.revision || v.inForce == "OFF" || (on && v.inForce == v.policy))

/-- With nothing recorded the answer is revision 0, `OFF` and no notice, stored and in force. -/
@[rule "B-BR-EMP-469"]
theorem nothing_recorded_reads_as_off (v : View) (h : v.served = true) (none_ : v.revision = 0) : v = {} := by
  obtain ⟨revision, policy, notice, since, effective, inForce, inForceRevision⟩ := v
  simp only at none_
  subst none_
  simp [View.served] at h
  simp [h]

/-- A recorded version is read with its policy, the instant from which it counts and, only when tracking is on, the
notice and its instant. The effective policy is told apart: it is that of a version that is not later than the stored
one, and while the stored version governs it is on only as that version says, with its notice. -/
@[rule "B-BR-EMP-469"]
theorem the_stored_and_the_effective_policy_are_told_apart (v : View) (h : v.served = true) (some_ : v.revision ≠ 0) :
    1 ≤ v.revision ∧ v.effective = .valid ∧ (v.policy ≠ "OFF" ↔ v.notice ≠ "") ∧ (v.policy ≠ "OFF" ↔ v.since = true) ∧
      1 ≤ v.inForceRevision ∧ v.inForceRevision ≤ v.revision ∧
      (v.inForceRevision = v.revision → v.inForce ≠ "OFF" →
        v.inForce = v.policy ∧ v.notice ≠ "" ∧ v.since = true) := by
  simp only [View.served, ite_eq_right some_, Bool.and_eq_true, decide_eq_true_eq, beq_iff_eq, Bool.or_eq_true,
    bne_iff_ne] at h
  obtain ⟨_, ⟨⟨⟨⟨⟨low, effective⟩, notice⟩, since⟩, one⟩, most⟩, governs⟩ := h
  have notice : v.policy ≠ "OFF" ↔ v.notice ≠ "" := by
    rw [← bne_iff_ne, ← bne_iff_ne, notice]
  have since : v.policy ≠ "OFF" ↔ v.since = true := by rw [← bne_iff_ne, since]
  refine ⟨low, effective, notice, since, one, most, fun same on => ?_⟩
  rcases governs with (other | off) | ⟨enabled, is⟩
  · exact absurd same other
  · exact absurd off on
  · exact ⟨is, notice.mp enabled, since.mp enabled⟩

/-- What the device of the driver reads. -/
structure Mine where
  revision : Int := 0
  policy : String := "OFF"
  notice : String := ""
  since : Instant := .absent
  deriving DecidableEq

/-- `validInForce`. -/
def Mine.served (m : Mine) : Bool :=
  known m.policy && decide (0 ≤ m.revision) &&
    if m.policy = "OFF" then m.notice == "" && m.since == .absent
    else decide (1 ≤ m.revision) && isVersion m.notice && m.since == .valid

/-- The driver never reads that tracking is on without the version of the notice and the instant from which it is in
force; with `OFF` there is no notice; and with nothing recorded the answer is `OFF`. -/
@[rule "B-BR-EMP-495"]
theorem the_driver_reads_tracking_on_only_with_its_notice (m : Mine) (h : m.served = true) :
    ((m.policy = "OFF" ∧ m.notice = "" ∧ m.since = .absent) ∨
      ((m.policy = "OPTIONAL" ∨ m.policy = "EXPECTED") ∧ 1 ≤ m.revision ∧ isVersion m.notice = true ∧
        m.since = .valid)) ∧ (m.revision = 0 → m = {}) := by
  obtain ⟨revision, policy, notice, since⟩ := m
  simp only [Mine.served, Bool.and_eq_true, decide_eq_true_eq] at h
  obtain ⟨⟨policies, low⟩, rest⟩ := h
  by_cases off : policy = "OFF"
  · simp only [ite_eq_left off, Bool.and_eq_true, beq_iff_eq] at rest
    exact ⟨.inl ⟨off, rest⟩, fun zero => by simp_all⟩
  · simp only [ite_eq_right off, Bool.and_eq_true, beq_iff_eq, decide_eq_true_eq] at rest
    refine ⟨.inr ⟨?_, rest.1.1, rest.1.2, rest.2⟩, fun zero => by simp only at zero; omega⟩
    simpa [known, off] using policies

/-! ### Cases for the code -/

def policies : List String := ["OFF", "OPTIONAL", "EXPECTED"]

def viewCases : Array Json := Id.run do
  let good : View := { revision := 3, policy := "EXPECTED", notice := "n-1", since := true, effective := .valid
                       inForce := "EXPECTED", inForceRevision := 3 }
  let mut all : List View := []
  for policy in policies do
    for inForce in policies do
      for noticed in [false, true] do
        let notice := if noticed then "n-1" else ""
        for revision in ([1, 2, 3, 4, 0] : List Int) do
          all := all ++ [{ good with policy, inForce, notice, since := noticed, inForceRevision := revision }]
        for effective in [Instant.absent, .valid] do
          all := all ++ [{ policy, inForce, notice, since := noticed, effective }]
  for revision in ([-1, 0, 1, 2 ^ 53] : List Int) do
    all := all ++ [{ good with revision, inForceRevision := revision }, { revision },
      { revision, inForceRevision := 1 }]
  for effective in [Instant.absent, .valid, .outOfCalendar] do
    all := all ++ [{ good with effective }, { good with policy := "OFF", notice := "", since := false, effective }]
  for text in ["", "off", "ON", "REQUIRED"] do
    all := all ++ [{ good with policy := text }, { good with inForce := text }]
  all := all ++ [{ good with notice := "" }, { good with since := false }, { notice := "n-1" }, { since := true }]
  return (all.map fun v => vector (Json.mkObj [("revision", toJson v.revision), ("policy", v.policy),
    ("notice", v.notice), ("since", v.since), ("effective", v.effective.code), ("inForce", v.inForce),
    ("inForceRevision", toJson v.inForceRevision)]) (Json.bool v.served)).toArray

def mineCases : Array Json := Id.run do
  let mut all : List Mine := []
  for policy in policies ++ ["", "off", "ON"] do
    for notice in ["", "n-1", "Aviso 1"] do
      for since in [Instant.absent, .valid, .outOfCalendar] do
        for revision in ([-1, 0, 1, 7] : List Int) do all := all ++ [({ policy, notice, since, revision } : Mine)]
  return (all.map fun m => vector (Json.mkObj [("revision", toJson m.revision), ("policy", m.policy),
    ("notice", m.notice), ("since", m.since.code)]) (Json.bool m.served)).toArray

def vectors : List Vectors :=
  [⟨"emp4/policy-view", ["B-BR-EMP-469"], viewCases⟩, ⟨"emp4/policy-mine", ["B-BR-EMP-495"], mineCases⟩]

end Abastevo.Emp4PolicyRead
