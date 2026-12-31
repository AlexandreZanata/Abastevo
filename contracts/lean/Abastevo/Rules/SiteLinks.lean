import Abastevo.Kernel.Contract

/-! The links inside a page of the consultation site (`docs/enterprise/portal-routes.md`): the other stations of a
city, the cities nearby and the guides of the fuels on the page. -/

namespace Abastevo.SiteLinks

open Lean (Json toJson)

/-! ### A ring: each item links the next ones and the last links the first -/

/-- `ringAfter`: the places that follow `i` in a list of `len`. -/
def ring (len i n : Nat) : List Nat := (List.range (min n (len - 1))).map fun s => (i + s + 1) % len

theorem mem_ring {len i n j : Nat} : j ∈ ring len i n ↔ ∃ s < min n (len - 1), (i + s + 1) % len = j := by
  simp [ring]

theorem ring_after {len i s : Nat} (h : i < len) (l : s < len - 1) :
    (i + s + 1) % len = if i + s + 1 < len then i + s + 1 else i + s + 1 - len := by
  split
  · exact Nat.mod_eq_of_lt ‹_›
  · rw [Nat.mod_eq_sub_mod (by omega), Nat.mod_eq_of_lt (by omega)]

/-- Nobody links itself, and no link is there twice. -/
theorem ring_shape (len i n : Nat) (h : i < len) : i ∉ ring len i n ∧ (ring len i n).Nodup ∧
    (∀ j ∈ ring len i n, j < len) ∧ (ring len i n).length = min n (len - 1) := by
  refine ⟨fun m => ?_, ?_, fun j m => ?_, by simp [ring]⟩
  · obtain ⟨s, l, e⟩ := mem_ring.1 m
    rw [ring_after h (by omega)] at e; split at e <;> omega
  · refine List.pairwise_map.2 ((List.pairwise_lt_range).imp_of_mem fun {a b} ma mb ab e => ?_)
    have := List.mem_range.1 ma; have := List.mem_range.1 mb
    rw [ring_after h (by omega), ring_after h (by omega)] at e
    split at e <;> split at e <;> omega
  · obtain ⟨s, _, rfl⟩ := mem_ring.1 m
    exact Nat.mod_lt _ (by omega)

/-- Who links the item `j`: as many different items as each one links. -/
theorem ring_inbound (len j n : Nat) (h : j < len) : ∃ from_ : List Nat, from_.Nodup ∧
    from_.length = min n (len - 1) ∧ ∀ i ∈ from_, i < len ∧ i ≠ j ∧ j ∈ ring len i n := by
  refine ⟨(List.range (min n (len - 1))).map fun s => if s + 1 ≤ j then j - (s + 1) else j + len - (s + 1), ?_, by simp,
    fun i m => ?_⟩
  · refine List.pairwise_map.2 ((List.pairwise_lt_range).imp_of_mem fun {a b} ma mb ab e => ?_)
    have := List.mem_range.1 ma; have := List.mem_range.1 mb
    split at e <;> split at e <;> omega
  · obtain ⟨s, ms, rfl⟩ := List.mem_map.1 m
    have l := List.mem_range.1 ms
    refine ⟨by split <;> omega, by split <;> omega, mem_ring.2 ⟨s, l, ?_⟩⟩
    rw [ring_after (by split <;> omega) (by omega)]
    split <;> split <;> omega

/-! ### The other stations of a city -/

/-- A station, by its place in the order of names, and whether search engines may keep its page. -/
abbrev Station := Nat × Bool

def pick (l : List Nat) (at_ : List Nat) : List Nat := at_.filterMap (l[·]?)

/-- `siblingLinks`: ten others among the open stations, or among all when the city has no other open one. -/
def siblings (stations : List Station) (self : Nat) : List Nat :=
  let opened := (stations.filter (·.2)).map (·.1)
  let pool := if opened = [] ∨ opened = [self] then stations.map (·.1) else opened
  let place := pool.countP fun x => decide (x < self)
  if pool[place]? = some self then pick pool (ring pool.length place 10)
  else pick (self :: (pool.drop place ++ pool.take place)) (ring (pool.length + 1) 0 10)

theorem place_in_order : ∀ (l : List Nat) (i x : Nat), l.Pairwise (· < ·) → l[i]? = some x →
    l.countP (fun y => decide (y < x)) = i
  | [], i, x, _, h => by simp at h
  | a :: t, 0, x, p, h => by
    obtain rfl : a = x := by simpa using h
    have : t.countP (fun y => decide (y < a)) = 0 :=
      List.countP_eq_zero.2 fun y m => by have := (List.pairwise_cons.1 p).1 y m; simp; omega
    simp [this]
  | a :: t, i + 1, x, p, h => by
    have ⟨top, rest⟩ := List.pairwise_cons.1 p
    have h : t[i]? = some x := by simpa using h
    have := top x (List.mem_of_getElem? h)
    simp [place_in_order t i x rest h, this]

theorem mem_pick {l at_ : List Nat} {x : Nat} : x ∈ pick l at_ ↔ ∃ i ∈ at_, l[i]? = some x := by simp [pick]

theorem same_place {l : List Nat} (h : l.Nodup) {i j : Nat} {x : Nat} (a : l[i]? = some x) (b : l[j]? = some x) :
    i = j :=
  (h.getElem?_inj (List.getElem?_eq_some_iff.1 a).1).1 (a.trans b.symm)

/-- Every open station of a city with others is linked from the pages of at least three of them, or from all when they
are fewer. The page of the city is one more. It holds for each station, not only for the first of the list. -/
@[rule "B-BR-SEO-07"]
theorem every_open_station_is_linked_by_others (stations : List Station) (order : (stations.map (·.1)).Pairwise (· < ·))
    (j : Nat) (open_ : (j, true) ∈ stations) :
    ∃ from_ : List Nat, from_.Nodup ∧ min 3 ((stations.filter (·.2)).length - 1) ≤ from_.length ∧
      ∀ i ∈ from_, (i, true) ∈ stations ∧ i ≠ j ∧ j ∈ siblings stations i := by
  let opened := (stations.filter (·.2)).map (·.1)
  have sorted : opened.Pairwise (· < ·) := order.sublist ((List.filter_sublist).map _)
  have nodup : opened.Nodup := sorted.imp (by omega)
  have mem (x : Nat) : x ∈ opened ↔ (x, true) ∈ stations := by simp [opened]
  obtain ⟨p, hp, ep⟩ := List.getElem_of_mem ((mem j).2 open_)
  have lp : opened[p]? = some j := by rw [List.getElem?_eq_getElem hp, ep]
  obtain ⟨from_, once, len, all⟩ := ring_inbound opened.length p 10 hp
  refine ⟨from_.filterMap (opened[·]?), ?_, ?_, fun i m => ?_⟩
  · rw [List.Nodup, List.pairwise_filterMap]
    exact once.imp fun n x ex y ey e => n (same_place nodup ex (e ▸ ey))
  · have full : (from_.filterMap (opened[·]?)).length = from_.length := by
      have : ∀ l : List Nat, (∀ i ∈ l, i < opened.length) → (l.filterMap (opened[·]?)).length = l.length := by
        intro l
        induction l with
        | nil => intro _; rfl
        | cons a t ih =>
          intro h
          have ha := h a (.head _)
          simp [List.getElem?_eq_getElem ha, ih fun i m => h i (.tail _ m)]
      exact this _ fun i m => (all i m).1
    have count : opened.length = (stations.filter (·.2)).length := by simp [opened]
    rw [full, len, count]; omega
  · obtain ⟨q, mq, eq⟩ := List.mem_filterMap.1 m
    have ⟨lq, ne, hits⟩ := all q mq
    have iq := List.mem_of_getElem? eq
    have different : i ≠ j := fun e => ne (same_place nodup eq (e ▸ lp))
    refine ⟨(mem i).1 iq, different, ?_⟩
    have some_ : ¬ (opened = [] ∨ opened = [i]) := by
      rintro (e | e)
      · rw [e] at iq; cases iq
      · have := (mem j).2 open_; rw [e] at this; exact different (List.mem_singleton.1 this).symm
    show j ∈ siblings stations i
    unfold siblings
    simp only [show (stations.filter (·.2)).map (·.1) = opened from rfl, ite_eq_right some_,
        place_in_order opened q i sorted eq, eq,
      ite_true]
    exact mem_pick.2 ⟨p, hits, lp⟩

/-- A station never links itself, and no page lists more than ten others. -/
@[rule "B-BR-SEO-07"]
theorem no_station_links_itself (stations : List Station) (order : (stations.map (·.1)).Pairwise (· < ·)) (self : Nat) :
    self ∉ siblings stations self ∧ (siblings stations self).length ≤ 10 := by
  have short (l : List Nat) (n i : Nat) : (pick l (ring n i 10)).length ≤ 10 :=
    Nat.le_trans (List.length_filterMap_le _ _) (by simp [ring]; omega)
  unfold siblings
  simp only
  generalize hp : (if (stations.filter (·.2)).map (·.1) = [] ∨ (stations.filter (·.2)).map (·.1) = [self]
    then stations.map (·.1) else (stations.filter (·.2)).map (·.1)) = pool
  have sorted : pool.Pairwise (· < ·) := by
    subst hp; split
    · exact order
    · exact order.sublist ((List.filter_sublist).map _)
  split
  · next here =>
    refine ⟨fun m => ?_, short _ _ _⟩
    obtain ⟨i, mi, ei⟩ := mem_pick.1 m
    have := same_place (sorted.imp (by omega)) ei here
    subst this
    exact (ring_shape _ _ 10 (List.getElem?_eq_some_iff.1 here).1).1 mi
  · next here =>
    refine ⟨fun m => ?_, short _ _ _⟩
    obtain ⟨i, mi, ei⟩ := mem_pick.1 m
    have out : self ∉ pool := fun m => by
      obtain ⟨k, _, ek⟩ := List.getElem_of_mem m
      have ek : pool[k]? = some self := List.getElem?_eq_some_iff.2 ⟨_, ek⟩
      rw [place_in_order pool k self sorted ek] at here
      exact here ek
    cases i with
    | zero => exact (ring_shape (pool.length + 1) 0 10 (by omega)).1 mi
    | succ i =>
      rw [List.getElem?_cons_succ] at ei
      rcases List.mem_append.1 (List.mem_of_getElem? ei) with m | m
      · exact out (List.mem_of_mem_drop m)
      · exact out (List.mem_of_mem_take m)

/-! ### The cities nearby -/

/-- A city: its code, whether the survey has it, and where its stations are, when they say so. -/
structure City where
  code : Nat
  data : Bool
  where_ : Option Nat
  deriving DecidableEq, Repr

def gap (a b : Nat) : Nat := if a ≤ b then b - a else a - b

def nearer (a b : Nat × Nat) : Bool := decide (a.1 < b.1 ∨ a.1 = b.1 ∧ a.2 ≤ b.2)

/-- `nearestDataCities` on one meridian, where the distance is the difference of the latitudes: distance and code. -/
def ranked (cities : List City) (self : City) : List (Nat × Nat) :=
  match self.where_ with
  | none => []
  | some here => ((cities.filter fun c => decide (c.code ≠ self.code) && c.data).filterMap fun c =>
      c.where_.map fun there => (gap here there, c.code)).mergeSort nearer

def nearby (cities : List City) (self : City) : List (Nat × Nat) := (ranked cities self).take 8

/-- The list has eight cities at most, all of the survey and none the city itself; a city that was left out is not
nearer than any on the list. Without coordinates there is no list. -/
@[rule "B-BR-SEO-07"]
theorem no_city_left_out_is_nearer (cities : List City) (self : City) : (nearby cities self).length ≤ 8 ∧
    (self.where_ = none → nearby cities self = []) ∧
    (∀ x ∈ nearby cities self, x.2 ≠ self.code ∧ ∃ c ∈ cities, c.code = x.2 ∧ c.data = true) ∧
    ∀ x ∈ nearby cities self, ∀ y ∈ ranked cities self, y ∉ nearby cities self → x.1 ≤ y.1 := by
  refine ⟨List.length_take_le _ _, fun h => by simp [nearby, ranked, h], fun x m => ?_, fun x mx y my out => ?_⟩
  · have m := List.mem_of_mem_take m
    unfold ranked at m
    split at m
    · cases m
    · simp only [List.mem_mergeSort, List.mem_filterMap, List.mem_filter, Bool.and_eq_true, decide_eq_true_eq,
        Option.map_eq_some_iff] at m
      obtain ⟨c, ⟨mc, n, d⟩, _, _, rfl⟩ := m
      exact ⟨n, c, mc, rfl, d⟩
  · have rises : (ranked cities self).Pairwise fun a b => a.1 ≤ b.1 := by
      unfold ranked
      split
      · exact .nil
      · exact (List.pairwise_mergeSort (by simp only [nearer, decide_eq_true_eq]; omega)
          (by simp only [nearer, Bool.or_eq_true, decide_eq_true_eq]; omega) _).imp
          (by simp only [nearer, decide_eq_true_eq]; omega)
    have cut := List.take_append_drop 8 (ranked cities self)
    rw [← cut] at rises my
    exact (List.pairwise_append.1 rises).2.2 x mx y ((List.mem_append.1 my).resolve_left out)

/-! ### The guides of the fuels on a page -/

inductive Fuel | regular | additive | podium | ethanol | s10 | s500 | cng | lpg
  deriving DecidableEq, Repr
def Fuel.all : List Fuel := [.regular, .additive, .podium, .ethanol, .s10, .s500, .cng, .lpg]
def Fuel.code : Fuel → String
  | regular => "GASOLINE_REGULAR" | additive => "GASOLINE_ADDITIVED" | podium => "GASOLINE_PREMIUM_GRADE"
  | ethanol => "ETHANOL" | s10 => "DIESEL_S10" | s500 => "DIESEL_S500" | cng => "CNG" | lpg => "LPG_P13"

inductive Guide | additives | price | sulphur | gas | flex | taxes | cities
  deriving DecidableEq, Repr
def Guide.route : Guide → String
  | additives => "/guias/gasolina-comum-ou-aditivada/" | price => "/guias/como-e-formado-o-preco-da-gasolina/"
  | sulphur => "/guias/diesel-s10-ou-s500/" | gas => "/guias/gnv-compensa/" | flex => "/guias/etanol-ou-gasolina/"
  | taxes => "/guias/icms-sobre-combustiveis/" | cities => "/guias/precos-diferentes-entre-cidades/"

/-- The seven guides in their order, each with its condition. -/
def chosen (additives price sulphur gas flex taxes : Bool) : List Guide :=
  (if additives then [.additives] else []) ++ (if price then [.price] else []) ++
      (if sulphur then [.sulphur] else []) ++
    (if gas then [.gas] else []) ++ (if flex then [.flex] else []) ++ (if taxes then [.taxes] else []) ++ [.cities]

/-- `fuelGuideRoutes`. -/
def guides (fuels : List Fuel) : List Guide :=
  let has (l : List Fuel) : Bool := fuels.any (· ∈ l)
  chosen (has [.regular, .additive]) (has [.regular, .additive, .podium]) (has [.s10, .s500]) (has [.cng])
    (has [.regular, .ethanol]) (has [.regular, .additive, .podium, .ethanol, .s10, .s500])

/-- The guides that the document gives to each fuel. -/
def guidesOf : Fuel → List Guide
  | .regular => [.additives, .price, .flex, .taxes]
  | .additive => [.additives, .price, .taxes]
  | .podium => [.price, .taxes]
  | .ethanol => [.flex, .taxes]
  | .s10 | .s500 => [.sulphur, .taxes]
  | .cng => [.gas]
  | .lpg => []

/-- A page links exactly the guides of the fuels that it shows and the one about cities, each one once: no guide of a
fuel that is not there, whatever the order of the fuels is. -/
@[rule "B-BR-SEO-68"]
theorem a_page_links_the_guides_of_its_own_fuels (fuels : List Fuel) (g : Guide) :
    (g ∈ guides fuels ↔ g = .cities ∨ ∃ f ∈ fuels, g ∈ guidesOf f) ∧ (guides fuels).Nodup := by
  have shows (l : List Fuel) : fuels.any (· ∈ l) = true ↔ ∃ f ∈ l, f ∈ fuels := by
    simp only [List.any_eq_true, decide_eq_true_eq]
    exact ⟨fun ⟨f, a, b⟩ => ⟨f, b, a⟩, fun ⟨f, a, b⟩ => ⟨f, b, a⟩⟩
  constructor
  · unfold guides chosen
    simp only [shows]
    constructor
    · intro m
      simp only [List.mem_append, or_assoc] at m
      rcases m with m | m | m | m | m | m | m <;> (try split at m) <;>
        simp only [List.mem_singleton, List.not_mem_nil] at m <;> subst m
      all_goals first
        | exact .inl rfl
        | next h => obtain ⟨f, mf, hf⟩ := h; refine .inr ⟨f, hf, ?_⟩; revert mf; cases f <;> decide
    · rintro (rfl | ⟨f, m, h⟩)
      · simp
      · cases f <;> simp only [guidesOf, List.mem_cons, List.not_mem_nil, or_false] at h
        all_goals (try rcases h with rfl | rfl | rfl | rfl) <;> (try rcases h with rfl | rfl | rfl) <;>
          (try rcases h with rfl | rfl) <;> (try subst h) <;> (try cases h) <;> simp_all
  · have all : ∀ a b c d e f, (chosen a b c d e f).Nodup := by decide
    exact all _ _ _ _ _ _

/-- `guideLinks`: the guides that a page does not link yet, after its own links. -/
def withGuides (links : List String) (fuels : List Fuel) : List String :=
  (guides fuels).foldl (fun l g => if g.route ∈ l then l else l ++ [g.route]) links

/-- Adding the guides never repeats a link and never takes one away. -/
@[rule "B-BR-SEO-68"]
theorem adding_guides_repeats_no_link (links : List String) (fuels : List Fuel) (once : links.Nodup) :
    (withGuides links fuels).Nodup ∧ links <+: withGuides links fuels ∧
      ∀ g ∈ guides fuels, g.route ∈ withGuides links fuels := by
  unfold withGuides
  generalize guides fuels = gs
  induction gs generalizing links with
  | nil => exact ⟨once, List.prefix_refl _, by simp⟩
  | cons g t ih =>
    simp only [List.foldl_cons]
    split
    · next m =>
      have ⟨a, b, c⟩ := ih links once
      exact ⟨a, b, fun x mx => (List.mem_cons.1 mx).elim (fun e => e ▸ b.subset m) (c x)⟩
    · next m =>
      have new : (links ++ [g.route]).Nodup := by
        rw [List.nodup_append]
        exact ⟨once, by simp, fun x mx y my e => m ((List.mem_singleton.1 my) ▸ e ▸ mx)⟩
      have ⟨a, b, c⟩ := ih _ new
      exact ⟨a, (List.prefix_append _ _).trans b, fun x mx =>
        (List.mem_cons.1 mx).elim (fun e => e ▸ b.subset (List.mem_append_right links (.head _))) (c x)⟩

/-! ### Cases for the code -/

def siblingCases : Array Json :=
  let one (stations : List Station) (self : Nat) : Json :=
    vector (Json.mkObj [("self", self), ("stations", Json.arr (stations.map fun s =>
      Json.mkObj [("name", s.1), ("open", s.2)]).toArray)]) (toJson (siblings stations self))
  let city (n : Nat) (closed : List Nat) : List Station := (List.range n).map fun i => (i + 1, decide (i + 1 ∉ closed))
  (([1, 2, 3, 4, 11, 12, 13].flatMap fun n => ([1, n / 2 + 1, n].eraseDups).map (one (city n []))) ++
    [one (city 5 [2]) 2, one (city 5 [1]) 1, one (city 5 [5]) 5, one (city 5 [2, 4]) 3, one (city 5 [1, 2, 3, 4]) 5,
      one (city 5 [1, 2, 3, 4]) 2, one (city 5 [1, 2, 3, 4, 5]) 3, one (city 2 [1]) 2, one (city 2 [1]) 1,
      one (city 1 [1]) 1, one (city 14 [3, 9]) 9, one (city 14 [3, 9]) 14]).toArray

def nearbyCases : Array Json :=
  let one (cities : List City) (self : City) : Json :=
    let city (c : City) : Json := Json.mkObj [("code", c.code), ("data", c.data), ("lat", toJson c.where_)]
    vector (Json.mkObj [("self", city self), ("others", Json.arr (cities.map city).toArray)])
      (toJson ((nearby (self :: cities) self).map (·.2)))
  let here : City := ⟨50, true, some 10⟩
  let row (n : Nat) : List City := (List.range n).map fun i => ⟨100 - 7 * i, true, some ((i * 5) % 21)⟩
  #[one [] here, one (row 3) here, one (row 7) here, one (row 8) here, one (row 9) here, one (row 14) here,
    one (row 9) { here with where_ := none }, one (row 9) { here with data := false },
    one [⟨1, true, some 9⟩, ⟨2, true, some 11⟩, ⟨3, false, some 10⟩, ⟨4, true, none⟩, ⟨5, true, some 10⟩] here]

def guideCases : Array Json :=
  let one (links : List String) (fuels : List Fuel) : Json :=
    vector (Json.mkObj [("links", toJson links),
        ("fuels", toJson (fuels.map Fuel.code))]) (toJson (withGuides links fuels))
  let pairs := Fuel.all.flatMap fun a => (Fuel.all.filter fun b => a ≠ b).map fun b => [a, b]
  ((([] :: Fuel.all.map ([·])) ++ pairs ++ [Fuel.all, Fuel.all.reverse, [.lpg, .cng, .lpg]]).map (one [])).toArray ++
    #[one ["/guias/pesquisa-anp/", Guide.flex.route] [.regular, .ethanol], one [Guide.cities.route] [.cng],
      one [Guide.cities.route, Guide.gas.route] [.cng], one ["/guias/como-ler-precos/"] []]

def vectors : List Vectors :=
  [ ⟨"site/other-stations", ["B-BR-SEO-07"], siblingCases⟩,
    ⟨"site/nearby-cities", ["B-BR-SEO-07"], nearbyCases⟩,
    ⟨"site/fuel-guides", ["B-BR-SEO-68"], guideCases⟩ ]

end Abastevo.SiteLinks
