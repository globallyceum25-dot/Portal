package catalog

import (
	"context"
	"fmt"

	"lyceumconnect/backend/internal/forms"
	"lyceumconnect/backend/internal/models"
)

// Default catalog content: the categories and services the portal starts
// with, each with a form tailored to the request. This is configuration, not
// sample data — catalog managers edit, retire or replace any of it in the
// portal, and EnsureDefaults never overwrites their changes.

// DefaultCategories are the catalog's starting categories.
func DefaultCategories() []models.Category {
	g := models.GroupTenantID
	return []models.Category{
		{ID: "hr", TenantID: g, RefPrefix: "HR", Name: "Human Resources", Icon: "👥", Color: "#4F6EF7", Sort: 10,
			Description: "Manage your HR needs, personnel info, and employee services."},
		{ID: "it", TenantID: g, RefPrefix: "IT", Name: "Information Technology", Icon: "💻", Color: "#8B5CF6", Sort: 20,
			Description: "Technical support, hardware, software, and IT infrastructure."},
		{ID: "facility", TenantID: g, RefPrefix: "FM", Name: "Facility Management", Icon: "🏢", Color: "#14B8A6", Sort: 30,
			Description: "Building maintenance, facilities, and physical repairs."},
		{ID: "admin", TenantID: g, RefPrefix: "ADM", Name: "Administration", Icon: "📋", Color: "#F59E0B", Sort: 40,
			Description: "Administrative support, bookings, and logistics."},
		{ID: "knowledge", TenantID: g, RefPrefix: "KC", Name: "Knowledge Center", Icon: "📚", Color: "#22C55E", Sort: 50,
			Description: "Access policies, SOP procedures, and templates."},
		{ID: "comm", TenantID: g, RefPrefix: "COM", Name: "Communications", Icon: "📣", Color: "#EF4444", Sort: 60,
			Description: "Latest company circulars, events, and awards postings."},
	}
}

// DefaultService is a starting service and its form.
type DefaultService struct {
	Service models.Service
	Fields  []models.FormField
}

// ---- small builders -------------------------------------------------------------------

// o builds options from value/label pairs.
func o(pairs ...string) []models.FieldOption {
	out := make([]models.FieldOption, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, models.FieldOption{Value: pairs[i], Label: pairs[i+1]})
	}
	return out
}

func num(v float64) *float64 { return &v }

func cond(field, op string, value any) *models.Condition {
	return &models.Condition{Field: field, Op: op, Value: value}
}

func lineManager() models.ApprovalStep {
	return models.ApprovalStep{Name: "Line manager", Approver: "line_manager"}
}

const nicPattern = `^([0-9]{9}[VvXx]|[0-9]{12})$`
const nicHint = "enter a valid NIC number (e.g. 912345678V or 199123456789)"

var locations = o("hq", "HQ - Main Building", "campus_a", "Campus A", "campus_b", "Campus B", "other", "Other location")

// The ITIL priority matrix inputs for IT incidents.
func impactField() models.FormField {
	return models.FormField{Key: "impact", Type: forms.Select, Label: "Who is affected?", Required: true, Width: "half",
		Options: o("single_user", "Just me", "team", "My team or department", "company", "The whole company or a critical service")}
}

func urgencyField() models.FormField {
	return models.FormField{Key: "urgency", Type: forms.Select, Label: "How urgent is it?", Required: true, Width: "half",
		Options: o("low", "It can wait", "medium", "It slows my work", "high", "I can't work at all")}
}

func photosField(help string) models.FormField {
	return models.FormField{Key: "photos", Type: forms.File, Label: "Photos", Help: help,
		Accept: []string{"jpg", "jpeg", "png", "heic"}, MaxSizeMB: 10, MaxFiles: 3}
}

func locationFields() []models.FormField {
	return []models.FormField{
		{Key: "location", Type: forms.Select, Label: "Building", Required: true, Width: "half", Options: locations},
		{Key: "location_other", Type: forms.Text, Label: "Which location?", Required: true, Width: "half", ShowIf: cond("location", "equals", "other")},
		{Key: "floor_room", Type: forms.Text, Label: "Floor and room", Required: true, Width: "half", Placeholder: "e.g. 2nd floor, Finance office", MaxLength: 120},
	}
}

func svc(id, cat, name, summary, icon, dept string, sla, resp int, keywords ...string) models.Service {
	return models.Service{
		ID: id, TenantID: models.GroupTenantID, Category: cat, Name: name, Summary: summary, Icon: icon,
		Department: dept, SLAHours: sla, ResponseHours: resp, Keywords: keywords,
		Status: models.ServicePublished, FormVersion: 1,
	}
}

func it(s models.Service) models.Service {
	s.LGHITReviewRequired = true
	return s
}

func approvals(s models.Service, steps ...models.ApprovalStep) models.Service {
	s.Approvals = steps
	s.ApprovalRequired = len(steps) > 0
	return s
}

func link(id, cat, name, summary, icon, url string, keywords ...string) DefaultService {
	return DefaultService{Service: models.Service{
		ID: id, TenantID: models.GroupTenantID, Category: cat, Name: name, Summary: summary, Icon: icon,
		Kind: "link", LinkURL: url, Keywords: keywords, Status: models.ServicePublished,
	}}
}

// ---- the catalog ------------------------------------------------------------------------

// DefaultServices are the catalog's starting services and forms.
func DefaultServices() []DefaultService {
	const hr, itDept, fac, adm = "Human Resources", "IT", "Facility", "Administration"
	return []DefaultService{
		// ---------------- Human Resources ----------------
		{svc("service-letter", "hr", "Service Letter Request",
			"Request official employee letters, experience letters, or salary details.", "📄", hr, 48, 8,
			"letter", "salary", "experience", "certificate"),
			[]models.FormField{
				{Key: "letter_type", Type: forms.Select, Label: "Type of letter", Required: true, Width: "half",
					Options: o("service", "Service letter", "experience", "Experience letter", "salary", "Salary certificate", "other", "Other")},
				{Key: "letter_other", Type: forms.Text, Label: "Describe the letter you need", Required: true, ShowIf: cond("letter_type", "equals", "other"), MaxLength: 200},
				{Key: "addressed_to", Type: forms.Text, Label: "Addressed to", Required: true, Placeholder: "e.g. The Manager, Commercial Bank – Kandy branch", MaxLength: 200},
				{Key: "purpose", Type: forms.Select, Label: "Purpose", Required: true, Width: "half",
					Options: o("bank", "Bank or loan", "visa", "Visa or embassy", "rental", "Rental or lease", "education", "Higher education", "other", "Other")},
				{Key: "include_salary", Type: forms.Checkbox, Label: "Include my salary details"},
				{Key: "language", Type: forms.Radio, Label: "Language", Required: true, Default: "en",
					Options: o("en", "English", "si", "Sinhala", "ta", "Tamil")},
				{Key: "delivery", Type: forms.Radio, Label: "How do you want it?", Required: true,
					Options: o("email", "Email (signed PDF)", "pickup", "Collect a printed copy from HR")},
				{Key: "needed_by", Type: forms.Date, Label: "Needed by", Min: num(0), Width: "half"},
				{Key: "notes", Type: forms.Textarea, Label: "Anything else HR should know", MaxLength: 1000},
			}},
		{svc("emp-confirm", "hr", "Employment Confirmation Letter",
			"Employment status validation letters for banks or visa processing.", "💼", hr, 48, 8,
			"confirmation", "employment", "bank", "visa"),
			[]models.FormField{
				{Key: "organisation", Type: forms.Text, Label: "Organisation the letter is for", Required: true, MaxLength: 200},
				{Key: "purpose", Type: forms.Select, Label: "Purpose", Required: true, Width: "half",
					Options: o("bank", "Bank or loan", "visa", "Visa", "embassy", "Embassy", "other", "Other")},
				{Key: "visa_country", Type: forms.Text, Label: "Country you're applying to", Required: true, Width: "half", ShowIf: cond("purpose", "in", []any{"visa", "embassy"})},
				{Key: "include_salary", Type: forms.Checkbox, Label: "Include my salary details"},
				{Key: "needed_by", Type: forms.Date, Label: "Needed by", Min: num(0), Width: "half"},
				{Key: "delivery", Type: forms.Radio, Label: "How do you want it?", Required: true,
					Options: o("email", "Email (signed PDF)", "pickup", "Collect a printed copy from HR")},
			}},
		{svc("bcard", "hr", "B Card Services",
			"Medical benefits card management, card replacement, or family registration.", "💳", hr, 72, 8,
			"medical", "insurance", "benefits", "dependant"),
			[]models.FormField{
				{Key: "request_type", Type: forms.Select, Label: "What do you need?", Required: true,
					Options: o("new", "New card", "replace", "Replace my card", "add_dependant", "Add a family member", "remove_dependant", "Remove a family member")},
				{Key: "replace_reason", Type: forms.Radio, Label: "Why replace it?", Required: true, ShowIf: cond("request_type", "equals", "replace"),
					Options: o("lost", "Lost", "damaged", "Damaged", "details_changed", "My details changed")},
				{Key: "dependant_name", Type: forms.Text, Label: "Family member's full name", Required: true, PII: true, Width: "half", ShowIf: cond("request_type", "in", []any{"add_dependant", "remove_dependant"})},
				{Key: "dependant_relationship", Type: forms.Select, Label: "Relationship", Required: true, Width: "half", ShowIf: cond("request_type", "in", []any{"add_dependant", "remove_dependant"}),
					Options: o("spouse", "Spouse", "child", "Child", "parent", "Parent")},
				{Key: "dependant_dob", Type: forms.Date, Label: "Family member's date of birth", Required: true, PII: true, Width: "half", ShowIf: cond("request_type", "equals", "add_dependant")},
				{Key: "supporting_docs", Type: forms.File, Label: "Birth or marriage certificate", Required: true, ShowIf: cond("request_type", "equals", "add_dependant"),
					Accept: []string{"pdf", "jpg", "jpeg", "png"}, MaxSizeMB: 10, MaxFiles: 3},
				{Key: "notes", Type: forms.Textarea, Label: "Notes", MaxLength: 1000},
			}},
		{approvals(svc("personnel-change", "hr", "Personnel Information Change",
			"Update legal status, marriage status, qualifications, or department details.", "👤", hr, 24, 4,
			"personal", "details", "marital", "address", "qualification")),
			[]models.FormField{
				{Key: "change_type", Type: forms.Checkboxes, Label: "What has changed?", Required: true,
					Options: o("name", "Name", "marital_status", "Marital status", "address", "Home address", "qualifications", "Qualifications", "nic", "NIC number")},
				{Key: "new_name", Type: forms.Text, Label: "New full name", Required: true, PII: true, ShowIf: cond("change_type", "contains", "name"), MaxLength: 150},
				{Key: "marital_status", Type: forms.Select, Label: "Marital status", Required: true, Width: "half", ShowIf: cond("change_type", "contains", "marital_status"),
					Options: o("single", "Single", "married", "Married", "divorced", "Divorced", "widowed", "Widowed")},
				{Key: "new_address", Type: forms.Textarea, Label: "New home address", Required: true, PII: true, ShowIf: cond("change_type", "contains", "address"), MaxLength: 300},
				{Key: "qualification", Type: forms.Text, Label: "Qualification and awarding institute", Required: true, ShowIf: cond("change_type", "contains", "qualifications"), MaxLength: 200},
				{Key: "nic", Type: forms.Text, Label: "New NIC number", Required: true, PII: true, Width: "half", ShowIf: cond("change_type", "contains", "nic"),
					Pattern: nicPattern, PatternHint: nicHint},
				{Key: "evidence", Type: forms.File, Label: "Supporting documents", Required: true,
					Help:   "e.g. marriage certificate, degree certificate, or a copy of your new NIC.",
					Accept: []string{"pdf", "jpg", "jpeg", "png"}, MaxSizeMB: 10, MaxFiles: 3},
				{Key: "effective_date", Type: forms.Date, Label: "Effective from", Width: "half"},
				{Key: "declaration", Type: forms.Checkbox, Label: "I confirm these details are true and correct", Required: true},
			}},
		{svc("bank-update", "hr", "Bank Details Update",
			"Update IBAN, bank account numbers, or salary transfer preferences.", "🏦", hr, 24, 4,
			"bank", "salary", "account", "payroll"),
			[]models.FormField{
				{Key: "payroll_note", Type: forms.Info, Label: "Changes apply from the payroll run after HR verifies them. HR may call you to confirm."},
				{Key: "bank_name", Type: forms.Select, Label: "Bank", Required: true, Width: "half",
					Options: o("boc", "Bank of Ceylon", "peoples", "People's Bank", "commercial", "Commercial Bank", "hnb", "Hatton National Bank",
						"sampath", "Sampath Bank", "nsb", "National Savings Bank", "seylan", "Seylan Bank", "ndb", "NDB Bank", "dfcc", "DFCC Bank", "other", "Other")},
				{Key: "bank_other", Type: forms.Text, Label: "Bank name", Required: true, Width: "half", ShowIf: cond("bank_name", "equals", "other"), MaxLength: 100},
				{Key: "branch", Type: forms.Text, Label: "Branch", Required: true, Width: "half", MaxLength: 100},
				{Key: "account_name", Type: forms.Text, Label: "Account holder's name", Required: true, PII: true, MaxLength: 150},
				{Key: "account_number", Type: forms.Text, Label: "Account number", Required: true, PII: true, Width: "half",
					Pattern: `^[0-9]{6,20}$`, PatternHint: "use digits only (6-20)"},
				{Key: "account_proof", Type: forms.File, Label: "Proof of account", Required: true,
					Help:   "A bank statement or the first page of your passbook showing your name and account number.",
					Accept: []string{"pdf", "jpg", "jpeg", "png"}, MaxSizeMB: 10, MaxFiles: 2},
				{Key: "declaration", Type: forms.Checkbox, Label: "I confirm this account is in my name and the details are correct", Required: true},
			}},
		{svc("emergency-contact", "hr", "Emergency Contact Update",
			"Update primary and secondary emergency phone numbers and details.", "🚨", hr, 8, 4,
			"emergency", "contact", "next of kin"),
			[]models.FormField{
				{Key: "primary_section", Type: forms.Section, Label: "Primary contact"},
				{Key: "primary_name", Type: forms.Text, Label: "Name", Required: true, PII: true, Width: "half", MaxLength: 150},
				{Key: "primary_relationship", Type: forms.Select, Label: "Relationship", Required: true, Width: "half",
					Options: o("spouse", "Spouse", "parent", "Parent", "sibling", "Sibling", "child", "Child", "friend", "Friend", "other", "Other")},
				{Key: "primary_phone", Type: forms.Phone, Label: "Phone", Required: true, PII: true, Width: "half"},
				{Key: "secondary_section", Type: forms.Section, Label: "Secondary contact (optional)"},
				{Key: "secondary_name", Type: forms.Text, Label: "Name", PII: true, Width: "half", MaxLength: 150},
				{Key: "secondary_relationship", Type: forms.Select, Label: "Relationship", Width: "half",
					Options: o("spouse", "Spouse", "parent", "Parent", "sibling", "Sibling", "child", "Child", "friend", "Friend", "other", "Other")},
				{Key: "secondary_phone", Type: forms.Phone, Label: "Phone", PII: true, Width: "half"},
			}},
		{svc("idcard", "hr", "Employee ID Card Request",
			"Request new card or duplicate ID card due to loss/damage.", "🆔", hr, 120, 24,
			"id card", "badge", "access", "lost"),
			[]models.FormField{
				{Key: "request_type", Type: forms.Select, Label: "What do you need?", Required: true, Width: "half",
					Options: o("new", "First ID card", "replacement", "Replacement card", "update", "Update details on my card")},
				{Key: "replacement_reason", Type: forms.Radio, Label: "Why do you need a replacement?", Required: true, ShowIf: cond("request_type", "equals", "replacement"),
					Options: o("lost", "Lost", "damaged", "Damaged", "name_change", "Name changed")},
				{Key: "police_report", Type: forms.File, Label: "Police report (for lost cards, if you have one)", ShowIf: cond("replacement_reason", "equals", "lost"),
					Accept: []string{"pdf", "jpg", "jpeg", "png"}, MaxSizeMB: 10, MaxFiles: 1},
				{Key: "photo", Type: forms.File, Label: "Passport-style photo", Required: true, Help: "Plain background, facing the camera.",
					Accept: []string{"jpg", "jpeg", "png"}, MaxSizeMB: 5, MaxFiles: 1},
				{Key: "collect_location", Type: forms.Select, Label: "Where will you collect it?", Required: true, Width: "half", Options: locations},
			}},
		{approvals(svc("leave-welfare", "hr", "Leave & Welfare Requests",
			"Welfare packages, maternity/paternity support benefits, special grants.", "🎁", hr, 72, 8,
			"welfare", "maternity", "paternity", "grant", "bereavement"),
			lineManager(),
			models.ApprovalStep{Name: "HR approval", Approver: "role", RoleID: string(models.RoleCompanyAdmin),
				When: cond("welfare_type", "in", []any{"medical_assistance", "special_grant"})}),
			[]models.FormField{
				{Key: "welfare_type", Type: forms.Select, Label: "Type of support", Required: true,
					Options: o("maternity", "Maternity benefits", "paternity", "Paternity benefits", "bereavement", "Bereavement support",
						"medical_assistance", "Medical assistance", "special_grant", "Special grant")},
				{Key: "expected_date", Type: forms.Date, Label: "Expected or actual date of birth", Required: true, Width: "half", ShowIf: cond("welfare_type", "in", []any{"maternity", "paternity"})},
				{Key: "relationship", Type: forms.Text, Label: "Relationship to the deceased", Required: true, Width: "half", ShowIf: cond("welfare_type", "equals", "bereavement"), MaxLength: 80},
				{Key: "amount_requested", Type: forms.Currency, Label: "Amount requested", Required: true, Currency: "LKR", Min: num(0), Width: "half",
					ShowIf: cond("welfare_type", "in", []any{"medical_assistance", "special_grant"})},
				{Key: "details", Type: forms.Textarea, Label: "Details", Required: true, MaxLength: 2000},
				{Key: "supporting_docs", Type: forms.File, Label: "Supporting documents", Help: "Medical reports, bills or certificates.",
					Accept: []string{"pdf", "jpg", "jpeg", "png"}, MaxSizeMB: 10, MaxFiles: 5},
			}},
		{approvals(svc("internal-transfer", "hr", "Internal Transfer Request",
			"Initiate formal request for relocation or transfer within the group.", "🔄", hr, 120, 24,
			"transfer", "relocation", "move", "department"),
			lineManager(),
			models.ApprovalStep{Name: "HR approval", Approver: "role", RoleID: string(models.RoleCompanyAdmin)}),
			[]models.FormField{
				{Key: "transfer_type", Type: forms.Select, Label: "Type of transfer", Required: true, Width: "half",
					Options: o("department", "Another department", "company", "Another group company", "location", "Another location")},
				{Key: "destination", Type: forms.Text, Label: "Department, company or location you want to move to", Required: true, MaxLength: 200},
				{Key: "preferred_date", Type: forms.Date, Label: "Preferred start date", Required: true, Min: num(0), Width: "half"},
				{Key: "reason", Type: forms.Textarea, Label: "Why do you want to transfer?", Required: true, MaxLength: 2000},
				{Key: "manager_aware", Type: forms.Checkbox, Label: "I've discussed this with my current manager"},
				{Key: "cv", Type: forms.File, Label: "Updated CV (optional)", Accept: []string{"pdf", "doc", "docx"}, MaxSizeMB: 5, MaxFiles: 1},
			}},
		{approvals(svc("exit-clearance", "hr", "Exit Clearance Status",
			"Submit and track resignation clearance status across all departments.", "🚪", hr, 72, 8,
			"resignation", "exit", "clearance", "handover"),
			lineManager()),
			[]models.FormField{
				{Key: "last_working_day", Type: forms.Date, Label: "Last working day", Required: true, Min: num(0), Width: "half"},
				{Key: "resignation_letter", Type: forms.File, Label: "Resignation letter", Required: true,
					Accept: []string{"pdf", "doc", "docx", "jpg", "jpeg", "png"}, MaxSizeMB: 5, MaxFiles: 1},
				{Key: "assets_held", Type: forms.Checkboxes, Label: "Company items you need to return",
					Options: o("laptop", "Laptop", "phone", "Mobile phone", "id_card", "ID card", "access_card", "Access card", "vehicle", "Vehicle", "other", "Other")},
				{Key: "other_assets", Type: forms.Text, Label: "Other items", Required: true, ShowIf: cond("assets_held", "contains", "other"), MaxLength: 200},
				{Key: "forwarding_email", Type: forms.Email, Label: "Personal email for your final documents", Required: true, PII: true},
				{Key: "handover_notes", Type: forms.Textarea, Label: "Handover notes", MaxLength: 3000},
				{Key: "declaration", Type: forms.Checkbox, Label: "I'll return all company property by my last working day", Required: true},
			}},
		{approvals(svc("leave-request", "hr", "Leave Request",
			"Apply for annual, casual, medical or other leave.", "🌴", hr, 48, 8,
			"leave", "holiday", "vacation", "sick"),
			lineManager()),
			[]models.FormField{
				{Key: "leave_type", Type: forms.Select, Label: "Leave type", Required: true, Width: "half",
					Options: o("annual", "Annual leave", "casual", "Casual leave", "medical", "Medical leave", "no_pay", "No-pay leave", "duty", "Duty leave", "other", "Other")},
				{Key: "dates", Type: forms.DateRange, Label: "Dates", Required: true},
				{Key: "half_day", Type: forms.Checkbox, Label: "Half day only"},
				{Key: "medical_certificate", Type: forms.File, Label: "Medical certificate", Required: true, ShowIf: cond("leave_type", "equals", "medical"),
					Accept: []string{"pdf", "jpg", "jpeg", "png"}, MaxSizeMB: 10, MaxFiles: 2},
				{Key: "cover_person", Type: forms.Text, Label: "Who covers your work?", Width: "half", MaxLength: 150},
				{Key: "contact_phone", Type: forms.Phone, Label: "Phone while on leave", PII: true, Width: "half"},
				{Key: "reason", Type: forms.Textarea, Label: "Reason", MaxLength: 1000},
			}},

		// ---------------- Information Technology ----------------
		{it(svc("it-support", "it", "Technical Support Request (IT Support)",
			"Report issues regarding computer issues, desktop errors, internet issues, or email blockages.", "🛠️", itDept, 4, 1,
			"help", "incident", "computer", "internet", "email", "printer")),
			[]models.FormField{
				{Key: "issue_category", Type: forms.Select, Label: "What's the problem with?", Required: true, Width: "half",
					Options: o("hardware", "Computer or hardware", "software", "Software or application", "network", "Internet or network",
						"email", "Email", "printer", "Printer or scanner", "account", "Account or login", "other", "Other")},
				{Key: "asset_tag", Type: forms.Text, Label: "Device asset tag", Width: "half", ShowIf: cond("issue_category", "in", []any{"hardware", "printer"}),
					Help: "The number on the IT sticker on the device.", MaxLength: 40},
				{Key: "application", Type: forms.Text, Label: "Which application?", Required: true, Width: "half", ShowIf: cond("issue_category", "equals", "software"), MaxLength: 100},
				impactField(),
				urgencyField(),
				{Key: "location", Type: forms.Select, Label: "Where are you?", Required: true, Width: "half", Options: locations},
				{Key: "description", Type: forms.Textarea, Label: "Describe the problem", Required: true, MaxLength: 3000,
					Help: "What happened, any error message, and what you've already tried."},
				{Key: "screenshots", Type: forms.File, Label: "Screenshots", Accept: []string{"png", "jpg", "jpeg", "pdf"}, MaxSizeMB: 10, MaxFiles: 3},
				{Key: "contact_phone", Type: forms.Phone, Label: "Best number to reach you", PII: true, Width: "half"},
			}},
		{approvals(it(svc("it-asset", "it", "IT Asset Request (Laptop/Desktop/Tablet)",
			"Request new workstation hardware, accessories, monitors, or keyboards.", "💻", itDept, 72, 8,
			"laptop", "desktop", "monitor", "hardware", "equipment")),
			lineManager(),
			models.ApprovalStep{Name: "Finance approval", Approver: "role", RoleID: string(models.RoleCompanyAdmin),
				When: cond("estimated_cost", "gt", 150000)}),
			[]models.FormField{
				{Key: "asset_type", Type: forms.Select, Label: "What do you need?", Required: true, Width: "half",
					Options: o("laptop", "Laptop", "desktop", "Desktop", "tablet", "Tablet", "monitor", "Monitor", "keyboard_mouse", "Keyboard / mouse",
						"headset", "Headset", "docking", "Docking station", "other", "Other")},
				{Key: "quantity", Type: forms.Number, Label: "Quantity", Required: true, Min: num(1), Max: num(20), Default: 1, Width: "half"},
				{Key: "reason", Type: forms.Select, Label: "Reason", Required: true, Width: "half",
					Options: o("new_joiner", "New joiner", "replacement", "Replacement", "upgrade", "Upgrade", "additional", "Additional equipment")},
				{Key: "replaced_asset_tag", Type: forms.Text, Label: "Asset tag of the item being replaced", Required: true, Width: "half",
					ShowIf: cond("reason", "equals", "replacement"), MaxLength: 40},
				{Key: "for_whom", Type: forms.Text, Label: "Who will use it (if not you)?", MaxLength: 150},
				{Key: "specs", Type: forms.Textarea, Label: "Specifications or requirements", MaxLength: 2000},
				{Key: "estimated_cost", Type: forms.Currency, Label: "Estimated cost (if known)", Currency: "LKR", Min: num(0), Width: "half",
					Help: "Requests over LKR 150,000 also need finance approval."},
				{Key: "needed_by", Type: forms.Date, Label: "Needed by", Min: num(0), Width: "half"},
			}},
		{approvals(it(svc("software-install", "it", "Software Installation Request",
			"Request deployment of enterprise software like Adobe Suite, Office, or special tools.", "📥", itDept, 24, 4,
			"software", "install", "licence", "application")),
			models.ApprovalStep{Name: "Line manager", Approver: "line_manager", When: cond("licence_type", "equals", "paid")}),
			[]models.FormField{
				{Key: "software_name", Type: forms.Text, Label: "Software", Required: true, Width: "half", MaxLength: 120},
				{Key: "version", Type: forms.Text, Label: "Version (if specific)", Width: "half", MaxLength: 40},
				{Key: "licence_type", Type: forms.Radio, Label: "Licence", Required: true,
					Options: o("free", "Free / open source", "company_licensed", "Already licensed by the company", "paid", "Needs a new paid licence")},
				{Key: "cost", Type: forms.Currency, Label: "Licence cost", Currency: "LKR", Min: num(0), Width: "half", ShowIf: cond("licence_type", "equals", "paid")},
				{Key: "device_asset_tag", Type: forms.Text, Label: "Device asset tag", Required: true, Width: "half", MaxLength: 40},
				{Key: "business_reason", Type: forms.Textarea, Label: "Why do you need it?", Required: true, MaxLength: 2000},
			}},
		{approvals(it(svc("email-account", "it", "Email Setup & Alias Request",
			"Create new group mailboxes, change aliases, or set up forwarding lists.", "✉️", itDept, 24, 4,
			"email", "mailbox", "alias", "forwarding", "distribution list")),
			models.ApprovalStep{Name: "Line manager", Approver: "line_manager", When: cond("request_type", "in", []any{"shared_mailbox", "distribution_list"})}),
			[]models.FormField{
				{Key: "request_type", Type: forms.Select, Label: "What do you need?", Required: true,
					Options: o("new_mailbox", "New personal mailbox", "shared_mailbox", "Shared mailbox", "alias", "Email alias",
						"forwarding", "Email forwarding", "distribution_list", "Distribution list")},
				{Key: "requested_address", Type: forms.Email, Label: "Address requested", Required: true, Placeholder: "e.g. finance@lyceumglobal.co"},
				{Key: "members", Type: forms.Textarea, Label: "Who should have access? (one email per line)", Required: true, MaxLength: 3000,
					ShowIf: cond("request_type", "in", []any{"shared_mailbox", "distribution_list"})},
				{Key: "forward_to", Type: forms.Email, Label: "Forward to", Required: true, ShowIf: cond("request_type", "equals", "forwarding")},
				{Key: "start_date", Type: forms.Date, Label: "Start date", Min: num(0), Width: "half"},
				{Key: "justification", Type: forms.Textarea, Label: "Reason", Required: true, MaxLength: 1000},
			}},
		{approvals(it(svc("sys-access", "it", "System Access & Security Request",
			"Request permissions for internal servers, DB, or core systems.", "🔑", itDept, 48, 8,
			"access", "permission", "server", "database", "erp")),
			lineManager(),
			models.ApprovalStep{Name: "Security approval", Approver: "role", RoleID: string(models.RoleCompanyAdmin),
				When: cond("access_level", "equals", "admin")}),
			[]models.FormField{
				{Key: "system", Type: forms.Select, Label: "System", Required: true, Width: "half",
					Options: o("erp", "ERP", "hrms", "HR system", "finance", "Finance system", "crm", "CRM", "database", "Database",
						"file_server", "File server / shared drive", "other", "Other")},
				{Key: "system_other", Type: forms.Text, Label: "Which system?", Required: true, Width: "half", ShowIf: cond("system", "equals", "other"), MaxLength: 120},
				{Key: "access_level", Type: forms.Radio, Label: "Access level", Required: true,
					Options: o("read", "Read only", "write", "Read and write", "admin", "Administrator")},
				{Key: "environment", Type: forms.Radio, Label: "Environment", Required: true, Options: o("production", "Production", "test", "Test / staging")},
				{Key: "duration", Type: forms.Radio, Label: "For how long?", Required: true, Options: o("permanent", "Ongoing", "temporary", "Until a set date")},
				{Key: "access_until", Type: forms.Date, Label: "Access until", Required: true, Min: num(1), Width: "half", ShowIf: cond("duration", "equals", "temporary")},
				{Key: "business_justification", Type: forms.Textarea, Label: "Business justification", Required: true, MaxLength: 2000,
					Help: "Access follows least privilege: ask only for what your role needs."},
			}},
		{it(svc("password-reset", "it", "Active Directory / Password Reset",
			"Request account unlock or password reset support.", "🔒", itDept, 1, 1,
			"password", "unlock", "locked", "login", "account")),
			[]models.FormField{
				{Key: "identity_note", Type: forms.Info, Label: "For your security, IT will call you to verify your identity before resetting anything. Never share your password."},
				{Key: "account_type", Type: forms.Select, Label: "Which account?", Required: true, Width: "half",
					Options: o("windows", "Windows / computer login", "email", "Email", "vpn", "VPN", "erp", "ERP", "other", "Other")},
				{Key: "username", Type: forms.Text, Label: "Username", Required: true, Width: "half", MaxLength: 100},
				{Key: "issue", Type: forms.Radio, Label: "What happened?", Required: true,
					Options: o("forgot", "I forgot my password", "locked", "My account is locked", "expired", "My password expired")},
				{Key: "callback_phone", Type: forms.Phone, Label: "Phone number for the verification call", Required: true, PII: true, Width: "half"},
			}},
		{approvals(it(svc("vpn-access", "it", "VPN Remote Work Access",
			"Request secure remote connection access permissions for home work.", "🌐", itDept, 24, 4,
			"vpn", "remote", "work from home", "access")),
			lineManager()),
			[]models.FormField{
				{Key: "reason", Type: forms.Select, Label: "Why do you need VPN?", Required: true, Width: "half",
					Options: o("wfh", "Working from home", "travel", "Travelling", "on_call", "On-call support", "contractor", "Contractor access")},
				{Key: "duration", Type: forms.Radio, Label: "For how long?", Required: true, Options: o("permanent", "Ongoing", "temporary", "Until a set date")},
				{Key: "access_until", Type: forms.Date, Label: "Access until", Required: true, Min: num(1), Width: "half", ShowIf: cond("duration", "equals", "temporary")},
				{Key: "device", Type: forms.Radio, Label: "Which device?", Required: true, Options: o("company_laptop", "Company laptop", "personal_device", "Personal device")},
				{Key: "device_asset_tag", Type: forms.Text, Label: "Laptop asset tag", Required: true, Width: "half", ShowIf: cond("device", "equals", "company_laptop"), MaxLength: 40},
				{Key: "personal_device_ack", Type: forms.Checkbox, Label: "My device has up-to-date antivirus and operating system updates", Required: true,
					ShowIf: cond("device", "equals", "personal_device")},
				{Key: "systems_needed", Type: forms.Textarea, Label: "Systems you need to reach", MaxLength: 1000},
			}},
		{approvals(it(svc("new-website", "it", "New Website / App Build",
			"Request a new website, web application or mobile app for a group company.", "🧩", itDept, 72, 24,
			"website", "app", "development", "web")),
			lineManager()),
			[]models.FormField{
				{Key: "project_type", Type: forms.Select, Label: "What do you need built?", Required: true, Width: "half",
					Options: o("website", "Website", "web_app", "Web application", "mobile_app", "Mobile app", "landing_page", "Landing page")},
				{Key: "project_name", Type: forms.Text, Label: "Project name", Required: true, Width: "half", MaxLength: 120},
				{Key: "company", Type: forms.Text, Label: "Which company is it for?", Required: true, MaxLength: 150},
				{Key: "objectives", Type: forms.Textarea, Label: "Goals and key features", Required: true, MaxLength: 4000},
				{Key: "audience", Type: forms.Text, Label: "Who will use it?", MaxLength: 200},
				{Key: "deadline", Type: forms.Date, Label: "Target launch date", Min: num(14), Width: "half"},
				{Key: "budget", Type: forms.Currency, Label: "Budget", Currency: "LKR", Min: num(0), Width: "half"},
				{Key: "existing_assets", Type: forms.Checkboxes, Label: "What do you already have?",
					Options: o("branding", "Logo and branding", "content", "Written content", "domain", "Domain name", "hosting", "Hosting")},
				{Key: "brief", Type: forms.File, Label: "Brief or reference material", Accept: []string{"pdf", "doc", "docx", "ppt", "pptx", "png", "jpg"}, MaxSizeMB: 20, MaxFiles: 3},
			}},

		// ---------------- Facility Management ----------------
		{svc("maintenance", "facility", "General Maintenance Request",
			"Report office fixtures issues, wall damage, broken doors, or window repairs.", "🔧", fac, 24, 4,
			"repair", "door", "window", "wall", "fixture"),
			append(locationFields(),
				models.FormField{Key: "issue_type", Type: forms.Select, Label: "What needs fixing?", Required: true, Width: "half",
					Options: o("door", "Door", "window", "Window", "wall", "Wall", "ceiling", "Ceiling", "lock", "Lock", "other", "Other")},
				models.FormField{Key: "urgency", Type: forms.Radio, Label: "Urgency", Required: true, Options: o("low", "Low", "medium", "Medium", "high", "High")},
				models.FormField{Key: "description", Type: forms.Textarea, Label: "Describe the problem", Required: true, MaxLength: 2000},
				photosField("A photo helps the team bring the right tools."),
				models.FormField{Key: "access_notes", Type: forms.Text, Label: "Best time to access the area", MaxLength: 150},
			)},
		{svc("electrical", "facility", "Electrical & Power Outage Issues",
			"Report electrical short-circuits, dead sockets, lighting issues, or generator faults.", "⚡", fac, 2, 1,
			"power", "electricity", "socket", "lights", "generator"),
			append(locationFields(),
				models.FormField{Key: "issue_type", Type: forms.Select, Label: "Problem", Required: true, Width: "half",
					Options: o("power_outage", "Power outage", "socket", "Dead socket", "lighting", "Lighting", "short_circuit", "Short circuit", "generator", "Generator", "other", "Other")},
				models.FormField{Key: "safety_risk", Type: forms.Radio, Label: "Is there a safety risk (sparks, smoke, burning smell, exposed wires)?", Required: true,
					Options: o("yes", "Yes", "no", "No")},
				models.FormField{Key: "safety_note", Type: forms.Info, Label: "Keep people away from the area and call the facility hotline now — don't wait for a reply to this request.",
					ShowIf: cond("safety_risk", "equals", "yes")},
				models.FormField{Key: "description", Type: forms.Textarea, Label: "Describe the problem", Required: true, MaxLength: 2000},
				photosField(""),
			)},
		{svc("ac-issues", "facility", "Air Conditioning Maintenance & Temp Control",
			"Report AC issues, gas leaks, water leaks, or overheating in rooms.", "❄️", fac, 4, 1,
			"air conditioning", "ac", "temperature", "cooling"),
			append(locationFields(),
				models.FormField{Key: "problem", Type: forms.Select, Label: "Problem", Required: true, Width: "half",
					Options: o("not_cooling", "Not cooling", "too_cold", "Too cold", "water_leak", "Water leak", "noise", "Noisy", "gas_smell", "Gas smell", "not_working", "Not switching on")},
				models.FormField{Key: "temperature", Type: forms.Number, Label: "Room temperature (°C), if known", Min: num(10), Max: num(45), Width: "half",
					ShowIf: cond("problem", "in", []any{"not_cooling", "too_cold"})},
				models.FormField{Key: "description", Type: forms.Textarea, Label: "Details", MaxLength: 2000},
				photosField(""),
			)},
		{svc("plumbing", "facility", "Plumbing & Water Leakages",
			"Water leakages, tap replacements, toilet issues, or general drainage repair.", "🚰", fac, 4, 1,
			"leak", "water", "tap", "toilet", "drain"),
			append(locationFields(),
				models.FormField{Key: "problem", Type: forms.Select, Label: "Problem", Required: true, Width: "half",
					Options: o("leak", "Leak", "blocked", "Blocked drain", "tap", "Tap", "toilet", "Toilet", "no_water", "No water", "other", "Other")},
				models.FormField{Key: "active_leak", Type: forms.Radio, Label: "Is water leaking right now?", Required: true, Options: o("yes", "Yes", "no", "No")},
				models.FormField{Key: "description", Type: forms.Textarea, Label: "Details", Required: true, MaxLength: 2000},
				photosField(""),
			)},
		{svc("cleaning", "facility", "Cleaning & Janitorial Service",
			"Request office vacuuming, wet spills cleanup, or sanitation services.", "🧹", fac, 1, 1,
			"cleaning", "spill", "janitor", "sanitation"),
			append(locationFields(),
				models.FormField{Key: "cleaning_type", Type: forms.Select, Label: "What's needed?", Required: true, Width: "half",
					Options: o("spill", "Spill clean-up", "general", "General cleaning", "washroom", "Washroom", "sanitisation", "Sanitisation", "after_event", "After an event")},
				models.FormField{Key: "timing", Type: forms.Radio, Label: "When?", Required: true, Options: o("asap", "As soon as possible", "scheduled", "At a set time")},
				models.FormField{Key: "scheduled_for", Type: forms.DateTime, Label: "Date and time", Required: true, Min: num(0), ShowIf: cond("timing", "equals", "scheduled")},
				models.FormField{Key: "details", Type: forms.Textarea, Label: "Details", MaxLength: 1000},
			)},
		{svc("furniture", "facility", "Furniture Request & Relocation",
			"Desk replacement, chair adjustments, or assistance in moving furniture.", "🪑", fac, 48, 8,
			"furniture", "desk", "chair", "move"),
			[]models.FormField{
				{Key: "request_type", Type: forms.Select, Label: "What do you need?", Required: true, Width: "half",
					Options: o("new", "New furniture", "replacement", "Replacement", "repair", "Repair", "relocation", "Move furniture")},
				{Key: "item", Type: forms.Select, Label: "Item", Required: true, Width: "half",
					Options: o("desk", "Desk", "chair", "Chair", "cabinet", "Cabinet", "table", "Table", "other", "Other")},
				{Key: "quantity", Type: forms.Number, Label: "Quantity", Required: true, Min: num(1), Max: num(50), Default: 1, Width: "half"},
				{Key: "from_location", Type: forms.Text, Label: "Move from", Required: true, ShowIf: cond("request_type", "equals", "relocation"), MaxLength: 150},
				{Key: "to_location", Type: forms.Text, Label: "Location (floor and room)", Required: true, MaxLength: 150},
				{Key: "preferred_date", Type: forms.Date, Label: "Preferred date", Min: num(0), Width: "half"},
				{Key: "reason", Type: forms.Textarea, Label: "Details", MaxLength: 1000},
				{Key: "photos", Type: forms.File, Label: "Photos of the damage", ShowIf: cond("request_type", "equals", "repair"),
					Accept: []string{"jpg", "jpeg", "png", "heic"}, MaxSizeMB: 10, MaxFiles: 3},
			}},

		// ---------------- Administration ----------------
		{svc("stationery", "admin", "Stationery & Office Supply Request",
			"Order writing materials, notebook folders, pens, copy papers, etc.", "✏️", adm, 48, 8,
			"stationery", "supplies", "paper", "pens"),
			[]models.FormField{
				{Key: "items", Type: forms.Checkboxes, Label: "Items", Required: true,
					Options: o("pens", "Pens", "notebooks", "Notebooks", "paper_a4", "A4 copy paper", "folders", "Folders", "staplers", "Staplers and staples",
						"sticky_notes", "Sticky notes", "other", "Other")},
				{Key: "other_items", Type: forms.Textarea, Label: "Other items", Required: true, ShowIf: cond("items", "contains", "other"), MaxLength: 1000},
				{Key: "quantities", Type: forms.Textarea, Label: "Quantities", Required: true, Placeholder: "e.g. 2 boxes of pens, 5 reams of A4", MaxLength: 1000},
				{Key: "cost_centre", Type: forms.Text, Label: "Cost centre", Width: "half", MaxLength: 40},
				{Key: "delivery_location", Type: forms.Text, Label: "Deliver to", Required: true, Width: "half", MaxLength: 150},
				{Key: "needed_by", Type: forms.Date, Label: "Needed by", Min: num(0), Width: "half"},
			}},
		{approvals(svc("courier", "admin", "Courier & Mail Shipping Services",
			"Request domestic/international document shipping and postage services.", "📦", adm, 24, 4,
			"courier", "shipping", "post", "parcel", "dhl"),
			models.ApprovalStep{Name: "Line manager", Approver: "line_manager", When: cond("destination", "equals", "international")}),
			[]models.FormField{
				{Key: "destination", Type: forms.Radio, Label: "Destination", Required: true, Options: o("domestic", "Within Sri Lanka", "international", "International")},
				{Key: "recipient_name", Type: forms.Text, Label: "Recipient name", Required: true, PII: true, Width: "half", MaxLength: 150},
				{Key: "recipient_company", Type: forms.Text, Label: "Company", Width: "half", MaxLength: 150},
				{Key: "recipient_phone", Type: forms.Phone, Label: "Recipient phone", Required: true, PII: true, Width: "half"},
				{Key: "address", Type: forms.Textarea, Label: "Delivery address", Required: true, PII: true, MaxLength: 500},
				{Key: "country", Type: forms.Text, Label: "Country", Required: true, Width: "half", ShowIf: cond("destination", "equals", "international"), MaxLength: 80},
				{Key: "customs_value", Type: forms.Currency, Label: "Declared value for customs", Required: true, Currency: "LKR", Min: num(0), Width: "half",
					ShowIf: cond("destination", "equals", "international")},
				{Key: "package_type", Type: forms.Select, Label: "Package", Required: true, Width: "half", Options: o("document", "Documents", "parcel", "Parcel")},
				{Key: "weight_kg", Type: forms.Number, Label: "Approximate weight (kg)", Min: num(0), Max: num(50), Width: "half"},
				{Key: "contents", Type: forms.Textarea, Label: "Contents", Required: true, MaxLength: 1000},
				{Key: "service_level", Type: forms.Radio, Label: "Speed", Required: true, Options: o("standard", "Standard", "express", "Express")},
			}},
		{svc("vehicle-booking", "admin", "Company Vehicle Booking",
			"Reserve group shuttle, pool car, or vans for official travels.", "🚗", adm, 72, 8,
			"vehicle", "car", "van", "transport", "pool car"),
			[]models.FormField{
				{Key: "trip_type", Type: forms.Radio, Label: "Trip", Required: true, Options: o("one_way", "One way", "return", "Return")},
				{Key: "pickup_location", Type: forms.Text, Label: "Pick-up location", Required: true, Width: "half", MaxLength: 200},
				{Key: "destination", Type: forms.Text, Label: "Destination", Required: true, Width: "half", MaxLength: 200},
				{Key: "departure", Type: forms.DateTime, Label: "Departure", Required: true, Min: num(0), Width: "half"},
				{Key: "return_time", Type: forms.DateTime, Label: "Return", Required: true, Min: num(0), Width: "half", ShowIf: cond("trip_type", "equals", "return")},
				{Key: "passengers", Type: forms.Number, Label: "Passengers", Required: true, Min: num(1), Max: num(30), Default: 1, Width: "half"},
				{Key: "vehicle_type", Type: forms.Select, Label: "Vehicle", Width: "half",
					Options: o("car", "Car", "van", "Van", "bus", "Bus", "no_preference", "No preference")},
				{Key: "need_driver", Type: forms.Checkbox, Label: "I need a driver"},
				{Key: "purpose", Type: forms.Textarea, Label: "Purpose of the trip", Required: true, MaxLength: 1000},
			}},
		{approvals(svc("driver-request", "admin", "Executive Driver Support",
			"Request driver logistics support for VIP guests or external visits.", "🧑‍✈️", adm, 48, 8,
			"driver", "guest", "vip", "airport", "pickup"),
			lineManager()),
			[]models.FormField{
				{Key: "guest_name", Type: forms.Text, Label: "Guest name", Required: true, PII: true, Width: "half", MaxLength: 150},
				{Key: "guest_organisation", Type: forms.Text, Label: "Organisation", Width: "half", MaxLength: 150},
				{Key: "pickup_location", Type: forms.Text, Label: "Pick-up location", Required: true, Width: "half", MaxLength: 200},
				{Key: "destination", Type: forms.Text, Label: "Destination", Required: true, Width: "half", MaxLength: 200},
				{Key: "pickup_time", Type: forms.DateTime, Label: "Pick-up time", Required: true, Min: num(0), Width: "half"},
				{Key: "flight_number", Type: forms.Text, Label: "Flight number (airport pick-ups)", Width: "half", MaxLength: 20,
					Pattern: `^[A-Za-z0-9]{2}[0-9]{1,4}$`, PatternHint: "e.g. UL225"},
				{Key: "passengers", Type: forms.Number, Label: "Passengers", Min: num(1), Max: num(15), Default: 1, Width: "half"},
				{Key: "special_requirements", Type: forms.Textarea, Label: "Special requirements", MaxLength: 1000},
			}},

		// ---------------- Links (no request) ----------------
		link("policies-doc", "knowledge", "Corporate Policies & Handbooks",
			"Search and read company rulebooks, dress codes, and employee guidelines.", "📖", "knowledge-center.html", "policy", "handbook", "rules"),
		link("sops", "knowledge", "Standard Operating Procedures (SOPs)",
			"Operational checklists, process mappings, and department routines.", "📋", "knowledge-center.html", "sop", "procedure", "process"),
		link("templates", "knowledge", "Document Forms & Templates",
			"Word/Excel templates for claims, reports, letters, and slide decks.", "📐", "knowledge-center.html", "template", "form", "document"),
		link("announce-detail", "comm", "Recent Internal Announcements",
			"Read corporate circulars, organizational updates, and management notices.", "📢", "announcements.html", "news", "circular", "notice"),
		link("events-list", "comm", "Upcoming Events Calendar",
			"Browse training activities, annual gatherings, or corporate events register.", "📅", "announcements.html", "events", "calendar", "training"),
		link("achievements", "comm", "Employee Recognition & Awards",
			"Send cheers and browse employee of the month rewards lists.", "🏆", "announcements.html", "awards", "recognition"),
	}
}

// EnsureDefaults seeds the default categories, services and forms. It is
// idempotent and never overwrites a catalog manager's changes: it only adds
// what's missing, and upgrades services created before the catalog module
// (no form, no summary) to their default definition.
func (c *Service) EnsureDefaults(ctx context.Context) error {
	cats, err := c.store.ListCategories(ctx)
	if err != nil {
		return err
	}
	have := map[string]*models.Category{}
	used := map[string]bool{}
	for i := range cats {
		have[cats[i].ID] = &cats[i]
		if cats[i].RefPrefix != "" {
			used[cats[i].RefPrefix] = true
		}
	}
	for _, cat := range DefaultCategories() {
		if cur := have[cat.ID]; cur != nil {
			// Give categories created before reference codes existed their
			// default code (only if no other category uses it).
			if cur.RefPrefix == "" && cat.RefPrefix != "" && !used[cat.RefPrefix] {
				cur.RefPrefix = cat.RefPrefix
				used[cat.RefPrefix] = true
				if err := c.store.UpsertCategory(ctx, cur); err != nil {
					return err
				}
			}
			continue
		}
		cat := cat
		if err := c.store.UpsertCategory(ctx, &cat); err != nil {
			return err
		}
	}

	now := c.now()
	for _, d := range DefaultServices() {
		def := d.Service
		var fields []models.FormField
		if !def.IsLink() {
			fields, err = forms.ValidateDefinition(d.Fields)
			if err != nil {
				return fmt.Errorf("default service %s: invalid form: %w", def.ID, err)
			}
			for i, st := range def.Approvals {
				if st.When != nil {
					if err := forms.ValidateCondition(st.When, fields); err != nil {
						return fmt.Errorf("default service %s: approval step %d: %w", def.ID, i+1, err)
					}
				}
			}
		}
		cur, err := c.store.GetService(ctx, def.ID)
		if err != nil {
			return err
		}
		switch {
		case cur == nil:
			def.CreatedBy, def.UpdatedBy = "system", "system"
			if def.IsLink() {
				def.FormVersion = 0
			}
			if err := c.store.CreateService(ctx, &def); err != nil {
				return fmt.Errorf("default service %s: %w", def.ID, err)
			}
		case cur.FormVersion == 0 && cur.Summary == "" && !cur.IsLink():
			// A pre-catalog service row: give it the full default definition.
			def.TenantID, def.CreatedAt, def.CreatedBy, def.UpdatedBy = cur.TenantID, cur.CreatedAt, cur.CreatedBy, "system"
			if def.CreatedBy == "" {
				def.CreatedBy = "system"
			}
			if err := c.store.UpdateService(ctx, &def); err != nil {
				return fmt.Errorf("default service %s: %w", def.ID, err)
			}
		default:
			continue // exists and may have been edited: leave it alone
		}
		if def.IsLink() {
			continue
		}
		f := &models.ServiceForm{ServiceID: def.ID, Version: 1, Status: "published", Fields: fields,
			CreatedBy: "system", CreatedAt: now, PublishedAt: &now}
		if err := c.store.SaveForm(ctx, f); err != nil {
			return fmt.Errorf("default service %s: form: %w", def.ID, err)
		}
	}
	return nil
}
