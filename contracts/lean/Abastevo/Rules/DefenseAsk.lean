import Abastevo.Kernel.Contract

/-! Active defence: one question to the AI providers and what it costs (`docs/security/active-defense.md`, DEF-01,
DEF-13 and DEF-14). Money is in millionths of a dollar. -/

namespace Abastevo.DefenseAsk

open Lean

/-- What the database says about the worst cost of the call. -/
inductive Reserve | granted | refused | lost
  deriving DecidableEq, Repr

/-- `outside`: an answer that is not one entry of each fixed list. -/
inductive Reply | good | outside | failed
  deriving DecidableEq, Repr

structure Provider where
  /-- It failed three times lately. -/
  resting : Bool := false
  failures : Nat := 0
  prepared : Bool := true
  worst : Nat := 62500
  calls : Nat := 40
  reserve : Reserve := .granted
  /-- What the provider says that it charged. -/
  spent : Option Nat := none
  reply : Reply := .good
  deriving DecidableEq, Repr

structure Round where
  /-- Whose answer goes on. -/
  answer : Option Nat := none
  failure : String := ""
  /-- Every reservation asked for: provider, worst cost and calls allowed today. -/
  attempts : List (Nat × Nat × Nat) := []
  asked : List (Nat × Provider) := []
  booked : List Nat := []
  corrections : List Int := []
  /-- Who starts to rest after this round. -/
  rests : List Nat := []

/-- One in four calls of the day is only for the owner. -/
def most (owner : Bool) (calls : Nat) : Nat := if owner then calls else calls - calls / 4

def Round.tired (i : Nat) (p : Provider) (r : Round) : Round :=
  if 3 ≤ p.failures + 1 then { r with rests := i :: r.rests } else r

/-- `Keeper.ask`: the providers in order, each one once. -/
def ask (owner : Bool) (i : Nat) (failure : String) : List Provider → Round
  | [] => { failure := failure }
  | p :: rest =>
    if owner = false ∧ p.resting = true then ask owner (i + 1) failure rest
    else if p.prepared = false then (ask owner (i + 1) "bad_question" rest).tired i p
    else
      let attempt := (i, p.worst, most owner p.calls)
      match p.reserve with
      | .lost => { failure := "storage", attempts := [attempt] }
      | .refused =>
        let r := ask owner (i + 1) "ceiling" rest
        { r with attempts := attempt :: r.attempts }
      | .granted =>
        let book (r : Round) : Round := { r with
          attempts := attempt :: r.attempts, asked := (i, p) :: r.asked, booked := p.worst :: r.booked,
          corrections := match p.spent with
            | some s => ((s : Int) - p.worst) :: r.corrections
            | none => r.corrections }
        match p.reply with
        | .good => book { answer := some i }
        | .outside => book ((ask owner (i + 1) "failed" rest).tired i p)
        | .failed => book ((ask owner (i + 1) "provider_down" rest).tired i p)

theorem tired_keeps (i : Nat) (p : Provider) (r : Round) : (r.tired i p).asked = r.asked ∧
    (r.tired i p).booked = r.booked ∧ (r.tired i p).corrections = r.corrections ∧ (r.tired i p).answer = r.answer := by
  unfold Round.tired; split <;> simp

/-- A call that was paid for: what the provider says, or the worst when it does not say. -/
def cost (p : Provider) : Int := match p.spent with | some s => s | none => p.worst

def Round.ledger (r : Round) : Int := (r.booked.map Int.ofNat).sum + r.corrections.sum

/-- The books are exact. For every call they hold what the provider charged, and the whole reservation when the answer
or the price never came. No call is left out and no money comes back that was not proved unspent. -/
@[rule "DEF-14"]
theorem the_books_hold_every_call (owner : Bool) (providers : List Provider) (i : Nat) (failure : String) :
    (ask owner i failure providers).ledger = ((ask owner i failure providers).asked.map fun a => cost a.2).sum := by
  induction providers generalizing i failure with
  | nil => simp [ask, Round.ledger]
  | cons p rest ih =>
    unfold ask
    split
    · exact ih _ _
    · split
      · have t := tired_keeps i p (ask owner (i + 1) "bad_question" rest)
        simp only [Round.ledger, t.1, t.2.1, t.2.2.1]
        exact ih _ _
      · simp only
        split
        · simp [Round.ledger]
        · exact ih _ _
        · split
          · cases s : p.spent <;> simp [Round.ledger, cost, s] <;> omega
          · have t := tired_keeps i p (ask owner (i + 1) "failed" rest)
            have := ih (i + 1) "failed"
            simp only [Round.ledger] at this
            cases s : p.spent with
            | none =>
              have c : cost p = p.worst := by simp [cost, s]
              simp only [Round.ledger, t, List.map_cons, List.sum_cons, c, Int.ofNat_eq_natCast] at this ⊢
              omega
            | some v =>
              have c : cost p = v := by simp [cost, s]
              simp only [Round.ledger, t, List.map_cons, List.sum_cons, c, Int.ofNat_eq_natCast] at this ⊢
              omega
          · have t := tired_keeps i p (ask owner (i + 1) "provider_down" rest)
            have := ih (i + 1) "provider_down"
            simp only [Round.ledger] at this
            cases s : p.spent with
            | none =>
              have c : cost p = p.worst := by simp [cost, s]
              simp only [Round.ledger, t, List.map_cons, List.sum_cons, c, Int.ofNat_eq_natCast] at this ⊢
              omega
            | some v =>
              have c : cost p = v := by simp [cost, s]
              simp only [Round.ledger, t, List.map_cons, List.sum_cons, c, Int.ofNat_eq_natCast] at this ⊢
              omega

/-- Nobody is asked before the database took the worst cost out of the day, and no provider is asked twice. -/
@[rule "DEF-14"]
theorem no_call_without_a_reservation (owner : Bool) (providers : List Provider) (i : Nat) (failure : String) :
    (∀ a ∈ (ask owner i failure providers).asked, a.2.reserve = .granted ∧ i ≤ a.1) ∧
      ((ask owner i failure providers).asked.map Prod.fst).Pairwise (· < ·) := by
  induction providers generalizing i failure with
  | nil => simp [ask]
  | cons p rest ih =>
    have later (f : String) : ∀ a ∈ (ask owner (i + 1) f rest).asked, a.2.reserve = .granted ∧ i ≤ a.1 :=
      fun a m => ⟨((ih (i + 1) f).1 a m).1, by have := ((ih (i + 1) f).1 a m).2; omega⟩
    have next (f : String) : ∀ j ∈ (ask owner (i + 1) f rest).asked.map Prod.fst, i < j := by
      intro j m
      obtain ⟨a, is_in, rfl⟩ := List.mem_map.mp m
      have := ((ih (i + 1) f).1 a is_in).2
      omega
    unfold ask
    split
    · exact ⟨later _, (ih _ _).2⟩
    · split
      · rw [(tired_keeps _ _ _).1]; exact ⟨later _, (ih _ _).2⟩
      · simp only
        split
        · simp
        · exact ⟨later _, (ih _ _).2⟩
        · rename_i granted
          split
          · simp [granted]
          · simp only [(tired_keeps _ _ _).1, List.map_cons, List.pairwise_cons]
            refine ⟨fun a m => ?_, next _, (ih _ _).2⟩
            rcases List.mem_cons.mp m with rfl | m
            · exact ⟨granted, Nat.le_refl _⟩
            · exact later _ a m
          · simp only [(tired_keeps _ _ _).1, List.map_cons, List.pairwise_cons]
            refine ⟨fun a m => ?_, next _, (ih _ _).2⟩
            rcases List.mem_cons.mp m with rfl | m
            · exact ⟨granted, Nat.le_refl _⟩
            · exact later _ a m

/-- What goes on is one entry of each fixed list, from a provider that was asked. Everything else that a provider says
is thrown away: there is a code of ours and no answer. -/
@[rule "DEF-13" "DEF-01"]
theorem only_a_listed_answer_goes_on (owner : Bool) (providers : List Provider) (i j : Nat) (failure : String)
    (answered : (ask owner i failure providers).answer = some j) :
    ∃ p, (j, p) ∈ (ask owner i failure providers).asked ∧ p.reply = .good := by
  induction providers generalizing i failure with
  | nil => simp [ask] at answered
  | cons p rest ih =>
    unfold ask at answered ⊢
    split at answered
    · rename_i skip
      rw [ite_eq_left skip]; exact ih _ _ answered
    · rename_i skip
      rw [ite_eq_right skip]
      split at answered
      · rename_i unprepared
        rw [ite_eq_left unprepared, (tired_keeps _ _ _).1]
        rw [(tired_keeps _ _ _).2.2.2] at answered
        exact ih _ _ answered
      · rename_i prepared
        rw [ite_eq_right prepared]
        simp only at answered ⊢
        split at answered
        · simp at answered
        · rename_i refused
          exact ih _ _ answered
        · rename_i granted
          split at answered
          · rename_i good
            simp only [Option.some.injEq] at answered
            exact ⟨p, by simp [answered], good⟩
          · obtain ⟨q, m, good⟩ := ih _ _ (by simpa [tired_keeps] using answered)
            exact ⟨q, by simp [tired_keeps, m], good⟩
          · obtain ⟨q, m, good⟩ := ih _ _ (by simpa [tired_keeps] using answered)
            exact ⟨q, by simp [tired_keeps, m], good⟩

/-- Without a provider that answers there is an empty diagnosis with its reason, never a wait or an error. -/
@[rule "DEF-01"]
theorem without_an_answer_there_is_a_reason (owner : Bool) (providers : List Provider) (i : Nat) (failure : String)
    (given : failure ≠ "") :
    (ask owner i failure providers).answer = none ↔ (ask owner i failure providers).failure ≠ "" := by
  induction providers generalizing i failure with
  | nil => simp [ask, given]
  | cons p rest ih =>
    have tired (r : Round) : (r.tired i p).failure = r.failure := by unfold Round.tired; split <;> rfl
    unfold ask
    split
    · exact ih _ _ given
    · split
      · rw [(tired_keeps _ _ _).2.2.2, tired]; exact ih _ _ (by decide)
      · simp only
        split
        · simp
        · exact ih _ _ (by decide)
        · split
          · simp
          · simp only [(tired_keeps _ _ _).2.2.2, tired]; exact ih _ _ (by decide)
          · simp only [(tired_keeps _ _ _).2.2.2, tired]; exact ih _ _ (by decide)

/-! ### Cases for the code -/

def Reserve.text : Reserve → String | granted => "granted" | refused => "refused" | lost => "lost"
def Reply.text : Reply → String | good => "good" | outside => "outside" | failed => "failed"
def optional (n : Option Nat) : Json := match n with | some n => .num n | none => .null

def Provider.json (p : Provider) : Json := Json.mkObj
  [("resting", p.resting), ("failures", p.failures), ("prepared", p.prepared), ("worst", p.worst), ("calls", p.calls),
    ("reserve", p.reserve.text), ("spent", optional p.spent), ("reply", p.reply.text)]

def numbers (l : List Nat) : Json := .arr (l.map fun (n : Nat) => Json.num n).toArray

def Round.json (r : Round) : Json := Json.mkObj
  [("answer", optional r.answer), ("failure", r.failure),
    ("attempts", .arr (r.attempts.map fun (i, w, m) => numbers [i, w, m]).toArray),
    ("asked", numbers (r.asked.map Prod.fst)),
    ("corrections", .arr (r.corrections.map fun (n : Int) => Json.num n).toArray),
    ("rests", numbers r.rests)]

def variants : List Provider :=
  [ {}, { spent := some 31250 }, { spent := some 62500 }, { spent := some 125000, reply := .failed },
    { spent := some 0 },
    { reply := .outside, spent := some 31250 }, { reply := .outside, failures := 2 }, { reply := .failed },
    { reply := .failed, failures := 1 }, { reply := .failed, failures := 2 }, { resting := true },
    { prepared := false },
    { prepared := false, failures := 2 }, { reserve := .refused, failures := 2 }, { reserve := .lost } ]

def questions : List (List Provider) :=
  let second : List Provider :=
    [{ worst := 125000, calls := 7, spent := some 125000 }, { reply := .failed, calls := 3 }]
  [[]] ++ variants.map (fun p => [p]) ++ variants.flatMap (fun p => second.map fun q => [p, q]) ++
    [[{ reply := .failed }, { reserve := .refused }, { reply := .outside }, { spent := some 62500 }],
      [{ resting := true }, { resting := true }], [{ reply := .failed }, { reserve := .lost }, ({} : Provider)]]

/-- An empty list is `no_provider`; a round that skips everybody is `resting`. -/
def question (owner : Bool) (providers : List Provider) : Round :=
  if providers = [] then { failure := "no_provider" } else ask owner 0 "resting" providers

def cases : Array Json :=
  (questions.flatMap fun q => [true, false].map fun (owner : Bool) =>
    vector (Json.mkObj [("owner", owner), ("providers", .arr (q.map Provider.json).toArray)])
      (question owner q).json).toArray

def vectors : List Vectors := [⟨"defense/ask", ["DEF-01", "DEF-13", "DEF-14"], cases⟩]

end Abastevo.DefenseAsk
