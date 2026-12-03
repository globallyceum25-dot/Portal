package catalog

import (
	"context"
	"testing"

	"lyceumconnect/backend/internal/forms"
	"lyceumconnect/backend/internal/models"
	"lyceumconnect/backend/internal/store"
)

func TestDefaults_AreValid(t *testing.T) {
	cats := map[string]bool{}
	for _, c := range DefaultCategories() {
		cats[c.ID] = true
	}
	ids := map[string]bool{}
	requests, links := 0, 0
	for _, d := range DefaultServices() {
		s := d.Service
		if ids[s.ID] {
			t.Errorf("duplicate service id %s", s.ID)
		}
		ids[s.ID] = true
		if !idRe.MatchString(s.ID) {
			t.Errorf("%s: bad id", s.ID)
		}
		if !cats[s.Category] {
			t.Errorf("%s: unknown category %q", s.ID, s.Category)
		}
		if s.IsLink() {
			links++
			if s.LinkURL == "" || len(d.Fields) > 0 {
				t.Errorf("%s: link needs a URL and no form", s.ID)
			}
			continue
		}
		requests++
		if s.Department == "" || s.SLAHours <= 0 || s.ResponseHours > s.SLAHours || s.Summary == "" {
			t.Errorf("%s: incomplete definition %+v", s.ID, s)
		}
		if n := len(d.Fields); n < 4 || n > 12 {
			t.Errorf("%s: %d fields (want 4-12)", s.ID, n)
		}
		norm, err := forms.ValidateDefinition(d.Fields)
		if err != nil {
			t.Errorf("%s: form invalid: %v", s.ID, err)
			continue
		}
		if s.ApprovalRequired != (len(s.Approvals) > 0) {
			t.Errorf("%s: ApprovalRequired out of step with Approvals", s.ID)
		}
		for i, st := range s.Approvals {
			if st.Approver == "role" && st.RoleID == "" {
				t.Errorf("%s: step %d has no role", s.ID, i+1)
			}
			if st.When != nil {
				if err := forms.ValidateCondition(st.When, norm); err != nil {
					t.Errorf("%s: approval step %d: %v", s.ID, i+1, err)
				}
			}
		}
		if s.Category == "it" && !s.LGHITReviewRequired {
			t.Errorf("%s: IT services go through LGH IT review", s.ID)
		}
	}
	for _, keep := range []string{"it-support", "email-account", "new-website", "vehicle-booking", "leave-request"} {
		if !ids[keep] {
			t.Errorf("existing backend service id %s must be kept", keep)
		}
	}
	if requests != 29 || links != 6 {
		t.Errorf("got %d request services and %d links", requests, links)
	}
}

func TestEnsureDefaults_IdempotentAndRespectsEdits(t *testing.T) {
	ctx := context.Background()
	s := store.NewMemory()
	// A pre-catalog row, as created by migration 0002.
	legacy := &models.Service{ID: "leave-request", TenantID: "lgh", Name: "Leave Request", Category: "HR", Department: "Human Resources", SLAHours: 48, ApprovalRequired: true}
	if err := s.CreateService(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	c := New(s)
	if err := c.EnsureDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	cats, _ := s.ListCategories(ctx)
	svcs, _ := s.ListServices(ctx, "")
	if len(cats) != 6 || len(svcs) != len(DefaultServices()) {
		t.Fatalf("got %d categories, %d services", len(cats), len(svcs))
	}
	up, _ := s.GetService(ctx, "leave-request")
	if up.Category != "hr" || up.FormVersion != 1 || up.Summary == "" || len(up.Approvals) != 1 {
		t.Fatalf("legacy leave-request not upgraded: %+v", up)
	}
	if f, _ := s.GetForm(ctx, "leave-request", 1); f == nil || f.Status != "published" || len(f.Fields) == 0 {
		t.Fatalf("leave-request form not published: %+v", f)
	}
	if f, _ := s.GetForm(ctx, "policies-doc", 1); f != nil {
		t.Fatal("links should have no form")
	}

	// An administrator edits a service; a second run must not undo it.
	edited, _ := s.GetService(ctx, "it-support")
	edited.Name, edited.SLAHours = "IT Help Desk", 6
	if err := s.UpdateService(ctx, edited); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCategory(ctx, "comm"); err != nil { // and a category is customised
		t.Fatal(err)
	}
	custom := &models.Category{ID: "comm", TenantID: "lgh", Name: "News"}
	_ = s.UpsertCategory(ctx, custom)
	if err := c.EnsureDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	again, _ := s.GetService(ctx, "it-support")
	if again.Name != "IT Help Desk" || again.SLAHours != 6 {
		t.Fatalf("admin edit overwritten: %+v", again)
	}
	cats2, _ := s.ListCategories(ctx)
	svcs2, _ := s.ListServices(ctx, "")
	if len(cats2) != 6 || len(svcs2) != len(svcs) {
		t.Fatalf("second run changed counts: %d categories, %d services", len(cats2), len(svcs2))
	}
	for _, cat := range cats2 {
		if cat.ID == "comm" && cat.Name != "News" {
			t.Fatal("customised category overwritten")
		}
	}
}
