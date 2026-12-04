# Contributing

Thanks for looking. The project is small on purpose: one Go binary, stdlib only, no database.

## Before a pull request

```bash
make vet    # gofmt and go vet
make test   # go test ./...
make build
```

CI runs the same three and a FreeBSD cross build. A pull request that fails them is not reviewed.

## What is welcome

- New technologies in `catalog.go`, with a `Slot` so a replacement can be derived. A technology
  without a slot cannot answer "what replaces it".
- New repositories in `repos.json`. Prefer consumer projects: a repository that publishes the
  dependency is excluded from its own count, so adding vendors does not move any number.
- New manifest kinds or ecosystems, with a test that parses a real file.
- Bug reports with the exact `owner/repo` that failed and the error text from the API.

## What is rejected

- Hand-written numbers or curated charts. Every point must come from a commit.
- A database, a queue or a cache server. The deployment target is one small VPS.
- Panels that hide data by mode or by viewport.

## Style

- No comments in code.
- Data honesty beats a nicer picture: if a denominator is small, show the denominator.
- Docs come in pairs: `README.md` with `README.ru.md`, `docs/ARCHITECTURE.md` with
  `docs/ARCHITECTURE.ru.md`. English is canonical.

## Commits

One change per commit, imperative subject, no trailers. Sign-off is not required.

## License

Contributions land under the MIT license in `LICENSE`.
