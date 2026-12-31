import Abastevo.Kernel.Contract

/-! The preview of an imported sheet: which rows would be recorded and what the others need
(`docs/enterprise/contract.md`, B-BR-EMP-696). -/

namespace Abastevo.Emp6Sheet

open Lean

/-- What a row says about its unit: nothing, a unit of the company, or a name that nobody knows. -/
inductive Unit_ | none | known | unknown
  deriving DecidableEq, Repr

/-- What is wrong with a row. A repeated identifier names the first row that has it. -/
inductive Problem
  | name | category | unit | kind | basis | identifier | plate | product | pair | capacity | reading
  | nameLong | registrationLong | jobLong | email | again (what : String) (first : Nat)
  deriving DecidableEq, Repr

/-- `Map` of the first row of each identifier: the position of the first row before this one that has it too. -/
def earlier {α ι : Type} [DecidableEq ι] (what : String) (get : α → Option ι) (before : List α) (row : α) :
    List Problem :=
  match get row with
  | none => []
  | some value => ((before.findIdx? fun r => get r = some value).map (Problem.again what)).toList

theorem no_repeat {α ι : Type} [DecidableEq ι] {what : String} {get : α → Option ι} {before : List α} {row : α}
    (h : earlier what get before row = []) : ∀ r ∈ before, ∀ v, get r = some v → get row ≠ some v := by
  intro r m v hr hv
  simp only [earlier, hv, Option.toList_eq_nil_iff, Option.map_eq_none_iff, List.findIdx?_eq_none_iff,
    decide_eq_false_iff_not] at h
  exact h r m hr

/-- Every row is judged after the ones above it. -/
def judge {α : Type} (problems : List α → α → List Problem) (rows : List α) : List (List Problem) :=
  rows.mapIdx fun i row => problems (rows.take i) row

theorem judged {α : Type} {problems : List α → α → List Problem} {rows : List α} {j : Nat}
    (h : (judge problems rows)[j]? = some []) :
    ∃ row, rows[j]? = some row ∧ problems (rows.take j) row = [] := by
  simp only [judge, List.getElem?_mapIdx, Option.map_eq_some_iff] at h
  exact h

theorem above {α : Type} {rows : List α} {i j : Nat} {row : α} (lower : i < j) (h : rows[i]? = some row) :
    row ∈ rows.take j := by
  rw [List.mem_iff_getElem?]
  exact ⟨i, by rw [List.getElem?_take]; simp [lower, h]⟩

/-! ### Vehicles -/

inductive Kind | none | vehicle | machine | implement | unknown
  deriving DecidableEq, Repr

inductive Basis | none | distance | hours | unknown
  deriving DecidableEq, Repr

inductive Product | none | known | unknown
  deriving DecidableEq, Repr

inductive Capacity | none | litres | zero | words
  deriving DecidableEq, Repr

inductive Reading | none | number | words
  deriving DecidableEq, Repr

structure Vehicle where
  name : Bool := true
  category : Bool := true
  number : Option Nat := some 1
  /-- A plate and whether it has seven letters or digits. -/
  plate : Option (Nat × Bool) := none
  serial : Option Nat := none
  kind : Kind := .none
  basis : Basis := .none
  unit : Unit_ := .none
  product : Product := .none
  capacity : Capacity := .none
  reading : Reading := .none

/-- A pilot company is not offered the plate and the serial number, so they are not read. -/
def Vehicle.shown (pilot : Bool) (v : Vehicle) : Vehicle :=
  if pilot then { v with plate := none, serial := none } else v

def says (p : Prop) [Decidable p] (problem : Problem) : List Problem := if p then [problem] else []

theorem silent {p : Prop} [Decidable p] {problem : Problem} (h : says p problem = []) : ¬p := by
  simp only [says] at h; split at h <;> simp_all

def Vehicle.powered (v : Vehicle) : Bool := v.kind != .implement

def vehicleProblems (before : List Vehicle) (v : Vehicle) : List Problem :=
  says (v.name = false) .name ++ says (v.category = false) .category ++ says (v.unit = .unknown) .unit
    ++ says (v.kind = .unknown) .kind ++ says (v.basis = .unknown) .basis
    ++ says (v.number = none ∧ v.plate = none ∧ v.serial = none) .identifier
    ++ says ((v.plate.map (·.2)) = some false) .plate
    ++ earlier "NUMBER" (·.number) before v ++ earlier "PLATE" (·.plate) before v
    ++ earlier "SERIAL" (·.serial) before v
    ++ says (v.powered ∧ v.product = .unknown) .product
    ++ says (v.powered ∧ (v.product = .none ↔ v.capacity ≠ .none)) .pair
    ++ says (v.powered ∧ (v.capacity = .zero ∨ v.capacity = .words)) .capacity
    ++ says (v.powered ∧ v.reading = .words) .reading

/-- `interpret('VEHICLES', …)`: one list of problems for each row; the row is applied when the list is empty. -/
def vehicles (pilot : Bool) (rows : List Vehicle) : List (List Problem) :=
  judge vehicleProblems (rows.map (·.shown pilot))

/-- No two rows that would be recorded carry the same fleet number, plate or serial number. -/
@[rule "B-BR-EMP-696"]
theorem no_identifier_is_recorded_twice (pilot : Bool) (rows : List Vehicle) (i j : Nat) (a b : Vehicle) (order : i < j)
    (ha : rows[i]? = some a) (hb : rows[j]? = some b) (applied : (vehicles pilot rows)[j]? = some []) :
    (∀ n, a.number = some n → b.number ≠ some n) ∧
      (pilot = false → (∀ p, a.plate = some p → b.plate ≠ some p) ∧ ∀ s, a.serial = some s → b.serial ≠ some s) := by
  obtain ⟨row, at_, clean⟩ := judged applied
  simp only [List.getElem?_map, hb, Option.map_some, Option.some.injEq] at at_
  subst at_
  have high : a.shown pilot ∈ (rows.map (·.shown pilot)).take j := above order (by simp [ha])
  simp only [vehicleProblems, List.append_eq_nil_iff] at clean
  obtain ⟨⟨⟨⟨⟨⟨_, number⟩, plate⟩, serial⟩, _⟩, _⟩, _⟩ := clean.1
  have n := no_repeat number _ high
  have p := no_repeat plate _ high
  have s := no_repeat serial _ high
  cases pilot with
  | true => exact ⟨by simpa [Vehicle.shown] using n, by simp⟩
  | false =>
    simp only [Vehicle.shown, Bool.false_eq_true, ite_false] at n p s
    exact ⟨n, fun _ => ⟨p, s⟩⟩

/-- A row that would be recorded has a name, a category and an identifier that the company may use, and nothing in it
was guessed: every unit, type, measure, fuel, tank and reading that it names was understood. -/
@[rule "B-BR-EMP-696"]
theorem an_applied_vehicle_needs_no_correction (pilot : Bool) (rows : List Vehicle) (j : Nat) (v : Vehicle)
    (at_ : rows[j]? = some v) (applied : (vehicles pilot rows)[j]? = some []) :
    v.name = true ∧ v.category = true ∧ v.unit ≠ .unknown ∧ v.kind ≠ .unknown ∧ v.basis ≠ .unknown
      ∧ (v.number ≠ none ∨ pilot = false ∧ (v.plate ≠ none ∨ v.serial ≠ none))
      ∧ (v.kind ≠ .implement → v.reading ≠ .words ∧ (v.product = .none ∧ v.capacity = .none
          ∨ v.product = .known ∧ v.capacity = .litres)) := by
  obtain ⟨row, found, clean⟩ := judged applied
  simp only [List.getElem?_map, at_, Option.map_some, Option.some.injEq] at found
  subst found
  simp only [vehicleProblems, List.append_eq_nil_iff] at clean
  obtain ⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨name, category⟩, unit⟩, kind⟩, basis⟩, identifier⟩, _⟩, _⟩, _⟩, _⟩, product⟩, pair⟩, capacity⟩,
    reading⟩ := clean
  have name := silent name
  have category := silent category
  have unit := silent unit
  have kind := silent kind
  have basis := silent basis
  have identifier := silent identifier
  have product := silent product
  have pair := silent pair
  have capacity := silent capacity
  have reading := silent reading
  have same : (v.shown pilot).name = v.name ∧ (v.shown pilot).category = v.category ∧ (v.shown pilot).unit = v.unit
      ∧ (v.shown pilot).kind = v.kind ∧ (v.shown pilot).basis = v.basis ∧ (v.shown pilot).number = v.number
      ∧ (v.shown pilot).product = v.product ∧ (v.shown pilot).capacity = v.capacity
      ∧ (v.shown pilot).reading = v.reading := by
    cases pilot <;> simp [Vehicle.shown]
  obtain ⟨e1, e2, e3, e4, e5, e6, e7, e8, e9⟩ := same
  rw [e1] at name; rw [e2] at category; rw [e3] at unit; rw [e4] at kind; rw [e5] at basis; rw [e6] at identifier
  simp only [Vehicle.powered, e4, e7, e8, e9] at product pair capacity reading
  refine ⟨by simpa using name, by simpa using category, unit, kind, basis, ?_, ?_⟩
  · cases pilot with
    | true => left; intro n; exact identifier ⟨n, by simp [Vehicle.shown], by simp [Vehicle.shown]⟩
    | false =>
      simp only [Vehicle.shown, Bool.false_eq_true, ite_false] at identifier
      by_cases n : v.number = none
      · right
        refine ⟨rfl, ?_⟩
        by_cases p : v.plate = none
        · exact .inr fun s => identifier ⟨n, p, s⟩
        · exact .inl p
      · exact .inl n
  · intro powered
    have on : (v.kind != Kind.implement) = true := by simp [powered]
    simp only [on, true_and] at product pair capacity reading
    refine ⟨reading, ?_⟩
    cases hp : v.product <;> cases hc : v.capacity <;> simp_all

/-- What a pilot company's sheet says in the plate and serial number columns changes nothing. -/
@[rule "B-BR-EMP-696"]
theorem a_pilot_reads_no_private_column_of_a_vehicle (rows : List Vehicle)
    (plate : Option (Nat × Bool)) (serial : Option Nat) :
    vehicles true (rows.map fun v => { v with plate := plate, serial := serial }) = vehicles true rows := by
  simp only [vehicles, List.map_map]
  congr 1

/-! ### Employees -/

inductive Email | none | complete | incomplete
  deriving DecidableEq, Repr

structure Employee where
  /-- Bytes of the name; zero is a missing name. -/
  name : Nat := 3
  /-- A registration number and its bytes. -/
  registration : Option (Nat × Nat) := none
  job : Nat := 0
  unit : Unit_ := .none
  email : Email := .none

def Employee.shown (pilot : Bool) (e : Employee) : Employee := if pilot then { e with email := .none } else e

def employeeProblems (before : List Employee) (e : Employee) : List Problem :=
  says (e.name = 0) .name ++ says (e.unit = .unknown) .unit ++ says (200 < e.name) .nameLong
    ++ says (∃ r ∈ e.registration, 64 < r.2) .registrationLong ++ says (120 < e.job) .jobLong
    ++ says (e.email = .incomplete) .email ++ earlier "REGISTRATION" (·.registration) before e

/-- `interpret('EMPLOYEES', …)`. -/
def employees (pilot : Bool) (rows : List Employee) : List (List Problem) :=
  judge employeeProblems (rows.map (·.shown pilot))

/-- No two rows that would be recorded carry the same registration number. -/
@[rule "B-BR-EMP-696"]
theorem no_registration_is_recorded_twice (pilot : Bool) (rows : List Employee) (i j : Nat) (a b : Employee)
    (order : i < j) (ha : rows[i]? = some a) (hb : rows[j]? = some b)
    (applied : (employees pilot rows)[j]? = some []) :
    ∀ r, a.registration = some r → b.registration ≠ some r := by
  obtain ⟨row, at_, clean⟩ := judged applied
  simp only [List.getElem?_map, hb, Option.map_some, Option.some.injEq] at at_
  subst at_
  have high : a.shown pilot ∈ (rows.map (·.shown pilot)).take j := above order (by simp [ha])
  simp only [employeeProblems, List.append_eq_nil_iff] at clean
  have r := no_repeat clean.2 _ high
  cases pilot <;> simpa [Employee.shown] using r

/-- An employee that would be recorded has a name, a known unit or none, and only values that the record can hold. -/
@[rule "B-BR-EMP-696"]
theorem an_applied_employee_needs_no_correction (rows : List Employee) (pilot : Bool) (j : Nat) (e : Employee)
    (at_ : rows[j]? = some e) (applied : (employees pilot rows)[j]? = some []) :
    0 < e.name ∧ e.name ≤ 200 ∧ e.job ≤ 120 ∧ (∀ r ∈ e.registration, r.2 ≤ 64) ∧ e.unit ≠ .unknown
      ∧ (pilot = false → e.email ≠ .incomplete) := by
  obtain ⟨row, found, clean⟩ := judged applied
  simp only [List.getElem?_map, at_, Option.map_some, Option.some.injEq] at found
  subst found
  simp only [employeeProblems, List.append_eq_nil_iff] at clean
  obtain ⟨⟨⟨⟨⟨⟨name, unit⟩, long⟩, registration⟩, job⟩, email⟩, _⟩ := clean
  have name := silent name
  have unit := silent unit
  have long := silent long
  have registration := silent registration
  have job := silent job
  have email := silent email
  have fits : ∀ r ∈ e.registration, r.2 ≤ 64 := by
    intro r m
    apply Nat.le_of_not_lt
    intro over
    apply registration
    cases pilot <;> exact ⟨r, m, over⟩
  cases pilot <;> simp only [Employee.shown, ite_true, Bool.false_eq_true, ite_false] at name unit long job email <;>
    exact ⟨by omega, by omega, by omega, fits, unit, by simp [email]⟩

/-- What a pilot company's sheet says in the contact columns changes nothing. -/
@[rule "B-BR-EMP-696"]
theorem a_pilot_reads_no_contact_of_an_employee (rows : List Employee) (email : Email) :
    employees true (rows.map fun e => { e with email := email }) = employees true rows := by
  simp only [employees, List.map_map]
  congr 1

/-! ### Cases for the code -/

def Problem.code : Problem → String
  | name => "NAME" | category => "CATEGORY" | unit => "UNIT" | kind => "KIND" | basis => "BASIS"
  | identifier => "IDENTIFIER" | plate => "PLATE" | product => "PRODUCT" | pair => "PAIR" | capacity => "CAPACITY"
  | reading => "READING" | nameLong => "NAME_LONG" | registrationLong => "REGISTRATION_LONG"
  | jobLong => "JOB_LONG" | email => "EMAIL" | again what first => what ++ " AGAIN " ++ toString first

def Unit_.code : Unit_ → String | none => "" | known => "KNOWN" | unknown => "UNKNOWN"
def Kind.code : Kind → String
  | none => "" | vehicle => "VEHICLE" | machine => "MACHINE" | implement => "IMPLEMENT" | unknown => "UNKNOWN"
def Basis.code : Basis → String | none => "" | distance => "DISTANCE" | hours => "HOURS" | unknown => "UNKNOWN"
def Product.code : Product → String | none => "" | known => "KNOWN" | unknown => "UNKNOWN"
def Capacity.code : Capacity → String | none => "" | litres => "LITRES" | zero => "ZERO" | words => "WORDS"
def Reading.code : Reading → String | none => "" | number => "NUMBER" | words => "WORDS"
def Email.code : Email → String | none => "" | complete => "COMPLETE" | incomplete => "INCOMPLETE"

def answers (l : List (List Problem)) : Json :=
  Json.arr (l.map fun p => Json.arr (p.map fun x => Json.str x.code).toArray).toArray

def Vehicle.json (v : Vehicle) : Json :=
  Json.mkObj [("name", v.name), ("category", v.category), ("number", toJson v.number),
    ("plate", match v.plate with
      | some (n, good) => Json.mkObj [("number", n), ("good", good)] | .none => Json.null),
    ("serial", toJson v.serial), ("kind", v.kind.code), ("basis", v.basis.code), ("unit", v.unit.code),
    ("product", v.product.code), ("capacity", v.capacity.code), ("reading", v.reading.code)]

def vehicleCase (pilot : Bool) (rows : List Vehicle) : Json :=
  vector (Json.mkObj [("pilot", pilot), ("rows", Json.arr (rows.map Vehicle.json).toArray)])
    (answers (vehicles pilot rows))

def usual : Vehicle := { number := some 1 }

def vehicleCases : Array Json :=
  let kinds : List Kind := [.none, .vehicle, .machine, .implement, .unknown]
  let bases : List Basis := [.none, .distance, .hours, .unknown]
  let products : List Product := [.none, .known, .unknown]
  let tanks : List Capacity := [.none, .litres, .zero, .words]
  let readings : List Reading := [.none, .number, .words]
  let sheets : List (List Vehicle) :=
    (kinds.flatMap fun k => bases.map fun b => [{ kind := k, basis := b }])
    ++ (([.vehicle, .implement] : List Kind).flatMap fun k => products.flatMap fun p => tanks.map fun t =>
        [{ kind := k, product := p, capacity := t }])
    ++ (kinds.flatMap fun k => readings.map fun r => [{ kind := k, reading := r }])
    ++ [[{ name := false }], [{ category := false }], [{ unit := .known }], [{ unit := .unknown }],
      [{ number := none }], [{ number := none, plate := some (1, true) }],
      [{ number := none, plate := some (1, false) }],
      [{ number := none, serial := some 1 }], [{ plate := some (1, false), serial := some 1 }],
      [{ name := false, category := false, number := none, unit := .unknown, kind := .unknown, basis := .unknown,
         product := .unknown, capacity := .words, reading := .words }],
      [usual, usual], [usual, { number := some 2 }], [usual, usual, usual], [{ number := some 2 }, usual, usual],
      [{ name := false }, usual],
      [{ plate := some (7, true) }, { number := some 2, plate := some (7, true) }],
      [{ plate := some (7, true) }, { number := some 2, plate := some (8, true) }],
      [{ serial := some 5 }, { number := some 2, serial := some 5 }],
      [{ serial := some 5 }, { number := some 2, serial := some 6 }],
      [{ number := none, serial := some 1 }, { number := none, plate := some (1, true) }, usual],
      [{ plate := some (7, true), serial := some 5 }, { plate := some (7, true), serial := some 5 }],
      [{ kind := .implement }, { kind := .vehicle }]]
  (([false, true] : List Bool).flatMap fun pilot => sheets.map (vehicleCase pilot)).toArray

def Employee.json (e : Employee) : Json :=
  Json.mkObj [("name", e.name), ("registration", match e.registration with
      | some (n, size) => Json.mkObj [("number", n), ("bytes", size)] | .none => Json.null),
    ("job", e.job), ("unit", e.unit.code), ("email", e.email.code)]

def employeeCase (pilot : Bool) (rows : List Employee) : Json :=
  vector (Json.mkObj [("pilot", pilot), ("rows", Json.arr (rows.map Employee.json).toArray)])
    (answers (employees pilot rows))

def person : Employee := { name := 3 }

def employeeCases : Array Json :=
  let sheets : List (List Employee) :=
    [0, 1, 199, 200, 201].map (fun n => [{ name := n }])
    ++ [1, 63, 64, 65].map (fun n => [{ registration := some (1, n) }])
    ++ [0, 1, 119, 120, 121].map (fun n => [{ job := n }])
    ++ [[{ unit := .known }], [{ unit := .unknown }], [{ email := .complete }], [{ email := .incomplete }],
      [{ name := 0, unit := .unknown, registration := some (1, 65), job := 121, email := .incomplete }],
      [person, person], [{ registration := some (1, 4) }, { registration := some (1, 4) }],
      [{ registration := some (1, 4) }, { registration := some (2, 4) }],
      [{ registration := some (1, 4) }, { registration := some (1, 5) }],
      [{ registration := some (1, 4) }, person, { registration := some (1, 4) }, { registration := some (1, 4) }],
      [{ name := 0, registration := some (1, 4) }, { registration := some (1, 4) }]]
  (([false, true] : List Bool).flatMap fun pilot => sheets.map (employeeCase pilot)).toArray

def vectors : List Vectors :=
  [ ⟨"emp6/sheet-vehicles", ["B-BR-EMP-696"], vehicleCases⟩, ⟨"emp6/sheet-employees", ["B-BR-EMP-696"], employeeCases⟩ ]

end Abastevo.Emp6Sheet
