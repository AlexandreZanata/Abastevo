import Abastevo.Kernel.Contract

/-! Forms: the app only hints, and the server decides (`docs/product/forms.md`). -/

namespace Abastevo.CommunityForms

open Lean

/-! ### The account key, checked on both sides (B-BR-FORM-01) -/

def alphabet : List Char := "abcdefghjkmnpqrstuvwxyz23456789".toList

/-- `account/domain.CanonicalKey`: a space, a dash and an underscore are for reading; letters lose their case. -/
def server (raw : List Char) : Option (List Char) :=
  let kept := raw.filter fun c => !" -_".toList.contains c
  if kept.all (fun c => c.isAlphanum) && decide (kept.length = 32) && (kept.map Char.toLower).all alphabet.contains
  then some (kept.map Char.toLower) else none

def blank (c : Char) : Bool := " \t\n\r".toList.contains c

/-- `AccountInput.isAccountKey`. -/
def app (raw : List Char) : Bool :=
  let kept := (raw.filter fun c => !(blank c || c == '-' || c == '_')).map Char.toLower
  decide (kept.length = 32) && kept.all alphabet.contains

/-- The app never stops a key that the server would take. -/
@[rule "B-BR-FORM-01"]
theorem the_app_is_never_stricter_than_the_server (raw key : List Char) (taken : server raw = some key) :
    app raw = true := by
  unfold server at taken
  simp only at taken
  split at taken
  · next ok =>
    simp only [Bool.and_eq_true, List.all_eq_true, decide_eq_true_eq] at ok
    have same : (raw.filter fun c => !(blank c || c == '-' || c == '_')) =
        raw.filter fun c => !" -_".toList.contains c := by
      apply List.filter_congr
      intro c member
      by_cases skipped : " -_".toList.contains c = true
      · have : c = ' ' ∨ c = '-' ∨ c = '_' := by simpa using skipped
        rcases this with rfl | rfl | rfl <;> decide
      · have plain := ok.1.1 c (List.mem_filter.mpr ⟨member, by simpa using skipped⟩)
        have : blank c = false ∧ (c == '-') = false ∧ (c == '_') = false := by
          refine ⟨?_, ?_, ?_⟩
          · cases h : blank c with
            | false => rfl
            | true =>
              have : c = ' ' ∨ c = '\t' ∨ c = '\n' ∨ c = '\r' := by simpa [blank] using h
              rcases this with rfl | rfl | rfl | rfl <;> exact absurd plain (by decide)
          · cases h : c == '-' with
            | false => rfl
            | true => rw [beq_iff_eq] at h; subst h; exact absurd plain (by decide)
          · cases h : c == '_' with
            | false => rfl
            | true => rw [beq_iff_eq] at h; subst h; exact absurd plain (by decide)
        rw [this.1, this.2.1, this.2.2]
        simp only [Bool.not_eq_true] at skipped
        rw [skipped]; rfl
    unfold app
    simp only [same, Bool.and_eq_true, List.all_eq_true, decide_eq_true_eq, List.length_map]
    exact ⟨ok.1.2, ok.2⟩
  · simp at taken

/-! ### Cases -/

def keyCases (accepts : List Char → Bool) : Array Json :=
  let key := "abcdefghjkmnpqrstuvwxyz23456789a"
  let short := key.dropEnd 1 |>.toString
  let names := [key, key.toUpper, " " ++ key ++ " ", "abcd-efgh-jkmn-pqrs-tuvw-xyz2-3456-789a",
    "abcd efgh_jkmn-pqrs tuvwxyz23456789a", key ++ "\n", "\t" ++ key, short, short ++ "2", key ++ "a", "", "-_ ",
    short ++ "i", short ++ "l", short ++ "o", short ++ "0", short ++ "1", short ++ "I", short ++ "é",
    short ++ "@", short ++ ".", "name@example.invalid", key ++ key]
  (names.map fun (raw : String) => vector (Json.mkObj [("raw", raw)]) (accepts raw.toList)).toArray

def vectors : List Vectors :=
  [ ⟨"community/form-key-app", ["B-BR-FORM-01"], keyCases app⟩,
    ⟨"community/form-key-server", ["B-BR-FORM-01"], keyCases fun raw => (server raw).isSome⟩ ]

end Abastevo.CommunityForms
