// Package catalog is the service catalog (ITIL 4 Service Catalogue
// Management; ISO/IEC 20000-1:2018 §8.2.4): what can be requested, by whom,
// with which form, how it is approved, who fulfils it and how fast.
//
// Catalog managers (service_catalog.create/update/delete) edit it in the
// portal. Group-wide services ("lgh") need group scope; each company can add
// its own services and hide group services that don't apply to it.
package catalog

import (
	"context"
	"fmt"
	"net/mail"
	"regexp"
	"sort"
	"strings"
	"time"

	"lyceumconnect/backend/internal/forms"
	"lyceumconnect/backend/internal/models"
	"lyceumconnect/backend/internal/rbac"
	"lyceumconnect/backend/internal/store"
)

// Error carries an HTTP status, like lifecycle.Error and access.Error.
type Error struct {
	Code   int
	Msg    string
	Fields forms.Errors
}

func (e *Error) Error() string { return e.Msg }

func errf(code int, format string, a ...any) *Error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, a...)}
}

// Service is the catalog service.
type Service struct {
	store store.Store
	now   func() time.Time
}

// New builds the catalog service.
func New(s store.Store) *Service {
	return &Service{store: s, now: func() time.Time { return time.Now().UTC() }}
}

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,59}$`)

func published(s models.Service) bool {
	return s.Status == models.ServicePublished || s.Status == "" // "" = created before the catalog module
}

// serviceTarget is a service as a record for permission checks.
func serviceTarget(s models.Service) rbac.Target {
	return rbac.Target{TenantID: s.TenantID}
}

// canManage: group-wide services need group scope; company services need
// scope over that company.
func canManage(p rbac.Principal, a rbac.Action, s models.Service) bool {
	if s.TenantID == models.GroupTenantID {
		return p.Scope(rbac.ModCatalog, a) >= rbac.ScopeGroup
	}
	return p.CanOn(rbac.ModCatalog, a, serviceTarget(s))
}

// ---- requester side ------------------------------------------------------------

// ServiceShown reports whether a service is visible in a company's catalog
// by its own setting (not hidden for everyone, nor for that company).
func ServiceShown(s models.Service, tenant string) bool {
	return !s.Hidden && !models.Contains(s.HiddenFor, tenant)
}

// CategoryShown reports whether a category is visible in a company's catalog.
// A missing category counts as shown (the service's own rules still apply).
func CategoryShown(c *models.Category, tenant string) bool {
	return c == nil || (!c.Hidden && !models.Contains(c.HiddenFor, tenant))
}

// Requestable reports whether a person may request a service by the
// service's own rules: published, in their company or group-wide, shown in
// their company, and within its audience. Use CanRequest to include the
// category's visibility.
func Requestable(p rbac.Principal, s models.Service) bool {
	if !published(s) || !p.Can(rbac.ModRequests, rbac.ActionCreate) {
		return false
	}
	if s.TenantID != models.GroupTenantID && s.TenantID != p.User.TenantID {
		return false
	}
	if !ServiceShown(s, p.User.TenantID) {
		return false
	}
	if len(s.Audience.Departments) > 0 {
		ok := false
		for _, d := range s.Audience.Departments {
			if strings.EqualFold(strings.TrimSpace(d), strings.TrimSpace(p.User.Department)) {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	if len(s.Audience.RoleIDs) > 0 {
		ok := false
		for _, r := range s.Audience.RoleIDs {
			if p.User.HasRole(models.Role(r)) {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// CanRequest is Requestable plus the category's visibility: hiding a
// category hides every service in it.
func (c *Service) CanRequest(ctx context.Context, p rbac.Principal, s models.Service) (bool, error) {
	if !Requestable(p, s) {
		return false, nil
	}
	cat, err := c.category(ctx, s.Category)
	if err != nil {
		return false, err
	}
	return CategoryShown(cat, p.User.TenantID), nil
}

func (c *Service) category(ctx context.Context, id string) (*models.Category, error) {
	cats, err := c.store.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	for i := range cats {
		if cats[i].ID == id {
			return &cats[i], nil
		}
	}
	return nil, nil
}

// FallbackRefPrefix is used for services whose category has no code.
const FallbackRefPrefix = "REQ"

var refPrefixRe = regexp.MustCompile(`^[A-Z]{2,5}$`)

// RefPrefix is the reference-number prefix for a service: its category's
// code, or REQ.
func (c *Service) RefPrefix(ctx context.Context, s models.Service) string {
	cat, err := c.category(ctx, s.Category)
	if err != nil || cat == nil || !refPrefixRe.MatchString(cat.RefPrefix) {
		return FallbackRefPrefix
	}
	return cat.RefPrefix
}

// FormatRef renders a reference: PREFIX-YEAR-NNNNNN (never truncated; numbers
// past 999999 simply get longer).
func FormatRef(prefix string, year int, n int64) string {
	return fmt.Sprintf("%s-%d-%06d", prefix, year, n)
}

// Listing is the catalog as a requester sees it.
type Listing struct {
	Categories []models.Category `json:"categories"`
	Services   []models.Service  `json:"services"`
}

// Browse returns the categories and the services this person can see:
// requestable services, plus link entries.
func (c *Service) Browse(ctx context.Context, p rbac.Principal) (*Listing, error) {
	cats, err := c.store.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	svcs, err := c.store.ListServices(ctx, p.User.TenantID)
	if err != nil {
		return nil, err
	}
	out := &Listing{Categories: []models.Category{}, Services: []models.Service{}}
	shownCat := map[string]bool{}
	for i := range cats {
		shownCat[cats[i].ID] = CategoryShown(&cats[i], p.User.TenantID)
	}
	used := map[string]bool{}
	for _, s := range svcs {
		if shown, known := shownCat[s.Category]; known && !shown {
			continue // the whole category is hidden
		}
		if s.IsLink() {
			if !published(s) || !ServiceShown(s, p.User.TenantID) {
				continue
			}
		} else if !Requestable(p, s) {
			continue
		}
		s.HiddenFor, s.Hidden = nil, false // visibility settings aren't for requesters
		out.Services = append(out.Services, s)
		used[s.Category] = true
	}
	for _, cat := range cats {
		if used[cat.ID] && (cat.TenantID == models.GroupTenantID || cat.TenantID == "" || cat.TenantID == p.User.TenantID) {
			cat.HiddenFor, cat.Hidden = nil, false
			out.Categories = append(out.Categories, cat)
		}
	}
	return out, nil
}

// Offering is one service with its published form, for the request page.
type Offering struct {
	Service models.Service      `json:"service"`
	Form    *models.ServiceForm `json:"form"`
	// Steps lists the approval steps that may apply (names only); which ones
	// run depends on the answers.
	Steps []string `json:"approval_steps"`
}

// Offering returns a requestable service and its published form.
func (c *Service) Offering(ctx context.Context, p rbac.Principal, id string) (*Offering, error) {
	s, err := c.store.GetService(ctx, id)
	if err != nil {
		return nil, err
	}
	if s == nil || s.IsLink() {
		return nil, errf(404, "this service isn't available to you")
	}
	if ok, err := c.CanRequest(ctx, p, *s); err != nil {
		return nil, err
	} else if !ok {
		return nil, errf(404, "this service isn't available to you")
	}
	f, err := c.PublishedForm(ctx, *s)
	if err != nil {
		return nil, err
	}
	o := &Offering{Service: *s, Form: f, Steps: []string{}}
	o.Service.HiddenFor, o.Service.Hidden = nil, false
	for _, st := range s.Approvals {
		o.Steps = append(o.Steps, st.Name)
	}
	return o, nil
}

// PublishedForm returns the service's published form, or an empty form for a
// service that has none yet (it then takes only a description).
func (c *Service) PublishedForm(ctx context.Context, s models.Service) (*models.ServiceForm, error) {
	if s.FormVersion > 0 {
		f, err := c.store.GetForm(ctx, s.ID, s.FormVersion)
		if err != nil {
			return nil, err
		}
		if f != nil {
			return f, nil
		}
	}
	return &models.ServiceForm{ServiceID: s.ID, Version: 0, Status: "published", Fields: FallbackFields()}, nil
}

// FallbackFields is the form for a service without one of its own.
func FallbackFields() []models.FormField {
	return []models.FormField{
		{Key: "details", Type: forms.Textarea, Label: "What do you need?", Required: true, MaxLength: 2000,
			Help: "Describe the request so the team can act on it without coming back to you."},
	}
}

// ---- management side ----------------------------------------------------------------

// AdminView is a service with its form versions, for catalog managers.
type AdminView struct {
	models.Service
	Draft     *models.ServiceForm `json:"draft,omitempty"`
	Published *models.ServiceForm `json:"published,omitempty"`
	Versions  []int               `json:"versions"`
	Editable  bool                `json:"editable"`
}

// ListForAdmin returns every service a catalog manager may see, any status.
func (c *Service) ListForAdmin(ctx context.Context, p rbac.Principal) ([]models.Service, error) {
	if !p.Can(rbac.ModCatalog, rbac.ActionView) {
		return nil, errf(403, "you don't have permission to view the catalog")
	}
	tenant, all := p.TenantFilter(rbac.ModCatalog, rbac.ActionView)
	if all {
		tenant = ""
	}
	svcs, err := c.store.ListServices(ctx, tenant)
	if err != nil {
		return nil, err
	}
	out := []models.Service{}
	for _, s := range svcs {
		if s.TenantID == models.GroupTenantID || p.CanOn(rbac.ModCatalog, rbac.ActionView, serviceTarget(s)) {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Category != out[j].Category {
			return out[i].Category < out[j].Category
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// Get returns one service with its draft and published forms.
func (c *Service) Get(ctx context.Context, p rbac.Principal, id string) (*AdminView, error) {
	if !p.Can(rbac.ModCatalog, rbac.ActionView) {
		return nil, errf(403, "you don't have permission to view the catalog")
	}
	s, err := c.store.GetService(ctx, id)
	if err != nil {
		return nil, err
	}
	if s == nil || (s.TenantID != models.GroupTenantID && !p.CanOn(rbac.ModCatalog, rbac.ActionView, serviceTarget(*s))) {
		return nil, errf(404, "no such service")
	}
	v := &AdminView{Service: *s, Versions: []int{}, Editable: canManage(p, rbac.ActionUpdate, *s)}
	fs, err := c.store.ListForms(ctx, id)
	if err != nil {
		return nil, err
	}
	for i := range fs {
		v.Versions = append(v.Versions, fs[i].Version)
		switch {
		case fs[i].Version == s.FormVersion:
			f := fs[i]
			v.Published = &f
		case fs[i].Status == "draft":
			f := fs[i]
			v.Draft = &f
		}
	}
	return v, nil
}

// Input is the editable definition of a service (not its form).
type Input struct {
	ID                  string                `json:"id"`
	TenantID            string                `json:"tenant_id"`
	Name                string                `json:"name"`
	Category            string                `json:"category"`
	Summary             string                `json:"summary"`
	Description         string                `json:"description"`
	Icon                string                `json:"icon"`
	Keywords            []string              `json:"keywords"`
	Kind                string                `json:"kind"`
	LinkURL             string                `json:"link_url"`
	Department          string                `json:"department"`
	OwnerDepartment     string                `json:"owner_department"`
	ResponseHours       int                   `json:"response_hours"`
	SLAHours            int                   `json:"sla_hours"`
	LGHITReviewRequired bool                  `json:"lgh_it_review_required"`
	Audience            models.Audience       `json:"audience"`
	Approvals           []models.ApprovalStep `json:"approvals"`
}

func clip(v string, n int) string {
	v = strings.TrimSpace(v)
	if r := []rune(v); len(r) > n {
		return string(r[:n])
	}
	return v
}

// apply validates an input onto a service record.
func (c *Service) apply(ctx context.Context, s *models.Service, in Input) error {
	var errs forms.Errors
	add := func(field, msg string) { errs = append(errs, forms.FieldError{Field: field, Message: msg}) }
	s.Name = clip(in.Name, 120)
	if s.Name == "" {
		add("name", "is required")
	}
	s.Summary = clip(in.Summary, 300)
	s.Description = clip(in.Description, 4000)
	s.Icon = clip(in.Icon, 16)
	s.Keywords = nil
	for _, k := range in.Keywords {
		if k = clip(strings.ToLower(k), 40); k != "" {
			s.Keywords = append(s.Keywords, k)
		}
	}
	cats, err := c.store.ListCategories(ctx)
	if err != nil {
		return err
	}
	found := false
	for _, cat := range cats {
		if cat.ID == in.Category && (cat.TenantID == models.GroupTenantID || cat.TenantID == "" || cat.TenantID == s.TenantID) {
			found = true
		}
	}
	if !found {
		add("category", "choose a category")
	}
	s.Category = in.Category
	s.Kind = ""
	s.LinkURL = ""
	if in.Kind == "link" {
		s.Kind = "link"
		s.LinkURL = clip(in.LinkURL, 300)
		if s.LinkURL == "" || strings.ContainsAny(s.LinkURL, "<>\"'") || strings.HasPrefix(strings.ToLower(s.LinkURL), "javascript:") {
			add("link_url", "needs a page address, e.g. knowledge-center.html")
		}
	}
	s.Department = clip(in.Department, 120)
	s.OwnerDepartment = clip(in.OwnerDepartment, 120)
	if !s.IsLink() && s.Department == "" {
		add("department", "say which department fulfils it")
	}
	s.SLAHours, s.ResponseHours = in.SLAHours, in.ResponseHours
	if !s.IsLink() && (s.SLAHours <= 0 || s.SLAHours > 24*90) {
		add("sla_hours", "resolution time must be between 1 hour and 90 days")
	}
	if s.ResponseHours < 0 || (s.ResponseHours > 0 && s.ResponseHours > s.SLAHours) {
		add("response_hours", "first-response time can't exceed the resolution time")
	}
	s.LGHITReviewRequired = in.LGHITReviewRequired
	s.Audience = models.Audience{}
	for _, d := range in.Audience.Departments {
		if d = clip(d, 120); d != "" {
			s.Audience.Departments = append(s.Audience.Departments, d)
		}
	}
	for _, r := range in.Audience.RoleIDs {
		role, err := c.store.GetRole(ctx, r)
		if err != nil {
			return err
		}
		if role == nil {
			add("audience", fmt.Sprintf("unknown role %q", r))
			continue
		}
		s.Audience.RoleIDs = append(s.Audience.RoleIDs, r)
	}
	if len(in.Approvals) > 5 {
		add("approvals", "at most 5 approval steps")
	}
	s.Approvals = nil
	for i, st := range in.Approvals {
		name := fmt.Sprintf("approvals[%d]", i+1)
		st.Name = clip(st.Name, 80)
		if st.Name == "" {
			add(name, "give the step a name, e.g. \"Line manager\"")
		}
		switch st.Approver {
		case "line_manager":
			st.RoleID, st.UserEmail = "", ""
		case "role":
			st.UserEmail = ""
			role, err := c.store.GetRole(ctx, st.RoleID)
			if err != nil {
				return err
			}
			if role == nil {
				add(name, "choose the approving role")
			}
		case "user":
			st.RoleID = ""
			st.UserEmail = strings.ToLower(strings.TrimSpace(st.UserEmail))
			if a, err := mail.ParseAddress(st.UserEmail); err != nil || a.Address != st.UserEmail {
				add(name, "enter the approver's email")
			}
		default:
			add(name, "approver must be the line manager, a role, or a named person")
		}
		s.Approvals = append(s.Approvals, st)
	}
	s.ApprovalRequired = len(s.Approvals) > 0
	if s.IsLink() {
		s.Approvals, s.ApprovalRequired, s.Audience = nil, false, models.Audience{}
	}
	if len(errs) > 0 {
		return &Error{Code: 400, Msg: errs.Error(), Fields: errs}
	}
	return nil
}

// Create adds a service as a draft (or a published link entry).
func (c *Service) Create(ctx context.Context, p rbac.Principal, in Input) (*models.Service, error) {
	tenant := strings.TrimSpace(in.TenantID)
	if p.Scope(rbac.ModCatalog, rbac.ActionCreate) < rbac.ScopeGroup {
		if tenant != "" && tenant != p.User.TenantID {
			return nil, errf(403, "you can only add services for your own company")
		}
		tenant = p.User.TenantID
	}
	if tenant == "" {
		tenant = models.GroupTenantID
	}
	s := &models.Service{ID: strings.TrimSpace(in.ID), TenantID: tenant, Status: models.ServiceDraft, CreatedBy: p.User.ID, UpdatedBy: p.User.ID}
	if s.ID == "" {
		s.ID = slug(in.Name)
	}
	if !idRe.MatchString(s.ID) {
		return nil, &Error{Code: 400, Msg: "id: use 2-60 lowercase letters, digits and dashes",
			Fields: forms.Errors{{Field: "id", Message: "use 2-60 lowercase letters, digits and dashes"}}}
	}
	if !canManage(p, rbac.ActionCreate, *s) {
		return nil, errf(403, "you can't add services there")
	}
	if err := c.apply(ctx, s, in); err != nil {
		return nil, err
	}
	if s.IsLink() {
		s.Status = models.ServicePublished
	}
	if err := c.store.CreateService(ctx, s); err == store.ErrConflict {
		return nil, errf(409, "a service with the id %q already exists", s.ID)
	} else if err != nil {
		return nil, err
	}
	c.audit(ctx, p, "catalog.service_created", s, map[string]any{"name": s.Name})
	return s, nil
}

// Update changes a service's definition. Form changes go through SaveDraft
// and Publish.
func (c *Service) Update(ctx context.Context, p rbac.Principal, id string, in Input) (*models.Service, error) {
	s, err := c.load(ctx, p, id, rbac.ActionUpdate)
	if err != nil {
		return nil, err
	}
	before := *s
	if err := c.apply(ctx, s, in); err != nil {
		return nil, err
	}
	if err := c.checkApprovalConditions(ctx, *s); err != nil {
		return nil, err
	}
	s.UpdatedBy = p.User.ID
	if err := c.store.UpdateService(ctx, s); err != nil {
		return nil, err
	}
	c.audit(ctx, p, "catalog.service_updated", s, map[string]any{"before": summary(before), "after": summary(*s)})
	return s, nil
}

func summary(s models.Service) map[string]any {
	steps := []string{}
	for _, a := range s.Approvals {
		steps = append(steps, a.Name)
	}
	return map[string]any{"name": s.Name, "category": s.Category, "department": s.Department, "sla_hours": s.SLAHours,
		"lgh_it_review": s.LGHITReviewRequired, "approvals": steps, "audience": s.Audience}
}

// checkApprovalConditions makes sure approval conditions refer to questions on
// the published form.
func (c *Service) checkApprovalConditions(ctx context.Context, s models.Service) error {
	f, err := c.PublishedForm(ctx, s)
	if err != nil {
		return err
	}
	for i, st := range s.Approvals {
		if st.When == nil {
			continue
		}
		if err := forms.ValidateCondition(st.When, f.Fields); err != nil {
			return &Error{Code: 400, Msg: fmt.Sprintf("approval step %d: %v", i+1, err)}
		}
	}
	return nil
}

func (c *Service) load(ctx context.Context, p rbac.Principal, id string, a rbac.Action) (*models.Service, error) {
	s, err := c.store.GetService(ctx, id)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, errf(404, "no such service")
	}
	if !canManage(p, a, *s) {
		return nil, errf(403, "you can't change this service")
	}
	return s, nil
}

// SaveDraft stores the form being edited as the service's draft version.
func (c *Service) SaveDraft(ctx context.Context, p rbac.Principal, id string, fields []models.FormField) (*models.ServiceForm, error) {
	s, err := c.load(ctx, p, id, rbac.ActionUpdate)
	if err != nil {
		return nil, err
	}
	if s.IsLink() {
		return nil, errf(400, "link entries have no form")
	}
	norm, err := forms.ValidateDefinition(fields)
	if err != nil {
		fe, _ := err.(forms.Errors)
		return nil, &Error{Code: 400, Msg: err.Error(), Fields: fe}
	}
	fs, err := c.store.ListForms(ctx, id)
	if err != nil {
		return nil, err
	}
	version, maxV := 0, 0
	for _, f := range fs {
		if f.Version > maxV {
			maxV = f.Version
		}
		if f.Status == "draft" {
			version = f.Version
		}
	}
	if version == 0 {
		version = maxV + 1
	}
	f := &models.ServiceForm{ServiceID: id, Version: version, Status: "draft", Fields: norm, CreatedBy: p.User.ID}
	if err := c.store.SaveForm(ctx, f); err != nil {
		return nil, err
	}
	return f, nil
}

// Publish makes the draft form live (and the service, if it was a draft).
// The previous version is kept for requests already made with it.
func (c *Service) Publish(ctx context.Context, p rbac.Principal, id string) (*models.Service, error) {
	s, err := c.load(ctx, p, id, rbac.ActionUpdate)
	if err != nil {
		return nil, err
	}
	fs, err := c.store.ListForms(ctx, id)
	if err != nil {
		return nil, err
	}
	var draft *models.ServiceForm
	for i := range fs {
		if fs[i].Status == "draft" {
			draft = &fs[i]
		}
	}
	prev := s.FormVersion
	if draft != nil {
		// Approval conditions must still point at questions on the new form.
		for i, st := range s.Approvals {
			if st.When != nil {
				if err := forms.ValidateCondition(st.When, draft.Fields); err != nil {
					return nil, &Error{Code: 400, Msg: fmt.Sprintf("approval step %d: %v — update the approval chain or the form first", i+1, err)}
				}
			}
		}
		now := c.now()
		draft.Status, draft.PublishedAt = "published", &now
		if err := c.store.SaveForm(ctx, draft); err != nil {
			return nil, err
		}
		for i := range fs {
			if fs[i].Version == prev && prev != draft.Version {
				fs[i].Status = "superseded"
				if err := c.store.SaveForm(ctx, &fs[i]); err != nil {
					return nil, err
				}
			}
		}
		s.FormVersion = draft.Version
	} else if s.Status == models.ServicePublished {
		return nil, errf(409, "there are no form changes to publish")
	}
	s.Status = models.ServicePublished
	s.UpdatedBy = p.User.ID
	if err := c.store.UpdateService(ctx, s); err != nil {
		return nil, err
	}
	c.audit(ctx, p, "catalog.service_published", s, map[string]any{"form_version": s.FormVersion, "previous_version": prev})
	return s, nil
}

// DiscardDraft throws away unpublished form changes.
func (c *Service) DiscardDraft(ctx context.Context, p rbac.Principal, id string) error {
	if _, err := c.load(ctx, p, id, rbac.ActionUpdate); err != nil {
		return err
	}
	fs, err := c.store.ListForms(ctx, id)
	if err != nil {
		return err
	}
	for i := range fs {
		if fs[i].Status == "draft" {
			fs[i].Status = "discarded"
			return c.store.SaveForm(ctx, &fs[i])
		}
	}
	return errf(404, "there is no draft")
}

// SetStatus retires a service (no new requests) or brings it back.
func (c *Service) SetStatus(ctx context.Context, p rbac.Principal, id string, status models.ServiceStatus) (*models.Service, error) {
	s, err := c.load(ctx, p, id, rbac.ActionUpdate)
	if err != nil {
		return nil, err
	}
	if status != models.ServiceRetired && status != models.ServicePublished {
		return nil, errf(400, "status must be published or retired")
	}
	if status == models.ServicePublished && s.FormVersion == 0 && !s.IsLink() && s.Status == models.ServiceDraft {
		return nil, errf(409, "publish its form first")
	}
	from := s.Status
	s.Status, s.UpdatedBy = status, p.User.ID
	if err := c.store.UpdateService(ctx, s); err != nil {
		return nil, err
	}
	c.audit(ctx, p, "catalog.service_"+string(status), s, map[string]any{"from": from})
	return s, nil
}

// Delete removes a service that was never published.
func (c *Service) Delete(ctx context.Context, p rbac.Principal, id string) error {
	s, err := c.load(ctx, p, id, rbac.ActionDelete)
	if err != nil {
		return err
	}
	if s.Status != models.ServiceDraft || s.FormVersion > 0 {
		return errf(409, "published services can't be deleted; retire it instead so past requests keep their form")
	}
	if err := c.store.DeleteService(ctx, id); err != nil {
		return err
	}
	c.audit(ctx, p, "catalog.service_deleted", s, map[string]any{"name": s.Name})
	return nil
}

// Visibility scopes: "everyone" changes the item itself (needs authority over
// its owner: group scope for group-wide items); "company" hides a group-wide
// item just for the caller's company.
const (
	ForEveryone = "everyone"
	ForCompany  = "company"
)

func toggle(list []string, company string, hidden bool) []string {
	out := []string{}
	for _, t := range list {
		if t != company {
			out = append(out, t)
		}
	}
	if hidden {
		out = append(out, company)
	}
	return out
}

// companyScope checks a "hide for my company" change on a group-wide item.
func companyScope(p rbac.Principal, ownerTenant string) (string, *Error) {
	if ownerTenant != models.GroupTenantID {
		return "", errf(400, "this belongs to one company already; hide it for everyone instead")
	}
	company := p.User.TenantID
	if company == "" || company == models.GroupTenantID {
		return "", errf(400, "hiding for a company applies to a company, not the group")
	}
	if !p.CanOn(rbac.ModCatalog, rbac.ActionUpdate, rbac.Target{TenantID: company}) {
		return "", errf(403, "you can't change your company's catalog")
	}
	return company, nil
}

// SetVisibility shows or hides a service, for everyone or for the caller's
// company. Hidden services stay published: requests already made are not
// affected and the service comes back unchanged when shown again.
func (c *Service) SetVisibility(ctx context.Context, p rbac.Principal, id string, hidden bool, scope string) (*models.Service, error) {
	s, err := c.store.GetService(ctx, id)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, errf(404, "no such service")
	}
	meta := map[string]any{"scope": scope}
	switch scope {
	case ForCompany:
		company, e := companyScope(p, s.TenantID)
		if e != nil {
			return nil, e
		}
		s.HiddenFor = toggle(s.HiddenFor, company, hidden)
		meta["company"] = company
	case ForEveryone, "":
		if !canManage(p, rbac.ActionUpdate, *s) {
			return nil, errf(403, "you can't change this service's visibility")
		}
		s.Hidden = hidden
		meta["scope"] = ForEveryone
	default:
		return nil, errf(400, "scope must be everyone or company")
	}
	s.UpdatedBy = p.User.ID
	if err := c.store.UpdateService(ctx, s); err != nil {
		return nil, err
	}
	c.audit(ctx, p, map[bool]string{true: "catalog.service_hidden", false: "catalog.service_shown"}[hidden], s, meta)
	return s, nil
}

// SetHidden hides (or shows again) a group-wide service for the caller's
// company (kept for the older /hide and /show endpoints).
func (c *Service) SetHidden(ctx context.Context, p rbac.Principal, id string, hidden bool) (*models.Service, error) {
	return c.SetVisibility(ctx, p, id, hidden, ForCompany)
}

// SetCategoryVisibility shows or hides a category and, with it, every service
// in it — for everyone or for the caller's company. The services' own
// visibility settings are kept, so showing the category restores them as they
// were.
func (c *Service) SetCategoryVisibility(ctx context.Context, p rbac.Principal, id string, hidden bool, scope string) (*models.Category, error) {
	cat, err := c.category(ctx, id)
	if err != nil {
		return nil, err
	}
	if cat == nil {
		return nil, errf(404, "no such category")
	}
	owner := cat.TenantID
	if owner == "" {
		owner = models.GroupTenantID
	}
	meta := map[string]any{"scope": scope, "name": cat.Name}
	switch scope {
	case ForCompany:
		company, e := companyScope(p, owner)
		if e != nil {
			return nil, e
		}
		cat.HiddenFor = toggle(cat.HiddenFor, company, hidden)
		meta["company"] = company
	case ForEveryone, "":
		if !canManage(p, rbac.ActionUpdate, models.Service{TenantID: owner}) {
			return nil, errf(403, "you can't change this category's visibility")
		}
		cat.Hidden = hidden
		meta["scope"] = ForEveryone
	default:
		return nil, errf(400, "scope must be everyone or company")
	}
	if err := c.store.UpsertCategory(ctx, cat); err != nil {
		return nil, err
	}
	svcs, err := c.store.ListServices(ctx, "")
	if err != nil {
		return nil, err
	}
	n := 0
	for _, s := range svcs {
		if s.Category == id {
			n++
		}
	}
	meta["services_affected"] = n
	_ = c.store.CreateAudit(ctx, models.AuditEntry{
		TenantID: owner, ActorID: p.User.ID, ActorRole: p.User.PrimaryRole(),
		Action: map[bool]string{true: "catalog.category_hidden", false: "catalog.category_shown"}[hidden],
		Target: "category:" + id, Meta: meta,
	})
	return cat, nil
}

// ---- categories ---------------------------------------------------------------------

// SaveCategory creates or updates a category.
func (c *Service) SaveCategory(ctx context.Context, p rbac.Principal, cat models.Category) (*models.Category, error) {
	cat.ID = strings.TrimSpace(cat.ID)
	if cat.ID == "" {
		cat.ID = slug(cat.Name)
	}
	if !idRe.MatchString(cat.ID) {
		return nil, errf(400, "category id: use lowercase letters, digits and dashes")
	}
	cat.Name, cat.Description = clip(cat.Name, 80), clip(cat.Description, 300)
	cat.Icon, cat.Color = clip(cat.Icon, 16), clip(cat.Color, 16)
	if cat.Name == "" {
		return nil, errf(400, "a category needs a name")
	}
	if cat.TenantID == "" {
		cat.TenantID = models.GroupTenantID
	}
	probe := models.Service{TenantID: cat.TenantID}
	if !canManage(p, rbac.ActionUpdate, probe) {
		return nil, errf(403, "you can't change these categories")
	}
	// Reference code: 2–5 capital letters, unique across categories. Changing
	// it only affects requests made afterwards.
	cat.RefPrefix = strings.ToUpper(strings.TrimSpace(cat.RefPrefix))
	if cat.RefPrefix != "" {
		if !refPrefixRe.MatchString(cat.RefPrefix) {
			return nil, &Error{Code: 400, Msg: "reference code must be 2–5 letters, e.g. HR",
				Fields: forms.Errors{{Field: "ref_prefix", Message: "use 2–5 letters, e.g. HR"}}}
		}
		if cat.RefPrefix == FallbackRefPrefix {
			return nil, errf(400, "REQ is reserved for services without a category code")
		}
		all, err := c.store.ListCategories(ctx)
		if err != nil {
			return nil, err
		}
		for _, other := range all {
			if other.ID != cat.ID && other.RefPrefix == cat.RefPrefix {
				return nil, &Error{Code: 409, Msg: fmt.Sprintf("the code %s is already used by %s", cat.RefPrefix, other.Name),
					Fields: forms.Errors{{Field: "ref_prefix", Message: "already used by " + other.Name}}}
			}
		}
	}
	// Visibility only changes through SetCategoryVisibility.
	cat.Hidden, cat.HiddenFor = false, nil
	if cur, err := c.category(ctx, cat.ID); err != nil {
		return nil, err
	} else if cur != nil {
		cat.Hidden, cat.HiddenFor = cur.Hidden, cur.HiddenFor
	}
	if err := c.store.UpsertCategory(ctx, &cat); err != nil {
		return nil, err
	}
	return &cat, nil
}

// DeleteCategory removes an empty category.
func (c *Service) DeleteCategory(ctx context.Context, p rbac.Principal, id string) error {
	cats, err := c.store.ListCategories(ctx)
	if err != nil {
		return err
	}
	var cat *models.Category
	for i := range cats {
		if cats[i].ID == id {
			cat = &cats[i]
		}
	}
	if cat == nil {
		return errf(404, "no such category")
	}
	if !canManage(p, rbac.ActionDelete, models.Service{TenantID: cat.TenantID}) {
		return errf(403, "you can't delete this category")
	}
	svcs, err := c.store.ListServices(ctx, "")
	if err != nil {
		return err
	}
	for _, s := range svcs {
		if s.Category == id {
			return errf(409, "move its services to another category first")
		}
	}
	return c.store.DeleteCategory(ctx, id)
}

// ---- helpers ------------------------------------------------------------------------

func slug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > 60 {
		s = strings.Trim(s[:60], "-")
	}
	return s
}

func (c *Service) audit(ctx context.Context, p rbac.Principal, action string, s *models.Service, meta map[string]any) {
	tenant := s.TenantID
	_ = c.store.CreateAudit(ctx, models.AuditEntry{
		TenantID: tenant, ActorID: p.User.ID, ActorRole: p.User.PrimaryRole(),
		Action: action, Target: "service:" + s.ID, Meta: meta,
	})
}
