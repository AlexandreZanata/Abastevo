import Abastevo.Rules.Emp6Finding

/-! Findings of a company: what they say, the limits and the baseline (`docs/enterprise/modules/intelligence.md` §4,
BR-FIND-001 and 010). The detectors and the ranges are those of `Emp5Insight`. -/

namespace Abastevo.ClaimsFinding

open Lean
open Emp5Insight (Facts Severity detect settingsOk)

/-! ### The words of a finding (BR-FIND-001) -/

/-- What a person reads: what was seen, and what it does not prove. -/
structure Words where
  title : String
  note : String
  deriving DecidableEq

/-- What the detectors can tell apart in words. -/
inductive Kind | duplicate | meter | product | volume | consumption | document | price

def kind : Facts → Kind
  | .duplicate .. => .duplicate
  | .meter .. => .meter
  | .tank _ _ _ incompatible => if incompatible then .product else .volume
  | .consumption .. => .consumption
  | .document .. => .document
  | .price .. => .price

def words : Kind → Words
  | .duplicate =>
    ⟨"Possível abastecimento duplicado para revisão", "Não comprova fraude ou pagamento duplicado; " ++
      "dois abastecimentos reais ou rateio de um cupom podem coincidir."⟩
  | .meter =>
    ⟨"Leitura inconsistente com a sequência do medidor", "Não comprova adulteração; " ++
      "erros de digitação, foto ilegível ou troca de medidor podem ocorrer."⟩
  | .product =>
    ⟨"Produto incompatível com o tanque cadastrado", "Não comprova desvio; " ++
      "o cadastro do tanque pode estar desatualizado."⟩
  | .volume =>
    ⟨"Volume acima da capacidade cadastrada do tanque", "Não comprova desvio de combustível; " ++
      "tanque auxiliar ou erro de capacidade podem explicar."⟩
  | .consumption =>
    ⟨"Consumo fora da faixa histórica do ativo", "Não comprova irregularidade; " ++
      "carga, trajeto, clima ou abastecimento omitido alteram o consumo."⟩
  | .document =>
    ⟨"Documento divergente do registro operacional", "Não avalia autenticidade fiscal; " ++
      "pode ser anexo trocado ou erro de leitura."⟩
  | .price =>
    ⟨"Preço registrado acima da referência comparável", "Não comprova perda ou sobrepreço; " ++
      "a referência vem de outros postos e instantes."⟩

/-- The words of the finding that these facts raise, if they raise one. -/
def told (f : Facts) : Option Words := (detect f).map fun _ => words (kind f)

/-- The beginnings of the words that blame a person or name a loss or a saving.
They are lists of letters because the kernel reads strings slowly. -/
def blame : List (List Char) :=
  [ ['f', 'r', 'a', 'u', 'd'], ['r', 'o', 'u', 'b'], ['f', 'u', 'r', 't'], ['d', 'e', 's', 'v', 'i'],
    ['a', 'd', 'u', 'l', 't', 'e', 'r'], ['i', 'r', 'r', 'e', 'g', 'u', 'l', 'a', 'r'], ['c', 'u', 'l', 'p', 'a'],
    ['p', 'r', 'e', 'j', 'u', 'í', 'z', 'o'], ['p', 'e', 'r', 'd', 'a'], ['e', 'c', 'o', 'n', 'o', 'm', 'i'],
    ['d', 'e', 's', 'p', 'e', 'r', 'd', 'í', 'c', 'i'], ['s', 'o', 'b', 'r', 'e', 'p', 'r', 'e', 'ç', 'o']]

def within (word : List Char) : List Char → Bool
  | [] => word.isEmpty
  | c :: rest => word.isPrefixOf (c :: rest) || within word rest

def blames (text : List Char) : Bool := blame.any fun w => within w (text.map Char.toLower)

/-- A title never blames anybody. The note may name such a word only to deny it: the word stands before the first
semicolon, in a sentence that starts with a denial. -/
@[rule "BR-FIND-001"]
theorem a_finding_blames_nobody (f : Facts) (w : Words) (h : told f = some w) :
    blames w.title.toList = false ∧ "Não ".toList.isPrefixOf w.note.toList = true ∧
      blames (w.note.toList.dropWhile (· != ';')) = false := by
  have all : ∀ k, blames (words k).title.toList = false ∧ "Não ".toList.isPrefixOf (words k).note.toList = true ∧
      blames ((words k).note.toList.dropWhile (· != ';')) = false := by
    intro k
    cases k <;> simp only [words, String.toList_append, String.reduceToList] <;> decide
  unfold told at h
  cases raised : detect f with
  | none => simp [raised] at h
  | some _ => simp only [raised, Option.map_some, Option.some.injEq] at h; subst h; exact all (kind f)

/-! ### The limits that are in force (BR-FIND-010) -/

/-- A company asks for other limits: they are taken only when each one is inside its range. -/
def save (inForce asked : List Int) : List Int := if settingsOk asked then asked else inForce

/-- Whatever a company asks for and however often, the limits in force are inside the ranges of the catalogue. -/
@[rule "BR-FIND-010"]
theorem no_request_takes_a_limit_out_of_its_range (asked : List (List Int)) :
    settingsOk (asked.foldl save Emp6Finding.defaults) = true := by
  have all : ∀ (l : List (List Int)) (s : List Int), settingsOk s = true → settingsOk (l.foldl save s) = true := by
    intro l
    induction l with
    | nil => intro s h; exact h
    | cons a rest ih =>
      intro s h
      refine ih _ ?_
      unfold save
      split
      · assumption
      · exact h
  exact all asked _ (by decide)

/-! ### What a detector may compare with

BR-KPI-016 asks for a minimum that the company can set, and the code has a fixed one. So these theorems carry no
rule. -/

/-- One closed interval of a vehicle. Without hours it is measured in metres. -/
structure Span where
  id : String
  asset : String := "A"
  product : String := "DIESEL_S10"
  metres : Int := 0
  seconds : Int := 0
  quantity : Int := 0

def Span.hours (s : Span) : Bool := decide (0 < s.seconds)
def Span.usage (s : Span) : Int := if s.hours then s.seconds else s.metres

/-- The same vehicle, the same product and the same kind of meter. -/
def alike (a b : Span) : Bool := a.asset == b.asset && a.product == b.product && a.hours == b.hours

def usages (l : List Span) : Int := (l.map Span.usage).sum
def quantities (l : List Span) : Int := (l.map Span.quantity).sum

/-- The last six intervals like this one among those before it. -/
def baseline (seen : List Span) (s : Span) : List Span :=
  let like := seen.filter (alike s)
  like.drop (like.length - 6)

structure Outlier where
  closedBy : String
  severity : Severity
  usage : Int
  quantity : Int
  spans : Nat

def judge (threshold : Int) (seen : List Span) (s : Span) : Option Outlier :=
  let b := baseline seen s
  if b.length < 3 then none
  else (detect (.consumption (usages b) (quantities b) s.usage s.quantity threshold)).map fun severity =>
    ⟨s.id, severity, usages b, quantities b, b.length⟩

/-- `ConsumptionOutliers`, after the intervals `seen`. -/
def outliers (threshold : Int) : List Span → List Span → List Outlier
  | _, [] => []
  | seen, s :: rest => (judge threshold seen s).toList ++ outliers threshold (seen ++ [s]) rest

/-- An interval is held against three to six earlier ones of the same vehicle, product and kind of meter, and against
the sums of exactly those. A smaller sample never raises a finding. -/
theorem a_small_sample_is_never_a_baseline (threshold : Int) (spans : List Span) (o : Outlier)
    (h : o ∈ outliers threshold [] spans) :
    ∃ before s after base, spans = before ++ s :: after ∧ o.closedBy = s.id ∧ base.Sublist before ∧
      (∀ b ∈ base, b.asset = s.asset ∧ b.product = s.product ∧ b.hours = s.hours) ∧
      3 ≤ base.length ∧ base.length ≤ 6 ∧
      o.spans = base.length ∧ o.usage = usages base ∧ o.quantity = quantities base := by
  have all : ∀ (rest seen : List Span), o ∈ outliers threshold seen rest →
      ∃ before s after, seen ++ rest = before ++ s :: after ∧ judge threshold before s = some o := by
    intro rest
    induction rest with
    | nil => intro seen m; simp [outliers] at m
    | cons s rest ih =>
      intro seen m
      simp only [outliers, List.mem_append, Option.mem_toList] at m
      rcases m with m | m
      · exact ⟨seen, s, rest, rfl, m⟩
      · obtain ⟨before, x, after, e, j⟩ := ih _ m
        exact ⟨before, x, after, by simpa using e, j⟩
  obtain ⟨before, s, after, e, j⟩ := all spans [] h
  refine ⟨before, s, after, baseline before s, by simpa using e, ?_⟩
  unfold judge at j
  simp only at j
  split at j
  · cases j
  · rename_i enough
    simp only [Option.map_eq_some_iff] at j
    obtain ⟨severity, _, rfl⟩ := j
    refine ⟨rfl, (List.drop_sublist _ _).trans List.filter_sublist, ?_, by omega, ?_, rfl, rfl, rfl⟩
    · intro b m
      have := (List.mem_filter.mp ((List.drop_sublist _ _).subset m)).2
      simp only [alike, Bool.and_eq_true, beq_iff_eq] at this
      exact ⟨this.1.1.symm, this.1.2.symm, this.2.symm⟩
    · simp only [baseline, List.length_drop]; omega

/-- A vehicle that keeps its consumption is never asked about it, whatever the length of its intervals. -/
theorem a_steady_vehicle_raises_nothing (threshold : Int) (spans : List Span) (least : 0 ≤ threshold)
    (steady : ∀ a ∈ spans, ∀ b ∈ spans, alike a b = true → a.usage * b.quantity = b.usage * a.quantity) :
    outliers threshold [] spans = [] := by
  have sums : ∀ (s : Span) (l : List Span), (∀ b ∈ l, s.usage * b.quantity = b.usage * s.quantity) →
      s.usage * quantities l = s.quantity * usages l := by
    intro s l
    induction l with
    | nil => intro _; simp [quantities, usages]
    | cons b rest ih =>
      intro h
      have one := h b (by simp)
      have others := ih fun x m => h x (by simp [m])
      simp only [quantities, usages, List.map_cons, List.sum_cons] at others ⊢
      rw [Int.mul_add, Int.mul_add, others, one, Int.mul_comm b.usage]
  have all : ∀ (rest seen : List Span), (∀ x ∈ seen ++ rest, x ∈ spans) → outliers threshold seen rest = [] := by
    intro rest
    induction rest with
    | nil => intro _ _; rfl
    | cons s rest ih =>
      intro seen inside
      have quiet : judge threshold seen s = none := by
        unfold judge
        simp only
        split
        · rfl
        · have same := sums s (baseline seen s) fun b m => by
            have ⟨m, like⟩ := List.mem_filter.mp ((List.drop_sublist _ _).subset m)
            exact steady s (inside s (by simp)) b (inside b (by simp [m])) like
          simp only [Option.map_eq_none_iff, detect]
          split
          · rfl
          · rename_i some_
            have : 0 ≤ s.quantity * usages (baseline seen s) * threshold :=
              Int.mul_nonneg (Int.mul_nonneg (by omega) (by omega)) least
            simp only [Emp5Insight.apart, same, Int.sub_self, Int.natAbs_zero, Int.natCast_zero, Int.zero_mul, this,
              ite_true]
      simp only [outliers, quiet, Option.toList_none, List.nil_append]
      exact ih _ fun x m => inside x (by simpa using m)
  exact all spans [] (by simp)

/-! ### Cases for the code -/

def wordCases : Array Json :=
  let facts : List Facts :=
    [.duplicate 0 30 false, .duplicate 31 30 false, .duplicate 31 30 true, .meter true 0 0 150 false,
      .meter false 0 0 150 true, .meter false 151000 3600 150 false, .meter false 150000 3600 150 false,
      .tank 53 50 5 false, .tank 61 50 5 false, .tank 52 50 5 false, .tank 1 50 5 true,
      .consumption 100 10 121 10 20, .consumption 100 10 59 10 20, .consumption 100 10 120 10 20,
      .document 1000 998 false, .document 1000 1000 true, .document 1000 999 false,
      .price 5251 5000 1000 5 1000, .price 5500 5000 1000 5 1000, .price 6000 5000 1000 5 1000,
      .price 5250 5000 1000 5 1000]
  (facts.map fun f => vector f.json
    (match told f with
      | none => Json.mkObj []
      | some w => Json.mkObj [("title", w.title), ("note", w.note)])).toArray

def spanJson (s : Span) : Json :=
  Json.mkObj [("id", s.id), ("asset", s.asset), ("product", s.product), ("metres", toJson s.metres),
    ("seconds", toJson s.seconds), ("quantity", toJson s.quantity)]

/-- Intervals named by their place, of a hundred units of fuel each. -/
def row (usages : List Int) : List Span :=
  (usages.zip (List.range usages.length)).map fun (u, i) => { id := s!"s{i}", metres := u, quantity := 100 }

def spanCases : Array Json :=
  let steady (n : Nat) (last : Int) : List Span := row (List.replicate n 1000 ++ [last])
  let change (l : List Span) (i : Nat) (f : Span → Span) : List Span := l.modify i f
  let hours (s : Span) : Span := { s with seconds := s.metres, metres := 0 }
  let base := steady 3 500
  let lists : List (List Span) :=
    [[], steady 0 500] ++ ([1, 2, 3, 4, 5, 6, 7, 8].map fun n => steady n 500) ++
    -- The limit of twenty and of forty percent, on both sides.
    ([800, 799, 1200, 1201, 600, 599, 1400, 1401, 1000].map fun u => steady 3 u) ++
    -- Only the last six count: an old one leaves, a recent one stays.
    [row [9000, 1000, 1000, 1000, 1000, 1000, 1000, 700], row [1000, 9000, 1000, 1000, 1000, 1000, 1000, 700],
      row [1000, 1000, 1000, 500, 500, 500, 500, 500, 500, 500], row [1000, 2000, 3000, 2000, 2401, 1599]] ++
    -- Another vehicle, product or kind of meter is no baseline.
    ([fun s => { s with asset := "B" }, fun s => { s with product := "DIESEL_S500" }, hours].flatMap
      fun (f : Span → Span) => [change base 1 f, change base 3 f, change (steady 4 500) 1 f, base.map f]) ++
    -- A distance beside the hours is not read.
    [base.map fun s => { hours s with metres := 7 }] ++
    -- An interval without usage or fuel raises nothing and still takes its place.
    [change base 3 fun s => { s with quantity := 0 }, change base 3 fun s => { s with metres := 0 },
      change base 1 fun s => { s with quantity := 0 }, change base 1 fun s => { s with metres := -500 },
      steady 3 500 ++ [{ id := "z", metres := 875, quantity := 100 }]] ++
    [(row [1000, 1000, 1000, 500]).flatMap fun s => [s, { s with id := s.id ++ "b", asset := "B" }]]
  ([10, 20, 50].flatMap fun (t : Int) => lists.map fun l =>
    vector (Json.mkObj [("threshold", toJson t), ("spans", Json.arr (l.map spanJson).toArray)])
      (Json.arr ((outliers t [] l).map fun o => Json.mkObj [("closedBy", o.closedBy),
        ("severity", o.severity.code), ("usage", toJson o.usage), ("quantity", toJson o.quantity),
        ("spans", o.spans)]).toArray)).toArray

def vectors : List Vectors :=
  [⟨"claims/finding-words", ["BR-FIND-001"], wordCases⟩, ⟨"claims/consumption-outliers", [], spanCases⟩]

end Abastevo.ClaimsFinding
