import Abastevo.Kernel.Contract

/-! Where the driver is (`docs/product/device-location.md`, B-BR-LOC-01 and -02) and the only web addresses that the
app gives away (`docs/product/share-links.md`, B-BR-SHARE-01 and -07). Distances are metres. -/

namespace Abastevo.VehiclesPlaces

open Lean

/-! ### The station of a photo (B-BR-LOC-01) -/

structure Station where
  id : Nat
  distance : Nat
  /-- The station has a real point on the map. -/
  pin : Bool := true
  /-- Its municipality and state are the ones of the chosen city. -/
  inCity : Bool := true
  deriving DecidableEq, Repr

def nearer (a b : Station) : Bool := decide (a.distance < b.distance ∨ a.distance = b.distance ∧ a.id ≤ b.id)

/-- The stations that the driver can compare by hand. -/
def plausible (stations : List Station) (accuracy : Nat) : List Station :=
  (stations.filter fun s => s.pin && decide (s.distance ≤ 250 + accuracy)).mergeSort nearer

/-- `DeviceProximityRule.photoChoices` for stations that differ; an accuracy of zero is one that is not known. -/
def suggestion (stations : List Station) (accuracy : Nat) (cityKnown : Bool) : Option Station :=
  if accuracy = 0 ∨ 50 < accuracy then none
  else match (plausible stations accuracy).filter fun s => decide (s.distance ≤ 100 + accuracy) with
    | [s] => if cityKnown && s.inCity && decide (s.distance + accuracy ≤ 100) then some s else none
    | _ => none

theorem plausible_iff (stations : List Station) (accuracy : Nat) (s : Station) :
    s ∈ plausible stations accuracy ↔ s ∈ stations ∧ s.pin = true ∧ s.distance ≤ 250 + accuracy := by
  unfold plausible; rw [(List.mergeSort_perm _ _).mem_iff]; simp

/-- A suggested station has a real pin, is in the chosen city and is within 100 m even with the whole error of the
position, which is at most 50 m. -/
@[rule "B-BR-LOC-01"]
theorem a_suggested_station_is_certainly_close (stations : List Station) (accuracy : Nat) (cityKnown : Bool)
    (s : Station) (h : suggestion stations accuracy cityKnown = some s) :
    s ∈ stations ∧ s.pin = true ∧ cityKnown = true ∧ s.inCity = true ∧ 0 < accuracy ∧ accuracy ≤ 50 ∧
      s.distance + accuracy ≤ 100 := by
  unfold suggestion at h; split at h; · contradiction
  rename_i known
  split at h
  · rename_i one alone
    split at h
    · rename_i ok
      simp only [Option.some.injEq] at h; subst h
      have m : one ∈ (plausible stations accuracy).filter fun s => decide (s.distance ≤ 100 + accuracy) := by
        rw [alone]; exact List.mem_singleton_self _
      have := (plausible_iff _ _ _).1 (List.mem_filter.1 m).1
      simp only [Bool.and_eq_true, decide_eq_true_eq] at ok
      exact ⟨this.1, this.2.1, ok.1.1, ok.1.2, by omega, by omega, ok.2⟩
    · contradiction
  · contradiction

/-- With a second station that the same error could reach there is no suggestion: the driver chooses. -/
@[rule "B-BR-LOC-01"]
theorem two_possible_stations_give_no_suggestion (stations : List Station) (accuracy : Nat) (cityKnown : Bool)
    (s other : Station) (h : suggestion stations accuracy cityKnown = some s) (m : other ∈ stations)
    (pin : other.pin = true) (near : other.distance ≤ 100 + accuracy) : other = s := by
  unfold suggestion at h; split at h; · contradiction
  split at h
  · rename_i one alone
    split at h
    · simp only [Option.some.injEq] at h; subst h
      have : other ∈ (plausible stations accuracy).filter fun s => decide (s.distance ≤ 100 + accuracy) := by
        rw [List.mem_filter]
        exact ⟨(plausible_iff _ _ _).2 ⟨m, pin, by omega⟩, decide_eq_true near⟩
      rw [alone] at this; exact List.mem_singleton.1 this
    · contradiction
  · contradiction

/-! ### The city of the device (B-BR-LOC-02) -/

/-- A station of the page: its distance, the municipality that it names, if any, and its point on the map. -/
structure Named where
  distance : Nat
  city : Option Nat
  point : Nat
  deriving DecidableEq, Repr

def positions (stations : List Named) (city : Nat) : Nat :=
  ((stations.filter (·.city == some city)).map (·.point)).eraseDups.length

def inReach (stations : List Named) : List Named :=
  (stations.filter fun s => s.city.isSome && decide (s.distance ≤ 15000)).mergeSort fun a b =>
    decide (a.distance ≤ b.distance)

/-- The station is alone in its municipality and others beside the driver name another one three times. -/
def stray (stations : List Named) (s : Named) : Bool :=
  let named := inReach stations
  decide (positions named (s.city.getD 0) ≤ 1) &&
    named.any fun o => o.city != s.city && decide (o.distance ≤ 3000) &&
      decide (3 ≤ positions (named.filter fun p => decide (p.distance ≤ 3000)) (o.city.getD 0))

/-- `DeviceProximityRule.municipalityOf`. -/
def cityOf (stations : List Named) : Option Nat :=
  ((inReach stations).find? fun s => !stray stations s).bind (·.city)

/-- The city is one that a station within 15 km names. -/
@[rule "B-BR-LOC-02"]
theorem the_city_is_named_by_a_station_in_reach (stations : List Named) (c : Nat) (h : cityOf stations = some c) :
    ∃ s ∈ stations, s.city = some c ∧ s.distance ≤ 15000 := by
  unfold cityOf at h
  simp only [Option.bind_eq_some_iff] at h
  obtain ⟨s, found, name⟩ := h
  have := (List.mergeSort_perm _ _).mem_iff.1 (List.mem_of_find?_eq_some found)
  simp only [List.mem_filter, Bool.and_eq_true, decide_eq_true_eq] at this
  exact ⟨s, this.1, name, this.2.2⟩

/-- The nearest station names the city. It is passed over only when it is alone in its municipality and stations at
three other places within 3 km name another one. -/
@[rule "B-BR-LOC-02"]
theorem the_nearest_station_names_the_city_unless_it_is_a_stray (stations : List Named) (s : Named)
    (rest : List Named) (h : inReach stations = s :: rest) :
    (stray stations s = false → cityOf stations = s.city) ∧
    (stray stations s = true → positions (s :: rest) (s.city.getD 0) ≤ 1 ∧
      ∃ o ∈ s :: rest, o.city ≠ s.city ∧ o.distance ≤ 3000 ∧
        3 ≤ positions ((s :: rest).filter fun p => decide (p.distance ≤ 3000)) (o.city.getD 0)) := by
  constructor
  · intro ok; simp [cityOf, h, ok]
  · intro bad
    unfold stray at bad; rw [h] at bad
    simp only [Bool.and_eq_true, decide_eq_true_eq, List.any_eq_true, bne_iff_ne] at bad
    obtain ⟨one, o, m, ⟨other, close⟩, many⟩ := bad
    exact ⟨one, o, m, other, close, many⟩

/-! ### Addresses that the app gives away (B-BR-SHARE-01 and -07) -/

def hex (c : Char) : Bool := c.isDigit || ('a' ≤ c && c ≤ 'f') || ('A' ≤ c && c ≤ 'F')

/-- 8-4-4-4-12 hexadecimal digits. -/
def isUuid (id : String) : Bool :=
  let groups := id.splitOn "-"
  groups.map String.length == [8, 4, 4, 4, 12] && groups.all fun g => g.toList.all hex

def origin : String := "https://abastevo.com.br"

/-- `PublicWebLinks.station`. -/
def stationLink (id : String) : Option String :=
  if isUuid id then some (origin ++ "/postos/" ++ id.toLower ++ "/") else none

/-- `PublicWebLinks.stationHistory`: English and Spanish have their own pages, any other language the Brazilian one. -/
def historyLink (id language : String) : Option String :=
  let route := match language with
    | "en" => "en/stations"
    | "es" => "es/estaciones"
    | _ => "postos"
  if isUuid id then some (origin ++ "/" ++ route ++ "/" ++ id.toLower ++ "/#anp-history") else none

/-- Only a station with a canonical identity is shared; a station known by its CNPJ alone, or by anything that carries
more than the identity, has no link. -/
@[rule "B-BR-SHARE-01" "B-BR-SHARE-07"]
theorem only_a_canonical_identity_has_a_link (id language : String) :
    ((stationLink id).isSome = isUuid id) ∧ ((historyLink id language).isSome = isUuid id) := by
  unfold stationLink historyLink; constructor <;> cases isUuid id <;> rfl

/-- The history page is another address than the shared one, so opening it never changes what is shared. -/
@[rule "B-BR-SHARE-07"]
theorem the_history_is_the_public_page_of_the_same_station (id link : String) (h : stationLink id = some link) :
    historyLink id "pt" = some (link ++ "#anp-history") := by
  unfold stationLink at h; unfold historyLink
  split at h
  · rename_i ok; simp only [Option.some.injEq] at h; subst h
    have a : "/postos/" = "/" ++ ("postos" ++ "/") := by decide
    have b : "/#anp-history" = "/" ++ "#anp-history" := by decide
    simp only [ok, ite_true, a, b, String.append_assoc]
    rfl
  · contradiction

/-! The name of a city as a part of an address. The accents are separate characters here (NFD). -/

def word (c : Char) : Bool := ('a' ≤ c && c ≤ 'z') || c.isDigit
def dropped (c : Char) : Bool := (0x300 ≤ c.toNat && c.toNat ≤ 0x36f) || c == '\'' || c.toNat == 0x2019

/-- `PublicWebLinks.slug`, letter by letter: `gap` is a run of other characters and `started` says that something was
written before it. -/
def slugFrom (gap started : Bool) : List Char → List Char
  | [] => []
  | c :: cs =>
    if dropped c then slugFrom gap started cs
    else if word c.toLower then
      (if gap && started then ['-', c.toLower] else [c.toLower]) ++ slugFrom false true cs
    else slugFrom true started cs

def slug (name : String) : String := String.ofList (slugFrom false false name.toList)

mutual
/-- What may come after a letter or a digit. -/
def tidyTail : List Char → Bool
  | [] => true
  | c :: cs => if c = '-' then tidyWord cs else word c && tidyTail cs
/-- What must come after a hyphen, and at the start. -/
def tidyWord : List Char → Bool
  | [] => false
  | c :: cs => word c && tidyTail cs
end

theorem word_is_not_a_hyphen {c : Char} (h : word c = true) : c ≠ '-' := by
  intro e; subst e; exact absurd h (by decide)

/-- An address has only `a` to `z`, digits and single hyphens between them. So a name can never bring a question mark,
a slash, an account or a tracking parameter into a shared link. -/
@[rule "B-BR-SHARE-01"]
theorem a_city_address_has_only_letters_digits_and_single_hyphens (name : List Char) :
    slugFrom false false name = [] ∨ tidyWord (slugFrom false false name) = true := by
  have all (cs : List Char) : ∀ gap : Bool, tidyTail (slugFrom gap true cs) = true := by
    induction cs with
    | nil => intro; rfl
    | cons c cs ih =>
      intro gap; unfold slugFrom
      split; · exact ih gap
      split
      · rename_i w
        have n := word_is_not_a_hyphen w
        cases gap <;> simp [tidyTail, tidyWord, w, n, ih false]
      · exact ih true
  have start (cs : List Char) : ∀ gap : Bool, slugFrom gap false cs = [] ∨ tidyWord (slugFrom gap false cs) = true := by
    induction cs with
    | nil => intro; exact .inl rfl
    | cons c cs ih =>
      intro gap; unfold slugFrom
      split; · exact ih gap
      split
      · rename_i w; right; simp [tidyWord, w, all cs false]
      · exact ih true
  exact start name false

/-! ### Cases for the code -/

def optText : Option String → Json
  | none => Json.null
  | some s => s

def photoCases : Array Json :=
  let one (stations : List Station) (accuracy : Nat) (cityKnown : Bool) := vector
    (Json.mkObj [("stations", Json.arr (stations.map fun s => Json.mkObj
      [("id", s.id), ("distance", s.distance), ("pin", s.pin), ("in_city", s.inCity)]).toArray),
      ("accuracy", accuracy), ("city_known", cityKnown)])
    (Json.mkObj [("plausible", Json.arr ((plausible stations accuracy).map fun s => (s.id : Json)).toArray),
      ("suggestion", match suggestion stations accuracy cityKnown with | none => Json.null | some s => s.id)])
  let at_ (d : Nat) : Station := ⟨1, d, true, true⟩
  let other (d : Nat) : Station := ⟨2, d, true, true⟩
  (([0, 20, 49, 50, 51].flatMap fun a => [0, 49, 50, 51, 80, 81, 100, 101].map fun d => one [at_ d] a true) ++
   ([149, 150, 151, 200].map fun d => one [at_ 10, other d] 50 true) ++
   [ one [] 20 true, one [at_ 10] 20 false, one [{ at_ 10 with inCity := false }] 20 true,
     one [{ at_ 10 with pin := false }] 20 true, one [{ at_ 10 with pin := false }, other 30] 20 true,
     one [at_ 60, { other 20 with inCity := false }] 20 true, one [other 90, at_ 10] 10 true,
     one [other 111, at_ 10] 10 true, one [other 260, at_ 270] 10 true, one [other 261, at_ 260] 10 true,
     one [other 250, at_ 251] 0 true ]).toArray

def cityCases : Array Json :=
  let one (stations : List Named) := vector (Json.mkObj [("stations", Json.arr (stations.map fun s => Json.mkObj
      [("distance", s.distance), ("city", match s.city with | none => Json.null | some c => c),
       ("point", s.point)]).toArray)])
    (match cityOf stations with | none => Json.null | some c => c)
  let s (d : Nat) (c p : Nat) : Named := ⟨d, some c, p⟩
  ([ [], [s 100 1 1], [s 15000 1 1], [s 15001 1 1], [⟨10, none, 1⟩, s 500 2 2], [s 900 2 2, s 100 1 1],
     [s 100 1 1, s 200 2 2, s 300 2 3], [s 100 1 1, s 200 2 2, s 300 2 3, s 400 2 4],
     [s 100 1 1, s 200 2 2, s 300 2 2, s 400 2 4], [s 100 1 1, s 200 2 2, s 300 2 3, s 3000 2 4],
     [s 100 1 1, s 200 2 2, s 300 2 3, s 3001 2 4], [s 100 1 1, s 200 2 2, s 300 2 3, s 400 2 4, s 9000 1 5],
     [s 100 1 1, s 200 2 2, s 300 2 3, s 400 2 4, s 9000 1 1], [s 100 1 1, s 200 2 2, s 300 3 3, s 400 2 4],
     [s 100 1 1, s 150 3 9, s 200 2 2, s 300 2 3, s 400 2 4],
     [s 100 1 1, s 200 2 2, s 300 2 3, s 400 2 4, s 16000 1 5],
     [s 4000 1 1, s 5000 2 2, s 6000 2 3, s 7000 2 4] ].map one).toArray

def linkCases : Array Json :=
  let id := "0a1b2c3d-1111-4222-8333-444455556666"
  let one (id language : String) := vector (Json.mkObj [("id", id), ("language", language)])
    (Json.mkObj [("station", optText (stationLink id)), ("history", optText (historyLink id language))])
  (([id, "0A1B2C3D-1111-4222-8333-44445555ABCD", "", "12345678000190", "0a1b2c3d111142228333444455556666", id ++ "?a=1",
      " " ++ id, "ga1b2c3d-1111-4222-8333-444455556666", "0a1b2c3d-1111-4222-8333-44445555666",
      "0a1b2c3-d1111-4222-8333-444455556666", id ++ "/"].map fun i => one i "pt") ++
    ["en", "es", "fr", "", "EN", "pt-BR"].map fun l => one id l).toArray

def slugCases : Array Json :=
  let one (name : String) := vector (Json.mkObj [("name", name)]) (slug name)
  -- An accent written as its own character: acute, tilde, cedilla, circumflex.
  let acute := "\u0301"; let tilde := "\u0303"; let cedilla := "\u0327"
  (["", "Sorriso", "ALTA FLORESTA D'OESTE", "SA" ++ tilde ++ "O PAULO", "Cuiaba" ++ acute,
    "Pic" ++ cedilla ++ "arra", "Embu-Guac" ++ cedilla ++ "u", "  a  b  ", "--a--b--", "a/b?c=d&e#f", "'", "\u2019",
    "D\u2019Oeste", "2 Irmaos", "a'", "a' b", "a -' b", acute, "@", "a@b.c", "Z" ++ acute ++ "9", "a_b", "%20",
    "MiXeD 10"].map one).toArray

def vectors : List Vectors :=
  [ ⟨"vehicles/photo-station", ["B-BR-LOC-01"], photoCases⟩,
    ⟨"vehicles/device-city", ["B-BR-LOC-02"], cityCases⟩,
    ⟨"vehicles/station-link", ["B-BR-SHARE-01", "B-BR-SHARE-07"], linkCases⟩,
    ⟨"vehicles/city-slug", ["B-BR-SHARE-01"], slugCases⟩ ]

end Abastevo.VehiclesPlaces
