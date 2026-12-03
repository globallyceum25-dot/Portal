package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// uploadFile posts one file to /api/uploads.
func (c client) uploadFile(token, serviceID, field, name string, data []byte) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("service_id", serviceID)
	_ = w.WriteField("field", field)
	fw, _ := w.CreateFormFile("file", name)
	_, _ = fw.Write(data)
	_ = w.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/uploads", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	req.RemoteAddr = "192.0.2.1:1234"
	rec := httptest.NewRecorder()
	c.e.ServeHTTP(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (c client) raw(method, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.RemoteAddr = "192.0.2.1:1234"
	rec := httptest.NewRecorder()
	c.e.ServeHTTP(rec, req)
	return rec
}

var pdfBytes = []byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF")

func TestHTTP_CatalogFormApprovalsAndFiles(t *testing.T) {
	c := newTestServer(t)
	root, _ := c.login("root@lgh.lk", nil)
	if code, out := c.do(http.MethodPost, "/api/admin/companies", root, map[string]any{"id": "acme", "name": "Acme"}); code != 201 {
		t.Fatalf("company: %d %v", code, out)
	}
	invite := func(email, dept string, roles ...string) string {
		code, out := c.do(http.MethodPost, "/api/admin/users", root, map[string]any{
			"email": email, "tenant_id": "acme", "department": dept, "role_ids": roles})
		if code != 201 {
			t.Fatalf("invite %s: %d %v", email, code, out)
		}
		tok, _ := c.login(email, nil)
		return tok
	}
	admin := invite("admin@acme.lk", "Admin", "company_admin")
	emp := invite("emp@acme.lk", "Finance", "employee")
	hod := invite("hod@acme.lk", "Finance", "hod_manager")
	fin := invite("cfo@acme.lk", "Finance", "employee")
	other := invite("other@acme.lk", "Sales", "employee")

	// The company admin builds a service for their company.
	code, out := c.do(http.MethodPost, "/api/admin/catalog/services", admin, map[string]any{
		"name": "Petty cash claim", "category": "admin", "summary": "Claim back small expenses",
		"department": "Finance", "sla_hours": 48, "response_hours": 8,
	})
	if code != 201 || out["tenant_id"] != "acme" || out["status"] != "draft" {
		t.Fatalf("create service: %d %v", code, out)
	}
	id := out["id"].(string)

	// Drafts are invisible to requesters.
	if code, _ := c.do(http.MethodGet, "/api/catalog/services/"+id, emp, nil); code != 404 {
		t.Fatalf("draft visible to requester: %d", code)
	}

	// An invalid form is rejected with per-field errors.
	code, out = c.do(http.MethodPut, "/api/admin/catalog/services/"+id+"/form", admin, map[string]any{
		"fields": []map[string]any{{"key": "Amount", "type": "currency", "label": ""}}})
	if code != 400 || len(out["fields"].([]any)) < 2 {
		t.Fatalf("bad form accepted: %d %v", code, out)
	}
	form := []map[string]any{
		{"key": "amount", "type": "currency", "label": "Amount", "required": true, "min": 1},
		{"key": "purpose", "type": "select", "label": "Purpose", "required": true,
			"options": []map[string]string{{"value": "travel", "label": "Travel"}, {"value": "other", "label": "Other"}}},
		{"key": "purpose_other", "type": "text", "label": "Describe", "required": true,
			"show_if": map[string]any{"field": "purpose", "op": "equals", "value": "other"}},
		{"key": "receipt", "type": "file", "label": "Receipt", "required": true, "accept": []string{"pdf", "jpg"}, "max_size_mb": 2},
	}
	if code, out := c.do(http.MethodPut, "/api/admin/catalog/services/"+id+"/form", admin, map[string]any{"fields": form}); code != 200 {
		t.Fatalf("save draft: %d %v", code, out)
	}
	// Approval chain: line manager, then a named finance approver only above 50,000.
	code, out = c.do(http.MethodPut, "/api/admin/catalog/services/"+id, admin, map[string]any{
		"name": "Petty cash claim", "category": "admin", "summary": "Claim back small expenses",
		"department": "Finance", "sla_hours": 48, "response_hours": 8,
		"approvals": []map[string]any{
			{"name": "Line manager", "approver": "line_manager"},
			{"name": "Finance", "approver": "user", "user_email": "cfo@acme.lk",
				"when": map[string]any{"field": "amount", "op": "gt", "value": 50000}},
		},
	})
	// The condition refers to a question that's only on the (unpublished) draft.
	if code != 400 {
		t.Fatalf("approval condition on an unpublished question accepted: %d %v", code, out)
	}
	if code, out := c.do(http.MethodPost, "/api/admin/catalog/services/"+id+"/publish", admin, nil); code != 200 || out["form_version"].(float64) != 1 {
		t.Fatalf("publish: %d %v", code, out)
	}
	code, out = c.do(http.MethodPut, "/api/admin/catalog/services/"+id, admin, map[string]any{
		"name": "Petty cash claim", "category": "admin", "summary": "Claim back small expenses",
		"department": "Finance", "sla_hours": 48, "response_hours": 8,
		"approvals": []map[string]any{
			{"name": "Line manager", "approver": "line_manager"},
			{"name": "Finance", "approver": "user", "user_email": "cfo@acme.lk",
				"when": map[string]any{"field": "amount", "op": "gt", "value": 50000}},
		},
	})
	if code != 200 {
		t.Fatalf("set approval chain: %d %v", code, out)
	}

	// Requesters see it now; another company doesn't.
	if code, out := c.do(http.MethodGet, "/api/catalog/services/"+id, emp, nil); code != 200 || len(out["approval_steps"].([]any)) != 2 {
		t.Fatalf("offering: %d %v", code, out)
	}

	// Validation: missing receipt, purpose_other required when purpose=other.
	code, out = c.do(http.MethodPost, "/api/requests", emp, map[string]any{
		"service_id": id, "answers": map[string]any{"amount": 75000, "purpose": "other"}})
	if code != 400 {
		t.Fatalf("invalid answers accepted: %d %v", code, out)
	}
	bad := map[string]bool{}
	for _, f := range out["fields"].([]any) {
		bad[f.(map[string]any)["field"].(string)] = true
	}
	if !bad["receipt"] || !bad["purpose_other"] {
		t.Fatalf("expected receipt and purpose_other errors: %v", out)
	}

	// Uploads: wrong type and disguised executables are refused.
	if code, _ := c.uploadFile(emp, id, "receipt", "receipt.docx", []byte("PK\x03\x04")); code != 415 {
		t.Fatalf("docx accepted for a pdf/jpg field: %d", code)
	}
	if code, _ := c.uploadFile(emp, id, "receipt", "receipt.pdf", []byte("MZ\x90\x00 not a pdf")); code != 415 {
		t.Fatalf("executable disguised as pdf accepted: %d", code)
	}
	code, up := c.uploadFile(emp, id, "receipt", "receipt.pdf", pdfBytes)
	if code != 201 {
		t.Fatalf("upload: %d %v", code, up)
	}
	uploadID := up["id"].(string)
	// Someone else can't use my upload.
	if code, out := c.do(http.MethodPost, "/api/requests", other, map[string]any{
		"service_id": id, "answers": map[string]any{"amount": 10, "purpose": "travel", "receipt": []string{uploadID}}}); code != 400 {
		t.Fatalf("another person's upload accepted: %d %v", code, out)
	}

	code, jc := c.do(http.MethodPost, "/api/requests", emp, map[string]any{
		"service_id": id, "answers": map[string]any{"amount": 75000, "purpose": "travel", "receipt": []string{uploadID}}})
	if code != 201 || jc["status"] != "pending_approval" {
		t.Fatalf("submit: %d %v", code, jc)
	}
	ref := jc["ref"].(string)
	if n := len(jc["approvals"].([]any)); n != 2 {
		t.Fatalf("75,000 should need 2 approval steps, got %d", n)
	}
	if n := len(jc["attachments"].([]any)); n != 1 {
		t.Fatalf("attachment not linked: %v", jc["attachments"])
	}
	// The upload can't be reused.
	if code, _ := c.do(http.MethodPost, "/api/requests", emp, map[string]any{
		"service_id": id, "answers": map[string]any{"amount": 5, "purpose": "travel", "receipt": []string{uploadID}}}); code != 400 {
		t.Fatalf("upload reused: %d", code)
	}

	// Step 1: only the line manager (not the named approver, not the requester).
	if code, _ := c.do(http.MethodPost, "/api/requests/"+ref+"/approve", fin, map[string]any{"decision": "approve"}); code != 403 {
		t.Fatalf("finance approved the line-manager step: %d", code)
	}
	if code, _ := c.do(http.MethodPost, "/api/requests/"+ref+"/approve", emp, map[string]any{"decision": "approve"}); code != 403 {
		t.Fatalf("requester approved own request: %d", code)
	}
	_, inbox := c.do(http.MethodGet, "/api/approvals", hod, nil)
	if len(inbox["approvals"].([]any)) != 1 {
		t.Fatalf("HOD inbox: %v", inbox)
	}
	if code, out := c.do(http.MethodPost, "/api/requests/"+ref+"/approve", hod, map[string]any{"decision": "approve"}); code != 200 || out["status"] != "pending_approval" {
		t.Fatalf("HOD approve: %d %v", code, out)
	}
	// Step 2: the named finance approver can now see and decide it.
	code, view := c.do(http.MethodGet, "/api/requests/"+ref, fin, nil)
	if code != 200 || view["can_approve"] != true {
		t.Fatalf("finance can't see the request waiting for them: %d %v", code, view)
	}
	if code, _ := c.do(http.MethodPost, "/api/requests/"+ref+"/approve", fin, map[string]any{"decision": "reject"}); code != 400 {
		t.Fatalf("reject without a reason accepted: %d", code)
	}
	if code, out := c.do(http.MethodPost, "/api/requests/"+ref+"/approve", fin, map[string]any{"decision": "approve", "comment": "ok"}); code != 200 || out["status"] != "under_review" {
		t.Fatalf("finance approve: %d %v", code, out)
	}

	// Files: requester and approvers can download; an unrelated colleague can't.
	path := "/api/requests/" + ref + "/files/" + uploadID
	if rec := c.raw(http.MethodGet, path, emp); rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), pdfBytes) ||
		rec.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("requester download: %d %v", rec.Code, rec.Header())
	}
	if rec := c.raw(http.MethodGet, path, fin); rec.Code != 200 {
		t.Fatalf("approver download: %d", rec.Code)
	}
	if rec := c.raw(http.MethodGet, path, other); rec.Code != 404 {
		t.Fatalf("unrelated colleague downloaded the file: %d", rec.Code)
	}

	// A small claim skips the conditional finance step.
	_, up2 := c.uploadFile(emp, id, "receipt", "r.pdf", pdfBytes)
	_, jc2 := c.do(http.MethodPost, "/api/requests", emp, map[string]any{
		"service_id": id, "answers": map[string]any{"amount": 900, "purpose": "travel", "receipt": []string{up2["id"].(string)}}})
	if n := len(jc2["approvals"].([]any)); n != 1 {
		t.Fatalf("900 should need 1 step, got %d", n)
	}

	// Editing the form makes a new version; the old request keeps its version.
	form[0]["label"] = "Claim amount"
	c.do(http.MethodPut, "/api/admin/catalog/services/"+id+"/form", admin, map[string]any{"fields": form})
	if code, out := c.do(http.MethodPost, "/api/admin/catalog/services/"+id+"/publish", admin, nil); code != 200 || out["form_version"].(float64) != 2 {
		t.Fatalf("publish v2: %d %v", code, out)
	}
	_, view = c.do(http.MethodGet, "/api/requests/"+ref, emp, nil)
	if view["form_version"].(float64) != 1 || view["answers"].([]any)[0].(map[string]any)["label"] != "Amount" {
		t.Fatalf("old request changed with the form: %v", view["answers"])
	}

	// Retire: no new requests; can't delete a published service.
	c.do(http.MethodPost, "/api/admin/catalog/services/"+id+"/retire", admin, nil)
	if code, _ := c.do(http.MethodGet, "/api/catalog/services/"+id, emp, nil); code != 404 {
		t.Fatalf("retired service still requestable: %d", code)
	}
	if code, _ := c.do(http.MethodDelete, "/api/admin/catalog/services/"+id, admin, nil); code != 409 {
		t.Fatalf("published service deleted: %d", code)
	}

	// Company admins can't edit group-wide services, but can hide them for their company.
	code, groupSvcs := c.do(http.MethodGet, "/api/catalog", emp, nil)
	if code != 200 {
		t.Fatalf("browse: %d", code)
	}
	var groupID string
	for _, s := range groupSvcs["services"].([]any) {
		m := s.(map[string]any)
		if m["tenant_id"] == "lgh" && m["kind"] != "link" {
			groupID = m["id"].(string)
			break
		}
	}
	if groupID == "" {
		t.Fatal("no group-wide services in the default catalog")
	}
	if code, _ := c.do(http.MethodPut, "/api/admin/catalog/services/"+groupID, admin, map[string]any{"name": "x"}); code != 403 {
		t.Fatalf("company admin edited a group service: %d", code)
	}
	if code, out := c.do(http.MethodPost, "/api/admin/catalog/services/"+groupID+"/hide", admin, nil); code != 200 {
		t.Fatalf("hide: %d %v", code, out)
	}
	if code, _ := c.do(http.MethodGet, "/api/catalog/services/"+groupID, emp, nil); code != 404 {
		t.Fatalf("hidden service still visible in the company: %d", code)
	}
	if code, _ := c.do(http.MethodGet, "/api/catalog/services/"+groupID, root, nil); code != 200 {
		t.Fatalf("hiding leaked to another company: %d", code)
	}
}
