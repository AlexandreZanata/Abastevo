import Abastevo.Kernel.Contract

/-! The rehearsed service document (DPS), its four variants and its cancellation request
(`docs/enterprise/fiscal/nfse-signing.md`, `nfse-preview.md`, `nfse-variants.md`, `nfse-cancellation.md`).
Model of `dps.Snapshot`, `dps.Variant` and `dps.Cancellation`. Days are numbers `yyyymmdd`. -/

namespace Abastevo.Fis2Service

open Lean

/-! ### Fixed width codes -/

def digitChar (n : Nat) : Char := Char.ofNat (48 + n % 10)

/-- `%0wd` for a number that fits. -/
def pad : Nat → Nat → List Char
  | 0, _ => []
  | w + 1, n => pad w (n / 10) ++ [digitChar n]

theorem pad_length (w n : Nat) : (pad w n).length = w := by
  induction w generalizing n with
  | zero => rfl
  | succ w ih => simp [pad, ih]

theorem digitChar_injective (a b : Nat) (h : digitChar a = digitChar b) : a % 10 = b % 10 := by
  have : ∀ x y : Fin 10, Char.ofNat (48 + x.val) = Char.ofNat (48 + y.val) → x = y := by decide
  have := this ⟨a % 10, by omega⟩ ⟨b % 10, by omega⟩ h
  exact congrArg Fin.val this

theorem pad_injective (w a b : Nat) (ha : a < 10 ^ w) (hb : b < 10 ^ w) (h : pad w a = pad w b) : a = b := by
  induction w generalizing a b with
  | zero => simp at ha hb; omega
  | succ w ih =>
    simp only [pad] at h
    have := List.append_inj h (by simp [pad_length])
    have low := digitChar_injective a b (by simpa using this.2)
    have high := ih (a / 10) (b / 10) (by rw [Nat.pow_succ] at ha; omega) (by rw [Nat.pow_succ] at hb; omega) this.1
    omega

def isDigit (c : Char) : Bool := '0' ≤ c && c ≤ '9'

/-- `code`: exactly `w` digits, not all zero. -/
def code (s : String) (w : Nat) : Bool :=
  decide (s.toList.length = w) && s.toList.all isDigit && s.toList.any (· != '0')

/-! ### The person's number -/

/-- The check digit of a list of digits, with weights that end in 2. -/
def check (ds : List Nat) : Nat :=
  let rest := ((ds.zipIdx.map fun (d, i) => d * (ds.length + 1 - i)).sum) % 11
  if rest < 2 then 0 else 11 - rest

def cpf (ds : List Nat) : Bool :=
  decide (ds.length = 11) && ds.all (· < 10) && !ds.all (· == ds.headD 0) &&
    decide (ds[9]? = some (check (ds.take 9))) && decide (ds[10]? = some (check (ds.take 10)))

/-- The first nine digits leave one choice for the last two, so a wrong check digit is always refused. -/
@[rule "B-BR-FIS-265"]
theorem check_digits_are_determined (a b : List Nat) (ha : cpf a = true) (hb : cpf b = true)
    (h : a.take 9 = b.take 9) : a = b := by
  simp only [cpf, Bool.and_eq_true, decide_eq_true_eq] at ha hb
  have la := ha.1.1.1.1; have lb := hb.1.1.1.1
  have nine : a[9]? = b[9]? := by rw [ha.1.2, hb.1.2, h]
  have ten : a.take 10 = b.take 10 := by
    rw [List.take_add_one (i := 9) (l := a), List.take_add_one (i := 9) (l := b), h, nine]
  have last : a[10]? = b[10]? := by rw [ha.2, hb.2, ten]
  have all : a.take 11 = b.take 11 := by
    rw [List.take_add_one (i := 10) (l := a), List.take_add_one (i := 10) (l := b), ten, last]
  rwa [List.take_of_length_le (by omega), List.take_of_length_le (by omega)] at all

/-! ### The service and who buys it -/

/-- Company identifiers of the cases, by index. Index 0 is absent. -/
def companies : List String := ["", "ZZTEST00000101", "ZZBUYER0000140"]

def sorriso : String := "5107925"
def ordinaryProfile : String := "DOMESTIC_B2B_SIMPLIFIED"
def variantProfile : String := "DOMESTIC_SIMPLES_SERVICE_V1"

structure Service where
  profile : String
  regime : String
  issueCity : String
  providerCity : String
  serviceCity : String
  serviceCode : String
  /-- Real days. -/
  competence : Nat
  issuedDay : Nat
  series : Int
  number : Int
  gross : Int
  points : Option Int
  nbs : String
  rtc : Option (String × String × String)
  provider : Nat
  buyer : Nat
  buyerCity : String
  deriving Repr, DecidableEq

def maxValue : Int := 1000000000000
def rtcRequiredFrom : Nat := 20270301

/-- The operation, the situation and the classification, with the service code that they need. -/
def classified (s : Service) : Bool :=
  match s.rtc with
  | none => s.nbs == "" && decide (s.competence < rtcRequiredFrom)
  | some (operation, situation, classification) =>
    s.nbs != "" && code operation 6 && code classification 6 && situation.toList == classification.toList.take 3

/-- `service`: all checks but the profile name and who buys. -/
def Service.fits (s : Service) : Bool :=
  code s.serviceCode 6 && s.regime == "SIMPLES_ME_EPP" && s.issueCity == sorriso && s.providerCity == sorriso &&
    s.serviceCity == sorriso && s.serviceCode.toList.take 2 != ['9', '9'] &&
    decide (20261101 ≤ s.competence) && decide (s.competence ≤ s.issuedDay) && decide (s.issuedDay ≤ 20991231) &&
    decide (1 ≤ s.series) && decide (s.series ≤ 49999) && decide (1 ≤ s.number) &&
      decide (s.number ≤ 999999999999999) &&
    decide (1 ≤ s.gross) && decide (s.gross ≤ maxValue) &&
    (match s.points with | none => false | some p => decide (0 ≤ p) && decide (p ≤ 9999)) &&
    decide (s.provider ≠ 0) && code s.buyerCity 7 && (s.nbs == "" || code s.nbs 9) && classified s

def Service.companyBuys (s : Service) : Bool := decide (s.buyer ≠ 0) && decide (s.buyer ≠ s.provider)

/-- `Snapshot.Valid`: the only type that is signed and kept. -/
def Service.valid (s : Service) : Bool :=
  s.profile == ordinaryProfile && s.fits && s.buyerCity == sorriso && s.companyBuys

/-- `identifier`: the 45 characters of the document. -/
def identifier (company : List Char) (series number : Nat) : List Char :=
  "DPS51079252".toList ++ company ++ pad 5 series ++ pad 15 number

/-- The identifier has 45 characters and binds the establishment, the series and the number: two different
documents never share it. -/
@[rule "B-BR-FIS-NFS-004"]
theorem identifier_binds_the_document (a b : List Char) (s t n m : Nat) (ha : a.length = 14) (hb : b.length = 14)
    (hs : s ≤ 49999) (ht : t ≤ 49999) (hn : n ≤ 999999999999999) (hm : m ≤ 999999999999999) :
    (identifier a s n).length = 45 ∧ (identifier a s n = identifier b t m → a = b ∧ s = t ∧ n = m) := by
  constructor
  · simp [identifier, pad_length, ha]
  · intro h
    unfold identifier at h
    have h1 := List.append_inj' h (by simp [pad_length])
    have h2 := List.append_inj' h1.1 (by simp [pad_length])
    have h3 := List.append_inj' h2.1 (by rw [ha, hb])
    exact ⟨h3.2, pad_injective 5 s t (by omega) (by omega) h2.2, pad_injective 15 n m (by omega) (by omega) h1.2⟩

/-- Only the declared profile of a Simples company in Sorriso with a corporate buyer there is accepted. -/
@[rule "B-BR-FIS-NFS-004" "B-BR-FIS-027"]
theorem only_the_bounded_case (s : Service) (h : s.valid = true) :
    s.profile = ordinaryProfile ∧ s.regime = "SIMPLES_ME_EPP" ∧ s.issueCity = sorriso ∧ s.providerCity = sorriso ∧
      s.serviceCity = sorriso ∧ s.buyerCity = sorriso ∧ 20261101 ≤ s.competence ∧ s.competence ≤ s.issuedDay ∧
      0 < s.gross ∧ s.points ≠ none ∧ s.buyer ≠ 0 ∧ s.buyer ≠ s.provider := by
  simp only [Service.valid, Service.fits, Service.companyBuys, Bool.and_eq_true, decide_eq_true_eq, beq_iff_eq] at h
  refine ⟨h.1.1.1, ?_⟩
  obtain ⟨⟨⟨_, f⟩, city⟩, b1, b2⟩ := h
  obtain ⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨_, regime⟩, issue⟩, provider⟩, service⟩, _⟩, from_⟩, to⟩, _⟩, _⟩, _⟩, _⟩, _⟩, gross⟩, _⟩,
    points⟩, _⟩, _⟩, _⟩, _⟩ := f
  exact ⟨regime, issue, provider, service, city, from_, to, by omega, by intro e; simp [e] at points, b1, b2⟩

/-- From 1 March 2027 a service without the complete classification is refused. -/
@[rule "B-BR-FIS-104"]
theorem classification_is_required_from_march (s : Service) (h : s.valid = true) (d : 20270301 ≤ s.competence) :
    ∃ o c k, s.rtc = some (o, c, k) ∧ s.nbs ≠ "" ∧ code o 6 = true ∧ code k 6 = true ∧ c.toList = k.toList.take 3 := by
  simp only [Service.valid, Service.fits, Bool.and_eq_true] at h
  have c := h.1.1.2.2
  unfold classified at c
  split at c
  · have := of_decide_eq_true (Bool.and_eq_true_iff.mp c).2
    unfold rtcRequiredFrom at this
    omega
  · rename_i o t k e
    simp only [Bool.and_eq_true, bne_iff_ne, beq_iff_eq] at c
    exact ⟨o, t, k, e, c.1.1.1, c.1.1.2, c.1.2, c.2⟩

/-- A group with an operation, a situation or a classification is complete at any competence. -/
@[rule "B-BR-FIS-104"]
theorem classification_is_never_partial (s : Service) (h : s.valid = true) (o c k : String) (e : s.rtc = some (o, c,
  k)) :
    s.nbs ≠ "" ∧ code o 6 = true ∧ code k 6 = true ∧ c.toList = k.toList.take 3 := by
  simp only [Service.valid, Service.fits, Bool.and_eq_true] at h
  have g := h.1.1.2.2
  simp only [classified, e, Bool.and_eq_true, bne_iff_ne, beq_iff_eq] at g
  exact ⟨g.1.1.1, g.1.1.2, g.1.2, g.2⟩

/-- All four codes or none, and none only before 1 March 2027: the service code alone is refused too. -/
@[rule "B-BR-FIS-104"]
theorem all_four_codes_or_none (s : Service) (h : s.valid = true) :
    (s.nbs = "" ∧ s.rtc = none ∧ s.competence < 20270301) ∨ (s.nbs ≠ "" ∧ s.rtc ≠ none) := by
  cases e : s.rtc with
  | none =>
    simp only [Service.valid, Service.fits, Bool.and_eq_true] at h
    have g := h.1.1.2.2
    simp only [classified, e, Bool.and_eq_true, beq_iff_eq, decide_eq_true_eq] at g
    exact .inl ⟨g.1, rfl, g.2⟩
  | some r => exact .inr ⟨(classification_is_never_partial s h r.1 r.2.1 r.2.2 e).1, nofun⟩

/-- `MissingRTC`: what the refusal of an incomplete group names, in the order of the request. -/
def missing (competence : Nat) (nbs operation situation classification : String) : List String :=
  let names := [("nbs", nbs), ("operation", operation), ("cst", situation), ("classification", classification)].filterMap
    fun x => if x.2 = "" then some x.1 else none
  if names.length = 4 ∧ competence < rtcRequiredFrom then [] else names

/-- Nothing is named only for a complete group, or for an absent one before 1 March 2027. -/
@[rule "B-BR-FIS-104"]
theorem the_refusal_names_what_is_missing (d : Nat) (n o c k : String) :
    missing d n o c k = [] ↔
      (n ≠ "" ∧ o ≠ "" ∧ c ≠ "" ∧ k ≠ "") ∨ (n = "" ∧ o = "" ∧ c = "" ∧ k = "" ∧ d < 20270301) := by
  unfold missing rtcRequiredFrom
  by_cases hn : n = "" <;> by_cases ho : o = "" <;> by_cases hc : c = "" <;> by_cases hk : k = "" <;>
    simp [hn, ho, hc, hk]

/-! ### The four variants -/

structure Variant where
  service : Service
  /-- Empty when the buyer is a company. -/
  person : List Nat
  withheld : Int
  discount : Int
  deriving Repr

/-- Subitems whose tax place follows the buyer. -/
def followsTheBuyer : List (List Char) := ["0422", "0423", "0509", "1501", "1509", "1705"].map String.toList

/-- `Variant.Valid`. -/
def Variant.valid (v : Variant) : Bool :=
  let s := v.service
  let away := s.buyerCity ≠ sorriso
  if s.profile ≠ variantProfile ∨ s.fits = false ∨ v.discount < 0 ∨ s.gross ≤ v.discount then false
  else if v.person = [] ∧ ¬ away ∧ v.withheld = 0 ∧ v.discount = 0 then false
  else if v.person ≠ [] ∧ (s.buyer ≠ 0 ∨ cpf v.person = false) then false
  else if v.person = [] ∧ s.companyBuys = false then false
  else if away ∧ s.serviceCode.toList.take 4 ∈ followsTheBuyer then false
  else !decide (v.withheld ≠ 0 ∧ (v.person ≠ [] ∨ away ∨ v.withheld < 0 ∨ 500 < v.withheld))

def Variant.base (v : Variant) : Int := v.service.gross - v.discount

structure Accepted (v : Variant) : Prop where
  profile : v.service.profile = variantProfile
  fits : v.service.fits = true
  discount : 0 ≤ v.discount ∧ v.discount < v.service.gross
  changes : v.person ≠ [] ∨ v.service.buyerCity ≠ sorriso ∨ v.withheld ≠ 0 ∨ v.discount ≠ 0
  person : v.person ≠ [] → v.service.buyer = 0 ∧ cpf v.person = true
  company : v.person = [] → v.service.companyBuys = true
  place : v.service.buyerCity ≠ sorriso → v.service.serviceCode.toList.take 4 ∉ followsTheBuyer
  withheld : v.withheld ≠ 0 → v.person = [] ∧ v.service.buyerCity = sorriso ∧ 1 ≤ v.withheld ∧ v.withheld ≤ 500

theorem Variant.accepted (v : Variant) (h : v.valid = true) : Accepted v := by
  unfold Variant.valid at h
  simp only at h
  iterate 5 (split at h; (exact absurd h (by simp)))
  rename_i a b c d e
  simp only [Bool.not_eq_true', decide_eq_false_iff_not] at h
  simp only [not_or, not_and, Decidable.not_not, Int.not_lt, Int.not_le, Bool.not_eq_false] at a b c d e h
  refine ⟨a.1, a.2.1, ⟨a.2.2.1, a.2.2.2⟩, ?_, c, d, e, ?_⟩
  · rcases Decidable.em (v.person = []) with p | p
    · rcases Decidable.em (v.service.buyerCity = sorriso) with q | q
      · rcases Decidable.em (v.withheld = 0) with r | r
        · exact .inr (.inr (.inr (b p q r)))
        · exact .inr (.inr (.inl r))
      · exact .inr (.inl q)
    · exact .inl p
  · intro w
    have := h w
    exact ⟨this.1, this.2.1, by omega, by omega⟩

/-- A variant has its own profile, always changes something and is never the type that is signed and kept. -/
@[rule "B-BR-FIS-264"]
theorem variant_is_never_an_ordinary_service (v : Variant) (h : v.valid = true) :
    v.service.valid = false ∧ (v.person ≠ [] ∨ v.service.buyerCity ≠ sorriso ∨ v.withheld ≠ 0 ∨ v.discount ≠ 0) := by
  have a := v.accepted h
  refine ⟨?_, a.changes⟩
  have : (variantProfile == ordinaryProfile) = false := by decide
  simp [Service.valid, a.profile, this]

/-- Provider, places, regime and period stay the ones of the ordinary preview. -/
@[rule "B-BR-FIS-264"]
theorem variant_keeps_the_service (v : Variant) (h : v.valid = true)
    (home : v.service.buyerCity = sorriso) (company : v.person = []) :
    ({ v.service with profile := ordinaryProfile } : Service).valid = true := by
  have a := v.accepted h
  have f : ({ v.service with profile := ordinaryProfile } : Service).fits = true := a.fits
  have c : ({ v.service with profile := ordinaryProfile } : Service).companyBuys = true := a.company company
  have p : (ordinaryProfile == ordinaryProfile) = true := by decide
  have q : (v.service.buyerCity == sorriso) = true := by simp [home]
  show ((ordinaryProfile == ordinaryProfile) && _ && (v.service.buyerCity == sorriso) && _) = true
  rw [p, q, f, c]
  rfl

/-- The buyer is a person with valid digits or a company other than the provider, never both and never none. -/
@[rule "B-BR-FIS-265"]
theorem exactly_one_buyer (v : Variant) (h : v.valid = true) :
    v.person ≠ [] ∧ v.service.buyer = 0 ∧ cpf v.person = true ∨
      v.person = [] ∧ v.service.buyer ≠ 0 ∧ v.service.buyer ≠ v.service.provider := by
  have a := v.accepted h
  rcases Decidable.em (v.person = []) with p | p
  · have := a.company p
    simp only [Service.companyBuys, Bool.and_eq_true, decide_eq_true_eq] at this
    exact .inr ⟨p, this⟩
  · exact .inl ⟨p, a.person p⟩

/-- With a buyer elsewhere the service stays in Sorriso and is not one whose tax follows the buyer. -/
@[rule "B-BR-FIS-266"]
theorem buyer_elsewhere_keeps_the_place (v : Variant) (h : v.valid = true) (away : v.service.buyerCity ≠ sorriso) :
    v.service.serviceCity = sorriso ∧ v.service.serviceCode.toList.take 4 ∉ followsTheBuyer := by
  have a := v.accepted h
  have f := a.fits
  simp only [Service.fits, Bool.and_eq_true, beq_iff_eq] at f
  exact ⟨f.1.1.1.1.1.1.1.1.1.1.1.1.1.1.1.2, a.place away⟩

/-- Only a company in Sorriso withholds, at a rate from 0.01% to 5%. -/
@[rule "B-BR-FIS-267"]
theorem only_a_local_company_withholds (v : Variant) (h : v.valid = true) (w : v.withheld ≠ 0) :
    v.person = [] ∧ v.service.buyer ≠ 0 ∧ v.service.buyerCity = sorriso ∧ 1 ≤ v.withheld ∧ v.withheld ≤ 500 := by
  have a := v.accepted h
  have := a.withheld w
  have c := a.company this.1
  simp only [Service.companyBuys, Bool.and_eq_true, decide_eq_true_eq] at c
  exact ⟨this.1, c.1, this.2.1, this.2.2.1, this.2.2.2⟩

/-- The discount leaves at least one centavo, and the base and the discount give back the recorded amount. -/
@[rule "B-BR-FIS-268"]
theorem discount_leaves_a_base (v : Variant) (h : v.valid = true) :
    1 ≤ v.base ∧ v.base ≤ v.service.gross ∧ v.base + v.discount = v.service.gross := by
  have a := (v.accepted h).discount
  unfold Variant.base
  omega

/-! ### The cancellation request -/

structure Cancellation where
  key : String
  provider : Nat
  at_ : Int
  local_ : Bool
  reason : String
  text : String
  deriving Repr

def upper (c : Char) : Bool := 'A' ≤ c && c ≤ 'Z'

def printable (c : Char) : Bool :=
  let n := c.toNat
  decide (32 ≤ n) && decide (n ≤ 126) || decide (161 ≤ n) && decide (n ≤ 255) && n != 173

def wording (s : String) (low high : Nat) : Bool :=
  let l := s.toList
  l.all printable && l.head? != some ' ' && l.getLast? != some ' ' && decide (low ≤ l.length) &&
    decide (l.length ≤ high)

/-- The city, the generator and the registration type that open the key of this issuer. -/
def opening (company : List Char) : List Char := "510792522".toList ++ company

/-- The rest of the key: 22 digits, four digits or capital letters, one digit. -/
def ending (l : List Char) : Bool :=
  l.zipIdx.all fun (c, i) => isDigit c || (decide (22 ≤ i) && decide (i < 26) && upper c)

/-- `Cancellation.Valid`. -/
def Cancellation.valid (c : Cancellation) : Bool :=
  let company := (companies.getD c.provider "").toList
  decide (c.provider ≠ 0) && decide (c.key.toList.length = 50) && (opening company).isPrefixOf c.key.toList &&
    ending (c.key.toList.drop (opening company).length) && c.local_ && decide (1767240000 ≤ c.at_) &&
      decide (c.at_ < 4102459200) &&
    (c.reason == "1" || c.reason == "2" || c.reason == "9") && wording c.text 15 255

/-- A key belongs to one issuer: no request for another company is valid with it. -/
@[rule "B-BR-FIS-223"]
theorem key_belongs_to_one_issuer (a b : Cancellation) (ha : a.valid = true) (hb : b.valid = true) (h : a.key = b.key)
    (la : (companies.getD a.provider "").toList.length = 14) (lb : (companies.getD b.provider "").toList.length = 14) :
    (companies.getD a.provider "").toList = (companies.getD b.provider "").toList := by
  simp only [Cancellation.valid, Bool.and_eq_true, List.isPrefixOf_iff_prefix] at ha hb
  have pa := ha.1.1.1.1.1.1.2
  have pb := hb.1.1.1.1.1.1.2
  rw [h] at pa
  have same : (opening (companies.getD a.provider "").toList).length =
      (opening (companies.getD b.provider "").toList).length := by
    unfold opening
    rw [List.length_append, List.length_append, la, lb]
  have := List.prefix_of_prefix_length_le pa pb (Nat.le_of_eq same)
  exact List.append_cancel_left (List.IsPrefix.eq_of_length this same)

/-- The request names one of the three reasons and a text of 15 to 255 characters, as it was given. -/
@[rule "B-BR-FIS-223"]
theorem reason_and_text_are_bounded (c : Cancellation) (h : c.valid = true) :
    (c.reason = "1" ∨ c.reason = "2" ∨ c.reason = "9") ∧ 15 ≤ c.text.toList.length ∧ c.text.toList.length ≤ 255 := by
  simp only [Cancellation.valid, wording, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq, beq_iff_eq] at h
  exact ⟨by rcases h.1.2 with (a | a) | a <;> simp [a], h.2.1.2, h.2.2⟩

/-! ### Cases for the code -/

def sample : Service :=
  { profile := ordinaryProfile, regime := "SIMPLES_ME_EPP", issueCity := sorriso, providerCity := sorriso,
    serviceCity := sorriso
    serviceCode := "010101", competence := 20261101, issuedDay := 20261101, series := 1, number := 7, gross := 12345
    points := some 0, nbs := "", rtc := none, provider := 1, buyer := 2, buyerCity := sorriso }

def dayText (d : Nat) : String :=
  String.ofList (pad 4 (d / 10000) ++ ['-'] ++ pad 2 (d / 100 % 100) ++ ['-'] ++ pad 2 (d % 100))

def Service.json (s : Service) : List (String × Json) :=
  [("profile", s.profile), ("regime", s.regime), ("issueCity", s.issueCity), ("providerCity", s.providerCity),
   ("serviceCity", s.serviceCity), ("serviceCode", s.serviceCode), ("competence", dayText s.competence),
   ("issuedDay", dayText s.issuedDay), ("series", s.series), ("number", s.number), ("gross", s.gross),
   ("points", match s.points with | some p => (p : Json) | none => Json.null), ("nbs", s.nbs),
   ("rtc", match s.rtc with | some (o, c, k) => Json.arr #[o, c, k] | none => Json.null),
   ("provider", companies.getD s.provider ""), ("buyer", companies.getD s.buyer ""), ("buyerCity", s.buyerCity)]

def Service.id (s : Service) : String :=
  String.ofList (identifier (companies.getD s.provider "").toList s.series.toNat s.number.toNat)

def serviceCases : Array Json :=
  let s := sample
  let full : Option (String × String × String) := some ("010101", "000", "000001")
  let later := { s with issuedDay := 20271101 }
  let cases : List Service :=
    [s, { s with profile := "" }, { s with profile := variantProfile }, { s with regime := "MEI" },
      { s with regime := "OTHER" },
     { s with regime := "UNKNOWN" }, { s with regime := "" }, { s with issueCity := "5107924" },
       { s with providerCity := "5107924" },
     { s with serviceCity := "5107924" }, { s with buyerCity := "5107924" }, { s with buyerCity := "" },
     { s with issueCity := "5107924", providerCity := "5107924", serviceCity := "5107924", buyerCity := "5107924" },
     { s with provider := 2, buyer := 1 }, { s with provider := 0 }, { s with buyer := 0 }, { s with buyer := 1 },
     { s with provider := 2 }] ++
    (["000000", "990301", "980101", "099001", "10101", "0101012", "01010x",
      "000001"].map fun c => { s with serviceCode := c }) ++
    ([(20261031, 20261101), (20261101, 20261102), (20261102, 20261101), (20261130, 20261130), (20991231, 20991231),
      (20261231, 20271101)].map fun (a, b) => { s with competence := a, issuedDay := b }) ++
    (([-1, 0, 1, 2, 10, 99, 4999, 49999, 50000] : List Int).map fun n => { s with series := n }) ++
    (([-1, 0, 1, 10, 12345, 999999999999999, 1000000000000000] : List Int).map fun n => { s with number := n }) ++
    (([-1, 0, 1, maxValue, maxValue + 1] : List Int).map fun n => { s with gross := n }) ++
    ((none :: ([-1, 0, 1, 9999, 10000] : List Int).map some).map fun p => { s with points := p }) ++
    -- The window of the classification group.
    ([20261231, 20270101, 20270228, 20270301, 20271031].flatMap fun d =>
      [{ later with competence := d }, { later with competence := d, nbs := "123456789" },
       { later with competence := d, rtc := full }, { later with competence := d, nbs := "123456789", rtc := full }]) ++
    ([("", "000", "000001"), ("010101", "", "000001"), ("010101", "000", ""), ("000000", "000", "000001"),
      ("10101", "000", "000001"), ("010101", "000", "000000"), ("010101", "001", "000001"), ("010101", "00x", "00x001"),
      ("010101", "000", "00001"), ("050101", "200", "200034")].map fun r =>
        { later with nbs := "123456789", rtc := some r }) ++
    (["000000000", "12345678", "1234567890", "12345678x", "000000001"].map fun n =>
        { later with nbs := n, rtc := full })
  -- A complete classification at the last series and number.
  let top := { later with series := 49999, number := 999999999999999, nbs := "123456789", rtc := full }
  ((cases ++ [{ top with provider := 2, buyer := 1 }]).map
    fun (s : Service) => vector (Json.mkObj s.json) (if s.valid then s.id else "")).toArray

def missingCases : Array Json :=
  let codes : List (String × String × String × String) :=
    ["", "120012000"].flatMap fun n => ["", "050101"].flatMap fun o => ["", "000"].flatMap fun c =>
      ["", "000001"].map fun k => (n, o, c, k)
  ([20261101, 20270101, 20270228, 20270301, 20280101].flatMap fun d => codes.map fun (n, o, c, k) =>
    vector (Json.mkObj [("competence", dayText d), ("nbs", n), ("operation", o), ("cst", c), ("classification", k)])
      (toJson (missing d n o c k))).toArray

def Variant.json (v : Variant) : Json :=
  Json.mkObj (v.service.json ++ [("person", (String.ofList (v.person.map digitChar) : Json)),
    ("withheld", (v.withheld : Json)),
    ("discount", (v.discount : Json))])

def personDigits (nine : List Nat) : List Nat :=
  let ten := nine ++ [check nine]
  ten ++ [check ten]

def variantCases : Array Json :=
  let v : Variant := { service := { sample with profile := variantProfile }, person := [], withheld := 0
                       discount := 0 }
  let someone := personDigits [1, 2, 3, 4, 5, 6, 7, 8, 9]
  let p : Variant := { v with service := { v.service with buyer := 0 }, person := someone }
  let on (v : Variant) (f : Service → Service) : Variant := { v with service := f v.service }
  let away (v : Variant) : Variant := on v fun s => { s with buyerCity := "3550308" }
  let answer (v : Variant) : Json :=
    vector v.json (Json.mkObj [("id", if v.valid then v.service.id else ""), ("base", if v.valid then v.base else 0)])
  ([v, p, on p fun s => { s with buyer := 2 }, on v fun s => { s with buyer := 0 },
    { on v fun s => { s with buyer := 0 } with discount := 1 },
    { on v fun s => { s with buyer := 1 } with discount := 1 }, away v, away p,
      on p fun s => { s with serviceCity := "3550308" },
    { p with withheld := 200 }, { away v with withheld := 200 }, { v with withheld := 201, discount := 345 },
    { away v with discount := 345 }, { p with discount := 345 }, { away p with discount := 12344 },
    on p fun s => { s with profile := ordinaryProfile }, on p fun s => { s with profile := "" },
      on p fun s => { s with competence := 20261031 },
    on p fun s => { s with competence := 20270301, issuedDay := 20270301 },
    on p fun s => { s with competence := 20270301, issuedDay := 20270301, nbs := "123456789", rtc := some ("010101",
      "000", "000001") },
    on (away p) fun s => { s with buyerCity := "" }, on p fun s => { s with buyerCity := "0000000" },
      on p fun s => { s with buyerCity := "355030" },
    on p fun s => { s with series := 0 }, on p fun s => { s with series := 49999, number := 999999999999999 }] ++
   (([-1, 0, 1, 200, 499, 500, 501] : List Int).map fun w => { v with withheld := w }) ++
   (([-1, 0, 1, 345, 12344, 12345, 12346] : List Int).map fun d => { v with discount := d }) ++
   (([0, 1] : List Int).map fun d => on { v with discount := d } fun s => { s with gross := 1 }) ++
   (["042201", "042301", "050901", "150101", "150901", "170501", "042401", "042101", "050801", "150201", "170401",
     "170601"].flatMap
     fun c => [on (away v) fun s => { s with serviceCode := c }, on p fun s => { s with serviceCode := c },
       on (away p) fun s => { s with serviceCode := c }]) ++
   -- Check digits: a valid number, each wrong last digit, other lengths and equal digits.
   ((List.range 10).map fun d => { p with person := someone.take 10 ++ [d] }) ++
   ((List.range 10).map fun d => { p with person := someone.take 9 ++ [d, 9] }) ++
   ([[0, 0, 0, 0, 0, 0, 0, 0, 1], [1, 0, 0, 0, 0, 0, 0, 0, 0], [0, 0, 0, 0, 0, 0, 0, 1, 9], [5, 2, 9, 9, 8, 2, 2, 4,
     7]].map
     fun n => { p with person := personDigits n }) ++
   ([someone.take 10, someone ++ [0], List.replicate 11 0, List.replicate 11 1,
     List.replicate 11 9].map fun n => { p with person := n })
  ).map answer |>.toArray

def cancellationCases : Array Json :=
  let own := "510792522ZZTEST00000101"
  let good := own ++ "2612000000000000071234AB120"
  let rest (n : Nat) : String := String.ofList (good.toList.drop n)
  let c : Cancellation := { key := good, provider := 1, at_ := 1797951600, local_ := true, reason := "1"
                            text := "Synthetic issue error" }
  let answer (c : Cancellation) : Json :=
    vector (Json.mkObj [("key", c.key), ("provider", companies.getD c.provider ""), ("at", c.at_), ("local",
      c.local_), ("reason", c.reason),
      ("text", c.text)]) c.valid
  ([c, { c with provider := 2 }, { c with provider := 0 }, { c with local_ := false },
    { c with key := "510792522ZZBUYER0000140" ++ "2612000000000000071234AB120" },
    { c with key := "510792522ZZBUYER0000140" ++ "2612000000000000071234AB120", provider := 2 }] ++
   (["", rest 1, good ++ "0", "510792412" ++ rest 9, "510792512" ++ rest 9, "510792521" ++ rest 9,
     "355030822" ++ rest 9, own ++ "2612000000000000071234AB12A", own ++ "261200000000000007123AAB120", own ++
       "A612000000000000071234AB120",
     own ++ "2612000000000000071234ab120", own ++ "261200000000000007123412340", own ++ "2612000000000000071234ABCD0",
     own ++ "261200000000000007123 AB120"].map fun k => { c with key := k }) ++
   (["", "0", "1", "2", "3", "9", "01"].map fun r => { c with reason := r }) ++
   (([1767239999, 1767240000, 4102459199, 4102459200] : List Int).map fun t => { c with at_ := t }) ++
   (["", "Fourteen chars", "Fifteen letters", String.ofList (List.replicate 255 'a'),
     String.ofList (List.replicate 256 'a'),
     String.ofList (List.replicate 255 'ç'), " Leading space is refused", "Trailing space is refused ",
       "One\nmore line is refused",
     "Beyond Latin-1 is refused €", "Operação desfeita ñ"].map fun x => { c with text := x })).map answer |>.toArray

def vectors : List Vectors :=
  [ ⟨"fis2/dps-service", ["B-BR-FIS-027", "B-BR-FIS-104", "B-BR-FIS-NFS-004"], serviceCases⟩,
    ⟨"fis2/dps-missing", ["B-BR-FIS-104"], missingCases⟩,
    ⟨"fis2/dps-variant", ["B-BR-FIS-264", "B-BR-FIS-265", "B-BR-FIS-266", "B-BR-FIS-267", "B-BR-FIS-268"],
      variantCases⟩,
    ⟨"fis2/nfse-cancellation", ["B-BR-FIS-223"], cancellationCases⟩ ]

end Abastevo.Fis2Service
