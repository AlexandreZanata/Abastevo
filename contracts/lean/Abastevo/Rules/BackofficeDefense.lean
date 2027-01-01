import Abastevo.Kernel.Contract

/-! Backoffice, area Defesa: what the owner orders and what the page may say about it
(`docs/product/backoffice.md` §2, defence). -/

namespace Abastevo.BackofficeDefense

open Lean

inductive Mode | off | observe | suggest | act
  deriving DecidableEq, Repr

namespace Mode
def all : List Mode := [off, observe, suggest, act]
def code : Mode → String | off => "off" | observe => "observe" | suggest => "suggest" | act => "act"
def rank : Mode → Nat | off => 0 | observe => 1 | suggest => 2 | act => 3
end Mode

/-! ### One order of the owner (B-BR-BO-83, B-BR-BO-84, B-BR-BO-89) -/

/-- The one row that both servers read. -/
structure Settings where
  mode : Mode
  ai : Bool
  revision : Nat
  deriving DecidableEq, Repr

/-- What this server allows: the highest mode, and whether its policy is valid. -/
structure Permit where
  ceiling : Mode
  ready : Bool

/-- The body of the request. `mode` is `some none` for a name that no mode has. -/
structure Order where
  mode : Option (Option Mode)
  ai : Option Bool
  seen : Nat

inductive Outcome | invalid | stale | done (s : Settings)
  deriving DecidableEq, Repr

/-- `Admin.settings`, `Store.Choose` and `Store.SwitchAI`. -/
def give (p : Permit) (s : Settings) (o : Order) : Outcome :=
  match o.mode, o.ai with
  | none, some on => .done { s with ai := on }
  | some (some mode), none =>
    if p.ceiling.rank < mode.rank ∨ (mode ≠ .off ∧ p.ready = false) then .invalid
    else if mode ≠ .off ∧ s.revision ≠ o.seen then .stale
    else .done { s with mode := mode, revision := s.revision + 1 }
  | _, _ => .invalid

def after (p : Permit) (s : Settings) (o : Order) : Settings :=
  match give p s o with | .done next => next | _ => s

/-- Stopping always goes out: with an old page, a policy with an error or a server that allows nothing. -/
@[rule "BO-83"]
theorem stopping_never_waits (p : Permit) (s : Settings) (seen : Nat) :
    give p s ⟨some (some .off), none, seen⟩ = .done { s with mode := .off, revision := s.revision + 1 } := by
  simp [give, Mode.rank]

/-- Whatever the owner asks and in any order, the mode never passes what the server allows. -/
@[rule "BO-84"]
theorem no_order_passes_the_ceiling (p : Permit) (s : Settings) (orders : List Order)
    (start : s.mode.rank ≤ p.ceiling.rank) : (orders.foldl (after p) s).mode.rank ≤ p.ceiling.rank := by
  induction orders generalizing s with
  | nil => exact start
  | cons o rest ih =>
    apply ih
    unfold after
    split
    · rename_i next h
      unfold give at h
      split at h
      · injection h with h; subst h; exact start
      · split at h
        · cases h
        · split at h
          · cases h
          · rename_i a _; injection h with h; subst h; exact Nat.le_of_not_lt (not_or.mp a).1
      · cases h
    · exact start

/-- A server whose policy has an error starts nothing: only stopping is accepted there. -/
@[rule "BO-84"]
theorem a_policy_with_an_error_starts_nothing (p : Permit) (s next : Settings) (o : Order) (bad : p.ready = false)
    (h : give p s o = .done next) : next.mode = s.mode ∨ next.mode = .off := by
  unfold give at h
  split at h
  · injection h with h; subst h; exact .inl rfl
  · rename_i mode _ _
    split at h
    · cases h
    · rename_i a
      split at h
      · cases h
      · injection h with h; subst h
        by_cases e : mode = .off
        · exact .inr e
        · exact absurd (.inr ⟨e, bad⟩) a
  · cases h

/-- The switch of the AI and the mode are two choices: no order changes both, and an order about
the AI does not even count as a change of the mode. -/
@[rule "BO-89"]
theorem no_order_changes_both_choices (p : Permit) (s next : Settings) (o : Order) (h : give p s o = .done next) :
    (o.ai = none ∧ next.ai = s.ai) ∨ (o.mode = none ∧ next.mode = s.mode ∧ next.revision = s.revision) := by
  unfold give at h
  split at h
  · rename_i a _; injection h with h; subst h; exact .inr ⟨a, rfl, rfl⟩
  · rename_i a
    split at h
    · cases h
    · split at h
      · cases h
      · injection h with h; subst h; exact .inl ⟨a, rfl⟩
  · cases h

/-! ### What the servers confirmed (B-BR-BO-82) -/

/-- One process of the API as the page reads it. -/
structure Server where
  follower : Bool
  /-- It gave news lately. -/
  fresh : Bool
  mode : Mode
  revision : Nat
  deriving DecidableEq, Repr

/-- The sentence about one order. Each list has the server once. -/
structure Said where
  confirmed : List Bool
  stayed : List (Bool × Mode)
  silent : List Bool
  deriving DecidableEq, Repr

/-- A server that still has to read the order. One that is off already did what a stop asks. -/
def late (mode : Mode) (revision : Nat) (s : Server) : Bool :=
  decide (s.revision < revision) && !(decide (mode = .off) && decide (s.mode = .off))

/-- There are two servers: the first of the list, then the other one when it is there. -/
def once (names : List Bool) : List Bool :=
  let first := names.headD false
  [first, !first].filter names.contains

/-- `followed`: nothing while no server answers or one still has to read the order. -/
def followed (servers : List Server) (mode : Mode) (revision : Nat) : Option Said :=
  let alive := servers.filter (·.fresh)
  if alive = [] ∨ alive.any (late mode revision) = true then none
  else some
    { confirmed := once ((alive.filter (·.mode = mode)).map (·.follower))
      stayed := (alive.filter (·.mode ≠ mode)).map fun s => (s.follower, s.mode)
      silent := once ((servers.filter (!·.fresh)).map (·.follower)) }

theorem mem_once (l : List Bool) (x : Bool) : x ∈ once l ↔ x ∈ l := by
  have both : ∀ first : Bool, x ∈ [first, !first] := by intro first; cases first <;> cases x <;> decide
  simp only [once, List.mem_filter, List.contains_iff_mem]
  exact ⟨fun h => h.2, fun h => ⟨both _, h⟩⟩

/-- A server is called confirmed only when it gave news, has the asked mode in force and read this
order. The choice that the panel sent is never taken for the answer. -/
@[rule "BO-82"]
theorem confirmed_means_the_server_said_so (servers : List Server) (mode : Mode) (revision : Nat) (said : Said)
    (h : followed servers mode revision = some said) (name : Bool) (c : name ∈ said.confirmed) :
    ∃ s ∈ servers, s.follower = name ∧ s.fresh = true ∧ s.mode = mode ∧ (revision ≤ s.revision ∨ mode = .off) := by
  unfold followed at h
  dsimp only at h
  split at h
  · cases h
  · rename_i a
    injection h with h
    subst h
    have ⟨_, none_⟩ := not_or.mp a
    simp only [mem_once, List.mem_map, List.mem_filter, decide_eq_true_eq] at c
    obtain ⟨s, ⟨⟨m, fresh⟩, same⟩, name_⟩ := c
    refine ⟨s, m, name_, fresh, same, ?_⟩
    have read : late mode revision s = false := by
      simp only [List.any_eq_true, not_exists, not_and, Bool.not_eq_true] at none_
      exact none_ s (by simp [m, fresh])
    simp only [late, Bool.and_eq_false_iff, decide_eq_false_iff_not, Bool.not_eq_false', Bool.and_eq_true,
      decide_eq_true_eq] at read
    rcases read with r | r
    · exact .inl (by omega)
    · exact .inr r.1

/-- Every server without news is named as one that did not confirm, and every server that stayed in
another mode is named with that mode: a refusal is never left out. -/
@[rule "BO-82"]
theorem silence_and_refusal_are_always_said (servers : List Server) (mode : Mode) (revision : Nat) (said : Said)
    (h : followed servers mode revision = some said) (s : Server) (m : s ∈ servers) :
    (s.fresh = false → s.follower ∈ said.silent) ∧
      (s.fresh = true → s.mode ≠ mode → (s.follower, s.mode) ∈ said.stayed) := by
  unfold followed at h
  dsimp only at h
  split at h
  · cases h
  · injection h with h
    subst h
    refine ⟨fun quiet => ?_, fun fresh other => ?_⟩
    · simp only [mem_once, List.mem_map, List.mem_filter]
      exact ⟨s, ⟨m, by simp [quiet]⟩, rfl⟩
    · simp only [List.mem_map, List.mem_filter]
      exact ⟨s, ⟨⟨m, fresh⟩, by simp [other]⟩, rfl⟩

/-- While one server that works has not read the order, the page says nothing about any of them. -/
@[rule "BO-82"]
theorem the_page_waits_for_every_server_that_works (servers : List Server) (mode : Mode) (revision : Nat) (s : Server)
    (m : s ∈ servers) (fresh : s.fresh = true) (l : late mode revision s = true) :
    followed servers mode revision = none := by
  unfold followed
  dsimp only
  rw [ite_eq_left]
  right
  exact List.any_eq_true.mpr ⟨s, by simp [m, fresh], l⟩

/-! ### Cases for the code -/

def orderCases : Array Json :=
  let starts : List Settings := [⟨.off, false, 4⟩, ⟨.act, true, 4⟩]
  let modes : List (Option (Option Mode)) := [some (some .off), some (some .observe), some (some .suggest),
    some (some .act), some none]
  let orders : List Order :=
    (modes.flatMap fun m => [⟨m, none, 4⟩, ⟨m, none, 3⟩]) ++
    [⟨none, some true, 4⟩, ⟨none, some false, 1⟩, ⟨none, none, 4⟩, ⟨some (some .off), some false, 4⟩,
      ⟨some (some .act), some true, 4⟩]
  let permits : List Permit := (Mode.all.map (⟨·, true⟩)) ++ [⟨.act, false⟩, ⟨.off, false⟩]
  (permits.flatMap fun p => starts.flatMap fun s => orders.map fun o =>
    let answer := give p s o
    let next := after p s o
    vector (Json.mkObj
        [("ceiling", p.ceiling.code), ("ready", p.ready), ("mode", s.mode.code), ("ai", s.ai),
          ("revision", s.revision), ("asked_mode", toJson (o.mode.map fun m => (m.map Mode.code).getD "panic")),
          ("asked_ai", toJson o.ai), ("seen", o.seen)])
      (Json.mkObj [("status", match answer with | .invalid => 400 | .stale => 409 | .done _ => (200 : Nat)),
        ("mode", next.mode.code), ("ai", next.ai), ("revision", next.revision)])).toArray

def followedCases : Array Json :=
  let one (follower : Bool) : List Server :=
    [⟨follower, true, .act, 5⟩, ⟨follower, true, .act, 4⟩, ⟨follower, true, .observe, 5⟩, ⟨follower, true, .off, 5⟩,
      ⟨follower, true, .off, 4⟩, ⟨follower, false, .act, 5⟩, ⟨follower, false, .off, 4⟩]
  let sets : List (List Server) :=
    [[]] ++ (one false).map (fun s => [s]) ++ ((one false).flatMap fun a => (one true).map fun b => [a, b]) ++
    -- A server that was replaced leaves its old process in the list for a while.
    [[⟨false, true, .act, 5⟩, ⟨false, false, .act, 4⟩, ⟨true, true, .act, 6⟩],
      [⟨false, true, .act, 5⟩, ⟨false, true, .act, 5⟩, ⟨true, false, .act, 5⟩, ⟨true, false, .off, 5⟩],
      [⟨true, true, .off, 5⟩, ⟨false, true, .off, 5⟩, ⟨true, true, .off, 5⟩]]
  let name (follower : Bool) : String := if follower then "follower" else "primary"
  (sets.flatMap fun servers => [Mode.act, .off].map fun mode =>
    let said := followed servers mode 5
    let list := said.getD ⟨[], [], []⟩
    vector (Json.mkObj
        [("mode", mode.code), ("revision", (5 : Nat)), ("servers", toJson (servers.map fun s =>
          Json.mkObj [("server", name s.follower), ("fresh", s.fresh), ("mode", s.mode.code),
            ("revision", s.revision)]))])
      (Json.mkObj [("answers", said.isSome), ("confirmed", toJson (list.confirmed.map name)),
        ("stayed", toJson (list.stayed.map fun p => [name p.1, p.2.code])),
        ("silent", toJson (list.silent.map name))])).toArray

def vectors : List Vectors :=
  [ ⟨"backoffice/defence-order", ["BO-83", "BO-84", "BO-89"], orderCases⟩,
    ⟨"backoffice/defence-confirmation", ["BO-82"], followedCases⟩ ]

end Abastevo.BackofficeDefense
