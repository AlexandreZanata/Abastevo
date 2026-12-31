import Abastevo.Kernel.Contract

/-! The title and the description of a page (B-BR-SEO-05 of `docs/enterprise/portal-routes.md`). A text is the list of
its characters; the only blank of the model is the space. -/

namespace Abastevo.SiteTitle

open Lean (Json toJson)

def dropEnd (p : Char → Bool) (l : List Char) : List Char := (l.reverse.dropWhile p).reverse
def trim (l : List Char) : List Char := dropEnd (· = ' ') (l.dropWhile (· = ' '))

/-- `truncateWords`: at most `n` characters, cut at the last space unless the text begins with it. -/
def words (n : Nat) (l : List Char) : List Char :=
  if l.length ≤ n then l
  else dropEnd (· ∈ " ,;:.".toList) (match (l.take n).reverse.dropWhile (· ≠ ' ') with
    | _ :: b :: r => (b :: r).reverse
    | _ => l.take n)

theorem dropWhile_length (p : Char → Bool) (l : List Char) : (l.dropWhile p).length ≤ l.length :=
  (List.dropWhile_sublist p).length_le

theorem dropEnd_length (p : Char → Bool) (l : List Char) : (dropEnd p l).length ≤ l.length := by
  have := dropWhile_length p l.reverse
  simpa [dropEnd] using this

theorem words_length (n : Nat) (l : List Char) : (words n l).length ≤ n := by
  unfold words
  split
  · assumption
  · refine Nat.le_trans (dropEnd_length _ _) ?_
    split
    · next b r e =>
      have := dropWhile_length (· ≠ ' ') (l.take n).reverse
      rw [e] at this
      simp only [List.length_cons, List.length_reverse, List.length_take] at this ⊢
      omega
    · exact List.length_take_le _ _

/-! ### The title -/

def limit : Nat := 65

/-- `fitTitle`; the candidates go from the most to the least specific. -/
def fit (candidates : List (List Char)) : List Char :=
  let given := candidates.filter (· ≠ [])
  match given.find? fun c => decide (c.length ≤ limit) with
  | some c => c
  | none => dropEnd (· ∈ " –-(|".toList) (words limit (given.getLast?.getD []))

/-- No title is longer than its limit. When a candidate fits, the title is the first that does, whole: a long place
drops the date before it drops the place, and no title is cut while a shorter form exists. -/
@[rule "B-BR-SEO-05"]
theorem the_title_is_the_first_candidate_that_fits (candidates : List (List Char)) :
    (fit candidates).length ≤ limit ∧ ((∃ c ∈ candidates, c ≠ [] ∧ c.length ≤ limit) →
      ∃ before after, candidates.filter (· ≠ []) = before ++ fit candidates :: after ∧
        ∀ b ∈ before, limit < b.length) := by
  unfold fit
  simp only
  cases f : (candidates.filter (· ≠ [])).find? fun c => decide (c.length ≤ limit) with
  | some c =>
    obtain ⟨p, before, after, e, n⟩ := List.find?_eq_some_iff_append.1 f
    exact ⟨by simpa using p, fun _ => ⟨before, after, e, fun b m => by simpa using n b m⟩⟩
  | none =>
    refine ⟨Nat.le_trans (dropEnd_length _ _) (words_length _ _), fun ⟨c, m, n, l⟩ => ?_⟩
    have := List.find?_eq_none.1 f c (List.mem_filter.2 ⟨m, by simpa using n⟩)
    exact absurd (decide_eq_true l) this

/-! ### The description -/

def join (out part : List Char) : List Char := if out = [] then part else out ++ ' ' :: part

/-- One sentence more, or nothing when it would pass 160 characters. -/
def add (out part : List Char) : List Char :=
  if trim part = [] ∨ 160 < (join out (trim part)).length then out else join out (trim part)

def fillers : List (List Char) := ["Fonte: ANP; cálculo e exibição do abastevo.".toList,
  "Dados datados; não é preço ao vivo.".toList, "Sem afiliação à ANP.".toList,
      "Veja fonte, período e metodologia.".toList]

def pad (out : List Char) : List (List Char) → List Char
  | [] => out
  | f :: t => if 120 ≤ out.length then out else pad (add out f) t

/-- `composeDescription`: a first sentence that is too long is cut between words. -/
def compose : List (List Char) → List Char
  | [] => pad [] fillers
  | first :: rest =>
    let start := if 160 < (trim first).length then words 159 (trim first) ++ ['…'] else trim first
    pad (rest.foldl add start) fillers

theorem add_length (out part : List Char) (h : out.length ≤ 160) : (add out part).length ≤ 160 := by
  unfold add; split <;> omega

/-- The same with the lengths alone. -/
def padded : Nat → List Nat → Nat
  | n, [] => n
  | n, k :: t => if 120 ≤ n then n else padded (if n = 0 then k else if 160 < n + 1 + k then n else n + 1 + k) t

theorem pad_length : ∀ (fs : List (List Char)) (out : List Char),
    (∀ f ∈ fs, trim f = f ∧ 0 < f.length ∧ f.length ≤ 160) →
        (pad out fs).length = padded out.length (fs.map List.length)
  | [], _, _ => rfl
  | f :: t, out, h => by
    have ⟨same, some_, short⟩ := h f (.head _)
    have ne : f ≠ [] := List.length_pos_iff.1 some_
    simp only [pad, padded, List.map_cons]
    split
    · rfl
    · rw [pad_length t _ fun x m => h x (.tail _ m)]
      congr 1
      unfold add join
      rw [same]
      cases out with
      | nil => simp [ne, Nat.not_lt.2 short]
      | cons a l =>
        have : (a :: l ++ ' ' :: f).length = (a :: l).length + 1 + f.length := by simp; omega
        simp only [reduceCtorEq, ne, false_or, ite_false, this]
        simp only [List.length_cons]
        split <;> simp_all <;> omega

/-- The figures of a page can be few or many: with the fixed sentences the description always has 120 to 160
characters. -/
@[rule "B-BR-SEO-05"]
theorem every_description_has_120_to_160_characters (parts : List (List Char)) :
    120 ≤ (compose parts).length ∧ (compose parts).length ≤ 160 := by
  have full (out : List Char) (h : out.length ≤ 160) :
      120 ≤ (pad out fillers).length ∧ (pad out fillers).length ≤ 160 := by
    have fixed : ∀ f ∈ fillers, trim f = f ∧ 0 < f.length ∧ f.length ≤ 160 := by decide +kernel
    have lengths : fillers.map List.length = [43, 35, 20, 34] := by decide +kernel
    have all : ∀ n : Fin 161, 120 ≤ padded n.val [43, 35, 20, 34] ∧ padded n.val [43, 35, 20, 34] ≤ 160 := by
      decide +kernel
    rw [pad_length _ _ fixed, lengths]
    exact all ⟨out.length, by omega⟩
  unfold compose
  split
  · exact full [] (by simp)
  · next first rest =>
    refine full _ ?_
    have keep : ∀ (rest : List (List Char)) (out : List Char), out.length ≤ 160 → (rest.foldl add out).length ≤ 160 :=
        by
      intro rest
      induction rest with
      | nil => exact fun _ h => h
      | cons p t ih => exact fun out h => ih _ (add_length out p h)
    refine keep rest _ ?_
    split
    · have := words_length 159 (trim first); simp only [List.length_append, List.length_singleton]; omega
    · omega

/-! ### Cases for the code -/

def text (l : List Char) : Json := toJson (String.ofList l)
def long (c : Char) (n : Nat) : List Char := List.replicate n c

def titleCases : Array Json :=
  let one (cs : List (List Char)) : Json := vector (Json.arr (cs.map text).toArray) (text (fit cs))
  let a (n : Nat) : List Char := long 'a' n
  let spaced (n : Nat) : List Char := long 'b' n ++ ' ' :: long 'c' 40
  ([one [], one [[]], one [a 65], one [a 66], one [a 66, a 65], one [a 66, a 64, a 10], one [a 10, a 5],
      one [[], a 66, [], a 30],
    one [a 70, a 66], one [spaced 30], one [spaced 64], one [spaced 65], one [spaced 63], one [' ' :: a 70],
    one ["Preços em ".toList ++ a 50 ++ " – ANP 17/10/2026".toList, "Preços em ".toList ++ a 50],
    one ["Preços em ".toList ++ a 60 ++ " – ANP 17/10/2026".toList, "Preços em ".toList ++ a 60],
    one [a 62 ++ " – x".toList ++ a 9], one [a 60 ++ " (| - ".toList ++ a 9], one [a 60 ++ ",.; :".toList ++ a 9],
    one [long 'ç' 65], one [long 'ç' 66]]).toArray

def descriptionCases : Array Json :=
  let one (ps : List (List Char)) : Json := vector (Json.arr (ps.map text).toArray) (text (compose ps))
  let x (n : Nat) : List Char := long 'x' n
  let lengths := [1, 20, 60, 75, 76, 77, 84, 85, 99, 100, 115, 116, 117, 119, 120, 121, 159, 160, 161,
      200].map fun n => one [x n]
  (lengths ++ [one [], one [[]], one ["  ".toList], one [[], x 30], one [x 100, x 59], one [x 100, x 60, x 58],
    one [x 100, x 60, x 59], one [x 50, x 200, x 20], one [x 170, x 5], one [x 150 ++ ' ' :: x 20],
        one [x 3 ++ ' ' :: x 200],
    one [' ' :: x 160, x 4], one [' ' :: x 161], one [x 158 ++ ". y".toList], one [x 157 ++ ".  yy".toList],
    one [x 10 ++ [' '], ' ' :: x 10, [], x 90], one [long 'é' 119, x 41, x 40]]).toArray

def vectors : List Vectors :=
  [ ⟨"site/title", ["B-BR-SEO-05"], titleCases⟩,
    ⟨"site/description", ["B-BR-SEO-05"], descriptionCases⟩ ]

end Abastevo.SiteTitle
