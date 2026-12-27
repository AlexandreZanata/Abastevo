# Abastevo visual identity

B-BR-VISUAL-01. Search the local library before designing any UI. Reuse an
existing component and its theme when it fits. A new named visual definition
must be registered together with its working source in the same change.
Each identity has a permanent serial. Renames and moves keep the serial.
Removal retires it forever. Its example must be extractable offline from the
current implementation. Quick verification compares both directions.

## Start here

From the repository root, use Git and Python 3.10+ with the standard library.
Nothing is downloaded or published. The [catalog](catalog.tsv) is the
permanent serial register. Use `find` for its current view. Searches match
all terms, case-insensitively, across platform, kind, name and source path.

```sh
python3 scripts/visual_library find android compose card
python3 scripts/visual_library find ios swiftui card
python3 scripts/visual_library find renderer portal
python3 scripts/visual_library find token accent
python3 scripts/visual_library show AV-001329
python3 scripts/visual_library examples AV-001329
python3 scripts/visual_library examples
```

`show` sends code to stdout and its serial, name and source location to
stderr. `examples SERIAL` writes an individual source file, for instance
`build/visual-library/android/compose/AV-001329.kt`. Omit the serial to
generate the complete library. The examples are extracted from working
sources, including local edits. Git stores those sources once. Files under
`build/` are disposable and may be stale after a removal. Use `find` for
active identifiers and regenerate before reading files.

[examples.py](examples.py) is a runnable consumer. It reads any selection
of serials and assembles the actual examples into Markdown for a review.

```sh
python3 docs/visual-library/examples.py AV-001329 AV-005069
```

### Reuse guide

| Surface | Start with | Look for |
|---|---|---|
| Android shell | `AV-001319` AnpScaffold, `AV-001321` AnpTopAppBar | Navigation, insets, header actions |
| Android UI | `AV-001329` FuelPriceCard, `AV-001325` EmptyState, `AV-001342` LoadingState | Data, absence and progress |
| Android theme | `AV-002173` AnpContainerDefaults, `AV-002184` AbastevoSpacing | Outlines, surfaces and layout rhythm |
| Map | `AV-002110` MapHost, `AV-010452` arrow | Engine integration and navigation artwork |
| iPhone | `AV-005069` EnergiaCard, `AV-005064` AbastevoButtonStyle, `AV-005066` AbastevoMark | Native cards, actions and brand |
| Public site | `AV-009514` siteHeader, `AV-009327` card, `AV-009286` home page | Shared chrome, reading and static HTML |
| Shared web panels | `AV-009509` portalBar, `AV-009511` portalNav | Menu and accessible navigation |
| Companies | `AV-004048` controls, `AV-003804` mountAdvances | Form builders and a panel using them |
| Administration | `AV-000848` bindAccounts | Account panel and nested renderers |
| API portal | `AV-004400` layout | Static developer page shell |
| Public Go portal | `AV-010408` head, `AV-010418` station | Shared head and complete station template |

Open a definition and search its call sites with `git grep`. Reuse the public
API or a shared parent when the part is private. Check the [Android design
system](../android/design-system.md), [container rules](../android/ui-containers.md)
and [iOS parity](../ios/parity.md) before introducing a new design. Keep
localization, loading and error states, accessibility, theme behavior and
the owning platform tests. A snippet retains project dependencies and can
require its enclosing type, imports, resources or a template context.

## Keep the register current

1. Give new UI a named declaration, selector, template or resource. Search
   first for a suitable existing component. Keep usage sites under the
   owning definition.
2. Run `python3 scripts/visual_library pending`. It lists missing keys and
   removed serials and returns nonzero for drift. Use `sync` to append new
   definitions. It never guesses that two similar components are the same.
3. For moves or renames copy the exact missing key from `pending`. For a
   removal use `--retire`. Supply every affected serial in the same invocation.
   These illustrative arguments refer to a hypothetical change.

```sh
python3 scripts/visual_library sync \
  --move 'AV-123456=app/src/main/kotlin/Price.kt::compose::PriceBanner' \
  --retire AV-123457
```

4. Review the appended rows and examples. Commit the sources and register
   together. Keep historical rows unchanged. Changes to a body or line
   number require no register rewrite.
5. A row is permanent once it is on `main`. Until then a branch can register
   its own additions again. When another branch registered first, take the
   register of the base during the merge and rerun `sync`, repeating the
   `--move` and `--retire` arguments of the branch. Do this before
   publishing references to the serials, because the additions get new ones.

```sh
git merge origin/main
git checkout origin/main -- docs/visual-library/catalog.tsv
python3 scripts/visual_library sync
```

6. Run the following checks. The repository part of Quick verification
   runs both on every change. The visual check compares the register with
   the merge base with `origin/main`. On `main` itself it also compares with
   the previous commit, and without `origin/main` only with that one. It
   replays all events, rediscovers sources and requires one nonempty,
   uniquely addressable example per active serial.

```sh
python3 -B -m unittest discover -s scripts/visual_library -p 'test_*.py'
python3 -B scripts/visual_library check
```

## Definition boundaries

The [detectors](../../scripts/visual_library/discover.py) read tracked and
non-ignored new product files. Tests, fixtures, dependencies and build
outputs are excluded. Identity is the source path, kind and qualified name.
Overloads and repeated CSS overrides under the same identity share one
serial and one example containing their fragments.

- Android and maps cover Compose declarations, previews, getters, named
  composable slots, custom Views, theme objects, tokens, XML layouts,
  colors, styles, drawables, menus, animations, fonts and map resources.
  Each map symbol is indexed once across density and night variants. Each
  atlas also has its own entry. Members in different Kotlin classes or
  objects use their enclosing type to distinguish the same member name.
- iOS covers SwiftUI types and extensions, styles, view parts and builders
  returning views, theme colors and fonts, interface files and asset sets.
  A view owns its body. Static vector variants remain separately addressable.
- Landing, companies, administration and developer sites cover static
  pages, HTML IDs and landmarks, browser renderers, JSX tags, direct DOM
  creation assignments, DOM classes, shared
  portal icons, named markup fragments, CSS selectors and custom properties.
  The portal includes Go template definitions and stylesheet rules.
- Text sources provide live implementation fragments. Binary artwork,
  fonts and compiled map assets provide generated load references. Check
  deployment paths and supply localized alternative text at actual use sites.

The [declaration scanner](../../scripts/visual_library/declarations.py) is a
source inventory. Anonymous inline elements belong to their parent. A new
framework, source root, alias, dynamically assembled tag or unfamiliar
syntax can escape static detection. Add a failing fixture and extend the
detector in the same change. The register tests membership and provenance.
Use platform builds, previews and device or browser checks to validate
rendering and interactions. Existing parity and tutorial checks still apply.
