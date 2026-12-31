import Abastevo.Kernel.Contract

/-! Which summary of a recorded track may follow the last one (`docs/enterprise/contract.md`, B-BR-EMP-466). -/

namespace Abastevo.Emp4Summary

open Lean (Json toJson)

/-- What a summary was made from: how many segments and how many transitions the session had. Both only grow. -/
structure Input where
  segments : Nat
  transitions : Nat
  deriving DecidableEq

/-- `Watermark.Newer`. -/
def Input.newer (new old : Input) : Bool :=
  decide (old.segments ≤ new.segments) && decide (old.transitions ≤ new.transitions) && decide (new ≠ old)

/-- One run of the job, under the lock of the trip: it met `job` and the session has `stored` now. A summary is written
only for the input that is stored, and only when it is newer than that of the last revision. -/
def write (revisions : List Input) (job stored : Input) : List Input :=
  if job = stored ∧ revisions.getLast?.all (fun last => job.newer last) = true then revisions ++ [job] else revisions

def runs (jobs : List (Input × Input)) : List Input := jobs.foldl (fun r j => write r j.1 j.2) []

theorem newer_iff (a b : Input) : a.newer b = true ↔
    b.segments ≤ a.segments ∧ b.transitions ≤ a.transitions ∧
      b.segments + b.transitions < a.segments + a.transitions := by
  cases a; cases b
  simp only [Input.newer, Bool.and_eq_true, decide_eq_true_eq, ne_eq, Input.mk.injEq]; omega

/-- An input is never newer than itself, two inputs are never newer than each other, and what is newer than a newer one
is newer. So an old job, a repeated one and one of a mixed count change nothing. -/
@[rule "B-BR-EMP-466"]
theorem only_a_strictly_later_input_is_newer (a b c : Input) :
    a.newer a = false ∧ (a.newer b = true → b.newer a = false) ∧
      (a.newer b = true → b.newer c = true → a.newer c = true) := by
  refine ⟨by simp [Input.newer], fun h => ?_, fun h k => ?_⟩
  · rw [← Bool.not_eq_true, newer_iff]; rw [newer_iff] at h; omega
  · rw [newer_iff] at *; omega

theorem write_keeps (revisions : List Input) (job stored : Input)
    (h : revisions.Pairwise fun a b => b.newer a = true) :
    (write revisions job stored).Pairwise fun a b => b.newer a = true := by
  unfold write
  split
  · rename_i ok
    rw [List.pairwise_append]
    refine ⟨h, by simp, fun a m b is => ?_⟩
    simp only [List.mem_singleton] at is; subst is
    cases last : revisions.getLast? with
    | none => rw [List.getLast?_eq_none_iff] at last; simp [last] at m
    | some l =>
      have now : b.newer l = true := by simpa [last] using ok.2
      obtain ⟨front, whole⟩ := List.getLast?_eq_some_iff.mp last
      rw [whole] at h m
      rcases List.mem_append.mp m with f | f
      · exact (only_a_strictly_later_input_is_newer b l a).2.2 now ((List.pairwise_append.mp h).2.2 a f l (by simp))
      · simp only [List.mem_singleton] at f; rw [f]; exact now
  · exact h

/-- Whatever the order of the jobs, and however often each one runs, every revision is newer than all those before it:
one input has at most one revision, and an old job never writes over a later one. -/
@[rule "B-BR-EMP-466"]
theorem each_input_has_at_most_one_revision (jobs : List (Input × Input)) :
    (runs jobs).Pairwise (fun a b => b.newer a = true) ∧ (runs jobs).Nodup := by
  have order : (runs jobs).Pairwise fun a b => b.newer a = true := by
    have (start : List Input) (h : start.Pairwise fun a b => b.newer a = true) :
        (jobs.foldl (fun r j => write r j.1 j.2) start).Pairwise fun a b => b.newer a = true := by
      induction jobs generalizing start with
      | nil => exact h
      | cons j rest ih => exact ih _ (write_keeps start j.1 j.2 h)
    exact this [] .nil
  refine ⟨order, order.imp fun {a b} h same => ?_⟩
  rw [same, (only_a_strictly_later_input_is_newer b b b).1] at h; simp at h

/-- A job that runs again right after it wrote changes nothing. -/
@[rule "B-BR-EMP-466"]
theorem a_repeated_job_writes_nothing (revisions : List Input) (job stored : Input) :
    write (write revisions job stored) job stored = write revisions job stored := by
  by_cases ok : job = stored ∧ revisions.getLast?.all (fun last => job.newer last) = true
  · have once : write revisions job stored = revisions ++ [job] := ite_eq_left ok
    rw [once, write, ite_eq_right]
    simp [(only_a_strictly_later_input_is_newer job job job).1]
  · have none_ : write revisions job stored = revisions := ite_eq_right ok
    rw [none_, none_]

def newerCases : Array Json := Id.run do
  let mut all : Array Json := #[]
  for a in [0, 1, 2, 3] do
    for b in [0, 1, 2, 3] do
      for c in [0, 1, 2, 3] do
        for d in [0, 1, 2, 3] do
          all := all.push (vector (Json.mkObj [("segments", toJson (a : Nat)), ("transitions", toJson (b : Nat)),
            ("oldSegments", toJson (c : Nat)), ("oldTransitions", toJson (d : Nat))])
            (Json.bool ((⟨a, b⟩ : Input).newer ⟨c, d⟩)))
  return all

def vectors : List Vectors := [⟨"emp4/summary-input", ["B-BR-EMP-466"], newerCases⟩]

end Abastevo.Emp4Summary
