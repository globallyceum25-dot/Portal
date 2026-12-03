# Access control (RBAC) and account approval

This is how the Lyceum Connect backend decides who may do what. The backend is
the single authority: people sign in with Supabase (or Microsoft Entra ID, or
the local dev login), but sign-in only proves *who* someone is. *What* they may
do comes from their account in the backend, checked on every request.

## Model

```
account ──< roles >── role ──< grants
                               grant = module + action + scope
```

- **Module**: a portal area — requests, tasks, meetings, announcements,
  knowledge, directory, reports, assistant, users, roles, companies, audit,
  integrations. `GET /api/admin/permissions` returns the full catalog.
- **Action**: `view`, `create`, `update`, `delete`, `approve`, `export`, plus the
  request workflow steps `review` (LGH IT review) and `fulfil` (acknowledge,
  start, complete). Each module lists the actions that apply to it.
- **Scope**: how much data the permission covers, narrowest to widest:
  - `own`: records the person created or is assigned;
  - `department`: their department within their company;
  - `company`: their company, plus reading group-wide items;
  - `group`: every company.

  A wider scope includes the narrower ones.
- **Role**: a named set of grants. Built-in roles cover the seven roles of the
  spec. Administrators edit them, except Group Super Admin, which is locked,
  and create their own roles. A role is either **group-wide**, assignable in
  every company and created by Super Admins only, or belongs to **one company**.
- An account can hold several roles. Its effective permission for an action is
  the widest scope any of its roles grants.

## Account lifecycle

```
sign-in ──► pending ──approve──► active ──suspend──► suspended ──reactivate──► active
               │
               └──reject──► rejected ──approve (reconsider)──► active
```

1. **First sign-in** creates a `pending` account with no roles and no access.
   Every API call except `/me`, `/me/access-request` and `/companies` returns
   `403 {"code":"account_pending"}`.
2. **Access request.** The person picks the company and department they belong
   to (`POST /api/me/access-request`). This puts them in that company's
   approval queue.
3. **Approval.** An administrator approves the account and assigns a company,
   a department and at least one role (`POST /api/admin/users/:id/approve`).
   Access starts on the person's next request; there is no need to sign in
   again.
4. **Changes** to an account's company, department or roles
   (`PUT /api/admin/users/:id/access`) and **suspension** take effect on the
   next request. Approved accounts are suspended rather than deleted, so their
   history stays linked. Only accounts that were never approved can be deleted.
5. **Invite.** An administrator can create an account ahead of time
   (`POST /api/admin/users`). It is active as soon as the person signs in with
   that email.

**First Super Admin.** Set `BOOTSTRAP_SUPER_ADMINS=email@…`. While no active
Group Super Admin exists, signing in with one of those emails creates (or
promotes) that account as Super Admin. After that the setting does nothing;
appoint further admins in the portal.

## Safeguards

| Rule | How it's enforced |
|---|---|
| Deny by default | A route needs a named permission (`middleware.Require`). Lists and records are then filtered by its scope. No grant means no access. |
| Decided on the server, fresh each request | The session token carries only the account ID. Status and permissions are loaded from the database on every request, so tokens can't carry stale or forged roles. |
| Approval before access | New accounts are `pending`. The dev login and identity-provider role claims grant nothing. |
| Identity binding | On first sign-in an account is linked to the provider's user ID (Supabase user ID, Entra object ID). A later sign-in with the same email but a different ID is refused and logged as `auth.identity_mismatch`, so registering someone's email with the identity provider can't take over their portal account. |
| Segregation of duties | Nobody approves, suspends or changes their own account. Nobody approves their own service request. |
| No privilege escalation | An admin can only assign roles, create or edit roles, and manage accounts whose permissions they hold themselves, at the same or a wider scope. |
| Company boundary | Company Admins approve, see and manage accounts and roles only in their own company. Group-wide roles and companies are Super Admin only. |
| Super Admin continuity | The last active Group Super Admin can't be suspended or demoted. The Super Admin role is locked and always holds the full catalog. |
| Audit | Registrations, sign-ins, approvals, rejections, suspensions, access changes, role edits and company creation are written to the audit log, with before and after values where something changed. Account events are filed under the account's company, so its admins see them. |
| Access review | `GET /api/admin/access-review` lists active and suspended accounts with their roles, flagging privileged access, no sign-in for 90 days, never signed in, and suspended. |
| Slack actions | A Slack button acts as the Slack user's own portal account, with that account's permissions, not as a shared bot identity. Inbound Slack calls are refused unless `SLACK_SIGNING_SECRET` is set (dev mode excepted). |

## Standards this follows

- **NIST RBAC (ANSI/INCITS 359-2012)**: core RBAC (users, roles, permissions,
  sessions) with role hierarchy expressed as scopes, plus static separation of
  duty (self-approval bans).
- **ISO/IEC 27001:2022 Annex A**:
  - 5.15 Access control (documented rules, least privilege);
  - 5.16 Identity management (one account per person, lifecycle states);
  - 5.18 Access rights (formal provisioning by approval, change, removal and
    review);
  - 8.2 Privileged access rights (locked Super Admin, escalation prevention,
    privileged accounts flagged in review);
  - 8.5 Secure authentication (delegated to Supabase or Entra; tokens
    verified against public keys);
  - 8.15 Logging (audit trail).
- **OWASP ASVS v4, V4 Access Control**: server-side enforcement, deny by
  default, least privilege, protection against insecure direct object
  references (records outside scope return 404), and administrative changes
  logged.

## Built-in roles (defaults; admins may change all but Super Admin)

| Role | Summary |
|---|---|
| Group Super Admin | Everything, every company. Locked. |
| Company Admin | Everything in their company (approve accounts, roles, reports, audit, content), plus the employee baseline. Cannot manage companies. |
| HOD / Manager | Employee baseline, plus view and approve their department's requests, view their department's tasks, and view company reports. |
| Department Staff | Employee baseline, plus view and fulfil their department's requests. |
| LGH IT Reviewer | Employee baseline, plus view, review and fulfil requests in every company (Group IT). |
| ZTE Technician | Employee baseline, plus view and fulfil requests in every company. |
| Employee | Raise and view their own requests. Own tasks and meetings. Read company announcements, knowledge and the service catalog. Group directory. Assistant. |

"Department" scope compares the account's department with the record's:
- for approvals, the requester's department;
- for review and fulfilment, the department that handles the service (for
  example `IT` or `Human Resources`).

Department names must match (case-insensitive), so use consistent names when
approving accounts.

## API

All paths are under `/api`. Admin routes need the permission shown; scope is
then applied.

```
POST /auth/supabase              {access_token} → session (Supabase sign-in)
POST /auth/dev-login             {email, name}  → session (DEV_AUTH only)
GET  /me                         account, status, roles, permissions map
GET  /requests?view=team         requests in the caller's view scope beyond their own
POST /me/access-request          {tenant_id, department, note}   (pending only)
GET  /companies                  company list for the access request form

GET    /admin/users?status=      users.view       accounts in scope
POST   /admin/users              users.create     invite {email, name, tenant_id, department, role_ids}
GET    /admin/users/:id          users.view
DELETE /admin/users/:id          users.delete     only never-approved accounts
POST   /admin/users/:id/approve  users.approve    {tenant_id, department, role_ids, note}
POST   /admin/users/:id/reject   users.approve    {reason}
POST   /admin/users/:id/suspend  users.update     {reason}
POST   /admin/users/:id/reactivate users.update
PUT    /admin/users/:id/access   users.update     {tenant_id, department, role_ids}
GET    /admin/access-review      users.view

GET    /admin/permissions        roles.view       module/action/scope catalog
GET    /admin/roles              roles.view       roles in scope, with holder counts
POST   /admin/roles              roles.create     {name, description, tenant_id, grants:[{module,action,scope}]}
GET    /admin/roles/:id          roles.view
PUT    /admin/roles/:id          roles.update     same body as create
DELETE /admin/roles/:id          roles.delete     only if nobody holds it

POST   /admin/companies          companies.create {id, name}
GET    /admin/audit              audit.view
```

A blocked request gets `403` with a `code`:
- `account_pending`, `account_suspended` or `account_rejected` when the account
  isn't active;
- `forbidden` when a permission is missing, with the missing `permission`
  named.

## Before enabling Supabase sign-in

The Portal's Supabase project currently auto-confirms new emails and allows
anonymous users. The backend already refuses anonymous sessions and binds
accounts to their Supabase user ID. Even so, an unverified email can still
claim an *invited* account that has never signed in. Turn **email
confirmation** on in Supabase (Authentication → Providers → Email → "Confirm
email") before setting `SUPABASE_URL` in production.

## Configuration

| Variable | Purpose |
|---|---|
| `DATABASE_URL`, `DB_SCHEMA` | Postgres connection, and the schema that holds the backend's tables (`lyceum_api` when sharing the Portal's Supabase database). |
| `SUPABASE_URL` | Turns on `/auth/supabase`. Tokens are verified against `<url>/auth/v1/.well-known/jwks.json`; no secret is needed. |
| `BOOTSTRAP_SUPER_ADMINS` | Comma-separated emails for the first Super Admin. |
| `DEV_AUTH` | Turns on the dev login and relaxed localhost CORS. Default `false`. |
| `JWT_SECRET` | Session signing key. The server refuses to start with the placeholder value when `DEV_AUTH=false`. |

Schema: `db/migrations/0006_rbac.sql`; apply every migration with `make migrate`. Existing accounts are kept, but are set
back to `pending` with their previous role on record, for an admin to confirm.

## Frontend

- **Sign-in (`login.html`):**
  - After a Supabase sign-in, the page exchanges the token at `/auth/supabase`.
  - "Local development sign-in" appears only when the backend reports
    `dev_auth`.
  - People are sent on according to their account status.
- **Waiting page (`access.html`):**
  - Pending accounts choose a company and department and add a note. The page
    checks every 20 seconds and moves on once they're approved.
  - Suspended and rejected accounts see the reason.
- **Every page (`js/api.js`):**
  - Loads `/me` once and sends inactive accounts to `access.html`.
  - Exposes `window.LCAccess` and `LC.can('module.action', minScope)`.
  - Hides elements marked `data-requires="module.action"` unless the account
    holds that permission, including elements other scripts add later.
  - Hides sidebar and in-page links to pages the account can't use, and shows
    a "no access" panel if such a page is opened directly.
  - Adds an "Access Control" link for administrators.
- **Controls on each page:** controls are shown only to people holding the
  permission, at any scope. The backend still checks the scope against each
  record.

  | Control | Permission |
  |---|---|
  | Raise a request | `requests.create` |
  | Approve or reject | `requests.approve` |
  | Forward to ZTE | `requests.review` |
  | Acknowledge, start, complete | `requests.fulfil` |
  | Add, edit or complete a task; send reminders | `tasks.create` / `tasks.update` |
  | Delete a task | `tasks.delete` |
  | Record or save a meeting | `meetings.create` |
  | Convert action items to tasks | `tasks.create` |
  | Publish a meeting or document to the Knowledge Center | `knowledge.create` |
  | Publish an announcement (department, company or group, by scope) | `announcements.create` |
  | Add or import employees | `directory.create` |
  | Edit an employee | `directory.update` |
  | Export or print reports | `reports.export` |

  Staff queues load from `requests.review` and `requests.fulfil`. Managers
  see their scope's requests through `GET /api/requests?view=team`.
- **Access Control (`access-admin.html`, `js/access-admin.js`):**
  - Approvals queue.
  - Accounts: change access, suspend and reactivate, add a person.
  - Roles: a role editor with a module × action grid and a scope for each
    cell; options above your own access are disabled.
  - Access review and audit log.
  - Companies, including a one-click import of the group's companies from the
    company hierarchy.

## Not done yet

- **Departments:** department lists per company. Today a department is free
  text, matched case-insensitively.
- **Queue assignment:** assignment groups per queue. Today the ZTE Technician
  role can fulfil any request in its scope, not just the ZTE queue.
- **Approval notifications:** emailing admins when a request for access
  arrives, and emailing the person when they're approved.
- **Two-person approval:** for granting Super Admin, if wanted.
