import Abastevo.Rules.Emp1Expense

/-! One budget line: its period, its one dimension and its limit, and which facts belong to it
(`docs/enterprise/contract.md`, B-BR-EMP-198 and 199). What the line lets pass is B-BR-EMP-200 and 201. -/

namespace Abastevo.Emp1Budget

open Lean
open Money (parse maxTotal)
open Emp1Expense (Ref Scope category)

inductive Kind | organization | unit | costCentre | asset | employee
  deriving DecidableEq, Repr

def Kind.all : List Kind := [.organization, .unit, .costCentre, .asset, .employee]

def Kind.code : Kind → String
  | organization => "ORGANIZATION" | unit => "UNIT" | costCentre => "COST_CENTRE" | asset => "ASSET"
  | employee => "EMPLOYEE"

inductive Error | invalid | scope | outOfPeriod | dimension
  deriving DecidableEq, Repr

def Error.code : Error → String
  | invalid => "INVALID" | scope => "SCOPE" | outOfPeriod => "OUT_OF_PERIOD" | dimension => "DIMENSION_MISMATCH"

/-- A unit, cost centre, asset or employee. -/
structure Target where
  org : Nat
  kind : Kind
  id : Nat
  deriving DecidableEq, Repr

structure Dimension where
  org : Nat
  kind : Kind
  target : Option Target
  filter : Option String
  deriving Repr

/-- `NewDimension`. -/
def dimension (org : Nat) (kind : String) (target : Option Target) (filter : Option String) : Except Error Dimension :=
  match Kind.all.find? (·.code == kind) with
  | none => .error .invalid
  | some k =>
    if k = .organization ∧ target.isSome then .error .invalid
    else if k ≠ .organization ∧ target.all (·.kind != k) then .error .invalid
    else if target.any (·.org != org) then .error .scope
    else if filter.any (!category ·.toList) then .error .invalid
    else .ok ⟨org, k, target, filter⟩

structure Line where
  org : Nat
  id : Nat
  period : Scope
  dimension : Dimension
  limit : Nat
  deriving Repr

/-- What somebody writes for a line. A day is a number. -/
structure Input where
  ref : Ref := ⟨1, 5⟩
  start : Nat := 5
  stop : Nat := 20
  dimensionOrg : Nat := 1
  kind : String := "ORGANIZATION"
  target : Option Target := none
  filter : Option String := none
  limit : Option String := some "100"
  deriving Repr

/-- `NewDimension` and then `NewLine`, for organization `org`. -/
def line (org : Nat) (i : Input) : Except Error Line :=
  match dimension i.dimensionOrg i.kind i.target i.filter with
  | .error e => .error e
  | .ok d =>
    if i.ref.org ≠ org then .error .scope
    else if i.stop ≤ i.start then .error .invalid
    else if d.org ≠ org then .error .scope
    else match i.limit.bind (parse 0 maxTotal ·.toList) with
      | none => .error .invalid
      | some limit => .ok ⟨org, i.ref.id, { org, start := i.start, stop := i.stop }, d, limit⟩

/-- An expense, or a hold when it names a line, with what was recorded on it when it was made. -/
structure Fact where
  org : Nat := 1
  day : Nat := 7
  tags : List Target := []
  category : String := "FUEL"
  hold : Option Nat := none
  deriving Repr

/-- `NewTags`: at most one tag of a kind, and never the organization as a tag. -/
def goodTags (tags : List Target) : Bool :=
  tags.all (·.kind != .organization) && decide (tags.map (·.kind)).Nodup

def Fact.tag (f : Fact) (k : Kind) : Option Target := f.tags.find? (·.kind == k)

def Dimension.admits (d : Dimension) (f : Fact) : Bool :=
  (d.kind == .organization || (match f.tag d.kind, d.target with | some a, some b => a.id == b.id | _, _ => false))
    && d.filter.all (· == f.category)

/-- `Covers`, and the same questions for a hold. -/
def Line.covers (l : Line) (f : Fact) : Option Error :=
  if !goodTags f.tags then some .invalid
  else if f.org ≠ l.org ∨ f.tags.any (·.org != l.org) then some .scope
  else if !l.period.holds f.day then some .outOfPeriod
  else if f.hold.any (· != l.id) || !l.dimension.admits f then some .dimension
  else none

structure Dimensioned (org : Nat) (raw : String) (target : Option Target) (filter : Option String) (d : Dimension) :
    Prop where
  same : d.org = org ∧ d.target = target ∧ d.filter = filter ∧ d.kind.code = raw
  alone : d.kind = .organization → target = none
  named : d.kind ≠ .organization → ∃ t, target = some t ∧ t.kind = d.kind ∧ t.org = org
  filtered : ∀ c, filter = some c → category c.toList = true

theorem dimensioned {org : Nat} {raw : String} {target : Option Target} {filter : Option String} {d : Dimension}
    (h : dimension org raw target filter = .ok d) : Dimensioned org raw target filter d := by
  unfold dimension at h
  split at h
  · simp at h
  · rename_i k found
    iterate 4 (split at h; · simp at h)
    rename_i alone named own filtered
    cases h
    have code := List.find?_some found
    refine ⟨⟨rfl, rfl, rfl, by simpa using code⟩, fun o => ?_, fun o => ?_, fun c e => ?_⟩
    · simpa [show k = .organization from o] using alone
    · have o : k ≠ .organization := o
      cases target with
      | none => simp [o] at named
      | some t => exact ⟨t, rfl, by simpa [o] using named, by simpa using own⟩
    · simpa [e] using filtered

theorem lined {org : Nat} {i : Input} {l : Line} (h : line org i = .ok l) :
    dimension i.dimensionOrg i.kind i.target i.filter = .ok l.dimension ∧ i.ref = ⟨org, l.id⟩ ∧ l.org = org
      ∧ l.period = { org, start := i.start, stop := i.stop } ∧ i.start < i.stop ∧ l.dimension.org = org
      ∧ ∃ text, i.limit = some text ∧ parse 0 maxTotal text.toList = some l.limit := by
  unfold line at h
  split at h
  · simp at h
  · rename_i d ok
    iterate 3 (split at h; · simp at h)
    rename_i mine period own
    split at h
    · simp at h
    · rename_i limit read
      cases h
      obtain ⟨text, e, p⟩ := Option.bind_eq_some_iff.mp read
      have mine : i.ref.org = org := by simpa using mine
      exact ⟨ok, by rw [← mine], rfl, rfl, by omega, by simpa using own, text, e, p⟩

/-! ### One line (B-BR-EMP-198) -/

/-- There is no line without a written limit, and nothing but a plain number of centavos is one: not an empty text,
not a sign, not a decimal, not "unlimited". No line has a limit above the ceiling. -/
@[rule "B-BR-EMP-198"]
theorem no_line_without_a_written_limit (org : Nat) (i : Input) (l : Line) (h : line org i = .ok l) :
    ∃ text, i.limit = some text ∧ text ≠ "" ∧ (∀ c ∈ text.toList, c.isDigit = true) ∧ l.limit ≤ maxTotal := by
  obtain ⟨_, _, _, _, _, _, text, e, p⟩ := lined h
  refine ⟨text, e, ?_, fun c m => ?_, (Money.an_accepted_value_is_inside_its_bounds _ _ _ _ p).2⟩
  · rintro rfl; simp [parse] at p
  · cases d : c.isDigit with
    | true => rfl
    | false => rw [Money.anything_but_digits_is_refused 0 maxTotal text.toList c m d] at p; simp at p

/-- A line is of one organization, from its reference to its target, and has at least one day. -/
@[rule "B-BR-EMP-198"]
theorem a_line_is_of_one_organization_and_has_days (org : Nat) (i : Input) (l : Line) (h : line org i = .ok l) :
    l.org = org ∧ i.ref.org = org ∧ l.dimension.org = org ∧ (∀ t, l.dimension.target = some t → t.org = org)
      ∧ l.period.holds i.start = true ∧ l.period.holds i.stop = false := by
  obtain ⟨d, r, o, p, days, own, _⟩ := lined h
  have d := dimensioned d
  refine ⟨o, by rw [r], own, fun t e => ?_, by rw [p]; simp [Scope.holds, days], by rw [p]; simp [Scope.holds]⟩
  by_cases k : l.dimension.kind = .organization
  · rw [d.same.2.1, d.alone k] at e; simp at e
  · obtain ⟨x, ex, _, ox⟩ := d.named k
    rw [d.same.2.1, ex] at e
    cases e
    rw [ox, ← d.same.1]; exact own

/-! ### The facts of a line (B-BR-EMP-199) -/

/-- The whole organization has no target; every other kind has exactly one, of its own kind. -/
@[rule "B-BR-EMP-199"]
theorem a_target_exactly_when_the_kind_needs_one (org : Nat) (i : Input) (l : Line) (h : line org i = .ok l) :
    (l.dimension.kind = .organization ↔ l.dimension.target = none)
      ∧ ∀ t, l.dimension.target = some t → t.kind = l.dimension.kind := by
  have d := dimensioned (lined h).1
  rw [d.same.2.1]
  by_cases k : l.dimension.kind = .organization
  · simp [k, d.alone k]
  · obtain ⟨t, e, kt, _⟩ := d.named k
    refine ⟨by simp [k, e], fun x ex => ?_⟩
    rw [e] at ex; cases ex; exact kt

theorem covered {l : Line} {f : Fact} (h : l.covers f = none) :
    goodTags f.tags = true ∧ f.org = l.org ∧ (∀ t ∈ f.tags, t.org = l.org) ∧ l.period.holds f.day = true
      ∧ (∀ n, f.hold = some n → n = l.id) ∧ l.dimension.admits f = true := by
  unfold Line.covers at h
  iterate 4 (split at h; · simp at h)
  rename_i good own day fits
  simp only [Bool.or_eq_true, not_or] at fits
  simp only [not_or] at own
  refine ⟨by simpa using good, by simpa using own.1, by simpa using own.2, by simpa using day, ?_,
    by simpa using fits.2⟩
  intro n e
  simpa [e] using fits.1

/-- A fact counts for a line only with the very target recorded on it, of the same kind and organization: no tag, or
the same number under another kind, is no match. A hold counts only for the line that it names. -/
@[rule "B-BR-EMP-199"]
theorem only_the_recorded_target_counts (org : Nat) (i : Input) (l : Line) (h : line org i = .ok l) (f : Fact)
    (ok : l.covers f = none) :
    f.org = org ∧ (∀ t, l.dimension.target = some t → t ∈ f.tags) ∧ (∀ n, f.hold = some n → n = l.id)
      ∧ ∀ c, l.dimension.filter = some c → c = f.category := by
  obtain ⟨_, own, tags, _, hold, fits⟩ := covered ok
  have o := (a_line_is_of_one_organization_and_has_days org i l h)
  have k := (a_target_exactly_when_the_kind_needs_one org i l h)
  simp only [Dimension.admits, Bool.and_eq_true, Bool.or_eq_true, beq_iff_eq] at fits
  refine ⟨own.trans o.1, fun t e => ?_, hold, fun c e => by simpa [e] using fits.2⟩
  rcases fits.1 with org_ | same
  · rw [k.1.mp org_] at e; simp at e
  · split at same
    · rename_i a b ha hb
      rw [hb] at e
      cases e
      have ma := List.mem_of_find?_eq_some ha
      have ka : a.kind = l.dimension.kind := by simpa using List.find?_some ha
      have : a = t := by
        obtain ⟨ao, ak, ai⟩ := a
        obtain ⟨bo, bk, bi⟩ := t
        have x := tags _ ma
        have y := o.2.2.2.1 _ hb
        have z := k.2 _ hb
        simp only at x y z ka same
        rw [show ai = bi by simpa using same, ka, z, x, y, o.1]
      exact this ▸ ma
    · simp at same

theorem one_of_a_kind {tags : List Target} (unique : (tags.map (·.kind)).Nodup) {x y : Target} (mx : x ∈ tags)
    (my : y ∈ tags) (same : x.kind = y.kind) : x = y := by
  induction tags with
  | nil => simp at mx
  | cons t rest ih =>
    simp only [List.map_cons, List.nodup_cons] at unique
    rcases List.mem_cons.mp mx with rfl | hx <;> rcases List.mem_cons.mp my with rfl | hy
    · rfl
    · exact absurd (List.mem_map.mpr ⟨y, hy, same.symm⟩) unique.1
    · exact absurd (List.mem_map.mpr ⟨x, hx, same⟩) unique.1
    · exact ih unique.2 hx hy

/-- One fact never takes from two cost centres, two units, two assets or two drivers. -/
@[rule "B-BR-EMP-199"]
theorem one_fact_is_in_one_target_of_a_kind (org : Nat) (i j : Input) (l m : Line) (hl : line org i = .ok l)
    (hm : line org j = .ok m) (f : Fact) (okl : l.covers f = none) (okm : m.covers f = none)
    (kind : l.dimension.kind = m.dimension.kind) : l.dimension.target = m.dimension.target := by
  have kl := a_target_exactly_when_the_kind_needs_one org i l hl
  have km := a_target_exactly_when_the_kind_needs_one org j m hm
  cases a : l.dimension.target with
  | none => exact (km.1.mp (kind ▸ kl.1.mpr a)).symm
  | some x => cases b : m.dimension.target with
    | none => rw [kl.1.mp (kind ▸ km.1.mpr b)] at a; simp at a
    | some y =>
      have mx := (only_the_recorded_target_counts org i l hl f okl).2.1 x a
      have my := (only_the_recorded_target_counts org j m hm f okm).2.1 y b
      have unique : (f.tags.map (·.kind)).Nodup := by
        have g := (covered okl).1
        simp only [goodTags, Bool.and_eq_true, decide_eq_true_eq] at g
        exact g.2
      have same : x.kind = y.kind := by rw [kl.2 x a, km.2 y b, kind]
      rw [one_of_a_kind unique mx my same]

/-- What counts for a cost centre in a month counts for the whole organization in that month too. -/
@[rule "B-BR-EMP-199"]
theorem a_part_is_inside_the_whole (org : Nat) (i j : Input) (l whole : Line) (hl : line org i = .ok l)
    (hw : line org j = .ok whole) (all : whole.dimension.kind = .organization ∧ whole.dimension.filter = none)
    (days : l.period = whole.period) (f : Fact) (cost : f.hold = none) (ok : l.covers f = none) :
    whole.covers f = none := by
  obtain ⟨good, own, tags, day, _, _⟩ := covered ok
  have o := (lined hl).2.2.1
  have w := (lined hw).2.2.1
  unfold Line.covers
  rw [w, ← days]
  rw [o] at own tags
  have tags : f.tags.any (·.org != org) = false := by simpa using tags
  simp [good, own, tags, day, cost, Dimension.admits, all.1, all.2]

/-! ### Cases for the code -/

def Target.json (t : Target) : Json := Json.mkObj [("org", t.org), ("kind", t.kind.code), ("id", t.id)]

def orNull {α : Type} (f : α → Json) : Option α → Json
  | none => Json.null
  | some a => f a

def Input.json (i : Input) : Json := Json.mkObj [("org", i.ref.org), ("id", i.ref.id), ("start", i.start),
  ("stop", i.stop), ("dimensionOrg", i.dimensionOrg), ("kind", i.kind), ("target", orNull Target.json i.target),
  ("filter", orNull Json.str i.filter), ("limit", orNull Json.str i.limit)]

def lineCase (i : Input) : Json := vector i.json (match line 1 i with
  | .error e => Json.mkObj [("answer", e.code), ("limit", 0)]
  | .ok l => Json.mkObj [("answer", "OK"), ("limit", l.limit)])

def lineCases : Array Json :=
  let limits := ["0", "1", "100", "1000000000000", "1000000000001", "", " ", "-1", "+1", "1.0", "1,00", "1.000", "01",
    "00", " 1", "1 ", "unlimited", "UNLIMITED", "1e3", "٣"]
  let kinds := ["", "unit", " UNIT", "UNIT ", "DRIVER", "TRIP", "CATEGORY"]
  let targets : List (Option Target) := none :: Kind.all.tail.map fun k => some ⟨1, k, 7⟩
  (limits.map (fun t => lineCase { limit := some t }) ++ [lineCase { limit := none }]
    ++ (kinds ++ Kind.all.map Kind.code).flatMap (fun kind => targets.map fun target => lineCase { kind, target })
    ++ [(5, 5), (6, 5), (5, 6), (1, 30)].map (fun p => lineCase { start := p.1, stop := p.2 })
    ++ ["FUEL", "", "fuel", "FUEL ", "9A"].flatMap (fun f => [lineCase { filter := some f },
        lineCase { kind := "UNIT", target := some ⟨1, .unit, 7⟩, filter := some f }])
    ++ [ lineCase { ref := ⟨2, 5⟩ }, lineCase { dimensionOrg := 2 },
      lineCase { kind := "UNIT", target := some ⟨2, .unit, 7⟩ },
      lineCase { kind := "UNIT", target := some ⟨2, .asset, 7⟩ },
      lineCase { kind := "UNIT", target := some ⟨2, .unit, 7⟩, filter := some "fuel" },
      lineCase { kind := "UNIT", target := some ⟨2, .unit, 7⟩, dimensionOrg := 2 },
      -- The first question that fails gives the answer.
      lineCase { ref := ⟨2, 5⟩, limit := none }, lineCase { ref := ⟨2, 5⟩, start := 9, stop := 9 },
      lineCase { dimensionOrg := 2, start := 9, stop := 9 }, lineCase { dimensionOrg := 2, limit := none } ]).toArray

def Fact.json (f : Fact) : Json := Json.mkObj [("org", f.org), ("day", f.day),
  ("tags", toJson (f.tags.map Target.json)), ("category", f.category),
  ("hold", orNull (fun (n : Nat) => (n : Json)) f.hold)]

def factCase (i : Input) (f : Fact) : Json := vector (Json.mkObj [("line", i.json), ("fact", f.json)])
  (match line 1 i with
    | .error _ => Json.null
    | .ok l => match l.covers f with | none => "OK" | some e => Json.str e.code)

def factCases : Array Json :=
  let one (k : Kind) (id : Nat := 7) (org : Nat := 1) : Target := ⟨org, k, id⟩
  let kinds := Kind.all.tail
  let lines : List Input := {} :: kinds.map fun k => { kind := k.code, target := some (one k) }
  let tags : List (List Target) := [[], kinds.map (one ·), kinds.map (one · 8)] ++ kinds.map (fun k => [one k])
    ++ [[one .unit, one .asset 8], [one .unit 8, one .asset]]
  (lines.flatMap (fun i => tags.flatMap fun t => [factCase i { tags := t }, factCase i { tags := t, hold := some 5 }])
    ++ [4, 5, 19, 20].flatMap (fun day => [factCase {} { day }, factCase {} { day, hold := some 5 }])
    ++ lines.flatMap (fun i => ([some "FUEL", some "TOLL"] : List (Option String)).map fun filter =>
        factCase { i with filter } { tags := kinds.map (one ·) })
    ++ [ factCase {} { hold := some 6 }, factCase { filter := some "TOLL" } { hold := some 5 },
      factCase { filter := some "FUEL" } { hold := some 5 }, factCase {} { org := 2 },
      factCase {} { org := 2, hold := some 5 },
      factCase {} { tags := [one .unit 7 2] }, factCase {} { tags := [one .unit 7 2], hold := some 5 },
      factCase { kind := "UNIT", target := some (one .unit) } { tags := [one .unit 7 2] },
      factCase {} { tags := [one .unit, one .unit] }, factCase {} { tags := [one .unit, one .unit 8] },
      factCase {} { org := 2, day := 30 }, factCase { filter := some "TOLL" } { day := 30 },
      factCase {} { day := 30, hold := some 6 } ]).toArray

def vectors : List Vectors :=
  [ ⟨"emp1/budget-line", ["B-BR-EMP-198", "B-BR-EMP-199"], lineCases⟩,
    ⟨"emp1/budget-fact", ["B-BR-EMP-199"], factCases⟩ ]

end Abastevo.Emp1Budget
