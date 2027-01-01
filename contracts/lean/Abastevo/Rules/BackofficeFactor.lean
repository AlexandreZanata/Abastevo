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

/-! ### Refused codes (B-BR-BO-65). Times are milliseconds.

A count is two lists: the times that the table keeps, and every code that was judged and refused since the last
accepted one. -/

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

theorem Sound.later {state : List Int × List Int} {now : Int} (s : Sound state now) (next : Int) (h : now ≤ next) :
    Sound state next :=
  ⟨fun x m => by have := s.past x m; omega, fun later l => s.same later (by omega), s.few⟩

theorem refuse_sound (state : List Int × List Int) (now next : Int) (h : now ≤ next) (s : Sound state now) :
    Sound (refuse state next) next := by
  unfold refuse
  split
  · exact s.later next h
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

/-- What a person sends when a code is asked for. -/
inductive Typed
  | missing | wrong | right
  /-- A right code whose time step was already used. -/
  | used
  /-- An unused recovery code. -/
  | recovery
  /-- A recovery code that was used before, or that nobody has. -/
  | oldRecovery
  deriving DecidableEq, Repr

namespace Typed
def all : List Typed := [missing, wrong, right, used, recovery, oldRecovery]
def code : Typed → String
  | missing => "MISSING" | wrong => "WRONG" | right => "RIGHT" | used => "USED" | recovery => "RECOVERY"
  | oldRecovery => "OLD_RECOVERY"
end Typed

inductive Verdict | asked | refused | accepted | wait (ms : Int)
  deriving DecidableEq, Repr

/-- One person: the count of the login and the one of disabling the second factor. -/
structure Person where
  login : List Int × List Int := ([], [])
  disable : List Int × List Int := ([], [])
  deriving DecidableEq, Repr

structure Attempt where
  now : Int
  typed : Typed
  disabling : Bool := false
  /-- Where it comes from; no answer depends on it. -/
  address : Nat := 0
  deriving DecidableEq, Repr

def Person.count (p : Person) (disabling : Bool) : List Int × List Int := if disabling then p.disable else p.login

/-- One more refused code. -/
def Person.wrong (p : Person) (disabling : Bool) (now : Int) : Person :=
  if disabling then { p with disable := refuse p.disable now } else { p with login := refuse p.login now }

/-- `Store.checkSecondFactor`, in the order of the code. An accepted code clears the count of the login; one that
disables the second factor deletes both with it. -/
def Person.judge (p : Person) (a : Attempt) : Verdict × Person :=
  let free (yes : Verdict × Person) : Verdict × Person :=
    match locked (p.count a.disabling).1 a.now with
    | some ms => (.wait ms, p)
    | none => yes
  match a.typed with
  | .missing => (.asked, p)
  | .recovery => (.accepted, { p with login := ([], []) })
  | .wrong | .oldRecovery => free (.refused, p.wrong a.disabling a.now)
  | .used => free (.refused, p)
  | .right => free (.accepted, { p with login := ([], []) })

def Person.play (p : Person) (attempts : List Attempt) : Person := attempts.foldl (fun p a => (p.judge a).2) p

theorem judge_sound (p : Person) (now : Int) (a : Attempt) (h : now ≤ a.now)
    (s : Sound p.login now ∧ Sound p.disable now) :
    Sound (p.judge a).2.login a.now ∧ Sound (p.judge a).2.disable a.now := by
  have same := And.intro (s.1.later a.now h) (s.2.later a.now h)
  have clear : Sound ([], []) a.now := ⟨by simp, fun _ _ => rfl, fun _ => Nat.zero_le 5⟩
  have more : Sound (p.wrong a.disabling a.now).login a.now ∧ Sound (p.wrong a.disabling a.now).disable a.now := by
    unfold Person.wrong
    split
    · exact ⟨same.1, refuse_sound _ now _ h s.2⟩
    · exact ⟨refuse_sound _ now _ h s.1, same.2⟩
  unfold Person.judge
  cases a.typed <;> dsimp only
  · exact same
  · split
    · exact same
    · exact more
  · split
    · exact same
    · exact ⟨clear, same.2⟩
  · split <;> exact same
  · exact ⟨clear, same.2⟩
  · split
    · exact same
    · exact more

/-- Whatever a person sends, in whatever order and from any address, at most five codes are judged and refused in any
15 minutes, wherever the window starts, counted since the last accepted one; and disabling has its own five. -/
@[rule "BO-65"]
theorem at_most_five_refused_codes_since_the_last_accepted_one (attempts : List Attempt)
    (order : (attempts.map (·.now)).Pairwise (· ≤ ·)) (start : Int) :
    within start (Person.play {} attempts).login.2 ≤ 5 ∧ within start (Person.play {} attempts).disable.2 ≤ 5 := by
  have go : ∀ (attempts : List Attempt) (p : Person) (now : Int), Sound p.login now ∧ Sound p.disable now →
      (now :: attempts.map (·.now)).Pairwise (· ≤ ·) →
      ∃ last, Sound (p.play attempts).login last ∧ Sound (p.play attempts).disable last := by
    intro attempts
    induction attempts with
    | nil => exact fun p now s _ => ⟨now, s⟩
    | cons a rest ih =>
      intro p now s order
      have ⟨first, others⟩ := List.pairwise_cons.mp order
      exact ih (p.judge a).2 a.now (judge_sound p now a (first a.now (by simp)) s) others
  cases attempts with
  | nil => exact ⟨Nat.zero_le 5, Nat.zero_le 5⟩
  | cons a rest =>
    have empty : Sound ([], []) a.now := ⟨by simp, fun _ _ => rfl, fun _ => Nat.zero_le 5⟩
    have ⟨_, s⟩ := go (a :: rest) {} a.now ⟨empty, empty⟩ (List.pairwise_cons.mpr ⟨fun x m => by
      rcases List.mem_cons.mp m with e | e
      · exact Int.le_of_eq e.symm
      · exact (List.pairwise_cons.mp order).1 x e, order⟩)
    exact ⟨s.1.few start, s.2.few start⟩

/-- While the person waits every code is refused unjudged, a right one too, and nothing is written. Only an unused
recovery code opens, and without a code the answer is still the question. -/
@[rule "BO-65"]
theorem while_waiting_only_an_unused_recovery_code_opens (p : Person) (a : Attempt) (ms : Int)
    (waits : locked (p.count a.disabling).1 a.now = some ms) :
    (a.typed = .recovery → (p.judge a).1 = .accepted) ∧ (a.typed = .missing → p.judge a = (.asked, p)) ∧
      (a.typed ≠ .recovery → a.typed ≠ .missing → p.judge a = (.wait ms, p)) := by
  unfold Person.judge
  cases a.typed <;> simp [waits]

/-- What the count holds: an accepted code clears it, a missing one and a right one that was already used leave it as it
was, and the refusals of a login and those of disabling never touch each other. -/
@[rule "BO-65"]
theorem only_a_refused_guess_is_counted (p : Person) (a : Attempt) :
    ((p.judge a).1 = .accepted → (p.judge a).2.login = ([], [])) ∧
      (a.typed = .missing ∨ a.typed = .used → (p.judge a).2 = p) ∧
      (a.typed = .wrong ∨ a.typed = .oldRecovery →
        if a.disabling then (p.judge a).2.login = p.login else (p.judge a).2.disable = p.disable) := by
  unfold Person.judge
  cases locked (p.count a.disabling).1 a.now <;> cases a.typed <;> cases a.disabling <;> simp [Person.wrong]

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
@[rule "BO-65"]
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

/-- A story is what one person sends, in order. The times are milliseconds from its start, and each attempt comes from
another address than the one before. -/
def story (attempts : List Attempt) : Json :=
  let base : Int := 1000000000000
  let (said, person) := attempts.foldl (fun (said, p) a =>
    let (verdict, next) := p.judge { a with now := base + a.now }
    (said ++ [match verdict with
      | .asked => ("ASKED", (0 : Int)) | .refused => ("REFUSED", 0) | .accepted => ("ACCEPTED", 0)
      | .wait ms => ("WAIT", ms)], next)) (([] : List (String × Int)), ({} : Person))
  vector (Json.arr (attempts.mapIdx fun i a => Json.mkObj [("at", toJson a.now), ("typed", a.typed.code),
      ("disabling", a.disabling), ("address", toJson (i % 3 : Nat))]).toArray)
    (Json.mkObj [("answers", toJson (said.map (·.1))), ("waits", toJson (said.map (·.2))),
      ("login", toJson (person.login.1.map (· - base))), ("disable", toJson (person.disable.1.map (· - base)))])

def countCases : Array Json :=
  let w := window
  let wrong (n : Nat) (from_ : Int := 0) (disabling : Bool := false) : List Attempt :=
    (List.range n).map fun (i : Nat) => { now := from_ + 1000 * (i : Int), typed := .wrong, disabling }
  let one (now : Int) (typed : Typed) (disabling : Bool := false) : List Attempt := [{ now, typed, disabling }]
  let stories : List (List Attempt) :=
    (Typed.all.flatMap fun t => [[], wrong 4, wrong 5].map fun before => before ++ one 5000 t ++ one 5001 .right) ++
    -- The edge of the window: the oldest refusal leaves at exactly 15 minutes.
    ([w - 1, w, w + 999, w + 1000].flatMap fun t => [Typed.right, .wrong, .used].map fun typed =>
      wrong 5 ++ one t typed ++ one (t + 1) .right) ++
    -- An accepted code starts the count again; a used one and a missing one do not add to it.
    [wrong 4 ++ one 4000 .right ++ wrong 5 5000 ++ one 10000 .right,
      wrong 4 ++ one 4000 .recovery ++ wrong 4 5000 ++ one 9000 .right,
      wrong 5 ++ one 5000 .recovery ++ wrong 5 6000 ++ one 11000 .right ++ one 11001 .recovery,
      wrong 4 ++ (List.replicate 6 (one 4000 .used)).flatten ++ one 4001 .wrong ++ one 4002 .right,
      (List.replicate 6 (one 0 .missing)).flatten ++ wrong 4 ++ one 4000 .right,
      (List.replicate 6 (one 0 .oldRecovery)).flatten ++ one 1 .right,
      -- One refusal long ago, and the window moves with the others.
      one 0 .wrong ++ wrong 4 (w - 4000) ++ one w .wrong ++ one (w + 1) .right,
      -- Each count has its own five.
      wrong 5 0 true ++ one 5000 .right true ++ one 5001 .right ++ one 5002 .wrong true,
      wrong 5 ++ one 5000 .right ++ one 5001 .right true,
      wrong 4 ++ wrong 4 4000 true ++ one 9000 .wrong ++ one 9001 .used true ++ one 9002 .wrong true ++
        one 9003 .right ++ one 9004 .right true,
      wrong 5 0 true ++ one 5000 .recovery true]
  (stories.map story).toArray

def vectors : List Vectors :=
  [ ⟨"backoffice/totp-step", ["BO-61"], stepCases⟩,
    ⟨"backoffice/code-lock", ["BO-65"], lockCases⟩,
    ⟨"backoffice/code-count", ["BO-65"], countCases⟩ ]

end Abastevo.BackofficeFactor
