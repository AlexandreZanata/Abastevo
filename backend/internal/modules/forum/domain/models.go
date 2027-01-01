package domain

import (
	"net/url"
	"path"
	"strings"
	"time"
	"unicode/utf8"
)

// Category represents the primary forum taxonomy category.
type Category string

const (
	CategoryFuels         Category = "FUELS"
	CategoryElectric      Category = "ELECTRIC"
	CategoryTrafficRules  Category = "TRAFFIC_RULES"
	CategoryVehiclesTech  Category = "VEHICLES_TECH"
	CategoryRoadsMobility Category = "ROADS_MOBILITY"
	CategoryDriverEconomy Category = "DRIVER_ECONOMY"
	CategoryAbastevoData  Category = "ABASTEVO_DATA"
)

// ParseCategory validates and converts a string into a Category.
func ParseCategory(s string) (Category, error) {
	switch Category(s) {
	case CategoryFuels,
		CategoryElectric,
		CategoryTrafficRules,
		CategoryVehiclesTech,
		CategoryRoadsMobility,
		CategoryDriverEconomy,
		CategoryAbastevoData:
		return Category(s), nil
	default:
		return "", ErrInvalidCategory
	}
}

// PostKind represents the publication type.
type PostKind string

const (
	KindEditorial PostKind = "EDITORIAL"
	KindNews      PostKind = "NEWS"
	KindTopic     PostKind = "TOPIC"
	KindBulletin  PostKind = "BULLETIN"
)

// ParsePostKind validates and converts a string into a PostKind.
func ParsePostKind(s string) (PostKind, error) {
	switch PostKind(s) {
	case KindEditorial, KindNews, KindTopic, KindBulletin:
		return PostKind(s), nil
	default:
		return "", ErrInvalidPostKind
	}
}

// PublicationState represents the editorial and moderation lifecycle state.
type PublicationState string

const (
	StateDraft         PublicationState = "DRAFT"
	StatePendingReview PublicationState = "PENDING_REVIEW"
	StatePublished     PublicationState = "PUBLISHED"
	StateRejected      PublicationState = "REJECTED"
	StateRemoved       PublicationState = "REMOVED"
)

// ParsePublicationState validates and converts a string into a PublicationState.
func ParsePublicationState(s string) (PublicationState, error) {
	switch PublicationState(s) {
	case StateDraft, StatePendingReview, StatePublished, StateRejected, StateRemoved:
		return PublicationState(s), nil
	default:
		return "", ErrInvalidPublicationState
	}
}

// Visibility governs independent public visibility of a post.
type Visibility string

const (
	VisibilityVisible Visibility = "VISIBLE"
	VisibilityHidden  Visibility = "HIDDEN"
)

// RightsStatus represents the legal rights review status for external sources.
type RightsStatus string

const (
	RightsPending  RightsStatus = "PENDING"
	RightsApproved RightsStatus = "APPROVED"
	RightsDenied   RightsStatus = "DENIED"
)

// SourceKind represents the publisher origin classification.
type SourceKind string

const (
	SourceKindAbastevo   SourceKind = "ABASTEVO"
	SourceKindGovernment SourceKind = "GOVERNMENT"
	SourceKindPublisher  SourceKind = "PUBLISHER"
	SourceKindDataset    SourceKind = "DATASET"
)

// Source represents an approved or candidate publication source.
type Source struct {
	ID                 string
	Code               string
	Name               string
	Kind               SourceKind
	OriginURL          string
	FetchURL           string
	FetchFormat        string
	CollectionEnabled  bool
	PublicationEnabled bool
	RightsStatus       RightsStatus
	TitleAllowed       bool
	ExcerptAllowed     bool
	ImageAllowed       bool
	TermsURL           string
	TermsSHA256        string
	CheckedAt          *time.Time
	ReviewExpiresAt    *time.Time
	Attribution        string
}

// AllowsLink says whether a news address belongs to this source (B-BR-FOR-12):
// https on the usual port, the exact host and the path of the source or one
// below it, without userinfo or fragment.
func (s Source) AllowsLink(raw string) bool {
	link, err := url.Parse(raw)
	// A browser reads a backslash as a slash, so it could leave the path.
	if err != nil || strings.ContainsAny(raw, `#\`) {
		return false
	}
	origin, err := url.Parse(s.OriginURL)
	if err != nil || origin.Scheme != "https" || origin.Hostname() == "" {
		return false
	}
	if link.Scheme != "https" || link.User != nil || (link.Port() != "" && link.Port() != "443") ||
		!strings.EqualFold(link.Hostname(), origin.Hostname()) {
		return false
	}
	scope := strings.TrimSuffix(origin.Path, "/")
	return scope == "" || strings.HasPrefix(path.Clean(link.Path)+"/", scope+"/")
}

// Region describes coarse subject-matter geography.
type Region struct {
	UF               string
	MunicipalityIBGE *int
}

// SourceAttribution contains public source attribution fields.
type SourceAttribution struct {
	Name        string
	URL         string
	LicenseURL  *string
	Attribution string
}

// CategoryItem represents taxonomy category presentation.
type CategoryItem struct {
	Code        Category
	Name        string
	Description string
}

// CurrentTaxonomyVersion is the current normative taxonomy version.
const CurrentTaxonomyVersion = 1

// DefaultCategories returns the normative 7 forum taxonomy categories.
func DefaultCategories() []CategoryItem {
	return []CategoryItem{
		{
			Code:        CategoryFuels,
			Name:        "Combustíveis",
			Description: "Preços, tributação, composição e qualidade de combustíveis.",
		},
		{
			Code:        CategoryElectric,
			Name:        "Eletromobilidade",
			Description: "Recarga elétrica, conectores, tarifas e infraestrutura.",
		},
		{
			Code:        CategoryTrafficRules,
			Name:        "Legislação de Trânsito",
			Description: "Normas, sinalização, fiscalização e regulamentação.",
		},
		{
			Code:        CategoryVehiclesTech,
			Name:        "Veículos e Tecnologia",
			Description: "Manutenção, consumo, eficiência energética e mecânica.",
		},
		{
			Code:        CategoryRoadsMobility,
			Name:        "Rodovias e Mobilidade",
			Description: "Condições de estradas, pedágios, rotas e tráfego.",
		},
		{
			Code:        CategoryDriverEconomy,
			Name:        "Economia do Motorista",
			Description: "Gestão de custos, cálculo de autonomia e dicas financeiras.",
		},
		{
			Code:        CategoryAbastevoData,
			Name:        "Dados Abastevo",
			Description: "Transparência, estatísticas de mercado e análises agregadas.",
		},
	}
}

// Post is the aggregate root for forum publications.
type Post struct {
	ID                  string
	Kind                PostKind
	Category            Category
	Title               string
	Excerpt             string
	BodyText            string
	SourceID            string
	Source              *Source
	SourceAttribution   *SourceAttribution
	CanonicalURL        string
	ExternalID          string
	AuthorAccountID     string
	PublicAlias         *string
	SourcePublishedAt   *time.Time
	SourceUpdatedAt     *time.Time
	FirstPublishedAt    *time.Time
	LocalCreatedAt      time.Time
	LocalUpdatedAt      time.Time
	FirstPublicationSeq int64
	PublicationState    PublicationState
	Visibility          Visibility
	Revision            int
	CommentsEnabled     bool
	Correction          *string
	Region              *Region
	FuelProduct         *string
	StationID           *string
	LandingRoute        *string `json:"landing_route,omitempty"`
	RightsSnapshot      *string
	LikeCount           int64
	DislikeCount        int64
	BulletinKey         *string
	BulletinGroupKey    *string
	BulletinProvenance  *BulletinProvenance
	SupersedesPostID    *string
}

// CanTransition validates whether a publication state transition is allowed.
func CanTransition(from, to PublicationState) bool {
	if from == StateRemoved {
		return false // Terminal state
	}
	switch from {
	case StateDraft:
		return to == StatePendingReview || to == StatePublished || to == StateRejected || to == StateRemoved
	case StatePendingReview:
		return to == StatePublished || to == StateRejected || to == StateDraft || to == StateRemoved
	case StatePublished:
		return to == StateRemoved // Edits/hides update revision/visibility, not un-publishing to draft
	case StateRejected:
		return to == StateDraft || to == StateRemoved
	default:
		return false
	}
}

// CheckText refuses an editorial without text (B-BR-FOR-06). A draft may still
// be empty: the check is for a post that is public or about to be approved.
func (p *Post) CheckText() error {
	if p.Kind == KindEditorial && strings.TrimSpace(p.BodyText) == "" {
		return ErrBodyEmpty
	}
	return nil
}

// Validate checks post business rules, UTF-8 scalars, and kind-specific constraints.
func (p *Post) Validate() error {
	for _, text := range []string{p.Title, p.Excerpt, p.BodyText} {
		if strings.IndexByte(text, 0) >= 0 {
			return ErrInvalidUTF8
		}
	}
	trimmedTitle := strings.TrimSpace(p.Title)
	if trimmedTitle == "" {
		return ErrTitleEmpty
	}
	if !utf8.ValidString(p.Title) {
		return ErrInvalidUTF8
	}
	if utf8.RuneCountInString(trimmedTitle) > 120 {
		return ErrTitleTooLong
	}

	if p.Excerpt != "" {
		if !utf8.ValidString(p.Excerpt) {
			return ErrInvalidUTF8
		}
		if utf8.RuneCountInString(p.Excerpt) > 400 {
			return ErrExcerptTooLong
		}
	}

	if p.BodyText != "" {
		if !utf8.ValidString(p.BodyText) {
			return ErrInvalidUTF8
		}
		if utf8.RuneCountInString(p.BodyText) > 4000 {
			return ErrBodyTooLong
		}
	}

	if _, err := ParseCategory(string(p.Category)); err != nil {
		return err
	}
	if _, err := ParsePostKind(string(p.Kind)); err != nil {
		return err
	}

	// Kind-specific checks
	switch p.Kind {
	case KindEditorial:
		if strings.TrimSpace(p.SourceID) == "" && p.Source == nil {
			return ErrMissingSource
		}
	case KindNews:
		if strings.TrimSpace(p.SourceID) == "" && p.Source == nil {
			return ErrMissingSource
		}
		if p.SourcePublishedAt == nil {
			return ErrMissingSourceDate
		}
		if p.Source != nil && p.Source.RightsStatus != RightsApproved {
			return ErrMissingRights
		}
	case KindBulletin:
		if strings.TrimSpace(p.SourceID) == "" && p.Source == nil {
			return ErrMissingSource
		}
		if p.PublicationState != StateRemoved &&
			(p.BulletinKey == nil || *p.BulletinKey == "" ||
				p.BulletinGroupKey == nil || *p.BulletinGroupKey == "" ||
				p.BulletinProvenance == nil) {
			return ErrMissingBulletinProvenance
		}
	case KindTopic:
		if strings.TrimSpace(p.SourceID) != "" {
			return ErrTopicCannotHaveSource
		}
		if strings.TrimSpace(p.AuthorAccountID) == "" && p.PublicationState != StateRemoved {
			return ErrMissingAuthor
		}
	}

	if p.LandingRoute != nil {
		if !ValidLandingRoute(*p.LandingRoute) {
			return ErrInvalidLandingRoute
		}
	}

	return nil
}

// ValidLandingRoute validates optional editorial links to owning landing guides
// or calculators (/guias/{slug}/ or /ferramentas/{slug}/).
func ValidLandingRoute(route string) bool {
	if len(route) > 120 || !strings.HasSuffix(route, "/") {
		return false
	}
	var slug string
	switch {
	case strings.HasPrefix(route, "/guias/"):
		slug = strings.TrimSuffix(strings.TrimPrefix(route, "/guias/"), "/")
	case strings.HasPrefix(route, "/ferramentas/"):
		slug = strings.TrimSuffix(strings.TrimPrefix(route, "/ferramentas/"), "/")
	default:
		return false
	}
	if slug == "" || strings.HasPrefix(slug, "-") || strings.HasSuffix(slug, "-") || strings.Contains(slug, "--") {
		return false
	}
	for i := 0; i < len(slug); i++ {
		c := slug[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
			return false
		}
	}
	return true
}

// IsPubliclyVisible returns true if the post is published and visible to anonymous readers.
func (p *Post) IsPubliclyVisible() bool {
	return p.PublicationState == StatePublished && p.Visibility == VisibilityVisible
}

// PostSummary is the public projection for feed listings.
type PostSummary struct {
	ID                string
	Kind              PostKind
	Category          Category
	Title             string
	Excerpt           *string
	Source            *SourceAttribution
	PublicAlias       *string
	SourcePublishedAt *time.Time
	FirstPublishedAt  time.Time
	UpdatedAt         time.Time
	Revision          int
	Region            *Region
	FuelProduct       *string
	StationID         *string
}

// PostDetail is the public projection for single post views.
type PostDetail struct {
	ID                string
	Kind              PostKind
	Category          Category
	Title             string
	Excerpt           *string
	BodyText          *string
	Source            *SourceAttribution
	PublicAlias       *string
	SourcePublishedAt *time.Time
	FirstPublishedAt  time.Time
	UpdatedAt         time.Time
	Revision          int
	CommentsEnabled   bool
	Correction        *string
	Region            *Region
	FuelProduct       *string
	StationID         *string
	Bulletin          *BulletinProvenance
	SupersedesPostID  *string
	Reactions         ReactionCounts
}

// FeedPage represents a paginated set of public summaries.
type FeedPage struct {
	Items      []PostSummary
	NextCursor *string
	Snapshot   string
	FetchedAt  time.Time
}

// ToSummary converts a post to a public summary, failing if not publicly visible.
func (p *Post) ToSummary() (*PostSummary, error) {
	if !p.IsPubliclyVisible() {
		return nil, ErrNotPubliclyVisible
	}

	var excerpt *string
	if p.Excerpt != "" {
		cp := p.Excerpt
		excerpt = &cp
	}

	srcAttr := p.SourceAttribution
	if srcAttr == nil && p.Source != nil {
		srcAttr = &SourceAttribution{
			Name:        p.Source.Name,
			URL:         p.Source.OriginURL,
			Attribution: p.Source.Attribution,
		}
	}

	firstPub := time.Time{}
	if p.FirstPublishedAt != nil {
		firstPub = *p.FirstPublishedAt
	}

	return &PostSummary{
		ID:                p.ID,
		Kind:              p.Kind,
		Category:          p.Category,
		Title:             p.Title,
		Excerpt:           excerpt,
		Source:            srcAttr,
		PublicAlias:       p.PublicAlias,
		SourcePublishedAt: p.SourcePublishedAt,
		FirstPublishedAt:  firstPub,
		UpdatedAt:         p.LocalUpdatedAt,
		Revision:          p.Revision,
		Region:            p.Region,
		FuelProduct:       p.FuelProduct,
		StationID:         p.StationID,
	}, nil
}

// ToDetail converts a post to a public detail view, failing if not publicly visible.
func (p *Post) ToDetail() (*PostDetail, error) {
	if !p.IsPubliclyVisible() {
		return nil, ErrNotPubliclyVisible
	}

	var excerpt *string
	if p.Excerpt != "" {
		cp := p.Excerpt
		excerpt = &cp
	}

	var body *string
	if p.BodyText != "" {
		cp := p.BodyText
		body = &cp
	}

	srcAttr := p.SourceAttribution
	if srcAttr == nil && p.Source != nil {
		srcAttr = &SourceAttribution{
			Name:        p.Source.Name,
			URL:         p.Source.OriginURL,
			Attribution: p.Source.Attribution,
		}
	}

	firstPub := time.Time{}
	if p.FirstPublishedAt != nil {
		firstPub = *p.FirstPublishedAt
	}

	return &PostDetail{
		ID:                p.ID,
		Kind:              p.Kind,
		Category:          p.Category,
		Title:             p.Title,
		Excerpt:           excerpt,
		BodyText:          body,
		Source:            srcAttr,
		PublicAlias:       p.PublicAlias,
		SourcePublishedAt: p.SourcePublishedAt,
		FirstPublishedAt:  firstPub,
		UpdatedAt:         p.LocalUpdatedAt,
		Revision:          p.Revision,
		CommentsEnabled:   p.CommentsEnabled,
		Correction:        p.Correction,
		Region:            p.Region,
		FuelProduct:       p.FuelProduct,
		StationID:         p.StationID,
		Bulletin:          p.BulletinProvenance,
		SupersedesPostID:  p.SupersedesPostID,
		Reactions:         ReactionCounts{Likes: p.LikeCount, Dislikes: p.DislikeCount},
	}, nil
}

// ChangeRecord represents an audited change record in forum_changes.
type ChangeRecord struct {
	TargetType     string
	TargetID       string
	Revision       int
	Action         string
	ActorKind      string
	ActorAccountID *string
	AdminAuditRef  *string
	PolicyVersion  int
	ReasonCode     string
	PriorState     *string
	NewState       string
	CreatedAt      time.Time
}

// PostAuditView is the privacy-safe, sanitized representation of a post for audit events.
// CRITICAL PRIVACY RULE: BodyText and Excerpt are strictly excluded to avoid leaking
// editorial draft text or PII into admin_audit logs. A topic belongs to a person, so
// its title and its author stay out too: the audit cannot be cleared later (B-BR-FOR-13).
type PostAuditView struct {
	ID                  string     `json:"id"`
	Kind                string     `json:"kind"`
	Category            string     `json:"category"`
	Title               string     `json:"title,omitempty"`
	SourceID            string     `json:"source_id,omitempty"`
	AuthorAccountID     string     `json:"author_account_id,omitempty"`
	FirstPublicationSeq int64      `json:"first_publication_seq,omitempty"`
	PublicationState    string     `json:"publication_state"`
	Visibility          string     `json:"visibility"`
	Revision            int        `json:"revision"`
	FirstPublishedAt    *time.Time `json:"first_published_at,omitempty"`
	LocalUpdatedAt      time.Time  `json:"local_updated_at"`
}

// AuditView returns the privacy-sanitized view of a post for administrative audit logs.
func (p *Post) AuditView() PostAuditView {
	view := PostAuditView{
		ID:                  p.ID,
		Kind:                string(p.Kind),
		Category:            string(p.Category),
		Title:               p.Title,
		SourceID:            p.SourceID,
		AuthorAccountID:     p.AuthorAccountID,
		FirstPublicationSeq: p.FirstPublicationSeq,
		PublicationState:    string(p.PublicationState),
		Visibility:          string(p.Visibility),
		Revision:            p.Revision,
		FirstPublishedAt:    p.FirstPublishedAt,
		LocalUpdatedAt:      p.LocalUpdatedAt,
	}
	if p.Kind == KindTopic {
		view.Title, view.AuthorAccountID = "", ""
	}
	return view
}

// Comment represents a discussion comment or single-level reply on a post.
type Comment struct {
	ID                string           `json:"id"`
	PostID            string           `json:"post_id"`
	AuthorAccountID   string           `json:"author_account_id,omitempty"`
	PublicAlias       string           `json:"public_alias"`
	ParentID          *string          `json:"parent_id,omitempty"`
	Depth             int16            `json:"depth"`
	Sequence          int64            `json:"sequence"`
	BodyText          string           `json:"body_text"`
	Revision          int              `json:"revision"`
	PublicationState  PublicationState `json:"publication_state"`
	Visibility        Visibility       `json:"visibility"`
	CreatedAt         time.Time        `json:"created_at"`
	UpdatedAt         time.Time        `json:"updated_at"`
	PublishedAt       *time.Time       `json:"published_at,omitempty"`
	CreateOperationID string           `json:"create_operation_id"`
	BodySHA256        string           `json:"body_sha256"`
	ReplyCount        int              `json:"reply_count,omitempty"`
	LikeCount         int64            `json:"like_count"`
	DislikeCount      int64            `json:"dislike_count"`
	// TopReply is the best answer preview loaded with a page of replies.
	TopReply *Comment `json:"-"`
}

// IsPubliclyVisible reports whether the comment is visible to anonymous readers.
func (c *Comment) IsPubliclyVisible() bool {
	return c.PublicationState == StatePublished && c.Visibility == VisibilityVisible
}

// ValidateCommentBody verifies plain UTF-8 text, rejects NUL bytes,
// and enforces 1..280 Unicode code points (scalar values) after trimming.
func ValidateCommentBody(body string) (string, error) {
	if !utf8.ValidString(body) {
		return "", ErrInvalidUTF8
	}
	if strings.IndexByte(body, 0) >= 0 {
		return "", ErrInvalidUTF8
	}
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return "", ErrCommentBodyEmpty
	}
	count := utf8.RuneCountInString(trimmed)
	if count < 1 {
		return "", ErrCommentBodyEmpty
	}
	if count > 280 {
		return "", ErrCommentBodyTooLong
	}
	return trimmed, nil
}

// ReportReason names a standard report category.
type ReportReason string

const (
	ReportReasonSpam       ReportReason = "SPAM"
	ReportReasonHarassment ReportReason = "HARASSMENT"
	ReportReasonDefamation ReportReason = "DEFAMATION"
	ReportReasonOffTopic   ReportReason = "OFF_TOPIC"
	ReportReasonIllegal    ReportReason = "ILLEGAL"
	ReportReasonOther      ReportReason = "OTHER"
)

// ValidReportReason checks whether reason is in the standard report categories.
func ValidReportReason(reason string) bool {
	switch ReportReason(strings.TrimSpace(reason)) {
	case ReportReasonSpam, ReportReasonHarassment, ReportReasonDefamation,
		ReportReasonOffTopic, ReportReasonIllegal, ReportReasonOther:
		return true
	default:
		return false
	}
}

// ReportReceipt represents an immutable acknowledgment of a filed report.
type ReportReceipt struct {
	ID               string    `json:"id"`
	AccountID        string    `json:"account_id"`
	TargetType       string    `json:"target_type"`
	TargetID         string    `json:"target_id"`
	Reason           string    `json:"reason"`
	Detail           string    `json:"detail"`
	Status           string    `json:"status"`
	ModerationCaseID string    `json:"moderation_case_id"`
	CreatedAt        time.Time `json:"created_at"`
	Replayed         bool      `json:"replayed"`
}
