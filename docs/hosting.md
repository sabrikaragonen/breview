# Hosting breview

In hosted mode one breview server is used by many people. There is no machine
login: every request carries the user's own GitHub personal access token, and
breview uses it for that request only.

## Run it

```sh
docker build -t breview .
docker run -p 7878:7878 -v breview-data:/data \
  -e BREVIEW_PUBLIC_URL=https://breview.example.com breview
```

Without Docker, with `git`, `gh` and `bruin` on `PATH`:

```sh
breview --hosted --host 0.0.0.0 --public-url https://breview.example.com
```

breview speaks plain HTTP. **Put a TLS-terminating reverse proxy in front of
it**: tokens travel in the `Authorization` header. The proxy must keep the
`Host` header and should not log `Authorization`.

Requests are accepted only for the host of the public URL (and for loopback
names on the listen port). A health check that uses another host name gets 403;
`GET /api/config` answers 200 without a token.

Run one instance: rate limits and access checks live in memory.

The first review of a repository clones it in full. For a large repository that
takes minutes and the request stays open meanwhile: raise the proxy's read
timeout accordingly.

## Settings

| Variable | Default | Meaning |
| --- | --- | --- |
| `BREVIEW_HOSTED` (`--hosted`) | off | `1` turns hosted mode on |
| `BREVIEW_PUBLIC_URL` (`--public-url`) | | URL users open; required when not listening on loopback |
| `PORT` (`--port`) | 7878 | listen port |
| `BREVIEW_CACHE_DIR` | OS cache dir | clones and computed reviews |
| `BREVIEW_CACHE_MAX_MB` | 5120 | size cap of that cache, least recently used evicted first (best effort) |
| `BREVIEW_MAX_REVIEWS` | 4 | reviews computed at once |
| `BREVIEW_MAX_REVIEWS_PER_TOKEN` | 2 | of which per token |
| `BREVIEW_RATE_LIMIT` / `BREVIEW_RATE_BURST` | 10 / 60 | API requests per second and burst, per token |
| `BREVIEW_SUBPROCESS_TIMEOUT` | 120 | seconds for one `git`, `gh` or `bruin` command |
| `BREVIEW_CLONE_TIMEOUT` | 900 | seconds for one clone |
| `BREVIEW_REVIEW_TIMEOUT` | 1200 | seconds for one review, including the wait for a slot |
| `BREVIEW_VALIDATE` | on | `0` skips `bruin validate` |

AI summaries, self-update, the update check and the default repository are off.

## The token a user needs

- Classic token: the `repo` scope (`public_repo` is enough for public repositories).
- Fine-grained token, for the repositories to review: **Contents** read,
  **Pull requests** read and write (read only is enough to look), **Metadata**
  read, **Commit statuses** read.

Organisations with SAML SSO need the token authorised for the organisation.

## Security model

- The server sees each user's token in memory while it serves their request
  (and while a review they started is being computed). It does not write it to
  disk or logs, and keys its caches by a SHA-256 of it. It reaches `gh` and `git`
  through environment variables only, never through arguments, URLs or
  `.git/config`. `bruin` gets a scrubbed environment without it.
- Before serving anything about a repository, breview checks with the caller's
  token that it can read it (metadata and contents), and remembers that for 5
  minutes: access removed on GitHub takes up to that long to apply.
- **Private code is stored on the server.** Clones and computed reviews are kept
  in the cache directory, shared between the users who can read the repository,
  unencrypted. **Whoever operates the server can read all of it**, and can read
  tokens from the running process. Only give your token to an operator you trust.
- **`bruin` parses and renders repositories that users choose.** breview checks
  out symlinks as plain files and gives `bruin` no credentials, but it is not a
  sandbox: a flaw in `bruin` or `git` triggered by a hostile repository would run
  as the server's user, with access to the cache of every user and to the
  server's memory. The operator accepts that risk; run it in a container with
  nothing else of value in it, and limit who can reach it.
- Any valid GitHub token is accepted. breview has no user list of its own: put it
  behind a VPN or an authenticating proxy if strangers should not use your server
  (a proxy that needs the `Authorization` header for itself will not work).
