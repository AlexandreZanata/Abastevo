import Abastevo.Kernel.Contract

/-! B-BR-017: no public station name carries a CPF (`docs/backend/domain-model.md`). -/

namespace Abastevo.CoreNames

open Lean

def isDigit (c : Char) : Bool := decide ('0' ≤ c) && decide (c ≤ '9')

def isAlnum (c : Char) : Bool :=
  isDigit c || (decide ('A' ≤ c) && decide (c ≤ 'Z')) || (decide ('a' ≤ c) && decide (c ≤ 'z'))

/-- Reads one character for each test and gives the rest. -/
def follow : List (Char → Bool) → List Char → Option (List Char)
  | [], s => some s
  | p :: ps, c :: s => if p c then follow ps s else none
  | _ :: _, [] => none

def digits (n : Nat) : List (Char → Bool) := List.replicate n isDigit

/-- 11 digits, `NNNNNNNNN-NN` or `NNN.NNN.NNN-NN`. -/
def shapes : List (List (Char → Bool)) :=
  [ digits 11,
    digits 9 ++ [(· == '-')] ++ digits 2,
    digits 3 ++ [(· == '.')] ++ digits 3 ++ [(· == '.')] ++ digits 3 ++ [(· == '-')] ++ digits 2 ]

/-- The end of the text, or a character that is no letter and no digit. -/
def edge : List Char → Bool
  | [] => true
  | c :: _ => !isAlnum c

/-- The rest after a CPF shape at the head of the text, when it stands alone. -/
def token (s : List Char) : Option (List Char) := shapes.findSome? fun p => (follow p s).filter edge

theorem follow_shorter (p : List (Char → Bool)) (s r : List Char) (h : follow p s = some r) :
    r.length + p.length = s.length := by
  induction p generalizing s with
  | nil => simp [follow] at h; simp [h]
  | cons q ps ih =>
    cases s with
    | nil => simp [follow] at h
    | cons c t =>
      simp only [follow] at h
      split at h
      · have := ih t h; simp only [List.length_cons]; omega
      · simp at h

theorem token_shorter {s r : List Char} (h : token s = some r) : r.length + 11 ≤ s.length := by
  obtain ⟨p, inside, found⟩ := List.exists_of_findSome?_eq_some h
  simp only [Option.filter_eq_some_iff] at found
  have := follow_shorter p s r found.1
  have : 11 ≤ p.length := by
    simp only [shapes, List.mem_cons, List.not_mem_nil, or_false] at inside
    rcases inside with rfl | rfl | rfl <;> decide
  omega

/-- `kernel.HasCPFShapedToken`; `start` says that the text begins here. -/
def hasToken : Bool → List Char → Bool
  | _, [] => false
  | start, c :: t => (start && (token (c :: t)).isSome) || (!isAlnum c && (token t).isSome) || hasToken false t

/-- One `ReplaceAllString`: it keeps the character on each side, and a character that closed one match does not
open the next one. -/
def strip (start : Bool) (s : List Char) : List Char :=
  match _found : (if start then token s else none) with
  | some [] => []
  | some (e :: r) => e :: strip false r
  | none =>
    match s with
    | [] => []
    | c :: t =>
      match _next : (if isAlnum c then none else token t) with
      | some [] => [c]
      | some (e :: r) => c :: e :: strip false r
      | none => c :: strip false t
termination_by s.length
decreasing_by
  · split at _found
    · have := token_shorter _found; simp only [List.length_cons] at this; omega
    · simp at _found
  · split at _next
    · simp at _next
    · have := token_shorter _next; simp only [List.length_cons] at *; omega
  · simp

def clean : Nat → List Char → List Char
  | 0, s => s
  | n + 1, s => if hasToken true s then clean n (strip true s) else s

/-- `kernel.PublicStationLegalName`, before the blank name. -/
def minimize (s : List Char) : List Char := clean s.length s

/-- `strings.Join(strings.Fields(s), " ")`; `start` says that a space here is not needed. -/
def squeeze : Bool → List Char → List Char
  | _, [] => []
  | start, c :: t =>
    if c = ' ' then
      let rest := squeeze true t
      if start || rest.isEmpty then rest else ' ' :: rest
    else c :: squeeze false t

/-- `kernel.PublicStationName`. -/
def publicName (name cnpj : List Char) : List Char :=
  let shown := squeeze true (minimize name)
  if shown.isEmpty && !(squeeze true name).isEmpty then
    if cnpj.isEmpty then "Posto".toList else "Posto ".toList ++ cnpj
  else shown

/-! ### No CPF is left -/

theorem strip_nil (start : Bool) : strip start [] = [] := by
  have nothing : token [] = none := by decide
  unfold strip
  split
  · rfl
  · rename_i found; cases start <;> simp [nothing] at found
  · rfl

theorem strip_never_longer (n : Nat) : ∀ (start : Bool) (s : List Char), s.length ≤ n →
    (strip start s).length ≤ s.length := by
  induction n with
  | zero =>
    intro start s h
    have : s = [] := List.eq_nil_of_length_eq_zero (by omega)
    subst this; simp [strip_nil]
  | succ n ih =>
    intro start s h
    unfold strip
    split
    · simp
    · rename_i e r found
      split at found
      · have := token_shorter found
        simp only [List.length_cons] at this ⊢
        have := ih false r (by omega); omega
      · simp at found
    · split
      · simp
      · rename_i c t _ _
        simp only [List.length_cons] at h ⊢
        split
        · simp
        · rename_i e r found
          split at found
          · simp at found
          · have := token_shorter found
            simp only [List.length_cons] at this ⊢
            have := ih false r (by omega); omega
        · have := ih false t (by omega)
          simp only [List.length_cons]; omega

theorem strip_shortens (n : Nat) : ∀ (start : Bool) (s : List Char), s.length ≤ n →
    hasToken start s = true → (strip start s).length < s.length := by
  induction n with
  | zero =>
    intro start s h found
    have : s = [] := List.eq_nil_of_length_eq_zero (by omega)
    subst this; simp [hasToken] at found
  | succ n ih =>
    intro start s h found
    unfold strip
    split
    · rename_i hit
      split at hit
      · have := token_shorter hit; simp only [List.length_nil] at *; omega
      · simp at hit
    · rename_i e r hit
      split at hit
      · have := token_shorter hit
        simp only [List.length_cons] at this ⊢
        have := strip_never_longer r.length false r (Nat.le_refl _); omega
      · simp at hit
    · rename_i miss
      split
      · simp [hasToken] at found
      · rename_i c t _
        simp only [List.length_cons] at h ⊢
        split
        · rename_i hit
          split at hit
          · simp at hit
          · have := token_shorter hit; simp only [List.length_nil, List.length_cons] at *; omega
        · rename_i e r hit
          split at hit
          · simp at hit
          · have := token_shorter hit
            simp only [List.length_cons] at this ⊢
            have := strip_never_longer r.length false r (Nat.le_refl _); omega
        · rename_i next
          have later : hasToken false t = true := by
            simp only [hasToken, Bool.or_eq_true, Bool.and_eq_true] at found
            rcases found with (⟨here, some_token⟩ | ⟨open_side, some_token⟩) | later
            · simp only [here, ite_true] at miss; simp [miss] at some_token
            · simp only [Bool.not_eq_true'] at open_side
              simp only [open_side] at next; simp at next; simp [next] at some_token
            · exact later
          have := ih false t (by omega) later
          simp only [List.length_cons]; omega

theorem clean_leaves_none (n : Nat) : ∀ s : List Char, s.length ≤ n → hasToken true (clean n s) = false := by
  induction n with
  | zero =>
    intro s h
    have : s = [] := List.eq_nil_of_length_eq_zero (by omega)
    subst this; rfl
  | succ n ih =>
    intro s h
    unfold clean
    by_cases found : hasToken true s = true
    · simp only [found, ite_true]
      have := strip_shortens s.length true s (Nat.le_refl _) found
      exact ih _ (by omega)
    · simp [found]

/-- Joining the words makes no new shape, because no shape has a space inside. -/
theorem follow_squeeze (p : List (Char → Bool)) (no_space : ∀ q ∈ p, q ' ' = false) :
    ∀ (s r : List Char), follow p (squeeze false s) = some r → ∃ r', follow p s = some r' ∧ r = squeeze false r' := by
  induction p with
  | nil => intro s r h; exact ⟨s, rfl, by simpa [follow] using h.symm⟩
  | cons q ps ih =>
    intro s r h
    have q_no : q ' ' = false := no_space q (by simp)
    cases s with
    | nil => simp [squeeze, follow] at h
    | cons c t =>
      by_cases space : c = ' '
      · subst space
        simp only [squeeze, ite_true, Bool.false_or] at h
        split at h
        · rename_i nothing
          simp only [List.isEmpty_iff] at nothing
          rw [nothing] at h; simp [follow] at h
        · simp [follow, q_no] at h
      · simp only [squeeze, space, ite_false, follow] at h ⊢
        split at h
        · rename_i ok
          simp only [ok, ite_true]
          exact ih (fun x hx => no_space x (by simp [hx])) t r h
        · simp at h

theorem edge_squeeze (s : List Char) (h : edge (squeeze false s) = true) : edge s = true := by
  cases s with
  | nil => rfl
  | cons c t =>
    by_cases space : c = ' '
    · subst space; simp [edge, isAlnum, isDigit]
    · simpa [squeeze, space, edge] using h

theorem shapes_have_no_space : ∀ p ∈ shapes, ∀ q ∈ p, q ' ' = false := by
  intro p hp q hq
  simp only [shapes, List.mem_cons, List.not_mem_nil, or_false] at hp
  have number : isDigit ' ' = false := by decide
  rcases hp with rfl | rfl | rfl
  all_goals
    simp only [digits, List.mem_append, List.mem_replicate, List.mem_singleton] at hq
    repeat (rcases hq with hq | hq)
    all_goals first
      | (rw [hq.2]; exact number)
      | (rw [hq]; decide)

theorem token_isSome (s : List Char) :
    (token s).isSome = true ↔ ∃ p ∈ shapes, ∃ r, follow p s = some r ∧ edge r = true := by
  simp only [token, List.findSome?_isSome_iff, Option.isSome_filter, Option.any_eq_true]

theorem token_squeeze (s : List Char) (h : (token (squeeze false s)).isSome = true) : (token s).isSome = true := by
  rw [token_isSome] at h ⊢
  obtain ⟨p, inside, r, found, open_side⟩ := h
  obtain ⟨r', found', rfl⟩ := follow_squeeze p (shapes_have_no_space p inside) s r found
  exact ⟨p, inside, r', found', edge_squeeze r' open_side⟩

theorem hasToken_true (s : List Char) : hasToken true s = ((token s).isSome || hasToken false s) := by
  cases s with
  | nil => simp [hasToken, token, shapes, digits, follow]
  | cons c t => simp [hasToken, Bool.or_assoc]

theorem hasToken_squeeze (s : List Char) :
    ∀ start : Bool, hasToken start (squeeze start s) = true → hasToken start s = true := by
  induction s with
  | nil => intro start h; simp [squeeze, hasToken] at h
  | cons c t ih =>
    intro start h
    by_cases space : c = ' '
    · subst space
      have side : isAlnum ' ' = false := by decide
      have wider : hasToken true t = true → hasToken start (' ' :: t) = true := by
        intro found
        rw [hasToken_true, Bool.or_eq_true] at found
        simp only [hasToken, side, Bool.or_eq_true, Bool.not_false, Bool.true_and]
        rcases found with found | found
        · exact Or.inl (Or.inr found)
        · exact Or.inr found
      simp only [squeeze, ite_true] at h
      split at h
      · rename_i skip
        simp only [Bool.or_eq_true, List.isEmpty_iff] at skip
        rcases skip with first | nothing
        · subst first; exact wider (ih true h)
        · rw [nothing] at h; simp [hasToken] at h
      · simp only [hasToken, side, Bool.not_false, Bool.true_and] at h
        apply wider; apply ih true
        rw [hasToken_true]
        cases start
        · simpa using h
        · rename_i skip; simp at skip
    · have shape : squeeze start (c :: t) = squeeze false (c :: t) := by simp [squeeze, space]
      have shape' : squeeze false (c :: t) = c :: squeeze false t := by simp [squeeze, space]
      rw [shape, shape'] at h
      simp only [hasToken, Bool.or_eq_true, Bool.and_eq_true] at h ⊢
      rcases h with (⟨first, found⟩ | ⟨side, found⟩) | found
      · rw [← shape'] at found; exact Or.inl (Or.inl ⟨first, token_squeeze _ found⟩)
      · exact Or.inl (Or.inr ⟨side, token_squeeze t found⟩)
      · exact Or.inr (ih false found)

theorem follow_digits (p : List (Char → Bool)) (s r : List Char) (all : s.all isDigit = true)
    (found : follow p s = some r) : r.all isDigit = true := by
  induction p generalizing s with
  | nil => simp only [follow, Option.some.injEq] at found; rwa [← found]
  | cons q ps ih =>
    cases s with
    | nil => simp [follow] at found
    | cons c t =>
      simp only [follow] at found
      split at found
      · simp only [List.all_cons, Bool.and_eq_true] at all; exact ih t all.2 found
      · simp at found

theorem digits_hold_no_token (s : List Char) (all : s.all isDigit = true) (other : s.length ≠ 11) :
    token s = none ∧ hasToken false s = false := by
  have mark : ∀ (n : Nat) (sign : Char) (ps : List (Char → Bool)) (s : List Char), isDigit sign = false →
      s.all isDigit = true → follow (digits n ++ [(· == sign)] ++ ps) s = none := by
    intro n sign ps
    induction n with
    | zero =>
      intro s no all
      cases s with
      | nil => rfl
      | cons c t =>
        simp only [List.all_cons, Bool.and_eq_true] at all
        have : c ≠ sign := by intro same; rw [same] at all; simp [no] at all
        simp [digits, follow, this]
    | succ n ih =>
      intro s no all
      cases s with
      | nil => rfl
      | cons c t =>
        simp only [List.all_cons, Bool.and_eq_true] at all
        have := ih t no all.2
        simp only [digits, List.replicate_succ, List.cons_append, follow, all.1, ite_true]
        exact this
  constructor
  · cases found : token s with
    | none => rfl
    | some r =>
      exfalso
      have some_token : (token s).isSome = true := by simp [found]
      rw [token_isSome] at some_token
      obtain ⟨p, inside, r, read, side⟩ := some_token
      simp only [shapes, List.mem_cons, List.not_mem_nil, or_false] at inside
      rcases inside with rfl | rfl | rfl
      · have rest := follow_digits _ s r all read
        have length := follow_shorter _ s r read
        have : (digits 11).length = 11 := by decide
        cases r with
        | nil => simp only [List.length_nil] at length; omega
        | cons c t =>
          simp only [List.all_cons, Bool.and_eq_true] at rest
          simp [edge, isAlnum, rest.1] at side
      · rw [mark 9 '-' (digits 2) s (by decide) all] at read; simp at read
      · have := mark 3 '.' (digits 3 ++ [(· == '.')] ++ digits 3 ++ [(· == '-')] ++ digits 2) s (by decide) all
        simp only [List.append_assoc] at this read
        rw [this] at read; simp at read
  · clear other
    induction s with
    | nil => rfl
    | cons c t ih =>
      simp only [List.all_cons, Bool.and_eq_true] at all
      simp [hasToken, isAlnum, all.1, ih all.2]

theorem named_after_cnpj (cnpj : List Char) (all : cnpj.all isDigit = true) (other : cnpj.length ≠ 11) :
    hasToken true ("Posto ".toList ++ cnpj) = false := by
  have facts := digits_hold_no_token cnpj all other
  have first : token ('P' :: 'o' :: 's' :: 't' :: 'o' :: ' ' :: cnpj) = none := by
    simp [token, shapes, digits, List.replicate_succ, follow, isDigit]
  simp [hasToken, first, isAlnum, isDigit, facts.1, facts.2]

/-- A text of eleven digits in one of the three shapes. -/
def isShape (t : List Char) : Prop := ∃ p ∈ shapes, follow p t = some []

theorem follow_append (p : List (Char → Bool)) (t b : List Char) (h : follow p t = some []) :
    follow p (t ++ b) = some b := by
  induction p generalizing t with
  | nil => simp only [follow, Option.some.injEq] at h; simp [follow, h]
  | cons q ps ih =>
    cases t with
    | nil => simp [follow] at h
    | cons c u =>
      simp only [follow, List.cons_append] at h ⊢
      split at h
      · rename_i ok; simp only [ok, ite_true]; exact ih u h
      · simp at h

/-- What the scan refuses is every shape that stands alone, anywhere in the text. -/
theorem scan_is_complete (a t b : List Char) (shape : isShape t)
    (before : a = [] ∨ ∃ a' c, a = a' ++ [c] ∧ isAlnum c = false) (after : edge b = true) :
    hasToken true (a ++ t ++ b) = true := by
  obtain ⟨p, inside, whole⟩ := shape
  have here : (token (t ++ b)).isSome = true := (token_isSome _).mpr ⟨p, inside, b, follow_append p t b whole, after⟩
  rcases before with rfl | ⟨a', c, rfl, open_side⟩
  · rw [List.nil_append, hasToken_true, here]; rfl
  · rw [hasToken_true, Bool.or_eq_true]; right
    clear p inside whole
    induction a' with
    | nil => simp only [List.nil_append, List.cons_append, hasToken, open_side, here]; simp
    | cons d rest ih =>
      simp only [List.cons_append, List.append_assoc] at ih ⊢
      simp only [hasToken, ih, Bool.or_true]

/-- Whatever the source name is, the public name holds no CPF, in none of its three shapes, not even one that
appears when another one goes away or when the spaces close up. -/
@[rule "B-BR-017"]
theorem no_public_name_holds_a_cpf (name cnpj a t b : List Char)
    (digits_only : cnpj.all isDigit = true) (not_a_cpf : cnpj.length ≠ 11)
    (split : publicName name cnpj = a ++ t ++ b)
    (before : a = [] ∨ ∃ a' c, a = a' ++ [c] ∧ isAlnum c = false) (after : edge b = true) : ¬ isShape t := by
  intro shape
  have found := scan_is_complete a t b shape before after
  rw [← split] at found
  have none_left : hasToken true (squeeze true (minimize name)) = false := by
    have := clean_leaves_none name.length name (Nat.le_refl _)
    cases again : hasToken true (squeeze true (minimize name)) with
    | false => rfl
    | true => have := hasToken_squeeze _ true again; simp_all [minimize]
  unfold publicName at found
  simp only at found
  split at found
  · split at found
    · revert found; simp [hasToken, token, shapes, digits, List.replicate_succ, follow, isDigit, isAlnum]
    · rw [named_after_cnpj cnpj digits_only not_a_cpf] at found; simp at found
  · rw [none_left] at found; simp at found

/-- A number of another length, such as a CNPJ, a telephone or a postal code, stays as it is. -/
@[rule "B-BR-017"]
theorem another_number_stays (number : List Char) (digits_only : number.all isDigit = true)
    (other : number.length ≠ 11) : minimize number = number := by
  have facts := digits_hold_no_token number digits_only other
  have : hasToken true number = false := by rw [hasToken_true, facts.1, facts.2]; rfl
  unfold minimize
  cases number with
  | nil => rfl
  | cons c t => simp [clean, this]

/-- A name without the shape loses no character but the repeated spaces. -/
@[rule "B-BR-017"]
theorem a_name_without_a_cpf_stays (name cnpj : List Char) (clear_name : hasToken true name = false) :
    publicName name cnpj = squeeze true name := by
  have same : minimize name = name := by
    unfold minimize
    cases name with
    | nil => rfl
    | cons c t => simp [clean, clear_name]
  unfold publicName
  simp only [same]
  cases (squeeze true name).isEmpty <;> simp

/-! ### Cases for the code -/

def shown (name cnpj : String) : Json :=
  let s := name.toList
  let legal := minimize s
  vector (Json.mkObj [("name", name), ("cnpj", cnpj)])
    (Json.mkObj [("cpf", hasToken true s), ("public", String.ofList (publicName s cnpj.toList)),
      ("legal", String.ofList (if (squeeze true legal).isEmpty then [] else legal))])

def cpfs : List String :=
  ["12345678901", "123456789-01", "123.456.789-01", "1234567890", "123456789012", "123456789-0", "123456789-012",
   "12345678-901", "123.456.78901", "123.456.789-0", "123.456.789-012", "1234.456.789-01", "123-456-789-01",
   "123.456.789.01", "12.345.678/0001-90", "12345678000190", "123456789--01", "123456789 01"]

def around : List (String × String) :=
  [("", ""), ("POSTO ", ""), ("", " LTDA"), ("POSTO ", " LTDA"), ("POSTO", ""), ("", "LTDA"), ("9", ""), ("", "9"),
   ("(", ")"), ("-", "-"), (".", "."), ("Á", "É"), ("  ", "  "), ("A  B ", "  C"), ("_", "_")]

def nameCases : Array Json :=
  let one := cpfs.flatMap fun c => around.map fun (a, b) => shown (a ++ c ++ b) "11222333000181"
  let pairs := [" ", "  ", "-", "", ".", "/", "a", " e "].flatMap fun between =>
    ["12345678901", "123.456.789-01"].flatMap fun second =>
      [shown ("12345678901" ++ between ++ second) "11222333000181", shown ("P 12345678901" ++ between ++ second) ""]
  let nested := ["12345678901 12345678901 12345678901", "123456 12345678901 78901", "123456789 12345678901 -01",
    "123.12345678901.456.789-01", "123.456.789 12345678901-01", "12345678901-12345678901-12345678901"]
  let plain := ["", "   ", "POSTO", " POSTO  DO   SOL ", "BR 101 KM 12345678901", "AUTO POSTO 2 LTDA",
    "FONE 1133334444", "CEP 01310-100", "٤٤٤٤٤٤٤٤٤٤٤"]
  (one ++ pairs ++ (nested ++ plain).flatMap fun n => [shown n "11222333000181", shown n ""]).toArray

def vectors : List Vectors := [⟨"core/public-name", ["B-BR-017"], nameCases⟩]

end Abastevo.CoreNames
