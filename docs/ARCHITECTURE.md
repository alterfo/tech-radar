# Architecture

Tech Radar compares a set of repositories against an open-source baseline of the same field.
One Go binary, no database, no runtime dependencies. Everything fits in 1 vCPU, 1 GB RAM,
10 GB disk.

## Constraint box

| Resource | Limit | Consequence |
|---|---|---|
| CPU | 1 core | scans run in 3–8 goroutines, never more |
| RAM | 1024 MB | one repository in memory at a time, results streamed to cache files |
| Disk | 10 GB | JSON files on disk, no PostgreSQL, no Redis |
| Runtime | none installed | stdlib only, `//go:embed` for templates and static assets |
| Network | GitHub REST | 5000 requests per hour per token, 60 without one |

The box decides the shape: a single static binary, a directory of JSON cache files, and a
baseline file rebuilt offline.

## Units

| Path | Role |
|---|---|
| `main.go` | flags, baseline dump, org listing, `-serve` entry |
| `scan.go` | repository scan, manifest specs, cache read/write, import attachment |
| `imports.go` | file tree, source sampling, import extraction per language |
| `metrics.go` | technology catalog, penetration and growth computation |
| `sphere.go` | sphere baseline, verdict rows, join of "mine" and "theirs" |
| `server.go` | HTTP API, scan queue, quota accounting, monitor |
| `monitor.go` | health, Prometheus metrics, GitHub quota state |
| `suggest.go` | autocomplete for repositories and organisations |
| `features.go` | snapshot diffs, watch alerts, PR webhook, exports, badge, sphere pages |
| `feedback.go` | localized feedback page, validation, private message store and optional mail |
| `tech_page.go` | server-rendered technology page, series chart, per-repo evidence |
| `method.go` | the shared calculation rules shown in the overview and sphere pages |
| `locale.go` | locale middleware, message catalog, dates, canonical and hreflang helpers |
| `render.go` | `html/template` renderer for the overview and its localized dictionary |
| `web/app.html` | the whole UI: form, table, radar chart, slots |
| `web/i18n/messages.json` | interface messages, two values per key: Russian and Estonian |
| `web/fonts/` | Onest and IBM Plex Mono files, served from the binary |
| `repos.json` | ten collections, 294 unique repositories |
| `baseline.json` | per-sphere metrics, generated offline, shipped read-only |
| `baselines/` | dated snapshots of the baseline, the source of the changes tab |
| `state/` | service state: watched targets and feedback messages, mode 600 |

`web/app.html` is embedded, so a template edit needs `go build` before it ships.

## Data model

```go
sample  {Date, Eco, Deps, Imps, Name}          // one manifest reading at one date
repoResult {Repo, Collection, Samples, Pkgs}   // all readings for one repository
metric  {ID, Label, Category, Slot, SlotLabel, Eco, Start, End, Growth,
         Repos, Denom, ImpStart, ImpEnd, ImpGrowth, ImpRepos, ImpDenom,
         Series, Evidence, EvidenceTotal}
verdictRow {… metric fields …, Mine, Verdict}
sphere  {Generated, From, To, Ecos, Repos, Metrics[sphere][]metric}
```

Two curves per technology: `Start/End` from manifests, `ImpStart/ImpEnd` from imports.
The manifest curve trails, the import curve leads. A row is `risk` when the manifest falls,
`gap` when the sphere grows and the user has nothing, `keep`, `hold`, `local` otherwise.

`Series` has seven points from `spread(From, To, 7)`: `seriesPoint{Date, Manifest, Code}`.
`Code` is a pointer and is absent where no source sample exists, so an empty point is never
reported as zero. `Evidence` is the first twelve repositories with the technology in the
manifest or in code, `repoEvidence{Repo, Manifest, Code, Files}`, sorted code-first;
`EvidenceTotal` is the full count. The scan result carries `From` and `To`, so the client can
label the slice. `scanResult.Collection` distinguishes a ready set from own repositories without
parsing the localized `Target`; `watchEntry.Lang` keeps the alert recipient's locale.

## Scan pipeline

1. Root listing (`contents/`) decides which manifests exist.
2. Seven dates spread across the window.
3. Per date per manifest: last commit touching the path, then the file at that commit from
   `raw.githubusercontent.com` (no API quota).
4. Monorepos: workspace markers, up to six package manifests from the tree, same seven dates.
5. Imports: the tree and up to 24 source files at the first and the last date only.
6. Results merge into `repoResult.Samples`, keyed by commit date.

Cache file per repository: `.cache/<owner>__<repo>_v5_<from>_<to>.json`. Import samples live
separately in `.cache/imps/`, so they can be recomputed without refetching manifests
(`-imports-refresh`). Bump the `_vN_` marker whenever `sample` changes shape.

## Verdict model

`classify(metric, replacement)` lives in `metrics.go` and runs once per sphere in `compute()`, so
`baseline.json` carries `state`, `action` and `replacement` for every technology. Rules apply in
order: `fading` (code share −5 pp or worse, end code denominator ≥ 3, manifest growth > −5),
`removed` (manifest growth ≤ −5, regardless of absolute share), `standard` (end share ≥ 50%,
growth > −5), `rising` (growth ≥ 8 and end share ≥ 10%), `niche`. `removed` beats `standard`:
100% → 75% is a 25 pp fall and is a `removed` row. The thresholds are explained in `methodologyBodyFor`
in `method.go`; README carries the same ordered rules.

`join()` maps a match to `absent` when the user lacks a technology the sphere treats as normal, and
to `local` outside the sphere. The replacement is the fastest-growing peer in the same `eco|slot`,
among candidates with `Growth ≥ 3` and `End ≥ 3%`.

## Technology taxonomy

Each technology belongs to one ecosystem and one slot inside that ecosystem. Slots are not
global: `bundler` exists only in JS / TS, while Go has `messaging`, `db` and `server` and no
bundler. `slotLabels` in `catalog.go` defines the Russian fallback for every `eco|slot`; a metric
carries both `slot` (key) and `slotLabel` (display). `slotText` resolves the label from the
locale catalog and falls back to that field. A test rejects a technology whose slot has no label
for its ecosystem, a duplicate ID, a label without consumers and a missing Estonian translation.

Bundlers build bundles: Rspack and Turbopack use `bundler`, Turborepo is a monorepo task runner
and uses `monorepo`. Owners and drivers are separate: GORM, Prisma and SQLAlchemy use `orm`;
pgx, node-postgres and sqlx use `db`. Kafka and NATS use `messaging`, Celery uses `queue`.
Replacement search is always scoped to the same `eco|slot`.

## Interface layer

Five asset groups are embedded into the binary: `web/app.html`, `web/i18n/messages.json`,
`web/tokens.css`, `web/components.css` and `web/fonts/*.woff2`, served at `/`,
`/tokens.css`, `/components.css` and `/fonts/{name}.woff2`. Tokens are generated
upstream by `system/design-system`; `make tokens` copies the build output, so never edit
`web/tokens.css` by hand. `web/components.css` is the only place that maps semantic tokens to
classes; the page markup holds no colour values, and chart colours are `var(--success)` and peers.
`design_test.go` is the gate: it fails on a raw colour, an undefined token, a px value above 2, a rem
value in a spacing property, or a font size and radius that are not tokens.

`locale.go` holds the Russian and Estonian interface: a flat message catalog (two non-empty
values per key), locale middleware, month names and SEO helpers. `/et/...` is stripped before
the mux and stored in the request context; `/et` redirects to `/et/` with the query. `renderAppFor`
in `render.go` parses the overview with `html/template`, takes the baseline for the server-rendered
sphere navigation, injects `t` and the current-locale
dictionary, and fails on a missing key. The same `message`/`messagef` helpers feed server
pages, API errors, job steps and alert mail; `pendingJob.lang` carries the request locale to the
worker. State labels, actions and slot labels are translated by code. Dates and month names use
the locale. `seoBlock` writes canonical, hreflang, Open Graph/Twitter metadata, the
locale-specific 1200×630 `/og-ru.png` or `/og-et.png` card, and the Google and Yandex verification
meta tags. `structuredData` adds one JSON-LD block: `WebSite` on the overview, `WebPage` on a
sphere and `TechArticle` on a technology. `/sitemap.xml` lists both locales with alternates and
`lastmod` from `base.Generated`; `/robots.txt` points to it. The overview renders `.sphere-links`
from the baseline with all ten sphere URLs. The language switch preserves the query string;
JavaScript uses `BASE` (`""` or `"/et"`), so API calls, links, exports and the badge stay in the
selected locale.

The overview and technology pages follow the Penpot screens exported in `docs/mockups/`.
`/sphere/{slug}` lists a ready sphere, and `/sphere/{slug}/tech/{id}` is the server-rendered
technology page from `tech_page.go`: facts, the penetration chart from `metric.Series`, the
replacement, per-repository evidence and the verdict rule. Overview rows link to it. The full
ordered thresholds live in `methodologyBodyFor` in `method.go`. The overview injects the same body
into its `<details>` block, and `/sphere/{slug}` renders it directly. Both pages are available
under `/et/sphere/{slug}` and `/et/sphere/{slug}/tech/{id}`.

## Serving

```
client → Caddy (443, Let's Encrypt) → 127.0.0.1:8099 → radarsvc (user radar)
```

- Reads `baseline.json` and `repos.json` at start, keeps them in memory.
- Collection scans read the shipped cache, so an open-source set costs zero GitHub calls.
- Own-repository scans hit the API; quota is charged only for uncached repositories.
- Limits: body size, repositories per scan, scans per IP and globally, `owner/repo` regex.
- `/api/health` reports uptime, last scan, jobs, quota. `/metrics` exports Prometheus text.
- `/feedback` is a server-rendered form in both locales. `POST` stores the message and optional
  reply email in `state/feedback.json`; per-IP limit is five posts per hour, body limit 64 KiB,
  message limit 4,000 characters, and the store keeps 2,000 messages. A hidden field rejects bots.
  When both SMTP variables and `RADAR_FEEDBACK_TO` are set, the service also mails the message.
  Stored messages survive a mail failure and have no public read endpoint.
- `withLocale` serves `/et/...` from the same mux, keeps `/` Russian, and sets
  `Content-Language`. `/et` redirects to `/et/` with the query preserved.
- `seoBlock` emits absolute canonical, `hreflang="ru"`, `hreflang="et"`, `x-default`, OG/Twitter
  tags and verification meta; `/sitemap.xml` lists both locales with `lastmod` for every page,
  `/robots.txt` links the sitemap.

## Data flow of one page

1. `POST /api/scan` queues a job, the worker scans with four goroutines.
2. `join()` pairs user technologies with the sphere baseline and derives verdicts.
3. The browser renders the masthead, chips, the table, the category table grouped by ecosystem and the radar chart from the JSON.
4. The chart is drawn client-side as SVG from `sphereMetrics`; both tabs show it. Rows link to `/sphere/{slug}/tech/{id}`.
5. The technology page is server-rendered from the baseline metric: `Series` for the chart, `Evidence` for the repository list.

## Extras

| Feature | Data | Endpoint |
|---|---|---|
| Changes since | two files in `baselines/` | `/api/changes` |
| Watch and alert | `state/watch.json`, SMTP env vars | `/api/watch` |
| Feedback | `state/feedback.json`, `RADAR_FEEDBACK_TO` | `/feedback` |
| PR comment | webhook payload, `RADAR_WEBHOOK_SECRET` | `/api/github/webhook` |
| Evidence | `metric.Adopters`, `metric.ImpFiles` | rows in `/api/scan` |
| Export | scan result | `/api/export?format=csv\|sarif` |
| Badge | baseline metrics per sphere | `/badge.svg` |
| Open Graph card | `web/og-ru.png`, `web/og-et.png` | `/og-ru.png`, `/og-et.png` |
| Public sphere page | baseline metrics | `/sphere/{slug}` and `/et/sphere/{slug}`, `/sitemap.xml` |
| Technology page | `metric.Series`, `metric.Evidence` | `/sphere/{slug}/tech/{id}` |

The watch loop rescans with two workers every `-watch-every` and mails only risks missing from
the previous run. Without SMTP variables it logs instead of failing.

## Failure modes and their guards

| Failure | Guard |
|---|---|
| Quota death mid-run | `baseline incomplete: N of M` and a non-zero exit, never a silently smaller file |
| Cold cache on a live host | ship `.cache/*_v5_*.json` with the binary, collection scans then cost nothing; a cache-key bump is a cache-shipping deploy, never a binary-only one |
| Missing interface translation | `renderApp` fails on an unknown `t` key; message loading rejects uneven pairs; tests cover every baseline state, action, slot and sphere |
| Template edit not shipped | `//go:embed`, rebuild required |
| Stale schema in cache | cache key version bump |
| Vendor repository skew | self-exclusion of the technology a repository publishes |
| Feedback flood | per-IP limiter, 64 KiB body limit, 4,000-character message, honeypot and 2,000-entry store cap |

## Deployment

`GOOS=freebsd GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w"`, `scp`, then one ssh:
stop `radarsvc`, replace the binary, `service radarsvc start`. `daemon -r` re-execs the old
inode otherwise. Logs go to syslog through `daemon`, rotated by newsyslog.
