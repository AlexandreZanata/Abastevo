import Abastevo.Kernel.Contract

/-! Search in a dated copy of a public code table (B-BR-FIS-269, `docs/enterprise/fiscal/code-tables.md`;
`adapters/codes/index.go` and `application/codes.go`). The entries are already in code order, with the text folded to
capitals without accents. -/

namespace Abastevo.Fis1Codes

open Lean

def most : Nat := 20

structure Entry where
  code : List Char
  folded : List Char
  deriving DecidableEq, Repr

/-- Is the word a part of the text? -/
def inside (w : List Char) : List Char → Bool
  | [] => w.isEmpty
  | c :: rest => w.isPrefixOf (c :: rest) || inside w rest

/-- What a query asks for: the start of a code, or words in any order. -/
inductive Asked | code (digits : List Char) | words (all : List (List Char))
  deriving DecidableEq, Repr

def Asked.meets : Asked → Entry → Bool
  | code d, e => d.isPrefixOf e.code
  | words all, e => all.all fun w => inside w e.folded

/-- Points only separate the groups of a code; a query without any other sign asks for a code. The texts of the model
have no accent: folding belongs to the municipality package. -/
def ask (query : List Char) : Asked :=
  let digits := query.filter (· ≠ '.')
  if digits ≠ [] ∧ digits.all Char.isDigit = true then .code digits
  else .words ((String.ofList (query.map Char.toUpper)).splitOn " " |>.map (·.toList) |>.filter (· ≠ []))

structure Answer where
  found : List Entry
  more : Bool
  deriving DecidableEq, Repr

/-- `Search`, one entry after the other: it stops at the first match that does not fit. -/
def scan (a : Asked) : List Entry → List Entry → Answer
  | [], found => ⟨found, false⟩
  | e :: rest, found =>
    if a.meets e then (if found.length = most then ⟨found, true⟩ else scan a rest (found ++ [e])) else scan a rest found

def search (query : List Char) (table : List Entry) : Answer :=
  match ask query with
  | .words [] => ⟨[], false⟩
  | a => scan a table []

theorem scan_answer (a : Asked) (table : List Entry) : ∀ found : List Entry, found.length ≤ most →
    scan a table found = ⟨(found ++ table.filter a.meets).take most, decide (most < (found ++
        table.filter a.meets).length)⟩ := by
  induction table with
  | nil => intro found h; simp [scan, List.take_of_length_le h]; omega
  | cons e rest ih =>
    intro found h
    simp only [scan]
    split
    · rename_i m
      split
      · rename_i full
        have kept : (found ++ (e :: rest).filter a.meets).take most = found := by rw [← full]; exact List.take_left ..
        have left : decide (most < (found ++ (e :: rest).filter a.meets).length) = true := by
          rw [List.filter_cons_of_pos m]
          simp only [List.length_append, List.length_cons, decide_eq_true_eq]; omega
        rw [kept, left]
      · rename_i room
        rw [ih _ (by simp; omega)]
        simp [m]
    · rename_i m
      rw [ih _ h]; simp [m]

/-- The answer is the first twenty entries that match, in the order of the codes, and it says that more exist exactly
when some match was left out. -/
@[rule "B-BR-FIS-269"]
theorem twenty_in_code_order_and_more_is_said (query : List Char) (table : List Entry) (asks : ask query ≠ .words []) :
    (search query table).found = (table.filter (ask query).meets).take most ∧
      ((search query table).more = true ↔ most < (table.filter (ask query).meets).length) := by
  have e : search query table = scan (ask query) table [] := by
    unfold search
    split
    · rename_i h; exact absurd h asks
    · rfl
  rw [e, scan_answer _ _ [] (by simp)]
  simp

/-- Every candidate matches what was typed, comes from the table and keeps its place in it: nothing is ranked. -/
@[rule "B-BR-FIS-269"]
theorem a_candidate_is_never_ranked (query : List Char) (table : List Entry) :
    (search query table).found.length ≤ 20 ∧ (search query table).found.Sublist table ∧
      ∀ e ∈ (search query table).found, (ask query).meets e = true := by
  by_cases asks : ask query = .words []
  · have : search query table = ⟨[], false⟩ := by unfold search; rw [asks]
    simp [this]
  · obtain ⟨a, _⟩ := twenty_in_code_order_and_more_is_said query table asks
    rw [a]
    refine ⟨List.length_take_le .., (List.take_sublist ..).trans List.filter_sublist, fun e m => ?_⟩
    exact (List.mem_filter.1 (List.mem_of_mem_take m)).2

/-- The order of the typed words does not change the answer. -/
@[rule "B-BR-FIS-269"]
theorem the_order_of_the_words_is_free (a b : List (List Char)) (e : Entry) (same : a.Perm b) :
    (Asked.words a).meets e = (Asked.words b).meets e := same.all_eq

/-! ### What can be asked -/

/-- `unicode.IsControl`. -/
def control (c : Char) : Bool := decide (c.toNat < 32 ∨ (127 ≤ c.toNat ∧ c.toNat < 160))

/-- `unicode.IsSpace`: what `strings.TrimSpace` takes away. -/
def blank (c : Char) : Bool :=
  decide ((9 ≤ c.toNat ∧ c.toNat ≤ 13) ∨ (8192 ≤ c.toNat ∧ c.toNat ≤ 8202) ∨
    c.toNat ∈ [32, 133, 160, 5760, 8232, 8233, 8239, 8287, 12288])

/-- `CodeQuery.Valid`: two to eighty signs, without outer spaces or control signs, in one of the three tables. -/
def valid (table : String) (query : List Char) : Bool :=
  decide (table ∈ ["NATIONAL_SERVICE", "NBS", "IBGE_CITY"]) && decide (2 ≤ query.length ∧ query.length ≤ 80) &&
    !query.head?.any blank && !query.getLast?.any blank && query.all fun c => !control c

/-- A query of spaces only never searches: the first and the last sign are neither a space of any alphabet nor a
control sign. -/
@[rule "B-BR-FIS-269"]
theorem a_query_has_two_to_eighty_signs (table : String) (query : List Char) (h : valid table query = true) :
    2 ≤ query.length ∧ query.length ≤ 80 ∧
      ∃ first middle last, query = first :: (middle ++ [last]) ∧ blank first = false ∧ blank last = false ∧
        ∀ c ∈ query, control c = false := by
  simp only [valid, Bool.and_eq_true, decide_eq_true_eq, List.all_eq_true, Bool.not_eq_true'] at h
  obtain ⟨⟨⟨⟨_, low, high⟩, head⟩, tail⟩, all⟩ := h
  refine ⟨low, high, ?_⟩
  match query, low with
  | first :: next :: rest, _ =>
    have split := List.dropLast_concat_getLast (List.cons_ne_nil next rest)
    refine ⟨first, (next :: rest).dropLast, (next :: rest).getLast (List.cons_ne_nil _ _), by rw [split], ?_, ?_, all⟩
    · simpa using head
    · simpa [List.getLast?_cons_cons, List.getLast?_eq_some_getLast (List.cons_ne_nil next rest)] using tail

/-! ### Cases for the code -/

def str (s : List Char) : String := String.ofList s

/-- A synthetic table: the entry in place `i` has the code 100000 + 37 i and a text made from its number. -/
def table (n : Nat) : List Entry :=
  let kinds := ["OIL CHANGE", "TYRE REPAIR", "CAR WASH", "OIL FILTER", "ENGINE REPAIR AND OIL"]
  (List.range n).map fun i => ⟨(toString (100000 + 37 * i)).toList, (kinds.getD (i % 5) "" ++ " " ++ toString i).toList⟩

def searchCases : List Json :=
  let queries := ["oil", "repair oil", "oil repair", "OIL", "wash car", "car  wash", "10", "100", "1000", "10.00",
      "1.0.0.0", "100000", "1000000",
    "999", "..", "10a", "nothing", "oil nothing", "epai", "e 1", "tyre", "filter", "2 oil"]
  [0, 1, 4, 5, 33, 34, 50, 51, 99, 100, 101].flatMap fun n => queries.map fun (q : String) =>
    let a := search q.toList (table n)
    vector (Json.mkObj [("size", n), ("query", q)]) (Json.mkObj [("codes", toJson (a.found.map fun e => str e.code)),
        ("more", a.more)])

def queryCases : List Json :=
  let one (t : String) (q : List Char) : Json := vector (toJson [t, str q]) (valid t q)
  let x (n : Nat) : List Char := List.replicate n 'x'
  ["NATIONAL_SERVICE", "NBS", "IBGE_CITY", "", "nbs", "CST"].flatMap (fun t => [one t (x 2), one t (x 1)]) ++
  ([[], x 1, x 2, x 80, x 81, " xx".toList, "xx ".toList, "x x".toList, ['x', Char.ofNat 10, 'x'],
      ['x', 'x', Char.ofNat 9], ['x', Char.ofNat 31],
    ['x', Char.ofNat 127], List.replicate 80 (Char.ofNat 231), List.replicate 81 (Char.ofNat 231),
        ['x', Char.ofNat 0]] : List (List Char)).map (one "NBS") ++
  -- Control signs and spaces outside ASCII, before, inside and after the text.
  ([128, 133, 159, 160, 5760, 8192, 8195, 8202, 8203, 8232, 8233, 8239, 8287, 12288] : List Nat).flatMap fun n =>
    [[Char.ofNat n, 'x', 'x'], ['x', Char.ofNat n, 'x'], ['x', 'x', Char.ofNat n]].map (one "NBS")

def vectors : List Vectors :=
  [ ⟨"fis1/code-search", ["B-BR-FIS-269"], searchCases.toArray⟩, ⟨"fis1/code-query", ["B-BR-FIS-269"],
      queryCases.toArray⟩ ]

end Abastevo.Fis1Codes
