// Package lifecycle orchestrates the Service Request lifecycle (spec §3):
// submission → job card → routing → (approval) → acknowledge → in-progress →
// complete → CSAT, with an audit entry and notification fan-out at every step.
//
// It is the transaction script that ties together the Routing Engine, the
// store, the audit primitive, and the notifier. State transitions are validated
// here; handlers stay thin.
package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"lyceumconnect/backend/internal/audit"
	"lyceumconnect/backend/internal/catalog"
	"lyceumconnect/backend/internal/forms"
	"lyceumconnect/backend/internal/models"
	"lyceumconnect/backend/internal/notify"
	"lyceumconnect/backend/internal/pii"
	"lyceumconnect/backend/internal/rbac"
	"lyceumconnect/backend/internal/routing"
	"lyceumconnect/backend/internal/store"
)

// Error carries an HTTP status so handlers can map failures without a switch.
// Fields lists per-question problems for form validation errors.
type Error struct {
	Code   int
	Msg    string
	Fields forms.Errors
}

func (e *Error) Error() string { return e.Msg }
func errf(code int, format string, a ...any) *Error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, a...)}
}

type Service struct {
	store    store.Store
	notifier *notify.Notifier
	catalog  *catalog.Service
	refZone  *time.Location // decides which year a reference belongs to
}

func New(s store.Store, n *notify.Notifier) *Service {
	zone, err := time.LoadLocation("Asia/Colombo")
	if err != nil {
		zone = time.UTC
	}
	return &Service{store: s, notifier: n, catalog: catalog.New(s), refZone: zone}
}

// SetRefTimezone sets the time zone whose calendar year starts a new
// reference-number sequence (default Asia/Colombo).
func (s *Service) SetRefTimezone(loc *time.Location) {
	if loc != nil {
		s.refZone = loc
	}
}

// create issues the request's reference number (PREFIX-YEAR-NNNNNN from the
// per-prefix yearly counter) and stores the job card. A number can only be
// taken once; if it somehow already exists the next one is used.
func (s *Service) create(ctx context.Context, jc *models.JobCard, prefix string) (*models.JobCard, error) {
	year := time.Now().In(s.refZone).Year()
	for attempt := 0; attempt < 5; attempt++ {
		n, err := s.store.NextRef(ctx, prefix, year)
		if err != nil {
			return nil, errf(500, "could not issue a reference number")
		}
		jc.Ref = catalog.FormatRef(prefix, year, n)
		created, err := s.store.CreateJobCard(ctx, jc)
		if err == store.ErrConflict {
			continue
		}
		if err != nil {
			return nil, errf(500, "could not create job card")
		}
		return created, nil
	}
	return nil, errf(500, "could not issue a unique reference number")
}

// SubmitInput is the payload from request-form.html.
type SubmitInput struct {
	ServiceID string
	Priority  string
	// Answers are the form answers keyed by field key (strings, numbers,
	// booleans, lists, {from,to} for date ranges, upload IDs for files).
	Answers map[string]any
	// Fields is the older flat text form; used only when Answers is empty.
	Fields map[string]string
}

// Submit validates the answers against the service's published form,
// creates the Job Card, starts its approval chain (or routes it straight to
// the fulfilling queue), attaches uploaded files and notifies
// (spec §3.1–3.4; ITIL 4 Service Request Management).
func (s *Service) Submit(ctx context.Context, actor rbac.Principal, in SubmitInput) (*models.JobCard, error) {
	svc, err := s.store.GetService(ctx, in.ServiceID)
	if err != nil {
		return nil, errf(500, "service lookup failed")
	}
	if svc == nil || svc.IsLink() {
		return nil, errf(404, "this service isn't available to you: %s", in.ServiceID)
	}
	if ok, err := s.catalog.CanRequest(ctx, actor, *svc); err != nil {
		return nil, errf(500, "service lookup failed")
	} else if !ok {
		return nil, errf(404, "this service isn't available to you: %s", in.ServiceID)
	}
	form, err := s.catalog.PublishedForm(ctx, *svc)
	if err != nil {
		return nil, errf(500, "could not load the form")
	}
	answers := in.Answers
	if len(answers) == 0 && len(in.Fields) > 0 {
		answers = map[string]any{}
		for k, v := range in.Fields {
			answers[k] = v
		}
		if _, ok := answers["details"]; !ok {
			answers["details"] = in.Fields["requestDesc"] // older generic form
		}
	}
	now := time.Now().UTC()
	res, err := forms.Validate(form.Fields, answers, now, s.uploadCheck(ctx, actor, svc.ID))
	if err != nil {
		var fe forms.Errors
		if errors.As(err, &fe) {
			return nil, &Error{Code: 400, Msg: "please correct the highlighted answers", Fields: fe}
		}
		return nil, errf(400, "%v", err)
	}

	// Searchable text summary, PII-masked (spec §13.1 / PDPA). The full answers
	// stay on the card for the people handling it.
	fields := map[string]string{}
	for _, a := range res.Answers {
		fields[a.Key] = pii.Mask(a.Display)
	}
	priority := in.Priority
	if priority == "" {
		priority = "Normal"
	}

	plan := routing.Route(*svc)
	jc := &models.JobCard{
		TenantID:       actor.User.TenantID,
		ServiceID:      svc.ID,
		ServiceName:    svc.Name,
		Category:       svc.Category,
		RequesterID:    actor.User.ID,
		RequesterName:  actor.User.Name,
		RequesterEmail: actor.User.Email,
		RequesterDept:  actor.User.Department,
		HandlingDept:   svc.Department,
		Priority:       priority,
		Fields:         fields,
		FormVersion:    form.Version,
		Answers:        res.Answers,
		Queue:          plan.Queue,
		RoutePath:      plan.Path,
		SLADeadline:    now.Add(time.Duration(svc.SLAHours) * time.Hour),
	}

	// The approval chain: every step whose condition matches the answers.
	for _, st := range svc.Approvals {
		if st.When != nil && !forms.Evaluate(st.When, res.Values) {
			continue
		}
		jc.Approvals = append(jc.Approvals, models.ApprovalRun{Name: st.Name, Approver: st.Approver,
			RoleID: st.RoleID, UserEmail: st.UserEmail, Status: "waiting"})
	}
	jc.Approval = models.Approval{Required: len(jc.Approvals) > 0}
	jc.Log(actor.User.ID, actor.User.PrimaryRole(), models.StatusSubmitted, "Request submitted")
	if len(jc.Approvals) > 0 {
		jc.Approvals[0].Status = "pending"
		jc.Log("system", "", models.StatusPendingApproval, "Waiting for approval: "+jc.Approvals[0].Name)
	} else {
		jc.Log("system", "", plan.Status, plan.Reason)
	}

	created, err := s.create(ctx, jc, s.catalog.RefPrefix(ctx, *svc))
	if err != nil {
		return nil, err
	}
	if err := s.attach(ctx, created, res.FileIDs); err != nil {
		return nil, err
	}

	_ = audit.Record(ctx, s.store, actor.User, "jobcard.created", "jobcard:"+created.Ref, map[string]any{
		"service": svc.ID, "form_version": form.Version, "queue": created.Queue, "route": plan.Path,
		"approval_steps": len(created.Approvals), "attachments": len(created.Attachments),
	})
	s.notifier.Notify(ctx, notify.Event{
		JobRef: created.Ref, Kind: "submitted", Recipient: actor.User.Email, Category: svc.Category,
		Message: fmt.Sprintf("Your request %q was submitted (%s).", svc.Name, created.Ref),
	})

	// Slack Hub routing extras: send actionable messages to the right channel so
	// the request can be approved/forwarded straight from Slack (spec §6.2).
	if len(created.Approvals) > 0 {
		s.notifier.Notify(ctx, notify.Event{
			JobRef: created.Ref, Kind: "approval_needed", Category: svc.Category, Recipient: "#approvals",
			Message: fmt.Sprintf("Approval needed (%s) for %s (%s), requested by %s.", created.Approvals[0].Name, svc.Name, created.Ref, actor.User.Name),
			Actions: []notify.Action{
				{Label: "Approve", Action: "approve", Value: created.Ref},
				{Label: "Reject", Action: "reject-approval", Value: created.Ref},
			},
		})
	} else if created.Queue == models.QueueLGHIT {
		s.notifier.Notify(ctx, notify.Event{
			JobRef: created.Ref, Kind: "lgh_it_review", Category: svc.Category, Recipient: "#it-requests",
			Message: fmt.Sprintf("New IT request %s (%s) awaiting LGH IT review.", svc.Name, created.Ref),
			Actions: []notify.Action{
				{Label: "Forward to ZTE", Action: "forward", Value: created.Ref},
				{Label: "Reject", Action: "reject", Value: created.Ref},
			},
		})
	}
	return created, nil
}

// Approve records a decision on the current approval step. Approving the last
// step sends the request on to its fulfilling queue (spec §3.6).
func (s *Service) Approve(ctx context.Context, actor rbac.Principal, ref, decision, comment string) (*models.JobCard, error) {
	jc, e := s.get(ctx, ref)
	if e != nil {
		return nil, e
	}
	if jc.Status != models.StatusPendingApproval {
		return nil, errf(409, "request is not awaiting approval")
	}
	if jc.RequesterID == actor.User.ID {
		return nil, errf(403, "you can't approve your own request")
	}
	legacy := len(jc.Approvals) == 0 // made before approval chains: one line-manager gate
	if legacy {
		jc.Approvals = []models.ApprovalRun{{Name: "Line manager", Approver: "line_manager", Status: "pending"}}
		jc.ApprovalAt = 0
	}
	if jc.ApprovalAt < 0 || jc.ApprovalAt >= len(jc.Approvals) {
		return nil, errf(409, "request has no approval step waiting")
	}
	step := &jc.Approvals[jc.ApprovalAt]
	how, ok := CanApproveStep(actor, jc, *step)
	if !ok {
		return nil, errf(403, "you aren't the approver for this step (%s)", step.Name)
	}
	comment = strings.TrimSpace(comment)
	now := time.Now().UTC()
	jc.Approval.Decision, jc.Approval.ByID, jc.Approval.At, jc.Approval.Comment = decision, actor.User.ID, now, comment
	who := actor.User.Name
	if how != "" {
		who += " (" + how + ")"
	}
	switch decision {
	case "approve":
		step.Status, step.ByID, step.ByName, step.At, step.Comment = "approved", actor.User.ID, actor.User.Name, &now, comment
		if jc.ApprovalAt+1 < len(jc.Approvals) {
			jc.ApprovalAt++
			jc.Approvals[jc.ApprovalAt].Status = "pending"
			jc.Log(actor.User.ID, actor.User.PrimaryRole(), models.StatusPendingApproval,
				fmt.Sprintf("%s approved by %s; waiting for %s", step.Name, who, jc.Approvals[jc.ApprovalAt].Name))
		} else {
			svc, _ := s.store.GetService(ctx, jc.ServiceID)
			status := models.StatusUnderReview
			if svc != nil {
				status = routing.Route(*svc).Status
			}
			jc.Log(actor.User.ID, actor.User.PrimaryRole(), status, fmt.Sprintf("%s approved by %s; all approvals complete", step.Name, who))
		}
	case "reject":
		if comment == "" {
			return nil, errf(400, "give a reason for rejecting")
		}
		step.Status, step.ByID, step.ByName, step.At, step.Comment = "rejected", actor.User.ID, actor.User.Name, &now, comment
		jc.Log(actor.User.ID, actor.User.PrimaryRole(), models.StatusRejected, fmt.Sprintf("Rejected at %s by %s: %s", step.Name, who, comment))
	case "more_info":
		if comment == "" {
			return nil, errf(400, "say what information is needed")
		}
		jc.Log(actor.User.ID, actor.User.PrimaryRole(), models.StatusPendingApproval, fmt.Sprintf("%s (%s) asked for more information: %s", who, step.Name, comment))
	default:
		return nil, errf(400, "decision must be approve, reject, or more_info")
	}
	return s.persist(ctx, actor, jc, "jobcard.approval_"+decision,
		fmt.Sprintf("Your request %s: %s %s.", ref, step.Name, map[string]string{"approve": "approved", "reject": "rejected", "more_info": "needs more information"}[decision]))
}

// Acknowledge is the assignee picking up the card in their queue (spec §3.4).
func (s *Service) Acknowledge(ctx context.Context, actor rbac.Principal, ref string) (*models.JobCard, error) {
	jc, e := s.get(ctx, ref)
	if e != nil {
		return nil, e
	}
	if !actor.CanOn(rbac.ModRequests, rbac.ActionFulfil, handlingSide(jc)) {
		return nil, errf(403, "you don't handle requests for this department")
	}
	if jc.Status != models.StatusUnderReview && jc.Status != models.StatusForwarded {
		return nil, errf(409, "request cannot be acknowledged from %s", jc.Status)
	}
	jc.AssigneeID = actor.User.ID
	jc.Log(actor.User.ID, actor.User.PrimaryRole(), models.StatusAcknowledged, "Acknowledged by assignee")
	return s.persist(ctx, actor, jc, "jobcard.acknowledged",
		fmt.Sprintf("Your request %s was acknowledged.", ref))
}

// Start moves an acknowledged card into active work (spec §3.5).
func (s *Service) Start(ctx context.Context, actor rbac.Principal, ref string) (*models.JobCard, error) {
	jc, e := s.get(ctx, ref)
	if e != nil {
		return nil, e
	}
	if !actor.CanOn(rbac.ModRequests, rbac.ActionFulfil, handlingSide(jc)) {
		return nil, errf(403, "you don't handle requests for this department")
	}
	if jc.Status != models.StatusAcknowledged {
		return nil, errf(409, "request must be acknowledged before starting")
	}
	jc.Log(actor.User.ID, actor.User.PrimaryRole(), models.StatusInProgress, "Work started")
	return s.persist(ctx, actor, jc, "jobcard.in_progress",
		fmt.Sprintf("Your request %s is now in progress.", ref))
}

// Forward moves a card from the LGH IT review queue to ZTE (spec §3.3 second tier).
func (s *Service) Forward(ctx context.Context, actor rbac.Principal, ref, note string) (*models.JobCard, error) {
	jc, e := s.get(ctx, ref)
	if e != nil {
		return nil, e
	}
	if !actor.CanOn(rbac.ModRequests, rbac.ActionReview, handlingSide(jc)) {
		return nil, errf(403, "you need IT review permission to forward to ZTE")
	}
	if jc.Queue != models.QueueLGHIT {
		return nil, errf(409, "request is not in the LGH IT review queue")
	}
	jc.Queue = models.QueueZTE
	jc.AssigneeID = "" // ZTE re-acknowledges
	jc.Log(actor.User.ID, actor.User.PrimaryRole(), models.StatusForwarded, "Forwarded to ZTE: "+note)
	return s.persist(ctx, actor, jc, "jobcard.forwarded_zte",
		fmt.Sprintf("Your request %s was approved by LGH IT and forwarded to ZTE.", ref))
}

// RejectReview rejects a card during LGH IT review (spec §3.3).
func (s *Service) RejectReview(ctx context.Context, actor rbac.Principal, ref, note string) (*models.JobCard, error) {
	jc, e := s.get(ctx, ref)
	if e != nil {
		return nil, e
	}
	if !actor.CanOn(rbac.ModRequests, rbac.ActionReview, handlingSide(jc)) {
		return nil, errf(403, "you need IT review permission to reject here")
	}
	if jc.Queue != models.QueueLGHIT {
		return nil, errf(409, "request is not in the LGH IT review queue")
	}
	jc.Log(actor.User.ID, actor.User.PrimaryRole(), models.StatusRejected, "Rejected by LGH IT: "+note)
	return s.persist(ctx, actor, jc, "jobcard.rejected",
		fmt.Sprintf("Your request %s was rejected by LGH IT review.", ref))
}

// Complete marks the job done and prompts for CSAT (spec §3.7–3.8).
func (s *Service) Complete(ctx context.Context, actor rbac.Principal, ref, notes string) (*models.JobCard, error) {
	jc, e := s.get(ctx, ref)
	if e != nil {
		return nil, e
	}
	if !actor.CanOn(rbac.ModRequests, rbac.ActionFulfil, handlingSide(jc)) {
		return nil, errf(403, "you don't handle requests for this department")
	}
	if jc.Status != models.StatusInProgress && jc.Status != models.StatusAcknowledged {
		return nil, errf(409, "request cannot be completed from %s", jc.Status)
	}
	jc.Log(actor.User.ID, actor.User.PrimaryRole(), models.StatusCompleted, "Completed: "+notes)
	return s.persist(ctx, actor, jc, "jobcard.completed",
		fmt.Sprintf("Your request %s is complete. Please rate your experience.", ref))
}

// SubmitCSAT records the requester's satisfaction rating (spec §3.8).
func (s *Service) SubmitCSAT(ctx context.Context, actor rbac.Principal, ref string, rating int, comment string) (*models.JobCard, error) {
	jc, e := s.get(ctx, ref)
	if e != nil {
		return nil, e
	}
	if jc.RequesterID != actor.User.ID {
		return nil, errf(403, "only the requester may rate this request")
	}
	if jc.Status != models.StatusCompleted {
		return nil, errf(409, "CSAT is available only after completion")
	}
	if rating < 1 || rating > 5 {
		return nil, errf(400, "rating must be 1–5")
	}
	jc.CSAT = &models.CSAT{Rating: rating, Comment: pii.Mask(comment), At: time.Now().UTC()}
	jc.UpdatedAt = time.Now().UTC()
	if err := s.store.UpdateJobCard(ctx, jc); err != nil {
		return nil, errf(500, "could not save rating")
	}
	_ = audit.Record(ctx, s.store, actor.User, "jobcard.csat", "jobcard:"+ref, map[string]any{"rating": rating})
	return jc, nil
}

// --- helpers ---

func (s *Service) get(ctx context.Context, ref string) (*models.JobCard, *Error) {
	jc, err := s.store.GetJobCard(ctx, ref)
	if err != nil {
		return nil, errf(500, "job card lookup failed")
	}
	if jc == nil {
		return nil, errf(404, "no request with reference %s", ref)
	}
	return jc, nil
}

// persist saves the card, writes the audit line, and fans out the notification.
func (s *Service) persist(ctx context.Context, actor rbac.Principal, jc *models.JobCard, action, msg string) (*models.JobCard, error) {
	if err := s.store.UpdateJobCard(ctx, jc); err != nil {
		return nil, errf(500, "could not update request")
	}
	_ = audit.Record(ctx, s.store, actor.User, action, "jobcard:"+jc.Ref, map[string]any{"status": jc.Status})
	s.notifier.Notify(ctx, notify.Event{JobRef: jc.Ref, Kind: string(jc.Status), Recipient: jc.RequesterEmail, Message: msg, Category: jc.Category})
	return jc, nil
}

// requesterSide is a request seen from the requester's department (approval).
func requesterSide(jc *models.JobCard) rbac.Target {
	return rbac.Target{TenantID: jc.TenantID, Department: jc.RequesterDept}
}

// handlingSide is a request seen from the department that fulfils it.
func handlingSide(jc *models.JobCard) rbac.Target {
	return rbac.Target{TenantID: jc.TenantID, Department: jc.HandlingDept}
}

// CanWork reports whether the principal may perform a workflow step
// (review or fulfil) on a request.
func CanWork(p rbac.Principal, a rbac.Action, jc *models.JobCard) bool {
	return p.CanOn(rbac.ModRequests, a, handlingSide(jc))
}

// CanView reports whether the principal may see a request: their own, or one
// within their view scope from either the requesting or the handling side.
func CanView(p rbac.Principal, jc *models.JobCard) bool {
	t := requesterSide(jc)
	t.OwnerIDs = []string{jc.RequesterID, jc.AssigneeID}
	for _, a := range jc.Approvals {
		t.OwnerIDs = append(t.OwnerIDs, a.ByID) // people who decided a step
	}
	if p.CanOn(rbac.ModRequests, rbac.ActionView, t) {
		return true
	}
	if p.CanOn(rbac.ModRequests, rbac.ActionView, handlingSide(jc)) {
		return true
	}
	_, ok := CanApproveCurrent(p, jc)
	return ok
}
