import Abastevo.Kernel.Contract

/-! B-BR-FIS-MT-001, 038, 046, 102 and 103: what a reply of the authority of Mato Grosso proves about one signed sale
(`docs/enterprise/fiscal/nfe-integration.md`,
`internal/modules/fiscalissuance/adapters/nfe/{client,protocol,batch}.go`). A reply is the list of its elements in the
order in which they came. The envelope, the signature of the document and the independent policy stay outside: a case
says only what the policy answered. -/

namespace Abastevo.Fis3Protocol

open Lean (Json toJson)

/-- The name and the text of one element. `KEY`, `DIGEST` and `TIME` stand for the values of the sale itself. -/
abbrev Field := String × String

structure Reply where
  /-- The reply came from a lookup, not from the submission. -/
  lookup : Bool
  /-- The outer elements. `protNFe` marks the place of the protocol. -/
  top : List Field
  /-- The elements of the protocol. -/
  inner : List Field
  /-- The attribute `Id` of the protocol. Empty when it is absent. -/
  id : String
  /-- Seconds from the issue to the outer time and to the time of the reception. -/
  processed : Int
  received : Int
  /-- The answer of the independent policy. -/
  trusted : Bool
  deriving DecidableEq, Repr

def get (fields : List Field) (name : String) : String := ((fields.find? (·.1 == name)).map (·.2)).getD ""

def names (fields : List Field) : List String := fields.map (·.1)

def message (name : String) : Bool := name == "cMsg" || name == "xMsg"

def blank (s : String) : Bool := s.toList.all (·.isWhitespace)

def topKnown (lookup : Bool) : List String :=
  ["tpAmb", "verAplic", "cStat", "xMotivo", "dhRecbto", "cUF", "protNFe"] ++ if lookup then ["chNFe"] else []

def innerKnown : List String :=
  ["tpAmb", "verAplic", "cStat", "xMotivo", "dhRecbto", "chNFe", "nProt", "digVal", "cMsg", "xMsg"]

/-- `decode`: known elements only, none twice but the messages, none empty. -/
def Reply.readable (r : Reply) : Bool :=
  (names r.top).all (topKnown r.lookup).contains && decide (names r.top).Nodup &&
    r.top.all (fun (f : Field) => f.1 == "protNFe" || !blank f.2) &&
    (!(names r.top).contains "protNFe" || (names r.inner).all innerKnown.contains &&
      decide ((names r.inner).filter (!message ·)).Nodup && r.inner.all (fun (f : Field) => !blank f.2))

/-- `validHeader`: test environment, Mato Grosso and a time that can be read. -/
def Reply.header (r : Reply) : Bool :=
  get r.top "dhRecbto" == "TIME" && get r.top "tpAmb" == "2" && get r.top "cUF" == "51" &&
    get r.top "verAplic" != "" && get r.top "xMotivo" != ""

def authorized : List String := ["100", "120", "150"]

def fixed : List String := ["tpAmb", "verAplic", "chNFe", "dhRecbto", "nProt", "digVal", "cStat", "xMotivo"]

def outerNames (lookup : Bool) : List String :=
  ["tpAmb", "verAplic", "cStat", "xMotivo", "cUF", "dhRecbto"] ++ (if lookup then ["chNFe"] else []) ++ ["protNFe"]

def edge (s : String) : Bool := (s.toList.head?.any (·.isWhitespace)) || (s.toList.getLast?.any (·.isWhitespace))

/-- One alert: a code of one to four digits and up to 255 characters of text without spaces around them. -/
def alertFits (code text : String) : Bool :=
  decide (1 ≤ code.toList.length) && decide (code.toList.length ≤ 4) && code.toList.all (·.isDigit) &&
    !edge text && decide (text.toList.length ≤ 255)

/-- `messages`: whole pairs in their order, or nothing at all. -/
def pairs : List Field → Option (List (String × String))
  | [] => some []
  | [_] => none
  | a :: b :: rest =>
    if a.1 = "cMsg" ∧ b.1 = "xMsg" ∧ alertFits a.2 b.2 = true then (pairs rest).map ((a.2, b.2) :: ·) else none

def protocolNumber (s : String) : Bool := (s.length == 15 || s.length == 17) && s.toList.all (·.isDigit)

/-- `outcome`: the two levels agree. -/
def Reply.agrees (r : Reply) : Bool :=
  let outer := get r.top "cStat"
  let own := get r.inner "cStat"
  authorized.contains own && if r.lookup then outer == "100" || outer == own else outer == "104"

/-- The checks of `match` over the values. -/
def Reply.bound (r : Reply) : Bool :=
  get r.inner "dhRecbto" == "TIME" && decide (r.received ≤ r.processed) && get r.inner "tpAmb" == "2" &&
    get r.inner "verAplic" != "" && get r.inner "xMotivo" != "" && get r.inner "chNFe" == "KEY" &&
    get r.inner "digVal" == "DIGEST" && protocolNumber (get r.inner "nProt") &&
    (r.id == "" || r.id == "ID" ++ get r.inner "nProt")

structure Protocol where
  number : String
  received : Int
  status : String
  alerts : List (String × String)
  deriving DecidableEq, Repr

def Reply.matched (r : Reply) : Option Protocol :=
  if names r.top = outerNames r.lookup ∧ (names r.inner).take 8 = fixed ∧ r.inner.length ≤ 18 ∧ r.agrees = true ∧
      r.bound = true then
    (pairs (r.inner.drop 8)).map fun alerts => ⟨get r.inner "nProt", r.received, get r.inner "cStat", alerts⟩
  else none

inductive Answer
  | found (p : Protocol) | missing | uncertain
  deriving DecidableEq, Repr

/-- `judge` and `parse`: the readers of both models. -/
def Reply.read (r : Reply) : Answer :=
  if !r.lookup || !r.readable || !r.header || get r.top "chNFe" != "KEY" || !r.trusted then .uncertain
  else if get r.top "cStat" == "217" && !(names r.top).contains "protNFe" then .missing
  else match r.matched with
    | some p => .found p
    | none => .uncertain

/-- `archive`: the evidence that stays with the original document. -/
def Reply.archived (r : Reply) : Option Protocol :=
  if r.readable = true ∧ r.header = true ∧ (r.lookup = true → get r.top "chNFe" = "KEY") ∧ -300 ≤ r.received ∧
      r.trusted = true then r.matched
  else none

theorem matched_facts {r : Reply} {p : Protocol} (h : r.matched = some p) :
    names r.top = outerNames r.lookup ∧ (names r.inner).take 8 = fixed ∧ r.inner.length ≤ 18 ∧ r.agrees = true ∧
      r.bound = true ∧ pairs (r.inner.drop 8) = some p.alerts ∧ p.number = get r.inner "nProt" ∧
      p.received = r.received ∧ p.status = get r.inner "cStat" := by
  unfold Reply.matched at h
  split at h
  · rename_i c
    obtain ⟨a, b, len, d, e⟩ := c
    cases q : pairs (r.inner.drop 8) with
    | none => rw [q] at h; simp at h
    | some alerts =>
      rw [q] at h
      simp only [Option.map_some, Option.some.injEq] at h
      subst h
      exact ⟨a, b, len, d, e, rfl, rfl, rfl, rfl⟩
  · simp at h

theorem archived_facts {r : Reply} {p : Protocol} (h : r.archived = some p) :
    r.readable = true ∧ r.header = true ∧ (r.lookup = true → get r.top "chNFe" = "KEY") ∧ -300 ≤ r.received ∧
      r.trusted = true ∧ r.matched = some p := by
  unfold Reply.archived at h
  split at h
  · rename_i c; exact ⟨c.1, c.2.1, c.2.2.1, c.2.2.2.1, c.2.2.2.2, h⟩
  · simp at h

/-! ### The three codes and their alerts -/

/-- Only 100, 120 and 150 authorize a document, and the outer code must agree: 104 on a submission, 100 or the same
code on a lookup. A denial, a cancellation or a new code leaves no evidence. -/
@[rule "B-BR-FIS-102" "B-BR-FIS-038" "BR-FIS-007"]
theorem only_three_codes_authorize (r : Reply) (p : Protocol) (h : r.archived = some p) :
    (p.status = "100" ∨ p.status = "120" ∨ p.status = "150") ∧ get r.inner "cStat" = p.status ∧
      (r.lookup = false → get r.top "cStat" = "104") ∧
      (r.lookup = true → get r.top "cStat" = "100" ∨ get r.top "cStat" = p.status) := by
  obtain ⟨_, _, _, _, _, m⟩ := archived_facts h
  obtain ⟨_, _, _, agrees, _, _, _, _, status⟩ := matched_facts m
  simp only [Reply.agrees, Bool.and_eq_true, authorized, List.contains_eq_mem, decide_eq_true_eq, List.mem_cons,
    List.not_mem_nil, or_false] at agrees
  rw [status]
  refine ⟨agrees.1, rfl, fun l => ?_, fun l => ?_⟩
  · simpa [l] using agrees.2
  · simpa [l] using agrees.2

theorem pairs_facts (fields : List Field) (alerts : List (String × String)) (h : pairs fields = some alerts) :
    fields = alerts.flatMap (fun (a : String × String) => [("cMsg", a.1), ("xMsg", a.2)]) ∧
      ∀ a ∈ alerts, alertFits a.1 a.2 = true := by
  induction fields using pairs.induct generalizing alerts with
  | case1 => simp [pairs] at h; subst h; simp
  | case2 a => simp [pairs] at h
  | case3 a b rest c ih =>
    rw [pairs, ite_eq_left c] at h
    cases q : pairs rest with
    | none => rw [q] at h; simp at h
    | some tail =>
      rw [q] at h
      simp only [Option.map_some, Option.some.injEq] at h
      subst h
      obtain ⟨same, fits⟩ := ih tail q
      refine ⟨?_, ?_⟩
      · rw [List.flatMap_cons, ← same]
        obtain ⟨an, av⟩ := a
        obtain ⟨bn, bv⟩ := b
        simp only at c
        simp [c.1, c.2.1]
      · intro x mem
        rcases List.mem_cons.mp mem with rfl | mem
        · exact c.2.2
        · exact fits x mem
  | case4 a b rest c => rw [pairs, ite_eq_right c] at h; simp at h

theorem pair_length (alerts : List (String × String)) :
    (alerts.flatMap (fun (a : String × String) => [("cMsg", a.1), ("xMsg", a.2)])).length = 2 * alerts.length := by
  induction alerts with
  | nil => rfl
  | cons a rest ih => simp only [List.flatMap_cons, List.length_append, ih, List.length_cons, List.length_nil]; omega

/-- The evidence keeps every alert with its exact text and in its order: nothing follows the eight fixed elements but
zero to five whole pairs of a code of one to four digits and a text of at most 255 characters. -/
@[rule "B-BR-FIS-102"]
theorem the_alerts_stay_whole_and_in_order (r : Reply) (p : Protocol) (h : r.archived = some p) :
    r.inner.drop 8 = p.alerts.flatMap (fun (a : String × String) => [("cMsg", a.1), ("xMsg", a.2)]) ∧
      p.alerts.length ≤ 5 ∧
      ∀ a ∈ p.alerts, 1 ≤ a.1.toList.length ∧ a.1.toList.length ≤ 4 ∧ (∀ c ∈ a.1.toList, c.isDigit = true) ∧
        a.2.toList.length ≤ 255 := by
  obtain ⟨_, _, _, _, _, m⟩ := archived_facts h
  obtain ⟨_, _, len, _, _, tail, _⟩ := matched_facts m
  obtain ⟨same, fits⟩ := pairs_facts _ _ tail
  refine ⟨same, ?_, fun a mem => ?_⟩
  · have n := congrArg List.length same
    rw [pair_length, List.length_drop] at n
    omega
  · have f := fits a mem
    simp only [alertFits, Bool.and_eq_true, decide_eq_true_eq, List.all_eq_true] at f
    exact ⟨f.1.1.1.1, f.1.1.1.2, f.1.1.2, f.2⟩

/-- A reply without a fault, with the given codes and alerts. -/
def good (lookup : Bool) (outer status : String) (alerts : List (String × String))
    (received processed : Int) : Reply where
  lookup := lookup
  top := [("tpAmb", "2"), ("verAplic", "TEST"), ("cStat", outer), ("xMotivo", "T"), ("cUF", "51"),
    ("dhRecbto", "TIME")] ++
    (if lookup then [("chNFe", "KEY")] else []) ++ [("protNFe", "")]
  inner := [("tpAmb", "2"), ("verAplic", "TEST"), ("chNFe", "KEY"), ("dhRecbto", "TIME"), ("nProt", "151260000000001"),
    ("digVal", "DIGEST"), ("cStat", status), ("xMotivo", "T")] ++
    alerts.flatMap (fun (a : String × String) => [("cMsg", a.1), ("xMsg", a.2)])
  id := "ID151260000000001"
  processed := processed
  received := received
  trusted := true

theorem pairs_whole (alerts : List (String × String)) (h : ∀ a ∈ alerts, alertFits a.1 a.2 = true) :
    pairs (alerts.flatMap (fun (a : String × String) => [("cMsg", a.1), ("xMsg", a.2)])) = some alerts := by
  induction alerts with
  | nil => rfl
  | cons a rest ih =>
    simp only [List.flatMap_cons, List.cons_append, List.nil_append, pairs]
    rw [ite_eq_left ⟨trivial, trivial, h a List.mem_cons_self⟩, ih fun x m => h x (List.mem_cons_of_mem _ m)]
    rfl

theorem alert_names (alerts : List (String × String)) :
    (names (alerts.flatMap (fun (a : String × String) => [("cMsg", a.1), ("xMsg", a.2)]))).all innerKnown.contains =
      true ∧
      (names (alerts.flatMap (fun (a : String × String) => [("cMsg", a.1), ("xMsg", a.2)]))).filter (!message ·) =
        [] := by
  induction alerts with
  | nil => exact ⟨rfl, rfl⟩
  | cons a rest ih =>
    simp only [List.flatMap_cons, names, List.map_append, List.all_append, List.filter_append] at ih ⊢
    rw [ih.1, ih.2]
    exact ⟨rfl, rfl⟩

theorem alert_texts (alerts : List (String × String)) (h : ∀ a ∈ alerts, blank a.1 = false ∧ blank a.2 = false) :
    (alerts.flatMap (fun (a : String × String) => [("cMsg", a.1), ("xMsg", a.2)])).all
      (fun (f : Field) => !blank f.2) = true := by
  induction alerts with
  | nil => rfl
  | cons a rest ih =>
    rw [List.flatMap_cons, List.all_append, ih fun x m => h x (List.mem_cons_of_mem _ m)]
    simp [h a List.mem_cons_self]

/-- What a faultless reply says, for each of the codes, any list of up to five alerts and any two times. -/
theorem good_archived (lookup : Bool) (outer status : String) (alerts : List (String × String))
    (received processed : Int)
    (code : status ∈ authorized) (level : outer = if lookup then "100" else "104")
    (few : alerts.length ≤ 5) (fits : ∀ a ∈ alerts, alertFits a.1 a.2 = true)
    (text : ∀ a ∈ alerts, blank a.1 = false ∧ blank a.2 = false) :
    (good lookup outer status alerts received processed).archived =
      if -300 ≤ received ∧ received ≤ processed then some ⟨"151260000000001", received, status, alerts⟩ else none := by
  have known := (alert_names alerts).1
  have none_ := (alert_names alerts).2
  have full := alert_texts alerts text
  have whole := pairs_whole alerts fits
  have size := pair_length alerts
  generalize e : alerts.flatMap (fun (a : String × String) => [("cMsg", a.1), ("xMsg", a.2)]) =
    tail at known none_ full whole size
  have readable : (good lookup outer status alerts received processed).readable = true := by
    subst level
    simp only [good, e, Reply.readable, names, List.map_append, List.all_append, List.filter_append] at known none_ ⊢
    rw [known, none_, full]
    simp only [authorized, List.mem_cons, List.not_mem_nil, or_false] at code
    rcases code with rfl | rfl | rfl <;> cases lookup <;> decide
  have header : (good lookup outer status alerts received processed).header = true := by
    cases lookup <;> simp [good, Reply.header, get]
  have own : (good lookup outer status alerts received processed).lookup = true →
      get (good lookup outer status alerts received processed).top "chNFe" = "KEY" := by
    intro l
    have l : lookup = true := l
    subst l
    simp [good, get]
  have top : names (good lookup outer status alerts received processed).top =
      outerNames (good lookup outer status alerts received processed).lookup := by
    cases lookup <;> rfl
  have agrees : (good lookup outer status alerts received processed).agrees = true := by
    subst level
    simp only [authorized, List.mem_cons, List.not_mem_nil, or_false] at code
    rcases code with rfl | rfl | rfl <;> cases lookup <;> rfl
  have bound : (good lookup outer status alerts received processed).bound = decide (received ≤ processed) := by
    simp only [good, Reply.bound, get, List.cons_append, List.find?_cons]
    have number : protocolNumber "151260000000001" = true := by decide
    simp [number]
    rfl
  have drop : (good lookup outer status alerts received processed).inner.drop 8 = tail := by simp [good, e]
  have take : (names (good lookup outer status alerts received processed).inner).take 8 = fixed := by simp [good, names,
    fixed]
  have len : (good lookup outer status alerts received processed).inner.length ≤ 18 := by
    simp only [good, e, List.length_append, List.length_cons, List.length_nil, size]; omega
  have number : get (good lookup outer status alerts received processed).inner "nProt" = "151260000000001" := rfl
  have code' : get (good lookup outer status alerts received processed).inner "cStat" = status := rfl
  unfold Reply.archived Reply.matched
  rw [drop, whole, number, code', bound]
  have time : (good lookup outer status alerts received processed).received = received := rfl
  have sure : (good lookup outer status alerts received processed).trusted = true := rfl
  rw [time]
  by_cases a : -300 ≤ received <;> by_cases b : received ≤ processed
  · rw [ite_eq_left ⟨readable, header, own, a, sure⟩, ite_eq_left ⟨top, take, len, agrees, by simp [b]⟩,
      ite_eq_left ⟨a, b⟩]
    rfl
  · rw [ite_eq_left ⟨readable, header, own, a, sure⟩, ite_eq_right (by simp [b]), ite_eq_right (by simp [b])]
  · rw [ite_eq_right (by simp [a]), ite_eq_right (by simp [a])]
  · rw [ite_eq_right (by simp [a]), ite_eq_right (by simp [a])]

/-- Each of the three codes gives evidence, on a submission and on a lookup, with none to five alerts, and the exact
code and texts come back. -/
@[rule "B-BR-FIS-102"]
theorem each_of_the_three_codes_gives_evidence (lookup : Bool) (status : String) (alerts : List (String × String))
    (code : status = "100" ∨ status = "120" ∨ status = "150") (few : alerts.length ≤ 5)
    (fits : ∀ a ∈ alerts, alertFits a.1 a.2 = true) (text : ∀ a ∈ alerts, blank a.1 = false ∧ blank a.2 = false) :
    (good lookup (if lookup then "100" else "104") status alerts 60 60).archived =
      some ⟨"151260000000001", 60, status, alerts⟩ := by
  rw [good_archived lookup _ status alerts 60 60 (by simpa [authorized] using code) rfl few fits text]
  rfl

/-! ### The two clocks -/

/-- The reception may be at most five minutes before the issue: exactly five minutes pass and one second more does not,
on a submission and on a lookup, with any alerts. Between the two times of the authority there is no tolerance. -/
@[rule "B-BR-FIS-103"]
theorem the_issue_is_at_most_five_minutes_after_the_reception (lookup : Bool) (status : String)
    (alerts : List (String × String)) (received processed : Int)
    (code : status = "100" ∨ status = "120" ∨ status = "150") (few : alerts.length ≤ 5)
    (fits : ∀ a ∈ alerts, alertFits a.1 a.2 = true) (text : ∀ a ∈ alerts, blank a.1 = false ∧ blank a.2 = false) :
    (good lookup (if lookup then "100" else "104") status alerts received processed).archived.isSome = true ↔
      -(5 * 60) ≤ received ∧ received ≤ processed := by
  rw [good_archived lookup _ status alerts received processed (by simpa [authorized] using code) rfl few fits text]
  by_cases c : -300 ≤ received ∧ received ≤ processed
  · rw [ite_eq_left c]; simpa using c
  · rw [ite_eq_right c]; simpa using c

/-- No reply at all escapes the two limits. -/
@[rule "B-BR-FIS-103"]
theorem no_evidence_beyond_the_two_limits (r : Reply) (p : Protocol) (h : r.archived = some p) :
    -(5 * 60) ≤ p.received ∧ p.received ≤ r.processed := by
  obtain ⟨_, _, _, early, _, m⟩ := archived_facts h
  obtain ⟨_, _, _, _, bound, _, _, received, _⟩ := matched_facts m
  simp only [Reply.bound, Bool.and_eq_true, decide_eq_true_eq] at bound
  omega

/-! ### One order for every reader -/

/-- A lookup leaves evidence in the archive exactly when the reader of the model accepts it and the clocks agree: both
use one profile, and the same protocol comes out. -/
@[rule "B-BR-FIS-046"]
theorem the_archive_and_the_readers_share_one_profile (r : Reply) (p : Protocol) (l : r.lookup = true) :
    r.archived = some p ↔ r.read = .found p ∧ -300 ≤ r.received := by
  constructor
  · intro h
    obtain ⟨a, b, c, d, e, m⟩ := archived_facts h
    refine ⟨?_, d⟩
    have shape := (matched_facts m).1
    have has : (names r.top).contains "protNFe" = true := by rw [shape, l]; decide
    unfold Reply.read
    rw [m, l, a, b, c l, e, has]
    simp
  · rintro ⟨h, d⟩
    unfold Reply.read at h
    split at h
    · simp at h
    · rename_i c
      split at h
      · simp at h
      · split at h
        · rename_i q m
          simp only [Answer.found.injEq] at h
          subst h
          simp only [l, Bool.not_true, Bool.false_or, Bool.or_eq_true, Bool.not_eq_eq_eq_not, bne_iff_ne, ne_eq, not_or,
            Bool.not_eq_false, Decidable.not_not] at c
          unfold Reply.archived
          rw [ite_eq_left ⟨c.1.1.1, c.1.1.2, fun _ => c.1.2, d, c.2⟩, m]
        · simp at h

/-- An accepted lookup has each element in its place: the outer ones end with the queried key right before the
protocol, and the protocol starts with its eight fixed elements. The key is ours at both levels, the digest is the one
of the signed original, and both say the test environment. -/
@[rule "B-BR-FIS-046"]
theorem an_accepted_lookup_has_one_order (r : Reply) (p : Protocol) (h : r.read = .found p) :
    names r.top = ["tpAmb", "verAplic", "cStat", "xMotivo", "cUF", "dhRecbto", "chNFe", "protNFe"] ∧
      (names r.inner).take 8 = ["tpAmb", "verAplic", "chNFe", "dhRecbto", "nProt", "digVal", "cStat", "xMotivo"] ∧
      get r.top "chNFe" = "KEY" ∧ get r.inner "chNFe" = "KEY" ∧ get r.inner "digVal" = "DIGEST" ∧
      get r.top "tpAmb" = "2" ∧ get r.inner "tpAmb" = "2" := by
  unfold Reply.read at h
  split at h
  · simp at h
  · rename_i c
    split at h
    · simp at h
    · split at h
      · rename_i q m
        simp only [Bool.or_eq_true, Bool.not_eq_eq_eq_not, Bool.not_true, bne_iff_ne, ne_eq, not_or, Bool.not_eq_false,
          Decidable.not_not] at c
        obtain ⟨⟨⟨⟨l, _⟩, header⟩, key⟩, _⟩ := c
        obtain ⟨top, inner, _, _, bound, _⟩ := matched_facts m
        simp only [Reply.bound, Bool.and_eq_true, beq_iff_eq] at bound
        simp only [Reply.header, Bool.and_eq_true, beq_iff_eq] at header
        rw [l] at top
        exact ⟨top, inner, key, bound.1.1.1.2, bound.1.1.2, header.1.1.1.2, bound.1.1.1.1.1.1.2⟩
      · simp at h

/-- "Not found" is only the code 217 without a protocol. A 217 with one stays uncertain. -/
@[rule "B-BR-FIS-046" "B-BR-FIS-MT-001"]
theorem not_found_has_no_protocol (r : Reply) (h : r.read = .missing) :
    get r.top "cStat" = "217" ∧ "protNFe" ∉ names r.top ∧ get r.top "chNFe" = "KEY" ∧ r.archived = none := by
  have none_ : ∀ p, r.archived ≠ some p := by
    intro p a
    obtain ⟨readable, header, key, early, trusted, m⟩ := archived_facts a
    have shape := (matched_facts m).1
    unfold Reply.read at h
    split at h
    · simp at h
    · split at h
      · rename_i c
        rw [shape] at c
        cases l : r.lookup <;> simp [l, outerNames] at c
      · rw [m] at h; simp at h
  refine ⟨?_, ?_, ?_, Option.eq_none_iff_forall_ne_some.mpr none_⟩ <;>
  · unfold Reply.read at h
    split at h
    · simp at h
    · rename_i a
      split at h
      · rename_i c
        simp only [Bool.or_eq_true, Bool.not_eq_eq_eq_not, Bool.not_true, bne_iff_ne, ne_eq, not_or, Bool.not_eq_false,
          Decidable.not_not] at a
        simp only [Bool.and_eq_true, beq_iff_eq, Bool.not_eq_eq_eq_not, Bool.not_true, List.contains_eq_mem,
          decide_eq_false_iff_not] at c
        first | exact c.1 | exact c.2 | exact a.1.2
      · split at h <;> simp at h

/-! ### One frozen sale in one batch -/

/-- An archived reply is about this sale and nothing else: its key, the digest of its signature, Mato Grosso, the test
environment, a number of 15 or 17 digits, and an independent review that agreed. -/
@[rule "B-BR-FIS-038" "BR-FIS-007"]
theorem the_evidence_is_about_this_sale (r : Reply) (p : Protocol) (h : r.archived = some p) :
    get r.inner "chNFe" = "KEY" ∧ get r.inner "digVal" = "DIGEST" ∧ get r.top "cUF" = "51" ∧ get r.top "tpAmb" = "2" ∧
      (p.number.length = 15 ∨ p.number.length = 17) ∧ (r.id = "" ∨ r.id = "ID" ++ p.number) ∧
      (names r.top).count "protNFe" = 1 ∧ r.trusted = true := by
  obtain ⟨_, header, _, _, trusted, m⟩ := archived_facts h
  obtain ⟨top, _, _, _, bound, _, number, _⟩ := matched_facts m
  simp only [Reply.bound, Bool.and_eq_true, beq_iff_eq, Bool.or_eq_true, protocolNumber] at bound
  simp only [Reply.header, Bool.and_eq_true, beq_iff_eq] at header
  rw [number, top]
  exact ⟨bound.1.1.1.2, bound.1.1.2, header.1.1.2, header.1.1.1.2, bound.1.2.1, bound.2,
    by cases r.lookup <;> decide, trusted⟩

structure Batch where
  model : String := "55"
  lot : Nat := 42
  /-- `own`, `edited` (with a new fingerprint), `empty` or `over` the limit of 16 KiB. -/
  original : String := "own"
  /-- The fingerprint of the bytes, the pinned certificate and the approved sale are the ones of the original. -/
  frozen : Bool := true
  leaf : Bool := true
  sale : Bool := true
  /-- `approves`, `refuses`, `other` (another digest) or `absent`. -/
  policy : String := "approves"
  deriving DecidableEq, Repr

/-- `NewBatch55` together with `approved`. -/
def Batch.admitted (b : Batch) : Bool :=
  b.model == "55" && b.lot != 0 && decide (b.lot ≤ 999999999999999) && b.original == "own" && b.frozen && b.leaf &&
    b.sale &&
    b.policy == "approves"

/-- One lot carries one frozen model 55 sale, its number has 1 to 15 digits, and no check can be missing. -/
@[rule "B-BR-FIS-038"]
theorem a_batch_holds_one_checked_sale (b : Batch) (h : b.admitted = true) :
    b.model = "55" ∧ 0 < b.lot ∧ b.lot < 10 ^ 15 ∧ b.original = "own" ∧ b.frozen = true ∧ b.leaf = true ∧
      b.sale = true ∧
      b.policy = "approves" := by
  simp only [Batch.admitted, Bool.and_eq_true, beq_iff_eq, bne_iff_ne, ne_eq, decide_eq_true_eq] at h
  obtain ⟨⟨⟨⟨⟨⟨⟨a, b⟩, c⟩, d⟩, e⟩, f⟩, g⟩, i⟩ := h
  exact ⟨a, by omega, by omega, d, e, f, g, i⟩

/-! ### The time of a reply -/

def leap (y : Nat) : Bool := (y % 4 == 0 && y % 100 != 0) || y % 400 == 0

def monthDays (y m : Nat) : Nat :=
  if m = 2 then (if leap y then 29 else 28) else if m = 4 ∨ m = 6 ∨ m = 9 ∨ m = 11 then 30 else 31

/-- Days from 1970-01-01, for a year from 2000 on. -/
def dayNumber (y m d : Nat) : Int :=
  let before := (List.range (m - 1)).map (fun i => monthDays y (i + 1))
  let years : Int := 365 * ((y : Int) - 1970) + ((y - 1969) / 4 : Nat) - ((y - 1901) / 100 : Nat) +
    ((y - 1601) / 400 : Nat)
  years + (before.sum : Int) + d - 1

def number (cs : List Char) : Option Nat :=
  if cs.all (·.isDigit) then some (cs.foldl (fun (n : Nat) c => 10 * n + (c.toNat - 48)) 0) else none

/-- `receiptInstant`: seconds since 1970, only for the one accepted way of writing a time. -/
def instant (s : String) : Option Int := do
  let cs := s.toList
  let part (i n : Nat) : Option Nat := number ((cs.drop i).take n)
  let y ← part 0 4
  let mo ← part 5 2
  let d ← part 8 2
  let h ← part 11 2
  let mi ← part 14 2
  let sec ← part 17 2
  let off ← part 20 2
  let sign := cs.getD 19 ' '
  if cs.length = 25 ∧ cs.getD 4 ' ' = '-' ∧ cs.getD 7 ' ' = '-' ∧ cs.getD 10 ' ' = 'T' ∧ cs.getD 13 ' ' = ':' ∧
      cs.getD 16 ' ' = ':' ∧ cs.drop 22 = [':', '0', '0'] ∧ 2000 ≤ y ∧ y ≤ 2099 ∧ 1 ≤ mo ∧ mo ≤ 12 ∧ 1 ≤ d ∧
      d ≤ monthDays y mo ∧ h ≤ 23 ∧ mi ≤ 59 ∧ sec ≤ 59 ∧ (sign = '-' ∧ 1 ≤ off ∧ off ≤ 11 ∨ sign = '+' ∧ off ≤ 12) then
    let east : Int := if sign = '-' then -off else off
    some (86400 * dayNumber y mo d + 3600 * h + 60 * mi + sec - 3600 * east)
  else none

/-- A time is read only with its seconds, without a fraction and with a whole hour of offset: always 25 characters that
end in `:00`, so neither `Z` nor half an hour is accepted. -/
@[rule "B-BR-FIS-038"]
theorem a_time_has_seconds_and_a_whole_hour (s : String) (at_ : Int) (h : instant s = some at_) :
    s.toList.length = 25 ∧ s.toList.drop 22 = [':', '0', '0'] ∧ s.toList.getD 10 ' ' = 'T' ∧
      (s.toList.getD 19 ' ' = '-' ∨ s.toList.getD 19 ' ' = '+') := by
  simp only [instant, Option.bind_eq_bind, Option.bind_eq_some_iff] at h
  obtain ⟨_, _, _, _, _, _, _, _, _, _, _, _, _, _, a⟩ := h
  split at a
  · rename_i shape
    obtain ⟨len, _, _, t, _, _, ending, _, _, _, _, _, _, _, _, _, sign⟩ := shape
    exact ⟨len, ending, t, sign.elim (fun x => .inl x.1) (fun x => .inr x.1)⟩
  · simp at a

/-! ### One client for one company of Sorriso -/

def upperOrDigit (c : Char) : Bool := c.isDigit || c.isUpper

def companyShape (s : String) : Bool :=
  let cs := s.toList
  decide (cs.length = 14) && (cs.take 12).all upperOrDigit && (cs.drop 12).all (·.isDigit)

structure Client where
  issuer : String := "ZZTEST00000101"
  city : String := "5107925"
  model : String := "55"
  key : String := ""
  digest : String := ""
  deriving DecidableEq, Repr

/-- The part of `NewRestricted` that reads the scope. The credential and the two contracts are correct in every case. -/
def Client.admitted (c : Client) : Bool :=
  c.city == "5107925" && companyShape c.issuer && c.key == "" && c.digest == "" && (c.model == "55" || c.model == "65")

/-- The sum of the check digit, with the weights 2 to 9 from the right. -/
def weigh (body : List Char) : Nat :=
  (body.reverse.zipIdx.map fun (x : Char × Nat) => (x.1.toNat - 48) * (2 + x.2 % 8)).sum

def checkDigit (body : List Char) : Nat := if weigh body % 11 < 2 then 0 else 11 - weigh body % 11

def month (cs : List Char) : Bool :=
  (cs.head? == some '0' && cs.getD 1 ' ' != '0' && (cs.getD 1 ' ').isDigit) ||
    (cs.head? == some '1' && (cs.getD 1 ' ' == '0' || cs.getD 1 ' ' == '1' || cs.getD 1 ' ' == '2'))

def alphabet : List Char := "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/".toList

/-- The Base64 text of exactly 20 bytes: 27 characters, no leftover bit, and one sign of filling. -/
def digest20 (s : String) : Bool :=
  let cs := s.toList
  decide (cs.length = 28) && (cs.take 27).all alphabet.contains && decide (alphabet.idxOf (cs.getD 26 '+') % 4 = 0) &&
    cs.getD 27 ' ' == '='

/-- The slices of an access key: state, year, month, company, model, series and number, kind of issue, code and digit.
-/
def Client.asks (c : Client) (key digest : String) : Bool :=
  let k := key.toList
  let part (i n : Nat) := (k.drop i).take n
  decide (k.length = 44) && part 0 2 == ['5', '1'] && (part 2 2).all (·.isDigit) && month (part 4 2) &&
    String.ofList (part 6 14) == c.issuer && (part 6 12).all upperOrDigit && (part 18 2).all (·.isDigit) &&
    String.ofList (part 20 2) == c.model && (part 22 12).all (·.isDigit) && k.getD 34 ' ' == '1' &&
    (part 35 9).all (·.isDigit) && k.getD 43 ' ' == Char.ofNat (48 + checkDigit (k.take 43)) && digest20 digest

/-- A client exists only for Sorriso and for one of the two models, and asks only about normal issues of its own company
and model in Mato Grosso. -/
@[rule "B-BR-FIS-MT-001"]
theorem a_client_asks_only_about_its_own_company (c : Client) (key digest : String) (h : c.admitted = true)
    (a : c.asks key digest = true) :
    c.city = "5107925" ∧ (c.model = "55" ∨ c.model = "65") ∧ key.toList.take 2 = ['5', '1'] ∧
      String.ofList ((key.toList.drop 6).take 14) = c.issuer ∧ String.ofList ((key.toList.drop 20).take 2) = c.model ∧
      key.toList.getD 34 ' ' = '1' := by
  simp only [Client.admitted, Bool.and_eq_true, beq_iff_eq, Bool.or_eq_true] at h
  simp only [Client.asks, Bool.and_eq_true, beq_iff_eq, List.drop_zero] at a
  obtain ⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨_, state⟩, _⟩, _⟩, company⟩, _⟩, _⟩, model⟩, _⟩, normal⟩, _⟩, _⟩, _⟩ := a
  exact ⟨h.1.1.1.1, h.2, state, company, model, normal⟩

/-- No key serves two clients of different companies or models. -/
@[rule "B-BR-FIS-MT-001"]
theorem no_key_serves_two_clients (a b : Client) (key d e : String) (x : a.asks key d = true)
    (y : b.asks key e = true) :
    a.issuer = b.issuer ∧ a.model = b.model := by
  simp only [Client.asks, Bool.and_eq_true, beq_iff_eq] at x y
  obtain ⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨_, _⟩, _⟩, _⟩, c1⟩, _⟩, _⟩, m1⟩, _⟩, _⟩, _⟩, _⟩, _⟩ := x
  obtain ⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨_, _⟩, _⟩, _⟩, c2⟩, _⟩, _⟩, m2⟩, _⟩, _⟩, _⟩, _⟩, _⟩ := y
  exact ⟨c1.symm.trans c2, m1.symm.trans m2⟩

/-- The first 43 characters of a key admit one last digit only. -/
@[rule "B-BR-FIS-MT-001"]
theorem a_key_has_one_check_digit (c : Client) (a b d e : String) (x : c.asks a d = true) (y : c.asks b e = true)
    (same : a.toList.take 43 = b.toList.take 43) : a.toList = b.toList := by
  simp only [Client.asks, Bool.and_eq_true, beq_iff_eq, decide_eq_true_eq] at x y
  obtain ⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨l1, _⟩, _⟩, _⟩, _⟩, _⟩, _⟩, _⟩, _⟩, _⟩, _⟩, d1⟩, _⟩ := x
  obtain ⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨l2, _⟩, _⟩, _⟩, _⟩, _⟩, _⟩, _⟩, _⟩, _⟩, _⟩, d2⟩, _⟩ := y
  have last (l : List Char) (n : l.length = 44) : l = l.take 43 ++ [l.getD 43 ' '] := by
    have i : 43 < l.length := by omega
    conv => lhs; rw [← List.take_append_drop 43 l]
    congr 1
    rw [List.drop_eq_getElem_cons i, List.drop_eq_nil_of_le (by omega)]
    simp [i]
  rw [last _ l1, last _ l2, d1, d2, same]

/-- What the service says about itself: 107 is open, 108 and 109 are closed, and anything else decides nothing. -/
def service (environment state code : String) : String :=
  if environment != "2" || state != "51" then "UNCERTAIN" else if code == "107" then "OPEN"
  else if code == "108" || code == "109" then "UNAVAILABLE" else "UNCERTAIN"

/-- The service counts as open only with 107 from the test environment of Mato Grosso. -/
@[rule "B-BR-FIS-MT-001"]
theorem the_service_is_open_only_with_107 (environment state code : String) :
    service environment state code = "OPEN" ↔ environment = "2" ∧ state = "51" ∧ code = "107" := by
  unfold service
  constructor
  · intro h
    split at h
    · exact absurd h (by decide)
    · rename_i a
      split at h
      · rename_i b
        simp only [Bool.or_eq_true, bne_iff_ne, ne_eq, not_or, Decidable.not_not] at a
        exact ⟨a.1, a.2, by simpa using b⟩
      · split at h <;> exact absurd h (by decide)
  · rintro ⟨rfl, rfl, rfl⟩
    rfl

/-! ### Cases for the code -/

def fieldsJson (fields : List Field) : Json := toJson (fields.map fun (f : Field) => [f.1, f.2])

def Reply.json (r : Reply) : Json := Json.mkObj [("lookup", r.lookup), ("top", fieldsJson r.top),
  ("inner", fieldsJson r.inner),
  ("id", r.id), ("processed", r.processed), ("received", r.received), ("trusted", r.trusted)]

/-- The number, the seconds of the reception, the code and the texts of the alerts, or why there is nothing. -/
def Protocol.json (p : Protocol) : Json := Json.mkObj [("number", p.number), ("received", p.received),
  ("status", p.status),
  ("alerts", toJson (p.alerts.map fun (a : String × String) => [a.1, a.2]))]

def Answer.json : Answer → Json
  | .found p => p.json
  | .missing => "NOT_FOUND"
  | .uncertain => "UNCERTAIN"

def alerts5 : List (String × String) :=
  [("0001", "A & <b>"), ("2", String.ofList (List.replicate 255 'é')), ("30", "C"), ("4", "D d"), ("5", "E")]

def put (fields : List Field) (name value : String) : List Field :=
  fields.map fun (f : Field) => if f.1 == name then (name, value) else f

def drop1 (fields : List Field) (name : String) : List Field := fields.filter fun (f : Field) => f.1 != name

/-- Two neighbours in the other order. -/
def swapAt (fields : List Field) (i : Nat) : List Field :=
  fields.take i ++ (match fields.drop i with
    | a :: b :: rest => b :: a :: rest
    | rest => rest)

def replies : List Reply :=
  [false, true].flatMap fun lookup =>
    let outer := if lookup then "100" else "104"
    let base := good lookup outer "100" [] 60 60
    let last := base.inner
    let more (extra : List Field) : Reply := { base with inner := last ++ extra }
    -- Every pair of codes and every size of the group of alerts.
    (["100", "104", "120", "150", "217"].flatMap fun outer =>
      ["100", "120", "150", "101", "104", "110", "204", "217", "302", "1500", " 100"].map fun own =>
        good lookup outer own [] 60 60) ++
    (["100", "120", "150"].map fun code => good lookup (if lookup then code else outer) code alerts5 60 60) ++
    ((List.range 5).map fun n => good lookup outer "120" (alerts5.take n) 60 60) ++
    -- The two clocks.
    ([(-302, 60), (-301, 60), (-300, 60), (-299, 60), (-300, -300), (-301, -301), (0, 0), (60, 59), (60, 61), (61, 60),
        (86400, 90000)] : List (Int × Int)).map (fun (t : Int × Int) => good lookup outer "120" [] t.1 t.2) ++
    -- Alerts out of shape.
    ([[("cMsg", "1")], [("xMsg", "T")], [("xMsg", "T"), ("cMsg", "1")], [("cMsg", "1"), ("cMsg", "2"), ("xMsg", "A"),
      ("xMsg", "B")],
        [("cMsg", "1A"), ("xMsg", "T")], [("cMsg", "12345"), ("xMsg", "T")], [("cMsg", ""), ("xMsg", "T")],
        [("cMsg", "1"), ("xMsg", "")],
        [("cMsg", "1"), ("xMsg", " T")], [("cMsg", "1"), ("xMsg", "T ")],
        [("cMsg", "1"), ("xMsg", String.ofList (List.replicate 256 'é'))],
        [("cMsg", "1"), ("xMsg", "T"), ("cMsg", "2")], [("cMsg", "1"), ("xMsg", "T"), ("xObs", "T")],
        [("xMotivo", "T")], [("cUF", "51")]] ++
      [(List.replicate 6 [("cMsg", "1"), ("xMsg", "T")]).flatten] : List (List Field)).map more ++
    [{ base with inner := last.take 6 ++ [("cMsg", "1"), ("xMsg", "T")] ++ last.drop 6 },
      { base with top := base.top.take 6 ++ [("cMsg", "1")] ++ base.top.drop 6 }] ++
    -- Each element missing, twice, empty, wrong or out of its place, at both levels.
    ((names last).flatMap fun n => [{ base with inner := drop1 last n }, { base with inner := last ++ [(n, "T")] },
      { base with inner := put last n "" }, { base with inner := put last n "9" }]) ++
    ((names base.top).filter (· != "protNFe")).flatMap (fun n => [{ base with top := drop1 base.top n },
      { base with top := put base.top n "" }, { base with top := put base.top n "9" },
      { base with top := base.top ++ [(n, "2")] }]) ++
    ((List.range 7).map fun i => { base with inner := swapAt last i }) ++ ((List.range 7).map fun i =>
      { base with top := swapAt base.top i }) ++
    -- The number and its own mark.
    (["15126000000000", "151260000000001", "1512600000000012", "15126000000000123", "151260000000001234",
      "15126000000000A"].map fun n =>
      { base with inner := put last "nProt" n, id := "ID" ++ n }) ++
    [{ base with id := "" }, { base with id := "ID151260000000002" }, { base with id := "151260000000001" },
     { base with trusted := false },
      { base with top := base.top ++ [("protNFe", "")] }, { base with top := base.top ++ [("xObs", "T")] },
      { base with top := base.top ++ [("nProt", "151260000000001")] }] ++
    -- Nothing was found.
    (["100", "217", "101", "104"].flatMap fun code => [{ base with top := put (drop1 base.top "protNFe") "cStat" code },
      { base with top := put (drop1 base.top "protNFe") "cStat" code, trusted := false },
      { base with top := put (put (drop1 base.top "protNFe") "cStat" code) "chNFe" "9" },
      { base with top := put (put (drop1 base.top "protNFe") "cStat" code) "tpAmb" "1" }])

def replyCases : Array Json := (replies.map fun r => vector r.json (Json.mkObj
  [("read", r.read.json), ("archived", (r.archived.map Protocol.json).getD "UNCERTAIN")])).toArray

def Batch.json (b : Batch) : Json := Json.mkObj [("model", b.model), ("lot", b.lot), ("original", b.original),
  ("frozen", b.frozen),
  ("leaf", b.leaf), ("sale", b.sale), ("policy", b.policy)]

def batches : List Batch :=
  let base : Batch := {}
  [base, { base with model := "65" }, { base with frozen := false }, { base with leaf := false },
   { base with sale := false }] ++
  ([0, 1, 999999999999999, 1000000000000000, 18446744073709551615].map fun n => { base with lot := n }) ++
  (["edited", "empty", "over"].map fun o => { base with original := o }) ++
  (["refuses", "other", "absent"].map fun p => { base with policy := p })

def batchCases : Array Json := (batches.map fun b => vector b.json (toJson b.admitted)).toArray

def times : List String :=
  ["2026-12-22T11:00:00-04:00", "2026-12-22T10:00:00-05:00", "2026-12-22T15:00:00+00:00", "2026-12-22T15:00:00-00:00",
   "2026-12-22T15:00:00Z",
    "2026-12-22T11:00:00.0-04:00", "2026-12-22T11:00:00.5-04:00", "2026-12-22T11:00-04:00", "2026-12-22T11:00:00",
    "2026-12-22 11:00:00-04:00",
    "2026-12-22t11:00:00-04:00", "2026-12-22T11:00:00-0400", "2026-12-22T11:00:00-04", "2026-12-22T11:00:00-04:30",
    "2026-12-22T11:00:00 -04:00",
    "1999-12-31T23:59:59-04:00", "2000-01-01T00:00:00-04:00", "2000-02-29T00:00:00-04:00", "2099-12-31T23:59:59-04:00",
    "2100-01-01T00:00:00-04:00",
    "2024-02-29T00:00:00-04:00", "2026-02-29T00:00:00-04:00", "2026-02-28T23:59:59-04:00", "2026-04-31T00:00:00-04:00",
    "2026-04-30T00:00:00-04:00",
    "2026-13-01T00:00:00-04:00", "2026-00-01T00:00:00-04:00", "2026-01-00T00:00:00-04:00", "2026-01-32T00:00:00-04:00",
    "2026-01-31T24:00:00-04:00",
    "2026-01-31T23:60:00-04:00", "2026-01-31T23:59:60-04:00", "2026-1-31T23:59:59-04:00", "2O26-01-31T23:59:59-04:00",
    "", "bad",
    "2026-07-01T00:00:00-04:00", "2026-08-31T12:34:56-04:00", "2026-11-30T12:34:56-04:00",
    "2026-03-01T00:00:00+12:00"] ++
  ((List.range 14).flatMap fun h =>
    let two := (if h < 10 then "0" else "") ++ toString h
    ["2027-03-01T06:07:08-" ++ two ++ ":00", "2027-03-01T06:07:08+" ++ two ++ ":00"])

def timeCases : Array Json := #[vector (toJson times) (toJson (times.map instant))]

def clients : List Client :=
  let base : Client := {}
  [base, { base with model := "65" }] ++ (["", "57", "59", "NFSE", "5", "555"].map fun m => { base with model := m }) ++
  (["", "5103403", "5107926", "510792", "51079250"].map fun c => { base with city := c }) ++
  (["", "11222333000181", "ZZTEST0000010", "ZZTEST000001011", "zztest00000101", "ZZTEST0000010A", "ZZ.TEST0000101",
    "ZZTEST000001AA"].map fun i =>
    { base with issuer := i }) ++
  [{ base with key := "9" }, { base with digest := "9" }]

def clientCases : Array Json := (clients.map fun c => vector (Json.mkObj
  [("issuer", c.issuer), ("city", c.city), ("model", c.model), ("key", c.key), ("digest", c.digest)])
    (toJson c.admitted)).toArray

/-- A key with its right last digit. -/
def closed (body : String) : String := body ++ toString (checkDigit body.toList)

def questions : List (Client × List (String × String)) :=
  let base : Client := {}
  let sound := "AAAAAAAAAAAAAAAAAAAAAAAAAAA="
  let body := "512612ZZTEST000001015500100000000714826153" ++ "7"
  let change (i : Nat) (c : Char) : String := String.ofList (body.toList.take i ++ [c] ++ body.toList.drop (i + 1))
  let slice (i : Nat) (text : String) : String :=
    String.ofList (body.toList.take i ++ text.toList ++ body.toList.drop (i + text.length))
  let whole := (List.range 10).map fun d => (body ++ toString d, sound)
  let digits := (List.range 43).map fun i => (closed (change i '2'), sound)
  let letters := (List.range 43).map fun i => (closed (change i 'B'), sound)
  let small := [0, 6, 17, 22].map fun i => (closed (change i 'b'), sound)
  let months := ["00", "01", "09", "10", "12", "13", "19", "20", "0A", "1A"].map fun m => (closed (slice 4 m), sound)
  let models := ["55", "65", "57", "56"].map fun m => (closed (slice 20 m), sound)
  let companies := ["ZZTEST00000101", "ZZTEST00000102", "YYTEST00000101", "11222333000181"].map fun m =>
    (closed (slice 6 m), sound)
  let kinds := ["1", "2", "5", "6", "7", "9", "0"].map fun m => (closed (slice 34 m), sound)
  let codes := (List.range 24).map fun i => (closed (slice 35 ("0000" ++ toString (1000 + 37 * i))), sound)
  let good := closed body
  let lengths := [("", sound), (body, sound), (good ++ "0", sound), (good ++ "/", sound), (good, ""), (good, "AA==")]
  let marks := ["AAAAAAAAAAAAAAAAAAAAAAAAAAAA", "AAAAAAAAAAAAAAAAAAAAAAAAAAE=", "AAAAAAAAAAAAAAAAAAAAAAAAAAB=",
    "AAAAAAAAAAAAAAAAAAAAAAAAAA==",
    "AAAAAAAAAAAAAAAAAAAAAAAAAA8=", "AAAAAAAAAAAAAAAAAAAAAAAAAA+=", "AAAAAAAAAAAAAAAAAAAAAAAAAA0=",
    "++//AAAAzz99AAAAAAAAAAAAAAY=", "AAAA-AAAAAAAAAAAAAAAAAAAAAA=",
    "AAAAAAAAAAAAAAAAAAAAAAAAAAA", "AAAAAAAAAAAAAAAAAAAAAAAAAAA=A", "=AAAAAAAAAAAAAAAAAAAAAAAAAAA",
    "AAAAAAAAAAAAAAAAAAAAAAAAAAA=\n",
    "AAAAAAAAAAAAAAAAAAAAAAAAAA\n="].map fun d => (good, d)
  [(base, whole ++ digits ++ letters ++ small ++ months ++ models ++ companies ++ kinds ++ codes ++ lengths ++ marks),
    ({ base with model := "65" }, models), ({ base with issuer := "11222333000181" }, companies),
    ({ base with issuer := "YYTEST00000101", model := "65" }, companies ++ models)]

def questionCases : Array Json := (questions.map fun (q : Client × List (String × String)) => vector (Json.mkObj
  [("issuer", q.1.issuer), ("model", q.1.model), ("asks", toJson (q.2.map fun (a : String × String) => [a.1, a.2]))])
  (toJson (q.2.map fun (a : String × String) => q.1.asks a.1 a.2))).toArray

def serviceCases : Array Json := (([("2", "51"), ("1", "51"), ("2", "35"), ("", "51")] : List
  (String × String)).flatMap fun p =>
  ["107", "108", "109", "100", "106", "110", "1070", "217", "999", "0"].map fun code =>
    vector (toJson [p.1, p.2, code]) (toJson (service p.1 p.2 code))).toArray

def vectors : List Vectors :=
  [⟨"fis3/authority-reply", ["B-BR-FIS-038", "B-BR-FIS-046", "B-BR-FIS-102", "B-BR-FIS-103"], replyCases⟩,
    ⟨"fis3/batch-admission", ["B-BR-FIS-038"], batchCases⟩, ⟨"fis3/reply-time", ["B-BR-FIS-038"], timeCases⟩,
    ⟨"fis3/restricted-client", ["B-BR-FIS-MT-001"], clientCases⟩, ⟨"fis3/access-key", ["B-BR-FIS-MT-001"],
     questionCases⟩,
    ⟨"fis3/service-status", ["B-BR-FIS-MT-001"], serviceCases⟩]

end Abastevo.Fis3Protocol
