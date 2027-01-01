import Abastevo.Kernel.Contract

/-! Active defence: what a slowed client may still do (`docs/security/active-defense.md`, DEF-04). Times and tokens are
milliseconds: one request costs `every`. -/

namespace Abastevo.DefenseShare

open Lean

structure Allowance where
  every : Nat
  burst : Nat

/-- `domain.share`: the part of one program. -/
structure Share where
  program : Option Nat := none
  tokens : Nat
  filled : Nat
  deriving DecidableEq, Repr

def refill (a : Allowance) (now : Nat) (s : Share) : Nat := min (a.burst * a.every) (s.tokens + (now - s.filled))

/-- One request: what is left, and how long to wait when it is refused. -/
def take (a : Allowance) (now : Nat) (s : Share) : Share × Option Nat :=
  let t := refill a now s
  if a.every ≤ t then ({ s with tokens := t - a.every, filled := now }, none)
  else ({ s with tokens := t, filled := now }, some (max 1000 (a.every - t)))

/-- `hold.share`: the share of the program, the first free one, or one by its number when all are taken. -/
def pick (shares : List Share) (program : Nat) : Nat :=
  (shares.findIdx? fun s => s.program = none || s.program = some program).getD (program % 8)

/-- `Engine.Allow` while the measure is in force. -/
def ask (a : Allowance) (now : Nat) (shares : List Share) (program : Nat) : List Share :=
  shares.modify (pick shares program) fun s => (take a now { s with program := s.program.or (some program) }).1

def answer (a : Allowance) (now : Nat) (shares : List Share) (program : Nat) : Option Nat :=
  (shares[pick shares program]?).bind fun s => (take a now s).2

/-! ### Slow down, never cut off -/

/-- Who waited one step passes, whatever happened before. -/
@[rule "DEF-04"]
theorem one_step_of_waiting_is_enough (a : Allowance) (now : Nat) (s : Share) (some_ : 1 ≤ a.burst)
    (waited : s.filled + a.every ≤ now) : (take a now s).2 = none := by
  have full : a.every ≤ a.burst * a.every := Nat.le_mul_of_pos_left _ some_
  have : a.every ≤ refill a now s := by unfold refill; omega
  simp [take, this]

/-- The time in `Retry-After` is true: who comes back then passes. -/
@[rule "DEF-04"]
theorem the_wait_that_is_told_is_enough (a : Allowance) (now wait : Nat) (s : Share) (some_ : 1 ≤ a.burst)
    (refused : (take a now s).2 = some wait) : (take a (now + wait) (take a now s).1).2 = none := by
  have full : a.every ≤ a.burst * a.every := Nat.le_mul_of_pos_left _ some_
  by_cases open_ : a.every ≤ refill a now s
  · simp [take, open_] at refused
  · have told : max 1000 (a.every - refill a now s) = wait := by simpa [take, open_] using refused
    have left : (take a now s).1 = { s with tokens := refill a now s, filled := now } := by simp [take, open_]
    rw [left]
    have : a.every ≤ refill a (now + wait) { s with tokens := refill a now s, filled := now } := by
      show a.every ≤ min (a.burst * a.every) (refill a now s + (now + wait - now))
      omega
    simp [take, this]

def takes (a : Allowance) (s : Share) (times : List Nat) : Share := times.foldl (fun s now => (take a now s).1) s

/-- How many of the requests pass. -/
def passed (a : Allowance) (s : Share) : List Nat → Nat
  | [] => 0
  | now :: rest => (if (take a now s).2 = none then 1 else 0) + passed a (take a now s).1 rest

/-- A program that begins has its whole share: as many requests as the policy says pass, however fast they come. -/
@[rule "DEF-04"]
theorem a_whole_share_opens_a_screen (a : Allowance) (s : Share) (times : List Nat)
    (few : times.length ≤ a.burst) (full : times.length * a.every ≤ s.tokens) : passed a s times = times.length := by
  induction times generalizing s with
  | nil => rfl
  | cons now rest ih =>
    simp only [List.length_cons] at few full ⊢
    have one : (rest.length + 1) * a.every = rest.length * a.every + a.every := by rw [Nat.add_mul, Nat.one_mul]
    have most : (rest.length + 1) * a.every ≤ a.burst * a.every := Nat.mul_le_mul_right _ few
    have enough : (rest.length + 1) * a.every ≤ refill a now s := by unfold refill; omega
    have open_ : a.every ≤ refill a now s := by omega
    have next := ih (take a now s).1 (by omega) (by simp only [take, open_, ite_true]; omega)
    have ok : (take a now s).2 = none := by simp [take, open_]
    simp only [passed, next, ok, ite_true]
    omega

/-- The clock of the requests does not go back. -/
def Ordered : Nat → List Nat → Prop
  | _, [] => True
  | t, now :: rest => t ≤ now ∧ Ordered now rest

/-- It is an allowance and no more: in any time, a program gets its share once and then one request for each step. -/
@[rule "DEF-04"]
theorem never_more_than_the_share_and_the_steps (a : Allowance) (s : Share) (times : List Nat) (last : Nat)
    (ordered : Ordered s.filled times) (until_ : ∀ t ∈ times, t ≤ last) (start : s.filled ≤ last) :
    passed a s times * a.every ≤ s.tokens + (last - s.filled) := by
  induction times generalizing s with
  | nil => simp [passed]
  | cons now rest ih =>
    have here := until_ now List.mem_cons_self
    have filled : (take a now s).1.filled = now := by unfold take; simp only; split <;> rfl
    have next := ih (take a now s).1 (by rw [filled]; exact ordered.2)
      (fun t m => until_ t (List.mem_cons_of_mem _ m)) (by rw [filled]; exact here)
    rw [filled] at next
    have grew : refill a now s ≤ s.tokens + (now - s.filled) := Nat.min_le_right _ _
    have := ordered.1
    by_cases open_ : a.every ≤ refill a now s
    · have left : (take a now s).1.tokens = refill a now s - a.every := by simp [take, open_]
      have ok : (take a now s).2 = none := by simp [take, open_]
      simp only [passed, ok, ite_true, Nat.add_mul, Nat.one_mul]
      omega
    · have left : (take a now s).1.tokens = refill a now s := by simp [take, open_]
      have no : (take a now s).2 ≠ none := by simp [take, open_]
      simp only [passed, no, ite_false, Nat.zero_add]
      omega

/-! ### Neighbours behind one address -/

/-- Eight programs at one address, each with its share. -/
def Owned (names : List Nat) (shares : List Share) : Prop :=
  names.Nodup ∧ shares.map Share.program = names.map some

theorem pick_is_mine {names : List Nat} {shares : List Share} (o : Owned names shares) {i : Nat}
    (h : i < names.length) : pick shares names[i] = i := by
  have same : shares.length = names.length := by simpa using congrArg List.length o.2
  have at_ (j : Nat) (l : j < shares.length) : shares[j].program = some (names[j]'(by omega)) := by
    have := List.getElem_of_eq o.2 (i := j) (by simpa using l)
    simpa using this
  have found : (shares.findIdx? fun s => s.program = none || s.program = some names[i]) = some i := by
    rw [List.findIdx?_eq_some_iff_getElem]
    refine ⟨by omega, by simp [at_ i (by omega)], fun j less => ?_⟩
    have ne : names[j]'(by omega) ≠ names[i] := fun e => by
      have := (List.Nodup.getElem_inj o.1).mp e
      omega
    simp [at_ j (by omega), ne]
  simp [pick, found]

theorem owned_after {a : Allowance} {now : Nat} {names : List Nat} {shares : List Share} (o : Owned names shares)
    (q : Nat) : Owned names (ask a now shares q) := by
  refine ⟨o.1, ?_⟩
  rw [← o.2]
  apply List.ext_getElem
  · simp [ask]
  · intro j h1 h2
    have l : j < shares.length := by simpa using h2
    have names_ : j < names.length := by
      have : shares.length = names.length := by simpa using congrArg List.length o.2
      omega
    have mine : shares[j].program = some names[j] := by
      have := List.getElem_of_eq o.2 (i := j) (by simpa using l)
      simpa using this
    simp only [ask, List.getElem_map, List.getElem_modify]
    split
    · have keeps (s : Share) : (take a now s).1.program = s.program := by unfold take; simp only; split <;> rfl
      rw [keeps, mine]; rfl
    · rfl

/-- A program that floods uses up its own share only. Whatever the other programs of the address send, before, between
and after, the share of this one is what its own requests made of it. -/
@[rule "DEF-04"]
theorem a_neighbour_keeps_its_share (a : Allowance) (names : List Nat) (shares : List Share) (o : Owned names shares)
    (i : Nat) (h : i < names.length) (requests : List (Nat × Nat)) (known : ∀ r ∈ requests, r.2 ∈ names) :
    (requests.foldl (fun s r => ask a r.1 s r.2) shares)[i]? =
      (shares[i]?).map fun s => takes a s ((requests.filter fun r => r.2 = names[i]).map Prod.fst) := by
  induction requests generalizing shares with
  | nil => simp [takes]
  | cons r rest ih =>
    rw [List.foldl_cons, ih _ (owned_after o r.2) fun r m => known r (List.mem_cons_of_mem _ m)]
    have l : i < shares.length := by
      have : shares.length = names.length := by simpa using congrArg List.length o.2
      omega
    have mine : shares[i].program = some names[i] := by
      have := List.getElem_of_eq o.2 (i := i) (by simpa using l)
      simpa using this
    obtain ⟨j, jl, its⟩ := List.getElem_of_mem (known r List.mem_cons_self)
    have where_ : pick shares r.2 = j := by rw [← its]; exact pick_is_mine o jl
    simp only [ask, where_, List.getElem?_modify, List.getElem?_eq_getElem l, Option.map_eq_map,
      Option.map_some]
    by_cases his : r.2 = names[i]
    · have : j = i := (List.Nodup.getElem_inj o.1).mp (its.trans his)
      have same : ({ shares[i] with program := shares[i].program.or (some r.2) } : Share) = shares[i] := by
        have : shares[i].program.or (some r.2) = shares[i].program := by rw [mine]; rfl
        rw [this]
      rw [ite_eq_left this, same, List.filter_cons_of_pos (by simpa using his)]
      rfl
    · have : j ≠ i := fun e => his (by rw [← its]; simp [e])
      rw [ite_eq_right this, List.filter_cons_of_neg (by simpa using his)]

/-! ### Cases for the code -/

/-- `times` equal requests: how many pass, and the wait of the last one that does not. -/
def burstOf (a : Allowance) (until_ now : Nat) (program : Nat) : Nat → List Share × Nat × Nat → List Share × Nat × Nat
  | 0, s => s
  | n + 1, (shares, ok, wait) =>
    if until_ ≤ now then burstOf a until_ now program n (shares, ok + 1, wait)
    else match answer a now shares program with
      | none => burstOf a until_ now program n (ask a now shares program, ok + 1, wait)
      | some w => burstOf a until_ now program n (ask a now shares program, ok, w)

structure Request where
  at_ : Nat
  program : Nat
  times : Nat

def minutes : Nat := 5

def trace (a : Allowance) (requests : List Request) : Array Json :=
  (requests.foldl (fun (t : List Share × Array Json) r =>
    let (shares, ok, wait) := burstOf a (minutes * 60000) r.at_ r.program r.times (t.1, 0, 0)
    (shares, t.2.push (.str s!"{ok} {wait}"))) (List.replicate 8 ⟨none, a.burst * a.every, 0⟩, #[])).2

def histories (a : Allowance) : List (List Request) :=
  let e := a.every
  let b := a.burst
  [ [⟨0, 7, b - 1⟩, ⟨0, 7, 1⟩, ⟨0, 7, 1⟩, ⟨e / 4, 7, 1⟩, ⟨e / 2, 7, 1⟩, ⟨e * 3 / 4, 7, 1⟩, ⟨e, 7, 2⟩, ⟨3 * e, 7, 3⟩],
    -- a long pause fills the share and no more
    [⟨0, 1, b + 5⟩, ⟨e * b, 1, b + 5⟩, ⟨e * b * 2 + e, 1, b + 5⟩],
    -- one program floods, its neighbours read on
    [⟨0, 1, b * 3⟩, ⟨0, 2, 5⟩, ⟨e, 1, 9⟩, ⟨e, 3, b⟩, ⟨e, 2, b - 5⟩, ⟨e * 2, 2, 5⟩, ⟨e * 2, 3, 5⟩],
    -- eight shares; the ninth program uses one that has an owner
    [⟨0, 10, 1⟩, ⟨0, 11, 1⟩, ⟨0, 12, 1⟩, ⟨0, 13, 1⟩, ⟨0, 14, 1⟩, ⟨0, 15, 1⟩, ⟨0, 16, 1⟩, ⟨0, 17, 1⟩, ⟨0, 18, b⟩,
      ⟨0, 12, 2⟩, ⟨0, 11, b⟩, ⟨0, 20, 3⟩, ⟨0, 14, b⟩],
    -- the measure ends
    [⟨0, 1, b + 1⟩, ⟨minutes * 60000 - e, 1, b + 1⟩, ⟨minutes * 60000 - 1, 1, 2⟩, ⟨minutes * 60000, 1, b * 2⟩] ]

def cases : Array Json :=
  ([(true, ⟨200, 100⟩), (true, ⟨500, 30⟩), (true, ⟨40, 64⟩), (false, ⟨10000, 5⟩), (false, ⟨60000, 3⟩),
      (false, ⟨800, 8⟩)].flatMap fun ((reads, a) : Bool × Allowance) => (histories a).map fun h =>
    vector (Json.mkObj [("reads", reads), ("every", a.every), ("burst", a.burst), ("minutes", minutes),
      ("requests", .arr (h.map fun r => Json.arr #[r.at_, r.program, r.times]).toArray)]) (.arr (trace a h))).toArray

def vectors : List Vectors := [⟨"defense/share", ["DEF-04"], cases⟩]

end Abastevo.DefenseShare
