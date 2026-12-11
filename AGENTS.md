# Radar

Rules for this project. Global rules live in `~/.agents/AGENTS.md`.

## Architecture is a standing requirement

- **`docs/ARCHITECTURE.md` and `docs/ARCHITECTURE.ru.md` describe the system, and they stay current.** The English file is canonical. Any structural change — new unit, new data field, new cache layer, changed pipeline, changed deployment — updates both files in the same commit. Identifiers, paths and numbers stay verbatim in the Russian twin.
- **The architecture doc states the constraint box first.** The 1 vCPU / 1 GB / 10 GB box is the reason for the design: single binary, JSON cache, no database. A proposal that ignores the box is rejected in writing.
- **Every unit, cache key and failure mode appears in the doc.** A guard that exists only in code and in `AGENTS.md` is invisible to the next owner of the system.

## Data correctness

- **Bump the cache key when `sample` changes shape.** `.cache/*.json` from an older schema unmarshals into zero values, so a new field silently reads as empty and the report is wrong without any error. Evidence: after adding `Eco`, every JS repo reported `eco: ""` and the radar showed 2 JS repositories until `-refresh`.
- **Never mix ecosystems in one denominator.** Each technology divides by repositories that carry a manifest of its own ecosystem, otherwise C and JS percentages are not comparable.
- **Vendor repositories self-exclude.** `spring-boot`, `gin-gonic/gin` and `axum` publish the dependency they are scanned for, so they never count for themselves. Keep consumer repositories in every collection, or the technology looks absent. Adding `vuejs/core` to the UI set did not raise Vue at all; the fix is consumer applications, never more vendors.
- **A metric field lives in four places.** `metric`, `verdictRow`, the literal inside `join()`, and the table in `web/app.html`. The compiler catches the first three; a missing fourth ships a column of dashes. Add all four in one edit.
- **A flipped default must not silently empty a data path.** Turning `-imports` off for live scans also switched it off for baseline builds, and the rebuild reported success with a baseline whose code columns were all zero. Make the offline command opt in explicitly and assert the field after the run: `code N of M` must be non-zero.
- **Prefix rules beat artifact lists for Java.** A `pom.xml` uses `spring-boot-starter-*` variants, so match by prefix; a fixed list misses most projects.

## Deployment

- **Read the box before binding a port.** The reference host already runs a reverse proxy, headscale, mtg and a witness service, and pf rate-limits new connections. A new service goes on `127.0.0.1` behind an existing vhost, never on 80/443 directly.
- **Ask before creating a public hostname.** The reference deployment uses a single vhost with a Let's Encrypt certificate; a new or renamed name is an owner decision, not an implementation detail.
- **Run as an unprivileged user.** `radar` owns `/var/db/radar`, the binary lives in `/usr/local/bin`, logs go to syslog via `daemon`.
- **Every request is untrusted.** Cap body size, cap repos per scan, cap scans per IP and globally, validate `owner/repo` by regex, never accept a URL or a path from the client.
- **`daemon -r` fights a manual restart.** Killing the child makes `daemon` re-exec the path, so a binary replaced a second later never runs and the old inode keeps serving. Stop with `pkill -f /usr/local/bin/radarsvc`, confirm port 8099 is free, then `service radarsvc start`. Evidence: validator/sonic stayed `hold` after three "successful" reinstalls until the port was freed first.
- **Slot tables must guard both directions.** A "declining" pick with positive growth, or a replacement shown for a technology that is growing, reads as a lie even when the numbers are right. Filter `growth < 0` for the faller and only attach a successor to declining rows.
- **Warm the scan cache before screenshotting.** `--virtual-time-budget` captures the loading state when the scan is cold; run the same query through the API first so the page renders in under a second.
- **Every panel names its data source.** The control label is not enough: a card must state whether the numbers are the user's repositories or the shared open-source baseline. Two rounds of copy fixes happened because the panels described the widget instead of the provenance.
- **One ssh call per deploy, then pause.** pf allows 8 concurrent connections from `176.52.0.0/16` to port 22; rapid sequential calls end in `banner exchange` timeouts for a minute. Combine check and fix into a single command and wait between calls.
- **Reproduce the reported target before rewriting the error path.** "No supported manifest" is a correct answer for a repository without one; ask which `owner/repo` was scanned, run it, and only then change code or copy. Owners hit this message with repositories that carry `setup.py` or `Makefile` only.
- **Manifests lag code.** A dependency leaves `package.json` long after the last import disappears, so a flat manifest curve is not "no change". Code penetration (`impStart/imEnd` per tech, sampled imports at the first and last date) is the leading signal; treat `исчезает из кода` as the early warning and the manifest as the trailing one.
- **Sample an old date with that date's own tree.** Paths taken from the head tree do not exist at an older commit, the raw fetch 404s, and every start value silently reads zero. Evidence: the first import pass reported `ESLint 0 → 39` because file lists came from `HEAD`; per-date trees fixed the shape.
- **A partial scan must not shrink the baseline silently.** When the quota died mid-run, `baseline.json` dropped from 198 to 165 repositories and reported success. Compare `sum(repos)` with the configured list and fail loudly instead.
- **Ship the cache when the cache key changes.** Bumping `_vN_` leaves the host cold, and every collection scan then dies on the GitHub quota while the page shows only an error. Copy `git ls-files .cache/*_vN_*.json` output to `/var/db/radar/cache` in the same deploy. Evidence: the v4 bump made the set tab return "общий лимит GitHub исчерпан".
- **Never suppress a panel by mode.** A chart or table hidden in one tab reads as a missing feature. Render it and change the caption. Evidence: the radar chart was `isSet?"":card` and the owner asked where the diagram went.
- **Read workspace manifests, not only the root.** A monorepo keeps `package.json` in `packages/*` and the root one may carry nothing. Read `pnpm-workspace.yaml`, `lerna.json`, `go.work`, `settings.gradle*`, `turbo.json`, `nx.json`, `rush.json` or `workspaces` in the root `package.json`, then resolve up to six manifests from the tree and merge their dependencies into the same date bucket.
