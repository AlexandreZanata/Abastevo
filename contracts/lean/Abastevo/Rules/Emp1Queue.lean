import Abastevo.Kernel.Contract

/-! The work that a phone keeps until the server answers: its order, its waits and what the screen may say about it
(`docs/enterprise/contract.md`, B-BR-EMP-119, 120, 123, 127, 130 and 167). -/

namespace Abastevo.Emp1Queue

open Lean

/-! ### The order (B-BR-EMP-119) -/

/-- One stored operation: what it declares that it needs, and the operations near it that must go first. -/
structure Op where
  id : Nat
  depends : List Nat := []
  near : List Nat := []
  deriving DecidableEq, Repr

abbrev Queue := List Op

def ids (q : Queue) : List Nat := q.map (·.id)

/-- Only another operation of this queue holds one back; what is not in the phone is for the server to judge. -/
def parents (q : Queue) (o : Op) : List Nat := (o.depends ++ o.near).filter fun p => p != o.id && (ids q).contains p

def free (q : Queue) (done : List Nat) (o : Op) : Bool := (parents q o).all done.contains

/-- What becomes free when `id` leaves. -/
def released (q : Queue) (id : Nat) (done : List Nat) : List Nat :=
  ids (q.filter fun o => (parents q o).contains id && free q done o)

/-- `EnterpriseQueueOrdering.order`: `ready` waits in line, `done` has left. -/
def walk (q : Queue) : Nat → List Nat → List Nat → List Nat
  | n + 1, id :: ready, done => walk q n (ready ++ released q id (done ++ [id])) (done ++ [id])
  | _, _, done => done

def order (q : Queue) : List Nat := walk q q.length (ids (q.filter fun o => (parents q o).isEmpty)) []

/-- What stays because of a circle. -/
def blocked (q : Queue) : List Nat := (ids q).filter fun i => !(order q).contains i

/-- Whoever left had seen all its parents leave before. -/
def Ordered (q : Queue) (done : List Nat) : Prop :=
  ∀ before x after, done = before ++ x :: after → ∀ o ∈ q, o.id = x → ∀ p ∈ parents q o, p ∈ before

structure Sound (q : Queue) (ready done : List Nat) : Prop where
  once : (done ++ ready).Nodup
  known : ∀ x ∈ done ++ ready, x ∈ ids q ∧ ∀ o ∈ q, o.id = x → ∀ p ∈ parents q o, p ∈ done
  complete : ∀ o ∈ q, (∀ p ∈ parents q o, p ∈ done) → o.id ∈ done ++ ready
  ordered : Ordered q done

theorem free_iff (q : Queue) (done : List Nat) (o : Op) : free q done o = true ↔ ∀ p ∈ parents q o, p ∈ done := by
  simp [free, List.all_eq_true]

theorem one_of_its_id {q : Queue} (unique : (ids q).Nodup) {o u : Op} (ho : o ∈ q) (hu : u ∈ q) (h : o.id = u.id) :
    o = u := by
  induction q with
  | nil => simp at ho
  | cons a q ih =>
    simp only [ids, List.map_cons, List.nodup_cons, List.mem_map, not_exists, not_and] at unique
    rcases List.mem_cons.mp ho with rfl | mo <;> rcases List.mem_cons.mp hu with rfl | mu
    · rfl
    · exact absurd h.symm (unique.1 u mu)
    · exact absurd h (unique.1 o mo)
    · exact ih unique.2 mo mu

theorem mem_released {q : Queue} {id x : Nat} {done : List Nat} :
    x ∈ released q id done ↔ ∃ o ∈ q, o.id = x ∧ id ∈ parents q o ∧ ∀ p ∈ parents q o, p ∈ done := by
  simp only [released, ids, List.mem_map, List.mem_filter, Bool.and_eq_true, free_iff, List.contains_iff_mem]
  constructor
  · rintro ⟨o, ⟨ho, a, b⟩, e⟩; exact ⟨o, ho, e, a, b⟩
  · rintro ⟨o, ho, e, a, b⟩; exact ⟨o, ⟨ho, a, b⟩, e⟩

theorem step {q : Queue} (unique : (ids q).Nodup) {id : Nat} {ready done : List Nat} (s : Sound q (id :: ready) done) :
    Sound q (ready ++ released q id (done ++ [id])) (done ++ [id]) := by
  have shape : done ++ [id] ++ (ready ++ released q id (done ++ [id]))
      = (done ++ id :: ready) ++ released q id (done ++ [id]) := by simp
  have fresh : id ∉ done := by
    have := (List.nodup_append.mp s.once).2.2
    exact fun h => this id h id List.mem_cons_self rfl
  refine ⟨?_, fun x hx => ?_, fun o ho all => ?_, fun before x after split_ o ho e p hp => ?_⟩
  · rw [shape]
    refine List.nodup_append.mpr ⟨s.once, ?_, fun x hx y hy e => ?_⟩
    · exact unique.sublist (List.Sublist.map _ List.filter_sublist)
    · subst e
      obtain ⟨o, ho, e, needs, _⟩ := mem_released.mp hy
      exact fresh ((s.known x hx).2 o ho e id needs)
  · rw [shape] at hx
    rcases List.mem_append.mp hx with old | new
    · exact ⟨(s.known x old).1, fun o ho e p hp => List.mem_append_left _ ((s.known x old).2 o ho e p hp)⟩
    · obtain ⟨o, ho, e, _, all⟩ := mem_released.mp new
      refine ⟨List.mem_map.mpr ⟨o, ho, e⟩, fun u hu e' => ?_⟩
      rw [one_of_its_id unique hu ho (e'.trans e.symm)]
      exact all
  · rw [shape]
    by_cases needs : id ∈ parents q o
    · exact List.mem_append_right _ (mem_released.mpr ⟨o, ho, rfl, needs, all⟩)
    · refine List.mem_append_left _ (s.complete o ho fun p hp => ?_)
      rcases List.mem_append.mp (all p hp) with h | h
      · exact h
      · simp only [List.mem_singleton] at h; subst h; exact absurd hp needs
  · rcases List.eq_nil_or_concat after with rfl | ⟨rest, last, rfl⟩
    · have ends := List.append_inj' split_ rfl
      have : id = x := by simpa using ends.2
      subst this
      rw [← ends.1]
      exact (s.known id (by simp)).2 o ho e p hp
    · have ends : done ++ [id] = (before ++ x :: rest) ++ [last] := by simpa using split_
      exact s.ordered before x rest (List.append_inj' ends rfl).1 o ho e p hp

theorem size {q : Queue} {ready done : List Nat} (s : Sound q ready done) : done.length + ready.length ≤ q.length := by
  have := s.once.length_le_of_subset (l₂ := ids q) fun x hx => (s.known x hx).1
  simpa [ids] using this

theorem walk_sound {q : Queue} (unique : (ids q).Nodup) (n : Nat) (ready done : List Nat) (s : Sound q ready done)
    (steps : q.length ≤ done.length + n) : Sound q [] (walk q n ready done) := by
  induction n generalizing ready done with
  | zero =>
    have := size s
    have : ready = [] := List.eq_nil_of_length_eq_zero (by omega)
    subst this
    simpa [walk] using s
  | succ n ih =>
    cases ready with
    | nil => simpa [walk] using s
    | cons id ready => exact ih _ _ (step unique s) (by simp; omega)

theorem order_sound {q : Queue} (unique : (ids q).Nodup) : Sound q [] (order q) := by
  refine walk_sound unique _ _ _ ⟨?_, fun x hx => ?_, fun o ho all => ?_, fun before x after e => ?_⟩ (by simp)
  · exact unique.sublist (List.Sublist.map _ List.filter_sublist)
  · simp only [List.nil_append, ids, List.mem_map, List.mem_filter, List.isEmpty_iff] at hx
    obtain ⟨o, ⟨ho, none⟩, e⟩ := hx
    refine ⟨List.mem_map.mpr ⟨o, ho, e⟩, fun u hu e' => ?_⟩
    rw [one_of_its_id unique hu ho (e'.trans e.symm), none]
    simp
  · refine List.mem_map.mpr ⟨o, List.mem_filter.mpr ⟨ho, ?_⟩, rfl⟩
    simpa [List.isEmpty_iff, List.eq_nil_iff_forall_not_mem] using all
  · simp at e

/-- Whatever an operation needs from the phone goes before it. -/
@[rule "B-BR-EMP-119"]
theorem a_parent_goes_before_its_child (q : Queue) (unique : (ids q).Nodup) (before after : List Nat) (o : Op)
    (ho : o ∈ q) (here : order q = before ++ o.id :: after) : ∀ p ∈ parents q o, p ∈ before :=
  (order_sound unique).ordered before o.id after here o ho rfl

/-- Nothing is lost, doubled or invented: every stored operation either goes once or is shown as blocked. -/
@[rule "B-BR-EMP-119"]
theorem every_operation_goes_once_or_is_shown_as_blocked (q : Queue) (unique : (ids q).Nodup) :
    (order q).Nodup ∧ (∀ x, x ∈ order q ∨ x ∈ blocked q ↔ x ∈ ids q) ∧ ∀ x ∈ order q, x ∉ blocked q := by
  have s := order_sound unique
  refine ⟨by simpa using s.once, fun x => ⟨fun h => ?_, fun h => ?_⟩, fun x hx h => ?_⟩
  · rcases h with h | h
    · exact (s.known x (by simpa using h)).1
    · exact (List.mem_filter.mp h).1
  · by_cases go : x ∈ order q
    · exact Or.inl go
    · exact Or.inr (List.mem_filter.mpr ⟨h, by simpa using go⟩)
  · have := (List.mem_filter.mp h).2
    simp [hx] at this

/-- An operation is blocked only by another blocked one, so by a circle: a parent that the phone does not have, or one
that can go, never holds work back. -/
@[rule "B-BR-EMP-119"]
theorem only_a_circle_blocks (q : Queue) (unique : (ids q).Nodup) (o : Op) (ho : o ∈ q) (h : o.id ∈ blocked q) :
    ∃ p ∈ parents q o, p ∈ blocked q := by
  have s := order_sound unique
  refine Decidable.byContradiction fun none => ?_
  have all : ∀ p ∈ parents q o, p ∈ order q := fun p hp => by
    refine Decidable.byContradiction fun stays => none ⟨p, hp, List.mem_filter.mpr ⟨?_, by simpa using stays⟩⟩
    have := (List.mem_filter.mp hp).2
    simp only [Bool.and_eq_true, List.contains_iff_mem] at this
    exact this.2
  have go := s.complete o ho all
  simp only [List.append_nil] at go
  exact (every_operation_goes_once_or_is_shown_as_blocked q unique).2.2 _ go h

/-- Operations that wait for each other in a circle, and what waits for them, are never chosen. -/
@[rule "B-BR-EMP-119"]
theorem a_circle_is_never_sent (q : Queue) (unique : (ids q).Nodup) (circle : List Op)
    (inside : ∀ o ∈ circle, o ∈ q ∧ ∃ u ∈ circle, u.id ∈ parents q o) : ∀ o ∈ circle, o.id ∉ order q := by
  have s := (order_sound unique).ordered
  have key : ∀ n before after, before.length = n → ∀ o ∈ circle, order q ≠ before ++ o.id :: after := by
    intro n
    induction n using Nat.strongRecOn with
    | _ n ih =>
      intro before after size o ho e
      obtain ⟨hq, u, hu, needs⟩ := inside o ho
      obtain ⟨a, b, split_⟩ := List.append_of_mem (s before o.id after e o hq rfl u.id needs)
      refine ih a.length ?_ a (b ++ o.id :: after) rfl u hu (by rw [e, split_]; simp)
      rw [← size, split_]; simp
  intro o ho h
  obtain ⟨before, after, e⟩ := List.append_of_mem h
  exact key _ before after rfl o ho e

/-! ### The waits (B-BR-EMP-120) -/

/-- The full wait before the jitter: it doubles until the limit. -/
def grow (cap : Nat) : Nat → Nat → Nat
  | n + 1, c => if c < cap then grow cap n (if cap / 2 < c then cap else c * 2) else c
  | 0, c => c

/-- The room of the random part. When the server asked for more than half of the own wait, its time is the floor and
the phones spread over half a base wait after it, so that they do not all come back at once. -/
def room (base full asked : Nat) : Nat := if full / 2 < asked then base / 2 else full - full / 2

/-- `QueueRetryPolicy.delayMillis`: `sample` is the random part, `asked` what the server asked for. -/
def delay (base cap failures sample : Nat) (asked : Option Nat) : Option Nat :=
  let full := grow cap (failures - 1) base
  if failures = 0 ∨ room base full (asked.getD 0) < sample then none
  else some (max (full / 2) (asked.getD 0) + sample)

def base : Nat := 30000
def cap : Nat := 21600000
def longMax : Nat := 9223372036854775807

/-- `QueueRetryPolicy.nextAttempts`. -/
def next (attempts : Nat) : Nat := if attempts = longMax then attempts else attempts + 1

theorem grow_eq (cap n c : Nat) (h : c ≤ cap) : grow cap n c = min cap (c * 2 ^ n) := by
  induction n generalizing c with
  | zero => simp [grow]; omega
  | succ n ih =>
    have p : 1 ≤ 2 ^ n := Nat.one_le_two_pow
    have twice : c * 2 ^ (n + 1) = c * 2 * 2 ^ n := by rw [Nat.pow_succ, Nat.mul_assoc, Nat.mul_comm 2]
    simp only [grow]
    split
    · split
      · rw [ih cap (Nat.le_refl _), twice]
        have a : cap ≤ cap * 2 ^ n := Nat.le_mul_of_pos_right _ (by omega)
        have b : c * 2 ≤ c * 2 * 2 ^ n := Nat.le_mul_of_pos_right _ (by omega)
        omega
      · rw [ih (c * 2) (by omega), twice]
    · have : c = cap := by omega
      subst this
      have : c ≤ c * 2 ^ (n + 1) := Nat.le_mul_of_pos_right _ Nat.one_le_two_pow
      omega

/-- After each failure the wait doubles, from half a minute to six hours, and there is always a next one: no number of
failures makes the phone give up. The random part takes away at most half of it. -/
@[rule "B-BR-EMP-120"]
theorem the_wait_doubles_up_to_six_hours_and_never_gives_up (failures sample : Nat) (some_ : 1 ≤ failures) :
    let full := min cap (base * 2 ^ (failures - 1))
    (sample ≤ full - full / 2 → ∃ wait, delay base cap failures sample none = some wait ∧ full / 2 ≤ wait ∧ wait ≤ full)
      ∧ base ≤ full ∧ full ≤ cap ∧ failures ≤ next failures := by
  have p : 1 ≤ 2 ^ (failures - 1) := Nat.one_le_two_pow
  have g := grow_eq cap (failures - 1) base (by decide)
  have low : base ≤ base * 2 ^ (failures - 1) := Nat.le_mul_of_pos_right _ (by omega)
  have limits : base ≤ cap := by decide
  refine ⟨fun fits => ⟨min cap (base * 2 ^ (failures - 1)) / 2 + sample, ?_, by omega, by omega⟩, by omega, by omega,
    by unfold next; split <;> omega⟩
  simp only [delay, g, room, Option.getD_none, Nat.not_lt_zero, ite_false]
  rw [ite_eq_right (by omega)]
  simp

/-- A wait is never shorter than the server asked for nor than half of the own wait, whatever the random part, and what
the server asks adds at most fifteen seconds to its own time. -/
@[rule "B-BR-EMP-120"]
theorem the_server_can_only_make_the_wait_longer (failures sample asked wait : Nat)
    (h : delay base cap failures sample (some asked) = some wait) :
    asked ≤ wait ∧ min cap (base * 2 ^ (failures - 1)) / 2 ≤ wait
      ∧ (min cap (base * 2 ^ (failures - 1)) / 2 < asked → wait ≤ asked + base / 2)
      ∧ (asked ≤ min cap (base * 2 ^ (failures - 1)) / 2 →
          delay base cap failures sample none = some wait) := by
  have g := grow_eq cap (failures - 1) base (by decide)
  simp only [delay, g, room, Option.getD_some, Option.getD_none, Nat.not_lt_zero, ite_false] at h ⊢
  generalize min cap (base * 2 ^ (failures - 1)) = full at h ⊢
  by_cases more : full / 2 < asked
  · rw [ite_eq_left more] at h
    split at h
    · simp at h
    · simp only [Option.some.injEq] at h
      exact ⟨by omega, by omega, fun _ => by omega, fun _ => by omega⟩
  · rw [ite_eq_right more] at h
    split at h
    · simp at h
    · rename_i ok
      simp only [Option.some.injEq] at h
      refine ⟨by omega, by omega, fun _ => by omega, fun _ => ?_⟩
      rw [ite_eq_right ok]
      simp only [Option.some.injEq]; omega

/-- Phones that got the same request come back at different times: two random parts give two waits. -/
@[rule "B-BR-EMP-120"]
theorem a_shared_request_is_not_a_common_wake_up (failures one two wait : Nat) (asked : Option Nat)
    (h : delay base cap failures one asked = some wait) (k : delay base cap failures two asked = some wait) :
    one = two := by
  simp only [delay] at h k
  split at h
  · simp at h
  · split at k
    · simp at k
    · simp only [Option.some.injEq] at h k; omega

structure Clock where
  boot : Nat := 1
  elapsed : Nat := 0
  deriving DecidableEq, Repr

/-- `QueueRetryState.isDue`. -/
def due (since : Option Clock) (wait : Nat) (now : Clock) : Bool :=
  match since with
  | none => true
  | some c => now.boot == c.boot && decide (c.elapsed ≤ now.elapsed) && decide (wait ≤ now.elapsed - c.elapsed)

/-- A wait runs inside one start of the phone: it ends exactly when it has passed, then it stays ended, and another
start or a clock that went back proves nothing. -/
@[rule "B-BR-EMP-120"]
theorem a_wait_ends_once_and_only_by_its_own_clock (since now later : Clock) (wait : Nat)
    (h : due (some since) wait now = true) :
    now.boot = since.boot ∧ since.elapsed + wait ≤ now.elapsed
      ∧ (later.boot = now.boot → now.elapsed ≤ later.elapsed → due (some since) wait later = true)
      ∧ (later.boot ≠ since.boot ∨ later.elapsed < since.elapsed → due (some since) wait later = false) := by
  simp only [due, Bool.and_eq_true, beq_iff_eq, decide_eq_true_eq] at h
  refine ⟨h.1.1, by omega, fun same more => ?_, fun other => ?_⟩
  · simp only [due, Bool.and_eq_true, beq_iff_eq, decide_eq_true_eq]
    exact ⟨⟨same.trans h.1.1, by omega⟩, by omega⟩
  · simp only [due, Bool.and_eq_false_iff, beq_eq_false_iff_ne, decide_eq_false_iff_not]
    rcases other with other | other
    · exact Or.inl (Or.inl other)
    · exact Or.inl (Or.inr (by omega))

/-- `EnterpriseQueueStats.underPressure`. -/
def pressure (entries bytes : Nat) : Bool := decide (8000 ≤ entries) || decide ((32 * 1024 * 1024 * 4 + 4) / 5 ≤ bytes)

/-- The warning begins at exactly four fifths of either limit: 10 000 entries and 32 MiB. -/
@[rule "B-BR-EMP-120" "B-BR-EMP-130"]
theorem the_warning_begins_at_four_fifths (entries bytes : Nat) :
    pressure entries bytes = true ↔ 80 * 10000 ≤ 100 * entries ∨ 80 * (32 * 1024 * 1024) ≤ 100 * bytes := by
  simp only [pressure, Bool.or_eq_true, decide_eq_true_eq]
  omega

/-! ### What the screen may say (B-BR-EMP-123, 127, 130, 167) -/

inductive Answer | accepted | review | rejected
  deriving DecidableEq, Repr

structure Item where
  /-- The final answer of the server and when it was given; nothing while only the phone knows of the work. -/
  answer : Option Answer := none
  answeredAt : Nat := 10
  /-- The later decision of a review: accepted or not, and when. -/
  decision : Option Bool := none
  decidedAt : Nat := 20
  hidden : Bool := false
  files : Nat := 0
  deriving DecidableEq, Repr

inductive Status | saved | sending | accepted | needsReview | rejected
  deriving DecidableEq, Repr

/-- `EnterpriseSyncProjection.status`. -/
def Item.status (i : Item) (sending : Bool := false) : Status :=
  match i.answer with
  | some .accepted => .accepted
  | some .rejected => .rejected
  | some .review => match i.decision with | some true => .accepted | some false => .rejected | none => .needsReview
  | none => if sending then .sending else .saved

def Item.refused (i : Item) : Bool :=
  i.answer == some .rejected || (i.answer == some .review && i.decision == some false)

/-- `EnterpriseQueueEntry`: what the phone may store. -/
def Item.valid (i : Item) : Bool :=
  (i.decision.isNone || (i.answer == some .review && decide (i.answeredAt ≤ i.decidedAt))) && (!i.hidden || i.refused)

/-- `EnterpriseSyncProjection.pending`. -/
def Item.pending (i : Item) : Bool := !i.hidden && (i.status != .accepted || decide (0 < i.files))

structure Totals where
  total : Nat
  pending : Nat
  saved : Nat
  review : Nat
  rejected : Nat
  accepted : Nat
  hidden : Nat
  files : Nat
  unconfirmed : Nat
  latest : Nat
  deriving DecidableEq, Repr

/-- `EnterpriseSyncProjection.totals`. -/
def totals (l : List Item) : Totals where
  total := l.length
  pending := l.countP (·.pending)
  saved := l.countP (·.answer.isNone)
  review := l.countP (·.status == .needsReview)
  rejected := l.countP (·.status == .rejected)
  accepted := l.countP (·.status == .accepted)
  hidden := l.countP (·.hidden)
  files := (l.map (·.files)).sum
  unconfirmed := ((l.filter (!·.hidden)).map (·.files)).sum
  latest := (l.map fun i => if i.answer.isSome then i.answeredAt else 0).foldl max 0

/-- Work that the server did not answer is only saved on the phone, or on its way, whatever else is known about it. A
hint that something is being sent never changes an answer. -/
@[rule "B-BR-EMP-123"]
theorem only_an_answer_of_the_server_changes_the_state (i : Item) (sending : Bool) :
    (i.answer = none ↔ i.status sending = .saved ∨ i.status sending = .sending)
      ∧ (i.status sending = .sending → sending = true) ∧ (i.answer ≠ none → i.status sending = i.status) := by
  rcases i with ⟨_ | _ | _ | _, _, _ | _ | _, _, _, _⟩ <;> cases sending <;>
    simp [Item.status]

/-- Only what was refused can be hidden, at once or by a review: work that waits, that is under review or that was
accepted always stays in sight. -/
@[rule "B-BR-EMP-127"]
theorem only_a_refusal_can_be_hidden (i : Item) (h : i.valid = true) (hidden : i.hidden = true) :
    i.status = .rejected ∧ i.answer ≠ none ∧ i.pending = false := by
  rcases i with ⟨_ | _ | _ | _, _, _ | _ | _, _, _ | _, _⟩ <;>
    simp_all [Item.valid, Item.refused, Item.status, Item.pending]

/-- To hide a refusal takes it out of the pending list only: it is still counted as refused, with its files and the
time of its answer. -/
@[rule "B-BR-EMP-127"]
theorem hiding_loses_nothing (before after : List Item) (i : Item) (refused : i.refused = true)
    (shown : i.hidden = false) :
    let a := totals (before ++ i :: after)
    let b := totals (before ++ { i with hidden := true } :: after)
    b.pending + 1 = a.pending ∧ b.hidden = a.hidden + 1 ∧ b.total = a.total ∧ b.rejected = a.rejected
      ∧ b.accepted = a.accepted ∧ b.review = a.review ∧ b.files = a.files ∧ b.latest = a.latest := by
  have s : i.status = .rejected := by
    revert refused
    rcases i with ⟨_ | _ | _ | _, _, _ | _ | _, _, _, _⟩ <;> simp [Item.refused, Item.status]
  have s' : ({ i with hidden := true } : Item).status = .rejected := s
  simp [totals, List.countP_append, List.countP_cons, Item.pending, s, s', shown]
  omega

/-- Every record is counted in one state, and the pending ones are all but the hidden refusals and the accepted records
without files: the number on the screen counts nothing twice and leaves nothing out. -/
@[rule "B-BR-EMP-130"]
theorem every_record_is_counted_once (l : List Item) (h : ∀ i ∈ l, i.valid = true) :
    let t := totals l
    t.saved + t.review + t.rejected + t.accepted = t.total ∧ t.hidden ≤ t.rejected
      ∧ t.pending + t.hidden + l.countP (fun i => i.status == .accepted && i.files == 0) = t.total := by
  induction l with
  | nil => decide
  | cons i l ih =>
    have := ih fun j hj => h j (List.mem_cons_of_mem _ hj)
    have valid := h i List.mem_cons_self
    simp only [totals, List.countP_cons, List.length_cons] at this ⊢
    rcases i with ⟨_ | _ | _ | _, _, _ | _ | _, _, _ | _, _ | files⟩ <;>
      simp_all [Item.valid, Item.refused, Item.status, Item.pending] <;> omega

/-- A reviewed record shows what the company decided and nothing before the decision; the decision is never older than
the answer that it follows, and that answer keeps its time. -/
@[rule "B-BR-EMP-167"]
theorem the_decision_is_what_is_shown (i : Item) (h : i.valid = true) (review : i.answer = some .review) :
    (i.status = .needsReview ↔ i.decision = none) ∧ (i.status = .accepted ↔ i.decision = some true)
      ∧ (i.status = .rejected ↔ i.decision = some false) ∧ (i.decision ≠ none → i.answeredAt ≤ i.decidedAt)
      ∧ (totals [i]).latest = i.answeredAt := by
  rcases i with ⟨answer, answeredAt, decision, decidedAt, _, _⟩
  dsimp only at review
  subst review
  rcases decision with _ | _ | _ <;> simp_all [Item.valid, Item.status, totals]

/-- A record that a review accepted stays pending while its files have no proof of delivery. -/
@[rule "B-BR-EMP-130" "B-BR-EMP-167"]
theorem an_accepted_record_waits_for_its_files (i : Item) (h : i.valid = true) (ok : i.status = .accepted) :
    i.pending = true ↔ 0 < i.files := by
  have shown : i.hidden = false := by
    cases e : i.hidden with
    | false => rfl
    | true => have := (only_a_refusal_can_be_hidden i h e).1; rw [ok] at this; simp at this
  simp [Item.pending, ok, shown]

/-! ### Cases for the code -/

def orderCase (q : Queue) : Json :=
  vector (Json.mkObj [("operations", Json.arr (q.map fun o => Json.mkObj [("id", o.id), ("depends", toJson o.depends),
    ("near", toJson o.near)]).toArray)]) (Json.mkObj [("order", toJson (order q)), ("blocked", toJson (blocked q))])

def orderCases : Array Json :=
  let links : List (List Nat) := [[], [1], [2], [3], [1, 2], [2, 3], [9], [3, 9]]
  let three := (links.filter (!·.contains 1)).flatMap fun a => (links.filter (!·.contains 2)).flatMap fun b =>
    (links.filter (!·.contains 3)).map fun c => ([⟨1, a, []⟩, ⟨2, b, []⟩, ⟨3, c, []⟩] : Queue)
  let chain (n : Nat) : Queue := (List.range n).map fun k => ⟨n - k, if k + 1 < n then [n - k - 1] else [], []⟩
  let mixed : List Queue := [[], [⟨1, [], [1]⟩], [⟨1, [], [2]⟩, ⟨2, [], []⟩], [⟨1, [2], [2]⟩, ⟨2, [], []⟩],
    [⟨1, [2], []⟩, ⟨2, [], [1]⟩, ⟨3, [], []⟩], [⟨5, [4], [3]⟩, ⟨4, [2], []⟩, ⟨3, [], [2]⟩, ⟨2, [], []⟩, ⟨1, [5], []⟩],
    [⟨1, [2], []⟩, ⟨2, [3], []⟩, ⟨3, [1], []⟩, ⟨4, [3], []⟩, ⟨5, [4, 6], []⟩, ⟨6, [], [9]⟩], chain 8,
    (chain 8).reverse, (List.range 12).map fun k => ⟨k + 1, if k % 3 = 0 then [] else [(k / 3) * 3 + 1], []⟩]
  ((mixed ++ three).map orderCase).toArray

def retryCases : Array Json :=
  let waits := ([1, 2, 3, 9, 10, 11, 12, 64, longMax] : List Nat).flatMap fun failures =>
    let full := grow cap (failures - 1) base
    ([0, 1, base / 2, base / 2 + 1, full - full / 2, full - full / 2 + 1] : List Nat).flatMap fun sample =>
      ([none, some 0, some (full / 2), some (full / 2 + 1), some 99999999] : List (Option Nat)).map fun asked =>
        (failures, sample, asked)
  ((waits ++ [(0, 0, none), (0, 0, some 1)]).map fun ((failures, sample, asked) : Nat × Nat × Option Nat) => vector
    (Json.mkObj [("failures", toJson failures), ("sample", toJson sample), ("asked", toJson asked)])
    (Json.mkObj [("wait", toJson (delay base cap failures sample asked)), ("next", toJson (next failures))])).toArray

def dueCases : Array Json :=
  let clocks : List (Option Clock) := [none, some {}, some { elapsed := 1000 }, some { boot := 2, elapsed := 1000 }]
  let nows : List Clock := [{}, { elapsed := 999 }, { elapsed := 1000 }, { elapsed := 1999 }, { elapsed := 2000 },
    { boot := 2, elapsed := 9000 }, { elapsed := longMax }]
  let waits := clocks.flatMap fun since => nows.flatMap fun now =>
    (if since.isNone then [0] else [0, 1000]).map fun wait => vector
      (Json.mkObj [("since", match since with
        | none => Json.null
        | some c => Json.mkObj [("boot", c.boot), ("elapsed", c.elapsed)]), ("wait", toJson wait),
        ("boot", now.boot), ("elapsed", now.elapsed), ("entries", 0), ("bytes", 0)])
      (Json.mkObj [("due", due since wait now), ("pressure", false)])
  let limits := ([0, 7999, 8000, 10000] : List Nat).flatMap fun (entries : Nat) =>
    ([0, 26843545, 26843546, 33554432] : List Nat).map fun (bytes : Nat) => vector
      (Json.mkObj [("since", Json.null), ("wait", 0), ("boot", 1), ("elapsed", 0), ("entries", toJson entries),
        ("bytes", toJson bytes)])
      (Json.mkObj [("due", true), ("pressure", pressure entries bytes)])
  (waits ++ limits).toArray

def Answer.name : Answer → String
  | accepted => "ACCEPTED" | review => "ACCEPTED_FOR_REVIEW" | rejected => "REJECTED"
def Status.name : Status → String
  | saved => "SAVED_ON_DEVICE" | sending => "SENDING" | accepted => "ACCEPTED" | needsReview => "NEEDS_REVIEW"
  | rejected => "REJECTED"

def statusCase (l : List Item) : Json :=
  let t := totals l
  vector (Json.mkObj [("items", Json.arr (l.map fun i => Json.mkObj
      [("answer", match i.answer with | none => Json.null | some a => a.name), ("answeredAt", i.answeredAt),
        ("decision", match i.decision with | none => Json.null | some d => if d then "ACCEPTED" else "REFUSED"),
        ("decidedAt", i.decidedAt), ("hidden", i.hidden), ("files", i.files)]).toArray)])
    (if l.all (·.valid) then Json.mkObj [("states", toJson (l.map fun i => i.status.name)),
      ("sending", toJson (l.map fun i => (i.status true).name)), ("pending", toJson (l.map (·.pending))),
      ("totals", toJson [t.total, t.pending, t.saved, t.review, t.rejected, t.accepted, t.hidden, t.files,
        t.unconfirmed, t.latest])] else "INVALID")

def statusCases : Array Json :=
  let answers : List (Option Answer) := [none, some .accepted, some .review, some .rejected]
  let decisions : List (Option Bool) := [none, some true, some false]
  let every := answers.flatMap fun answer => decisions.flatMap fun decision =>
    [false, true].flatMap fun hidden => [0, 2].map fun files => ({ answer, decision, hidden, files } : Item)
  let good := every.filter (·.valid)
  ([[], good, good.reverse, good ++ [{ answer := some .accepted, answeredAt := 11 }]] ++ every.map ([·])
    ++ ([9, 10, 11] : List Nat).map (fun decidedAt =>
      [({ answer := some .review, decision := some true, decidedAt } : Item)])
    ++ good.map (fun i => [i, { answer := some .review, answeredAt := 5 }, { files := 1 }])).map statusCase |>.toArray

def vectors : List Vectors :=
  [ ⟨"emp1/queue-order", ["B-BR-EMP-119"], orderCases⟩, ⟨"emp1/queue-retry", ["B-BR-EMP-120"], retryCases⟩,
    ⟨"emp1/queue-due", ["B-BR-EMP-120", "B-BR-EMP-130"], dueCases⟩,
    ⟨"emp1/queue-status", ["B-BR-EMP-123", "B-BR-EMP-127", "B-BR-EMP-130", "B-BR-EMP-167"], statusCases⟩ ]

end Abastevo.Emp1Queue
