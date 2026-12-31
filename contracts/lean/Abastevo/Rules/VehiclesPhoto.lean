import Abastevo.Kernel.Contract

/-! The report of a driver photo and the square that its owner keeps (`docs/product/community/public-drivers.md`,
B-BR-DRIVER-PHOTO-02 and -05). Times are in milliseconds. -/

namespace Abastevo.VehiclesPhoto

open Lean

def reasons : List String :=
  ["SEXUAL", "VIOLENCE", "HATE", "HARASSMENT", "IMPERSONATION", "ILLEGAL", "SPAM", "OTHER"]

def day : Nat := 86400000
def quota : Nat := 10

/-- `ReportRetryAfter`: the seconds to wait with `recent` reports in the last day, the oldest of them `age` ago. -/
def wait (recent age : Nat) : Nat := if recent < quota then 0 else max 1 ((day - age + 999) / 1000)

/-- What the account sent: the times that were accepted, the newest first, and the next one asks at `now`. -/
def recent (now : Nat) (sent : List Nat) : List Nat := sent.filter (now < · + day)

def send (sent : List Nat) (now : Nat) : List Nat := if (recent now sent).length < quota then now :: sent else sent

theorem filter_shorter (sent : List Nat) (p q : Nat → Bool) (h : ∀ x, p x = true → q x = true) :
    (sent.filter p).length ≤ (sent.filter q).length := by
  induction sent with
  | nil => simp
  | cons x xs ih =>
    cases a : p x with
    | true => simp [a, h x a, ih]
    | false => cases b : q x <;> simp [a, b] <;> omega

/-- However many reports an account asks for, and at whatever times, the day before any later instant never holds more
than ten of those that were accepted. -/
@[rule "B-BR-DRIVER-PHOTO-02"]
theorem no_day_holds_more_than_ten_reports (asked : List Nat) (now : Nat) (passed : ∀ t ∈ asked, t ≤ now) :
    (recent now (asked.foldl send [])).length ≤ quota := by
  have step : ∀ (asked sent : List Nat), (∀ t ∈ asked, t ≤ now) → (∀ t ∈ sent, t ≤ now) →
      (∀ n, (∀ t ∈ sent, t ≤ n) → (recent n sent).length ≤ quota) →
      (recent now (asked.foldl send sent)).length ≤ quota := by
    intro asked
    induction asked with
    | nil => intro sent _ s h; exact h now s
    | cons a rest ih =>
      intro sent p s h
      rw [List.foldl_cons]
      have later : ∀ t ∈ rest, t ≤ now := fun t m => p t (by simp [m])
      unfold send
      split
      · rename_i free
        refine ih _ later (fun t m => ?_) (fun n after => ?_)
        · rcases List.mem_cons.1 m with e | e
          · exact e ▸ p a (by simp)
          · exact s t e
        · have here := after a (by simp)
          have fewer : (recent n sent).length ≤ (recent a sent).length := by
            apply filter_shorter; intro x k; simp only [decide_eq_true_eq] at *; omega
          unfold recent at *
          rw [List.filter_cons]; split
          · simp only [List.length_cons]; omega
          · omega
      · exact ih _ later s h
  exact step asked [] passed (by simp) (by intro n _; simp [recent])

/-- The wait that the answer names is enough and is not one second too long. -/
@[rule "B-BR-DRIVER-PHOTO-02"]
theorem the_wait_is_enough_and_not_longer (n age : Nat) (full : quota ≤ n) (young : age < day) :
    day ≤ age + 1000 * wait n age ∧ age + 1000 * (wait n age - 1) < day := by
  have no : ¬ n < quota := by omega
  unfold wait; rw [ite_eq_right no]; unfold day at *; omega

/-! ### The square that the owner keeps (B-BR-DRIVER-PHOTO-05)

Zoom and place are counted in 1/128, so that every number of the rule is whole: 128 is 1×, 512 is 4×, and a place goes
from -128 (the left or the top edge) to 128. `m` is the shorter side of the image. -/

/-- `maxZoom`: 4×, or less when the square would hold fewer than 128 pixels a side. -/
def widest (m : Nat) : Nat := max 128 (min 512 m)

/-- `zoomTo`: the zoom that is kept when a gesture asks for `asked`. -/
def zoomTo (asked : Int) (m : Nat) : Nat := (max 128 (min (widest m : Int) asked)).toNat

/-- `pixels`: the side of the square. A half goes up. -/
def side (zoom m : Nat) : Nat :=
  let z := min zoom (widest m)
  max 1 (min m ((256 * m + z) / (2 * z)))

/-- `pixels`: where the square begins, with `free` pixels of the image outside it. -/
def corner (place : Int) (free : Nat) : Nat := min free (((free : Int) * (128 + place) + 128) / 256).toNat

@[rule "B-BR-DRIVER-PHOTO-05"]
theorem the_zoom_goes_from_one_to_four (asked : Int) (m : Nat) : 128 ≤ zoomTo asked m ∧ zoomTo asked m ≤ 512 := by
  unfold zoomTo widest; omega

/-- Zoom stops before the square holds fewer than 128 pixels of the image a side. An image that is smaller than that is
kept whole. This also holds for a zoom that was chosen on another, larger image. -/
@[rule "B-BR-DRIVER-PHOTO-05"]
theorem the_square_keeps_128_pixels (zoom m : Nat) (chosen : 128 ≤ zoom) (image : 0 < m) :
    (128 ≤ m → 128 ≤ side zoom m) ∧ (m < 128 → side zoom m = m) := by
  constructor
  · intro big
    have part : 128 ≤ (256 * m + min zoom (widest m)) / (2 * min zoom (widest m)) := by
      rw [Nat.le_div_iff_mul_le (by unfold widest; omega)]; unfold widest; omega
    unfold side; dsimp only; omega
  · intro small
    have z : min zoom (widest m) = 128 := by unfold widest; omega
    unfold side; rw [z]; dsimp only; omega

/-- The square never leaves the image, whatever the zoom and the place. -/
@[rule "B-BR-DRIVER-PHOTO-05"]
theorem the_square_stays_inside_the_image (zoom w h : Nat) (x y : Int) (image : 0 < min w h) :
    corner x (w - side zoom (min w h)) + side zoom (min w h) ≤ w ∧
    corner y (h - side zoom (min w h)) + side zoom (min w h) ≤ h := by
  have fits : side zoom (min w h) ≤ min w h := by unfold side; dsimp only; omega
  unfold corner; omega

/-- Dragging reaches both edges at every zoom, and the first frame is in the middle. -/
@[rule "B-BR-DRIVER-PHOTO-05"]
theorem dragging_reaches_both_edges (free : Nat) :
    corner (-128) free = 0 ∧ corner 128 free = free ∧ corner 0 free = (free + 1) / 2 := by unfold corner; omega

def cropCases : Array Json :=
  let images := [(800, 600), (600, 900), (300, 301), (200, 128), (100, 90), (129, 500), (400, 256), (2048, 1536),
    (513, 512), (1, 5), (4096, 3000)]
  let one (image : Nat × Nat) (zoom : Nat) (asked : Option Int) (x y : Int) :=
    let (w, h) := image
    let z := (asked.map (zoomTo · (min w h))).getD zoom
    let s := side z (min w h)
    vector (Json.mkObj [("width", w), ("height", h), ("zoom", zoom), ("asked", toJson asked), ("x", toJson x),
        ("y", toJson y)])
      (Json.mkObj [("zoom", z), ("left", corner x (w - s)), ("top", corner y (h - s)), ("side", s)])
  (images.flatMap fun i =>
    ([-5, 0, 64, 128, 129, 192, 256, 511, 512, 513, 1280].flatMap fun (asked : Int) =>
      [((0 : Int), (0 : Int)), (128, -128), (-64, 37)].map fun (x, y) => one i 256 (some asked) x y) ++
    [128, 300, 512].map fun zoom => one i zoom none 11 (-128)).toArray

def cases : Array Json :=
  let one (reason : String) (n age : Nat) := vector
    (Json.mkObj [("reason", reason), ("recent", n), ("age", age)])
    (Json.mkObj [("known", reasons.contains reason), ("wait", wait n age)])
  let words := reasons ++ ["", "sexual", "OTHER ", "NUDITY", "PRIVATE_DATA", "INACCURATE"]
  let ages : List Nat := [0, 1, 999, 1000, 1001, 43200000, day - 1001, day - 1000, day - 999, day - 1, day, day + 5000]
  ((words.map fun w => one w 0 0) ++
    [0, 1, 9, 10, 11].flatMap fun n => ages.map fun a => one "OTHER" n a).toArray

def vectors : List Vectors := [
  ⟨"vehicles/photo-report", ["B-BR-DRIVER-PHOTO-02"], cases⟩,
  ⟨"vehicles/photo-crop", ["B-BR-DRIVER-PHOTO-05"], cropCases⟩]

end Abastevo.VehiclesPhoto
