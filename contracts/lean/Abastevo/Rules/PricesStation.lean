import Abastevo.Kernel.Contract

/-! The name and the address of a station (`docs/product/stations/identity-and-ev-catalog.md`). The texts are words of
Portuguese: upper case is modelled for them and not for every script. -/

namespace Abastevo.PricesStation

open Lean (Json toJson)

/-! ### The name -/

/-- One space between the words and none around them. -/
def clean (text : String) : String :=
  " ".intercalate ((text.toList.splitBy fun a b => a.isWhitespace == b.isWhitespace).filterMap fun word =>
    if word.any Char.isWhitespace then none else some (String.ofList word))

/-- The letters with an accent, their capital and their plain capital. -/
def accents : List (Char × Char × Char) :=
  [('ã', 'Ã', 'A'), ('á', 'Á', 'A'), ('â', 'Â', 'A'), ('é', 'É', 'E'), ('ê', 'Ê', 'E'), ('í', 'Í', 'I'),
   ('ó', 'Ó', 'O'), ('ô', 'Ô', 'O'), ('õ', 'Õ', 'O'), ('ú', 'Ú', 'U'), ('ç', 'Ç', 'Ç')]

def upper (c : Char) : Char := ((accents.find? (·.1 == c)).map (·.2.1)).getD c.toUpper

def plain (c : Char) : Char := ((accents.find? (·.2.1 == upper c)).map (·.2.2)).getD (upper c)

def isLetter (c : Char) : Bool := c.isAlpha || accents.any fun a => a.1 == c || a.2.1 == c

/-- The letters and digits, in upper case. -/
def identity (text : String) : List Char := (text.toList.filter fun c => isLetter c || c.isDigit).map upper

def placeholders : List (List Char) := ["NAO POSSUI".toList, "SEM NOME".toList, "NAO INFORMADO".toList]

/-- `usableTradeName`, on cleaned texts. -/
def usable (trade legal cnpj : String) : Bool :=
  !(identity trade == [] || trade.toList.map upper == legal.toList.map upper ||
    (cnpj != "" && identity trade == identity cnpj) || placeholders.contains (trade.toList.map plain))

/-- `StationDisplayName`. -/
def displayName (legal trade cnpj correction : String) : String :=
  if clean correction ≠ "" then clean correction
  else if usable (clean trade) (clean legal) cnpj then clean trade
  else clean legal

/-- An approved correction of the community comes first, whatever the sources say. -/
@[rule "B-BR-STATION-NAME-01"]
theorem an_approved_correction_comes_first (legal trade cnpj correction : String) (h : clean correction ≠ "") :
    displayName legal trade cnpj correction = clean correction := by simp [displayName, h]

/-- A trade name counts as absent when it has no letter or digit, repeats the legal name, is the CNPJ, or is one of the
words that mean that there is none. -/
theorem what_counts_as_no_trade_name (trade legal cnpj : String)
    (h : identity trade = [] ∨ trade.toList.map upper = legal.toList.map upper ∨
      cnpj ≠ "" ∧ identity trade = identity cnpj ∨ trade.toList.map plain ∈ placeholders) :
    usable trade legal cnpj = false := by
  rcases h with h | h | ⟨n, h⟩ | h
  · simp [usable, h]
  · simp [usable, h]
  · simp [usable, h, n]
  · simp [usable, h]

/-- And nothing else does. -/
theorem every_other_trade_name_is_shown (trade legal cnpj : String) (h : usable trade legal cnpj = false) :
    identity trade = [] ∨ trade.toList.map upper = legal.toList.map upper ∨
      (cnpj ≠ "" ∧ identity trade = identity cnpj) ∨ trade.toList.map plain ∈ placeholders := by
  simp only [usable, Bool.not_eq_eq_eq_not, Bool.not_false, Bool.or_eq_true, beq_iff_eq, Bool.and_eq_true, bne_iff_ne,
    ne_eq, List.contains_iff_mem] at h
  rcases h with ((h | h) | h) | h
  · exact .inl h
  · exact .inr (.inl h)
  · exact .inr (.inr (.inl h))
  · exact .inr (.inr (.inr h))

/-- Without a correction the trade name is shown, and the legal name exactly when the trade name means nothing. -/
@[rule "B-BR-STATION-NAME-01"]
theorem the_legal_name_is_shown_only_without_a_trade_name (legal trade cnpj correction : String)
    (h : clean correction = "") (d : clean trade ≠ clean legal) :
    (displayName legal trade cnpj correction = clean legal ↔
      identity (clean trade) = [] ∨ (clean trade).toList.map upper = (clean legal).toList.map upper ∨
        (cnpj ≠ "" ∧ identity (clean trade) = identity cnpj) ∨ (clean trade).toList.map plain ∈ placeholders) ∧
    (displayName legal trade cnpj correction ≠ clean legal →
      displayName legal trade cnpj correction = clean trade) := by
  cases u : usable (clean trade) (clean legal) cnpj with
  | false =>
    have e : displayName legal trade cnpj correction = clean legal := by simp [displayName, h, u]
    exact ⟨⟨fun _ => every_other_trade_name_is_shown _ _ _ u, fun _ => e⟩, fun n => absurd e n⟩
  | true =>
    have e : displayName legal trade cnpj correction = clean trade := by simp [displayName, h, u]
    refine ⟨⟨fun l => absurd (e.symm.trans l) d, fun w => ?_⟩, fun _ => e⟩
    rw [what_counts_as_no_trade_name _ _ _ w] at u; cases u

/-- A station with a legal name is never left without a name. -/
@[rule "B-BR-STATION-NAME-01"]
theorem a_station_with_a_legal_name_has_a_name (legal trade cnpj correction : String) (h : clean legal ≠ "") :
    displayName legal trade cnpj correction ≠ "" := by
  unfold displayName; split
  · assumption
  · split
    · next u => intro e; rw [e] at u; simp [usable, identity] at u
    · exact h

/-- A name cell of the weekly sheet: without a letter it names nobody. The cases have no CPF. -/
def surveyName (cell : String) : String := if cell.toList.any isLetter then clean cell else ""

/-- `SurveySeller.Name`: `FANTASIA` and `RAZÃO` follow the same order as every other name. -/
def surveyDisplayName (legal trade cnpj : String) : String := displayName (surveyName legal) (surveyName trade) cnpj ""

theorem clean_empty : clean "" = "" := by decide

/-- A trade cell without a letter, as a number, leaves the legal name. -/
@[rule "B-BR-STATION-SURVEY-01"]
theorem a_trade_cell_without_a_letter_is_empty (legal trade cnpj : String) (h : trade.toList.any isLetter = false) :
    surveyDisplayName legal trade cnpj = clean (surveyName legal) := by
  have e : surveyName trade = "" := by simp [surveyName, h]
  have n : usable "" (clean (surveyName legal)) cnpj = false := what_counts_as_no_trade_name _ _ _ (.inl (by decide))
  simp [surveyDisplayName, displayName, e, clean_empty, n]

/-- With a trade name that can be used, the sheet names the seller by it. -/
@[rule "B-BR-STATION-SURVEY-01"]
theorem the_trade_cell_names_the_seller (legal trade cnpj : String)
    (h : usable (clean (surveyName trade)) (clean (surveyName legal)) cnpj = true) :
    surveyDisplayName legal trade cnpj = clean (surveyName trade) := by
  simp [surveyDisplayName, displayName, clean_empty, h]

/-! ### The address -/

inductive Origin | anp | rfb | osm | cnefe | municipality | unknown
  deriving DecidableEq, Repr

def Origin.code : Origin → String
  | anp => "anp" | rfb => "rfb" | osm => "osm" | cnefe => "cnefe" | municipality => "municipality"
  | unknown => "coordinates"

/-- The order of the rule; a source in no list has no place in it. -/
def Origin.rank : Origin → Nat
  | anp => 1 | rfb => 2 | osm => 3 | cnefe => 4 | municipality => 5 | unknown => 6

/-- One known address, with what its parts have. -/
structure Address where
  origin : Origin
  street : Bool := false
  raw : Bool := false
  /-- A municipality name with a letter; a code is not one. -/
  name : Bool := false
  state : Bool := false
  deriving DecidableEq, Repr

def Address.fits (a : Address) : Bool :=
  match a.origin with
  | .unknown => false
  | .municipality => a.name && a.state
  | _ => a.street || a.raw

/-- One step of `SelectStationAddress`; the place in the list says which address it is. -/
def step (best : Option (Nat × Address)) (c : Nat × Address) : Option (Nat × Address) :=
  match best with
  | some b => if c.2.fits ∧ c.2.origin.rank < b.2.origin.rank then some c else some b
  | none => if c.2.fits then some c else none

def select (l : List (Nat × Address)) : Option (Nat × Address) := l.foldl step none

/-- What is chosen fits, comes before every other source, and is the first one of its own source. -/
def Chosen (seen : List (Nat × Address)) : Option (Nat × Address) → Prop
  | none => ∀ c ∈ seen, c.2.fits = false
  | some b => b.2.fits = true ∧ ∃ pre post, seen = pre ++ b :: post ∧
      (∀ c ∈ pre, c.2.fits = true → b.2.origin.rank < c.2.origin.rank) ∧
      ∀ c ∈ post, c.2.fits = true → b.2.origin.rank ≤ c.2.origin.rank

theorem step_chosen (seen : List (Nat × Address)) (best : Option (Nat × Address)) (c : Nat × Address)
    (h : Chosen seen best) : Chosen (seen ++ [c]) (step best c) := by
  cases best with
  | none =>
    simp only [Chosen] at h
    by_cases f : c.2.fits = true
    · simp only [step, f, ite_true, Chosen, true_and]
      exact ⟨seen, [], rfl, fun d m g => absurd g (by simp [h d m]), fun d m => (by cases m)⟩
    · simp only [step, f, Chosen]
      intro d m
      rcases List.mem_append.1 m with m | m
      · exact h d m
      · simp only [List.mem_singleton] at m; subst m; simpa using f
  | some b =>
    obtain ⟨fb, pre, post, e, before, after⟩ := h
    by_cases f : c.2.fits = true ∧ c.2.origin.rank < b.2.origin.rank
    · simp only [step, f, and_self, ite_true, Chosen, true_and]
      refine ⟨seen, [], rfl, fun d m g => ?_, fun d m => (by cases m)⟩
      rw [e] at m
      rcases List.mem_append.1 m with m | m
      · have := before d m g; omega
      · rcases List.mem_cons.1 m with m | m
        · rw [m]; exact f.2
        · have := after d m g; omega
    · simp only [step, f, ite_false, Chosen, fb, true_and]
      refine ⟨pre, post ++ [c], by simp [e], before, fun d m g => ?_⟩
      rcases List.mem_append.1 m with m | m
      · exact after d m g
      · simp only [List.mem_singleton] at m; subst m
        have : ¬ d.2.origin.rank < b.2.origin.rank := fun r => f ⟨g, r⟩
        omega

theorem select_chosen (l : List (Nat × Address)) : Chosen l (select l) := by
  have go : ∀ (rest seen : List (Nat × Address)) (best : Option (Nat × Address)), Chosen seen best →
      Chosen (seen ++ rest) (rest.foldl step best) := by
    intro rest
    induction rest with
    | nil => intro seen best h; simpa using h
    | cons c rest ih => intro seen best h; have := ih _ _ (step_chosen seen best c h); simpa using this
  have := go l [] none (fun _ m => (by cases m))
  rwa [List.nil_append] at this

/-- The address shown is of the first source of the order that has one. The caller gives the newest of each source
first, and it is that one: every address before it that could be shown is of a later source. -/
@[rule "B-BR-STATION-ADDRESS-01"]
theorem the_first_source_with_an_address_is_shown (l : List (Nat × Address)) (b : Nat × Address)
    (h : select l = some b) : b.2.fits = true ∧ ∃ pre post, l = pre ++ b :: post ∧
      (∀ c ∈ pre, c.2.fits = true → b.2.origin.rank < c.2.origin.rank) ∧
      ∀ c ∈ post, c.2.fits = true → b.2.origin.rank ≤ c.2.origin.rank := by
  have s := select_chosen l
  rwa [h] at s

/-- No address is shown only when none of them has one: nothing is made up. -/
@[rule "B-BR-STATION-ADDRESS-01"]
theorem no_address_means_that_no_source_has_one (l : List (Nat × Address)) (h : select l = none) (c : Nat × Address)
    (m : c ∈ l) : c.2.fits = false := by
  have s := select_chosen l
  rw [h] at s; exact s c m

/-- A municipality needs its name and its state; a code or a point on the map is never the text. -/
@[rule "B-BR-STATION-ADDRESS-01"]
theorem a_code_is_never_the_address (a : Address) (h : a.fits = true) :
    a.origin ≠ .unknown ∧ (a.origin = .municipality → a.name = true ∧ a.state = true) := by
  cases o : a.origin <;> simp_all [Address.fits]

/-! ### Cases for the code -/

def nameCases : Array Json :=
  let legal := "Comércio de Combustíveis Exemplo Ltda"
  let cnpj := "11222333000181"
  let trades := ["", " ", "-", ".", "*", "***", "Não possui", "NAO POSSUI", " nao   possui ", "Sem Nome", "sem nomes",
    "NÃO INFORMADO", "Não Informado!", "11.222.333/0001-81", "11222333000181", "11222333000182", legal,
    "COMÉRCIO DE COMBUSTÍVEIS EXEMPLO LTDA", "Comercio de Combustíveis Exemplo Ltda", "Posto  Exemplo", "posto exemplo",
    "7", "POSTO EXEMPLO (COMÉRCIO DE COMBUSTÍVEIS EXEMPLO LTDA)", "Ação"]
  let one (l t c k : String) := vector (Json.mkObj [("legal", l), ("trade", t), ("cnpj", c), ("correction", k)])
    (toJson (displayName l t c k))
  let all := trades.flatMap fun t => [one legal t cnpj "", one legal t "" "", one legal t cnpj "Posto do  Trevo",
    one "" t cnpj "  "]
  all.toArray

def surveyCases : Array Json :=
  let cells := ["", "999", "-", "Gás Exemplo", " gás  exemplo ", "SEM NOME", "Exemplo Gás Ltda", "12 34", "A"]
  (cells.flatMap fun (l : String) => cells.map fun (t : String) =>
    vector (Json.mkObj [("legal", l), ("trade", t)]) (toJson (surveyDisplayName l t "11222333000181"))).toArray

def addressCase (l : List Address) : Json :=
  let numbered := (List.range l.length).zip l
  vector (Json.mkObj [("addresses", Json.arr (l.map fun (a : Address) => Json.mkObj [("source", a.origin.code),
      ("street", a.street), ("raw", a.raw), ("name", a.name), ("state", a.state)]).toArray)])
    (((select numbered).map fun (p : Nat × Address) => toJson p.1).getD Json.null)

def addressCases : Array Json :=
  let origins := [Origin.anp, .rfb, .osm, .cnefe, .municipality, .unknown]
  let full (o : Origin) : Address := ⟨o, true, false, true, true⟩
  let empty (o : Origin) : Address := ⟨o, false, false, true, false⟩
  let bools := [true, false]
  let one := origins.flatMap fun o => bools.flatMap fun a => bools.flatMap fun b => bools.flatMap fun c => bools.map
    fun d => addressCase [⟨o, a, b, c, d⟩]
  let two := origins.flatMap fun o => origins.flatMap fun p =>
    [addressCase [full o, full p], addressCase [empty o, full p, full o], addressCase [full o, empty p, full o]]
  let more := [[], origins.map full, origins.reverse.map full, [empty .anp, full .cnefe, full .osm, full .cnefe],
    [full .municipality, empty .rfb, full .municipality]].map addressCase
  (one ++ two ++ more).toArray

def vectors : List Vectors :=
  [⟨"prices/station-name", ["B-BR-STATION-NAME-01"], nameCases⟩,
   ⟨"prices/survey-name", ["B-BR-STATION-SURVEY-01"], surveyCases⟩,
   ⟨"prices/station-address", ["B-BR-STATION-ADDRESS-01"], addressCases⟩]

end Abastevo.PricesStation
