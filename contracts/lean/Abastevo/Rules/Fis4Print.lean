import Abastevo.Kernel.Contract

/-!
The paper of a Fiscal rehearsal: how the items are divided into pages, how
many lines a text takes and which sums a document must keep to be printed.
-/

namespace Abastevo.Fis4Print

open Lean

/-! ## Pages -/

/-- An item, by its place in the document, and the height that it takes. -/
abbrev Placed := Nat × Nat

def height (page : List Placed) : Nat := (page.map (·.2)).sum

def prepend (item : Placed) : List (List Placed) → List (List Placed)
  | [] => [[item]]
  | page :: rest => (item :: page) :: rest

/-- The pages from item `i` on, with `space` left on the current one. A tail that does not fit goes to a page of its
own. -/
def fillPages (rest tail : Nat) : Nat → Nat → List Nat → List (List Placed)
  | _, space, [] => if space < tail then [[], []] else [[]]
  | i, space, cost :: costs =>
    if space < cost then [] :: prepend (i, cost) (fillPages rest tail (i + 1) (rest - cost) costs)
    else prepend (i, cost) (fillPages rest tail (i + 1) (space - cost) costs)

/-- An item taller than a page is refused, because it would have to be cut. -/
def paginate (costs : List Nat) (first rest tail : Nat) : Option (List (List Placed)) :=
  if costs.all (· ≤ rest) then some (fillPages rest tail 0 first costs) else none

theorem fillPages_ne_nil (rest tail i space : Nat) (costs : List Nat) : fillPages rest tail i space costs ≠ [] := by
  cases costs with
  | nil => simp only [fillPages]; split <;> simp
  | cons cost costs =>
    simp only [fillPages]
    split
    · simp
    · cases fillPages rest tail (i + 1) (space - cost) costs <;> simp [prepend]

theorem prepend_flatten (item : Placed) (pages : List (List Placed)) :
    (prepend item pages).flatten = item :: pages.flatten := by cases pages <;> simp [prepend]

theorem fillPages_order (rest tail i space : Nat) (costs : List Nat) :
    (fillPages rest tail i space costs).flatten.map (·.1) = List.range' i costs.length := by
  induction costs generalizing i space with
  | nil => simp only [fillPages]; split <;> simp
  | cons cost costs ih =>
    simp only [fillPages]
    split <;> simp [prepend_flatten, ih, List.range'_succ]

/-- The current page fits in its space and every later one in a whole page. -/
def Fits (rest space : Nat) : List (List Placed) → Prop
  | [] => True
  | page :: later => height page ≤ space ∧ ∀ p ∈ later, height p ≤ rest

theorem fits_prepend {rest space i cost : Nat} {pages : List (List Placed)} (h : Fits rest (space - cost) pages)
    (room : cost ≤ space) : Fits rest space (prepend (i, cost) pages) := by
  cases pages with
  | nil => simp [prepend, Fits, height]; exact room
  | cons page later =>
    refine ⟨?_, h.2⟩
    have := h.1
    simp only [height, List.map_cons, List.sum_cons] at this ⊢
    omega

theorem fillPages_fits (rest tail i space : Nat) (costs : List Nat) (low : ∀ c ∈ costs, c ≤ rest) :
    Fits rest space (fillPages rest tail i space costs) := by
  induction costs generalizing i space with
  | nil => simp only [fillPages]; split <;> simp [Fits, height]
  | cons cost costs ih =>
    have here : cost ≤ rest := low cost (by simp)
    have more : ∀ c ∈ costs, c ≤ rest := fun c hc => low c (by simp [hc])
    simp only [fillPages]
    split
    · have next := fits_prepend (i := i) (ih (i + 1) (rest - cost) more) here
      refine ⟨by simp [height], ?_⟩
      revert next
      cases prepend (i, cost) (fillPages rest tail (i + 1) (rest - cost) costs) with
      | nil => simp
      | cons page later =>
        intro next p hp
        rcases List.mem_cons.mp hp with rfl | hp
        · exact next.1
        · exact next.2 p hp
    · next room => exact fits_prepend (ih (i + 1) (space - cost) more) (by omega)

@[rule "B-BR-FIS-183"]
theorem every_item_is_on_exactly_one_page_in_order {costs : List Nat} {first rest tail : Nat}
    {pages : List (List Placed)} (h : paginate costs first rest tail = some pages) :
    pages.flatten.map (·.1) = List.range costs.length := by
  unfold paginate at h
  split at h
  · injection h with h; subst h; rw [fillPages_order, List.range_eq_range']
  · contradiction

@[rule "B-BR-FIS-183"]
theorem no_page_is_taller_than_its_paper {costs : List Nat} {first rest tail : Nat} {page : List Placed}
    {later : List (List Placed)} (h : paginate costs first rest tail = some (page :: later)) :
    height page ≤ first ∧ ∀ p ∈ later, height p ≤ rest := by
  unfold paginate at h
  split at h
  · next low =>
    injection h with h
    have := fillPages_fits rest tail 0 first costs (by simpa using low)
    rw [h] at this
    exact this
  · contradiction

/-! ## Lines of a text -/

/-- The lines so far and the columns used in the last one. -/
structure Pen where
  lines : Nat
  used : Nat

/-- A word longer than the line continues on the next ones. -/
def write (columns : Nat) (pen : Pen) (word : Nat) : Pen :=
  if 0 < pen.used ∧ pen.used + 1 + word ≤ columns then ⟨pen.lines, pen.used + 1 + word⟩
  else
    let extra := (word + columns - 1) / columns - 1
    ⟨pen.lines + (if 0 < pen.used then 1 else 0) + extra, word - extra * columns⟩

def wrapped (words : List Nat) (columns : Nat) : Nat := (words.foldl (write columns) ⟨1, 0⟩).lines

theorem write_holds {columns : Nat} (wide : 0 < columns) {pen : Pen} {text word : Nat} (some' : 1 ≤ pen.lines)
    (narrow : pen.used ≤ columns) (held : text ≤ (pen.lines - 1) * columns + pen.used) :
    let next := write columns pen word
    1 ≤ next.lines ∧ next.used ≤ columns ∧ text + word ≤ (next.lines - 1) * columns + next.used := by
  simp only [write]
  split
  · next h => exact ⟨some', h.2, by simp only; omega⟩
  · generalize whole : (word + columns - 1) / columns = parts
    have upper : parts * columns ≤ word + columns - 1 := by rw [← whole]; exact Nat.div_mul_le_self _ _
    have lower : word + columns - 1 < (parts + 1) * columns := by
      rw [← whole, Nat.mul_comm]; exact Nat.lt_mul_div_succ _ wide
    rw [Nat.succ_mul] at lower
    have split' : parts = 0 ∨ ∃ p, parts = p + 1 := by cases parts <;> simp
    rcases split' with rfl | ⟨p, rfl⟩
    · have : word = 0 := by omega
      subst this
      by_cases u : 0 < pen.used
      · simp only [u, ↓reduceIte]
        refine ⟨by omega, by omega, ?_⟩
        have : (pen.lines + 1 + (0 - 1) - 1) = (pen.lines - 1) + 1 := by omega
        rw [this, Nat.succ_mul]; omega
      · simp only [u, ↓reduceIte]
        refine ⟨by omega, by omega, ?_⟩
        have : (pen.lines + 0 + (0 - 1) - 1) = pen.lines - 1 := by omega
        rw [this]; omega
    · rw [Nat.succ_mul] at upper lower
      simp only [Nat.add_sub_cancel]
      by_cases u : 0 < pen.used
      · simp only [u, ↓reduceIte]
        refine ⟨by omega, by omega, ?_⟩
        have : (pen.lines + 1 + p - 1) = (pen.lines - 1) + 1 + p := by omega
        rw [this, Nat.add_mul, Nat.succ_mul]; omega
      · simp only [u, ↓reduceIte]
        refine ⟨by omega, by omega, ?_⟩
        have : (pen.lines + 0 + p - 1) = (pen.lines - 1) + p := by omega
        rw [this, Nat.add_mul]; omega

theorem fold_holds {columns : Nat} (wide : 0 < columns) (words : List Nat) (pen : Pen) (text : Nat)
    (some' : 1 ≤ pen.lines) (narrow : pen.used ≤ columns) (held : text ≤ (pen.lines - 1) * columns + pen.used) :
    text + words.sum ≤ (words.foldl (write columns) pen).lines * columns := by
  induction words generalizing pen text with
  | nil =>
    obtain ⟨n, hn⟩ : ∃ n, pen.lines = n + 1 := ⟨pen.lines - 1, by omega⟩
    simp only [List.sum_nil, List.foldl_nil, hn, Nat.succ_mul]
    rw [hn] at held
    simp only [Nat.add_sub_cancel] at held
    omega
  | cons word rest ih =>
    obtain ⟨a, b, c⟩ := write_holds (word := word) wide some' narrow held
    have := ih (write columns pen word) (text + word) a b c
    simp only [List.sum_cons, List.foldl_cons]
    omega

@[rule "B-BR-FIS-183"]
theorem the_reserved_lines_hold_the_whole_text {columns : Nat} (wide : 0 < columns) (words : List Nat) :
    words.sum ≤ wrapped words columns * columns := by
  simpa [wrapped] using fold_holds wide words ⟨1, 0⟩ 0 (by simp) (by simp) (by simp)

/-! ## Sums of a goods document -/

structure Item where
  products : Nat
  freight : Nat
  discount : Nat

structure Document where
  /-- Model 65, the paper roll. -/
  consumer : Bool
  items : List Item
  products : Nat
  freight : Nat
  discount : Nat
  total : Nat
  payments : List Nat

def Document.printable (d : Document) : Bool :=
  1 ≤ d.items.length && 1 ≤ d.payments.length && d.payments.length ≤ 4 &&
    (d.items.map (·.products)).sum == d.products && (d.items.map (·.freight)).sum == d.freight &&
    (d.items.map (·.discount)).sum == d.discount && !(d.consumer && 0 < d.freight) &&
    d.products + d.freight == d.total + d.discount && d.payments.sum == d.total

@[rule "B-BR-FIS-274"]
theorem a_printed_document_adds_up_in_items_total_and_payments {d : Document} (h : d.printable = true) :
    (d.items.map (·.products)).sum = d.products ∧ (d.items.map (·.freight)).sum = d.freight ∧
      (d.items.map (·.discount)).sum = d.discount ∧ d.payments.sum = d.total ∧
      (d.total : Int) = d.products + d.freight - d.discount := by
  simp only [Document.printable, Bool.and_eq_true, beq_iff_eq, decide_eq_true_eq] at h
  obtain ⟨⟨⟨⟨⟨⟨-, products⟩, freight⟩, discount⟩, -⟩, total⟩, payments⟩ := h
  exact ⟨products, freight, discount, payments, by omega⟩

@[rule "B-BR-FIS-274"]
theorem one_to_four_payments_and_no_freight_on_model_65 {d : Document} (h : d.printable = true) :
    1 ≤ d.payments.length ∧ d.payments.length ≤ 4 ∧ (d.consumer = true → d.freight = 0) := by
  simp only [Document.printable, Bool.and_eq_true, decide_eq_true_eq, Bool.not_eq_true', Bool.and_eq_false_iff,
    decide_eq_false_iff_not] at h
  obtain ⟨⟨⟨⟨⟨⟨⟨⟨-, some'⟩, few⟩, -⟩, -⟩, -⟩, freight⟩, -⟩, -⟩ := h
  refine ⟨some', few, fun c => ?_⟩
  rcases freight with f | f
  · rw [c] at f; contradiction
  · omega

/-! ## Cases -/

def pagesJson (pages : List (List Placed)) : Json := toJson (pages.map fun p => p.map (·.1))

def pageCases : Array Json := Id.run do
  let mut out := #[]
  for costs in ([[], [4], [4, 4], [4, 4, 4], [10], [11], [4, 11], [10, 10, 10], [1, 9, 1, 9], [6, 5, 5, 6],
      [3, 3, 3, 3, 3, 3, 3],
      [10, 1, 10], [0, 0, 10, 0]] : List (List Nat)) do
    for first in ([0, 4, 10, 20] : List Nat) do
      for tail in ([0, 2, 3, 10] : List Nat) do
        let answer := match paginate costs first 10 tail with
          | none => Json.str "unavailable"
          | some pages => pagesJson pages
        out := out.push <| vector (Json.mkObj [("costs", toJson costs), ("first", first), ("rest", (10 : Nat)),
          ("tail", tail)]) answer
  return out

def wrapCases : Array Json := Id.run do
  let mut out := #[]
  for words in ([[0], [1], [5], [6], [10], [11], [2, 2], [3, 3], [2, 10], [7, 3], [7, 2], [0, 5], [5, 0], [1, 1, 1, 1],
      [12, 1, 6],
      [4, 0, 0, 3]] : List (List Nat)) do
    for columns in ([1, 5, 6, 12] : List Nat) do
      out := out.push <| vector (Json.mkObj [("words", toJson words),
          ("columns", columns)]) (toJson (wrapped words columns))
  return out

def itemJson (i : Item) : Json := toJson [i.products, i.freight, i.discount]

def sumCases : Array Json := Id.run do
  let mut documents : List Document := []
  for consumer in [true, false] do
    for items in ([[⟨12345, 493, 636⟩, ⟨100, 4, 5⟩], [⟨12345, 0, 636⟩, ⟨100, 0, 0⟩], [⟨700, 0, 0⟩], [⟨700, 0, 700⟩],
        []] :
        List (List Item)) do
      let p := (items.map (·.products)).sum
      let f := (items.map (·.freight)).sum
      let d := (items.map (·.discount)).sum
      let t := p + f - d
      let right : Document := ⟨consumer, items, p, f, d, t, [t]⟩
      documents := documents ++ [right, { right with products := p + 1 }, { right with freight := f + 1 },
        { right with discount := d + 1 }, { right with total := t + 1 }, { right with payments := [t + 1] },
        { right with payments := [] }, { right with payments := [t, 0] }, { right with payments := [t, 0, 0, 0] },
        { right with payments := [t, 0, 0, 0, 0] }, { right with products := p + 1, total := t + 1, payments :=
            [t + 1] },
        { right with freight := f + 1, total := t + 1, payments := [t + 1] },
        { right with discount := d + 1, products := p + 1 }] ++
        -- Only the sum of the discounts is wrong here.
        (if 0 < t then [{ right with discount := d + 1, total := t - 1, payments := [t - 1] }] else [])
      if 0 < t then documents := documents ++ [{ right with payments := [1, t - 1] }, { right with payments := [1, t] }]
  return (documents.map fun d => vector (Json.mkObj [("consumer", d.consumer),
      ("items", Json.arr (d.items.map itemJson).toArray),
    ("products", d.products), ("freight", d.freight), ("discount", d.discount), ("total", d.total),
    ("payments", toJson d.payments)]) d.printable).toArray

def vectors : List Vectors := [
  ⟨"fis4/print-pages", ["B-BR-FIS-183"], pageCases⟩,
  ⟨"fis4/print-lines", ["B-BR-FIS-183"], wrapCases⟩,
  ⟨"fis4/print-sums", ["B-BR-FIS-274"], sumCases⟩]

end Abastevo.Fis4Print
