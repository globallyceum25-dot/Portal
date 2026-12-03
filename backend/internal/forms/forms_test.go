package forms

import (
	"errors"
	"strings"
	"testing"
	"time"

	"lyceumconnect/backend/internal/models"
)

func f64(v float64) *float64 { return &v }

var leaveForm = []models.FormField{
	{Key: "leave_type", Type: Select, Label: "Leave type", Required: true, Options: []models.FieldOption{{Value: "annual", Label: "Annual"}, {Value: "medical", Label: "Medical"}}},
	{Key: "dates", Type: DateRange, Label: "Dates", Required: true, Min: f64(0)},
	{Key: "medical_cert", Type: File, Label: "Medical certificate", Required: true, ShowIf: &models.Condition{Field: "leave_type", Op: "equals", Value: "medical"}},
	{Key: "reason", Type: Textarea, Label: "Reason", MaxLength: 200},
	{Key: "cover", Type: Email, Label: "Who covers for you"},
	{Key: "nic", Type: Text, Label: "NIC", PII: true, Pattern: `^[0-9]{9}[VvXx]$|^[0-9]{12}$`, PatternHint: "use your NIC number"},
	{Key: "agree", Type: Checkbox, Label: "I confirm the details", Required: true},
}

func TestValidateDefinition(t *testing.T) {
	norm, err := ValidateDefinition(leaveForm)
	if err != nil {
		t.Fatal(err)
	}
	if norm[2].MaxSizeMB != DefaultFileMB || norm[2].MaxFiles != 1 || len(norm[2].Accept) == 0 {
		t.Fatalf("file defaults not applied: %+v", norm[2])
	}
	bad := []models.FormField{
		{Key: "Bad Key", Type: Text, Label: "x"},
		{Key: "a", Type: "colour", Label: "x"},
		{Key: "b", Type: Select, Label: "x"},
		{Key: "c", Type: Text, Label: "x", ShowIf: &models.Condition{Field: "later", Op: "equals"}},
		{Key: "d", Type: File, Label: "x", Accept: []string{"exe"}},
		{Key: "d", Type: Text, Label: "dup"},
		{Key: "e", Type: Text, Label: "x", Pattern: "("},
	}
	_, err = ValidateDefinition(bad)
	var fe Errors
	if !errors.As(err, &fe) || len(fe) < 7 {
		t.Fatalf("expected every problem reported, got %v", err)
	}
}

func TestValidateAnswers(t *testing.T) {
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	files := func(f models.FormField, id string) error {
		if id != "upl_ok" {
			return errors.New("unknown upload")
		}
		return nil
	}

	// Annual leave: the certificate is hidden, so not required (and ignored if sent).
	res, err := Validate(leaveForm, map[string]any{
		"leave_type": "annual", "dates": map[string]any{"from": "2026-12-10", "to": "2026-12-12"},
		"medical_cert": []any{"upl_bad"}, "nic": "901234567V", "agree": true, "unknown": "dropped",
	}, now, files)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := res.Values["medical_cert"]; ok {
		t.Fatal("hidden field was kept")
	}
	if _, ok := res.Values["unknown"]; ok {
		t.Fatal("unknown field was kept")
	}
	if d := res.Values["dates"].(map[string]any)["days"]; d != 3 {
		t.Fatalf("date range days = %v", d)
	}
	for _, a := range res.Answers {
		if a.Key == "nic" && !strings.HasPrefix(a.Display, "••") {
			t.Fatalf("PII field not masked in display: %q", a.Display)
		}
	}

	// Medical leave: certificate now required; bad answers all reported.
	_, err = Validate(leaveForm, map[string]any{
		"leave_type": "medical", "dates": map[string]any{"from": "2026-12-01", "to": "2026-11-30"},
		"cover": "not-an-email", "nic": "123", "reason": strings.Repeat("x", 201),
	}, now, files)
	var fe Errors
	if !errors.As(err, &fe) {
		t.Fatalf("expected errors, got %v", err)
	}
	got := map[string]bool{}
	for _, e := range fe {
		got[e.Field] = true
	}
	for _, k := range []string{"dates", "medical_cert", "cover", "nic", "reason", "agree"} {
		if !got[k] {
			t.Errorf("missing error for %s (got %v)", k, fe)
		}
	}

	// A bad upload id is rejected.
	_, err = Validate(leaveForm, map[string]any{
		"leave_type": "medical", "dates": map[string]any{"from": "2026-12-10", "to": "2026-12-10"},
		"medical_cert": []any{"upl_bad"}, "agree": true,
	}, now, files)
	if err == nil || !strings.Contains(err.Error(), "unknown upload") {
		t.Fatalf("bad upload accepted: %v", err)
	}
}

func TestEvaluate(t *testing.T) {
	v := map[string]any{"amount": 75000.0, "items": []string{"laptop", "mouse"}, "type": "annual", "dates": map[string]any{"days": 6}}
	cases := []struct {
		c    models.Condition
		want bool
	}{
		{models.Condition{Field: "amount", Op: "gt", Value: 50000}, true},
		{models.Condition{Field: "amount", Op: "lte", Value: "50000"}, false},
		{models.Condition{Field: "items", Op: "contains", Value: "laptop"}, true},
		{models.Condition{Field: "type", Op: "in", Value: []any{"annual", "casual"}}, true},
		{models.Condition{Field: "type", Op: "not_equals", Value: "annual"}, false},
		{models.Condition{Field: "dates", Op: "gt", Value: 5}, true},
		{models.Condition{Field: "missing", Op: "filled"}, false},
		{models.Condition{Field: "missing", Op: "empty"}, true},
	}
	for _, c := range cases {
		if got := Evaluate(&c.c, v); got != c.want {
			t.Errorf("%+v: got %v", c.c, got)
		}
	}
}
