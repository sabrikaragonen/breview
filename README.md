# breview

[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

breview is a local app that makes reviewing GitHub PRs on [Bruin](https://github.com/bruin-data/bruin) pipeline
repos easier: it shows what changed in the asset lineage, the diff of each asset (code and definition split), and
lets you read and write PR comments, all in one browser tab. It ships as a single CLI binary with the UI embedded.

> **Status: early.** breview is a young tool. Reading and reviewing works well; posting comments and submitting
> reviews to GitHub is new and lightly exercised, so check the result on GitHub the first few times you use it.

## Requirements

- `git`
- `gh` ([GitHub CLI](https://cli.github.com)), authenticated: `gh auth login` (not needed for local mode)
- `bruin` ([install](https://github.com/bruin-data/bruin)), or point `BREVIEW_BRUIN_PATH` at a binary

On startup breview checks all of these and prints one line per missing piece.

## Install

You do not need Go or Node: every release ships a compiled binary for macOS, Linux and Windows on the
[Releases page](https://github.com/sabrikaragonen/breview/releases).

### One command (macOS, Linux)

```bash
curl -fsSL https://raw.githubusercontent.com/sabrikaragonen/breview/main/install.sh | sh
```

This downloads the archive for your OS/arch and `checksums.txt` from the latest release, verifies the SHA-256 and
installs `breview` into `~/.local/bin` (override with `BREVIEW_INSTALL_DIR`; pass a tag as the first argument for a
specific version). It prints a `PATH` hint if the directory is not on your `PATH`. Run the same command again to
update.

Then:

```bash
breview --version
breview                 # opens the pull request browser
```

### Manual download

Pick the archive for your machine:

| Machine | Archive |
|---|---|
| macOS, Apple Silicon | `breview_<version>_darwin_arm64.tar.gz` |
| macOS, Intel | `breview_<version>_darwin_amd64.tar.gz` |
| Linux, x86-64 | `breview_<version>_linux_amd64.tar.gz` |
| Linux, ARM64 | `breview_<version>_linux_arm64.tar.gz` |
| Windows, x86-64 | `breview_<version>_windows_amd64.zip` |

With `gh` (macOS Apple Silicon shown; change the pattern for other machines):

```bash
gh release download --repo sabrikaragonen/breview --pattern 'breview_*_darwin_arm64.tar.gz' --pattern checksums.txt
shasum -a 256 -c checksums.txt --ignore-missing     # Linux: sha256sum -c checksums.txt --ignore-missing
tar -xzf breview_*_darwin_arm64.tar.gz breview
mkdir -p ~/.local/bin && mv breview ~/.local/bin/
```

Or download the archive from the Releases page in a browser, unpack it and move `breview` somewhere on your `PATH`.
On macOS a binary downloaded with a browser is quarantined; clear that once with
`xattr -d com.apple.quarantine ~/.local/bin/breview`. On Windows, unzip and run `breview.exe` from a terminal.

### From source

Needs Go 1.23+ and Node 20+:

```bash
git clone git@github.com:sabrikaragonen/breview.git && cd breview
make build          # builds the UI, then bin/breview
./bin/breview --version
```

## Updating

```bash
breview update                  # shows current -> latest and the release notes, asks, then installs
breview update --check          # only report whether an update exists
breview update --yes            # no confirmation (scripts)
breview update --version v0.2.0 # install a specific release, also an older one
```

`breview update` downloads the archive for your platform from the latest release (through `gh`, which works for the
private repository with your login; anonymous HTTPS is the fallback when `gh` is missing or the repository is public),
verifies its SHA-256 against the release's `checksums.txt`, extracts only the `breview` executable, runs it with
`--version` to confirm it is the release it claims to be, and then replaces the running executable in place (symlinks
are followed; the new file is renamed over the old one atomically). The previous binary stays next to it as
`breview.old` and is deleted on the next start. If the install directory is not writable, or breview was installed by a
package manager (Homebrew, Nix, a system path), it stops and tells you how to update instead; the sudo-free fix is
re-running `install.sh` into a directory you own. Development builds (`dev`, `-dirty`, built from a git checkout) never
self-update.

**Automatic update on start.** For release builds this is on by default. When you start the server (`breview`,
`breview <pr>`, local mode; not `--version`, `--help`, `--json` or `breview update`) it first looks for a newer release
and, if there is one, downloads it, verifies it, installs it and restarts itself into the new version with the same
arguments. The browser is opened once, by the final process. On stderr:

```
breview: 0.3.0 → 0.3.1: downloading…
breview: updated to 0.3.1, restarting
```

It is built never to make startup fragile: the lookup gets about 2.5 seconds (if it is slower, breview starts normally
and the lookup finishes in the background for the notice), download plus install get 60 seconds, and on any failure it
prints one line and starts the version you have. The new binary is run once more after installing; if it does not report
the expected version it is rolled back to the previous one (kept as `breview.old` until the next successful start). A
re-exec'd process never updates again in the same launch. GitHub is asked at most once an hour: the startup lookup, the
update notice and the 6-hourly re-check share one cache (`update-check.json` in the config directory, one timestamp).
It does not run when the executable is not writable or is managed by a package manager (the notice is shown instead),
and never for development builds or on Windows (the server cannot restart itself there).

Switch it off for one launch with `breview --no-update`, or permanently with `BREVIEW_NO_AUTO_UPDATE=1` or
`"autoUpdate": false` in `config.json`. `BREVIEW_NO_UPDATE_CHECK=1` / `"updateCheck": false` turns off all update
checks, including this.

```json
{ "autoUpdate": false }
```

**What is verified.** The archive's SHA-256 must match the entry in the release's `checksums.txt`, and the extracted
binary must report the release's version. This protects the integrity of the download; it is not a signature, so it does
not defend against someone who can publish to the release itself.

**Update notice.** While the server runs, the UI shows a small "Update available" chip in the PR browser header and
the review top bar when a newer release exists. The check runs when the server starts (if the last one is over an hour
old) and every 6 hours after that; it only refreshes the chip and **never restarts a running server**, because you may
be mid-review with unsent comments. The popover shows the versions, a link to the release notes, the `breview update`
command and an **Update and restart** button, which downloads and verifies the release, replaces the binary and
restarts the server in place (same arguments and port, no second browser tab); the page reloads when the new version
answers. On Windows the server cannot restart itself: it tells you to restart breview. "Remind me later" hides the chip
for 24 hours. After any update, the UI shows a one-time "Updated to vX" note with a link to the release notes
(`update.justUpdatedFrom` in `/api/config`). The update endpoint only replaces the local binary; it never changes
anything on GitHub.

`breview update` still works when checks or the automatic update are off.

## Usage

```bash
breview                     # PR picker for the repo of the current directory (via `gh`)
breview owner/repo          # PR picker for that repo
breview https://github.com/owner/repo/pull/123   # open a PR directly
breview owner/repo#123
breview 123                 # repo resolved from the current directory via `gh`

# local mode: no GitHub involved (tests, offline use); does not need gh
breview --repo /path/to/repo --base main --head my-branch
```

The server starts immediately; reviews are computed on demand (and cached in memory and on disk per PR head commit).
Opening a PR directly lands the browser on `/?repo=owner/repo&pr=123` and warms that review in the background.

| Flag | Default | Meaning |
| --- | --- | --- |
| `--host` | `127.0.0.1` | address to listen on; keep it loopback (see Security) |
| `--port` | `7878` | port to serve on |
| `--no-open` | off | do not open the browser |
| `--no-update` | off | do not update breview automatically on this launch |
| `--json` | off | print the review JSON to stdout and exit (no server); needs a PR argument or local mode |
| `--repo/--base/--head` | | local mode |
| `--version` | | print version, commit and build date |

| Environment variable | Meaning |
| --- | --- |
| `BREVIEW_REPO` | default repository (`owner/repo`) for the PR picker |
| `BREVIEW_BRUIN_PATH` | path to the `bruin` binary to use (default: `bruin` on `PATH`) |
| `BREVIEW_CACHE_DIR` | base directory for the cache (default: the OS user cache dir); breview uses `<dir>/breview` |
| `BREVIEW_CONFIG_DIR` | base directory for the config file (default: the OS user config dir); breview uses `<dir>/breview` |
| `BREVIEW_NO_UPDATE_CHECK` | `1` disables all update checks and the automatic update (see "Updating") |
| `BREVIEW_NO_AUTO_UPDATE` | `1` keeps the update notice but does not update on start |

The default repo can also be set in `<UserConfigDir>/breview/config.json` (`~/Library/Application Support/breview/` on
macOS, `~/.config/breview/` on Linux):

```json
{ "defaultRepo": "owner/repo" }
```

Precedence: PR/repo argument, then `BREVIEW_REPO`, then the config file, then the repo of the current directory.

State left by the former name (`review-machine`): on startup, if the `breview` cache or config directory does not exist
and the old one does, the old directory is renamed (best effort, one log line).

## AI summary

An optional summary of a PR written by an agent CLI you already have and are signed in to: Claude Code (`claude`) or
Codex (`codex`). breview holds no key and calls no model API. Nothing runs by itself: press `a` (or the **AI summary**
button), pick a provider and confirm the one-time notice. The button is hidden when neither CLI is installed.

The reviewer gets an overview, a risk level, things to check (linked to assets), a suggested review order (**Step through
in this order** makes `j`/`k` follow it), questions for the author (**Start a comment with this** only fills the PR comment
box, it never posts) and a list of what the model did not see. An asset's panel has **Explain this change**. Results are
cached under the cache directory per PR head commit, provider and scope, so reopening is instant; **Regenerate** reruns.
Works in local mode too.

What is sent: the PR title, description, the lineage changes, each changed asset's metadata changes and diff (code
before definition) and the other changed files, within a fixed budget (100 KB of content; one asset's code diff 8 KB, its
definition 3 KB, another file 8 KB; a single-asset explanation allows 30 KB). Validation issues (new before pre-existing, at most 8 per asset), breaking-column reasons, documentation issues and column impacts (at most 20) are included when the review has them, and for an asset whose source did not change but whose rendered query did, the rendered diff replaces the source diff. CI status is not sent (it is not part of a review). Cut or dropped diffs carry an explicit marker
in the prompt and are listed in the result. PR text is marked as untrusted data in the prompt; the CLI has no tools, so
the worst a hostile PR can do is produce a wrong summary.

How the CLI is run (in an empty temporary directory, prompt on stdin, killed on cancel or after 3 minutes):

- `claude -p --output-format stream-json --tools "" --safe-mode --strict-mcp-config --permission-mode dontAsk ...`: no tools,
  no CLAUDE.md, hooks, skills, plugins or MCP, no session saved.
- `codex exec --json --sandbox read-only --ephemeral --ignore-user-config --ignore-rules ...` with the shell, code mode,
  apps, plugins, memories, hooks and web search disabled and approvals set to never. Codex cannot be made fully tool-less, so
  these are layers; its user-level `AGENTS.md` is still read.

Settings (environment wins over `config.json`'s `"ai"` object):

```json
{"ai": {"provider": "claude", "claudeCmd": "/opt/bin/claude", "codexCmd": "", "claudeModel": "sonnet", "codexModel": "", "timeoutSeconds": 180}}
```

`BREVIEW_AI_PROVIDER`, `BREVIEW_AI_CLAUDE_CMD`, `BREVIEW_AI_CODEX_CMD`, `BREVIEW_AI_CLAUDE_MODEL`, `BREVIEW_AI_CODEX_MODEL`,
`BREVIEW_AI_TIMEOUT`. Without a model setting the CLI uses its own default.

Endpoints (POST and DELETE need the same guard headers as every write; none of them reaches GitHub):
`GET /api/ai/providers` -> `{providers: [{id, name, command, available, version}], default}`;
`POST /api/ai/summary` `{repo, number, scope: "pr"|"node", nodeId?, provider?, refresh?}` -> `{jobId, state, ...}` (joins a
running job for the same PR head, scope, node and provider; answers from the cache unless `refresh`);
`GET /api/ai/summary?jobId=` -> `{state: running|done|error|cancelled, partial?, result?, error?, startedAt, provider}`;
`GET /api/ai/summary?repo=&number=&scope=&nodeId=&provider=` -> the running or cached job, or `{state: "none"}`, never
starting anything; `DELETE /api/ai/summary?jobId=` kills the process. In local mode omit `repo` and `number`.

## How it works

1. One `gh api repos/<owner>/<repo>/pulls/<n>` call loads the PR metadata and the base/head SHAs (it also serves as the
   freshness check of the in-memory cache). The repo is cloned once into
   `<UserCacheDir>/breview/repos/<owner>/<repo>`; a single `git fetch` (base branch + `pull/<n>/head`) runs
   only when one of the two commits is not already present locally (`git cat-file -e`).
2. The comparison is merge-base to PR head (like GitHub's three-dot diff), using the base SHA GitHub records for the PR.
   Merged PRs whose head is already inside the base use the merge commit's parents.
3. Only pipelines the PR touches are analysed: `pipeline.yml`/`pipeline.yaml` files are listed on both sides with
   `git ls-tree` (no checkout), and a pipeline is selected when its directory is a path prefix of a changed path
   (old or new path of renames) on either side. A PR touching no pipeline does no checkout and no parsing.
4. For the selected pipelines each side is materialised as a temporary detached sparse worktree
   (`git worktree add --no-checkout`, cone-mode `sparse-checkout set <pipeline dirs>`, checkout), which keeps the
   repo-root files (`.bruin.yml`, ...) and a `.git` so `bruin` finds the repo root. Worktrees are removed on exit.
   The main clone itself never becomes sparse (git does leave `extensions.worktreeConfig=true` in its config).
5. The selected directories are parsed with `bruin internal parse-pipeline` (bounded worker pool). Parse failures are
   recorded per pipeline (`parseErrors`) instead of failing the review.
6. Pipelines are matched by directory (falling back to name), assets by name. Assets are `added`, `removed`,
   `modified` (file in the git diff or parsed metadata differs) or `unchanged`; unchanged assets downstream of a change
   are flagged `impacted`. Upstreams pointing at assets of untouched (not parsed) pipelines resolve to `external::`
   nodes, so "Full lineage" in the UI means the full lineage of the *touched* pipelines.
7. Asset `.sql`/`.py`/`.r` file diffs with an embedded `@bruin` definition block get `sections` (see below).
8. Reviews are computed lazily by the API and cached in memory by repo + PR number + head SHA, and on disk under
   `<UserCacheDir>/breview/reviews/<owner>/<repo>/<number>-<headSha>-<mergeBaseSha>.json` (file carries a schema
   version; entries of the same PR with another head are pruned). `refresh=1` bypasses both and rewrites the disk entry.
   Concurrent requests for a PR share one computation; only the clone-mutating git steps (fetch, worktree add/remove)
   are serialised per repo, so parsing of different PRs of one repo runs concurrently. A client disconnecting does not
   cancel the computation. Every phase logs its duration in `/api/status`.

### Split asset diffs

`FileDiff.sections` (optional, only for asset files with an embedded `@bruin` block on at least one side) is a list of
`{kind: "code" | "definition", patch, additions, deletions}`, ordered code first. `patch` is a valid unified diff for the
same file (same headers) with only that section's changes and original line numbers; each applies on its own to the
base file. A section is only present if it has added/removed lines, and the section counts sum to the file totals.
`patch` of the file itself is unchanged. For new/deleted files the headers are kept, so a single section is not a
self-consistent file creation/deletion.

### Column-level review

Each parsed pipeline is parsed a second time, in parallel, with `bruin internal parse-pipeline --column-lineage`. This is best effort: if it fails or the bruin version lacks the flag, the review still opens and shows declared columns only, labelled "lineage unknown". What it adds to the review JSON (all optional):

- per node `columns` (status against the base side, declared vs produced by the query, upstream `sources`, a heuristic `passthrough`), `columnLineage` (`known` | `unknown`), `docIssues`, `preExistingUndocumented`, `breaking` and, for impacted assets, `impactLevel` (`column` | `none-detected` | `unknown`);
- per review `columnImpacts` (removed, type-changed and probably renamed columns with the downstream assets and columns that use them, plus `unverified` assets that have no column lineage) and `columnLineage` (`available`, `reason`).

What the bruin output can and cannot tell, found by running it on the public bruin templates and integration pipelines:

- It lists the columns a SQL query produces, including ones missing from `columns:`, with the upstream columns each derives from. CTEs, joins, `select *` (expanded from the upstream's known columns) and Jinja (rendered) work; it does not say how a column is computed, so "passthrough" (same name, one source) is a heuristic.
- Types and descriptions in its output are copied from upstream columns and types are guessed (a Snowflake `AVG_..._RATE` came back `BOOLEAN`), so declared fields are always taken from the plain parse and bruin's types are shown as inferred.
- Column names come back in the warehouse's case (Snowflake: upper case); matching is case-insensitive.
- Python, ingestr, R and sensor assets get no lineage; a SQL query it cannot analyse silently yields no columns. Both mean "unknown", never "no columns".
- When a column is removed upstream, the lineage of the consumers that used it can come back empty. For assets the PR did not touch the base side's lineage is used as well.

Documentation hints (`docIssues`) are advisory (`warning`/`info`, never errors) and can be hidden in the toolbar settings. Columns that were undocumented before the PR and did not change are only counted. Self-explanatory names (`id`, `created_at`, `updated_at`, `deleted_at`, `*_id`, `*_at`, `*_date`) are downgraded to `info`. Because the Review JSON changed, `SchemaVersion` in `internal/review/diskcache.go` needs a bump.
### Rendered SQL diffs

Bruin SQL assets use Jinja, so a PR can change the query an asset runs without touching the asset file (a macro, a
pipeline variable, `pipeline.yml`). breview renders SQL assets on both sides with `bruin render` (no credentials, no
network; same binary as parsing, see `BREVIEW_BRUIN_PATH`) and diffs the result. It is computed while the review is
built, in the same sparse checkouts, and stored in the review cache.

- **Dates** are fixed on both sides (`--start-date "2024-01-01 00:00:00" --end-date "2024-01-01 23:59:59.999999"`), so
  `{{ start_date }}`-style output never differs between sides. Full refresh is off. Random temp-table names in
  materialization statements are normalised.
- **Two views**: the user's query with Jinja applied (`--raw-query`) and the final statement including the
  materialization wrapper (MERGE, CREATE TABLE ...).
- **What is rendered**: added, removed and modified SQL assets (type `<platform>.sql`) always. An asset whose source did
  not change is rendered only when its pipeline has a changed file that is not an asset file and can affect rendering:
  the pipeline definition (`pipeline.yml`), anything under a `macros/` directory of the pipeline, `.bruin.yml` or
  `glossary.yml` in the pipeline directory or a parent, and `.sql` / `.jinja` / `.j2` / `.jinja2` / `.tpl` files in
  the pipeline directory (include candidates). Only pipelines touched by the PR are parsed, so only those are rendered.
  Python, ingestr and sensor assets are `skipped`.
- **Never fails the review**: a render error is recorded per side; a 20 s timeout per render, 20 s for the whole phase,
  8 concurrent processes. When more than 40 unchanged assets need rendering, only their query (not the final
  statement) is rendered.
- **Cost**: one `bruin render` process per asset, side and view (about 17 ms wall each at 8 workers; bruin has no
  whole-pipeline render). Measured at +0.04 to +0.08 s on small PRs, so it is eager (no lazy endpoint).

`Node.rendered` (optional) is `{status: "changed" | "same" | "error" | "skipped", patch?, additions?, deletions?,
statement?: {status, patch?, additions?, deletions?}, error?: {base?, head?}, sourceChanged, causes?, note?, startDate?,
endDate?}`; `patch` is a unified diff base to head of the rendered query with the asset path in the header. Nodes with
nothing to show (source unchanged and identical rendering, or failing identically on both sides) have no `rendered`.

A node whose source is unchanged but whose rendered query changed (or that now fails to render, or stopped failing)
has `renderedOnly: true`. Its `status` stays `unchanged`; `summary.assets.renderedOnly` counts them. They count as
changed everywhere changed assets are used: they seed `impacted` (their downstream is impacted), are not themselves
counted or shown as impacted, are visible in the "Changed only" and "Changed + neighbours" scopes, are stepped through
with `j`/`k` in lineage order, and count towards review progress. `rendered.causes` lists the changed non-asset files
that explain them.

### Since your last review

Every asset node and file carries `fingerprint` (a 16-hex hash). For a file it covers path, old path, status and the
changed lines of its patch only: `index` lines, hunk offsets, function context and unchanged context lines are left out,
so a new commit that does not touch the item, or a rebase that only moves it, keeps the fingerprint. An asset adds its
structured metadata changes; an unchanged but impacted asset hashes the ids of its changed ancestors; external and
unaffected nodes have none. The UI stores `itemId -> {fingerprint, viewedAt, headSha}` per `repo#PR` in localStorage
(`breview:viewed2:`), so an item is *viewed* while its fingerprint matches, *updated* when it changed after being
viewed, and *new* otherwise. A visit (`breview:visit:`: head and every fingerprint) is recorded once the review has
been open and visible for 5 s, which is what the "changed since your last visit" banner and filter compare with.

`GET /api/interdiff?repo=&number=&path=&from=<sha>[&to=<sha>]` returns the `FileDiff` of one file between `from` and the
review's head (`to` is optional and must be the head); `GET /api/commits?repo=&number=&from=<sha>` returns
`[{sha, shortSha, message, author, committedAt}]` oldest first (at most 200). Both are read-only git. `from` must be a
hex SHA that exists in the local clone (404, `code: "commit_not_found"`) and be an ancestor of the head (409,
`code: "history_rewritten"`); paths are validated like `/api/file`. The UI then shows the full diff.

## HTTP API

All errors are JSON `{"error": "..."}` with a 4xx/5xx status. `repo` must match `owner/repo`.

| Endpoint | Response |
| --- | --- |
| `GET /api/config` | `{defaultRepo, local, initial?: {repo, number}, viewer, version, update?}`; `update` is `{current, latest, available, publishedAt?, notesUrl?, checkedAt}` from the last release check (absent for development builds or when the check is disabled; `justUpdatedFrom` is the previous version when this launch followed an update); `version` is the breview build version; `viewer` is the login of the authenticated GitHub user (`""` if unknown; resolved once in the background, never blocks startup) |
| `GET /api/prs?repo=&state=open\|merged\|closed\|all&q=&limit=50` | `{repo, prs: PRSummary[]}` via `gh pr list` (limit capped at 200; `repo` defaults to `defaultRepo`); every `PRSummary` carries `repo` (`owner/name`) |
| `GET /api/repos[?refresh=1]` | `{viewer, repos: RepoSummary[], truncated}`: every repository you own, collaborate on or reach through an organisation (`nameWithOwner, owner, name, isPrivate, isFork, isArchived, description, pushedAt, openPRs, viewerPermission`), newest push first. GraphQL `viewer.repositories` by cursor, up to 1000 (`truncated` if more); open-PR counts are fetched in concurrent batches of 25 (selecting them in the paged list roughly doubles its cost). Cached in memory for 5 min, concurrent requests share one fetch. Cold: about 7 s for 220 repos |
| `GET /api/search/prs?scope=review-requested\|authored\|involved\|all&state=open\|merged\|closed\|all&q=&limit=50[&refresh=1]` | `{prs: PRSummary[], truncated, scope}` (`scope` defaults to `review-requested`, `state` to `open`; limit capped at 200; unknown values 400). GitHub search, newest update first; `closed` excludes merged. See "PR search" below. Cached 30 s per scope+state+q+limit |
| `GET /api/review?repo=&number=[&refresh=1]` | the review; blocks until computed |
| `GET /api/status?repo=&number=` | `{state: idle\|running\|done\|error, message, log[]}` live progress of the computation (poll while `/api/review` is pending) |
| `GET /api/conversation?repo=&number=[&refresh=1]` | `{description, comments, threads, truncated}`: PR description, timeline comments (issue comments and review summaries, bots flagged) and inline review threads, as GitHub-rendered HTML. One GraphQL query via `gh` (cursor-paginated up to 500 per list; `truncated` if more remain or a thread has over 50 comments); cached in memory for 20 s |
| `GET /api/file?repo=&number=&path=&side=base\|head` | raw file content (`text/plain`) |
| `POST /api/update` | body `{}`; starts downloading, verifying and installing the latest release, then restarts the server in place (202 with the status; 409 if one is running, 400 for development builds). Local only: it never touches GitHub state. Same guard as the other POSTs |
| `GET /api/update/status` | `{state: idle\|downloading\|verifying\|installing\|restarting\|error, version?, error?, restartRequired?, message?}` |

### PR search

Queries sent to GitHub (`q` is appended before `sort:`; whitespace collapsed; qualifiers typed by the user are passed on):

| scope | query |
| --- | --- |
| `review-requested` | `is:pr review-requested:@me <state> <q> sort:updated-desc` |
| `authored` | `is:pr author:@me <state> <q> sort:updated-desc` |
| `involved` | `is:pr involves:@me <state> <q> sort:updated-desc` |
| `all` | `is:pr <state> archived:false <user:/repo: qualifiers> <q> sort:updated-desc` |

`<state>` is `is:open`, `is:merged`, `is:closed is:unmerged` or nothing. For `all`, the repository list of `/api/repos` supplies
`user:<owner>` for your own account and the organisations you belong to and `repo:<owner>/<name>` for repositories reached
only as an outside collaborator (archived repositories are skipped). The query is sent as a GraphQL variable. Search cost
and limits: GitHub documents 256 characters per query, but the GraphQL search accepted 120 `repo:` qualifiers (3.7k characters)
and still honoured the last one, so queries are chunked at 30 qualifiers or 1000 characters (including `q`), at most 12
searches run (4 at a time); qualifiers beyond that (the least recently pushed repositories) are dropped and `truncated` is set.
Results are merged, de-duplicated, sorted by `updatedAt` and cut to `limit`; `truncated` is also set when a query matched more
than `limit`. The search itself selects cheap fields; `additions`, `deletions`, `changedFiles` and `reviewDecision` are fetched
afterwards for the final list only (GitHub times out otherwise). If GitHub still times out on some of those batches after
retries, the PRs concerned show zeros and the response has `statsIncomplete: true` (omitted otherwise).

### Writing comments

All write endpoints are `POST` with a JSON body (`Content-Type: application/json`, header `X-Breview: 1`), return JSON
and report errors as `{"error": "..."}`. They return 400 in local mode. `Comment` and `Thread` have the shapes of
`/api/conversation` (GitHub-rendered `html`, same ids), so the UI can splice them into its state. Every write drops the
cached conversation of that PR (also when it failed, since it may have partly succeeded).

| Endpoint | Body | Response |
| --- | --- | --- |
| `POST /api/comments` | `{repo, number, body}` | `Comment` (kind `comment`): top-level PR comment |
| `POST /api/threads` | `{repo, number, path, line, side: "LEFT"\|"RIGHT", startLine?, body}` | `Thread`: new inline thread on the PR's current head commit (`startLine..line` is a range on `side`) |
| `POST /api/threads/reply` | `{repo, number, threadId, body}` | `Comment` (kind `inline`) |
| `POST /api/threads/resolve` | `{repo, number, threadId, resolved: boolean}` | `{id, isResolved}` |

Validation (400): `repo` is `owner/repo`, `number` > 0, `body` non-blank and at most 65536 characters, `path` relative without
`..`, `line` >= 1, `startLine` in `1..line`, `side` is `LEFT` or `RIGHT`, `threadId` a GraphQL node id, request body at most
256 KiB (413). GitHub failures keep GitHub's message with a matching status: 422 (e.g. the line is not part of the diff),
403 (no write permission), 404, 401 (`gh` not authenticated), 409 (you have a pending review on that PR: new threads and
replies refuse instead of landing in a hidden pending review), else 502.

GitHub calls (GraphQL via `gh api graphql`; user text only travels in `-f` string variables, never in the query):
`addComment`, `addPullRequestReview` (`event: COMMENT` with one thread, which publishes immediately; the thread is then looked up
through `reviewThreads`), `addPullRequestReviewThreadReply`, `resolveReviewThread` / `unresolveReviewThread`.

### Security model

These endpoints act as the authenticated `gh` user, so any web page open in your browser must not be able to call them.

- The server listens on `127.0.0.1` only unless you pass `--host` (a warning is printed for non-loopback hosts).
- `Host` must be `localhost`, `127.0.0.1` or `[::1]` (or the `--host` name) on the server's port, for every request
  (DNS-rebinding guard); otherwise 403.
- An `Origin` header, when present, must be the server's own origin or `http://localhost:5173` / `http://127.0.0.1:5173`
  (the Vite dev server); otherwise 403. This applies to GETs as well.
- Every non-GET request needs `X-Breview: 1` (403) and `Content-Type: application/json` (415). The custom header forces
  a CORS preflight, which only the dev origins pass: CORS allows `GET, POST, DELETE, OPTIONS` and the `Content-Type` and
  `X-Breview` headers for those two origins only.

In local mode `/api/review`, `/api/status` and `/api/file` take no `repo`/`number`, and `/api/prs`, `/api/repos`, `/api/search/prs` and `/api/conversation` return 400.

## Layout

```
main.go, web.go          CLI and //go:embed all:web/dist
internal/appdirs         cache/config locations and the review-machine migration
internal/preflight       startup checks for git, gh and bruin
internal/version         build info injected with -ldflags
internal/update          release check, `breview update`, checksum-verified in-place self-update
internal/model           JSON contract types
internal/gitx            git wrapper (diff, sparse worktrees, ls-tree, show)
internal/github          gh wrapper, PR ref parsing, clone cache
internal/bruin           parse-pipeline runner and decoding
internal/review          pure diff logic (Compute, SplitSections), orchestration (Run), disk cache
internal/session         per-PR review cache, singleflight, progress status
internal/server          HTTP handlers, CORS, SPA fallback
web/                     frontend (Vite + React)
```

## Development

```bash
make build      # npm ci (if needed), build the UI into web/dist, go build -> bin/breview
make test       # go test -race ./..., npm test, tsc --noEmit
make fmt        # gofumpt
make lint       # go vet + gofumpt check
make snapshot   # build every platform's archive into dist/ (no publish)
```

`web/dist/` is not committed (only `web/dist/.gitkeep`, so `//go:embed all:web/dist` always compiles). A binary built
without `make build` answers `/` with "UI not built: run `make build`".

Frontend dev flow with live reload, two terminals:

```bash
make dev                 # terminal 1: Go API on :7878 (no browser)
cd web && npm run dev    # terminal 2: Vite on :5173, proxies /api to :7878; open http://localhost:5173
```

CORS is enabled for the Vite origin; POSTs need `X-Breview: 1`.

The GitHub owner (`sabrikaragonen`) appears in the Go module path, `install.sh`, `internal/update` and this README; change it
everywhere with `make set-owner OWNER=<owner>`.

## Releasing

Releases are cut from a developer machine; there is no CI. With a clean, pushed `main`:

```bash
make release VERSION=v0.1.0
```

`scripts/release.sh` builds the UI, cross-compiles darwin/linux (amd64, arm64) and windows (amd64), writes
`checksums.txt` and publishes everything as a GitHub release with `gh`. It needs only `go`, `npm` and an authenticated
`gh`.

## Contributing

Issues and pull requests are welcome; see [CONTRIBUTING.md](CONTRIBUTING.md). Please report security problems
privately as described in [SECURITY.md](SECURITY.md).

## Hosting for a team

`breview --hosted` serves many users, each with their own GitHub token. See [docs/hosting.md](docs/hosting.md).

## License

breview is licensed under the [Apache License 2.0](LICENSE). Copyright 2026 Sabri Karagonen.

The binary embeds a web UI built from third-party open-source packages (including the Geist typeface, under the SIL
Open Font License); their licenses are in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

breview is an independent project and is not an official Bruin product. Its interface borrows the look of
[dac](https://github.com/bruin-data/dac), Bruin's dashboard-as-code tool.
