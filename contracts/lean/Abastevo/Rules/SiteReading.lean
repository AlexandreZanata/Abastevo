import Abastevo.Kernel.Contract

/-! The one-paragraph reading of a survey on a page of one fuel (B-BR-SEO-09 of `docs/enterprise/portal-routes.md`):
which sentences it has and what each one says. -/

namespace Abastevo.SiteReading

open Lean (Json toJson)

inductive Fuel | gasoline | ethanol
  deriving DecidableEq, Repr
def Fuel.code : Fuel → String | gasoline => "GASOLINE_REGULAR" | ethanol => "ETHANOL"
def Fuel.name : Fuel → String | gasoline => "gasolina comum" | ethanol => "etanol hidratado"

/-- One row of the comparison with the survey before: whether the stations are the same, and what the mean moved. -/
structure Change where
  fuel : Fuel
  same : Bool
  mean : Option Int
  deriving DecidableEq, Repr

/-- The figures that the page shows; prices are in thousandths of a real. -/
structure Facts where
  period : String := "11/10/2026 a 17/10/2026"
  fuel : Fuel := .gasoline
  /-- Without a place the page is the one of Brazil. -/
  place : Option String := some "Cuiabá (MT)"
  states : Nat := 27
  stations : Nat
  low : Nat
  high : Nat
  mean : Option Nat := none
  /-- The page has the block about the stations of both surveys. -/
  common : Bool := false
  changes : List Change := []
  deriving Repr

inductive Sentence
  | sample | only | flat | range | mean (m : Nat) | common | changed | rose (by_ : Nat) | fell (by_ : Nat) | kept
  deriving DecidableEq, Repr

def movement (common : Bool) (c : Change) : List Sentence :=
  if common then [.common]
  else if c.same = false then [.changed]
  else match c.mean with
    | none => []
    | some d => if 0 < d then [.rose d.toNat] else if d < 0 then [.fell (-d).toNat] else [.kept]

/-- `weekSummary`. -/
def reading (f : Facts) : List Sentence :=
  if f.period = "" ∨ f.stations = 0 then []
  else [.sample, if f.stations = 1 then .only else if f.low = f.high then .flat else .range] ++
      f.mean.toList.map .mean ++
    (f.changes.filter (·.fuel = f.fuel)).flatMap (movement f.common)

/-- The text says that a mean moved, and how much, only when the same stations are in both surveys, for the fuel of the
page and with the figure of the comparison. When the stations changed it gives no movement at all. -/
@[rule "B-BR-SEO-09"]
theorem a_movement_needs_the_same_stations (f : Facts) (n : Nat) :
    (.rose n ∈ reading f → f.common = false ∧ 0 < n ∧ ∃ c ∈ f.changes, c.fuel = f.fuel ∧ c.same = true ∧
        c.mean = some (n : Int)) ∧
    (.fell n ∈ reading f → f.common = false ∧ 0 < n ∧
      ∃ c ∈ f.changes, c.fuel = f.fuel ∧ c.same = true ∧ c.mean = some (-(n : Int))) ∧
    (.kept ∈ reading f → f.common = false ∧ ∃ c ∈ f.changes, c.fuel = f.fuel ∧ c.same = true ∧ c.mean = some 0) := by
  have from_ (s : Sentence) (h : s ∈ reading f) (a : s ≠ .sample) (b : s ≠ .only) (c : s ≠ .flat) (d : s ≠ .range)
      (e : ∀ m, s ≠ .mean m) : ∃ c ∈ f.changes, c.fuel = f.fuel ∧ s ∈ movement f.common c := by
    unfold reading at h
    split at h
    · cases h
    · simp only [List.mem_append, List.mem_cons, List.not_mem_nil, or_false, List.mem_map, List.mem_flatMap,
        List.mem_filter,
        decide_eq_true_eq] at h
      rcases h with ((h | h) | ⟨m, _, h⟩) | ⟨c, ⟨m, q⟩, h⟩
      · exact absurd h a
      · split at h
        · exact absurd h b
        · split at h
          · exact absurd h c
          · exact absurd h d
      · exact absurd h.symm (e m)
      · exact ⟨c, m, q, h⟩
  refine ⟨fun h => ?_, fun h => ?_, fun h => ?_⟩
  all_goals
    obtain ⟨c, mc, q, m⟩ := from_ _ h (by simp) (by simp) (by simp) (by simp) (by simp)
    unfold movement at m
    cases k : f.common <;> simp only [k, Bool.false_eq_true, ite_true, ite_false] at m
    · cases s : c.same <;> simp only [s, Bool.true_eq_false, ite_true, ite_false] at m
      · simp at m
      · cases d : c.mean with
        | none => simp [d] at m
        | some v =>
          simp only [d] at m
          split at m
          · first
              | (simp only [List.mem_singleton, Sentence.rose.injEq] at m
                 exact ⟨rfl, by omega, c, mc, q, s, by rw [d]; congr 1; omega⟩)
              | simp at m
          · split at m
            · first
                | (simp only [List.mem_singleton, Sentence.fell.injEq] at m
                   exact ⟨rfl, by omega, c, mc, q, s, by rw [d]; congr 1; omega⟩)
                | simp at m
            · first
                | exact ⟨rfl, c, mc, q, s, by rw [d]; congr 1; omega⟩
                | simp at m
    · simp at m

/-- A mean is in the text exactly when the page has one, and with its figure; and without a survey or a station there is
no text. -/
@[rule "B-BR-SEO-09"]
theorem the_mean_is_said_only_when_the_page_has_it (f : Facts) (m : Nat) :
    (f.period = "" ∨ f.stations = 0 → reading f = []) ∧
    (¬ (f.period = "" ∨ f.stations = 0) → (.mean m ∈ reading f ↔ f.mean = some m)) := by
  refine ⟨fun h => ite_eq_left h, fun h => ?_⟩
  unfold reading
  rw [ite_eq_right h]
  simp only [List.mem_append, List.mem_cons, List.not_mem_nil, or_false, List.mem_map, List.mem_flatMap]
  constructor
  · rintro (((h | h) | ⟨x, mx, e⟩) | ⟨c, _, h⟩)
    · cases h
    · split at h
      · cases h
      · split at h <;> cases h
    · simp only [Sentence.mean.injEq] at e; subst e; simpa using mx
    · unfold movement at h
      split at h
      · simp at h
      · split at h
        · simp at h
        · split at h
          · cases h
          · split at h
            · simp at h
            · split at h <;> simp at h
  · intro e; exact .inl (.inr ⟨m, by simp [e], rfl⟩)

/-! ### The words -/

def dots : List Char → List Char
  | a :: b :: c :: d :: t => a :: b :: c :: '.' :: dots (d :: t)
  | s => s
def count (n : Nat) : String := String.ofList (dots (Nat.toDigits 10 n).reverse).reverse
def money (n : Nat) : String :=
  "R$ " ++ count (n / 1000) ++ "," ++
      String.ofList [(n / 100 % 10).digitChar, (n / 10 % 10).digitChar, (n % 10).digitChar]

def Sentence.text (f : Facts) : Sentence → String
  | sample =>
    let (stations, had) := if f.stations = 1 then ("1 posto", "tinha") else (count f.stations ++ " postos", "tinham")
    let place := f.place.getD (toString f.states ++ if f.states = 1 then " estado" else " estados")
    s!"Na pesquisa da ANP de {f.period}, {stations} de {place} {had} preço de {f.fuel.name}."
  | only => s!"O preço encontrado foi {money f.low}."
  | flat => s!"Todos os postos da amostra tinham o mesmo preço: {money f.low}."
  | range => s!"O menor preço da amostra foi {money f.low} e o maior, {money f.high}."
  | mean m => s!"A média da amostra foi {money m}."
  | common => "A lista de postos mudou. Veja abaixo a comparação dos postos presentes nas duas pesquisas."
  | changed => "A amostra de postos mudou em relação à pesquisa anterior; por isso não calculamos variação."
  | rose d => s!"Com os mesmos postos da pesquisa anterior, a média subiu {money d}."
  | fell d => s!"Com os mesmos postos da pesquisa anterior, a média caiu {money d}."
  | kept => "Com os mesmos postos da pesquisa anterior, a média não mudou."

/-! ### Cases for the code -/

def cases : Array Json :=
  let one (f : Facts) : Json :=
    vector (Json.mkObj [("period", f.period), ("fuel", f.fuel.code), ("place", toJson (f.place.getD "")),
        ("states", f.states),
        ("stations", f.stations), ("low", f.low), ("high", f.high), ("mean", toJson f.mean), ("common", f.common),
        ("changes", Json.arr (f.changes.map fun c =>
          Json.mkObj [("fuel", c.fuel.code), ("same", c.same), ("mean", toJson c.mean)]).toArray)])
      (" ".intercalate ((reading f).map (Sentence.text f)))
  let base : Facts := { stations := 6, low := 6000, high := 6500, mean := some 6250 }
  let own (same : Bool) (d : Option Int) : List Change := [⟨.gasoline, same, d⟩]
  let other : Change := ⟨.ethanol, true, some 999⟩
  #[one base, one { base with stations := 0 }, one { base with period := "" }, one { base with mean := none },
    one { base with stations := 1, high := 6000, mean := none }, one { base with stations := 2, high := 6000 },
    one { base with place := none }, one { base with place := none, states := 1, stations := 1500 },
    one { base with fuel := .ethanol, changes := [other] }, one { base with changes := [other] },
    one { base with changes := own true (some 100) }, one { base with changes := own true (some 1) },
    one { base with changes := own true (some (-50)) }, one { base with changes := own true (some 0) },
    one { base with changes := own true none }, one { base with changes := own false none },
    one { base with changes := own false (some 100) }, one { base with changes := other :: own true (some 1234567) },
    one { base with common := true }, one { base with common := true, changes := own false none },
    one { base with common := true, changes := own true (some 10) },
        one { base with common := true, changes := [other] },
    one { base with stations := 1234567, low := 999, high := 1000000, mean := some 130000 }]

def vectors : List Vectors := [ ⟨"site/week-reading", ["B-BR-SEO-09"], cases⟩ ]

end Abastevo.SiteReading
