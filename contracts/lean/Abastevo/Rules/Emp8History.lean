import Abastevo.Kernel.Contract

/-! Fuelings from before the company used Abastevo, brought in a sheet (`docs/enterprise/contract.md`, B-BR-EMP-832 to
835). Days are numbers, and day 1 is 2000-01-01. A clock is a minute of the day. Litres are mL, money is centavos. -/

namespace Abastevo.Emp8History

open Lean

inductive Code
  | vehicleUnknown | vehicleAmbiguous | vehicleDraft | vehicleImplement | vehicleNotInCompany | future | tooOld | locked
  | productUnknown | productNotAccepted | quantityInvalid | overCapacity | paidInvalid | readingInvalid | personalNumber
  | repeated | imported | recorded | dispensed | doubt
  deriving DecidableEq, Repr

def Code.code : Code → String
  | vehicleUnknown => "VEHICLE_UNKNOWN" | vehicleAmbiguous => "VEHICLE_AMBIGUOUS" | vehicleDraft => "VEHICLE_DRAFT"
  | vehicleImplement => "VEHICLE_IMPLEMENT" | vehicleNotInCompany => "VEHICLE_NOT_IN_COMPANY"
  | future => "IN_THE_FUTURE"
  | tooOld => "TOO_OLD" | locked => "PERIOD_LOCKED" | productUnknown => "PRODUCT_UNKNOWN"
  | productNotAccepted => "PRODUCT_NOT_ACCEPTED" | quantityInvalid => "QUANTITY_INVALID"
  | overCapacity => "OVER_CAPACITY"
  | paidInvalid => "PAID_INVALID" | readingInvalid => "READING_INVALID" | personalNumber => "PERSONAL_NUMBER"
  | repeated => "REPEATED_LINE" | imported => "ALREADY_IMPORTED" | recorded => "ALREADY_RECORDED"
  | dispensed => "ALREADY_DISPENSED" | doubt => "READING_IN_DOUBT"

/-! ### The vehicle of a day (`historyVehicle`) -/

structure Vehicle where
  id : Nat := 1
  /-- The plate or the fleet number that the sheet writes. -/
  key : Nat := 1
  draft : Bool := false
  implement : Bool := false
  acquired : Option Nat := none
  disposed : Option Nat := none
  /-- What each registered tank accepts and holds, with the tolerance. None says nothing about its fuel. -/
  limits : List (String × Nat) := []
  deriving DecidableEq, Repr

def inCompany (v : Vehicle) (day : Nat) : Bool :=
  decide (v.acquired.getD 0 ≤ day) && v.disposed.all fun d => decide (day ≤ d)

def pick (found : List Vehicle) (day : Nat) : Except Code Vehicle :=
  if found = [] then .error .vehicleUnknown
  else if found.filter (!·.draft) = [] then .error .vehicleDraft
  else if (found.filter (!·.draft)).filter (!·.implement) = [] then .error .vehicleImplement
  else match ((found.filter (!·.draft)).filter (!·.implement)).filter (inCompany · day) with
    | [] => .error .vehicleNotInCompany
    | [v] => .ok v
    | _ => .error .vehicleAmbiguous

/-- A line belongs to the one vehicle that had the plate or number and was in the company on that day, neither a draft
nor an implement. When two could be meant, none is chosen. -/
@[rule "B-BR-EMP-832"]
theorem the_vehicle_is_the_only_one_that_was_there (found : List Vehicle) (day : Nat) (v : Vehicle)
    (h : pick found day = .ok v) :
    v ∈ found ∧ v.draft = false ∧ v.implement = false ∧ inCompany v day = true ∧
      ∀ other ∈ found, other.draft = false → other.implement = false → inCompany other day = true → other = v := by
  unfold pick at h
  split at h <;> try (simp at h; done)
  split at h <;> try (simp at h; done)
  split at h <;> try (simp at h; done)
  split at h
  · simp at h
  · rename_i only one
    simp only [Except.ok.injEq] at h
    subst h
    have member : ∀ x, x ∈ ((found.filter (!·.draft)).filter (!·.implement)).filter (inCompany · day) ↔ x = only := by
      intro x; rw [one]; simp
    simp only [List.mem_filter, Bool.not_eq_true'] at member
    have self := (member only).mpr rfl
    exact ⟨self.1.1.1, self.1.1.2, self.1.2, self.2, fun x a b c d => (member x).mp ⟨⟨⟨a, b⟩, c⟩, d⟩⟩
  · simp at h

/-- An archived vehicle still receives the days up to its disposal, and no vehicle receives a day outside its life. -/
@[rule "B-BR-EMP-832"]
theorem a_day_outside_the_life_is_refused (v : Vehicle) (day : Nat)
    (outside : (∃ a, v.acquired = some a ∧ day < a) ∨ ∃ d, v.disposed = some d ∧ d < day) (found : List Vehicle) :
    pick found day ≠ .ok v := by
  intro h
  have := (the_vehicle_is_the_only_one_that_was_there found day v h).2.2.2.1
  simp only [inCompany, Bool.and_eq_true, decide_eq_true_eq] at this
  rcases outside with ⟨a, e, l⟩ | ⟨d, e, l⟩ <;> simp only [e, Option.getD_some, Option.all_some,
      decide_eq_true_eq] at this <;> omega

/-! ### Two records of one fueling (`Supply.Similar`) -/

structure Supply where
  asset : Nat := 1
  product : String := "DIESEL_S10"
  day : Nat := 50
  clock : Option Nat := none
  quantity : Nat := 100
  paid : Nat := 500
  deriving DecidableEq, Repr

def minutes (s : Supply) : Nat := s.day * 1440 + s.clock.getD 0

/-- Close in time: the window, or the whole day when one of the two has no time. -/
def near (window : Nat) (a b : Supply) : Bool := match a.clock, b.clock with
  | some _, some _ => decide (minutes a ≤ minutes b + window ∧ minutes b ≤ minutes a + window)
  | _, _ => decide (a.day = b.day)

def similar (window : Nat) (a b : Supply) : Bool :=
  decide (a.asset = b.asset ∧ a.product = b.product) &&
    (near window a b && decide (a.quantity = b.quantity ∨ a.paid = b.paid) ||
      decide (a.day = b.day ∧ a.quantity = b.quantity ∧ a.paid = b.paid))

theorem near_both_ways (w : Nat) (a b : Supply) : near w a b = near w b a := by
  rw [Bool.eq_iff_iff]
  unfold near
  cases a.clock <;> cases b.clock <;> simp only [decide_eq_true_eq] <;>
    exact ⟨fun h => by first | exact ⟨h.2, h.1⟩ | exact h.symm, fun h => by first | exact ⟨h.2, h.1⟩ | exact h.symm⟩

theorem similar_both_ways (w : Nat) (a b : Supply) : similar w a b = similar w b a := by
  unfold similar
  rw [near_both_ways]
  have e : ∀ {α : Type} (x y : α), (x = y) = (y = x) := fun x y => propext ⟨Eq.symm, Eq.symm⟩
  simp only [e a.asset, e a.product, e a.quantity, e a.paid, e a.day]

/-- The same fueling again is always similar, with or without its time, whatever the window of the company. -/
@[rule "B-BR-EMP-834"]
theorem the_same_fueling_is_always_similar (w : Nat) (s t : Supply) (a : t.asset = s.asset) (p : t.product = s.product)
    (d : t.day = s.day) (q : t.quantity = s.quantity) (v : t.paid = s.paid) : similar w s t = true := by
  simp [similar, a, p, d, q, v]

/-- Without a time the whole day is the window: the same litres or the same total are enough. -/
@[rule "B-BR-EMP-834"]
theorem without_a_time_the_day_is_the_window (w : Nat) (s t : Supply) (none_ : s.clock = none ∨ t.clock = none)
    (a : s.asset = t.asset) (p : s.product = t.product) (d : s.day = t.day)
    (same : s.quantity = t.quantity ∨ s.paid = t.paid) : similar w s t = true := by
  have : near w s t = true := by
    unfold near
    rcases none_ with n | n <;> rw [n] <;> cases s.clock <;> simp [d]
  simp [similar, a, p, this, same]

/-- The time tells two real fuelings of a day apart, unless both the litres and the total are the same. -/
@[rule "B-BR-EMP-834"]
theorem the_time_tells_two_fuelings_apart (w : Nat) (s t : Supply) (x y : Nat) (a : s.clock = some x)
    (b : t.clock = some y)
    (far : minutes s + w < minutes t) (other : s.quantity ≠ t.quantity ∨ s.paid ≠ t.paid) : similar w s t = false := by
  have : near w s t = false := by simp only [near, a, b, decide_eq_false_iff_not]; omega
  simp only [similar, this, Bool.false_and, Bool.false_or, Bool.and_eq_false_iff, decide_eq_false_iff_not, not_and]
  exact .inr fun _ q => by rcases other with o | o; exact absurd q o; exact o

/-! ### One line by itself (`historyEntry`) -/

structure Line where
  line : Nat
  vehicle : Nat := 1
  day : Nat := 50
  clock : Option Nat := none
  product : String := "DIESEL_S10"
  quantity : Nat := 100
  paid : Nat := 500
  /-- Nothing is an empty cell, `some none` a text that is no reading, and a number is kilometres. -/
  reading : Option (Option Nat) := none
  /-- The name of the supplier or the note holds a number in the shape of a CPF. -/
  personal : Bool := false
  /-- The month of the day is closed. -/
  closed : Bool := false
  deriving DecidableEq, Repr

/-- Now, in the zone of the company. -/
structure Now where
  day : Nat := 100
  clock : Nat := 600
  window : Nat := 30
  deriving DecidableEq, Repr

structure Entry where
  line : Nat
  supply : Supply
  reading : Option Nat
  deriving DecidableEq, Repr

def inLitres : List String := ["ETHANOL", "GASOLINE_REGULAR", "GASOLINE_ADDITIVED", "GASOLINE_PREMIUM_GRADE",
    "DIESEL_S10",
  "DIESEL_S500", "ARLA_32"]

/-- It certainly did not happen by now. -/
def ahead (n : Now) (l : Line) : Bool := match l.clock with
  | some c => decide (n.day * 1440 + n.clock < l.day * 1440 + c)
  | none => decide (n.day < l.day)

def flag (wrong : Bool) (c : Code) : List Code := if wrong then [c] else []

/-- What is said about the tanks: a vehicle without a registered one says nothing. -/
def tank (l : Line) (vehicle : Except Code Vehicle) : List Code := match vehicle with
  | .error _ => []
  | .ok v => if v.limits = [] ∨ l.product ∉ inLitres then [] else match v.limits.lookup l.product with
    | none => [.productNotAccepted]
    | some most => flag (decide (0 < l.quantity ∧ l.quantity ≤ 1000000000 ∧ most < l.quantity)) .overCapacity

/-- Everything that is wrong with one line. -/
def wrong (n : Now) (l : Line) (vehicle : Except Code Vehicle) : List Code :=
  (match vehicle with | .error c => [c] | .ok _ => []) ++ flag (ahead n l) .future ++
      flag (decide (l.day < 1)) .tooOld ++
    flag l.closed .locked ++ flag (decide (l.product ∉ inLitres)) .productUnknown ++
    flag (decide (l.quantity = 0 ∨ 1000000000 < l.quantity)) .quantityInvalid ++ tank l vehicle ++
    flag (decide (l.paid = 0 ∨ 1000000000000 < l.paid)) .paidInvalid ++ flag l.personal .personalNumber ++
    (match vehicle with | .error _ => [] | .ok _ => flag (decide (l.reading = some none)) .readingInvalid)

def read (vehicles : List Vehicle) (n : Now) (l : Line) : Except (List Code) Entry :=
  match pick (vehicles.filter fun v => decide (v.key = l.vehicle)) l.day with
  | .error c => .error (wrong n l (.error c))
  | .ok v => if wrong n l (.ok v) = [] then .ok ⟨l.line, ⟨v.id, l.product, l.day, l.clock, l.quantity, l.paid⟩,
      l.reading.join⟩
    else .error (wrong n l (.ok v))

theorem no_flag {b : Bool} {c : Code} : flag b c = [] ↔ b = false := by cases b <;> simp [flag]

/-- A line enters only as a fueling that could have happened: a day from the year 2000 up to now in an open month, a
fuel that is sold in litres and that the tank accepts, no more than the tank holds, and a total above zero. -/
@[rule "B-BR-EMP-833"]
theorem a_line_that_enters_is_a_possible_fueling (vehicles : List Vehicle) (n : Now) (clock : n.clock < 1440) (l : Line)
    (e : Entry) (h : read vehicles n l = .ok e) :
    1 ≤ l.day ∧ l.day ≤ n.day ∧ l.closed = false ∧ l.product ∈ inLitres ∧ 1 ≤ l.quantity ∧ 1 ≤ l.paid ∧
        l.paid ≤ 1000000000000 ∧
      l.personal = false ∧ ∃ v ∈ vehicles, v.key = l.vehicle ∧ e.supply.asset = v.id ∧
        (v.limits ≠ [] → ∃ most, v.limits.lookup l.product = some most ∧ l.quantity ≤ most) := by
  unfold read at h
  split at h
  · simp at h
  · rename_i v found
    split at h
    · rename_i clean
      simp only [Except.ok.injEq] at h
      subst h
      simp only [wrong, List.append_eq_nil_iff, no_flag, decide_eq_false_iff_not, not_or, Decidable.not_not] at clean
      obtain ⟨⟨⟨⟨⟨⟨⟨⟨⟨_, late⟩, old⟩, open_⟩, fuel⟩, litres⟩, room⟩, total⟩, person⟩, _⟩ := clean
      have there := (the_vehicle_is_the_only_one_that_was_there _ _ _ found).1
      simp only [List.mem_filter, decide_eq_true_eq] at there
      refine ⟨by omega, ?_, open_, fuel, by omega, by omega, by omega, person, v, there.1, there.2, rfl, ?_⟩
      · unfold ahead at late
        split at late <;> simp only [decide_eq_false_iff_not] at late
        · omega
        · omega
      · intro some_
        simp only [tank, some_, fuel, not_true_eq_false, or_self, ite_false] at room
        split at room
        · simp at room
        · rename_i most is
          simp only [no_flag, decide_eq_false_iff_not] at room
          exact ⟨most, is, by omega⟩
    · simp at h

/-! ### The lines of a sheet against each other and what is stored (`JudgeHistory`) -/

/-- What is stored near each line, and where it came from. -/
abbrev Stored := Nat → List (Supply × Code)

def clash (w : Nat) (stored : Stored) (accepted : List Entry) (e : Entry) : Option (Code × Nat) :=
  match (stored e.line).find? fun s => similar w e.supply s.1 with
  | some s => some (s.2, 0)
  | none => (accepted.find? fun a => similar w e.supply a.supply).map fun a => (.repeated, a.line)

def accept (w : Nat) (stored : Stored) : List Entry → List Entry → List Entry
  | accepted, [] => accepted
  | accepted, e :: rest => if (clash w stored accepted e).isSome then accept w stored accepted rest
    else accept w stored (accepted ++ [e]) rest

theorem no_clash {w : Nat} {stored : Stored} {accepted : List Entry} {e : Entry}
    (h : (clash w stored accepted e).isSome = false) :
    (∀ s ∈ stored e.line, similar w e.supply s.1 = false) ∧ ∀ a ∈ accepted, similar w e.supply a.supply = false := by
  unfold clash at h
  split at h
  · simp at h
  · rename_i none_
    simp only [Option.isSome_map, Option.isSome_eq_false_iff, Option.isNone_iff_eq_none, List.find?_eq_none,
      Bool.not_eq_true] at h none_
    exact ⟨none_, h⟩

theorem accepted_apart (w : Nat) (stored : Stored) (lines accepted : List Entry)
    (apart : accepted.Pairwise fun a b => similar w a.supply b.supply = false)
    (clean : ∀ a ∈ accepted, ∀ s ∈ stored a.line, similar w a.supply s.1 = false) :
    ((accept w stored accepted lines).Pairwise fun a b => similar w a.supply b.supply = false) ∧
      ∀ a ∈ accept w stored accepted lines, ∀ s ∈ stored a.line, similar w a.supply s.1 = false := by
  induction lines generalizing accepted with
  | nil => exact ⟨apart, clean⟩
  | cons e rest ih =>
    unfold accept
    split
    · exact ih accepted apart clean
    · rename_i free
      obtain ⟨far, new⟩ := no_clash (by simpa using free)
      refine ih _ ?_ ?_
      · refine List.pairwise_append.mpr ⟨apart, List.pairwise_singleton _ _, ?_⟩
        intro a ha b hb
        rw [List.mem_singleton.mp hb, similar_both_ways]
        exact new a ha
      · intro a ha
        rcases List.mem_append.mp ha with old | last
        · exact clean a old
        · rw [List.mem_singleton.mp last]; exact far

/-- However the sheet repeats itself or what the company already has, no two lines that enter are similar, and none is
similar to an imported line, to a fueling of a driver or to a supply of the internal stock. -/
@[rule "B-BR-EMP-834"]
theorem no_line_enters_twice (w : Nat) (stored : Stored) (lines : List Entry) :
    ((accept w stored [] lines).Pairwise fun a b => similar w a.supply b.supply = false) ∧
      ∀ a ∈ accept w stored [] lines, ∀ s ∈ stored a.line, similar w a.supply s.1 = false :=
  accepted_apart w stored lines [] List.Pairwise.nil (by simp)

/-- The same sheet again, against what it left, brings nothing: every line is similar to the one it stored. -/
@[rule "B-BR-EMP-834"]
theorem the_same_sheet_again_enters_nothing (w : Nat) (stored : Stored) (lines : List Entry)
    (kept : ∀ e ∈ lines, ∃ s ∈ stored e.line, s.1 = e.supply) : accept w stored [] lines = [] := by
  induction lines with
  | nil => rfl
  | cons e rest ih =>
    unfold accept
    have taken : (clash w stored [] e).isSome = true := by
      cases c : (clash w stored [] e).isSome with
      | true => rfl
      | false =>
        obtain ⟨s, hs, same⟩ := kept e (.head _)
        have := (no_clash c).1 s hs
        rw [same, the_same_fueling_is_always_similar w e.supply e.supply rfl rfl rfl rfl rfl] at this
        exact absurd this (by decide)
    rw [taken, ite_eq_left rfl]
    exact ih fun x hx => kept x (.tail _ hx)

/-! ### Which readings are trusted (`TrustedReadings`)

The rule says it with every longest sequence that never goes back. The model looks at all of them; the code finds the
same readings without listing them. -/

structure Point where
  place : Nat
  day : Nat
  clock : Option Nat
  value : Nat
  deriving DecidableEq, Repr

/-- Without all of its times, the readings of a day follow their value. -/
def sooner (loose : Nat → Bool) (a b : Point) : Bool :=
  let key (p : Point) : List Nat := [p.day, if loose p.day then 0 else p.clock.getD 0, p.value, p.place]
  decide (key a ≤ key b)

def place (loose : Nat → Bool) (p : Point) : List Point → List Point
  | [] => [p]
  | q :: rest => if sooner loose p q then p :: q :: rest else q :: place loose p rest

def ordered (points : List Point) : List Point :=
  points.foldr (place fun day => points.any fun p => p.day = day ∧ p.clock = none) []

def rises (l : List Point) : Prop := l.Pairwise fun a b => a.value ≤ b.value
instance (l : List Point) : Decidable (rises l) := inferInstanceAs (Decidable (l.Pairwise _))

def parts : List Point → List (List Point)
  | [] => [[]]
  | a :: l => (parts l).map (a :: ·) ++ parts l

def runs (l : List Point) : List (List Point) := (parts l).filter fun s => decide (rises s)
def most (l : List Point) : Nat := (runs l).foldr (fun s n => max s.length n) 0
def longest (l : List Point) : List (List Point) := (runs l).filter fun s => decide (s.length = most l)
def trusted (l : List Point) (p : Point) : Bool := (longest l).all fun s => decide (p ∈ s)

theorem in_parts {s l : List Point} : s ∈ parts l ↔ s.Sublist l := by
  induction l generalizing s with
  | nil => simp [parts]
  | cons a l ih =>
    simp only [parts, List.mem_append, List.mem_map, ih]
    constructor
    · rintro (⟨t, ht, rfl⟩ | h)
      · exact ht.cons_cons a
      · exact h.cons a
    · intro h
      cases h with
      | cons _ h => exact .inr h
      | cons_cons _ h => exact .inl ⟨_, h, rfl⟩

theorem in_runs {s l : List Point} : s ∈ runs l ↔ s.Sublist l ∧ rises s := by simp [runs, in_parts]

theorem not_above (all : List (List Point)) (s : List Point) (h : s ∈ all) :
    s.length ≤ all.foldr (fun s n => max s.length n) 0 := by
  induction all with
  | nil => simp at h
  | cons a rest ih =>
    simp only [List.foldr_cons]
    rcases List.mem_cons.mp h with e | e
    · rw [e]; omega
    · have := ih e; omega

theorem some_reaches (all : List (List Point)) (h : all ≠ []) :
    ∃ s ∈ all, s.length = all.foldr (fun s n => max s.length n) 0 := by
  induction all with
  | nil => exact absurd rfl h
  | cons a rest ih =>
    simp only [List.foldr_cons]
    by_cases r : rest = []
    · exact ⟨a, .head _, by simp [r]⟩
    · obtain ⟨s, hs, e⟩ := ih r
      by_cases bigger : s.length ≤ a.length
      · exact ⟨a, .head _, by omega⟩
      · exact ⟨s, .tail _ hs, by omega⟩

theorem a_longest_exists (l : List Point) : ∃ s ∈ longest l, s.Sublist l ∧ rises s := by
  have : ([] : List Point) ∈ runs l := in_runs.mpr ⟨List.nil_sublist l, List.Pairwise.nil⟩
  obtain ⟨s, hs, e⟩ := some_reaches (runs l) (List.ne_nil_of_mem this)
  exact ⟨s, by simp [longest, hs, most, e], in_runs.mp hs⟩

theorem filter_gives_the_part {s l : List Point} (h : s.Sublist l) (once : l.Nodup) :
    l.filter (fun p => decide (p ∈ s)) = s := by
  induction h with
  | slnil => rfl
  | @cons s l a h ih =>
    have := List.nodup_cons.mp once
    have out : a ∉ s := fun w => this.1 (h.subset w)
    rw [List.filter_cons_of_neg (by simpa using out), ih this.2]
  | @cons_cons s l a h ih =>
    have := List.nodup_cons.mp once
    rw [List.filter_cons_of_pos (by simp)]
    congr 1
    rw [← ih this.2]
    apply List.filter_congr
    intro x hx
    have : x ≠ a := fun e => this.1 (e ▸ hx)
    simp only [List.mem_cons, this, false_or, List.mem_filter, hx, true_and, decide_eq_true_eq]

/-- The readings that are used never contradict each other: in order of time, none of them goes back. -/
@[rule "B-BR-EMP-835"]
theorem trusted_readings_never_go_back (l : List Point) (once : l.Nodup) : rises (l.filter (trusted l)) := by
  obtain ⟨s, hs, part, up⟩ := a_longest_exists l
  have inside : l.filter (trusted l) = (l.filter fun p => decide (p ∈ s)).filter (trusted l) := by
    rw [List.filter_filter]
    apply List.filter_congr
    intro p _
    cases t : trusted l p with
    | false => rfl
    | true =>
      have := List.all_eq_true.mp t s hs
      simpa using this
  rw [inside, filter_gives_the_part part once]
  exact up.sublist List.filter_sublist

/-- A sheet whose readings never go back keeps every one of them. -/
@[rule "B-BR-EMP-835"]
theorem readings_that_never_go_back_are_all_trusted (l : List Point) (up : rises l) : ∀ p ∈ l, trusted l p = true := by
  intro p hp
  refine List.all_eq_true.mpr fun s hs => ?_
  simp only [longest, List.mem_filter, decide_eq_true_eq] at hs
  have whole := not_above (runs l) l (in_runs.mpr ⟨List.Sublist.refl l, up⟩)
  have : l.length ≤ s.length := by rw [hs.2]; exact whole
  rw [(in_runs.mp hs.1).1.eq_of_length_le this]
  simpa using hp

/-- When two readings contradict each other and nothing tells which is wrong, none is used. -/
@[rule "B-BR-EMP-835"]
theorem two_readings_that_contradict_are_both_in_doubt (a b : Point) (back : b.value < a.value) :
    trusted [a, b] a = false ∧ trusted [a, b] b = false := by
  have no : ¬ rises [a, b] := by simp [rises]; omega
  have one : ∀ p : Point, rises [p] := fun p => List.pairwise_singleton _ _
  have none_ : rises [] := List.Pairwise.nil
  have differ : a ≠ b := fun e => by rw [e] at back; omega
  have all : runs [a, b] = [[a], [b], []] := by simp [runs, parts, no, one, none_]
  constructor <;> simp [trusted, longest, most, all, differ, differ.symm]

/-! ### The whole sheet -/

/-- The nearest trusted readings that the company has around a line. Stretch 0 says that no meter was in service. -/
structure Bounds where
  stretch : Nat := 1
  below : Option Nat := none
  above : Option Nat := none
  deriving DecidableEq, Repr

def fits (b : Bounds) (value : Nat) : Bool :=
  decide (b.stretch ≠ 0) && b.below.all (fun n => decide (n ≤ value)) && b.above.all (fun n => decide (value ≤ n))

def inDoubt (bounds : Nat → Bounds) (accepted : List Entry) (e : Entry) : Bool := match e.reading with
  | none => false
  | some value =>
    if fits (bounds e.line) value then
      let group := accepted.filterMap fun x => match x.reading with
        | some v => if x.supply.asset = e.supply.asset ∧ (bounds x.line).stretch = (bounds e.line).stretch ∧
            fits (bounds x.line) v
          then some ⟨x.line, x.supply.day, x.supply.clock, v⟩ else none
        | none => none
      !trusted (ordered group) ⟨e.line, e.supply.day, e.supply.clock, value⟩
    else true

/-- A reading that the stored ones contradict is never used, whatever the sheet says around it. -/
@[rule "B-BR-EMP-835"]
theorem a_reading_that_the_company_contradicts_is_in_doubt (bounds : Nat → Bounds) (accepted : List Entry) (e : Entry)
    (value : Nat) (r : e.reading = some value)
    (against : (bounds e.line).stretch = 0 ∨ (∃ n, (bounds e.line).below = some n ∧ value < n) ∨
      ∃ n, (bounds e.line).above = some n ∧ n < value) : inDoubt bounds accepted e = true := by
  have : fits (bounds e.line) value = false := by
    unfold fits
    rcases against with a | ⟨n, a, l⟩ | ⟨n, a, l⟩ <;> simp [a] <;> omega
  simp [inDoubt, r, this]

structure Sheet where
  now : Now := {}
  vehicles : List Vehicle := [{}]
  lines : List Line
  stored : List (Nat × Supply × Code) := []
  bounds : List (Nat × Bounds) := []

def Sheet.near (s : Sheet) (line : Nat) : List (Supply × Code) := (s.stored.filter (·.1 = line)).map (·.2)
def Sheet.around (s : Sheet) (line : Nat) : Bounds := (s.bounds.lookup line).getD {}

def problem (line : Nat) (c : Code) (other : Nat := 0) : Json := Json.mkObj [("line", line), ("code", c.code),
    ("other", other)]

/-- The problems, line by line, and the lines that enter. -/
def judge (s : Sheet) : List Json × List Entry :=
  let entries := s.lines.filterMap fun l => (read s.vehicles s.now l).toOption
  let accepted := accept s.now.window s.near [] entries
  (s.lines.flatMap fun l => match read s.vehicles s.now l with
    | .error codes => codes.map (problem l.line)
    | .ok e =>
      if e ∈ accepted then (if inDoubt s.around accepted e then [problem l.line .doubt] else [])
      else match clash s.now.window s.near (accepted.filter (·.line < l.line)) e with
        | some (c, other) => [problem l.line c other]
        | none => [], accepted)

/-! ### Cases for the code -/

def list (l : List Json) : Json := Json.arr l.toArray
def opt (n : Option Nat) : Json := n.elim Json.null fun d => (d : Json)

def supplyJson (s : Supply) : Json := Json.mkObj [("asset", s.asset), ("product", s.product), ("day", s.day),
    ("clock", opt s.clock),
  ("quantity", s.quantity), ("paid", s.paid)]

def supplies : List Supply :=
  [{}, { asset := 2 }, { product := "ETHANOL" }, { quantity := 101 }, { paid := 501 },
      { quantity := 101, paid := 501 }, { day := 51 },
    { day := 51, quantity := 101 }, { clock := some 600 }, { clock := some 630 }, { clock := some 631, paid := 501 },
        { clock := some 631 },
    { clock := some 630, quantity := 101 }, { clock := some 1430 }, { day := 51, clock := some 10, paid := 7 },
    { day := 51, clock := some 21, paid := 7 }]

def similarCases : Array Json :=
  (supplies.flatMap fun a => supplies.map fun b => vector
    (Json.mkObj [("window", 30), ("a", supplyJson a), ("b", supplyJson b)]) (similar 30 a b)).toArray

def pointLists : List (List (Nat × Option Nat × Nat)) :=
  let days (values : List Nat) : List (Nat × Option Nat × Nat) := (List.range values.length).zipWith (fun i v =>
      (i + 1, none, v)) values
  ([[], [5], [5, 5], [1, 2, 910, 4, 5], [10, 11, 2, 14], [10, 2, 12], [100, 50], [90, 91, 1, 2], [1, 100, 50, 200],
      [3, 2, 1], [5, 1, 5],
    [2, 2, 1, 2, 2], [1, 3, 2, 4, 3, 5], [7, 1, 8, 2, 9, 3], [1, 9, 2, 9, 3, 9, 4], [4, 4, 4, 1, 4, 4]].map days) ++
  ([1, 2, 3].flatMap fun a => [1, 2, 3].flatMap fun b => [1, 2, 3].flatMap fun c => [1, 2, 3].map fun d =>
      days [a, b, c, d]) ++
  [ -- the order of the lines is not the order of the days
    [(3, none, 9), (1, none, 5), (2, none, 5)], [(2, none, 5), (1, none, 9)],
    -- one day with times, with one missing, and with the same minute twice
    [(1, some 540, 9), (1, some 600, 7)], [(1, none, 9), (1, some 600, 7)], [(1, some 600, 9), (1, some 600, 7)],
    [(1, some 600, 7), (1, some 540, 9), (2, some 1, 8)], [(1, some 600, 7), (1, none, 9), (2, none, 8)],
    [(1, some 1439, 7), (2, some 0, 6), (2, some 1, 8)], [(2, some 5, 4), (1, none, 3), (2, some 4, 5),
        (1, some 9, 2)] ]

def trustedCases : Array Json :=
  (pointLists.map fun l =>
    let points := (List.range l.length).zipWith (fun i (p : Nat × Option Nat × Nat) =>
        (⟨i, p.1, p.2.1, p.2.2⟩ : Point)) l
    vector (Json.mkObj [("points", list (l.map fun p => list [(p.1 : Json), opt p.2.1, (p.2.2 : Json)]))])
      (list (points.map fun p => (trusted (ordered points) p : Json)))).toArray

def vehicleJson (v : Vehicle) : Json := Json.mkObj [("id", v.id), ("key", v.key), ("draft", v.draft),
    ("implement", v.implement),
  ("acquired", opt v.acquired), ("disposed", opt v.disposed), ("limits", list (v.limits.map fun l =>
      list [Json.str l.1, (l.2 : Json)]))]

def lineJson (l : Line) : Json := Json.mkObj [("line", l.line), ("vehicle", l.vehicle), ("day", l.day),
    ("clock", opt l.clock),
  ("product", l.product), ("quantity", l.quantity), ("paid", l.paid), ("personal", l.personal), ("closed", l.closed),
  ("reading", match l.reading with
    | none => Json.str ""
    | some none => Json.str "x1"
    | some (some n) => Json.str (toString n))]

def sheetJson (s : Sheet) : Json := Json.mkObj [("day", s.now.day), ("clock", s.now.clock), ("window", s.now.window),
  ("vehicles", list (s.vehicles.map vehicleJson)), ("lines", list (s.lines.map lineJson)),
  ("stored", list (s.stored.map fun (n, x, c) => list [(n : Json), supplyJson x, Json.str c.code])),
  ("bounds", list (s.bounds.map fun (n, b) => Json.mkObj [("line", n), ("stretch", b.stretch), ("below", opt b.below),
      ("above", opt b.above)]))]

/-- One vehicle that is sold and bought again under the same number, a draft, an implement and one with a tank. -/
def fleet : List Vehicle :=
  [{ id := 1, limits := [("DIESEL_S10", 100), ("ARLA_32", 20)] }, { id := 2, key := 2, disposed := some 40 },
      { id := 3, key := 2, acquired := some 40 },
    { id := 4, key := 3, draft := true }, { id := 5, key := 4, implement := true },
        { id := 6, key := 5, acquired := some 30, disposed := some 60 },
    { id := 7, key := 6 }, { id := 8, key := 6 }, { id := 9, key := 7, draft := true },
        { id := 10, key := 7, implement := true }]

def singles : List Line :=
  let l : Line := { line := 1 }
  ([0, 1, 2, 3, 4, 5, 6, 7, 8].flatMap fun v => [29, 30, 39, 40, 41, 60, 61].map fun day =>
      { l with vehicle := v, day }) ++
  ([0, 1, 2, 99, 100, 101].flatMap fun day => [none, some 0, some 600, some 601].map fun clock =>
      { l with day, clock }) ++
  ((inLitres ++ ["CNG", "ELECTRICITY", "WATER"]).flatMap fun product => [1, 6].map fun v =>
      { l with product, vehicle := v, quantity := 20 }) ++
  ([0, 1, 100, 101, 1000000000, 1000000001].flatMap fun quantity => [1, 5].map fun v =>
      { l with quantity, vehicle := v }) ++
  ([0, 1, 1000000000000, 1000000000001].map fun paid => { l with paid }) ++
  [{ l with personal := true }, { l with closed := true }, { l with reading := some none },
      { l with reading := some (some 7) },
    { l with vehicle := 0, reading := some none }, { l with product := "ARLA_32", quantity := 21 },
    { l with vehicle := 3, day := 0, closed := true, product := "WATER", quantity := 0, paid := 0, personal := true,
             reading := some none },
    { l with day := 101, product := "CNG", quantity := 1000000001, personal := true, reading := some none }]

def sheets : List Sheet :=
  let at_ (line day value : Nat) : Line :=
    { line, day, paid := 500 + line, quantity := 100 + line, reading := some (some value) }
  (singles.map fun l => { vehicles := fleet, lines := [l] }) ++
  [ -- a line is compared with the lines before it that entered, not with a refused one
    { lines := [{ line := 1 }, { line := 2 }, { line := 5 }] },
    { lines := [{ line := 1, paid := 0 }, { line := 2 }] },
    { lines := [{ line := 1, clock := some 600 }, { line := 2, clock := some 631, paid := 501 },
        { line := 3, clock := some 630, paid := 502 }] },
    { lines := [{ line := 1, clock := some 600, paid := 1 }, { line := 2, clock := some 620, paid := 2 },
        { line := 3, clock := some 640, paid := 3 }] },
    { lines := [{ line := 1 }, { line := 2, day := 51 }, { line := 3, product := "ETHANOL" }] },
    { lines := [{ line := 1 }, { line := 2, day := 51 }, { line := 3, day := 51, quantity := 7 },
        { line := 4, day := 51, paid := 7 }] },
    -- what is stored comes first, and names where it is
    { lines := [{ line := 1 }, { line := 2 }], stored := [(1, {}, .recorded)] },
    { lines := [{ line := 1 }, { line := 2 }], stored := [(2, {}, .imported)] },
    { lines := [{ line := 1 }], stored := [(1, { paid := 1, quantity := 1 }, .recorded), (1, {}, .dispensed)] },
    { lines := [{ line := 1 }], stored := [(1, { day := 51 }, .recorded)] },
    -- readings inside the sheet
    { lines := [at_ 1 10 100, at_ 2 11 200, at_ 3 12 150, at_ 4 13 400] },
    { lines := [at_ 1 10 100, at_ 2 11 910, at_ 3 12 150, at_ 4 13 400] },
    { lines := [at_ 1 10 300, at_ 2 11 200], bounds := [(2, { stretch := 2 })] },
    { lines := [at_ 1 10 300, at_ 2 11 200, { at_ 3 12 1 with vehicle := 2 }],
        vehicles := [{}, { id := 2, key := 2 }] },
    -- a repeated line tells nothing about the readings of the others
    { lines := [at_ 1 10 300, { at_ 2 10 1 with paid := 501 }, at_ 3 11 301] } ] ++
  ([99, 100, 101, 200, 201].map fun value =>
    { lines := [at_ 1 10 value], bounds := [(1, { below := some 100000, above := some 200000 })] }) ++
  [ { lines := [at_ 1 10 5, at_ 2 11 6], bounds := [(1, { stretch := 0 })] },
    { lines := [at_ 1 10 900, at_ 2 11 6, at_ 3 12 7], bounds := [(1, { above := some 800000 })] } ]

/-- Readings are typed in kilometres and compared in metres. -/
def Sheet.metres (s : Sheet) : Sheet :=
  { s with lines := s.lines.map fun l => { l with reading := l.reading.map (·.map (· * 1000)) } }

def sheetCases : Array Json :=
  (sheets.map fun s =>
    let (problems, accepted) := judge s.metres
    vector (sheetJson s) (Json.mkObj [("problems", list problems),
      ("entries", list (accepted.map fun e => Json.mkObj [("line", e.line), ("asset", e.supply.asset),
        ("doubt", inDoubt s.metres.around accepted e)]))])).toArray

def vectors : List Vectors :=
  [ ⟨"emp8/history-similar", ["B-BR-EMP-834"], similarCases⟩,
    ⟨"emp8/history-readings", ["B-BR-EMP-835"], trustedCases⟩,
    ⟨"emp8/history-sheet", ["B-BR-EMP-832", "B-BR-EMP-833", "B-BR-EMP-834", "B-BR-EMP-835"], sheetCases⟩ ]

end Abastevo.Emp8History
