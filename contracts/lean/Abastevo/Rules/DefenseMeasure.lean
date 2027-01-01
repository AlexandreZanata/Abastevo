import Abastevo.Kernel.Contract

/-! Active defence: who is slowed down, since when and until when (`docs/security/active-defense.md`).
Times are minutes. -/

namespace Abastevo.DefenseMeasure

open Lean

inductive Mode | off | observe | suggest | act
  deriving DecidableEq, Repr

namespace Mode
def code : Mode → String | off => "off" | observe => "observe" | suggest => "suggest" | act => "act"
def rank : Mode → Nat | off => 0 | observe => 1 | suggest => 2 | act => 3
end Mode

/-- A measure is about one client and one group: public reads, or proofs of identity. -/
structure Key where
  client : Nat
  reads : Bool
  deriving DecidableEq, Repr

/-- The private policy. `alone` names the groups that mode `act` may slow without asking. -/
structure Policy where
  first : Nat
  longest : Nat
  grace : Nat
  atOnce : Nat
  perHour : Nat
  alone : Bool → Bool

/-! The outer limits of the code (`domain.hardLongest` and its neighbours). -/
def hardLongest : Nat := 6 * 60
def hardAtOnce : Nat := 100
def hardPerHour : Nat := 200
def maxHolds : Nat := 2000
/-- A measure within this time of the last one is a repeat. -/
def reuse : Nat := 6 * 60

/-- `domain.hold`: a client that is or was slowed. -/
structure Hold where
  key : Key
  since : Nat
  until_ : Option Nat
  ended : Nat
  released : Option Nat
  repeats : Nat
  deriving DecidableEq, Repr

def Hold.slows (now : Nat) (h : Hold) : Bool := h.until_.any fun u => decide (now < u)

structure State where
  mode : Mode := .off
  fresh : Bool := true
  holds : List Hold := []
  /-- The clock hour in which each measure started, since the defence was last turned on. -/
  starts : List Nat := []

def State.find (s : State) (k : Key) : Option Hold := s.holds.find? fun h => h.key = k
def State.slowed (s : State) (now : Nat) (k : Key) : Bool := s.holds.any fun h => h.key = k && h.slows now
def State.active (s : State) (now : Nat) : Nat := s.holds.countP (Hold.slows now)

/-- New measures of the last hour: this clock hour, and the part of the one before that is still covered. -/
def State.lately (s : State) (now : Nat) : Nat :=
  s.starts.count (now / 60) + s.starts.countP (fun b => b + 1 = now / 60) * (60 - now % 60) / 60

/-- A measure that is over, although no cycle came since. -/
def settle (now : Nat) (h : Hold) : Hold :=
  match h.until_ with
  | some u => if u ≤ now then { h with until_ := none, ended := u } else h
  | none => h

def length (p : Policy) (repeats : Nat) : Nat := min (p.first * 2 ^ min repeats 10) (min p.longest hardLongest)

/-- The next measure of a client, after `old`. -/
def next (p : Policy) (now : Nat) (k : Key) (old : Option Hold) : Hold :=
  let repeats := match old with
    | some h => if now - h.ended < reuse then h.repeats + 1 else 0
    | none => 0
  ⟨k, now, some (now + length p repeats), 0, none, repeats⟩

/-- There is no place for one more. -/
def noRoom (p : Policy) (now : Nat) (s : State) (k : Key) : Bool :=
  (s.find k).isNone && decide (maxHolds ≤ s.holds.length) || decide (min p.atOnce hardAtOnce ≤ s.active now) ||
    decide (min p.perHour hardPerHour ≤ s.lately now)

/-- `Engine.slow`. -/
def slow (p : Policy) (now : Nat) (s : State) (k : Key) : State :=
  let s := { s with holds := s.holds.map fun h => if h.key = k then settle now h else h }
  if s.fresh = false ∨ noRoom p now s k = true then s
  else { s with
    holds := next p now k (s.find k) :: s.holds.filter (fun h => h.key ≠ k), starts := now / 60 :: s.starts }

def inGrace (p : Policy) (now : Nat) (h : Hold) : Bool := h.released.any fun r => decide (now - r < p.grace)

/-- A client passes the threshold of a rule: `Engine.fire`. -/
def attack (p : Policy) (now : Nat) (s : State) (k : Key) : State :=
  if s.mode ≠ .act ∨ s.slowed now k = true ∨ (s.find k).any (inGrace p now) = true ∨ p.alone k.reads = false then s
  else slow p now s k

/-- The owner approves what is on the screen: `Engine.Approve`, right after the client was seen. -/
def approve (p : Policy) (now : Nat) (s : State) (k : Key) : State :=
  let s := attack p now s k
  if s.mode.rank < 2 ∨ s.fresh = false ∨ s.slowed now k = true then s else slow p now s k

/-- `Engine.end` on a measure in force. -/
def finish (now : Nat) (release : Bool) (h : Hold) : Hold :=
  if h.until_.isSome then
    { h with until_ := none, ended := now, released := if release then some now else h.released }
  else h

/-- `Engine.Tick`: what is over ends, and what is long over is forgotten. -/
def tick (p : Policy) (now : Nat) (s : State) : State :=
  { s with holds := (s.holds.map fun h => if h.slows now then h else finish now false h).filter fun h =>
      h.until_.isSome || decide (now - h.ended < max reuse p.grace) }

/-- `Engine.SetMode`. -/
def setMode (now : Nat) (s : State) (m : Mode) : State :=
  if s.mode.rank ≤ m.rank then { s with mode := m }
  else if m = .off then { s with mode := .off, holds := [], starts := [] }
  else { s with mode := m, holds := s.holds.map (finish now false) }

inductive Op
  | attack (k : Key)
  | approve (k : Key)
  | release (client : Nat)
  | releaseAll
  | tick
  | mode (m : Mode)
  | fresh (b : Bool)

def step (p : Policy) (now : Nat) (s : State) : Op → State
  | .attack k => DefenseMeasure.attack p now s k
  | .approve k => DefenseMeasure.approve p now s k
  | .release c => { s with holds := s.holds.map fun h => if h.key.client = c then finish now true h else h }
  | .releaseAll => { s with holds := s.holds.map (finish now true) }
  | .tick => DefenseMeasure.tick p now s
  | .mode m => setMode now s m
  | .fresh b => { s with fresh := b }

/-- Any history of a process, with the time of each event. -/
def run (p : Policy) (s : State) (history : List (Nat × Op)) : State :=
  history.foldl (fun s e => step p e.1 s e.2) s

/-! ### What every event does to the holds -/

theorem holds_of_slow {p : Policy} {P : Hold → Prop} {now : Nat} {s : State} {k : Key} (all : ∀ h ∈ s.holds, P h)
    (settled : ∀ h, P h → P (settle now h)) (new : ∀ old, P (next p now k old)) :
    ∀ h ∈ (slow p now s k).holds, P h := by
  have mapped : ∀ h ∈ s.holds.map (fun h => if h.key = k then settle now h else h), P h := by
    intro h m
    obtain ⟨g, g_in, rfl⟩ := List.mem_map.mp m
    split
    · exact settled g (all g g_in)
    · exact all g g_in
  unfold slow
  simp only
  split
  · exact mapped
  · intro h m
    rcases List.mem_cons.mp m with rfl | m
    · exact new _
    · exact mapped h (List.mem_filter.mp m).1

theorem holds_of_attack {p : Policy} {P : Hold → Prop} {now : Nat} {s : State} {k : Key} (all : ∀ h ∈ s.holds, P h)
    (settled : ∀ h, P h → P (settle now h)) (new : ∀ old, P (next p now k old)) :
    ∀ h ∈ (attack p now s k).holds, P h := by
  unfold attack
  split
  · exact all
  · exact holds_of_slow all settled new

/-- An event that starts no measure. -/
def Op.starts : Op → Bool
  | .attack _ | .approve _ => true
  | _ => false

theorem holds_of_quiet {p : Policy} {P : Hold → Prop} {now : Nat} {s : State} {op : Op} (quiet : op.starts = false)
    (all : ∀ h ∈ s.holds, P h) (finished : ∀ h r, P h → P (finish now r h)) : ∀ h ∈ (step p now s op).holds, P h := by
  have mapped (f : Hold → Hold) (keep : ∀ h, P h → P (f h)) : ∀ h ∈ s.holds.map f, P h := by
    intro h m
    obtain ⟨g, g_in, rfl⟩ := List.mem_map.mp m
    exact keep g (all g g_in)
  cases op with
  | attack k => simp [Op.starts] at quiet
  | approve k => simp [Op.starts] at quiet
  | release c => exact mapped _ fun h ok => by split <;> first | exact finished h _ ok | exact ok
  | releaseAll => exact mapped _ fun h ok => finished h _ ok
  | tick =>
    intro h m
    exact mapped _ (fun h ok => by split <;> first | exact ok | exact finished h _ ok) h (List.mem_filter.mp m).1
  | mode m =>
    simp only [step, setMode]
    split
    · exact all
    · split
      · simp
      · exact mapped _ fun h ok => finished h _ ok
  | fresh b => exact all

theorem holds_of_step {p : Policy} {P : Hold → Prop} {now : Nat} {s : State} (op : Op) (all : ∀ h ∈ s.holds, P h)
    (settled : ∀ h, P h → P (settle now h)) (finished : ∀ h r, P h → P (finish now r h))
    (new : ∀ k, op = .attack k ∨ op = .approve k → ∀ old, P (next p now k old)) :
    ∀ h ∈ (step p now s op).holds, P h := by
  cases op with
  | attack k => exact holds_of_attack all settled (new k (.inl rfl))
  | approve k =>
    have first := holds_of_attack (p := p) all settled (new k (.inr rfl))
    simp only [step, approve]
    split
    · exact first
    · exact holds_of_slow first settled (new k (.inr rfl))
  | release | releaseAll | tick | mode | fresh => exact holds_of_quiet rfl all finished

theorem holds_of_run {p : Policy} (P : Hold → Prop) (s : State) (history : List (Nat × Op)) (all : ∀ h ∈ s.holds, P h)
    (settled : ∀ e ∈ history, ∀ h, P h → P (settle e.1 h)) (finished : ∀ e ∈ history, ∀ h r, P h → P (finish e.1 r h))
    (new : ∀ e ∈ history, ∀ k old, P (next p e.1 k old)) : ∀ h ∈ (run p s history).holds, P h := by
  induction history generalizing s with
  | nil => exact all
  | cons e rest ih =>
    have here := List.mem_cons_self (a := e) (l := rest)
    exact ih _ (holds_of_step e.2 all (settled e here) (finished e here) fun k _ => new e here k)
      (fun e m => settled e (List.mem_cons_of_mem _ m)) (fun e m => finished e (List.mem_cons_of_mem _ m))
      (fun e m => new e (List.mem_cons_of_mem _ m))

theorem settle_until (now : Nat) (h : Hold) (u : Nat) (e : (settle now h).until_ = some u) :
    h.until_ = some u ∧ settle now h = h := by
  unfold settle at e ⊢
  split at e
  · split at e
    · simp at e
    · rename_i a b; simp [a, b, ← e]
  · rename_i a; simp [a] at e

theorem finish_until (now : Nat) (r : Bool) (h : Hold) : (finish now r h).until_ = none := by
  unfold finish
  split
  · rfl
  · rename_i a; simpa using a

/-! ### Every action ends by itself (DEF-07) -/

/-- Whatever happened up to `last`, whatever the private policy says and however often the measure was repeated: when
nothing new happens, nobody is slowed any more after the longest duration, which is six hours at most. -/
@[rule "DEF-07"]
theorem left_alone_everybody_is_free (p : Policy) (history : List (Nat × Op)) (last now : Nat)
    (past : ∀ e ∈ history, e.1 ≤ last) (later : last + min p.longest hardLongest ≤ now) :
    (run p {} history).active now = 0 := by
  have ends := holds_of_run (p := p) (fun h => ∀ u, h.until_ = some u → u ≤ last + min p.longest hardLongest) {} history
    (by simp)
    (fun e _ h ok u some_ => ok u (settle_until e.1 h u some_).1)
    (fun e _ h r _ u some_ => by simp [finish_until] at some_)
    (fun e m k old u some_ => by
      have := past e m
      simp only [next, Option.some.injEq] at some_
      have short (n : Nat) : length p n ≤ min p.longest hardLongest := Nat.min_le_right _ _
      rw [← some_]
      exact Nat.add_le_add this (short _))
  refine List.countP_eq_zero.mpr fun h m => ?_
  unfold Hold.slows
  cases e : h.until_ with
  | none => simp
  | some u => have := ends h m u e; simp; omega

/-! ### Limits of clients (DEF-07) -/

theorem countP_map_le {f : Hold → Hold} {now : Nat} (less : ∀ h, (f h).slows now = true → h.slows now = true)
    (l : List Hold) : (l.map f).countP (Hold.slows now) ≤ l.countP (Hold.slows now) := by
  rw [List.countP_map]
  exact List.countP_mono_left fun h _ on => less h on

theorem settle_slows (at_ now : Nat) (h : Hold) (on : (settle at_ h).slows now = true) : h.slows now = true := by
  unfold Hold.slows at on ⊢
  cases e : (settle at_ h).until_ with
  | none => simp [e] at on
  | some u => rw [(settle_until at_ h u e).1]; simpa [e] using on

theorem finish_slows (at_ now : Nat) (r : Bool) (h : Hold) : (finish at_ r h).slows now = false := by
  simp [Hold.slows, finish_until]

/-- Settling the holds of one client starts nothing. -/
theorem settled_active (at_ now : Nat) (k : Key) (l : List Hold) :
    (l.map fun h => if h.key = k then settle at_ h else h).countP (Hold.slows now) ≤ l.countP (Hold.slows now) :=
  countP_map_le (fun h on => by split at on <;> first | exact settle_slows at_ now h on | exact on) l

theorem room {p : Policy} {now : Nat} {s : State} {k : Key} (open_ : ¬ noRoom p now s k = true) :
    s.active now < min p.atOnce hardAtOnce ∧ s.lately now < min p.perHour hardPerHour := by
  unfold noRoom at open_
  rw [Bool.or_eq_true, Bool.or_eq_true, not_or, not_or, decide_eq_true_eq, decide_eq_true_eq] at open_
  exact ⟨Nat.lt_of_not_le open_.1.2, Nat.lt_of_not_le open_.2⟩

theorem active_of_slow (p : Policy) (now : Nat) (s : State) (k : Key) :
    (slow p now s k).active now ≤ max (s.active now) (min p.atOnce hardAtOnce) := by
  have settled := settled_active now now k s.holds
  unfold slow
  simp only
  split
  · exact Nat.le_trans settled (Nat.le_max_left _ _)
  · rename_i open_
    have free := (room (not_or.mp open_).2).1
    simp only [State.active] at free
    have kept := (List.filter_sublist (p := fun h : Hold => decide (h.key ≠ k))
      (l := s.holds.map fun h => if h.key = k then settle now h else h)).countP_le (p := Hold.slows now)
    simp only [State.active, List.countP_cons]
    split <;> omega

theorem active_of_attack (p : Policy) (now : Nat) (s : State) (k : Key) :
    (attack p now s k).active now ≤ max (s.active now) (min p.atOnce hardAtOnce) := by
  unfold attack
  split
  · exact Nat.le_max_left _ _
  · exact active_of_slow p now s k

theorem active_of_step (p : Policy) (now : Nat) (s : State) (op : Op) :
    (step p now s op).active now ≤ max (s.active now) (min p.atOnce hardAtOnce) := by
  have mapped (f : Hold → Hold) (less : ∀ h, (f h).slows now = true → h.slows now = true) :
      (s.holds.map f).countP (Hold.slows now) ≤ max (s.active now) (min p.atOnce hardAtOnce) :=
    Nat.le_trans (countP_map_le less s.holds) (Nat.le_max_left _ _)
  have ended (r : Bool) (h : Hold) (on : (finish now r h).slows now = true) : h.slows now = true := by
    simp [finish_slows] at on
  cases op with
  | attack k => exact active_of_attack p now s k
  | approve k =>
    have first := active_of_attack p now s k
    simp only [step, approve]
    split
    · exact first
    · have := active_of_slow p now (attack p now s k) k
      omega
  | release c => exact mapped _ fun h on => by split at on <;> first | exact ended _ h on | exact on
  | releaseAll => exact mapped _ (ended true)
  | tick =>
    exact Nat.le_trans (List.filter_sublist.countP_le)
      (mapped _ fun h on => by split at on <;> first | exact on | exact ended _ h on)
  | mode m =>
    simp only [step, setMode]
    split
    · exact Nat.le_max_left _ _
    · split
      · simp [State.active]
      · exact mapped _ (ended false)
  | fresh b => exact Nat.le_max_left _ _

theorem active_goes_down (s : State) (now later : Nat) (h : now ≤ later) : s.active later ≤ s.active now := by
  refine List.countP_mono_left fun x _ on => ?_
  unfold Hold.slows at on ⊢
  cases e : x.until_ with
  | none => simp [e] at on
  | some u => simp [e] at on ⊢; omega

/-- The clock of a history does not go back. -/
def Ordered : Nat → List (Nat × Op) → Prop
  | _, [] => True
  | now, e :: rest => now ≤ e.1 ∧ Ordered e.1 rest

/-- At no moment are more clients slowed than the policy allows, and never more than a hundred. -/
@[rule "DEF-07"]
theorem never_more_clients_than_the_limit (p : Policy) (history : List (Nat × Op)) (now : Nat)
    (ordered : Ordered 0 history) (late : ∀ e ∈ history, e.1 ≤ now) :
    (run p {} history).active now ≤ min p.atOnce hardAtOnce := by
  have go : ∀ (history : List (Nat × Op)) (s : State) (t : Nat), s.active t ≤ min p.atOnce hardAtOnce →
      Ordered t history → t ≤ now → (∀ e ∈ history, e.1 ≤ now) →
      (run p s history).active now ≤ min p.atOnce hardAtOnce := by
    intro history
    induction history with
    | nil => intro s t ok _ le _; exact Nat.le_trans (active_goes_down s t now le) ok
    | cons e rest ih =>
      intro s t ok ord _ all
      refine ih (step p e.1 s e.2) e.1 ?_ ord.2 (all e List.mem_cons_self) fun e m => all e (List.mem_cons_of_mem _ m)
      have := active_of_step p e.1 s e.2
      have := active_goes_down s t e.1 ord.1
      omega
  exact go history {} 0 (by simp [State.active]) ordered (Nat.zero_le _) late

theorem starts_of_slow (p : Policy) (now : Nat) (s : State) (k : Key) (b : Nat)
    (ok : s.starts.count b ≤ min p.perHour hardPerHour) :
    (slow p now s k).starts.count b ≤ min p.perHour hardPerHour := by
  unfold slow
  simp only
  split
  · exact ok
  · rename_i open_
    have free := (room (not_or.mp open_).2).2
    simp only [State.lately] at free
    simp only [List.count_cons]
    split
    · rename_i same
      have same : now / 60 = b := by simpa using same
      subst same
      omega
    · exact ok

/-- In no hour of the clock are there more new measures than the policy allows, and never more than two hundred. -/
@[rule "DEF-07"]
theorem never_more_new_measures_in_an_hour (p : Policy) (history : List (Nat × Op)) (hour : Nat) :
    (run p {} history).starts.count hour ≤ min p.perHour hardPerHour := by
  have go : ∀ (history : List (Nat × Op)) (s : State), s.starts.count hour ≤ min p.perHour hardPerHour →
      (run p s history).starts.count hour ≤ min p.perHour hardPerHour := by
    intro history
    induction history with
    | nil => intro s ok; exact ok
    | cons e rest ih =>
      intro s ok
      refine ih (step p e.1 s e.2) ?_
      have first (k : Key) : (attack p e.1 s k).starts.count hour ≤ min p.perHour hardPerHour := by
        unfold attack
        split
        · exact ok
        · exact starts_of_slow p e.1 s k hour ok
      cases op : e.2 with
      | attack k => exact first k
      | approve k =>
        simp only [step, approve]
        split
        · exact first k
        · exact starts_of_slow p e.1 _ k hour (first k)
      | mode m =>
        simp only [step, setMode]
        split
        · exact ok
        · split
          · simp
          · exact ok
      | release | releaseAll | tick | fresh => exact ok
  exact go history {} (by simp)

/-! ### Who may be slowed (DEF-03, DEF-18, DEF-07) -/

theorem not_slowed_of_ended {s : State} {k : Key} (over : ∀ h ∈ s.holds, h.key = k → h.until_ = none) (now : Nat) :
    s.slowed now k = false := by
  refine List.any_eq_false.mpr fun h m => ?_
  simp only [Bool.and_eq_true, decide_eq_true_eq, not_and]
  intro mine
  simp [Hold.slows, over h m mine]

/-- Nobody is slowed without the yes of the owner for that client, unless the mode was `act` and the policy lets the
rule act alone. In `observe` and in `suggest` the defence starts nothing by itself. -/
@[rule "DEF-03"]
theorem nobody_is_slowed_without_a_yes (p : Policy) (k : Key) (history : List (Nat × Op)) (now : Nat)
    (no_yes : ∀ e ∈ history, e.2 ≠ .approve k)
    (asks : p.alone k.reads = false ∨ ∀ e ∈ history, e.2 ≠ .mode .act) :
    (run p {} history).slowed now k = false := by
  have go : ∀ (history : List (Nat × Op)) (s : State), (∀ e ∈ history, e.2 ≠ .approve k) →
      (p.alone k.reads = false ∨ s.mode ≠ .act ∧ ∀ e ∈ history, e.2 ≠ .mode .act) →
      (∀ h ∈ s.holds, h.key = k → h.until_ = none) →
      ∀ h ∈ (run p s history).holds, h.key = k → h.until_ = none := by
    intro history
    induction history with
    | nil => intro s _ _ ok; exact ok
    | cons e rest ih =>
      intro s yes ask ok
      have asked := yes e List.mem_cons_self
      have settled : ∀ h, (h.key = k → h.until_ = none) → (settle e.1 h).key = k → (settle e.1 h).until_ = none := by
        intro h ok mine
        have same : (settle e.1 h).key = h.key := by unfold settle; split; split; all_goals rfl
        have none_ := ok (same ▸ mine)
        simp [settle, none_]
      have other (j : Key) (ne : j ≠ k) (old : Option Hold) :
          (next p e.1 j old).key = k → (next p e.1 j old).until_ = none := fun h => absurd h ne
      have first (j : Key) : ∀ h ∈ (attack p e.1 s j).holds, h.key = k → h.until_ = none := by
        by_cases mine : j = k
        · subst mine
          have : attack p e.1 s j = s := by
            unfold attack
            rcases ask with a | a
            · simp [a]
            · simp [a.1]
          rw [this]; exact ok
        · exact holds_of_attack ok settled (other j mine)
      refine ih (step p e.1 s e.2) (fun e m => yes e (List.mem_cons_of_mem _ m)) ?_ ?_
      · refine ask.imp id fun a => ⟨?_, fun e m => a.2 e (List.mem_cons_of_mem _ m)⟩
        have slow_mode (s : State) (j : Key) : (slow p e.1 s j).mode = s.mode := by
          unfold slow; simp only; split <;> rfl
        have attack_mode (j : Key) : (attack p e.1 s j).mode = s.mode := by
          unfold attack; split <;> first | exact rfl | exact slow_mode s j
        have here := a.2 e List.mem_cons_self
        cases op : e.2 with
        | attack j => simp only [step, attack_mode]; exact a.1
        | approve j =>
          simp only [step, approve]
          split
          · rw [attack_mode]; exact a.1
          · rw [slow_mode, attack_mode]; exact a.1
        | mode m =>
          have : m ≠ .act := fun same => here (by rw [op, same])
          simp only [step, setMode]
          split
          · exact this
          · split
            · simp
            · exact this
        | release | releaseAll | tick | fresh => exact a.1
      · cases op : e.2 with
        | attack j => exact first j
        | approve j =>
          have ne : j ≠ k := fun same => asked (by rw [op, same])
          simp only [step, approve]
          split
          · exact first j
          · exact holds_of_slow (first j) settled (other j ne)
        | release | releaseAll | tick | mode | fresh =>
          exact holds_of_quiet rfl ok fun h r _ _ => finish_until _ r h
  exact not_slowed_of_ended (go history {} no_yes (asks.imp id fun a => ⟨by simp, a⟩) (by simp)) now

/-- A lower mode ends every measure at once. -/
@[rule "DEF-03"]
theorem a_lower_mode_frees_everybody (p : Policy) (now later : Nat) (s : State) (m : Mode)
    (lower : m.rank < s.mode.rank) : (step p now s (.mode m)).active later = 0 := by
  have : ¬ s.mode.rank ≤ m.rank := by omega
  simp only [step, setMode, ite_eq_right this]
  split
  · simp [State.active]
  · refine List.countP_eq_zero.mpr fun h m => ?_
    obtain ⟨g, _, rfl⟩ := List.mem_map.mp m
    simp [finish_slows]

theorem slowed_of_slow (p : Policy) (now later : Nat) (s : State) (k other : Key) (ne : other ≠ k) :
    (slow p now s k).slowed later other = s.slowed later other := by
  have mapped : (s.holds.map fun h => if h.key = k then settle now h else h).any
      (fun h => h.key = other && h.slows later) = s.holds.any fun h => h.key = other && h.slows later := by
    rw [List.any_map]
    congr 1
    funext h
    by_cases mine : h.key = k
    · have same : (settle now h).key = h.key := by unfold settle; split; split; all_goals rfl
      have : k ≠ other := fun e => ne e.symm
      simp [mine, same, this]
    · simp [mine]
  unfold slow
  simp only
  split
  · exact mapped
  · have : ¬ k = other := fun e => ne e.symm
    simp only [State.slowed, List.any_cons, List.any_filter, next, this, decide_false, Bool.false_and, Bool.false_or]
    rw [← mapped]
    congr 1
    funext h
    by_cases mine : h.key = other
    · simp [mine, ne]
    · simp [mine]

/-- An approval reaches the client that the owner named, and in the group of that incident. Every other client, and the
other group of the same client, is as before, now and later. -/
@[rule "DEF-18" "DEF-07"]
theorem an_approval_touches_nobody_else (p : Policy) (now later : Nat) (s : State) (k other : Key) (ne : other ≠ k) :
    (step p now s (.approve k)).slowed later other = s.slowed later other := by
  have first : (attack p now s k).slowed later other = s.slowed later other := by
    unfold attack
    split
    · rfl
    · exact slowed_of_slow p now later s k other ne
  simp only [step, approve]
  split
  · exact first
  · rw [slowed_of_slow p now later _ k other ne, first]

/-! ### The way back (DEF-08) -/

/-- One release ends both measures of a client. -/
@[rule "DEF-08"]
theorem a_release_frees_the_client_in_both_groups (p : Policy) (now later : Nat) (s : State) (c : Nat) (reads : Bool) :
    (step p now s (.release c)).slowed later ⟨c, reads⟩ = false := by
  refine not_slowed_of_ended (fun h m mine => ?_) later
  obtain ⟨g, _, rfl⟩ := List.mem_map.mp m
  by_cases his : g.key.client = c
  · simp [his, finish_until]
  · simp [his] at mine
    simp [mine] at his

/-- One order releases everybody. -/
@[rule "DEF-08"]
theorem one_order_frees_everybody (p : Policy) (now later : Nat) (s : State) :
    (step p now s .releaseAll).active later = 0 := by
  refine List.countP_eq_zero.mpr fun h m => ?_
  obtain ⟨g, _, rfl⟩ := List.mem_map.mp m
  simp [finish_slows]

/-- The client was released at `r` and nothing slowed it since. -/
def Freed (r : Nat) (k : Key) (s : State) : Prop :=
  (∃ h ∈ s.holds, h.key = k) ∧
    ∀ h ∈ s.holds, h.key = k → h.until_ = none ∧ h.released = some r ∧ h.ended = r

theorem released_is_freed (p : Policy) (now : Nat) (s : State) (k : Key)
    (was : ∀ h ∈ s.holds, h.key = k → h.until_.isSome = true) (known : ∃ h ∈ s.holds, h.key = k) :
    Freed now k (step p now s (.release k.client)) := by
  obtain ⟨h, m, mine⟩ := known
  have key (g : Hold) : (finish now true g).key = g.key := by unfold finish; split <;> rfl
  refine ⟨⟨_, List.mem_map_of_mem m, by simp [mine, key]⟩, fun g m mine => ?_⟩
  obtain ⟨x, x_in, rfl⟩ := List.mem_map.mp m
  by_cases his : x.key.client = k.client
  · simp only [his, ite_true] at mine ⊢
    have := was x x_in (by rw [← key x]; exact mine)
    simp [finish, this]
  · simp only [his, ite_false] at mine
    exact absurd (by rw [mine]) his

theorem freed_after_slow {p : Policy} {r now : Nat} {k other : Key} {s : State} (free : Freed r k s) (ne : other ≠ k) :
    Freed r k (slow p now s other) := by
  have back : ¬ k = other := fun e => ne e.symm
  have mapped : Freed r k { s with holds := s.holds.map fun h => if h.key = other then settle now h else h } := by
    obtain ⟨⟨h, m, mine⟩, all⟩ := free
    refine ⟨⟨h, List.mem_map.mpr ⟨h, m, by simp [mine, back]⟩, mine⟩, fun g m mine => ?_⟩
    obtain ⟨x, x_in, rfl⟩ := List.mem_map.mp m
    by_cases its : x.key = other
    · have same : (settle now x).key = x.key := by unfold settle; split; split; all_goals rfl
      simp only [its, ite_true, same] at mine
      exact absurd mine ne
    · simp only [its, ite_false] at mine ⊢
      exact all x x_in mine
  unfold slow
  simp only
  split
  · exact mapped
  · obtain ⟨⟨h, m, mine⟩, all⟩ := mapped
    refine ⟨⟨h, List.mem_cons_of_mem _ (List.mem_filter.mpr ⟨m, by simp [mine, back]⟩), mine⟩, fun g m mine => ?_⟩
    rcases List.mem_cons.mp m with rfl | m
    · exact absurd mine ne
    · exact all g (List.mem_filter.mp m).1 mine

theorem freed_after_attack {p : Policy} {r now : Nat} {k other : Key} {s : State} (free : Freed r k s)
    (soon : r ≤ now ∧ now < r + p.grace) : Freed r k (attack p now s other) := by
  unfold attack
  split
  · exact free
  · rename_i open_
    by_cases mine : other = k
    · subst mine
      exfalso
      apply open_
      right; right; left
      cases found : s.find other with
      | none =>
        obtain ⟨h, m, key⟩ := free.1
        exact absurd key (by simpa using List.find?_eq_none.mp found h m)
      | some h =>
        have key : h.key = other := by simpa using List.find?_some found
        have := free.2 h (List.mem_of_find?_eq_some found) key
        simp only [Option.any_some, inGrace, this.2.1, decide_eq_true_eq]
        omega
    · exact freed_after_slow free mine

/-- A client that was released is not slowed again before the grace is over, whatever it does and whatever the mode,
unless the owner approves that client. Turning the defence off forgets the release too (DEF-12). -/
@[rule "DEF-08"]
theorem a_released_client_is_left_alone (p : Policy) (r : Nat) (k : Key) (s : State) (history : List (Nat × Op))
    (free : Freed r k s) (soon : ∀ e ∈ history, r ≤ e.1 ∧ e.1 < r + p.grace)
    (nothing : ∀ e ∈ history, e.2 ≠ .approve k ∧ e.2 ≠ .mode .off) (later : Nat) :
    (run p s history).slowed later k = false := by
  have go : ∀ (history : List (Nat × Op)) (s : State), Freed r k s →
      (∀ e ∈ history, r ≤ e.1 ∧ e.1 < r + p.grace) →
      (∀ e ∈ history, e.2 ≠ .approve k ∧ e.2 ≠ .mode .off) → Freed r k (run p s history) := by
    intro history
    induction history with
    | nil => intro s free _ _; exact free
    | cons e rest ih =>
      intro s free soon nothing
      refine ih (step p e.1 s e.2) ?_ (fun e m => soon e (List.mem_cons_of_mem _ m))
        fun e m => nothing e (List.mem_cons_of_mem _ m)
      have soon := soon e List.mem_cons_self
      have nothing := nothing e List.mem_cons_self
      -- An event that only ends measures changes nothing for this client: its measure is over.
      have mapped (f : Hold → Hold) (key : ∀ h, (f h).key = h.key) (same : ∀ h, h.until_ = none → f h = h) :
          Freed r k { s with holds := s.holds.map f } := by
        obtain ⟨⟨h, m, mine⟩, all⟩ := free
        refine ⟨⟨h, List.mem_map.mpr ⟨h, m, same h (all h m mine).1⟩, mine⟩, fun g m mine => ?_⟩
        obtain ⟨x, x_in, rfl⟩ := List.mem_map.mp m
        rw [key] at mine
        rw [same x (all x x_in mine).1]
        exact all x x_in mine
      have key (now : Nat) (b : Bool) (h : Hold) : (finish now b h).key = h.key := by unfold finish; split <;> rfl
      have same (now : Nat) (b : Bool) (h : Hold) (over : h.until_ = none) : finish now b h = h := by
        simp [finish, over]
      cases op : e.2 with
      | attack j => exact freed_after_attack free soon
      | approve j =>
        have ne : j ≠ k := fun e => nothing.1 (by rw [op, e])
        simp only [step, approve]
        split
        · exact freed_after_attack free soon
        · exact freed_after_slow (freed_after_attack free soon) ne
      | release c =>
        exact mapped _ (fun h => by split <;> first | exact key _ _ h | rfl)
          (fun h over => by split <;> first | exact same _ _ h over | rfl)
      | releaseAll => exact mapped _ (key _ _) (same _ _)
      | tick =>
        obtain ⟨⟨h, m, mine⟩, all⟩ := mapped (fun h => if h.slows e.1 then h else finish e.1 false h)
          (fun h => by split <;> first | exact key _ _ h | rfl)
          (fun h over => by split <;> first | exact same _ _ h over | rfl)
        refine ⟨⟨h, List.mem_filter.mpr ⟨m, ?_⟩, mine⟩, fun g m mine => all g (List.mem_filter.mp m).1 mine⟩
        have := (all h m mine).2.2
        simp only [Bool.or_eq_true, decide_eq_true_eq]
        right; omega
      | mode m =>
        have : m ≠ .off := fun e => nothing.2 (by rw [op, e])
        simp only [step, setMode, ite_eq_right this]
        split
        · exact free
        · exact mapped _ (key _ _) (same _ _)
      | fresh b => exact free
  exact not_slowed_of_ended (fun h m mine => ((go history s free soon nothing).2 h m mine).1) later

/-! ### Cases for the code: who is slowed after each event, and for how many minutes more -/

def Key.text (k : Key) : String := toString k.client ++ (if k.reads then " reads" else " proofs")

def keys : List Key := [1, 2, 3].flatMap fun c => [⟨c, true⟩, ⟨c, false⟩]

def seen (now : Nat) (s : State) : List String :=
  keys.filterMap fun k => (s.find k).bind fun h =>
    if h.slows now then h.until_.map fun u => k.text ++ " " ++ toString (u - now) else none

/-- What the owner is told about an order. -/
def answer (now : Nat) (before after : State) : Op → String
  | .approve k => if after.mode = .off then "not_found" else if after.slowed now k then "done" else "not_now"
  | .release c => if before.holds.any (fun h => h.key.client = c && h.until_.isSome) then "done" else "not_found"
  | .releaseAll => if before.holds.any (fun h => h.until_.isSome) then "done" else "not_found"
  | _ => ""

def trace (p : Policy) (history : List (Nat × Op)) : Array Json :=
  (history.foldl (fun (t : State × Array Json) e =>
    let s := step p e.1 t.1 e.2
    let a := answer e.1 t.1 s e.2
    (s, t.2.push (.str (" | ".intercalate ((if a = "" then [] else [a]) ++ seen e.1 s))))) ({}, #[])).2

def Op.json (now : Nat) : Op → Json
  | .attack k => Json.mkObj [("at", now), ("do", "attack"), ("client", k.client), ("reads", k.reads)]
  | .approve k => Json.mkObj [("at", now), ("do", "approve"), ("client", k.client), ("reads", k.reads)]
  | .release c => Json.mkObj [("at", now), ("do", "release"), ("client", c)]
  | .releaseAll => Json.mkObj [("at", now), ("do", "release_all")]
  | .tick => Json.mkObj [("at", now), ("do", "tick")]
  | .mode m => Json.mkObj [("at", now), ("do", "mode"), ("mode", m.code)]
  | .fresh b => Json.mkObj [("at", now), ("do", if b then "fresh" else "old")]

/-- A small policy: reads may act alone, proofs always ask. -/
def small : Policy := ⟨10, 30, 60, 2, 4, id⟩
/-- One minute that doubles up to the outer limit. -/
def slowStart : Policy := ⟨1, 360, 10, 3, 200, id⟩
/-- The longest that the code accepts, from the start. -/
def longest : Policy := ⟨360, 360, 1440, 100, 200, fun _ => true⟩

def written : List (Policy × List (Nat × Op)) :=
  let r (c : Nat) : Key := ⟨c, true⟩
  let i (c : Nat) : Key := ⟨c, false⟩
  ([Mode.off, .observe, .suggest, .act].map fun m => (small, [(0, .mode m), (0, .attack (r 1)), (0, .attack (i 1)),
    (1, .approve (i 1)), (1, .approve (r 1)), (2, .release 1), (2, .release 1), (3, .attack (r 1))])) ++
  [ -- it ends, doubles and stops at the longest; six quiet hours start again from the first
    (small, [(0, .mode .act), (0, .attack (r 1)), (9, .attack (r 1)), (10, .tick), (10, .attack (r 1)), (29, .tick),
      (30, .attack (r 1)), (59, .tick), (60, .attack (r 1)), (89, .attack (r 1)), (90, .tick), (449, .attack (r 1)),
      (479, .tick), (838, .tick), (839, .attack (r 1))]),
    (slowStart, (0, .mode .act) :: [0, 1, 3, 7, 15, 31, 63, 127, 255, 511, 871, 1231].map fun t => (t, .attack (r 1))),
    (longest, [(0, .mode .act), (0, .attack (i 1)), (0, .attack (r 1)), (359, .tick), (360, .tick),
      (361, .attack (i 1))]),
    -- a release, its grace and an approval inside it
    (small, [(0, .mode .act), (0, .attack (r 1)), (0, .approve (i 1)), (3, .release 1), (4, .attack (r 1)),
      (62, .tick), (62, .attack (r 1)), (63, .attack (r 1)), (64, .release 1), (65, .approve (r 1))]),
    -- over, but no cycle came: the release still finds it; after the cycle it does not
    (small, [(0, .mode .act), (0, .attack (r 1)), (12, .release 1), (13, .attack (r 1)), (72, .attack (r 1))]),
    (small, [(0, .mode .act), (0, .attack (r 1)), (12, .tick), (12, .release 1), (13, .attack (r 1))]),
    -- clients at one time
    (small, [(0, .mode .act), (0, .attack (r 1)), (1, .attack (r 2)), (2, .attack (r 3)), (2, .approve (r 3)),
      (3, .release 1), (3, .attack (r 3)), (11, .attack (r 1)), (12, .tick), (62, .approve (r 1))]),
    -- new ones in an hour, and the part of the last hour that still counts
    (small, [(0, .mode .act), (0, .attack (r 1)), (0, .attack (r 2)), (10, .attack (r 1)), (10, .attack (r 2)),
      (40, .attack (r 1)), (59, .approve (i 3)), (60, .attack (r 1)), (75, .attack (r 1)), (75, .attack (r 2)),
      (90, .approve (i 3)), (105, .attack (r 2)), (120, .attack (r 2)), (180, .attack (r 3))]),
    -- an old reading starts nothing and ends nothing
    (small, [(0, .mode .act), (0, .attack (r 1)), (1, .fresh false), (2, .attack (r 2)), (2, .approve (i 2)),
      (9, .attack (r 1)), (10, .attack (r 1)), (11, .fresh true), (11, .attack (r 1))]),
    -- a lower mode ends everything; off forgets everything, the count of the hour and the release too
    (small, [(0, .mode .act), (0, .attack (r 1)), (0, .approve (i 2)), (1, .mode .suggest), (2, .attack (r 1)),
      (2, .approve (r 1)), (3, .mode .act), (4, .mode .observe), (5, .approve (r 1)), (6, .mode .act),
      (6, .attack (r 1))]),
    (small, [(0, .mode .act), (0, .attack (r 1)), (0, .attack (r 2)), (1, .releaseAll), (1, .releaseAll),
      (2, .attack (r 1)), (3, .mode .off), (3, .attack (r 1)), (3, .approve (r 1)), (3, .release 1),
      (4, .mode .act), (4, .attack (r 1)), (5, .attack (r 3))]) ]

/-- Pseudo-random histories, the same in each run. -/
def mixed (seed : Nat) : Policy × List (Nat × Op) :=
  let roll := (List.range 13).foldl (fun (t : Nat × Nat × List (Nat × Op)) _ =>
    let x := (t.1 * 1103515245 + 12345) % 2147483648
    let n := x / 65536
    let now := t.2.1 + [0, 0, 5, 5, 10, 15, 30][n % 7]!
    let k : Key := ⟨1 + n / 7 % 3, n / 21 % 2 = 0⟩
    let op : Op := match n / 42 % 16 with
      | 0 | 1 | 2 | 3 | 4 | 5 => .attack k
      | 6 | 7 | 8 | 9 => .approve k
      | 10 => .release k.client
      | 11 | 12 => .tick
      | 13 => .releaseAll
      | 14 => .mode .suggest
      | _ => .mode .act
    (x, now, t.2.2 ++ [(now, op)])) (seed, 0, [])
  (small, (0, .mode .act) :: roll.2.2)

def cases : Array Json :=
  ((written ++ (List.range 40).map fun n => mixed (n * 7919 + 1)).map fun (p, history) =>
    vector (Json.mkObj [("first", p.first), ("longest", p.longest), ("grace", p.grace), ("at_once", p.atOnce),
      ("per_hour", p.perHour), ("alone_proofs", p.alone false),
      ("events", .arr (history.map fun e => e.2.json e.1).toArray)])
      (.arr (trace p history))).toArray

def vectors : List Vectors := [⟨"defense/measure", ["DEF-03", "DEF-07", "DEF-08", "DEF-18"], cases⟩]

end Abastevo.DefenseMeasure
