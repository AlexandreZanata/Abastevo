import Abastevo.Kernel.Contract

/-! Revendas: the comparison, the paid period and the public proposal
(`docs/product/revendas-and-enterprise-pilot.md`). -/

namespace Abastevo.CommunityRevendas

open Lean

/-! ### What two vehicles cost (B-BR-REV-01, B-BR-REV-WEB-01)

Price in centavos per litre or kWh, consumption in hundredths of a km per litre or kWh. -/

structure Vehicle where
  price : Nat
  efficiency : Nat
  deriving DecidableEq, Repr

/-- `cost`: one division, after the whole period was multiplied. -/
def cost (v : Vehicle) (km months : Nat) : Nat :=
  (2 * (km * months * v.price * 100) + v.efficiency) / (2 * v.efficiency)

/-- `parseComparison`: the limits of the form. -/
def fits (v : Vehicle) (km months : Nat) : Prop :=
  1 ≤ v.price ∧ v.price ≤ 9999 ∧ 1 ≤ v.efficiency ∧ v.efficiency ≤ 30000 ∧ 1 ≤ km ∧ km ≤ 30000 ∧
    1 ≤ months ∧ months ≤ 120

/-- `report`: the vehicle that spends less, or none in a draw. -/
def lower (a b : Vehicle) (km months : Nat) : Option Bool :=
  if cost a km months = cost b km months then none else some (decide (cost a km months < cost b km months))

/-- The amount is the exact quotient, rounded once and never by more than half a centavo. -/
@[rule "B-BR-REV-01" "B-BR-REV-WEB-01"]
theorem a_cost_is_the_exact_amount_rounded_once (v : Vehicle) (km months : Nat) (some_ : 0 < v.efficiency) :
    2 * (km * months * v.price * 100) < (2 * cost v km months + 1) * v.efficiency ∧
      2 * cost v km months * v.efficiency ≤ 2 * (km * months * v.price * 100) + v.efficiency := by
  unfold cost
  generalize km * months * v.price * 100 = n
  have two : 0 < 2 * v.efficiency := by omega
  have low := Nat.div_mul_le_self (2 * n + v.efficiency) (2 * v.efficiency)
  have high := Nat.lt_div_mul_add (a := 2 * n + v.efficiency) two
  generalize (2 * n + v.efficiency) / (2 * v.efficiency) = q at low high ⊢
  have e : q * (2 * v.efficiency) = 2 * q * v.efficiency := by
    rw [Nat.mul_left_comm, Nat.mul_assoc]
  rw [e] at low high
  rw [Nat.add_mul, Nat.one_mul]
  omega

/-- Driving more, for longer or at a higher price never costs less, and a thriftier vehicle never costs more. -/
@[rule "B-BR-REV-01"]
theorem more_use_never_costs_less (v w : Vehicle) (km km' months months' : Nat) (positive : 0 < w.efficiency)
    (further : km ≤ km') (longer : months ≤ months') (dearer : v.price ≤ w.price)
    (thirstier : w.efficiency ≤ v.efficiency) : cost v km months ≤ cost w km' months' := by
  have amount : km * months * v.price * 100 ≤ km' * months' * w.price * 100 :=
    Nat.mul_le_mul_right _ (Nat.mul_le_mul (Nat.mul_le_mul further longer) dearer)
  have half (n e : Nat) (h : 0 < e) : (2 * n + e) / (2 * e) = (n + e / 2) / e := by
    rw [← Nat.div_div_eq_div_mul]
    congr 1
    omega
  unfold cost
  generalize km * months * v.price * 100 = n at amount ⊢
  generalize km' * months' * w.price * 100 = m at amount ⊢
  have ve : 0 < v.efficiency := Nat.lt_of_lt_of_le positive thirstier
  rw [Nat.le_div_iff_mul_le (by omega)]
  have low := Nat.div_mul_le_self (2 * n + v.efficiency) (2 * v.efficiency)
  generalize (2 * n + v.efficiency) / (2 * v.efficiency) = q at low ⊢
  have low' : q * (2 * v.efficiency) = 2 * q * v.efficiency := by rw [Nat.mul_left_comm, Nat.mul_assoc]
  rw [low'] at low
  have goal' : q * (2 * w.efficiency) = 2 * q * w.efficiency := by rw [Nat.mul_left_comm, Nat.mul_assoc]
  rw [goal']
  cases q with
  | zero => omega
  | succ q =>
    obtain ⟨d, gap⟩ := Nat.le.dest thirstier
    rw [← gap, Nat.mul_add] at low
    have : d ≤ 2 * (q + 1) * d := Nat.le_mul_of_pos_left _ (by omega)
    omega

/-- Within the limits of the form every number stays far below 2^53, so the browser counts without loss. -/
@[rule "B-BR-REV-01" "B-BR-REV-WEB-01"]
theorem the_browser_counts_exactly (v : Vehicle) (km months : Nat) (ok : fits v km months) :
    2 * (km * months * v.price * 100) + v.efficiency < 2 ^ 43 := by
  obtain ⟨_, price, _, efficiency, _, far, _, long⟩ := ok
  have := Nat.mul_le_mul (Nat.mul_le_mul (Nat.mul_le_mul far long) price) (Nat.le_refl 100)
  omega

/-- Nobody is told that a vehicle spends less when both spend the same. -/
@[rule "B-BR-REV-01" "B-BR-REV-WEB-01"]
theorem a_winner_really_spends_less (a b : Vehicle) (km months : Nat) (first : Bool)
    (h : lower a b km months = some first) :
    (first = true → cost a km months < cost b km months) ∧
      (first = false → cost b km months < cost a km months) := by
  unfold lower at h
  split at h
  · simp at h
  · cases h; constructor <;> intro d <;> simp at d <;> omega

/-! ### Who may publish (B-BR-REV-02) -/

def price : Int := 7990

/-- What the provider and our ledger say about one account; times are seconds. -/
structure Contract where
  state : String
  bound : Bool
  start : Option Int
  stop : Int
  refunded : Int
  deriving DecidableEq, Repr

def paidStates : List String := ["active", "past_due", "cancelled"]

/-- `domain.Access`: whether it may publish, and the state that the panel shows. -/
def access (c : Contract) (now : Int) : Bool × String :=
  if paidStates.contains c.state then
    match c.start with
    | some start =>
      if c.bound = true ∧ start ≤ now ∧ now < c.stop then
        if price ≤ c.refunded then (false, if c.state = "cancelled" then c.state else "reversed")
        else (decide (0 ≤ c.refunded), c.state)
      else (false, if c.state = "active" then "processing" else c.state)
    | none => (false, if c.state = "active" then "processing" else c.state)
  else (false, c.state)

/-- Only our own contract, inside a period that was paid and not refunded, opens the publication. -/
@[rule "B-BR-REV-02"]
theorem only_a_paid_current_period_opens_the_publication (c : Contract) (now : Int)
    (h : (access c now).1 = true) :
    c.bound = true ∧ c.refunded < price ∧ ∃ start, c.start = some start ∧ start ≤ now ∧ now < c.stop := by
  unfold access at h
  split at h
  · split at h
    · next start known =>
      split at h
      · next inside =>
        split at h
        · simp at h
        · next kept => exact ⟨inside.1, by omega, start, known, inside.2⟩
      · simp at h
    · simp at h
  · simp at h

/-- Cancelling, or a renewal that failed, changes nothing until the paid period ends. -/
@[rule "B-BR-REV-02"]
theorem a_cancellation_keeps_the_paid_time (c : Contract) (now : Int) (s : String) (hs : s ∈ paidStates) :
    (access { c with state := s } now).1 = (access { c with state := "active" } now).1 := by
  unfold access
  have : paidStates.contains s = true := by simpa using hs
  have active : paidStates.contains "active" = true := by decide
  simp only [this, active, ite_true]
  cases c.start with
  | none => rfl
  | some start => simp only; (repeat' split) <;> simp_all

/-- A checkout, a pending contract or any state that we do not know gives nothing. -/
@[rule "B-BR-REV-02"]
theorem another_state_gives_nothing (c : Contract) (now : Int) (other : c.state ∉ paidStates) :
    access c now = (false, c.state) := by
  have : ¬ paidStates.contains c.state = true := by simpa using other
  rw [access, ite_eq_right this]

/-! ### What a proposal may hold (B-BR-REV-03)

The model knows the letters of ASCII and the few others that the cases use. -/

def letter (c : Char) : Bool := c.isAlpha || "áéãçüÁÇд車".toList.contains c

def allowed (brand : Bool) (c : Char) : Bool :=
  letter c || c.isDigit || " &.,'()-".toList.contains c || (!brand && "+/:".toList.contains c)

def doubled : List Char → Bool
  | ' ' :: ' ' :: _ => true
  | _ :: rest => doubled rest
  | [] => false

/-- `validName`, on both sides: a brand or the name of a vehicle. -/
def validName (brand : Bool) (raw : List Char) : Bool :=
  decide ((if brand then 2 else 1) ≤ raw.length) && decide (raw.length ≤ if brand then 50 else 60) &&
    raw.head? != some ' ' && raw.getLast? != some ' ' && !doubled raw && raw.all (allowed brand) &&
    raw.any fun c => letter c || c.isDigit

structure Offered where
  name : List Char
  fuel : String
  price : Int
  efficiency : Int

structure Draft where
  brand : List Char
  km : Int
  years : Int
  a : Offered
  b : Offered
  consent : Bool

def validOffer (v : Offered) : Bool :=
  ["gasolina", "etanol", "diesel", "eletrico"].contains v.fuel && validName false v.name &&
    decide (1 ≤ v.price ∧ v.price ≤ 9999) && decide (1 ≤ v.efficiency ∧ v.efficiency ≤ 30000)

/-- `Draft.Valid`. -/
def valid (d : Draft) : Bool :=
  d.consent && validName true d.brand && decide (1 ≤ d.km ∧ d.km ≤ 30000) &&
    decide (1 ≤ d.years ∧ d.years ≤ 10) && validOffer d.a && validOffer d.b

/-- A public proposal had the consent of its owner, and no text in it can hold an e-mail address,
markup or a second line. -/
@[rule "B-BR-REV-03"]
theorem a_proposal_has_consent_and_no_address (d : Draft) (h : valid d = true) :
    d.consent = true ∧ ∀ text ∈ [d.brand, d.a.name, d.b.name], '@' ∉ text ∧ '<' ∉ text ∧ '\n' ∉ text := by
  simp only [valid, validOffer, validName, Bool.and_eq_true, List.all_eq_true] at h
  have refused : ∀ brand : Bool, allowed brand '@' = false ∧ allowed brand '<' = false ∧
      allowed brand '\n' = false := by decide
  have clean (brand : Bool) (text : List Char) (all : ∀ c ∈ text, allowed brand c = true) :
      '@' ∉ text ∧ '<' ∉ text ∧ '\n' ∉ text := by
    refine ⟨fun m => ?_, fun m => ?_, fun m => ?_⟩ <;> have := all _ m <;>
      simp [(refused brand).1, (refused brand).2.1, (refused brand).2.2] at this
  refine ⟨h.1.1.1.1.1, fun text member => ?_⟩
  simp only [List.mem_cons, List.not_mem_nil, or_false] at member
  rcases member with rfl | rfl | rfl
  · exact clean true _ h.1.1.1.1.2.1.2
  · exact clean false _ h.1.2.1.1.2.1.2
  · exact clean false _ h.2.1.1.2.1.2

/-- The name of a store cannot be a link: it holds no slash and no colon. -/
@[rule "B-BR-REV-03"]
theorem a_brand_is_never_a_link (raw : List Char) (h : validName true raw = true) : '/' ∉ raw ∧ ':' ∉ raw := by
  simp only [validName, Bool.and_eq_true, List.all_eq_true] at h
  exact ⟨fun m => absurd (h.1.2 _ m) (by decide), fun m => absurd (h.1.2 _ m) (by decide)⟩

/-! ### Cases -/

def vehicleJson (v : Vehicle) : Json := Json.mkObj [("price", v.price), ("efficiency", v.efficiency)]

def costCases : Array Json :=
  let vs : List Vehicle :=
    [⟨600, 1200⟩, ⟨430, 860⟩, ⟨95, 600⟩, ⟨1, 30000⟩, ⟨9999, 1⟩, ⟨599, 1333⟩, ⟨598, 1331⟩, ⟨3, 700⟩]
  let uses : List (Nat × Nat) := [(1, 1), (1000, 12), (30000, 120), (777, 60), (15, 1)]
  (vs.flatMap fun a => vs.flatMap fun b => uses.map
    fun use =>
      let x := cost a use.1 use.2
      let y := cost b use.1 use.2
      vector (Json.mkObj [("a", vehicleJson a), ("b", vehicleJson b), ("km", use.1), ("months", use.2)])
        (Json.mkObj [("a", x), ("b", y), ("lower", match lower a b use.1 use.2 with
          | none => Json.null | some true => "a" | some false => "b")])).toArray

def accessCases : Array Json :=
  let states := ["active", "past_due", "cancelled", "none", "pending", "processing", "reversed", "trialing", ""]
  (states.flatMap fun s => [true, false].flatMap fun bound =>
    ([(some 1000, 1000, 0), (some 1000, 999, 0), (some 1000, 1999, 7989), (some 1000, 2000, 0), (none, 1500, 0),
      (some 1000, 1500, 7990), (some 1000, 1500, 7991), (some 1000, 1500, -1)] : List (Option Int × Int × Int)).map
    fun c =>
      let r := access ⟨s, bound, c.1, 2000, c.2.2⟩ c.2.1
      vector (Json.mkObj [("state", s), ("bound", bound),
          ("start", match c.1 with | some x => toJson x | none => Json.null), ("stop", 2000),
          ("now", c.2.1), ("refunded", c.2.2)])
        (Json.mkObj [("active", r.1), ("state", r.2)])).toArray

def many (n : Nat) (c : Char) : List Char := List.replicate n c

def nameCases : Array Json :=
  let names : List (List Char) :=
    [[], ['a'], ['7'], ['-'], "--".toList, " a".toList, "a ".toList, "a b".toList, "a  b".toList,
      "Loja Um & Cia.".toList,
      "O'Dia (SP), 2-A".toList, "1.0/1.6 Flex: A+".toList, "a@b.co".toList, "a<b".toList, "a\nb".toList, "a\tb".toList,
      "São Carros".toList, "Çédã".toList, "車д".toList, "é".toList, "a_b".toList, "a\"b".toList, "a;b".toList,
      many 49 'x', many 50 'x', many 51 'x', many 60 'x', many 61 'x', many 50 'ç', many 51 'ç', many 60 '車',
      many 61 '車',
      many 58 'x' ++ " y".toList, many 48 'x' ++ " y".toList, "https://a.co".toList, "(.)".toList]
  (names.flatMap fun n => [true, false].map fun (brand : Bool) =>
    vector (Json.mkObj [("name", String.ofList n), ("brand", brand)]) (validName brand n)).toArray

def draftCases : Array Json :=
  let v : Offered := ⟨"A".toList, "etanol", 430, 800⟩
  let d : Draft := ⟨"Loja Um".toList, 1000, 3, v, { v with fuel := "eletrico" }, true⟩
  let limits (top : Int) : List Int := [-1, 0, 1, top, top + 1]
  let ds : List Draft :=
    [d, { d with brand := "L".toList }, { d with brand := " Loja".toList }] ++
    (limits 30000).map (fun n => { d with km := n }) ++ (limits 10).map (fun n => { d with years := n }) ++
    (limits 9999).flatMap (fun n => [{ d with a := { v with price := n } }, { d with b := { v with price := n } }]) ++
    (limits 30000).flatMap (fun n =>
      [{ d with a := { v with efficiency := n } }, { d with b := { v with efficiency := n } }]) ++
    ["gasolina", "etanol", "diesel", "eletrico", "Diesel", "gnv", ""].flatMap (fun f =>
      [{ d with a := { v with fuel := f } }, { d with b := { v with fuel := f } }]) ++
    [{ d with a := { v with name := [] } }, { d with b := { v with name := "a@b".toList } }]
  let offer (o : Offered) : Json := Json.mkObj [("name", String.ofList o.name), ("fuel", o.fuel), ("price", o.price),
    ("efficiency", o.efficiency)]
  let refused : List Draft := ds.map fun d => { d with consent := false }
  ((ds ++ refused).map fun d => vector (Json.mkObj [("brand", String.ofList d.brand), ("consent", d.consent),
      ("comparison", Json.mkObj [("km", d.km), ("years", d.years), ("a", offer d.a), ("b", offer d.b)])])
    (valid d)).toArray

def vectors : List Vectors :=
  [ ⟨"community/revendas-cost", ["B-BR-REV-01", "B-BR-REV-WEB-01"], costCases⟩,
    ⟨"community/revendas-access", ["B-BR-REV-02"], accessCases⟩,
    ⟨"community/revendas-name", ["B-BR-REV-03"], nameCases⟩,
    ⟨"community/revendas-draft", ["B-BR-REV-03"], draftCases⟩ ]

end Abastevo.CommunityRevendas
