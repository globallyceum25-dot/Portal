// Package forms is the request-form engine: it validates form definitions
// built by catalog managers, evaluates show-if conditions, and validates and
// normalises submitted answers on the server (the browser's checks are a
// convenience only — OWASP ASVS V5 input validation).
package forms

import (
	"fmt"
	"math"
	"net/mail"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"lyceumconnect/backend/internal/models"
)

// Field types.
const (
	Text        = "text"
	Textarea    = "textarea"
	Number      = "number"
	Currency    = "currency"
	Email       = "email"
	Phone       = "phone"
	Date        = "date"
	DateTime    = "datetime"
	Time        = "time"
	DateRange   = "date_range"
	Select      = "select"
	MultiSelect = "multiselect"
	Radio       = "radio"
	Checkbox    = "checkbox"
	Checkboxes  = "checkboxes"
	File        = "file"
	Section     = "section" // heading, no answer
	Info        = "info"    // explanatory text, no answer
)

// Types lists every field type with a short description, for the builder.
var Types = []struct{ Type, Label string }{
	{Text, "Short text"}, {Textarea, "Long text"}, {Number, "Number"}, {Currency, "Amount (money)"},
	{Email, "Email"}, {Phone, "Phone"}, {Date, "Date"}, {DateTime, "Date and time"}, {Time, "Time"},
	{DateRange, "Date range"}, {Select, "Dropdown"}, {Radio, "Single choice"}, {MultiSelect, "Multi-select dropdown"},
	{Checkboxes, "Checklist"}, {Checkbox, "Yes/no tick box"}, {File, "File upload"},
	{Section, "Section heading"}, {Info, "Information text"},
}

var typeSet = func() map[string]bool {
	m := map[string]bool{}
	for _, t := range Types {
		m[t.Type] = true
	}
	return m
}()

func choiceType(t string) bool {
	return t == Select || t == Radio || t == MultiSelect || t == Checkboxes
}
func noAnswer(t string) bool { return t == Section || t == Info }

// Ops are the condition operators.
var Ops = []string{"equals", "not_equals", "in", "not_in", "gt", "gte", "lt", "lte", "filled", "empty", "contains"}

// AllowedExtensions are the file types a form may accept. Executables,
// scripts and archives are never accepted.
var AllowedExtensions = []string{"pdf", "jpg", "jpeg", "png", "webp", "heic", "gif", "doc", "docx", "xls", "xlsx", "csv", "ppt", "pptx", "txt"}

const (
	MaxFields        = 60
	MaxFileSizeMB    = 25
	DefaultFileMB    = 10
	MaxFilesPerField = 10
)

var keyRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// FieldError is a problem with one field (definition or answer).
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Errors is a list of field errors.
type Errors []FieldError

func (e Errors) Error() string {
	parts := make([]string, 0, len(e))
	for _, fe := range e {
		if fe.Field != "" {
			parts = append(parts, fe.Field+": "+fe.Message)
		} else {
			parts = append(parts, fe.Message)
		}
	}
	return strings.Join(parts, "; ")
}

func (e *Errors) add(field, format string, a ...any) {
	*e = append(*e, FieldError{Field: field, Message: fmt.Sprintf(format, a...)})
}

// ---- definitions --------------------------------------------------------------------

// ValidateDefinition checks a form built in the catalog admin and normalises
// it (trims text, lower-cases extensions, applies size defaults).
func ValidateDefinition(fields []models.FormField) ([]models.FormField, error) {
	var errs Errors
	if len(fields) > MaxFields {
		errs.add("", "a form can have at most %d fields", MaxFields)
	}
	seen := map[string]models.FormField{}
	out := make([]models.FormField, 0, len(fields))
	for i, f := range fields {
		f.Key = strings.TrimSpace(f.Key)
		f.Type = strings.TrimSpace(f.Type)
		f.Label = strings.TrimSpace(f.Label)
		f.Help = strings.TrimSpace(f.Help)
		name := f.Key
		if name == "" {
			name = fmt.Sprintf("field %d", i+1)
		}
		if !keyRe.MatchString(f.Key) {
			errs.add(name, "key must start with a letter and use only a-z, 0-9 and _ (max 40)")
		}
		if _, dup := seen[f.Key]; dup {
			errs.add(name, "key is used twice")
		}
		if !typeSet[f.Type] {
			errs.add(name, "unknown field type %q", f.Type)
		}
		if f.Label == "" {
			errs.add(name, "needs a label")
		}
		if noAnswer(f.Type) {
			f.Required, f.Options, f.PII = false, nil, false
		}
		if choiceType(f.Type) {
			if len(f.Options) == 0 {
				errs.add(name, "needs at least one option")
			}
			vals := map[string]bool{}
			for j, o := range f.Options {
				o.Value, o.Label = strings.TrimSpace(o.Value), strings.TrimSpace(o.Label)
				if o.Value == "" {
					o.Value = o.Label
				}
				if o.Label == "" {
					o.Label = o.Value
				}
				if o.Value == "" {
					errs.add(name, "option %d is empty", j+1)
				}
				if vals[o.Value] {
					errs.add(name, "option %q appears twice", o.Value)
				}
				vals[o.Value] = true
				f.Options[j] = o
			}
		} else {
			f.Options = nil
		}
		if f.Pattern != "" {
			if f.Type != Text {
				errs.add(name, "a pattern only applies to short text")
			} else if _, err := regexp.Compile(f.Pattern); err != nil {
				errs.add(name, "pattern is not a valid regular expression")
			}
		}
		if f.MinLength < 0 || f.MaxLength < 0 || (f.MaxLength > 0 && f.MinLength > f.MaxLength) {
			errs.add(name, "length limits are inconsistent")
		}
		if f.Min != nil && f.Max != nil && *f.Min > *f.Max {
			errs.add(name, "minimum is greater than maximum")
		}
		if f.Type == Currency && f.Currency == "" {
			f.Currency = "LKR"
		}
		if f.Type == File {
			if f.MaxSizeMB <= 0 {
				f.MaxSizeMB = DefaultFileMB
			}
			if f.MaxSizeMB > MaxFileSizeMB {
				errs.add(name, "files can be at most %d MB", MaxFileSizeMB)
			}
			if f.MaxFiles <= 0 {
				f.MaxFiles = 1
			}
			if f.MaxFiles > MaxFilesPerField {
				errs.add(name, "at most %d files per field", MaxFilesPerField)
			}
			if len(f.Accept) == 0 {
				f.Accept = []string{"pdf", "jpg", "jpeg", "png"}
			}
			for j, ext := range f.Accept {
				ext = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ext), "."))
				f.Accept[j] = ext
				if !contains(AllowedExtensions, ext) {
					errs.add(name, "file type %q is not allowed", ext)
				}
			}
		} else {
			f.Accept, f.MaxSizeMB, f.MaxFiles = nil, 0, 0
		}
		if f.Width != "" && f.Width != "full" && f.Width != "half" {
			f.Width = ""
		}
		if f.ShowIf != nil {
			validateCondition(&errs, name, f.ShowIf, seen)
		}
		seen[f.Key] = f
		out = append(out, f)
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return out, nil
}

// ValidateCondition checks an approval-step condition against a form.
func ValidateCondition(c *models.Condition, fields []models.FormField) error {
	var errs Errors
	known := map[string]models.FormField{}
	for _, f := range fields {
		known[f.Key] = f
	}
	validateCondition(&errs, "condition", c, known)
	if len(errs) > 0 {
		return errs
	}
	return nil
}

func validateCondition(errs *Errors, name string, c *models.Condition, earlier map[string]models.FormField) {
	ref, ok := earlier[c.Field]
	if !ok {
		errs.add(name, "condition refers to %q, which isn't an earlier question", c.Field)
		return
	}
	if noAnswer(ref.Type) {
		errs.add(name, "condition can't depend on a heading or information text")
	}
	if !contains(Ops, c.Op) {
		errs.add(name, "unknown condition operator %q", c.Op)
	}
}

// ---- answers ------------------------------------------------------------------------

// Result is a validated submission.
type Result struct {
	Values  map[string]any  // cleaned values of visible fields
	Answers []models.Answer // label + display snapshot, in form order
	FileIDs map[string][]string
}

// FileCheck validates one uploaded file ID for a field; the caller looks the
// upload up and checks ownership, size and type.
type FileCheck func(field models.FormField, uploadID string) error

// Validate checks submitted answers against a form, skipping fields hidden by
// their conditions. It returns every problem at once, keyed by field.
func Validate(fields []models.FormField, raw map[string]any, now time.Time, checkFile FileCheck) (*Result, error) {
	var errs Errors
	res := &Result{Values: map[string]any{}, FileIDs: map[string][]string{}}
	for _, f := range fields {
		if noAnswer(f.Type) {
			continue
		}
		if f.ShowIf != nil && !Evaluate(f.ShowIf, res.Values) {
			continue // hidden: ignore whatever was sent
		}
		v, present := raw[f.Key]
		val, display, err := clean(f, v, present, now)
		if err != "" {
			errs.add(f.Key, "%s", err)
			continue
		}
		if val == nil {
			continue
		}
		if f.Type == File {
			ids := val.([]string)
			for _, id := range ids {
				if checkFile == nil {
					errs.add(f.Key, "file uploads aren't available")
					break
				}
				if err := checkFile(f, id); err != nil {
					errs.add(f.Key, "%v", err)
				}
			}
			res.FileIDs[f.Key] = ids
		}
		res.Values[f.Key] = val
		res.Answers = append(res.Answers, models.Answer{Key: f.Key, Label: f.Label, Type: f.Type, Value: val, Display: display})
	}
	// Anything sent for a field that doesn't exist is ignored, never stored.
	if len(errs) > 0 {
		return nil, errs
	}
	return res, nil
}

func isEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	case []string:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	case bool:
		return !x
	}
	return false
}

var phoneRe = regexp.MustCompile(`^\+?[0-9][0-9 ()\-]{5,19}$`)
var timeRe = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// clean validates one answer. It returns (nil, "", "") for an optional empty
// answer, or an error message.
func clean(f models.FormField, v any, present bool, now time.Time) (any, string, string) {
	if !present || isEmpty(v) {
		if f.Required {
			if f.Type == Checkbox {
				return nil, "", "must be ticked"
			}
			return nil, "", "is required"
		}
		if f.Type == Checkbox && present {
			return false, "No", ""
		}
		return nil, "", ""
	}
	switch f.Type {
	case Text, Textarea, Email, Phone:
		s, ok := v.(string)
		if !ok {
			return nil, "", "must be text"
		}
		s = strings.TrimSpace(s)
		n := len([]rune(s))
		limit := f.MaxLength
		if limit == 0 {
			limit = map[bool]int{true: 5000, false: 300}[f.Type == Textarea]
		}
		if n > limit {
			return nil, "", fmt.Sprintf("must be at most %d characters", limit)
		}
		if f.MinLength > 0 && n < f.MinLength {
			return nil, "", fmt.Sprintf("must be at least %d characters", f.MinLength)
		}
		if f.Type == Email {
			if a, err := mail.ParseAddress(s); err != nil || a.Address != s {
				return nil, "", "must be a valid email address"
			}
		}
		if f.Type == Phone && !phoneRe.MatchString(s) {
			return nil, "", "must be a valid phone number"
		}
		if f.Pattern != "" {
			if re, err := regexp.Compile(f.Pattern); err == nil && !re.MatchString(s) {
				if f.PatternHint != "" {
					return nil, "", f.PatternHint
				}
				return nil, "", "is not in the expected format"
			}
		}
		return s, mask(f, s), ""
	case Number, Currency:
		x, ok := number(v)
		if !ok || math.IsNaN(x) || math.IsInf(x, 0) {
			return nil, "", "must be a number"
		}
		if f.Min != nil && x < *f.Min {
			return nil, "", fmt.Sprintf("must be at least %s", fmtNum(*f.Min))
		}
		if f.Max != nil && x > *f.Max {
			return nil, "", fmt.Sprintf("must be at most %s", fmtNum(*f.Max))
		}
		if f.Type == Currency {
			x = math.Round(x*100) / 100
			return x, f.Currency + " " + strconv.FormatFloat(x, 'f', 2, 64), ""
		}
		return x, fmtNum(x), ""
	case Date:
		s, _ := v.(string)
		d, err := time.Parse("2006-01-02", s)
		if err != nil {
			return nil, "", "must be a date (YYYY-MM-DD)"
		}
		if msg := dateBounds(f, d, now); msg != "" {
			return nil, "", msg
		}
		return s, d.Format("2 Jan 2006"), ""
	case DateTime:
		s, _ := v.(string)
		d, err := parseDateTime(s)
		if err != nil {
			return nil, "", "must be a date and time"
		}
		if msg := dateBounds(f, d, now); msg != "" {
			return nil, "", msg
		}
		return s, d.Format("2 Jan 2006, 15:04"), ""
	case Time:
		s, _ := v.(string)
		if !timeRe.MatchString(s) {
			return nil, "", "must be a time (HH:MM)"
		}
		return s, s, ""
	case DateRange:
		m, ok := v.(map[string]any)
		if !ok {
			return nil, "", "must have a start and end date"
		}
		fs, _ := m["from"].(string)
		ts, _ := m["to"].(string)
		from, err1 := time.Parse("2006-01-02", fs)
		to, err2 := time.Parse("2006-01-02", ts)
		if err1 != nil || err2 != nil {
			return nil, "", "must have a start and end date (YYYY-MM-DD)"
		}
		if to.Before(from) {
			return nil, "", "end date is before the start date"
		}
		if msg := dateBounds(f, from, now); msg != "" {
			return nil, "", msg
		}
		days := int(to.Sub(from).Hours()/24) + 1
		return map[string]any{"from": fs, "to": ts, "days": days},
			fmt.Sprintf("%s – %s (%d day%s)", from.Format("2 Jan 2006"), to.Format("2 Jan 2006"), days, map[bool]string{true: "", false: "s"}[days == 1]), ""
	case Select, Radio:
		s, _ := v.(string)
		if o, ok := option(f, s); ok {
			return s, o.Label, ""
		}
		return nil, "", "choose one of the listed options"
	case MultiSelect, Checkboxes:
		list, ok := strings_(v)
		if !ok {
			return nil, "", "choose from the listed options"
		}
		var labels []string
		seen := map[string]bool{}
		var vals []string
		for _, s := range list {
			o, ok := option(f, s)
			if !ok {
				return nil, "", fmt.Sprintf("%q isn't one of the options", s)
			}
			if !seen[s] {
				seen[s] = true
				vals = append(vals, s)
				labels = append(labels, o.Label)
			}
		}
		return vals, strings.Join(labels, ", "), ""
	case Checkbox:
		b, ok := v.(bool)
		if !ok {
			return nil, "", "must be yes or no"
		}
		return b, map[bool]string{true: "Yes", false: "No"}[b], ""
	case File:
		ids, ok := strings_(v)
		if !ok {
			return nil, "", "must be a list of uploaded files"
		}
		limit := f.MaxFiles
		if limit <= 0 {
			limit = 1
		}
		if len(ids) > limit {
			return nil, "", fmt.Sprintf("at most %d file(s)", limit)
		}
		return ids, fmt.Sprintf("%d file(s)", len(ids)), ""
	}
	return nil, "", "unsupported field"
}

func mask(f models.FormField, s string) string {
	if !f.PII {
		return s
	}
	r := []rune(s)
	if len(r) <= 4 {
		return "••••"
	}
	return strings.Repeat("•", len(r)-4) + string(r[len(r)-4:])
}

func dateBounds(f models.FormField, d, now time.Time) string {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
	if f.Min != nil && day.Before(today.AddDate(0, 0, int(*f.Min))) {
		if *f.Min == 0 {
			return "can't be in the past"
		}
		return fmt.Sprintf("must be at least %d day(s) from today", int(*f.Min))
	}
	if f.Max != nil && day.After(today.AddDate(0, 0, int(*f.Max))) {
		return fmt.Sprintf("must be within %d day(s) from today", int(*f.Max))
	}
	return ""
}

func parseDateTime(s string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("bad datetime")
}

func option(f models.FormField, v string) (models.FieldOption, bool) {
	for _, o := range f.Options {
		if o.Value == v {
			return o, true
		}
	}
	return models.FieldOption{}, false
}

func number(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(x), ",", ""), 64)
		return f, err == nil
	}
	return 0, false
}

func strings_(v any) ([]string, bool) {
	switch x := v.(type) {
	case []string:
		return x, true
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			s, ok := e.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	case string:
		return []string{x}, true
	}
	return nil, false
}

func fmtNum(x float64) string { return strconv.FormatFloat(x, 'f', -1, 64) }

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// ---- conditions ---------------------------------------------------------------------

// Evaluate reports whether a condition holds for the given (cleaned) answers.
func Evaluate(c *models.Condition, values map[string]any) bool {
	if c == nil {
		return true
	}
	v, ok := values[c.Field]
	switch c.Op {
	case "filled":
		return ok && !isEmpty(v)
	case "empty":
		return !ok || isEmpty(v)
	}
	if !ok {
		return c.Op == "not_equals" || c.Op == "not_in"
	}
	switch c.Op {
	case "equals":
		return eq(v, c.Value)
	case "not_equals":
		return !eq(v, c.Value)
	case "in", "not_in":
		list, _ := strings_(c.Value)
		hit := false
		for _, s := range list {
			if eq(v, s) {
				hit = true
			}
		}
		return hit == (c.Op == "in")
	case "contains":
		if list, ok := strings_(v); ok {
			want := fmt.Sprint(c.Value)
			for _, s := range list {
				if s == want {
					return true
				}
			}
			return false
		}
		return strings.Contains(strings.ToLower(fmt.Sprint(v)), strings.ToLower(fmt.Sprint(c.Value)))
	case "gt", "gte", "lt", "lte":
		a, ok1 := comparable(v)
		b, ok2 := comparable(c.Value)
		if !ok1 || !ok2 {
			return false
		}
		switch c.Op {
		case "gt":
			return a > b
		case "gte":
			return a >= b
		case "lt":
			return a < b
		default:
			return a <= b
		}
	}
	return false
}

// comparable turns numbers, and date ranges (by their length in days), into
// a float for gt/lt comparisons.
func comparable(v any) (float64, bool) {
	if m, ok := v.(map[string]any); ok {
		if d, ok := m["days"]; ok {
			return number(d)
		}
		return 0, false
	}
	if b, ok := v.(bool); ok {
		return map[bool]float64{true: 1}[b], true
	}
	return number(v)
}

func eq(v, want any) bool {
	if b, ok := v.(bool); ok {
		switch w := want.(type) {
		case bool:
			return b == w
		case string:
			return strconv.FormatBool(b) == strings.ToLower(w)
		}
	}
	if a, ok := number(v); ok {
		if b, ok := number(want); ok {
			return a == b
		}
	}
	return fmt.Sprint(v) == fmt.Sprint(want)
}

// Keys lists the answerable field keys of a form, sorted (used in tests).
func Keys(fields []models.FormField) []string {
	var out []string
	for _, f := range fields {
		if !noAnswer(f.Type) {
			out = append(out, f.Key)
		}
	}
	sort.Strings(out)
	return out
}
