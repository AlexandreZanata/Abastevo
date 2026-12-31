import Abastevo.Kernel.Contract

/-! Backoffice: how many keys can be guessed (`docs/product/admin-tiers.md` ADM-04). Times are milliseconds. -/

namespace Abastevo.BackofficeLogin

open Lean

def minute : Int := 60 * 1000
def clientWindow : Int := 15 * minute
def hour : Int := 60 * minute
def block : Int := 15 * minute
def clientLimit : Nat := 5
def hourLimit : Nat := 50

/-- One wrong key that was compared. `known` is a client that completed a login in the last 30 days. -/
structure Failure where
  client : Nat
  known : Bool
  at_ : Int

/-- What the database holds: every counted failure and the end of the global block. -/
structure Table where
  failures : List Failure
  until_ : Option Int

/-- `SumLoginFailures`: the failures after `now - window` that belong to `who`. -/
def recent (who : Failure → Bool) (window now : Int) (failures : List Failure) : Nat :=
  failures.countP fun f => who f && decide (now - window < f.at_)

/-- `globallyBlocked`. -/
def blocked (until_ : Option Int) (now : Int) : Bool := until_.any fun e => decide (now < e)

/-- `loginLimit`: the wait, or nothing when the key may be compared. `held` is how many failures of
this client the window has, and `oldest` the first of them. -/
def wait (until_ : Option Int) (known : Bool) (held : Nat) (oldest now : Int) : Option Int :=
  if blocked until_ now && !known then some (max (until_.getD 0 - now) 1)
  else if clientLimit ≤ held then some (max (oldest + clientWindow - now) 1)
  else none

def anyone (_ : Failure) : Bool := true
def stranger (f : Failure) : Bool := !f.known
def ownedBy (client : Nat) (f : Failure) : Bool := decide (f.client = client)

/-- Whether the key of this try is compared at all. -/
def compared (t : Table) (f : Failure) : Bool :=
  (wait t.until_ f.known (recent (ownedBy f.client) clientWindow f.at_ t.failures) 0 f.at_).isNone

/-- `startBlock` of `Store.attempt`: only a failure outside a running block starts one. -/
def nextBlock (t : Table) (f : Failure) : Option Int :=
  if hourLimit ≤ recent anyone hour f.at_ t.failures + 1 ∧ blocked t.until_ f.at_ = false then some (f.at_ + block)
  else t.until_

/-- One wrong key: refused without a look, or compared and counted. -/
def fail (t : Table) (f : Failure) : Table :=
  if compared t f = true then ⟨t.failures ++ [f], nextBlock t f⟩ else t

/-- Any number of wrong keys, from any clients, in any order. -/
def failAll (t : Table) (tries : List Failure) : Table := tries.foldl fail t

def fresh : Table := ⟨[], none⟩

/-- How many failures of `who` were compared in the window that starts at `start`. -/
def within (who : Failure → Bool) (start window : Int) (failures : List Failure) : Nat :=
  failures.countP fun f => who f && decide (start ≤ f.at_ ∧ f.at_ < start + window)

theorem compared_spec (t : Table) (f : Failure) (h : compared t f = true) :
    recent (ownedBy f.client) clientWindow f.at_ t.failures < clientLimit ∧
      (f.known = false → blocked t.until_ f.at_ = false) := by
  unfold compared wait at h
  split at h
  · cases h
  · rename_i a
    split at h
    · cases h
    · rename_i b
      refine ⟨by omega, fun k => ?_⟩
      rw [k] at a
      simpa using a

/-- A window that holds `now` is never fuller than the trailing one that the code counts. -/
theorem trailing_counts_more (who : Failure → Bool) (start window now : Int) (failures : List Failure)
    (before : now < start + window) : within who start window failures ≤ recent who window now failures := by
  apply List.countP_mono_left
  intro f _ h
  simp only [Bool.and_eq_true, decide_eq_true_eq] at h ⊢
  exact ⟨h.1, by omega⟩

theorem within_append (who : Failure → Bool) (start window : Int) (failures : List Failure) (f : Failure) :
    within who start window (failures ++ [f]) = within who start window failures +
      if who f = true ∧ start ≤ f.at_ ∧ f.at_ < start + window then 1 else 0 := by
  unfold within
  rw [List.countP_append]
  congr 1
  simp only [List.countP_cons, List.countP_nil, Bool.and_eq_true, decide_eq_true_eq, Nat.zero_add]

theorem client_step (t : Table) (f : Failure) (client : Nat) (start : Int)
    (h : within (ownedBy client) start clientWindow t.failures ≤ clientLimit) :
    within (ownedBy client) start clientWindow (fail t f).failures ≤ clientLimit := by
  unfold fail
  split
  · rename_i free
    have room := (compared_spec t f free).1
    show within (ownedBy client) start clientWindow (t.failures ++ [f]) ≤ clientLimit
    rw [within_append]
    split
    · rename_i c
      have e : f.client = client := by simpa [ownedBy] using c.1
      have := trailing_counts_more (ownedBy client) start clientWindow f.at_ t.failures c.2.2
      rw [e] at room
      omega
    · omega
  · exact h

/-- One client never has more than five keys compared in any 15 minutes, wherever they start,
whatever the others do and also when a clock goes back. -/
@[rule "ADM-04"]
theorem five_keys_per_client_in_any_quarter_of_an_hour (tries : List Failure) (client : Nat) (start : Int) :
    within (ownedBy client) start clientWindow (failAll fresh tries).failures ≤ 5 := by
  have all : ∀ (tries : List Failure) (t : Table),
      within (ownedBy client) start clientWindow t.failures ≤ clientLimit →
      within (ownedBy client) start clientWindow (failAll t tries).failures ≤ clientLimit := by
    intro tries
    induction tries with
    | nil => exact fun _ h => h
    | cons f rest ih => exact fun t h => ih (fail t f) (client_step t f client start h)
  exact all tries fresh (Nat.zero_le _)

/-- From the 50th failure of an hour on, each compared key costs 15 minutes. -/
def Paid (t : Table) (start : Int) : Prop :=
  within stranger start hour t.failures ≤ 53 ∧
    (50 ≤ within stranger start hour t.failures →
      ∃ e, t.until_ = some e ∧ start + block * ((within stranger start hour t.failures : Nat) - 49) ≤ e)

theorem block_grows (t : Table) (f : Failure) (e : Int) (h : t.until_ = some e) :
    ∃ e', (fail t f).until_ = some e' ∧ e ≤ e' := by
  unfold fail
  split
  · show ∃ e', nextBlock t f = some e' ∧ e ≤ e'
    unfold nextBlock
    split
    · rename_i c
      have over := c.2
      rw [h] at over
      simp only [blocked, Option.any_some, decide_eq_false_iff_not] at over
      exact ⟨_, rfl, by unfold block minute; omega⟩
    · exact ⟨e, h, by omega⟩
  · exact ⟨e, h, by omega⟩

theorem paid_step (t : Table) (f : Failure) (start : Int) (h : Paid t start) : Paid (fail t f) start := by
  have ⟨few, cost⟩ := h
  by_cases counts : compared t f = true ∧ stranger f = true ∧ start ≤ f.at_ ∧ f.at_ < start + hour
  · obtain ⟨free, unknown, low, high⟩ := counts
    have over := (compared_spec t f free).2 (by simpa [stranger] using unknown)
    have more : within stranger start hour t.failures ≤ recent anyone hour f.at_ t.failures := by
      refine Nat.le_trans (trailing_counts_more stranger start hour f.at_ t.failures high) ?_
      apply List.countP_mono_left
      intro x _ p
      simp only [Bool.and_eq_true] at p
      simpa [anyone] using p.2
    have after : fail t f = ⟨t.failures ++ [f], nextBlock t f⟩ := by simp [fail, free]
    have one : within stranger start hour (t.failures ++ [f]) = within stranger start hour t.failures + 1 := by
      rw [within_append]; simp [unknown, low, high]
    unfold Paid
    rw [after]
    show within stranger start hour (t.failures ++ [f]) ≤ 53 ∧ (50 ≤ within stranger start hour (t.failures ++ [f]) →
      ∃ e, nextBlock t f = some e ∧
        start + block * ((within stranger start hour (t.failures ++ [f]) : Nat) - 49) ≤ e)
    rw [one]
    have starts (full : 49 ≤ within stranger start hour t.failures) : nextBlock t f = some (f.at_ + block) := by
      unfold nextBlock
      exact ite_eq_left ⟨by unfold hourLimit; omega, over⟩
    by_cases last : 50 ≤ within stranger start hour t.failures
    · obtain ⟨e, ends, far⟩ := cost last
      rw [ends] at over
      simp only [blocked, Option.any_some, decide_eq_false_iff_not] at over
      unfold block hour minute at *
      exact ⟨by omega, fun _ => ⟨_, starts (by omega), by omega⟩⟩
    · unfold block hour minute at *
      exact ⟨by omega, fun full => ⟨_, starts (by omega), by omega⟩⟩
  · have same : within stranger start hour (fail t f).failures = within stranger start hour t.failures := by
      unfold fail
      split
      · rename_i free
        show within stranger start hour (t.failures ++ [f]) = _
        rw [within_append, ite_eq_right (fun c => counts ⟨free, c⟩), Nat.add_zero]
      · rfl
    unfold Paid
    rw [same]
    refine ⟨few, fun full => ?_⟩
    obtain ⟨e, ends, far⟩ := cost full
    obtain ⟨e', ends', grows⟩ := block_grows t f e ends
    exact ⟨e', ends', by omega⟩

/-- Everybody who never logged in here has together at most 53 keys compared in any hour, from any
number of addresses: the 50 of the limit and one more for each block of 15 minutes that ended. -/
@[rule "ADM-04"]
theorem strangers_together_guess_at_most_53_keys_an_hour (tries : List Failure) (start : Int) :
    within stranger start hour (failAll fresh tries).failures ≤ 53 := by
  have all : ∀ (tries : List Failure) (t : Table), Paid t start → Paid (failAll t tries) start := by
    intro tries
    induction tries with
    | nil => exact fun _ h => h
    | cons f rest ih => exact fun t h => ih (fail t f) (paid_step t f start h)
  exact (all tries fresh ⟨Nat.zero_le _, fun h => by simp [within, fresh] at h⟩).1

/-- Strangers never keep out a client that logged in lately: only its own failures do. -/
@[rule "ADM-04"]
theorem a_known_client_waits_only_for_its_own_failures (until_ : Option Int) (held : Nat) (oldest now : Int)
    (own : held < 5) : wait until_ true held oldest now = none := by
  have : ¬ clientLimit ≤ held := by unfold clientLimit; omega
  simp [wait, this]

/-- The wait that a stranger reads is the true one: a failure inside the block, which only a known
client can have, never moves its end. -/
@[rule "ADM-04"]
theorem the_announced_end_of_a_block_never_moves (t : Table) (f : Failure) (e : Int) (h : t.until_ = some e)
    (running : f.at_ < e) : (fail t f).until_ = some e := by
  unfold fail
  split
  · simp [nextBlock, h, blocked, running]
  · exact h

/-! ### Cases for the code -/

def waitCases : Array Json :=
  let now : Int := 1000000000000
  let ends : List (Option Int) := [none, some (-1), some 0, some 1, some 60000, some block]
  let held : List (Nat × Int) :=
    [(0, clientWindow), (1, 1000), (4, 0), (5, 0), (5, 1), (5, 60000), (5, clientWindow - 1), (5, clientWindow),
      (6, 1000)]
  (ends.flatMap fun e => ([true, false] : List Bool).flatMap fun known => held.map fun (n, ago) =>
    let answer := wait (e.map (now + ·)) known n (now - ago) now
    vector (Json.mkObj [("block_ends_in", toJson e), ("known", toJson known), ("held", n), ("oldest_ago", toJson ago)])
      (Json.mkObj [("waits", answer.isSome), ("wait", toJson (answer.getD 0))])).toArray

def vectors : List Vectors := [ ⟨"backoffice/login-wait", ["ADM-04"], waitCases⟩ ]

end Abastevo.BackofficeLogin
