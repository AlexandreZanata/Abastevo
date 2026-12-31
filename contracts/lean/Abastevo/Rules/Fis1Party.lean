import Abastevo.Kernel.Contract

/-! Fiscal customers and suppliers: content, mask and agreement with a preview (`docs/enterprise/fiscal/parties.md`;
`domain/party/party.go` and `application/parties.go`). Revisions, erasure and the freeze live in the database. -/

namespace Abastevo.Fis1Party

open Lean

abbrev digit (c : Char) : Prop := 48 ≤ c.toNat ∧ c.toNat ≤ 57
abbrev printable (c : Char) : Prop := (32 ≤ c.toNat ∧ c.toNat ≤ 126) ∨ (161 ≤ c.toNat ∧ c.toNat ≤ 255 ∧ c.toNat ≠ 173)

/-- Printable Latin-1 without outer spaces, between two lengths. -/
abbrev text (s : List Char) (least most : Nat) : Prop :=
  (∀ c ∈ s, printable c) ∧ s.head? ≠ some ' ' ∧ s.getLast? ≠ some ' ' ∧ least ≤ s.length ∧ s.length ≤ most

abbrev digits (s : List Char) (n : Nat) : Prop := s.length = n ∧ ∀ c ∈ s, digit c

/-! ### CPF and CNPJ -/

/-- A letter of the alphanumeric CNPJ counts as its ASCII code minus 48. -/
def value (c : Char) : Nat := c.toNat - 48

/-- The digits of a text, each with its weight: `first`, `first - 1` and so on. -/
def weighted : Nat → List Char → Nat
  | _, [] => 0
  | w, c :: rest => value c * w + weighted (w - 1) rest

def cpf (s : List Char) : Bool :=
  decide (digits s 11) && decide (∃ c ∈ s, s.head? ≠ some c) &&
    decide (value (s.getD 9 '0') = weighted 10 (s.take 9) * 10 % 11 % 10) &&
    decide (value (s.getD 10 '0') = weighted 11 (s.take 10) * 10 % 11 % 10)

def check (sum : Nat) : Nat := if sum % 11 < 2 then 0 else 11 - sum % 11

/-- The twelve signs of the base run through the weights 5..2 and 9..2, then one place more with the first check. -/
def cnpj (s : List Char) : Bool :=
  let base := s.take 12
  let one := check (weighted 5 (base.take 4) + weighted 9 (base.drop 4))
  let two := check (weighted 6 (base.take 5) + weighted 9 (base.drop 5 ++ [Char.ofNat (48 + one)]))
  decide (s.length = 14) && decide (∀ c ∈ base, digit c ∨ (65 ≤ c.toNat ∧ c.toNat ≤ 90)) &&
    decide (∃ c ∈ s, c ≠ '0') && decide (s.drop 12 = [Char.ofNat (48 + one), Char.ofNat (48 + two)])

inductive Document | person | company
  deriving DecidableEq, Repr

/-- `DocumentKind`. -/
def kind (s : List Char) : Option Document := if cpf s then some .person else if cnpj s then some .company else none

def Document.code : Option Document → String | none => "" | some .person => "CPF" | some .company => "CNPJ"

/-- `Mask`: what a list shows. -/
def mask (s : List Char) : List Char := if kind s = some .person then "***.***.***-".toList ++ s.drop 9 else s

/-- The list shows the last two digits of a CPF and nothing else of it: two people with the same two digits look equal,
whatever the other nine digits are. -/
@[rule "B-BR-FIS-235"]
theorem a_list_shows_two_digits_of_a_person (a b : List Char) (ha : kind a = some .person) (hb : kind b = some .person)
    (same : a.drop 9 = b.drop 9) : mask a = mask b ∧ (mask a).take 12 = "***.***.***-".toList ∧
        (mask a).length = 14 := by
  have len : a.length = 11 := by
    unfold kind at ha
    split at ha
    · rename_i h; simp only [cpf, Bool.and_eq_true, decide_eq_true_eq] at h; exact h.1.1.1.1
    · split at ha <;> simp at ha
  refine ⟨by simp [mask, ha, hb, same], ?_, ?_⟩
  · simp only [mask, ha, ite_true]; rfl
  · simp only [mask, ha, ite_true, List.length_append, List.length_drop, len]; rfl

/-! ### Content of one revision (B-BR-FIS-230) -/

structure Party where
  role : String
  name : List Char
  document : List Char := []
  indicator : String := "9"
  registration : List Char := []
  street : List Char := []
  number : List Char := []
  complement : List Char := []
  district : List Char := []
  postal : List Char := []
  city : List Char := []
  supplier : List Char := []
  deriving DecidableEq, Repr

def states : List String := ["11", "12", "13", "14", "15", "16", "17", "21", "22", "23", "24", "25", "26", "27", "28",
  "29", "31", "32", "33", "35", "41", "42", "43", "50", "51", "52", "53"]

abbrev Party.supplies (p : Party) : Prop := p.role = "SUPPLIER" ∨ p.role = "BOTH"
abbrev roleOk (r : String) : Prop := r = "CUSTOMER" ∨ r = "SUPPLIER" ∨ r = "BOTH"
abbrev registered (s : List Char) : Prop := 2 ≤ s.length ∧ s.length ≤ 14 ∧ ∀ c ∈ s, digit c
abbrev cityOk (s : List Char) : Prop := digits s 7 ∧ states.contains (String.ofList (s.take 2)) = true

abbrev Party.registrationOk (p : Party) : Prop :=
  (p.indicator = "1" ∧ registered p.registration) ∨ (p.indicator = "2" ∧ p.registration = []) ∨
    (p.indicator = "9" ∧ (p.registration = [] ∨ registered p.registration))

abbrev Party.addressOk (p : Party) : Prop :=
  if p.street = [] then p.number = [] ∧ p.complement = [] ∧ p.district = [] ∧ p.postal = []
  else p.city ≠ [] ∧ text p.street 2 60 ∧ text p.number 1 60 ∧ text p.district 2 60 ∧
    (p.complement = [] ∨ text p.complement 1 60) ∧ digits p.postal 8 ∧ p.postal ≠ "00000000".toList

/-- `Party.Valid`, in the order of the code. -/
def Party.valid (p : Party) : Bool :=
  if ¬roleOk p.role ∨ ¬text p.name 2 160 ∨ (p.document ≠ [] ∧ kind p.document = none) ∨
      (p.supplier ≠ [] ∧ ¬p.supplies) ∨ (p.city ≠ [] ∧ ¬cityOk p.city) then false
  else if ¬p.registrationOk then false
  else decide p.addressOk

/-- The two steps of the code as one sentence, for any seven conditions. -/
theorem gate {R N D K S S' C C' G A : Prop} [Decidable R] [Decidable N] [Decidable D] [Decidable K] [Decidable S]
    [Decidable S'] [Decidable C] [Decidable C'] [Decidable G] [Decidable A] :
    (if ¬R ∨ ¬N ∨ (D ∧ K) ∨ (S ∧ ¬S') ∨ (C ∧ ¬C') then false else if ¬G then false else decide A) = true ↔
      R ∧ N ∧ (D → ¬K) ∧ (S → S') ∧ (C → C') ∧ G ∧ A := by
  split
  · rename_i h
    simp only [Bool.false_eq_true, false_iff]
    rintro ⟨a, b, c, d, e, _⟩
    rcases h with h | h | h | h | h
    · exact h a
    · exact h b
    · exact c h.1 h.2
    · exact h.2 (d h.1)
    · exact h.2 (e h.1)
  · rename_i h
    simp only [not_or, Classical.not_not, not_and] at h
    by_cases g : G
    · simp only [g, not_true_eq_false, ite_false, decide_eq_true_eq, true_and]
      exact ⟨fun a => ⟨h.1, h.2.1, h.2.2.1, h.2.2.2.1, h.2.2.2.2, a⟩, fun x => x.2.2.2.2.2⟩
    · simp [g]

theorem valid_iff (p : Party) : p.valid = true ↔
    roleOk p.role ∧ text p.name 2 160 ∧ (p.document ≠ [] → ¬kind p.document = none) ∧ (p.supplier ≠ [] → p.supplies) ∧
      (p.city ≠ [] → cityOk p.city) ∧ p.registrationOk ∧ p.addressOk := gate

/-- A role and a name are enough: a company that needs nothing else records nothing else, and without them there is no
party. -/
@[rule "B-BR-FIS-230"]
theorem a_role_and_a_name_are_enough (role : String) (name : List Char) :
    ({ role := role, name := name } : Party).valid = true ↔
      (role = "CUSTOMER" ∨ role = "SUPPLIER" ∨ role = "BOTH") ∧ text name 2 160 := by
  rw [valid_iff]
  simp [Party.registrationOk, Party.addressOk]

/-- Whatever else is recorded has the written shape: a document is a CPF or a CNPJ with right check digits,
    a contributor
has a registration and an exempt party has none, a supplier link needs a role that supplies, and a city has seven digits
of a known state. -/
@[rule "B-BR-FIS-230"]
theorem what_is_recorded_has_its_shape (p : Party) (h : p.valid = true) :
    (p.document ≠ [] → cpf p.document = true ∨ cnpj p.document = true) ∧
        (p.indicator = "1" → registered p.registration) ∧
      (p.indicator = "2" → p.registration = []) ∧ (p.supplier ≠ [] → p.role ≠ "CUSTOMER") ∧
      (p.city ≠ [] → cityOk p.city) := by
  obtain ⟨_, _, doc, sup, city, reg, _⟩ := (valid_iff p).1 h
  refine ⟨fun k => ?_, fun k => ?_, fun k => ?_, fun k => ?_, city⟩
  · have := doc k
    unfold kind at this
    split at this
    · rename_i x; exact .inl x
    · split at this
      · rename_i x; exact .inr x
      · exact absurd rfl this
  · rcases reg with r | r | r <;> simp [k] at r; exact r
  · rcases reg with r | r | r <;> simp [k] at r; exact r
  · rcases sup k with s | s <;> simp [s]

/-- An address is recorded whole or not at all, and never without its city. -/
@[rule "B-BR-FIS-230"]
theorem an_address_is_whole_or_absent (p : Party) (h : p.valid = true) :
    (p.street = [] ∧ p.number = [] ∧ p.district = [] ∧ p.postal = [] ∧ p.complement = []) ∨
      (p.street ≠ [] ∧ p.number ≠ [] ∧ p.district ≠ [] ∧ p.postal ≠ [] ∧ p.city ≠ []) := by
  obtain ⟨_, _, _, _, _, _, a⟩ := (valid_iff p).1 h
  simp only [Party.addressOk] at a
  split at a
  · rename_i s; exact .inl ⟨s, a.1, a.2.2.1, a.2.2.2, a.2.1⟩
  · rename_i s
    refine .inr ⟨s, ?_, ?_, ?_, a.1⟩
    · intro e; have := a.2.2.1.2.2.2.1; simp [e] at this
    · intro e; have := a.2.2.2.1.2.2.2.1; simp [e] at this
    · intro e; have := a.2.2.2.2.2.1.1; simp [e] at this

/-! ### Agreement with a preview (B-BR-FIS-234) -/

/-- The buyer that the member typed in a preview. A model 65 note only has the document. -/
structure Buyer where
  document : List Char := []
  /-- The CPF field of a service variant. -/
  person : List Char := []
  name : List Char := []
  city : List Char := []
  postal : List Char := []
  street : List Char := []
  number : List Char := []
  district : List Char := []
  deriving DecidableEq, Repr

inductive Choice | none | erased | frozen (p : Party)
  deriving DecidableEq, Repr

inductive Answer | agrees | erased | differs
  deriving DecidableEq, Repr

def agree (c : Choice) (same : Party → Bool) : Answer :=
  match c with
  | .none => .agrees
  | .erased => .erased
  | .frozen p => if same p then .agrees else .differs

def sorriso : List Char := "5107925".toList

abbrev Buyer.address (b : Buyer) (p : Party) : Prop :=
  b.postal = p.postal ∧ b.street = p.street ∧ b.number = p.number ∧ b.district = p.district ∧ p.complement = []

/-- `AgreesGoods` and `AgreesService`. -/
def preview (model : String) (c : Choice) (b : Buyer) : Answer :=
  if model = "65" then agree c fun p => decide (b.document = p.document)
  else if model = "NFSE" then agree c fun p =>
    (decide (b.person = []) || decide (b.document = [])) &&
      decide ((if b.person = [] then b.document else b.person) = p.document ∧ b.name = p.name ∧ b.city = p.city ∧
          b.address p)
  else agree c fun p => decide (b.document = p.document ∧ b.address p ∧ p.city = sorriso ∧ p.indicator = "9")

/-- A draft without a choice has nothing to compare, and a choice whose party was erased never agrees. -/
@[rule "B-BR-FIS-234"]
theorem without_a_choice_nothing_is_compared (model : String) (b : Buyer) :
    preview model .none b = .agrees ∧ preview model .erased b = .erased := by
  unfold preview; repeat' split
  all_goals simp [agree]

/-- A preview goes on only when the typed document is the frozen one, whatever the model. -/
@[rule "B-BR-FIS-234"]
theorem the_document_is_always_compared (model : String) (p : Party) (b : Buyer)
    (h : preview model (.frozen p) b = .agrees) : b.document = p.document ∨
        (b.document = [] ∧ b.person = p.document) := by
  unfold preview agree at h
  repeat' split at h
  all_goals simp_all

/-- Outside model 65, every field of the address that the document would carry is equal to the frozen one, and a
complement, which these previews cannot write, is refused instead of dropped. -/
@[rule "B-BR-FIS-234"]
theorem a_difference_in_the_address_refuses (model : String) (p : Party) (b : Buyer) (other : model ≠ "65")
    (h : preview model (.frozen p) b = .agrees) :
    b.postal = p.postal ∧ b.street = p.street ∧ b.number = p.number ∧ b.district = p.district ∧ p.complement = [] ∧
      (model = "NFSE" → b.name = p.name ∧ b.city = p.city) ∧ (model ≠ "NFSE" → p.city = sorriso ∧
          p.indicator = "9") := by
  unfold preview agree at h
  repeat' split at h
  all_goals simp_all

/-! ### Cases for the code -/

def str (s : List Char) : String := String.ofList s

def partyJson (p : Party) : Json := Json.mkObj [("role", p.role), ("name", str p.name), ("document", str p.document),
  ("ie_indicator", p.indicator), ("state_registration", str p.registration), ("street", str p.street),
  ("street_number", str p.number), ("complement", str p.complement), ("district", str p.district),
  ("postal_code", str p.postal), ("municipality_code", str p.city), ("supplier_id", str p.supplier)]

/-- Synthetic numbers made from their base. -/
def cpfOf (base : String) : List Char :=
  let one := base.toList ++ [Char.ofNat (48 + weighted 10 base.toList * 10 % 11 % 10)]
  one ++ [Char.ofNat (48 + weighted 11 one * 10 % 11 % 10)]

def cnpjOf (base : String) : List Char :=
  let b := base.toList
  let one := check (weighted 5 (b.take 4) + weighted 9 (b.drop 4))
  let two := check (weighted 6 (b.take 5) + weighted 9 (b.drop 5 ++ [Char.ofNat (48 + one)]))
  b ++ [Char.ofNat (48 + one), Char.ofNat (48 + two)]

/-- The same text with one sign moved to the next. -/
def turned (s : List Char) (i : Nat) : List Char :=
  s.set i (if s.getD i '0' = '9' then '0' else Char.ofNat ((s.getD i '0').toNat + 1))

def documentCases : List Json :=
  let one (s : List Char) : Json := vector (str s) (Json.mkObj [("kind", Document.code (kind s)),
      ("mask", str (mask s))])
  let person := cpfOf "987654321"
  let company := cnpjOf "112223330001"
  let letters := cnpjOf "12ABC34501DE"
  let people := ["000000001", "123456789", "100000000", "000000010", "555555550", "111111112", "000000000",
      "111111111", "999999999"]
  let companies := ["000000000001", "112223330002", "AAAAAAAAAAAA", "ZZZZZZZZZZZZ", "000000000000", "0000000000Z0"]
  (["", "1", "00000000000", "11111111111", "00000000000000", "abcdefghijk", "12ABC34501de35"].map (·.toList)).map one ++
  people.map (fun b => one (cpfOf b)) ++ companies.map (fun b => one (cnpjOf b)) ++
      [person, company, letters].map one ++
  (List.range 11).map (fun i => one (turned person i)) ++ (List.range 14).map (fun i => one (turned company i)) ++
  (List.range 14).map (fun i => one (turned letters i)) ++
  [person.drop 1, person ++ ['0'], person.set 0 'A', company.drop 1, company ++ ['0'], letters.map Char.toLower,
      company.set 0 '.',
    ' ' :: person.drop 1, letters.set 3 ' '].map one

def full : Party :=
  { role := "BOTH", name := "Synthetic Buyer".toList, document := cnpjOf "112223330001", indicator := "9",
    street := "Example Street".toList, number := "10".toList, district := "Centre".toList,
    postal := "78890000".toList, city := sorriso }

def long (n : Nat) : List Char := List.replicate n 'x'

def contentCases : List Json :=
  let one (p : Party) : Json := vector (partyJson p) p.valid
  let bare : Party := { role := "CUSTOMER", name := "Synthetic Buyer".toList }
  let id := "20000000-0000-4000-8000-000000000001".toList
  let texts : List (List Char) := [[], long 1, long 2, long 60, long 61, " x".toList, "x ".toList, "a b".toList,
      "Praça".toList,
    ['a', Char.ofNat 10], ['a', Char.ofNat 127], ['a', Char.ofNat 160], ['a', Char.ofNat 161], ['a', Char.ofNat 173],
        ['a', Char.ofNat 255],
    ['a', Char.ofNat 256], ['a', Char.ofNat 126], List.replicate 60 (Char.ofNat 231),
        List.replicate 61 (Char.ofNat 231)]
  let withRole (r : String) : List Party := [{ bare with role := r }, { bare with role := r, supplier := id }]
  (["CUSTOMER", "SUPPLIER", "BOTH", "", "customer", "OTHER"].flatMap withRole).map one ++
  (texts ++ [long 160, long 161]).map (fun t => one { bare with name := t }) ++
  (["1", "2", "9", "", "3"].flatMap fun i =>
    ([[], "1".toList, "12".toList, List.replicate 14 '1', List.replicate 15 '1',
        "1A".toList] : List (List Char)).map fun r =>
      one { bare with indicator := i, registration := r }) ++
  ([full, { full with document := [] }, { full with document := cpfOf "123456789" },
      { full with document := turned full.document 13 }] : List Party).map one ++
  texts.flatMap (fun t => [one { full with street := t }, one { full with number := t },
      one { full with district := t }, one { full with complement := t }]) ++
  (["", "78890000", "00000000", "7889000", "788900000", "7889000A",
      "00000001"] : List String).map (fun s => one { full with postal := s.toList }) ++
  (["", "5107925", "510792", "51079250", "5107A25", "1012345", "9912345", "5312345", "1112345"] : List String).flatMap
    (fun s => [one { full with city := s.toList }, one { bare with city := s.toList }]) ++
  ([{ bare with number := "1".toList }, { bare with complement := "a".toList }, { bare with district := "ab".toList },
      { bare with postal := "78890000".toList }] : List Party).map one

def agreeCases : List Json :=
  let answer (a : Answer) : String := match a with | .agrees => "" | .erased => "ERASED" | .differs => "DIFFERS"
  let one (model : String) (c : Choice) (b : Buyer) : Json :=
    vector (Json.mkObj [("model", model), ("choice",
        match c with | .none => "NONE" | .erased => "ERASED" | .frozen _ => "FROZEN"),
      ("party", match c with | .frozen p => partyJson p | _ => Json.null),
      ("buyer", toJson [str b.document, str b.person, str b.name, str b.city, str b.postal, str b.street, str b.number,
          str b.district])])
      (answer (preview model c b))
  let typed : Buyer :=
    { document := full.document, name := full.name, city := full.city, postal := full.postal,
      street := full.street, number := full.number, district := full.district }
  let person := cpfOf "123456789"
  let buyers : List Buyer := [typed, {}, { typed with document := [] },
      { typed with document := cnpjOf "112223330002" }, { typed with person := person },
    { typed with document := [], person := person }, { typed with document := [], person := cpfOf "987654321" },
        { typed with name := "Other".toList }, { typed with city := "5103403".toList },
    { typed with postal := "78890001".toList }, { typed with street := "Example".toList },
        { typed with number := "11".toList }, { typed with district := "North".toList }]
  let parties : List Party := [full, { full with document := [] }, { full with document := person },
      { full with complement := "Room".toList }, { full with city := "5103403".toList },
    { full with indicator := "1", registration := "12".toList }, { role := "CUSTOMER", name := full.name }]
  ["55", "65", "NFSE"].flatMap fun m => [one m .none typed, one m .none {}, one m .erased typed] ++
      buyers.map (one m (.frozen full)) ++
    parties.flatMap fun p => [one m (.frozen p) typed,
        one m (.frozen p) { typed with document := [], person := person }, one m (.frozen p) {}]

def vectors : List Vectors :=
  [ ⟨"fis1/party-document", ["B-BR-FIS-230", "B-BR-FIS-235"], documentCases.toArray⟩,
    ⟨"fis1/party-content", ["B-BR-FIS-230"], contentCases.toArray⟩,
    ⟨"fis1/party-agreement", ["B-BR-FIS-234"], agreeCases.toArray⟩ ]

end Abastevo.Fis1Party
