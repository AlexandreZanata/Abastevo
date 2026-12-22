package application

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

const (
	CategoryActive  = "ACTIVE"
	CategoryRetired = "RETIRED"

	CategoryCreate = "CREATE"
	CategoryRename = "RENAME"
	CategoryRetire = "RETIRE"

	// NoCategory takes the company category off an expense.
	NoCategory = "NONE"

	// MaxCategories bounds the active categories of a company, and how many of
	// the retired ones the panel reads.
	MaxCategories   = 100
	maxCategoryName = 60
)

// ErrCategoryName refuses a name that another active category has.
var ErrCategoryName = errors.New("expense: category name in use")

// CategoriesPolicy is the right to change the company settings. Whoever only
// reviews expenses chooses among the categories (EDR-445).
func CategoriesPolicy(write bool) access.Policy {
	policy := access.Policy{Permission: "org.settings.manage", Capability: "organizations", Effect: access.Read}
	if write {
		policy.Effect, policy.Fresh = access.ConfigurationWrite, true
	}
	return policy
}

// CompanyCategory is the last version of one category of the company. Category
// is the fixed one that it belongs to.
type CompanyCategory struct {
	ID        string `json:"category_id"`
	Version   int64  `json:"category_version"`
	Category  string `json:"category"`
	Name      string `json:"name"`
	State     string `json:"state"`
	ChangedAt string `json:"changed_at"`
}

// CategoryInput creates a category under a fixed one, or changes the version on
// screen of an existing one.
type CategoryInput struct {
	Command         string
	ID              string
	ExpectedVersion int64
	Category, Name  string
}

// CategoryName trims a name and joins repeated spaces. Text that looks like
// another name, with invisible characters or outside NFC, is refused.
func CategoryName(raw string) (string, error) {
	name := strings.Join(strings.Fields(raw), " ")
	if name == "" || !utf8.ValidString(raw) || utf8.RuneCountInString(name) > maxCategoryName || !norm.NFC.IsNormalString(name) ||
		strings.IndexFunc(raw, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0 {
		return "", review.ErrInvalid
	}
	return name, nil
}

// admitNew answers the first version of a new category.
func (in CategoryInput) admitNew() (CompanyCategory, error) {
	name, err := CategoryName(in.Name)
	if err != nil || in.ID != "" || in.ExpectedVersion != 0 || !slices.Contains(DirectCategories(), in.Category) {
		return CompanyCategory{}, review.ErrInvalid
	}
	return CompanyCategory{Version: 1, Category: in.Category, Name: name, State: CategoryActive}, nil
}

// Next answers the version that the command stores after last, which is empty
// for a new category (B-BR-EMP-810, 811).
func (in CategoryInput) Next(last CompanyCategory) (CompanyCategory, error) {
	if in.Command == CategoryCreate {
		return in.admitNew()
	}
	next := last
	next.Version++
	switch {
	case in.Category != "" || in.ExpectedVersion < 1:
		return CompanyCategory{}, review.ErrInvalid
	case in.Command == CategoryRetire && in.Name == "":
		next.State = CategoryRetired
	case in.Command == CategoryRename:
		name, err := CategoryName(in.Name)
		if err != nil {
			return CompanyCategory{}, err
		}
		next.Name = name
	default:
		return CompanyCategory{}, review.ErrInvalid
	}
	if last.Version != in.ExpectedVersion {
		return CompanyCategory{}, review.ErrConflict
	}
	if last.State != CategoryActive || in.Command == CategoryRename && next.Name == last.Name {
		return CompanyCategory{}, review.ErrInvalid
	}
	return next, nil
}

// CategoryChoice is one version of the company category of an expense. Name is
// the one that the category had when it was chosen. A removal has neither.
type CategoryChoice struct {
	Revision   int64  `json:"choice_revision"`
	Category   string `json:"category"`
	ID         string `json:"category_id,omitempty"`
	Version    int64  `json:"category_version,omitempty"`
	Name       string `json:"name,omitempty"`
	RecordedAt string `json:"recorded_at"`
	InEffect   bool   `json:"in_effect"`
	sequence   int64
}

// NewCategoryChoice keeps the review entry that was on screen.
func NewCategoryChoice(sequence int64, c CategoryChoice) CategoryChoice {
	c.sequence = sequence
	return c
}

type CategoryOption struct {
	ID      string `json:"category_id"`
	Version int64  `json:"category_version"`
	Name    string `json:"name"`
}

// CategoryView is what the reviewer sees. Category is the fixed one, which every
// figure keeps using. Options are the active ones under it.
type CategoryView struct {
	ExpenseID string           `json:"expense_id"`
	Sequence  int64            `json:"sequence"`
	Category  string           `json:"category"`
	Revision  int64            `json:"choice_revision"`
	Choices   []CategoryChoice `json:"choices"`
	Options   []CategoryOption `json:"options"`
}

// ChoiceInput names the review entry and the choice on screen, 0 when nobody
// chose yet.
type ChoiceInput struct {
	ExpectedSequence, ExpectedRevision int64
	CategoryID                         string
	CategoryVersion                    int64
}

type CategoryService interface {
	ListCategories(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member string) ([]CompanyCategory, error)
	SaveCategory(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, operation string, input CategoryInput) (id string, version int64, replayed bool, err error)
	ReadCategory(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, id string) (CategoryView, error)
	ChooseCategory(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, id, operation string, input ChoiceInput) (revision int64, replayed bool, err error)
}

// ViewCategory marks the choice in effect: the last one, while the expense kept
// the fixed category that it had then. An expense sent again under another one
// ends it for good, even if the first one returns later (B-BR-EMP-813).
func ViewCategory(id string, history []ReviewEntry, choices []CategoryChoice) CategoryView {
	head := history[len(history)-1]
	view := CategoryView{ExpenseID: id, Sequence: head.Sequence, Category: head.Category, Choices: choices, Options: []CategoryOption{}}
	if len(choices) == 0 {
		return view
	}
	last := &choices[len(choices)-1]
	view.Revision = last.Revision
	last.InEffect = last.ID != "" && !slices.ContainsFunc(history, func(e ReviewEntry) bool { return e.Sequence > last.sequence && e.Category != last.Category })
	return view
}

func (v CategoryView) inEffect() CategoryChoice {
	if n := len(v.Choices); n > 0 && v.Choices[n-1].InEffect {
		return v.Choices[n-1]
	}
	return CategoryChoice{}
}

// Admit answers the next choice. wanted is the last version of the category
// asked for, empty when it is not one of the company (B-BR-EMP-812).
func (v CategoryView) Admit(in ChoiceInput, wanted CompanyCategory) (CategoryChoice, error) {
	remove := in.CategoryID == NoCategory
	if remove != (in.CategoryVersion == 0) || in.CategoryVersion < 0 || !remove && !audit.ValidID(in.CategoryID) {
		return CategoryChoice{}, review.ErrInvalid
	}
	current := v.inEffect()
	if in.ExpectedSequence != v.Sequence || in.ExpectedRevision != v.Revision || remove && current.ID == "" {
		return CategoryChoice{}, review.ErrConflict
	}
	next := CategoryChoice{Revision: v.Revision + 1, Category: v.Category}
	if remove {
		return next, nil
	}
	switch {
	case wanted.ID == "" || wanted.Category != v.Category:
		return CategoryChoice{}, review.ErrInvalid
	case wanted.Version != in.CategoryVersion:
		return CategoryChoice{}, review.ErrConflict
	case wanted.State != CategoryActive || current.ID == wanted.ID && current.Version == wanted.Version:
		return CategoryChoice{}, review.ErrInvalid
	}
	next.ID, next.Version, next.Name = wanted.ID, wanted.Version, wanted.Name
	return next, nil
}
