package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"lyceumconnect/backend/internal/attachments"
	"lyceumconnect/backend/internal/catalog"
	"lyceumconnect/backend/internal/config"
	"lyceumconnect/backend/internal/forms"
	"lyceumconnect/backend/internal/httpx"
	"lyceumconnect/backend/internal/lifecycle"
	"lyceumconnect/backend/internal/middleware"
	"lyceumconnect/backend/internal/models"
	"lyceumconnect/backend/internal/rbac"
	"lyceumconnect/backend/internal/store"
)

// catalogAPI serves the service catalog, request forms, attachments and the
// approvals inbox.
type catalogAPI struct {
	cat   *catalog.Service
	store store.Store
	blobs attachments.Blobs
}

// pickBlobs uses Supabase Storage when its service key is configured (and the
// private bucket can be reached), otherwise the backend's own database.
func pickBlobs(cfg config.Config, s store.Store) attachments.Blobs {
	if cfg.SupabaseURL != "" && cfg.SupabaseServiceKey != "" {
		sb := attachments.Supabase{BaseURL: cfg.SupabaseURL, ServiceKey: cfg.SupabaseServiceKey, Bucket: cfg.AttachmentsBucket}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := sb.EnsureBucket(ctx); err != nil {
			log.Printf("attachments: Supabase Storage unavailable (%v); storing files in the database", err)
			return attachments.DB{S: s}
		}
		log.Printf("attachments: Supabase Storage, private bucket %q", cfg.AttachmentsBucket)
		return sb
	}
	log.Printf("attachments: stored in the database (set SUPABASE_SERVICE_ROLE_KEY for Supabase Storage)")
	return attachments.DB{S: s}
}

func catalogFail(c echo.Context, err error) error {
	var ce *catalog.Error
	if errors.As(err, &ce) {
		body := map[string]any{"error": ce.Msg}
		if len(ce.Fields) > 0 {
			body["fields"] = ce.Fields
		}
		return c.JSON(ce.Code, body)
	}
	log.Printf("catalog: %v", err)
	return httpx.Err(c, http.StatusInternalServerError, "unexpected error")
}

// ---- requester side ------------------------------------------------------------------

func (a *catalogAPI) browse(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	l, err := a.cat.Browse(c.Request().Context(), p)
	if err != nil {
		return catalogFail(c, err)
	}
	return httpx.OK(c, l)
}

func (a *catalogAPI) offering(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	o, err := a.cat.Offering(c.Request().Context(), p, c.Param("id"))
	if err != nil {
		return catalogFail(c, err)
	}
	return httpx.OK(c, o)
}

// fieldTypes describes the form builder's vocabulary.
func (a *catalogAPI) fieldTypes(c echo.Context) error {
	return httpx.OK(c, map[string]any{
		"types": forms.Types, "operators": forms.Ops, "extensions": forms.AllowedExtensions,
		"max_file_mb": forms.MaxFileSizeMB, "max_fields": forms.MaxFields,
	})
}

// upload accepts one file for a file question on a service's form. The
// request that uses it is submitted afterwards with the returned ID.
func (a *catalogAPI) upload(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	ctx := c.Request().Context()
	svc, err := a.store.GetService(ctx, c.FormValue("service_id"))
	if err != nil || svc == nil {
		return httpx.Err(c, http.StatusNotFound, "this service isn't available to you")
	}
	if ok, err := a.cat.CanRequest(ctx, p, *svc); err != nil || !ok {
		return httpx.Err(c, http.StatusNotFound, "this service isn't available to you")
	}
	form, err := a.cat.PublishedForm(ctx, *svc)
	if err != nil {
		return httpx.Err(c, http.StatusInternalServerError, "could not load the form")
	}
	var field *models.FormField
	for i := range form.Fields {
		if form.Fields[i].Key == c.FormValue("field") && form.Fields[i].Type == forms.File {
			field = &form.Fields[i]
		}
	}
	if field == nil {
		return httpx.Err(c, http.StatusBadRequest, "this question doesn't take files")
	}
	fh, err := c.FormFile("file")
	if err != nil {
		return httpx.Err(c, http.StatusBadRequest, "choose a file")
	}
	limitMB := field.MaxSizeMB
	if limitMB <= 0 {
		limitMB = forms.DefaultFileMB
	}
	if fh.Size > int64(limitMB)<<20 {
		return httpx.Err(c, http.StatusRequestEntityTooLarge, fmt.Sprintf("files can be at most %d MB", limitMB))
	}
	f, err := fh.Open()
	if err != nil {
		return httpx.Err(c, http.StatusBadRequest, "couldn't read the file")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(limitMB)<<20+1))
	if err != nil || int64(len(data)) > int64(limitMB)<<20 {
		return httpx.Err(c, http.StatusRequestEntityTooLarge, fmt.Sprintf("files can be at most %d MB", limitMB))
	}
	if len(data) == 0 {
		return httpx.Err(c, http.StatusBadRequest, "the file is empty")
	}
	name := attachments.SafeName(fh.Filename)
	ext, ct, sum, err := attachments.Inspect(name, data, field.Accept)
	if err != nil {
		return httpx.Err(c, http.StatusUnsupportedMediaType, err.Error())
	}
	now := time.Now().UTC()
	id := attachments.NewID()
	key := fmt.Sprintf("requests/%s/%s/%s.%s", p.User.TenantID, now.Format("2006-01"), id, ext)
	if err := a.blobs.Put(ctx, key, ct, data); err != nil {
		log.Printf("attachments: put %s: %v", key, err)
		return httpx.Err(c, http.StatusBadGateway, "couldn't store the file; try again")
	}
	u := &models.Upload{ID: id, OwnerID: p.User.ID, TenantID: p.User.TenantID, ServiceID: svc.ID, FieldKey: field.Key,
		Name: name, ContentType: ct, Size: int64(len(data)), SHA256: sum, StorageKey: key, CreatedAt: now}
	if err := a.store.CreateUpload(ctx, u); err != nil {
		return httpx.Err(c, http.StatusInternalServerError, "couldn't record the file")
	}
	return c.JSON(http.StatusCreated, map[string]any{"id": u.ID, "name": u.Name, "size": u.Size, "content_type": u.ContentType})
}

// download serves an attachment of a request the caller may see.
func (a *catalogAPI) download(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	ctx := c.Request().Context()
	jc, err := a.store.GetJobCard(ctx, c.Param("ref"))
	if err != nil || jc == nil || !lifecycle.CanView(p, jc) {
		return httpx.Err(c, http.StatusNotFound, "no such file")
	}
	var att *models.Attachment
	for i := range jc.Attachments {
		if jc.Attachments[i].ID == c.Param("id") {
			att = &jc.Attachments[i]
		}
	}
	if att == nil {
		return httpx.Err(c, http.StatusNotFound, "no such file")
	}
	u, err := a.store.GetUpload(ctx, att.ID)
	if err != nil || u == nil || u.JobRef != jc.Ref {
		return httpx.Err(c, http.StatusNotFound, "no such file")
	}
	data, _, err := a.blobs.Get(ctx, u.StorageKey)
	if err != nil {
		log.Printf("attachments: get %s: %v", u.StorageKey, err)
		return httpx.Err(c, http.StatusBadGateway, "couldn't fetch the file")
	}
	h := c.Response().Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, no-store")
	disp := "attachment"
	if strings.HasPrefix(u.ContentType, "image/") || u.ContentType == "application/pdf" {
		if c.QueryParam("inline") == "1" {
			disp = "inline"
		}
	}
	h.Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disp, strings.ReplaceAll(u.Name, `"`, "")))
	return c.Blob(http.StatusOK, u.ContentType, data)
}

// approvals lists requests waiting for a decision from the caller.
func (a *catalogAPI) approvals(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	out := []map[string]any{}
	for _, q := range []models.Queue{models.QueueLGHIT, models.QueueZTE, models.QueueDepartment} {
		cards, err := a.store.ListJobCardsByQueue(c.Request().Context(), "", q)
		if err != nil {
			return httpx.Err(c, http.StatusInternalServerError, "could not load approvals")
		}
		for i := range cards {
			jc := &cards[i]
			how, ok := lifecycle.CanApproveCurrent(p, jc)
			if !ok {
				continue
			}
			step := "Line manager"
			if jc.ApprovalAt < len(jc.Approvals) {
				step = jc.Approvals[jc.ApprovalAt].Name
			}
			out = append(out, map[string]any{"ref": jc.Ref, "service_name": jc.ServiceName, "requester_name": jc.RequesterName,
				"requester_department": jc.RequesterDept, "tenant_id": jc.TenantID, "step": step, "as": how,
				"created_at": jc.CreatedAt, "priority": jc.Priority})
		}
	}
	return httpx.OK(c, map[string]any{"approvals": out})
}

// ---- catalog management ------------------------------------------------------------

func (a *catalogAPI) adminList(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	svcs, err := a.cat.ListForAdmin(c.Request().Context(), p)
	if err != nil {
		return catalogFail(c, err)
	}
	cats, err := a.store.ListCategories(c.Request().Context())
	if err != nil {
		return catalogFail(c, err)
	}
	return httpx.OK(c, map[string]any{"services": svcs, "categories": cats})
}

func (a *catalogAPI) adminGet(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	v, err := a.cat.Get(c.Request().Context(), p, c.Param("id"))
	if err != nil {
		return catalogFail(c, err)
	}
	return httpx.OK(c, v)
}

func (a *catalogAPI) adminCreate(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	var in catalog.Input
	if err := c.Bind(&in); err != nil {
		return httpx.Err(c, http.StatusBadRequest, "invalid body")
	}
	s, err := a.cat.Create(c.Request().Context(), p, in)
	if err != nil {
		return catalogFail(c, err)
	}
	return c.JSON(http.StatusCreated, s)
}

func (a *catalogAPI) adminUpdate(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	var in catalog.Input
	if err := c.Bind(&in); err != nil {
		return httpx.Err(c, http.StatusBadRequest, "invalid body")
	}
	s, err := a.cat.Update(c.Request().Context(), p, c.Param("id"), in)
	if err != nil {
		return catalogFail(c, err)
	}
	return httpx.OK(c, s)
}

func (a *catalogAPI) adminSaveForm(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	var body struct {
		Fields []models.FormField `json:"fields"`
	}
	if err := c.Bind(&body); err != nil {
		return httpx.Err(c, http.StatusBadRequest, "invalid body")
	}
	f, err := a.cat.SaveDraft(c.Request().Context(), p, c.Param("id"), body.Fields)
	if err != nil {
		return catalogFail(c, err)
	}
	return httpx.OK(c, f)
}

func (a *catalogAPI) adminDiscardDraft(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	if err := a.cat.DiscardDraft(c.Request().Context(), p, c.Param("id")); err != nil {
		return catalogFail(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (a *catalogAPI) adminPublish(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	s, err := a.cat.Publish(c.Request().Context(), p, c.Param("id"))
	if err != nil {
		return catalogFail(c, err)
	}
	return httpx.OK(c, s)
}

func (a *catalogAPI) adminStatus(status models.ServiceStatus) echo.HandlerFunc {
	return func(c echo.Context) error {
		p, _ := middleware.CurrentPrincipal(c)
		s, err := a.cat.SetStatus(c.Request().Context(), p, c.Param("id"), status)
		if err != nil {
			return catalogFail(c, err)
		}
		return httpx.OK(c, s)
	}
}

func (a *catalogAPI) adminDelete(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	if err := a.cat.Delete(c.Request().Context(), p, c.Param("id")); err != nil {
		return catalogFail(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (a *catalogAPI) adminHidden(hidden bool) echo.HandlerFunc {
	return func(c echo.Context) error {
		p, _ := middleware.CurrentPrincipal(c)
		s, err := a.cat.SetHidden(c.Request().Context(), p, c.Param("id"), hidden)
		if err != nil {
			return catalogFail(c, err)
		}
		return httpx.OK(c, s)
	}
}

type visibilityReq struct {
	Hidden bool   `json:"hidden"`
	Scope  string `json:"scope"` // everyone | company
}

func (a *catalogAPI) serviceVisibility(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	var r visibilityReq
	if err := c.Bind(&r); err != nil {
		return httpx.Err(c, http.StatusBadRequest, "invalid body")
	}
	s, err := a.cat.SetVisibility(c.Request().Context(), p, c.Param("id"), r.Hidden, r.Scope)
	if err != nil {
		return catalogFail(c, err)
	}
	return httpx.OK(c, s)
}

func (a *catalogAPI) categoryVisibility(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	var r visibilityReq
	if err := c.Bind(&r); err != nil {
		return httpx.Err(c, http.StatusBadRequest, "invalid body")
	}
	cat, err := a.cat.SetCategoryVisibility(c.Request().Context(), p, c.Param("id"), r.Hidden, r.Scope)
	if err != nil {
		return catalogFail(c, err)
	}
	return httpx.OK(c, cat)
}

func (a *catalogAPI) adminVersion(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	v, err := a.cat.Get(c.Request().Context(), p, c.Param("id"))
	if err != nil {
		return catalogFail(c, err)
	}
	var n int
	if _, err := fmt.Sscan(c.Param("version"), &n); err != nil {
		return httpx.Err(c, http.StatusBadRequest, "bad version")
	}
	f, err := a.store.GetForm(c.Request().Context(), v.ID, n)
	if err != nil || f == nil {
		return httpx.Err(c, http.StatusNotFound, "no such version")
	}
	return httpx.OK(c, f)
}

func (a *catalogAPI) adminSaveCategory(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	var cat models.Category
	if err := c.Bind(&cat); err != nil {
		return httpx.Err(c, http.StatusBadRequest, "invalid body")
	}
	if id := c.Param("id"); id != "" {
		cat.ID = id
	}
	out, err := a.cat.SaveCategory(c.Request().Context(), p, cat)
	if err != nil {
		return catalogFail(c, err)
	}
	return httpx.OK(c, out)
}

func (a *catalogAPI) adminDeleteCategory(c echo.Context) error {
	p, _ := middleware.CurrentPrincipal(c)
	if err := a.cat.DeleteCategory(c.Request().Context(), p, c.Param("id")); err != nil {
		return catalogFail(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

// requires: catalog managers need view to read and update/create/delete to
// change; per-service scope is checked inside the catalog service.
var _ = rbac.ModCatalog
