import Abastevo.Rules.Emp1Expense

/-! More than one approval for a cost, and an approval for less than was asked
(`docs/enterprise/contract.md`, B-BR-EMP-746 to 752). A person is a number and 0 is nobody; an amount is in centavos.
Who wrote the record and who gained from it never reaches this point: the review of B-BR-EMP-177 refuses them first. -/

namespace Abastevo.Emp7Approval

open Lean

/-! ### The limits: `ApprovalLimits.Validate` and `org_approval_levels` -/

structure Limits where
  /-- Zero is no limit. -/
  second : Int := 0
  third : Int := 0
  deriving DecidableEq

def largest : Int := 1000000000000

def Limits.valid (l : Limits) : Bool :=
  !(decide (l.second < 0) || decide (l.third < 0) || decide (largest < l.second) || decide (largest < l.third)
    || (decide (0 < l.third) && (decide (l.second = 0) || decide (l.third ≤ l.second))))

/-- How many people a cost needs: the default of the company, or more where the amount reaches a limit. -/
def levels (default_ : Nat) (l : Limits) (amount : Nat) : Nat :=
  max default_ (if 0 < l.third ∧ l.third ≤ amount then 3 else if 0 < l.second ∧ l.second ≤ amount then 2 else 1)

/-- A third limit is always above a second one, and no limit is negative or above the largest amount. -/
@[rule "B-BR-EMP-746"]
theorem a_third_limit_is_above_a_second_one (l : Limits) :
    l.valid = true ↔ 0 ≤ l.second ∧ l.second ≤ largest ∧ 0 ≤ l.third ∧ l.third ≤ largest
      ∧ (l.third = 0 ∨ (0 < l.second ∧ l.second < l.third)) := by
  simp only [Limits.valid, Bool.not_eq_true', Bool.or_eq_false_iff, Bool.and_eq_false_iff, decide_eq_false_iff_not]
  omega

/-- The amount itself is inside the limit, one centavo less is not, and the default is never lowered. -/
@[rule "B-BR-EMP-746" "B-BR-EMP-748"]
theorem the_amount_itself_is_inside_the_limit (default_ : Nat) (l : Limits) (ok : l.valid = true) (amount : Nat) :
    default_ ≤ levels default_ l amount
      ∧ (0 < l.second → (2 ≤ levels default_ l amount ↔ 2 ≤ default_ ∨ l.second ≤ amount))
      ∧ (0 < l.third → (3 ≤ levels default_ l amount ↔ 3 ≤ default_ ∨ l.third ≤ amount))
      ∧ (l.second = 0 → levels default_ l amount = max default_ 1) := by
  have := (a_third_limit_is_above_a_second_one l).mp ok
  unfold levels
  refine ⟨by omega, ?_, ?_, ?_⟩ <;> intro given <;> split <;> (try split) <;> omega

/-- A larger amount never needs fewer people. -/
@[rule "B-BR-EMP-748"]
theorem a_larger_amount_never_needs_fewer_people (default_ : Nat) (l : Limits) (ok : l.valid = true) (a b : Nat)
    (more : a ≤ b) : levels default_ l a ≤ levels default_ l b := by
  have := (a_third_limit_is_above_a_second_one l).mp ok
  unfold levels
  split <;> (try split) <;> (try split) <;> (try split) <;> omega

/-! ### The approvals of one version: `Levels` -/

/-- How somebody may give a later approval: by an own right over the whole company, by a right that `giver` passed, or
not at all. -/
inductive Right | own | from_ (giver : Nat) | none
  deriving DecidableEq

def Right.giver : Right → Nat | .from_ g => g | _ => 0

structure Step where
  person : Nat
  right : Right := .own
  /-- What this person accepted; 0 is all of it. -/
  approved : Nat := 0

/-- The people behind the approvals: who approved and who passed the right. -/
def people (steps : List Step) : List Nat :=
  steps.flatMap fun s => if s.right.giver = 0 then [s.person] else [s.person, s.right.giver]

def least (steps : List Step) : Nat :=
  steps.foldr (fun s low => if s.approved = 0 then low else if low = 0 then s.approved else min s.approved low) 0

/-- `AllowedTx`: the first approval needs only the right over the record. -/
def allowed (steps : List Step) (right : Right) : Bool :=
  steps.isEmpty || match right with
    | .own => true
    | .from_ giver => !(people steps).contains giver
    | .none => false

def Step.amount (s : Step) (submitted : Nat) : Nat := if s.approved = 0 then submitted else s.approved

inductive Answer | self | denied | conflict | step | last
  deriving DecidableEq, Repr

/-- `ApproveTx`, with the number of people that the limits ask now. -/
def approve (required submitted : Nat) (steps : List Step) (s : Step) : Answer :=
  if (people steps).contains s.person then .self
  else if !allowed steps s.right then .denied
  else if least steps ≠ 0 ∧ least steps < s.amount submitted then .conflict
  else if required ≤ steps.length + 1 then .last
  else .step

/-- The approvals that one version collected, whatever the limits were at each of them. -/
inductive Collected (submitted : Nat) : List Step → Prop
  | nobody : Collected submitted []
  | next {steps : List Step} {s : Step} (required : Nat) (before : Collected submitted steps)
      (taken : approve required submitted steps s = .step) : Collected submitted (steps ++ [s])

theorem taken {required submitted : Nat} {steps : List Step} {s : Step}
    (h : approve required submitted steps s = .step ∨ approve required submitted steps s = .last) :
    s.person ∉ people steps ∧ allowed steps s.right = true ∧ (least steps = 0 ∨ s.amount submitted ≤ least steps) := by
  unfold approve at h
  split at h
  · simp at h
  · rename_i other
    split at h
    · simp at h
    · rename_i may
      split at h
      · simp at h
      · rename_i low
        exact ⟨by simpa using other, by simpa using may, by omega⟩

theorem person_mem {s : Step} {steps : List Step} (h : s ∈ steps) : s.person ∈ people steps := by
  apply List.mem_flatMap.mpr
  refine ⟨s, h, ?_⟩
  split <;> simp

theorem giver_mem {s : Step} {steps : List Step} (h : s ∈ steps) (g : s.right.giver ≠ 0) :
    s.right.giver ∈ people steps := List.mem_flatMap.mpr ⟨s, h, by simp [g]⟩

/-- Two approvals of one version are never of the same person, and neither person passed the right to the other or gave
it to both. -/
def Apart (a b : Step) : Prop :=
  a.person ≠ b.person ∧ (a.right.giver ≠ 0 → a.right.giver ≠ b.person)
    ∧ (b.right.giver ≠ 0 → b.right.giver ≠ a.person ∧ (a.right.giver ≠ 0 → b.right.giver ≠ a.right.giver))

theorem apart_of_taken {required submitted : Nat} {steps : List Step} {s : Step}
    (h : approve required submitted steps s = .step ∨ approve required submitted steps s = .last) :
    ∀ e ∈ steps, Apart e s := by
  obtain ⟨other, may, _⟩ := taken h
  intro e mem
  refine ⟨fun same => other (same ▸ person_mem mem), fun g same => other (same ▸ giver_mem mem g), fun g => ?_⟩
  have some_ : steps.isEmpty = false := by cases steps <;> simp_all
  cases r : s.right with
  | own => simp [r, Right.giver] at g
  | none => simp [r, Right.giver] at g
  | from_ giver =>
    simp only [allowed, some_, r, Bool.false_or, Bool.not_eq_true', List.contains_eq_mem,
      decide_eq_false_iff_not] at may
    simp only [Right.giver]
    exact ⟨fun same => may (same ▸ person_mem mem), fun g same => may (same ▸ giver_mem mem g)⟩

theorem collected_apart {submitted : Nat} {steps : List Step} (h : Collected submitted steps) :
    steps.Pairwise Apart := by
  induction h with
  | nobody => simp
  | next required before ok ih =>
    exact List.pairwise_append.mpr ⟨ih, by simp, fun a ha b hb => by
      simp only [List.mem_singleton] at hb; subst hb; exact apart_of_taken (.inl ok) a ha⟩

/-- A cost closes only after as many different people approved it as the limits ask at that moment, and a right that was
passed on is never a second person. -/
@[rule "B-BR-EMP-747"]
theorem a_cost_closes_only_after_as_many_different_people_as_it_needs (required submitted : Nat) (steps : List Step)
    (s : Step) (h : Collected submitted steps) (last : approve required submitted steps s = .last) :
    required ≤ (steps ++ [s]).length ∧ (steps ++ [s]).Pairwise Apart
      ∧ ((steps ++ [s]).map (·.person)).Nodup := by
  have all_ : (steps ++ [s]).Pairwise Apart := List.pairwise_append.mpr ⟨collected_apart h, by simp, fun a ha b hb => by
    simp only [List.mem_singleton] at hb; subst hb; exact apart_of_taken (.inr last) a ha⟩
  refine ⟨?_, all_, List.pairwise_map.mpr (all_.imp fun a => a.1)⟩
  unfold approve at last
  repeat' split at last
  all_goals simp at last
  simp only [List.length_append, List.length_cons, List.length_nil]
  omega

/-- Every approval after the first one needs the right over the whole company, as an own right or from somebody who has
no part in the earlier ones. -/
@[rule "B-BR-EMP-747"]
theorem a_later_approval_needs_the_right_over_the_whole_company (required submitted : Nat) (steps : List Step)
    (s : Step) (later : steps ≠ [])
    (h : approve required submitted steps s = .step ∨ approve required submitted steps s = .last) :
    s.right = .own ∨ ∃ giver, s.right = .from_ giver ∧ giver ∉ people steps := by
  have may := (taken h).2.1
  have some_ : steps.isEmpty = false := by cases steps <;> simp_all
  cases r : s.right with
  | own => simp
  | none => simp [allowed, some_, r] at may
  | from_ giver => exact .inr ⟨giver, rfl, by simpa [allowed, some_, r] using may⟩

/-- The people whose approval counts are the ones that the limits of now ask, whatever they asked before: with limits
that ask more the approval is one more step, and with limits that ask less it is the last one. -/
@[rule "B-BR-EMP-748"]
theorem the_limits_of_now_decide_which_approval_is_the_last (required submitted : Nat) (steps : List Step) (s : Step)
    (h : approve required submitted steps s = .step ∨ approve required submitted steps s = .last) :
    approve required submitted steps s = .last ↔ required ≤ steps.length + 1 := by
  obtain ⟨other, may, low⟩ := taken h
  have fits : ¬(least steps ≠ 0 ∧ least steps < s.amount submitted) := by omega
  unfold approve
  simp only [List.contains_eq_mem, other, may, decide_false, Bool.false_eq_true, ite_false, Bool.not_true, fits]
  split <;> simp_all

/-- What was accepted never goes up again: every approval is at most every earlier one, so the last one is the least.
That one approval is at most the submitted share is B-BR-EMP-750. -/
@[rule "B-BR-EMP-752"]
theorem a_later_approval_never_raises_the_amount (required submitted : Nat) (steps : List Step) (s : Step)
    (share : s.approved ≤ submitted)
    (ok : approve required submitted steps s = .step ∨ approve required submitted steps s = .last) :
    ∀ e ∈ steps, s.amount submitted ≤ e.amount submitted := by
  have low : ∀ steps : List Step, ∀ e ∈ steps, e.approved ≠ 0 → least steps ≠ 0 ∧ least steps ≤ e.approved := by
    intro steps
    induction steps with
    | nil => simp
    | cons a rest ih =>
      intro e mem some_
      have unfold_ : least (a :: rest) =
        if a.approved = 0 then least rest else if least rest = 0 then a.approved else min a.approved (least rest) := rfl
      rw [unfold_]
      rcases List.mem_cons.mp mem with here | there
      · subst here; repeat' split
        all_goals omega
      · have := ih e there some_
        repeat' split
        all_goals omega
  intro e mem
  have keeps := (taken ok).2.2
  by_cases full : e.approved = 0
  · unfold Step.amount; simp only [full, ite_true]; split <;> omega
  · have := low steps e mem full
    have : e.amount submitted = e.approved := by simp [Step.amount, full]
    omega

/-- The limits judge what was submitted: accepting less never makes one person enough. -/
@[rule "B-BR-EMP-752"]
theorem a_lower_amount_never_saves_the_second_person (default_ : Nat) (l : Limits) (submitted : Nat) (s : Step)
    (second : 2 ≤ levels default_ l submitted) : approve (levels default_ l submitted) submitted [] s ≠ .last := by
  intro last
  have := (the_limits_of_now_decide_which_approval_is_the_last _ _ _ _ (.inr last)).mp last
  simp at this
  omega

/-- Once somebody accepted less, an approval in full is a conflict and changes nothing. -/
@[rule "B-BR-EMP-752"]
theorem an_approval_in_full_after_a_lower_one_is_a_conflict (required submitted : Nat) (steps : List Step) (s : Step)
    (other : s.person ∉ people steps) (may : allowed steps s.right = true) (full : s.approved = 0)
    (less : least steps ≠ 0 ∧ least steps < submitted) : approve required submitted steps s = .conflict := by
  simp [approve, other, may, Step.amount, full, less]

/-! ### What a reviewer sees: `ReadTx` -/

structure Seen where
  /-- 0 when the review is over. -/
  required : Nat
  given : Nat
  openToYou : Bool
  deriving DecidableEq

def seen (required : Nat) (steps : List Step) (member : Nat) (right : Right) (pending : Bool) : Option Seen :=
  if steps.length = 0 ∧ (pending = false ∨ required < 2) then none
  else if !pending then some ⟨0, steps.length, false⟩
  else
    let open_ := !(people steps).contains member
    some ⟨max required (steps.length + 1), steps.length,
      if open_ && decide (0 < steps.length) then allowed steps right else open_⟩

/-- The page says that the next approval is open to this person exactly when there is one that would be taken. -/
@[rule "B-BR-EMP-749"]
theorem open_to_you_means_that_an_approval_would_be_taken (required submitted : Nat) (steps : List Step) (member : Nat)
    (right : Right) (s : Seen) (h : seen required steps member right true = some s) :
    s.openToYou = true ↔ ∃ approved, approve required submitted steps ⟨member, right, approved⟩ = .step
      ∨ approve required submitted steps ⟨member, right, approved⟩ = .last := by
  have shown : s.openToYou = (!(people steps).contains member && allowed steps right) := by
    unfold seen at h
    split at h
    · simp at h
    · simp only [Bool.not_true, Bool.false_eq_true, ite_false, Option.some.injEq] at h
      subst h
      dsimp only
      cases steps with
      | nil => simp [people, allowed]
      | cons a rest => cases (!(people (a :: rest)).contains member) <;> simp
  rw [shown]
  constructor
  · intro ok
    simp only [Bool.and_eq_true, Bool.not_eq_true', List.contains_eq_mem, decide_eq_false_iff_not] at ok
    refine ⟨least steps, ?_⟩
    have fits : ¬(least steps ≠ 0 ∧ least steps < Step.amount ⟨member, right, least steps⟩ submitted) := by
      unfold Step.amount; dsimp only; split <;> omega
    unfold approve
    simp only [List.contains_eq_mem, ok.1, ok.2, decide_false, Bool.false_eq_true, ite_false, Bool.not_true, fits]
    split <;> simp
  · rintro ⟨approved, ok⟩
    obtain ⟨other, may, _⟩ := taken ok
    simp only [Bool.and_eq_true, Bool.not_eq_true', List.contains_eq_mem, decide_eq_false_iff_not]
    exact ⟨other, may⟩

/-- A cost that one person decides shows nothing new, before and after the decision. -/
@[rule "B-BR-EMP-749"]
theorem a_cost_of_one_person_shows_nothing_new (required member : Nat) (right : Right) (pending : Bool)
    (one : required < 2) : seen required [] member right pending = none := by simp [seen, one]

/-- What a person already approved needs one more person to close, even when the limits are gone. -/
@[rule "B-BR-EMP-748" "B-BR-EMP-749"]
theorem what_was_approved_once_always_needs_one_more_person (required : Nat) (steps : List Step) (member : Nat)
    (right : Right) (some_ : steps ≠ []) :
    ∃ s, seen required steps member right true = some s ∧ s.given < s.required ∧ required ≤ s.required
      ∧ s.given = steps.length := by
  have length : steps.length ≠ 0 := by simpa using some_
  refine ⟨_, by unfold seen; simp only [length, false_and, ite_false, Bool.not_true, Bool.false_eq_true]; rfl, ?_⟩
  dsimp only
  omega

/-! ### An approval for less: `ApplyDecision` -/

inductive Decision | approve | sendBack | reject
  deriving DecidableEq, Repr

inductive Decided | invalid | reasonRequired
  /-- `none` is an approval in full, or a decision without an amount. -/
  | entry (approved : Option Nat)
  deriving DecidableEq, Repr

/-- `company` and `approved` are the texts of the request; an empty `approved` is an approval in full. -/
def decideCost (company : List Char) (d : Decision) (reason : Bool) (approved : List Char) : Decided :=
  if d ≠ .approve ∧ approved ≠ [] then .invalid
  else if d ≠ .approve ∧ reason = false then .reasonRequired
  else if approved = [] then .entry none
  else match Emp1Expense.amounts (some company) (some approved) with
    | .error _ => .invalid
    | .ok a =>
      if a.2 = 0 then .invalid else if a.2 = a.1 then .entry none
      else if reason then .entry (some a.2) else .reasonRequired

/-- What an approval accepts instead of the submitted share is above zero, less than the share, has a reason, and only
an approval has it. -/
@[rule "B-BR-EMP-750"]
theorem less_than_the_share_is_above_zero_and_has_a_reason (company approved : List Char) (d : Decision) (reason : Bool)
    (a : Nat) (h : decideCost company d reason approved = .entry (some a)) :
    d = .approve ∧ reason = true ∧ 0 < a
      ∧ ∃ share, Emp1Expense.amounts (some company) (some approved) = .ok (share, a) ∧ a < share := by
  unfold decideCost at h
  split at h
  · simp at h
  · rename_i carries
    split at h
    · simp at h
    · split at h
      · simp at h
      · rename_i some_
        split at h
        · simp at h
        · rename_i p read
          have le := Emp1Expense.the_company_never_bears_more_than_was_paid _ _ _ read
          split at h
          · simp at h
          · split at h
            · simp at h
            · split at h
              · rename_i why
                simp only [Decided.entry.injEq, Option.some.injEq] at h
                refine ⟨?_, why, by omega, p.1, by rw [read, ← h], by omega⟩
                cases d <;> simp_all
              · simp at h

/-- An approval without an amount is an approval in full, and so is one with the whole share. -/
@[rule "B-BR-EMP-750"]
theorem without_an_amount_it_is_in_full (company : List Char) (reason : Bool) :
    decideCost company .approve reason [] = .entry none := by simp [decideCost]

/-! ### Cases -/

def limitCases : Array Json :=
  (([-1, 0, 1, 100000, largest, largest + 1] : List Int).flatMap fun second =>
    ([-1, 0, 1, 2, 99999, 100000, 100001, largest, largest + 1] : List Int).map fun third =>
      vector (Json.mkObj [("second", toJson second), ("third", toJson third)])
        (Json.bool (Limits.valid ⟨second, third⟩))).toArray

def Answer.code : Answer → String
  | self => "SELF_APPROVAL" | denied => "DENIED" | conflict => "CONFLICT" | step => "STEP" | last => "LAST"

def Right.code : Right → String | own => "OWN" | from_ _ => "PASSED" | none => "NONE"

def collections : List (List Step) := [
  [], [⟨1, .own, 0⟩], [⟨1, .own, 700⟩], [⟨1, .from_ 5, 0⟩], [⟨1, .own, 0⟩, ⟨2, .own, 0⟩],
  [⟨1, .own, 700⟩, ⟨2, .from_ 5, 600⟩], [⟨1, .from_ 6, 0⟩, ⟨2, .own, 600⟩]]

def rights : List Right := [.own, .from_ 1, .from_ 5, .from_ 6, .from_ 9, .none]

/-- What the queries answer about the earlier approvals, and who asks with which right. -/
def standing (required : Nat) (steps : List Step) (member : Nat) (right : Right) : List (String × Json) :=
  [("required", required), ("earlier", toJson (people steps)), ("given", steps.length), ("lowest", least steps),
    ("member", member), ("right", right.code), ("giver", right.giver)]

def approveCase (required : Nat) (steps : List Step) (s : Step) : Json :=
  let answer := approve required 1000 steps s
  let earlier := standing required steps s.person s.right
  let recorded := decide (answer = .step)
  vector (Json.mkObj (earlier ++ [("submitted", toJson (1000 : Nat)), ("approved", toJson s.approved)]))
    (Json.mkObj [("answer", toJson answer.code), ("step", toJson (if recorded then steps.length + 1 else 0)),
      ("approved", toJson (if recorded then s.approved else 0))])

/-- 1000 centavos were submitted; the number of people is the one of limits at 1000 and at 2000, or the default. -/
def approveCases : Array Json := Id.run do
  let mut out := #[]
  for steps in collections do
    for required in [levels 1 {} 1000, levels 1 ⟨1000, 0⟩ 1000, levels 1 ⟨500, 1000⟩ 1000] do
      for right in rights do
        out := out.push (approveCase required steps ⟨3, right, 0⟩)
      for approved in [599, 600, 601, 700, 1000] do
        out := out.push (approveCase required steps ⟨3, .own, approved⟩)
      for person in [1, 2, 5] do
        out := out.push (approveCase required steps ⟨person, .own, 0⟩)
  return out

def seenCases : Array Json := Id.run do
  let mut out := #[]
  for steps in collections do
    for required in [1, 2, 3] do
      for pending in [true, false] do
        for (member, right) in [(3, Right.own), (3, .from_ 9), (3, .from_ 5), (3, .none), (1, .own), (5, .own)] do
          let page : Json := match seen required steps member right pending with
            | none => Json.null
            | some s => Json.mkObj [("required", s.required), ("given", s.given), ("open", s.openToYou)]
          let asked := standing required steps member right ++ [("pending", Json.bool pending)]
          out := out.push (vector (Json.mkObj asked) page)
  return out

def Decision.code : Decision → String | approve => "APPROVE" | sendBack => "RETURN" | reject => "REJECT"

def Decided.json : Decided → Json
  | .invalid => Json.mkObj [("answer", "INVALID"), ("approved", "")]
  | .reasonRequired => Json.mkObj [("answer", "REASON_REQUIRED"), ("approved", "")]
  | .entry a => Json.mkObj [("answer", "ACCEPTED"), ("approved", (a.map toString).getD "")]

def decideCases : Array Json := (["1000", "1", "0"].flatMap fun (company : String) =>
  ["", "0", "1", "2", "999", "1000", "1001", "01", "+5", "5.0", "7e2", "-1", " 5", "9223372036854775808"].flatMap
    fun (approved : String) => [Decision.approve, .sendBack, .reject].flatMap fun d =>
      [true, false].map fun (reason : Bool) =>
        vector (Json.mkObj [("company", company), ("approved", approved), ("decision", d.code), ("reason", reason)])
          (decideCost company.toList d reason approved.toList).json).toArray

def vectors : List Vectors := [
  ⟨"emp7/approval-limits", ["B-BR-EMP-746"], limitCases⟩,
  ⟨"emp7/approve", ["B-BR-EMP-747", "B-BR-EMP-748", "B-BR-EMP-752"], approveCases⟩,
  ⟨"emp7/approvals-seen", ["B-BR-EMP-748", "B-BR-EMP-749"], seenCases⟩,
  ⟨"emp7/approve-less", ["B-BR-EMP-750"], decideCases⟩]

end Abastevo.Emp7Approval
