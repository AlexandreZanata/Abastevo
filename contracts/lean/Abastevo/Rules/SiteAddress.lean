import Abastevo.Kernel.Contract

/-! The addresses of the consultation site (`docs/enterprise/portal-routes.md`): the readable text of a name, the page
of a city and the page of a post of the forum. A text is the list of its characters. -/

namespace Abastevo.SiteAddress

open Lean (Json toJson)

/-! ### The readable text of a name -/

def isWord (c : Char) : Bool := c.isLower || c.isDigit

def isMark (c : Char) : Bool := decide (0x300 ≤ c.toNat ∧ c.toNat ≤ 0x36f)

/-- The letter below its accent. Unicode has many more; the tests of `slugify` read the whole table of cities. -/
def plain (c : Char) : Char :=
  if c ∈ "ÀÁÂÃÄàáâãä".toList then 'a' else if c ∈ "ÈÉÊËèéêë".toList then 'e' else if c ∈ "ÌÍÎÏìíîï".toList then 'i'
  else if c ∈ "ÒÓÔÕÖòóôõö".toList then 'o' else if c ∈ "ÙÚÛÜùúûü".toList then 'u'
  else if c ∈ "Çç".toList then 'c' else if c ∈ "Ññ".toList then 'n' else c.toLower

inductive Piece | nothing | word (c : Char) | gap
  deriving DecidableEq, Repr

def piece (c : Char) : Piece :=
  if isMark c ∨ c = '\'' ∨ c = '’' then .nothing else if isWord (plain c) then .word (plain c) else .gap

/-- `slugify`, from the state `started` and `gap`. -/
def slugFrom : Bool → Bool → List Char → List Char
  | _, _, [] => []
  | started, gap, c :: t => match piece c with
    | .nothing => slugFrom started gap t
    | .word d => if gap && started then '-' :: d :: slugFrom true false t else d :: slugFrom true false t
    | .gap => slugFrom started true t

def slug (l : List Char) : List Char := slugFrom false false l

theorem piece_word {c d : Char} (h : piece c = .word d) : isWord d = true := by
  unfold piece at h
  split at h
  · cases h
  · split at h
    · next w => cases h; exact w
    · cases h

theorem small_word (c : Char) (h : isWord c = true) : c.toNat < 128 := by
  simp only [isWord, Bool.or_eq_true, Char.isLower, Char.isDigit, Bool.and_eq_true, decide_eq_true_eq] at h
  have : c.toNat = c.val.toNat := rfl
  rcases h with ⟨_, h⟩ | ⟨_, h⟩ <;> · have := UInt32.le_iff_toNat_le.1 h; simp at this; omega

theorem piece_of_word (c : Char) (h : isWord c = true) : piece c = .word c := by
  have all : ∀ n : Fin 128, isWord (Char.ofNat n.val) = true → piece (Char.ofNat n.val) = .word (Char.ofNat n.val) := by
    decide +kernel
  have := all ⟨c.toNat, small_word c h⟩
  simp only [Char.ofNat_toNat] at this
  exact this h

/-- A dash is only ever between two letters or digits: an address never begins or ends with one, and never has two
together. Every other character of the address is a small letter or a digit. -/
theorem dashes_from (l : List Char) : ∀ (s g : Bool), (∀ c ∈ slugFrom s g l, isWord c = true ∨ c = '-') ∧
    ∀ a b, slugFrom s g l = a ++ '-' :: b →
      ((a = [] ∧ s = true) ∨ ∃ a' x, a = a' ++ [x] ∧ isWord x = true) ∧ ∃ y b', b = y :: b' ∧ isWord y = true := by
  have word_ne : ∀ d, isWord d = true → d ≠ '-' := fun d h e => by subst e; revert h; decide
  induction l with
  | nil => intro s g; exact ⟨by simp [slugFrom], fun a b h => by simp [slugFrom] at h⟩
  | cons c t ih =>
    intro s g
    unfold slugFrom
    cases p : piece c with
    | nothing => exact ih s g
    | gap => exact ih s true
    | word d =>
      have w := piece_word p
      have ⟨chars, between⟩ := ih true false
      have tail (a b : List Char) (h : d :: slugFrom true false t = a ++ '-' :: b) :
          (∃ a' x, a = a' ++ [x] ∧ isWord x = true) ∧ ∃ y b', b = y :: b' ∧ isWord y = true := by
        cases a with
        | nil => simp only [List.nil_append, List.cons.injEq] at h; exact absurd h.1 (word_ne d w)
        | cons x a =>
          simp only [List.cons_append, List.cons.injEq] at h
          obtain ⟨rfl, h⟩ := h
          have ⟨left, right⟩ := between a b h
          refine ⟨?_, right⟩
          rcases left with ⟨rfl, _⟩ | ⟨a', z, rfl, wz⟩
          · exact ⟨[], d, rfl, w⟩
          · exact ⟨d :: a', z, rfl, wz⟩
      simp only
      split
      · next k =>
        simp only [Bool.and_eq_true] at k
        refine ⟨fun x m => ?_, fun a b h => ?_⟩
        · simp only [List.mem_cons] at m
          rcases m with rfl | rfl | m
          · exact .inr rfl
          · exact .inl w
          · exact chars x m
        · cases a with
          | nil =>
            simp only [List.nil_append, List.cons.injEq, true_and] at h
            exact ⟨.inl ⟨rfl, k.2⟩, d, _, h.symm, w⟩
          | cons x a =>
            simp only [List.cons_append, List.cons.injEq] at h
            obtain ⟨rfl, h⟩ := h
            have ⟨⟨a', z, e, wz⟩, right⟩ := tail a b h
            exact ⟨.inr ⟨'-' :: a', z, by rw [e]; rfl, wz⟩, right⟩
      · refine ⟨fun x m => ?_, fun a b h => ?_⟩
        · simp only [List.mem_cons] at m
          rcases m with rfl | m
          · exact .inl w
          · exact chars x m
        · have ⟨left, right⟩ := tail a b h; exact ⟨.inr left, right⟩

@[rule "B-BR-SEO-03"]
theorem a_dash_is_always_between_two_letters_or_digits (l : List Char) :
    (∀ c ∈ slug l, isWord c = true ∨ c = '-') ∧ ∀ a b, slug l = a ++ '-' :: b →
      (∃ a' x, a = a' ++ [x] ∧ isWord x = true) ∧ ∃ y b', b = y :: b' ∧ isWord y = true := by
  have ⟨x, y⟩ := dashes_from l false false
  refine ⟨x, fun a b h => ?_⟩
  have ⟨p, q⟩ := y a b h
  exact ⟨p.resolve_left (by simp), q⟩

/-- An address read again as a name gives the same address, so a page never moves by being named after itself. -/
@[rule "B-BR-SEO-03"]
theorem an_address_is_its_own_address (l : List Char) : slug (slug l) = slug l := by
  have dash : piece '-' = .gap := by decide +kernel
  have again : ∀ (l : List Char) (s g : Bool), slugFrom s false (slugFrom s g l) = slugFrom s g l := by
    intro l
    induction l with
    | nil => intros; rfl
    | cons c t ih =>
      intro s g
      cases p : piece c with
      | nothing => simp only [slugFrom, p]; exact ih s g
      | gap => simp only [slugFrom, p]; exact ih s true
      | word d =>
        have w := piece_of_word d (piece_word p)
        cases s <;> cases g <;> simp [slugFrom, p, w, dash, ih true false]
  exact again l false false

/-! ### The page of a city -/

structure City where
  uf : List Char
  code : List Char
  /-- The readable text of the name in the table of IBGE; empty when the code is not there. -/
  known : List Char
  name : List Char
  deriving DecidableEq, Repr

def City.text (c : City) : List Char := if c.known = [] then slug c.name else c.known

def shares (c d : City) : Bool := decide (d.known ≠ [] ∧ d.uf = c.uf ∧ d.known = c.known)

/-- The code joins the text for a city outside the table and for two of the table that would share a page. -/
def needsCode (cs : List City) (c : City) : Bool := decide (c.known = [] ∨ 1 < cs.countP (shares c))

/-- `assignCityRoutes`. -/
def cityRoute (cs : List City) (c : City) : List Char :=
  "/precos/".toList ++ (c.uf.map Char.toLower ++ '/' ::
    ((if needsCode cs c then if c.text = [] then c.code else c.text ++ '-' :: c.code else c.text) ++ ['/']))

theorem two_that_share {α} (p : α → Bool) (l : List α) (a b : α) (n : a ≠ b) (ma : a ∈ l) (mb : b ∈ l)
    (pa : p a = true) (pb : p b = true) : 1 < l.countP p := by
  induction l with
  | nil => cases ma
  | cons x t ih =>
    have one (z : α) (m : z ∈ t) (pz : p z = true) : 0 < t.countP p := List.countP_pos_iff.2 ⟨z, m, pz⟩
    rw [List.countP_cons]
    cases ma with
    | head =>
      cases mb with
      | head => exact absurd rfl n
      | tail _ mb => have := one b mb pb; simp only [pa, ite_true]; omega
    | tail _ ma =>
      cases mb with
      | head => have := one a ma pa; simp only [pb, ite_true]; omega
      | tail _ mb => have := ih ma mb; omega

/-- Two cities never share a page, whatever their names are. The table of IBGE has no name that ends in the code of
a city; the replay checks that for the whole table. -/
@[rule "B-BR-SEO-03"]
theorem two_cities_never_share_a_page (cs : List City) (c d : City) (mc : c ∈ cs) (md : d ∈ cs)
    (states : ∀ x ∈ cs, x.uf.length = 2 ∧ (x.uf.map Char.toLower).map Char.toUpper = x.uf)
    (codes : ∀ x ∈ cs, x.code.length = 7)
    (table : ∀ x ∈ cs, ∀ y ∈ cs, x.known ≠ [] → ¬ y.code <:+ x.known)
    (same : cityRoute cs c = cityRoute cs d) : c.code = d.code := by
  simp only [cityRoute, List.append_cancel_left_eq] at same
  have ⟨uf, rest⟩ := List.append_inj same (by simp [(states c mc).1, (states d md).1])
  have uf := congrArg (List.map Char.toUpper) uf
  rw [(states c mc).2, (states d md).2] at uf
  have rest := List.append_cancel_right (List.cons.inj rest).2
  have len : c.code.length = d.code.length := by rw [codes c mc, codes d md]
  have known_of (x : City) (n : needsCode cs x = false) : x.known ≠ [] ∧ x.text = x.known := by
    simp only [needsCode, decide_eq_false_iff_not, not_or] at n
    exact ⟨n.1, by simp [City.text, n.1]⟩
  have mixed (x y : City) (mx : x ∈ cs) (my : y ∈ cs) (n : needsCode cs x = false)
      (e : x.text = if y.text = [] then y.code else y.text ++ '-' :: y.code) : False := by
    have ⟨k, t⟩ := known_of x n
    refine table x mx y my k ?_
    rw [← t, e]
    split
    · exact List.suffix_refl _
    · exact ⟨y.text ++ ['-'], by simp⟩
  cases nc : needsCode cs c <;> cases nd : needsCode cs d <;>
      simp only [nc, nd, ite_true, Bool.false_eq_true, ite_false] at rest
  · refine Decidable.byContradiction fun n => ?_
    have ⟨kc, tc⟩ := known_of c nc
    have ⟨kd, td⟩ := known_of d nd
    have e : d.known = c.known := by rw [← tc, ← td, rest]
    have := two_that_share (shares c) cs c d (fun h => n (h ▸ rfl)) mc md (by simp [shares, kc])
        (by simp [shares, kc, uf, e])
    simp only [needsCode, decide_eq_false_iff_not, not_or] at nc
    exact nc.2 this
  · exact (mixed c d mc md nc rest).elim
  · exact (mixed d c md mc nd rest.symm).elim
  · split at rest <;> split at rest
    · exact rest
    · have := congrArg List.length rest; simp at this; omega
    · have := congrArg List.length rest; simp at this; omega
    · exact (List.cons.inj (List.append_inj' rest (by simp [len])).2).2

/-! ### The page of a post -/

/-- `forumSlug` with its limit: a long text is cut at a dash, so no word is cut in half. -/
def cap (n : Nat) (l : List Char) : List Char :=
  let s := slug l
  if s.length ≤ n then s
  else match (s.take n).reverse.dropWhile (· ≠ '-') with
    | [] => s.take n
    | _ :: r => r.reverse

/-- The text of a title keeps its limit, and a cut one ends where a word of the title ends. Only a first word that is
alone longer than the limit is cut inside. -/
@[rule "B-BR-SEO-08"]
theorem a_long_title_is_cut_between_words (n : Nat) (l : List Char) : (cap n l).length ≤ n ∧
    (cap n l = slug l ∨ (∃ rest, slug l = cap n l ++ '-' :: rest) ∨
      (cap n l = (slug l).take n ∧ '-' ∉ (slug l).take n)) := by
  unfold cap
  simp only
  split
  · next h => exact ⟨h, .inl rfl⟩
  · have parts := List.takeWhile_append_dropWhile (p := (· ≠ '-')) (l := ((slug l).take n).reverse)
    split
    · next e =>
      refine ⟨List.length_take_le _ _, .inr (.inr ⟨rfl, fun m => ?_⟩)⟩
      rw [e, List.append_nil] at parts
      have all := List.all_eq_true.1 (List.all_takeWhile (p := (· ≠ '-')) (l := ((slug l).take n).reverse)) '-'
        (by rw [parts]; exact List.mem_reverse.2 m)
      simp at all
    · next c r e =>
      have dash : c = '-' := by
        have := List.head_dropWhile_not (· ≠ '-') (l := ((slug l).take n).reverse) (by rw [e]; simp)
        simp only [e, List.head_cons] at this
        simpa using this
      subst dash
      rw [e] at parts
      have front : (slug l).take n = r.reverse ++
          '-' :: (List.takeWhile (· ≠ '-') ((slug l).take n).reverse).reverse := by
        have := congrArg List.reverse parts
        simp only [List.reverse_append, List.reverse_cons, List.reverse_reverse, List.append_assoc] at this
        exact this.symm
      constructor
      · have := congrArg List.length front
        have := List.length_take_le n (slug l)
        simp only [List.length_append, List.length_cons, List.length_reverse] at *
        omega
      · refine .inr (.inl ⟨(List.takeWhile (· ≠ '-') ((slug l).take n).reverse).reverse ++ (slug l).drop n, ?_⟩)
        have h := congrArg (· ++ (slug l).drop n) front
        simp only [List.take_append_drop, List.append_assoc, List.cons_append] at h
        exact h

/-- A post: the page of its category, its title and its identifier. -/
structure Post where
  category : List Char
  title : List Char
  id : List Char
  deriving DecidableEq, Repr

def address (p : Post) (id : List Char) : List Char :=
  p.category ++ ((let s := cap 80 p.title; if s = [] then "publicacao".toList else s) ++ '-' :: (id ++ ['/']))

def short (p : Post) : List Char := address p (p.id.take 8)

/-- `assignForumRoutes`: eight characters of the identifier, or all of them where two posts would share a page. -/
def postRoute (ps : List Post) (p : Post) : List Char :=
  if 1 < ps.countP (fun q => decide (short q = short p)) then address p p.id else short p

/-- Two posts never share a page, whatever their titles are. An identifier has 36 characters and a letter or digit in
the ninth place from the end, where a short one has its dash. -/
@[rule "B-BR-SEO-08"]
theorem two_posts_never_share_a_page (ps : List Post) (p q : Post) (mp : p ∈ ps) (mq : q ∈ ps)
    (ids : ∀ x ∈ ps, x.id.length = 36 ∧ x.id[27]? ≠ some '-') (same : postRoute ps p = postRoute ps q) :
    p.id = q.id := by
  have full (x y : Post) (mx : x ∈ ps) (my : y ∈ ps) (e : address x x.id = address y y.id) : x.id = y.id := by
    simp only [address, ← List.append_assoc] at e
    have e : ∀ {a b : List Char}, a ++ '-' :: (x.id ++ ['/']) = b ++ '-' :: (y.id ++ ['/']) → x.id = y.id := fun e =>
      List.append_cancel_right (List.cons.inj (List.append_inj' e (by simp [(ids x mx).1, (ids y my).1])).2).2
    exact e ‹_›
  have mixed (x y : Post) (mx : x ∈ ps) (my : y ∈ ps) (e : address x x.id = short y) : False := by
    have hx := ids x mx
    have hy := ids y my
    simp only [short, address, ← List.append_assoc] at e
    have split_ : x.id = x.id.take 27 ++ (x.id.drop 27) := (List.take_append_drop _ _).symm
    rw [split_] at e
    have key : ∀ {a b : List Char}, a ++ '-' :: (x.id.take 27 ++ x.id.drop 27 ++ ['/']) = b ++
        '-' :: (y.id.take 8 ++ ['/']) →
        x.id.drop 27 ++ ['/'] = '-' :: (y.id.take 8 ++ ['/']) := fun {a b} e => by
      simp only [List.append_assoc] at e
      exact (List.append_inj' (s₁ := a ++ '-' :: x.id.take 27) (s₂ := b)
        (by simp only [List.append_assoc, List.cons_append]; exact e) (by simp [hx.1, hy.1])).2
    have r := key e
    have h := congrArg (·[0]?) r
    rw [List.getElem?_append_left (by simp [hx.1])] at h
    simp only [List.getElem?_drop, Nat.add_zero, List.getElem?_cons_zero] at h
    exact hx.2 h
  unfold postRoute at same
  split at same <;> split at same
  · exact full p q mp mq same
  · exact (mixed p q mp mq same).elim
  · exact (mixed q p mq mp same.symm).elim
  · next no _ =>
    refine Decidable.byContradiction fun n => no ?_
    exact two_that_share _ ps p q (fun h => n (h ▸ rfl)) mp mq (by simp) (by simp [same])

/-! ### Cases for the code -/

def slugCases : Array Json :=
  let names : List String := ["", "A", "-", "Cuiabá", "SÃO PAULO", "Alta Floresta D'Oeste", "Espigão D’Oeste",
    "  --Sant'Ana  do  Livramento-- ", "Itapajé / Ceará", "ÑANDÚ ç Ü", "'’", "e\u0301 e\u0301", "km 163 (sul)",
        "a_b.c;d",
    "Z9-0z", "ÀÂÃÄ ÈÉÊË ÌÍÎÏ ÒÓÔÕÖ ÙÛ", "àáâãä èéêë ìíîï òóôõö ùúûü ñ", "1ª rua", "x\u0302", "\u0302", "-a-", "a--b",
        "a - 'b'",
    "a'-'b", "@[`{/:", "日本 a"]
  (names.map fun (s : String) => vector (Json.mkObj [("name", s)]) (toJson (String.ofList (slug s.toList)))).toArray

def cityCases : Array Json :=
  let city (uf code known name : String) : City := ⟨uf.toList, code.toList, known.toList, name.toList⟩
  let one (cs : List City) : Json :=
    let text (l : List Char) : Json := toJson (String.ofList l)
    vector (Json.arr (cs.map fun c => Json.mkObj [("uf", text c.uf), ("code", text c.code), ("known", text c.known),
        ("name", text c.name)]).toArray)
      (Json.arr (cs.map fun c => text (cityRoute cs c)).toArray)
  -- Five cities of the table have the same name in five states; the build could still place two in one state.
  let same (uf code : String) := city uf code "bom-jesus" "Outro nome"
  let cuiaba := city "MT" "5103403" "cuiaba" "CUIABA"
  let out (uf code name : String) := city uf code "" name
  #[one [], one [cuiaba], one [same "PI" "2201903", same "RN" "2401701", same "PB" "2502201"],
    one [same "PI" "2201903", same "PI" "2401701", same "PB" "2502201"],
    one [same "PI" "2201903", same "PI" "2401701", same "PI" "2502201", out "PI" "9999990" "Bom Jesus"],
    one [cuiaba, out "MT" "9999997" "Cuiabá"], one [out "MT" "9999998" "Vila Nova", out "MT" "9999999" "Vila Nova"],
    one [out "MT" "9999998" "", out "MT" "9999999" "''"], one [out "MT" "9999998" "Cuiabá 5103403", cuiaba]]

def postCases : Array Json :=
  let word (n : Nat) : String := String.ofList (List.replicate n 'a')
  let id (head tail : String) : String := head ++ "-0000-4000-8000-0000000000" ++ tail
  let one (ps : List (String × String × String)) : Json :=
    let posts : List Post := ps.map fun (c, t, i) => ⟨("/forum/" ++ c ++ "/").toList, t.toList, i.toList⟩
    vector (Json.arr (ps.map fun (c, t, i) => Json.mkObj [("category", c), ("title", t), ("id", i)]).toArray)
      (Json.arr (posts.map fun p => toJson (String.ofList (postRoute posts p))).toArray)
  let lengths := [79, 80, 81, 100].map fun n => one [("guias", word n, id "aaaaaaaa" "01")]
  let cuts := [("a", 78), ("a", 79), ("a", 80), ("bb", 77), ("bb", 78), ("bb", 79)].map fun (w, n) =>
    one [("guias", word n ++ " " ++ w, id "aaaaaaaa" "01")]
  let shared := id "aaaaaaaa" "01"
  let other := id "aaaaaaaa" "02"
  (lengths ++ cuts ++ [one [("guias", "Preço", shared), ("guias", "PRECO", other),
      ("guias", "Preço", id "bbbbbbbb" "01")],
    one [("guias", "Preço", shared), ("dicas", "Preço", other)], one [("guias", "", shared), ("guias", "!!", other)],
    one [("guias", "Publicação", shared), ("guias", "?", other)],
    one [("guias", word 85 ++ " x", shared), ("guias", word 90, other)],
    one [("guias", "Preço aaaaaaaa-0000-4000-8000", shared), ("guias", "Preço", other),
        ("guias", "preço", shared.replace "01" "03")],
    one [("guias", word 40 ++ " " ++ word 39 ++ " fim", shared), ("guias", word 40 ++ " " ++ word 39, other)]]).toArray

def vectors : List Vectors :=
  [ ⟨"site/readable-text", ["B-BR-SEO-03"], slugCases⟩,
    ⟨"site/city-page", ["B-BR-SEO-03"], cityCases⟩,
    ⟨"site/post-page", ["B-BR-SEO-08"], postCases⟩ ]

end Abastevo.SiteAddress
