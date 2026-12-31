import Abastevo.Kernel.Contract

/-! The page of the ANP with the files of fines: which file is read, under which period, and which one is only told
(`docs/backend/anp-ingestion.md`, B-BR-FINE-01 and B-BR-FINE-02). -/

namespace Abastevo.DefenseFine

open Lean

/-! ### The name of a file: `native.FineResourcePeriod` -/

def start : List Char := "multas-aplicadas-".toList
def ending : List Char := ".csv".toList

/-- The files of 2016 to 2024: each has its own form, so each is known by its whole name. -/
def historical : List (List Char × String) :=
  [ ("multas-aplicadas-2016a2019.csv".toList, "2016-2019"), ("multas-aplicadas-2020.csv".toList, "2020"),
    ("multas-2021-junho22.xlsx".toList, "2021"), ("multas-aplicadas-2022.csv".toList, "2022"),
    ("multas-aplicadas-2023.csv".toList, "2023"), ("multas-aplicadas-2024.csv".toList, "2024") ]

def number (digits : List Char) : Nat := digits.foldl (fun n c => n * 10 + (c.toNat - 48)) 0

/-- A file of the form of 2025: four digits between the fixed parts, from 2025 on. -/
def current (name : List Char) : Option (List Char) :=
  let middle := (name.drop start.length).take 4
  if name = start ++ middle ++ ending ∧ middle.length = 4 ∧ middle.all Char.isDigit = true ∧ 2025 ≤ number middle then
    some middle
  else none

def period (name : List Char) : Option String :=
  match current name with
  | some year => some (String.ofList year)
  | none => (historical.find? (fun h => h.1 = name)).map (·.2)

/-- The file of a year from 2025 on is read under that year, whatever the year is: nobody has to add it to a list. -/
@[rule "B-BR-FINE-01"]
theorem a_new_year_is_read_by_its_name (a b c d : Char) (digits : [a, b, c, d].all Char.isDigit = true)
    (h : 2025 ≤ number [a, b, c, d]) :
    period (start ++ [a, b, c, d] ++ ending) = some (String.ofList [a, b, c, d]) := by
  have m : ((start ++ [a, b, c, d] ++ ending).drop start.length).take 4 = [a, b, c, d] := by
    rw [List.append_assoc, List.drop_left]
    simp
  unfold period current
  simp only [m]
  simp [digits, h]

/-- No other file gets a period: it is one year of the current form or one of the six files that have their own. -/
@[rule "B-BR-FINE-01"]
theorem every_other_name_has_no_period (name : List Char) (p : String) (h : period name = some p) :
    (∃ year : List Char, year.length = 4 ∧ 2025 ≤ number year ∧ name = start ++ year ++ ending ∧
      p = String.ofList year) ∨ (name, p) ∈ historical := by
  unfold period at h
  split at h
  · rename_i year k
    unfold current at k
    simp only at k
    split at k
    · rename_i facts
      injection k with k
      injection h with h
      subst k
      exact Or.inl ⟨_, facts.2.1, facts.2.2.2, facts.1, h.symm⟩
    · cases k
  · right
    simp only [Option.map_eq_some_iff] at h
    obtain ⟨entry, found, same⟩ := h
    have named := List.find?_some found
    simp only [decide_eq_true_eq] at named
    have m := List.mem_of_find?_eq_some found
    subst named same
    exact m

/-- The period of a file and whether it is read in the form of 2025: `native.CurrentFineProfile`. -/
def reading (name : List Char) : Option (String × Bool) := (period name).map fun p => (p, (current name).isSome)

theorem old_names_are_not_current : ∀ h ∈ historical, current h.1 = none := by decide

/-- A file is read in the form of 2025 exactly when it is not one of the files of 2016 to 2024, which keep their own. -/
@[rule "B-BR-FINE-01"]
theorem the_older_files_keep_their_own_form (name : List Char) (p : String) (form : Bool)
    (h : reading name = some (p, form)) : form = true ↔ (name, p) ∉ historical := by
  unfold reading at h
  cases k : current name with
  | some year =>
    simp only [k, Option.map_eq_some_iff, Prod.mk.injEq, Option.isSome_some] at h
    obtain ⟨_, _, _, form_⟩ := h
    refine ⟨fun _ m => ?_, fun _ => form_.symm⟩
    have none_ := old_names_are_not_current _ m
    simp only [k] at none_
    cases none_
  | none =>
    simp only [k, Option.map_eq_some_iff, Prod.mk.injEq, Option.isSome_none] at h
    obtain ⟨q, known, same, form_⟩ := h
    subst same
    refine ⟨fun on => ?_, fun out => ?_⟩
    · rw [← form_] at on; cases on
    · rcases every_other_name_has_no_period name q known with ⟨year, four, late, named, _⟩ | m
      · unfold period at known
        rw [k] at known
        simp only [Option.map_eq_some_iff] at known
        obtain ⟨entry, found, same⟩ := known
        have named := List.find?_some found
        simp only [decide_eq_true_eq] at named
        have m := List.mem_of_find?_eq_some found
        rw [← named, ← same] at out
        exact absurd m out
      · exact absurd m out

/-! ### The links of the page: `native.ParseFineListingPage` -/

inductive Shape | plain | view | download
  deriving DecidableEq, Repr

def Shape.text : Shape → String | plain => "" | view => "/view" | download => "/@@download/file"

/-- Where a file is: the site of the government or another, the folder of the fines or another, and its name. -/
structure File where
  gov : Bool
  folder : Bool
  name : String
  deriving DecidableEq, Repr

structure Link where
  file : File
  shape : Shape := .plain
  /-- What comes after a question mark. -/
  query : Bool := false
  deriving DecidableEq, Repr

def File.address (f : File) : String :=
  "https://" ++ (if f.gov then "www.gov.br" else "dados.example") ++
    (if f.folder then "/anp/pt-br/centrais-de-conteudo/dados-abertos/arquivos/mav/" else "/anp/other/") ++ f.name

/-- The contract knows the address as it is written. -/
def known (l : Link) : Bool :=
  l.file.gov && l.file.folder && decide (l.shape = .plain) && !l.query && (period l.file.name.toList).isSome

def endings : List (List Char) := [".csv", ".xls", ".xlsx", ".ods", ".zip"].map String.toList

/-- A file with rows about fines: its name says so, or it is in their folder. -/
def dataFile (f : File) : Bool :=
  let name := f.name.toList.map Char.toLower
  endings.any (fun e => e.isSuffixOf name) && ("multas".toList.isPrefixOf name || (f.gov && f.folder))

structure Listing where
  read : List File
  told : List (File × Shape)
  deriving Repr

def listing (links : List Link) : Listing :=
  let read := ((links.filter known).map (·.file)).eraseDups
  ⟨read, (((links.filter fun l => !known l && dataFile l.file).map fun l => (l.file, l.shape)).eraseDups).filter
    fun t => !read.contains t.1⟩

theorem in_read (links : List Link) (f : File) :
    f ∈ (listing links).read ↔ ∃ l ∈ links, known l = true ∧ l.file = f := by
  simp [listing, List.mem_eraseDups, and_assoc]

theorem in_told (links : List Link) (t : File × Shape) :
    t ∈ (listing links).told ↔
      (∃ l ∈ links, known l = false ∧ dataFile l.file = true ∧ (l.file, l.shape) = t) ∧ t.1 ∉ (listing links).read := by
  simp [listing, List.mem_eraseDups, and_assoc]

/-- Only a file of the contract is ever asked for: another site, another folder and another name are never read. -/
@[rule "B-BR-FINE-02"]
theorem only_a_file_of_the_contract_is_read (links : List Link) (f : File) (h : f ∈ (listing links).read) :
    f.gov = true ∧ f.folder = true ∧ (period f.name.toList).isSome = true := by
  obtain ⟨l, _, k, same⟩ := (in_read links f).mp h
  subst same
  simp only [known, Bool.and_eq_true] at k
  exact ⟨k.1.1.1.1, k.1.1.1.2, k.2⟩

/-- No file of data disappears in silence: each one that the page links is read or told. -/
@[rule "B-BR-FINE-02"]
theorem every_file_of_data_is_read_or_told (links : List Link) (l : Link) (h : l ∈ links)
    (data : dataFile l.file = true) : l.file ∈ (listing links).read ∨ (l.file, l.shape) ∈ (listing links).told := by
  by_cases r : l.file ∈ (listing links).read
  · exact Or.inl r
  · refine Or.inr ((in_told links _).mpr ⟨⟨l, h, ?_, data, rfl⟩, r⟩)
    cases k : known l with
    | false => rfl
    | true => exact absurd ((in_read links _).mpr ⟨l, h, k, rfl⟩) r

/-- What is told is always a file of data that nobody reads: a document, a page and another form of the link of a file
that is read make no alarm. -/
@[rule "B-BR-FINE-02"]
theorem nothing_is_told_without_reason (links : List Link) (t : File × Shape) (h : t ∈ (listing links).told) :
    dataFile t.1 = true ∧ t.1 ∉ (listing links).read := by
  obtain ⟨⟨l, _, _, data, same⟩, r⟩ := (in_told links t).mp h
  subst same
  exact ⟨data, r⟩

/-! ### Cases for the code -/

def nameCases : Array Json :=
  let names := historical.map (fun h => String.ofList h.1) ++
    ["multas-aplicadas-2025.csv", "multas-aplicadas-2026.csv", "multas-aplicadas-2031.csv", "multas-aplicadas-9999.csv",
     "multas-aplicadas-2016.csv", "multas-aplicadas-2017.csv", "multas-aplicadas-2019.csv", "multas-aplicadas-2021.csv",
     "multas-aplicadas-2015.csv", "multas-aplicadas-0000.csv", "multas-aplicadas-20255.csv", "multas-aplicadas-202.csv",
     "multas-aplicadas-2026.xlsx", "multas-aplicadas-2026.CSV", "Multas-aplicadas-2026.csv", "multas-2026.csv",
     "multas-aplicadas-2026-final.csv", "multas-aplicadas-2o26.csv", "multas-aplicadas-.csv",
     "a-multas-aplicadas-2026.csv", "multas-aplicadas-2026.csv.csv", ""]
  (names.map fun (n : String) => vector n (match reading n.toList with
    | none => Json.null
    | some (p, form) => Json.mkObj [("period", p), ("current", form)])).toArray

def before (a b : String) : Bool := !decide (b < a)

def listingCase (links : List Link) : Json :=
  let l := listing links
  vector (toJson (links.map fun k => k.file.address ++ k.shape.text ++ if k.query then "?token=x" else ""))
    (Json.mkObj [("read", toJson ((l.read.map File.address).mergeSort before)),
      ("told", toJson ((l.told.map fun t => t.1.address ++ t.2.text).mergeSort before))])

def listingCases : Array Json :=
  let mav (name : String) : File := ⟨true, true, name⟩
  let files := [mav "multas-aplicadas-2025.csv", mav "multas-aplicadas-2016a2019.csv", mav "multas-aplicadas-2017.csv",
    mav "sicom-2026.xlsx", mav "metadados-multas.pdf", mav "MULTAS-2026.ZIP", ⟨true, false, "multas-2026.ods"⟩,
    ⟨true, false, "pmqc.zip"⟩, ⟨false, true, "multas-aplicadas-2026.csv"⟩, ⟨false, true, "sicom-2026.csv"⟩,
    ⟨false, false, "multas.xls"⟩, ⟨true, false, "multas-aplicadas-2025.csv"⟩]
  let old : Link := { file := mav "multas-aplicadas-2024.csv" }
  let next := mav "multas-aplicadas-2026.csv"
  let shapes := [Shape.plain, .view, .download]
  ((files.flatMap fun file => shapes.flatMap fun shape => [false, true].map fun query =>
      listingCase [old, { file, shape, query }]) ++
    [ listingCase [], listingCase [old], listingCase [old, old], listingCase [{ file := mav "multas-sicom.csv" }],
      listingCase [old, ⟨next, .view, false⟩, { file := next }],
      listingCase [{ file := next }, ⟨next, .download, false⟩, old],
      listingCase [⟨next, .plain, true⟩, { file := next }],
      listingCase [old, ⟨next, .view, false⟩, ⟨next, .download, false⟩],
      listingCase (files.map fun file => { file }),
      listingCase (files.reverse.map fun file => { file, query := true }) ]).toArray

def vectors : List Vectors :=
  [ ⟨"defense/fine-period", ["B-BR-FINE-01"], nameCases⟩, ⟨"defense/fine-listing", ["B-BR-FINE-02"], listingCases⟩ ]

end Abastevo.DefenseFine
