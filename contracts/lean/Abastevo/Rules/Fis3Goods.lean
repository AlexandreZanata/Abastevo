import Abastevo.Rules.MoneyFleetLife

/-! B-BR-FIS-031, 100 and 101: the rehearsal of one sale of goods (`docs/enterprise/fiscal/goods-preview.md`,
`internal/modules/fiscalissuance/domain/goods/{scenario,snapshot}.go` and `application/goods.go`). Civil days are
numbers such as 20261231, always of the local clock at -04:00. -/

namespace Abastevo.Fis3Goods

open Lean (Json toJson)

/-! ### The scenario of a day -/

structure Period where
  id : String
  since : Nat
  until_ : Nat
  deriving DecidableEq, Repr

def periods : List Period :=
  [⟨"SIMPLES_RESALE_CASH_2026", 20260101, 20261231⟩, ⟨"SIMPLES_RESALE_CASH_2027_PRE_RTC", 20270101, 20270228⟩]

def Period.covers (p : Period) (day : Nat) : Bool := decide (p.since ≤ day) && decide (day ≤ p.until_)

/-- `goods.ScenarioAt`: nothing when no period covers the day. -/
def scenarioAt (day : Nat) : String := ((periods.find? (·.covers day)).map (·.id)).getD ""

/-- A day of the two periods has exactly one scenario, both ends included, and a day outside them has none: the last
scenario is never extended. -/
@[rule "B-BR-FIS-100"]
theorem a_day_has_one_scenario_or_none (day : Nat) :
    (20260101 ≤ day ∧ day ≤ 20261231 ∨ 20270101 ≤ day ∧ day ≤ 20270228 →
      ∃ p ∈ periods, p.covers day = true ∧ scenarioAt day = p.id ∧ ∀ q ∈ periods, q.covers day = true → q = p) ∧
    (¬(20260101 ≤ day ∧ day ≤ 20261231 ∨ 20270101 ≤ day ∧ day ≤ 20270228) → scenarioAt day = "") := by
  constructor
  · rintro (h | h)
    · have a : (20260101 ≤ day) := h.1
      have b : (day ≤ 20261231) := h.2
      have c : ¬(20270101 ≤ day) := by omega
      exact ⟨_, List.mem_cons_self, by simp [Period.covers, a, b], by simp [scenarioAt, periods, Period.covers, a, b],
        by
        simp [periods, Period.covers, c]⟩
    · have a : ¬(day ≤ 20261231) := by omega
      exact ⟨_, List.mem_cons_of_mem _ List.mem_cons_self, by simp [Period.covers, h.1, h.2],
        by simp [scenarioAt, periods, Period.covers, a, h.1, h.2], by simp [periods, Period.covers, a]⟩
  · intro h
    have none_ : periods.find? (·.covers day) = none := by
      simp only [periods, List.find?_cons, List.find?_nil, Period.covers]
      have a : (decide (20260101 ≤ day) && decide (day ≤ 20261231)) = false := by simp; omega
      have b : (decide (20270101 ≤ day) && decide (day ≤ 20270228)) = false := by simp; omega
      simp [a, b]
    simp [scenarioAt, none_]

/-! ### Small checks of the declared values -/

def codes (s : String) : List Nat := s.toList.map Char.toNat

/-- `n` digits, not all of them zero. -/
def figures (s : String) (n : Nat) : Bool :=
  s.toList.length == n && s.toList.all (·.isDigit) && s.toList.any (· != '0')

/-- A character of Latin-1 that prints. The space is one, the soft hyphen is not. -/
def printable (c : Nat) : Bool := decide (32 ≤ c ∧ c ≤ 126) || decide (161 ≤ c ∧ c ≤ 255 ∧ c ≠ 173)

def text (s : String) (least most : Nat) : Bool :=
  (codes s).all printable && (codes s).head? != some 32 && (codes s).getLast? != some 32 &&
    decide (least ≤ (codes s).length) && decide ((codes s).length ≤ most)

/-- A CNPJ as it is stored, without punctuation. -/
def isCompany (s : String) : Bool := MoneyFleetLife.company (codes s) == some (codes s) && s != "00000000000000"

/-- A CPF without punctuation. Eleven equal digits are nobody. -/
def isPerson (s : String) : Bool := MoneyFleetLife.person (codes s) == some (codes s)

/-- `goods.ConsumerDocument`. -/
def consumer (s issuer : String) : Bool := s != issuer && (isPerson s || isCompany s)

/-- The simulated number of the document: no run of the keyboard, no repeated digit and not the number itself. -/
def numericCode (s : String) (number : Int) : Bool :=
  figures s 8 && !((List.range 10).any fun i => ("01234567890123456".toList.drop i).take 8 == s.toList) &&
    !(s.toList.all (· == s.toList.headD '0')) && (s.toNat?.map Int.ofNat) != some number

structure Place where
  postal : String := "78890000"
  street : String := "Rua A"
  number : String := "1"
  district : String := "Centro"
  deriving DecidableEq, Repr

def Place.none : Place := ⟨"", "", "", ""⟩

def Place.valid (p : Place) : Bool :=
  figures p.postal 8 && text p.street 2 60 && text p.number 1 60 && text p.district 2 60

/-! ### The price of one unit -/

def maxQuantity : Int := 1000000000
def maxValue : Int := 1000000000000

/-- The unit price in parts of 10⁻¹⁰ BRL, rounded once. The two parts are those of the code. -/
def price (quantity amount : Nat) : Nat :=
  10 * amount / quantity * 10 ^ 10 + (10 * amount % quantity * 10 ^ 10 + quantity / 2) / quantity

def unitPrice (quantity amount : Int) : Option Nat :=
  if quantity ≤ 0 ∨ maxQuantity < quantity ∨ amount ≤ 0 ∨ maxValue < amount ∨
      100000000000 ≤ 10 * amount.toNat / quantity.toNat then none
  else some (price quantity.toNat amount.toNat)

/-- The line that a reader calculates again from the printed price, in centavos. -/
def again (quantity price : Nat) : Nat := (price * quantity + 5 * 10 ^ 10) / 10 ^ 11

/-- Ten places are enough: the price times the quantity gives the original centavos back. -/
@[rule "B-BR-FIS-031"]
theorem the_unit_price_gives_the_centavos_back (quantity amount : Int) (p : Nat)
    (h : unitPrice quantity amount = some p) : again quantity.toNat p = amount.toNat := by
  simp only [unitPrice] at h
  split at h
  · cases h
  rename_i ok
  simp only [Option.some.injEq] at h
  have q0 : 0 < quantity.toNat := by omega
  have qm : quantity.toNat ≤ 1000000000 := by simp only [maxQuantity] at ok; omega
  generalize quantity.toNat = q at h q0 qm
  generalize amount.toNat = a at h ⊢
  have whole : p = (a * 10 ^ 11 + q / 2) / q := by
    rw [← h, price]
    have split_ : a * 10 ^ 11 + q / 2 = q * (10 * a / q * 10 ^ 10) + (10 * a % q * 10 ^ 10 + q / 2) := by
      have e := Nat.div_add_mod (10 * a) q
      have : q * (10 * a / q * 10 ^ 10) = q * (10 * a / q) * 10 ^ 10 := by rw [Nat.mul_assoc]
      rw [this]; omega
    rw [split_, Nat.mul_add_div q0]
  have low := Nat.div_add_mod (a * 10 ^ 11 + q / 2) q
  have rest := Nat.mod_lt (a * 10 ^ 11 + q / 2) q0
  rw [← whole] at low
  rw [again, Nat.mul_comm p q]
  generalize q * p = x at low
  omega

/-! ### One sale -/

structure Snap where
  scenario : String := "SIMPLES_RESALE_CASH_2026"
  model : String := "55"
  day : Nat := 20261231
  second : Nat := 86399
  nano : Nat := 0
  offset : Int := -14400
  series : Int := 1
  number : Int := 7
  code : String := "48261537"
  name : String := "Emissor de teste"
  issuer : String := "ZZTEST00000101"
  registration : String := "000000001"
  place : Place := {}
  buyer : String := "ZZBUYER0000140"
  person : String := ""
  buyerPlace : Place := {}
  sku : String := "MESA-01"
  unit : String := "UN"
  quantity : Int := 3000
  amount : Int := 1000
  description : String := "Mesa"
  origin : String := "0"
  ncm : String := "94033000"
  cest : String := ""
  deriving Repr

def Snap.header (s : Snap) : Bool :=
  s.scenario != "" && s.scenario == scenarioAt s.day && s.offset == -14400 && s.nano == 0 &&
    decide (1 ≤ s.series ∧ s.series ≤ 889 ∧ 1 ≤ s.number ∧ s.number ≤ 999999999) && numericCode s.code s.number &&
    text s.name 2 60 && isCompany s.issuer && figures s.registration 9 && s.place.valid

def skuStart (c : Char) : Bool := c.isDigit || c.isUpper
def itemCode (s : String) : Bool :=
  (s.toList.head?.any skuStart) && s.toList.all (fun c => skuStart c || c == '_' || c == '.' || c == '-') &&
    decide (s.toList.length ≤ 40)

def units : List String := ["UN", "KG", "L", "M"]

/-- The line, for a product without a bar code. -/
def Snap.line (s : Snap) : Bool :=
  itemCode s.sku && units.contains s.unit && text s.description 1 120 && s.origin == "0" && figures s.ncm 8 &&
    s.ncm.toList.take 2 != ['2', '7'] && s.cest == "" && (unitPrice s.quantity s.amount).isSome

def Snap.anonymous (s : Snap) : Bool := s.model == "65" && s.person == "" && s.buyer == ""

/-- `Snapshot.parties`: the recipient against the final value. -/
def Snap.parties (s : Snap) (total : Int) : Bool :=
  if s.model = "55" then s.person == "" && isCompany s.buyer && s.buyer != s.issuer && s.buyerPlace.valid
  else if s.model = "65" then
    if s.buyerPlace ≠ .none ∨ (s.anonymous = true ∧ 100000 ≤ total) ∨ 1000000 ≤ total then false
    else if s.person ≠ "" then s.buyer == "" && isPerson s.person
    else s.buyer == "" || (isCompany s.buyer && s.buyer != s.issuer)
  else false

def Snap.valid (s : Snap) : Bool := s.header && s.line && s.parties s.amount

/-- An anonymous sale from the limit of the state on. -/
def Snap.required (s : Snap) (total : Int) : Bool := s.anonymous && decide (100000 ≤ total)

/-- The day and the scenario agree at -04:00, and there is no answer without one. -/
@[rule "B-BR-FIS-100"]
theorem a_document_declares_the_scenario_of_its_own_day (s : Snap) (h : s.header = true) :
    s.offset = -4 * 3600 ∧ s.scenario = scenarioAt s.day ∧
      (20260101 ≤ s.day ∧ s.day ≤ 20261231 ∨ 20270101 ≤ s.day ∧ s.day ≤ 20270228) := by
  simp only [Snap.header, Bool.and_eq_true, bne_iff_ne, ne_eq, beq_iff_eq] at h
  obtain ⟨⟨⟨⟨⟨⟨⟨⟨⟨some_, same⟩, zone⟩, _⟩, _⟩, _⟩, _⟩, _⟩, _⟩, _⟩ := h
  refine ⟨zone, same, Decidable.byContradiction fun out => ?_⟩
  exact some_ (same.trans ((a_day_has_one_scenario_or_none s.day).2 out))

theorem codes_inj {a b : String} (h : codes a = codes b) : a = b := by
  apply String.toList_injective
  have : ∀ x y : List Char, x.map Char.toNat = y.map Char.toNat → x = y := by
    intro x
    induction x with
    | nil => intro y e; cases y <;> simp_all
    | cons c rest ih =>
      intro y e
      cases y with
      | nil => simp at e
      | cons d more =>
        simp only [List.map_cons, List.cons.injEq] at e
        rw [Char.toNat_inj.mp e.1, ih more e.2]
  exact this _ _ h

theorem person_parts {s : String} (h : isPerson s = true) : (codes s).length = 11 ∧
    ((codes s).all fun c => c == (codes s).headD 0) = false ∧
    (codes s).drop 9 = MoneyFleetLife.personDigits (codes s) := by
  simp only [isPerson, beq_iff_eq, MoneyFleetLife.person] at h
  split at h
  · rename_i ok
    simp only [Option.some.injEq] at h
    rw [h] at ok
    simp only [Bool.and_eq_true, beq_iff_eq, Bool.not_eq_true'] at ok
    exact ⟨ok.1.1.2, ok.1.2, ok.2⟩
  · cases h

theorem company_parts {s : String} (h : isCompany s = true) : (codes s).length = 14 ∧
    (codes s).drop 12 = MoneyFleetLife.companyDigits (codes s) := by
  simp only [isCompany, Bool.and_eq_true, beq_iff_eq, MoneyFleetLife.company] at h
  replace h := h.1
  split at h
  · rename_i ok
    rw [Option.some.inj h] at ok
    exact ⟨ok.1.2, ok.2⟩
  · cases h

/-- The check digits must match: the first nine digits of a CPF and the first twelve characters of a CNPJ have one
ending only. Eleven equal digits are refused. -/
@[rule "B-BR-FIS-101"]
theorem a_document_has_one_pair_of_check_digits (a b : String) :
    (isPerson a = true → isPerson b = true → (codes a).take 9 = (codes b).take 9 → a = b) ∧
    (isCompany a = true → isCompany b = true → (codes a).take 12 = (codes b).take 12 → a = b) ∧
    (isPerson a = true → ¬∀ c ∈ codes a, c = (codes a).headD 0) := by
  refine ⟨fun ha hb same => codes_inj ?_, fun ha hb same => codes_inj ?_, fun h all => ?_⟩
  · rw [← List.take_append_drop 9 (codes a), ← List.take_append_drop 9 (codes b), (person_parts ha).2.2,
      (person_parts hb).2.2, MoneyFleetLife.personDigits, MoneyFleetLife.personDigits, same]
  · rw [← List.take_append_drop 12 (codes a), ← List.take_append_drop 12 (codes b), (company_parts ha).2,
      (company_parts hb).2, MoneyFleetLife.companyDigits, MoneyFleetLife.companyDigits, same]
  · have := (person_parts h).2.1
    rw [List.all_eq_false] at this
    obtain ⟨c, m, ne⟩ := this
    exact ne (by simpa using all c m)

theorem parties65 {s : Snap} {total : Int} (retail : s.model = "65") : s.parties total = true ↔
    s.buyerPlace = .none ∧ total < 1000000 ∧
      ((s.person = "" ∧ s.buyer = "" ∧ total < 100000) ∨ (s.buyer = "" ∧ s.person ≠ "" ∧ isPerson s.person = true) ∨
        (s.person = "" ∧ s.buyer ≠ "" ∧ isCompany s.buyer = true ∧ s.buyer ≠ s.issuer)) := by
  simp only [Snap.parties, Snap.anonymous, retail]
  by_cases a : s.buyerPlace = .none
  · by_cases p : s.person = "" <;> by_cases b : s.buyer = "" <;> by_cases l : 1000000 ≤ total <;>
      by_cases k : 100000 ≤ total <;> simp [a, p, b, l, k] <;> omega
  · simp [a]

/-- Without an address a sale to a consumer stays below ten thousand, and from one thousand on it names a well-formed
CPF, or a CNPJ that is not the one of the seller. -/
@[rule "B-BR-FIS-101"]
theorem from_one_thousand_on_the_consumer_is_identified (s : Snap) (total : Int) (retail : s.model = "65")
    (h : s.parties total = true) : total < 1000000 ∧ s.buyerPlace = .none ∧
      (100000 ≤ total → isPerson s.person = true ∨ (isCompany s.buyer = true ∧ s.buyer ≠ s.issuer)) := by
  obtain ⟨place, below, who⟩ := (parties65 retail).mp h
  refine ⟨below, place, fun high => ?_⟩
  rcases who with ⟨_, _, low⟩ | ⟨_, _, ok⟩ | ⟨_, _, ok⟩
  · omega
  · exact .inl ok
  · exact .inr ok

/-- A consumer who asks for it is identified at any amount below the national limit, and one who does not ask stays
anonymous below one thousand. -/
@[rule "B-BR-FIS-101"]
theorem a_consumer_may_be_identified_at_any_lower_amount (s : Snap) (total : Int) (retail : s.model = "65")
    (place : s.buyerPlace = .none) (below : total < 1000000) :
    (s.buyer = "" → s.person ≠ "" → isPerson s.person = true → s.parties total = true) ∧
    (s.person = "" → s.buyer ≠ "" → isCompany s.buyer = true → s.buyer ≠ s.issuer → s.parties total = true) ∧
    (s.person = "" → s.buyer = "" → (s.parties total = true ↔ s.required total = false)) := by
  refine ⟨fun b p ok => (parties65 retail).mpr ⟨place, below, .inr (.inl ⟨b, p, ok⟩)⟩, fun p b ok other =>
    (parties65 retail).mpr ⟨place, below, .inr (.inr ⟨p, b, ok, other⟩)⟩, fun p b => ?_⟩
  rw [parties65 retail]
  simp [place, below, p, b, Snap.required, Snap.anonymous, retail]

/-- A document between companies never takes a CPF, and its buyer is another company with an address. -/
@[rule "B-BR-FIS-101"]
theorem a_company_document_has_no_consumer (s : Snap) (total : Int) (model : s.model = "55")
    (h : s.parties total = true) :
    s.person = "" ∧ isCompany s.buyer = true ∧ s.buyer ≠ s.issuer ∧ s.buyerPlace.valid = true := by
  simp only [Snap.parties, ite_eq_left model, Bool.and_eq_true, beq_iff_eq, bne_iff_ne, ne_eq] at h
  exact ⟨h.1.1.1, h.1.1.2, h.1.2, h.2⟩

/-! ### The request -/

/-- What the operator asks for, beside what the company has saved. `mine` answers for the five references of the
request: the company, the establishment, the draft, the sale and the item. -/
structure Ask where
  mine : Bool := true
  drafted : Bool := true
  savedModel : String := "55"
  /-- The asked revisions of the product, the company and the establishment. Every saved one is 1. -/
  revisions : Int × Int × Int := (1, 1, 1)
  declared : Bool := true
  edition : Bool := true
  listed : Bool := true
  city : String := "5107925"
  /-- The clock of the server, as a local day and second. -/
  today : Nat := 20261231
  clock : Nat := 86399
  /-- The key `consumer_document`. -/
  document : String := ""
  sale : Snap := {}
  deriving Repr

def maxRevision : Int := 9007199254740991

inductive Refusal | invalid | missing | conflict | unavailable | period | required | document
  deriving DecidableEq, Repr

def Refusal.code : Refusal → String
  | invalid => "INVALID" | missing => "MISSING" | conflict => "CONFLICT" | unavailable => "UNAVAILABLE"
  | period => "SCENARIO_PERIOD" | required => "CONSUMER_REQUIRED" | document => "CONSUMER_DOCUMENT"

def Ask.shaped (a : Ask) : Bool :=
  let r := a.revisions
  decide (1 ≤ r.1 ∧ r.1 ≤ maxRevision ∧ 1 ≤ r.2.1 ∧ r.2.1 ≤ maxRevision ∧ 1 ≤ r.2.2 ∧ r.2.2 ≤ maxRevision) &&
    itemCode a.sale.sku && (a.sale.model == "65" || (a.sale.model == "55" && a.document == ""))

/-- The buyer that the request names, or its refusal. -/
def Ask.party (a : Ask) : Except Refusal Snap :=
  let s := a.sale
  if a.document ≠ "" then
    if s.buyer ≠ "" then .error .invalid
    else if consumer a.document s.issuer = false then .error .document
    else if (codes a.document).length = 11 then .ok { s with person := a.document }
      else .ok { s with buyer := a.document }
  else if s.buyer ≠ "" ∧ s.model = "65" then .error .invalid
  else .ok s

/-- `GoodsPreviewRequest.Snapshot`: the refusals in the order of the code. -/
def Ask.snapshot (a : Ask) : Except Refusal Snap :=
  let s := a.sale
  if a.shaped = false then .error .invalid
  else if a.drafted = false ∨ a.mine = false ∨ s.model ≠ a.savedModel then .error .missing
  else if a.revisions ≠ (1, 1, 1) then .error .conflict
  else if a.declared = false ∨ a.edition = false then .error .unavailable
  else if s.offset ≠ -14400 ∨ s.nano ≠ 0 then .error .invalid
  else if scenarioAt s.day = "" then .error .period
  else if a.today < s.day ∨ (a.today = s.day ∧ a.clock < s.second) ∨ a.city ≠ "5107925" ∨ a.listed = false then
    .error .invalid
  else a.party.bind fun r => if r.required r.amount = true then .error .required
    else if r.valid = false then .error .invalid else .ok r

theorem party_ok {a : Ask} {r : Snap} (h : a.party = .ok r) :
    ∃ p b, r = { a.sale with person := p, buyer := b } := by
  simp only [Ask.party] at h
  repeat' split at h
  all_goals first
    | cases h; done
    | (simp only [Except.ok.injEq] at h; subst h; exact ⟨_, _, rfl⟩)

/-- What an accepted request went through. -/
theorem snapshot_ok {a : Ask} {r : Snap} (h : a.snapshot = .ok r) : a.shaped = true ∧ a.mine = true ∧ a.drafted = true ∧
    a.sale.model = a.savedModel ∧ a.revisions = (1, 1, 1) ∧ a.declared = true ∧ a.edition = true ∧ a.listed = true ∧
    a.city = "5107925" ∧ ¬(a.today < a.sale.day ∨ (a.today = a.sale.day ∧ a.clock < a.sale.second)) ∧
    a.party = .ok r ∧ r.required r.amount = false ∧ r.valid = true := by
  simp only [Ask.snapshot] at h
  split at h
  · cases h
  split at h
  · cases h
  split at h
  · cases h
  split at h
  · cases h
  split at h
  · cases h
  split at h
  · cases h
  split at h
  · cases h
  rename_i shape own rev state _ _ place
  generalize hp : a.party = party at h
  cases party with
  | error e => cases h
  | ok r' =>
    simp only [Except.bind] at h
    split at h
    · cases h
    split at h
    · cases h
    rename_i req val
    simp only [Except.ok.injEq] at h
    subst h
    simp only [not_or, Bool.not_eq_false, Decidable.not_not] at shape own rev state place val
    simp only [Bool.not_eq_true] at req
    exact ⟨shape, own.2.1, own.1, own.2.2, rev, state.1, state.2, place.2.2.2, place.2.2.1, by omega, rfl, req, val⟩

/-- A rehearsal is made only of the saved sale of that draft, item, company and establishment in Sorriso, at the
revisions that the operator saw and not in the future. Quantity, value and issuer come from the records and the request
cannot change them. -/
@[rule "B-BR-FIS-031"]
theorem a_rehearsal_is_of_the_saved_sale (a : Ask) (r : Snap) (h : a.snapshot = .ok r) :
    a.mine = true ∧ a.drafted = true ∧ a.sale.model = a.savedModel ∧ a.revisions = (1, 1, 1) ∧ a.city = "5107925" ∧
      ¬(a.today < a.sale.day ∨ (a.today = a.sale.day ∧ a.clock < a.sale.second)) ∧
      r.amount = a.sale.amount ∧ r.quantity = a.sale.quantity ∧ r.issuer = a.sale.issuer ∧ r.name = a.sale.name := by
  obtain ⟨_, m, d, model, rev, _, _, _, city, time, party, _, _⟩ := snapshot_ok h
  obtain ⟨p, b, e⟩ := party_ok party
  subst e
  exact ⟨m, d, model, rev, city, time, rfl, rfl, rfl, rfl⟩

/-- Only ordinary national goods with a listed NCM pass: origin zero, no CEST, nothing of chapter 27, and a profile that
a person declared. -/
@[rule "B-BR-FIS-031"]
theorem only_ordinary_national_goods_are_rehearsed (a : Ask) (r : Snap) (h : a.snapshot = .ok r) :
    a.declared = true ∧ a.listed = true ∧ r.origin = "0" ∧ r.cest = "" ∧ r.ncm.toList.take 2 ≠ ['2', '7'] ∧
      (r.model = "55" ∨ r.model = "65") := by
  obtain ⟨_, _, _, _, _, dec, _, listed, _, _, _, _, ok⟩ := snapshot_ok h
  simp only [Snap.valid, Bool.and_eq_true] at ok
  obtain ⟨⟨_, line⟩, party⟩ := ok
  simp only [Snap.line, Bool.and_eq_true, beq_iff_eq, bne_iff_ne, ne_eq] at line
  refine ⟨dec, listed, line.1.1.1.1.2, line.1.2, line.1.1.2, ?_⟩
  simp only [Snap.parties] at party
  split at party
  · exact .inl ‹_›
  split at party
  · exact .inr ‹_›
  · cases party

/-- A day outside the table says so before the clock, the place and the declared scenario are looked at. -/
@[rule "B-BR-FIS-100"]
theorem a_day_outside_the_table_has_its_own_refusal (a : Ask) (shape : a.shaped = true) (m : a.mine = true)
    (d : a.drafted = true) (model : a.sale.model = a.savedModel) (rev : a.revisions = (1, 1, 1))
    (dec : a.declared = true ∧ a.edition = true) (clock : a.sale.offset = -14400 ∧ a.sale.nano = 0) :
    a.snapshot = .error .period ↔ scenarioAt a.sale.day = "" := by
  simp only [Ask.snapshot, shape, m, d, model, rev, dec.1, dec.2, clock.1, clock.2, Bool.true_eq_false, ne_eq,
    not_true_eq_false, or_self, ite_false]
  constructor
  · intro h
    split at h
    · assumption
    split at h
    · cases h
    generalize hp : a.party = party at h
    cases party with
    | error e =>
      simp only [Except.bind, Except.error.injEq] at h
      subst h
      simp only [Ask.party] at hp
      repeat' split at hp
      all_goals cases hp
    | ok r =>
      simp only [Except.bind] at h
      split at h
      · cases h
      split at h <;> cases h
  · intro h; simp [h]

/-- The two refusals about the consumer say what the operator can correct: a document that is not one, or none when the
value asks for it. -/
@[rule "B-BR-FIS-101"]
theorem the_consumer_refusals_are_specific (a : Ask) :
    (a.snapshot = .error .document → a.document ≠ "" ∧ consumer a.document a.sale.issuer = false) ∧
    (a.snapshot = .error .required → a.document = "" ∧ a.sale.model = "65" ∧ 100000 ≤ a.sale.amount) := by
  have inner : ∀ e, a.snapshot = .error e → e = .document ∨ e = .required → a.party = .error e ∨
      ∃ r, a.party = .ok r ∧ r.required r.amount = true ∧ e = .required := by
    intro e h k
    simp only [Ask.snapshot] at h
    split at h
    · rcases k with rfl | rfl <;> cases h
    split at h
    · rcases k with rfl | rfl <;> cases h
    split at h
    · rcases k with rfl | rfl <;> cases h
    split at h
    · rcases k with rfl | rfl <;> cases h
    split at h
    · rcases k with rfl | rfl <;> cases h
    split at h
    · rcases k with rfl | rfl <;> cases h
    split at h
    · rcases k with rfl | rfl <;> cases h
    generalize a.party = party at h
    cases party with
    | error e' => simp only [Except.bind, Except.error.injEq] at h; exact .inl (by rw [h])
    | ok r =>
      simp only [Except.bind] at h
      split at h
      · rename_i q; simp only [Except.error.injEq] at h; exact .inr ⟨r, rfl, q, h.symm⟩
      split at h
      · rcases k with rfl | rfl <;> cases h
      · cases h
  constructor <;> intro h
  · rcases inner _ h (.inl rfl) with p | ⟨_, _, _, e⟩
    · simp only [Ask.party] at p
      split at p
      · rename_i d
        split at p
        · cases p
        split at p
        · exact ⟨d, ‹_›⟩
        split at p <;> cases p
      · split at p <;> cases p
    · cases e
  · rcases inner _ h (.inr rfl) with p | ⟨r, p, q, _⟩
    · simp only [Ask.party] at p
      repeat' split at p
      all_goals cases p
    · simp only [Ask.party] at p
      split at p
      · rename_i d
        split at p
        · cases p
        split at p
        · cases p
        split at p
        · simp only [Except.ok.injEq] at p; subst p
          simp [Snap.required, Snap.anonymous, d] at q
        · simp only [Except.ok.injEq] at p; subst p
          simp [Snap.required, Snap.anonymous, d] at q
      · rename_i d
        split at p
        · cases p
        · simp only [Except.ok.injEq] at p; subst p
          simp only [Snap.required, Snap.anonymous, Bool.and_eq_true, beq_iff_eq, decide_eq_true_eq] at q
          exact ⟨Decidable.not_not.mp d, q.1.1.1, q.2⟩

/-! ### Cases for the code -/

def padded (width n : Nat) : String :=
  let text := toString n
  String.ofList (List.replicate (width - text.length) '0') ++ text

/-- The simulated access key, with the check digit over the 43 characters before it. -/
def Snap.key (s : Snap) : String :=
  let body := "51" ++ padded 4 (s.day / 100 % 10000) ++ s.issuer ++ s.model ++ padded 3 s.series.toNat ++
    padded 9 s.number.toNat ++ "1" ++ s.code
  let sum : Nat := ((codes body).reverse.zipIdx.map fun (x : Nat × Nat) => (x.1 - 48) * (2 + x.2 % 8)).sum
  body ++ toString (if sum % 11 < 2 then 0 else 11 - sum % 11)

def shown (p : Option Nat) : String := match p with
  | none => ""
  | some p => toString (p / 10 ^ 10) ++ "." ++ padded 10 (p % 10 ^ 10)

def placeJson (p : Place) : Json := toJson [p.postal, p.street, p.number, p.district]

def Snap.json (s : Snap) : Json := Json.mkObj [("scenario", s.scenario), ("model", s.model), ("day", s.day),
  ("second", s.second), ("nano", s.nano), ("offset", s.offset), ("series", s.series), ("number", s.number),
  ("code", s.code), ("name", s.name), ("issuer", s.issuer), ("registration", s.registration),
  ("place", placeJson s.place),
  ("buyer", s.buyer), ("person", s.person), ("buyer_place", placeJson s.buyerPlace), ("sku", s.sku), ("unit", s.unit),
  ("quantity", s.quantity), ("amount", s.amount), ("description", s.description), ("origin", s.origin), ("ncm", s.ncm),
  ("cest", s.cest)]

def days : List Nat :=
  [20240229, 20251231, 20260101, 20260228, 20260301, 20260630, 20261130, 20261201, 20261231, 20270101, 20270131,
   20270201,
    20270228, 20270301, 20270331, 20271231, 20280101, 20280229, 20300115]

def scenarioCases : Array Json := #[vector (toJson days) (toJson (days.map scenarioAt))]

/-- Every character of Latin-1 and some after it, alone, at the start, in the middle and at the end. -/
def textCases : Array Json :=
  let one (c : Nat) : List String :=
    let c := String.singleton (Char.ofNat c)
    [c, c ++ "a", "a" ++ c ++ "a", "a" ++ c]
  let long (n : Nat) (c : Char) : String := String.ofList (List.replicate n c)
  let texts := (List.range 260).flatMap one ++ (["\u2028", "\u3000", "é", ""].flatMap fun c =>
    [c, "a" ++ c, "a" ++ c ++ "a"]) ++
    ([1, 2, 3, 59, 60, 61, 120, 121].flatMap fun n => [long n 'a', long n 'é'])
  #[vector (Json.mkObj [("texts", toJson texts), ("least", toJson [1, 2])])
    (toJson ([1, 2].map fun least => texts.map fun t => text t least 60))]

def withDigits (base : String) : String :=
  let b := codes base
  let d := if b.length = 9 then MoneyFleetLife.personDigits b else MoneyFleetLife.companyDigits b
  base ++ String.ofList (d.map Char.ofNat)

def documentCases : Array Json :=
  let right := ["529982247", "000000001", "111111111", "000000000", "999999999", "100000001", "123456789",
    "111111112"].map withDigits ++
    ["ZZBUYER00001", "ZZTEST000001", "000000000000", "000000000001", "112223330001", "ZZZZZZZZZZZZ",
     "0A0B0C000001"].map withDigits
  let near := right.flatMap fun s =>
    let l := s.toList
    let n := l.length
    let turn (i : Nat) : String := String.ofList
      (l.set i (if l.getD i '0' = '9' then '0' else Char.ofNat ((l.getD i '0').toNat + 1)))
    [turn (n - 1), turn (n - 2), turn 0, turn 5, String.ofList (l.drop 1), s ++ "0", " " ++ s,
     String.ofList (l.map Char.toLower)]
  let odd := ["", "529.982.247-25", "5299822472A", "\uFF15\uFF12998224725", "ZZ.BUY.ER0/0001-40", "zzbuyer0000140"]
  #[vector (Json.mkObj [("issuer", withDigits "ZZTEST000001"), ("documents", toJson (right ++ near ++ odd))])
    (toJson ((right ++ near ++ odd).map fun d => consumer d (withDigits "ZZTEST000001")))]

def priceCases : Array Json :=
  let list : List (Int × Int) := [(3000, 1000), (1, 9999999999), (1, 10000000000), (4096, 1),
    (1000000000, 999999999999),
    (1000000000, 1000000000000), (1000000000, 1), (999999999, 1), (999999999, 1000000000000), (1, 1), (7, 3), (6, 1),
    (8, 1), (1000, 2561),
    (1250, 2561), (333, 100), (0, 1), (-1, 1), (1, 0), (1, -1), (1000000001, 1), (1000, 1000000000001), (200000000, 1),
    (512000000, 7), (999, 999), (3, 2), (11, 5), (17, 9)] ++ [(64, 1), (128, 3), (1024, 5), (2048, 1), (8192, 3)]
  #[vector (toJson (list.map fun x => [x.1, x.2])) (toJson (list.map fun x => shown (unitPrice x.1 x.2)))]

def retail : Snap := { model := "65", buyer := "", buyerPlace := .none }

def snapshots : List Snap :=
  let base : Snap := {}
  let long (n : Nat) (c : Char) : String := String.ofList (List.replicate n c)
  [base, retail] ++
  -- The day, the declared scenario and the zone.
  (days.flatMap fun day => ["SIMPLES_RESALE_CASH_2026", "SIMPLES_RESALE_CASH_2027_PRE_RTC", "",
    "SIMPLES_RESALE_CASH_2027"].map
    fun id => { base with day := day, scenario := id }) ++
  [{ base with offset := 0 }, { base with offset := -10800 }, { base with offset := -14399 },
   { base with nano := 1 }] ++
  -- The number of the document and its code.
  ([-1, 0, 1, 889, 890] : List Int).map (fun n => { base with series := n }) ++
  ([-1, 0, 1, 999999999, 1000000000, 48261537] : List Int).map (fun n => { base with number := n }) ++
  (["01234567", "12345678", "23456789", "34567890", "45678901", "56789012", "67890123", "78901234", "89012345",
    "90123456",
      "00000000", "11111111", "99999999", "87654321", "00000007", "00000008", "1234567", "123456789", "1234567x",
      "12345679",
      "02345678"].map fun c => { base with code := c }) ++
  -- The issuer.
  [{ base with name := "" }, { base with name := "A" }, { base with name := long 60 'A' },
   { base with name := long 61 'A' },
    { base with issuer := "ZZTEST00000100" }, { base with issuer := "00000000000000" },
    { base with registration := "000000000" },
    { base with registration := "00000001" }, { base with registration := "0000000A1" }] ++
  (["00000000", "7889000", "788900000", "7889000a", "00000001"].map fun p => { base with place := { postal := p } }) ++
  [{ base with place := { street := "A" } }, { base with place := { number := "" } },
   { base with place := { district := "A" } }] ++
  -- The line.
  (["", "a", "A", "0", ".A", "A.", "A_-.9", "A B", long 40 'A', long 41 'A'].map fun k => { base with sku := k }) ++
  (["UN", "KG", "L", "M", "", "un", "M3"].map fun u => { base with unit := u }) ++
  (["", " a", "a", long 120 'a', long 121 'a', "é\u00AD"].map fun d => { base with description := d }) ++
  (["0", "1", "3", "8", "9", ""].map fun o => { base with origin := o }) ++
  (["26999999", "27000000", "27101259", "28000000", "00000000", "00000001", "9403300", "9403300a", ""].map
    fun n => { base with ncm := n }) ++
  [{ base with cest := "0100100" }, { base with quantity := 0 }, { base with quantity := 1000000000 },
    { base with quantity := 1000000001 }, { base with amount := 0 },
    { base with amount := 1000000000000, quantity := 1000000 },
    { base with amount := 1000000000001, quantity := 1000000 }, { base with quantity := 1, amount := 9999999999 },
    { base with quantity := 1, amount := 10000000000 }] ++
  -- The recipient.
  [{ base with buyer := "" }, { base with buyer := "ZZTEST00000101" }, { base with buyer := "ZZBUYER0000141" },
    { base with person := "52998224725" }, { base with buyer := "", person := "52998224725" },
    { base with buyerPlace := .none }, { base with buyerPlace := { district := "A" } }, { base with model := "NFSE" },
    { retail with model := "NFSE" }, { retail with buyerPlace := {} },
    { retail with buyerPlace := { Place.none with number := "1" } },
    { retail with person := "52998224725", buyer := "ZZBUYER0000140" }] ++
  (["", "52998224725", "52998224724", "11111111111", "ZZBUYER0000140", "ZZBUYER0000141",
    "ZZTEST00000101"].flatMap fun who =>
    ([1, 99999, 100000, 999999, 1000000] : List Int).map fun amount =>
      if who.length = 11 then { retail with person := who, amount := amount }
        else { retail with buyer := who, amount := amount })

def snapshotCases : Array Json := (snapshots.map fun s => vector s.json
  (Json.mkObj [("valid", s.valid), ("required", s.required s.amount), ("key", if s.valid then s.key else "")])).toArray

def Ask.json (a : Ask) : Json := Json.mkObj [("mine", a.mine), ("drafted", a.drafted), ("saved_model", a.savedModel),
  ("revisions", toJson [a.revisions.1, a.revisions.2.1, a.revisions.2.2]), ("declared", a.declared),
  ("edition", a.edition),
  ("listed", a.listed), ("city", a.city), ("today", a.today), ("clock", a.clock), ("document", a.document),
  ("sale", a.sale.json)]

def asks : List Ask :=
  let base : Ask := {}
  let shop : Ask := { savedModel := "65", sale := retail }
  let on (day : Nat) (scenario : String) : Snap := { base.sale with day := day, scenario := scenario }
  let names := ["SIMPLES_RESALE_CASH_2026", "SIMPLES_RESALE_CASH_2027_PRE_RTC"]
  [base, shop, { base with mine := false }, { base with drafted := false }, { base with savedModel := "65" },
    { base with sale := { base.sale with model := "NFSE" } }, { base with declared := false },
    { base with edition := false },
    { base with listed := false }, { base with city := "5103403" }] ++
  (([(0, 1, 1), (2, 1, 1), (1, 0, 1), (1, 2, 1), (1, 1, 0), (1, 1, 2), (9007199254740991, 1, 1),
    (9007199254740992, 1, 1)] :
    List (Int × Int × Int)).map fun r => { base with revisions := r }) ++
  -- The day before the table, inside it and after it, for a clock before and after it.
  ([20251231, 20260101, 20261231, 20270101, 20270228, 20270301].flatMap fun day => names.flatMap fun id =>
    [20250101, 20261230, 20300101].map fun today => { base with today := today, sale := on day id }) ++
  [{ base with clock := 86398 }, { base with today := 20261230 }, { base with sale := { base.sale with offset := 0 } },
    { base with sale := { on 20270301 "" with offset := 0 } },
    { base with sale := on 20270301 "", city := "5103403", listed := false },
    { base with sale := on 20270301 "", mine := false }, { base with sale := on 20270301 "", revisions := (2, 1, 1) },
    { base with sale := on 20270301 "", declared := false },
    { base with sale := { base.sale with sku := "a" }, mine := false },
    { base with mine := false, revisions := (2, 1, 1) }, { base with revisions := (2, 1, 1), declared := false },
    { base with sale := { base.sale with ncm := "27101259" } }, { base with sale := { base.sale with origin := "1" } },
    { base with sale := { base.sale with cest := "0100100" } }, { base with sale := { base.sale with buyer := "" } },
    { base with document := "52998224725" }, { base with document := "52998224725", mine := false },
    { shop with sale := { retail with buyer := "ZZBUYER0000140" } },
    { shop with sale := { retail with buyerPlace := {} } },
    { shop with sale := { retail with buyer := "ZZBUYER0000140" }, document := "52998224725" }] ++
  (["", "52998224725", "52998224724", "529982247", "529.982.247-25", "11111111111", "ZZBUYER0000140", "ZZBUYER0000141",
      "ZZTEST00000101"].flatMap fun d => ([1, 99999, 100000, 999999, 1000000] : List Int).map fun amount =>
    { shop with document := d, sale := { retail with amount := amount } }) ++
  [{ shop with document := "52998224724", sale := { retail with day := 20270301 } },
    { shop with sale := { retail with amount := 100000, unit := "X" } }]

def askCases : Array Json := (asks.map fun a => vector a.json (match a.snapshot with
  | .ok r => Json.arr #["", r.person, r.buyer]
  | .error e => Json.arr #[e.code, "", ""])).toArray

def vectors : List Vectors :=
  [⟨"fis3/scenario", ["B-BR-FIS-100"], scenarioCases⟩, ⟨"fis3/goods-text", ["B-BR-FIS-031"], textCases⟩,
    ⟨"fis3/consumer-document", ["B-BR-FIS-101"], documentCases⟩, ⟨"fis3/unit-price", ["B-BR-FIS-031"], priceCases⟩,
    ⟨"fis3/goods-snapshot", ["B-BR-FIS-031", "B-BR-FIS-100", "B-BR-FIS-101"], snapshotCases⟩,
    ⟨"fis3/goods-request", ["B-BR-FIS-031", "B-BR-FIS-100", "B-BR-FIS-101"], askCases⟩]

end Abastevo.Fis3Goods
