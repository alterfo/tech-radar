# Security

## Reporting

Report privately through GitHub Security Advisories on this repository, or by mail to the
address in `git log -1 --format=%ae`. Please do not open a public issue for a vulnerability.

Expect an answer within seven days. There is no bounty.

## What this service does with untrusted input

- Every request is untrusted: body size, repositories per scan, and scans per IP and globally
  are capped.
- `owner/repo` is validated by regex. A URL or a path from the client is never fetched.
- The service only talks to `api.github.com` and `raw.githubusercontent.com`.
- The scan cache is a directory of JSON files owned by an unprivileged user.

## Tokens

The GitHub token is read from `GITHUB_TOKEN`, or from `gh auth token` when the variable is unset. It is never
logged, never returned by an endpoint, and never written to a cache or a baseline file.
`/api/health` reports the remaining quota, not the token.

A report that includes a working token in the text is treated as a leak: rotate the token first.

## Deployment notes

- Run behind a reverse proxy, bind the service to `127.0.0.1`.
- Run as an unprivileged user, keep the binary root-owned and mode `555`.
- Keep the cache directory writable by that user only.
