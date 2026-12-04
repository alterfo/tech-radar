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
manifest stays flat. The UI is Russian; the data is language-independent.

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

Ten collections in `repos.json`, 198 repositories: databases, AI, web frameworks, backend,
build tools, testing, UI kits, dev tools, systems, data and ML. Ten spheres in `baseline.json`,
441 technologies, 56 of the scanned repositories are monorepos read package by package.

## How a number is produced

1. The root listing decides which manifests exist.
2. Seven dates are spread across the window.
3. For each date, the last commit touching a manifest, then that file at that commit from
   `raw.githubusercontent.com`. Manifests do not consume API quota.
4. Monorepos: workspace markers, up to six package manifests from the tree, same dates.
5. Imports: the file tree and up to 24 source files, first and last date only.
6. Penetration is the share of repositories **in the same ecosystem** carrying the technology;
   growth is the difference in percentage points.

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
| GET | `/metrics` | Prometheus text |

Verdicts: `keep` — you have it and the sphere grows; `risk` — you have it and the sphere declines;
`gap` — the sphere grows and you do not have it; `hold` — no movement; `local` — only you have it.

Limits are deliberate: body size, repositories per scan (20), scans per IP and globally. Without
a token GitHub allows 60 requests per hour and the service caps itself at seven scans per hour.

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
