package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"lyceumconnect/backend/internal/models"
	"lyceumconnect/backend/internal/store"
)

func colomboYear() int {
	loc, _ := time.LoadLocation("Asia/Colombo")
	return time.Now().In(loc).Year()
}

func TestHTTP_ReferenceNumbers(t *testing.T) {
	c := newTestServer(t)
	root, _ := c.login("root@lgh.lk", nil)
	if code, out := c.do(http.MethodPost, "/api/admin/users", root, map[string]any{
		"email": "emp@lgh.lk", "tenant_id": "lgh", "department": "Finance", "role_ids": []string{"employee"}}); code != 201 {
		t.Fatalf("invite: %d %v", code, out)
	}
	emp, _ := c.login("emp@lgh.lk", nil)
	year := colomboYear()

	leave := map[string]any{"service_id": "leave-request", "answers": map[string]any{
		"leave_type": "annual", "dates": map[string]any{"from": "2027-02-01", "to": "2027-02-02"}}}
	itTicket := map[string]any{"service_id": "it-support", "answers": map[string]any{
		"issue_category": "hardware", "impact": "single_user", "urgency": "low", "location": "hq", "description": "Laptop won't start"}}
	submit := func(body map[string]any) string {
		t.Helper()
		code, out := c.do(http.MethodPost, "/api/requests", emp, body)
		if code != 201 {
			t.Fatalf("submit %v: %d %v", body["service_id"], code, out)
		}
		return out["ref"].(string)
	}

	// Each category counts on its own: HR-YYYY-000001, -000002, IT-YYYY-000001.
	want := []struct {
		body map[string]any
		ref  string
	}{
		{leave, fmt.Sprintf("HR-%d-000001", year)},
		{leave, fmt.Sprintf("HR-%d-000002", year)},
		{itTicket, fmt.Sprintf("IT-%d-000001", year)},
	}
	for _, w := range want {
		if got := submit(w.body); got != w.ref {
			t.Fatalf("reference: got %s, want %s", got, w.ref)
		}
	}

	// References are found whatever the letter case.
	lower := strings.ToLower(fmt.Sprintf("hr-%d-000002", year))
	if code, out := c.do(http.MethodGet, "/api/requests/"+lower, emp, nil); code != 200 || out["ref"] != strings.ToUpper(lower) {
		t.Fatalf("case-insensitive lookup: %d %v", code, out)
	}

	// A number already taken (say, imported) is skipped, never reused.
	taken := fmt.Sprintf("IT-%d-000002", year)
	if _, err := c.s.CreateJobCard(context.Background(), &models.JobCard{Ref: taken, TenantID: "lgh", ServiceID: "it-support", ServiceName: "imported", Status: models.StatusSubmitted}); err != nil {
		t.Fatal(err)
	}
	if got := submit(itTicket); got != fmt.Sprintf("IT-%d-000003", year) {
		t.Fatalf("taken number not skipped: %s", got)
	}

	// Category codes: validated, unique, and REQ is reserved.
	put := func(id string, body map[string]any) (int, map[string]any) {
		return c.do(http.MethodPut, "/api/admin/catalog/categories/"+id, root, body)
	}
	for code, body := range map[int]map[string]any{
		400: {"name": "Knowledge", "icon": "📚", "sort": 50, "ref_prefix": "K1"},
		409: {"name": "Knowledge", "icon": "📚", "sort": 50, "ref_prefix": "hr"},
	} {
		if got, out := put("knowledge", body); got != code {
			t.Fatalf("ref_prefix %v: got %d, want %d (%v)", body["ref_prefix"], got, code, out)
		}
	}
	if code, _ := put("knowledge", map[string]any{"name": "Knowledge", "icon": "📚", "sort": 50, "ref_prefix": "REQ"}); code != 400 {
		t.Fatalf("REQ accepted as a category code: %d", code)
	}

	// Changing a code only affects new requests; old references still open.
	if code, out := put("hr", map[string]any{"name": "Human Resources", "icon": "👥", "sort": 10, "ref_prefix": "ppl"}); code != 200 || out["ref_prefix"] != "PPL" {
		t.Fatalf("rename code: %d %v", code, out)
	}
	if got := submit(leave); got != fmt.Sprintf("PPL-%d-000001", year) {
		t.Fatalf("after code change: %s", got)
	}
	if code, _ := c.do(http.MethodGet, fmt.Sprintf("/api/requests/HR-%d-000001", year), emp, nil); code != 200 {
		t.Fatalf("old reference lost after code change: %d", code)
	}

	// No code → REQ.
	if code, out := put("hr", map[string]any{"name": "Human Resources", "icon": "👥", "sort": 10, "ref_prefix": ""}); code != 200 {
		t.Fatalf("clear code: %d %v", code, out)
	}
	if got := submit(leave); got != fmt.Sprintf("REQ-%d-000001", year) {
		t.Fatalf("no category code: %s", got)
	}
}

func TestStore_NextRefPerYearAndConcurrent(t *testing.T) {
	c := newTestServer(t)
	ctx := context.Background()
	next := func(s store.Store, prefix string, year int) int64 {
		n, err := s.NextRef(ctx, prefix, year)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if a, b := next(c.s, "HR", 2026), next(c.s, "HR", 2026); a != 1 || b != 2 {
		t.Fatalf("HR 2026: %d, %d", a, b)
	}
	if n := next(c.s, "HR", 2027); n != 1 {
		t.Fatalf("new year should restart at 1, got %d", n)
	}
	if n := next(c.s, "IT", 2026); n != 1 {
		t.Fatalf("prefixes share a counter: %d", n)
	}

	// 50 at once: every number exactly once.
	var mu sync.Mutex
	seen := map[int64]bool{}
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := c.s.NextRef(ctx, "FM", 2026)
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if seen[n] {
				t.Errorf("number %d issued twice", n)
			}
			seen[n] = true
		}()
	}
	wg.Wait()
	for i := int64(1); i <= 50; i++ {
		if !seen[i] {
			t.Fatalf("gap: %d never issued", i)
		}
	}
}
