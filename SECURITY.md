# Security policy

## Reporting a vulnerability

Please report security problems privately through GitHub's
[private vulnerability reporting](https://github.com/sabrikaragonen/breview/security/advisories/new) for this
repository, not in a public issue. Include the breview version, how to reproduce the problem and what an attacker
could do with it. You should get a first reply within a week.

## What is in scope

breview runs a web server on your machine that acts on GitHub with your `gh` login and runs local tools (`git`,
`bruin`, and optionally the `claude` or `codex` CLI). Reports about any of these are especially welcome:

- a web page or network peer making the local server read data or post to GitHub (the server binds to loopback and
  checks `Host`, `Origin` and a custom header on write requests);
- content of a pull request (code, descriptions, comments) leading to script execution in the UI, command execution
  on the machine, or writes the reviewer did not ask for;
- the self-update installing something other than the published release;
- in hosted mode (`--hosted`, see [docs/hosting.md](docs/hosting.md)): one user seeing another's data or token, or
  the server's own credentials being used for a request.

The update check verifies downloads against the release's `checksums.txt` (SHA-256). That proves the download matches
the release; it is not a signature, so it does not protect against a compromised release.

## Supported versions

Only the latest release receives fixes.
