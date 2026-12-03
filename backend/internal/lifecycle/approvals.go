package lifecycle

import (
	"context"
	"fmt"
	"path"
	"strings"
	"time"

	"lyceumconnect/backend/internal/models"
	"lyceumconnect/backend/internal/rbac"
)

// CanApproveStep reports whether the principal may decide an approval step,
// and how (empty, or "as administrator" for a Super Admin override):
//
//	line_manager — holds requests.approve over the requester's department
//	role         — holds the named role, in the request's company
//	user         — is the named person
//
// Nobody approves their own request.
func CanApproveStep(p rbac.Principal, jc *models.JobCard, st models.ApprovalRun) (string, bool) {
	if !p.Active() || p.User.ID == jc.RequesterID {
		return "", false
	}
	switch st.Approver {
	case "line_manager":
		if p.CanOn(rbac.ModRequests, rbac.ActionApprove, requesterSide(jc)) {
			return "", true
		}
	case "role":
		if p.User.HasRole(models.Role(st.RoleID)) && (p.User.TenantID == jc.TenantID || p.Scope(rbac.ModRequests, rbac.ActionView) >= rbac.ScopeGroup) {
			return "", true
		}
	case "user":
		if st.UserEmail != "" && strings.EqualFold(p.User.Email, st.UserEmail) {
			return "", true
		}
	}
	if p.Scope(rbac.ModRequests, rbac.ActionApprove) >= rbac.ScopeGroup {
		return "as administrator", true // escalation path, recorded in the timeline
	}
	return "", false
}

// CanApproveCurrent reports whether the principal may decide the step the
// request is waiting on.
func CanApproveCurrent(p rbac.Principal, jc *models.JobCard) (string, bool) {
	if jc.Status != models.StatusPendingApproval {
		return "", false
	}
	if len(jc.Approvals) == 0 {
		return CanApproveStep(p, jc, models.ApprovalRun{Approver: "line_manager"})
	}
	if jc.ApprovalAt < 0 || jc.ApprovalAt >= len(jc.Approvals) {
		return "", false
	}
	return CanApproveStep(p, jc, jc.Approvals[jc.ApprovalAt])
}

// uploadCheck validates an upload referenced by a file answer: it must be the
// requester's own, for this service and field, not yet used, and within the
// field's size and type limits.
func (s *Service) uploadCheck(ctx context.Context, actor rbac.Principal, serviceID string) func(models.FormField, string) error {
	return func(f models.FormField, id string) error {
		u, err := s.store.GetUpload(ctx, id)
		if err != nil {
			return fmt.Errorf("couldn't check the file")
		}
		if u == nil || u.OwnerID != actor.User.ID || u.ServiceID != serviceID || u.FieldKey != f.Key {
			return fmt.Errorf("a file wasn't found; upload it again")
		}
		if u.JobRef != "" {
			return fmt.Errorf("%s is already attached to %s", u.Name, u.JobRef)
		}
		limit := f.MaxSizeMB
		if limit <= 0 {
			limit = 10
		}
		if u.Size > int64(limit)<<20 {
			return fmt.Errorf("%s is larger than %d MB", u.Name, limit)
		}
		ext := strings.ToLower(strings.TrimPrefix(path.Ext(u.Name), "."))
		if len(f.Accept) > 0 && !models.Contains(f.Accept, ext) {
			return fmt.Errorf("%s: only %s files are accepted", u.Name, strings.Join(f.Accept, ", "))
		}
		return nil
	}
}

// attach links the validated uploads to the new request.
func (s *Service) attach(ctx context.Context, jc *models.JobCard, files map[string][]string) error {
	if len(files) == 0 {
		return nil
	}
	now := time.Now().UTC()
	for field, ids := range files {
		for _, id := range ids {
			u, err := s.store.GetUpload(ctx, id)
			if err != nil || u == nil {
				return errf(500, "could not attach a file")
			}
			u.JobRef, u.LinkedAt = jc.Ref, &now
			if err := s.store.UpdateUpload(ctx, u); err != nil {
				return errf(500, "could not attach a file")
			}
			jc.Attachments = append(jc.Attachments, models.Attachment{ID: u.ID, FieldKey: field, Name: u.Name,
				ContentType: u.ContentType, Size: u.Size, UploadedAt: u.CreatedAt})
		}
	}
	if err := s.store.UpdateJobCard(ctx, jc); err != nil {
		return errf(500, "could not attach files")
	}
	return nil
}
