import Abastevo.Kernel.Contract

/-! The checklists of a vehicle (`docs/enterprise/contract.md`, B-BR-EMP-330, 332, 333 and 334). Times are minutes; an
identity is 0 when it is not a real one. -/

namespace Abastevo.Emp3Checklist

open Lean

/-! ### The definition of a version (B-BR-EMP-330) -/

/-- The white space of Unicode that is not a control character. -/
def blank (c : Char) : Bool :=
  [0x20, 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000].contains c.toNat ||
    (decide (0x2000 ≤ c.toNat) && decide (c.toNat ≤ 0x200A))

def control (c : Char) : Bool := decide (c.toNat < 0x20) || (decide (0x7F ≤ c.toNat) && decide (c.toNat < 0xA0))

/-- At most `most` characters, none of control; a text that is required, or that is there, says something. -/
def textFits (most : Nat) (required : Bool) (text : String) : Bool :=
  decide (text.length ≤ most) && text.toList.all (fun c => !control c) &&
    (text.toList.any (fun c => !blank c) || (!required && text == ""))

inductive Context | departure | return_ | adHoc | unknown
  deriving DecidableEq

def Context.code : Context → String
  | departure => "DEPARTURE" | return_ => "RETURN" | adHoc => "AD_HOC" | unknown => "ARRIVAL"

inductive Kind | organization | categories | assets | unknown
  deriving DecidableEq

def Kind.code : Kind → String
  | organization => "ORGANIZATION" | categories => "CATEGORIES" | assets => "ASSETS" | unknown => "UNITS"

structure Item where
  label : String := "Tyres"
  critical : Bool := false
  optional : Bool := false
  photo : Bool := false
  deriving DecidableEq

/-- `canonicalTarget`: the identities in their order, or none for a wrong target. -/
def target : Kind → List Nat → Option (List Nat)
  | .unknown, _ => none
  | .organization, ids => if ids = [] then some [] else none
  | _, ids => if ids = [] ∨ 100 < ids.length ∨ 0 ∈ ids ∨ ¬ids.Nodup then none else some (ids.mergeSort (· ≤ ·))

def itemsFit (items : List Item) : Bool :=
  decide (1 ≤ items.length) && decide (items.length ≤ 40) &&
    items.all fun i => textFits 120 true i.label && !(i.critical && i.optional)

structure Definition where
  name : String := "Before leaving"
  context : Context := .departure
  kind : Kind := .organization
  ids : List Nat := []
  items : List Item := [{}]

/-- `checklist.NewDefinition`: the identities of the target of an accepted version. -/
def define (d : Definition) : Option (List Nat) :=
  if textFits 80 true d.name = false ∨ d.context = .unknown then none
  else match target d.kind d.ids with
    | none => none
    | some ids => if itemsFit d.items then some ids else none

/-- An accepted version has 1 to 40 questions, none of them critical and optional at once, and one target: the whole
organization, or 1 to 100 different categories or assets, which are the ones that were asked for. -/
@[rule "B-BR-EMP-330"]
theorem a_version_is_bounded_and_has_one_target (d : Definition) (ids : List Nat) (h : define d = some ids) :
    textFits 80 true d.name = true ∧ 1 ≤ d.items.length ∧ d.items.length ≤ 40 ∧
      (∀ i ∈ d.items, textFits 120 true i.label = true ∧ ¬(i.critical = true ∧ i.optional = true)) ∧
      ids.Perm d.ids ∧
      ((d.kind = .organization ∧ ids = []) ∨
        ((d.kind = .categories ∨ d.kind = .assets) ∧ 1 ≤ ids.length ∧ ids.length ≤ 100 ∧ ids.Nodup ∧ 0 ∉ ids)) := by
  unfold define at h
  split at h
  · simp at h
  rename_i named
  split at h
  · simp at h
  rename_i found is
  split at h
  case isFalse => simp at h
  rename_i fit
  simp only [Option.some.injEq] at h; subst h
  simp only [itemsFit, Bool.and_eq_true, decide_eq_true_eq, List.all_eq_true, Bool.not_eq_true',
    Bool.and_eq_false_iff] at fit
  simp only [not_or, Bool.not_eq_false] at named
  have shape : found.Perm d.ids ∧ ((d.kind = .organization ∧ found = []) ∨
      ((d.kind = .categories ∨ d.kind = .assets) ∧ 1 ≤ found.length ∧ found.length ≤ 100 ∧ found.Nodup ∧
        0 ∉ found)) := by
    have many (kind : d.kind = .categories ∨ d.kind = .assets)
        (t : (if d.ids = [] ∨ 100 < d.ids.length ∨ 0 ∈ d.ids ∨ ¬d.ids.Nodup then none
          else some (d.ids.mergeSort (· ≤ ·))) = some found) :
        found.Perm d.ids ∧ ((d.kind = .organization ∧ found = []) ∨
          ((d.kind = .categories ∨ d.kind = .assets) ∧ 1 ≤ found.length ∧ found.length ≤ 100 ∧ found.Nodup ∧
            0 ∉ found)) := by
      split at t
      · simp at t
      · rename_i ok
        simp only [not_or, Nat.not_lt, Decidable.not_not] at ok
        simp only [Option.some.injEq] at t
        have perm : found.Perm d.ids := by rw [← t]; exact List.mergeSort_perm _ _
        have size := perm.length_eq
        have : 1 ≤ d.ids.length := by cases e : d.ids with | nil => exact absurd e ok.1 | cons _ _ => simp
        exact ⟨perm, .inr ⟨kind, by omega, by omega, perm.nodup_iff.mpr ok.2.2.2,
          fun m => ok.2.2.1 (perm.mem_iff.mp m)⟩⟩
    cases k : d.kind with
    | unknown => simp [target, k] at is
    | organization =>
      simp only [target, k] at is; split at is
      · rename_i e; simp only [Option.some.injEq] at is; subst is; exact ⟨by rw [e], .inl ⟨rfl, rfl⟩⟩
      · simp at is
    | categories => have := many (.inl k) (by rw [k] at is; exact is); rwa [k] at this
    | assets => have := many (.inr k) (by rw [k] at is; exact is); rwa [k] at this
  exact ⟨named.1, fit.1.1, fit.1.2, fun i m => ⟨(fit.2 i m).1, fun both => by
    rcases (fit.2 i m).2 with x | x <;> simp [x] at both⟩, shape.1, shape.2⟩

/-! ### The template of an asset (B-BR-EMP-332) -/

structure Candidate where
  template : Nat
  context : Context
  kind : Kind
  ids : List Nat

/-- What a current version takes for itself: no other template of the context may name it. -/
structure Name where
  context : Context
  kind : Kind
  id : Nat
  deriving DecidableEq

def Candidate.names (c : Candidate) : List Name := match c.kind with
  | .organization => [⟨c.context, .organization, 0⟩]
  | kind => c.ids.map fun id => ⟨c.context, kind, id⟩

def Candidate.fits (c : Candidate) : Bool :=
  decide (c.template ≠ 0) && decide (c.context ≠ .unknown) && (target c.kind c.ids).isSome

/-- No template twice, and nothing named twice. -/
def free (list : List Candidate) : Bool :=
  list.all Candidate.fits && decide (list.map (·.template)).Nodup && decide (list.flatMap Candidate.names).Nodup

inductive Match | asset | category | organization | none_
  deriving DecidableEq

def Match.code : Match → String
  | asset => "ASSET" | category => "CATEGORY" | organization => "ORGANIZATION" | none_ => "NONE"

def naming (list : List Candidate) (n : Name) : Option Nat :=
  (list.find? fun c => decide (n ∈ c.names)).map (·.template)

/-- `checklist.Resolve`: the asset by its own name, else by its category, else the default of the organization. -/
def resolve (list : List Candidate) (context : Context) (asset category : Nat) : Option (Nat × Match) :=
  if context = .unknown ∨ asset = 0 ∨ category = 0 ∨ free list = false then none
  else match naming list ⟨context, .assets, asset⟩ with
    | some t => some (t, .asset)
    | none => match naming list ⟨context, .categories, category⟩ with
      | some t => some (t, .category)
      | none => match naming list ⟨context, .organization, 0⟩ with
        | some t => some (t, .organization)
        | none => some (0, .none_)

theorem naming_some (list : List Candidate) (n : Name) (t : Nat) (ok : free list = true) :
    naming list n = some t ↔ ∃ c ∈ list, n ∈ c.names ∧ c.template = t := by
  constructor
  · intro h
    simp only [naming, Option.map_eq_some_iff] at h
    obtain ⟨c, found, is⟩ := h
    exact ⟨c, List.mem_of_find?_eq_some found, by simpa using List.find?_some found, is⟩
  · rintro ⟨c, m, named, is⟩
    have one : (list.flatMap Candidate.names).Nodup := by
      simp only [free, Bool.and_eq_true, decide_eq_true_eq] at ok; exact ok.2
    clear ok
    induction list with
    | nil => simp at m
    | cons d rest ih =>
      simp only [List.flatMap_cons, List.nodup_append] at one
      by_cases here : n ∈ d.names
      · have : c = d ∨ c ∈ rest := List.mem_cons.mp m
        rcases this with same | later
        · subst same; simp [naming, here, is]
        · exact absurd rfl (one.2.2 n here n (List.mem_flatMap.mpr ⟨c, later, named⟩))
      · have inside : c ∈ rest := by
          rcases List.mem_cons.mp m with same | later
          · subst same; exact absurd named here
          · exact later
        have := ih inside one.2.1
        simp only [naming, List.find?_cons, here, decide_false] at this ⊢; exact this

theorem naming_none (list : List Candidate) (n : Name) : naming list n = none ↔ ∀ c ∈ list, n ∉ c.names := by
  simp [naming]

/-- At most one template answers for an asset, and the nearest one: the version that names the asset wins over the one
that names its category, which wins over the default. Without any of them no checklist is asked for. The order of the
templates does not matter. -/
@[rule "B-BR-EMP-332"]
theorem the_nearest_template_answers_and_it_is_one (list : List Candidate) (context : Context) (asset category t : Nat)
    (m : Match) (h : resolve list context asset category = some (t, m)) :
    let byAsset : Name := ⟨context, .assets, asset⟩
    let byCategory : Name := ⟨context, .categories, category⟩
    let byDefault : Name := ⟨context, .organization, 0⟩
    (∀ c ∈ list, byAsset ∈ c.names → m = .asset ∧ c.template = t) ∧
    (m ≠ .asset → ∀ c ∈ list, byCategory ∈ c.names → m = .category ∧ c.template = t) ∧
    (m ≠ .asset → m ≠ .category → ∀ c ∈ list, byDefault ∈ c.names → m = .organization ∧ c.template = t) ∧
    (m = .none_ → t = 0 ∧ ∀ c ∈ list, byAsset ∉ c.names ∧ byCategory ∉ c.names ∧ byDefault ∉ c.names) := by
  unfold resolve at h
  split at h
  · simp at h
  rename_i ok
  simp only [not_or, Bool.not_eq_false] at ok
  have some_ (n : Name) (t : Nat) := naming_some list n t ok.2.2.2
  have unique (n : Name) (x : Nat) (is : naming list n = some x) : ∀ c ∈ list, n ∈ c.names → c.template = x := by
    intro c inside named
    have := (some_ n c.template).mpr ⟨c, inside, named, rfl⟩
    rw [is] at this; exact (Option.some.inj this).symm
  dsimp only
  split at h
  · rename_i x is
    simp only [Option.some.injEq, Prod.mk.injEq] at h; obtain ⟨rfl, rfl⟩ := h
    exact ⟨fun c i n => ⟨rfl, unique _ _ is c i n⟩, by simp, by simp, by simp⟩
  · rename_i a
    have a := (naming_none _ _).mp a
    split at h
    · rename_i x is
      simp only [Option.some.injEq, Prod.mk.injEq] at h; obtain ⟨rfl, rfl⟩ := h
      exact ⟨fun c i n => absurd n (a c i), fun _ c i n => ⟨rfl, unique _ _ is c i n⟩, by simp, by simp⟩
    · rename_i b
      have b := (naming_none _ _).mp b
      split at h
      · rename_i x is
        simp only [Option.some.injEq, Prod.mk.injEq] at h; obtain ⟨rfl, rfl⟩ := h
        exact ⟨fun c i n => absurd n (a c i), fun _ c i n => absurd n (b c i),
          fun _ _ c i n => ⟨rfl, unique _ _ is c i n⟩, by simp⟩
      · rename_i d
        have d := (naming_none _ _).mp d
        simp only [Option.some.injEq, Prod.mk.injEq] at h; obtain ⟨rfl, rfl⟩ := h
        exact ⟨fun c i n => absurd n (a c i), fun _ c i n => absurd n (b c i), fun _ _ c i n => absurd n (d c i),
          fun _ => ⟨rfl, fun c i => ⟨a c i, b c i, d c i⟩⟩⟩

/-- Two templates that take the same name in one context cannot be current together. -/
@[rule "B-BR-EMP-332"]
theorem a_taken_name_is_not_taken_twice (list : List Candidate) (context : Context) (asset category : Nat) (n : Name)
    (before between after : List Candidate) (c d : Candidate) (is : list = before ++ c :: between ++ d :: after)
    (one : n ∈ c.names) (two : n ∈ d.names) : resolve list context asset category = none := by
  have : free list = false := by
    cases f : free list with
    | false => rfl
    | true =>
      simp only [free, Bool.and_eq_true, decide_eq_true_eq] at f
      have nodup := f.2
      rw [is, List.flatMap_append, List.nodup_append] at nodup
      exact absurd rfl (nodup.2.2 n (by simp [List.flatMap_append, one]) n (by simp [two]))
  simp [resolve, this]

/-! ### The policy of the critical questions (B-BR-EMP-333) -/

inductive Mode | block | warn | unknown
  deriving DecidableEq

def Mode.code : Mode → String | block => "BLOCK" | warn => "WARN" | unknown => "IGNORE"

/-- `Policy.Validate`: 1 to 72 hours. -/
def policyFits (mode : Mode) (validity : Int) : Bool :=
  decide (mode ≠ .unknown) && decide (3600 ≤ validity) && decide (validity ≤ 259200)

structure Revision where
  number : Int
  mode : Mode := .block
  validity : Int := 43200
  effective : Int
  deriving DecidableEq

/-- The history is numbered from 1 without a gap and its instants never go back. -/
def ordered (next : Int) (after : Option Int) : List Revision → Bool
  | [] => true
  | r :: rest => decide (r.number = next) && policyFits r.mode r.validity &&
      after.all (fun a => decide (a ≤ r.effective)) && ordered (next + 1) (some r.effective) rest

/-- `checklist.PolicyAt`: none for a history that cannot be, else the revision in force, if any. -/
def policyAt (history : List Revision) (at_ : Int) : Option (Option Revision) :=
  if ordered 1 none history then some (history.filter fun r => decide (r.effective ≤ at_)).getLast? else none

theorem ordered_pairs (history : List Revision) (next : Int) (after : Option Int)
    (h : ordered next after history = true) :
    (∀ r ∈ history, next ≤ r.number ∧ policyFits r.mode r.validity = true ∧ ∀ a, after = some a → a ≤ r.effective) ∧
      history.Pairwise fun a b => a.number < b.number ∧ a.effective ≤ b.effective := by
  induction history generalizing next after with
  | nil => simp
  | cons r rest ih =>
    simp only [ordered, Bool.and_eq_true, decide_eq_true_eq] at h
    obtain ⟨⟨⟨number, fits⟩, late⟩, tail⟩ := h
    have later := ih (next + 1) (some r.effective) tail
    have bound : ∀ a, after = some a → a ≤ r.effective := fun a is => by simpa [is] using late
    refine ⟨fun x m => ?_, List.pairwise_cons.mpr ⟨fun x m => ?_, later.2⟩⟩
    · cases List.mem_cons.mp m with
      | inl same => subst same; exact ⟨by omega, fits, bound⟩
      | inr inside =>
        have := later.1 x inside
        exact ⟨by omega, this.2.1, fun a is => by have := bound a is; have := later.1 x inside |>.2.2 _ rfl; omega⟩
    · have := later.1 x m; exact ⟨by omega, this.2.2 _ rfl⟩

/-- The policy in force is the last one that had started: no other that had started is newer. Before the first there is
none. Every policy of the history is one of the two modes with 1 to 72 hours. -/
@[rule "B-BR-EMP-333"]
theorem the_last_started_policy_is_in_force (history : List Revision) (at_ : Int) (found : Option Revision)
    (h : policyAt history at_ = some found) :
    (∀ r ∈ history, r.mode ≠ .unknown ∧ 3600 ≤ r.validity ∧ r.validity ≤ 259200) ∧
    (found = none ↔ ∀ r ∈ history, at_ < r.effective) ∧
    (∀ r, found = some r → r ∈ history ∧ r.effective ≤ at_ ∧
      ∀ x ∈ history, x.effective ≤ at_ → x.number ≤ r.number ∧ x.effective ≤ r.effective) := by
  unfold policyAt at h
  split at h
  case isFalse => simp at h
  rename_i ok
  simp only [Option.some.injEq] at h
  have pairs := ordered_pairs history 1 none ok
  refine ⟨fun r m => ?_, ?_, fun r is => ?_⟩
  · have := (pairs.1 r m).2.1; simpa [policyFits, and_assoc] using this
  · rw [← h, List.getLast?_eq_none_iff, List.filter_eq_nil_iff]; simp
  · rw [is] at h
    have last := List.mem_of_getLast? h
    rw [List.mem_filter, decide_eq_true_eq] at last
    refine ⟨last.1, last.2, fun x m started => ?_⟩
    obtain ⟨before, split_⟩ := List.getLast?_eq_some_iff.mp h
    have inside : x ∈ before ++ [r] := by rw [← split_]; exact List.mem_filter.mpr ⟨m, by simpa using started⟩
    rcases List.mem_append.mp inside with early | same
    · have sorted := pairs.2.filter fun r => decide (r.effective ≤ at_)
      rw [split_, List.pairwise_append] at sorted
      have := sorted.2.2 x early r (by simp); exact ⟨by omega, this.2⟩
    · simp only [List.mem_singleton] at same; subst same; exact ⟨Int.le_refl _, Int.le_refl _⟩

/-- A new policy changes nothing about an instant before it: a run of that time keeps the policy that it used. -/
@[rule "B-BR-EMP-333"]
theorem a_new_policy_never_changes_the_past (history : List Revision) (new : Revision) (at_ : Int)
    (before : at_ < new.effective) (all : ordered 1 none (history ++ [new]) = true) :
    policyAt (history ++ [new]) at_ = policyAt history at_ := by
  have old : ordered 1 none history = true := by
    revert all; generalize (1 : Int) = n; generalize (none : Option Int) = a
    induction history generalizing n a with
    | nil => simp [ordered]
    | cons r rest ih =>
      simp only [List.cons_append, ordered, Bool.and_eq_true]
      exact fun h => ⟨h.1, ih _ _ h.2⟩
  have late : ¬new.effective ≤ at_ := by omega
  simp [policyAt, all, old, List.filter_append, late]

/-! ### The answers and the outcome (B-BR-EMP-334) -/

inductive Answer | none_ | ok | notOk | notApplicable | unknown
  deriving DecidableEq

def Answer.code : Answer → String
  | none_ => "" | ok => "OK" | notOk => "NOT_OK" | notApplicable => "NOT_APPLICABLE" | unknown => "MAYBE"

structure Reply where
  answer : Answer
  note : String := ""
  photo : Bool := false
  deriving DecidableEq

inductive Refusal | invalid | answerNotAllowed | photoRequired | incomplete
  deriving DecidableEq

def Refusal.code : Refusal → String
  | invalid => "INVALID" | answerNotAllowed => "ANSWER_NOT_ALLOWED" | photoRequired => "PHOTO_REQUIRED"
  | incomplete => "INCOMPLETE"

inductive Outcome | completedOk | withIssues | blocking
  deriving DecidableEq

def Outcome.code : Outcome → String
  | completedOk => "COMPLETED_OK" | withIssues => "COMPLETED_WITH_ISSUES" | blocking => "BLOCKING"

structure Result where
  outcome : Outcome
  /-- The positions, from 1, of the questions answered `NOT_OK`, and the critical ones among them. -/
  issues : List Nat
  critical : List Nat
  acknowledge : Bool
  deriving DecidableEq

def positions (rows : List (Item × Reply)) (p : Item × Reply → Bool) : List Nat :=
  ((rows.zipIdx 1).filter fun r => p r.1).map (·.2)

def bad (row : Item × Reply) : Bool := row.2.answer = .notOk
def badCritical (row : Item × Reply) : Bool := row.2.answer = .notOk && row.1.critical

/-- `checklist.Evaluate`. -/
def evaluate (items : List Item) (mode : Mode) (validity : Int) (replies : List Reply) : Except Refusal Result :=
  let rows := items.zip replies
  if itemsFit items = false ∨ policyFits mode validity = false ∨ replies.length ≠ items.length ∨
      replies.any (fun r => r.answer = .unknown || !textFits 140 false r.note) = true then .error .invalid
  else if rows.any (fun r => r.2.answer = .notApplicable && !r.1.optional) = true then .error .answerNotAllowed
  else if rows.any (fun r => bad r && r.1.photo && !r.2.photo) = true then .error .photoRequired
  else if rows.any (fun r => r.2.answer = .none_) = true then .error .incomplete
  else
    let issues := positions rows bad
    let critical := positions rows badCritical
    .ok (if issues = [] then ⟨.completedOk, [], [], false⟩
      else if critical ≠ [] ∧ mode = .block then ⟨.blocking, issues, critical, false⟩
      else ⟨.withIssues, issues, critical, critical ≠ []⟩)

theorem positions_empty (rows : List (Item × Reply)) (p : Item × Reply → Bool) :
    positions rows p = [] ↔ ∀ r ∈ rows, p r = false := by
  simp only [positions, List.map_eq_nil_iff, List.filter_eq_nil_iff, Bool.not_eq_true]
  constructor
  · intro h r m
    obtain ⟨n, lt, is⟩ := List.getElem_of_mem m
    have := h (r, 1 + n) (List.mem_iff_getElem.mpr ⟨n, by simpa using lt, by simp [is]⟩)
    simpa using this
  · intro h r m
    exact h r.1 (List.fst_mem_of_mem_zipIdx m)

/-- A completed checklist answers every question: a critical one is `OK` or `NOT_OK` and nothing else, only an optional
one may be not applicable, and what asks for a photo has it. -/
@[rule "B-BR-EMP-334"]
theorem a_completed_checklist_leaves_no_question_open (items : List Item) (mode : Mode) (validity : Int)
    (replies : List Reply) (r : Result) (h : evaluate items mode validity replies = .ok r) :
    replies.length = items.length ∧ ∀ row ∈ items.zip replies,
      (row.2.answer = .ok ∨ row.2.answer = .notOk ∨ (row.2.answer = .notApplicable ∧ row.1.optional = true)) ∧
      (row.1.critical = true → row.2.answer = .ok ∨ row.2.answer = .notOk) ∧
      (row.2.answer = .notOk → row.1.photo = true → row.2.photo = true) := by
  unfold evaluate at h
  dsimp only at h
  split at h
  · simp at h
  rename_i shape
  split at h
  · simp at h
  rename_i allowed
  split at h
  · simp at h
  rename_i photo
  split at h
  · simp at h
  rename_i complete
  simp only [not_or, Bool.not_eq_false, ne_eq, Decidable.not_not, Bool.not_eq_true, List.any_eq_false]
    at shape allowed photo complete
  refine ⟨shape.2.2.1, fun row m => ?_⟩
  have known := shape.2.2.2 row.2 (List.of_mem_zip m).2
  have critical : ¬(row.1.critical = true ∧ row.1.optional = true) := by
    have := shape.1; simp only [itemsFit, Bool.and_eq_true, List.all_eq_true] at this
    have := (this.2 row.1 (List.of_mem_zip m).1).2
    intro both; simp [both.1, both.2] at this
  have a := allowed row m
  have p := photo row m
  have c := complete row m
  cases answer : row.2.answer <;> simp [answer, bad] at known a p c ⊢
  · exact fun x => p x
  · exact ⟨a, by simpa using fun x => critical ⟨x, a⟩⟩

/-- The outcome is what the answers say: all right when nothing is wrong; blocking when a critical question is wrong and
the policy blocks; else completed with issues. The author must acknowledge exactly a wrong critical question under a
policy that only warns. -/
@[rule "B-BR-EMP-334"]
theorem the_outcome_follows_from_the_answers (items : List Item) (mode : Mode) (validity : Int) (replies : List Reply)
    (r : Result) (h : evaluate items mode validity replies = .ok r) :
    let wrong := ∃ row ∈ items.zip replies, row.2.answer = .notOk
    let critical := ∃ row ∈ items.zip replies, row.2.answer = .notOk ∧ row.1.critical = true
    (r.outcome = .completedOk ↔ ¬wrong) ∧ (r.outcome = .blocking ↔ critical ∧ mode = .block) ∧
      (r.acknowledge = true ↔ critical ∧ mode = .warn) := by
  unfold evaluate at h
  dsimp only at h ⊢
  split at h
  · simp at h
  rename_i shape
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  have mode_ : mode = .block ∨ mode = .warn := by
    simp only [not_or, Bool.not_eq_false, policyFits, Bool.and_eq_true, decide_eq_true_eq] at shape
    cases mode <;> simp_all
  have a : positions (items.zip replies) bad = [] ↔ ¬∃ row ∈ items.zip replies, row.2.answer = .notOk := by
    rw [positions_empty]; simp [bad]
  have b : positions (items.zip replies) badCritical = [] ↔
      ¬∃ row ∈ items.zip replies, row.2.answer = .notOk ∧ row.1.critical = true := by
    rw [positions_empty]; simp [badCritical]
  have sub : (∃ row ∈ items.zip replies, row.2.answer = .notOk ∧ row.1.critical = true) →
      ∃ row ∈ items.zip replies, row.2.answer = .notOk := fun ⟨x, m, y⟩ => ⟨x, m, y.1⟩
  simp only [Except.ok.injEq] at h; subst h
  generalize (∃ row ∈ items.zip replies, row.2.answer = .notOk) = wrong at a sub ⊢
  generalize (∃ row ∈ items.zip replies, row.2.answer = .notOk ∧ row.1.critical = true) = critical at b sub ⊢
  by_cases w : wrong
  · have na := mt a.mp (not_not_intro w)
    by_cases c : critical
    · have nb := mt b.mp (not_not_intro c)
      rcases mode_ with m | m <;> simp [na, nb, m, w, c]
    · have yb := b.mpr c
      rcases mode_ with m | m <;> simp [na, yb, m, w, c]
  · have ya := a.mpr w
    have c : ¬critical := fun c => w (sub c)
    simp [ya, w, c]

/-! ### Cases for the code -/

def times (s : String) (n : Nat) : String := String.join (List.replicate n s)

def Item.json (i : Item) : Json := Json.mkObj [("label", i.label), ("critical", i.critical), ("optional", i.optional),
  ("photo", i.photo)]

def Definition.json (d : Definition) : Json := Json.mkObj [("name", d.name), ("context", d.context.code),
  ("kind", d.kind.code), ("ids", toJson d.ids), ("items", Json.arr (d.items.map (·.json)).toArray)]

def definitionCases : Array Json :=
  let texts (n : Nat) :=
    ["", " ", "a", " a", "a\nb", "a\u0085b", "\u00a0", "\u2003\u3000", times "é" n, times "é" (n + 1)]
  let some_ (n : Nat) := (List.range n).map (· + 1)
  let list : List Definition := [{}] ++ (texts 80).map (fun name => { name }) ++
    (texts 120).map (fun label => { items := [{}, { label }] }) ++
    [Context.departure, .return_, .adHoc, .unknown].map (fun context => { context }) ++
    ([Kind.organization, .categories, .assets, .unknown].flatMap fun kind =>
      [[], [3], [3, 1, 2], [2, 2], [3, 1, 3], [0], [1, 0], some_ 100, some_ 101].map fun ids => { kind, ids }) ++
    [0, 1, 40, 41].map (fun n => { items := List.replicate n {} }) ++
    ([true, false].flatMap fun critical => [true, false].flatMap fun optional => [true, false].map fun photo =>
      { items := [{ critical, optional, photo }] })
  (list.map fun d => vector d.json (match define d with
    | none => Json.mkObj [("ok", false), ("ids", toJson ([] : List Nat))]
    | some ids => Json.mkObj [("ok", true), ("ids", toJson ids)])).toArray

def Candidate.json (c : Candidate) : Json := Json.mkObj [("template", c.template), ("context", c.context.code),
  ("kind", c.kind.code), ("ids", toJson c.ids)]

def resolveCases : Array Json :=
  let byAsset : Candidate := ⟨1, .departure, .assets, [11, 12]⟩
  let byCategory : Candidate := ⟨2, .departure, .categories, [21, 22]⟩
  let default_ : Candidate := ⟨3, .departure, .organization, []⟩
  let other : Candidate := ⟨4, .return_, .organization, []⟩
  let lists : List (List Candidate) := [[], [default_], [byCategory], [byAsset], [other], [default_, byCategory],
    [default_, byAsset], [byCategory, byAsset], [default_, byCategory, byAsset, other],
    [other, byAsset, byCategory, default_], [{ byAsset with ids := [12] }, default_],
    [{ byCategory with ids := [22] }, default_], [{ byAsset with ids := [21] }], [{ byCategory with ids := [11] }],
    -- Something named twice, or a candidate that cannot be.
    [default_, { default_ with template := 5 }], [byAsset, { byAsset with template := 5, ids := [12, 13] }],
    [byCategory, { byCategory with template := 5, ids := [22] }], [byAsset, { byAsset with context := .return_ }],
    [byAsset, { byAsset with template := 5, context := .return_ }], [{ default_ with template := 0 }],
    [{ default_ with context := .unknown }], [{ default_ with ids := [1] }], [{ byAsset with ids := [] }],
    [{ byAsset with ids := [11, 11] }], [{ byAsset with kind := .unknown }], [byAsset, { byCategory with ids := [0] }]]
  let asked : List (Context × Nat × Nat) := [(.departure, 11, 21), (.return_, 11, 21), (.adHoc, 11, 21),
    (.departure, 99, 22), (.departure, 99, 98), (.unknown, 11, 21), (.departure, 0, 21), (.departure, 11, 0)]
  (lists.flatMap fun list => asked.map fun (context, asset, category) =>
    vector (Json.mkObj [("candidates", Json.arr (list.map (·.json)).toArray), ("context", context.code),
        ("asset", asset), ("category", category)])
      (match resolve list context asset category with
        | none => Json.mkObj [("template", (0 : Nat)), ("match", "")]
        | some (t, m) => Json.mkObj [("template", t), ("match", m.code)])).toArray

def policyCases : Array Json :=
  let r (number effective : Int) : Revision := { number, effective }
  let lists : List (List Revision) := [[], [r 1 10], [r 1 10, r 2 20], [r 1 10, r 2 10], [r 1 10, r 2 10, r 3 30],
    [r 2 10], [r 0 10], [r 1 10, r 3 20], [r 1 10, r 1 20], [r 1 20, r 2 10]] ++
    [Mode.block, .warn, .unknown].flatMap fun mode => [3599, 3600, 43200, 259200, 259201, 0, -1].map fun validity =>
      [{ number := 1, mode, validity, effective := 10 }]
  (lists.flatMap fun list => [(9 : Int), 10, 20, 30].map fun at_ =>
    vector (Json.mkObj [("history", Json.arr (list.map fun r => Json.mkObj [("number", toJson r.number),
        ("mode", r.mode.code), ("validity", toJson r.validity), ("effective", toJson r.effective)]).toArray),
        ("at", toJson at_)])
      (match policyAt list at_ with
        | none => Json.mkObj [("ok", false), ("number", (0 : Nat))]
        | some none => Json.mkObj [("ok", true), ("number", (0 : Nat))]
        | some (some r) => Json.mkObj [("ok", true), ("number", toJson r.number)])).toArray

def evaluateCase (items : List Item) (mode : Mode) (validity : Int) (replies : List Reply) : Json :=
  vector (Json.mkObj [("items", Json.arr (items.map (·.json)).toArray), ("mode", mode.code),
      ("validity", toJson validity), ("replies", Json.arr (replies.map fun r => Json.mkObj [("answer", r.answer.code),
        ("note", r.note), ("photo", r.photo)]).toArray)])
    (match evaluate items mode validity replies with
      | .error e => Json.mkObj [("refusal", e.code), ("outcome", ""), ("issues", toJson ([] : List Nat)),
        ("critical", toJson ([] : List Nat)), ("acknowledge", false)]
      | .ok r => Json.mkObj [("refusal", ""), ("outcome", r.outcome.code), ("issues", toJson r.issues),
        ("critical", toJson r.critical), ("acknowledge", r.acknowledge)])

def evaluateCases : Array Json := Id.run do
  let mut out := #[]
  let answers := [Answer.none_, .ok, .notOk, .notApplicable, .unknown]
  -- One question of every kind with every answer.
  for critical in [true, false] do
    for optional in [true, false] do
      for photo in [true, false] do
        for answer in answers do
          for mode in [Mode.block, .warn] do
            out := out.push (evaluateCase [{ critical, optional, photo }] mode 43200 [{ answer }])
          if photo then
            out := out.push (evaluateCase [{ critical, optional, photo }] .block 43200 [{ answer, photo }])
  -- Three questions: a critical one, an optional one and one that asks for a photo.
  let three : List Item := [{ critical := true }, { optional := true }, { photo := true }]
  for a in answers do
    for b in answers do
      for c in answers do
        for mode in [Mode.block, .warn] do
          if mode = .block ∨ a = .notOk then
            out := out.push (evaluateCase three mode 43200 [{ answer := a }, { answer := b }, { answer := c }])
  for note in ["", " ", "a", times "a" 140, times "a" 141, "a\nb"] do
    out := out.push (evaluateCase [{}] .block 43200 [{ answer := .ok, note }])
  out := out.push (evaluateCase three .block 43200 [{ answer := .ok }, { answer := .ok }])
  out := out.push (evaluateCase [{}] .block 43200 [{ answer := .ok }, { answer := .ok }])
  out := out.push (evaluateCase [] .block 43200 [])
  out := out.push (evaluateCase [{}] .unknown 43200 [{ answer := .ok }])
  out := out.push (evaluateCase [{}] .block 3599 [{ answer := .ok }])
  out := out.push (evaluateCase [{ label := "" }] .block 43200 [{ answer := .ok }])
  return out

def vectors : List Vectors :=
  [⟨"emp3/checklist-definition", ["B-BR-EMP-330"], definitionCases⟩,
   ⟨"emp3/checklist-template", ["B-BR-EMP-332"], resolveCases⟩,
   ⟨"emp3/checklist-policy", ["B-BR-EMP-333"], policyCases⟩,
   ⟨"emp3/checklist-outcome", ["B-BR-EMP-334"], evaluateCases⟩]

end Abastevo.Emp3Checklist
