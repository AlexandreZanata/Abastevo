import Abastevo.Kernel.Contract

/-! The search inside a city by address (B-BR-SEO-73 of `docs/enterprise/portal-routes.md`). A word is the list of its
small letters and digits: accents, punctuation, `s/n` and `BR040` are
read before it and held by the tests of the page. -/

namespace Abastevo.SiteSearch

open Lean (Json toJson)

abbrev Word := List Char

def isDigits (w : Word) : Bool := w.all Char.isDigit
def isLetters (w : Word) : Bool := w.all Char.isLower

def aliases : List (Word × Word) :=
  ([("av", "avenida"), ("rod", "rodovia"), ("r", "rua"), ("estr", "estrada"), ("est", "estrada"), ("tv", "travessa"),
    ("trav", "travessa"), ("dr", "doutor"), ("dra", "doutora"), ("pres", "presidente"), ("gov", "governador"),
    ("prof", "professor"), ("dep", "deputado"), ("mal", "marechal"), ("cel", "coronel"), ("sen", "senador"),
    ("gen", "general"), ("jd", "jardim"), ("vl", "vila"), ("pq", "parque"), ("sta", "santa"), ("sto", "santo"),
    ("q", "quadra"), ("qd", "quadra"), ("lt", "lote")] : List (String × String)).map fun p => (p.1.toList, p.2.toList)

def connectors : List Word := ["da", "de", "do", "dos", "das", "e", "sn", "numero"].map String.toList

/-- Without the zeros in front; the last digit stays. -/
def noZeros : Word → Word
  | '0' :: c :: t => noZeros (c :: t)
  | w => w

/-- One word of `addressTerms`. -/
def term (w : Word) : Option Word :=
  if w ∈ connectors then none
  else some (match aliases.lookup w with | some v => v | none => if isDigits w then noZeros w else w)

/-! ### One edit -/

/-- `b` is `a` with one letter more, one less, another one, or two neighbours the other way round. -/
inductive Near : Word → Word → Prop
  | more (p s : Word) (c : Char) : Near (p ++ s) (p ++ c :: s)
  | less (p s : Word) (c : Char) : Near (p ++ c :: s) (p ++ s)
  | other (p s : Word) (c d : Char) : c ≠ d → Near (p ++ c :: s) (p ++ d :: s)
  | turned (p s : Word) (c d : Char) : c ≠ d → Near (p ++ c :: d :: s) (p ++ d :: c :: s)

/-- What is left of two words after the beginning that they share. -/
def rest : Word → Word → Word × Word
  | a :: s, b :: t => if a = b then rest s t else (a :: s, b :: t)
  | s, t => (s, t)

/-- The comparison of `oneAddressEdit`, for a word that is not longer than the other. -/
def edit (a b : Word) : Bool :=
  let (s, t) := rest a b
  if a.length < b.length then decide (s = t.tail)
  else match s, t with
    | c :: s, d :: t => decide (s = t) || match s, t with
      | c' :: s, d' :: t => decide (c = d' ∧ c' = d ∧ s = t)
      | _, _ => false
    | _, _ => false

/-- `oneAddressEdit`: the word of the address has only letters, four at least. -/
def oneEdit (a b : Word) : Bool :=
  if a.length + 1 < b.length ∨ b.length + 1 < a.length ∨ ¬ (isLetters b ∧ 4 ≤ b.length) then false
  else if b.length < a.length then edit b a else edit a b

theorem rest_shared : ∀ a b : Word, ∃ p, a = p ++ (rest a b).1 ∧ b = p ++ (rest a b).2 ∧
    ∀ c s d t, rest a b = (c :: s, d :: t) → c ≠ d
  | [], b => ⟨[], by simp [rest], by simp [rest], by simp [rest]⟩
  | a :: s, [] => ⟨[], by simp [rest], by simp [rest], by simp [rest]⟩
  | a :: s, b :: t => by
    unfold rest
    split
    · next e =>
      obtain ⟨p, x, y, z⟩ := rest_shared s t
      exact ⟨a :: p, by rw [List.cons_append, ← x], by rw [List.cons_append, ← y, e], z⟩
    · next n => exact ⟨[], rfl, rfl, fun c s d t e => by
        simp only [Prod.mk.injEq, List.cons.injEq] at e; exact e.1.1 ▸ e.2.1 ▸ n⟩

theorem rest_front (p a b : Word) : rest (p ++ a) (p ++ b) = rest a b := by
  induction p with
  | nil => rfl
  | cons c t ih => simp [rest, ih]

/-- A letter put anywhere is found where the two words first differ. -/
theorem rest_more : ∀ (s : Word) (c : Char), (rest s (c :: s)).1 = (rest s (c :: s)).2.tail
  | [], c => rfl
  | a :: s, c => by
    unfold rest
    split
    · next e => exact rest_more s a
    · rfl

theorem edit_near (a b : Word) (l : a.length ≤ b.length) :
    edit a b = true ↔ a ≠ b ∧ b.length ≤ a.length + 1 ∧ Near a b := by
  obtain ⟨p, ea, eb, differ⟩ := rest_shared a b
  constructor
  · intro h
    unfold edit at h
    generalize r : rest a b = q at h ea eb differ
    obtain ⟨s, t⟩ := q
    simp only at h ea eb
    split at h
    · next short =>
      have e := of_decide_eq_true h
      cases t with
      | nil => subst ea; subst eb; simp at short; omega
      | cons d t =>
        simp only [List.tail_cons] at e
        subst e
        refine ⟨fun e => by rw [e] at short; omega, by rw [ea, eb]; simp; omega, ?_⟩
        rw [ea, eb]; exact .more p s d
    · next long =>
      split at h
      · next c s d t =>
        have n := differ c s d t rfl
        have ne : a ≠ b := fun e => by rw [ea, eb] at e; exact n (List.cons.inj (List.append_cancel_left e)).1
        rcases Bool.or_eq_true _ _ |>.mp h with h | h
        · have e := of_decide_eq_true h
          subst e
          exact ⟨ne, by rw [ea, eb]; simp, by rw [ea, eb]; exact .other p s c d n⟩
        · split at h
          · next c' s d' t =>
            obtain ⟨rfl, rfl, rfl⟩ := of_decide_eq_true h
            exact ⟨ne, by rw [ea, eb]; simp, by rw [ea, eb]; exact .turned p _ _ _ n⟩
          · cases h
      · cases h
  · rintro ⟨ne, _, near⟩
    cases near with
    | more p s c =>
      unfold edit
      rw [rest_front]
      have := rest_more s c
      generalize rest s (c :: s) = q at this ⊢
      obtain ⟨x, y⟩ := q
      simp only at this ⊢
      rw [ite_eq_left (by simp)]
      exact decide_eq_true this
    | less p s c => simp at l; omega
    | other p s c d n =>
      unfold edit
      rw [rest_front]
      simp [rest, n]
    | turned p s c d n =>
      unfold edit
      rw [rest_front]
      simp [rest, n]

theorem near_turn {a b : Word} (h : Near a b) : Near b a := by
  cases h with
  | more p s c => exact .less p s c
  | less p s c => exact .more p s c
  | other p s c d n => exact .other p s d c n.symm
  | turned p s c d n => exact .turned p s d c n.symm

/-- The page offers a word exactly when one insertion, one deletion, one other letter or two letters turned round make
it, and it is a word of letters. Two edits are never enough, and a number is never corrected. -/
@[rule "B-BR-SEO-73"]
theorem a_correction_is_exactly_one_edit (a b : Word) :
    oneEdit a b = true ↔ a ≠ b ∧ Near a b ∧ isLetters b = true ∧ 4 ≤ b.length := by
  have len : ∀ {a b : Word}, Near a b → a.length ≤ b.length + 1 ∧ b.length ≤ a.length + 1 := by
    intro a b h; cases h <;> simp <;> omega
  unfold oneEdit
  split
  · next c =>
    refine ⟨fun h => (nomatch h), fun ⟨_, n, l, k⟩ => ?_⟩
    have := len n
    rcases c with c | c | c
    · omega
    · omega
    · exact absurd ⟨l, k⟩ c
  · next c =>
    simp only [not_or, Nat.not_lt, Decidable.not_not] at c
    split
    · next s =>
      rw [edit_near b a (by omega)]
      exact ⟨fun ⟨x, _, z⟩ => ⟨x.symm, near_turn z, c.2.2.1, c.2.2.2⟩,
        fun ⟨x, y, _⟩ => ⟨x.symm, c.2.1, near_turn y⟩⟩
    · next s =>
      rw [edit_near a b (by omega)]
      exact ⟨fun ⟨x, _, z⟩ => ⟨x, z, c.2.2.1, c.2.2.2⟩, fun ⟨x, y, _⟩ => ⟨x, c.1, y⟩⟩

/-! ### The search -/

def terms (words : List Word) : List Word := words.filterMap term
def width (query : List Word) : Nat := (query.map List.length).sum + (query.length - 1)

def replace (query : List Word) (wrong right : Word) : List Word := query.map fun w => if w = wrong then right else w

/-- The queries that one station offers when a single word of the query is not in its address. -/
def offers (query : List Word) (station : List Word) : List (List Word) :=
  match (terms query).filter (· ∉ terms station) with
  | [wrong] =>
    if isLetters wrong ∧ 5 ≤ wrong.length then
      ((terms station).filter fun w => decide (w ∉ terms query) && oneEdit wrong w).map (replace query wrong) |>.filter
        fun q => decide (q ≠ query ∧ width q ≤ 80)
    else []
  | _ => []

structure Answer where
  /-- The places of the stations in the list of the city. -/
  found : List Nat
  suggestion : Option (List Word)
  deriving DecidableEq, Repr

def finds (query station : List Word) : Bool := (terms query).all (· ∈ terms station) && decide (terms station ≠ [])

/-- `matchAddresses`; the order of the stations is kept. -/
def search (stations : List (List Word)) (query : List Word) : Answer :=
  if query = [] then ⟨List.range stations.length, none⟩
  else if (terms query).all fun w => decide (w.length < 2) then ⟨[], none⟩
  else
    let found := (List.range stations.length).filter fun i => finds query (stations.getD i [])
    ⟨found, if found = [] then match (stations.flatMap (offers query)).eraseDups with
        | [q] => some q
        | _ => none
      else none⟩

theorem noZeros_again : ∀ w : Word, noZeros (noZeros w) = noZeros w ∧
    (isDigits w = true → isDigits (noZeros w) = true) ∧
    (w ≠ [] → noZeros w ≠ [])
  | [] => by simp [noZeros]
  | [c] => by simp [noZeros]
  | a :: c :: t => by
    by_cases z : a = '0'
    · subst z
      have ⟨x, y, n⟩ := noZeros_again (c :: t)
      simp only [noZeros]
      exact ⟨x, fun h => y (by simp only [isDigits, List.all_cons, Bool.and_eq_true] at h ⊢; exact h.2),
          fun _ => n (by simp)⟩
    · have : noZeros (a :: c :: t) = a :: c :: t := by unfold noZeros; split <;> simp_all
      rw [this, this]; exact ⟨rfl, id, id⟩

theorem lookup_mem {w v : Word} : ∀ {l : List (Word × Word)}, l.lookup w = some v → (w, v) ∈ l
  | [], h => by simp at h
  | (a, b) :: t, h => by
    rw [List.lookup_cons] at h
    split at h
    · next e => rw [eq_of_beq e, Option.some.inj h]; exact .head _
    · exact .tail _ (lookup_mem h)

/-- A word that was already read is read again as itself. -/
theorem term_again {w v : Word} (h : term w = some v) : term v = some v := by
  have table : ∀ p ∈ aliases, term p.2 = some p.2 := by decide +kernel
  have keys : ∀ p ∈ aliases, isDigits p.1 = false := by decide +kernel
  have joins : ∀ c ∈ connectors, isDigits c = false := by decide +kernel
  unfold term at h
  split at h
  · cases h
  · next n =>
    have h := Option.some.inj h
    split at h
    · next x e => subst h; exact table _ (lookup_mem e)
    · next none_ =>
      split at h
      · next d =>
        subst h
        have ⟨x, y, _⟩ := noZeros_again w
        have y := y d
        have a : noZeros w ∉ connectors := fun m => by rw [joins _ m] at y; cases y
        have b : aliases.lookup (noZeros w) = none := by
          cases k : aliases.lookup (noZeros w) with
          | none => rfl
          | some v => rw [keys _ (lookup_mem k)] at y; cases y
        simp [term, a, b, y, x]
      · next d => subst h; simp [term, n, none_, d]

/-- A suggestion is offered only when no station has the address, and it changes one word of letters, five at least, by
one edit into a word of a real address. Every other word, and so every number, stays as the visitor wrote it. -/
@[rule "B-BR-SEO-73"]
theorem a_suggestion_changes_one_word_of_letters (stations : List (List Word)) (query q : List Word)
    (h : (search stations query).suggestion = some q) : (search stations query).found = [] ∧
      ∃ wrong right, isLetters wrong = true ∧ 5 ≤ wrong.length ∧ Near wrong right ∧ q = replace query wrong right ∧
        ∃ s ∈ stations, right ∈ terms s ∧ (terms query).filter (· ∉ terms s) = [wrong] := by
  unfold search at h ⊢
  split at h
  · cases h
  · split at h
    · cases h
    · next a b =>
      rw [ite_eq_right a, ite_eq_right b]
      simp only at h ⊢
      split at h
      · next none_ =>
        refine ⟨none_, ?_⟩
        split at h
        · next one e =>
          have m : one ∈ stations.flatMap (offers query) := List.mem_eraseDups.1 (by rw [e]; exact .head _)
          obtain rfl := Option.some.inj h
          obtain ⟨s, ms, m⟩ := List.mem_flatMap.1 m
          unfold offers at m
          split at m
          · next wrong only =>
            split at m
            · next k =>
              obtain ⟨m, _⟩ := List.mem_filter.1 m
              obtain ⟨right, mr, rfl⟩ := List.mem_map.1 m
              obtain ⟨mr, c⟩ := List.mem_filter.1 mr
              simp only [Bool.and_eq_true] at c
              exact ⟨wrong, right, k.1, k.2, ((a_correction_is_exactly_one_edit _ _).1 c.2).2.1, rfl, s, ms, mr, only⟩
            · cases m
          · cases m
        · cases h
      · cases h

/-- Who accepts the suggestion finds a station, unless the query has the wrong word twice, once as an abbreviation. -/
@[rule "B-BR-SEO-73"]
theorem an_accepted_suggestion_finds_a_station (stations : List (List Word)) (query q : List Word)
    (h : (search stations query).suggestion = some q) :
    ∃ wrong, isLetters wrong = true ∧
      ((∀ w ∈ query, term w = some wrong → w = wrong) → ∃ s ∈ stations, finds q s = true) := by
  obtain ⟨_, wrong, right, letters, _, _, rfl, s, ms, mr, only⟩ := a_suggestion_changes_one_word_of_letters _ _ _ h
  refine ⟨wrong, letters, fun once => ⟨s, ms, ?_⟩⟩
  simp only [finds, Bool.and_eq_true, List.all_eq_true, decide_eq_true_eq]
  refine ⟨fun t mt => ?_, fun e => by rw [e] at mr; cases mr⟩
  obtain ⟨w, mw, ew⟩ := List.mem_filterMap.1 mt
  obtain ⟨v, mv, rfl⟩ := List.mem_map.1 mw
  split at ew
  · obtain ⟨x, _, ex⟩ := List.mem_filterMap.1 mr
    rw [term_again ex] at ew
    exact Option.some.inj ew ▸ mr
  · next n =>
    refine Decidable.byContradiction fun out => ?_
    have : t ∈ (terms query).filter (· ∉ terms s) :=
        List.mem_filter.2 ⟨List.mem_filterMap.2 ⟨v, mv, ew⟩, by simpa using out⟩
    rw [only, List.mem_singleton] at this
    subst this
    exact n (once v mv ew)

/-- A number finds only the same number: not a longer one that begins with it, and zeros in front change nothing. -/
@[rule "B-BR-SEO-73"]
theorem a_number_finds_only_itself (stations : List (List Word)) (query : List Word) (i : Nat) (n : Word)
    (digits : isDigits n = true) (m : n ∈ query) (h : i ∈ (search stations query).found) :
    ∃ w ∈ stations.getD i [], ∃ v, term w = some v ∧ v = noZeros n := by
  have keys : ∀ p ∈ aliases, isDigits p.1 = false := by decide +kernel
  have joins : ∀ c ∈ connectors, isDigits c = false := by decide +kernel
  have read : term n = some (noZeros n) := by
    have a : n ∉ connectors := fun m => by rw [joins _ m] at digits; cases digits
    have b : aliases.lookup n = none := by
      cases k : aliases.lookup n with
      | none => rfl
      | some v => rw [keys _ (lookup_mem k)] at digits; cases digits
    simp [term, a, b, digits]
  unfold search at h
  split at h
  · next e => rw [e] at m; cases m
  · split at h
    · cases h
    · simp only [List.mem_filter, finds, Bool.and_eq_true, List.all_eq_true, decide_eq_true_eq] at h
      obtain ⟨w, mw, ew⟩ := List.mem_filterMap.1 (h.2.1 (noZeros n) (List.mem_filterMap.2 ⟨n, m, read⟩))
      exact ⟨w, mw, _, ew, rfl⟩

/-! ### Cases for the code -/

def split_ (s : String) : List Word := (s.splitOn " ").filter (· ≠ "") |>.map String.toList
def joined (l : List Word) : String := " ".intercalate (l.map String.ofList)

def searchCases : Array Json :=
  let one (stations : List String) (query : String) : Json :=
    let a := search (stations.map split_) (split_ query)
    vector (Json.mkObj [("stations", toJson stations), ("query", toJson (joined (split_ query)))])
      (Json.mkObj [("found", toJson a.found), ("suggestion", toJson ((a.suggestion.map joined).getD ""))])
  let city := ["avenida paulista 18", "av paulista 180 centro", "rua das flores 012",
      "rodovia dos bandeirantes km 102", "",
    "de", "estrada velha 0 lote 7"]
  let near := ["paulista", "paulist", "paulistas", "paulistta", "apulista", "pualista", "paulisat", "paulixta",
      "xaulista",
    "paulistx", "paulist4", "pulist", "plaulistas", "paulits", "aulista", "ppaulista", "paulsita", "pauliats"]
  ((near ++ ["", "a", "de", "de a", "18", "1", "018", "0018", "180", "paulista 18", "18 paulista av", "r flores 12",
      "rua flores 12",
      "flores 1", "flores 120", "km 10", "km 102", "0", "00", "estrada 0", "lote 07", "lt 7", "q 7", "numero 18",
          "paulsta 18",
      "paulsta 81", "paulsta 180 centro", "paulsta centrro", "flore", "flors", "floras", "centr", "velh", "velja",
          "rod bandeirante",
      "est velha", "avenda paulista", "avenida paulita", "bandeirantes km 0102"]).map (one city)).toArray ++
    #[one ["rua palmeiras", "rua palmeiros"] "palmeires", one ["rua palmeiras", "travessa palmeiras"] "palmeires",
      one ["rua paulsta", "rua paulista"] "paulsta", one ["rua paulista", "rua paulsta"] "paulsta", one [] "paulista",
      one ["rua presidents 4"] "pres presidente", one ["rua presidents 4"] "presidente",
          one ["rua presidents 4"] "pres",
      one ["rua joaquim joaquin"] "joaquis", one ["rua flor bela"] "flora bela", one ["rua ana bela"] "anaa bela",
      one ["rua lapa lapas"] "lapaz", one ["quadra 7 lote 9"] "q 7 lt 9", one ["rua numero 9"] "numero 9",
      one ["rua paulista"] ("paulsta " ++ " ".intercalate (List.replicate 18 "rua")),
      one ["rua paulist4"] "paulista", one ["rua ctoras"] "cobras", one ["rua cbtras"] "cobras",
          one ["rua cboras"] "cobras",
      -- Here the query has 80 characters, and the corrected one would have 81.
      one ["rua paulista"] ("paulsta " ++ " ".intercalate (List.replicate 17 "rua") ++ " do e")]

def vectors : List Vectors := [ ⟨"site/address-search", ["B-BR-SEO-73"], searchCases⟩ ]

end Abastevo.SiteSearch
