package models

import "time"

// Queue is a work queue a Job Card can sit in. The two-tier IT flow (spec §3.3)
// is expressed as movement between QueueLGHIT and QueueZTE.
type Queue string

const (
	QueueLGHIT      Queue = "lgh_it_review" // LGH Group IT review queue (first tier)
	QueueZTE        Queue = "zte"           // ZTE execution queue (second tier)
	QueueDepartment Queue = "department"    // direct company/department queue
)

// JobStatus is the lifecycle state of a Job Card (spec §3.1–3.7).
type JobStatus string

const (
	StatusSubmitted       JobStatus = "submitted"        // just created
	StatusPendingApproval JobStatus = "pending_approval" // held at an HOD approval gate
	StatusUnderReview     JobStatus = "under_review"     // in the LGH IT review queue
	StatusForwarded       JobStatus = "forwarded"        // forwarded LGH IT → ZTE
	StatusAcknowledged    JobStatus = "acknowledged"     // assignee acknowledged
	StatusInProgress      JobStatus = "in_progress"
	StatusCompleted       JobStatus = "completed"
	StatusRejected        JobStatus = "rejected"
)

// StatusEvent is one immutable entry in a Job Card's timeline. Together they are
// the per-card audit trail surfaced in request-tracking (spec §3.9).
type StatusEvent struct {
	At        time.Time `json:"at"`
	ActorID   string    `json:"actor_id"`
	ActorRole Role      `json:"actor_role"`
	Status    JobStatus `json:"status"`
	Note      string    `json:"note,omitempty"`
}

// Approval summarises the approval outcome (spec §3.6). With an approval
// chain, Approvals holds each step; this keeps the overall result.
type Approval struct {
	Required bool      `json:"required"`
	Decision string    `json:"decision,omitempty"` // approve | reject | more_info
	ByID     string    `json:"by_id,omitempty"`
	At       time.Time `json:"at,omitempty"`
	Comment  string    `json:"comment,omitempty"`
}

// CSAT is the post-completion satisfaction response (spec §3.8).
type CSAT struct {
	Rating  int       `json:"rating"` // 1..5
	Comment string    `json:"comment,omitempty"`
	At      time.Time `json:"at"`
}

// JobCard is the structured ticket auto-created on submission (spec §3.2). It is
// the aggregate root of the lifecycle: timeline, approval, and CSAT hang off it.
type JobCard struct {
	Ref            string            `json:"ref"` // e.g. HR-2026-000045 (category code, year, number)
	TenantID       string            `json:"tenant_id"`
	ServiceID      string            `json:"service_id"`
	ServiceName    string            `json:"service_name"`
	Category       string            `json:"category"`
	RequesterID    string            `json:"requester_id"`
	RequesterName  string            `json:"requester_name"`
	RequesterEmail string            `json:"requester_email"`
	RequesterDept  string            `json:"requester_department,omitempty"` // department-scoped approval
	HandlingDept   string            `json:"handling_department,omitempty"`  // department that fulfils it (from the service)
	Priority       string            `json:"priority"`
	Fields         map[string]string `json:"fields"` // form answers as text, PII-masked (legacy + search)
	// FormVersion and Answers snapshot the exact form the request was made
	// with (labels included), so later form changes never alter old requests.
	FormVersion int           `json:"form_version,omitempty"`
	Answers     []Answer      `json:"answers,omitempty"`
	Attachments []Attachment  `json:"attachments,omitempty"`
	Approvals   []ApprovalRun `json:"approvals,omitempty"` // the service's approval chain for this request
	ApprovalAt  int           `json:"approval_step"`       // index of the step awaiting a decision
	Status      JobStatus     `json:"status"`
	Queue       Queue         `json:"queue"`
	AssigneeID  string        `json:"assignee_id,omitempty"`
	RoutePath   []Queue       `json:"route_path"` // planned journey, e.g. [lgh_it_review, zte]
	SLADeadline time.Time     `json:"sla_deadline"`
	Approval    Approval      `json:"approval"`
	Timeline    []StatusEvent `json:"timeline"`
	CSAT        *CSAT         `json:"csat,omitempty"`
	CreatedAt   time.Time     `json:"created_at"`
	UpdatedAt   time.Time     `json:"updated_at"`
}

// Log appends a status event to the card's timeline.
func (j *JobCard) Log(actorID string, role Role, status JobStatus, note string) {
	j.Status = status
	j.UpdatedAt = time.Now().UTC()
	j.Timeline = append(j.Timeline, StatusEvent{
		At: j.UpdatedAt, ActorID: actorID, ActorRole: role, Status: status, Note: note,
	})
}

// Answer is one submitted form value with the field's label and type as they
// were at submission time.
type Answer struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Type    string `json:"type"`
	Value   any    `json:"value"`
	Display string `json:"display"` // human-readable value (PII-masked where the field is marked PII)
}

// Attachment is a file uploaded with a request. The bytes live in the
// attachment store; this is the reference.
type Attachment struct {
	ID          string    `json:"id"`
	FieldKey    string    `json:"field"`
	Name        string    `json:"name"`
	ContentType string    `json:"content_type"`
	Size        int64     `json:"size"`
	UploadedAt  time.Time `json:"uploaded_at"`
}

// ApprovalRun is one step of a request's approval chain and its decision.
type ApprovalRun struct {
	Name      string     `json:"name"`
	Approver  string     `json:"approver"`             // line_manager | role | user
	RoleID    string     `json:"role_id,omitempty"`    // for approver=role
	UserEmail string     `json:"user_email,omitempty"` // for approver=user
	Status    string     `json:"status"`               // waiting | pending | approved | rejected
	ByID      string     `json:"by_id,omitempty"`
	ByName    string     `json:"by_name,omitempty"`
	At        *time.Time `json:"at,omitempty"`
	Comment   string     `json:"comment,omitempty"`
}
