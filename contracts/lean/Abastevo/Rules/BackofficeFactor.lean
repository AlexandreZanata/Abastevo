import Abastevo.Kernel.Contract

/-! Backoffice: the optional one-time code of a login (`docs/product/backoffice.md` §2, second factor). -/

namespace Abastevo.BackofficeFactor

open Lean

/-! ### One code per time step (B-BR-BO-61). A step is 30 seconds. -/

/-- `domain.TOTPStep`. -/
def stepOf (now : Int) : Int := now / 30

/-- `domain.MatchTOTP`. The code of each step is any function: the proofs do not depend on it. -/
def matchStep (code : Int → Nat) (digits typed : Nat) (now last : Int) : Option Int :=
  if digits ≠ 6 then none
  else [stepOf now - 1, stepOf now, stepOf now + 1].foldl
    (fun found s => if code s = typed ∧ last < s then some s else found) none

theorem match_spec (code : Int → Nat) (digits typed : Nat) (now last s : Int)
    (h : matchStep code digits typed now last = some s) :
    digits = 6 ∧ code s = typed ∧ last < s ∧ stepOf now - 1 ≤ s ∧ s ≤ stepOf now + 1 := by
  unfold matchStep at h
  split at h
  · cases h
  · rename_i six
    simp only [List.foldl] at h
    refine ⟨by omega, ?_⟩
    split at h
    · rename_i c; injection h with h; subst h; exact ⟨c.1, c.2, by omega, by omega⟩
    · split at h
      · rename_i c; injection h with h; subst h; exact ⟨c.1, c.2, by omega, by omega⟩
      · split at h
        · rename_i c; injection h with h; subst h; exact ⟨c.1, c.2, by omega, by omega⟩
        · cases h

/-- An accepted code is the one of now, or of the step just before or after. -/
@[rule "BO-61"]
theorem a_code_counts_for_one_step_each_way (code : Int → Nat) (digits typed : Nat) (now last s : Int)
    (h : matchStep code digits typed now last = some s) :
    code s = typed ∧ 30 * (s - 1) ≤ now ∧ now < 30 * (s + 2) := by
  have ⟨_, c, _, low, high⟩ := match_spec code digits typed now last s h
  unfold stepOf at low high
  exact ⟨c, by omega, by omega⟩

/-- The code on the screen of the person opens, unless this step or a later one was already used. -/
@[rule "BO-61"]
theorem the_code_of_now_opens (code : Int → Nat) (now last : Int) (fresh : last < stepOf now) :
    (matchStep code 6 (code (stepOf now)) now last).isSome = true := by
  unfold matchStep
  simp only [List.foldl, ne_eq, not_true_eq_false, ite_false, true_and, fresh, ite_true]
  split <;> rfl

/-- Every login of one person in order: each accepted code moves the last step forward. -/
def accepted (code : Int → Nat) : Int → List (Int × Nat) → List Int
  | _, [] => []
  | last, (now, typed) :: rest =>
    match matchStep code 6 typed now last with
    | some s => s :: accepted code s rest
    | none => accepted code last rest

theorem accepted_after (code : Int → Nat) (last : Int) (tries : List (Int × Nat)) :
    ∀ s ∈ accepted code last tries, last < s := by
  induction tries generalizing last with
  | nil => simp [accepted]
  | cons first rest ih =>
    obtain ⟨now, typed⟩ := first
    intro s h
    unfold accepted at h
    split at h
    · rename_i m found
      have ⟨_, _, later, _⟩ := match_spec code 6 typed now last m found
      rcases List.mem_cons.mp h with e | e
      · omega
      · have := ih m s e; omega
    · exact ih last s h

/-- A step never opens twice and an older one never opens after a newer one, in any order of
codes and clocks, also when the clock of the server goes back. -/
@[rule "BO-61"]
theorem no_step_opens_twice_or_after_a_newer_one (code : Int → Nat) (last : Int) (tries : List (Int × Nat)) :
    (accepted code last tries).Pairwise (· < ·) := by
  induction tries generalizing last with
  | nil => simp [accepted]
  | cons first rest ih =>
    obtain ⟨now, typed⟩ := first
    unfold accepted
    split
    · rename_i m _
      exact List.pairwise_cons.mpr ⟨accepted_after code m rest, ih m⟩
    · exact ih last

/-! ### Refused codes (B-BR-BO-65). Times are milliseconds. -/

def window : Int := 15 * 60 * 1000
def limit : Nat := 5

/-- `domain.RecentFailures`. -/
def recent (failures : List Int) (now : Int) : List Int := failures.filter fun at_ => decide (now - at_ < window)

def oldest : List Int → Int
  | [] => 0
  | [a] => a
  | a :: rest => min a (oldest rest)

/-- `domain.SecondFactorLocked`: the wait, or nothing when a code may be judged. -/
def locked (failures : List Int) (now : Int) : Option Int :=
  if (recent failures now).length < limit then none
  else some (max (oldest (recent failures now) + window - now) 1)

/-- One wrong code at `now`: judged and counted, or refused without a look while the person waits. -/
def refuse (state : List Int × List Int) (now : Int) : List Int × List Int :=
  if (locked state.1 now).isSome then state
  else (recent state.1 now ++ [now], state.2 ++ [now])

/-- Any number of wrong codes, from any address. The second list has every code that was judged. -/
def refuseAll (state : List Int × List Int) (times : List Int) : List Int × List Int := times.foldl refuse state

def within (start : Int) (judged : List Int) : Nat :=
  judged.countP fun at_ => decide (start ≤ at_ ∧ at_ < start + window)

/-- What the table keeps is enough: the stored times and the whole history count the same from here on. -/
structure Sound (state : List Int × List Int) (now : Int) : Prop where
  past : ∀ at_ ∈ state.2, at_ ≤ now
  same : ∀ later, now ≤ later → recent state.1 later = recent state.2 later
  few : ∀ start, within start state.2 ≤ limit

theorem recent_again (l : List Int) (now later : Int) (h : now ≤ later) :
    recent (recent l now) later = recent l later := by
  unfold recent
  rw [List.filter_filter]
  apply List.filter_congr
  intro x _
  rw [Bool.eq_iff_iff]
  simp only [Bool.and_eq_true, decide_eq_true_eq]
  constructor
  · exact fun ⟨a, _⟩ => a
  · exact fun a => ⟨a, by omega⟩

theorem refuse_sound (state : List Int × List Int) (now next : Int) (h : now ≤ next) (s : Sound state now) :
    Sound (refuse state next) next := by
  unfold refuse
  split
  · exact ⟨fun x m => by have := s.past x m; omega, fun later l => s.same later (by omega), s.few⟩
  · rename_i free
    have room : (recent state.2 next).length < limit := by
      rw [← s.same next h]
      unfold locked at free
      split at free
      · assumption
      · simp at free
    refine ⟨?_, ?_, ?_⟩
    · intro x m
      rcases List.mem_append.mp m with e | e
      · have := s.past x e; omega
      · have := List.mem_singleton.mp e; omega
    · intro later l
      show recent (recent state.1 next ++ [next]) later = recent (state.2 ++ [next]) later
      have split_ (a b : List Int) : recent (a ++ b) later = recent a later ++ recent b later := by
        simp [recent]
      rw [split_, split_, recent_again _ _ _ l, s.same later (by omega)]
    · intro start
      show within start (state.2 ++ [next]) ≤ limit
      unfold within
      rw [List.countP_append]
      by_cases inside : start ≤ next ∧ next < start + window
      · have fewer : state.2.countP (fun x => decide (start ≤ x ∧ x < start + window)) ≤
            (recent state.2 next).length := by
          unfold recent
          rw [← List.countP_eq_length_filter]
          apply List.countP_mono_left
          intro x _ p
          simp only [decide_eq_true_eq] at p ⊢
          omega
        have one : [next].countP (fun x => decide (start ≤ x ∧ x < start + window)) ≤ 1 := by
          simpa using List.countP_le_length (l := [next]) (p := fun x => decide (start ≤ x ∧ x < start + window))
        omega
      · have none_ : [next].countP (fun x => decide (start ≤ x ∧ x < start + window)) = 0 := by
          simp [inside]
        have := s.few start
        unfold within at this
        omega

theorem all_sound (times : List Int) (state : List Int × List Int) (now : Int) (s : Sound state now)
    (order : (now :: times).Pairwise (· ≤ ·)) : ∃ last, Sound (refuseAll state times) last := by
  induction times generalizing state now with
  | nil => exact ⟨now, s⟩
  | cons next rest ih =>
    have ⟨first, others⟩ := List.pairwise_cons.mp order
    exact ih (refuse state next) next (refuse_sound state now next (first next List.mem_cons_self) s) others

/-- However many wrong codes arrive, at most five are judged in any 15 minutes, wherever the
window starts, while no right code comes between them. -/
theorem at_most_five_wrong_codes_are_judged_in_any_window (times : List Int) (order : times.Pairwise (· ≤ ·))
    (start : Int) : within start (refuseAll ([], []) times).2 ≤ 5 := by
  cases times with
  | nil => exact Nat.zero_le 5
  | cons first rest =>
    have empty : Sound ([], []) first := ⟨by simp, fun _ _ => rfl, fun _ => Nat.zero_le 5⟩
    have ⟨_, s⟩ := all_sound (first :: rest) ([], []) first empty
      (List.pairwise_cons.mpr ⟨fun x m => by
        rcases List.mem_cons.mp m with e | e
        · omega
        · exact (List.pairwise_cons.mp order).1 x e, order⟩)
    exact s.few start

/-- `Store.checkSecondFactor` with an accepted code, or an unused recovery code: the count is cleared. -/
def accept (state : List Int × List Int) : List Int × List Int := ([], state.2)

/-- Why no theorem here carries B-BR-BO-65: a right code between them lets ten wrong codes be
judged in ten seconds, and the rule allows five in any 15 minutes. -/
theorem ten_wrong_codes_are_judged_around_a_right_one :
    within 0 (refuseAll (accept (refuseAll ([], []) [0, 1000, 2000, 3000, 4000]))
      [5000, 6000, 7000, 8000, 9000]).2 = 10 := by decide

theorem oldest_spec (l : List Int) (h : l ≠ []) : oldest l ∈ l ∧ ∀ x ∈ l, oldest l ≤ x := by
  induction l with
  | nil => exact absurd rfl h
  | cons a rest ih =>
    cases rest with
    | nil => simp [oldest]
    | cons b tail =>
      have ⟨m, low⟩ := ih (by simp)
      have e : oldest (a :: b :: tail) = min a (oldest (b :: tail)) := rfl
      rw [e]
      refine ⟨?_, ?_⟩
      · by_cases c : a ≤ oldest (b :: tail)
        · rw [Int.min_eq_left c]; exact List.mem_cons_self
        · rw [Int.min_eq_right (by omega)]; exact List.mem_cons_of_mem _ m
      · intro x mx
        rcases List.mem_cons.mp mx with e | e
        · omega
        · have := low x e; omega

/-- The wait that the person reads is the true one: until then every code is refused, and at its
end the oldest refusal left the window and a code is judged again. -/
theorem the_wait_ends_when_the_oldest_refusal_leaves (failures : List Int) (now wait : Int)
    (h : locked failures now = some wait) (five : (recent failures now).length = 5)
    (past : ∀ at_ ∈ failures, at_ ≤ now) :
    0 < wait ∧ wait ≤ window ∧ (∀ t, 0 ≤ t → t < wait → (locked failures (now + t)).isSome = true) ∧
      locked failures (now + wait) = none := by
  have full : recent failures now ≠ [] := by intro e; rw [e] at five; simp at five
  have ⟨inside, low⟩ := oldest_spec _ full
  have fresh : ∀ x ∈ recent failures now, x ∈ failures ∧ now - x < window := by
    intro x m; simpa [recent] using m
  have young := fresh _ inside
  have before := past _ young.1
  unfold locked at h
  split at h
  · cases h
  · injection h with h
    have e : wait = oldest (recent failures now) + window - now := by omega
    refine ⟨by omega, by omega, ?_, ?_⟩
    · intro t start t_
      have keep : recent failures (now + t) = recent failures now := by
        rw [← recent_again failures now (now + t) (by omega)]
        apply List.filter_eq_self.mpr
        intro x m
        have := low x m
        simp only [decide_eq_true_eq]; omega
      unfold locked
      rw [keep, five]
      simp [limit]
    · have fewer : (recent failures (now + wait)).length < 5 := by
        rw [← recent_again failures now (now + wait) (by omega), ← five]
        apply Nat.lt_of_le_of_ne (List.length_filter_le _ _)
        intro same
        have := List.length_filter_eq_length_iff.mp same _ inside
        simp only [decide_eq_true_eq] at this
        omega
      unfold locked
      rw [ite_eq_left (by simpa [limit] using fewer)]

/-! ### Cases for the code -/

/-- `offset` is how far the step of the typed code is from the step of `now`. -/
def stepCases : Array Json :=
  ([1000000000, 1000000019, 1000000020, 1000000021, 1000000049, 1000000050].flatMap fun (now : Nat) =>
    [-2, -1, 0, 1, 2].flatMap fun (offset : Int) => [-3, -2, -1, 0, 1, 2].map fun (used : Int) =>
      let step := stepOf now
      vector (Json.mkObj [("now", now), ("offset", toJson offset), ("digits", 6), ("last", toJson (step + used))])
        (toJson ((matchStep Int.toNat 6 (step + offset).toNat now (step + used)).getD 0))).toArray ++
  (([0, 5, 7, 8] : List Nat).map fun (digits : Nat) =>
    vector (Json.mkObj [("now", (1000000000 : Nat)), ("offset", (0 : Nat)), ("digits", digits), ("last", (0 : Nat))])
      (toJson ((matchStep Int.toNat digits (stepOf 1000000000).toNat 1000000000 0).getD 0))).toArray

/-- `ago` is the age of each refusal in milliseconds; a negative one comes from a clock that was ahead. -/
def lockCases : Array Json :=
  let now : Int := 1000000000000
  let w := window
  let case_ (ago : List Int) : Json :=
    let failures := ago.map (now - ·)
    let answer := locked failures now
    vector (Json.mkObj [("ago", toJson ago)])
      (Json.mkObj [("kept", toJson ((recent failures now).map (now - ·))), ("locked", answer.isSome),
        ("wait", toJson (answer.getD 0))])
  ([[], [0], [0, 0, 0, 0], [0, 0, 0, 0, 0], [4, 3, 2, 1, 0], [0, 1, 2, 3, 4], [w, 3, 2, 1, 0], [w + 1, 3, 2, 1, 0],
    [w, w, w, w, w], [w, 5, 4, 3, 2, 1], [6, 5, 4, 3, 2, 1, 0], [-1, -1, -1, -1, -1], [-3600000, 0, 0, 0, 0],
    [-3600000, -3600000, -3600000, -3600000, -3600000]] ++
    ([w - 2, w - 1, w, w + 1].flatMap fun oldest => [w - 1, w / 2, 1].flatMap fun other =>
      [[oldest, other, 2, 1, 0], [2, other, oldest, 1, 0], [oldest, oldest, other, 1, 0, 0], [oldest, other, 1, 0]])
  ).map case_ |>.toArray

def vectors : List Vectors :=
  [ ⟨"backoffice/totp-step", ["BO-61"], stepCases⟩,
    ⟨"backoffice/code-lock", ["BO-65"], lockCases⟩ ]

end Abastevo.BackofficeFactor
