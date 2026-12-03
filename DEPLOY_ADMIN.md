# Deploying Lyceum Connect to portal.lgh.lk  —  for the server admin

The portal front-end is updated. Please pull the latest code and redeploy.
Everything is on the **`main`** branch of `git@github.com:globallyceum25-dot/Portal.git`.

The site is served by the Docker service **`lyceum-portal-production`** (port 3001),
fronted by a Cloudflare Tunnel — as set up in [`CLOUDFLARE.md`](CLOUDFLARE.md).

## One-time / each-release deploy

SSH into the server, then from the directory that holds `docker-compose.yml` +
the git checkout:

```bash
cd /path/to/lyceum-portal            # the repo checkout the container serves
git fetch --all --prune
git reset --hard origin/main         # take the latest pushed code exactly
docker compose up -d --build lyceum-portal-production
docker image prune -f
git rev-parse --short HEAD           # note the deployed commit
```

> If the container **volume-mounts** the static files (rather than baking them into
> the image), you don't need `--build` — a `git pull` + `docker compose restart
> lyceum-portal-production` is enough.

## Backend API at portal.lgh.lk/api (one-time setup)

Access Control, the Service Catalog admin, per-service request forms,
approvals and reference numbers all run on the Go backend in `backend/`. The
site calls it at **`https://portal.lgh.lk/api/…`** (same address as the site),
so it must run on this server next to `lyceum-portal-production`. Until it
does, those features stay hidden in the portal.

The backend's database is already set up: it uses the Portal Supabase project,
schema `lyceum_api` (migrations applied).

**1. Settings file.** Copy [`backend/.env.production.example`](backend/.env.production.example)
to `.env.api` next to `docker-compose.yml` and fill in:

| Setting | Value |
|---|---|
| `DATABASE_URL` | Supabase → Portal project → **Connect → Session pooler** URI (IPv4, port 5432), with the database password |
| `JWT_SECRET` | output of `openssl rand -hex 32` (generate once, keep it) |
| `BOOTSTRAP_SUPER_ADMINS` | the first Group Super Admin's email (only used while none exists) |
| `SUPABASE_SERVICE_ROLE_KEY` | optional: stores attachments in private Supabase Storage instead of the database |

Keep `DEV_AUTH=false`. `chmod 600 .env.api`; never commit it.

**2. Compose service.** Add to `docker-compose.yml` (paths relative to the
compose file; adjust `./lyceum-portal` to where the checkout is):

```yaml
  lyceum-api:
    build: ./lyceum-portal/backend
    env_file: .env.api
    restart: unless-stopped
    ports:
      - "127.0.0.1:8091:8090"     # only reachable from this server / the tunnel
```

Then:

```bash
docker compose build lyceum-api
docker compose run --rm --no-deps --entrypoint /app/migrate lyceum-api   # "nothing to apply" is fine
docker compose up -d lyceum-api
curl -s http://127.0.0.1:8091/api/healthz    # {"status":"ok","store":"postgres","store_healthy":true,...}
```

**3. Tunnel route.** Send `portal.lgh.lk/api/*` to the API; everything else
still goes to the site. The `/api` rule must come **before** the site rule.

- *Tunnel managed in the Cloudflare dashboard:* Zero Trust → Networks →
  Tunnels → this tunnel → **Public hostnames → Add**: subdomain `portal`,
  domain `lgh.lk`, path `^/api/`, service `HTTP` → `localhost:8091` (or
  `lyceum-api:8090` if `cloudflared` runs in the same compose project). Move
  it above the existing `portal.lgh.lk` entry.
- *Tunnel managed by a `config.yml`:*

  ```yaml
  ingress:
    - hostname: portal.lgh.lk
      path: ^/api/
      service: http://localhost:8091
    - hostname: portal.lgh.lk
      service: http://localhost:3001      # the existing site rule
    - service: http_status:404
  ```

  then `sudo systemctl restart cloudflared`.

Check from anywhere: `curl -s https://portal.lgh.lk/api/healthz` should return
the JSON above. Then purge the Cloudflare cache (below) and sign in: the
**Access Control** and **Service Catalog** admin links appear in the sidebar
for administrators.

**Each release** — the self-hosted workflow (below) rebuilds `lyceum-api`,
applies new migrations and restarts it automatically once the service exists.
By hand:

```bash
docker compose build lyceum-api
docker compose run --rm --no-deps --entrypoint /app/migrate lyceum-api
docker compose up -d lyceum-api
```

## Purge the Cloudflare cache (required)

Cloudflare caches the HTML/JS, so visitors keep seeing the old build until you purge:

- **Dashboard:** Cloudflare → `lgh.lk` → **Caching → Configuration → Purge Everything**, or
- **API:**
  ```bash
  curl -X POST "https://api.cloudflare.com/client/v4/zones/<ZONE_ID>/purge_cache" \
    -H "Authorization: Bearer <API_TOKEN>" \
    -H "Content-Type: application/json" \
    --data '{"purge_everything":true}'
  ```

## Optional — make future pushes deploy automatically

Because the server is behind the Cloudflare Tunnel (no inbound SSH), the cleanest
way to automate is a **self-hosted GitHub Actions runner installed on this server**
(it connects *outbound* to GitHub, so the tunnel isn't a problem). The workflow is
already committed — [`.github/workflows/deploy-selfhosted.yml`](.github/workflows/deploy-selfhosted.yml) —
and stays dormant until you enable it.

**1. Install the runner on the server** (follow the exact download + token steps from
GitHub → repo → **Settings → Actions → Runners → New self-hosted runner**, then):

```bash
./config.sh --url https://github.com/globallyceum25-dot/Portal --token <RUNNER_TOKEN> --labels lyceum-prod
sudo ./svc.sh install && sudo ./svc.sh start
```

The runner's OS user must be able to run `git` and `docker compose` (add it to the
`docker` group). It does **not** deploy its own checkout — it `cd`s into `DEPLOY_PATH`
(below) and pulls there.

**2. Enable + configure the workflow** in GitHub → **Settings → Secrets and variables → Actions**:

| Type | Name | Value |
|---|---|---|
| Variable | `SELFHOSTED_DEPLOY` | `true` (flips the workflow on) |
| Variable | `DEPLOY_PATH` | absolute path on the server with `docker-compose.yml` + the checkout |
| Variable | `DOCKER_SERVICE` | optional; defaults to `lyceum-portal-production` |
| Secret | `CLOUDFLARE_ZONE_ID` | optional — enables automatic cache purge |
| Secret | `CLOUDFLARE_API_TOKEN` | optional — token with **Zone → Cache Purge** |

That's it — every push to `main` (and the **Actions → Run workflow** button) then runs
`git reset --hard origin/main` + `docker compose up -d --build` + Cloudflare purge on the
server. If the Cloudflare secrets are omitted, deploys still run; just purge the cache manually.
