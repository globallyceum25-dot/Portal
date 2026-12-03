package models

import "time"

// ---- Service catalog (ITIL 4 Service Catalogue Management / ISO/IEC 20000-1 8.2.4) ----

// ServiceStatus is a catalog entry's lifecycle: draft → published → retired.
type ServiceStatus string

const (
	ServiceDraft     ServiceStatus = "draft"
	ServicePublished ServiceStatus = "published"
	ServiceRetired   ServiceStatus = "retired"
)

// Category groups services in the catalog (e.g. Human Resources).
type Category struct {
	ID          string `json:"id"`
	TenantID    string `json:"tenant_id"` // "lgh" = group-wide
	Name        string `json:"name"`
	Description string `json:"description"`
	Icon        string `json:"icon"`  // emoji or short icon name
	Color       string `json:"color"` // hex, for the catalog card
	Sort        int    `json:"sort"`
	// RefPrefix starts the reference number of every request in this
	// category: HR-2026-000045. 2–5 capital letters, unique.
	RefPrefix string `json:"ref_prefix,omitempty"`
	// Hidden takes the category — and every service in it — out of the
	// catalog for everyone; HiddenFor does so for particular companies (a
	// company hiding a group-wide category). Services keep their own setting.
	Hidden    bool     `json:"hidden,omitempty"`
	HiddenFor []string `json:"hidden_for,omitempty"`
}

// Service is a request offering in the catalog. Routing, SLA, who may request
// it, its approval chain and its form are all configuration, so catalog
// managers change them without code (spec §3.3 "the flag is configurable").
type Service struct {
	ID          string        `json:"id"`
	TenantID    string        `json:"tenant_id"` // "lgh" services are group-wide
	Name        string        `json:"name"`
	Category    string        `json:"category"` // Category.ID
	Summary     string        `json:"summary"`
	Description string        `json:"description,omitempty"`
	Icon        string        `json:"icon,omitempty"`
	Keywords    []string      `json:"keywords,omitempty"`
	Status      ServiceStatus `json:"status"`
	// Kind "link" entries point people elsewhere (e.g. the Knowledge Center)
	// instead of taking a request.
	Kind    string `json:"kind,omitempty"` // request (default) | link
	LinkURL string `json:"link_url,omitempty"`

	// Fulfilment and service levels.
	Department          string `json:"department"`                 // department that fulfils it
	OwnerDepartment     string `json:"owner_department,omitempty"` // accountable owner, if different
	ResponseHours       int    `json:"response_hours,omitempty"`   // time to first response
	SLAHours            int    `json:"sla_hours"`                  // time to resolution
	LGHITReviewRequired bool   `json:"lgh_it_review_required"`
	ApprovalRequired    bool   `json:"approval_required"` // true when Approvals is non-empty

	Audience  Audience       `json:"audience"`
	Approvals []ApprovalStep `json:"approvals,omitempty"`

	FormVersion int `json:"form_version"` // published form version (0 = none)
	// Hidden takes a published service out of the catalog for everyone
	// without retiring it (e.g. seasonal); HiddenFor hides a group-wide
	// service for particular companies.
	Hidden    bool     `json:"hidden,omitempty"`
	HiddenFor []string `json:"hidden_for,omitempty"`

	CreatedBy string    `json:"created_by,omitempty"`
	UpdatedBy string    `json:"updated_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// IsLink reports whether the entry is an informational link, not a request.
func (s Service) IsLink() bool { return s.Kind == "link" }

// Audience limits who may request a service. Empty lists mean everyone.
type Audience struct {
	Departments []string `json:"departments,omitempty"`
	RoleIDs     []string `json:"role_ids,omitempty"`
}

// ApprovalStep is one step of a service's approval chain. Steps run in order;
// a step with a condition only applies when the request's answers match it.
type ApprovalStep struct {
	Name      string     `json:"name"`
	Approver  string     `json:"approver"` // line_manager | role | user
	RoleID    string     `json:"role_id,omitempty"`
	UserEmail string     `json:"user_email,omitempty"`
	When      *Condition `json:"when,omitempty"`
}

// Condition compares a form answer with a value. Ops: equals, not_equals,
// in, not_in, gt, gte, lt, lte, filled, empty, contains.
type Condition struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value any    `json:"value,omitempty"`
}

// ServiceForm is one version of a service's request form. Published versions
// are immutable; editing creates a new draft version.
type ServiceForm struct {
	ServiceID   string      `json:"service_id"`
	Version     int         `json:"version"`
	Status      string      `json:"status"` // draft | published | superseded
	Fields      []FormField `json:"fields"`
	CreatedBy   string      `json:"created_by,omitempty"`
	CreatedAt   time.Time   `json:"created_at"`
	PublishedAt *time.Time  `json:"published_at,omitempty"`
}

// FormField is one question on a request form.
type FormField struct {
	Key         string        `json:"key"`
	Type        string        `json:"type"`
	Label       string        `json:"label"`
	Help        string        `json:"help,omitempty"`
	Placeholder string        `json:"placeholder,omitempty"`
	Required    bool          `json:"required,omitempty"`
	Options     []FieldOption `json:"options,omitempty"`
	Min         *float64      `json:"min,omitempty"` // number / currency / dates (days from today)
	Max         *float64      `json:"max,omitempty"`
	MinLength   int           `json:"min_length,omitempty"`
	MaxLength   int           `json:"max_length,omitempty"`
	Pattern     string        `json:"pattern,omitempty"` // RE2 regular expression for text
	PatternHint string        `json:"pattern_hint,omitempty"`
	Default     any           `json:"default,omitempty"`
	Accept      []string      `json:"accept,omitempty"` // file: extensions, e.g. ["pdf","jpg"]
	MaxSizeMB   int           `json:"max_size_mb,omitempty"`
	MaxFiles    int           `json:"max_files,omitempty"`
	Currency    string        `json:"currency,omitempty"` // currency: ISO 4217 code, e.g. LKR
	ShowIf      *Condition    `json:"show_if,omitempty"`
	PII         bool          `json:"pii,omitempty"`   // personal data: masked in summaries and logs
	Width       string        `json:"width,omitempty"` // full | half
}

// FieldOption is one choice of a select, radio or checkboxes field.
type FieldOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Upload is a file uploaded for a request field before the request is
// submitted. On submit it becomes an Attachment of the job card.
type Upload struct {
	ID          string     `json:"id"`
	OwnerID     string     `json:"owner_id"`
	TenantID    string     `json:"tenant_id"`
	ServiceID   string     `json:"service_id"`
	FieldKey    string     `json:"field"`
	Name        string     `json:"name"`
	ContentType string     `json:"content_type"`
	Size        int64      `json:"size"`
	SHA256      string     `json:"sha256"`
	StorageKey  string     `json:"-"`
	JobRef      string     `json:"job_ref,omitempty"` // set once attached to a request
	CreatedAt   time.Time  `json:"created_at"`
	LinkedAt    *time.Time `json:"linked_at,omitempty"`
}
