import Abastevo.Rules.MoneyFleetUse

/-! What an asset is and how it lives: identifiers, activation, lifecycle, tenure, implements and the documents of a
supplier (`docs/enterprise/modules/fleet.md` §4, §6.1). A text is the list of its character codes. -/

namespace Abastevo.MoneyFleetLife

open Lean
open Abastevo.MoneyFleetUse (Life Period)

/-! ### Identifiers (BR-FLEET-003) -/

def isDigit (c : Nat) : Bool := decide (48 ≤ c) && decide (c ≤ 57)
def isUpper (c : Nat) : Bool := decide (65 ≤ c) && decide (c ≤ 90)
def isLower (c : Nat) : Bool := decide (97 ≤ c) && decide (c ≤ 122)
def upper (c : Nat) : Nat := if isLower c then c - 32 else c
/-- A space or a hyphen. -/
def isGap (c : Nat) : Bool := c == 32 || c == 45

/-- `fleet.NormalizePlate` and `fleet.NormalizeFleetNumber`: the text that is compared. -/
def key (plate : Bool) (raw : List Nat) : Option (List Nat) :=
  let out := (raw.filter fun c => !isGap c).map upper
  if (!plate && decide (20 < raw.length)) || raw.any (fun c => decide (c < 32) || decide (126 < c)) || out.isEmpty ||
      (plate && (out.length != 7 || !out.all fun c => isUpper c || isDigit c)) then none
  else some out

/-- The other case of a letter. -/
def flip (c : Nat) : Nat := if isLower c then c - 32 else if isUpper c then c + 32 else c

theorem flip_facts (c : Nat) : upper (flip c) = upper c ∧ isGap (flip c) = isGap c ∧
    (decide (flip c < 32) || decide (126 < flip c)) = (decide (c < 32) || decide (126 < c)) := by
  simp only [flip, upper, isLower, isUpper, isGap, Bool.and_eq_true, decide_eq_true_eq]
  refine ⟨?_, ?_, ?_⟩
  · repeat' split
    all_goals omega
  · rw [Bool.eq_iff_iff]; simp only [Bool.or_eq_true, beq_iff_eq]; repeat' split
    all_goals omega
  · rw [Bool.eq_iff_iff]; simp only [Bool.or_eq_true, decide_eq_true_eq]; repeat' split
    all_goals omega

/-- `abc1d23` and `ABC1D23` are one plate. -/
@[rule "BR-FLEET-003"]
theorem the_case_of_the_letters_does_not_matter (plate : Bool) (raw : List Nat) :
    key plate (raw.map flip) = key plate raw := by
  have kept : ((raw.map flip).filter fun c => !isGap c).map upper = (raw.filter fun c => !isGap c).map upper := by
    induction raw with
    | nil => rfl
    | cons c rest ih =>
      simp only [List.map_cons, List.filter_cons, (flip_facts c).2.1]
      split
      · simp only [List.map_cons, (flip_facts c).1, ih]
      · exact ih
  have seen : ((raw.map flip).any fun c => decide (c < 32) || decide (126 < c)) =
      raw.any fun c => decide (c < 32) || decide (126 < c) := by
    clear kept
    induction raw with
    | nil => rfl
    | cons c rest ih => simp only [List.map_cons, List.any_cons, (flip_facts c).2.2, ih]
  simp only [key, kept, seen, List.length_map]

/-- `ABC-1D23` and `ABC 1D23` are the same plate as `ABC1D23`. A fleet number counts its characters first. -/
@[rule "BR-FLEET-003"]
theorem a_space_or_a_hyphen_does_not_matter (plate : Bool) (before after : List Nat) (gap : Nat)
    (is : isGap gap = true) (fits : plate = true ∨ (before ++ gap :: after).length ≤ 20) :
    key plate (before ++ gap :: after) = key plate (before ++ after) := by
  have low : (decide (gap < 32) || decide (126 < gap)) = false := by
    simp only [isGap, Bool.or_eq_true, beq_iff_eq] at is
    simp only [Bool.or_eq_false_iff, decide_eq_false_iff_not]; omega
  simp only [key, List.filter_append, List.filter_cons, is, List.any_append, List.any_cons, low, Bool.not_true,
    Bool.false_or, Bool.false_eq_true, ite_false]
  cases fits with
  | inl p => simp [p]
  | inr short =>
    have a : decide (20 < (before ++ gap :: after).length) = false := by simp only [decide_eq_false_iff_not]; omega
    have b : decide (20 < (before ++ after).length) = false := by
      simp only [List.length_append, List.length_cons, decide_eq_false_iff_not] at short ⊢; omega
    rw [a, b]

/-- What is stored is compared as itself: it needs no second treatment. -/
@[rule "BR-FLEET-003"]
theorem a_key_is_its_own_key (plate : Bool) (raw out : List Nat) (h : key plate raw = some out) :
    key plate out = some out := by
  simp only [key] at h
  split at h
  · simp at h
  · rename_i ok
    simp only [Option.some.injEq] at h
    simp only [Bool.or_eq_true, not_or, Bool.not_eq_true] at ok
    obtain ⟨⟨⟨long, seen⟩, some_⟩, shape⟩ := ok
    have each : ∀ c ∈ out, isGap c = false ∧ upper c = c ∧ (decide (c < 32) || decide (126 < c)) = false := by
      intro c m
      rw [← h] at m
      simp only [List.mem_map, List.mem_filter, Bool.not_eq_true'] at m
      obtain ⟨d, ⟨inside, gap⟩, same⟩ := m
      have bound := List.any_eq_false.mp seen d inside
      simp only [Bool.or_eq_true, decide_eq_true_eq, not_or] at bound
      subst same
      simp only [upper, isLower, isGap, Bool.and_eq_true, decide_eq_true_eq, Bool.or_eq_false_iff, beq_eq_false_iff_ne,
        ne_eq, decide_eq_false_iff_not] at gap ⊢
      split <;> refine ⟨⟨?_, ?_⟩, ?_, ?_, ?_⟩ <;> (try split) <;> omega
    have filtered : (out.filter fun c => !isGap c) = out := List.filter_eq_self.mpr fun c m => by simp [(each c m).1]
    have mapped : out.map upper = out := by
      conv => rhs; rw [← List.map_id out]
      exact List.map_congr_left fun c m => (each c m).2.1
    have short : (!plate && decide (20 < out.length)) = false := by
      have le : out.length ≤ raw.length := by rw [← h, List.length_map]; exact List.length_filter_le ..
      cases plate
      · simp only [Bool.not_false, Bool.true_and, decide_eq_false_iff_not] at long ⊢; omega
      · rfl
    have clean : (out.any fun c => decide (c < 32) || decide (126 < c)) = false :=
      List.any_eq_false.mpr fun c m => by simp [(each c m).2.2]
    rw [h] at some_ shape
    simp only [key, filtered, mapped, short, clean, some_, shape, Bool.or_false, Bool.false_eq_true, ite_false]

/-- Two texts with one key have the same letters and digits in the same order. -/
@[rule "BR-FLEET-003"]
theorem different_identifiers_keep_different_keys (plate : Bool) (a b out : List Nat) (ha : key plate a = some out)
    (hb : key plate b = some out) :
    (a.filter fun c => !isGap c).map upper = (b.filter fun c => !isGap c).map upper := by
  simp only [key] at ha hb
  split at ha <;> split at hb <;> simp_all

/-! ### Draft and activation (BR-FLEET-004) -/

/-- The parts of a register that name the asset. -/
structure Draft where
  name : List Nat
  fleetNumber : List Nat
  plate : List Nat
  serial : List Nat

/-- Only spaces. The cases use no other blank. -/
def blank (raw : List Nat) : Bool := raw.all (· == 32)
def plain (raw : List Nat) (limit : Nat) : Bool :=
  decide (raw.length ≤ limit) && raw.all fun c => decide (32 ≤ c) && decide (c ≠ 127)
/-- An identifier that is empty is absent and has the empty key. -/
def optionalKey (plate : Bool) (raw : List Nat) : Option (List Nat) := if raw.isEmpty then some [] else key plate raw

/-- `fleet.NewDraft`: the keys of the fleet number and of the plate. -/
def Draft.keys (d : Draft) : Option (List Nat × List Nat) :=
  if !plain d.name 80 || blank d.name || !plain d.serial 40 then none
  else match optionalKey false d.fleetNumber, optionalKey true d.plate with
    | some f, some p => if f.isEmpty && p.isEmpty && blank d.serial then none else some (f, p)
    | _, _ => none

inductive Kind | vehicle | machine | implement
  deriving DecidableEq

def Kind.code : Kind → String | vehicle => "VEHICLE" | machine => "MACHINE" | implement => "IMPLEMENT"

/-- A unit or a meter that the store found: of this asset's organization, or not. -/
structure Meter where
  own : Bool
  inService : Bool

inductive Check | ready | missing (unit tank meter : Bool) | foreign
  deriving DecidableEq

/-- `Asset.CheckActivation`. `unit` is whether the unit is of the organization, if there is one. -/
def activation (kind : Kind) (unit : Option Bool) (tanks : Nat) (meters : List Meter) : Check :=
  if unit = some false || meters.any (fun m => !m.own) then .foreign
  else
    let powered := kind ≠ .implement
    let noTank := powered && tanks == 0
    let noMeter := powered && !meters.any (·.inService)
    if unit.isNone || noTank || noMeter then .missing unit.isNone noTank noMeter else .ready

/-- An asset enters service with a name, an identifier and a unit; a vehicle or a machine also with a tank and a meter
in service. Nothing of another organization completes it. -/
@[rule "BR-FLEET-004"]
theorem an_asset_in_service_is_complete (d : Draft) (keys : List Nat × List Nat) (kind : Kind) (unit : Option Bool)
    (tanks : Nat) (meters : List Meter) (named : d.keys = some keys) (h : activation kind unit tanks meters = .ready) :
    blank d.name = false ∧ (keys.1 ≠ [] ∨ keys.2 ≠ [] ∨ blank d.serial = false) ∧ unit = some true ∧
      (∀ m ∈ meters, m.own = true) ∧
      (kind ≠ .implement → 0 < tanks ∧ ∃ m ∈ meters, m.inService = true) := by
  have name : blank d.name = false ∧ (keys.1 ≠ [] ∨ keys.2 ≠ [] ∨ blank d.serial = false) := by
    simp only [Draft.keys] at named
    split at named
    · simp at named
    · rename_i ok
      simp only [Bool.or_eq_true, not_or, Bool.not_eq_true] at ok
      refine ⟨ok.1.2, ?_⟩
      split at named
      · rename_i f p _ _
        split at named
        · simp at named
        · rename_i some_
          simp only [Option.some.injEq] at named; subst named
          simp only [Bool.and_eq_true, List.isEmpty_iff, not_and, Bool.not_eq_true] at some_
          by_cases a : f = []
          · by_cases b : p = []
            · exact .inr (.inr (some_ ⟨a, b⟩))
            · exact .inr (.inl b)
          · exact .inl a
      · simp at named
  refine ⟨name.1, name.2, ?_⟩
  simp only [activation] at h
  split at h
  · simp at h
  · rename_i own
    split at h
    · simp at h
    · rename_i whole
      simp only [Bool.or_eq_true, decide_eq_true_eq, List.any_eq_true, Bool.not_eq_true', not_or, not_exists, not_and,
        Bool.not_eq_false, Bool.and_eq_true, beq_iff_eq, Bool.not_eq_true, ne_eq, Option.isNone_eq_false_iff]
        at own whole
      refine ⟨?_, own.2, fun powered => ⟨?_, ?_⟩⟩
      · cases u : unit with
        | none => simp [u] at whole
        | some v => cases v <;> simp_all
      · have := whole.1.2 powered; omega
      · have := whole.2 powered; simpa using this

/-- Whatever is missing is named, and nothing else is: an implement never needs a tank or a meter. -/
@[rule "BR-FLEET-004"]
theorem what_is_missing_is_named (kind : Kind) (unit : Option Bool) (tanks : Nat) (meters : List Meter)
    (noUnit noTank noMeter : Bool) (h : activation kind unit tanks meters = .missing noUnit noTank noMeter) :
    (noUnit = true ↔ unit = none) ∧ (noTank = true ↔ kind ≠ .implement ∧ tanks = 0) ∧
      (noMeter = true ↔ kind ≠ .implement ∧ ∀ m ∈ meters, m.inService = false) := by
  simp only [activation] at h
  split at h
  · simp at h
  · split at h
    · simp only [Check.missing.injEq] at h
      obtain ⟨rfl, rfl, rfl⟩ := h
      refine ⟨by cases unit <;> simp, by simp, by simp⟩
    · simp at h

/-! ### Tanks (BR-FLEET-005) -/

inductive Unit_ | litre | cubicMetre | kilowattHour
  deriving DecidableEq

def Unit_.code : Unit_ → String | litre => "L" | cubicMetre => "M3" | kilowattHour => "KWH"

/-- The catalog of the cases, in the order of its codes. -/
def catalog : List (String × Unit_) :=
  [("CNG", .cubicMetre), ("DIESEL_S10", .litre), ("ELECTRICITY", .kilowattHour), ("ETHANOL", .litre),
    ("GASOLINE", .litre)]

def unitOf (code : String) : Option Unit_ := (catalog.find? (·.1 == code)).map (·.2)

structure Tank where
  capacity : Nat
  unit : Unit_
  products : List String

/-- `fleet.NewTank`. The capacity is in thousandths, at most one million of a unit. -/
def tank (capacity : Nat) (codes : List String) : Option Tank :=
  match codes.head?.bind unitOf with
  | none => none
  | some u =>
    if 1 ≤ capacity ∧ capacity ≤ 1000000000 ∧ codes.all (fun c => unitOf c == some u) = true then
      some ⟨capacity, u, (catalog.map (·.1)).filter fun c => codes.contains c⟩
    else none

/-- A tank holds something, accepts exactly the products that were named, and all are measured in its unit. -/
@[rule "BR-FLEET-005"]
theorem the_products_of_a_tank_share_its_unit (capacity : Nat) (codes : List String) (t : Tank)
    (h : tank capacity codes = some t) :
    0 < t.capacity ∧ t.products ≠ [] ∧ (∀ p, p ∈ t.products ↔ p ∈ codes) ∧
      ∀ p ∈ t.products, unitOf p = some t.unit := by
  simp only [tank] at h
  split at h
  · simp at h
  · rename_i u first
    split at h
    · rename_i ok
      simp only [Option.some.injEq] at h; subst h
      simp only [List.all_eq_true, beq_iff_eq] at ok
      have known : ∀ p, unitOf p = some u → p ∈ catalog.map (·.1) := by
        intro p has
        simp only [unitOf, Option.map_eq_some_iff] at has
        obtain ⟨entry, found, _⟩ := has
        have name := List.find?_some found
        simp only [beq_iff_eq] at name
        exact List.mem_map.mpr ⟨entry, List.mem_of_find?_eq_some found, name⟩
      have same : ∀ p, p ∈ (catalog.map (·.1)).filter (fun c => codes.contains c) ↔ p ∈ codes := by
        intro p
        simp only [List.mem_filter, List.contains_iff_mem]
        exact ⟨And.right, fun m => ⟨known p (ok.2.2 p m), m⟩⟩
      refine ⟨by simp only; omega, ?_, same, fun p m => ok.2.2 p ((same p).mp m)⟩
      cases codes with
      | nil => simp at first
      | cons c rest => exact List.ne_nil_of_mem ((same c).mpr (by simp))
    · simp at h

/-! ### Lifecycle (BR-FLEET-008, 009, 010) -/

inductive Command | acquire | deactivate | reactivate | dispose | revert | archive
  deriving DecidableEq

def Command.code : Command → String
  | acquire => "RECORD_ACQUISITION" | deactivate => "DEACTIVATE" | reactivate => "REACTIVATE"
  | dispose => "DISPOSE" | revert => "REVERT_DISPOSAL" | archive => "ARCHIVE"

/-- `fleet.Transition`, the table of §6.1. -/
def after : Life → Command → Option Life
  | .draft, .acquire => some .draft
  | .active, .acquire => some .active
  | .inactive, .acquire => some .inactive
  | .active, .deactivate => some .inactive
  | .inactive, .reactivate => some .active
  | .active, .dispose => some .disposed
  | .inactive, .dispose => some .disposed
  | .disposed, .revert => some .inactive
  | .disposed, .archive => some .archived
  | _, _ => none

/-- `fleet.RequiresReason`. -/
def Command.needsReason : Command → Bool | deactivate | dispose | revert => true | _ => false
/-- `fleet.ChecksOpenWork`. -/
def Command.checksWork : Command → Bool | deactivate | dispose | archive => true | _ => false

/-- One command, as `TransitionAssetTx` applies it: what is refused changes nothing. -/
def step (openWork : Bool) (s : Life) (c : Command) : Life :=
  match after s c with
  | some to_ => if c.checksWork && openWork then s else to_
  | none => s

def run (openWork : Bool) (s : Life) (list : List Command) : Life := list.foldl (step openWork) s

@[rule "BR-FLEET-008"]
theorem an_archived_asset_never_moves (openWork : Bool) (list : List Command) :
    run openWork .archived list = .archived := by
  induction list with
  | nil => rfl
  | cons c rest ih => cases c <;> exact ih

/-- A draft enters service only through the activation, which checks that it is complete. -/
@[rule "BR-FLEET-008"]
theorem no_lifecycle_command_puts_a_draft_in_service (openWork : Bool) (list : List Command) :
    run openWork .draft list = .draft := by
  induction list with
  | nil => rfl
  | cons c rest ih => cases c <;> exact ih

theorem without_a_revert_it_stays_gone (openWork : Bool) (list : List Command) (s : Life)
    (gone : s = .disposed ∨ s = .archived) (never : .revert ∉ list) :
    run openWork s list = .disposed ∨ run openWork s list = .archived := by
  induction list generalizing s with
  | nil => exact gone
  | cons c rest ih =>
    simp only [List.mem_cons, not_or] at never
    refine ih (step openWork s c) ?_ never.2
    rcases gone with rfl | rfl <;> cases c <;> cases openWork <;> simp_all [step, after, Command.checksWork]

theorem without_a_reactivation_it_is_never_active (openWork : Bool) (list : List Command) (s : Life)
    (out : s ≠ .active) (never : .reactivate ∉ list) : run openWork s list ≠ .active := by
  induction list generalizing s with
  | nil => exact out
  | cons c rest ih =>
    simp only [List.mem_cons, not_or] at never
    refine ih (step openWork s c) ?_ never.2
    cases s <;> cases c <;> cases openWork <;> simp_all [step, after, Command.checksWork]

/-- What was sold is used again only after the sale was reverted and the asset reactivated. -/
@[rule "BR-FLEET-008" "BR-FLEET-009"]
theorem a_disposed_asset_returns_only_by_reverting_the_disposal (openWork : Bool) (list : List Command)
    (h : run openWork .disposed list = .active) : .revert ∈ list ∧ .reactivate ∈ list := by
  constructor
  · apply Decidable.byContradiction; intro never
    cases without_a_revert_it_stays_gone openWork list .disposed (.inl rfl) never <;> simp_all
  · apply Decidable.byContradiction; intro never
    exact without_a_reactivation_it_is_never_active openWork list .disposed (by simp) never h

/-- With a trip or a work order open, no list of commands takes an asset out of service. -/
@[rule "BR-FLEET-010"]
theorem open_work_keeps_an_asset_in_service (list : List Command) : run true .active list = .active := by
  induction list with
  | nil => rfl
  | cons c rest ih => cases c <;> exact ih

/-- And none of them disposes or archives an asset that is already out of service. -/
@[rule "BR-FLEET-010"]
theorem open_work_never_disposes_or_archives (s : Life) (c : Command) (h : step true s c = .disposed ∨
    step true s c = .archived) : step true s c = s := by
  cases s <;> cases c <;> simp_all [step, after, Command.checksWork]

/-! ### Who is asked for open work (BR-FLEET-010, B-BR-EMP-205) -/

inductive Work | trip | order
  deriving DecidableEq

def Work.code : Work → String | trip => "TRIP" | order => "WORK_ORDER"

/-- What the owners of work say together: nothing open, some kinds open, or that one of them could not answer. -/
inductive Answer | free | busy (kinds : List Work) | unknown
  deriving DecidableEq

/-- `OpenWorkSources` with `AssetStore.openWork`. An owner answers its kinds, or `none` when it cannot. -/
def ask (sources : List (Option (List Work))) : Answer :=
  if sources = [] ∨ none ∈ sources then .unknown
  else
    let kinds := (sources.filterMap id).flatten
    if kinds = [] then .free else if kinds.Nodup then .busy kinds else .unknown

/-- `TransitionAssetTx` with the answer: whatever is not "nothing open" refuses the command. -/
def decide_ (sources : List (Option (List Work))) (s : Life) (c : Command) : Life :=
  step (ask sources != .free) s c

/-- An asset stops, is disposed of or is archived only when every owner of work was asked, could answer and has nothing
open: neither the trips nor the work orders are forgotten, and a failure counts as open work. -/
@[rule "BR-FLEET-010" "B-BR-EMP-205"]
theorem an_asset_leaves_only_when_every_owner_of_work_says_nothing (sources : List (Option (List Work))) (s : Life)
    (c : Command) (checked : c.checksWork = true) (moved : decide_ sources s c ≠ s) :
    sources ≠ [] ∧ ∀ answer ∈ sources, answer = some [] := by
  have free : ask sources = .free := by
    apply Decidable.byContradiction
    intro other
    apply moved
    simp only [decide_, step, checked, Bool.true_and]
    split
    · simp [other]
    · rfl
  unfold ask at free
  split at free
  · cases free
  · rename_i known
    simp only [not_or] at known
    simp only at free
    split at free
    · rename_i none_
      refine ⟨known.1, fun answer m => ?_⟩
      cases answer with
      | none => exact absurd m known.2
      | some kinds =>
        have := List.flatten_eq_nil_iff.mp none_ kinds (List.mem_filterMap.mpr ⟨some kinds, m, rfl⟩)
        rw [this]
    · split at free <;> cases free

/-- The refusal names every kind of open work and no other. -/
@[rule "BR-FLEET-010" "B-BR-EMP-205"]
theorem the_refusal_names_every_kind_of_open_work (sources : List (Option (List Work))) (kinds : List Work)
    (h : ask sources = .busy kinds) :
    kinds ≠ [] ∧ kinds.Nodup ∧ ∀ w, w ∈ kinds ↔ ∃ own, some own ∈ sources ∧ w ∈ own := by
  unfold ask at h
  split at h
  · cases h
  · simp only at h
    split at h
    · cases h
    · split at h
      · rename_i some_ once
        simp only [Answer.busy.injEq] at h
        subst h
        refine ⟨some_, once, fun w => ?_⟩
        simp only [List.mem_flatten, List.mem_filterMap, id]
        constructor
        · rintro ⟨own, ⟨_, m, rfl⟩, inside⟩; exact ⟨own, m, inside⟩
        · rintro ⟨own, m, inside⟩; exact ⟨own, ⟨_, m, rfl⟩, inside⟩
      · cases h

/-- A text that a command carries. -/
inductive Text | absent | blank | given
  deriving DecidableEq
inductive Disposal | absent | known | unknown
  deriving DecidableEq

/-- `fleet/application.NewAssetLifecycle`: what each command says. -/
def accepts (c : Command) (reason : Text) (disposal : Disposal) (instant : Bool) : Bool :=
  (c.needsReason == decide (reason ≠ .absent)) && decide (reason ≠ .blank) &&
    (instant == decide (c = .dispose ∨ c = .acquire)) &&
    decide (disposal = if c = .dispose then .known else .absent)

/-- A sale, a write-off or a return says which of them it is, when and why. -/
@[rule "BR-FLEET-009"]
theorem a_disposal_says_which_when_and_why (openWork : Bool) (s : Life) (c : Command) (reason : Text)
    (disposal : Disposal) (instant : Bool) (ok : accepts c reason disposal instant = true) (still : s ≠ .disposed)
    (h : step openWork s c = .disposed) : reason = .given ∧ disposal = .known ∧ instant = true ∧ openWork = false := by
  cases s <;> cases c <;> cases openWork <;> cases reason <;> cases disposal <;> cases instant <;>
    simp_all [step, after, accepts, Command.checksWork, Command.needsReason]

/-- An asset never leaves the service, and never comes back from a disposal, without a reason. -/
@[rule "BR-FLEET-008"]
theorem no_state_out_of_service_is_reached_without_a_reason (openWork : Bool) (s : Life) (c : Command)
    (reason : Text) (disposal : Disposal) (instant : Bool) (ok : accepts c reason disposal instant = true)
    (moved : step openWork s c ≠ s) (h : step openWork s c = .inactive ∨ step openWork s c = .disposed) :
    reason = .given := by
  cases s <;> cases c <;> cases openWork <;> cases reason <;>
    simp_all [step, after, accepts, Command.checksWork, Command.needsReason]

/-! ### Tenure (BR-FLEET-012, 013) -/

inductive Holding | owned | leased | rented | thirdParty | loaned
  deriving DecidableEq

def Holding.code : Holding → String
  | owned => "OWNED" | leased => "LEASED" | rented => "RENTED" | thirdParty => "THIRD_PARTY" | loaned => "LOANED"

structure Tenure where
  kind : Holding
  /-- 0 when it names nobody. -/
  supplier : Nat
  contract : Bool
  expectedEnd : Bool

/-- `fleet.NewTenure`. -/
def Tenure.valid (t : Tenure) : Bool :=
  (decide (t.kind = .owned) == decide (t.supplier = 0)) && !(decide (t.kind = .owned) && (t.contract || t.expectedEnd))

structure Stint where
  number : Nat
  tenure : Tenure
  period : Period

/-- The rows of `validTenurePage`, newest first. `next` is the start of the newer row, `last` its number. -/
def rows (whole : Bool) (last : Nat) (next : Option Int) : List Stint → Bool
  | [] => true
  | v :: rest =>
    v.tenure.valid && decide (1 ≤ v.number) && (last == 0 || v.number + 1 == last) &&
      v.period.stop.all (fun e => decide (v.period.start < e)) &&
      (match next with | some n => decide (v.period.stop = some n) | none => !whole || v.period.stop.isNone) &&
      rows whole v.number (some v.period.start) rest

/-- `validTenurePage`: `before` is 0 on the first page, `next` is 0 on the last one. -/
def tenurePage (limit before next : Nat) (list : List Stint) : Bool :=
  decide (list.length ≤ limit) && (next == 0 || list.length == limit) && rows (before == 0) before none list &&
    (next == 0 || next == ((list.getLast?.map (·.number)).getD before))

/-- Periods without a gap: each ends where the newer one starts. -/
def tiles (next : Option Int) : List Period → Prop
  | [] => True
  | p :: rest => p.stop = next ∧ (∀ e, p.stop = some e → p.start < e) ∧ tiles (some p.start) rest

theorem rows_tile (last : Nat) (next : Option Int) (list : List Stint) (h : rows true last next list = true) :
    tiles next (list.map (·.period)) := by
  induction list generalizing last next with
  | nil => trivial
  | cons v rest ih =>
    simp only [rows, Bool.and_eq_true] at h
    obtain ⟨⟨⟨_, order⟩, joined⟩, tail⟩ := h
    refine ⟨?_, fun e he => by simpa [he] using order, ih _ _ tail⟩
    cases next with
    | some n => simpa using joined
    | none => simpa using joined

theorem tiles_starts (next : Option Int) (list : List Period) (h : tiles next list) :
    ∀ p ∈ list, ∀ n, next = some n → p.start < n ∧ ∃ e, p.stop = some e ∧ e ≤ n := by
  induction list generalizing next with
  | nil => simp
  | cons q rest ih =>
    obtain ⟨stop, order, tail⟩ := h
    intro p m n is
    subst is
    have low := order n stop
    cases List.mem_cons.mp m with
    | inl same => subst same; exact ⟨low, n, stop, Int.le_refl _⟩
    | inr inside =>
      obtain ⟨a, e, he, le⟩ := ih _ tail p inside _ rfl
      exact ⟨by omega, e, he, by omega⟩

/-- An asset is never held in two ways at once. -/
@[rule "BR-FLEET-012"]
theorem two_tenures_never_hold_at_once (limit next : Nat) (list : List Stint)
    (h : tenurePage limit 0 next list = true) :
    list.Pairwise fun a b => ∀ at_, ¬(a.period.holds at_ = true ∧ b.period.holds at_ = true) := by
  simp only [tenurePage, Bool.and_eq_true, beq_self_eq_true] at h
  have all := rows_tile _ _ _ h.1.2
  refine (List.pairwise_map (f := Stint.period)
    (R := fun a b : Period => ∀ at_, ¬(a.holds at_ = true ∧ b.holds at_ = true))).mp ?_
  generalize list.map (·.period) = periods at all
  clear h
  generalize (none : Option Int) = from_ at all
  induction periods generalizing from_ with
  | nil => exact .nil
  | cons p rest ih =>
    obtain ⟨_, _, tail⟩ := all
    refine List.pairwise_cons.mpr ⟨fun q m at_ both => ?_, ih _ tail⟩
    obtain ⟨_, e, he, le⟩ := tiles_starts _ rest tail q m _ rfl
    simp only [Period.holds, he, Bool.and_eq_true, decide_eq_true_eq, Option.all_some] at both
    omega

theorem tiles_cover (next : Option Int) (list : List Period) (h : tiles next list) (at_ : Int)
    (before : ∀ n, next = some n → at_ < n) (since : ∃ p, list.getLast? = some p ∧ p.start ≤ at_) :
    ∃ p ∈ list, p.holds at_ = true := by
  induction list generalizing next with
  | nil => simp at since
  | cons p rest ih =>
    obtain ⟨stop, _, tail⟩ := h
    by_cases inside : p.start ≤ at_
    · refine ⟨p, by simp, ?_⟩
      simp only [Period.holds, inside, decide_true, Bool.true_and, stop, Option.all_eq_true, decide_eq_true_eq]
      exact before
    · cases rest with
      | nil =>
        obtain ⟨q, hq, le⟩ := since
        simp only [List.getLast?_singleton, Option.some.injEq] at hq; subst hq; omega
      | cons q rest =>
        rw [List.getLast?_cons_cons] at since
        obtain ⟨x, m, held⟩ := ih _ tail (fun n is => by simp only [Option.some.injEq] at is; omega) since
        exact ⟨x, List.mem_cons_of_mem _ m, held⟩

/-- From the acquisition on, at any instant it is known how the asset is held, and from whom if it is not owned. -/
@[rule "BR-FLEET-012"]
theorem at_any_instant_the_holder_of_an_asset_is_known (limit : Nat) (list : List Stint)
    (h : tenurePage limit 0 0 list = true) (at_ : Int)
    (since : ∃ first, list.getLast? = some first ∧ first.period.start ≤ at_) :
    ∃ v ∈ list, v.period.holds at_ = true ∧ (v.tenure.kind = .owned ↔ v.tenure.supplier = 0) ∧
      (v.tenure.expectedEnd = true → v.tenure.supplier ≠ 0) := by
  simp only [tenurePage, Bool.and_eq_true, beq_self_eq_true] at h
  have all := rows_tile _ _ _ h.1.2
  obtain ⟨p, m, held⟩ := tiles_cover none _ all at_ (by simp) (by
    obtain ⟨first, is, le⟩ := since; exact ⟨first.period, by simp [is], le⟩)
  obtain ⟨v, inside, rfl⟩ := List.mem_map.mp m
  have valid : ∀ (last : Nat) (next : Option Int) (list : List Stint), rows true last next list = true →
      ∀ v ∈ list, v.tenure.valid = true := by
    intro last next list
    induction list generalizing last next with
    | nil => simp
    | cons w rest ih =>
      intro h v m
      simp only [rows, Bool.and_eq_true] at h
      cases List.mem_cons.mp m with
      | inl same => subst same; exact h.1.1.1.1.1
      | inr inside => exact ih _ _ h.2 v inside
  have ok := valid _ _ _ h.1.2 v inside
  simp only [Tenure.valid, Bool.and_eq_true, beq_iff_eq, decide_eq_decide, Bool.not_eq_true', Bool.and_eq_false_iff,
    decide_eq_false_iff_not, Bool.or_eq_false_iff] at ok
  refine ⟨v, inside, held, ok.1, fun ends none_ => ?_⟩
  cases ok.2 with
  | inl other => exact other (ok.1.mpr none_)
  | inr empty => rw [ends] at empty; simp at empty

/-! ### Implements (BR-FLEET-033) -/

/-- `fleet.ValidAttachmentKinds`. -/
def attaches (part powered : Kind) : Bool := part = .implement && (powered = .vehicle || powered = .machine)
/-- `fleet.MainAssetAllowed`. -/
def isMain (kind : Kind) : Bool := kind ≠ .implement

/-- What is attached drives nothing and carries nothing; what carries it is never attached itself. -/
theorem an_implement_is_never_the_main_asset (part powered other : Kind) (h : attaches part powered = true) :
    isMain part = false ∧ isMain powered = true ∧ attaches other part = false ∧ attaches powered other = false := by
  cases part <;> cases powered <;> cases other <;> simp_all [attaches, isMain]

/-- `fleet.DetachAt`. Without an end it is now, or the start when that is later. -/
def detach (p : Period) (end_ : Option Int) (now : Int) : Option Period :=
  if p.phase now = .ended then none
  else match end_ with
    | none => p.endAt now
    | some e =>
      if e < p.start ∨ e < now ∨ p.stop.any (fun s => decide (s < e)) = true then none else some ⟨p.start, some e⟩

/-- Detaching only shortens: what was attached before now stays in the history, and no instant is added, so an
implement that was on one asset at a time still is. -/
theorem detaching_changes_no_past_and_adds_no_instant (p q : Period) (end_ : Option Int) (now at_ : Int)
    (h : detach p end_ now = some q) :
    (at_ < now → q.holds at_ = p.holds at_) ∧ (q.holds at_ = true → p.holds at_ = true) := by
  simp only [detach] at h
  split at h
  · simp at h
  · rename_i going
    have late : ∀ e, p.stop = some e → now < e := by
      intro e he
      simp only [Period.phase, he, Option.some.injEq, Option.any_some, decide_eq_true_eq] at going
      apply Decidable.byContradiction; intro no
      exact going (by rw [ite_eq_left (by omega)])
    have fits : ∃ e, q = ⟨p.start, some e⟩ ∧ (now ≤ e) ∧ ∀ s, p.stop = some s → e ≤ s ∨ e = p.start := by
      cases end_ with
      | none =>
        simp only [Period.endAt, going, ite_false, Option.some.injEq] at h
        refine ⟨_, h.symm, by omega, fun s hs => ?_⟩
        have := late s hs; omega
      | some e =>
        simp only at h
        split at h
        · simp at h
        · rename_i ok
          simp only [Option.some.injEq] at h
          simp only [not_or] at ok
          refine ⟨e, h.symm, by omega, fun s hs => .inl ?_⟩
          have := ok.2.2
          simp only [hs, Option.any_some, decide_eq_true_eq] at this; omega
    obtain ⟨e, rfl, low, high⟩ := fits
    simp only [Period.holds, Option.all_some]
    cases hs : p.stop with
    | none =>
      simp only [Option.all_none, Bool.and_true, Bool.and_eq_true, decide_eq_true_eq]
      refine ⟨fun early => ?_, And.left⟩
      have : at_ < e := by omega
      simp [this]
    | some s =>
      have a := late s hs
      have b := high s hs
      simp only [Option.all_some, Bool.and_eq_true, decide_eq_true_eq]
      refine ⟨fun early => ?_, fun both => ⟨both.1, by omega⟩⟩
      have x : at_ < e := by omega
      have y : at_ < s := by omega
      simp [x, y]

/-! ### The document of a supplier (BR-FLEET-035) -/

/-- The value of a character: 0 to 9, and 17 to 42 for the letters of an alphanumeric CNPJ. -/
def value (c : Nat) : Nat := c - 48
def weighted : List Nat → List Nat → Nat
  | w :: ws, c :: cs => w * value c + weighted ws cs
  | _, _ => 0
/-- The check digit of a sum, as a character. -/
def digit (sum : Nat) : Nat := if 2 ≤ sum % 11 then 48 + (11 - sum % 11) else 48

def companyDigits (s : List Nat) : List Nat :=
  let first := digit (weighted [5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2] (s.take 12))
  [first, digit (weighted [6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2] (s.take 12 ++ [first]))]
def personDigits (s : List Nat) : List Nat :=
  let first := digit (weighted [10, 9, 8, 7, 6, 5, 4, 3, 2] (s.take 9))
  [first, digit (weighted [11, 10, 9, 8, 7, 6, 5, 4, 3, 2] (s.take 9 ++ [first]))]

/-- `. - ` and the space, in both documents. -/
def isMark (c : Nat) : Bool := c == 46 || c == 45 || c == 32
def isSlash (c : Nat) : Bool := c == 47

/-- `kernel.ParseCNPJ`. -/
def company (raw : List Nat) : Option (List Nat) :=
  let s := (raw.filter fun c => !(isMark c || isSlash c)).map upper
  if (raw.all fun c => isDigit c || isUpper c || isLower c || isMark c || isSlash c) && s.length == 14 &&
      s.drop 12 == companyDigits s then some s else none

/-- The CPF part of `fleet.SupplierDocument`. -/
def person (raw : List Nat) : Option (List Nat) :=
  let s := raw.filter fun c => !isMark c
  if (raw.all fun c => isDigit c || isMark c) && s.length == 11 && !(s.all fun c => c == s.headD 0) &&
      s.drop 9 == personDigits s then some s else none

inductive Paper | cnpj | cpf
  deriving DecidableEq
def Paper.code : Paper → String | cnpj => "CNPJ" | cpf => "CPF"

/-- `fleet.SupplierDocument`. -/
def document (raw : List Nat) : Option (Paper × List Nat) :=
  match company raw with
  | some s => some (.cnpj, s)
  | none => (person raw).map fun s => (.cpf, s)

/-- Nobody has two documents by writing the punctuation in another way. -/
@[rule "BR-FLEET-035"]
theorem punctuation_makes_no_second_document (before after : List Nat) (mark : Nat) (is : isMark mark = true) :
    document (before ++ mark :: after) = document (before ++ after) := by
  simp only [document, company, person, List.filter_append, List.filter_cons, is, List.all_append, List.all_cons,
    Bool.true_or, Bool.or_true, Bool.not_true, Bool.true_and, Bool.false_eq_true, ite_false]

/-- What is stored is a document by itself, and the same one. -/
@[rule "BR-FLEET-035"]
theorem the_stored_document_reads_as_itself (raw out : List Nat) (paper : Paper)
    (h : document raw = some (paper, out)) : document out = some (paper, out) := by
  simp only [document] at h
  split at h
  · rename_i s found
    simp only [Option.some.injEq, Prod.mk.injEq] at h
    obtain ⟨rfl, rfl⟩ := h
    simp only [company] at found
    split at found
    · rename_i ok
      simp only [Option.some.injEq] at found
      simp only [Bool.and_eq_true] at ok
      obtain ⟨⟨chars, size⟩, digits⟩ := ok
      rw [found] at size digits
      have each : ∀ c ∈ s, (isDigit c || isUpper c) = true ∧ (isMark c || isSlash c) = false ∧ upper c = c := by
        intro c m
        rw [← found] at m
        obtain ⟨d, inside, same⟩ := List.mem_map.mp m
        obtain ⟨inside, clean⟩ := List.mem_filter.mp inside
        have kind := List.all_eq_true.mp chars d inside
        simp only [Bool.not_eq_true'] at clean
        simp only [Bool.or_eq_false_iff] at clean
        simp only [clean.1, clean.2, Bool.or_false, Bool.or_eq_true] at kind
        subst same
        simp only [isDigit, isUpper, isLower, isMark, isSlash, upper, Bool.and_eq_true, decide_eq_true_eq,
          Bool.or_eq_true, Bool.or_eq_false_iff, beq_eq_false_iff_ne, ne_eq] at kind ⊢
        split <;> refine ⟨?_, ⟨⟨⟨?_, ?_⟩, ?_⟩, ?_⟩, ?_⟩ <;> (try split) <;> omega
      have filtered : (s.filter fun c => !(isMark c || isSlash c)) = s :=
        List.filter_eq_self.mpr fun c m => by simp only [(each c m).2.1, Bool.not_false]
      have mapped : s.map upper = s := by
        conv => rhs; rw [← List.map_id s]
        exact List.map_congr_left fun c m => (each c m).2.2
      have good : (s.all fun c => isDigit c || isUpper c || isLower c || isMark c || isSlash c) = true :=
        List.all_eq_true.mpr fun c m => by simp only [(each c m).1, Bool.true_or]
      simp only [document, company, filtered, mapped, good, size, digits, Bool.and_self, ite_true]
    · simp at found
  · rename_i none_
    simp only [Option.map_eq_some_iff, Prod.mk.injEq] at h
    obtain ⟨s, found, rfl, rfl⟩ := h
    simp only [person] at found
    split at found
    · rename_i ok
      simp only [Option.some.injEq] at found
      simp only [Bool.and_eq_true] at ok
      rw [found] at ok
      obtain ⟨⟨⟨chars, size⟩, varied⟩, digits⟩ := ok
      have each : ∀ c ∈ s, isDigit c = true ∧ isMark c = false := by
        intro c m
        rw [← found] at m
        obtain ⟨inside, clean⟩ := List.mem_filter.mp m
        have kind := List.all_eq_true.mp chars c inside
        simp only [Bool.not_eq_true'] at clean
        exact ⟨by simpa [clean] using kind, clean⟩
      have filtered : (s.filter fun c => !isMark c) = s :=
        List.filter_eq_self.mpr fun c m => by simp [(each c m).2]
      have good : (s.all fun c => isDigit c || isMark c) = true :=
        List.all_eq_true.mpr fun c m => by simp [(each c m).1]
      have eleven : s.length = 11 := by simpa using size
      have short : company s = none := by
        simp only [company]
        have le : ((s.filter fun c => !(isMark c || isSlash c)).map upper).length ≤ 11 := by
          rw [List.length_map, ← eleven]; exact List.length_filter_le ..
        rw [ite_eq_right]
        simp only [Bool.and_eq_true, beq_iff_eq, not_and]
        intro _ x; omega
      simp only [document, short, person, filtered, good, size, varied, digits, Bool.and_self, ite_true,
        Option.map_some]
    · simp at found

/-- The check digits decide: twelve characters admit one CNPJ and nine digits admit one CPF. A slip in one of the
check digits is always refused. -/
@[rule "BR-FLEET-035"]
theorem a_number_admits_one_document (a b x y : List Nat) (paper : Paper) (ha : document a = some (paper, x))
    (hb : document b = some (paper, y))
    (same : x.take (if paper = .cnpj then 12 else 9) = y.take (if paper = .cnpj then 12 else 9)) : x = y := by
  have shape : ∀ raw s, document raw = some (paper, s) →
      s.drop (if paper = .cnpj then 12 else 9) = if paper = .cnpj then companyDigits s else personDigits s := by
    intro raw s h
    simp only [document] at h
    split at h
    · rename_i t found
      simp only [Option.some.injEq, Prod.mk.injEq] at h
      obtain ⟨rfl, rfl⟩ := h
      simp only [company] at found
      split at found
      · rename_i ok
        simp only [Option.some.injEq] at found
        simp only [Bool.and_eq_true, beq_iff_eq] at ok
        rw [found] at ok; exact ok.2
      · simp at found
    · simp only [Option.map_eq_some_iff, Prod.mk.injEq] at h
      obtain ⟨t, found, rfl, rfl⟩ := h
      simp only [person] at found
      split at found
      · rename_i ok
        simp only [Option.some.injEq] at found
        simp only [Bool.and_eq_true, beq_iff_eq] at ok
        rw [found] at ok; exact ok.2
      · simp at found
  have dx := shape a x ha
  have dy := shape b y hb
  rw [← List.take_append_drop (if paper = .cnpj then 12 else 9) x,
    ← List.take_append_drop (if paper = .cnpj then 12 else 9) y, dx, dy, same]
  cases paper <;> simp only [reduceCtorEq, ite_true, ite_false, companyDigits, personDigits] at same ⊢ <;> rw [same]

/-! ### Cases for the code -/

def text (raw : List Nat) : String := String.ofList (raw.map Char.ofNat)
def codes (raw : String) : List Nat := raw.toList.map Char.toNat
def many (n : Nat) (c : Char) : String := String.ofList (List.replicate n c)

def keyCases : Array Json :=
  let texts := ["", " ", "---", "ABC1D23", "abc1d23", "ABC-1D23", "ABC 1D23", "abc-1d23", " ABC1234 ", "ABC123",
    "ABC12345",
    "A B-C 1-2 3 4", "ABC1D2/", "ABC1D2.", "ABÇ1D23", "ABC1D23\n", "\tABC1D23", "ABC1D2\x7f", "@BC1234", "[BC1234",
    "`BC1234", "{BC1234", "/BC1234", ":BC1234", "ZZZ9999", "zzz0000", "A", "z", "T-12", "t 12", "T/12", "T.12",
    "~", "!",
    many 20 '7', many 21 '7', "1234567890 123456789", "1234567890 1234567890", many 19 'a' ++ "-"]
  ([true, false].flatMap fun (plate : Bool) => texts.map fun (t : String) =>
    vector (Json.mkObj [("plate", plate), ("text", t)]) (((key plate (codes t)).map text).getD "")).toArray

def draftCases : Array Json :=
  let one (name fleetNumber plate serial : String) : Json :=
    vector (Json.mkObj [("name", name), ("fleetNumber", fleetNumber), ("plate", plate), ("serial", serial)])
      (match (Draft.mk (codes name) (codes fleetNumber) (codes plate) (codes serial)).keys with
        | some (f, p) => Json.mkObj [("fleet", text f), ("plate", text p)]
        | none => .null)
  let identifiers := [("", "", ""), ("T-12", "", ""), ("", "abc 1d23", ""), ("", "", "SN 9"), ("", "", "  "),
    ("t 12", "ABC-1D23", "SN 9"), (" ", "", "SN 9"), ("T-12", "ABC", ""), ("", "ABC", "SN 9"),
    ("T-12", "", many 40 'S'),
    ("T-12", "", many 41 'S'), ("T-12", "", "S\n9"), (many 21 '7', "ABC1D23", "")]
  (identifiers.map (fun (f, p, s) => one "Truck" f p s) ++
    ["", " ", "   ", many 80 'N', many 81 'N', "Truck\n1", "Truck\x7f",
      " Truck "].map fun n => one n "T-12" "" "").toArray

def Check.code : Check → String
  | ready => "READY" | foreign => "FOREIGN"
  | missing u t m => ",".intercalate ((if u then ["UNIT"] else []) ++ (if t then ["TANK"] else []) ++
      if m then ["METER"] else [])

def Kind.all : List Kind := [.vehicle, .machine, .implement]

def activationCases : Array Json :=
  let meters : List (List Meter) := [[], [⟨true, false⟩], [⟨true, true⟩], [⟨true, false⟩, ⟨true, true⟩],
    [⟨false, true⟩],
    [⟨true, true⟩, ⟨false, false⟩]]
  (Kind.all.flatMap fun kind => [none, some true, some false].flatMap fun unit =>
    [0, 1].flatMap fun (tanks : Nat) =>
    meters.map fun list =>
      vector (Json.mkObj [("kind", kind.code), ("tanks", tanks),
          ("unit", match unit with | none => "" | some true => "OWN" | some false => "FOREIGN"),
          ("meters", Json.arr (list.map fun m => Json.mkObj [("own", m.own), ("inService", m.inService)]).toArray)])
        (activation kind unit tanks list).code).toArray

def tankCases : Array Json :=
  let one (capacity : Nat) (list : List String) : Json :=
    vector (Json.mkObj [("capacity", capacity), ("products", toJson list)]) (match tank capacity list with
      | some t => Json.mkObj [("unit", t.unit.code), ("products", toJson t.products)]
      | none => .null)
  (([0, 1, 1000000000, 1000000001].map fun c => one c ["GASOLINE"]) ++
    ([[], ["GASOLINE", "ETHANOL"], ["ETHANOL", "GASOLINE"], ["ETHANOL", "ETHANOL"], ["CNG"], ["ELECTRICITY"],
      ["DIESEL_S10"], ["CNG", "GASOLINE"], ["GASOLINE", "ELECTRICITY"], ["GASOLINE", "ETHANOL", "CNG"], ["WATER"],
      ["GASOLINE", "WATER"], [""], ["gasoline"]].map (one 60000))).toArray

def Life.all : List Life := [.draft, .active, .inactive, .disposed, .archived]
def Command.all : List Command := [.acquire, .deactivate, .reactivate, .dispose, .revert, .archive]

def lifecycleCases : Array Json :=
  (Life.all.flatMap fun s => Command.all.map fun c =>
    vector (Json.mkObj [("from", s.code), ("command", c.code)])
      (Json.mkObj [("to", ((after s c).map Life.code).getD ""), ("reason", c.needsReason),
        ("openWork", c.checksWork)])).toArray

def commandCases : Array Json :=
  (Command.all.flatMap fun c => [(Text.absent, ""), (.blank, "  "), (.given, "Sold")].flatMap fun (reason, said) =>
    [(Disposal.absent, ""), (.known, "SALE"), (.known, "WRITE_OFF"), (.known, "RETURN_TO_HOLDER"),
        (.unknown, "GIFT")].flatMap fun (disposal, kind) => [false, true].map fun (instant : Bool) =>
        vector (Json.mkObj [("command", c.code), ("reason", said), ("disposal", kind), ("instant", instant)])
          (accepts c reason disposal instant)).toArray

def Tenure.json (t : Tenure) : Json := Json.mkObj [("kind", t.kind.code), ("supplier", t.supplier),
  ("contract", t.contract), ("expectedEnd", t.expectedEnd)]

def tenureCases : Array Json :=
  ([Holding.owned, .leased, .rented, .thirdParty, .loaned].flatMap fun kind => [0, 1].flatMap fun supplier =>
    [false, true].flatMap fun contract => [false, true].map fun ends =>
      let t : Tenure := ⟨kind, supplier, contract, ends⟩
      vector t.json t.valid).toArray

def tenurePageCases : Array Json :=
  let one (limit before next : Nat) (list : List Stint) : Json :=
    vector (Json.mkObj [("limit", limit), ("before", before), ("next", next),
        ("tenures", Json.arr (list.map fun v => Json.mkObj [("number", v.number), ("tenure", v.tenure.json),
          ("from", toJson v.period.start), ("to", MoneyFleetUse.optional v.period.stop)]).toArray)])
      (tenurePage limit before next list)
  let own : Tenure := ⟨.owned, 0, false, false⟩
  let lent : Tenure := ⟨.leased, 1, true, true⟩
  let row (n : Nat) (t : Tenure) (a : Int) (b : Option Int) : Stint := ⟨n, t, ⟨a, b⟩⟩
  let c := row 3 own 200 none
  let b := row 2 lent 100 (some 200)
  let a := row 1 own 0 (some 100)
  let closed := row 3 own 200 (some 300)
  [ one 10 0 0 [], one 10 0 0 [c, b, a], one 3 0 0 [c, b, a], one 2 0 0 [c, b, a], one 10 0 0 [row 1 own 0 none],
    -- Pages.
    one 2 0 2 [c, b], one 2 0 3 [c, b], one 2 0 1 [c, b], one 3 0 2 [c, b], one 2 0 0 [c, b],
    one 10 2 0 [a], one 1 3 2 [b],
    one 2 3 1 [b, a], one 10 3 0 [b, a], one 10 4 0 [closed, b, a], one 10 4 0 [c, b, a], one 10 3 0 [closed, b, a],
    one 10 0 0 [closed, b, a],
    -- One row that does not fit.
    one 10 0 0 [c, row 2 lent 100 (some 199), a], one 10 0 0 [c, row 2 lent 100 (some 201), a],
    one 10 0 0 [c, row 2 lent 100 none, a], one 10 0 0 [c, row 2 lent 200 (some 200), row 1 own 0 (some 200)],
    one 10 0 0 [c, row 2 lent 201 (some 200), a], one 10 0 0 [c, row 1 lent 100 (some 200), a],
    one 10 0 0 [row 4 own 200 none, b, a],
    one 10 0 0 [row 2 own 200 none, row 1 lent 100 (some 200), row 0 own 0 (some 100)],
    one 10 0 0 [a, b, c], one 10 0 0 [c, row 2 ⟨.leased, 0, false, false⟩ 100 (some 200), a],
    one 10 0 0 [c, row 2 ⟨.owned, 1, false, false⟩ 100 (some 200), a],
    one 10 0 0 [row 3 ⟨.owned, 0, true, false⟩ 200 none, b, a] ].toArray

def attachmentCases : Array Json :=
  (Kind.all.flatMap fun part => Kind.all.map fun powered =>
    vector (Json.mkObj [("part", part.code), ("powered", powered.code)])
      (Json.mkObj [("attaches", attaches part powered), ("partIsMain", isMain part)])).toArray

def detachCases : Array Json :=
  let periods : List Period := [⟨100, none⟩, ⟨100, some 200⟩, ⟨100, some 100⟩]
  (periods.flatMap fun p => [50, 99, 100, 150, 199, 200, 250].flatMap fun now =>
    [none, some 50, some 99, some 100, some 149, some 150, some 200, some 201].map fun end_ =>
      vector (Json.mkObj [("period", p.json), ("end", MoneyFleetUse.optional end_), ("now", toJson now)])
        (MoneyFleetUse.optional ((detach p end_ now).bind (·.stop)))).toArray

def documentCases : Array Json :=
  let company_ (body : String) : List Nat := codes body ++ companyDigits (codes body)
  let person_ (body : String) : List Nat := codes body ++ personDigits (codes body)
  let next (c : Nat) : Nat := if c = 57 then 48 else c + 1
  let slips (s : List Nat) : List (List Nat) := (List.range s.length).map fun i => s.modify i next
  let good := [company_ "112223330001", company_ "12ABC34501DE", company_ "000000010001", company_ "ZZZZZZZZZZZZ",
    person_ "123456789", person_ "000000001", person_ "987654321", person_ "100000000"]
  let first := (company_ "112223330001").map Char.ofNat |> String.ofList
  let letters := (company_ "12ABC34501DE").map Char.ofNat |> String.ofList
  let cpf := (person_ "123456789").map Char.ofNat |> String.ofList
  let at_ (s : String) (a b : Nat) : String := String.ofList ((s.toList.drop a).take b)
  let formatted (s : String) : String :=
    s!"{at_ s 0 2}.{at_ s 2 3}.{at_ s 5 3}/{at_ s 8 4}-{at_ s 12 2}"
  let odd := ["", " ", "1", formatted first, formatted letters, (formatted letters).toLower, first ++ " ", first ++ "1",
    at_ first 0 13, first ++ "/", s!"{at_ cpf 0 3}.{at_ cpf 3 3}.{at_ cpf 6 3}-{at_ cpf 9 2}", cpf ++ "/", cpf ++ "a",
    " " ++ cpf, at_ cpf 0 10, cpf ++ "0", first ++ "_", "1" ++ first, "Ç" ++ cpf, "A" ++ at_ cpf 1 10] ++
    (List.range 10).map fun d => many 11 (Char.ofNat (48 + d))
  let all := good ++ slips (company_ "112223330001") ++ slips (company_ "12ABC34501DE") ++
    slips (person_ "123456789") ++ slips (person_ "100000000") ++ odd.map codes
  (all.map fun raw => vector (text raw) (match document raw with
    | some (paper, s) => Json.mkObj [("kind", paper.code), ("document", text s)]
    | none => .null)).toArray

def workCases : Array Json :=
  let answers : List (Option (List Work)) := [none, some [], some [.trip], some [.order], some [.trip, .order]]
  let code (a : Option (List Work)) : Json := match a with | none => .null | some l => toJson (l.map Work.code)
  let one (sources : List (Option (List Work))) :=
    vector (Json.mkObj [("sources", Json.arr (sources.map code).toArray)]) (match ask sources with
      | .free => toJson ["FREE"] | .unknown => toJson ["UNAVAILABLE"] | .busy kinds => toJson (kinds.map Work.code))
  let three : List (List (Option (List Work))) := [[some [], some [], some [.order]],
    [some [.trip], some [], some [.trip]], [some [], some [], none]]
  (([[]] ++ answers.map ([·]) ++ (answers.flatMap fun a => answers.map fun b => [a, b]) ++ three).map one).toArray

def vectors : List Vectors :=
  [ ⟨"money/asset-key", ["BR-FLEET-003"], keyCases⟩,
    ⟨"money/asset-draft", ["BR-FLEET-003", "BR-FLEET-004"], draftCases⟩,
    ⟨"money/asset-activation", ["BR-FLEET-004"], activationCases⟩,
    ⟨"money/tank", ["BR-FLEET-005"], tankCases⟩,
    ⟨"money/asset-lifecycle", ["BR-FLEET-008", "BR-FLEET-009", "BR-FLEET-010"], lifecycleCases⟩,
    ⟨"money/asset-command", ["BR-FLEET-008", "BR-FLEET-009"], commandCases⟩,
    ⟨"money/open-work", ["BR-FLEET-010", "B-BR-EMP-205"], workCases⟩,
    ⟨"money/tenure", ["BR-FLEET-013"], tenureCases⟩,
    ⟨"money/tenure-page", ["BR-FLEET-012", "BR-FLEET-013"], tenurePageCases⟩,
    ⟨"money/attachment-kinds", ["BR-FLEET-033"], attachmentCases⟩,
    ⟨"money/detach", ["BR-FLEET-033"], detachCases⟩,
    ⟨"money/supplier-document", ["BR-FLEET-035"], documentCases⟩ ]

end Abastevo.MoneyFleetLife
