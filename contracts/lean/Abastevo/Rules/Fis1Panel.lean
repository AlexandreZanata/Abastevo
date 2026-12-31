import Abastevo.Kernel.Contract

/-! Two decisions of the Fiscal panel, made in the browser: the local statement file (`docs/enterprise/fiscal/cash.md`,
`business-web/src/fiscalcash.ts`) and the notice of ending keys (`clients.md`, `business-web/src/fiscalclients.ts`). -/

namespace Abastevo.Fis1Panel

open Lean

/-! ### The statement file (B-BR-FIS-015) -/

abbrev Text := List Char

inductive Direction | in_ | out
  deriving DecidableEq, Repr

structure Line where
  number : Nat
  reference : Text
  direction : Direction
  amount : Nat
  deriving DecidableEq, Repr

def digit (c : Char) : Bool := decide (48 ≤ c.toNat ∧ c.toNat ≤ 57)
def plain (c : Char) : Bool := digit c || decide (65 ≤ c.toNat ∧ c.toNat ≤ 90)

/-- Six to sixty-four capitals, digits, dashes and underscores, starting with a capital or a digit. -/
def referenceOk (s : Text) : Bool :=
  decide (6 ≤ s.length ∧ s.length ≤ 64) && (s.head?.any plain) && s.all fun c => plain c || c == '_' || c == '-'

def number (s : Text) : Nat := s.foldl (fun n c => n * 10 + (c.toNat - 48)) 0

/-- Centavos without a sign, a separator or a zero in front, up to the largest amount of the ledger. -/
def amountOk (s : Text) : Bool :=
  decide (1 ≤ s.length ∧ s.length ≤ 13) && s.all digit && s.head? != some '0' && decide (number s ≤ 1000000000000)

/-- The text between separators; a carriage return belongs to the end of its line. -/
def split (at_ : Char) (carriage : Bool) (cell : Text) : Text → List Text
  | [] => [cell]
  | c :: rest =>
    if c = at_ then cell :: split at_ carriage [] rest
    else if carriage = true ∧ c = '\r' ∧ rest.head? = some at_ then cell :: split at_ carriage [] rest.tail
    else split at_ carriage (cell ++ [c]) rest
termination_by t => t.length
decreasing_by all_goals (simp_wf; try omega)

def row (s : Text) : Option (Text × Direction × Nat) :=
  match split ';' false [] s with
  | [reference, sign, amount] =>
    if referenceOk reference && amountOk amount then
      if sign = "ENTRADA".toList then some (reference, .in_, number amount)
      else if sign = "SAIDA".toList then some (reference, .out, number amount) else none
    else none
  | _ => none

def scan : Nat → List Text → List Text → Option (List Line)
  | _, _, [] => some []
  | n, used, s :: rest =>
    match row s with
    | none => none
    | some (reference, direction, amount) =>
      if used.contains reference then none
      else (scan (n + 1) (reference :: used) rest).map (⟨n, reference, direction, amount⟩ :: ·)

def header : Text := "referencia;sentido;valor_centavos".toList

/-- `statementLines` for a file that is not XML. One empty line at the end is only the end of the last one. -/
def lines (file : Text) : Option (List Line) :=
  let text := if file.head? = some '\uFEFF' then file.tail else file
  let all := split '\n' true [] text
  let all := if all.getLast? = some [] then all.dropLast else all
  match all with
  | [] => none
  | first :: rest => if first = header ∧ 1 ≤ rest.length ∧ rest.length ≤ 500 then scan 2 [] rest else none

/-- `statementCandidates`: `free` says that the payment is an original one, not yet checked or reversed. -/
def candidates (free : Bool) (direction : Direction) (whole : Nat) (file : Text) : Option (List Line) :=
  if free then (lines file).map (·.filter fun l => l.direction = direction ∧ l.amount = whole) else none

theorem scan_all (rest : List Text) : ∀ (n : Nat) (used : List Text) (out : List Line), scan n used rest = some out →
    out.length = rest.length ∧ (∀ s ∈ rest, row s ≠ none) ∧ (out.map (·.reference)).Nodup ∧
      (∀ l ∈ out, l.reference ∉ used) := by
  induction rest with
  | nil => intro n used out h; simp only [scan, Option.some.injEq] at h; subst h; simp
  | cons s rest ih =>
    intro n used out h
    simp only [scan] at h
    split at h
    · cases h
    · rename_i reference direction amount found
      split at h
      · cases h
      · rename_i fresh
        obtain ⟨tail, ht, e⟩ := Option.map_eq_some_iff.1 h
        subst e
        obtain ⟨len, all, nodup, away⟩ := ih _ _ _ ht
        simp only [List.contains_eq_mem, decide_eq_true_eq] at fresh
        refine ⟨by simp [len], ?_, ?_, ?_⟩
        · intro x m
          rcases List.mem_cons.1 m with e | m
          · subst e; simp [found]
          · exact all x m
        · simp only [List.map_cons, List.nodup_cons, List.mem_map, not_exists, not_and]
          exact ⟨fun l m e => away l m (by simp [e]), nodup⟩
        · intro l m
          rcases List.mem_cons.1 m with e | m
          · subst e; exact fresh
          · exact fun u => away l m (List.mem_cons_of_mem _ u)

/-- Only the rows with the amount and the direction of the payment are offered, and the answer never says which one is
right: two equal rows are both there. -/
@[rule "B-BR-FIS-015"]
theorem only_the_same_amount_and_direction (free : Bool) (direction : Direction) (whole : Nat) (file : Text)
    (out : List Line) (h : candidates free direction whole file = some out) :
    free = true ∧ ∃ all, lines file = some all ∧ ∀ l, l ∈ out ↔ l ∈ all ∧ l.direction = direction ∧
        l.amount = whole := by
  unfold candidates at h
  split at h
  · rename_i f
    obtain ⟨all, ha, e⟩ := Option.map_eq_some_iff.1 h
    subst e
    exact ⟨f, all, ha, fun l => by simp⟩
  · cases h

theorem lines_ok (file : Text) (all : List Line) (h : lines file = some all) :
    ∃ rest : List Text, 1 ≤ rest.length ∧ rest.length ≤ 500 ∧ scan 2 [] rest = some all := by
  unfold lines at h
  dsimp only at h
  split at h
  · cases h
  · rename_i first rest _
    split at h
    · rename_i c; exact ⟨rest, c.2.1, c.2.2, h⟩
    · cases h

/-- A file is read whole or not at all: one to five hundred rows, each of them well formed, with no repeated
reference. -/
@[rule "B-BR-FIS-015"]
theorem a_file_is_read_whole_or_refused (file : Text) (all : List Line) (h : lines file = some all) :
    1 ≤ all.length ∧ all.length ≤ 500 ∧ (all.map (·.reference)).Nodup := by
  obtain ⟨rest, low, high, s⟩ := lines_ok file all h
  obtain ⟨len, _, nodup, _⟩ := scan_all _ _ _ _ s
  exact ⟨by omega, by omega, nodup⟩

/-- One wrong row refuses everything, also when it has nothing to do with the payment. -/
@[rule "B-BR-FIS-015"]
theorem one_wrong_row_refuses_the_file (before after : List Text) (s : Text) (n : Nat) (wrong : row s = none) :
    scan n [] (before ++ s :: after) = none := by
  cases h : scan n [] (before ++ s :: after) with
  | none => rfl
  | some out => exact absurd wrong ((scan_all _ _ _ _ h).2.1 s (by simp))

/-! ### Keys that end soon (B-BR-FIS-237) -/

structure Key where
  client : Text
  /-- The end in milliseconds. -/
  ends : Int
  deriving DecidableEq, Repr

def fortnight : Int := 14 * 86400000

/-- `endingSoon`, at the time that the clock of the device shows. -/
def soon (now : Int) (keys : List Key) : List Key :=
  ((keys.filter fun k => k.ends ≤ now + fortnight).mergeSort fun a b => a.ends ≤ b.ends).map
    fun k => { k with client := k.client.take 8 }

/-- The notice has each key that ends within fourteen days and no other, earliest first, and of each one only the first
eight signs of the client and the end. -/
@[rule "B-BR-FIS-237"]
theorem the_notice_names_each_ending_key (now : Int) (keys : List Key) :
    (∀ s, s ∈ soon now keys ↔ ∃ k ∈ keys, k.ends ≤ now + fortnight ∧ s = ⟨k.client.take 8, k.ends⟩) ∧
      (soon now keys).Pairwise (fun a b => a.ends ≤ b.ends) ∧ ∀ s ∈ soon now keys, s.client.length ≤ 8 := by
  refine ⟨fun s => ?_, ?_, fun s m => ?_⟩
  · simp only [soon, List.mem_map, List.mem_mergeSort, List.mem_filter, decide_eq_true_eq]
    constructor
    · rintro ⟨k, ⟨a, b⟩, e⟩; exact ⟨k, a, b, e.symm⟩
    · rintro ⟨k, a, b, e⟩; exact ⟨k, ⟨a, b⟩, e.symm⟩
  · unfold soon
    rw [List.pairwise_map]
    have := List.pairwise_mergeSort (le := fun a b : Key => decide (a.ends ≤ b.ends))
      (fun a b c x y => by simp only [decide_eq_true_eq] at *; omega)
      (fun a b => by simp only [Bool.or_eq_true, decide_eq_true_eq]; omega)
      (keys.filter fun k => decide (k.ends ≤ now + fortnight))
    exact this.imp (by intro a b h; simpa using h)
  · simp only [soon, List.mem_map] at m
    obtain ⟨k, _, e⟩ := m
    subst e; simp only [List.length_take]; omega

/-! ### Cases for the code -/

def str (s : Text) : String := String.ofList s

def fileCases : List Json :=
  let head := str header
  let one (free : Bool) (d : Direction) (whole : Nat) (file : String) : Json :=
    vector (Json.mkObj [("free", free), ("direction", if d = .in_ then "IN" else "OUT"), ("whole", whole),
        ("file", file)])
      (match candidates free d whole file.toList with
        | none => Json.null
        | some out => toJson (out.map fun l => Json.mkObj [("line", l.number), ("reference", str l.reference)]))
  let sample := "TEST-123;ENTRADA;2500"
  let whole := head ++ "\r\nTEST-222;SAIDA;2500\r\n" ++ sample ++ "\r\nMATCH2;ENTRADA;2499\r\nTEST-777;ENTRADA;2500\r\n"
  let many (n : Nat) : String := (List.range n).foldl (fun s i => s ++ "\nROW-" ++ toString (100 + i) ++ ";SAIDA;" ++
      toString (1 + i % 250)) head
  let bad := ["TEST-123;SAIDA;1200", "OTHER3;ENTRADA;0", "OTHER3;SAIDA;02500", "OTHER3;SAIDA;2500;PRIVATE",
      "OTHER3;IN;2500",
    "OTHER3;entrada;2500", "OTHER3;ENTRADA;2500.00", "OTHER3;ENTRADA;1000000000001", "OTHER3;ENTRADA;10000000000000",
        "OTHER3;SAIDA;1e3",
    "OTHER3;SAIDA;+2500", "OTHER3;SAIDA;-1", "OTHER3;SAIDA;", "OTHER3;SAIDA", "OTHER3;SAIDA;2500\r\r",
        " OTHER3;SAIDA;2500", "OTHER3 ;SAIDA;2500",
    "abc123;SAIDA;20", "=FORMULA;SAIDA;2500", "\"OTHER3\";SAIDA;2500", "OTHE3;SAIDA;2500", "-OTHER3;SAIDA;2500",
        "_OTHER3;SAIDA;2500", "", "\n",
    ";;", "OTHER3;SAIDA;2500;"]
  let good := ["OTHER3;ENTRADA;1000000000000", "OTHER3;SAIDA;1", "O-T_E3;ENTRADA;2500", "000000;SAIDA;2500",
      "OTHER3;SAIDA;2500\r",
    String.ofList (List.replicate 64 'A') ++ ";ENTRADA;2500"]
  [ one true .in_ 2500 whole, one true .out 2500 whole, one true .in_ 2499 whole, one true .in_ 1 whole,
      one false .in_ 2500 whole,
    one true .in_ 2500 ("\uFEFF" ++ whole), one true .in_ 2500 ("\uFEFF\uFEFF" ++ whole), one true .in_ 2500 head,
        one true .in_ 2500 (head ++ "\n"),
    one true .in_ 2500 "", one true .in_ 2500 ("\n" ++ whole), one true .in_ 2500 (head ++ ";conta\n" ++ sample),
        one true .in_ 2500 (head.toUpper ++ "\n" ++ sample),
    one true .in_ 2500 sample, one true .in_ 2500 (head ++ "\n" ++ sample),
        one true .in_ 2500 (head ++ "\n" ++ sample ++ "\n"),
    one true .in_ 2500 (head ++ "\n" ++ sample ++ "\n\n"), one true .in_ 2500 (head ++ "\r" ++ sample),
    one true .in_ 2500 (head ++ "\n" ++ String.ofList (List.replicate 65 'A') ++ ";ENTRADA;2500"),
        one true .out 7 (many 500), one true .out 7 (many 501) ] ++
  (bad ++ good).flatMap (fun s => [one true .in_ 2500 (head ++ "\n" ++ sample ++ "\n" ++ s),
      one true .out 2500 (head ++ "\n" ++ s ++ "\n" ++ sample)])

def noticeCases : List Json :=
  let now : Int := 1800000000000
  let name (n : Nat) : Text := ("7b0e2a5" ++ toString n ++ "-0000-4000-8000-00000000000" ++ toString n).toList
  let one (ends : List Int) : Json :=
    let keys := (List.range ends.length).zipWith (fun i e => (⟨name i, now + e⟩ : Key)) ends
    let rows (l : List Key) : Json := toJson (l.map fun k => Json.mkObj [("id", str k.client), ("ends", k.ends)])
    vector (Json.mkObj [("now", now), ("keys", rows keys)]) (rows (soon now keys))
  let day : Int := 86400000
  [ one [], one [14 * day], one [14 * day + 1], one [14 * day - 1], one [0], one [-day], one [90 * day],
      one [15 * day, 14 * day, day, 60 * day],
    one [3 * day, 2 * day, day], one [day, 2 * day, 3 * day], one [2 * day, day, 2 * day, day],
        one [14 * day, 14 * day + 1, -1, 1, 0, 14 * day],
    one [20 * day, 30 * day] ]

def vectors : List Vectors :=
  [ ⟨"fis1/panel-statement", ["B-BR-FIS-015"], fileCases.toArray⟩, ⟨"fis1/panel-keys", ["B-BR-FIS-237"],
      noticeCases.toArray⟩ ]

end Abastevo.Fis1Panel
