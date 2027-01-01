import Abastevo.Kernel.Contract

/-! The categories of a company and the one that a reviewer gives to an expense (`docs/enterprise/contract.md`,
B-BR-EMP-810 to 813). -/

namespace Abastevo.Emp8Category

open Lean

inductive Refusal | invalid | conflict
  deriving DecidableEq, Repr

def Refusal.code : Refusal → String | invalid => "INVALID" | conflict => "CONFLICT"

/-! ### Names -/

/-- The spaces that a person can type in one line; a tab or a new line is a control character. -/
def space (c : Char) : Bool := c = ' ' || c = '\u00a0' || c = '\u3000'

/-- Control and format characters: what a reader does not see. -/
def hidden (c : Char) : Bool :=
  c.toNat < 32 || (127 ≤ c.toNat && c.toNat < 160) ||
    ['\u00ad', '\u200b', '\u200f', '\u202e', '\u2060', '\ufeff'].contains c

/-- Each run of spaces is one space, and there is none at the end. -/
def squeeze : List Char → List Char
  | [] => []
  | c :: rest =>
    if space c then
      if (squeeze rest).head?.getD ' ' = ' ' then squeeze rest else ' ' :: squeeze rest
    else c :: squeeze rest

def clean (raw : List Char) : List Char := match squeeze raw with
  | ' ' :: rest => rest
  | other => other

/-- `CategoryName`. -/
def name (raw : List Char) : Option (List Char) :=
  if raw.any hidden ∨ clean raw = [] ∨ 60 < (clean raw).length then none else some (clean raw)

theorem squeeze_again (l : List Char) : squeeze (squeeze l) = squeeze l := by
  induction l with
  | nil => rfl
  | cons c rest ih =>
    simp only [squeeze]
    split
    · split
      · exact ih
      · rename_i keep
        rw [squeeze, ih, ite_eq_left (by decide), ite_eq_right keep]
    · rename_i solid
      rw [squeeze, ih, ite_eq_right solid]

theorem squeeze_shorter (l : List Char) : (squeeze l).length ≤ l.length := by
  induction l with
  | nil => simp [squeeze]
  | cons c rest ih =>
    simp only [squeeze]
    split
    · split <;> simp <;> omega
    · simp; omega

theorem squeeze_clean (l : List Char) : squeeze (clean l) = clean l := by
  unfold clean
  split
  · rename_i rest e
    have again := squeeze_again l
    rw [e, squeeze, ite_eq_left (by decide)] at again
    split at again
    · have := squeeze_shorter rest
      rw [again] at this
      simp at this
      omega
    · simpa using again
  · exact squeeze_again l

/-- Spaces before, after and repeated between the words make no other name: the name that is kept is the one name
of all its spellings, so writing it again gives the same text. -/
@[rule "B-BR-EMP-810"]
theorem a_kept_name_is_its_own_spelling (raw kept : List Char) (h : name raw = some kept) :
    1 ≤ kept.length ∧ kept.length ≤ 60 ∧ squeeze kept = kept := by
  unfold name at h
  split at h
  · simp at h
  · rename_i ok
    simp only [Option.some.injEq] at h
    subst h
    refine ⟨?_, by omega, squeeze_clean raw⟩
    have : clean raw ≠ [] := fun e => ok (.inr (.inl e))
    exact List.length_pos_iff.mpr this

/-! ### The versions of a category (`CategoryInput.Next`) -/

def fixed : List String := ["FINE", "INSURANCE", "LEASE", "MAINTENANCE", "OTHER", "PARKING", "TOLL"]

structure Category where
  version : Nat := 1
  category : String := "OTHER"
  name : List Char := "Lavagem".toList
  active : Bool := true
  deriving DecidableEq, Repr

inductive Action | create | rename | retire | other
  deriving DecidableEq, Repr

namespace Action
def all : List Action := [create, rename, retire, other]
def code : Action → String | create => "CREATE" | rename => "RENAME" | retire => "RETIRE" | other => "RESTORE"
end Action

structure Order where
  action : Action
  /-- The order names an existing category. -/
  named : Bool := true
  /-- The version on screen. -/
  seen : Nat := 1
  category : String := ""
  name : List Char := []
  deriving DecidableEq, Repr

/-- The next version of a category, or why nothing is stored. -/
def next (last : Category) (o : Order) : Except Refusal Category := match o.action with
  | .create => match name o.name with
    | some kept =>
      if o.named = false ∧ o.seen = 0 ∧ o.category ∈ fixed then .ok ⟨1, o.category, kept, true⟩
      else .error .invalid
    | none => .error .invalid
  | .rename =>
    if o.category ≠ "" ∨ o.seen = 0 then .error .invalid
    else match name o.name with
      | none => .error .invalid
      | some kept =>
        if last.version ≠ o.seen then .error .conflict
        else if last.active = false ∨ kept = last.name then .error .invalid
        else .ok { last with version := last.version + 1, name := kept }
  | .retire =>
    if o.category ≠ "" ∨ o.seen = 0 ∨ o.name ≠ [] then .error .invalid
    else if last.version ≠ o.seen then .error .conflict
    else if last.active = false then .error .invalid
    else .ok { last with version := last.version + 1, active := false }
  | .other => .error .invalid

theorem changed {last new : Category} {o : Order} (c : o.action ≠ .create) (h : next last o = .ok new) :
    last.active = true ∧ o.seen = last.version ∧ new.version = last.version + 1 ∧ new.category = last.category := by
  unfold next at h
  split at h
  · rename_i a; exact absurd a c
  · split at h <;> try (simp at h; done)
    split at h <;> try (simp at h; done)
    split at h <;> try (simp at h; done)
    split at h <;> try (simp at h; done)
    rename_i seen live
    simp only [Except.ok.injEq] at h
    subst h
    simp only [not_or, Bool.not_eq_false, Decidable.not_not] at live seen
    exact ⟨live.1, seen.symm, rfl, rfl⟩
  · split at h <;> try (simp at h; done)
    split at h <;> try (simp at h; done)
    split at h <;> try (simp at h; done)
    rename_i seen live
    simp only [Except.ok.injEq] at h
    subst h
    simp only [Bool.not_eq_false, Decidable.not_not] at live seen
    exact ⟨live, seen.symm, rfl, rfl⟩
  · simp at h

/-- A new category always stands under one of the seven fixed ones, and never replaces another one. -/
@[rule "B-BR-EMP-810"]
theorem a_new_category_stands_under_a_fixed_one (last new : Category) (o : Order) (c : o.action = .create)
    (h : next last o = .ok new) :
    new.category ∈ fixed ∧ new.version = 1 ∧ new.active = true ∧ o.named = false ∧ 1 ≤ new.name.length ∧
      new.name.length ≤ 60 := by
  simp only [next, c] at h
  split at h
  · rename_i kept k
    split at h
    · rename_i ok
      simp only [Except.ok.injEq] at h
      subst h
      have := a_kept_name_is_its_own_spelling _ _ k
      exact ⟨ok.2.2, rfl, rfl, ok.1, this.1, this.2.1⟩
    · simp at h
  · simp at h

/-- What the company has after orders about one category; a refused one leaves it as it is. -/
def after (now : Category) (o : Order) : Category := match next now o with | .ok new => new | .error _ => now

/-- Whatever is ordered later, the fixed category of a company category is the first one. -/
@[rule "B-BR-EMP-810"]
theorem the_fixed_category_never_changes (work : List Order) (first : Category) (c : ∀ o ∈ work, o.action ≠ .create) :
    (work.foldl after first).category = first.category := by
  induction work generalizing first with
  | nil => rfl
  | cons o rest ih =>
    rw [List.foldl_cons, ih _ fun x hx => c x (.tail _ hx)]
    unfold after
    split
    · rename_i new ok; exact (changed (c o (.head _)) ok).2.2.2
    · rfl

/-- A retired category is final: no order renames it, retires it again or brings it back. -/
@[rule "B-BR-EMP-811"]
theorem a_retired_category_is_final (work : List Order) (last : Category) (r : last.active = false)
    (c : ∀ o ∈ work, o.action ≠ .create) : work.foldl after last = last := by
  induction work with
  | nil => rfl
  | cons o rest ih =>
    have stays : after last o = last := by
      unfold after
      split
      · rename_i new ok
        have := (changed (c o (.head _)) ok).1
        simp [r] at this
      · rfl
    rw [List.foldl_cons, stays]
    exact ih fun x hx => c x (.tail _ hx)

/-- Of two orders from one screen, one wins: the second finds a newer version and stores nothing. -/
@[rule "B-BR-EMP-811"]
theorem of_two_orders_from_one_screen_one_wins (last new : Category) (first second : Order)
    (a : first.action ≠ .create) (b : second.action ≠ .create) (ok : next last first = .ok new)
    (same : second.seen = first.seen) (again : Category) : next new second ≠ .ok again := by
  intro yes
  have x := changed a ok
  have y := changed b yes
  omega

/-! ### The company category of an expense (`ViewCategory`, `CategoryView.Admit`) -/

/-- One entry of the review and the fixed category that it had. -/
structure Entry where
  sequence : Nat
  category : String := "OTHER"
  deriving DecidableEq, Repr

/-- One choice: the entry on screen, the fixed category then, and the chosen one. Nothing is a removal. -/
structure Choice where
  sequence : Nat := 2
  category : String := "OTHER"
  chosen : Option (Nat × Nat) := some (1, 1)
  deriving DecidableEq, Repr

/-- The last choice counts while no later entry had another fixed category. -/
def inEffect (history : List Entry) (choices : List Choice) : Bool := match choices.getLast? with
  | some c => c.chosen.isSome &&
      history.all fun e => !(decide (c.sequence < e.sequence) && decide (e.category ≠ c.category))
  | none => false

/-- A category as the company has it now: identifier, version, fixed category and state. -/
structure Wanted where
  id : Nat := 1
  version : Nat := 1
  category : String := "OTHER"
  active : Bool := true
  deriving DecidableEq, Repr

structure Pick where
  sequence : Nat := 2
  revision : Nat := 0
  /-- Nothing asks for the removal; identifier 0 is a text that is none. -/
  category : Option Nat := some 1
  version : Nat := 1
  deriving DecidableEq, Repr

/-- What the expense has now. -/
def current (history : List Entry) (choices : List Choice) : Option (Nat × Nat) :=
  if inEffect history choices then choices.getLast?.bind Choice.chosen else none

/-- `head` is the last entry of the history. -/
def admit (history : List Entry) (head : Entry) (choices : List Choice) (p : Pick) (wanted : Option Wanted) :
    Except Refusal Choice :=
  if (p.category = none) ≠ (p.version = 0) ∨ p.category = some 0 then .error .invalid
  else if p.sequence ≠ head.sequence ∨ p.revision ≠ choices.length ∨
      (p.category = none ∧ current history choices = none) then .error .conflict
  else if p.category = none then .ok ⟨head.sequence, head.category, none⟩
  else match wanted with
    | none => .error .invalid
    | some w =>
      if w.category ≠ head.category then .error .invalid
      else if w.version ≠ p.version then .error .conflict
      else if w.active = false ∨ current history choices = some (w.id, w.version) then .error .invalid
      else .ok ⟨head.sequence, head.category, some (w.id, w.version)⟩

theorem picked {history : List Entry} {head : Entry} {choices : List Choice} {p : Pick} {wanted : Option Wanted}
    {c : Choice} (h : admit history head choices p wanted = .ok c) :
    p.sequence = head.sequence ∧ p.revision = choices.length ∧ c.sequence = head.sequence ∧
      c.category = head.category ∧ (c.chosen = none ∨ ∃ w, wanted = some w ∧ c.chosen = some (w.id, w.version) ∧
        w.active = true ∧ w.category = head.category ∧ w.version = p.version) := by
  unfold admit at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · rename_i screen
      have s : p.sequence = head.sequence := Decidable.byContradiction fun w => screen (.inl w)
      have r : p.revision = choices.length := Decidable.byContradiction fun w => screen (.inr (.inl w))
      split at h
      · simp only [Except.ok.injEq] at h
        subst h
        exact ⟨s, r, rfl, rfl, .inl rfl⟩
      · split at h
        · simp at h
        · rename_i w
          split at h
          · simp at h
          · rename_i under
            split at h
            · simp at h
            · rename_i same
              split at h
              · simp at h
              · rename_i live
                simp only [Except.ok.injEq] at h
                subst h
                simp only [not_or, Bool.not_eq_false, Decidable.not_not] at live under same
                exact ⟨s, r, rfl, rfl, .inr ⟨w, rfl, rfl, live.1, under, same⟩⟩

/-- What a reviewer stores is an active category under the fixed one that the expense has, in the version that was
on screen: nobody stores a name that they did not see. -/
@[rule "B-BR-EMP-812"]
theorem a_stored_choice_is_the_active_category_that_was_seen (history : List Entry) (head : Entry)
    (choices : List Choice) (p : Pick) (wanted : Option Wanted) (c : Choice) (pair : Nat × Nat)
    (h : admit history head choices p wanted = .ok c) (given : c.chosen = some pair) :
    ∃ w, wanted = some w ∧ pair = (w.id, p.version) ∧ w.active = true ∧ w.category = head.category := by
  rcases (picked h).2.2.2.2 with no | ⟨w, a, b, live, under, same⟩
  · simp [no] at given
  · rw [given] at b
    simp only [Option.some.injEq] at b
    exact ⟨w, a, by rw [b, same], live, under⟩

/-- An old screen of the review or of the choice stores nothing, and of two answers from one screen one wins. -/
@[rule "B-BR-EMP-812"]
theorem a_choice_from_an_old_screen_is_never_stored (history later : List Entry) (head now : Entry)
    (choices : List Choice) (first second : Pick) (a b : Option Wanted) (c again : Choice)
    (ok : admit history head choices first a = .ok c) (same : second.revision = first.revision) :
    admit later now (choices ++ [c]) second b ≠ .ok again := by
  intro yes
  have x := (picked ok).2.1
  have y := (picked yes).2.1
  simp only [List.length_append, List.length_singleton] at y
  omega

/-- A category that another fixed one ended does not return, also when the first fixed one comes back. -/
@[rule "B-BR-EMP-813"]
theorem an_ended_category_never_returns (history more : List Entry) (choices : List Choice)
    (h : inEffect history choices = false) : inEffect (history ++ more) choices = false := by
  unfold inEffect at *
  split
  · rename_i c last
    rw [last] at h
    simp only [List.all_append] at *
    cases e : c.chosen.isSome
    · simp
    · simp only [e, Bool.true_and] at h
      rw [h, Bool.false_and, Bool.and_false]
  · rfl

/-- While a choice counts, every entry that came after it had the fixed category that it was chosen under. -/
@[rule "B-BR-EMP-813"]
theorem a_category_in_effect_fits_every_later_entry (history more : List Entry) (head : Entry)
    (choices : List Choice) (p : Pick) (wanted : Option Wanted) (c : Choice)
    (h : admit history head choices p wanted = .ok c) (later : ∀ e ∈ more, head.sequence < e.sequence)
    (on : inEffect (history ++ more) (choices ++ [c]) = true) : ∀ e ∈ more, e.category = head.category := by
  intro e at_
  have ⟨_, _, s, k, _⟩ := picked h
  simp only [inEffect, List.getLast?_append, List.getLast?_singleton, Option.some_or, Bool.and_eq_true,
    List.all_append, List.all_eq_true] at on
  have := on.2.2 e at_
  simp only [s, k, later e at_, decide_true, Bool.true_and, Bool.not_eq_true', decide_eq_false_iff_not,
    Decidable.not_not] at this
  exact this

/-! ### Cases for the code -/

def list (l : List Json) : Json := Json.arr l.toArray
def str (l : List Char) : Json := Json.str (String.ofList l)

def raws : List (List Char) :=
  ["", " ", "\u00a0 \u3000", "Lavagem", "  Lavagem ", "Lavagem  completa", " Lavagem \u00a0 completa\u3000", "a",
      "Lava\tgem",
    "Lava\ngem", "Lava\u200bgem", "Lava\u202egem", "Lava\u00adgem", "Lava\u0085gem", "Lava\u007fgem", "\ufeffLavagem",
        "Água e óleo",
    "lavagem"].map String.toList ++
  [List.replicate 60 'é', List.replicate 61 'é', ' ' :: List.replicate 60 'a' ++ [' '],
    List.replicate 30 'a' ++ [' ', ' '] ++ List.replicate 29 'a', List.replicate 30 'a' ++ [' '] ++
        List.replicate 30 'a']

def nameCases : Array Json :=
  (raws.map fun raw => vector (Json.mkObj [("raw", str raw)])
    (match name raw with
      | some kept => Json.mkObj [("refused", ""), ("name", str kept)]
      | none => Json.mkObj [("refused", "INVALID"), ("name", "")])).toArray

def categoryJson (c : Category) : Json := Json.mkObj [("version", c.version), ("category", c.category),
    ("name", str c.name),
  ("active", c.active)]

def orderJson (o : Order) : Json := Json.mkObj [("action", o.action.code), ("named", o.named), ("seen", o.seen),
  ("category", o.category), ("name", str o.name)]

def orders : List (Category × Order) :=
  let one : Category := {}
  let wash := "Lavagem completa".toList
  let lives : List Category := [{}, { version := 2, name := wash }, { active := false, version := 3 }]
  (fixed ++ ["FUEL", "", "WASH", "other"]).map (fun c =>
      (one, { action := .create, named := false, seen := 0, category := c, name := wash })) ++
  [(false, 1), (true, 0), (true, 1)].map (fun (named, seen) =>
      (one, { action := .create, named, seen, category := "TOLL", name := wash })) ++
  [([] : List Char), "\t".toList, List.replicate 61 'a'].map (fun name =>
    (one, { action := .create, named := false, seen := 0, category := "TOLL", name })) ++
  (Action.all.filter (· ≠ .create)).flatMap (fun action => lives.flatMap fun last => [0, 1, 2, 3, 4].flatMap fun seen =>
    [([] : List Char), " Lavagem ".toList, "Lava".toList].map fun name => (last, { action, seen, name : Order })) ++
  [.rename, .retire].flatMap (fun action => ["OTHER", "TOLL"].map fun category =>
    (one, { action, category, name := if action = .rename then "Lava".toList else [] })) ++
  [(one, { action := .rename, name := "Lava\u200b".toList })]

def orderCases : Array Json :=
  (orders.map fun (last, o) => vector (Json.mkObj [("last", categoryJson last), ("order", orderJson o)])
    (match next last o with
      | .ok new => Json.mkObj [("refused", ""), ("next", categoryJson new)]
      | .error e => Json.mkObj [("refused", e.code), ("next", categoryJson ⟨0, "", [], false⟩)])).toArray

/-- A history from the fixed category of each entry, numbered from 1. -/
def entries (l : List String) : List Entry := (List.range l.length).zipWith (fun i c => ⟨i + 1, c⟩) l

def choicesOf : List (List Choice) :=
  [[], [{}], [{ sequence := 1 }], [{ chosen := none }], [{}, { chosen := none }], [{ category := "TOLL" }],
    [{ sequence := 1, chosen := some (2, 1) }, { chosen := some (1, 2) }]]

def pairJson (p : Option (Nat × Nat)) : Json := p.elim Json.null fun (a, b) => list [(a : Json), (b : Json)]
def choiceJson (c : Choice) : Json := Json.mkObj [("sequence", c.sequence), ("category", c.category),
    ("chosen", pairJson c.chosen)]

def situations : List (List Entry × List Choice) :=
  [["OTHER"], ["OTHER", "OTHER"], ["TOLL", "OTHER"], ["OTHER", "OTHER", "OTHER"], ["OTHER", "OTHER", "TOLL"],
    ["OTHER", "OTHER", "TOLL", "OTHER"], ["OTHER", "TOLL", "OTHER"]].flatMap fun h => choicesOf.map fun c =>
        (entries h, c)

def situation (h : List Entry) (c : List Choice) : List (String × Json) :=
  [("history", list (h.map fun e => Json.str e.category)), ("choices", list (c.map choiceJson))]

def viewCases : Array Json :=
  (situations.map fun (h, cs) => vector (Json.mkObj (situation h cs))
    (Json.mkObj [("revision", cs.length), ("in_effect", list ((List.range cs.length).map fun i =>
      ((decide (i + 1 = cs.length) && inEffect h cs : Bool) : Json)))])).toArray

def wantedJson (w : Option Wanted) : Json := w.elim Json.null fun w =>
  Json.mkObj [("id", w.id), ("version", w.version), ("category", w.category), ("active", w.active)]

def picks : List (List Entry × List Choice × Pick × Option Wanted) :=
  let first : Choice := {}
  let wanted : Wanted := {}
  let two := entries ["OTHER", "OTHER"]
  let toll := entries ["OTHER", "OTHER", "TOLL"]
  let states : List (Option Wanted) := [none, some wanted, some { version := 2 }, some { active := false },
      some { category := "TOLL" },
    some { id := 2 }, some { version := 2, active := false }]
  ([([] : List Choice), [first], [{ chosen := none }]].flatMap fun cs => states.flatMap fun w => [1, 2].map fun v =>
    (two, cs, { revision := cs.length, version := v }, w)) ++
  ([1, 2, 3].flatMap fun s => [0, 1, 2].map fun r => (two, [first], { sequence := s, revision := r, version := 2 },
      some { version := 2 })) ++
  (situations.flatMap fun (h, cs) => [0, 1].map fun v =>
    (h, cs, { sequence := h.length, revision := cs.length, category := none, version := v }, none)) ++
  [(two, [], { version := 0 }, some wanted), (two, [], { category := some 0 }, none),
    (toll, [first], { sequence := 3, revision := 1 }, some wanted), (toll, [first], { sequence := 3, revision := 1 },
        some { category := "TOLL" })]

def pickCases : Array Json :=
  (picks.map fun (h, cs, p, w) => vector
    (Json.mkObj (situation h cs ++ [("pick", Json.mkObj [("sequence", p.sequence), ("revision", p.revision),
      ("category", p.category.elim Json.null fun n => (n : Json)), ("version", p.version)]), ("wanted", wantedJson w)]))
    (match admit h (h.getLastD ⟨0, ""⟩) cs p w with
      | .ok c => Json.mkObj [("refused", ""), ("revision", (cs.length + 1 : Nat)), ("category", c.category),
          ("chosen", pairJson c.chosen)]
      | .error e => Json.mkObj [("refused", e.code), ("revision", 0), ("category", ""), ("chosen", Json.null)])).toArray

def vectors : List Vectors :=
  [ ⟨"emp8/category-name", ["B-BR-EMP-810"], nameCases⟩,
    ⟨"emp8/category-order", ["B-BR-EMP-810", "B-BR-EMP-811"], orderCases⟩,
    ⟨"emp8/category-view", ["B-BR-EMP-813"], viewCases⟩,
    ⟨"emp8/category-choice", ["B-BR-EMP-812", "B-BR-EMP-813"], pickCases⟩ ]

end Abastevo.Emp8Category
