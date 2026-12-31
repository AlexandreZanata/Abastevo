import Abastevo.Kernel.Contract

/-! Community safety: who can be named, reported and blocked (`docs/product/community/safety.md`). -/

namespace Abastevo.CommunitySafety

open Lean

/-! ### The content reference (B-BR-SAFE-01, B-BR-SAFE-02) -/

def kinds : List String := ["FORUM_POST", "FORUM_COMMENT", "STATION_COMMENT"]

def isHex (c : Char) : Bool := c.isDigit || ('a' ≤ c && c ≤ 'f') || ('A' ≤ c && c ≤ 'F')

def fits (position : Nat) (c : Char) : Bool := if [8, 13, 18, 23].contains position then c == '-' else isHex c

/-- `domain.ParseID`: 36 characters in the shape of a UUID, in lower case. -/
def canonical (id : String) : Option String :=
  if id.utf8ByteSize = 36 ∧ id.toList.zipIdx.all (fun p => fits p.2 p.1) = true then some id.toLower else none

abbrev Ref := String × String

/-- `domain.ParseContentRef`. -/
def ref (kind id : String) : Option Ref := if kinds.contains kind then (canonical id).map (kind, ·) else none

/-- Editorial posts, news, bulletins and charging observations never name a person. -/
@[rule "B-BR-SAFE-01"]
theorem only_text_written_by_accounts_can_be_named (kind id : String) (r : Ref) (h : ref kind id = some r) :
    r.1 = "FORUM_POST" ∨ r.1 = "FORUM_COMMENT" ∨ r.1 = "STATION_COMMENT" := by
  unfold ref at h
  split at h
  · next known =>
    simp only [Option.map_eq_some_iff] at h
    obtain ⟨_, _, rfl⟩ := h
    simpa [kinds] using known
  · simp at h

inductive Target | accepted | missing | own
  deriving DecidableEq, Repr

def Target.code : Target → String | accepted => "accepted" | missing => "missing" | own => "self-target"

/-- `domain.CheckTarget`: the author comes from the server, never from the client. -/
def target (actor author : String) : Target :=
  if author = "" then .missing else if author.toLower = actor.toLower then .own else .accepted

/-- Nobody reports or blocks their own content, however the identifier is written. -/
@[rule "B-BR-SAFE-02"]
theorem own_content_is_never_a_target (actor author : String) (same : author.toLower = actor.toLower) :
    target actor author ≠ .accepted := by
  by_cases none_ : author = ""
  · simp [target, none_]
  · simp [target, none_, same]

/-- Content without an author answers like missing content. -/
@[rule "B-BR-SAFE-02"]
theorem content_without_author_is_missing (actor : String) : target actor "" = .missing := by simp [target]

/-- Every author but the reader can be named: no badge and no plan gives immunity. -/
@[rule "B-BR-SAFE-01" "B-BR-SAFE-02"]
theorem everybody_else_can_be_named (actor author : String) (known : author ≠ "")
    (other : author.toLower ≠ actor.toLower) : target actor author = .accepted := by simp [target, known, other]

/-! ### Limits (B-BR-SAFE-04, B-BR-SAFE-05) -/

def reportsPerDay : Nat := 10
def activeBlocks : Nat := 500

/-- `domain.AdmitReport` and `domain.AdmitBlock`. -/
def admit (limit held : Nat) : Bool := decide (held < limit)

/-- What an account holds after any number of attempts, each decided on the count it finds. -/
def attempts (limit : Nat) : Nat → Nat → Nat
  | 0, held => held
  | n + 1, held => attempts limit n (if admit limit held then held + 1 else held)

theorem attempts_stay_in_the_limit (limit n held : Nat) (h : held ≤ limit) : attempts limit n held ≤ limit := by
  induction n generalizing held with
  | zero => exact h
  | succ n ih => exact ih _ (by unfold admit; split <;> simp_all <;> omega)

@[rule "B-BR-SAFE-04"]
theorem never_more_than_ten_reports_a_day (n : Nat) : attempts reportsPerDay n 0 ≤ 10 :=
  attempts_stay_in_the_limit _ _ _ (by decide)

@[rule "B-BR-SAFE-05"]
theorem never_more_than_five_hundred_blocks (n : Nat) : attempts activeBlocks n 0 ≤ 500 :=
  attempts_stay_in_the_limit _ _ _ (by decide)

/-! ### The private detail (B-BR-SAFE-04) -/

/-- Characters that change what a moderator sees without being seen. Those of the cases, not all of Unicode. -/
def isFormat (c : Char) : Bool := [0xAD, 0x200B, 0x200D, 0x202E, 0x2066, 0xFEFF].contains c.toNat
def isControl (c : Char) : Bool := decide (c.toNat < 0x20) || (decide (0x7F ≤ c.toNat) && decide (c.toNat ≤ 0x9F))
def isSpace (c : Char) : Bool := [0x20, 0x09, 0x0A, 0x0B, 0x0C, 0x0D, 0x85, 0xA0].contains c.toNat

def trim (text : List Char) : List Char := ((text.dropWhile isSpace).reverse.dropWhile isSpace).reverse

def allowed (c : Char) : Bool := !isFormat c && (!isControl c || c == '\n' || c == '\t')

/-- `domain.NormalizeDetail`: `none` is a refusal, an empty text is an absent detail. -/
def detail (raw : List Char) : Option (List Char) :=
  let clean := trim raw
  if clean.length ≤ 200 ∧ clean.all allowed = true then some clean else none

/-- A long detail is refused, never cut in silence. -/
@[rule "B-BR-SAFE-04"]
theorem detail_is_kept_whole_or_refused (raw kept : List Char) (h : detail raw = some kept) :
    kept = trim raw ∧ kept.length ≤ 200 ∧ ∀ c ∈ kept, isFormat c = false := by
  simp only [detail] at h
  split at h
  · next ok =>
    cases h
    refine ⟨rfl, ok.1, fun c member => ?_⟩
    have := List.all_eq_true.mp ok.2 c member
    simp only [allowed, Bool.and_eq_true, Bool.not_eq_true'] at this
    exact this.1
  · simp at h

/-! ### The case of a reported person (B-BR-SAFE-04) -/

inductive Action | review | invalidate | block | resolve | dismiss
  deriving DecidableEq, Repr

namespace Action
def all : List Action := [.review, .invalidate, .block, .resolve, .dismiss]
def code : Action → String
  | review => "REVIEW" | invalidate => "INVALIDATE" | block => "BLOCK" | resolve => "RESOLVE" | dismiss => "DISMISS"
end Action

inductive Case | open_ | inReview | resolved | rejected
  deriving DecidableEq, Repr

namespace Case
def all : List Case := [.open_, .inReview, .resolved, .rejected]
def code : Case → String
  | open_ => "OPEN" | inReview => "IN_REVIEW" | resolved => "RESOLVED" | rejected => "REJECTED"
def closed (c : Case) : Bool := c = .resolved || c = .rejected
end Case

/-- `domain.AllowedForTarget` for `COMMUNITY_ACCOUNT` and then `domain.NextStatus`. -/
def act (a : Action) (c : Case) : Option Case :=
  match a, c with
  | .invalidate, _ | .block, _ => none
  | .review, .open_ => some .inReview
  | .resolve, .open_ | .resolve, .inReview => some .resolved
  | .dismiss, .open_ | .dismiss, .inReview => some .rejected
  | _, _ => none

/-- A report about a person never blocks the account or removes a fact by itself. -/
@[rule "B-BR-SAFE-04"]
theorem case_about_a_person_only_triages_and_closes (a : Action) (c d : Case) (h : act a c = some d) :
    a = .review ∨ a = .resolve ∨ a = .dismiss := by cases a <;> cases c <;> simp_all [act]

@[rule "B-BR-SAFE-04"]
theorem closed_case_stays_closed (a : Action) (c : Case) (h : c.closed = true) : act a c = none := by
  cases a <;> cases c <;> simp_all [act, Case.closed]

/-! ### Hidden content (B-BR-SAFE-06) -/

def firstSeen : List Ref → List Ref → List Ref
  | _, [] => []
  | seen, r :: rest => if seen.contains r then firstSeen seen rest else r :: firstSeen (r :: seen) rest

/-- `domain.ParseHiddenQuery`: all references or none, each one once. -/
def query (raw : List Ref) : Option (List Ref) :=
  if raw.length = 0 ∨ 100 < raw.length then none
  else (raw.mapM fun r => ref r.1 r.2).map (firstSeen [])

theorem firstSeen_spec (rest seen : List Ref) :
    (firstSeen seen rest).Nodup ∧ (firstSeen seen rest).length ≤ rest.length ∧
      ∀ r ∈ firstSeen seen rest, r ∈ rest ∧ r ∉ seen := by
  induction rest generalizing seen with
  | nil => simp [firstSeen]
  | cons r rest ih =>
    by_cases known : r ∈ seen
    · obtain ⟨a, b, c⟩ := ih seen
      simp only [firstSeen, List.contains_iff_mem, known, ite_true]
      exact ⟨a, Nat.le_succ_of_le b, fun x hx => ⟨List.mem_cons_of_mem _ (c x hx).1, (c x hx).2⟩⟩
    · obtain ⟨a, b, c⟩ := ih (r :: seen)
      simp only [firstSeen, List.contains_iff_mem, known, ite_false]
      refine ⟨List.nodup_cons.mpr ⟨fun h => (c r h).2 (List.mem_cons_self ..), a⟩, Nat.succ_le_succ b, ?_⟩
      intro x hx
      rcases List.mem_cons.mp hx with rfl | hx
      · exact ⟨List.mem_cons_self .., known⟩
      · exact ⟨List.mem_cons_of_mem _ (c x hx).1, fun h => (c x hx).2 (List.mem_cons_of_mem _ h)⟩

theorem mapM_length (f : Ref → Option Ref) (raw out : List Ref) (h : raw.mapM f = some out) :
    out.length = raw.length := by
  induction raw generalizing out with
  | nil => simp at h; simp [h]
  | cons r rest ih =>
    simp only [List.mapM_cons, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def,
      Option.some.injEq] at h
    obtain ⟨_, _, tail, found, rfl⟩ := h
    simp [ih tail found]

/-- One question asks about 1 to 100 references and never about the same one twice. -/
@[rule "B-BR-SAFE-06"]
theorem question_is_bounded_and_without_repeats (raw asked : List Ref) (h : query raw = some asked) :
    1 ≤ raw.length ∧ asked.length ≤ 100 ∧ asked.Nodup := by
  unfold query at h
  split at h
  · simp at h
  · next size =>
    simp only [Option.map_eq_some_iff] at h
    obtain ⟨all, found, rfl⟩ := h
    have same := mapM_length _ _ _ found
    have ⟨unique, less, _⟩ := firstSeen_spec all []
    exact ⟨by omega, by omega, unique⟩

/-- `domain.HiddenSubset`. `author` is what the server resolved: `none` for an unknown reference. -/
def hidden (author : Nat → Option Nat) (blocked refs : List Nat) : List Nat :=
  refs.filter fun r => match author r with | some a => blocked.contains a | none => false

/-- The answer has only references of the question, in their order. -/
@[rule "B-BR-SAFE-06"]
theorem answer_is_a_part_of_the_question (author : Nat → Option Nat) (blocked refs : List Nat) :
    (hidden author blocked refs).Sublist refs := List.filter_sublist

/-- A reference is hidden when, and only when, this account blocked its author. -/
@[rule "B-BR-SAFE-05" "B-BR-SAFE-06"]
theorem hidden_exactly_when_the_author_is_blocked (author : Nat → Option Nat) (blocked refs : List Nat) (r : Nat) :
    r ∈ hidden author blocked refs ↔ r ∈ refs ∧ ∃ a, author r = some a ∧ a ∈ blocked := by
  simp only [hidden, List.mem_filter]
  cases h : author r <;> simp

/-- Unknown references are ignored. -/
@[rule "B-BR-SAFE-06"]
theorem unknown_reference_is_never_hidden (author : Nat → Option Nat) (blocked refs : List Nat) (r : Nat)
    (h : author r = none) : r ∉ hidden author blocked refs := by
  simp [hidden_exactly_when_the_author_is_blocked, h]

/-- After the removal of a block the next answer shows that author again and still hides the others. -/
@[rule "B-BR-SAFE-07"]
theorem removed_block_shows_the_author_again (author : Nat → Option Nat) (blocked refs : List Nat) (r a b : Nat)
    (by_ : author r = some a) :
    r ∈ hidden author (blocked.filter (· != b)) refs ↔ r ∈ hidden author blocked refs ∧ a ≠ b := by
  simp only [hidden_exactly_when_the_author_is_blocked, by_, List.mem_filter, bne_iff_ne]
  constructor
  · rintro ⟨asked, x, same, kept, other⟩; cases same; exact ⟨⟨asked, _, rfl, kept⟩, other⟩
  · rintro ⟨⟨asked, x, same, kept⟩, other⟩; cases same; exact ⟨asked, _, rfl, kept, other⟩

/-! ### The label of a block (B-BR-SAFE-07) -/

def isGap (c : Char) : Bool := isSpace c || isControl c || isFormat c

/-- Words with one space between them. `open_` says that a word came before. -/
def oneLine (gap : Char → Bool) : Bool → List Char → List Char
  | _, [] => []
  | open_, c :: rest =>
    if gap c then
      match rest with
      | d :: _ => if open_ && !gap d then ' ' :: oneLine gap open_ rest else oneLine gap open_ rest
      | [] => []
    else c :: oneLine gap true rest

/-- `domain.BlockLabel`. -/
def label (alias_ : List Char) : List Char := (oneLine isGap false alias_).take 64

theorem oneLine_is_clean (gap : Char → Bool) (text : List Char) (open_ : Bool) :
    ∀ c ∈ oneLine gap open_ text, c = ' ' ∨ gap c = false := by
  induction text generalizing open_ with
  | nil => simp [oneLine]
  | cons c rest ih =>
    intro d hd
    unfold oneLine at hd
    split at hd
    · split at hd
      · split at hd
        · rcases List.mem_cons.mp hd with rfl | hd
          · exact Or.inl rfl
          · exact ih _ d hd
        · exact ih _ d hd
      · simp at hd
    · next plain =>
      rcases List.mem_cons.mp hd with rfl | hd
      · exact Or.inr (by simpa using plain)
      · exact ih _ d hd

/-- The label is one short line: no line break and no invisible character reaches the list. -/
@[rule "B-BR-SAFE-07"]
theorem label_is_one_short_line (alias_ : List Char) :
    (label alias_).length ≤ 64 ∧ ∀ c ∈ label alias_, c = ' ' ∨ isGap c = false :=
  ⟨by simp only [label, List.length_take]; omega,
   fun c h => oneLine_is_clean _ _ _ c (List.mem_of_mem_take h)⟩

/-! ### Cases for the code -/

def one : String := "0a1b2c3d-1111-4222-8333-0123456789ab"
def shout : String := "0A1B2C3D-1111-4222-8333-0123456789AB"
def two : String := "0a1b2c3d-1111-4222-8333-0123456789ac"

def refJson (r : Ref) : Json := Json.mkObj [("kind", r.1), ("id", r.2)]
def listJson (refs : List Ref) : Json := Json.arr (refs.map refJson).toArray

def refCases : Array Json :=
  let ids := [one, shout, two, "", "0a1b2c3d-1111-4222-8333-0123456789a", one ++ "b", one.replace "-" "a",
    "0a1b2c3d11111-4222-8333-0123456789ab", "ga1b2c3d-1111-4222-8333-0123456789ab", " " ++ one,
    "0a1b2c3d-1111-4222-8333-0123456789é"]
  let names := kinds ++ ["EDITORIAL", "NEWS", "BULLETIN", "CHARGING_OBSERVATION", "OFFICIAL_PRICE", "forum_post", ""]
  (names.flatMap fun (kind : String) => ids.map fun (id : String) =>
    vector (Json.mkObj [("kind", kind), ("id", id)])
      (match ref kind id with | some r => listJson [r] | none => listJson [])).toArray

def targetCases : Array Json :=
  ([one, shout, two].flatMap fun (actor : String) => ["", one, shout, two].map fun (author : String) =>
    vector (Json.mkObj [("actor", actor), ("author", author)]) (target actor author).code).toArray

def admitCases : Array Json :=
  ([0, 1, 9, 10, 11, 49, 50, 499, 500, 501, 5000].map fun (held : Nat) =>
    vector (Json.mkObj [("held", held)])
      (Json.mkObj [("report", admit reportsPerDay held), ("block", admit activeBlocks held)])).toArray

def text (s : List Char) : String := String.ofList s
def many (n : Nat) (c : Char) : List Char := List.replicate n c
def code (n : Nat) : Char := Char.ofNat n

def detailTexts : List (List Char) :=
  [ [], [' '], ['\n', '\t', ' '], "plain text".toList, "  kept  inside  ".toList, "two\nlines\tand a tab".toList,
    many 199 'x', many 200 'x', many 201 'x', ' ' :: many 200 'x' ++ ['\n'], many 200 '你', many 201 '你',
    many 199 '⛽' ++ ['a'], many 200 '⛽' ++ ['a'],
    ['a', code 0, 'b'], ['a', code 7, 'b'], ['a', code 0x0D, '\n', 'b'], ['a', code 0x0D], ['a', code 0x7F, 'b'] ]
    ++ [0xAD, 0x200B, 0x200D, 0x202E, 0x2066, 0xFEFF].map fun n => ['a', code n, 'b']

def detailCases : Array Json :=
  (detailTexts.map fun raw => vector (Json.mkObj [("raw", text raw)]) (match detail raw with
    | some kept => Json.mkObj [("accepted", true), ("text", text kept)]
    | none => Json.mkObj [("accepted", false), ("text", "")])).toArray

def actionCases : Array Json :=
  (Action.all.flatMap fun a => Case.all.map fun c =>
    vector (Json.mkObj [("action", a.code), ("status", c.code)]) (((act a c).map Case.code).getD "")).toArray

def queryCases : Array Json :=
  let r (n : Nat) : Ref := (kinds[n % 3]!, "0a1b2c3d-1111-4222-8333-0123456789" ++
    String.ofList [(Nat.toDigits 16 (n / 16 % 16)).headD '0', (Nat.toDigits 16 (n % 16)).headD '0'])
  let bad : Ref := ("NEWS", one)
  let lists : List (List Ref) :=
    [ [], [r 1], [r 1, r 1], [r 2, r 1, r 2, r 3], [("FORUM_POST", shout), ("FORUM_POST", one), ("FORUM_COMMENT", one)],
      [bad], [r 1, bad, r 2], [r 1, ("FORUM_POST", "x")], (List.range 99).map r, (List.range 100).map r,
      (List.range 101).map r, List.replicate 100 (r 5), List.replicate 101 (r 5) ]
  (lists.map fun raw => vector (listJson raw) (match query raw with
    | some asked => Json.mkObj [("accepted", true), ("refs", listJson asked)]
    | none => Json.mkObj [("accepted", false), ("refs", listJson [])])).toArray

/-- Reference 0 has no author; 1 and 2 are of person 1, 3 of person 2, 4 of person 3. -/
def authorOf : Nat → Option Nat
  | 1 | 2 => some 1 | 3 => some 2 | 4 => some 3 | _ => none

def hiddenCases : Array Json :=
  (([[], [1], [2], [3], [1, 3], [1, 2, 3], [9]] : List (List Nat)).flatMap fun blocked =>
    ([[], [0], [1], [4, 3, 2, 1, 0], [0, 1, 2, 3, 4], [2, 7, 4]] : List (List Nat)).map fun refs =>
      vector (Json.mkObj [("blocked", toJson blocked), ("refs", toJson refs)])
        (toJson (hidden authorOf blocked refs))).toArray

def labelCases : Array Json :=
  let texts : List (List Char) :=
    [ [], [' ', ' '], "driver one".toList, "  driver \n\t one  ".toList, "a\nb".toList,
      many 63 'x', many 64 'x', many 65 'x',
      many 70 '你', many 63 'x' ++ [' ', 'y'], many 64 'x' ++ [' ', 'y'],
      ['a', code 0, 'b'], ['a', code 0x7F, code 0x9F, 'b'],
      [code 0x202E, 'a'], ['a', code 0x202E, 'b', code 0x200B], ['a', code 0xA0, 'b'], [code 0x0D, code 0x0A] ]
  (texts.map fun raw => vector (Json.mkObj [("alias", text raw)]) (text (label raw))).toArray

def vectors : List Vectors :=
  [ ⟨"community/safety-reference", ["B-BR-SAFE-01"], refCases⟩,
    ⟨"community/safety-target", ["B-BR-SAFE-01", "B-BR-SAFE-02"], targetCases⟩,
    ⟨"community/safety-limits", ["B-BR-SAFE-04", "B-BR-SAFE-05"], admitCases⟩,
    ⟨"community/safety-detail", ["B-BR-SAFE-04"], detailCases⟩,
    ⟨"community/safety-case", ["B-BR-SAFE-04"], actionCases⟩,
    ⟨"community/safety-question", ["B-BR-SAFE-06"], queryCases⟩,
    ⟨"community/safety-hidden", ["B-BR-SAFE-05", "B-BR-SAFE-06", "B-BR-SAFE-07"], hiddenCases⟩,
    ⟨"community/safety-label", ["B-BR-SAFE-07"], labelCases⟩ ]

end Abastevo.CommunitySafety
