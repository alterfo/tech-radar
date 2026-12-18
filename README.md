# Tech Radar from git history

A technology radar built from real commit history. It reads manifests and import statements at
seven dates across the last three years, then shows what a project uses next to what the
open-source projects of the same field are moving away from.

No hand-labelled points, no surveys, no curated lists. Every number comes from a commit or a
source file.

![Tech Radar](docs/screenshot.png)

Live instance: <https://radar.oleg-sidorkin.ru>

## What it answers

- Which technologies in my repositories are gaining, and which are quietly dying?
- What replaced the thing we are about to remove, in projects like ours?
- What does my stack look like next to the open-source projects of the same field?
- Which dependency still sits in `package.json` but disappeared from the code?

## Why imports as well as manifests

A dependency leaves `package.json` long after the last import disappears. Manifests trail the
decision by a year or two, imports lead it. Every technology therefore carries two curves:

| Curve | Source | Meaning |
|---|---|---|
| Manifest | `package.json`, `go.mod`, `Cargo.toml`, `pom.xml`, `pyproject.toml`, `CMakeLists.txt` | what projects declare |
| Code | sampled import statements | what projects actually use |

A row is flagged `исчезает из кода` when code penetration falls by five points or more while the
manifest stays flat. The interface is Russian at `/` and Estonian at `/et/`; the data is
language-independent. The language switch keeps the current query string.

## Quick start

```bash
go build -o radar .
GITHUB_TOKEN=$(gh auth token) ./radar -service 127.0.0.1:8099
```

Open <http://127.0.0.1:8099>, type `owner/repo` or an organisation name, pick a sphere, press
the button. Without a baseline the comparison side is empty, so build one first:

```bash
make baseline   # writes baseline.json, one scan per sphere, ~15 minutes
```

Static report instead of the service:

```bash
./radar -repos vitejs/vite,honojs/hono   # writes radar.html and data.json
./radar -org honojs -max 20
./radar -from 2023-01-01 -to 2026-01-01 -refresh
```

## Scope

| Ecosystem | Manifests |
|---|---|
| JS / TS | `package.json` |
| Go | `go.mod` |
| Rust | `Cargo.toml` |
| Java | `pom.xml`, `build.gradle`, `build.gradle.kts` |
| Python | `pyproject.toml`, `requirements.txt`, `setup.py`, `Pipfile` |
| C / C++ | `CMakeLists.txt`, `configure.ac` |

Ten collections in `repos.json`, 294 repositories: databases, AI, web frameworks, backend,
build tools, testing, UI kits, dev tools, systems, data and ML. Ten spheres in `baseline.json`,
497 technologies, 478 of them with code-level data, monorepos read package by
package.

## Verdicts

A verdict describes a share inside one sphere at the two ends of the window, not the quality of a
technology. `Growth = End − Start` in percentage points. Shares use repositories with a manifest
of the same ecosystem; a repository counts once; a vendor is not a consumer of its own technology.
The code share uses repositories with an import sample at that end. Technologies with fewer than
three repositories at the end are omitted.

Rules apply in this order:

1. `fading` — code share fell 5 pp or more with at least three sampled repositories, while manifest
   share fell less than 5 pp.
2. `removed` — manifest share fell 5 pp or more. Absolute share does not matter: 100% → 75% is
   −25 pp and is also `removed`.
3. `standard` — manifest share is at least 50% and fell less than 5 pp, unless `fading` applies.
4. `rising` — manifest share grew at least 8 pp and is at least 10%, unless an earlier rule applies.
5. `niche` — everything else.

A replacement is looked up only for `removed` and `fading`: the largest `Growth` among other IDs in
the same `eco|slot` with `Growth ≥ 3` and `End ≥ 3%`. If none exists, no replacement is shown.

Thresholds use unrounded values; the table rounds shares and deltas to whole points. The full
breakdown is in the “How it is counted” block on the radar page.

## How a number is produced

1. The root listing decides which manifests exist.
2. Seven dates are spread across the window.
3. For each date, the last commit touching a manifest, then that file at that commit from
   `raw.githubusercontent.com`. Manifests do not consume API quota.
4. Monorepos: workspace markers, up to six package manifests from the tree, same dates.
5. Imports: the file tree and up to 24 source files, first and last date only.
6. Penetration is the share of repositories **in the same ecosystem** carrying the technology;
   growth is the difference in percentage points.

Categories are per ecosystem: Go slots differ from JS / TS slots, and a replacement is searched
only inside the same ecosystem and category. Rspack and Turbopack are bundlers; Turborepo is a
monorepo task runner.

A repository that publishes a dependency is excluded from its own count, so vendors never
inflate themselves. Small denominators are shown as numbers, not hidden.

## Service

```bash
./radar -service 127.0.0.1:8099 -baseline baseline.json -cache /var/db/radar/cache
```

| Method | Path | Purpose |
|---|---|---|
| GET | `/` | the app |
| GET | `/api/spheres` | sphere names and repository counts |
| POST | `/api/scan` | `{"target":"owner/repo" \| "org" \| "a/b,c/d","sphere":"Backend"}` → `{"id"}` |
| GET | `/api/suggest?q=` | repository autocomplete: `full`, `eco`, `sphere`, `stars` |
| GET | `/api/job?id=` | state, progress, result |
| GET | `/api/health` | liveness, queue, baseline date, GitHub quota |
| GET | `/api/changes?from=&to=` | diff of two baseline snapshots |
| POST | `/api/watch` | `{"target":"owner/repo","sphere":"Backend","email":"me@example.com"}` — rescan and alert |
| GET | `/api/watch` | watched targets, whether mail is configured |
| GET | `/api/export?id=&format=csv\|sarif` | scan result as CSV or SARIF |
| GET | `/badge.svg?sphere=` | README badge with risk and gap counts |
| GET | `/og-ru.png`, `/og-et.png` | localized 1200×630 Open Graph cards |
| GET | `/sphere/{slug}` | server-rendered sphere page, indexable and fast |
| GET | `/sphere/{slug}/tech/{id}` | technology page with series, replacement and repository evidence |
| GET, POST | `/feedback` | localized feedback form; POST stores a message and optional reply email |
| GET | `/sitemap.xml` | both locales with hreflang alternates |
| GET | `/robots.txt` | crawler policy and sitemap URL |
| POST | `/api/github/webhook` | pull request event, comments the diff on the PR |
| GET | `/metrics` | Prometheus text |

Every service route also works under `/et/`: the prefix selects Estonian for the app, server
pages and API messages. `/et` redirects to `/et/` and keeps the query string.

Verdicts: `keep` — you have it and the sphere grows; `risk` — you have it and the sphere declines;
`gap` — the sphere grows and you do not have it; `hold` — no movement; `local` — only you have it.

Limits are deliberate: body size, repositories per scan (20), scans per IP and globally. Without
a token GitHub allows 60 requests per hour and the service caps itself at seven scans per hour.

## Alerts, exports, evidence

- **Watch.** `POST /api/watch` stores a target, its sphere and an optional email. The service
  rescans it every `-watch-every` (6h by default) and mails the new risks only.
  Mail needs `RADAR_SMTP_HOST`, `RADAR_SMTP_PORT`, `RADAR_SMTP_USER`, `RADAR_SMTP_PASS`,
  `RADAR_SMTP_FROM`; without them the alert is written to the log.
- **PR comments.** Point a GitHub webhook at `/api/github/webhook`, set
  `RADAR_WEBHOOK_SECRET`; on `pull_request` events the service comments the diff for the
  repository, only when that repository belongs to a collection.
- **Evidence.** Every replacement in the slot table carries the adopter count and up to three
  repository names, so a claim can be checked.
- **Blast radius.** The code column shows how many sampled files import the technology.
- **Snapshots.** Each `-dump-baseline` run writes `baselines/YYYY-MM-DD.json`; the changes tab
  diffs the two newest ones.
- **Feedback.** `/feedback` posts to `state/feedback.json`; the file is mode 600 and has no HTTP
  read endpoint. The form allows five posts per IP per hour, a 64 KiB body and 4,000 characters.
  It has a hidden honeypot and a 2,000-message store cap. With `RADAR_SMTP_HOST` and
  `RADAR_FEEDBACK_TO` set, the service also mails the message. A mail failure keeps the message.

The service reads a token from `GITHUB_TOKEN`, else from `/usr/local/etc/radar/token`
(`GITHUB_TOKEN=...`, mode 640 `root:radar`), else from `gh auth token`. Without a token the
budget is 60 requests per hour.

## Design system

The interface is built on the shared token set from `system/design-system`: `web/tokens.css` is
generated there (`make tokens` refreshes it) and `web/components.css` is this project's component
layer. Components consume semantic tokens only, so `--danger`, `--surface` or `--space-4` change the
whole UI in one place.

Screens: controls and tabs, the verdict table with five states, the radar chart with a state legend,
the slots table, and the changes tab. [`docs/components.html`](docs/components.html) shows every
component in isolation; it opens from disk and needs no server.

`design_test.go` enforces the contract: `web/components.css` may not carry a colour literal, a
`px` value above 2, a rem value in a spacing property, a font size that is not a `--text-*` token,
a radius that is not a `--radius-*` token, or a `var()` that `web/tokens.css` does not define. A
layout that grows from tokens therefore cannot silently drift.

The dark theme with the `radar` accent is set on `<html data-theme="dark" data-accent="radar">`.
Fonts are the token stacks; ship `Golos Text`, `Unbounded` and `JetBrains Mono` woff2 files to see
the intended typography instead of the system fallback.

## Deployment

Any small VPS is enough: 1 vCPU, 1 GB RAM, 10 GB disk, single static binary, JSON cache, no
database. `make linux` or `make freebsd` produces the binary; the service binds `127.0.0.1` behind
a reverse proxy and runs as an unprivileged user. Details in [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).

## Data honesty

- No curated points, no manual overrides.
- Ecosystem denominators never mix: a Go technology is compared with Go repositories only.
- Vendors self-exclude.
- A partial scan fails loudly instead of writing a smaller baseline.

## License

MIT, see [LICENSE](LICENSE). Русская версия README: [README.ru.md](README.ru.md).
