package server

import (
	"net/http"
	"testing"
)

func TestHTTP_CategoryAndServiceVisibility(t *testing.T) {
	c := newTestServer(t)
	root, _ := c.login("root@lgh.lk", nil)
	for _, co := range []string{"acme", "beta"} {
		if code, out := c.do(http.MethodPost, "/api/admin/companies", root, map[string]any{"id": co, "name": co}); code != 201 {
			t.Fatalf("company %s: %d %v", co, code, out)
		}
	}
	invite := func(email, company string, roles ...string) string {
		if code, out := c.do(http.MethodPost, "/api/admin/users", root, map[string]any{
			"email": email, "tenant_id": company, "department": "Finance", "role_ids": roles}); code != 201 {
			t.Fatalf("invite %s: %d %v", email, code, out)
		}
		tok, _ := c.login(email, nil)
		return tok
	}
	acmeAdmin := invite("admin@acme.lk", "acme", "company_admin")
	acmeEmp := invite("emp@acme.lk", "acme", "employee")
	betaEmp := invite("emp@beta.lk", "beta", "employee")

	catalogOf := func(tok string) (map[string]bool, map[string]bool) {
		code, out := c.do(http.MethodGet, "/api/catalog", tok, nil)
		if code != 200 {
			t.Fatalf("browse: %d %v", code, out)
		}
		cats, svcs := map[string]bool{}, map[string]bool{}
		for _, x := range out["categories"].([]any) {
			cats[x.(map[string]any)["id"].(string)] = true
		}
		for _, x := range out["services"].([]any) {
			svcs[x.(map[string]any)["id"].(string)] = true
		}
		return cats, svcs
	}
	leave := map[string]any{"service_id": "leave-request", "answers": map[string]any{
		"leave_type": "annual", "dates": map[string]any{"from": "2027-02-01", "to": "2027-02-02"}}}

	// Hide one HR service on its own first, so we can check it stays hidden
	// after the category comes back.
	if code, out := c.do(http.MethodPost, "/api/admin/catalog/services/bcard/visibility", root, map[string]any{"hidden": true, "scope": "everyone"}); code != 200 || out["hidden"] != true {
		t.Fatalf("hide service: %d %v", code, out)
	}

	// Company admins can't hide a group-wide category for everyone…
	if code, _ := c.do(http.MethodPost, "/api/admin/catalog/categories/hr/visibility", acmeAdmin, map[string]any{"hidden": true, "scope": "everyone"}); code != 403 {
		t.Fatalf("company admin hid a group category for everyone: %d", code)
	}
	// …but a Super Admin can, and every HR service disappears everywhere.
	if code, out := c.do(http.MethodPost, "/api/admin/catalog/categories/hr/visibility", root, map[string]any{"hidden": true, "scope": "everyone"}); code != 200 || out["hidden"] != true {
		t.Fatalf("hide category: %d %v", code, out)
	}
	for _, tok := range []string{acmeEmp, betaEmp} {
		cats, svcs := catalogOf(tok)
		if cats["hr"] || svcs["leave-request"] || svcs["service-letter"] {
			t.Fatalf("hidden category still in the catalog: cats=%v", cats)
		}
		if !svcs["it-support"] {
			t.Fatal("other categories were affected")
		}
	}
	if code, _ := c.do(http.MethodGet, "/api/catalog/services/leave-request", acmeEmp, nil); code != 404 {
		t.Fatalf("service in a hidden category opened by link: %d", code)
	}
	if code, out := c.do(http.MethodPost, "/api/requests", acmeEmp, leave); code != 404 {
		t.Fatalf("request filed in a hidden category: %d %v", code, out)
	}
	if code, _ := c.uploadFile(acmeEmp, "leave-request", "medical_certificate", "c.pdf", pdfBytes); code != 404 {
		t.Fatalf("upload allowed for a hidden service: %d", code)
	}
	// Admins still see everything, with the flags.
	_, adm := c.do(http.MethodGet, "/api/admin/catalog/services", root, nil)
	if len(adm["services"].([]any)) < 35 {
		t.Fatal("admin list lost hidden services")
	}

	// Editing the category's name must not undo its visibility.
	if code, out := c.do(http.MethodPut, "/api/admin/catalog/categories/hr", root, map[string]any{"name": "People & HR", "icon": "👥", "sort": 10}); code != 200 || out["hidden"] != true {
		t.Fatalf("category edit changed visibility: %d %v", code, out)
	}

	// Show the category again: its services come back as they were — bcard,
	// hidden on its own, stays hidden.
	c.do(http.MethodPost, "/api/admin/catalog/categories/hr/visibility", root, map[string]any{"hidden": false, "scope": "everyone"})
	cats, svcs := catalogOf(acmeEmp)
	if !cats["hr"] || !svcs["leave-request"] || svcs["bcard"] {
		t.Fatalf("after showing the category: hr=%v leave=%v bcard=%v", cats["hr"], svcs["leave-request"], svcs["bcard"])
	}
	if code, out := c.do(http.MethodPost, "/api/requests", acmeEmp, leave); code != 201 {
		t.Fatalf("request after showing the category: %d %v", code, out)
	}

	// A company admin hides a group category just for their company.
	if code, out := c.do(http.MethodPost, "/api/admin/catalog/categories/facility/visibility", acmeAdmin, map[string]any{"hidden": true, "scope": "company"}); code != 200 {
		t.Fatalf("company hide: %d %v", code, out)
	}
	if cats, _ := catalogOf(acmeEmp); cats["facility"] {
		t.Fatal("facility still shown in acme")
	}
	if cats, _ := catalogOf(betaEmp); !cats["facility"] {
		t.Fatal("acme's hide leaked into beta")
	}
	// …and the same for a single group service.
	c.do(http.MethodPost, "/api/admin/catalog/services/it-support/visibility", acmeAdmin, map[string]any{"hidden": true, "scope": "company"})
	if _, svcs := catalogOf(acmeEmp); svcs["it-support"] {
		t.Fatal("it-support still shown in acme")
	}
	if _, svcs := catalogOf(betaEmp); !svcs["it-support"] {
		t.Fatal("acme's service hide leaked into beta")
	}
	// Company admins can't hide a group service for everyone.
	if code, _ := c.do(http.MethodPost, "/api/admin/catalog/services/vpn-access/visibility", acmeAdmin, map[string]any{"hidden": true, "scope": "everyone"}); code != 403 {
		t.Fatalf("company admin hid a group service for everyone: %d", code)
	}

	// Every change is audited.
	_, audit := c.do(http.MethodGet, "/api/admin/audit", root, nil)
	seen := map[string]int{}
	for _, e := range audit["entries"].([]any) {
		seen[e.(map[string]any)["action"].(string)]++
	}
	if seen["catalog.category_hidden"] < 2 || seen["catalog.category_shown"] < 1 || seen["catalog.service_hidden"] < 2 {
		t.Fatalf("visibility changes not audited: %v", seen)
	}
}
