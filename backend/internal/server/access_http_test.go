package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"

	"lyceumconnect/backend/internal/access"
	"lyceumconnect/backend/internal/catalog"
	"lyceumconnect/backend/internal/config"
	"lyceumconnect/backend/internal/store"
	"lyceumconnect/backend/internal/store/storetest"
)

type client struct {
	t *testing.T
	e *echo.Echo
	s store.Store
}

func (c client) do(method, path, token string, body any) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "192.0.2.1:1234"
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	c.e.ServeHTTP(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (c client) login(email string, extra map[string]any) (string, map[string]any) {
	c.t.Helper()
	body := map[string]any{"email": email}
	for k, v := range extra {
		body[k] = v
	}
	code, out := c.do(http.MethodPost, "/api/auth/dev-login", "", body)
	if code != http.StatusOK {
		c.t.Fatalf("login %s: %d %v", email, code, out)
	}
	return out["token"].(string), out["user"].(map[string]any)
}

func newTestServer(t *testing.T) client {
	t.Helper()
	cfg := config.Config{JWTSecret: "test-secret", JWTTTLMinutes: 60, DevAuth: true, AllowedOrigin: "http://localhost", RateLimit: 10000}
	s := storetest.New(t)
	acc := access.New(s, []string{"root@lgh.lk"})
	if err := acc.EnsureSystemRoles(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := catalog.New(s).EnsureDefaults(context.Background()); err != nil {
		t.Fatal(err)
	}
	return client{t: t, e: New(cfg, s, acc), s: s}
}

func TestHTTP_AccountApprovalLifecycle(t *testing.T) {
	c := newTestServer(t)

	root, _ := c.login("root@lgh.lk", nil)
	code, me := c.do(http.MethodGet, "/api/me", root, nil)
	if code != 200 || me["status"] != "active" || me["permissions"].(map[string]any)["users.approve"] != "group" {
		t.Fatalf("bootstrap admin /me: %d %v", code, me)
	}

	// A new sign-in — even one asking for a role — is pending with no access.
	worker, u := c.login("worker@lgh.lk", map[string]any{"role": "group_super_admin"})
	if u["status"] != "pending" {
		t.Fatalf("dev login must not grant roles: %v", u)
	}
	code, out := c.do(http.MethodGet, "/api/requests", worker, nil)
	if code != 403 || out["code"] != "account_pending" {
		t.Fatalf("pending account reached the API: %d %v", code, out)
	}
	if code, _ := c.do(http.MethodGet, "/api/companies", worker, nil); code != 200 {
		t.Fatalf("pending account should list companies: %d", code)
	}
	if code, out := c.do(http.MethodPost, "/api/me/access-request", worker, map[string]any{"tenant_id": "lgh", "department": "IT"}); code != 200 {
		t.Fatalf("access request: %d %v", code, out)
	}

	// The admin sees and approves it.
	code, out = c.do(http.MethodGet, "/api/admin/users?status=pending", root, nil)
	users := out["users"].([]any)
	if code != 200 || len(users) != 1 {
		t.Fatalf("pending queue: %d %v", code, out)
	}
	id := users[0].(map[string]any)["id"].(string)
	if code, out := c.do(http.MethodPost, "/api/admin/users/"+id+"/approve", worker, map[string]any{
		"tenant_id": "lgh", "role_ids": []string{"employee"}}); code != 403 {
		t.Fatalf("pending user approved themselves: %d %v", code, out)
	}
	if code, out := c.do(http.MethodPost, "/api/admin/users/"+id+"/approve", root, map[string]any{
		"tenant_id": "lgh", "department": "IT", "role_ids": []string{"employee"}}); code != 200 {
		t.Fatalf("approve: %d %v", code, out)
	}

	// Same token, next request: access applies immediately.
	if code, out := c.do(http.MethodGet, "/api/requests", worker, nil); code != 200 {
		t.Fatalf("approved account blocked: %d %v", code, out)
	}
	if code, out := c.do(http.MethodPost, "/api/requests", worker, map[string]any{"service_id": "it-support",
		"answers": map[string]any{"issue_category": "hardware", "impact": "single_user", "urgency": "low", "location": "hq", "description": "Laptop won't start"}}); code != 201 {
		t.Fatalf("approved employee could not raise a request: %d %v", code, out)
	}
	code, out = c.do(http.MethodGet, "/api/admin/users", worker, nil)
	if code != 403 || out["permission"] != "users.view" {
		t.Fatalf("employee reached admin API: %d %v", code, out)
	}
	if code, _ := c.do(http.MethodGet, "/api/reports/overview", worker, nil); code != 403 {
		t.Fatalf("employee reached reports: %d", code)
	}

	// Suspension cuts access on the next request.
	if code, out := c.do(http.MethodPost, "/api/admin/users/"+id+"/suspend", root, map[string]any{"reason": "test"}); code != 200 {
		t.Fatalf("suspend: %d %v", code, out)
	}
	code, out = c.do(http.MethodGet, "/api/requests", worker, nil)
	if code != 403 || out["code"] != "account_suspended" {
		t.Fatalf("suspended account kept access: %d %v", code, out)
	}

	// The whole story is in the audit log.
	code, out = c.do(http.MethodGet, "/api/admin/audit", root, nil)
	seen := map[string]bool{}
	for _, e := range out["entries"].([]any) {
		seen[e.(map[string]any)["action"].(string)] = true
	}
	for _, a := range []string{"account.bootstrap_super_admin", "account.registered", "account.access_requested", "account.approved", "account.suspended"} {
		if !seen[a] {
			t.Errorf("audit log is missing %s (have %v)", a, seen)
		}
	}
}

func TestHTTP_RoleEditorAndCatalog(t *testing.T) {
	c := newTestServer(t)
	root, _ := c.login("root@lgh.lk", nil)

	code, out := c.do(http.MethodGet, "/api/admin/permissions", root, nil)
	if code != 200 || len(out["modules"].([]any)) == 0 {
		t.Fatalf("catalog: %d %v", code, out)
	}
	code, out = c.do(http.MethodPost, "/api/admin/roles", root, map[string]any{
		"name": "Knowledge Editor", "tenant_id": "",
		"grants": []map[string]string{
			{"module": "knowledge", "action": "view", "scope": "company"},
			{"module": "knowledge", "action": "create", "scope": "company"},
			{"module": "knowledge", "action": "update", "scope": "company"},
		}})
	if code != 201 {
		t.Fatalf("create role: %d %v", code, out)
	}
	roleID := out["id"].(string)
	code, out = c.do(http.MethodPut, "/api/admin/roles/"+roleID, root, map[string]any{
		"name": "Knowledge Editor", "grants": []map[string]string{{"module": "knowledge", "action": "delete", "scope": "everywhere"}}})
	if code != 400 {
		t.Fatalf("invalid scope accepted: %d %v", code, out)
	}
	if code, out := c.do(http.MethodPut, "/api/admin/roles/group_super_admin", root, map[string]any{"name": "x"}); code != 403 {
		t.Fatalf("locked role edited: %d %v", code, out)
	}
	if code, _ := c.do(http.MethodDelete, "/api/admin/roles/"+roleID, root, nil); code != 204 {
		t.Fatalf("delete unused role: %d", code)
	}
}

func TestHTTP_ManagerSeesAndApprovesDepartmentRequests(t *testing.T) {
	c := newTestServer(t)
	root, _ := c.login("root@lgh.lk", nil)
	for _, p := range []struct{ email, dept, role string }{
		{"emp@lgh.lk", "Finance", "employee"}, {"hod@lgh.lk", "Finance", "hod_manager"}, {"other.hod@lgh.lk", "Sales", "hod_manager"},
	} {
		if code, out := c.do(http.MethodPost, "/api/admin/users", root, map[string]any{
			"email": p.email, "tenant_id": "lgh", "department": p.dept, "role_ids": []string{p.role}}); code != 201 {
			t.Fatalf("invite %s: %d %v", p.email, code, out)
		}
	}
	emp, _ := c.login("emp@lgh.lk", nil)
	hod, _ := c.login("hod@lgh.lk", nil)
	other, _ := c.login("other.hod@lgh.lk", nil)

	code, jc := c.do(http.MethodPost, "/api/requests", emp, map[string]any{"service_id": "leave-request",
		"answers": map[string]any{"leave_type": "annual", "dates": map[string]any{"from": "2027-01-05", "to": "2027-01-07"}}})
	if code != 201 || jc["status"] != "pending_approval" {
		t.Fatalf("leave request: %d %v", code, jc)
	}
	ref := jc["ref"].(string)

	count := func(tok string) int {
		_, out := c.do(http.MethodGet, "/api/requests?view=team", tok, nil)
		return len(out["requests"].([]any))
	}
	if n := count(hod); n != 1 {
		t.Fatalf("Finance HOD should see the Finance request, got %d", n)
	}
	if n := count(other); n != 0 {
		t.Fatalf("Sales HOD should not see Finance requests, got %d", n)
	}
	if n := count(emp); n != 0 {
		t.Fatalf("employee team view should be empty, got %d", n)
	}
	if code, out := c.do(http.MethodPost, "/api/requests/"+ref+"/approve", other, map[string]any{"decision": "approve"}); code != 403 {
		t.Fatalf("other department's HOD approved: %d %v", code, out)
	}
	if code, out := c.do(http.MethodPost, "/api/requests/"+ref+"/approve", hod, map[string]any{"decision": "approve"}); code != 200 {
		t.Fatalf("department HOD could not approve: %d %v", code, out)
	}
}
