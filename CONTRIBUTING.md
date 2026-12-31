# Contributing to breview

Thanks for taking the time. breview is a small project; issues and pull requests are welcome.

## Reporting a problem

Open an issue with the breview version (`breview --version`), your OS, what you did and what you saw. If the problem
is with a specific pull request and the repository is public, link it. Please do not paste private code, repository
names or tokens.

Security problems: see [SECURITY.md](SECURITY.md) rather than opening a public issue.

## Development

You need Go 1.23+, Node 20+, and for running it `git`, an authenticated `gh` and `bruin`.

```bash
make build      # build the UI, then bin/breview
make test       # Go race tests, vitest, TypeScript check, installer tests
make fmt        # gofumpt
make lint       # go vet + formatting check
```

Live-reload frontend work uses two terminals: `make dev` (Go API on :7878) and `cd web && npm run dev` (Vite on
:5173). The UI has a mock mode that needs no GitHub access: open `http://localhost:5173/?mock=1`.

## Guidelines

- Keep changes focused; one topic per pull request.
- Add or update tests for behaviour you change. Pure logic lives in `internal/*` (Go) and `web/src/lib` (TypeScript)
  and is unit-tested there.
- Never commit real repository names, pull request titles or other private data into fixtures or tests; use invented
  ones (`acme/...`).
- Tests must not write to GitHub. Code that posts comments or reviews is tested with injected fakes.
- New frontend dependencies change what the binary bundles: run `make notices` and commit the updated
  `THIRD_PARTY_NOTICES.md`.

## License

By contributing you agree that your contributions are licensed under the [Apache License 2.0](LICENSE).
