# Service catalog and request forms

The service catalog lists everything staff can request. For each service it
records the request form, who may request it, who approves it, who fulfils it
and how fast. Catalog managers maintain it in the portal: there is no form
code to change.

## Standards this follows

| Standard | What it asks for | How the portal does it |
|---|---|---|
| **ITIL 4: Service Catalogue Management** | One authoritative list of the services available to users, with their details and service levels | `services` table and catalog page. Each service has a category, summary, keywords, fulfilling department, response and resolution targets, and status. |
| **ITIL 4: Service Request Management** | Standard, predefined request models: pre-approved where possible, an approval workflow where needed, defined fulfilment | Each service is a request model: its own form, an optional approval chain (most standard requests have none), routing and a service level. |
| **ISO/IEC 20000-1:2018 §8.2.4** (service catalogue) | The catalogue is documented, maintained, and changes to it are controlled | Draft → published → retired lifecycle. Published forms are immutable and versioned. Every change is in the audit log. |
| **ISO/IEC 20000-1:2018 §8.6.2** (service requests) | Requests are recorded, classified, approved where required, fulfilled and closed | The job card records the exact form version answered, the answers, the approval decisions and the timeline. |
| **ISO/IEC 27001:2022** A.5.12 (classification), A.5.33 (records), A.8.15 (logging) | Classify personal data, protect records, log access | Fields can be marked PII: masked in summaries, logs and the assistant. Files are private and only served after a permission check. Catalog changes are audited. |
| **OWASP ASVS v4** V5 (validation), V12 (files) | Validate input on the server; restrict file types, sizes and storage; don't serve files from a public location | Answers are validated on the server against the published form. Uploads are checked by extension *and* content, size-limited, stored privately, and served with `nosniff` and as downloads. |
| **WCAG 2.2 AA** | Accessible forms | Every field has a label, help text and an error message tied to it, and the form works by keyboard. |
| **ISO 8601 / ISO 4217** | Unambiguous dates and currency | Dates are `YYYY-MM-DD`; money fields carry a currency code (default `LKR`). |

## Model

```
Category ─< Service ─< ServiceForm (versions)      JobCard
                │  └─ ApprovalStep[] (chain)        ├─ form_version, answers[] (labels snapshot)
                └─ Audience (departments / roles)   ├─ approvals[] (per-step decision)
                                                    └─ attachments[] → Upload → file bytes
```

### Services

- **Ownership.** Group-wide services (`tenant_id = lgh`) appear in every
  company, and only group-scope catalog managers can edit them. Each company
  can add its own services, and can hide group services that don't apply to
  it (`hidden_for`).
- **Status:**
  - `draft`: not visible to requesters;
  - `published`: available;
  - `retired`: no new requests, but history is kept.

  Only drafts that were never published can be deleted.
- **Kind.** `request` (the default) takes a form. `link` points to another page,
  such as a policy in the Knowledge Center.
- **Audience.** An optional list of departments and/or roles. When empty,
  everyone can request it.
- **Fulfilment and service levels.**
  - `department` fulfils it.
  - `response_hours` and `sla_hours` are the targets for first response and
    resolution.
  - `lgh_it_review_required` sends it through LGH IT review to ZTE.

### Reference numbers

Every request and ticket gets a reference number when it's submitted:
**category code – year – number**, for example `HR-2026-000045`.

| Part | Rule |
|---|---|
| Category code | Set per category in **Categories** (2–5 letters, unique). Defaults: `HR`, `IT`, `FM` (facilities), `ADM` (administration), `KC` (knowledge), `COM` (communications). Services in a category without a code get `REQ`. |
| Year | The calendar year in `REF_TIMEZONE` (default `Asia/Colombo`), so numbering restarts at local midnight on 1 January. |
| Number | Counts from `000001` per code and year. Six digits, growing past `999999` rather than wrapping. |

- **Issued by the server, never the browser.** One database row per code and
  year (`ref_counters`) is incremented atomically, so two people submitting at
  the same moment can't get the same number, and there are no gaps from
  failed submissions in normal use.
- **Never reused or changed.** A number that already exists (for example from
  an import) is skipped. Changing a category's code only affects new requests;
  old references keep working.
- **Easy to quote.** Lookups ignore letter case, so `hr-2026-000045` finds
  `HR-2026-000045`.
- This follows ISO/IEC 20000-1 §8.6.2 and ITIL 4 incident and request
  records: each record has a unique identifier for its whole life.

The live portal's own request table (`public.requests`, used when the backend
isn't running) issues numbers the same way, in the database
(`supabase/migrations/0006_request_reference_numbers.sql`): IT → `IT`, HR →
`HR`, FM → `FM`, Admin → `ADM`, anything else → `REQ`.

### Visibility (show or hide)

Visibility controls what requesters can see. It's separate from the
lifecycle: a hidden service stays published, and showing it again needs no
republishing. Use it for seasonal services, ones that are paused, or ones
that don't apply to a company.

| Switch | Who | Effect |
|---|---|---|
| **Category: for everyone** | Group scope for group-wide categories; company scope for a company's own | The category and **every service in it** leave the catalog. They can't be opened, uploaded to or requested, even through a direct link. |
| **Category: in my company** | Company admins, on group-wide categories | The same, only in their company. |
| **Service: for everyone** | Whoever may edit the service | That one service leaves the catalog. |
| **Service: in my company** | Company admins, on group-wide services | The same, only in their company. |

- **Settings are independent.** Showing a category again restores each
  service's own setting; a service hidden on its own stays hidden.
- **Admins still see everything.** The admin page lists hidden items with
  chips ("Hidden", "Hidden in your company", "Hidden by its category"), a
  Visibility filter and a Hidden count.
- **No effect on existing requests.** Requests already made aren't touched.
- **Audited.** Every change is in the audit log as `catalog.category_hidden`,
  `catalog.category_shown`, `catalog.service_hidden` or
  `catalog.service_shown`, with the scope and the number of services
  affected.

### Forms

- **Field types:** short and long text, number, amount (with a currency),
  email, phone, date, date and time, time, date range, dropdown, single
  choice, multi-select, checklist, yes/no tick box, file upload, section
  heading and information text.
- **Rules per field:**
  - required;
  - minimum and maximum (for dates, counted in days from today);
  - length limits;
  - a pattern with a hint, e.g. NIC format;
  - options;
  - accepted file types, size limit and file count;
  - **show-if** conditions, e.g. show "Medical certificate" when leave type =
    medical;
  - **PII** flag;
  - half or full width.
- **Versions.** Editing saves a **draft version**, and **publishing** makes it
  live. Requests keep the version they were made with, including the labels,
  so changing a form never rewrites history.
- **Server-side validation.** Hidden fields are ignored, unknown keys are
  dropped, and every error is returned per field.

### Approval chains

Each service can define up to 5 steps, run in order. A step can have a
condition on the answers, e.g. "Finance approval only when the estimated cost
is more than 150,000 LKR". Approvers:

| Approver | Who can decide |
|---|---|
| `line_manager` | Someone holding `requests.approve` over the requester's department (e.g. their HOD). |
| `role` | Someone holding that role in the request's company. |
| `user` | The named person (by email). |

Rules:
- Nobody approves their own request.
- A Group Super Admin can decide any step as an escalation; this is recorded
  "as administrator".
- Rejecting, or asking for more information, needs a comment.
- After the last approval, the request goes to its fulfilling queue.

People see the requests waiting for them at `GET /api/approvals`.

### Attachments

1. The browser uploads each file first (`POST /api/uploads`). The backend
   checks:
   - the file is for a file question on that service's published form;
   - its size;
   - its extension;
   - that its bytes match the extension (executables are always refused);
   - a SHA-256 checksum, which is recorded.
2. Submitting the request attaches the upload IDs. Each upload belongs to its
   uploader and can be used once.
3. Files are only downloaded through `GET /api/requests/:ref/files/:id`, after
   a permission check, with `nosniff` and a sandboxing CSP.
4. Storage:
   - with `SUPABASE_SERVICE_ROLE_KEY` set, files go to a **private** Supabase
     Storage bucket (`ATTACHMENTS_BUCKET`, default `lyceum-request-files`);
   - otherwise they go to the backend database (`attachment_blobs`).

## Permissions

| Permission | Allows |
|---|---|
| `service_catalog.view` | Browse the catalog (everyone), and see services in the admin screen. |
| `service_catalog.create` / `update` / `delete` | Manage services, forms and categories, within scope: company scope for company services and hiding; group scope for group-wide ones. |
| `requests.create` | Submit requests and upload files. |

## API (all under `/api`)

```
GET  /catalog                              categories + services this person can request (and link entries)
GET  /catalog/services/:id                 one service, its published form and approval step names
GET  /catalog/field-types                  builder vocabulary: field types, operators, allowed file types
POST /uploads                              multipart: service_id, field, file  →  {id, name, size, content_type}
POST /requests                             {service_id, priority, answers:{key: value}}  →  job card | 400 {error, fields:[{field, message}]}
GET  /requests/:ref                        job card + can_approve
GET  /requests/:ref/files/:id              download an attachment (?inline=1 for images/PDF)
POST /requests/:ref/approve                {decision: approve|reject|more_info, comment}
GET  /approvals                            requests waiting for my decision

GET    /admin/catalog/services             all services in scope (any status) + categories
POST   /admin/catalog/services             create (draft)
GET    /admin/catalog/services/:id         service + draft/published form + version list + editable
PUT    /admin/catalog/services/:id         update definition (routing, SLA, audience, approvals …)
DELETE /admin/catalog/services/:id         delete a never-published draft
PUT    /admin/catalog/services/:id/form    save draft form {fields:[…]}
DELETE /admin/catalog/services/:id/form    discard the draft
GET    /admin/catalog/services/:id/versions/:n   one form version
POST   /admin/catalog/services/:id/publish publish the draft form (and the service)
POST   /admin/catalog/services/:id/retire | /restore
POST   /admin/catalog/services/:id/visibility     {hidden, scope: everyone|company}
POST   /admin/catalog/categories/:id/visibility   {hidden, scope: everyone|company}  (hides every service in it)
POST   /admin/catalog/services/:id/hide | /show   group service, for my company (older shortcut)
POST   /admin/catalog/categories           create · PUT /:id update · DELETE /:id (when empty)
                                           body includes ref_prefix (reference code, e.g. "HR")
```

### Answer values

| Field type | Value sent |
|---|---|
| text, email, phone, select, radio, time | string |
| date | `"YYYY-MM-DD"` |
| datetime | `"YYYY-MM-DDTHH:MM"` |
| number, currency | number |
| checkbox | boolean |
| multiselect, checkboxes | array of option values |
| date_range | `{"from": "YYYY-MM-DD", "to": "YYYY-MM-DD"}` (the server adds `days`) |
| file | array of upload IDs |

## Default content

On first start the backend loads a default catalog: the 6 categories and every
service from the original catalog page, each with its own form and a realistic
approval chain (`internal/catalog/defaults.go`). It never overwrites a service
an administrator has edited.
