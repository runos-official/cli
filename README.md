# RunOS CLI

[![CI](https://github.com/runos-official/cli/actions/workflows/ci.yml/badge.svg)](https://github.com/runos-official/cli/actions/workflows/ci.yml)
[![Release](https://github.com/runos-official/cli/actions/workflows/release.yml/badge.svg)](https://github.com/runos-official/cli/actions/workflows/release.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/runos-official/cli)](https://goreportcard.com/report/github.com/runos-official/cli)

Command-line interface for [RunOS](https://runos.com) -- a self-hosted cloud platform where you bring your own hardware to run cloud infrastructure across multiple providers.

This CLI communicates with the same REST API used by the RunOS web console, giving you full control over your clusters, services, and deployments from the terminal.

## Features

- **Cluster management** -- create, list, and manage Kubernetes clusters
- **Service provisioning** -- managed services (PostgreSQL, Valkey, MySQL, etc.)
- **Application deployment** -- deploy from local source (`runos deploy`) or from a linked GitHub/GitLab integration at a specific commit (VCS deploys)
- **Apps + services as IaC** -- `apps pull` / `apps diff` / `apps sync` and the matching `services` triplet round-trip cluster state to/from yaml on disk for git-versioned config
- **Job tracking** -- follow long-running operations with real-time progress and per-step build logs
- **Headless auth** -- personal access tokens for CI/CD via `RUNOS_API_KEY` (no interactive login required)
- **MCP integration** -- Model Context Protocol server for AI coding assistants (Claude Code, Cursor, Gemini CLI, OpenCode, OpenAI Codex)
- **Dynamic commands** -- most CLI commands auto-update from the API manifest, so new server-side features appear without a CLI upgrade

## Installation

### Install Script

**macOS / Linux:**

```bash
curl -fsSL https://get.beta.runos.com/cli.sh | bash
```

**Windows (PowerShell):**

```powershell
irm https://get.beta.runos.com/cli.ps1 | iex
```

### From Source

```bash
git clone https://github.com/runos-official/cli.git
cd cli
make local
```

Requires Go 1.26.12+ (the `toolchain` line in `go.mod`). The binary is installed to `~/.local/bin/runos`.

### Check a checkout

```bash
go build ./...
go vet ./...
test -z "$(gofmt -l .)"
make test
make leakcheck
```

The sequence builds and tests inside the checkout, writes nothing to the installed binary, and needs no login, account or live RunOS service. See Development below for leak gate detail.

## Quick Start

```bash
# Log in via browser (also picks up the default environment on first run)
runos login

# List your clusters
runos clusters list

# Deploy an app from the current directory
runos deploy
```

The first run auto-fetches the default environment from the RunOS CDN, so there's no manual environment-switch step. Use `runos config env <name>` only when you want to point the CLI at a different environment.

## Authentication

Two paths, depending on whether the CLI runs interactively or headless:

### Interactive (laptop)

```bash
runos login
```

Approve the sign-in with one click in the browser on your computer. If the terminal shows a code, open the address, type the code and approve. Approve only a sign-in that you started.

`runos login`, `runos vpn up`, `runos account add` and `runos account switch` take `--no-browser`. The CLI then opens no browser and prints the address and the code, so you can open the address on any computer.

### Headless (CI / scripts)

Generate a personal access token in the console under Account → API Keys, or via `runos account api-keys add`. Then export the token plus your account ID:

```bash
export RUNOS_API_KEY=...
export RUNOS_ACCOUNT_ID=...
# Optional: pin a non-default environment
export RUNOS_API_URL=https://api.your-env.runos.com
```

When `RUNOS_API_KEY` is set, the CLI uses that key and no sign-in. No `~/.runos/config.json` is required, and no interactive `runos login` is needed.

### Sign-in through the RunOS identity service

`runos login` signs you in through the RunOS identity service of the environment. The CLI knows the service by its issuer URL:

- **Published environments.** The environment's entry in the CDN config names the issuer: `"auth": {"provider": "roid", "issuer": "https://<issuer>"}`. A fresh install picks it up on first run. An existing install picks it up at the next `runos login`. The issuer is held to the same rule as `config set auth-issuer` (below); an issuer that breaks it is ignored with one line on stderr.
- **By hand, for development.** `runos config set auth-issuer <issuer URL>` names an issuer. The issuer must use https; plain http is allowed only on a loopback host. It is an origin: no path, query or credentials.

Without an issuer `runos login` stops and says so. A sign-in that an older CLI version stored no longer works: the CLI then says "Run runos login to sign in again."

How a sign-in works:

- Before every browser sign-in, also when a sign-in already exists, the CLI asks the issuer for its discovery document (`/.well-known/openid-configuration`). When the issuer does not answer a valid document, the sign-in stops with an error that names the issuer, and an existing sign-in stays as it is. `runos login --json` reports it as an `error` event with reason `identity_service_unavailable`.
- When the sign-in service offers one-click approval, the browser returns to the CLI on your computer. If the browser fails to open or is on another computer, type `c` and press Enter while you wait. The CLI closes the local address and shows a code for the same sign-in. If the wait ends first, the CLI offers the code again. Press Enter alone to stop. The offer requires a foreground terminal without `--json`.
- The CLI gives you a code with `--no-browser`, over SSH, or when it cannot find a browser opener. On Linux it also gives you a code when neither `DISPLAY` nor `WAYLAND_DISPLAY` is set. If the CLI cannot open a local port or the service cannot start a local sign-in, you get a code too.
- With the new sign-in service, the address for a code holds no code. Older services give the CLI a link that includes the code.
- Before any sign-in request, `runos login` checks that the API URL, the Console URL and the issuer name one environment. They do when their hosts share a parent domain (`console.dev.example.com`, `api.dev.example.com` and `id.dev.example.com` share `dev.example.com`) or when all of them are on this machine. A profile that mixes them is refused before the CLI asks any issuer or any RunOS server to approve a sign-in. The command exits non-zero, names the conflicting URLs and prints the command that fixes them, and `runos login --json` reports an `error` event with reason `environment_mismatch`. `runos config set api-url` and `runos config set console-url` away from an environment's preset clear the issuer that the preset named; an issuer you set yourself stays. After the issuer starts the sign-in, the approval link it returns must be on the Console of the profile, or the sign-in stops before it shows a code or opens a browser.
- When another person approves than the one who is signed in here, `runos login`, `runos account add` and `runos account switch` ask before they replace the sign-in. The default is No. With `--json`, or without a terminal, they refuse: run `runos logout` first. With a typed code, one exception applies. A sign-in that is already over (`runos status` says that you are not logged in) can be replaced without a question. `runos vpn up` always refuses another person.
- After your approval, the CLI either saves the new sign-in or ends it. When it ends it, your earlier sign-in stays as it is. That happens on a failure, on `Ctrl-C` or a closed terminal before the sign-in is saved, and when another command changed the sign-in while this one waited. When your credential store refuses to take your earlier credential back, the error says so. Then run `runos login` again.
- `runos login` runs a device sign-in that you approve in the browser. Approve only a sign-in that you started yourself. Each token is bound to a new proof key made for this sign-in, and each request carries a single-use proof of that key.
- The proof key and refresh token go to the OS credential store (macOS Keychain, Linux Secret Service, or Windows Credential Manager). The sign-in record in `config.json` holds the issuer, your person ID, your name and email when the sign-in service sends them, and metadata that identifies the credential generation. On a host without an OS credential store, set `RUNOS_CREDENTIAL_PASSPHRASE` to keep the credentials in an encrypted file.
- `runos logout` and `runos login --api-key` revoke the identity service sign-in and delete its secrets, even when the environment no longer names that issuer. `runos config env <name>` alone does not: it only changes which issuer the environment uses, and switching back restores the sign-in. It prints a note when it leaves one behind.
- `runos whoami` shows the credential in use and, for an identity service sign-in, who you are and your accounts. For `RUNOS_API_KEY` or a stored key, it also makes one live check and reports whether the server accepted the credential, needs a human sign-in for that check, or could not be reached; see `runos whoami --help` for the exit codes.
- `runos access` manages roles, groups and grants. It is listed in help only when the environment names an issuer.
- `runos kube access` adds a cluster to your kubeconfig so kubectl runs as you, with your RunOS role. The entry holds no token: kubectl runs the hidden `runos kube credential`, which asks the identity service for a short token with your `runos login` browser sign-in. It reads the cluster's API server address and CA from RunOS (the public `clusters kube-connection` route, open to every member); `--server`, `--ca-file` and `--tls-server-name` override it. Your access covers the namespaces that an account administrator labelled `runos.com/roid-access=true`; cluster-scoped reads, such as listing nodes or namespaces, are not part of it. A personal access token or API key does not work.

`RUNOS_API_KEY` and a stored personal access token still win over every sign-in.

## Configuration

Configuration is stored in `~/.runos/config.json`.

Set `RUNOS_CONFIG_DIR` to an absolute directory for a separate CLI session. Configuration, account credentials, caches and identity-service keys use that directory or its own credential-store namespace. The machine home directory stays unchanged.

Set `RUNOS_ENVIRONMENTS_FILE` to an absolute JSON file to use a private environment catalog. The file uses the CDN catalog format with `default` and `environments`. This supports internal environments without publishing them to the public CDN. An invalid or missing file fails explicitly. Run `runos config env <name>` to select an environment from that catalog.

### Environment Variables

| Variable | Description |
|---|---|
| `RUNOS_API_KEY` | Personal access token for headless auth |
| `RUNOS_ACCOUNT_ID` | Account ID (required alongside `RUNOS_API_KEY`) |
| `RUNOS_API_URL` | Override the API endpoint |
| `CONSOLE_URL` | Override the web console URL |
| `RUNOS_CLUSTER_ID` | Default cluster ID for cluster-scoped commands |
| `RUNOS_EXPECT_ENV` | Name of the environment that this shell must use. A command stops when the configuration is for another one (see below) |
| `RUNOS_CREDENTIAL_PASSPHRASE` | Keep identity service sign-in secrets in an encrypted file on a host with no OS credential store |

### Guard against the wrong environment

A script or an agent often selects an environment with its own `HOME` or `RUNOS_CONFIG_DIR`. When that step fails, the next command uses the configuration of the person, which can be production. Set `RUNOS_EXPECT_ENV` in an earlier and separate step, so that both can not fail together:

```bash
export RUNOS_EXPECT_ENV=beta
export RUNOS_CONFIG_DIR=/path/to/beta-config
```

With the variable set, a command runs only when the configuration records that its addresses are the ones of that environment. In each other case it prints the reason and stops with exit code 1, before any request and without a change of a file:

- The configuration is for another environment, there is no configuration, or it can not be read.
- An address was set by hand, or comes from `RUNOS_API_URL` or `CONSOLE_URL`. The environment is then `custom`. `RUNOS_EXPECT_ENV=custom` accepts every such address, so it does not protect against production.
- An old configuration has the name of the environment but no record of its addresses.
- The variable is empty.

`runos help`, `runos version`, `runos config get` and `runos config env` without a name always run. In a directory without a configuration, `runos config env <name>` and `runos config set` for `api-url`, `console-url` and `auth-issuer` run too. To change the environment of an existing configuration, unset the variable first.

When the variable is not set, nothing changes.

### Custom URLs

For local development or custom endpoints:

```bash
runos config set api-url http://localhost:3025
runos config set console-url http://localhost:5177
```

## Deployment

`runos deploy` dispatches on the app's deploy type:

- **CLI deploy** (`deployType: cli`): the CLI tarballs your local source (respecting `.dockerignore`), uploads it, and tracks the build/deploy job to completion.
- **VCS deploy** (`deployType: vcs`): the CLI sends `{sha, configPath}` only; the cluster pulls source from your linked GitHub/GitLab integration at the SHA, builds in-cluster, and rolls out. SHA defaults to `git rev-parse HEAD`; pass `--sha` to pin and `--allow-dirty` to waive the dirty-tree refusal. Use `--app <id> --sha <sha>` for CI mode (no local yaml on disk).

A minimal `runos.yaml`:

```yaml
app: my-app
port: 3000
requires:
    my-app-db:
        type: postgresql
        class: postgresql.c0.beff
        config:
            databaseName: myapp
            databaseUsername: myapp
        env:
            url: DATABASE_URL
```

### Environment variables

Two parallel files, both flow into the running pod via `envFrom`:

| File | Purpose | Permissions | VCS |
|------|---------|-------------|-----|
| `.runos.<cid>.<id>.env` | Sensitive credentials (Secret-backed) | 0600 | gitignored |
| `runos.<cid>.<id>.config.env` | Plain config (ConfigMap-backed; log level, feature flags, public URLs) | 0644 | committed |

App code reads them identically as `process.env.X`. A key may not appear in both files at once; the API refuses the deploy if it does.

## Apps and services as IaC

The CLI round-trips an app's full configuration (yaml, env vars, secret files, manifest overrides) and any service the app depends on between cluster and disk, so cluster state can live in version control.

```bash
# Pull cluster state to disk (writes runos.<cid>.<id>.yaml + env files + linked services)
runos apps pull <yaml>           # one app
runos apps pull --all            # every app in the cluster

# Show drift between local files and cluster
runos apps diff <yaml>           # exit 0 = in sync, exit 2 = drift, anything else = real failure

# Push local files to the cluster
runos apps sync <yaml>           # interactive; --dry-run to plan, --yes to skip prompt
```

The `runos services` triplet (`pull` / `diff` / `sync`) follows the same shape for managed services. The yaml is the source of truth for cluster id, so once committed, CI loops over yamls don't need a default cluster set or `--cid` per call.

For CI workflows, see `runos apps sync --dry-run` (drift detection) and `runos apps diff --redact-secrets` (secret-safe diff output).

## Backup files

RunOS writes etcd snapshots, and PostgreSQL and MySQL backups, into the bucket of an object storage integration of your account. An account admin can list and delete them, also after the cluster or service is gone. The commands come from the server's command list (`runos manifest update` refreshes it).

```bash
runos integrations backup-owners <integration-id>        # the clusters and services that have files
runos integrations backup-files <integration-id> --owner-kind cluster --owner-id <cluster-id>
runos integrations backup-files delete <integration-id> --owner-kind cluster --owner-id <cluster-id> --follow
runos integrations backup-files delete <integration-id> --key <key> --follow
runos integrations backup-deletions show <integration-id> <deletion-id>
```

- A list prints every key and reason in full, with each key alone on its line. A list with more pages prints the command that reads the next page, with the same filters; a body given on standard input or a pipe is written into that command.
- Every delete is a job. With `--follow` the CLI waits for the job, reads the deletion and prints each file with its outcome. The exit code is non-zero unless the delete is complete. Without `--follow` it prints the deletion id, the job id and the commands that follow the job and read the result.
- A delete cannot be undone.

### Delete a cluster or a service with its backup files

Without `--delete-backups` the backup files stay. With it, the owner is deleted first, and the files are then deleted in a second step, one delete for each backup owner. The first confirmation covers both steps.

```bash
runos clusters delete <cluster-id> --delete-backups
runos services postgresql delete <service-id> --delete-backups --follow
```

- `clusters delete` runs the second step itself and waits for each delete.
- A service delete runs the second step only with `--follow`. Without it, it deletes no backup file: follow the job with `runos follow <job-id>`, and that command prints the delete command of each backup owner. `runos follow` and `runos jobs follow` never delete a backup file.
- A service delete that needs an approval deletes no backup file, also with `--follow`. After the service is gone, find the files with `runos integrations backup-owners <integration-id>` and delete them by owner.
- The confirmation, and the refusal without a terminal, say what this call does. For a service delete with `--delete-backups` and no `--follow` they say that the call deletes no backup file and how to delete the files. The help of each delete command and of `--delete-backups` says the same.
- The exit code is non-zero when a backup delete does not complete. The owner stays deleted, and the files that remain stay listed, so you can delete them by owner. The same holds when the command is stopped between the two steps.
- With `--json`, stdout stays the one answer of the delete, and the report goes to stderr. To read the files as JSON, run the deletion read with `--json`.
- Through MCP, the backup delete tool waits for its job, and the cluster and service delete tools run the second step when they are called with `deleteBackups` and `confirm=true`. The files are then deleted permanently, and the caller must not send a backup delete again that the tool sent; the result names each one. A delete that leaves a file is a tool error that lists each file. A tool waits up to 10 minutes. If the wait of a service delete ends before its job ends, the tool deletes no backup file and says how to delete them. A service delete that needs an approval deletes no backup file: send the delete by owner after the service is gone. `jobs_follow` never deletes.

The first confirmation covers one person, one account and one API address. The CLI checks the saved sign-in before each request. When it finds that another shell changed the account, the API address or the signed-in person, it sends no further delete of backup files, also if you switch back later in the run. If a delete was not sent, the command fails, names each owner whose files stay, and names the account of the confirmation. Switch back to that sign-in, then delete the files by owner. A delete that was already sent keeps its own result, so a change after the last delete does not fail the command. The CLI does not see a change that you undo between two checks. It also stops when the kind of the sign-in changes, for example from a stored key to a person, and when another key is stored. A browser sign-in without the RunOS identity service names no person, so any new one stops the run. A sign-in that changes while the first question is open refuses the whole command.

## MCP Integration

The CLI includes a built-in [Model Context Protocol](https://modelcontextprotocol.io) server that exposes RunOS operations as tools for AI coding assistants.

Four permission levels control what operations are available:

| Level | Risk | Description |
|---|---|---|
| `read` | Low | Operations that change nothing (list clusters, apps, services) |
| `sensitive-read` | **High** | Read operations that return credentials and connection strings -- these will be visible to the AI model. Each value is hidden until the call passes `reveal=true` |
| `write` | **High** | Create, update, and delete operations that modify live infrastructure |
| `sensitive-write` | **Critical** | Credential rotation and secret management on live infrastructure |

> **Security note:** Choose the minimum permission level you need. The `sensitive-read` and above levels expose secrets to the AI assistant's context. Only use these in trusted environments.

> **Hidden by default.** A `sensitive-read` tool that returns a password, key, token or secret refuses the call and reads nothing until the assistant passes `reveal=true`. The server still checks that your credential may read the secret. `ask`, `services_valkey_data` and `services_minio_get-object` return content and need no `reveal`. `services_mysql_create-database` shows a new password, and hides the password of a user that already existed. The same commands in the terminal (`runos services postgresql admin-credentials`) are unchanged.

> **What `read` does and does not promise.** The `read` server performs no mutation, and that is the whole of the promise. It is not free of secrets. On a CLI older than manifest 45.0.0, the `grafana`, `litellm`, `langfuse`, `vector` and `clickhouse` credentials commands sit on the `read` tier and return real passwords. Manifest 45.0.0 moves those five to `sensitive-read`. Run `runos manifest update` and check `runos cli version-check` before you treat the read server as secret-free. The `prometheus`, `traefik` and `netbird-server` credentials commands stay on `read` in every version, because they return only host, port and URL fields.

### Configure for your AI assistant

```bash
# Claude Code
runos mcp configure claude

# Cursor
runos mcp configure cursor

# Gemini CLI
runos mcp configure gemini

# OpenCode
runos mcp configure opencode

# OpenAI Codex
runos mcp configure codex
```

Every target writes into the current directory, so the RunOS tools are scoped to that
project. Re-running a target is safe: `cursor` brings the project back to the state it
should be in and reports what it changed, and the other four leave a configured project
alone.

### Cursor

`runos mcp configure cursor` writes three files:

| File | What it does |
|---|---|
| `.cursor/mcp.json` | Declares the four RunOS servers as stdio servers |
| `.cursor/hooks.json` | Registers the guard as a `beforeMCPExecution` hook, at `version: 1`, with `failClosed: true` |
| `.cursor/hooks/runos-guard.sh` | Answers `ask` for the three servers that carry risk, and `allow` for everything else |

The command converges on all three every run. Delete the guard, break the hook
registration, or clone a project whose committed `.cursor/mcp.json` points at another
machine's binary, and the next run repairs it and says what it repaired. A run that finds
everything in place changes nothing and says so.

**The guard decides on the MCP server name, never on a tool list.** Tools move between
servers when their risk changes, so a tool list goes stale where a server name does not.
The script parses nothing itself: it pipes Cursor's payload to `runos mcp cursor-guard`,
which reads it with a real JSON parser. That matters because `tool_input` is written by
the model and RunOS write tools take free-form string maps, so a text scan for
`mcp_server_name` cannot tell the real top-level key from a decoy nested inside
`tool_input`.

Three outcomes:

| The payload names | The guard answers | Why |
|---|---|---|
| `runos-sensitive-read`, `runos-write` or `runos-sensitive-write` | `ask` | These change or reveal something |
| `runos`, or any server the guard does not know | `allow` | The hook fires for every MCP server in the project and must not block another tool's |
| nothing the guard can read | `ask` | A guard that cannot read its own payload has to be loud, not silent |

**A broken guard blocks, it does not allow.** Cursor lets a hook that crashes, times out
or prints invalid JSON allow the action through. The guard is registered `failClosed`, so
those cases block instead. The cost is real: while the guard is broken, every MCP call in
that project is blocked, including another tool's servers. Re-run
`runos mcp configure cursor` to restore it.

**All four servers load.** Cursor has no per-server switch in `mcp.json`. Open Customize
in the sidebar and switch off `runos-sensitive-read`, `runos-write` and
`runos-sensitive-write`, or run `runos mcp configure cursor --read-only` to declare the
read server alone. `--read-only` also removes the other three if an earlier run declared
them.

**The guard is a Cursor editor feature.** A client that does not read `.cursor/hooks.json`
runs no guard at all. `cursor-agent` 2025.09.17 is such a client: its bundle contains no
`beforeMCPExecution`, no `hooks.json` and no `mcp_server_name`. There the approvals prompt
is the only brake, and `--read-only` is the only way to keep the write servers from
loading.

**Windows.** The guard is a bash script, so `runos mcp configure cursor` refuses to run on
Windows and names the reason. `--read-only` works there, because a project that declares
only the read server needs no guard.

The command asks for a typed confirmation before it writes, having first listed what each
server can do. `--yes` skips that. `--read-only` never asks, because it declares nothing
that can change anything.

An existing `.cursor/mcp.json` or `.cursor/hooks.json` is merged, not replaced: servers
and hooks another tool put there survive. A file that does not hold a JSON object is
named in the error and left on disk, and nothing else is written either. The one
exception is the JSON literal `null`, which is read as an empty object.

The guard is appended to `beforeMCPExecution` rather than replacing it. That is safe
because Cursor documents that "all matching hooks from every source run". Cursor does
not document how it combines two hooks that return different decisions, so if you
register a second `beforeMCPExecution` hook, test the pair before relying on either.

### How tools are exposed

Tools surface to MCP clients via two paths:

1. **Manifest-driven (the default).** Most tools come from the RunOS API CLI manifest at `~/.runos/manifest.json`. Each command entry maps directly to an HTTP endpoint, so adding a new API on the server side automatically produces a new MCP tool the next time `runos manifest update` runs. Categorisation (`read` / `sensitive-read` / `write` / `sensitive-write`) is set per command via the manifest's `mcp` field.

2. **Custom handlers.** A small set of tools need orchestration that a single API call can't express -- e.g. `deploy` (tar + upload + poll), and `apps_pull` / `apps_diff` / `apps_sync` / `apps_list_previous_uploads` (which combine API calls with local filesystem work). These live in [internal/mcp/](internal/mcp/) and run as `runos` subprocesses so behaviour stays in lockstep with the CLI. To add one: register a `Tool` descriptor in `buildTools()` (or a helper called from it) and dispatch by name in `handleToolsCall()`.

If a feature can be a single endpoint, prefer adding it to the manifest. Reach for a custom handler only when the tool needs to drive multiple endpoints, touch the local filesystem, or run a long subprocess.

## Development

### Prerequisites

- Go 1.26.12+
- A RunOS account with access to a cluster

### Building

```bash
# Install the tracked git hooks (run once, right after you clone)
make hooks

# Build and install locally
make local

# Build one binary for the current platform
make build

# Run tests
make test
```

### Test hygiene

A test can never reach the real VPN daemon, the real config or the real credential store. Each
opener checks `testing.Testing()` (`internal/testguard`), so the guards cost a release binary
nothing. A `runos` that a test builds and starts has the same guards. Build it only with
`testprogram.BuildCommand`; a test fails when another test builds the program by itself. The release gate
and `make test` run the suite through `scripts/go_test.sh`, with an empty home folder, the usual umask and
without your `RUNOS_` variables.
`scripts/go_test_race.sh` runs the tests with race detection in parts, which can run beside each other. The
CI workflow runs each part in a job of its own.

The guards:

- `vpn.NewClient` with no path, or with the real socket path, dials a path that cannot exist. The
  call ends with the ordinary "not running" error. `vpn.Serve` refuses the real socket path.
- `config.HomeDir` and `config.Dir` refuse a `HOME` outside the system temp directory. Every path
  under home goes through them.
- `securestore.Open` treats the OS credential store as absent. It opens an encrypted file only
  under the temp directory.

To write a test that needs one of these:

- Daemon: start a fake on a temp socket and pass its path (`--socket`, or `vpn.NewClient(path)`).
  `newFakeDaemon` in `cmd/vpn_up_harness_test.go` does this.
- Config: call `t.Setenv("HOME", t.TempDir())` before the code under test runs.
- Credential store: pass `securestore.Options.Platform` with a fake store, or set
  `RUNOS_CREDENTIAL_PASSPHRASE` with a temp `HOME` to use the encrypted file.

The keychain tests in `internal/securestore` are the one exception. They run only with
`RUNOS_TEST_KEYCHAIN=1`, and only under a throwaway service name that starts with
`runos-cli-test-`.

### Git hooks

Run `make hooks` once per clone. It points `core.hooksPath` at the tracked
`.githooks/` directory. `.git/hooks` is not tracked, so a hook that is not
installed is a hook nobody has. The `pre-commit` hook runs the leak gate over
your staged diff and blocks a commit that would publish a credential or a new
internal identifier.

### Public repo: no credentials, no internal identifiers

This repo is public. Never commit credentials, tokens, API keys or private keys;
real account, cluster or app IDs; org or customer names; internal hostnames; or
pasted terminal output that carries a real address.

Use placeholders in examples and fixtures. For addresses, use the ranges that
exist for exactly that purpose: `192.0.2.0/24`, `198.51.100.0/24` and
`203.0.113.0/24` (RFC 5737), and `2001:db8::/32` (RFC 3849).

`scripts/leakcheck.py` enforces this. It runs in three places: the `pre-commit`
hook (staged diff only, fast), `make leakcheck` (on demand), and
`scripts/release.sh` (whole tree, and it cannot be skipped).

```bash
make leakcheck          # scan every tracked file
make leakcheck-staged   # scan only what is staged
make leakcheck-test     # test the checker itself
make leakcheck-update   # ratchet the baseline down after removing an identifier
```

It has two severities.

- **Credentials** hard fail, always. They can never be baselined.
- **Internal identifiers** are ratcheted. `scripts/leakcheck.baseline` records
  what this repo has already published, so existing work is not blocked. A NEW
  identifier fails the gate.

An internal identifier is a machine name or account id listed in
`scripts/leakcheck.config`, or any IP address literal outside the documentation,
loopback, link-local, unspecified, broadcast and well-known multicast ranges.
Addresses are allow-listed rather than deny-listed, because you cannot tell a
real address from an invented one by reading it. A project constant such as a
service CIDR is absorbed into the baseline once and never asked about again.

**Do not hand-add a line to `scripts/leakcheck.baseline` to get a commit
through.** A line in that file records a leak that already shipped, it is not a
licence to add another. Remove the identifier from the source, then run
`make leakcheck-update` so the baseline shrinks.

The pre-commit hook can be skipped in a genuine emergency with
`git commit --no-verify`, and it says so when it fires. Skipping does not get
the change released: the release gate runs the same checker over the whole tree.

The VPN daemon, what an update does to a running tunnel, and the known edge cases are in
[docs/vpn-daemon.md](docs/vpn-daemon.md).

### Project Structure

```
cli/
├── .githooks/              # Tracked git hooks (install with `make hooks`)
├── cmd/                    # Cobra command definitions
├── scripts/                # release.sh and the public-repo leak gate
├── internal/
│   ├── api/                # HTTP client for the RunOS API
│   ├── apps/               # apps pull / diff / sync (apps as IaC)
│   ├── auth/               # Sign-in + API key authentication
│   ├── cache/              # File-based TTL cache
│   ├── config/             # Configuration management
│   ├── deploy/             # Deployment pipeline (archive, upload)
│   ├── dynacmd/            # Dynamic command builder from API manifest
│   ├── git/                # Thin git wrapper for VCS-deploy SHA resolution
│   ├── jobs/               # Job polling and progress display
│   ├── manifest/           # CLI manifest loading and parsing
│   ├── mcp/                # MCP server implementation
│   ├── output/             # Response formatting (text, JSON)
│   ├── services/           # services pull / diff / sync (services as IaC)
│   └── update/             # CLI self-update mechanism
└── version/                # Version variable (set via ldflags)
```

### Releasing

1. Add a `## vX.Y.Z` section to `CHANGELOG.md` with release notes
2. Commit, tag (`git tag vX.Y.Z`), and push with `--tags`
3. CI builds all platforms, extracts the matching changelog section, and creates the GitHub release with those notes
4. If no changelog entry exists for the version, CI falls back to auto-generated notes from commits

### How Dynamic Commands Work

The CLI fetches a manifest from the API that defines available commands, their flags, and endpoint mappings. This means most commands are generated at runtime -- when the API adds new endpoints, the CLI picks them up automatically on the next `runos manifest update` (or when the cached manifest expires after 1 hour).

## License

The RunOS CLI is **source-available** under the [Elastic License 2.0](LICENSE):
the source is published for transparency and security review, not as open
source. Use is subject to the license terms. See [LICENSE](LICENSE) and
[NOTICE](NOTICE). Copyright 2026 RunOS.
