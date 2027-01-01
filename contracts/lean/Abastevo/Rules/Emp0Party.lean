import Abastevo.Kernel.Contract

/-! The legal parties that a company declares (`docs/enterprise/contract.md`, B-BR-EMP-55, 56 and 57). -/

namespace Abastevo.Emp0Party

open Lean

/-! ### A CPF -/

/-- The digits of a typed number. Points, dashes and spaces only separate. -/
def digits : List Char → Option (List Nat)
  | [] => some []
  | c :: rest =>
    if c.isDigit then (digits rest).map ((c.toNat - 48) :: ·)
    else if c = '.' ∨ c = '-' ∨ c = ' ' then digits rest
    else none

/-- The sum with weights that go down to two. -/
def weigh : Nat → List Nat → Nat
  | _, [] => 0
  | w, d :: rest => d * w + weigh (w - 1) rest

def check (ds : List Nat) : Nat :=
  let rest := weigh (ds.length + 1) ds % 11
  if rest < 2 then 0 else 11 - rest

/-- The two last digits that belong to the first nine. -/
def ending (base : List Nat) : List Nat := [check base, check (base ++ [check base])]

def accepted (ds : List Nat) : Bool :=
  ds.length == 11 && !(ds.all (· == ds.headD 0)) && ds.drop 9 == ending (ds.take 9)

/-- `ParseCPF`. -/
def parse (raw : List Char) : Option (List Nat) := (digits raw).filter accepted

def shown (ds : List Nat) : List Char := ds.map Nat.digitChar

/-- `CPF.Masked`. -/
def masked (ds : List Nat) : List Char := "***.***.***-".toList ++ shown (ds.drop 9)

/-- The first nine digits accept one ending only: a number with a wrong last digit is never taken. -/
@[rule "B-BR-EMP-56"]
theorem nine_digits_have_one_ending (a b : List Char) (x y : List Nat) (ha : parse a = some x) (hb : parse b = some y)
    (same : x.take 9 = y.take 9) : x = y := by
  have whole : ∀ (raw : List Char) (ds : List Nat), parse raw = some ds → ds = ds.take 9 ++ ending (ds.take 9) := by
    intro raw ds h
    have ok := (Option.filter_eq_some_iff.mp h).2
    simp only [accepted, Bool.and_eq_true, beq_iff_eq] at ok
    rw [← ok.2, List.take_append_drop]
  rw [whole a x ha, whole b y hb, same]

theorem digit_small (c : Char) (h : c.isDigit = true) : c.toNat - 48 < 10 := by
  simp only [Char.isDigit, Bool.and_eq_true, decide_eq_true_eq] at h
  have low := UInt32.le_iff_toNat_le.mp h.1
  have high := UInt32.le_iff_toNat_le.mp h.2
  simp only [Char.toNat] at *
  have a : (48 : UInt32).toNat = 48 := rfl
  have b : (57 : UInt32).toNat = 57 := rfl
  have e : '0'.val.toNat = 48 := rfl
  have f : '9'.val.toNat = 57 := rfl
  omega

theorem digits_small (raw : List Char) (ds : List Nat) (h : digits raw = some ds) : ∀ d ∈ ds, d < 10 := by
  induction raw generalizing ds with
  | nil => simp only [digits, Option.some.injEq] at h; subst h; simp
  | cons c rest ih =>
    simp only [digits] at h
    split at h
    · rename_i digit
      obtain ⟨tail, found, e⟩ := Option.map_eq_some_iff.mp h
      subst e
      intro d mem
      rcases List.mem_cons.mp mem with e | mem
      · subst e; exact digit_small c digit
      · exact ih tail found d mem
    · split at h
      · exact ih ds h
      · simp at h

theorem digits_shown (ds : List Nat) (h : ∀ d ∈ ds, d < 10) : digits (shown ds) = some ds := by
  have one : ∀ d : Fin 10, (Nat.digitChar d.val).isDigit = true ∧ (Nat.digitChar d.val).toNat - 48 = d.val := by decide
  induction ds with
  | nil => rfl
  | cons d rest ih =>
    have small := h d List.mem_cons_self
    have this := one ⟨d, small⟩
    have others := ih fun x mem => h x (List.mem_cons_of_mem _ mem)
    simp only [shown] at others
    simp [shown, digits, this.1, this.2, others]

/-- What is stored has one spelling: the separators that somebody typed never make a second party. -/
@[rule "B-BR-EMP-56"]
theorem the_stored_number_reads_as_itself (raw : List Char) (ds : List Nat) (h : parse raw = some ds) :
    parse (shown ds) = some ds := by
  obtain ⟨read, ok⟩ := Option.filter_eq_some_iff.mp h
  exact Option.filter_eq_some_iff.mpr ⟨digits_shown ds (digits_small raw ds read), ok⟩

theorem digits_of_shown (ds : List Nat) (h : ∀ d ∈ ds, d < 10) : (shown ds).filter Char.isDigit = shown ds := by
  have one : ∀ d : Fin 10, (Nat.digitChar d.val).isDigit = true := by decide
  refine List.filter_eq_self.mpr fun c mem => ?_
  obtain ⟨d, inside, e⟩ := List.mem_map.mp mem
  subst e
  exact one ⟨d, h d inside⟩

/-- A default view has the shape of a CPF and only two of its digits, whatever number was typed. -/
@[rule "B-BR-EMP-56"]
theorem a_masked_number_has_only_two_digits (raw : List Char) (ds : List Nat) (h : parse raw = some ds) :
    (masked ds).length = 14 ∧ (masked ds).filter Char.isDigit = shown (ds.drop 9) ∧ (shown (ds.drop 9)).length = 2 := by
  obtain ⟨read, ok⟩ := Option.filter_eq_some_iff.mp h
  simp only [accepted, Bool.and_eq_true, beq_iff_eq] at ok
  have two : (shown (ds.drop 9)).length = 2 := by simp [shown, ok.1.1]
  refine ⟨by simp only [masked, List.length_append, two]; decide, ?_, two⟩
  have stars : "***.***.***-".toList.filter Char.isDigit = [] := by decide
  rw [masked, List.filter_append, stars, List.nil_append]
  exact digits_of_shown _ fun d mem => digits_small raw ds read d (List.mem_of_mem_drop mem)

/-! ### Declaring a party -/

inductive Kind | company | person | other
  deriving DecidableEq, Repr

namespace Kind
def all : List Kind := [.company, .person, .other]
def code : Kind → String | company => "COMPANY" | person => "NATURAL_PERSON" | other => "VERIFIED"
end Kind

inductive Role | omitted | headOffice | branch | notInformed | other
  deriving DecidableEq, Repr

namespace Role
def all : List Role := [.omitted, .headOffice, .branch, .notInformed, .other]
def code : Role → String
  | omitted => "" | headOffice => "HEAD_OFFICE" | branch => "BRANCH" | notInformed => "NOT_INFORMED"
  | other => "FROM_THE_NUMBER"
end Role

/-- A company number: the root of the company and the order of the establishment. -/
structure Number where
  root : Nat
  order : Nat
  deriving DecidableEq, Repr

/-- What was typed as the number of the party. -/
inductive Typed | company (n : Number) | person | nothing | wrong
  deriving DecidableEq, Repr

structure Input where
  kind : Kind := .company
  number : Typed := .company ⟨1, 1⟩
  /-- The purpose of asking for the CPF was said. -/
  purpose : Bool := false
  establishment : Typed := .nothing
  role : Role := .omitted
  deriving Repr

inductive Refusal | invalid | company | person
  deriving DecidableEq, Repr

def Refusal.code : Refusal → String | invalid => "invalid" | company => "cnpj" | person => "cpf"

structure Party where
  kind : Kind
  /-- The establishment that was declared with a company, and its role. -/
  place : Option (Number × Role)
  deriving DecidableEq, Repr

def declaredRole : Role → Option Role
  | .omitted => some .notInformed
  | .other => none
  | role => some role

/-- The number of the declared establishment; without one it is the number of the company. -/
def placeOf (n : Number) : Typed → Option Number
  | .nothing => some n
  | .company e => some e
  | .person | .wrong => none

/-- `NewLegalDeclaration`. -/
def declare (i : Input) : Except Refusal Party :=
  match i.kind with
  | .company =>
    if i.purpose then .error .invalid
    else match i.number with
      | .company n =>
        match placeOf n i.establishment, declaredRole i.role with
        | none, _ => .error .company
        | some _, none => .error .invalid
        | some place, some role => if place = n then .ok ⟨.company, some (n, role)⟩ else .error .company
      | _ => .error .company
  | .person =>
    if i.purpose = false ∨ i.establishment ≠ .nothing ∨ i.role ≠ .omitted then .error .invalid
    else if i.number = .person then .ok ⟨.person, none⟩ else .error .person
  | .other => .error .invalid

/-- A company always brings an establishment with its own number; a person needs a purpose and brings none. -/
@[rule "B-BR-EMP-55"]
theorem a_party_has_what_its_kind_asks (i : Input) (p : Party) (h : declare i = .ok p) :
    (∃ n role, i.number = .company n ∧ declaredRole i.role = some role ∧ p = ⟨.company, some (n, role)⟩) ∨
      (i.purpose = true ∧ i.number = .person ∧ p = ⟨.person, none⟩) := by
  unfold declare at h
  split at h
  · split at h
    · simp at h
    split at h
    · rename_i n number
      split at h
      · simp at h
      · simp at h
      · rename_i role _ stored
        split at h
        · simp only [Except.ok.injEq] at h
          exact Or.inl ⟨n, role, number, stored, h.symm⟩
        · simp at h
    · simp at h
  · split at h
    · simp at h
    · rename_i asked
      split at h
      · rename_i number
        simp only [Except.ok.injEq] at h
        simp only [not_or, Bool.not_eq_false] at asked
        exact Or.inr ⟨asked.1, number, h.symm⟩
      · simp at h
  · simp at h

/-- Nobody is called a head office because of the order of the number: only who declared it is one. -/
@[rule "B-BR-EMP-55" "B-BR-EMP-57"]
theorem a_head_office_is_never_inferred (i : Input) (p : Party) (n : Number) (h : declare i = .ok p)
    (head : p.place = some (n, .headOffice)) : i.role = .headOffice := by
  rcases a_party_has_what_its_kind_asks i p h with ⟨_, role, _, stored, e⟩ | ⟨_, _, e⟩
  · subst e
    simp only [Option.some.injEq, Prod.mk.injEq] at head
    rw [head.2] at stored
    cases r : i.role <;> simp_all [declaredRole]
  · subst e; simp at head

/-! ### One more establishment, and the end of a declaration -/

inductive State | declared | revoked
  deriving DecidableEq, Repr

namespace State
def all : List State := [.declared, .revoked]
def code : State → String | declared => "DECLARED" | revoked => "REVOKED"
end State

inductive PlaceRefusal | transition | invalid | company
  deriving DecidableEq, Repr

def PlaceRefusal.code : PlaceRefusal → String | transition => "transition" | invalid => "invalid" | company => "cnpj"

/-- `NewEstablishment`: the answer is the role that is stored. -/
def addPlace (kind : Kind) (state : State) (root : Nat) (place : Typed) (role : Role) : Except PlaceRefusal Role :=
  if kind ≠ .company ∨ state ≠ .declared then .error .transition
  else match place with
    | .company n => match declaredRole role with
      | none => .error .invalid
      | some stored => if n.root = root then .ok stored else .error .company
    | _ => .error .company

/-- An establishment belongs to a company that is still declared, and shares the root of its number. -/
@[rule "B-BR-EMP-57"]
theorem an_establishment_shares_the_root_of_its_company (kind : Kind) (state : State) (root : Nat) (place : Typed)
    (role stored : Role) (h : addPlace kind state root place role = .ok stored) :
    kind = .company ∧ state = .declared ∧ ∃ n, place = .company n ∧ n.root = root := by
  unfold addPlace at h
  split at h
  · simp at h
  · rename_i open_
    simp only [not_or, Decidable.not_not] at open_
    refine ⟨open_.1, open_.2, ?_⟩
    (repeat' split at h) <;> simp_all

structure Entity where
  state : State := .declared
  revision : Nat := 4
  /-- Somebody verified it once. -/
  history : Bool := false
  deriving DecidableEq, Repr

inductive Withdrawal | refused (why : String) | removed | kept (e : Entity)
  deriving DecidableEq, Repr

def lastRevision : Nat := 2 ^ 63 - 1

/-- `LegalEntity.Withdraw`; `references` and `verified` are what the transaction found. -/
def withdraw (e : Entity) (own : Bool) (expected : Nat) (references : Int) (verified : Bool) : Withdrawal :=
  if own = false then .refused "scope"
  else if expected ≠ e.revision then .refused "conflict"
  else if e.revision = lastRevision then .refused "revision"
  else if references < 0 then .refused "invalid"
  else if e.state ≠ .declared then .refused "transition"
  else if references = 0 ∧ verified = false ∧ e.history = false then .removed
  else .kept { e with state := .revoked, revision := e.revision + 1 }

/-- Only a declaration that nothing refers to and nobody verified disappears. Any other stays, revoked. -/
@[rule "B-BR-EMP-57"]
theorem what_was_used_or_verified_is_never_removed (e : Entity) (own : Bool) (expected : Nat) (references : Int)
    (verified : Bool) (h : withdraw e own expected references verified = .removed) :
    references = 0 ∧ verified = false ∧ e.history = false := by
  unfold withdraw at h
  (repeat' split at h) <;> simp_all

/-- A withdrawal is final: the same request again, or any other later, finds nothing to change. -/
@[rule "B-BR-EMP-57"]
theorem a_revoked_declaration_stays_revoked (e next : Entity) (own again : Bool) (expected later : Nat)
    (references found : Int) (verified seen : Bool)
    (h : withdraw e own expected references verified = .kept next) :
    next.state = .revoked ∧ ∃ why, withdraw next again later found seen = .refused why := by
  have revoked : next.state = .revoked := by
    unfold withdraw at h
    (repeat' split at h) <;> simp_all
    rw [← h]
  refine ⟨revoked, ?_⟩
  unfold withdraw
  simp only [revoked, ne_eq, reduceCtorEq, not_false_eq_true, ↓reduceIte]
  (repeat' split) <;> exact ⟨_, rfl⟩

/-! ### Cases. The numbers are made up: small ones with their own check digits. -/

def cpfText (base : List Nat) : String := String.ofList (shown (base ++ ending base))

def cpfCases : Array Json := Id.run do
  let mut out := #[]
  let bases : List (List Nat) := [[0, 0, 0, 0, 0, 0, 0, 0, 1], [0, 0, 0, 0, 0, 0, 0, 1, 0], [1, 2, 3, 4, 5, 6, 7, 8, 9],
    [0, 0, 0, 0, 0, 0, 0, 0, 2], [9, 0, 0, 0, 0, 0, 0, 0, 0], [0, 0, 0, 0, 0, 0, 0, 6, 0], [1, 0, 0, 0, 0, 0, 0, 0, 5]]
  let mut texts : List String := ["", "0", "abc", "1234567890", "123456789012", "123.456.789/09", "123.456.789-0９"]
  for base in bases do
    let good := base ++ ending base
    texts := texts ++ [cpfText base, " " ++ cpfText base ++ " "]
    -- Each digit moved by one: the first ones, the last one and both check digits among them.
    for i in List.range 11 do
      texts := texts ++ [String.ofList (shown (good.set i ((good.getD i 0 + 1) % 10)))]
  for d in List.range 10 do
    texts := texts ++ [String.ofList (shown (List.replicate 11 d))]
  texts := texts ++ ["123.456.789-09", "123 456 789 09", "12345678909x", "1-2-3-4-5-6-7-8-9-0-9"]
  for text in texts do
    let (stored, mask) := match parse text.toList with
      | some ds => (String.ofList (shown ds), String.ofList (masked ds))
      | none => ("", "")
    out := out.push (vector (Json.mkObj [("raw", text)]) (Json.mkObj [("stored", stored), ("masked", mask)]))
  return out

/-- A number of the cases is named by its root and order; the test holds the real ones. -/
def Typed.json : Typed → Json
  | .company n => s!"company {n.root}/{n.order}" | .person => "person" | .nothing => "" | .wrong => "wrong"

def typed : List Typed := [.company ⟨1, 1⟩, .company ⟨1, 2⟩, .company ⟨2, 1⟩, .person, .nothing, .wrong]

def declareCases : Array Json := Id.run do
  let mut out := #[]
  let add (i : Input) : Json :=
    vector (Json.mkObj [("kind", i.kind.code), ("number", i.number.json), ("purpose", i.purpose),
        ("establishment", i.establishment.json), ("role", i.role.code)])
      (match declare i with
        | .ok p => Json.mkObj [("refusal", ""), ("place", ((p.place.map fun (n, _) => (Typed.company n).json)).getD ""),
            ("role", (p.place.map (·.2.code)).getD "")]
        | .error e => Json.mkObj [("refusal", e.code), ("place", ""), ("role", "")])
  for kind in Kind.all do
    for number in typed do
      for purpose in [true, false] do
        for establishment in typed do
          out := out.push (add { kind, number, purpose, establishment })
  for kind in [Kind.company, .person] do
    for role in Role.all do
      for establishment in [Typed.nothing, .company ⟨1, 1⟩] do
        let number : Typed := if kind = .company then .company ⟨1, 1⟩ else .person
        out := out.push (add { kind, number, purpose := kind = .person, establishment, role })
  return out

def placeCases : Array Json := Id.run do
  let mut out := #[]
  for kind in [Kind.company, .person] do
    for state in State.all do
      for place in typed do
        for role in Role.all do
          out := out.push (vector (Json.mkObj [("kind", kind.code), ("state", state.code), ("place", place.json),
              ("role", role.code)])
            (match addPlace kind state 1 place role with
              | .ok stored => Json.mkObj [("refusal", ""), ("role", stored.code)]
              | .error e => Json.mkObj [("refusal", e.code), ("role", "")]))
  return out

def withdrawCases : Array Json := Id.run do
  let mut out := #[]
  let add (e : Entity) (own : Bool) (expected : Nat) (references : Int) (verified : Bool) : Json :=
    vector (Json.mkObj [("state", e.state.code), ("revision", e.revision), ("history", e.history), ("own", own),
        ("expected", expected), ("references", toJson references), ("verified", verified)])
      (match withdraw e own expected references verified with
        | .refused why => Json.mkObj [("refusal", why), ("removed", false), ("state", ""), ("revision", 0)]
        | .removed => Json.mkObj [("refusal", ""), ("removed", true), ("state", ""), ("revision", 0)]
        | .kept next => Json.mkObj [("refusal", ""), ("removed", false), ("state", next.state.code),
            ("revision", next.revision)])
  for state in State.all do
    for history in [true, false] do
      for verified in [true, false] do
        for references in ([-1, 0, 1, 2] : List Int) do
          for expected in [3, 4, 5] do
            out := out.push (add { state, history } true expected references verified)
      out := out.push (add { state, history } false 4 0 false)
      out := out.push (add { state, history, revision := lastRevision } true lastRevision 0 false)
  return out

def vectors : List Vectors :=
  [⟨"emp0/cpf", ["B-BR-EMP-56"], cpfCases⟩, ⟨"emp0/declaration", ["B-BR-EMP-55", "B-BR-EMP-57"], declareCases⟩,
   ⟨"emp0/establishment", ["B-BR-EMP-57"], placeCases⟩, ⟨"emp0/withdraw", ["B-BR-EMP-57"], withdrawCases⟩]

end Abastevo.Emp0Party
