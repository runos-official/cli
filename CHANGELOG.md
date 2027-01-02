# Changelog

## Unreleased

## v1.29.0

### Added

- `runos account add` and `runos account switch` take `--no-browser`, like `runos login` and `runos vpn up`. The CLI then opens no browser and prints the address and the code, so you can open the address on any computer.

### Changed

- `runos login`, `runos account add` and `runos account switch` ask before another person replaces the sign-in on this computer. The default is No, and then nothing changes. With `--json`, or without a terminal, they do not ask: they refuse, and `--json` reports the reason `different_person`. A script that signs in as another person must run `runos logout` first. For a sign-in with a typed code, when the earlier sign-in is already over, which is when `runos status` says that you are not logged in, a script can replace it.
- After a sign-in, the CLI names the person by name and email when the sign-in service sends them, and by the person id when it does not. It names the account by its name and id. `runos vpn up`, which still refuses another person, names both persons.
- When the sign-in service offers one-click approval, `runos login`, `runos vpn up`, `runos account add` and `runos account switch` open the browser on your computer. Click Approve to sign in. The browser then shows a RunOS page that tells you to go back to your terminal. While you wait or when the wait ends, type `c` and press Enter to switch to a code. Use `--no-browser` to start with a code. The address for the code holds no code. Older services still give the CLI the complete link.
- For one-click approval, `runos login --json` and `runos vpn up --json` send `browser_sign_in` with the approval address. With `--no-browser` they keep the existing events.
- The CLI asks the sign-in service what it offers before every browser sign-in, also when you are already signed in. When the service does not answer, the command stops and your sign-in stays as it is.
- The terminal and the recovery steps for agents now say to type the code on the page. They no longer say to compare it.

### Fixed

- A sign-in that fails no longer prints the list of flags of `runos login` after the error.
- The CLI now ends a new sign-in that it does not keep. Before, the sign-in stayed valid on the server when the CLI could not read who had signed in, or when the answer of the sign-in service was not complete.
- `Ctrl-C`, `SIGTERM` or a closed terminal between your approval and the saved sign-in now ends the new sign-in. The command exits 1 and your earlier sign-in stays as it is. When the CLI cannot end the new sign-in, the error says so.
- A sign-in no longer overwrites a sign-in that another command changed while it waited for your approval: another sign-in, or `runos logout`. The command changes nothing and says to run it again, and `--json` reports the reason `sign_in_changed`. So of two sign-ins that run at the same time on one computer, the second one to be approved is refused.
- A sign-in that could not write the new credential to the credential store of your system now restores your earlier one also when the failed write changed the store. Before, your earlier sign-in could stop working. When the store refuses the restore, the error says so.

## v1.28.1

### Fixed

- `runos vpn restart` now ends only when the VPN service runs again, and fails with the reason when it does not come back within 45 seconds. Before, it reported success at once, also while the service was not back yet.
- When the VPN service is installed but does not answer, the commands and `runos vpn diagnose` name `runos vpn restart`. Before, they told you to install it.

## v1.28.0

### Added

- `RUNOS_EXPECT_ENV` names the environment that a script or an agent must use. When the CLI is configured for another one, or not at all, the command stops with exit code 1 before any request. Nothing changes when the variable is not set.
- `runos access grants list` takes `--action` and `--reaches`. Together they list the grants that may give an action on a scope, for example Kubernetes access on one cluster: `--action 'k8s.*' --reaches cluster/<id>`. The list holds candidates: a grant can have ended, or have a condition.
- `runos deploy --follow` with an Account API Key or a Personal Access Token now says why the deploy failed, when the server names the reason, and warns before the build which custom domains a deploy from a repository removes, in GitHub Actions also as an annotation. For another failure it names the job to open in the Console. `--json` has the same in `failure` and `removesDomains`. When the deploy fails, `removesDomains` is what it planned to remove: the domains can still be there. It needs an API that sends these fields; with an older one the CLI only names the job.

### Changed

- `runos account switch` and `runos account add` sign in through the RunOS identity service, like `runos login`. A switch to an account that you are a member of needs no browser. When the person who approves is not a member of the account that you asked for, nothing changes.
- `runos account leave` keeps you signed in when you leave the active account. It goes on with your default account, or with no account when you have none.
- `runos status` says that it could not reach the sign-in service when the network or the service is the reason, and no longer that you are not logged in. RunOS Desktop then does not ask you to sign in again.
- `runos run` no longer ends with exit code 0 when the run failed and the server recorded no exit code of its command, for example because the image build failed. It now ends with 1 and says that the command did not start or that its exit code is not known. Before, a CI step could pass for a run that never happened. The exit code of a command that failed is still passed on, now also when the job was cancelled after it. With `--json`, `exitCode` is `null` when it is not known; before, it was 0.
- `runos apps pull` now ends with exit code 1 when something that you asked for is missing: an app that the server refused, a secret file, an override, the file of a linked service, or the source with `--code`. It still writes everything else, and names what is missing. Before, it printed a warning and ended with 0. With `--json` the list `skipped` names each missing part, now also when the CLI could not load its command list for the linked services. The MCP tool `apps_pull` returns such a pull as an error with the same summary. `--no-services` leaves the linked services out.
- MCP tools that return a password, key, token or app secret now hide it by default. The tool reads nothing and says how to ask; pass `reveal=true` to get the value. The right to read secrets is still needed. The same commands in the terminal, and their `--json` output, are unchanged.
- The MCP tool `services_mysql_create-database` shows a password that it just made, and hides the password of a user that already existed, unless the call passes `reveal=true`. With an API that does not say which password it is, the password is hidden; read it with `services_mysql_user-credentials`.
- The CLI builds with Go 1.26.12 and newer versions of two packages.

### Removed

- The old browser sign-in is gone. `runos login` signs in only through the RunOS identity service. When the CLI still holds a sign-in of an older version, it says "Run runos login to sign in again." Sign in once and everything else stays as it is. `RUNOS_API_KEY` and `runos login --api-key` are not changed.
- `runos login preauth` is gone, and `runos config set auth-issuer` no longer takes `firebase`.

### Fixed

- The guard that Cursor starts before every MCP call no longer loads the command list. It sends no request and writes no file, so it answers faster.
- Stability improvements for `runos apps pull --code`. It puts the code only into the project folder: the git repository, the folder where you start the command, or the folder that holds the folder of the app. For a folder further up, start the command there. It does not unpack into the home folder. The output names the folder, with `--json` in `folder`. A link in the place of a pulled file becomes a plain file. The files that RunOS makes for your apps and services, such as `runos.yaml`, are never taken from the archive. Code with such a name in other capitals, for example a folder `Overrides`, is left out too: the pull names it and exits 1.
- `runos apps pull` without `--code` stops when `sourceDir` leads out of the project folder. For an app that is built from a repository it leaves the line out and says so.
- On Windows, the CLI could fail to save its settings with "Access is denied" when another program read the file at that moment. It now tries again for up to two seconds.
- `runos account forget` of the active account also ends the sign-in. Before, it removed only the record of it.
- `runos account switch` and `runos account add` name the person who signed in.
- An answer without a token no longer replaces the stored sign-in. Before, one such answer could sign you out.
- `runos vpn status` after a sign-in now says to run `runos vpn up`. Before, it said to sign in again first.
- A refusal by the server of `runos deploy`, `runos run`, `runos apps build` and the reads that they make now shows the message, the HTTP status and the code. Before, it printed the raw JSON answer. `--json` is unchanged, except when `runos run` is refused with a 409: there it now has the message and the fields of the server, such as `inFlightJobId`, and no longer the JSON inside a text.
- The help of a flag that takes a list of objects, such as `--hosts` and `--zones` of `runos clusters dns-apply`, now shows a value that works, and says that `'[]'` is the empty list. The refusal of `key=value` for such a flag names the fields of that list. Before, it showed the fields of a port mapping for every flag.
- The installer for Linux and macOS now stops when the GitHub CLI (`gh`) is present and does not confirm the signature of the release. Before, it stopped only for some of the answers of `gh`, and installed with a warning after "no attestations found" or a signature of another repository. It still goes on with a warning when the check could not run: `gh` absent, too old or not signed in, no network, a rate limit, or a server error.
- The installer for Windows now asks `gh` for the signature too, by the same rule. Before, it compared only the digest and did not say so.
- Both installers now say "Verified digest" after they compared only the digest. A full disk no longer leaves a broken `runos`, no digest is taken over plain HTTP, and an installer script that arrives cut off ends with an error.
- Both installers now name the cause when a download fails. They say that a version waits for verification only when the registry does not have it. Before, they said that without a network too. A download that gets no answer, or that stops halfway, now ends with an error and no longer waits for ever.
- The Windows installer no longer closes the PowerShell window when it stops, so the reason can be read. It replaces a `runos.exe` that is running, puts the old one back when the new one cannot take its place, and also installs `wintun.dll`, which the VPN needs. When it is run as a file, a malformed release now ends with exit code 1, before it was 2.
- `runos clusters kubeconfig`, which v1.27.0 removed, now says that the command was removed and names `runos kube access`. Before, a CLI with the current command list printed only `unknown command`. The exit code is still 1.
- The warning about an API URL without https, and the refusal of such a URL, no longer print a credential that the URL holds as user information, in its query or in its fragment. They show the scheme and the host.
- An upload that fails or that the CLI refuses, in `runos services harbor build-image` and `runos deploy`, no longer prints the signed upload URL.
- `runos deploy` with a `runos.yaml` that has `deployType: vcs` and no `id:` now refuses before any request and says that a VCS deploy needs the app id. Before, it sent a request with an empty app id and printed the server's 404.
- `runos deploy --dry-run` on an app id that does not exist now says so. Before, it blamed only the version of the server.
- `runos kube access` now quotes a context name with a space, or another character that a shell reads, in the kubectl command that it suggests.
- `runos whoami` with a secret credential no longer says that the server was not reached when the server answered with a 5xx. The note names the HTTP status, and `--json` adds `server_status`. `verified_reason` stays `unreachable` and the exit code stays 0.
- `runos status` with `RUNOS_API_KEY` set now names that variable as the source of the credential and says how to stop using it. Before, it called the credential stored and pointed at `runos logout`, which does not clear the variable.
- `runos apps diff`, `runos apps sync` and `runos deploy` no longer count `websiteId` and `websiteDomain` of a linked Umami as a difference when `runos.yaml` does not name them. RunOS writes these two itself, and a deploy keeps them. Before, `apps diff` ended with exit code 2 right after a good deploy, and the next `runos deploy` stopped with `upstream drift detected`. A value that `runos.yaml` names is still compared.
- After a first deploy whose upload or build failed, the next `runos deploy` of the same `runos.yaml` now works. Before, it stopped with "upstream drift detected", because the server had chosen a resource class or a cluster domain that the file does not name. The deploy keeps what the server chose, and names it. It still stops when the file and the server state different values.
- `runos deploy` no longer changes `runos.yaml` or your env files before the server accepts the deploy, so a refused deploy leaves them as they were. A plain env var that the server still holds, under a name that a `requires` entry now injects, no longer comes back into your plain env file, where it made the deploy fail. The help says which local files an accepted deploy writes.
- `runos update` now takes the account from `RUNOS_ACCOUNT_ID` too, as every other command does. Before, `runos update --check` with `RUNOS_API_KEY` failed with `no account ID configured`.
- `runos update --check` now prints the latest version when an update is available. `--json` is unchanged.
- `runos apps pull --code-version` for one app now exits 1 when it delivers no source, for example because the version does not exist or the download fails. Before, it exited 0. The JSON document is unchanged and names the reason in `skipped`.
- When the CLI could not load its command list, an unknown command or flag now gives that as the cause, with the answer of the server, for example a 403 that names the missing permission. Before, it called the list out of date, or the API unreachable.
- A command no longer goes missing when the server lists it after a command below it, and a command whose definition does not fit the CLI now fails alone. Before, it stopped every command.
- The commands that need an extra confirmation no longer say that a security key is needed, because the rules of the account decide that. The confirmation page names what it asks for.
- The confirmation of a revoke or a delete no longer repeats a RunOS secret that was given in place of the public id. It asks for the id.
- `runos config env` no longer brings back an earlier sign-in when another command signs in at the same moment.
- The guard that keeps a credential out of the output of the key commands now also covers a field with an empty name.
- A refused credential that expired now shows when it expired.
- `runos access explain` now says when a denial is conditional, because the server decided without the full context of a real request. Before, only `--json` showed it.
- The source archive of `runos deploy` and of an image build no longer records the user name, the group name and the ids of the machine that made it.
- The help of `runos login` now names `RUNOS_ACCOUNT_ID` as the way to address another account for one command. Before, it named a flag that the other commands do not have.
- `runos update` now installs only an archive whose digest is in the RunOS registry, as the installer does. It installs nothing when the registry (`runoscdn.com`) does not answer or does not know the version yet. Before, it compared the archive only with a checksum file of the same GitHub release.
- The refusal of an API URL no longer prints its path, because a path can hold a credential too.
- An MCP tool now refuses a call whose id is missing, null, empty or a list. Before, it sent the request to a wrong address, for example a delete with an empty last part.
- A running MCP server now refuses every call after the saved sign-in changed to another API address, and asks for a restart. Before, most tools sent the new credential to the old API, and `deploy`, `run`, `jobs_follow` and the pull, diff and sync tools acted in the new environment.
- The refusal of a wrong `cid` by an MCP tool that reads a YAML file now says that the file names the cluster. Before, it promised the default cluster.
- The MCP delete tools now say that only a backup delete that the tool sent must not be sent again.
- An MCP delete with `deleteBackups` starts no further delete after its wait of 10 minutes, and names the owners whose files stay.
- `runos deploy` no longer writes over an env file that you change while the deploy waits at its question or prepares. It keeps your version and says so. The help now also says that an accepted deploy writes `runos.yaml` again, without its comments and in its own key order.
- A RunOS secret that is given in place of an id is now refused by every command that the server lists, also with `--yes`, and by every MCP tool that the server lists. Before, it went into the address of the request, and an error about a flag with another value printed it.
- No output or error of the CLI shows a user name or password that is part of the API URL or the Console URL, also when `runos config set` refuses the value. The CLI no longer sends that part with a request.
- A change that the server accepts with an empty answer, such as `runos clusters delete`, now says on stderr that it succeeded and names its target. Stdout, `--json` and the exit code are unchanged.
- The maintenance view shows a node without a name by its node id. Before, it showed `(not reported)`.
- The confirmation of a storage eviction by node id now says when the storage has no name for that node, because the server refuses such an eviction.
- `runos procedures` now says that the server does not offer Procedures when it answers with a bare 404.
- A command of a module that is not enabled now names that module also when an id is given. Before, it was an unknown command.
- A boolean flag with its value after a space, such as `--vm-host false`, is now refused with the right spelling, `--vm-host=false`, where `false` cannot be an argument: the flag always needs a value, or the command has no free place. Before, the flag was set to true and `false` was taken as an argument.
- The maintenance view no longer loses every cluster when the server sends an empty entry in its cluster list, or no list.
- A key command that the server refuses until a person confirms it now prints that refusal at once when the CLI uses an API key or an access token. Before, it asked for a confirmation in the browser and waited up to five minutes.
- A list whose page is empty but names a next page now says that more pages exist. Before, it said `No items found`.
- `runos deploy --dry-run` now lists an empty `secretFiles` list under what the request sets, as a clear, and not under the detected changes. The heading says that the request carries these fields, because they can also come from an env file or `--build-arg`. `--json` is unchanged.
- When the server refuses the sign-in, the CLI and its MCP server now ask for a newer command list once in ten minutes. A new sign-in or another credential asks at once. Before, every command and every MCP tool call asked again.
- After a switch of the environment or the API address, the next command now uses the command list of that server. Before, the list of the other server stayed for up to an hour.
- `runos deploy` now says what stays on the server when the archive cannot be made or uploaded: the deploy job, with the command that cancels it, and a new app, with the command that deletes it. The exit code is still 1.
- `runos shell` and `runos vms ssh` now refuse a session address without encryption, unless it is on this machine, before they send the session pass.
- `runos account switch` now uses a sign-in through the RunOS identity service when the person is a member of the account. Before, it opened the older browser sign-in.
- A delete that also deletes backup files now stops when another person signs in to the same account while it runs, and names the files that stay. Before, the rest of the deletes went out in the name of that person. It stops for another key or another kind of sign-in too. A destructive command that asks a question sends nothing when the sign-in changes before the answer.
- `runos account account-api-keys list` and `runos account personal-access-tokens list` now show the public id, the type and the custodial account of each credential in columns of their own. Before, they stood in one cell that was cut. `--json` is unchanged.
- `runos agents list` shows a node without a name by its node id, as the maintenance view does.
- A refused API key or token now gets the advice that fits. With an API that gives each refusal a code, the CLI goes by that code: revoked, expired, not accepted, not received, or a command that needs a person to sign in. For a credential that was not accepted, it says to check it with another command before you replace it. The first line of the message and the exit code are unchanged.
- With `--json`, a refused sign-in, API key or token (401) now keeps the fields of the server: `statusCode`, and `code`, `reason` and the time when the server sends them. An ended session also gets `recovery`. The text in `error` changes: it is now the short sentence of the server, such as `Invalid token`. Before, it was the whole advice for a person, on several lines, and there was no other field. The exit code is unchanged.
- `runos deploy` now keeps what you save in `runos.yaml` while it runs, with its comments. It uses the values from before that change and says so. It does not write the app id into the changed file, which can be for another app by then: it prints the id and says where it belongs. Before, it wrote the file again with the old values.
- The MCP tool `deploy` with `dry_run` now returns the decision of the server as JSON in a text block of its own. A notice of the CLI, or the warning about an outdated `runos`, comes in another block. Before, all stood in one block that no JSON reader accepts.
- `runos account list` keeps every known account when the server says that it does not send the account list. Before, an empty answer of that kind would have removed them from the list.
- When the server refuses the archive of `runos deploy` and repeats the upload address or token in its answer, the CLI now prints `<redacted>` there. The code and the other fields stay.
- The session token of the VPN service counts as a secret now: a command that takes an id refuses it, and a diagnostic report hides all of it.
- After an older `runos` with the same home directory wrote its own command list, the next command and a new MCP server fetch the list of the account again. Before, they could show commands of a module that the account has not switched on, until the next change of the list.
- `runos services <type> add --file` accepts a `nodeAffinityTags:` line without a value: the service gets no pin, as with `runos services sync`. Before, the API refused it with a 400.
- `runos update` now checks the signature of the release as the installers do. When the GitHub CLI (`gh`) is present it must confirm that the release workflow of RunOS built the archive. If it does not, nothing is installed and the exit code is 1. When `gh` is absent, too old, not signed in or has no network, the CLI warns and goes on: the digest is checked in every case.
- `runos deploy` now treats a `runos.yaml` that says nothing about domains the same way for an upload and for a deploy from a repository: the custom domains of the app stay, and the CLI no longer warns about them. An empty list, `domains: []` at a port, removes the domains of that port only. With an older server an upload still removes every domain that `runos.yaml` does not name, and the CLI still names them first. A domain name in `runos.yaml` with capital letters or a dot at the end no longer gives a false removal warning.
- `runos deploy` of an upload no longer stops with `upstream drift detected` because of custom domains that `runos.yaml` does not mention, when the server keeps them. An empty list, `domains: []`, no longer needs `--force` either: the CLI names the domains of that port only, and asks. In CI, and with `--yes`, nobody is asked, so the deploy stops there; see below. All other drift still stops the deploy, and so does an older server.
- `runos apps diff` now names such domains as `custom domains that stay, not in runos.yaml`, and no longer reports them as drift, so it exits 0 when nothing else differs.
- `runos deploy` with a `runos.yaml` now stops when it cannot read which custom domains the app has, because it cannot say then which ones the deploy removes. Before, it printed a warning and went on. This holds in CI and with `--yes` too. It tries the read three times first, so a short fault of the server costs a few seconds. `--force` still goes on, and so does a `runos.yaml` that says nothing about domains when the server reports that it keeps them.
- `runos deploy` of an app that was uploaded before now prints the reason when it cannot check for newer uploads and stops. Before, the last line said that the deploy goes on, and the command ended with exit code 1.
- `runos deploy`, `runos apps diff` and `runos apps pull` no longer count a line in `runos.yaml` as a difference when it means the same as no line, for example `enableCloudflareProxy: false` or `nodeAffinityTags: []`. Before, such a line was shown as a change. For an app without a named resource class it could stop the deploy with `upstream drift detected`. An empty value that changes something, or that the server refuses, is still shown. `runos apps pull` still asks for `--force` before it takes out `secretFiles: []`, `domains: []` or `domain: []`, because these remove everything on each deploy, and it now names the line.
- `runos deploy` with a `runos.yaml` now names each node tag that it removes from the app, and asks, as it does for a custom domain. A tag goes when `nodeAffinityTags` in `runos.yaml` does not list it, for example because somebody added it on the server. When `runos.yaml` has no such line, a deploy from a repository names all tags and asks too, and an upload still stops with `upstream drift detected`. In CI, and with `--yes` or `--force`, nobody is asked: the CLI shows the warning, and the deploy removes the tag, except in the case of the next line. A dry run names the tags and does not ask. Before, a deploy from a repository removed such tags without a warning, and so did an upload when only tags at the end of the list were missing. For any other missing or replaced tag, an upload stopped with `upstream drift detected`, in CI and with `--yes` too. A missing tag alone no longer stops it. When the CLI cannot read the tags of the app, it stops, and `--force` goes on. `nodeAffinityTags: []` now reaches the server as an empty list, and `runos apps pull` asks for `--force` before it takes that line out.
- `runos deploy` with a `runos.yaml` now stops, before it sends anything, when an empty list removes custom domains or node tags and nobody can be asked: in CI, and with `--yes`. This is so when the app or a port of it has no custom domain afterwards, when the app has no node tag afterwards, and when an entry of the list has no value, for example `[gpu, ]`. A template writes such lists when a variable is empty. The message names what would go. `--force` deploys and removes it. In a terminal without `--yes` the CLI asks. A list that is only shorter works as before. For a deploy from a repository the CLI checks the `runos.yaml` in the directory.
- `runos apps pull` now asks for `--force` too when `runos.yaml` has `secretFiles: []`, `domains: []` at a port or `nodeAffinityTags: []` and the server has entries there, and names the line. With `--json` the lines are in `removeAllLists` of the entry in `drifted`. Before, it wrote the entries of the server over that line without asking.
- `runos deploy` and `runos apps diff` no longer treat the node tags of an app as a difference when `runos.yaml` has no `nodeAffinityTags` line and the server reports that a deploy keeps them. `runos apps diff` names them as `node tags that stay, not in runos.yaml`. `runos apps sync` still removes them. With an older server nothing changes.
- `runos deploy --force` no longer says that the server keeps `nodeAffinityTags` and `deploymentStrategy` when `runos.yaml` has no line for them. The server clears them, and the CLI now says so.
- `runos deploy` now says that the deploy was cancelled and that nothing changed after you answer `n`. Before, it ended with exit code 1 and no message. The exit code is still 1.
- `runos config get` now says on stderr which variables of the shell override the saved config, for example `RUNOS_ACCOUNT_ID`, and that `RUNOS_API_KEY` is set. It never prints the key. Stdout and `--json` are unchanged. Before, it named another account than `runos whoami` and did not say why.
- A follow of a job, for example `runos deploy --follow`, now renews the sign-in when it runs out before the job ends. When it cannot, it says that the job goes on and names `runos jobs show <id>`, and the exit code stays non-zero. Before, it stopped with the raw 401 of the server.
- A refusal that tells you to set an input, such as `acceptControlPlaneOutage=true`, now names the flag to type, `--accept-control-plane-outage`. `--json` and the MCP tools keep the message of the server.
- `runos account switch` and `runos account add` now refuse a browser sign-in when the API and the Console of the profile belong to different environments, as `runos login` does. Before, they sent you to the Console of the other environment with a code it does not know.
- `runos config set api-url` and `runos config set console-url` now print the address that the new one replaces. When `RUNOS_API_URL` or `CONSOLE_URL` is set, they say that commands in this shell still use that address.
- `runos login` now changes nothing when the list of RunOS environments gives a sign-in issuer of another environment than its addresses. Before, it refused the sign-in, but it had already saved the wrong issuer, or had ended the sign-in of the old beta environment.
- The text output of `runos services wireguard stats` now says whether the VPN interface on the server is up, down or not known. Before, it showed the same empty list for a VPN that nobody uses and for one that is down. A server that does not send the state gives the list as before. `--json` is unchanged.
- The logs commands of apps and services show a notice of the server, for example that no pod was found, once and as a notice. `--follow` no longer prints the same notice every two seconds: it prints it again only after something else, and goes on with the lines when a pod appears. In text mode an answer that holds only a notice now goes to stderr, before it went to stdout. The exit code is unchanged. With `--json`, an answer that holds only a notice is `{"diagnostic": "...", "entries": [], "logs": []}`: `entries` no longer holds an entry with the container `<diagnostic>`.
- Log lines are shown as plain text in a terminal: of apps, services, builds, jobs and nodes, and in the values and errors that a command prints. Colours, tabs and newlines stay, and other control characters are written out, for example as `\r`. Output to a file or a pipe, and `--json`, is unchanged.

## v1.27.0

### Changed

- `runos kube access` now suggests a namespaced kubectl command (`get pods --namespace <namespace>`) and not `get namespaces`, which a personal credential cannot read. Its help and its output say that access covers the namespaces labelled `runos.com/roid-access=true` and not cluster-scoped reads such as listing nodes or namespaces. The `runos kube` help says that RunOS no longer hands out the cluster admin kubeconfig.
### Removed

- `runos clusters kubeconfig` and its MCP tool are gone, because RunOS no longer hands out a cluster's admin kubeconfig. Use `runos kube access` for a personal, short-lived credential. A CLI that still has the old command in its cached manifest gets the server's refusal when it runs it. A CLI that loads the new manifest reports `unknown command`.
### Fixed

- When CLI commands overlap, they can share the refresh result for the same RunOS sign-in while the new access token is valid.
- Fresh CLI processes reuse a valid RunOS sign-in token from the protected credential store. With a fresh token, `runos status` checks the configured API without refreshing the token.
- Concurrent CLI commands now read the latest encrypted credentials before refreshing. The CLI checks the session lock and tests a staged encrypted write before opening browser sign-in or spending a refresh token. The file keeps its passphrase after sign-out. If local cleanup fails, the CLI keeps the sign-in record so you can retry with `runos logout`.
- Signing in again or leaving a retired environment revokes the previous sign-in and preserves credentials written by a newer sign-in. The CLI keeps settings you save during browser approval and limits how long it waits for retired sign-in cleanup.
- Changing a setting while another CLI finishes signing in preserves the new sign-in and applies the setting. Login uses one deadline to identify and clean up a retired environment. If the catalog times out before retirement is confirmed, login continues through the configured authority. If cleanup needs a retry, the CLI checks the saved sign-in before it suggests logout. Revoking the old sign-in lets the replacement refresh while the issuer responds.
- `runos login` now refuses a profile whose API URL, Console URL and sign-in issuer name different environments. It stops before it asks any issuer or any RunOS server to approve a sign-in, exits non-zero, and names the conflicting URLs and the command that fixes them. With `--json` the error event has the reason `environment_mismatch`. `runos config set api-url` and `runos config set console-url` away from an environment's preset now clear the issuer that preset named, and say so. An issuer you set with `runos config set auth-issuer` is kept, and the three settings can be made in any order. `runos login` also stops, with no code shown and no browser opened, when the approval link that the issuer returns is not on the Console of the profile. `runos config set --help` lists `auth-issuer`.

## v1.26.0

### Added

- Backup file lists print every key and reason in full, with the owner, the owner state, the kind, the time, the size, whether the file can be deleted, and the notices. Each key stands alone on its line, so it can be passed to a delete. `--json` is unchanged.
- `--follow` on a backup delete, `runos follow`, `runos jobs follow` and the MCP `jobs_follow` read the deletion after the job ends and print each file with its outcome and reason, the counts and the reason of the whole deletion. They fail unless the delete is complete.
- A cluster delete with `--delete-backups`, and a service delete with `--delete-backups --follow`, delete the backup files in a second step, one delete for each backup owner, without a second prompt. A delete that leaves a file, or a refused delete request, gives a non-zero exit, and the other owners are still processed. `runos follow` on such a service delete prints the delete command of each owner and sends no delete.
- Through MCP, the backup delete tool waits for its job, and the cluster and service delete tools with `deleteBackups` and `confirm=true` run the second step. A delete that leaves a file is a tool error that lists each file.
- A text list that takes `--cursor` and answers with a next page now prints the command that reads that page, with the same arguments and flags. When the first call took its body from standard input or a pipe, the printed command carries that body.
- A followed job that ends `timed_out` is now final: every follow ends at once with `job timed out`. Before, the follow went on until its own time limit.
- The confirmation before a delete now says what happens to backup files, for a command that takes `--delete-backups`. Without the option it says that the backup files stay and names the option. With the option it says that RunOS also deletes the backup files and that nobody can restore them. A service delete with `--delete-backups` and no `--follow` deletes no backup file, so its confirmation says that instead, and how to delete the files. A service delete confirmation with the option also says that a delete that needs an approval deletes no backup file. The server decides which commands offer the option.
- The help of a delete command and of its `--delete-backups` flag, and the MCP tool and `deleteBackups` property, now say after the server's text what this client does with the option. A cluster delete deletes the files itself, permanently, after the cluster is deleted. A service delete does so on the command line only with `--follow`, and without it deletes no backup file: `runos follow` then prints the delete command of each backup owner. Through MCP both send the second step themselves with `deleteBackups` and `confirm=true`, so the caller must not send it again; a service delete tool whose wait ends before the job ends, and a service delete that needs an approval, delete no backup file.

- `runos deploy --dry-run` asks the server what a deploy of this `runos.yaml` would change and whether this credential may make each change, before anything happens. It sends the same request as a real deploy, marked `decideOnly`, and the server writes nothing. The CLI uploads nothing, creates no archive and writes no local file: the env sync that a deploy writes to disk stays in memory. It prints every change the server detects with its kind, target and decision. Env vars, secret env vars, secret files and build args are listed apart, as set by the request, whenever `runos.yaml` carries them, because the server does not compare their values. It then prints each refused change with the Console label and the action id of the permission it needs (for example "Link services", `apps.services.link`), the server's notes, and the overall decision. A missing app permission comes with how an account administrator adds it to the credential's grant on the app; a permission of another scope (a service or the cluster) is named as such; a domain name that is invalid, in use or unavailable, and a change the server cannot apply, are marked as not lifted by any grant. `--json` prints the server's answer unchanged. The exit code is 0 when the server permits every change, 2 when it refuses at least one, and 1 for any other failure. A dry run needs an app id in `runos.yaml` (a new app cannot be dry-run), and VCS deploy has no dry run; both refuse locally before any request. The CLI sends the dry run only when the server's deploy state reports the `decideOnly` capability; against an older server it refuses with a reason and sends nothing to the preparation route, because such a server would perform a real preparation. A dry run runs the same local checks as a deploy (drift, code drift, the secret-deletion guard) and never prompts. The MCP `deploy` tool takes `dry_run` and returns the same answer.
- A real `runos deploy` that the server refuses with 403 `deploy.changes_refused` now lists every refused change, each with the Console label and the action id of the permission it needs, with the same guidance as the dry run on where a missing permission is granted and which refusals no grant lifts. Nothing is uploaded and the exit code is non-zero. `--json` keeps the server's `code` and `changes` unchanged.

### Changed

- After you answer yes to the confirmation, the CLI sends the call only to the account and the cluster that the question was about. If another shell changed the default cluster or the active account while the question was open, the CLI refuses, sends nothing and asks you to run the command again.
- An empty `--cid` or cluster id argument is now refused on a cluster-scoped command, for example from an unset shell variable. Before, `--cid ""` sent the request to the default cluster. Leave `--cid` out to use the default cluster.
- Through MCP, a `cid` argument that is present and names no cluster is now refused on every tool, before any request or subprocess: `null`, an empty or blank string, a number, a boolean, a list, a map, or any text other than a cluster id or `<id> (<cluster name>)`. Before, such a value was dropped or cut at its first space, so a call, including a cluster delete, could go to the default cluster or to another one, and an account list could lose its cluster filter. One value stays: exactly `""` on a command with no cluster in its path whose manifest declares the empty value of `cid`, for example `provider_servers_metal3-cluster`, which clears the link with it.
- Through MCP, a destructive call on a cluster must now name the cluster in `cid`, also when a default cluster is saved. The refusal names the default cluster. The schema of a tool that is destructive on every call lists `cid` as required. Before, a call with no `cid` acted on the default cluster.
- A `-f` body file value that must name a target in the request path is refused when it is `null`, empty, a list or a map. A `cid:` in the file must also be a string: quote a cluster id that YAML would read as a number or as true or false. Another path value that YAML would change, such as an unquoted `00123` (read as 83), is refused too: quote it. A flag or an argument still wins over the file, and its file value is then not read.
- The confirmation before a destructive command, and the refusal without a terminal and without `--yes`, now name the whole call: every positional id, the cluster (marked when it is the default cluster, or the one from `RUNOS_CLUSTER_ID`), and every other input from a flag or from the `-f` file. Before, a positional id hid every other input, and a delete with no cluster printed `(no target given)` and then went to the default cluster. A secret-shaped input prints as `<redacted>`, also inside a map. A value with a space or a non-printing character prints in quotes. A destructive command that finds no cluster, or cannot read its `-f` file, now fails before the question. A script that parses the refusal text must expect the longer target line.
- `runos nodes maintenance` now opens on the account summary that the server computes: the node counts behind on security updates, with a reboot pending, due or overdue, offline or blocked, or with no recent package run, the longest reboot wait, the clusters behind on their Kubernetes patch, and the clusters whose nodes could not be read (shown only when there are any). Every state prints as the server's plain label, never as the raw value, including values that a later server adds. An offline cluster and a cluster with no nodes print as one line with the server's reason, and the line counts any node rows it does not list; with an attention filter such a cluster prints in full. The node table shows the reboot band, the last run, the stale-run flag, the automatic install value and its drift; each node's detail shows the desired value, its source, the pending reason and the last automatic run. A label too long for its table cell also prints in full in that node's detail. A failed read prints once, as its sentence with a trace id, and a cluster whose node records could not be read never says that it has no nodes. `--json` is unchanged, and a server that sends no summary and no labels gets the same output as before.
- `runos deploy` now reads the app's state with one `GET /:aid/:cid/apps/:id/deploy-state` request before the deploy and one after it, instead of up to a dozen separate reads. That one answer feeds the drift report, the code-drift check, the domain-removal confirmation, the dependency and env sync, the resource-class stamp and the "App available at" line. A credential that holds only the deploy permission on the app can now run every one of these checks inside `runos deploy`. `runos deploy sync` also reads its dependencies and env from deploy-state, but it first looks the app up in the cluster's app list, so a credential that holds only the deploy permission still cannot run it. The domain-removal confirmation now reads only this app's domains, never the account-wide domain list. What a person sees is unchanged. Against a server without that route (404), the CLI uses the separate reads as before and says so once on stderr. Any other refusal of the route is final: no separate read is tried, and each check behaves as it does today when its read fails (the drift and domain checks warn, the code-drift check refuses unless `--force`).
- `runos deploy` now picks the preparation route from the target alone. An upload deploy whose `runos.yaml` names the app (`id:`) uses the app's own `POST /:aid/:cid/apps/:id/prepare-cli-deployment`; a `runos.yaml` with no app id uses the broad, cluster-scoped route, which alone can create an app. A refusal from either route is final, and the CLI never tries the other one. A VCS deploy (`--app` or `deployType: vcs`) keeps `POST /:aid/:cid/apps/:id/deploy`. Every follow (`runos deploy --follow` on both paths, `runos follow`, `runos jobs follow`, and so the MCP `deploy` and `jobs_follow` tools) first reads `GET /jobs/:jobId/deployment-progress`. When that first read answers 404 (the server gives it for a job that this credential did not start, which covers a job that a person or a legacy key started) or 403 (the current permit for the job is denied), the CLI follows the job once through the general job, work-item and log routes, and that answer is final. So a person still sees work items and build logs. A 401, a 5xx, and any refusal after a successful first read are final. The local refusals that required an explicit `deployType:` and an id on every `requires` entry are gone: `deployType` comes from the deploy state, and the server decides what the credential may change. The pre-deploy checks (drift, code drift, domain removal, env sync) and the post-deploy reads now run for every credential, so they now also run for scripts that pass the retired flag. The pre-deploy and post-deploy syncs keep a service id that `runos.yaml` names under `requires` and fill only a missing one, so a changed link reaches the server for its decision; `runos deploy sync` still writes the deployed ids into the yaml. Without a terminal they behave as for any other script: they never prompt, and the drift check refuses only when it finds blocking drift, unless `--force` is given. `--scoped` and `RUNOS_SCOPED` are accepted and ignored: they change no request and print nothing, and `--scoped` is hidden from help. No error or hint names the flag any more.

### Fixed

- A confirmation of a delete with backup files now covers one account and one API address. Before, each delete of backup files after the owner delete read the saved sign-in again, so `runos config` or `runos login` in another shell during the run could send a later delete to the other account, where a cluster can have the same id. Now every delete by owner, read of a deletion and follow of a job checks the saved account and API address first, on the command line and in the MCP server. After a change, no further delete of backup files is sent: the report names each owner whose files stay and the account of the confirmation, and the command or tool fails. A delete that was already sent stays sent. After a change, the command does not start a follow of its job or read its result with the new sign-in, and the report says so. A change that the client saw once stays seen: switching back during the run lets no later delete go out. The report of a change names an API address by its scheme and host only, so a credential inside a saved address is not printed. `RUNOS_ACCOUNT_ID` and `RUNOS_API_URL` still win over the saved values.
- A `cid:` in the `-f` body file now selects that cluster, on every cluster-scoped command that accepts `cid` in the file. Before, the CLI ignored it and sent the request, including a delete, to the default cluster. `--cid` and the positional id still win over the file.
- A `-f` path that can be read only once, such as `-f <(cat body.yaml)`, now keeps its content. Before, a later read found nothing, and the request went out without the file's values, to the default cluster.
- `runos status` printed `Expires: Never` for a browser sign-in. It now prints the session end that the server reports, as `--json` already did in `sessionExpiresAt`. It says `Never` only when the server reports no end.
- When the server refuses `mcp_bootstrap` with 403 (the credential may not read the RunOS MCP instructions), the MCP servers no longer tell the agent to run `runos login` and call `mcp_bootstrap` again, which cannot help. The warning in front of each later result now says the credential is not authorised to read the instructions, that the call ran without them, and that an account administrator can grant the read. `deploy`, `jobs_follow` and the other tools still run. A 401, a server error or an unreachable API keeps the previous warning.
- The MCP `run` tool now accepts `cid` as `<id> (<cluster name>)`, like the other tools. Before, it passed the whole text to the command, which refused it.

### Security

- `runos login --api-key` with no value reads the credential from `RUNOS_API_KEY`, so the credential stays out of shell history and the process list: `runos login --api-key --account-id <id>`. A credential written after `--api-key` still works, and the CLI now prints a warning on stderr. `runos login preauth --token` prints the same warning. The help and the "not signed in" hints no longer show a credential on the command line.
- `~/.runos/config.json` is now written to a temporary file in the same directory, synced, and renamed into place, so an interrupted write leaves the old file whole. The file now always ends with mode `0600`, also when it existed with a looser mode.
- `runos config set api-url` and `runos config set console-url` now refuse a plain `http` URL unless the host is `localhost`, `127.0.0.1` or `::1`. Every command (except `runos config`) also refuses a plain `http` API URL on another host, from `RUNOS_API_URL` or from the stored config, before it sends a request. Before, the CLI printed a warning and sent the credential in clear. To fix a stored URL, run `runos config set api-url https://<host>`. The warning no longer treats a host such as `localhost.example.com` as local.
- The secret comparison of `runos apps diff` and of the `runos deploy` drift check, and the env sync of `runos deploy` and `runos deploy sync`, no longer need the secret value read (names-only mode). When the server refuses the secret value read, the CLI compares secret key names only, from the app's deploy state. Names-only mode removes the need for the secret value read only. Standalone `runos apps diff` still needs its other reads (the app, env vars, secret files, overrides, requires), and standalone `runos deploy sync` still needs the cluster's app list, so a key that holds only the deploy permission still cannot run either command; inside `runos deploy` the same checks read deploy-state instead. Such a run never prints or writes a secret value. The drift output says that secret values were not compared, never reports them as in sync, and names the secret keys that are only on the server or only in the local file. `--json` carries `secretValuesCompared: false` and the new `secretEnv` statuses `keys_match` and `names_unavailable`. The env sync then writes nothing into the local secret file and names the server keys that the file lacks. The drift check applies one rule to both kinds of credential: the server side names a secret file only when the server holds a secret key that no `requires` entry owns. So an app whose only secrets are platform-injected (for example a linked database's URL) no longer reports a missing `secretEnv:` entry, also for a credential that may read secret values. Apart from that, a credential that may read secret values sees no change. A server error on either read is reported as an error. The CLI never reads an error as "no secrets on the server".
- `runos deploy` now refuses, before it prepares the deployment, a deploy that could delete secret env vars that the credential cannot read back. This applies when the credential may not read secret values, the server does not report that a deploy keeps omitted env vars, and the server holds a user-set secret key that the local secret file lacks. It also applies when the server cannot give the key names, or when the secret read fails with a server or network error. The refusal names the keys (never their values) and exits non-zero. No flag overrides it. Add the named keys to the local secret file, or deploy with a credential that may read secret values. Until the server keeps omitted env vars, a deploy key cannot deploy an app that has secret keys that are only on the server. For a deploy key in CI: keep the `secretEnv:` entry in `runos.yaml`. A custom secret file that the entry names must exist on the runner. When the canonical secret file is absent, the deploy needs a server that keeps omitted env vars. When the file holds only some of the server's keys and the server keeps omitted env vars, the deploy proceeds and names the server-only keys.

## v1.25.0

### Added

- `runos whoami --json` now reports `credential_type` and `credential_id` for a secret credential whenever conductor's own `GET /user/accounts` response names the caller's verified credential (contract C-4): previously `credential_type` was always `"unknown"`, since no trusted server response could tell a Personal Access Token from an Account API Key. A value conductor sends that this CLI cannot safely print (the wrong shape, or an id that looks like, contains, or is contained in the bearer secret) is never printed; `credential_type` stays `"unknown"` and the credential is still reported `accepted`. For a Personal Access Token or an Account API Key, conductor may also deliberately not look accounts up for its own identity: `whoami --json` then carries an empty `accounts` list with `accounts_omitted` naming why, and the human output adds one plain sentence saying the account list is not shown for this credential type, so the empty list is never read as "member of no account". `runos account list` reports the same `accountsOmitted` state (in `--json` and as the same plain sentence in human output) for the same reason; a legacy key's or a human session's output is unchanged.

- `runos access explain` now also explains a Personal Access Token or an Account API Key by its public id (`--credential`, a lowercase UUID, never its secret), not just a person with `--person`. It shows the credential's current authority, restrictions, lifecycle, expiry, and policy freshness, evaluated through the same decision engine as a real request: never a synthetic session, and never a guess from the id's prefix. A conditional result, a not-yet-determined one, or a legacy compatibility result that would usually allow the action never prints as an unconditional allow; only a real, current permit does. Explaining a credential always needs an explicit `--account` and `--action` (its authority or grants can differ by account, so the CLI never assumes the active one); a value shaped like a secret is refused before anything is sent, and the refusal never repeats it back. `--json` still prints the server's answer unchanged.
- `runos access grants create` can now grant an Account API Key by its public id (`--key`, a lowercase UUID, never its secret), in addition to the existing `--subject person:<id>`/`group:<id>`/`key:<id>` forms. A machine key always receives explicit `--action`s; `--key` together with `--role` is now refused locally, before any request, since an Account API Key is an exact-action-only principal (FCR 2628). Granting to a key always needs an explicit `--account`, since a key's grants can live in any account, unlike a person or group, which keep the existing default-to-the-active-account behaviour. `--subject` and `--key` together are refused as ambiguous. A malformed `--key` value is now told about `--key`, not the unrelated `--credential` flag.
- `runos access grants revoke` is renamed `runos access grants withdraw` (`revoke` still works as an alias) to make clear this is a LOCAL operation: it removes only this account's own grant and never revokes the credential itself, and now always needs an explicit `--account` (it no longer falls back to the active account). The command's help and success message now describe the separate global revoke commands correctly: the typed `account account-api-keys revoke`/`account personal-access-tokens revoke` (not yet published) rather than the legacy-only `account api-keys revoke`, and no longer claims to know the credential's lifecycle state from a grant-only response. `grants list --subject` now documents the `account_api_key:<public-id>` filter form this story adds.
- On the dynamic command path (`internal/dynacmd`), `account/access/grants show` and `account/access/grants add` now surface the response `ETag` the same way the typed credential-lifecycle commands already do, closing the gap FPL434/story 342 left open (the ETag is withdraw's source of `ifMatch`). Both commands now also run under the credential-output guard that already protects the typed credential families.
- A grant or role/group refusal from the identity service (`runos access ...`) now keeps every applicable producer field (code, reason, detail, refused action, refused scope, requirement, decision id, message, blocking policy ids) in both the terminal text and the `--json` envelope, instead of each refusal kind (an ordinary denial, a step-up challenge, a stale ETag) losing whichever of those fields its own code path didn't carry. A stale ETag (412) no longer collapses to the bare "it changed since it was read" sentence with no detail, and a step-up challenge's text now names the reason too, not only the step-up id. When the producer sets the same value for both reason and message (common on Roid's own refusals), it now prints once, not twice.
- `runos access grants create --subject` and `runos access grants list --subject` now refuse a value shaped like a bearer secret (the typed, legacy Conductor, or legacy Roid shape, however it is wrapped: whitespace, a second kind prefix, a "Bearer " label) before it reaches a request body, a query filter, or an error message: previously only `--key` validated its input, and a secret passed as `--subject` could be sent to the identity service or echoed back in a parse-error message. `internal/roidapi`'s Router no longer retries a mutating request (anything but GET/HEAD) on the second host when the first host already answered with its own structured refusal (a genuine `not_found`, not the `not_on_this_host` "ask the other host" signal): retrying could resend the mutation on an unrelated host and let that host's generic, unstructured 404 silently replace the real decision. Reads are unaffected and keep probing both hosts on any 404 as before.
- The dynamic command path (`internal/dynacmd`, which the CLI's manifest-driven `account/access/grants add`/`list` commands use) now refuses the same bearer-secret-shaped subject before any request, matching the static commands: previously it guarded a credential secret only in a command's *response*, never in its *request*, so a secret passed to `--subject.id` (add) or `--subject` (list) on this path reached the identity service unchecked.
- `runos deploy` now prepares a CLI-upload deployment for an already-linked app through the app-scoped `POST /:aid/:cid/apps/:id/prepare-cli-deployment` route (story 337) instead of the broad, cluster-scoped preparation route; the broad route is still used for a brand-new app, which the app-scoped route cannot create. A deploy grant limited to one app now suffices for every redeploy of that app through either the CLI-upload or VCS path (VCS deploy already used the app-scoped route). A refusal from the app-scoped route is never retried through the broad one.
- `runos deploy --follow`, VCS `runos deploy --follow`, `runos follow` and `runos jobs follow` now read the sanitized `GET /jobs/:jobId/deployment-progress` endpoint (story 340) for a deploy job instead of the general job/work-item/log endpoints. A deploy-only credential can now follow its own deployment to completion without any broader job-read authority; a refusal from this endpoint (including a 503 while the stage-recheck capability is still closed) is never retried through a broader route or a different credential. `runos follow` / `runos jobs follow` fall back to the previous general-purpose follow only when the sanitized endpoint refuses the very first read (a non-deploy or pre-scoped-authority job); internal/dynacmd's generic command-dispatch follow and the MCP `jobs_follow` tool are unchanged (CLI story 347).
- `runos deploy` now prepares a CLI-upload deployment for an already-linked app through the app-scoped `POST /:aid/:cid/apps/:id/prepare-cli-deployment` route (story 337) instead of the broad, cluster-scoped preparation route, whenever every `requires.<alias>` entry in the local `runos.yaml` already carries an existing service id. The broad route is still used for a brand-new app, and for a redeploy that needs to link or create a new service inline (the app-scoped route cannot do either, for any credential); hitting the app-scoped route's own refusal for one of those cases now comes with an actionable hint instead of a bare API error. A refusal from the app-scoped route is never retried through the broad one.
- `runos deploy --follow`, VCS `runos deploy --follow`, `runos follow` and `runos jobs follow` now read the sanitized `GET /jobs/:jobId/deployment-progress` endpoint (story 340) for a deploy job instead of the general job/work-item/log endpoints. A deploy-only credential can now follow its own deployment to completion without any broader job-read authority; a refusal from this endpoint (including a 403 or a 503 while the stage-recheck capability is still closed) is final and is never retried through a broader route or a different credential. `runos follow` / `runos jobs follow` fall back to the previous general-purpose follow only when the sanitized endpoint answers 404 on the very first read (the one refusal the endpoint documents as ambiguous between "not found" and "not a scoped deploy job"); internal/dynacmd's generic command-dispatch follow and the MCP `jobs_follow` tool are unchanged (CLI story 347). `--json` output keeps its existing `id`/`status`/... document shape in both cases; human output for a deploy job followed through the sanitized endpoint no longer shows per-work-item lines, streamed build logs, or a teardown block, since that endpoint carries none of that by design. `runos deploy --follow` (both paths) also skips the post-follow network-access, resource-class-stamp and env-var-sync reads whenever the sanitized endpoint served the follow, since a minimal deploy grant may not hold the authority those reads need.
- `runos deploy --follow`, VCS `runos deploy --follow`, `runos follow` and `runos jobs follow` now read the sanitized `GET /jobs/:jobId/deployment-progress` endpoint (story 340) for a deploy job instead of the general job/work-item/log endpoints. A deploy-only credential can now follow its own deployment to completion without any broader job-read authority; a refusal from this endpoint (including a 403 or a 503 while the stage-recheck capability is still closed) is final and is never retried through a broader route or a different credential. `runos follow` / `runos jobs follow` fall back to the previous general-purpose follow only when the sanitized endpoint answers 404 on the very first read (the one refusal the endpoint documents as ambiguous between "not found" and "not a scoped deploy job"); internal/dynacmd's generic command-dispatch follow and the MCP `jobs_follow` tool are unchanged (CLI story 347). `--json` output keeps the same `id`/`type`/`status`/`progress`/`currentStep`/`error` key set in both cases, but for a progress-served follow `type` is always the literal `"deploy"` (the sanitized contract carries no real job type) and `status` can be `"timed_out"`, a value the general route never publishes; human output for a deploy job followed through the sanitized endpoint no longer shows per-work-item lines, streamed build logs, or a teardown block, since that endpoint carries none of that by design. `runos deploy --follow` (both paths) also skips the post-follow network-access, resource-class-stamp and env-var-sync reads whenever the sanitized endpoint served the follow, since a minimal deploy grant may not hold the authority those reads need.
- `runos deploy`'s app-scoped CLI-upload preparation route (`POST /:aid/:cid/apps/:id/prepare-cli-deployment`, story 337) is implemented and available (`deploy.Service.PrepareExistingAppDeployment`) but is NOT automatically selected by `runos deploy` yet: the CLI has no way to learn its own credential's verified semantic type, so route selection cannot yet safely tell a scoped machine key's upload apart from a human's or a Personal Access Token's. `runos deploy` continues to use the broad, cluster-scoped preparation route for every existing-app redeploy, matching behavior from before this change, pending a change request.
- `runos deploy`, `runos follow` and `runos jobs follow` take a new `--scoped` flag (also set by `RUNOS_SCOPED=1` for CI): a DECLARED mode for a scoped Account API Key or Personal Access Token, since the CLI has no way to verify its own credential's type (story 346, CR 26; FCR 2638 tracks the underlying gap). Without `--scoped`, every command behaves exactly as it did before this change. With it: `runos deploy` refuses locally, with zero requests, unless the app is already pinned (`--app` or `id:` in `runos.yaml`) with an explicit `deployType:` and every `requires.<alias>` entry already carries an id; upload dispatches only `POST /apps/:id/prepare-cli-deployment` (never the broad, cluster-scoped route in either spelling) and VCS dispatches only `POST /apps/:id/deploy`; the drift, domain-removal, dependency/env-sync and resource-class-stamp reads outside the published `apps.deploy` contract (articles 992, 993) are skipped, with one stderr notice saying so, so a deploy-only grant can redeploy the same checkout repeatedly without a broader read failing first; follow (both deploy paths, `runos follow`, `runos jobs follow`) reads only the sanitized `GET /jobs/:jobId/deployment-progress` endpoint (story 340), and every refusal from any of these routes -- 404 included -- is final, with no fallback to a broader route, ever. `--json` output keeps the same `id`/`type`/`status`/`progress`/`currentStep`/`error` key set as default mode, but for a progress-served follow `type` is always the literal `"deploy"` (the sanitized contract carries no real job type) and `status` can be `"timed_out"`, a value the general route never publishes; human output for a scoped follow no longer shows per-work-item lines, streamed build logs, or a teardown block, since the sanitized endpoint carries none of that by design. internal/dynacmd's generic command-dispatch follow and the MCP `jobs_follow` tool are unchanged (CLI story 347); the public docs need the `--scoped` flag documented (flagged for Docs).
- `runos deploy`, `runos follow` and `runos jobs follow` take a new `--scoped` flag (also set by `RUNOS_SCOPED=1` for CI): a DECLARED mode for a scoped Account API Key or Personal Access Token, since the CLI has no way to verify its own credential's type (story 346, CR 26; FCR 2638 tracks the underlying gap). Without `--scoped`, every command behaves exactly as it did before this change, with three narrow, unconditional exceptions kept from findings 1329/1330 (secret-handling and single-document-output hardening, not scoped-mode behavior): a 4xx/5xx preparation or upload refusal now carries the conductor's machine-readable `code` through to `--json`; the `--json` success envelope no longer carries the single-use upload bearer or the signed upload URL, and never prints alongside a separate JSON error document; and VCS deploy's GitHub Actions `::error::`/`::notice::` annotations route to the human stream instead of stdout. A 401/403 from the broad preparation route or a preflight read in default mode now appends one line naming `--scoped`/`RUNOS_SCOPED=1`, so a caller holding an app-scoped key that hits one of these refusals can discover the flag from the error itself. With `--scoped`: `runos deploy` refuses locally, with zero requests, unless the app is already pinned (`--app` or `id:` in `runos.yaml`) with an explicit `deployType:` and every `requires.<alias>` entry already carries an id; upload dispatches only `POST /apps/:id/prepare-cli-deployment` (never the broad, cluster-scoped route in either spelling) and VCS dispatches only `POST /apps/:id/deploy`; the drift, domain-removal, dependency/env-sync and resource-class-stamp reads outside the published `apps.deploy` contract (articles 992, 993) are skipped, with one stderr notice saying so, so a deploy-only grant can redeploy the same checkout repeatedly without a broader read failing first; follow (both deploy paths, `runos follow`, `runos jobs follow`) reads only the sanitized `GET /jobs/:jobId/deployment-progress` endpoint (story 340), and every refusal from any of these routes -- 404 included -- is final, with no fallback to a broader route, ever. `--json` output keeps the same `id`/`type`/`status`/`progress`/`currentStep`/`error` key set as default mode, but for a progress-served follow `type` is always the literal `"deploy"` (the sanitized contract carries no real job type) and `status` can be `"timed_out"`, a value the general route never publishes; human output for a scoped follow no longer shows per-work-item lines, streamed build logs, or a teardown block, since the sanitized endpoint carries none of that by design. internal/dynacmd's generic command-dispatch follow and the MCP `jobs_follow` tool are unchanged (CLI story 347); the public docs need the `--scoped` flag documented (flagged for Docs).
- `scripts/leakcheck.py` and the release gate's sensitivity scan now catch the credential shapes actually in use: the new typed `runos_(pat|key)_<uuid>.<43-char base64url>` bearer, the existing legacy `runos_pat_<10-char>.<32-char>` shape (now matched exactly, including hyphenated UUIDs and base64url punctuation the previous pattern rejected), the Notify API key shape (`runos_ntk_<10-char>.<32-char>`), and Roid's own legacy `rk_<43-char base64url>` personal-key secret. `runos vpn diagnose` and other daemon-report redaction mask the whole credential (prefix and id included) as one unit, not only the trailing secret half.
- The CLI's dynamic command layer (cobra path) can now route a manifest field marked for header transport as a real HTTP header, never the JSON body or the query string, and captures a response's `ETag` header onto the credential it describes, when that field is present. `account/personal-access-tokens/show` and `account/account-api-keys/show` (already published, read-only) now include the `etag` an update needs once the typed lifecycle commands publish.
- The MCP executor (`internal/mcp/executor.go`), previously a second, independent implementation of the request/response path, now shares the cobra path's header transport, credential output guard, ETag read-back and credential error-body guard: a `location: "header"` field is routed as its canonical HTTP header on MCP too, never the body or query string; a secret-shaped value in an MCP tool's response or error body is refused the same way; a credential response's ETag reaches MCP's output. The published legacy `account/api-keys` and `account/access/grants` MCP tools, previously unguarded, now run under the same checks as the cobra path. `account/access/grants/add` and `account/access/grants/list` now refuse a bearer-shaped grant subject (`subject.id`, `subject.kind`, `subject`) on MCP too, matching the cobra path; `subject.kind` is now scanned on both surfaces (previously only the cobra path's manifest-enum validation caught an off-enum value there).
- The dynamic command layer now completes Conductor's documented request-bound step-up for the typed credential-lifecycle commands that need it (add and rotate for Personal Access Tokens and Account API Keys, and a Personal Access Token update that widens restrictions): a step-up-required refusal from one of these commands opens the identity service's confirmation page, waits for the security-key confirmation, then retries the identical request once with the confirmed step-up id, carrying the exact same body and `Idempotency-Key`/`If-Match` values as the challenged request. A machine credential's refusal for one of these human-only commands is never retried: the server's own refusal renders unchanged. The MCP executor's arbitrary method/endpoint dispatcher (`ExecuteRaw`), unused by any production caller, is removed.
- With MCP executor parity and request-bound step-up both landed (CLI story 347), Conductor may now set `HEADER_TRANSPORT_SUPPORTED` to `true` to publish the typed `account/personal-access-tokens` and `account/account-api-keys` add/update/rotate/revoke commands.
- `runos agents list` now shows the server-derived agent state for every node agent and cluster agent. The view names each agent version, whether an update is allowed, and the server's reason when it is not. An offline or versionless agent never reads `Up to date`, and a missing fact prints `(not reported)` instead of a blank. `--json` still prints the server response unchanged. An update request still reaches RunOS, so the current server refusal remains the only gate and prints with its reason and code.
- `runos nodes maintenance` prints the maintenance state of every node in every cluster of your account, grouped by cluster. A cluster block carries the cluster agent version and state, the Kubernetes patch the cluster runs, the newest patch inside that same minor version, and how many of its nodes have their automatic update timers masked, enabled outside RunOS, or not reported. A node row carries the node's maintenance status, the age of its last boot and of a pending reboot in seconds, the number of security updates waiting, the time of the last successful maintenance run, the node agent version and state, and the state of that node's automatic update timers. Under each row, a detail block carries the waiting package names, the package that asked for the reboot, the running and the newest installed kernel, the held packages with their versions, and the sentence RunOS gives for each state. `--json` prints the server's answer unchanged.
- Nothing in this command patches, reboots or changes a node. It reads.
- Every word in the view comes from RunOS, so the CLI, the Console, the API and the MCP surface show the same status for the same node. A fact RunOS did not report prints `(not reported)`, never an empty column, so a gap can never read as nothing-wrong. A node RunOS cannot reach reads `Blocked`, and a node whose facts are too old reads `Unknown`: neither ever reads `Up to date`.
- A cluster that reports no nodes says so, and the other clusters of the account still show their full node tables.

### Fixed

- `runos deploy`'s tarball upload no longer accepts an upload URL that downgrades below the conductor's own scheme, and no longer follows a redirect: the single-use upload bearer is never resent to a URL the conductor did not issue it for. A transport failure during upload no longer includes the signed upload URL (which can itself carry a secret) in its error message, and a 4xx/5xx upload refusal now carries the conductor's machine-readable `code` through to `--json` instead of flattening it into a human sentence.
- `runos deploy --json`'s success envelope no longer prints the single-use upload bearer or the signed upload URL: both had already done their one job by the time the response printed, but were still included in the JSON body. With `--follow --json`, a failure during follow no longer prints the success envelope AND a separate JSON error document; only the one that matches the actual outcome prints.
- `runos deploy --app <id> --sha <sha>` (CI mode) and VCS deploy's own GitHub Actions `::error::`/`::notice::` annotations no longer print to stdout ahead of a `--json` error envelope; a preparation or upload refusal's machine-readable `code` now survives to `--json` for both deploy paths.
- `runos deploy` now refuses a preparation response that is missing, or disagrees with, a required published field -- the app id (for an existing-app request), the job id, the upload URL, the upload token, or the expiry -- or whose expiry has already passed, before writing any local state, creating the archive, or uploading. `runos deploy --follow`'s progress reads, and VCS deploy's own response, apply the equivalent job-id check.
- `runos status`, `runos whoami`, 401 recovery advice, VPN/Kubernetes-access refusals and the Procedure kill-switch help no longer call every stored or `RUNOS_API_KEY`-sourced credential a "personal access token (PAT)". None of those surfaces can tell a Personal Access Token from an Account API Key without a trusted server response, and labelling an Account API Key as a PAT sent its holder to the wrong recovery steps. The wording is now credential-neutral ("a stored credential", "an API credential") until a verified type is available. `runos status --json` now carries `credentialType: "unknown"` and `runos whoami --json` carries `credential_type: "unknown"` for a secret-sourced credential, instead of a type nobody checked; `authMethod` (status) and `credential` (whoami) now say `env-key`/`stored-key` rather than `pat-env`/`pat-stored` and `env_pat`/`stored_pat`, for the same reason. `runos status` no longer tells an unverified secret credential it "Expires: Never": the CLI makes no network call to check a secret credential (so it works offline), and now says so instead of implying a checked, healthy session.
- 401 recovery advice, `runos vpn up`'s refusal, `runos status`'s session hint and the Procedure control refusal now warn when `RUNOS_API_KEY` is the credential in use: the environment variable overrides any other fix (a fresh `runos login`, a rotated key), so a retry without unsetting it kept resolving the same stale bearer. They no longer point a credential of unverified type at `runos account api-keys add`/`list` as *the* fix; those are the legacy-only commands and would mint an unrelated credential for a typed key that is actually broken.
- `runos login --api-key`'s help no longer claims the credential itself is scoped to one account: `--account-id` selects which account your requests target by default. A Personal Access Token's authority is that account; an Account API Key can independently hold grants in several accounts at once.
- `runos account api-keys add` (and the manifest-driven credential commands generally) now refuse to render a response if a bearer secret appears anywhere other than the documented one-shot issuance field, both in text and `--json` output, but ONLY for the credential command families (`account/api-keys`, `account/notify-keys`, and the not-yet-published `account/personal-access-tokens`/`account/account-api-keys`). An earlier, unscoped version of this check refused any command whose response happened to contain a credential-shaped string (log lines, an app's own stored env var, `exec-sql` results), which is fixed: those commands render normally again.
- `runos account api-keys add-personal` no longer refuses to show its own freshly issued token: the guard's family registry used the wrong verb spelling (the real command is `add-personal`, not `personal`) and refused the only copy of a brand-new personal key's secret. Fixed, and the one-shot secret now renders exactly once in text mode (previously the generic table row and the dedicated banner each printed it).
- An error response (401, 422, ...) from a credential command is now checked for a secret-shaped value too, and a malformed or non-JSON response body is scanned as raw text instead of passing through unexamined; both previously bypassed the guard entirely. A secret-shaped value used as a JSON property NAME, or a field carrying more than one concatenated bearer, is now refused as well: the one-shot exemption requires the field's value to be nothing but the single documented secret.
- `runos account notify-keys add`'s one-time key (`runos_ntk_...`) is now recognised by every secret scanner and the credential-response guard; a leak of this format into an inventory response (list, update, set-system) was previously undetected.
- `runos account api-keys list` (and other credential inventory commands whose manifest declares a fixed set of columns) now shows additive server fields such as `credentialType`, `custodialAccountId`/`authorityAccountId`, `permissionSource` and `legacyClassification` in text mode, not only `--json`. The array formatter had no forward-compatibility path for an undeclared column; the object formatter already had one.
- A credential command's one-shot exemption now requires the EXACT bearer shape that family's own producer mints (e.g. the legacy `account/api-keys/add` route only ever accepts its own legacy `runos_pat_` shape in `token`), not any recognised RunOS/Roid shape; a wrong-family substitution is refused like any other unlicensed value. A malformed response body is now decoded the same way `internal/output`'s formatter decodes it (one JSON value, ignoring trailing data) instead of a separately-reasoned raw-byte fallback, and ANY trailing data after that one value is refused outright for a credential command. The response's `ETag` header is now validated by the same guard before it is added to printable output, not after.
- `QueryParams` (`internal/dynacmd/query_value.go`, called by both the cobra and MCP command paths) now skips a field whose manifest `location` is `header` (`idempotencyKey`, `ifMatch`), so that field no longer ALSO lands in the query string on a GET/DELETE command. This closes only the query-string half of the gap on the MCP path: the MCP executor (`internal/mcp/executor.go`) still has no header transport at all (it does not send `idempotencyKey`/`ifMatch` as HTTP headers on either method), still renders credential responses without the output guard, and still drops the response `ETag`. The published legacy `account/api-keys` MCP tools keep today's unguarded output until CLI story 347 lands; say so to any reader of this note.
- The guard's one-shot exemption now requires the EXACT bearer shape each credential family's own producer mints, decodes a response the same way `internal/output`'s formatter decodes it, validates a response `ETag` before adding it to printable output, and refuses an issuing field whose value is not that exact shape (garbage, or a different family's shape) rather than letting it render as if it were a valid secret.
- The credential guards now also match the RAW response bytes, not only the decoded structure, on a successful decode. A duplicate JSON key (Go's decoder keeps only the last value, silently dropping an earlier one) or data trailing the one decoded value could carry a secret the decoded-structure scan never saw; `describeAPIError` prints the raw error body verbatim whenever its decoded `error` field is empty, and the text formatter prints a response verbatim when its command declares no output fields, so both previously reached the terminal unexamined. An authorized issuance's own single secret still passes: the rule refuses only when the raw bytes carry MORE matches than the one field accounts for.
- `internal/output`'s text-mode object and array formatters (`formatObject`, `formatArray`) now decode with `UseNumber`, matching the `--json` renderer. A number outside float64's exact range previously made only these two decodes fail, falling back to printing the response raw and unformatted instead of through the normal per-field table. `sanitizeForTableRender`, `injectETagIntoCredentialResponse` and the three one-shot banner helpers in `internal/dynacmd` now decode the same way: a legitimate issuance carrying an unrelated oversized number no longer silently loses its `ETag`, its one-shot banner, or leaves its secret field unstripped from the table body.
- The credential guards' raw-byte check now covers EVERY decoded shape, not only a top-level object: a credential inventory response that decodes to a JSON array (`account/api-keys/list`'s own shape) previously skipped the raw-byte comparison entirely. Both guards also now refuse outright on any JSON object (at any nesting depth) that repeats a key: a later duplicate value can be a no-op `null` against a string field in the structured error formatters' own decode while overwriting that same field in the guard's generic map scan, so neither a raw-byte nor a decoded-structure check alone could be trusted to see what those formatters render. `injectETagIntoCredentialResponse` now runs AFTER `guardCredentialResponse`, not before: it decodes and re-encodes the body to splice the ETag in, which silently drops any data trailing the decoded value, so running the guard first means it still sees the original bytes.
- A manifest top-level command can no longer shadow a static command of the same name: the static command always wins, and only it is ever added to the root (panel 61 finding 4). `runos whoami` with a secret credential (`RUNOS_API_KEY` or a stored key) now makes one live check, `GET /user/accounts`, and reports one of three truthful states (`accepted`, `human_sign_in_required`, `unreachable`), each exiting 0, or exits 1 on an actual 401 refusal; this replaces the earlier behaviour of making no network call at all and never claims a credential was revoked, rotated or expired unless the server actually said so. A 401 whose body carries no string `error` (a nested `{error:{code,reason}}` shape, or an empty body) no longer gets that assertion either, anywhere it is rendered; a nested code prints instead when the body carries one. A 403 that an account's own security-key policy closed, or one that refuses every secret credential regardless of validity (FCR 2720), now gets its own explanatory sentence instead of conductor's bare one; under `--json` the typed error survives it, so `code` and `reason` still reach a machine consumer. No CLI help says that creating an Account API Key needs a registered security key, because it does not: that is an optional account policy, off by default (ruling R7-8), and only the server's own refusal ever mentions it. For the same reason the `runos access` and `runos access grants create` help no longer call a sensitive grant's confirmation a security-key confirmation: the identity service decides which factor it asks for. The manifest help of the Account API Key create and preview commands is Conductor's own text (story 423).

### Security

- The CLI builds with Go 1.26.11 instead of Go 1.26.10. Go 1.26.11 fixes GO-2026-6859, a race in net/http that can crash an HTTP/1 server, which govulncheck reported as reachable from this code. The toolchain line in go.mod selects the new version.

## v1.24.4

### Fixed

- `runos shell` now opens your workspace after `runos login`. Before, a person who signed in through the RunOS identity service got `runos shell needs a browser sign-in ... an API key cannot open one`, although no API key was in use: the shell looked for the person's id in a place that only the earlier sign-in filled. An API key is still refused, with the same message.
- `runos user permissions` with no id now shows your own permissions after the same sign-in. Before, it did not fill in your id.

## v1.24.3

### Added

- `runos update --force` installs the latest published final release over whatever is running, including a local development build and a build that is newer than the release (a release candidate, for example, which is a downgrade and is called one). It is explicit only: it first says exactly what is replaced and by what, for example `Replacing the development build dev-2026-11-13T09:00:00Z with the published release v1.24.2`, then downloads with the same checksum check as a normal update, and it never picks a release candidate. `--check --force` says what would be replaced and installs nothing. With `--json` the result carries `force`, `previousVersion` and `newVersion`. A development build that runs `runos update` without `--force` still skips, and now prints `Use runos update --force to replace it with the published release.` on stderr. The note about a VPN service that runs another build still applies after a forced install.

## v1.24.2

### Fixed

- `runos login` and the sign-in that `runos vpn up` starts now fill in a missing sign-in address. A config made before the environment named an identity service kept an empty address for ever and signed in the old way. When the address is empty, it is read once from the RunOS configuration, stored, and checked as usual. This covers a config with an `env` label, and an old config with no label (or a label its URLs no longer match) whose console and API addresses are exactly those of one RunOS environment; the label is filled in too. An address that is already stored is never replaced. A custom config (addresses that match no RunOS environment), an API address set with `RUNOS_API_URL`, a configuration that cannot be read within a few seconds, or an environment that names no address change nothing, and the sign-in goes on as before. When the address is filled, the CLI says so in one line on stderr, naming the identity service host, and sends a `notice` event with the reason `identity_service_enabled` in the `--json` sign-in stream.
- A config on the retired `beta` environment now moves to the default RunOS environment at sign-in. The console address, API address and sign-in address come from the RunOS configuration, the rest of your config stays, and the beta sign-in (and any stored key) is ended, so you sign in again on the new environment. The CLI says so in one line on stderr, before it asks the old environment to end the sign-in, and as a `notice` event with the reason `environment_retired` in the `--json` sign-in stream. The CLI waits only a few seconds for the old environment to answer. A custom environment, an address you set by hand, or a `RUNOS_API_URL` override is never touched, and nothing changes if the RunOS configuration cannot be read. The configuration is read at most once per run, and a local development config (loopback, an IP address or plain http) does not read it at all.

### Added

- Every request to RunOS now announces the CLI version in its `User-Agent`, as `runos-cli/<version> (<os>/<arch>)` (a development build sends its own label). Requests to other hosts, such as the release download, do not. RunOS can then see which versions are still in use and, when it sets a minimum version, ask old ones to update.
- When RunOS refuses a CLI that is below its minimum version, the CLI stops with one line, `Error: Your RunOS CLI is too old to talk to RunOS. Update it with 'runos update' (or download the latest release), then try again.`, and a non-zero exit, wherever in the command the refusal happens. In `--json` mode and over MCP the error carries `code` `cli.update_required`, and the sign-in stream sends an `error` event with the reason `update_required`. The CLI never updates itself. `runos update` and the version check keep working.
- `runos status` and `runos clusters default` now stop on that refusal too. Before, `status` hid it behind its normal output and exited 0, and `clusters default` took it for a failure to look up the cluster and saved anyway. Any other failure of those side requests is still tolerated as before.

## v1.24.1

### Fixed

- `runos maintenance-scripts watchdog-probe run` no longer asks for `--yes` on its default, read-only run (FCR 1909). The CLI now reads the manifest's `readOnlyUnless` marker: a command the server marks this way asks for confirmation only when the named field holds a listed value, so `--load-driver true` still asks. MCP follows the same rule for `confirm=true`. A marker the CLI cannot read keeps the confirmation, and every unmarked command (for example `node-apt-upgrade-reboot run`) asks as before. `--yes` stays accepted.

## v1.24.0

### Added

- `runos kube access` adds a RunOS cluster to your kubeconfig so `kubectl` runs as you, with the role RunOS gave you, instead of with the cluster admin kubeconfig (FPL365). The command reads the cluster's API server address and CA from RunOS (public data, open to every member, never the admin kubeconfig) and sets `tls-server-name` when RunOS sends one. `--server`, `--ca-file` and `--tls-server-name` override it; with both `--server` and `--ca-file` given, RunOS is not asked. The command adds a cluster, a user and a context, replaces an entry of the same name, leaves every other entry and your current context alone (unless you pass `--use-context`), and writes the file atomically. The entry holds no token.
- `runos kube credential` is the hidden command `kubectl` runs for that entry. It asks the identity service for a Kubernetes token (5 to 15 minutes) with your `runos login` browser sign-in and prints it as an ExecCredential. The token stays in memory for the run and is never written to disk. A refusal comes back as one plain line on stderr with a non-zero exit: no grant on the cluster, a cut person, a grant RBAC cannot express, a cluster that is not ready, or a sign-in to renew. A personal access token or API key gets a message that Kubernetes access needs a signed-in person.
- The Kubernetes token call and the `runos access` commands work on every environment without `RUNOS_API_URL` (FPL365). The identity service answers these routes only behind the RunOS API address on production, and only on its own sign-in host on dev. The CLI sends them to the API address first (`RUNOS_API_URL` overrides it) and, if that answers `404`, once to the sign-in host, with a new sign-in proof for that host. No other answer (401, 403, 409, 5xx) is retried, and the host that worked is used first for the rest of the run. Both addresses come from your RunOS configuration only. `runos login` reads who you are the same way (API address, then the sign-in host after a `404`), so it no longer fails with `could not read who you are: http_404` on dev. The device sign-in, token refresh and logout still use the sign-in host only. If the address you use does not serve the route, the message says to check it with `runos config get`, instead of saying the account does not hold the cluster. Design and security reasoning: `docs/roid-host-routing.md`.
- Refusals of the token call now name the fix: a cluster with no applier, an applier that has not confirmed yet, no namespace labelled `runos.com/roid-access=true`, a grant Kubernetes cannot express, a cut person (with the time to try again), and a rule that asks for a security-key check or an approval, which a token request cannot do and which only an account admin can change.

## v1.23.1

**Connecting the VPN on macOS no longer fails when the system is slow to apply private DNS.** On some
Macs the first connect after sign-in stopped with "private DNS zone ... is not effective yet" and
needed a second click. On macOS 26 the zone was never listed at all, even minutes later, so cluster
names did not resolve although the tunnel was up.

- Private DNS is now published through the system network store first, and through the resolver
  file second. The zone is listed as soon as the tunnel is up, and `runos vpn status` reports
  `Private DNS: available (store)`.
- A zone that macOS has not listed yet no longer fails the connect. The connect succeeds, status says
  the cluster names are still being applied, and a background check reports when they are ready. It
  stops after three minutes and says so.
- `runos vpn down`, a disconnect and a service stop remove the entries they published, and a service
  start removes any that an earlier crash left behind. A resolver file you wrote by hand is never
  overwritten or removed.
- Resolver files are written atomically, so the zone file is never visible half written.
- `runos vpn status --json` always returns the per-cluster lists as lists, never `null`, writes times as
  UTC whole seconds, and carries `dns.pending`. RunOS Desktop reads this output, and a `null` list used
  to blank its menu. The contract is documented in `docs/desktop-contract.md` and checked by tests.
- `runos vpn diagnose` says which DNS mechanisms are in place for each zone.

After you update, run `runos vpn restart`. The VPN service keeps running the old build until you do.

## v1.23.0

### Added

- `installer/cli-install.sh` and `installer/cli-install.ps1`, the CLI install scripts, now live in this repository (FPL356). They are static files: the RunOS API serves them unchanged at `/cli.sh` and `/cli.ps1`. A pin is an argument (`bash -s -- --release v1.2.3`, or `$RunOSRelease = 'v1.2.3'` before `iex`) or `RUNOS_VERSION`. Every input is checked before any command runs, and the archive is still installed only when its sha256 matches the validated registry.

### Security

- The CLI builds with Go 1.26.10 instead of Go 1.25.0 (FCR 1654). The v1.22.3 binaries were built with go1.25.0, a line without security fixes. A toolchain line in go.mod selects Go 1.26.10, which carries the standard-library fixes, including the HTTP/2 SETTINGS denial of service (CVE-2026-78669). govulncheck: 34 standard-library findings before, none after.
- Dependencies with known, reachable vulnerabilities move to fixed releases (FCR 1671): golang.org/x/net v0.57.0 to v0.60.0, google.golang.org/grpc v1.76.0 to v1.83.2, sigstore-go v1.1.4 to v1.2.1 (which brings timestamp-authority v2.1.2 and go-tuf v2.4.2 pre-release 20260407), rekor v1.4.3 to v1.5.2 and in-toto-golang v0.9.0 to v0.11.0. grpc 1.83 needs Go 1.26 language mode, so go.mod declares go 1.26.0. govulncheck reports no vulnerabilities in source or in the built binary.

## v1.22.3

**Cancelling a sign-in check no longer signs you out.** Starting a new sign-in used to end your
current one straight away, before you had approved the new one. A check that you cancelled, that
expired or that was interrupted left you signed out of the CLI, the Console and the Desktop app.

- Your current sign-in now stays live until the new one is approved. Only then is the old one ended,
  and only the old one: the new sign-in is never touched.
- The sign-in check that a VPN session needs (`runos vpn up`, Connect and Renew Session in Desktop)
  is for the person who is signed in. If somebody else approves it, for example in a browser that
  is signed in as another account holder, it is refused. Your sign-in and your running tunnel stay
  exactly as they were, and the message tells you to open the link in the right browser.
- `runos login` is unchanged: signing in as someone else is still allowed.
- The CLI's own tests can no longer touch a real machine: the VPN service, your config and the credential store are out of reach of a test binary. This changes nothing for you at run time.

## v1.22.2

**Updating RunOS while a VPN tunnel is up is safer.** The VPN service now cleans up after itself on
every way it can start and stop.

- A stop signal during start-up is honoured. The service used to ignore it until start-up finished.
- Only one VPN service runs on a machine. A second one waits for the first to leave, then gives up.
- A starting service removes the DNS files that a dead one left behind. It only matches files whose
  first line is exactly the RunOS marker, and it flushes the DNS cache only when it removed something.
- A request that arrives while the service is still starting waits, or is told it is still starting.
  It no longer reads as "the service is not running, reinstall it".
- Every system command the service runs has a time limit, so one stuck command cannot hold the whole
  service. Install and restart wait longer, because they wait for the old service to leave.
- `runos update` says that a running tunnel stays up and what the restart does to it: the tunnel is
  cut for a few seconds and then reconnects by itself while the 24 hour session is valid. It waits at
  most two seconds for the service to answer.
- On Windows, a DNS rule that cannot be removed is reported, and the other rules are still removed.

See docs/vpn-daemon.md for the limits and for what still needs a test on a real machine.

## v1.22.1

**`runos vpn up` and the Desktop app's VPN switch no longer fail right after you approve the browser
check.** When the VPN needs a recent sign-in, the CLI signs you in again and then carries on. It
looked up the session it had signed out a moment earlier, found it empty and stopped with "not
signed in: run 'runos login'", although the approval had worked. The CLI now builds a new session
from the stored sign-in after a sign-out in the same run.

## v1.22.0

**Sign in through the RunOS identity service, per environment.** An environment whose config names an
auth issuer signs in with a device sign-in through the identity service. Tokens are bound to a proof
key, the key and the refresh token stay in the OS credential store, and every request carries a
single-use proof. Every other environment keeps the Firebase sign-in unchanged. See Authentication in
the README for the switch (`auth-issuer`).

This takes effect only where the environment's CDN config names an issuer. A fresh install reads the
issuer on its first run. An install that already has a config reads it when you run
`runos config env <name>`. Until then, and for every environment with no issuer, nothing changes.
Signing in through Firebase, and any sign-in you already have, keep working.

**A new sign-in checks that the identity service is there.** Before `runos login` starts a sign-in
through the identity service, the CLI asks the issuer for its discovery document
(`/.well-known/openid-configuration`). If the issuer's host answers HTTP 404 or 410, the service
is not deployed there yet: the CLI says so and signs in through Firebase for that login. Run
`runos login` again once the service is live to use it. If the check fails any other way (a
timeout, a reset, a TLS error, a server error, a document that does not match) the login stops
with an error that names the issuer. It does not fall back, so a flaky or filtered network cannot
move you to a weaker sign-in. Try again later, or run `runos config set auth-issuer firebase` to
choose Firebase on purpose. `runos login --json` reports the fallback as a `notice` event and the
stop as an `error` event with reason `identity_service_unavailable`. A sign-in that already exists
through the identity service is never replaced this way: if the issuer is down, the command fails
and says so.

**The issuer from the environment's config is checked like `config set auth-issuer`**: https (http
only on localhost), an origin with no path, query or credentials. An issuer that breaks the rule is
ignored with one line, and the environment keeps Firebase. Issuers are compared without a trailing
slash and with the host in lower case.

**Ending a sign-in revokes the identity-service sign-in this machine holds**, also after
`runos config env` moved you to an environment that does not use that issuer. `runos logout`, a
Firebase `runos login`, `runos login --api-key` and `runos account switch` revoke it on the server
and delete its secrets from the credential store. `runos config env` itself does not end it, so
switching back restores it, and it prints a note when it leaves one behind.

**A host with no OS credential store** now says what works: set `RUNOS_CREDENTIAL_PASSPHRASE` to keep
the identity-service credentials in an encrypted file, or use a machine key in `RUNOS_API_KEY`. The
message used to name a `--allow-encrypted-file` flag that no command has.

**`runos whoami`** shows the credential the CLI sends and who it signs in as.

**`runos access`** manages roles, groups and grants through the identity service, with a browser
security-key confirmation for sensitive changes. It is shown only for an environment with an issuer.

## v1.21.0

**`runos vpn diagnose` shows why a connection is not working.** It prints one report: the CLI version and
platform, the sign-in state, the VPN service and its control socket, the tunnel status, the last
failed connect step and what it was trying to do, the last `runos vpn up` attempt, and the recent
daemon log lines (`--lines`, `--json` for structured output). It needs no root and makes no network
call. A daemon that does not answer is part of the report. Secrets are never included; account,
device and cluster ids are.

**The VPN daemon now writes a log you can read.** Each step of a connection writes one line: the first
success, each new failure reason and the recovery. A repeated condition does not repeat its line.
The WireGuard engine's own error lines go to the same file, at most one per minute for the same
message. `runos vpn logs` reads it without root.

**The log cannot fill your disk.** The daemon keeps its own log to 512 KB plus one older copy. On
macOS the service no longer hands launchd an unbounded log file: launchd's output goes nowhere, and
the report of a crash goes to a file of its own beside the log, cut to 64 KB when the daemon starts.
A machine installed with an older version keeps its old log file until you run `runos vpn install`
again.

**Nothing secret is written to the log or to a report.** Logs and reports are redacted before they are
written: API keys and tokens, bearer and basic credentials, session cookies, signed URLs and
tokens in a URL path, WireGuard and PEM private keys, and long opaque tokens. Account, device and
cluster ids stay, because a report needs them. On a machine with a control-socket group the log is
readable by that group only, and the daemon refuses to write to a log it does not own or that is a
link.

**Windows: the folder that holds the device's private key is now locked down.** Before this release any
local user on a Windows machine could read the VPN state file, which holds the device's private key,
because the folder inherited read access for all users. The folder is now full control for SYSTEM
and Administrators only, apart from read access to the folder itself, the control socket and the
log. The change is applied the next time the daemon starts. If other people use the machine, update
and restart the VPN service, and re-enrol the device if you want a fresh key.

## v1.20.0

`runos deploy` and `runos apps diff` no longer report drift when the yaml omits `standardHttps` and the server holds the default (true). A deploy after a failed first deploy now proceeds. A server value of false still reports drift, and `runos deploy` now refuses it: omitting `standardHttps` would turn standard HTTPS back on. Set `standardHttps: false` on the port to keep it off.

`runos deploy` now judges the nginx hint on the final build stage. A non-root nginx image that ships its own nginx config gets no warning. A non-root image with the stock config gets a softer check-the-port warning. Root still gets the crash warning.

`runos services sync` now sends an empty JSON object when a new service uses only server defaults. A bare node affinity key no longer blocks that creation.

`runos services diff` now compares service settings rather than YAML text. A bare node affinity key, a comment, a different key order, or an equivalent numeric spelling reports in sync. Previews omit equivalent numeric values beside actual edits. Actual edits and pin removals still report drift. `runos services pull` still requires `--force` before overwriting any changed local text.
`runos services sync` now omits a bare node affinity key when creating a service from YAML. Explicit empty and nonempty affinity lists keep their meaning.

`runos services sync` now leaves a stored node affinity pin unchanged when its YAML key has no value. An unrelated service edit can apply without sending a null pin. Deleting the key or setting an empty list still clears the pin.

**One sign-in reaches every account your login is a member of.** An account can now be shared with
several logins, and one login can belong to several accounts. `runos login` (and `login preauth`)
asks conductor which accounts the login belongs to (`GET /user/accounts`) and saves the sign-in for
each of them, so `account switch` to any of them needs no browser. The account the sign-in names is
only your default landing account.

`account switch <id>` that goes through the browser no longer fails with "does not match" when the
sign-in lands on your default account and the login is a member of `<id>`: it opens `<id>`. An
account you joined after signing in is opened with your current sign-in, again with no browser.

A saved sign-in whose login is no longer a member of the account does not switch. The CLI leaves the
active account as it was and says how to sign in with a login that is a member. When conductor's
membership list cannot be read, the switch goes ahead and says it could not confirm the membership.
Conductor still refuses a non-member on every request.

Each saved sign-in now keeps its Firebase project, and a switch restores it with the token. A saved
personal access token is never replaced by a browser sign-in. `account list` joins the local list
with the membership list when signed in, and shows each account's name, your role in it, and your
default account (JSON: `label`, `accountRole`, `isDefault`). Leaving an account is
`runos account leave`, which the command manifest provides.

After a successful `account leave`, the CLI forgets the saved sign-in for that account. When it was
the active account, your sign-in moves to the default account conductor names, and the CLI says so.
When conductor names no default account, the CLI signs you out of that login and says so. Before,
the left account stayed active and the next command was refused. `account list` no longer shows an
account your signed-in login has left, unless an API key or another login's sign-in is saved for it.

**Switching account no longer signs you out of the one you left.** The CLI kept one refresh token,
so switching overwrote it: moving to a second account ended the first account's session, and every
switch back meant another browser round-trip even seconds later with a token that had an hour left
on it. Each account now keeps its own credential, so `account switch` uses the one already on disk
and says so ("used the saved sign-in"). Moving between a provider account and the tenant account
it allocates to costs no sign-in at all.

The browser is still the fallback and nothing about it changed. Switching to an account with
nothing stored, which is every switch on the first run after this upgrade, opens the browser as
before. A stored credential is USED rather than merely inspected, because a refresh token can be
revoked or expire and spending it is the only way to find out; when it turns out to be dead the CLI
says so, leaves the active account exactly as it was, and signs in.

Switching to the account you are already on is a no-op that says so, instead of opening a browser.
It used to sign in again, on the theory that people run it to refresh a session; reported straight
away as reading like the CLI had lost the session it had just used. Refreshing a sign-in is what
`runos login` is for. The credential is still exercised, so an account whose token has actually
died still signs in rather than being told "already on it" by a CLI whose next command will fail.

`runos login` stores its credential against the account it signed into, so a later switch to that
account uses it. `logout` clears every stored credential, not just the active one: signed out means
signed out, and a leftover credential would let the next switch sign you back in without asking.
`account forget` takes that account's credential with it.

Storage eviction confirmations now resolve hostname targets before asking for approval.
The prompt and non-interactive refusal show the full current node ID and usable name.
Device cleanup IDs remain visible when current node records are missing or unavailable.
The confirmation distinguishes remaining device records, complete absence, ambiguous hostnames,
and failed lookups. Cleanup wording applies only to device records matching the selected hostname.

**Node deletion now separates acceptance from machine teardown.** Immediate deletion output keeps
the teardown reference, while history and job output show each node's full id, acknowledgement
state, reason, remedy, and independent provider result. Pending or unknown acknowledgement no
longer reads as completed machine teardown. JSON and MCP output keep the complete API response,
including fields that this CLI version does not yet know.
Job details and lists retain their status and errors beside teardown outcomes. Unrelated job
follow output keeps its existing completion wording. History pagination keeps the operator's
filters and scope, and confirmed server destruction removes local cleanup advice.
When follow finishes, current teardown outcomes and their read commands appear after the final
work-item logs, including outcomes that stayed pending throughout the job.

**Virtual machines are an account MODULE now, so the CLI serves each account only the commands it
may call.** A module governs one whole capability across the Console, the CLI, the MCP tool list and
the API at once. `virt` is the first, and it is premium: off until someone switches it on. Conductor
serves the command list per account, so the CLI stops carrying its own idea of what a VM account
looks like.

**The manifest is fetched per account.** The loader asks `/:aid/cli/manifest-version` and
`/:aid/cli/manifest` first, and retries the unscoped route on a 404 and on a 404 ONLY, so an older
conductor still serves this CLI while a 500 stays the error it is. Each of the two routes falls back
on its own, because they ship independently. The account id is cached in `~/.runos/manifest.account`
beside the manifest: two accounts have two different command surfaces, so a manifest cached for
another account is never handed back without a fetch attempt first. When that fetch fails the cached
manifest is still returned, because the CLI fails open and conductor refuses what it must.

**The served version carries the enabled module set as semver build metadata**, `45.3.0+virt`. The
CLI compares it as a string, which it already did, so a module toggle changes the string and
triggers a refetch. Nothing parses it.

**A module toggle refreshes the MCP tool list in the same session.** `account_modules_enable` and
`account_modules_disable` refetch the command list and emit `notifications/tools/list_changed`, but
only when the version actually changed, so no client re-reads hundreds of tool definitions to find
nothing new. A refetch that fails names `manifest_update` rather than turning a toggle that already
succeeded into an error.

**`runos_tools_enable virt` is gone.** The VM surface used to be hidden on a KubeVirt-installed flag
and a hardcoded list of VM command groups. Both are deleted: the gate is conductor's now, and a
second copy of that decision in the CLI would drift from it. The spelling is refused rather than
silently ignored, so an agent reading an older document learns it has changed. The managed-service
scoping is untouched.

**Two refusals name the fix.** A route whose module is off answers 403 `module.not_enabled`, and the
CLI renders it as one line naming `runos account modules enable <key>`; under `--json` the envelope
keeps `code` and `module` for a machine consumer. Separately, a command absent from the account's
manifest never reaches its route at all, because the cobra tree is built from that manifest. The old
wording concluded it "really does not exist" — true evidence, wrong conclusion. The CLI now checks
the unscoped manifest, and when the command exists there it names the enable command instead.

**A gate takes a leaf, not always a whole group, and the hint follows it either way.** `runos
vm-groups list` loses its entire group and cobra says `unknown command`. But `runos vms list` keeps
its parent, because `runos vms ssh` is a built-in rather than a manifest row, so cobra printed the
`vms` help and exited **0** — a success code for a command the account cannot run. `runos nodes
virt-shape --nid <id>` kept `nodes` and reported `unknown flag: --nid`, blaming the flag for a
missing command. Neither message carries the path, so the CLI now recovers it from the command line
itself: all three exit non-zero and name `runos account modules enable <key>`. A real typo or a
positional argument still says nothing about modules, because the unscoped manifest has to define
the path before the module is ever mentioned. It also COSTS nothing: the CLI probes on the failure
path only. A command cobra RAN is never probed, because a runnable command took the leftover tokens
as positional arguments and did what you asked, so `runos vms ssh myvm` and every `<TAB>` shell
completion make no extra request at all. A command cobra REFUSED still gets the hint, including
`runos nodes virt-shape --nid <id>`, because that is the failure the hint was written for.

**The release record branch is read and moved in one place.** The pipeline pushed the shipped
commit straight at `refs/heads/<record>` and then ran `git fetch origin <record>`, which moves
`FETCH_HEAD` and the remote-tracking ref and nothing else, so the local branch never moved. The
preflight in `scripts/release.sh` read that local branch, and a release from the persistent host
died with "`deployed` is not in sync with origin/deployed" — or, when the local branch was absent,
skipped every record-branch check in silence. The rule now lives once, in `scripts/record_ref.sh`,
which the preflight, the pipeline step and the manual record step all call. Origin is the
authority, so a stale local copy is a warning the advance repairs rather than a failed release: the
old local-vs-origin refusal is deliberately gone, because no check reads the local copy any more.
The shared `deployed` is still REFUSED when origin's copy is not an ancestor of dev, and a release
still stops when origin cannot be reached at all, because the check fails closed rather than
reading a transport failure as a first release. An
objective-scoped record ref (`deployed-rc/obj-N`) is exempt from the ancestor test on purpose,
because a release candidate records an unmerged branch, and the run says so in its output. The
advance now states the value it expects to replace in its `--force-with-lease`, which a bare lease
cannot do on a single-branch clone, and it prints the local and remote values and fails if they
disagree. `make replay-record-ref` rehearses all of it in a scratch repository, including every
refusal.

**A release candidate now reaches the people already on one.** `runos update` compared versions by
truncating at the first `-`, so every identifier after it was thrown away and `1.20.0-rc.2` was not
newer than `1.20.0-rc.1`. Measured on dev with the checksum-verified rc.1 artefact while dev
advertised rc.2: `runos update --check` answered "The CLI is already up to date." Advertising an RC
therefore reached nobody on an earlier RC of the same train, and the same function sits behind the
update nag and the desktop installer. The comparison is SemVer 2.0.0 precedence now: build metadata
is dropped, the numeric core decides, and the pre-release identifiers break a tie on an equal core,
comparing left to right, numerically where both are all digits, with a numeric identifier ranking
below an alphanumeric one and a longer list winning an equal prefix. So `1.20.0` beats
`1.20.0-rc.2`, `1.20.0-rc.10` beats `1.20.0-rc.2`, and no version is ever offered a downgrade. This
is NOT the manifest version rule: `45.3.0+virt` is still compared as an opaque string, because there
the build metadata is the module set and a change in it must read as a change.

**The destructive confirmation for a node now names the node.** `runos nodes delete <node-id>` and
`runos nodes drain <node-id>` printed the node id alone, so the one line you read before an
irreversible command never told you which machine that node id was. Both now print the node id and
the node name together, as `nid=<node-id> name=<node-name>`. The node id stays on the line, because
you type the node id and can mistype it. The refusal you get with no terminal attached carries the
same text, so a script and a person see the same target. When the name cannot be read, for any
reason, the line falls back to the node id alone: no warning, no error, and no delay, because the
whole lookup gives up after two seconds. A node with no assigned name prints the node id alone too,
which is what the Console does. The `--yes` flag is unchanged and makes no lookup at all.

**A destructive command that takes the node as a FLAG now names the node too.** The line above
covered a command that takes the node id as a positional argument. A command that declares no
positional target instead lists its changed flags, and that list never carried the node name. So
`runos storage-groups wipe-device --nid <node-id> --device-path <path>`, which destroys every byte
on one disk of one machine, named no machine at all. It does now, and so does `storage-groups
evict-node` and every `maintenance-scripts <script> run`, which cordons, drains or reboots the box.
The node name lands on the node id entry and nowhere else: `nid=<node-id> name=<node-name>
device-path=<path>`. A maintenance script carries the node id under a different body key, and the
CLI spells it `--nid` like everywhere else, so the prompt names the node there too. Everything the
line already did is unchanged: a secret-shaped flag value still prints as `<redacted>`, a prompt
that shows no node id keeps its exact text, and a prompt built from a positional target is
untouched. The fallbacks are the same as above and there is still only ONE lookup per prompt,
however many flags the line lists, so a target line never multiplies the two second wait.

**Conductor's advisory warnings are printed as warnings on every command, not buried in the table.**
When conductor wants an operator to know something about the change they just made, it returns
`warnings`, an array of plain strings, in the response body of that call. Only `runos deploy` ever
read it. Every other command goes through the manifest-driven path, which had no idea what a warning
was: on an object-shaped response the advisory came out as one more aligned `warnings: ...` data row
among the fields, and on a list-shaped response the envelope unwrap threw it away without a trace.
With `--follow`, whatever it did manage to print scrolled off under the job progress. So an operator
enabling KV-aware routing on a vLLM lane whose served model name is not a HuggingFace hub id, a
combination that can stall the router's request loop until its liveness probe kills the container
(objective 92), had no way to be told at the moment they made the change.

Now every manifest-driven command prints one `Warning: <entry>` line per entry on standard error,
before the response is rendered and before the first job-progress line, in the same words and on the
same stream `runos deploy` has always used. The key is then suppressed from the plain-text table so
the same text is not shown twice; the six live commands that already declared the field (`apps add`,
`apps update`, `services umami add`, `services umami update`, `nodes configure-gpu-shape`,
`storage-groups delete`) show their advisories as warnings instead of as a row. `--json` is
deliberately untouched: standard output is still exactly what conductor sent, `warnings` included,
so scripts and the MCP tool path keep the machine-readable form. The renderer is keyed on the shape
of the response and on nothing else, so it works for any command conductor ever adds an advisory to,
with no CLI release. The singular `warning` string is not touched at all, and the one-shot-token
banner on `account api-keys add` prints exactly as it did. The CLI renders conductor's text and
decides nothing: whether to warn, and what to say, stays conductor's.

**`runos services sync` surfaces the same advisory.** The declarative path applies its plan through
a different entry point than the one every typed command uses, and it reads only the ids out of the
response, so it printed `Sync complete.` and nothing else when conductor had something to say about
the change. It now prints the same `Warning:` lines, from the same renderer, before the completion
message. That matters because a checked-in yaml is how a served model name or a replica count
usually gets changed, which is exactly the change conductor warns about.

**A status column no longer eats everything but the state.** The table renderer summarised any
nested object carrying a `state` key down to the state, or the state and the message, and threw
every other key away. Every RunOS status sub-object carries `state`, so the moment a service status
gains the failing backing service's name, type or reason, exactly that attribution was discarded in
the one place an operator scanning a list would look for it (objective 93). The three summary
patterns — `link`/`name`, `state`/`message`, `desired`/`ready`/`available` — now fire only when the
object carries NOTHING BEYOND the keys the summary spells out; anything richer falls through to the
lossless `key=value` rendering that was already there. That rendering now leads with the keys the
summaries consume — the state first, then the message — and alphabetises the rest, so that in a
narrow table column the health verdict is what you read and the extra attribution is what gets
elided, rather than the other way round. An object the summary already described in full renders
byte for byte as before, so `runos apps network-access`, the `replicas` block and a plain `state`
cell are untouched. `--json` was never affected and is unchanged.

**The claim that an enriched status survives the CLI is now checked in rather than assumed.**
`testdata/status/status-commands.json` is generated by `scripts/status_command_set.py` from a live
manifest fetch and lists every command that returns a service status read — every path ending in
`status`, plus the cluster deployment-readiness reader — with its declared output type and fields.
The tests iterate that file rather than a hand-written list, feeding each command three enriched
payload shapes and asserting every key and every value reaches the plain-text output, including the
failing backend's name and type.

**A field you delete from a service yaml is removed on the cluster again.** `runos services sync`
built its patch body from the keys your file still carried, so a line you deleted never reached the
wire at all. That still removed the value, but only because the API read a missing key as "clear
it", and that reading is what made an unrelated edit destructive: changing only `replicas:` sent a
body with no node-affinity pin in it, the pin is part of the pod template, and the controller
replaced every pod of a pinned lane. Omitting a key now preserves whatever the cluster holds, so
sync spells a removal out instead: it sends the field's empty value for a key you deleted. Your
file is desired state again, and a replica change is just a replica change.

Sync sends an empty value only for the fields the manifest marks clearable (the node-affinity pin,
today), and it reads that marker from your cluster's own manifest on every run, so nothing is
cleared unless conductor says it may be. A field that is not marked is never cleared by omission:
delete the `replicas:` line and the replica count is left alone rather than taken to zero. Each
removal is named on its own line under a `removed` heading in the plan, before you confirm, and
`--json` carries the same names in `removals`. `runos apps sync` is unchanged and keeps its own
rule, where omitting a key still clears it.

**Running an older command line against the updated API? A pin you delete from a file now stays on
the cluster.** Nothing fails and nothing warns: the sync just leaves the pin where it used to
remove it. Upgrade the CLI; until you do, write `nodeAffinityTags: []` in the file rather than
deleting the key.

**`runos config set` works on a fresh machine and never fails silently.** With no config file,
every failing command exited 1 with empty output, including the `config set` that moves the CLI
off production, so a setup runbook could believe it moved while the CLI stayed put. A failing
command now prints its error, and `config set` creates the file with only the key you set.

## v1.19.1

**Every MCP tool now carries a `readOnlyHint`, so a client can tell a read from a write.** The
server emitted no annotations at all, on any of its 315 tools. Measured in Cursor 3.18.9: its
per-server panel has a "Writes" policy, and with nothing to classify on it treated the entire READ
server as writes. Setting that policy to "Don't allow" disabled all 315 tools and the panel read
"0 tools enabled", so a user who picked the cautious setting lost the whole read-only surface. That
is the opposite of what the four-server split exists to communicate.

**The serving tier decides it, not the HTTP method.** The per-server allow-list is the real access
boundary, so a command carried by a read tier cannot write whatever verb it uses. Seven genuine
reads are POSTs because they need a request body, `virt/config-diff` and
`storage-groups/inspect-device` among them, and keying on the method alone left all seven marked as
writes. A `DELETE` on a write tier additionally carries `destructiveHint`, reusing the same
`dynacmd.IsDestructiveCommand` rule the CLI's own `--yes` gate uses, so the hint cannot drift from
the confirmation it mirrors.

**No tool is left unannotated, because absent and false do not mean the same thing to a client.**
Absent is "unknown"; an empty block asserts "this is not read-only". The hand-written tools that
write to the user's workspace rather than the cluster (`apps_pull`, `services_pull`,
`manifest_update`) carry that assertion explicitly, as do `deploy`, `run`, `apps_sync`,
`services_sync` and `services_harbor_build-image`.

Measured across all four servers after the change:

    server            tools  readOnly  destructive  unannotated
    read                315       312            0            0
    sensitive-read       31        30            0            0
    write               313         4           81            0
    sensitive-write      51         4           13            0

The four read-only tools on the write servers are the diffs and `jobs_follow`, which read wherever
they are served.


## v1.19.0

**Cursor is the fifth `runos mcp configure` target.** It writes `.cursor/mcp.json` in the current
directory, declaring the four RunOS servers, which scopes the tools to that project. It also writes
`.cursor/hooks.json` and `.cursor/hooks/runos-guard.sh`, so Cursor asks before every call to
`runos-sensitive-read`, `runos-write` and `runos-sensitive-write`. Cursor has no per-server switch in
`mcp.json`, so all four servers load unless you pass `--read-only`, which declares the read server
alone and removes the other three if an earlier run declared them.

**The guard parses the payload rather than scanning it.** The script pipes Cursor's payload to
`runos mcp cursor-guard`, which reads it with a real JSON parser and answers on the top-level
`mcp_server_name`. A text scan cannot do this safely: `tool_input` is written by the model and RunOS
write tools take free-form string maps, so a decoy `mcp_server_name` nested inside `tool_input` reads
the same to a regex as the real key. The decision keys on the server name and never on a tool list,
because RunOS moves a tool between servers when its risk changes and a tool list then goes stale.

**Three outcomes, and the last one is deliberate.** A RunOS server that carries risk gets `ask`. Any
other named server gets `allow`, because the hook fires for every MCP server in the project and must
not block somebody else's. A payload with no server name the guard can read gets `ask`, so a Cursor
that ever renames the field makes noise instead of a silent hole.

**The guard is registered `failClosed`.** Cursor lets a hook that crashes, times out or prints invalid
JSON allow the action through. This hook is the only brake on the write servers, so it blocks instead.
While it is broken it blocks every MCP call in that project, including another tool's servers.

**The command converges on the whole state, every run.** It checks and repairs the server
declarations, the hook registration and the guard script together, and reports what it changed. A
project whose guard was deleted, whose hook registration was lost, or whose committed `.cursor/mcp.json`
points at another machine's binary, is repaired rather than skipped. A run that finds everything in
place changes nothing and says so.

**Nothing is written until both files parse.** An unreadable `.cursor/hooks.json` used to be found
only after `mcp.json` had already declared four servers, which left the project loading them with no
guard registered. Both files are now read and parsed before either is written. The JSON literal `null`
is read as an empty object instead of panicking with a Go stack trace.

**It asks before it writes, and it refuses on Windows.** A typed confirmation lists what each server
can do, that all four load, and that the guard is a Cursor editor feature a terminal client may not
run. `--yes` skips it. The guard is a bash script, so the command refuses on Windows and names the
reason, rather than reporting success over a hook Windows cannot execute. `--read-only` works there.

**A configured project keeps what it already had.** Both files are merged rather than replaced, so a
server or a hook another tool put there survives, and the guard is registered once however often the
command runs. A file that does not hold a JSON object is named in the error and left on disk.

**The closing message no longer claims access the user does not have.** It says "run `runos login`"
when there is no credential on hand, instead of "Cursor now has access to RunOS tools".

**`runos mcp configure` with no target lists the targets it actually has.** The list was written out
by hand beside the four handlers, so a fifth target could ship without appearing in it.

**The Cursor guard no longer misses a RunOS server with a word in front of its name.** Recognition
was anchored on a prefix, so `runos-write-prod` was caught and `prod-runos-write` was not. Measured
against the built binary on a live write server: `prod-runos-write`, `acme-runos-sensitive-write`,
`team/runos-write` and a name carrying a leading zero-width space all returned `allow` with no
prompt. Prefixing an account, an environment or a company onto a copied entry is at least as
ordinary as appending one. A name that carries `runos` but neither `write` nor `sensitive` is still
somebody else's server and is still allowed, and that case is pinned.

**A failed build is no longer a deploy you are behind.** A build that fails still registers its
uploaded source archive, and the pre-deploy drift gate counted it, so the next deploy was refused
with "newer source archives exist on the server ... deploying now would overwrite changes that
aren't in your local files". Both sentences were false: that archive WAS the user's own files, and
the printed recovery would have overwritten the working tree with the source of a failed build. The
NEWER count now skips an archive whose build failed, and only that count: the recorded id still
resolves, because the default deploy path records the failed upload in its own sidecar. An absent
build status is UNKNOWN, never failed, so an old archive with a purged build row still protects a
teammate's deploy.

**A VPN failure at daemon start no longer wedges the tunnel forever.** The daemon polled once and
started its retry loop only on success, so the FIRST poll failing meant no retry loop was ever
created. The daemon starts at boot from a LaunchDaemon, where it races the network stack, and losing
that race is the ordinary case. Measured: the interface up with no address and no routes, a valid
session, the last poll frozen at daemon start, and an error naming a DNS failure that had cleared
minutes earlier. Only a manual `vpn up` or a service restart recovered it. The loop now starts
before the first poll; the error is still reported, but the daemon keeps trying while it does.

**`vpn status` no longer calls a tunnel that carries nothing "up".** It printed `VPN: up on <iface>`
above `Private DNS: unavailable - the VPN is down`, and a reader takes the state from the first
line. A failed last poll with no clusters means no state has ever been applied, and the headline now
says NOT CARRYING TRAFFIC and names the error. A converged tunnel with one transient poll failure
still has its clusters, so this does not fire for a blip.

**The VPN daemon writes a log worth reading, and `runos vpn logs` prints it.** The daemon's output
always went to a log file, but almost all of it was macOS `MallocStackLogging` chatter and the
failures that mattered wrote nothing: on one machine, 582 KB holding a handful of useful lines. The
daemon now records transitions and failures, including the RECOVERY with how long it took and how
many attempts it cost, which is the line a support conversation needs. A steady state writes
nothing, and a repeated failure logs once rather than once per poll. Session tokens, keys and the
tunnel configuration are never written, and a URL's query string is stripped because that is where a
signed URL carries its credential. `runos vpn logs` prints the file with the OS noise removed and
needs no root, so a person can produce their own logs.

**The leak gate catches two kinds of secret it used to walk past.** It did not know the
`runos_pat_` shape, so a RunOS token pasted into a tracked file passed. And it silently SKIPPED any
file that is not valid UTF-8: a token in a utf-16, latin-1, utf-32 or NUL-padded file passed as
clean while the same token in a plain file was caught. Both are closed, and a new
`scripts/unscannable_check.py` fails the build when the repository holds a file the scanner cannot
read at all, which is how the second hole was found.

## v1.18.4

**Installing the VPN service from a root shell no longer makes its control socket unreachable.** The
group that may open the socket is taken from the person installing, and `sudo` reports that person
in SUDO_USER. Running `sudo runos vpn install` while already root reports root, whose own group
contains nobody else, so the daemon installed, started, and could not be reached by the person who
installed it. No path now hands the socket to root's own group.

## v1.18.3

**`runos vpn restart` no longer leaves a config file behind when run as root.** It was missing from
the list of VPN commands that skip the config and manifest fetch, alongside `daemon`, `install` and
`uninstall`. Those run as root and touch only the OS service, so fetching a config for root's own
home writes a file that belongs to nobody. Worse, when that fetch could not complete the command
failed before restarting anything, so an administrator password could be given for a restart that
never happened. This matters now that RunOS Desktop offers the restart behind a password prompt.

## v1.18.2

**The VPN control socket now reaches the person who installed it.** Two macOS users reported that
after installing, every command answered "the RunOS VPN service is not running. Run 'sudo runos vpn
install' first." The service was running the whole time: their socket belonged to `wheel`, which on
macOS holds only root, so every connection was denied. Reinstalling recreated the same socket, so
the advice could never work.

The group is derived from whoever installs. Installing from a root shell, `sudo -i` or a
provisioning script left no trace of the real user, and the fallback then used root's own group,
which by definition excludes everyone else. It now uses the machine's administrators group instead,
and `runos vpn install --socket-group <group>` overrides it.

**A machine already in that state repairs itself.** The VPN service checks its socket every time it
starts and puts the group right when it cannot reach anybody, so one `sudo runos vpn restart`, or
the next reboot, is enough. No editing of service files. A group you chose yourself is never
overridden.

**"Permission denied" no longer reports as "not running".** A socket that exists and refuses you is
the opposite of one that is absent, and the two have nothing in common to do about them. The message
now names the group the socket actually has and the remedy that works on your machine.

**The VPN service logs what it did.** It recorded nothing of its own before, so nothing anywhere
said which group the socket had been given; every line in its log came from the tunnel engine. It
now records the socket's path, mode and group at every start.

## v1.18.1

**A failed sign-in now says what actually failed.** It classified from the error's text: a transport
failure meant the network, and anything else meant a refusal. So Google being down, a proxy
answering in its place, and a Firebase API key Google will not take all reported "Your session has
ended. Run 'runos login' to sign in again." Two of those cannot be fixed by signing in, and one of
them is a loop with no exit. The decision now happens where the reply is actually read, on the
evidence Google's own error envelope provides, measured against the live endpoints. A reply that did
not come from Google is named as such rather than blamed on your sign-in.

A refresh that returned 200 with no token in it used to hand back an empty token and no error at
all. That token then went to conductor, which answered 401, which read as a refusal: one piece of
network interference became a false sign-out two hops later.

**The VPN daemon needs conductor's own refusal before it treats a 401 as a sign-out.** That response
is terminal: the tunnel comes down, the interface is torn down, and the poll stops until somebody
runs `runos vpn up` by hand. Anything in the path that can answer 401 could trigger it. Conductor
sends an error envelope with every 401 it produces, so its absence now means something else
answered, and the tunnel stays up.

**`runos login` into a different account takes the previous account's tunnel down.** Every other path
that changes identity already did: `runos logout`, `runos account switch`, and the confirmation
inside `runos vpn up`. Login did not, so a tunnel opened on one account carried on routing that
account's traffic under a superseded identity.

**`runos update` asks for a VPN restart when there is actually one to do.** The notice compared the
daemon against the version compiled into the running process, which installing an update does not
change, so on the ordinary machine it went quiet on every real update. That is the one case it
exists for.

**`runos status` no longer reports a VPN account mismatch for a tunnel that is down.** After an
account switch the daemon keeps the previous account id, so every status claimed the VPN was still
signed in to it, about a tunnel carrying nothing.

**`runos logout` and `runos account switch` no longer say they disconnected a VPN that was not
connected.** The daemon answers a `down` whether or not there was anything to take down, and both
read that as a disconnect.

**`runos vpn status` stops sending a personal access token holder to `runos vpn up`.** A tunnel is a
person's 24-hour session, so that command refuses a PAT as its first act, which made this the
permanent and unhelpful answer on a PAT-only machine.

**`runos vpn up` no longer panics when a re-enrolment needs a fresh sign-in.** After rotating a
revoked key it dropped the flag saying a sign-in was needed and dereferenced a nil device, so the
command died with a Go stack trace instead of asking for one.

## v1.18.0

**`runos update --check` now says whether an update is waiting, as a flag.** It could not be
branched on before. With `--check`, `updated` is false whether you are current or six versions
behind, because the check never installs anything, and `version` reported the LATEST in both cases
rather than what you have, so there was nothing to compare it against. The only difference between
"you are up to date" and "an update is waiting" was an English sentence, and for RunOS Desktop the
two payloads were byte-identical, so it could not tell at all. `updateAvailable` is the verdict and
`currentVersion` is what is installed. `updated` and `version` keep their old meanings, so an
existing reader is unaffected.

The desktop verdict uses the same rule the installer uses, so a check can never offer an update that
would do nothing, or hide one that would have worked.

## v1.17.0

**Signing in and connecting the VPN are now two different things.** They were one, and it showed:
`runos status` could report `"authenticated": false` beside `"vpnRunning": true` from a single
invocation, because the CLI's credential and the VPN daemon's session were separate states with
nothing keeping them honest. Signing in is `runos login`. Connecting is `runos vpn up`, and it
consumes a sign-in rather than creating one.

**`runos vpn up` on a signed-out machine says so.** It resolved your credential before it decided
anything, so with none on disk it exited with the remedy on stderr and nothing on stdout. Anything
driving it, RunOS Desktop included, saw an empty stream and a failure it could not explain. It now
answers with a sentence naming `runos login`, and emits it as an event under `--json`.

**Connecting after an account switch works the first time.** Conductor mints a VPN session only
from a recent sign-in. On refusal the CLI signed you in and retried only the session mint, carrying
a device id enrolled under the previous account into the new account's URL, which conductor answers
404 for. That was the "sign in twice" everyone hit. The device key and the device id are both
account-scoped, so the whole sequence now runs again after a sign-in. A sign-in that lands on a
different account stops and says which account you are on.

**A tunnel never comes up on a key the account never enrolled.** The daemon asked for the account's
identity through a call that MINTS a keypair when there is none, so an account switch could start a
tunnel with a key conductor had never seen. The interface came up, the clusters listed, and nothing
routed, which is the worst way for it to fail. It now refuses, which is one command from working.

**`runos logout` takes the tunnel down with it.** The VPN session lives in a root daemon that
clearing a JSON file cannot reach, so a signed-out machine kept carrying traffic on the account it
had signed out of. It keeps this machine's device key: enrolment is idempotent on the public key, so
throwing it away would enrol a new device and leave a dead row on your account every time you
signed out.

**`runos vpn logout` is now `runos vpn forget-key`.** It never logged anybody out. It throws away
this machine's VPN key, which is irreversible and puts a new device on your account, and it sat one
word away from `runos logout`, which does end your identity. Its confirmation said "not reversible
without a fresh sign-in", which was wrong twice. `vpn logout` still works as a hidden alias.

**`runos account switch` no longer turns the VPN on.** It enrolled, minted and connected without
ever asking whether the tunnel had been running, so switching account on a machine with the VPN
deliberately off turned it on. A change of account now takes the tunnel down and leaves it down.
Re-authenticating the same account leaves it alone.

**A default cluster does not survive a change of account.** Cluster ids are account-scoped, so one
carried across a sign-in is not stale, it is guaranteed wrong, and every command without `--cid`
failed with a 404 about somebody else's cluster. Signing in to a different account clears it, and so
does signing out. Re-authenticating the same account keeps it.

**`runos status` stops claiming a sign-in it has not confirmed.** A refresh against Google proves
Google still knows you; whether conductor accepts the token is a different question, and any 401
other than an expiry was being filed as "nothing learned". A refused credential is now reported as
refused, and the message names the environment doing the refusing, because being signed in to
another environment is the usual cause.

**A network failure is no longer reported as being signed out.** A ten second timeout reaching
Google's token endpoint was reported as `authenticated: false` with the raw Go error, request URL
and API key rendered into whatever was displaying it. It now reports `authErrorKind: network` with a
sentence carrying neither, and keeps a redacted detail for diagnosis. Conductor is not in that path
and never was.

**A 401 gives advice about the credential you are actually using.** Every 401 printed the same three
lines about personal access tokens, so somebody on a browser sign-in was told to audit an API key
they did not have, and the one command that would have helped was not among them.

**`runos vpn status` points at a command that can work.** Signed out, it said "run 'runos vpn up'",
and `runos vpn up` then refused for want of a sign-in.

## v1.16.0

**VM consoles and workspaces now connect straight to the cluster, not through the RunOS API.** A
serial console, a VNC screen, an SSH session and a workspace terminal all go from your machine to
the cluster's own front door on 443, the same path `runos shell` already used. The API is asked for
a short-lived pass and the cluster's address, nothing more, and it never sees the session's bytes.
Update to this version or newer: an older CLI asking the API to relay a VM console now gets a clear
"update to v1.16.0" refusal instead of a silent failure.

`runos vms ssh` and `runos vms console` open the same way as before; what changed is underneath
them. A pass names one person, one machine and one purpose, lasts about a minute, and works once, so
a captured pass is spent and stale before it is useful. An SSH session can only ever reach port 22
on the guest; there is no field in which to ask for another port.

**A refused or interrupted session now says what happened.** A gate that is restarting says so and
tells you to retry; a pass that was already used, or minted for another cluster, says that instead
of printing a raw frame error. The advice to "reset the key in the console" is gone, because the
shared key it referred to is gone.

**A sign-in now expires, and the CLI says so plainly.** Conductor bounds a Firebase session on
`auth_time`, 24 hours by default, and then answers `401` with `code: auth.session_expired`. Until
now the CLI never asked conductor whether the session was still accepted. It reported
`authenticated: true` off a Firebase refresh, which still succeeds against Firebase, while every
command failed, so a person was told they were logged in while nothing worked. `runos login` now
asks conductor directly, `runos status` reports `sessionExpired` as its own flag, and an expired
session prints as a state rather than as an `Error:`. Personal access tokens are exempt, so
automation does not expire on a person's clock.

**`runos vpn up` signs you in instead of giving up.** `enrolDevice` is its first conductor call, and
it turned any refusal into a returned error, so an expired session ended the command rather than
starting the sign-in that would have fixed it. The VPN display tells the truth alongside it: a
cluster row no longer says "connecting..." when the session is gone, the summary no longer leads
with "VPN: up", and `peerUp` now means the tunnel is carrying traffic rather than that a peer is
configured.

**`runos login` shows the device code before it opens the browser.** The browser used to open first
and take the screen with it. The code and the verification link print first, the sign-in reports its
progress as events, and `--no-browser` leaves opening the link to you.

**The MCP server carries the recovery steps on an expired-session refusal**, so an agent that hits
one is told what to do instead of improvising.

**A leak gate now blocks credentials and new internal identifiers from this public repo.** It runs
on the staged diff at commit time, on the whole tracked tree on demand, and inside
`scripts/release.sh`, where it cannot be skipped.

**Two failing paths skipped their own cleanup**, and the pre-gate workspace dial code is deleted.

## v1.15.0

**`runos shell`** opens a shell in your own workspace on a cluster, the same pod the console's
terminal shows. Run it with no name to see which shells your workspace offers;
`runos shell devops` opens the cluster-tooling one and `runos shell devops -- kubectl get nodes`
runs one thing and exits.

THE CONNECTION GOES STRAIGHT TO THE CLUSTER. The RunOS API is asked for the key and the workspace's
address and nothing else; the bytes go from your machine to the cluster's own front door on 443.
That is deliberate, because a terminal is judged on latency and a relay in the middle adds a hop to
every keystroke. It also means it needs the cluster's own address to be reachable from where you
are, which is exactly what the console's terminal needs.

It opens the `devops` shell, which carries kubectl, k9s and stern. The workspace is created on
first use if you have never opened one, and the first one on a cluster pulls a large image, so it
waits up to ten minutes and says what it is waiting for.

A one-shot returns the command's own exit code, so it can be used in a script. The session carries
no exit code of its own, so the shell prints it and the CLI takes that line off the output. The one
exception is a command that ends the shell itself, such as a bare `exit`, which returns 0.

WHAT YOU TYPE AFTER `--` IS WHAT RUNS, argument for argument, the same as `kubectl exec --`. Your
quoting is kept, so `-- grep "error 500" app.log` searches for the whole phrase. Pipes, redirects
and semicolons are shell syntax rather than arguments, so ask for a shell when you want them:
`-- bash -lc 'a | b'`.

The terminal's width travels with the command, so a wide table is not wrapped at 80 columns.


RunOS accounts are now a CLI-wide local context. The new account commands manage known accounts without retaining inactive credentials.

Every account addition or switch uses browser authentication. An account mismatch stops the change before RunOS stores the new credential.

The VPN daemon now keeps a stable device identity for each account. An account switch preserves other identities.

`runos status --json` reports a CLI and VPN account mismatch when synchronization needs recovery.

RunOS Desktop can now be installed and managed through the CLI on macOS:

```
runos desktop install
runos desktop status --json
runos desktop update
runos desktop uninstall
```

The installer verifies the checksum, GitHub provenance, repository, workflow, tag, and application bundle. The installer replaces the application atomically.

`runos update` updates the CLI first. The command then updates Desktop when Desktop is installed. JSON results report both components separately.

## v1.14.0

`runos vpn` connects this machine to your RunOS clusters over a WireGuard-compatible tunnel, with no config file to manage. Each machine is a device with its own key (generated on the machine, never uploaded) and its own address. A sign-in lasts 24 hours; after that the tunnel is cut and `runos vpn up` signs you in again in the browser.

```
sudo runos vpn install     # once: installs the background service (needs admin)
runos vpn up               # sign in and connect to your default cluster
runos vpn connect <cid>    # reach another cluster
runos vpn status           # the tunnel and each cluster
runos vpn down             # disconnect and end the session
```

The client asks conductor what it should reach and converges to it: one WireGuard interface, one peer per connected cluster, routes for each cluster's overlay range, and split DNS so a cluster's names resolve over the tunnel while everything else resolves normally. A cluster with no VPN server, or one you are not connected to, is shown as such rather than hidden.

A tunnel is a person's session, so a personal access token cannot bring it up; `runos vpn up` runs the browser sign-in.

The service runs as a launchd daemon on macOS, a systemd unit on Linux (split DNS through systemd-resolved) and a Windows service (split DNS through NRPT rules); the Windows archive ships `wintun.dll` beside `runos.exe`, and `runos update` keeps the two together. When an operator moves a cluster's VPN server to another node (`runos services wireguard <id> move`), a connected client follows the new endpoint on its next poll without a command.

Requires conductor with manifest 38.12.0 or newer (39.1.0 for `services wireguard move`).

## v1.13.0

`runos vms ssh <vmid>` opens an interactive SSH session on a virtual machine, or runs one command on it. RunOS never gives a VM a public address, so this tunnels to the guest's SSH port through the RunOS API and works from anywhere the API is reachable, with nothing configured on the guest and no VPN.

The key RunOS manages for that VM is fetched for the session, written to a private temporary file that is deleted when the session ends, and never added to your agent or your SSH config.

The tunnel is an ssh `ProxyCommand` rather than a local listening port, which means there is no port to collide, nothing left behind if the process dies, and no window where a port is open to everything else on the machine. It also means `scp`, `sftp` and `rsync` work over the same route with no extra machinery:

```
scp -o ProxyCommand="runos vms proxy myvm" file runos-admin@vm:/tmp/
```

Host key checking is off for these sessions on purpose: every VM answers as the same placeholder host through its own proxy, so recording keys would file one VM's under the next VM's name. The transport is already authenticated end to end by a single-use session ticket and the platform's own mTLS to the cluster.

Requires conductor with manifest 35.20.0 or newer.

A failed API call now prints what the server said, not the envelope it arrived in. Before:

```
Error: API error (404): {"error":"VM nope1 not found on this cluster.","code":"vm.not_found","traceId":"a136..."}
```

After:

```
Error: VM nope1 not found on this cluster. (HTTP 404, vm.not_found)
```

The message, the status and the machine-readable code survive; the trace id stays in the body and in `--json`, where it is useful, rather than on every error line. A body that is not the expected JSON (a proxy's HTML error page, say) is still printed in full, because it is the only evidence there is.

## v1.12.2

`apps_sync` no longer 400s when it removes secret/env keys. Sync is a declarative full replace computed from your local files, so a key the server has but your local set lacks is an intentional deletion (already shown in the sync plan's Remove list). Conductor's partial-drop guard (live since conductor 1.9.0) was rejecting those legitimate removals; the CLI now sends `allowDrop` on the full-replace secret/env update so declared deletions apply, while the guard still catches an accidental partial `set`.

Install via `https://get.runos.com/cli.sh?release=v1.12.2`.

## v1.12.1

Richer `runos status` output. When signed in, status now shows the account's company name and website (from the account profile) and resolves the default cluster's display name, rendering `Default Cluster: <name> (<cid>)`. If the configured default cid no longer exists on the account (e.g. after an account switch), status flags it as `(not found on this account)` instead of silently printing a stale id. The Environment line is removed from the human-readable output (users are always on prod, so it was noise); `--json` still includes `environment` and gains `companyName`, `website`, `defaultClusterName`, and `defaultClusterMissing`. All enrichment calls are best-effort with a 10s timeout, so `runos status` keeps working offline.

Install via `https://get.runos.com/cli.sh?release=v1.12.1`.

## v1.12.0

Lowers the MCP read server's documentation gate from 3 topics to 2. After `mcp_bootstrap`, other read tools now unlock once the LLM has read 2 distinct topics (platform-overview plus one task topic is sufficient context; the bootstrap's topic router pulls further reads in via `see also:` links). Pairs with the slimmer conductor bootstrap payload (manifest 32.0.0, `topicKeys` instead of the full topic index) to cut per-session token overhead for MCP-driven assistants.

Install via `https://get.runos.com/cli.sh?release=v1.12.0`.

## v1.11.3

Fixes `runos apps pull` / `runos apps sync` mishandling a port mapping whose `standardHttps` field is absent on the server (legacy app docs). The platform default is public routing (`standardHttps: true`), but the CLI zero-valued the missing field to `false`, so a pull materialized `standardHttps: false` in the local yaml and the next deploy persisted it, silently moving the app off standard HTTPS (443) onto the VPN-only entrypoint. `Port.StandardHttps` is now a pointer with the default resolved everywhere it is read (pull write-out, sync wire payload, drift compare), so absence means `true` and only an explicit `false` opts a port out of public routing. Conductor >= 1.5.2 also always sends the field explicitly; this fix keeps older conductors safe too. Regression tests cover pull materialization, drift compare in both directions, and the sync payload.

Install via `https://get.runos.com/cli.sh?release=v1.11.3`.

## v1.11.2

Fixes a deploy regression introduced by v1.11.1's "fail loud on a missing explicit env file" change: the *second* deploy of an app could fail on its own env file. On first deploy the CLI writes the canonical default `secretEnv:` / `env:` filenames back into `runos.yaml`. On the next deploy those written-back values looked like operator-authored explicit references, so the missing-file guard fired and aborted, even though the default secret file is legitimately absent when an app has no secret vars. A configured value that equals the canonical auto-derived default is now treated as the CLI's own round-trip (non-explicit) and stays exempt from the fail-loud check; a genuinely custom filename keeps the v1.11.1 protection. Regression tests cover the round-trip default, custom-name, and missing-file cases.

Install via `https://get.runos.com/cli.sh?release=v1.11.2`.

## v1.11.1

Bug fixes and licensing.

- **`runos deploy` / `runos apps sync` now fail loud when an explicit `env:` or `secretEnv:` file is missing.** A `runos.yaml` naming a non-existent env file previously deployed EMPTY env vars with no error, e.g. silently wiping `ALLOWED_CIDRS` and disabling an app's in-app source-IP allowlist. Both paths now hard-error on an explicit-but-missing reference (`apps sync` is replace-all, so a typo'd path would have deleted all server-side env vars). Auto-derived default env files stay exempt (legitimately absent on first deploy). Regression tests cover explicit-missing, default-missing, present, and empty cases.
- **`runos nodes delete --follow` no longer errors on a successful synchronous delete.** A plain delete completes synchronously with no job; `--follow` now only waits when the response carries a real `jobId`, instead of failing with "response does not contain jobId" on a delete that actually succeeded.
- **Licensing.** The repo now carries an explicit LICENSE (Elastic License 2.0, source-available) + NOTICE and a README License section; internal AI-assistant files (`.claude/`, `CLAUDE.md`) are no longer tracked, matching the agent repos. No CLI behavior change.

Install via `https://get.runos.com/cli.sh?release=v1.11.1`.

## v1.11.0

Friendlier first run. A fresh install (no `~/.runos`) previously printed two alarming blocks before `runos login` even opened the browser: `Unable to load manifest: config not found ...` and `Note: failed to fetch CLI manifest on first run ...`. Both were expected pre-login states dressed up as failures, with recovery jargon aimed at the wrong audience. The CLI now distinguishes "not signed in yet" from "set up but broken":

- **Welcome on bare `runos`.** A not-signed-in user gets a short welcome pointing at `runos login`, instead of help-text noise or a manifest error. Signed-in users still get the normal help output.
- **Pre-login warnings suppressed.** The manifest "first run" note no longer fires when the only reason the fetch failed is that you have not authenticated yet. The loud `runos manifest update` / recovery diagnostic is now reserved for the genuine case it was written for: signed in, but the manifest still failed to load.
- **Login nudge instead of silence.** A signed-out user who runs a manifest-driven command (e.g. `runos services list`) gets a one-line `Run 'runos login' to get started.` rather than a silent non-zero exit.
- **Manifest warmed after login.** Both interactive and `--api-key` login now best-effort fetch the manifest on success, so dynamic commands work on the very next invocation with no manual `runos manifest update`.

Internally this adds an `auth.ErrNotAuthenticated` sentinel (so the not-authenticated state is detected via `errors.Is`, not string matching) and a network-free `auth.HasCredentials` check. No change to authentication, transport, or any command's behavior once signed in.

Install via `https://get.runos.com/cli.sh?release=v1.11.0`.

## v1.10.1

Restores self-update for old CLI binaries. Releases v1.0.0-v1.6.0 hardcode a `runos-latest-{os}-{arch}` asset name in their updater's download and checksum-lookup paths; the v1.7.0 asset rename to `runos-{os}-{arch}` left those binaries 404ing on every `runos update`. Each release now also publishes a byte-identical `runos-latest-{os}-{arch}` copy (listed in `checksums.txt`, attested like the canonical asset), so a stuck old binary can self-update to current. No CLI behavior change; release-pipeline only. The alias copies are a temporary bridge to be removed once no pre-1.7.0 clients remain.

Install via `https://get.runos.com/cli.sh?release=v1.10.1`.

## v1.10.0

Node affinity round-trip for apps, plus two related fixes:

- **`nodeAffinityTags` in runos.yaml.** Pin an app's pods to nodes carrying RunOS tags (a required nodeAffinity on the Deployment). Entries are tag names: `key` for value-less tags, `key:value` for composite tags (`runos tags list` to discover; the server resolves by exact match and rejects unknown names rather than auto-creating tags). The field round-trips through `apps pull`, drift-detects in `apps diff`, and pushes via `apps sync` and `runos deploy`. Desired-state semantics: omitting the field (or `[]`) clears the pin on the next deploy/sync, same family as `healthCheck` / `deploymentStrategy`. Multiple tags must ALL be on one node (AND, not alternatives). Requires conductor manifest 30.x.
- **`deploymentStrategy` no longer clobbered by sync.** The field was missing from `apps sync`'s drift detection and wire body entirely, so a yaml carrying it never pushed the preset, and a yaml without it silently cleared a console-set preset with no plan line. It now drift-detects and pushes like the other desired-state fields.
- **Inline `envVars:` / `secretEnvVars:` in runos.yaml are rejected** by `apps sync` / `apps diff` with the same fix-it hint `runos deploy` emits (plain env vars live in the `env:` side file; secrets push via `apps env-vars set`). Previously the typed decode silently dropped them, so the vars never reached the container and nothing said so.
- **Deploy prints conductor advisory warnings.** `runos deploy` now surfaces the prepare response's `warnings` array on stderr, currently used when a `nodeAffinityTags` pin matches zero nodes (pods would sit Pending/Unschedulable until a node is tagged). The deploy proceeds; the warning closes the feedback gap.

Install via `https://get.runos.com/cli.sh?release=v1.10.0`.

## v1.9.0

Gates the PostgreSQL teardown verbs `runos services postgresql drop-user` and `drop-database` behind the uniform destructive-command guard: on a TTY they now prompt `y/N` before running, and in a non-TTY (CI, piped) they refuse unless `--yes`/`-y` is passed. This matches the existing protection on `delete-*` / `revoke-*` / `remove-*` verbs, so an irreversible role/database drop can no longer fire from a stray invocation. The match is on the `drop-` prefix and is method-agnostic, so any future `drop-*` verb inherits the same guard automatically.

No other user-facing change. This release also pins the BuildKit `set-advanced-configs` manifest surface (CLI flags + MCP write tool) with regression tests; that command is fully manifest-driven, so there is no CLI behavior change, the tests guard the field-name -> flag-name mapping against conductor manifest drift.

Install via `https://get.runos.com/cli.sh?release=v1.9.0`.

## v1.8.0

Adds the `runos services postgresql clone-database` command: copy a managed PostgreSQL database into another instance, cross-cluster or same-cluster, within one account. The copied database lands on the target owned by the source's role with its username AND password preserved (read from the source's managed-user secret, not regenerated), so an app still holding the old connection string keeps working after the migration.

```
runos services postgresql clone-database <target-instance-osid> \
  --source-cid <cid> --source-osid <pgOsid> --source-db <dbName> \
  --target-db <dbName> --owner <role> --follow
```

The target cluster is the ambient `--cid` (or `runos config set cid` default), like every other `services postgresql` verb; only `--source-cid` carries a cluster, since the source may live elsewhere. `--follow` streams the clone job to completion and exits non-zero if it fails.

The command is manifest-driven; this release adds the CLI-side flag presentation so the discrete flags render as `--source-osid` / `--source-db` / `--target-db` while the request body keeps the conductor's wire field names. Requires a conductor that serves the `clone-database` endpoint. Install via `https://get.runos.com/cli.sh?release=v1.8.0`.

## v1.7.5

Fixes three stored-PAT / `RUNOS_API_KEY` auth defects found together; all three repro on a PAT-only config (`api_key` set, no Firebase session):

- **`runos mcp` was unusable under a PAT (blocking).** The MCP auth gate hard-required a Firebase refresh-token, so `mcp_bootstrap` and every manifest-driven tool failed with "authentication required" even though the same PAT worked for ordinary CLI commands. `getAuthToken` now routes through `auth.ResolveToken` (`RUNOS_API_KEY` -> stored PAT -> Firebase), matching the rest of the CLI.
- **`runos status` falsely reported "Not logged in" under a valid PAT.** The auth check only honoured the Firebase fields, so a PAT user saw a misleading unauthenticated status while every command succeeded. Status now recognises a stored PAT or `RUNOS_API_KEY` as authenticated and shows the credential type (`(PAT)` / `(PAT via RUNOS_API_KEY)`), with an `authMethod` field in `--json`.
- **`runos login --api-key` could store a PAT against the wrong tenant.** When `--account-id` was omitted it fell back to whatever account was already in config; since a PAT is account-scoped, a new PAT minted for account B run while config held account A was stored against A (authenticated-but-wrong-tenant, worse than a clean failure). `--account-id` is now required with `--api-key`; the stale-config fallback is gone. The CI env path (`RUNOS_API_KEY` + `RUNOS_ACCOUNT_ID`) is unaffected.

Install via `https://get.runos.com/cli.sh?release=v1.7.5`.

## v1.7.4

Fixes a login bug where a stored PAT silently shadowed a fresh interactive login. After `runos login --api-key <pat>` against one environment, switching environments and running an interactive `runos login` (browser or `preauth` device flow) reported "Authenticated successfully!" but left the old PAT in `~/.runos/config.json`. Since `ResolveToken` ranks a stored PAT above the Firebase session, every subsequent call sent the stale key and failed with `401 Invalid token`. Both non-PAT login paths now clear the stored PAT on success, so the fresh session takes over (the mirror of `--api-key` login clearing the refresh token). Workaround on older versions: `runos logout`, or remove the `api_key` field from the config. Install via `https://get.runos.com/cli.sh?release=v1.7.4`.

## v1.7.3

Maintenance release. No user-facing CLI behavior change from v1.7.2. Cut as the phantom patch for obj-55 (installer signature-level verification): publishing it produces a fresh build-provenance-attested release archive so the updated `get.runos.com/cli.sh` installer can fetch and `gh attestation verify` a current artifact end to end. The release process itself re-downloads the published asset and verifies its attestation is bound to `release.yml @ refs/tags/v1.7.3`, exercising the download+verify path from the producer side at the same time. Install via `https://get.runos.com/cli.sh?release=v1.7.3`.

## v1.7.2

Maintenance release. No user-facing CLI behavior change from v1.7.1. Cut as the supervised verification target for the obj-52 re-rollout: publishing it drives a fresh, observed release event through the live validation pipeline (release webhook to HMAC verify to build-provenance attestation verify to the shared R2 digest registry to the `current.json` flip), so the fail-closed install guarantee can be exercised end to end under supervision across dev, beta, and prod. Install via `https://get.runos.com/cli.sh?release=v1.7.2`.

## v1.7.1

Maintenance release. Adds the deterministic release runbook used to cut and verify CLI releases, and is the first release to flow through the live build-provenance validation pipeline (release webhook to attestation verify to the R2 digest registry). No user-facing CLI behavior change from v1.7.0. Install via `https://get.runos.com/cli.sh?release=v1.7.1`.

### Internal

- **Release runbook** (`scripts/release.sh`, `make release`, and the `release-cli` skill): one deterministic, fail-closed path for cutting a release. Gates (`go build`/`go vet`/`go test`/`make local`), fast-forward `main` to `dev`, tag, push, watch CI, and verify the published asset's attestation, plus a public-repo sensitivity scan over the release payload. Serves as the entry point for automated / foreman-dispatched releases.

## v1.7.0

Hardens CLI distribution: every released archive now carries a keyless build-provenance attestation, and the archives are renamed to `runos-{os}-{arch}` so a downloaded binary can be verified against a server-published digest before it runs. Install via `https://get.runos.com/cli.sh?release=v1.7.0`.

### New

- **Build-provenance attestation on every release** (foreman obj-50). The release workflow now runs `actions/attest-build-provenance` (keyless, Sigstore/OIDC, no long-lived secret), attesting each platform archive to the workflow's OIDC identity `https://github.com/runos-official/cli/.github/workflows/release.yml`. This lets the distribution side prove a downloaded `runos` is the exact artifact this pipeline built, defending against post-build tampering (replace-asset / swap-checksums) of the released archives.
- **Release trust model documented** (`SECURITY.md`). Captures the full chain (keyless attestation, server-side validator + digest registry, fail-closed installers) and the accepted limitation that attestation does not defend against a compromised build, plus the admin-only GitHub controls (branch protection, required review, restricted workflow edits, restricted tag/release publishing) that are the only mitigation for that limitation. Every `uses:` in `release.yml` and `ci.yml` is SHA-pinned.

### Changed (one-time break)

- **Release archives renamed from `runos-latest-{os}-{arch}` to `runos-{os}-{arch}`** (`.tar.gz` for darwin/linux, `.zip` for windows). The literal `latest` is dropped so asset names align 1:1 with the digest-registry path. This is a deliberate one-time break: existing `releases/latest/download/runos-latest-*` URLs stop resolving for releases cut from this version on; consumers must move to exact-tag download URLs. `checksums.txt` tracks the new names automatically.
- **Self-updater synced to the new asset names** (`internal/update`). `runos update` now downloads the renamed asset and matches the corresponding `checksums.txt` line. Note: a `runos` binary from v1.6.0 or earlier still looks for the old `runos-latest-*` name, so updating onto v1.7.0 from an older binary requires a fresh install via the installer rather than `runos update`.

## v1.6.0

Adds `runos login --api-key`, a way to persist a personal access token (PAT) as the active credential instead of the interactive browser flow. Install via `https://get.runos.com/cli.sh?release=v1.6.0`.

### New

- **`runos login --api-key <pat> [--account-id <id>]`**: stores a PAT in `~/.runos/config.json` (already `0600`) and switches the active credential to it, so every subsequent command authenticates with the PAT without exporting `RUNOS_API_KEY` in each shell. Previously a PAT was only consumable via the env var; this is the "force a PAT on this machine" path for a developer who wants headless-style auth locally.
  - **Precedence is unchanged where it matters**: the `RUNOS_API_KEY` environment variable still wins over a stored key, so a CI runner overrides a local default. Order is env var > stored PAT > Firebase refresh-token. A stored PAT short-circuits before any Firebase exchange.
  - **Account id**: `--account-id` is stored alongside the key; if omitted, the account already in config (from a prior login) is kept. A PAT addresses a specific account, so a login with neither is refused rather than silently account-less. The id is charset-validated (alphanumeric, 1-64) before it can be joined into request paths.
  - **The token is never echoed** to the terminal on store, and `runos logout` now clears the stored PAT alongside the Firebase credentials (URLs and default cluster are preserved). Setting a PAT clears any existing Firebase refresh-token state so exactly one credential is active.
  - **No MCP surface**: setting a PAT stays CLI-only. The MCP server continues to inherit `RUNOS_API_KEY` from its host environment and never accepts a raw token as a tool argument, so the secret can't leak into tool output / LLM context.

## v1.5.0

Adds `runos services harbor build-image`, a first-class way to build an auxiliary (non-app) container image from a local build context and push it into the cluster's system Harbor under the managed `runos-apps` project. Install via `https://get.runos.com/cli.sh?release=v1.5.0`.

### New

- **`runos services harbor build-image`**: build an arbitrary image that is NOT tied to an app's own Dockerfile (sidecar images, shared base images, one-off tooling images) and push it to `runos-apps/<repo>:<tag>` using Harbor's managed push credentials. Decoupled from apps, deployments, and VCS: no app id, no commit SHA, no robot/RBAC/GitHub cred, and no phantom build-only app cluttering `apps list`.
  - **Local-context upload.** `--context <dir>` is tarballed (Docker-standard `.dockerignore` semantics, keeping dotfiles and `runos.*.yaml` that a generic Dockerfile may COPY) and uploaded directly to the cluster agent, which builds it on the same in-cluster BuildKit that builds app images. `--dockerfile` (default `Dockerfile`) is relative to `--context` and validated to stay inside it before any upload.
  - **Fixed project, multi-tag.** The project is fixed to `runos-apps` (not a flag); `--repo` is the repository name within it. Pass `--tag` one or more times: the same built image is pushed to each, and mutable tags (e.g. `latest`) are overwritten silently like a normal docker push.
  - **Fire-and-forget by default, `--follow` to wait.** Without `--follow` the command prints the `jobId` plus a `runos follow` hint and exits 0 the moment the conductor accepts the request. With `--follow` it streams build logs and exits non-zero on build failure so a CI step gates on the outcome. `--json` carries a structured envelope (`jobId`, `repo`, `tags`, `images`, and `skippedBecauseCached`/`durationMs` once `--follow` reaches a terminal state).
  - **`--build-arg KEY=VALUE` parity with deploy** (repeatable): parsed and validated by `internal/buildargs`; duplicate keys within a single invocation are rejected.
  - **MCP**: exposed as the `services_harbor_build-image` tool so agents can trigger the same build-and-push from a local context (the build context is a local path, so it's a hand-written shim, not a manifest-generated tool).
  - **Security**: the server-supplied upload URL is scheme-validated (an absolute URL must be https) and redirects are disabled before the bearer token is attached, so the upload token can't be downgraded to plaintext or bounced to another host.

## v1.4.2

Follow-ups to v1.4.1: surfaces `--app` in `--help` and stops `--command` mangling bareword literals. Install via `https://get.runos.com/cli.sh?release=v1.4.2`.

### Fixes

- **`--app` is now visible in `--help` on app-scoped commands** (foreman #82). v1.4.1 added `--app` as a normalizer redirect to `--id`, but the redirect was invisible in `--help`, so the alias was undiscoverable. It's now a real cobra flag on app-scoped commands (`Application ID (alias for --id; same value)`). Passing both `--id` and `--app` with different values is a pre-network "pass one or the other" error, and the missing-arg hint mentions both flags.
- **`--command` no longer coerces bareword literals to the wrong JSON type** (foreman #83). `runos apps run --command true` (or `false` / `0` / `1234` / `null`) hit a conductor 400 (`command[0] must be a non-empty string (got boolean)`) because dynacmd JSON-decoded every element of a string-array flag. The array coercer now consults the field's manifest `itemType`: `string`-typed arrays (the `--command` case) pass through verbatim, so numbers, JSON keywords, and JSON-shaped fragments all survive as literal strings on the wire; object/array item types keep their JSON-unwrap behaviour.

## v1.4.1

Lets app-scoped manifest commands accept `--app` as an alias for `--id`, matching the hand-coded `deploy` / `apps build` verbs. Install via `https://get.runos.com/cli.sh?release=v1.4.1`.

### Fixes

- **`--app` accepted as an alias for `--id` on app-scoped manifest commands** (foreman #80). `runos deploy` and `runos apps build` both take `--app <id>`, but manifest-driven app commands (`apps run`, `apps show`, `apps logs`, ...) only registered `--id`, so `runos apps run --app <id>` failed with `unknown flag: --app` — a copy-paste trap for CI scripts following the build → run → deploy pattern. The dynacmd flag-normalizer now redirects `--app` to `--id` on app-scoped commands (endpoint contains `/apps/:id` and the primary positional is named `id`). The alias stays off services commands (e.g. `services postgresql show`, where `id` is the service id), so a stray `--app` there still surfaces `unknown flag`. Invisible in `--help`, same precedent as the existing camelCase→kebab and primary-id-alias plumbing.

## v1.4.0

Adds `runos apps build`, a standalone image-build verb that builds and pushes a VCS app's SHA-keyed image to Harbor without rolling it out. Install via `https://get.runos.com/cli.sh?release=v1.4.0`.

### New

- **`runos apps build`**: builds and pushes a VCS app's image for a given SHA and stops, with no rollout and no command run. Optional and opt-in for clean CI logs; the build-on-demand short-circuit inside `runos run` / `runos deploy` is unchanged, so the canonical CI shape (`apps build` then `run` then `deploy` on the same SHA) reuses the one image already in Harbor.
  - **Two invocation shapes, copied from `runos run`.** CI: `runos apps build --app <id> --sha <sha> --cid <cid> [--follow]` (no yaml on disk). Laptop: `runos apps build [--follow]` (id from `runos.yaml`, `--sha` defaults to git HEAD with a dirty-tree refusal unless `--allow-dirty`, `--cid` via the same three-source order as deploy).
  - **VCS-only.** A CLI-deploy app is refused with the same shaped error `runos run` emits, after a server-side `deployType` lookup and before any build POST.
  - **Fire-and-forget by default, `--follow` to wait.** Without `--follow` the command prints the `jobId` plus a `runos follow` hint and exits 0 the moment the conductor accepts the request. With `--follow` it streams cluster-agent build progress and exits non-zero on build failure so a CI step gates on the build outcome.
  - **`--build-arg KEY=VALUE` parity with deploy** (repeatable): parsed and validated by `internal/buildargs` and forwarded as `buildArgsCli` in the `POST /apps/:id/build` body, so the SHA-keyed image is byte-identical to one a subsequent `deploy` / `run` builds at the same SHA and args. Argless builds keep the wire body identical to today's deploy/run bodies.
  - **`--json` envelope on stdout** (progress routes to stderr): `{ jobId, appId, sha, configPath, imageTag?, skippedBecauseCached?, durationMs? }`. The optional fields populate only when `--follow` reaches a terminal state and the conductor's structured job result is present.
  - **MCP**: a new `apps_build` tool, forwarding `app`, `sha`, `cid`, and `build_arg`.

### Fixes

- **MCP empty-body 2xx responses now emit a valid text content block** (foreman #78). `ContentBlock.Text` carried `json:"text,omitempty"`, so an empty-text success frame marshalled to `{"type":"text"}` with no `text` field, which MCP rejects as an `invalid_union` (conformant clients saw a Zod validation dump even though the call succeeded, e.g. `account api-keys revoke` returning 200 with an empty body). Two-part fix in the shared wrapper so every no-content endpoint behaves at once: drop `omitempty` so empty frames marshal to `{"type":"text","text":""}`, and detect empty/whitespace-only bodies after a 2xx to return a deterministic `"<command> succeeded (<status>)"` string instead of failing `json.Unmarshal` on empty bytes.

## v1.3.0

`runos services postgresql adopt-user` joins the Postgres-service verbs. Take an existing Postgres role under RunOS management in one shot, with the credentials then injectable into an app via `requires:` like any greenfield user. Install via `https://get.runos.com/cli.sh?release=v1.3.0`.

### New

- **`runos services postgresql adopt-user`**: sibling to `create-database`. Where create-database is greenfield, adopt-user takes over an existing role (restored, cloned, or migrated). One verb does it all: ensure role + database exist, reassign object ownership in the target database to the role (tables + sequences + `public` schema; extensions stay owned by `postgres`), set a RunOS-managed password, and register as a managed user so `services postgresql user-credentials` returns the creds and `requires:` injects them into apps. Idempotent. Requires exactly one of `--rotate-password` (generate a managed value) or `--password <specific>` (operator-supplied), so RunOS always ends up holding the password and `requires:` injection always has a complete credential. The verb is manifest-driven and picked up automatically by `runos manifest update`.
- **Discrete-field `requires.env` injection**: an app's `requires.<alias>.env` map can route individual Postgres credential fields to arbitrary env-var names, not just the legacy single `url: DATABASE_URL` shape. Supported field keys: `url`, `host`, `port`, `username`, `password`, `database`. `user` is also accepted as a back-compat alias for `username`; new yamls should prefer `username` for parity with the adopt-user verb's `--username` flag. No yaml schema change — the existing `map[string]string` already fits. The drift-gate / collision-detection helpers in `internal/apps/requires_env.go` already iterate field-key-agnostically; regression-test coverage in `internal/apps/requires_env_test.go` pins both vocabularies so a future refactor can't accidentally tighten the iteration to a legacy `url`-only shape or drop the `user` alias.

## v1.2.0

Adds `runos run`, a new top-level verb for executing a one-off task in the cluster against a VCS app's image. Install via `https://get.runos.com/cli.sh?release=v1.2.0`.

### New

- **`runos run`**: sibling to `runos deploy`. Where deploy is build then rollout, run is build then execute. The typical use is pre-rollout work (DB migrations, seeds, backfills) that today still depends on `kubectl exec` and CI-level cluster credentials. The canonical CI shape is two ordered steps, `runos run ... scripts/release.sh` then `runos deploy ... --sha <same>`: both verbs are keyed on the commit SHA so the second one reuses the image already in Harbor and only does the rollout.
  - **Two invocation shapes.** CI: `runos run --app <id> --sha <sha> --cid <cid> [--] <script-or-command>` (no yaml on disk). Laptop: `runos run [--] <script-or-command>` (loads `runos.yaml` from cwd, defaults `--sha` to git HEAD with a dirty-tree refusal unless `--allow-dirty`, and resolves `--cid` via the same three-source order as deploy).
  - **VCS-only.** CLI-deploy (tarball) apps are refused locally before any conductor call; they have no meaningful commit SHA for the build-on-demand short-circuit.
  - **`--timeout` flag.** Accepts a Go duration (e.g. `30m`, `1h`). The conductor enforces a 7200s hard cap and a 1800s default when omitted. A timeout kill exits non-zero.
  - **Exit-code propagation.** The CLI exits with the container's real exit code: a non-zero command exit becomes a non-zero CLI exit so a CI step gating on the run will fail when the command fails. The job result's `exitCode` field is the source of truth.
  - **`--json` flag.** Mirrors deploy's contract: the streamed progress routes to stderr, and stdout carries a single JSON envelope (`jobId`, `osid`, `appId`, `sha`, `status`, `exitCode`) at the end for `jq`-driven CI gates.
  - **MCP**: a new `run` tool is registered under the `sensitive_write` category. Accepts `app`, `sha`, `cid`, `command` (array), and `timeout`. The subprocess blocks until terminal state and returns the streamed output plus exit code in one text payload; a 60-minute outer ceiling fires past the conductor's hard cap.

## v1.1.0

Adds Docker build-time arguments to `runos deploy`. Install via `https://get.runos.com/cli.sh?release=v1.1.0`.

### New

- **Docker build args on `runos deploy`**: apps that bake build-time configuration into the image (e.g. a Next.js bundle that needs `NEXT_PUBLIC_*` at build time) can now pass values without bespoke GitHub Actions workarounds. Two sources, merged server-side:
  - **`buildArgs:` in the app yaml** — a `KEY: VALUE` map that round-trips through `apps pull` / `apps sync` (the field mirrors onto `PulledApp` when the server surfaces it).
  - **`--build-arg KEY=VALUE` on the CLI** (repeatable) — parsed and validated before any HTTP call. ARG names must match Docker's `^[A-Za-z_][A-Za-z0-9_]*$`, duplicate keys are rejected, and commas in values survive (the flag is a `StringArray`). The parsed list rides on both the `prepare-cli-deployment` body (CLI deploy) and the `POST /apps/:id/deploy` body (VCS deploy) under a separate `buildArgsCli` field. The conductor merges yaml `buildArgs:` with `buildArgsCli` server-side; the CLI never pre-merges. Argless deploys omit both fields for back-compat.
  - **MCP**: the `deploy` tool gains a `build_arg` array property, forwarded as one `--build-arg` per entry to the `runos` subprocess.

## v1.0.0

General-availability release. Promotes the v1.0.0-rc.8 feature set to stable; see the rc.8 entry below for the full Apps/Services-as-IaC, VCS deploy, PAT auth, MCP, and hardening story. Install via `https://get.runos.com/cli.sh?release=v1.0.0`.

### Changes since rc.8

- **Thin-yaml pulls on a named RRC**: `apps pull` no longer emits `replicas` / `cpuRequestMc` / `cpuLimitMc` / `memoryRequestMb` / `memoryLimitMb` alongside `resourceRequirementClassId: app.sl1.beff` (or any other named class). The class already bakes those dimensions in, so carrying them in the yaml was pure noise and produced spurious "intent vs resolved state" ambiguity on re-read. `custom` rrcId continues to emit every field explicitly.
- **Client-side flip-to-custom on conflicting overrides**: when a local yaml carries a named RRC and a `replicas` / cpu / memory value that disagrees with the class defaults, `apps sync` now detects the conflict before the wire body is built. It flips `resourceRequirementClassId` to `custom`, backfills the missing resource fields from the server snapshot, and surfaces a one-line notice in the sync plan so the promotion is visible rather than silent. The conductor's resolveRRC behaviour is unchanged; the CLI just makes the outcome explicit in the diff and the wire payload.
- **`deploymentStrategy` round-trips through pull and deploy**: a yaml that sets `deploymentStrategy: recreate` (the right pick when the next pod can't schedule until the old one releases a single GPU, an RWO PVC, or an exclusive port) now actually reaches the deploy wire body. Pre-fix the field was silently dropped and the conductor's `rolling` default applied regardless. `apps pull` mirrors the same field so the value survives a pull/edit/deploy round-trip.
- **`clusters kubeconfig` text mode emits raw YAML** (foreman #48). Pre-fix the default text output included framing the kubeconfig parser couldn't consume; piping to `kubectl --kubeconfig` works without `--json` now.
- **`maintenance-scripts run` gated behind a destructive `[y/N]`** (foreman #37). Aligned with the rest of the destructive-confirm surface: the gate auto-skips when stdin is not a terminal, `--yes` is the explicit opt-out, and the prompt surfaces the script identifier so a mistyped run doesn't fire blind.
- **`-f file=value` coerces per manifest field type** (foreman #40). YAML values supplied via `-f` are now typed against the manifest's declared field schema (int → int, bool → bool, object → object) instead of being passed as bare strings, so `-f replicas=3` reaches the API as `3`, not `"3"`.

## v1.0.0-rc.8

Consolidated release candidate on top of v0.3.9. Supersedes the rc.1 through rc.7 series (those tags and releases were removed in favour of this single, cohesive entry). The CLI's IaC workflows, VCS deploy support, env-var split, regression-test scaffolding, and assorted hardening all ship in one tag. Install via `https://get.runos.com/cli.sh?release=v1.0.0-rc.8`.

### New

- **Apps as IaC**: `runos apps pull` / `apps diff` / `apps sync` round-trip an app's full configuration (yaml, env vars, secret files, manifest overrides) between cluster and disk. Pull supports bulk mode (`--all`), single-app mode, code-archive download (`--code` / `--code-version`), drift gates, and section-level diff reports. Sync pushes deltas via dedicated endpoints (PATCH /apps, env-vars, secret-files, overrides, requires).
- **Services as IaC**: `runos services pull` / `services diff` / `services sync` for postgresql, valkey, mysql, and any future service type the manifest exposes. Schema is manifest-driven (zero per-type code in the CLI); a new service type or new settable field on the API side flows through automatically after `runos manifest update`. Service yaml shape is desired-state only: `runos.service.<cid>.<type>.<sid>.yaml` contains exactly the fields the user can set; audit, derived, and operational fields the show response carries are filtered out automatically. Filename is convention; renames are tolerated via header-based lookup.
- **Apps integration with services IaC**: `apps_pull` cascades into pulling linked service yamls; `apps_sync` refuses `requires:` entries without an `id:` (provisioning is the service-yaml's job); `runos deploy` keeps the `requires.<alias>.class` shorthand and writes a service yaml on first-time provisioning.
- **PAT-based authentication**: `runos account api-keys add` / `list` / `show` / `update` / `revoke` for managing personal access tokens. The CLI consumes a PAT via `RUNOS_API_KEY` (plus `RUNOS_ACCOUNT_ID`, optional `RUNOS_API_URL`); when set, the CLI bypasses Firebase entirely. Headless CI runners need no `~/.runos/config.json` and no interactive `runos login`.
- **VCS deploys**: `runos deploy` dispatches on the app's `deployType`. CLI-deploy apps tarball the local source and upload (the classic flow). VCS-deploy apps send `{sha, configPath}` only; conductor and cluster agent pull source from the linked GitHub/GitLab integration at the SHA, build in-cluster, push, roll out. Flags: `--app <id>` for CI mode (no yaml on disk), `--sha` (defaults to `git rev-parse HEAD`), `--allow-dirty` (waives the dirty-tree refusal). The two modes never silently intermingle: passing `--sha` / `--allow-dirty` against a CLI-deploy app is a hard error, and passing `--app` against a CLI-deploy app is rejected after a server-side `deployType` lookup.
- **`configPath:` is the source of truth for a VCS yaml's repo location**: `runos deploy` auto-derives the repo-relative path of the local yaml (`git rev-parse --show-toplevel` + `filepath.Rel`) and sends it on every VCS deploy. Conductor persists it to the AppDocument, so subsequent CI deploys (`runos deploy --app <id> --sha <sha>` without a checkout) inherit the persisted value. Monorepos with apps under per-app subdirectories work without manual config. Explicit `configPath:` field in the yaml is honoured as an escape hatch.
- **Env vars split into Secret + ConfigMap**: alongside `.runos.<cid>.<id>.env` (sensitive, gitignored, K8s Secret), `runos deploy` / `apps pull` / `apps sync` / `apps diff` also handle `runos.<cid>.<id>.config.env` (plain, committed, K8s ConfigMap). Both flow into the pod via `envFrom` so app code reads them identically. A key may not appear in both files at once; conductor refuses the deploy with a 400 listing conflicts, and the CLI pre-flights the same check. Pull/sync/diff round-trip both sides independently.
- **`runos deploy --follow` streams per-step build logs**: the follow poller fetches new work-item log entries on each tick (cursor-paginated via `/jobs/:id/workitems/:id/logs`) and indents them under their parent step. GitHub Actions runs wrap streamed output in a `::group::` block and surface the public URL via `::notice::` after a successful deploy.
- **`runos follow <jobId>`**: blocking job-status follower with line-oriented output (one line per state change, no escape codes, no spinners, no repaints). Suitable for CI logs and AI consumers; exit code gates downstream pipeline steps. Exposed on MCP as `jobs_follow` (long-poll wrapper, blocks until terminal state).
- **Topic-driven MCP documentation**: the MCP read server requires the LLM to consume a minimum number of distinct topics (apps, services, api-keys, cicd, ...) before non-topic tools unlock, so AI assistants ground themselves in the workflow before executing it.
- **Service delete guard (409)**: `DELETE /services/<type>/<id>` returns a structured 409 listing dependent apps when any reference the service. The CLI renders this as a multi-line refusal naming each dependent and its alias, with reconcile guidance.
- **Empty-secret-env wipe gate**: `apps sync` refuses to push when the local secret-env file is empty (or carries only platform-injected names like `DATABASE_URL`) AND the server has user-set secret keys. Catches the fresh-checkout footgun where a gitignored secret file isn't on disk and the LLM/CI silently wipes prod secrets. The refusal names the keys that would be deleted. Pass `--allow-empty-secret-env` (CLI) / `allow_empty_secret_env=true` (MCP) when the wipe is intentional. The `--yes` confirm-skip flag does NOT waive this gate.
- **`apps pull --keep-env`**: opt-out from env file rewrites. Useful when the user has dev-only env edits they want to keep while still refreshing yaml, secret-files, and overrides. Stdout shows the kept paths so the user can run `apps diff` to see the divergence. Exposed on the MCP `apps_pull` tool as `keep_env`.
- **Pre-deploy drift gates**: `runos deploy` refuses when the local yaml has diverged from the running app on the server, and separately when newer CLI archives exist (someone deployed via console or CI between this directory's last pull/deploy and now). Both are fail-closed: an API failure refuses the deploy. Pass `--force` to override; the diff is shown either way.
- **TESTING.md**: testing philosophy and conventions. Pure-function regression tests on extracted helpers are the dominant pattern; the project explicitly does NOT write cobra-level subprocess tests or end-to-end tests against a live conductor.
- **`runos deploy` confirmation prompt**: a pre-deploy summary + `[y/N]` gate fires on both CLI and VCS deploy paths so a mistyped `runos deploy` (wrong directory, wrong cluster, wrong sha) doesn't silently kick off a build. Auto-skipped when stdin is not a terminal (CI, piped input). The `--yes` / `-y` flag is the explicit opt-out for TTY users who want the old behaviour. Summary lists app + cluster + account, plus the resolved build-context path (CLI) or short SHA + configPath (VCS).

### Improvements

- **Yaml is the source of truth for cluster id**: `apps sync` / `apps diff` / `apps pull <yaml>` / `apps pull` (auto-detect) / `apps list-previous-uploads` and `services sync` / `services diff` / `services pull <yaml>` read the cluster id from the yaml's `cid:` field. `--cid` and `RUNOS_CLUSTER_ID` become optional cross-check guards: passed values are validated against the yaml, mismatch refuses the operation. CI loops over committed yamls no longer need a default cluster set, no `--cid` per call. Commands without a local yaml to source from (`apps pull --all`, `apps pull --app-id`, `services pull --type+--service-id`) still require an explicit cluster id.
- **`apps pull` / `apps diff` correctly read `deployType`**: prior versions conflated provider name with deploy type and stored `github-arc` / `gitlab-runner` as `deployType`, producing perpetual drift on `apps diff` because the server emits `vcs`. Provider identity now flows via the `Integration` block alongside repo/branch metadata; `deployType` carries the canonical `cli` | `vcs` value with `integrationType` as a legacy fallback for older conductors.
- **Class-flap heads-up note on `apps diff`**: when the server stored `resourceRequirementClassId=custom` because cpu/memory/replicas overrides disagree with the named class's defaults, the diff surfaces a one-line note explaining the mechanic and how to round-trip cleanly.
- **MCP `deploy` tool gains VCS parameters**: `app`, `sha`, `allow_dirty`. Pre-validation stays in the CLI binary (one source of truth for the deployType branching rule) so the MCP shim only translates args.
- **MCP JSON Schema for object/array fields**: the manifest-driven tool generator emits `additionalProperties: {type: string}` for `object` fields and `items: {type: string}` for `array` fields. Strict-validating LLM clients (some Anthropic SDK tool wrappers) previously rejected the unannotated schemas. The `object` manifest type maps to JSON Schema `object` instead of being collapsed to `string`. `providerOptions` (domains_create / domains_update) drops `additionalProperties` so booleans round-trip natively.
- **MCP defensive JSON-string coercion**: when an MCP client ignores the declared field type and sends an `object` / `array` field as a JSON-encoded string, the executor decodes in-place so the wire body matches the manifest's declared type.
- **Tarball walker** unconditionally excludes RunOS-managed manifests (`runos*.yaml`, `runos.*/`, `overrides/`, dot-prefixed files) from every deploy archive, regardless of `.dockerignore`. Cross-cluster config can't bleed into a source upload.
- **`apps pull` writes a default `.dockerignore`** on first pull (skipped when present) covering the same exclusions so external Docker builders honour the same rules.
- **Multi-cluster project shape**: directory-per-app (`runos.<cid>.<id>/` subdirs with `sourceDir: ".."`) is the recommended shape for repos deploying to multiple clusters; `apps_pull` defaults to it and stamps `sourceDir` automatically.
- **CDN config schema**: `RemoteDomains` reads the canonical `api` field, falling back to the legacy `conductor` field for older payloads. Driven by an `APIURL()` resolver used everywhere the CDN environment is consumed.
- **Pre-deploy drift gate validates IDs as defence-in-depth**: app ID and cluster ID from the local yaml are charset-validated via `apps.ValidateIdentifier` before being joined into URLs, so a tampered yaml can't smuggle path components into API requests.
- **Build stamp on local builds**: `make local` stamps `dev-<utc-timestamp>` into the version string, so dev binaries are version-distinguishable in the wild. Stable releases continue to stamp the git tag.
- **`runos services sync` gains `--follow`**: was previously fire-and-forget with no opt-in to wait. Now matches the project-wide convention: prints `job: <id>` + `Follow rollout: runos follow <id>` hint by default; `--follow` (`-f`) streams the job to terminal status and exits non-zero on failure. Closes the silent-success gap that `apps sync` had pre-V12.
- **Documentation**: README and CLAUDE.md gain a deploy-verb section covering the deployType dispatch, the three cluster-id sources (flag, config, yaml), the SHA / dirty-tree gate, and the env-var Secret/ConfigMap split. CLAUDE.md links to TESTING.md from the testing section. CLAUDE.md gains a "Job-following convention" section that captures the opt-in `--follow` rule. README modernized: simplified quickstart (the default environment is auto-fetched on first run, no manual `runos config env` step), added Authentication and IaC sections, environment-variable table updated with `RUNOS_API_KEY` / `RUNOS_ACCOUNT_ID` for headless CI auth.
- **MCP integration: Roo Code target removed**. `runos mcp configure roo` no longer exists; supported targets are now Claude Code, Gemini CLI, OpenCode, and OpenAI Codex. The Roo-specific `.roo/mcp.json` writer and its handler are gone.
- **`runos deploy` prints the console URL on success**: the post-deploy summary now includes a `Console:` line linking directly to the app's `manage/<id>` page in the web console. Saves the user one tab and one mental URL stitch on every deploy.
- **`runos --version`**: top-level version flag wired (was previously only available via the `cli version` subcommand).
- **Deploy tarball excludes editor backups and the plain env file**: the upload walker drops `runos.yaml.bak` / `runos.*.yaml.backup` (created by user manual edits) and `runos.*.config.env` (per-cluster ConfigMap-backed env, supplied by the platform) so neither leaks into image builds. Mirrored in the default `.dockerignore` for users running external Docker tooling.
- **Default `.dockerignore` covers more conventional secret/junk directories**: `apps_pull`'s first-pull `.dockerignore` template now also excludes `.env` / `.env.*`, `.git/`, `.gitignore`, `secrets/` / `**/secrets/`, `**/.aws/`, `**/.ssh/`, editor backups (`*.bak`, `*~`, `.*.swp`), and common language ignores (`node_modules/`, `__pycache__/`, `.pytest_cache/`, `target/`). Preserves the previous RunOS-managed-files invariant (build context can never carry RunOS yamls / sidecars / overrides).
- **`apps sync` honours user-set secret-file `mountPath:`**: pre-fix, every secret file in the sync plan rendered with the synthetic `mountPath: /<filename>` even when the yaml's `secretFiles[*].mountPath` carried a real value. The mount path now sources from the manifest entry on adds and the server preserves the existing mount on updates.
- **`apps sync` plan now shows `requires:` drift inline**: pre-fix, the YAML diff section omitted requires-block changes even though they were on the wire (the patch sends the whole body). Plan now appends per-alias requires drift (`+`/`-` lines for type/id/config/env) so the user sees what they're confirming.
- **`apps sync` infers secret-file filename from `local:` when omitted**: a yaml entry with only `local: ./certs/web.pem` (no `filename:`) used to render as `+ (mount /)` in the plan and key the content map at the empty string (silently collapsing multiple entries). The basename is now inferred and propagated to both the manifest projection and the loaded content map.
- **`apps sync` env-conflict and platform-claimed errors render the actual filename**: pre-fix, when the yaml omitted `env:` / `secretEnv:` the conflict refusal printed an empty filename (`env-var keys appear in both  and `). Defaults are now resolved (`runos.<cid>.<id>.config.env` / `.runos.<cid>.<id>.env`) for the message.
- **`apps pull` JSON output carries a drift-resolution hint**: when one or more apps abort with local drift, the JSON summary gains a `hint` field explaining that post-deploy drift is expected (server-applied defaults like `replicas` / `resourceRequirementClassId`), not user work that would be lost. Surfaces inline to the LLM/MCP caller without forcing it to read the human-readable error stream. Also folded into the CLI-side error message.
- **`apps pull` no longer flags service yamls as ambiguous app candidates**: pre-fix, a directory containing `runos.yaml` plus a `runos.service.<cid>.<type>.<sid>.yaml` (the cascaded service yaml from class-shorthand provisioning) refused with "multiple yaml candidates" on auto-detect. The pull scanner now skips `runos.service.*` files since they're handled via `runos services` verbs.
- **`apps pull` round-trips health-check port and path independently**: pre-fix, both fields were gated on a non-empty `healthCheck` preset, so a yaml carrying `healthCheckPort: 8080` (with no `healthCheck:` key) lost the port on every pull. Each field now flows through independently, matching the conductor's omit-equals-clear desired-state semantics.
- **`apps sync --json` emits the dry-run plan as structured JSON**: opt-in via `--json` alongside `--dry-run`. CI pipelines can gate on yaml / env / secretFile / override change blocks without parsing the formatted plan output. Combining `--json` with apply (no `--dry-run`) is refused up-front since the post-apply jobIDs aren't part of the plan struct.
- **`runos deploy` writes post-deploy IaC artifacts on first deploy**: a fresh `runos deploy` (no prior `apps pull`) now writes the canonical `.dockerignore` template (idempotent: existing files are left untouched) and a placeholder `runos.<cid>.<id>.config.env` so the yaml's `env:` reference points at a real file. Pre-fix, a user who only ran `runos deploy` (the documented happy path) ended up with a yaml that referenced a non-existent file and had no `.dockerignore` to protect external `docker build` invocations from leaking RunOS-managed config into images. Errors print as warnings; the deploy itself doesn't roll back since the conductor side has already accepted the request.
- **`runos deploy --follow` rolls back the source-version sidecar on build failure**: pre-fix, every deploy wrote the new archive id to `.runos.<cid>.<id>.source-version` immediately, so a subsequent `--follow` build failure left the sidecar pointing at a UUID whose image was never produced. The next `runos deploy` (or drift gate) would treat the failure as the new baseline. The CLI now captures the prior recorded version, writes the new value, and on `--follow` failure restores the prior value (or removes the file when there was no prior baseline). Fire-and-forget deploys can't observe success/failure here so they keep the new value (still useful: `apps pull --code <uuid>` works because the archive uploaded).
- **Required positional fields on manifest-driven commands also accept `--<name>` flag form**: `runos apps status --id y2w1y` was previously rejected as `unknown flag` because the dynamic command builder only registered fields declared as non-positional. The builder now exposes every required string-typed positional as a `--<name>` flag too; the executor pulls the flag value into the body map when set; the missing-arg check honours either shape. Positional supply still wins when both are given. Error message updated to mention both forms (`missing required argument: id (or pass --id)`). `cid` is excluded from the auto-flag (every command whose endpoint contains `:cid` already gets a dedicated `--cid`).
- **Dynamic command leaves silence the usage block on runtime errors**: pre-fix, every API failure on a dynamic command (404 not-found, 409 dependents-refusal, transport errors, etc.) printed the full `--help` text after the diagnostic, drowning the actual error. Cobra `SilenceUsage: true` is now set on every leaf so the user sees the error and only the error. The error itself is still printed by cobra and propagates to the process exit code.
- **`runos apps logs` (and any log-shape array endpoint) streams one line per entry instead of breaking the table**: the manifest-driven response renderer now detects `[]{timestamp, message, ...}` arrays and prints `<timestamp> [<pod>] <message>` per line (mirroring `kubectl logs --timestamps --prefix`). The pre-fix wide-table render produced thousand-character rows that wrapped past the terminal and dwarfed every other column. `--json` keeps the full structured form for tooling that needs it.
- **Table cells summarise arrays-of-objects as `[N entries]`**: the `runos apps builds` output is the canonical case: the `logs` column carried an array of nested objects which the cell formatter inline-concatenated into ~1000-char `key=value, key=value; ...` runs that broke the table layout. Cells now render as `[3 entries]` (or `[1 entry]`) for any array-of-objects field; scalar arrays and primitives are unchanged. `--json` still exposes the full nested structure.
- **Manifest-driven commands no longer demand `cid` as a positional argument**: pre-fix, every dynamic command declared with `cid` as positional+required (most service writers, system-config endpoints) failed with a positional-missing error before the executor's flag/config-default fallback could resolve it. The builder now skips the positional-missing check for `cid` (the executor returns a single clear error if all three sources are empty) and renders the use line as `[cid]` so the help text doesn't mislead users into thinking the positional was the only path.

### Bug fixes

- **`OverrideSummary` accepts both `id` and `__docId` from the conductor's overrides response**: pre-fix, after the conductor route was updated to emit `id` (the 11b normalisation away from the Firestore-internal `__docId`), the CLI's struct still only read `__docId`. Post-normalisation responses left `OverrideSummary.ID` empty, which made `apps_diff` render `id: ""` in its overrides projection and `apps_sync` issue `DELETE .../overrides/` (trailing-empty path). The 11c/11d regression. The struct now defines a custom `UnmarshalJSON` that populates ID from whichever shape is present, so a CLI binary built against one conductor generation works against either. Regression test `TestService_ListOverrides_AcceptsPostNormalisationIDField` covers the post-normalisation shape.
- **`services diff --json` exits 2 on drift**: pre-fix, the `--json` branch returned early via `return emitJSON(diff)` before the exit-2 hook ran, so `services_diff --json` always exited 0 even when the report carried a drift status. CI gates that branched on the structured signal silently passed. The exit hook now runs after both human and JSON paths, matching `apps_diff`'s contract verbatim. The MCP wrapper still translates exit 2 into a successful drift-report payload.
- **`apps sync --redact-secrets` covers plain env too**: pre-fix, the redact flag only redacted secret-side env values; a third-party API key accidentally committed to the plain `config.env` (technically disallowed but easy to do by mistake) leaked verbatim into the plan output and from there into LLM context. The flag's stated contract is "keep secrets out of LLM context", so plain env values are now redacted under the same flag. Cost: a slightly less informative plan when the user opts in. Benefit: the LLM driving the sync never sees a value it doesn't strictly need.
- **`runos deploy` code-drift gate fails closed when the recorded source version isn't on the server**: pre-fix, the gate silently skipped (and printed a warning) when the local `.source-version` referenced an archive id that was no longer in the server's archive list. That made the gate trivially bypassable: hand-edit `.source-version` to garbage and the gate goes quiet. The fix refuses the deploy unless `--force` is passed, and renders a multi-line guide with `runos apps list-previous-uploads` / `runos apps pull --code --force` reconcile commands. With `--force`, the prior warn-and-proceed behaviour is preserved.
- **Plain-side platform-claimed env vars refused on `runos deploy` and `apps sync`**: pre-fix, a `DATABASE_URL=...` (or any name claimed by a `requires.<alias>.env` mapping) committed to the plain `runos.<cid>.<id>.config.env` file was silently ignored at runtime (the requires-merge wins) but happily persisted into Git history. The CLI now refuses on the deploy and sync paths with the offending names and their claiming aliases listed; the user moves them to the secret-side file (where the platform writes its own value on every deploy and the merge re-runs harmlessly). The secret-side equivalent stays unrefused since apps_pull legitimately writes those values there and the merge re-runs on every deploy.
- **`runos config get` no longer shadowed by a duplicate dynamic `config get`**: pre-fix, the manifest's system-config namespace and the static CLI-config command both rendered as top-level `config` entries in `runos --help`, and the merged tree attached two `get` leaves to the same parent (cobra picked one nondeterministically). The dynamic command builder now skips a child whose name is already present on the merged parent, and `cmd/root.go` registers `configCmd` and `deployCmd` as existing so the merge happens at the right node. Fixes both the duplicated `--help` listing and the dispatch ambiguity.
- **`runos cli version-check` no longer reports a phantom update**: pre-fix, the bare CLI invocation (without `--version` / `--os`) sent empty strings to the manifest endpoint, which produced a misleading `updateAvailable: true` plus an alarming sentinel in `releaseNotes`. The dynacmd executor now auto-injects the running binary's version (`version.Version`) and `runtime.GOOS` when those fields are unset, mirroring the MCP wrapper. Manual overrides via `--version` / `--os` still win.
- **`services sync` CREATE plan no longer wipes non-secret values from plan output**: pre-fix, `--redact-secrets` (always set on the MCP path) replaced every value with `<redacted>` indiscriminately, so the user was asked to confirm `name: <redacted>`, `resourceRequirementClassId: <redacted>`, `storageMb: <redacted>`. Redaction is now scoped to keys whose names look sensitive (password, token, secret, apiKey, credentials, privateKey). Service config fields stay legible. Plan title also renders `<new>` for CREATE plans instead of leaving the id slot blank.
- **`services sync` CREATE no longer poisons the local yaml's `id:` field with the OSID**: pre-fix, the conductor's create response carries the long-form `osid` (e.g. `minio-v2k5k`) and the CLI fell back to it verbatim when `id` was missing on the response. The yaml's `id:` field expects the bare 5-char id, so subsequent diff/pull/sync 404'd ("Service not found") until the user fixed it by hand. The fallback now strips the `<type>-` prefix when present so the yaml stays consistent.
- **`services sync` CREATE accepts add-endpoint flags (e.g. `exposeS3On443`)**: pre-fix, `AddInputFieldNames` only walked the manifest's fields list and missed boolean flags, so valid create-time options were spuriously refused as "not patchable on this service type". Flags are now folded into the same allow-list (the dynacmd executor splits them on the wire). Refusal wording on CREATE also no longer says "patchable" since there's no service yet to patch; it now says "not accepted by this service type's add endpoint".
- **`apps diff` / `apps sync` honour default env paths when the yaml omits the field** (V3): pre-fix, an app whose yaml had no `env:` (or `secretEnv:`) field but had a file at the documented default path (`runos.<cid>.<id>.config.env` / `.runos.<cid>.<id>.env`) was silently reported `in_sync` and the file's contents never made it to the server on a sync. `BuildDiffReport` now computes the env diff sections whenever EITHER side has content (server vars OR a local file at the resolved path), and `LoadLocalEnv` falls back to the caller-supplied default when the yaml ref is empty. Symmetric with what `apps pull` writes by default.
- **Job-following convention standardised across all commands**: every command that produces a server-side job defaults to fire-and-forget; pass `--follow` (`-f` where free) to wait for terminal status. No auto-follow based on TTY, CI env vars, or any implicit signal. Applies to `runos deploy`, `runos apps sync`, `runos services sync`, and every manifest-driven command whose response shape declares a `jobId` (auto-wired in `internal/dynacmd/builder.go`). Without `--follow`, the command prints the job id and a `Follow rollout: runos follow <id>` hint. With `--follow`, it streams progress via the shared follow path and exits non-zero on terminal `failed`. Documented in `CLAUDE.md` under "Job-following convention" so the rule is canonical.
- **CLI manifest bootstrap on first run** (V6): pre-fix, fresh CI installs hit an inconsistency: `runos deploy` (statically defined) soft-warned about the missing manifest and continued, but `runos services sync` / `runos apps pull` (manifest-driven) hard-failed with "Error: load manifest...". Same root cause, different blocking behaviour. `cmd/root.go`'s `PersistentPreRunE` now runs a manifest fetch in the same shape as the existing `config.InitFromRemote` first-run bootstrap. Skip-list: `version` / `help` / `config` / `update` / `manifest *` (avoids surprising network calls and double-fetch on `runos manifest update`).
- **`apps pull` auto-updates server-side `configPath` on mismatch** (V2 / V14): pre-fix, pulling a VCS-deploy app to the canonical `runos.<cid>.<id>.yaml` naming with no awareness of where the AppDocument's `configPath` said the yaml lives would silently set up the next VCS deploy to fail at the cluster-agent's yaml-fetch step. Pull now PATCHes the server's `configPath` to match the new local layout (skipping CLI-deploy apps, and skipping when the local path can't be repo-relative-resolved because we're not in a git checkout). The action is reported on the JSON pull response as `configPathUpdated: {from, to}` so the MCP wrapper carries the structured signal through automatically. Falls back to the legacy stderr warning on PATCH failure. `--no-configpath-update` opts out for the rare case the user wants pull to leave server state alone.
- **`sourceDir` and `dockerfile` round-trip through the AppDocument** (V13): pre-fix, the local yaml's `sourceDir` (build context) and `dockerfile` (Dockerfile path within sourceDir) never reached the server, so a fresh checkout that ran `apps pull` got an incomplete yaml: every monorepo app had to manually re-add these fields after every clone or filename rename, and a missing `sourceDir` made the next build die at `failed to read dockerfile: open Dockerfile: no such file or directory`. `BuildPulledApp` now extracts both fields from the API response and writes them back via `apps pull`; `computeYAMLPatch` / `buildFullYAMLBody` push them on `apps sync`; `apps diff` reports drift on either field like other partial-update fields. Both fields apply to CLI and VCS deploys and round-trip uniformly. Edits limited to `configPath` / `sourceDir` / `dockerfile` (any combination) hit the conductor's sync fast-path (no redeploy). Local yaml values still win over server values on pull so manual edits survive re-pulls. Conductor counterpart in this release: `patchAppBuildMetadata` + `validateBuildMetadata` (lexical path containment).
- **`apps pull` recomputes sourceDir client-side during configPath auto-update** (V19): pre-fix, V14/V17's auto-update hook PATCHed `{configPath: <new>}` alone, and conductor's V13/V16 lexical containment validator merged with the stored `sourceDir`. When the new configPath dir was shallower than the old one, the merge often escaped the repo root (canonical case: relocating from `infra/runos/apps/runos.yaml` to `tmp/runos.yaml` while sourceDir stayed `../../../apps/frontend` → merged path `../../apps/frontend` → 400). V18 surfaced the failure structurally; V19 prevents it. The CLI now pre-computes a sourceDir relative to the new configPath dir that preserves the absolute repo target the existing pair pointed at, applies it to `serverState.SourceDir` BEFORE the local yaml write so the on-disk yaml is coherent at the new layout, and includes the same value in the PATCH so server and local stay in sync. Pure helper `apps.RelocateSourceDir` returns "" when no recompute is needed (no relocation, default sourceDir, naive merge stays in repo) or when the existing pair already escapes (legacy bad state); the V18 error-surface stays as the fallback in that case. `dockerfile` doesn't need touching: it's path-relative to `sourceDir`, and the preserved absolute sourceDir target keeps the dockerfile resolution chain consistent. Briefed initially as a conductor change (structured 400 with suggested replacement values); conductor team pushed back that path math belongs client-side and the half-step toward typed-error responses set the wrong API precedent. Resolved by lifting the math into the CLI with no conductor change and no API surface growth. Regression test `TestRelocateSourceDir` covers the V18 trigger, no-op cases (same-dir, default sourceDir, in-repo merge), legacy bad state, and edge inputs (10 cases).
- **`apps pull` surfaces configPath auto-update failures structurally** (V18): pre-fix, when the V14 auto-update PATCH was rejected (canonical case: conductor's V13/V16 lexical-containment validator refusing the new configPath because the stored sourceDir would escape the repo root once configPath moves to a shallower dir; also any transport / auth / 5xx error), the failure was stderr-only. MCP-driven LLMs got a pulled-app entry with no `configPathUpdated` and no error field, indistinguishable from a successful no-op pull. Fix adds a sibling `configPathUpdateError: { from, to, error }` field on the per-app entry, populated whenever `svc.UpdateApp` returns an error during the auto-update branch. The `error` field carries the conductor's response verbatim (or the transport error string), so callers see the same actionable message direct-CLI users get on stderr. Mutually exclusive with `configPathUpdated` in practice (one PATCH attempt, one outcome). MCP wrapper unchanged: the JSON passthrough at `internal/mcp/apps.go` carries the new field automatically. Deliberately did NOT add a CLI-side pre-flight that re-implements the conductor's lexical validator: the duplicate logic would silently diverge if the conductor's rules tighten or loosen, and surfacing the conductor's error verbatim gives the LLM the same actionable message anyway. Conductor stays the authoritative validator.
- **`apps pull` configPath auto-update fires regardless of CLI cwd** (V17): pre-fix, the V14 hook silently no-op'd when `apps pull` was invoked from a CWD outside the pull target's git repo, the canonical case being MCP-driven pulls where the CLI subprocess inherits the MCP host's CWD (typically the user's editor project, not `--out`). `vcsRepoRelPath` resolved git context from the process CWD via `git rev-parse --show-toplevel`, returned the wrong root (or errored), and the local-vs-server configPath comparison fell into the `localRepoRelPath == ""` skip branch. Fix anchors git resolution at the yaml's directory using new `git.IsRepoAt` / `git.RepoRootAt` helpers (`git -C <yamlDir>`), absolutizes `--out` in `resolvePullPlan` so `filepath.Dir(yamlRes.Path)` is unambiguous, and extracts the path math into a pure `apps.RepoRelPath` helper covered by `TestRepoRelPath`. CLI-deploy apps stay unaffected: `DecideConfigPathAction` short-circuits on `deployType != "vcs"` regardless of the repo-relative-path value.
- **Parallel `apps pull` no longer races for `runos.yaml`** (V1): pre-fix, fanning out N concurrent `runos apps pull --app-id <id> --out <dir>` calls (the LLM/CI shape) into a shared empty target dir would leave one outlier at the canonical `runos.yaml` and N-1 at the per-app suffixed `runos.<cid>.<id>.yaml`. Whichever pull won the race claimed the canonical slot. Fixed by routing the `id-flat` pull mode through new `apps.SaveYAMLSuffixed`, which writes straight to the suffixed leaf without consulting the directory state, so concurrent callers each land at their own deterministic path with no contention. Single-app modes (yaml-positional, bulk, id-subdir) keep using `SaveYAML` so `runos.yaml` is preserved on a re-pull where there's no race possible.
- **`apps pull` and `runos deploy` provisioning respect existing service yamls anywhere in the repo** (V4): pre-fix, projects that organise infra as `infra/runos/apps/` + `infra/runos/services/` (apps and services in sibling dirs) saw both `apps_pull`'s services cascade AND deploy's class-shorthand first-time provisioning re-create duplicate service yamls next to the app yaml because the lookup only checked the app's own directory. Both call sites now share new `services.ExistingServiceYamlPath`, which scans the entire git repo root via `FindByIDInTree` and skips the write when a matching service yaml exists anywhere reachable. Heavy dirs (`.git`, `node_modules`, `vendor`, `.runos`) are skipped during the scan to keep it cheap. Outside a git checkout the lookup falls back to a single-dir `FindByID`, preserving the single-app-at-root behaviour. `--no-services` continues to opt the cascade out entirely.
- **`apps sync` blocks per emitted job when `--follow` is set** (V12, CLI half): each step's `(job <id>)` line previously printed the moment the conductor accepted the API call, so silent cluster-side failures (`kubectl patch` on a missing configmap was the canonical case) silently completed the CLI with exit 0. With `--follow`, sync now waits for each step's terminal status, prints `FAILED: <conductor.error>` on failure, and aborts the rest of the plan with non-zero exit. Without `--follow`, sync stays fire-and-forget and prints the trailing `runos follow <id>` hints. The conductor half (`patchConfigMapData` / `patchSecretData` create-on-missing-then-patch) shipped separately.
- **`runos deploy --follow` and `runos follow <jobId>` accept `RUNOS_API_KEY`** (V11): `internal/jobs/service.go:getAuthToken` and `internal/update/updater.go:getAuthToken` were bypassing `auth.ResolveToken` and hard-requiring `cfg.Firebase`, so PAT-only CI hit `authentication required: run 'runos login' first` on the job-progress streaming endpoints (the deploy POST itself worked because it correctly used `auth.ResolveToken`). Both delegate to `auth.ResolveToken` now; the auth contract matches every other API-touching surface in the CLI.
- **`runos deploy` env merge flipped to local-wins**: the pre-deploy sync used to refuse on any same-key-different-value conflict between local and server, blocking the dominant path (every version bump, every flag flip) until the user manually reconciled. The merge now copies the local file verbatim and adds only server-only keys; the deploy that follows pushes local up and replaces the server-side env in full.
- **`runos deploy` skips env file write when the merge is a no-op**: prevents the inverse footgun where a fresh checkout with no local env file would produce a strict no-op merge, the file would never materialise, and the subsequent deploy body would carry an empty `customEnvVars` map that conductor interpreted as "user wants empty ConfigMap" and wiped server env on every deploy.
- **`apps sync` override delete now removes the orphan local file**: the delete op carries `LocalLeaf` (the leaf filename inside `appDir/overrides/` that pull would have written for this override). Apply unlinks the local file alongside the server delete; previously deleting an override server-side left the local file orphaned.
- **`apps diff` no longer flags local-only `sourceDir` as drift forever** (superseded by V13): pre-V13, the diff engine stripped top-level `sourceDir:` lines from local bytes before comparison since `sourceDir` was a CLI-only field that never reached conductor. V13 round-trips `sourceDir` and `dockerfile` through the AppDocument, so the strip is no longer needed and was removed; field-level drift on either now surfaces normally on `apps diff` and reconciles via `apps sync`.
- **`apps pull` preserves `resourceRequirementClassId: "custom"`**: prior versions rewrote the literal string `"custom"` as empty during pull, fighting with `apps show` (which surfaced the literal from the server's `resolveRRC` synthesis). Pull preserves the literal so `apps_show` and `apps_pull` return symmetric views.
- **`apps sync` no longer renders preserve-sentinels as drift**: `clusterDomainId`, `resourceRequirementClassId`, and `replicas` are partial-update fields on conductor's PATCH endpoint (omitted local value means "preserve server value", not "clear / set to zero"). Drift reporting mirrors the wire body's omit logic.
- **`apps diff` exits 2 on drift**: structured exit code so CI can branch on "config drift detected" without parsing stdout. Exit 0 = in sync; exit 2 = drift; any other non-zero = real failure.
- **MCP `apps_diff` translates exit code 2 to success**: drift is the structured signal `apps_diff` returns, not a failure mode. The MCP wrapper hands the drift report back to the LLM caller as a normal text payload. The translation lives in a pure helper (`interpretAppsCommandResult`) tested directly with synthesized `*exec.ExitError`. CI users still see the non-zero exit at the CLI layer.
- **`services sync` class-only swap no longer flips class to "custom"**: the PATCH body is drift-only (`computeDriftPatch`): fields whose local value matches the server are omitted, so a class-only swap touches only the class field and conductor's `resolveRRC` doesn't flip class to "custom" from materialised cpu/memory baselines.
- **`services pull` no longer projects class-derived cpu/memory/replica fields when a real resource class is stored**: now that the API manifest declares those fields as settable on `services/<type>/{id}/update`, the manifest-driven pull was projecting them into every yaml regardless of the stored class. The CLI mirrors the apps_pull preset-wins gate: real class → strip the five derived fields; `custom` (or empty / legacy) → keep them as the user-owned source of truth.
- **`apps pull` user-set secret env count no longer double-counts platform-injected keys**: `envVarCount` in the pull JSON summary used to sum plain + secret without filtering. Now `envVarCount` matches `apps_env-vars` keys exactly, and `secretEnvVarCount` reflects user-set secret keys only.
- **`apps diff` `--redact-secrets` covers the secret env section**: values in the `SecretEnv` `SectionDiff` are redacted in the unified-diff output by the same flag that redacts `.env` content. The MCP `apps_diff` tool keeps passing `--redact-secrets`.
- **Windows build**: `syscall.O_NOFOLLOW` (used in `apps_pull`'s symlink-refusal write path) doesn't exist on Windows. Replaced with a build-tagged constant: protection is preserved on Unix; the flag is a no-op on Windows where the equivalent OS-level guarantee isn't available.
- **`runos deploy` auto-detects pulled yaml in cwd when no `-c` and no `runos.yaml`** (I15-A): pre-fix, deploy emitted a cryptic "runos.yaml not found at <path>" while `apps diff` already had a candidate-enumeration scanner. Deploy now scans the cwd for `runos.<cid>.<id>.yaml` (both `apps.YAMLScan.Valid` and `.Partial`), auto-picks a unique hit, and surfaces a candidate list mirroring `apps diff`'s message on multi-hit. Zero-hit falls through to the original LoadConfig error.
- **Manifest-driven commands accept yaml body via stdin (`-f -`)** (I15-B): pre-fix, the pre-network required-field gate and the RunE body collector each opened stdin independently, so the first reader drained the pipe and downstream gates fired "missing required field". `loadYAMLFile` now sync.Once-caches a 10MiB-capped `io.LimitReader(os.Stdin, ...)` read so all three call sites see the same parsed body.
- **`--json` error envelopes forward unknown top-level fields verbatim** (I15-C): pre-fix, `BuildAPIErrorEnvelope` extracted only `error` from the inner body and synthesised `statusCode`, dropping any structured detail the server emitted (e.g. an `upstream: {provider, status, body}` block from a future cloudflare-style error shape). Forward-compat pass-through copies every top-level inner-body key into the envelope, with `error` (overridden from the inner string) and `statusCode` (authoritative from the typed `*APIError`) protected. Future conductor-side error-detail keys surface to MCP/JSON consumers without a CLI release.
- **MCP executor strips `"<cid> (Cluster Name)"` display label off body-field cids** (I16-C): pre-fix, `extractCID` ran for URL-path substitution but the un-stripped value remained in `args["cid"]`, so account-scoped POSTs that carry `cid` as a body field (canonical case: `cluster-domains/add` against `/:aid/cluster-domains`) sent the literal display label to the conductor. Conductor accepted it unchecked and the downstream CP lookup against the bogus id surfaced as a misleading "no control-plane nodes are registered" error. `Execute` now mirrors the stripped value back into `args["cid"]` before `buildBody` runs. Conductor 12.4.0's server-side `clusterRepository.findById` validation + 12.5.0's `normalizeCid` accept-both-forms helper stand as defense in depth.
- **MCP cid descriptions no longer prompt models toward the parenthesised display form**: with conductor 12.5.0 normalising both `"mycluster2"` and `"mycluster2 (Cluster-2 mycluster2)"` and CLI R8 stripping the suffix client-side, the verbose `"format 'xyz (Cluster Name)'"` guidance in MCP tool descriptions was actively pushing models into a form with no remaining functional purpose. Descriptions across `apps_pull` / `apps_diff` / `apps_sync` / `apps_list_previous_uploads` / `services_pull` / `services_diff` / `services_sync` / `deploy` / the generic `:cid`-endpoint wrapper now read simply `"Cluster ID. Defaults to the configured default cluster."` (or `"Cluster ID. Cross-checked against the yaml's own cid field."`).
- **MCP `cluster-domains_show id=runos` returns the actionable synthetic-runos redirect** (I17-A): pre-fix, the cobra/dynacmd path intercepted `cluster-domains show --id runos` with `"\`runos\` is a synthetic per-cluster cluster-domain; use \`runos cluster-domains list-by-cluster --cid <cid>\`..."` (I11-W) but the MCP executor ran past that gate, so MCP/LLM consumers got a bare conductor 404. The MCP executor now mirrors the gate with an MCP-tool-name-appropriate phrasing (`cluster-domains_list-by-cluster` tool instead of the cobra invocation).
- **Service-type logs gain `--follow` and duration `--since` parity with `apps logs`** (I17-F): pre-fix, the iter-14 I14-E (`apps logs --follow` poll-2s stream) and I14-F (`apps logs --since 5m` duration-string parsing) fixes landed on `apps/logs` only. Every `services/<type>/{id}/logs` reader (postgresql, valkey, mysql, harbor, prometheus, litellm, clickhouse, vector, cert-manager, traefik, rabbitmq, kafka, grafana, ollama, vllm, netbird-server, netbird-client, minio) had the same wire shape but missed the `--follow` flag, the `--since 5m` duration form, and the `--tail` k8s-floor description suffix. Introduced `isPodLogsCommand(cmdPath)` predicate (matches `apps/logs` + every `services/<type>/{id}/logs`) and replaced the four hard-coded `cmdDef.Command == "apps/logs"` match sites in the builder + executor. `followAppsLogs` renamed `followPodLogs` since the poll loop is endpoint-agnostic. `builds/logs` deliberately excluded (different shape: limit-bounded, object envelope).
- **`runos deploy` cross-checks yaml's `cid:` against `--cid`/config cid** (I18-B): pre-fix, `apps diff` already refused on mismatch (`bindToYAML` in cmd/apps.go) but `runos deploy` silently let the flag/config cid win and ignored the yaml. A stale `--cid` against a directory-per-app yaml could push to the wrong cluster. New `deploy.ReconcileCID(callerCID, yamlCID)` helper (sibling to `ValidateAID`) returns the resolved cid or refuses with the verbatim apps_diff error message; wired into both `runDeploy` (replaces the fill-only block right after `LoadConfig`, gating both CLI- and VCS-deploy dispatch) and `runDeploySync` (inserted before the previously-blind `deployConfig.CID = cid` overwrite).
- **`runos config set` validates per-key constraints** (I18-J): pre-fix, the setter accepted any string for any key, including `runos config set cid ""` which silently broke every downstream command that fell back to the default cluster. New `validateConfigSet(key, value)` enforces cid against conductor's `normalizeCid` regex (`[a-z0-9]{3,16}`) with an actionable hint pointing at `runos clusters list`, and console-url/api-url require non-empty + http/https scheme + host via `net/url.Parse`.
- **Pod-logs `--since` capped at 90 days client-side** (I19-G): pre-fix, `apps_logs --since 9999999999` (absurdly large seconds value) returned a bare 500 from the conductor's int handling. New rule in `validateInputValues` rejects pre-network when `since > podLogsSinceCapSeconds` (7,776,000 s = 90 days), with an actionable refusal naming the cap + day equivalent. Predicate-driven via `isPodLogsCommand` so apps/logs + every services/<type>/{id}/logs inherits the gate without per-type code.
- **`runos deploy --json` returns a parseable JSON envelope on success path for VCS deploys** (I24b-A): pre-fix, the VCS branch (`runDeployVCS`) printed text on stdout (`"Deploying app X @ Y..."` / `"Deployment initiated:"`) while only the error path emitted JSON, so `jq .jobId` got a parse error on every successful VCS deploy. The CLI-deploy branch (`runDeploy`) was already correct. `runDeployVCS` now threads `jsonOutput` through; emits `vcsDeployJSONResponse{jobId, appId, sha, configPath, publicUrl?}` to stdout under `--json` while preamble, configPath note, and follow progress route to stderr via new `jobs.FollowJobToWriter` / `FollowJobWithServiceToWriter`. Pairs with the I24-I banner-after-API-2xx fix so a submit-time API rejection (malformed sha, missing app, etc.) doesn't print a misleading "Deploying..." preamble.
- **Deploy banner prints after the API 2xx instead of before** (I24-I): pre-fix VCS deploy emitted the `Deploying app X @ Y...\n  configPath: ...\n` preamble immediately, before the submit-time API validation. Users saw "Deploying..." on a `--sha xyz` (malformed) call that the API then rejected with a 400 — confusing because the operation never actually got past the API. Banner now prints after `svc.DeployVCS(...)` returns 2xx.
- **`-f` / `--file` is uniformly accepted on every dynacmd command** (I24-G): pre-fix the flag was gated on `hasNonPositionalInput` so body-less commands (e.g. `apps replace-manifest`, which takes only the positional app id) rejected `-f /tmp/x.json` with cobra's misleading `unknown flag --file`. The I11-U doctrine ("don't silently ignore user file content") is preserved via a new executor-side gate in `collectInput`: when `-f` is passed AND the command has no non-positional inputs, refuses with `command "X" has no body input; the -f / --file flag is inert here. ...` naming the command and pointing at `--help`. Net effect: every body-less command surfaces the same clear message instead of "unknown flag".
- **`apps pull` no longer writes `sourceDir: ..` on VCS apps** (I24-H): pre-fix, id-subdir pull mode (the default for `--id`) stamped `sourceDir: ..` regardless of deployType, intended for the multi-cluster directory-per-app shape on CLI-deploy projects. For VCS apps, sourceDir is a CLI-deploy concept (build-context root for tarball uploads / `apps_pull --code`) — has no meaning at deploy time because conductor pulls source from the linked git integration at <sha>. The ".." default leaked into VCS yamls and pointed the field at the pull's parent directory (canonical case: `/tmp/x` containing arbitrary tmp content). `pickSourceDir` now takes deployType; for VCS apps the caller default is overridden to "" so the field stays omitempty unless user or server has an explicit value. CLI-deploy apps keep the historical ".." default.
- **`apps sync --json` is accepted in apply mode, not just `--dry-run`** (I24-M): pre-fix, `runos apps sync --json` (apply) refused up-front with `"--json is only valid with --dry-run"`, breaking CI gates that wanted machine-readable confirmation of the applied sync. Apply mode now emits a JSON envelope to stdout at the end of the apply (`{appId, appName, cid, jobIds[], followed, completed}`); progress lines route to stderr so stdout stays pure JSON. Under `--follow + --json`, per-step job progress also routes to stderr via the new `FollowJobWithServiceToWriter`.
- **CLI text output surfaces unknown top-level response fields** (I24-D): pre-fix, the output formatter's manifest-driven path used the declared `output.fields` list as a strict filter, so any field the conductor added to a response after the CLI's manifest snapshot was silently dropped from text mode. Canonical case: conductor 14.2.0 added a `gitlabRunner: {...}` block to `integrations/gitlab-runner/status` (with `contactedAt`, `tagList`, `online`, `paused`, `runUntagged` from the live GitLab API), but `runos integrations gitlab-runner status <id>` continued to show only the historical fields. The formatter now appends unknown top-level keys at the end alphabetically (same I15-C doctrine as error envelopes), and renders nested objects as indented blocks instead of single-line `map[...]` mash. JSON mode already worked.
- **`apps pull` surfaces the conductor's per-app `sourceHint` for VCS apps** (I24b-C): conductor 14.2.0 added a `sourceHint` field to the apps_show response (canonical content for VCS apps: `"VCS app — code lives at <repoUrl>@<branch>. Run 'git clone <repoUrl>' to edit locally; the cloned tree is the build source."`). `pulledAppEntry` gains a `SourceHint` JSON field; `pullOne` extracts it from the apps_show raw response; `printUpdatedApp` prints it as the trailing per-app line. JSON consumers see it automatically.
- **`runos --version` / `-v` / `runos version` all emit the bare version string** (I24-Q): pre-fix cobra's auto-generated `--version`/`-v` rendered `"runos version <X>"` while the explicit `runos version` subcommand printed just `"<X>"`. CI gates piping through one shape stripped a prefix that the other didn't have. `rootCmd.SetVersionTemplate("{{.Version}}\n")` aligns all three forms on the bare format. Picked bare over prefixed because the subcommand's bare contract is the side scripts already depend on.
- **`apps sync --json` apply mode emits the post-apply envelope** (I24-M follow-up): pre-fix the dry-run-only JSON emit branch fired unconditionally, so `apps sync --json` (without `--dry-run`) emitted the plan struct and returned before applying. Now gated on `jsonOut && dryRun`; apply mode falls through to `applySyncPlan` which emits `{appId, appName, cid, jobIds[], followed, completed}` on stdout while the rollout footer + per-step progress route to stderr. Plan preview is suppressed under apply+jsonOut (the per-step "ok (job X)" lines on stderr already cover visibility).
- **`runos deploy --json` (VCS) banner routing pinned with regression tests** (I24b-A follow-up): the preface banner + configPath line under `--json` route via the `human` writer (os.Stderr); extracted `vcsDeployStreams(jsonOutput) (stdout, human)` and `printVCSDeployBanner(human, ...)` so the routing contract has unit-test coverage (the runDeployVCS integration path requires a live deploy.Service and can't be exercised without a real cluster). Future refactors that let the banner leak to stdout under `--json` fail `TestVCSDeployStreams` / `TestPrintVCSDeployBanner`.
- **`runos apps add --provision-ci-variables` flag removed** (iter-25-R2): conductor 15.0.0 rolled back the auto-provision CI flow as a design decision (per-app PAT lifecycle + monorepo blast radius weren't worth the surface area; industry standard is manual PAT setup via `runos account api-keys add`). The I24-U flag was a no-op against any conductor running 15.0.0+ and would have become a 400 in a later cut. The CLI-side `extraFieldsFor("apps/add")` entry is gone; the hook remains in place for the next field that arrives ahead of its manifest entry. Migration: drop `--provision-ci-variables` from any scripts; mint a PAT via `runos account api-keys add` and set RUNOS_API_KEY / RUNOS_ACCOUNT_ID / RUNOS_API_URL on the linked CI project once per account (the same PAT drives every app the account owns).
- **`runos follow <jobId>` pre-validates UUID shape** (I25-V): pre-fix, a typo like `runos follow not-a-uuid` fell through to a network call and surfaced as `Error: job not found: not-a-uuid` (HTTP 404 from conductor). New pure helper `jobs.ValidateJobID(id)` enforces the canonical 8-4-4-4-12 hex pattern client-side; the cobra layer refuses pre-network with `invalid job id "X": expected UUID shape (8-4-4-4-12 hex). Use 'runos jobs list' to find the id you want`. Regression test `TestValidateJobID` covers 9 cases (lowercase, uppercase, empty, missing dashes, off-by-one length, non-hex, slug-shape, sentinel).
- **`runos follow` no longer dumps cobra Usage on terminal job failure** (I25-AB): pre-fix, `runos follow <jobId>` on a job that hits terminal `failed` printed `Error: job failed: ...` then cobra's full `Usage:` block (15+ lines of flag descriptions), drowning the actual error. Job failure isn't an args/flags problem; `SilenceUsage: true` is set on the follow command so the user sees the error and only the error. Exit code stays non-zero, propagated by cobra.
- **`runos apps sync` non-tty confirm: skip the prompt instead of EOF'ing** (I25-AE): pre-fix, `runos apps sync runos.yaml` without `--yes` on a non-tty produced `Apply changes to X? [y/N] Error: read confirmation: EOF` followed by 16 lines of cobra Usage. Now mirrors `runos deploy` and `runos services sync`: when stdin is not a terminal (CI / piped input), the prompt auto-skips since no human can see it. `--yes` remains the explicit opt-out for TTY users. The empty-secret-env wipe gate and other safety refusals are unaffected. `SilenceUsage: true` also set so the Usage block can't reappear via any other confirmation-EOF path.
- **`runos apps sync --json` help text matches post-I24-M reality** (I25-AF): pre-fix the flag description still claimed "only valid with --dry-run" even though I24-M had extended `--json` to apply mode (emitting the post-apply jobId envelope). Help text now describes both behaviours: dry-run emits the structured plan, apply emits the per-step jobId envelope; progress lines route to stderr.
- **VCS deploy dirty-tree gate skipped when `--sha` is explicit** (I25-Y): pre-fix, `runos deploy --app X --sha Y --cid Z` from inside a dirty git checkout refused with `working tree is dirty; commit changes or pass --allow-dirty` even though the yaml wasn't consulted and the build runs against the committed source at `<sha>` on the git host. Local working tree state is by definition orthogonal in that mode. New `shaProvided` capture: the gate only fires when sha was auto-derived from HEAD. When the caller supplies `--sha` explicitly the gate skips entirely, eliminating the spurious refusal on CI-shaped invocations from laptop checkouts.
- **Empty PAT-shape env vars refused early** (I25-G / I25-J): pre-fix, `RUNOS_API_KEY=''` or `RUNOS_ACCOUNT_ID=''` (set-but-empty, the canonical case being a CI secret-store expansion typo like `$VAR_THAT_DOES_NOT_EXIST` resolving to empty) fell through to the cached Firebase token / config.json AccountID silently — runners that intended a PAT flow got unexpected success using the developer's stored credentials. New `auth.ValidateAuthEnvVars(lookup)` distinguishes unset (fine; falls back to interactive auth) from explicitly empty (refuse with `RUNOS_API_KEY is set but empty; either unset it to fall back to interactive auth, or set it to a real value`). Wired into `PersistentPreRunE` so every command sees the gate before any auth path resolves. Regression test `TestValidateAuthEnvVars` covers 6 combinations.
- **401 auth errors carry actionable recovery hints + revoked distinction** (I25-H / I25-I): pre-fix, every 401 surfaced as a bare `Error: API error (401): {"error":"Invalid token"}` regardless of whether the PAT was malformed, revoked, or pointed at the wrong environment. New `formatAuthError` hook in the dynacmd error path renders `authentication refused (401): <msg>` followed by a 3-line checklist (verify `RUNOS_API_KEY`, verify `RUNOS_API_URL` matches the PAT's environment, mint a fresh PAT). When conductor supplies a `code` field (e.g. `REVOKED`) or `revokedAt` timestamp, both surface distinctly so CI logs spell out "revoked at <ts>" instead of conflating revoked with malformed. Server-side extension point: any future structured signal in the 401 body is picked up automatically. Regression test `TestFormatAuthError` covers 4 cases.
- **Hand-authored yaml routing to existing VCS app surfaces the VCS shape** (I25-M): pre-fix, a `runos.yaml` with only `app: <name>` (no `id`, no `deployType: vcs`) sent to `runos deploy` routed to the CLI-deploy "create new app" code path and produced `An app named 'X' already exists (ID: <appid>). Run 'runos deploy sync' to link to existing app, or rename the app in runos.yaml.` — but `deploy sync` is a CLI-deploy verb that doesn't make the VCS shape obvious. `AppInfo` now carries `DeployType`, and `cmd/deploy.go` branches on it: VCS-shaped existing app surfaces a 3-option remediation hint (`runos apps pull --id <id>` to fetch the canonical yaml, or hand-add `id: <id>` + `deployType: vcs`, or deploy directly via `runos deploy --app <id> --sha <sha>`). CLI-shaped path keeps the legacy hint.
- **Manifest fetch survives version-endpoint failures on fresh installs** (I25-D): pre-fix, on a fresh `~/.runos/` the manifest loader's first call hit `/cli/manifest-version` to decide whether to refresh the local cache; when that endpoint failed (older conductor without the version route, transient gateway error, wrong `RUNOS_API_URL`), the loader gave up with `no manifest available: failed to read manifest: open ~/.runos/manifest.json: no such file or directory`, even though `/cli/manifest` itself would have worked. Now falls through to `fetchManifestRaw` when version-check fails AND there's no local cache; the manifest is saved to disk so subsequent runs short-circuit normally. The combined error (when both fall throughs fail) names both root causes so the user isn't chasing a phantom "manifest missing" when the underlying issue is reachability.
- **Recovery hint for missing config covers PAT path** (I25-F): pre-fix, `ErrConfigNotFound` named only the interactive recovery path (`runos config env <environment>`) — but PAT-driven CI runners don't run that flow, they set `RUNOS_API_URL` + `RUNOS_API_KEY` + `RUNOS_ACCOUNT_ID`. The error now lists both paths explicitly so CI users aren't pushed toward an interactive Firebase login they don't need.
- **Manifest-load failure at init time names the disabled surface** (I25-E): pre-fix, when `registerDynamicCommands` failed (canonical case: fresh install where the version-endpoint hiccup landed before I25-D's fallback), the user-facing failure for a subsequent `runos apps show --cid X --id Y` was a misleading `unknown flag: --cid` because the dynacmd commands had silently dropped out of cobra's tree. The init-time stderr now spells out that dynamic commands (apps show / services list / integrations * / account * ...) are unavailable for this invocation AND names the two recovery paths (`runos manifest update` or verify `RUNOS_API_URL` / `RUNOS_API_KEY`). The downstream "unknown flag" error remains structurally unavoidable without restructuring cobra init ordering; this fix at least makes the root cause visible above the misleading symptom.
- **`deploy.AppInfo` carries `deployType`**: prior shape decoded only id/name/port from `GET /apps`, so callers that needed to branch on deployType had to make a follow-up `GET /apps/:id`. The new field is populated by conductor's apps-list response and consumed by I25-M's hand-authored-yaml branching.
- **401 renderer reads conductor 14.9.0's `reason` field** (I25-H/I follow-up): the initial I25-H/I fix anticipated server-side `code` + `revokedAt` extension fields, but conductor 14.9.0 landed `reason: 'revoked' | 'expired'` plus the matching `revokedAt` / `expiredAt` timestamp instead. `formatAuthError` now matches the actual wire shape: a `reason=revoked` body renders `authentication refused (401): Invalid token [revoked at <ts>]`; `reason=expired` renders `[expired at <ts>]`. The `error: "Invalid token"` string is preserved for backwards compatibility. Unknown reasons surface bracketed as-is so any future enum value (e.g. `reason: "scope-denied"`) is visible without a CLI release. Regression test `TestFormatAuthError` extended with the new wire shape.
- **`apps sync` surfaces conductor 14.9.0's apps-update no-op** (I25-AD): pre-fix, the apps_sync apply path always reported `(job <id>)` from the yaml-PATCH step even when conductor short-circuited the redeploy because the body equalled the stored AppDocument. Hot loops produced phantom job IDs whose follow-status was always "completed instantly" — confusing because no actual rollout ran. Conductor 14.9.0 now returns `{ osid, noOp: true, message }` HTTP 200 for the no-change case; CLI surfaces it as `yaml: PATCH no-op (<message>)` and skips both the job-tracking and the follow-wait. New `Service.UpdateAppFull` returns the structured ack alongside the legacy jobID; `Service.UpdateApp` stays a thin wrapper for callers that only need the id. Regression tests `TestService_UpdateAppFull_NoOpResponse` + `TestService_UpdateAppFull_QueuedJob` pin both response shapes.
- **Array-typed manifest flags accept JSON values verbatim** (I25-B): pre-fix, `runos apps service-port-mappings set --service-port-mappings '[{"port":3000,"standardHttps":true}]'` was rejected with `parse error on line 1, column 2: bare " in non-quoted-field`. pflag's `StringSlice` split the value on the `,` inside the JSON, then choked on the `"` it found in what it thought was a CSV field. The dynacmd builder now binds `array` fields via pflag's `StringArray` (each `--flag <value>` invocation taken verbatim, no CSV splitting), and the executor passes the collected slice through a new `coerceArrayFlagValue` helper that JSON-decodes the elements when possible: single-invocation JSON arrays unwrap to a real `[]any` on the wire; repeated `--flag '{...}' --flag '{...}'` becomes a `[]any` of objects; bare-string lists (`--tags a --tags b`) pass through as `[]string`. Mirrors the MCP executor's existing `coerceJSONString` so CLI and MCP behave identically on object/array inputs. Regression test `TestCoerceArrayFlagValue` covers 5 cases (single JSON array, repeated JSON, bare strings, empty, mixed-fallback).
- **Cobra Usage block silenced when manifest pre-flight fails** (I25-E): pre-fix, when `registerDynamicCommands` failed at init time, the user-facing failure for a subsequent `runos apps show --cid X --id Y` was `Error: unknown flag: --cid` followed by cobra's 16-line `Usage:` block (showing only the four static `apps` subcommands `diff list-previous-uploads pull sync` because every dynacmd-registered leaf had silently vanished). The manifest-fail diagnostic sat three screens back, drowned by the noise. Setting `rootCmd.SilenceUsage = true` + `rootCmd.SilenceErrors = true` when the init-time manifest load fails strips both the misleading flag-parse error and the truncated Usage block from cobra's fallback path; the actual root-cause diagnostic (already emitted to stderr, naming the disabled surface and the recovery commands) is what the user reads. Non-zero exit code preserved for CI gates.
- **`runos account api-keys add` defaults `--expires-at` to 90 days** (I25-AP): pre-fix, conductor's `apps_add` setupInstructions response surfaced a `createPatCommand` like `runos account api-keys add --name <X>` for users to copy-paste — but the CLI marks `expiresAt` as required (and conductor's `createPatCommand` deliberately omits expiry because rotation cadence is caller-policy). Verbatim copy-paste failed with `missing required argument: expiresAt (pass --expires-at, or include expiresAt: in -f file)`. The CLI now injects a 90-day RFC3339 default at the top of the dynacmd RunE, before the missing-required gate fires, when `--expires-at` is omitted AND no `-f` body file supplies `expiresAt:`. Explicit user input (flag or `-f`) wins. 90d matches the api-keys topic's documented rotation cadence and conductor's documented `limited`-role default. New `applyCLIDefaults` helper hooks the carve-out by command path so future "createPatCommand"-style usability gaps land in the same place. Regression test `TestApplyCLIDefaults_APIKeysAddExpiresAt` covers default-injection, explicit-wins, and other-command-untouched.
- **Env-vars endpoints accept the conductor 16.0.0 `{envVars: {...}}` envelope** (I26-O, regression): pre-fix, conductor flipped `GET /apps/:id/secret-env-vars` (and the plain `/env-vars` sibling) to return an envelope object as part of the 16.0.0 response-shape direction. The CLI's struct still expected the legacy bare `{KEY: value, ...}` shape and rejected every response with `failed to parse response: json: cannot unmarshal object into Go value of type string`. This took the entire IaC reconciliation surface (`apps pull` / `apps diff` / `apps sync` / `runos deploy`'s pre-sync env merge) offline until the CLI was bumped. New shared parser `parseEnvVarsResponse` in `internal/apps/service.go` (mirrored in `internal/deploy/service.go` to preserve the package-dependency boundary) accepts both shapes: a single-key `{envVars: ...}` object unwraps to its inner map; everything else parses as the bare legacy map. Forward-compat with the older bare-map endpoints so the CLI rounds-trips both during the transition window. Regression tests `TestParseEnvVarsResponse` + `TestService_GetAppSecretEnvVars_AcceptsEnvelope` + `TestService_GetAppSecretEnvVars_AcceptsBareMap` + `TestParseEnvVarsResponse_DeployCopy` pin both shapes against fake conductor handlers.
- **Missing-required hint omits unregistered flag form** (I26-S): pre-fix, the dynacmd error for a missing required field always read `<field> (pass --<flag>, or include <field>: in -f file)` regardless of whether the flag actually existed. Object-typed fields like `envVars` on `apps/env-vars/set` have no good flag form (the builder type switch skips object), so the suggestion pointed at a `--env-vars` flag that cobra then rejected as unknown. The user landed in a loop: required-arg error → suggested flag → unknown-flag error → look at `--help` → neither the field nor its flag are shown. The new `formatMissingFieldHint` helper probes cobra's registered flags before naming the flag form; when no flag exists, the message recommends only the `-f body.yaml` path with the canonical field name. Regression test `TestFormatMissingFieldHint` covers both branches.
- **`--help` lists object-typed body fields with a `-f` discoverability note** (I26-P): pre-fix, object-typed body fields with no flag form (`requires` on `apps/update`, `envVars` on `apps/env-vars/set`, etc.) were effectively undiscoverable on PATCH-shape endpoints where the field is optional and the missing-required gate never fires. Users reaching for `runos apps update --requires <...>` got "unknown flag" with no breadcrumb to the actual surface. The new `buildLongDescription` helper extends cobra's Long help text on every dynacmd leaf: when the manifest declares any object-typed body field, the Long block lists each one ("`requires` (required) — Service dependencies (alias → {id, type, config, env})") under a "Body fields without a flag form (pass via -f body.yaml):" header so `runos <verb> --help` carries the full input surface. Empty when no object fields are declared (no change for the common case). Regression test `TestBuildLongDescription` covers presence/absence, required marker, and positional-object skip.
- **List-style endpoints accept envelope responses on every consumer** (I26-O / I26-U follow-up): the initial I26-O fix covered `apps_secret-env-vars` + `apps_env-vars`; iter-26-R1 surfaced that conductor's envelope-everywhere direction had also wrapped `apps_list` (`{apps: [...]}`), `jobs_list` (`{jobs: [...]}`), `services_postgresql_users` (`{users: [...]}`), `apps_overrides_list` (`{overrides: [...]}`), `apps_logs` (`{entries: [...]}`), and `apps_network-access` (`{endpoints: [...]}`). The CLI's bare-array consumers broke in turn — `apps_pull` failed with `cannot unmarshal object into Go value of type []apps.AppSummary` because `Service.ListApps` decoded directly into `[]AppSummary`. New shared `unmarshalListResponse(data, key, out)` helper in `internal/apps/service.go` (mirrored as `unwrapArrayEnvelopeDeploy` in `internal/deploy/service.go` and `unwrapArrayEnvelope` in `internal/output/formatter.go` + `internal/dynacmd/executor.go`, to keep package-dependency boundaries one-way) accepts both shapes — single-key object whose value is an array unwraps to the inner array; bare top-level arrays pass through unchanged. Routes: `apps.Service.ListApps`, `apps.Service.ListOverrides`, `deploy.Service.FindAppByName`, `output.Formatter.formatArray` (text-mode rendering of every dynacmd list endpoint), and the dynacmd executor's pod-logs follow loop (`seedSeenSet` / `filterUnseenLogEntries`). Regression tests `TestUnmarshalListResponse` + `TestUnwrapArrayEnvelope` + `TestService_ListApps_AcceptsEnvelope` pin both shapes against fake conductor handlers. IaC reconciliation surface (pull / diff / sync) and CI consumers of every list endpoint round-trip the rollout window cleanly.
- **Ambiguous `key=value` form refused for object-array fields with a pointer to JSON** (I26-E CLI side): pre-fix, `runos apps service-port-mappings set --service-port-mappings 'port=3000'` (the obsolete I25-B workaround, since the I25-B fix landed StringArray + JSON coercion natively) passed the literal string through to the wire as `["port=3000"]` and conductor refused with `servicePortMappings[0] must be an object (got string)`. The conductor message is correct but doesn't tell the CLI user what to type. New pre-network gate `refuseAmbiguousKeyValueArray(flagName, raw)` runs inside `collectInput`: any element containing `=` that doesn't parse as JSON surfaces `--<flag>: element "<elem>" looks like \`key=value\` shape, but this field expects structured objects. Pass JSON instead, e.g. --<flag> '{"port":3000,"standardHttps":true}' (single object) or --<flag> '[{...},{...}]' (array). Repeat the flag to add multiple elements.` Skipped on `format: "key_value"` fields (tag-style endpoints use colon-separated `key:value` semantics, handled by `parseKeyValueTags`). Legitimate bare-string lists (`--tags one --tags two`) and JSON elements both pass. Regression test `TestRefuseAmbiguousKeyValueArray` covers 7 cases including mixed JSON + k=v fallthrough.
- **MCP tool schemas declare typed `additionalProperties` for map-of-object fields** (I26-N): pre-fix, every `object`-typed manifest field projected to MCP as `additionalProperties: {type: "string"}`, with a single carve-out for `providerOptions`. `requires` (apps/add / apps/update / deploy) is the canonical map-of-struct field — alias → `{id, type, config, env}` — and LLM clients following the schema strictly stringified the payload, then conductor rejected with `requires.X must be an object`. Manifest.Field gains `ValueType` + `ValueFields` (parallel to the existing `ItemType` + `ItemFields` for arrays); the MCP server's new `projectObjectValue` helper emits the rich schema when the manifest declares them. As a transition-window bridge until conductor's manifest ships ValueType/ValueFields for `requires`, the same helper carries a hardcoded fallback for that field name only (id+type required, config+env optional, both `map[string]string`). The fallback drops out automatically the moment the manifest declares its own ValueType. The legacy `{type: "string"}` default still applies to every other object field, preserving back-compat for the existing map[string]string fields whose manifest entries pre-date ValueType. Regression test `TestProjectObjectValue` covers all four branches (providerOptions drop, manifest-driven, requires hardcode, default fallback) plus the manifest-wins-over-hardcode contract.
- **`runos <verb> --help` self-consistent on object-only body fields** (I26-P, closed via I26-S resolution pattern): `runos apps update --help` now lists `requires` under the Long block's "Body fields without a flag form (pass via -f body.yaml):" header (shipped earlier as `buildLongDescription`), and conductor 17.6.1's manifest description appends an in-line "This field has no `--requires` flag; pass via `-f body.yaml`" recovery hint. Both signals visible in a single `--help` output. No flag form is exposed (decision: keeping the surface small; `-f body.yaml` is the documented path for object-shaped body fields). The same pattern closed I26-S in the previous round.
- **VCS deploy `configPath` fallback line uses calm phrasing** (I27-H): pre-fix, every successful VCS deploy emitted `configPath: <not sent> — using whatever the AppDocument has stored` on the post-2xx banner. The phrasing read like an error/warning ("not sent" + "whatever") for a completely normal code path (CI deploys with `--app` and no yaml on disk delegate configPath resolution to the AppDocument by design). The line is now `configPath: (using AppDocument default)`, a calm declarative status with no alarmist hedge. Regression test `TestPrintVCSDeployBanner` updated to assert both branches: non-empty configPath prints the explicit path with no fallback hint, empty configPath prints the calm fallback with no `<not sent>` substring.
- **MCP `services_pull` maps `service_id` schema field to CLI `--id` flag** (I27-L): pre-fix, calling `mcp__runos__services_pull cid=mycluster2 service_id=mysvc type=postgresql out=<dir>` surfaced `services_pull failed: Error: unknown flag: --service-id`. The MCP server's `buildServicesPullArgs` translated the schema's `service_id` field to a `--service-id` CLI argument, but `runos services pull` registers only `--id` (no `--service-` prefix). Disambiguation in the schema (so the LLM doesn't confuse it with `cid` / `aid`) shouldn't leak into the wire shape. The argv translator now emits `--id <sid>` regardless of the schema field name. Regression test `TestBuildServicesPullArgs_ServiceIDMapsToIDFlag` asserts the argv never contains `--service-id` and `TestBuildServicesPullArgs_PassesForceAndYAMLPositional` pins the `--force` + `-- <yaml>` tail.
- **`runos deploy --json` VCS-conflict path is pure JSON** (I27-P): pre-fix, when `runos deploy --json` hit the "yaml is missing the VCS shape" remediation path, the 4 lines of plain-text guidance (`An app named 'X' already exists on this cluster...`, `Hand-authored yaml is missing the VCS shape. Either:`, plus the 3 numbered fix options) wrote to stdout before the deferred `emitJSONError` envelope, so `jq .` parsing on the consumer side hit `parse error: Invalid numeric literal at line 1, column 3`. The guidance now routes through the existing `progress()` writer (stderr under `--json`, stdout otherwise), keeping stdout pure JSON for the JSON envelope while preserving the human-readable guidance on stderr for TTY callers. The legacy CLI-deploy "Run 'runos deploy sync' to link" hint gets the same routing.
- **`unwrapArrayEnvelope` covers conductor 17.7.0's list-endpoint migration** (I27-T verification): conductor 17.7.0 wrapped the last five bare-array list endpoints (`domains`, `cluster-domains`, `integrations`, `nodes`, `services_<type>_list`) in single-key envelopes (`{domains:}`, `{clusterDomains:}`, `{integrations:}`, `{nodes:}`, `{services:}`) to complete the iter-26 envelope-everywhere migration. The CLI's `internal/output/formatter.go:unwrapArrayEnvelope` helper has been shape-keyed (any single-key object whose value is an array) rather than key-keyed since I26-O, so the text-mode formatter already renders the new shapes without any code change. The `--json` consumer surface continues to pass the response through verbatim (so callers see `{domains: [...]}` not the bare array; this matches the iter-27-R0 expectation already validated for `apps list` / `jobs list` / `apps overrides list`). New sub-test `iter-27 envelope keys all unwrap` enumerates all five new keys against the helper to self-document the closure and catch any future regression that special-cases envelope key names.
- **Topic docs**: `gitignored/mcp-topics/applications.md` gains two notes inline with the existing "sourceDir and dockerfile" section: (I27-M / I27-N) pulled yaml is the `apps_update` body shape, not a faithful copy of the committed yaml — `configPath`, `sourceDir`, and `dockerfile` are deliberately omitted because they live on the AppDocument and committed yaml respectively, not on the drift-tracked surface; editing them in the pulled file silently no-ops on `apps_sync` and `apps_diff` won't surface drift. (I27-G) a new "Static-site Dockerfile templates (non-root constraint)" subsection documents that `nginx:alpine` won't start as a non-root user on a RunOS cluster (binds port 80) and recommends `nginxinc/nginx-unprivileged:1.27-alpine` as the drop-in for static sites, ports already aligned to 8080.
- **VCS deploy 4xx returns typed `*APIError` so `--json` flattens cleanly** (I27-Z): pre-fix, `runos deploy --app X --sha <bad-sha> --json` produced a doubly-nested envelope where the outer `error` key was a string concatenating `"failed to trigger VCS deploy: API error (400): "` plus the inner conductor body as escaped JSON text (`"{\"error\":\"Commit ... not found\"}"`). CI consumers piping into `jq .error` got the top-level message but lost the structured inner fields and had to peel two layers of JSON. `internal/deploy/service.go:DeployVCS` now returns `&APIError{StatusCode, Body}` on `resp.StatusCode >= 400` (matching the existing `FindAppByName` / `GetApp` shape in the same file), so `cmd/apps_pull.go:emitJSONError`'s existing `errors.As(err, &deployErr)` fallback unmarshals the inner body and emits the canonical flat envelope `{"error": "<conductor msg>", "statusCode": 400}` instead. Single source of truth for the error shape across CLI and VCS deploy branches. Regression test `TestDeployVCS_ReturnsTypedAPIErrorOn4xx` pins the typed-error contract against a fake conductor 400 response.
- **`runos apps logs --tail 0` refused client-side on pod-logs verbs** (I27-AB): pre-fix, `--tail 0` was accepted by the integer-validator's non-negative gate and forwarded to the API, which forwards it to kubelet, which interprets `--tail=0` as "use default" rather than "return zero entries" — so the caller asking for zero log lines got exactly one back. The new branch in `validateInputValues` refuses `--tail 0` on `isPodLogsCommand` verbs with `--tail 0 is ambiguous (kubelet treats it as 'use default', returning ~1 entry). Pass --tail >= 1 to limit the slice, or omit --tail for the default`. Non-logs integer fields are untouched (e.g. `replicas: 0` for scale-to-zero remains valid). Regression test `zero tail refused on pod-logs (I27-AB)` flipped the prior `zero tail OK` expectation; the negative-int regression case stays in place.
- **Boolean flag space-form error suggests equals-form** (I27-AC): pre-fix, `runos apps overrides update --id app01 --enabled false` surfaced as `ambiguous id: positional "false" and --id="app01" disagree; pass only one` because cobra parses `--enabled` as a no-value boolean (true by presence) and the next token (`false`) lands in the positional slot, colliding with `--id`. The error pointed at `--id`, leaving the user no breadcrumb to the actual cause (space-form on a boolean flag). The error now appends `If you meant a boolean flag, use --<flag>=false (equals-form); space-separated values land in the next positional slot` when the positional value is the literal `true` or `false` AND the command declares any boolean flag. The plain disagreement message stays unchanged for non-boolean cases. New helper `hasBoolFlag(cmdDef)` keeps the predicate close to the call site; regression tests cover both `true` and `false` variants alongside the non-boolean baseline.
- **Envelope handling extends to dependents / dependencies endpoints** (I27-AA verification): Conductor 17.10.0 wrapped the three remaining bare-array readers the iter-27 R1 sweep missed (`services_dependents`, `apps/:id/dependencies`, `services/:type/:id/dependencies`) in single-key envelopes (`{dependents: [...]}` / `{dependencies: [...]}`). The CLI's shape-keyed `unwrapArrayEnvelope` already handles them; new sub-test `iter-27 R2 dependents / dependencies envelopes unwrap` enumerates both keys against the helper to self-document the closure. No CLI binary change.
- **`-f /dev/stdin` reads alias the cached `-` sentinel** (I27-S / I27-X root cause): pre-fix, `runos apps env-vars set ... -f /dev/stdin <<< 'envVars: {}'` (and any kubectl-style invocation passing the literal `/dev/stdin` path instead of the `-` sentinel) drained stdin twice: first inside `bodyFileProvidesField` / `bodyFilePresentsField` from the missing-required pre-flight gate, then again inside `collectInput`. The `loadYAMLFile` stdin cache was keyed on the literal `-` only, so the `/dev/stdin` path bypassed it; the second read got 0 bytes (EOF), `yaml.Unmarshal` produced `nil`, and the wire body sent `null`. Conductor (correctly) returns a structured `400` for a real empty body (`{envVars: {}}` → "Refusing to clear ALL plain env vars on an empty payload..."); on a `null` body its internal-error path produced a bare `{error: "Internal server error", statusCode: 500}` which the test bench had attributed to conductor (I27-S env-collision + I27-X empty-payload). New `isStdinPath` helper aliases `-`, `/dev/stdin`, `/dev/fd/0`, and `/proc/self/fd/0` into the same `sync.Once`-cached branch so every stdin shape round-trips consistently across pre-flight and dispatch. Conductor needed no fix: both 400s render correctly when the CLI sends a non-`null` body. Regression tests `stdin alias /dev/stdin caches like dash sentinel (I27-S/X)` and `isStdinPath enumerates every stdin alias` pin both halves.
- **`runos deploy` validates the `dockerfile:` path against the resolved archive root before upload** (I27-Y pre-flight): pre-fix, a misconfigured `dockerfile:` field (typo, or a path relative to the yaml's own directory instead of `sourceDir` as the convention demands) silently uploaded the tarball, and the cluster-side build server failed late with `failed to read dockerfile: open <name>: no such file or directory` after the user had already burned the archive-upload round-trip. New `ResolveDockerfilePath(archiveRoot, dockerfile)` helper in `internal/deploy/config.go` (symmetric in shape with `ResolveArchiveRoot`) rejects absolute paths, paths that escape the archive root, missing files, and non-regular files (e.g. a `Dockerfile` directory). Wired into `cmd/deploy.go:runDeploy` right after `ResolveArchiveRoot` so the gate fires before `PrepareDeployment` and `CreateTarball`. Empty `dockerfile:` defaults to `Dockerfile` at the archive root (Docker-frontend default, preserved). Regression test `TestResolveDockerfilePath` covers default + monorepo `apps/api/Dockerfile` + missing + absolute + escapes + variant `Dockerfile.prod` + directory-shaped target.
- **Pulled VCS yaml round-trips `configPath`** (I27-M / I27-N): pre-fix, `runos apps pull` for VCS apps wrote `sourceDir` + `dockerfile` (round-tripped from the conductor 17.7.0 AppDocument reconciliation) but always omitted `configPath`. A fresh `git clone && runos apps pull` produced a yaml that the user couldn't tell where (in the source repo) the canonical yaml lives. New `PulledApp.ConfigPath` field with `yaml:"configPath,omitempty"`; `BuildPulledApp` reads `raw["configPath"]` so the round-trip now carries every build-metadata field the AppDocument stores. CLI-deploy apps (no stored configPath) still pull yamls without the key thanks to `omitempty`. Deploy already accepts `configPath:` as an explicit override in the local yaml (`cmd/deploy_vcs.go:resolveVcsConfigPath` honours it ahead of the git-rev-parse auto-derive), so the new field is wire-compatible end-to-end. Regression tests `TestBuildPulledApp_VcsBuildMetadataRoundTrip` (positive) + `TestBuildPulledApp_CliDeployOmitsConfigPath` (omitempty).
- **`runos services <db> exec-sql --read-write` warns when raw DDL bypasses conductor's user-list cache** (I27-AE residual): conductor 17.13.0 added per-verb cache-invalidation hooks to `grant-database` / `revoke-database` / `create-user` etc. so `services_<db>_users` stays in sync. Raw `exec-sql --read-write 'DROP ROLE foo'` still bypasses those hooks: the DDL hits the live database, succeeds, and the conductor's cached listing keeps the role around until something else triggers a refresh. The CLI can't refresh the cache from here, but the new post-dispatch hook in `internal/dynacmd/executor.go:warnIfRawDDLBypassedCache` detects destructive USER / ROLE / DATABASE DDL (DROP / CREATE / ALTER, regex-keyed for permissiveness) on a successful `services/<db>/{id}/exec-sql` and prints a one-line stderr warning naming the gap and the managed verbs that DO refresh the cache. Read-only queries (`readWrite: false`) and non-DDL queries pass silently. Regression test `TestQueryHasRawUserRoleDDL` covers 17 cases (positive + negative + comment-prefix + identifier-token-boundary).
- **`deploy.GetAppDependencies` accepts the conductor 17.7.0 `{dependencies: [...]}` envelope** (I27-AG): pre-fix, `runos deploy`'s laptop dependency check decoded `apps/:id/dependencies` directly into `[]deploy.AppDependency` and the conductor's envelope-everywhere migration (sibling of I27-AA / I27-T sweep) hit `cannot unmarshal object into Go value of type []deploy.AppDependency`, taking the dependency-resolution path offline (LOW: warning-only, doesn't block deploy outcomes, but pollutes the log stream). The existing `unwrapArrayEnvelopeDeploy` helper (already in use by `FindAppByName`) is now also threaded through `GetAppDependencies` so the legacy bare-array shape AND the new envelope shape both round-trip cleanly during the migration window. One-line wire-up, four-case regression test `TestGetAppDependencies_AcceptsEnvelope` covers envelope / legacy / empty-envelope / empty-bare-array.
- **Wire-shape regression test pins `dockerfile` field path-preservation on the deploy body** (I27-Y verification): I27-Y reports persistently flagged the CLI as the source of the build server's basename-only `--opt filename=Dockerfile` invocation. New `internal/deploy/wire_shape_i27y_test.go:TestPrepareDeployment_WireShape_DockerfilePath` spins up a fake conductor with `httptest.NewServer`, captures the exact bytes the CLI POSTs to `/prepare-cli-deployment` for a monorepo-shaped `DeployConfig{SourceDir: "../../..", Dockerfile: "apps/api/Dockerfile"}`, and asserts the wire body carries `dockerfile: "apps/api/Dockerfile"` (full path) AND drops `sourceDir` (`json:"-"`). End-to-end confirmation that the path stripping the build server observes happens downstream of the CLI, not in it. The earlier I27-Y CLI work (`ResolveDockerfilePath` pre-flight gate + `NginxDockerfileHint` advisory) covers the CLI's available surface.
- **`runos deploy` advises against bare `nginx:` base images for static sites** (I27-G CLI surface): companion to the `applications.md` "Static-site Dockerfile templates (non-root constraint)" docs section. A Dockerfile that pulls the upstream `nginx:<tag>` image (binds port 80, requires root) crashes the pod with `CrashLoopBackOff` at startup on every RunOS cluster because cluster policy refuses root containers. New `NginxDockerfileHint(dockerfilePath)` helper in `internal/deploy/config.go` scans the Dockerfile for `FROM nginx:<tag>` lines (case-insensitive, `--platform=` flag-tolerant, multi-stage-aware, word-boundary-checked so `mynginxfork` doesn't trip) and returns a one-line stderr hint pointing at the `nginxinc/nginx-unprivileged:<tag>` drop-in (listens on 8080 as non-root). Wired into `cmd/deploy.go:runDeploy` right after the I27-Y `ResolveDockerfilePath` pre-flight so the hint fires before any upload. Non-blocking: some users patch the upstream image themselves to drop root, so refusal would be too aggressive; an advisory is the right tradeoff. Regression test `TestNginxDockerfileHint` covers bare nginx + unprivileged-drop-in (negative) + multi-stage (intermediate-nginx triggers) + token-boundary (`mynginxfork` doesn't trigger) + missing file.

### Renames (breaking since v0.3.9)

- **Env var**: `CONDUCTOR_API_URL` → `RUNOS_API_URL`. Update CI secrets and shell rc files.
- **Config key**: `runos config set conductor-url ...` → `runos config set api-url ...`. Existing on-disk config files keep working unchanged (the internal JSON field is still `conductor_url`).
- **Status output label**: `Conductor:` → `API:` in `runos status`.
- **Topic prose / README**: every reference to the internal codename "conductor" replaced with "RunOS API" or equivalent. Internal Go field names and the `RemoteDomains.Conductor` CDN-config schema kept as-is.

### Internal

- `internal/apps/`, `internal/services/`: new packages backing the IaC commands.
- `internal/auth/resolve.go`: `ResolveToken(cfg)` is the single auth-token entry point.
- `internal/dynacmd/executor.go`: `ExecuteWithInput` programmatic entry; `*APIError` typed error; shared `dispatch` between Execute paths.
- `internal/manifest/types.go`: `Output.Fields` typed as `[]OutputField` with custom Unmarshal/Marshal for forward-compat.
- `internal/jobs/`: `EmitFollowDeltas(io.Writer, ...)` (replaced terminal-clear + spinner repaint), `EmitFollowLogs` for streamed work-item output.
- `internal/git/`: minimal wrapper around `git rev-parse` / `git status` for VCS-deploy SHA resolution.
- New direct deps: `github.com/pmezard/go-difflib` (unified-diff output), `golang.org/x/term` promoted from indirect to direct.

### Release-workflow

- `vX.Y.Z-<suffix>` tags are auto-marked as GitHub prereleases (so `releases/latest/...` keeps serving the previous stable). Stable tags (`vX.Y.Z` with no suffix) become the latest. The release workflow creates the release as a draft so asset uploads succeed under Immutable Releases, then publishes the draft in a follow-up step. Release notes are extracted from this CHANGELOG by section header.

## v0.3.9

### New

- **Empty-secret-env wipe gate**: `apps sync` now refuses to push when the local secret-env file is empty (or carries only platform-injected names like `DATABASE_URL`) AND the server has user-set secret keys. Catches the fresh-checkout footgun where a gitignored secret file isn't on disk and the LLM/CI silently wipes prod secrets. The refusal names the keys that would be deleted. Pass `--allow-empty-secret-env` (CLI) / `allow_empty_secret_env=true` (MCP) when the wipe is intentional. The `--yes` confirm-skip flag does NOT waive this gate, since `--yes` is "skip the prompt for the safe case" and not "I'm OK with destructive ops".
- **`apps pull --keep-env`**: opt-out from env file rewrites. `apps pull` writes both `.runos.<cid>.<id>.env` and `runos.<cid>.<id>.config.env` from server values by default; `--keep-env` preserves the local files instead. Useful when the user has dev-only env edits they want to keep while still refreshing yaml, secret-files, and overrides. Stdout shows the kept paths so the user knows nothing was rewritten and can run `apps diff` to see the divergence. Exposed on the MCP `apps_pull` tool as `keep_env`.
- **`jobs_follow` MCP tool**: long-poll streaming wrapper around `runos follow <jobId>`. Blocks until the job reaches a terminal state (success / failed / cancelled) or the 10-minute subprocess timeout fires, then returns the full streamed work-item log + final status as a single text payload. The canonical "wait until done" verb for orchestrations: cheaper than polling `jobs_show` in a loop and doesn't burn the LLM's prompt cache. Read-only.
- **TESTING.md**: testing philosophy, conventions, patterns, and a running list of regression tests by fix. The bar: a test earns its place if a future change that re-introduces a known bug would fail it. Pure-function regression tests on extracted helpers are the dominant pattern; we explicitly do NOT write cobra-level subprocess tests or end-to-end tests against a live conductor.

### Bug fixes

- **`runos deploy` env merge flipped to local-wins**: the pre-deploy sync used to refuse on any same-key-different-value conflict between local and server, blocking the dominant path (every version bump, every flag flip) until the user manually reconciled. The merge now copies the local file verbatim and adds only server-only keys; the deploy that follows pushes local up and replaces the server-side env in full. Same-key-different-value is silently the local value's win, which matches what the user expected when they edited the file.
- **`runos deploy` skips env file write when the merge is a no-op**: if the local file already has every server key, the merge skips the write entirely. Prevents the inverse footgun where a fresh checkout with no local env file would produce a strict no-op merge, the file would never materialise, and the subsequent deploy body would carry an empty `customEnvVars` map that conductor interpreted as "user wants empty ConfigMap" and wiped the server's env on every deploy.
- **`apps sync` override delete now removes the orphan local file**: the delete op carries `LocalLeaf` (the leaf filename inside `appDir/overrides/` that pull would have written for this override, derived via `OverrideFilenames` over the full server list so collision-disambiguated names match what pull wrote). Apply unlinks the local file alongside the server delete; previously deleting an override server-side left the local file orphaned and the next pull-then-sync would re-create it.
- **`apps diff` no longer flags local-only `sourceDir` as drift forever**: `sourceDir` is a CLI-only field (build-context resolution for `runos deploy`) that never reaches conductor and never appears in server-rendered yaml. The diff engine strips top-level `sourceDir:` lines from local bytes before comparison. Pulled yamls that include `sourceDir: ..` (the directory-per-app shape) no longer report drift on every diff.
- **`apps pull` preserves `resourceRequirementClassId: "custom"`**: prior versions rewrote the literal string `"custom"` as empty during pull, which fought with `apps show` (which surfaced `resourceRequirementClassId="custom"` from the server's `resolveRRC` synthesis). Pull now preserves the literal so `apps_show` and `apps_pull` return symmetric views; materialised cpu/memory fields are still emitted alongside, since `"custom"` by itself carries no values.
- **`apps sync` no longer renders preserve-sentinels as drift**: `clusterDomainId`, `resourceRequirementClassId`, and `replicas` are partial-update fields on the conductor's PATCH endpoint (omitted local value means "preserve server value", not "clear / set to zero"). The wire-body builder already omitted these correctly, but the dry-run plan was rendering alarming `replicas: 1 -> replicas: 0` lines for every yaml that omitted them, scaring users into refusing the (harmless) sync. Drift reporting now mirrors the wire body's omit logic.
- **`apps diff` exits 2 on drift**: structured exit code so CI can branch on "config drift detected" without parsing stdout. Exit 0 = in sync; exit 2 = drift; any other non-zero = real failure.
- **MCP `apps_diff` translates exit code 2 to success**: drift is the structured signal `apps_diff` returns, not a failure mode. The MCP wrapper now hands the drift report back to the LLM caller as a normal text payload instead of wrapping it in a red error block. The translation lives in a pure helper (`interpretAppsCommandResult`) tested directly with synthesized `*exec.ExitError`. CI users still see the non-zero exit at the CLI layer.
- **`services sync` class-only swap no longer flips class to "custom"**: pulling a service materialises the active class's cpu/memory baseline into the local yaml. Editing only the class line and syncing was sending the OLD baseline cpu/memory in the wire body; conductor's `resolveRRC` interpreted those as overrides against the NEW class baseline and flipped class to "custom". The PATCH body is now drift-only (`computeDriftPatch`): fields whose local value matches the server are omitted, so a class-only swap touches only the class field.
- **`apps pull` user-set secret env count no longer double-counts platform-injected keys**: `envVarCount` in the pull JSON summary used to sum plain + secret without filtering, which inflated the count and disagreed with what the `apps_env-vars` endpoint returned. Now `envVarCount` matches `apps_env-vars` keys exactly, and a separate `secretEnvVarCount` reflects user-set secret keys only (platform-injected keys claimed by `requires.<alias>.env` mappings are filtered out of the user-facing count).
- **MCP `domains_create` / `domains_update` `providerOptions` round-trips booleans**: the manifest-driven schema generator was emitting `additionalProperties: {type: string}` for `object` fields, which forced LLMs to send `proxy: "true"` (string) into a field that `domains_list` returned as `proxy: true` (bool). The conductor's `normalizeProviderOptions` was coercing back, but the schema mismatch was visibly confusing. The generator now drops the `additionalProperties` constraint specifically for `providerOptions` so booleans round-trip natively.

### Improvements

- **`apps sync` drops the "remove these dead-config keys" advisory**: previous versions emitted a "the platform injects these at runtime" note when the local secret-env file contained names claimed by `requires.<alias>.env` mappings (DATABASE_URL, REDIS_URL, etc.). The advice was wrong-headed: those keys are written to the local file by `apps pull` so it matches the K8s Secret, and the pre-deploy merge re-introduces them on every deploy. Removing them makes local LESS accurate, not more. The note and its formatter are gone; the underlying detection helper is retained as `FindServerInjectedEnvCollisions` and now used only to filter `runos deploy`'s "got merged back" warning so the user isn't pestered about keys that re-appear by design.
- **Documentation**: CLAUDE.md links to TESTING.md from the testing section. New tests added across `internal/apps/sync_test.go`, `internal/apps/pull_test.go`, `internal/apps/diff_test.go`, `internal/mcp/apps_test.go`, `cmd/deploy_test.go`, `internal/services/sync_test.go` covering each fix above as a regression test.

## v1.0.0-rc.6

Adds VCS deploys, splits env vars into Secret + ConfigMap, and brings live build-log streaming to `runos deploy --follow`. Install via `https://get.runos.com/cli.sh?release=v1.0.0-rc.6`.

### New

- **VCS deploys**: `runos deploy` now dispatches on the app's `deployType`. CLI-deploy apps still tarball the local source and upload (unchanged). VCS-deploy apps send `{sha, configPath}` only; the conductor and cluster agent pull source from the linked GitHub/GitLab integration at the SHA, build in-cluster, push, and roll out. New flags: `--app <id>` for CI mode (no yaml on disk), `--sha` (defaults to `git rev-parse HEAD`), `--allow-dirty` (waives the dirty-tree refusal). The two modes never silently intermingle: passing `--sha` / `--allow-dirty` against a CLI-deploy app is a hard error, and passing `--app` against a CLI-deploy app is rejected after a server-side `deployType` lookup.
- **`configPath:` is the source of truth for a VCS yaml's repo location**: `runos deploy` auto-derives the repo-relative path of the local yaml (`git rev-parse --show-toplevel` + `filepath.Rel`) and sends it on every VCS deploy. Conductor persists it to the AppDocument, so subsequent CI deploys (`runos deploy --app <id> --sha <sha>` without a checkout) inherit the persisted value. Monorepos with apps under per-app subdirectories (`apps/billing/runos.dev.yaml`) work without manual config. Explicit `configPath:` field in the yaml is still honoured as the escape hatch for non-standard layouts.
- **Env vars split into Secret + ConfigMap**: alongside the existing `.runos.<cid>.<id>.env` (sensitive, gitignored, K8s Secret), `runos deploy` / `apps pull` / `apps sync` / `apps diff` now also handle `runos.<cid>.<id>.config.env` (plain, committed, K8s ConfigMap). Both flow into the pod via `envFrom` so app code reads them identically. A key may not appear in both files at once; conductor refuses the deploy with a 400 listing conflicts, and the CLI pre-flights the same check. Pull/sync/diff round-trip both sides independently.
- **`runos deploy --follow` streams per-step build logs**: the follow poller now fetches new work-item log entries on each tick (cursor-paginated via the new `/jobs/:id/workitems/:id/logs` endpoint) and indents them under their parent step. Previously only status transitions surfaced; long-running build steps now show progress in real time. GitHub Actions runs wrap the streamed output in a `::group::` block so it collapses by default and surface the public URL via `::notice::` after a successful deploy.
- **`requires.<alias>.env` collision detection**: when a local env file hand-authors a key that the platform injects at runtime from a linked service's credentials (e.g. `DATABASE_URL` written locally while `requires.db.env.url=DATABASE_URL` claims it), `runos deploy` and `apps sync` flag it as informational dead config. Conductor drops the colliding key from `customEnvVars` on every deploy so the runtime value always reflects the linked service; the message points at the cosmetic cleanup.
- **Pre-deploy code drift gate**: `runos deploy` refuses when newer CLI archives exist on the server (someone else deployed via console or CI between this directory's last `apps pull --code` / deploy and now). The check is fail-closed (API failure refuses the deploy) so a fail-open never lets through the very thing the gate exists to prevent. Pass `--force` to override.
- **`runos deploy --force`**: a single bypass flag for both pre-deploy gates (yaml drift and code drift). The diff is shown either way.

### Improvements

- **`apps pull` / `apps diff` correctly read `deployType`**: prior versions conflated provider name with deploy type and stored `github-arc` / `gitlab-runner` as `deployType`, producing perpetual drift on `apps diff` because the server emits `vcs`. Provider identity now flows via the `Integration` block alongside repo/branch metadata; `deployType` carries the canonical `cli` | `vcs` value with `integrationType` as a legacy fallback for older conductors.
- **Class-flap heads-up note on `apps diff`**: when the server stored `resourceRequirementClassId=custom` because cpu/memory/replicas overrides disagree with the named class's defaults (server's `resolveRRC` synthesis), the diff now surfaces a one-line note explaining the mechanic and how to round-trip cleanly. Previously this looked like fresh class drift on every sync.
- **MCP `deploy` tool gains VCS parameters**: `app`, `sha`, `allow_dirty`. Pre-validation stays in the CLI binary (one source of truth for the deployType branching rule) so the MCP shim only translates args. The tool description spells out which flags belong with which deploy type.
- **MCP JSON Schema for object/array fields**: the manifest-driven tool generator now emits `additionalProperties: {type: string}` for `object` fields and `items: {type: string}` for `array` fields. Strict-validating LLM clients (some Anthropic SDK tool wrappers) previously rejected the unannotated schemas. The `object` manifest type now maps to JSON Schema `object` instead of being collapsed to `string`.
- **MCP defensive JSON-string coercion**: when an MCP client ignores the declared field type and sends an `object` / `array` field as a JSON-encoded string (`envVars: '{"K":"v"}'`), the executor now decodes in-place so the wire body matches the manifest's declared type. Conductor previously rejected it as "not an object".
- **`apps pull` pulls both env-var sides independently**: secret env file is gitignored on first pull (created with mode 0600), plain config env file is created with mode 0644 ready to commit. Diff/sync round-trip each side against its corresponding K8s resource.
- **Pre-deploy drift gate validates IDs as defence-in-depth**: app ID and cluster ID from the local yaml are charset-validated via `apps.ValidateIdentifier` before being joined into URLs, so a tampered yaml can't smuggle path components into API requests.
- **Build stamp on local builds**: `make local` now stamps `dev-<utc-timestamp>` into the version string, so dev binaries are version-distinguishable in the wild. Stable releases continue to stamp the git tag.
- **Documentation**: the README and CLAUDE.md gain a deploy-verb section covering the deployType dispatch, the three cluster-id sources (flag → config → yaml), the SHA / dirty-tree gate, and the env-var Secret/ConfigMap split.

### Bug fixes

- **`apps diff` `--redact-secrets` covers the new secret env section**: values in the new `SecretEnv` `SectionDiff` are redacted in the unified-diff output by the same flag that already redacts `.env` content. The MCP `apps_diff` tool keeps passing `--redact-secrets` so secret values never reach the LLM context.

## v1.0.0-rc.5

Bug fix on top of v1.0.0-rc.4. Install via `https://get.runos.com/cli.sh?release=v1.0.0-rc.5`.

### Bug fixes

- **`services pull` no longer projects class-derived cpu/memory/replica fields when a real resource class is stored**: now that the API manifest declares `replicas` / `cpuRequestMc` / `cpuLimitMc` / `memoryRequestMb` / `memoryLimitMb` as settable on `services/<type>/{id}/update` (so they can be overridden), the manifest-driven pull was projecting them into every yaml regardless of the stored class. With a real class set, the API encapsulates those values, so the yaml only needs the class. The CLI now mirrors the apps_pull preset-wins gate: real class → strip the five derived fields; `custom` (or empty / legacy) → keep them as the user-owned source of truth. Eliminates the false drift introduced by rc.4 on every service whose manifest exposes resource fields.

## v1.0.0-rc.4

CI/CD UX fixes on top of v1.0.0-rc.3. Install via `https://get.runos.com/cli.sh?release=v1.0.0-rc.4`.

### Improvements

- **Yaml is the source of truth for cluster id**: `apps sync` / `apps diff` / `apps pull <yaml>` / `apps pull` (auto-detect) / `apps list-previous-uploads` and `services sync` / `services diff` / `services pull <yaml>` now read the cluster id from the yaml's `cid:` field. `--cid` (and `RUNOS_CLUSTER_ID`) become optional cross-check guards: passed values are still validated against the yaml, and any mismatch refuses the operation. CI loops over committed yamls no longer need a default cluster set, no `--cid` per call, no `RUNOS_CLUSTER_ID` env var. Commands that don't have a local yaml to source from (`apps pull --all`, `apps pull --app-id`, `services pull --type+--service-id`) still require an explicit cluster id.
- **CDN config schema**: `RemoteDomains` now reads the canonical `api` field, falling back to the legacy `conductor` field for older payloads. Driven by a new `APIURL()` resolver, used everywhere the CDN environment is consumed.

## v1.0.0-rc.3

Build + release-workflow fixes on top of v1.0.0-rc.1. Install via `https://get.runos.com/cli.sh?release=v1.0.0-rc.3`. (rc.2 was an aborted attempt: the tag exists on GitHub but no release was published, and rc.3 supersedes it.)

### Bug fixes

- **Windows build**: `syscall.O_NOFOLLOW` (used in `apps_pull`'s symlink-refusal write path) doesn't exist on Windows, so the rc.1 release workflow failed at the `windows/amd64` step. Replaced with a build-tagged constant: protection is preserved on Unix; the flag is a no-op on Windows where the equivalent OS-level guarantee isn't available.
- **Release workflow under Immutable Releases**: the repo has Immutable Releases enabled, which disallows asset uploads after a release is published. The workflow now creates the release as a draft so asset uploads succeed, then publishes the draft in a follow-up step.

## v1.0.0-rc.1

Foundational release. Introduces IaC workflows for both apps and services, headless authentication for CI/CD, and a topic-driven documentation system for AI assistants. This is a release candidate for testing; install via `https://get.runos.com/cli.sh?release=v1.0.0-rc.1`. The default install URL keeps serving the previous stable.

### New

- **Apps as IaC**: `runos apps pull` / `apps diff` / `apps sync` round-trip an app's full configuration (yaml, env vars, secret files, manifest overrides) between cluster and disk. Pull supports bulk mode (`--all`), single-app mode, code-archive download (`--code` / `--code-version`), drift gates, and section-level diff reports. Sync pushes deltas via dedicated endpoints (PATCH /apps, env-vars, secret-files, overrides, requires).
- **Services as IaC**: `runos services pull` / `services diff` / `services sync` for postgresql, valkey, mysql, and any future service type the manifest exposes. Schema is manifest-driven (zero per-type code in the CLI); a new service type or new settable field on the API side flows through automatically after `runos manifest update`.
- **Service yaml shape is desired-state only**: `runos.service.<cid>.<type>.<sid>.yaml` contains exactly the fields the user can set (`add.Input.Fields ∪ update.Input.Fields ∪ add.Input.Flags`). Audit, derived, and operational fields the show response carries are filtered out automatically. Filename is convention; renames are tolerated via header-based lookup.
- **Apps integration with services IaC**: `apps_pull` cascades into pulling linked service yamls; `apps_sync` refuses `requires:` entries without an `id:` (provisioning is the service-yaml's job); `runos deploy` keeps the `requires.<alias>.class` shorthand and now writes a service yaml on first-time provisioning.
- **PAT-based authentication**: `runos account api-keys add` / `list` / `show` / `update` / `revoke` for managing personal access tokens. The CLI consumes a PAT via `RUNOS_API_KEY` (plus `RUNOS_ACCOUNT_ID`, optional `RUNOS_API_URL`); when set, the CLI bypasses Firebase entirely. Headless CI runners need no `~/.runos/config.json` and no interactive `runos login`.
- **Topic-driven MCP documentation**: the MCP read server now requires the LLM to consume a minimum number of distinct topics (apps, services, api-keys, cicd, ...) before non-topic tools unlock, so AI assistants ground themselves in the workflow before executing it. Topic content is delivered to MCP clients separately from the CLI binary.
- **Service delete guard (409)**: `DELETE /services/<type>/<id>` returns a structured 409 listing dependent apps when any reference the service. The CLI renders this as a multi-line refusal naming each dependent and its alias, with reconcile guidance.
- **`runos follow <jobId>`**: blocking job-status follower with line-oriented output (one line per state change, no escape codes, no spinners, no repaints). Suitable for CI logs and AI consumers; exit code gates downstream pipeline steps.

### Improvements

- **Pre-deploy drift gate**: `runos deploy` refuses when local diverges from server state (yaml or source archive). Pass `--force` to override; the diff is shown either way.
- **Manifest schema tolerance**: `output.fields` now accepts both legacy bare-string entries and the new rich-object shape (`{name, type, description, enum}`). New API-side field metadata flows through without a CLI release.
- **Tarball walker** unconditionally excludes RunOS-managed manifests (`runos*.yaml`, `runos.*/`, `overrides/`, dot-prefixed files) from every deploy archive, regardless of `.dockerignore`. Cross-cluster config can't bleed into a source upload.
- **`apps_pull` writes a default `.dockerignore`** on first pull (skipped when present) covering the same exclusions so external Docker builders honour the same rules.
- **Multi-cluster project shape**: directory-per-app (`runos.<cid>.<id>/` subdirs with `sourceDir: ".."`) is the recommended shape for repos deploying to multiple clusters; `apps_pull` defaults to it and stamps `sourceDir` automatically.

### Renames (breaking since v0.3.9)

- **Env var**: `CONDUCTOR_API_URL` → `RUNOS_API_URL`. Update CI secrets and shell rc files.
- **Config key**: `runos config set conductor-url ...` → `runos config set api-url ...`. Existing on-disk config files keep working unchanged (the internal JSON field is still `conductor_url`).
- **Status output label**: `Conductor:` → `API:` in `runos status`.
- **Topic prose / README**: every reference to the internal codename "conductor" replaced with "RunOS API" or equivalent. Internal Go field names and the `RemoteDomains.Conductor` CDN-config schema kept as-is.

### Internal

- `internal/apps/`: new package backing the apps IaC commands.
- `internal/services/`: new package backing the services IaC commands.
- `internal/auth/resolve.go`: `ResolveToken(cfg)` is the single auth-token entry point; used by every API-touching subcommand.
- `internal/dynacmd/executor.go`: new `ExecuteWithInput` programmatic entry; `*APIError` typed error so callers can branch on status; shared `dispatch` between Execute paths.
- `internal/manifest/types.go`: `Output.Fields` typed as `[]OutputField` with custom Unmarshal/Marshal for forward-compat.
- `internal/jobs/`: `DisplayFollow` (terminal-clear + spinner repaint) replaced by `EmitFollowDeltas(io.Writer, ...)`.
- New direct dep: `github.com/pmezard/go-difflib` (unified-diff output).
- `golang.org/x/term` promoted from indirect to direct.

### Release-workflow

- `vX.Y.Z-<suffix>` tags are now auto-marked as GitHub prereleases (so `releases/latest/...` keeps serving the previous stable). Stable tags (`vX.Y.Z` with no suffix) become the latest. See [.github/workflows/release.yml](.github/workflows/release.yml).

## v0.3.9

### Improvements
- **Fix changelog extraction in release workflow** — release notes were not being extracted due to a broken awk/sed command
- **Add CI test for changelog extraction** — verifies all changelog entries are extractable on every push/PR
- **Document release process** in README and CLAUDE.md

## v0.3.8

### Improvements
- **Changelog-driven release notes** — GitHub releases now pull notes from CHANGELOG.md, falling back to auto-generated notes if no entry exists

## v0.3.7

### Bug fixes
- **Fix MCP path parameter substitution** — AI models sending prefixed field names (e.g. `app_id` instead of `id`) now resolve correctly by deriving the expected prefix from the URL path entity
- **Fix boolean type mapping in MCP tool schema** — boolean manifest fields (like `enabled` on overrides) were incorrectly exposed as `string`, causing API rejections

### Improvements
- **MCP CLI version check** — the `cli_version-check` tool now auto-injects the current CLI version and OS, allowing AI assistants to check for updates without needing to know the version

## v0.3.6

### Bug fixes
- **Fix MCP path parameter substitution when AI prefixes field names** — resolves issue where literal `:id` appeared in API URLs instead of actual resource IDs