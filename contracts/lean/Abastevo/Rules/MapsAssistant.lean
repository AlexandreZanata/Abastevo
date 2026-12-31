import Abastevo.Kernel.Contract

/-! What goes to an assistant and what comes back (`docs/android/map-assistant.md`, B-BR-MAP-ASSIST-01). Only the name
of a city may leave, with consent. A reply is never an address, a coordinate or a command: it is a name that is compared
with the pins on the map. The letters of the model are the plain alphabet and those of Portuguese names. -/

namespace Abastevo.MapsAssistant

open Lean (Json toJson)

/-! ### Letters -/

def accents : List (Char × Char) :=
  [('á', 'a'), ('à', 'a'), ('â', 'a'), ('ã', 'a'), ('é', 'e'), ('ê', 'e'), ('í', 'i'), ('ó', 'o'), ('ô', 'o'),
    ('õ', 'o'), ('ú', 'u'), ('ç', 'c'), ('Á', 'a'), ('Â', 'a'), ('Ã', 'a'), ('É', 'e'), ('Ê', 'e'), ('Í', 'i'),
    ('Ó', 'o'), ('Ô', 'o'), ('Õ', 'o'), ('Ú', 'u'), ('Ç', 'c'), ('º', 'º'), ('ª', 'ª')]

/-- The letter that is compared: small and without its accent. Digits stay, and every other sign separates words. -/
def fold (c : Char) : Option Char :=
  if c.isAlpha then some c.toLower else if c.isDigit then some c else accents.lookup c

def letter (c : Char) : Bool := c.isAlpha || (accents.lookup c).isSome

/-! ### The city that leaves -/

def plain (c : Char) : Bool := letter c || [' ', '\'', '’', '-'].contains c

def town (text : List Char) : Bool :=
  decide (2 ≤ text.length) && text.all plain && text.head?.any letter && text.getLast?.any letter

/-- `Aurora / SP`: one bar, at most one space on each side, and the two letters of a state. -/
def withState (label : List Char) : Bool :=
  let body := label.takeWhile (· != '/')
  let tail := (label.dropWhile (· != '/')).drop 1
  label.contains '/' && town (if body.getLast? == some ' ' then body.dropLast else body) &&
    (let code := if tail.head? == some ' ' then tail.drop 1 else tail
    code.length == 2 && code.all Char.isUpper)

def city (consent : Bool) (label : List Char) : Option (List Char) :=
  if consent && decide (2 ≤ label.length ∧ label.length ≤ 65) && (town label || withState label) then some label
  else none

theorem upper_is_letter {c : Char} (h : c.isUpper = true) : letter c = true := by
  simp [letter, Char.isAlpha, h]

theorem town_plain {text : List Char} (h : town text = true) : ∀ c ∈ text, plain c = true := by
  simp only [town, Bool.and_eq_true, List.all_eq_true] at h
  exact h.1.1.2

/-- Without consent nothing about the city leaves. With it, the text is the label on the screen and nothing more: at
most sixty-five letters, spaces, hyphens, apostrophes and the bar of the state, so it holds no digit of a coordinate. -/
@[rule "B-BR-MAP-ASSIST-01"]
theorem only_the_name_of_a_city_leaves_and_with_consent (consent : Bool) (label text : List Char)
    (h : city consent label = some text) :
    consent = true ∧ text = label ∧ text.length ≤ 65 ∧ (∀ c ∈ text, plain c = true ∨ c = '/') ∧
      ∀ c ∈ text, c.isDigit = false := by
  unfold city at h
  split at h
  · rename_i good
    simp only [Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq] at good
    simp only [Option.some.injEq] at h
    subst h
    have signs : ∀ c ∈ label, plain c = true ∨ c = '/' := by
      intro c member
      rcases good.2 with is | is
      · exact .inl (town_plain is c member)
      · simp only [withState, Bool.and_eq_true] at is
        obtain ⟨⟨_, body⟩, code⟩ := is
        rw [← List.takeWhile_append_dropWhile (p := (· != '/')) (l := label)] at member
        rcases List.mem_append.mp member with before | after
        · split at body
          · rename_i space
            obtain ⟨before_, parts⟩ := List.getLast?_eq_some_iff.mp (by simpa using space)
            rw [parts, List.dropLast_concat] at body
            rw [parts] at before
            rcases List.mem_append.mp before with m | m
            · exact .inl (town_plain body c m)
            · simp only [List.mem_singleton] at m; subst m; exact .inl (by decide)
          · exact .inl (town_plain body c before)
        · cases rest : label.dropWhile (· != '/') with
          | nil => rw [rest] at after; cases after
          | cons bar tail =>
            have head := List.head_dropWhile_not (p := (· != '/')) (l := label) (by simp [rest])
            simp only [rest, List.head_cons, bne_eq_false_iff_eq] at head
            rw [rest] at after code
            simp only [List.drop_succ_cons, List.drop_zero] at code
            rcases List.mem_cons.mp after with is | m
            · exact .inr (is.trans head)
            · simp only [List.all_eq_true] at code
              split at code
              · cases tail with
                | nil => cases m
                | cons first others =>
                  rename_i space
                  simp only [List.head?_cons, beq_iff_eq, Option.some.injEq] at space
                  simp only [List.drop_succ_cons, List.drop_zero] at code
                  rcases List.mem_cons.mp m with is | m
                  · rw [is, space]; exact .inl (by decide)
                  · exact .inl (by simp [plain, upper_is_letter (code.2 c m)])
              · exact .inl (by simp [plain, upper_is_letter (code.2 c m)])
    refine ⟨good.1.1, rfl, good.1.2.2, signs, fun c member => ?_⟩
    cases digit : c.isDigit with
    | false => rfl
    | true =>
      exfalso
      have range : 48 ≤ c.val ∧ c.val ≤ 57 := by simpa [Char.isDigit] using digit
      have no : plain c = false ∧ c ≠ '/' := by
        have small : c.val.toNat ≤ 57 ∧ 48 ≤ c.val.toNat := ⟨range.2, range.1⟩
        have is : c ∈ ['0', '1', '2', '3', '4', '5', '6', '7', '8', '9'] := by
          have back : c = Char.ofNat c.val.toNat := (Char.ofNat_toNat c).symm
          rw [back]
          generalize c.val.toNat = n at small
          have : n = 48 ∨ n = 49 ∨ n = 50 ∨ n = 51 ∨ n = 52 ∨ n = 53 ∨ n = 54 ∨ n = 55 ∨ n = 56 ∨ n = 57 := by omega
          rcases this with h | h | h | h | h | h | h | h | h | h <;> subst h <;> decide
        simp only [List.mem_cons, List.not_mem_nil, or_false] at is
        rcases is with h | h | h | h | h | h | h | h | h | h <;> subst h <;> decide
      rcases signs c member with is | is
      · rw [no.1] at is; cases is
      · exact no.2 is
  · cases h

/-! ### The name that comes back -/

def trimmed (drop : Char → Bool) (text : List Char) : List Char := (text.reverse.dropWhile drop).reverse

def spaces (c : Char) : Bool := c == ' '

def ending (c : Char) : Bool := c == ' ' || c == '.' || c == ','

def mark : List Char := "ABAST:".toList

/-- The reply without the blanks around it, the word that marks the answer and the full stop of a sentence. -/
def core (raw : List Char) : List Char :=
  let text := trimmed spaces (raw.dropWhile spaces)
  trimmed ending ((if mark.isPrefixOf text then text.drop mark.length else text).dropWhile spaces)

def allowed (c : Char) : Bool := letter c || c.isDigit || " '’`´&.,/()+-".toList.contains c

def word (c : Char) : Bool := letter c || c.isDigit

def starts (beginning : String) (text : List Char) : Bool := beginning.toList.isPrefixOf (text.map Char.toLower)

/-- `aurora.app/`: a letter, a dot, two letters or more and a bar. -/
def dotted : List Char → Bool
  | first :: dot :: rest => letter first && dot == '.' && decide (2 ≤ (rest.takeWhile letter).length) &&
      (rest.dropWhile letter).head? == some '/'
  | _ => false

def linkHere (before : Option Char) (text : List Char) : Bool :=
  !before.any word && starts "www." text && (text.drop 4).head?.any letter ||
    ["com", "net", "org", "gov"].any (fun kind =>
      starts ("." ++ kind ++ ".br") text && !(text.drop 7).head?.any word) ||
    dotted text

def link (before : Option Char) : List Char → Bool
  | [] => false
  | c :: rest => linkHere before (c :: rest) || link (some c) rest

def placeName (raw : List Char) : Option (List Char) :=
  if 96 < raw.length then none
  else
    let name := core raw
    if decide (2 ≤ name.length ∧ name.length ≤ 80) && name.all allowed && decide (2 ≤ name.countP letter) &&
        !link none name then some name else none

theorem trimmed_inside (drop : Char → Bool) (text : List Char) : trimmed drop text <:+: text := by
  unfold trimmed
  have := List.reverse_infix.mpr (List.dropWhile_suffix drop (l := text.reverse)).isInfix
  rwa [List.reverse_reverse] at this

theorem core_inside (raw : List Char) : core raw <:+: raw := by
  unfold core
  refine (trimmed_inside _ _).trans ((List.dropWhile_suffix _).isInfix.trans ?_)
  have text : trimmed spaces (raw.dropWhile spaces) <:+: raw :=
    (trimmed_inside _ _).trans (List.dropWhile_suffix _).isInfix
  split
  · exact (List.drop_suffix _ _).isInfix.trans text
  · exact text

/-- A reply is used only as a name: a piece of the reply, in one line, of at most eighty signs of the register, with two
letters and no web address. So a coordinate, a link with its scheme, a command and a tag never reach the map. -/
@[rule "B-BR-MAP-ASSIST-01"]
theorem a_reply_is_a_name_or_nothing (raw name : List Char) (h : placeName raw = some name) :
    name <:+: raw ∧ name.length ≤ 80 ∧ link none name = false ∧ 2 ≤ name.countP letter ∧
      (∀ c ∈ name, allowed c = true) ∧
      ∀ c ∈ ['\n', '\r', '\t', ':', '?', '=', '<', '>', '@', '#', '%', '_', '\\', '"', ';'], c ∉ name := by
  unfold placeName at h
  split at h
  · cases h
  · simp only at h
    split at h
    · rename_i good
      simp only [Bool.and_eq_true, decide_eq_true_eq, List.all_eq_true, Bool.not_eq_true'] at good
      simp only [Option.some.injEq] at h
      subst h
      refine ⟨core_inside raw, good.1.1.1.2, good.2, good.1.2, good.1.1.2, fun c bad member => ?_⟩
      have fine := good.1.1.2 c member
      simp only [List.mem_cons, List.not_mem_nil, or_false] at bad
      rcases bad with h | h | h | h | h | h | h | h | h | h | h | h | h | h | h <;> subst h <;> revert fine <;> decide
    · cases h

/-! ### The pins that are offered -/

/-- The words of a name, as they are compared. -/
def wordsFrom (open_ : List Char) : List Char → List (List Char)
  | [] => if open_.isEmpty then [] else [open_.reverse]
  | c :: rest => match fold c with
    | some same => wordsFrom (same :: open_) rest
    | none => if open_.isEmpty then wordsFrom [] rest else open_.reverse :: wordsFrom [] rest

def words (name : List Char) : List (List Char) := wordsFrom [] name

def within (key : List (List Char)) : List (List Char) → Bool
  | [] => key.isEmpty
  | first :: rest => key.isPrefixOf (first :: rest) || within key rest

inductive Service | fuel | charging
  deriving DecidableEq, Repr

structure Pin where
  id : Nat
  name : List Char
  legal : Option (List Char) := none
  fuel : Bool := true
  charging : Bool := false

def Pin.serves (p : Pin) : Service → Bool
  | .fuel => p.fuel
  | .charging => p.charging

def Pin.registered (p : Pin) : List (List Char) := (p.legal.map words).getD []

def Pin.exact (p : Pin) (key : List (List Char)) : Bool := key == words p.name || key == p.registered

def Pin.holds (p : Pin) (key : List (List Char)) : Bool := within key (words p.name) || within key p.registered

/-- The pins of a reply, the exact names first. `none` is a reply that is not a name. -/
def lookup (raw : List Char) (service : Service) (pins : List Pin) : Option (List Pin) :=
  (placeName raw).map fun name =>
    let mine := pins.filter (·.serves service)
    let key := words name
    ((mine.filter (·.exact key)).take 5 ++ (mine.filter fun p => !p.exact key && p.holds key).take 5).take 5

theorem within_self (key : List (List Char)) : within key key = true := by
  cases key with
  | nil => rfl
  | cons first rest => simp [within]

theorem within_is_a_part {key text : List (List Char)} (h : within key text = true) : key <:+: text := by
  induction text with
  | nil => simp only [within, List.isEmpty_iff] at h; subst h; exact List.infix_rfl
  | cons first rest ih =>
    simp only [within, Bool.or_eq_true] at h
    rcases h with h | h
    · exact (List.isPrefixOf_iff_prefix.mp h).isInfix
    · exact (ih h).trans (List.suffix_cons first rest).isInfix

theorem take_all {α : Type} {l : List α} {n : Nat} (h : (l.take n).length < n) : l.take n = l := by
  apply List.take_of_length_le
  rw [List.length_take] at h
  omega

/-- A reply offers at most five pins. Each is a pin of the map for the chosen service, and all of the words of the reply
stand together in its name or in its registered name. A part of a name is offered only after every exact name, and when
there are fewer than five, no pin with that name was left out. -/
@[rule "B-BR-MAP-ASSIST-01"]
theorem a_reply_only_offers_pins_of_the_map (raw : List Char) (service : Service) (pins found : List Pin)
    (h : lookup raw service pins = some found) : ∃ name, placeName raw = some name ∧ found.length ≤ 5 ∧
      (∀ p ∈ found, p ∈ pins ∧ p.serves service = true ∧
        (words name <:+: words p.name ∨ words name <:+: p.registered)) ∧
      (∃ same part, found = same ++ part ∧ (∀ p ∈ same, p.exact (words name) = true) ∧
        (part ≠ [] → ∀ p ∈ pins, p.serves service = true → p.exact (words name) = true → p ∈ same)) ∧
      (found.length < 5 → ∀ p ∈ pins, p.serves service = true → p.holds (words name) = true → p ∈ found) := by
  unfold lookup at h
  cases known : placeName raw with
  | none => rw [known] at h; cases h
  | some name =>
    rw [known] at h
    simp only [Option.map_some, Option.some.injEq] at h
    refine ⟨name, rfl, ?_⟩
    generalize words name = key at *
    generalize hs : (pins.filter (·.serves service)).filter (·.exact key) = same at h
    generalize hp : (pins.filter (·.serves service)).filter (fun p => !p.exact key && p.holds key) = part at h
    have insame (p : Pin) : p ∈ same ↔ (p ∈ pins ∧ p.serves service = true) ∧ p.exact key = true := by
      rw [← hs]; simp only [List.mem_filter]
    have inpart (p : Pin) : p ∈ part ↔
        (p ∈ pins ∧ p.serves service = true) ∧ p.exact key = false ∧ p.holds key = true := by
      rw [← hp]; simp only [List.mem_filter, Bool.and_eq_true, Bool.not_eq_true']
    have holds_exact (p : Pin) (is : p.exact key = true) : p.holds key = true := by
      simp only [Pin.exact, Bool.or_eq_true, beq_iff_eq] at is
      rcases is with is | is
      · simp [Pin.holds, ← is, within_self]
      · simp [Pin.holds, ← is, within_self]
    subst h
    refine ⟨by rw [List.length_take]; omega, ?_, ?_, ?_⟩
    · intro p member
      have good : (p ∈ pins ∧ p.serves service = true) ∧ p.holds key = true := by
        rcases List.mem_append.mp (List.mem_of_mem_take member) with m | m
        · have := (insame p).mp (List.mem_of_mem_take m); exact ⟨this.1, holds_exact p this.2⟩
        · have := (inpart p).mp (List.mem_of_mem_take m); exact ⟨this.1, this.2.2⟩
      refine ⟨good.1.1, good.1.2, ?_⟩
      have h := good.2
      simp only [Pin.holds, Bool.or_eq_true] at h
      exact h.imp within_is_a_part within_is_a_part
    · refine ⟨same.take 5, (part.take 5).take (5 - (same.take 5).length), ?_, ?_, ?_⟩
      · rw [List.take_append, List.take_take]; rfl
      · intro p member; exact ((insame p).mp (List.mem_of_mem_take member)).2
      · intro some_ p member serves is
        have room : (same.take 5).length < 5 := by
          rcases Nat.lt_or_ge (same.take 5).length 5 with h | h
          · exact h
          · exfalso; apply some_; rw [Nat.sub_eq_zero_of_le h]; rfl
        rw [take_all room]; exact (insame p).mpr ⟨⟨member, serves⟩, is⟩
    · intro few p member serves is
      have all := take_all few
      rw [all]
      rw [all, List.length_append] at few
      rw [take_all (l := same) (by omega), take_all (l := part) (by omega)]
      apply List.mem_append.mpr
      cases e : p.exact key with
      | true => exact .inl ((insame p).mpr ⟨⟨member, serves⟩, e⟩)
      | false => exact .inr ((inpart p).mpr ⟨⟨member, serves⟩, e, is⟩)

/-! ### Cases for the code -/

def opt (text : Option (List Char)) : Json := (text.map fun t => Json.str (String.ofList t)).getD Json.null

def cityCases : Array Json :=
  let one (consent : Bool) (label : String) :=
    vector (Json.mkObj [("consent", toJson consent), ("label", label)]) (opt (city consent label.toList))
  let long (n : Nat) := String.ofList (List.replicate n 'a')
  let labels := ["Aurora", "São Miguel / SP", "Aurora/SP", "Aurora /SP", "Aurora/ SP", "Aurora  / SP", "Aurora /  SP",
    "Aurora / Sp", "Aurora / S", "Aurora / SPX", "Aurora / SP ", "Aurora / S1", "Aurora / SP / PR", "/ SP", "A/SP",
    "Pã", "A", "", " Aurora", "Aurora ", "-Aurora", "Aurora-", "Santa Rita-Sul", "Olho-d’Água", "Olho d'Água",
    "Aurora 2", "4106902", "-25.42, -49.27", "Aurora, SP", "Aurora.", "Aurora\nSul", "Aurora\tSul", "Aurora/xx.app",
    "geo:0,0", "Aurora (SP)", long 2, long 64, long 65, long 66, long 60 ++ " / SP", long 61 ++ " / SP"]
  (labels.map (one true) ++ (labels.take 6).map (one false)).toArray

def replies : List String :=
  let long (n : Nat) := String.ofList (List.replicate n 'a')
  ["Posto Sol", "ABAST: Posto Sol", "ABAST:Posto Sol", " ABAST:   Posto Sol. ", "abast: Posto Sol", "ABAST: ABAST: Sol",
    "posto SÓL", "Posto Sol.,. ,", ".Posto Sol", "POSTO-SOL", "Posto/Sol", "Posto  Sol", "Sol", "So", "S", "1º Sol",
    "Posto", "Posto Sol\n", "Posto\nSol", "Posto\tSol", "\tPosto Sol", "Posto Sol\r", "geo:0,0", "-25.42, -49.27",
    "123456", "12 a", "12 ab", "", "ABAST:", "ABAST: A", "https://aurora.example", "www.aurora", "WWW.Aurora",
    "awww.aurora", "www.8 aurora", "-www.aurora", "www aurora", "aurora.com.br", "aurora.COM.BR", "aurora.com.bra",
    "aurora.com.br/x", "aurora.gov.br", "aurora.edu.br", "aurora.com", "aurora.app/sol", "aurora.a/sol", "S.A/Sol",
    "a.bc/", "1.bc/", "a@aurora", "<b>", "Sol; Posto", "Sol_Posto", "Sol & Mar", "D`Oeste (Matriz)", "Z+Z 10",
    "Aurora Filhos", "Novo Posto Sol", "Sol Novo", "Mar", long 80, long 81, long 80 ++ " ... , ",
    String.ofList (List.replicate 95 ' ') ++ "a",
    String.ofList (List.replicate 94 ' ') ++ "ab", String.ofList (List.replicate 95 ' ') ++ "ab"]

def replyCases : Array Json :=
  let pins : List Pin := [
    { id := 1, name := "Novo Posto Sol".toList },
    { id := 2, name := "Posto Sol".toList, fuel := false, charging := true },
    { id := 3, name := "POSTO SÓL".toList, legal := some "Aurora & Filhos".toList, charging := true },
    { id := 4, name := "Posto Solar".toList }, { id := 5, name := "Ponto".toList, legal := some "SOL E MAR".toList },
    { id := 6, name := "1º Sol, Matriz".toList }, { id := 7, name := "".toList, legal := some "posto-sol".toList },
    { id := 8, name := "Posto do Sol".toList, fuel := false }]
  let one (raw : String) (service : Service) (pins : List Pin) :=
    vector (Json.mkObj [("reply", raw), ("charging", toJson (service == .charging)),
        ("pins", Json.arr (pins.toArray.map fun p => Json.mkObj [("id", toJson p.id),
          ("name", String.ofList p.name), ("legal", opt p.legal), ("fuel", toJson p.fuel),
          ("charging", toJson p.charging)]))])
      (Json.mkObj [("name", opt (placeName raw.toList)), ("found", match lookup raw.toList service pins with
        | some found => toJson (found.map Pin.id)
        | none => Json.null)])
  let row (n : Nat) (name : String) (from_ : Nat) :=
    (List.range n).map fun i => ({ id := from_ + i, name := name.toList } : Pin)
  let crowds := [row 6 "Sol" 1, row 6 "Posto Sol" 1, row 3 "Posto Sol" 1 ++ row 3 "Sol" 10,
    row 6 "Posto Sol" 1 ++ row 1 "Sol" 10,
    row 6 "Posto Sol" 1 ++ row 5 "Sol" 10, row 6 "Posto Sol" 1 ++ row 6 "Sol" 10, row 4 "Sol" 10 ++ row 2 "Posto Sol" 1,
    row 5 "Sol" 10 ++ row 2 "Posto Sol" 1, row 4 "Posto Sol" 1, []]
  (replies.map (one · .fuel pins) ++ (replies.take 20).map (one · .charging pins) ++
    crowds.map (one "Sol" .fuel ·)).toArray

def vectors : List Vectors :=
  [ ⟨"maps/assistant-city", ["B-BR-MAP-ASSIST-01"], cityCases⟩,
    ⟨"maps/assistant-reply", ["B-BR-MAP-ASSIST-01"], replyCases⟩ ]

end Abastevo.MapsAssistant
