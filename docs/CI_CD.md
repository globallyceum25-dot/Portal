# CI/CD

```
pull request ──► CI (GitHub Actions) ──► "CI passed" required ──► merge to main
                                                                     │
                     ┌───────────────────────────────────────────────┼──────────────────────────┐
                     ▼                                               ▼                          ▼
     Cloudflare Workers Builds                        Release: migrations                Release: smoke test
     builds dist/ and deploys                         (only if migrations changed;       waits for Cloudflare's
     portal.lgh.lk                                     waits for your approval)           deploy, checks the live site
```

## CI: every pull request and every push to main

[`.github/workflows/ci.yml`](../.github/workflows/ci.yml)

| Job | What it checks |
|---|---|
| Backend (Go) | `gofmt`, `go vet`, all tests with the race detector (in-memory store), `govulncheck` for known vulnerabilities |
| Backend on Postgres + migrations | Applies every backend migration to a fresh Postgres **twice** (second run must apply nothing), then runs the tests against Postgres |
| Live portal SQL | Applies `supabase/migrations` to a fresh Postgres with a stand-in for Supabase's `auth` schema, twice, then checks behaviour (reference numbers issued by the database, can't be changed, counters private) |
| Site | Every script parses; every local script, stylesheet, image and link a page references exists; `npm run build`; the build contains only the site (no `backend/`, `supabase/`, docs…); Cloudflare deploy dry run |
| Backend container image | `docker build`, then the container starts and answers `/api/healthz` |
| End-to-end (browser) | Playwright + Chromium against the real site and backend (in memory): sign-in redirect, admin sidebar, catalog, a request gets an `IT-YYYY-NNNNNN` reference and shows in My Requests, admin pages, Document Tools merge, no script errors on the main pages |
| Secret scan | gitleaks over the whole git history ([`.gitleaks.toml`](../.gitleaks.toml) allows only the Supabase publishable key and example settings files) |
| **CI passed** | Green only when all of the above succeeded: the one required check on `main` |

Run the same locally:

```bash
cd backend && gofmt -l . && go vet ./... && go test ./...
node scripts/ci/check-site.js && npm run build && node scripts/ci/check-site.js --dist
npm run test:e2e          # uses ports 8185/8190, in-memory backend; never touches Supabase
```

## CD: after a merge to main

**Site (and later the backend container):** Cloudflare Workers Builds, connected to
this repository, runs `npm run build` and `npx wrangler deploy` (config:
[`wrangler.jsonc`](../wrangler.jsonc)). Branch builds run `wrangler versions upload`
and don't change production.

**[`.github/workflows/release.yml`](../.github/workflows/release.yml):**

1. **Database migrations**, only when the merge changed `backend/db/migrations/`
   or `supabase/migrations/`. The job waits on the protected **production**
   environment until an approver clicks *Review deployments → Approve*, then:
   - `go run ./cmd/migrate` for the backend schema `lyceum_api`;
   - [`scripts/ci/apply-supabase-migrations.sh`](../scripts/ci/apply-supabase-migrations.sh)
     for the live portal's `public` tables. It applies only files missing from
     Supabase's own history table (`supabase_migrations.schema_migrations`), each
     in one transaction with its history row.

   Run it by hand from **Actions → Release → Run workflow** with *migrate* ticked.
2. **Production smoke test:** waits for Cloudflare's build of the same commit,
   checks `portal.lgh.lk` serves this release's `sw.js`, and checks
   `/api/healthz` (healthy, password-less sign-in off). Until the backend is
   deployed there it only warns.

**Rule for migrations:** Cloudflare can put the new site live before the
migration is approved, so a migration must work with both the old and the new
code. Add columns and tables first, and remove old ones in a later release.

## One-time setup

| What | Where |
|---|---|
| Branch protection on `main`: pull request required, **CI passed** required, applies to admins | Settings → Branches (set up from this repo's PR) |
| `production` environment, approval by the repo owner, `main` only | Settings → Environments |
| `DATABASE_URL` secret in `production`: Supabase → Portal → Connect → **Session pooler** URI with the database password (`…@aws-1-ap-northeast-2.pooler.supabase.com:5432/postgres?sslmode=require`) | `gh secret set DATABASE_URL --env production` (prompts for the value) |

**Dependabot** ([`.github/dependabot.yml`](../.github/dependabot.yml)) opens
weekly pull requests for Go modules, npm packages, the backend Docker base
image and the GitHub Actions used here; each runs the full CI.
