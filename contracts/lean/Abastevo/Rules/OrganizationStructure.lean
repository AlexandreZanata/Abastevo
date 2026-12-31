import Abastevo.Rules.Access
import Abastevo.Rules.Emp0Party
import Abastevo.Rules.Emp0Structure
import Abastevo.Rules.MoneyFleetLife

/-! The parts of a company and its legal parties (`docs/enterprise/modules/organizations.md`, 6.1 and 6.2).

Parts, parties, access and the arithmetic of a CNPJ are the models of `Emp0Structure`, `Emp0Party`, `Access` and
`MoneyFleetLife`. The zone of a unit is modelled here, and the company number is replayed alone. -/

namespace Abastevo.OrganizationStructure

open Lean

/-! ### Structure is not access (BR-ORG-002, 003 and 011) -/

/-- Whatever unit, cost centre, asset or team a record has, it stays closed for a person without a live role in the
company. A record of another company is answered as if it was not there, also for a person with every role. -/
@[rule "BR-ORG-002" "BR-ORG-003"]
theorem structure_alone_opens_nothing (row : AccessCatalog.Row) (member now : Nat) (r : Access.Record)
    (grants : List Access.Grant) :
    ((∀ g ∈ grants, g.member = member → g.live now = false) → ¬ Access.allows row member now r grants) ∧
      (r.company ≠ 1 → Access.answer row member now r grants = .notFound) := by
  refine ⟨fun without yes => ?_, fun other => by simp [Access.answer, other]⟩
  obtain ⟨g, mem, who, live, _⟩ := Access.allowed_only_by_a_live_assignment_of_the_person _ _ _ _ _ yes
  rw [without g mem who] at live; cases live

/-- Another list of teams changes no answer when no role names a team as its scope. -/
@[rule "BR-ORG-011"]
theorem a_team_opens_nothing_by_itself (row : AccessCatalog.Row) (member now : Nat) (r : Access.Record)
    (teams : List Nat) (grants : List Access.Grant) (others : ∀ g ∈ grants, g.scope ≠ .team) :
    Access.answer row member now { r with teams } grants = Access.answer row member now r grants := by
  have same : grants.filter (·.opens row member now { r with teams }) = grants.filter (·.opens row member now r) := by
    apply List.filter_congr
    intro g mem
    have reach : g.reaches member { r with teams } = g.reaches member r := by
      have := others g mem
      unfold Access.Grant.reaches
      cases e : g.scope <;> first | rfl | exact absurd e this
    have needs : Access.Need.met { r with teams } member = Access.Need.met r member := by
      funext n; cases n <;> rfl
    simp only [Access.Grant.opens, reach, needs, Access.Record.own]
  simp only [Access.answer, same]

/-! ### Units, teams and cost centres (BR-ORG-006 and 008) -/

/-- Commands in any order leave at least one unit in use, and the archive of the last one says so. -/
@[rule "BR-ORG-006"]
theorem the_last_unit_stays (commands : List Emp0Structure.Command) (units : List Emp0Structure.Part)
    (h : 1 ≤ Emp0Structure.activeCount units) (p : Emp0Structure.Part) (used : p.active = true)
    (first : 1 ≤ p.revision) (room : p.revision ≠ Emp0Structure.lastRevision) (u : Emp0Structure.Usage)
    (known : u.counted = true) :
    1 ≤ Emp0Structure.activeCount (commands.foldl Emp0Structure.apply units) ∧
      Emp0Structure.step .unit p true p.revision (.archive 1 u) = .error .lastUnit := by
  refine ⟨Emp0Structure.a_company_always_keeps_an_active_unit commands units h, ?_⟩
  have positive : ¬ p.revision < 1 := by omega
  simp [Emp0Structure.step, Emp0Structure.after, Except.map, used, positive, room, known]

/-- No command takes a unit out of the list; an archived part takes nobody and can be used again. -/
@[rule "BR-ORG-008"]
theorem an_archived_part_stays_takes_nobody_and_comes_back (commands : List Emp0Structure.Command)
    (units : List Emp0Structure.Part) (kind : Emp0Structure.Kind) (p : Emp0Structure.Part) (off : p.active = false)
    (first : 1 ≤ p.revision) (room : p.revision ≠ Emp0Structure.lastRevision) :
    (commands.foldl Emp0Structure.apply units).length = units.length ∧
      (∀ own expected ofCompany employed next,
        Emp0Structure.step kind p own expected (.addMember ofCompany employed) ≠ .ok next) ∧
      Emp0Structure.step kind p true p.revision .restore = .ok ⟨true, p.revision + 1⟩ := by
  refine ⟨?_, fun own expected ofCompany employed next ok => ?_, ?_⟩
  · induction commands generalizing units with
    | nil => rfl
    | cons c rest ih =>
      rw [List.foldl_cons, ih]
      unfold Emp0Structure.apply
      split <;> simp
  · have := (Emp0Structure.step_ok ok).2.2.2
    cases ofCompany <;> simp [Emp0Structure.after, off] at this
  · have positive : ¬ p.revision < 1 := by omega
    simp [Emp0Structure.step, Emp0Structure.after, Except.map, off, positive, room]

/-! ### Companies and persons (BR-ORG-013, 015 and 020) -/

/-- A party is a company with a company number or a person with a CPF; there is no third kind and no mixed one. -/
@[rule "BR-ORG-013"]
theorem a_party_is_a_company_or_a_person (i : Emp0Party.Input) (p : Emp0Party.Party)
    (h : Emp0Party.declare i = .ok p) :
    (p.kind = .company ∧ ∃ n, i.number = .company n) ∨ (p.kind = .person ∧ i.number = .person ∧ p.place = none) := by
  rcases Emp0Party.a_party_has_what_its_kind_asks i p h with ⟨n, _, number, _, rfl⟩ | ⟨_, number, rfl⟩
  · exact Or.inl ⟨rfl, n, number⟩
  · exact Or.inr ⟨rfl, number, rfl⟩

/-- The first establishment of a number, 0001, is stored without a role until the company declares one, as every other
one, and a head office exists only where it was declared. -/
@[rule "BR-ORG-015"]
theorem the_order_of_a_number_says_nothing (root order : Nat) :
    Emp0Party.declare { number := .company ⟨root, order⟩ }
        = .ok ⟨.company, some (⟨root, order⟩, .notInformed)⟩ ∧
      ∀ i p n, Emp0Party.declare i = .ok p → p.place = some (n, .headOffice) → i.role = .headOffice :=
  ⟨by simp [Emp0Party.declare, Emp0Party.placeOf, Emp0Party.declaredRole],
    fun i p n h head => Emp0Party.a_head_office_is_never_inferred i p n h head⟩

/-- A CPF is taken only with a purpose, and what a list shows of it are the two check digits. -/
@[rule "BR-ORG-020"]
theorem a_cpf_has_a_purpose_and_stays_masked (i : Emp0Party.Input) (p : Emp0Party.Party)
    (h : Emp0Party.declare i = .ok p) (person : p.kind = .person) (raw : List Char) (ds : List Nat)
    (read : Emp0Party.parse raw = some ds) :
    i.purpose = true ∧ (Emp0Party.masked ds).filter Char.isDigit = Emp0Party.shown (ds.drop 9) ∧
      (Emp0Party.shown (ds.drop 9)).length = 2 := by
  have shown := Emp0Party.a_masked_number_has_only_two_digits raw ds read
  refine ⟨?_, shown.2.1, shown.2.2⟩
  rcases Emp0Party.a_party_has_what_its_kind_asks i p h with ⟨_, _, _, _, rfl⟩ | ⟨purpose, _, _⟩
  · cases person
  · exact purpose

/-! ### The number of a company (BR-ORG-014) -/

open MoneyFleetLife (company companyDigits digit isDigit isUpper isLower isMark isSlash upper)

theorem digit_is_a_digit (sum : Nat) : isDigit (digit sum) = true := by
  have : sum % 11 < 11 := Nat.mod_lt _ (by decide)
  unfold digit isDigit
  split <;> simp <;> omega

/-- What is stored has 14 characters, digits and capital letters first and two computed digits at the end, and reads
as itself. Every letter that was typed is still a letter. -/
@[rule "BR-ORG-014"]
theorem a_company_number_is_text_with_two_check_digits (raw s : List Nat) (h : company raw = some s) :
    s.length = 14 ∧ (∀ c ∈ s, isDigit c = true ∨ isUpper c = true) ∧ s.drop 12 = companyDigits s ∧
      (∀ c ∈ s.drop 12, isDigit c = true) ∧ company s = some s ∧
      s.countP isUpper = raw.countP (fun c => isUpper c || isLower c) := by
  have again : company s = some s := by
    have := MoneyFleetLife.the_stored_document_reads_as_itself raw s .cnpj (by simp [MoneyFleetLife.document, h])
    simp only [MoneyFleetLife.document] at this
    split at this
    · rename_i t found
      simp only [Option.some.injEq, Prod.mk.injEq, true_and] at this
      rw [found, this]
    · simp only [Option.map_eq_some_iff, Prod.mk.injEq, reduceCtorEq, false_and, and_false, exists_false] at this
  have made := h
  simp only [company] at h
  split at h
  · rename_i ok
    simp only [Option.some.injEq] at h
    simp only [Bool.and_eq_true, beq_iff_eq] at ok
    obtain ⟨⟨chars, size⟩, digits⟩ := ok
    refine ⟨by rw [← h]; exact size, fun c m => ?_, by rw [← h]; exact digits, fun c m => ?_, again, ?_⟩
    · rw [← h] at m
      obtain ⟨d, inside, same⟩ := List.mem_map.mp m
      obtain ⟨inside, clean⟩ := List.mem_filter.mp inside
      have kind := List.all_eq_true.mp chars d inside
      simp only [Bool.not_eq_true'] at clean
      simp only [Bool.or_eq_false_iff] at clean
      simp only [clean.1, clean.2, Bool.or_false, Bool.or_eq_true] at kind
      subst same
      simp only [isDigit, isUpper, isLower, upper, Bool.and_eq_true, decide_eq_true_eq] at kind ⊢
      split <;> omega
    · rw [← h, digits] at m
      simp only [companyDigits, List.mem_cons, List.not_mem_nil, or_false] at m
      rcases m with rfl | rfl <;> exact digit_is_a_digit _
    · rw [← h, List.countP_map, List.countP_filter]
      apply List.countP_congr
      intro c _
      simp only [Function.comp_apply, isUpper, isLower, isMark, isSlash, upper, Bool.and_eq_true, Bool.or_eq_true,
        Bool.not_eq_true', Bool.or_eq_false_iff, beq_eq_false_iff_ne, decide_eq_true_eq, ne_eq]
      split <;> omega
  · cases h

/-! ### The zone of a unit (BR-ORG-010) -/

inductive Zone | absent | known (n : Nat) | unknown
  deriving DecidableEq, Repr

/-- The reference to an establishment: none, one that can be read, or a text that is no reference. -/
inductive Place | none | known | malformed
  deriving DecidableEq, Repr

structure Unit where
  zone : Zone := .absent
  place : Place := .none
  deriving DecidableEq, Repr

def Zone.good : Zone → Bool | known _ => true | _ => false

/-- The chosen zone, or the one of the company when none was chosen. -/
def Zone.or : Zone → Zone → Zone | absent, company => company | zone, _ => zone

/-- `CanonicalUnitProfile`: the zone and the establishment that are stored; nothing is a refusal. -/
def canonical (company : Zone) (u : Unit) : Option Unit :=
  if company.good = false ∨ (u.zone.or company).good = false ∨ u.place = .malformed then none
  else some { u with zone := u.zone.or company }

/-- Every unit has a zone that exists: the one that was chosen, or the one of the company. -/
@[rule "BR-ORG-010"]
theorem a_unit_always_has_a_zone (company : Zone) (u v : Unit) (h : canonical company u = some v) :
    v.zone.good = true ∧ (u.zone = .absent → v.zone = company) ∧ (u.zone ≠ .absent → v.zone = u.zone) := by
  unfold canonical at h
  split at h
  · cases h
  · rename_i good
    simp only [not_or, Bool.not_eq_false] at good
    simp only [Option.some.injEq] at h
    subst h
    exact ⟨good.2.1, fun a => by simp [a, Zone.or], fun a => by cases e : u.zone <;> simp_all [Zone.or]⟩

/-- Another zone for the company changes no unit that has its own. -/
@[rule "BR-ORG-010"]
theorem the_zone_of_the_company_changes_no_unit_with_its_own (before after : Zone) (u : Unit)
    (own : u.zone ≠ .absent) (a : before.good = true) (b : after.good = true) :
    canonical before u = canonical after u := by
  cases e : u.zone <;> simp_all [canonical, Zone.or]

/-- A unit is stored with the establishment that was named, or with none: nothing is taken from a company number. -/
@[rule "BR-ORG-002"]
theorem a_unit_has_only_the_establishment_that_was_named (company : Zone) (u v : Unit)
    (h : canonical company u = some v) : v.place = u.place := by
  unfold canonical at h
  split at h
  · cases h
  · simp only [Option.some.injEq] at h
    subst h; rfl

/-! ### Cases for the code -/

def Zone.text : Zone → String
  | absent => "" | known 0 => "America/Cuiaba" | known 1 => "America/Manaus" | known _ => "UTC"
  | unknown => "America/Unknown"

def Place.text : Place → String
  | none => "" | known => "7b0e2a54-0000-4000-8000-000000000007" | malformed => "0001"

def zones : List Zone := [.absent, .known 0, .known 1, .known 2, .unknown]

def zoneCases : Array Json :=
  (zones.flatMap fun company => zones.flatMap fun zone => [Place.none, .known, .malformed].map fun place =>
    vector (Json.mkObj [("company", company.text), ("zone", zone.text), ("place", place.text)])
      (match canonical company { zone, place } with
        | some v => Json.mkObj [("zone", v.zone.text), ("place", v.place.text)]
        | none => .null)).toArray

def numberCases : Array Json :=
  let whole (base : String) : List Nat := let b := MoneyFleetLife.codes base; b ++ companyDigits b
  let spread (s : List Nat) (mark : String) : String :=
    MoneyFleetLife.text (s.take 2) ++ mark ++ MoneyFleetLife.text (s.drop 2)
  let bases := ["12ABC34501DE", "EXEMPL010001", "EXEMPL030004", "EXEMPL030009", "000000000000", "000000010001",
    "999999999999", "ZZZZZZZZZZZZ", "AAAAAAAAAAAA", "0A9Z0A9Z0A9Z", "11222333000A", "A00000000000"]
  let good := whole "12ABC34501DE"
  let changed : List (List Nat) := (List.range 14).flatMap fun at_ =>
    [48, 57, 65, 90].map fun c => good.set at_ c
  let edges := ["/", ":", "@", "[", "`", "{", "é", "\t", "\n", "\u00a0", "_", ",", "Á", "İ", "ſ", "０"]
  let raw : List String := bases.map (MoneyFleetLife.text ∘ whole) ++ changed.map MoneyFleetLife.text
    ++ bases.map (fun b => (MoneyFleetLife.text (whole b)).toLower)
    ++ ["12.ABC.345/01DE-35", "12.abc.345/01de-35", " 12 ABC 345 01DE 35 ", "EX.EMP.L01/0001-70", "EX.EMP.L03/0004-01",
        "EX.EMP.L03/0009-16", "EX.EMP.L03/0009-61", "", " ", "-", "12ABC34501DE", "12ABC34501DE3", "12ABC34501DE353",
        "12ABC34501DEAB"]
    ++ edges.map (spread good)
  (raw.map fun (t : String) => vector (Json.mkObj [("text", t)]) (match company (MoneyFleetLife.codes t) with
    | some s => Json.mkObj [("stored", MoneyFleetLife.text s), ("letters", s.any isUpper)]
    | none => .null)).toArray

def vectors : List Vectors := [
  ⟨"organization/unit-zone", ["BR-ORG-002", "BR-ORG-010"], zoneCases⟩,
  ⟨"organization/cnpj", ["BR-ORG-014"], numberCases⟩]

end Abastevo.OrganizationStructure
