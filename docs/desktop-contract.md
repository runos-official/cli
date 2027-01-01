# What RunOS Desktop reads from the CLI

RunOS Desktop runs the `runos` binary and decodes what it prints with strict types. A key in the
wrong shape (most often `null` where Desktop reads a list) makes Desktop drop the whole answer and
show a bare menu with no error. This page is the contract. The tests in `internal/desktopcontract`,
`internal/vpn` and `cmd` (files named `desktop_contract_*_test.go`) encode the real Go output types
and fail when output leaves it. Run them alone with `make desktopcontract`.

Rules for every document below:

- No key is ever `null`. A list is `[]`, an unset text or flag is left out or empty, never `null`.
- A timestamp is RFC 3339, UTC, whole seconds, ending in `Z` (`2026-10-26T12:30:15Z`). A time that
  was never set is left out. It is never `0001-01-01T00:00:00Z`.
- `schemaVersion` is an integer.
- A new key must be added to the table in `internal/desktopcontract/tables.go` and to this page.
  A test fails until both say the same.

"Always sent" means the CLI sends the key in every reply. "Desktop" is how Desktop reads it:
`required` is a non-optional Swift property (a missing or null value fails the whole decode),
`optional` tolerates a missing key but not a wrong type, `ignored` is not decoded.

## Commands Desktop runs

| Command | Used for | Output Desktop decodes |
| --- | --- | --- |
| `runos --version` | compatibility, and the Restart VPN check | one line, the bare version |
| `runos status --json` | who is signed in | the status below |
| `runos vpn status --json` | the tunnel and its clusters | the VPN status below |
| `runos vpn up --json --no-browser`, `vpn up --non-interactive --json` | connect | sign-in events on stdout while it runs; exit code and stderr on failure |
| `runos vpn down --json`, `vpn connect <cid> --json`, `vpn disconnect <cid> --json` | tunnel changes | nothing; exit code and stderr on failure (stdout is the VPN status) |
| `runos login --json --no-browser` | sign in | sign-in events, one JSON object per line |
| `runos logout`, `runos account switch <aid> --json` | sign out, switch | nothing; exit code and stderr on failure |
| `runos update --check --json`, `runos update --json` | update | the update document below |
| `runos desktop relaunch --wait-pid <pid>` | restart after update | nothing |
| `runos user accounts --json` | account list | `{"accounts":[{aid, accountRole, isDefault, name?, companyName?}]}` |
| `runos nodes list --cid <cid> -j` | connection test | `{"nodes":[{name?, hostname?, vpnIp?}]}` |
| `sudo runos vpn install`, `sudo runos vpn restart` | run by Desktop as root | text only; stderr on failure |

`user accounts` and `nodes list` are generated from the API manifest and pass the server's reply
through, so the CLI cannot pin them. Desktop reads `accounts` and `nodes` as non-optional lists, so
the server must send `[]` and never `null`. Desktop ignores a failure of `user accounts` and shows an
error for `nodes list`.

## Version

`runos --version` prints the bare version and a newline: `1.22.2`, `1.23.0-rc.1` or
`dev-2026-10-26T12:00:00Z`. Desktop treats `dev` and `dev-...` as a development build, refuses a
version below its floor, and cannot identify anything that is not `MAJOR.MINOR.PATCH` with an
optional `-prerelease`. The VPN service reports the same string as `version` in `vpn status`
because it is started with the CLI's own `version.Version`. Desktop offers Restart VPN when the two
strings differ, so a restart (a new service process from the new binary) makes them equal.

## `runos status --json`

| Key | Type | Always sent | Desktop |
| --- | --- | --- | --- |
| `schemaVersion` | int | yes | optional |
| `authenticated` | bool | yes | required |
| `accountId` | string | no | optional |
| `companyName` | string | no | optional |
| `website` | string | no | ignored |
| `vpnAccountId` | string | no | optional |
| `vpnAccountMismatch` | bool | no | optional |
| `vpnRunning` | bool | no | optional |
| `authError` | string | no | optional |
| `authErrorKind` | string (`network` or `rejected`) | no | optional |
| `authErrorDetail` | string | no | ignored |
| `sessionExpired` | bool | no | optional |
| `sessionExpiresAt` | time | no | ignored |
| `authMethod` | string | no | ignored |
| `credentialType` | string (always `"unknown"` today; only for a secret-sourced credential, env or stored) | no | ignored |
| `signedInAt` | string | no | ignored |
| `environment` | string | no | ignored |
| `apiUrl` | string | no | ignored |
| `consoleUrl` | string | no | ignored |
| `defaultClusterId` | string | no | ignored |
| `defaultClusterName` | string | no | ignored |
| `defaultClusterMissing` | bool | no | ignored |

## `runos vpn status --json`

The same document is printed by `vpn up`, `down`, `connect`, `disconnect` and `forget-key` with
`--json`. When the daemon answers without a status the CLI prints a status with `running` false, never
`null`.

| Key | Type | Always sent | Desktop |
| --- | --- | --- | --- |
| `schemaVersion` | int | yes | optional |
| `running` | bool | yes | required |
| `interface` | string | no | optional |
| `address` | string | no | optional |
| `deviceId` | string | no | ignored |
| `accountId` | string | no | optional |
| `session` | object | yes | required |
| `session.present` | bool | yes | required |
| `session.expiresAt` | time | no | optional |
| `session.loginRequired` | bool | yes | required |
| `dns` | object | yes | optional |
| `dns.available` | bool | yes | required |
| `dns.mode` | string | yes | optional |
| `dns.error` | string | yes | optional |
| `dns.pending` | bool | no | ignored |
| `clusters` | list of objects, `[]` when none | yes | required |
| `clusters[].cid` | string | yes | required |
| `clusters[].name` | string | yes | required |
| `clusters[].connected` | bool | yes | required |
| `clusters[].reachable` | bool | yes | required |
| `clusters[].reason` | string | no | optional |
| `clusters[].endpoint` | string | no | optional |
| `clusters[].allowedIps` | list of strings, `[]` when none | yes | ignored |
| `clusters[].resolver` | string | no | optional |
| `clusters[].zones` | list of strings, `[]` when none | yes | optional |
| `clusters[].peeredWith` | list of strings, `[]` when none | yes | required |
| `clusters[].peerUp` | bool | yes | required |
| `clusters[].lastHandshake` | time | no | optional |
| `clusters[].rxBytes` | int | yes | optional |
| `clusters[].txBytes` | int | yes | optional |
| `revision` | string | no | ignored |
| `lastPollAt` | time | no | ignored |
| `lastPollError` | string | no | optional |
| `lastApplyError` | string | no | ignored |
| `version` | string | yes | optional |

`dns.mode` is free text for display. Values in use: `store` and `native` (macOS: private DNS in place
through the dynamic store, or only through resolver files; Windows also says `native`), `local-proxy`
(Linux) and `unavailable`. Desktop must not branch on it.

An older service may omit `schemaVersion` (before 1), `dns` (before 2) or a cluster's lists. The CLI
reads those replies and prints the table above anyway: a missing list becomes `[]`.

## `runos update --check --json` and `runos update --json`

| Key | Type | Always sent | Desktop |
| --- | --- | --- | --- |
| `schemaVersion` | int | yes | required |
| `cli` | object | yes | required |
| `cli.updated` | bool | yes | required |
| `cli.updateAvailable` | bool | yes | optional |
| `cli.currentVersion` | string | no | optional |
| `cli.version` | string | no | optional |
| `cli.message` | string | no | optional |
| `cli.force` | bool | no | ignored |
| `cli.previousVersion` | string | no | ignored |
| `cli.newVersion` | string | no | ignored |
| `desktop` | object | no | optional |
| `desktop.updated` | bool | yes | required |
| `desktop.updateAvailable` | bool | yes | optional |
| `desktop.currentVersion` | string | no | optional |
| `desktop.version` | string | no | optional |
| `desktop.message` | string | no | optional |

`cli.force`, `cli.previousVersion` and `cli.newVersion` are sent only by `runos update --force`. `force` is
`true`, `previousVersion` is the build that was running, and `newVersion` is the published release it
was (or, with `--check`, would be) replaced by. An ordinary update never sends them.

`desktop.*` is always sent when `desktop` is present. `desktop` is absent when Desktop is not installed.

## Sign-in events (`runos login --json`, `runos vpn up --json`)

One JSON object per line on stdout, flushed as it happens. Desktop ignores an `event` it does not
know. Known events: `browser_sign_in` (`url`), `device_code` (`deviceId`, `url`), `browser_opened` (`browserOpened`), `pending`,
`authorized`, `notice` (`reason`, `message`), `error` (`reason`, `message`).

Reasons Desktop may see: a `notice` with `reason` `identity_service_enabled` (the stored sign-in address was empty and the CLI filled it in, so this sign-in goes through the RunOS identity service), a `notice` with `reason` `environment_retired` (the stored environment no
longer exists, so the CLI moved to the default one and ended the old sign-in; sign in again), an
`error` with `reason` `identity_service_unknown` (the CLI knows no identity service for this
environment, so it can not sign in), an `error` with `reason` `identity_service_unavailable` (the
identity service did not answer its discovery document, so no sign-in started, also when a sign-in
already exists, and that sign-in stays as it is), an
`error` with `reason` `different_person` (another person approved than the one who is signed in, and
nothing changed; `runos vpn up` always refuses this, and `runos login --json` refuses it unless the
CLI used a typed code and the recorded sign-in is over, which is when `runos status` reports signed out; the `message` names both persons and
says to run `runos logout`), an `error` with `reason` `sign_in_changed` (another command
changed the sign-in while this one waited for the approval; this command changed nothing; run it
again), an `error` with `reason` `cancelled` (the command got `SIGTERM`, `Ctrl-C` or a closed
terminal after the approval and before it saved the sign-in; nothing changed, and when the credential
store refused to take the earlier credential back, the `message` says so), and an
`error` with `reason` `update_required` (RunOS refused this CLI version; run `runos update`). Every
other command that RunOS refuses for the same cause exits 1 with `Error: ` and the same sentence on
stderr, and in `--json` mode prints the JSON error with `code` `cli.update_required`.

`runos account switch` prints no events. When it refuses the person who approved, stderr says why:
the cause is `different_person`, as above, or `not_a_member` (that person is not a member of the
account that the command asked for). Nothing changed in both cases.

With a browser on the same computer, the CLI can send `browser_sign_in` with the approval address.
The next event is `browser_opened`. A late failure of the browser opener sends a second
`browser_opened` with `false`. The CLI waits for the browser to return, so this sign-in has
no `pending` or `device_code` events. It ends with `authorized` or `error`.
Desktop uses `--no-browser` for login and VPN sign-in, so those commands still send `device_code`.
A denial sends `access_denied` and a timeout sends `expired_token` as the reason of `error`.

In `device_code`, `deviceId` is the code that the person types on the approval page, and `url` is the
address of that page. When the sign-in service announces the new ways to sign in, `url` holds no code.
When it does not, `url` holds the code. Desktop shows the code in both cases and asks the person to
type it.

| Key | Type | Always sent | Desktop |
| --- | --- | --- | --- |
| `event` | string | yes | required |
| `deviceId` | string | no | optional |
| `url` | string | no | optional |
| `browserOpened` | bool | no | optional |
| `reason` | string | no | optional |
| `message` | string | no | optional |

## When a command fails

- Exit code is 1. No command here sets another code.
- stdout holds only sign-in events (for `login` and `vpn up`), or nothing.
- stderr holds `Error: ` and the message. Desktop shows it. It has no colour codes or control
  characters, no leading or trailing blank space, and is at most 300 characters or lines of at most
  120. `vpn up` adds a second paragraph that starts `Stuck? 'runos vpn diagnose'`; Desktop skips it
  and shows the last line before it.
- A missing VPN service reads `the RunOS VPN service is not running (<socket path>). Run 'sudo runos
  vpn install' first.` Desktop 0.4.7 and later recognise it by the words `VPN service is not running (`.
  An older Desktop takes the socket path or the words `vpn install` anywhere in the text, so it can take
  other errors for a missing service. This repo pins the wording; it does not change Desktop.
- A service that is installed and does not answer reads `the RunOS VPN service is installed but does not
  answer (<socket path>).` and then names `runos vpn restart`. It never has the words of the missing
  service, because a restart is the repair. On a Mac a service that launchd has not loaded counts as
  missing: only an install loads it.
- `runos vpn restart` ends when the service runs again, normally within seconds. When the service does
  not come back it fails after about 45 seconds, and later when the service manager is slow too.
