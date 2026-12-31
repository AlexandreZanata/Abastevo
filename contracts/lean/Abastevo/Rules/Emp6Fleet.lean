import Abastevo.Rules.MoneyFleetLife

/-! When a transfer applies, how an asset is held, whom the company buys from, and what a driver may show
(`docs/enterprise/contract.md`, B-BR-EMP-677, 679, 680, 683, 684, 690 and 692). The periods and the documents are those
of `MoneyFleetUse` and `MoneyFleetLife`. -/

namespace Abastevo.Emp6Fleet

open Lean
open MoneyFleetLife (Stint tenurePage rows two_tenures_never_hold_at_once at_any_instant_the_holder_of_an_asset_is_known
  document Paper)

/-! ### One holder at each instant -/

theorem exactly_one {α : Type} (list : List α) (holds : α → Bool)
    (never_two : list.Pairwise fun a b => ¬(holds a = true ∧ holds b = true)) (some_one : ∃ a ∈ list, holds a = true) :
    (list.filter holds).length = 1 := by
  have apart : (list.filter holds).Pairwise fun a b => ¬(holds a = true ∧ holds b = true) :=
    never_two.sublist List.filter_sublist
  obtain ⟨a, m, h⟩ := some_one
  have inside : a ∈ list.filter holds := List.mem_filter.mpr ⟨m, h⟩
  match k : list.filter holds with
  | [] => rw [k] at inside; simp at inside
  | [_] => rfl
  | x :: y :: rest =>
    rw [k] at apart
    have hx : holds x = true := (List.mem_filter.mp (k ▸ (by simp) : x ∈ list.filter holds)).2
    have hy : holds y = true := (List.mem_filter.mp (k ▸ (by simp) : y ∈ list.filter holds)).2
    exact absurd ⟨hx, hy⟩ ((List.pairwise_cons.mp apart).1 y (by simp))

/-- From its acquisition on, an asset is held in exactly one way at each instant: never in none and never in two. -/
@[rule "B-BR-EMP-683"]
theorem an_asset_is_held_in_exactly_one_way (limit : Nat) (list : List Stint) (h : tenurePage limit 0 0 list = true)
    (now : Int) (since : ∃ first, list.getLast? = some first ∧ first.period.start ≤ now) :
    (list.filter (·.period.holds now)).length = 1 := by
  refine exactly_one list _ ((two_tenures_never_hold_at_once limit 0 list h).imp fun apart => apart now) ?_
  obtain ⟨v, m, held, _⟩ := at_any_instant_the_holder_of_an_asset_is_known limit list h now since
  exact ⟨v, m, held⟩

/-- Whoever has an asset of others can say from whom at any instant, and an owned asset names nobody. -/
@[rule "B-BR-EMP-684"]
theorem what_is_held_from_others_names_them (limit : Nat) (list : List Stint) (h : tenurePage limit 0 0 list = true)
    (now : Int) (since : ∃ first, list.getLast? = some first ∧ first.period.start ≤ now) :
    ∃ v ∈ list, v.period.holds now = true ∧ (v.tenure.kind ≠ .owned ↔ v.tenure.supplier ≠ 0) := by
  obtain ⟨v, m, held, named, _⟩ := at_any_instant_the_holder_of_an_asset_is_known limit list h now since
  exact ⟨v, m, held, not_congr named⟩

/-- The same stint without the day on which it is expected to end. -/
def Stint.endless (v : Stint) : Stint := { v with tenure := { v.tenure with expectedEnd := false } }

theorem endless_rows (whole : Bool) (last : Nat) (next : Option Int) (list : List Stint)
    (h : rows whole last next list = true) : rows whole last next (list.map Stint.endless) = true := by
  induction list generalizing last next with
  | nil => rfl
  | cons v rest ih =>
    simp only [List.map_cons, rows, Bool.and_eq_true] at h ⊢
    obtain ⟨⟨⟨⟨⟨valid, number⟩, chain⟩, order⟩, joined⟩, tail⟩ := h
    refine ⟨⟨⟨⟨⟨?_, number⟩, chain⟩, order⟩, joined⟩, ih _ _ tail⟩
    simp only [Stint.endless, MoneyFleetLife.Tenure.valid, Bool.and_eq_true] at valid ⊢
    refine ⟨valid.1, ?_⟩
    have := valid.2
    revert this
    by_cases o : v.tenure.kind = .owned <;> cases v.tenure.contract <;> simp [o]

/-- The expected end is only information: without it the history is as valid as before and every instant has the same
holder, so nothing happens when that day arrives. -/
@[rule "B-BR-EMP-684"]
theorem the_expected_end_ends_nothing (limit before next : Nat) (list : List Stint)
    (h : tenurePage limit before next list = true) (now : Int) :
    tenurePage limit before next (list.map Stint.endless) = true ∧
      ((list.map Stint.endless).filter (·.period.holds now)).map (·.number) =
        (list.filter (·.period.holds now)).map (·.number) := by
  constructor
  · simp only [tenurePage, List.length_map, Bool.and_eq_true] at h ⊢
    refine ⟨⟨⟨h.1.1.1, h.1.1.2⟩, endless_rows _ _ _ _ h.1.2⟩, ?_⟩
    rw [List.getLast?_map, Option.map_map]
    exact h.2
  · rw [List.filter_map, List.map_map]; rfl

/-! ### A scheduled transfer (`TransferView.StateAt`) -/

structure Transfer where
  effective : Int
  withdrawn : Option Int := none
  deriving DecidableEq, Repr

inductive Progress | scheduled | applied | cancelled
  deriving DecidableEq, Repr

def Progress.code : Progress → String | scheduled => "SCHEDULED" | applied => "APPLIED" | cancelled => "CANCELLED"

def Transfer.at_ (t : Transfer) (now : Int) : Progress :=
  if t.withdrawn.isSome then .cancelled else if now < t.effective then .scheduled else .applied

/-- The clock alone applies a transfer: before its instant it is only a plan, and from it on it stays applied. -/
@[rule "B-BR-EMP-677"]
theorem the_clock_alone_applies_a_transfer (t : Transfer) (now later : Int) (after : now ≤ later) :
    (t.at_ now = .applied → t.effective ≤ now ∧ t.at_ later = .applied) ∧
    (t.at_ now = .scheduled → now < t.effective ∧ t.at_ t.effective = .applied) := by
  unfold Transfer.at_
  cases t.withdrawn <;> simp <;> omega

/-- A withdrawn transfer never applies, at any instant, and is still told as withdrawn. -/
@[rule "B-BR-EMP-677"]
theorem a_withdrawn_transfer_never_applies (t : Transfer) (when_ now : Int) (h : t.withdrawn = some when_) :
    t.at_ now = .cancelled ∧ t.at_ now ≠ .applied := by simp [Transfer.at_, h]

/-! ### Closed lists: kinds of supplier and categories of licence -/

/-- What was given, once each and in the order of the list; nothing when something is unknown or repeated. -/
def ordered (allowed stated : List String) : Option (List String) :=
  let out := allowed.filter stated.contains
  if out.length = stated.length then some out else none

theorem inside_and_as_long {α : Type} [DecidableEq α] (a b : List α) (once : a.Nodup) (inside : ∀ x ∈ a, x ∈ b)
    (long : b.length ≤ a.length) : ∀ x ∈ b, x ∈ a := by
  induction a generalizing b with
  | nil => intro x h; have : b = [] := List.length_eq_zero_iff.mp (by simpa using long); simp [this] at h
  | cons y rest ih =>
    simp only [List.nodup_cons] at once
    have here : y ∈ b := inside y (by simp)
    intro x h
    by_cases e : x = y
    · simp [e]
    · refine List.mem_cons_of_mem _ (ih (b.erase y) once.2 (fun z hz => ?_) ?_ x ((List.mem_erase_of_ne e).mpr h))
      · have other : z ≠ y := fun e => once.1 (e ▸ hz)
        exact (List.mem_erase_of_ne other).mpr (inside z (by simp [hz]))
      · rw [List.length_erase_of_mem here]; simp only [List.length_cons] at long; omega

/-- The same members as before, all of them known: none was added, lost or read as another one. -/
theorem ordered_keeps (allowed stated out : List String) (once : allowed.Nodup)
    (h : ordered allowed stated = some out) :
    (∀ c, c ∈ out ↔ c ∈ stated) ∧ ∀ c ∈ stated, c ∈ allowed := by
  unfold ordered at h
  simp only at h
  split at h
  · rename_i long
    simp only [Option.some.injEq] at h
    subst h
    have back := inside_and_as_long (allowed.filter stated.contains) stated (once.sublist List.filter_sublist)
      (fun x m => by simpa using (List.mem_filter.mp m).2) (by omega)
    exact ⟨fun c => ⟨fun m => by simpa using (List.mem_filter.mp m).2, back c⟩,
      fun c m => (List.mem_filter.mp (back c m)).1⟩
  · cases h

/-! ### A supplier (`fleet.NewSupplier`) -/

def supplierKinds : List String := ["STATION", "WORKSHOP", "LESSOR", "PARTS", "INSURER", "OTHER"]
def states : List String := ["AC", "AL", "AM", "AP", "BA", "CE", "DF", "ES", "GO", "MA", "MG", "MS", "MT", "PA", "PB",
  "PE", "PI", "PR", "RJ", "RN", "RO", "RR", "RS", "SC", "SE", "SP", "TO"]

/-- A written text: nothing, spaces, words, exactly the limit, one more, or a second line. -/
inductive Words | empty | blank | said | full | long | twoLines
  deriving DecidableEq, Repr

namespace Words
def all : List Words := [empty, blank, said, full, long, twoLines]
def code : Words → String
  | empty => "EMPTY" | blank => "BLANK" | said => "SAID" | full => "FULL" | long => "LONG" | twoLines => "TWO_LINES"
def fits : Words → Bool | long | twoLines => false | _ => true
def says : Words → Bool | said | full => true | _ => false
end Words

structure Supplier where
  kinds : List String := ["WORKSHOP"]
  name : Words := .said
  legalName : Words := .empty
  state : String := ""
  station : Bool := false
  declared : String := ""
  document : List Nat := []
  deriving DecidableEq, Repr

/-- The kinds in order and the document that is stored. -/
def supplier (s : Supplier) : Option (List String × Option (Paper × List Nat)) :=
  match ordered supplierKinds s.kinds with
  | none | some [] => none
  | some (first :: rest) =>
    if s.name.says = false ∨ s.legalName.fits = false ∨ ¬(s.state = "" ∨ s.state ∈ states) ∨
        s.station = true ∧ first ≠ "STATION" then none
    else if s.document = [] then if s.declared = "" then some (first :: rest, none) else none
    else match document s.document with
      | none => none
      | some (paper, text) =>
        if s.declared = "" ∨ s.declared = paper.code then some (first :: rest, some (paper, text)) else none

theorem supplied {s : Supplier} {kinds : List String} {paper : Option (Paper × List Nat)}
    (h : supplier s = some (kinds, paper)) :
    ordered supplierKinds s.kinds = some kinds ∧ kinds ≠ [] ∧ s.name.says = true ∧
      (s.station = true → "STATION" ∈ kinds) ∧ (s.document = [] ↔ paper = none) ∧
      ∀ p, paper = some p → document s.document = some p := by
  unfold supplier at h
  split at h
  · cases h
  · cases h
  · rename_i first rest list
    split at h
    · cases h
    · rename_i ok
      simp only [not_or, not_and, Decidable.not_not, Bool.not_eq_false] at ok
      have station : s.station = true → "STATION" ∈ first :: rest := fun y => by simp [ok.2.2.2 y]
      split at h
      · rename_i none_
        split at h
        · simp only [Option.some.injEq, Prod.mk.injEq] at h
          obtain ⟨rfl, rfl⟩ := h
          exact ⟨list, by simp, ok.1, station, by simp [none_], by simp⟩
        · cases h
      · rename_i given
        split at h
        · cases h
        · rename_i read
          split at h
          · simp only [Option.some.injEq, Prod.mk.injEq] at h
            obtain ⟨rfl, rfl⟩ := h
            exact ⟨list, by simp, ok.1, station, by simp [given], fun p e => by rw [read]; exact e⟩
          · cases h

/-- A supplier has a name and one or more of the known kinds, exactly those that were stated. -/
@[rule "B-BR-EMP-679"]
theorem a_supplier_has_a_name_and_a_known_kind (s : Supplier) (kinds : List String) (paper : Option (Paper × List Nat))
    (h : supplier s = some (kinds, paper)) :
    s.name.says = true ∧ kinds ≠ [] ∧ (∀ k, k ∈ kinds ↔ k ∈ s.kinds) ∧ ∀ k ∈ s.kinds, k ∈ supplierKinds := by
  obtain ⟨list, some_kind, name, _⟩ := supplied h
  exact ⟨name, some_kind, ordered_keeps _ _ _ (by decide) list⟩

/-- A document is optional, and one that is given is stored only when its own digits agree. -/
@[rule "B-BR-EMP-679"]
theorem a_wrong_document_is_never_stored (s : Supplier) (kinds : List String) (paper : Option (Paper × List Nat))
    (h : supplier s = some (kinds, paper)) :
    (s.document = [] ↔ paper = none) ∧ ∀ p, paper = some p → document s.document = some p := by
  obtain ⟨_, _, _, _, optional, read⟩ := supplied h
  exact ⟨optional, read⟩

/-- Only a supplier that is a station names a station of the catalog. -/
@[rule "B-BR-EMP-680"]
theorem only_a_station_names_a_catalog_station (s : Supplier) (kinds : List String)
    (paper : Option (Paper × List Nat)) (h : supplier s = some (kinds, paper)) (names : s.station = true) :
    "STATION" ∈ s.kinds := by
  obtain ⟨list, _, _, station, _⟩ := supplied h
  exact ((ordered_keeps _ _ _ (by decide) list).1 _).mp (station names)

/-! ### A driver profile. Days are numbers and zero is a malformed one. -/

def categories : List String := ["A", "ACC", "B", "C", "D", "E"]

structure Licence where
  held : List String := ["B"]
  last : Option Nat := some 31
  deriving DecidableEq, Repr

/-- `CanonicalDriverLicence`. -/
def Licence.canonical (l : Licence) : Option Licence :=
  if l.last = some 0 then none else (ordered categories l.held).map fun held => { held, last := l.last }

inductive Eligibility | eligible | expired | notInformed
  deriving DecidableEq, Repr

def Eligibility.code : Eligibility → String
  | eligible => "ELIGIBLE" | expired => "EXPIRED" | notInformed => "NOT_INFORMED"

/-- `DriverLicence.Eligibility`: nothing is a question that has no answer. -/
def Licence.eligibility (l : Licence) (today : Nat) : Option Eligibility :=
  if l.canonical.isNone ∨ today = 0 then none
  else match l.last with
    | none => some .notInformed
    | some last => if last < today then some .expired else if l.held = [] then some .notInformed else some .eligible

/-- What is stored is what was stated: known categories, each once, none read as another, and the same last day. -/
@[rule "B-BR-EMP-690"]
theorem a_licence_is_stored_as_stated (l stored : Licence) (h : l.canonical = some stored) :
    (∀ c, c ∈ stored.held ↔ c ∈ l.held) ∧ (∀ c ∈ l.held, c ∈ categories) ∧ stored.last = l.last := by
  unfold Licence.canonical at h
  split at h
  · cases h
  · obtain ⟨held, list, rfl⟩ := Option.map_eq_some_iff.mp h
    have := ordered_keeps _ _ _ (by decide) list
    exact ⟨this.1, this.2, rfl⟩

/-- Either fact may be missing: without one of them, or without both, the rest is accepted. -/
@[rule "B-BR-EMP-690"]
theorem either_fact_may_be_missing (l stored : Licence) (h : l.canonical = some stored) :
    ({ l with last := none } : Licence).canonical.isSome = true ∧
      ({ l with held := [] } : Licence).canonical.isSome = true := by
  unfold Licence.canonical at h ⊢
  split at h
  · cases h
  · rename_i day
    obtain ⟨held, list, _⟩ := Option.map_eq_some_iff.mp h
    exact ⟨by simp [list], by simp [day, ordered]⟩

/-- Nobody is eligible without a category and a last valid day that did not pass: what is missing is never a yes. -/
@[rule "B-BR-EMP-692"]
theorem unknown_is_never_eligible (l : Licence) (today : Nat) (h : l.eligibility today = some .eligible) :
    l.held ≠ [] ∧ ∃ last, l.last = some last ∧ today ≤ last := by
  unfold Licence.eligibility at h
  split at h
  · cases h
  · split at h
    · cases h
    · rename_i last is
      split at h
      · cases h
      · split at h
        · cases h
        · rename_i held; exact ⟨held, last, is, by omega⟩

/-- The licence is valid through its last day and expires the day after; a passed day is told even without a
category. -/
@[rule "B-BR-EMP-692"]
theorem it_expires_the_day_after_the_last_one (l : Licence) (last today : Nat) (known : l.canonical.isSome = true)
    (day : today ≠ 0) (h : l.last = some last) : l.eligibility today = some .expired ↔ last < today := by
  have : l.canonical.isNone = false := by cases k : l.canonical <;> simp_all
  simp only [Licence.eligibility, this, day, h, Bool.false_eq_true, or_self, ite_false]
  split
  · rename_i passed; simp [passed]
  · rename_i valid; split <;> simp [valid]

/-- A last day that has already passed refuses nothing: with the categories that would be saved without it, it is
saved as stated and answered as expired. -/
@[rule "B-BR-EMP-692"]
theorem a_passed_day_is_saved_and_told (l : Licence) (last today : Nat) (h : l.last = some last) (day : last ≠ 0)
    (right : ({ l with last := none } : Licence).canonical.isSome = true) (passed : last < today) :
    ∃ stored, l.canonical = some stored ∧ stored.last = some last ∧ l.eligibility today = some .expired := by
  have list : (ordered categories l.held).isSome = true := by simpa [Licence.canonical] using right
  obtain ⟨held, is⟩ := Option.isSome_iff_exists.mp list
  have good : l.canonical = some { held, last := l.last } := by simp [Licence.canonical, h, day, is]
  exact ⟨_, good, h, (it_expires_the_day_after_the_last_one l last today (by simp [good]) (by omega) h).mpr passed⟩

/-- Time only takes: who was expired or not informed does not become eligible by waiting. -/
@[rule "B-BR-EMP-692"]
theorem waiting_makes_nobody_eligible (l : Licence) (today later : Nat) (after : today ≤ later) (day : today ≠ 0)
    (h : l.eligibility later = some .eligible) : l.eligibility today = some .eligible := by
  obtain ⟨held, last, is, le⟩ := unknown_is_never_eligible l later h
  have known : ¬(l.canonical.isNone = true ∨ today = 0) := by
    intro bad
    rcases bad with bad | bad
    · simp [Licence.eligibility, bad] at h
    · exact day bad
  have : ¬last < today := by omega
  simp only [Licence.eligibility, known, is, this, held, ite_false]

/-! ### Cases for the code -/

def strings (s : String) : List Nat := s.toList.map Char.toNat
def text (s : List Nat) : Json := String.ofList (s.map Char.ofNat)

def transferCases : Array Json :=
  ([none, some (90 : Int), some 110].flatMap fun w => [0, 99, 100, 101, 200].map fun n =>
    vector (Json.mkObj [("effective", (100 : Nat)), ("withdrawn", toJson w), ("now", (n : Nat))])
      (Transfer.at_ ⟨100, w⟩ n).code).toArray

def supplierCases : Array Json :=
  let one (s : Supplier) :=
    vector (Json.mkObj [("kinds", toJson s.kinds), ("name", s.name.code), ("legal_name", s.legalName.code),
        ("state", s.state), ("station", s.station), ("declared", s.declared), ("document", text s.document)])
      (match supplier s with
        | none => .null
        | some (kinds, paper) => Json.mkObj [("kinds", toJson kinds),
            ("document_kind", (paper.map (·.1.code)).getD ""), ("document", text ((paper.map (·.2)).getD []))])
  let company : List Nat := strings "112223330001" ++ MoneyFleetLife.companyDigits (strings "112223330001")
  let person : List Nat := strings "123456789" ++ MoneyFleetLife.personDigits (strings "123456789")
  let lists := [[], ["OTHER", "STATION"], ["STATION", "STATION"], ["GARAGE"], ["GARAGE", "STATION"], ["station"],
    supplierKinds, supplierKinds.reverse, supplierKinds ++ ["OTHER"]] ++ supplierKinds.map fun k => [k]
  let papers := [("", company), ("CNPJ", company), ("CPF", company), ("", person), ("CPF", person), ("CNPJ", person),
    ("CPF", []), ("CNPJ", []), ("", company.dropLast ++ [47]), ("", person.dropLast), ("", strings "123.456.789-00")]
  ((lists.flatMap fun k => [true, false].map fun s => one { kinds := k, station := s }) ++
    (Words.all.flatMap fun w => [one { name := w }, one { legalName := w }]) ++
    ((states ++ ["XX", "mt", " "]).map fun s => one { state := s }) ++
    papers.map fun (d, p) => one { declared := d, document := p }).toArray

def licenceJson (l : Licence) : Json := Json.mkObj [("held", toJson l.held), ("last", toJson l.last)]

def licences : List Licence :=
  let lists := [[], ["B"], ["D", "ACC", "A"], ["E", "D", "C", "B", "ACC", "A"], ["F"], ["b"], ["AB"], ["B", "B"],
    ["A", "ACC", "B", "C", "D", "E", "A"], ["A"], ["ACC"], ["C"], ["D"], ["E"]]
  lists.flatMap fun held => [none, some 0, some 15].map fun last => { held, last }

def licenceCases : Array Json :=
  (licences.map fun l => vector (licenceJson l)
    (match l.canonical with | none => .null | some s => licenceJson s)).toArray

def eligibilityCases : Array Json :=
  (licences.flatMap fun l => [0, 1, 14, 15, 16, 28].map fun today =>
    vector (Json.mkObj [("licence", licenceJson l), ("today", (today : Nat))])
      (((l.eligibility today).map (·.code)).getD "")).toArray

def vectors : List Vectors :=
  [ ⟨"emp6/fleet-transfer", ["B-BR-EMP-677"], transferCases⟩,
    ⟨"emp6/supplier", ["B-BR-EMP-679", "B-BR-EMP-680"], supplierCases⟩,
    ⟨"emp6/driver-licence", ["B-BR-EMP-690"], licenceCases⟩,
    ⟨"emp6/driver-eligibility", ["B-BR-EMP-692"], eligibilityCases⟩ ]

end Abastevo.Emp6Fleet
