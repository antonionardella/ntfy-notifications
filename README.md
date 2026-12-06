# ntfy Notifications

> An unofficial, community-made extension for [Prusa Connect](https://github.com/prusa3d/prusa-connect).
> Not made, endorsed or supported by Prusa Research. Modelled on [pushover-notifications](https://github.com/ccmpbll/pushover-notifications).

Sends an [ntfy](https://ntfy.sh) notification when a print starts, finishes or fails, or when a printer needs you. It works with the public server at ntfy.sh and with one you run yourself.

## What it does

- Tells you when a print **starts**, **finishes** or **fails**, and optionally when it is **cancelled**. A print that stops without saying how (a power cut looks like that) is reported as a failure that says so.
- Tells you when a printer **shows a dialog and waits for you** (a filament runout, an error screen, a question), and when a printer **goes offline in the middle of a print**.
- You choose the title and text of each message with tags such as `{printer}`, `{file}`, `{time_printed}`, `{filament}` and `{progress}`, with a live preview. A line whose tag has no value is left out.
- Each message has its own ntfy **priority** (1 to 5) and **tags** (an emoji such as `white_check_mark`, or a label), and can carry a picture: the thumbnail inside the print file, or a snapshot from the printer's camera.
- Printers can be muted, so a test rig does not page you.
- Signs in to a protected server or topic with an access token.

## Setup

1. Install the extension and open the **ntfy Notifications** page.
2. Leave the server as `https://ntfy.sh`, or write the address of your own (see below), and choose a **topic**. On a public server anyone who knows the topic can read it, so pick one nobody can guess. The topic is shown on the page as written.
3. Subscribe to the same topic in the ntfy app on your phone.
4. If your server or topic needs signing in, add an **access token** (it starts with `tk_`; make one in the ntfy web app under Account, or with `ntfy token add`). A saved token is hidden, and can be replaced or removed with **Remove it**.
5. Save, then **Send a test message**. If ntfy refuses it, the page says why (for example the token is not accepted, or the account may not write to the topic), and the server log has the same line. Each message type also has its own **Send test**, written from its saved rule with sample values.

A viewer can read the page, an operator can also send tests, and saving needs an administrator. Saving restarts the extension for a few seconds. Times in a message are written in the time zone on the page, which starts as your browser's.

### Your own server

The address is the server's, without the topic: `https://ntfy.example.com`, or `http://ntfy.lan:2586`. It may sit under a path (`https://example.com/ntfy`). The extension connects only to ports **80, 443, 2586, 8080 and 8443**, which is what `module.yaml` declares. Redirects are not followed, because the credentials travel with the request, so write the address the server answers on (`https://`, not `http://` if it redirects).

### Pictures

For pictures, give it the address of your Prusa Connect server (on port 80, 443, 8080 or 8443) and an API token (Settings, API credentials, New credential). Camera pictures need the scope `read`. Thumbnails need `operate`, because Connect asks the printer for the picture, and a token with `operate` can also control your printers, so use a camera picture if you would rather keep the token read-only. Create a token just for this extension, so you can revoke it on its own. Without a token, messages go without pictures.

The picture is uploaded to your ntfy server as an attachment, so the server has to allow attachments. ntfy.sh does, and keeps them for a few hours. A self-hosted server needs `attachment-cache-dir` set. When the server refuses the attachment, the message is sent without the picture.

## Permissions

It asks for `observe`, to read print events, printer names and the current print. It connects to the ntfy server you name, on one of the ports above, and, only if you set it, to your Prusa Connect address.

## Building

Everything is native: Go for the program, and Node 22 or newer for the settings page. Nothing needs Docker. You compile and test it yourself; these are the pieces.

```sh
sh scripts/set-owner.sh <your-github-name>   # once: the module's identity
sh scripts/setup.sh                          # once: fetches the Prusa Connect source into .core (needs git)
go test ./...                                # the Go half
sh scripts/ui-build.sh                       # the settings page; needs Go, and Node 22+ with corepack
sh scripts/bundle.sh linux_arm64             # one platform's release archive
```

`bundle.sh` takes any platform `module.yaml` lists (`linux_amd64`, `linux_arm64`, `darwin_arm64`, `windows_amd64`) and writes the archive to `dist-bundles/`. The binary is built with `CGO_ENABLED=0`, so it cross-compiles from any machine with Go, and the archive holds the one binary, the manifest and the settings page.

## Installing it on a Prusa Connect server

On the machine that runs Prusa Connect, with the archive for its platform:

```sh
prusa-connect module add github.com/<your-github-name>/ntfy-notifications@0.1.4 \
  -from ntfy-notifications-linux_amd64.tar.gz -approve
```

`-approve` is not optional for this extension. It grants the extension permission to read print events (`observe`) and switches it on; without it the extension may still start, and the settings page and the test message work, but Prusa Connect never tells it about a print, so no notification is ever sent. Add `-config <path>` if the server's `config.yaml` is not where it looks by default, and restart the server so it reads the install. The **ntfy Notifications** page then appears in the sidebar, with a **Status** card at the top that says whether print events are arriving. Once the extension is on the marketplace, the server's Extensions page installs it with one click instead.

## When no notification arrives

A working **Send a test message** proves the extension can reach ntfy. It does not prove that Prusa Connect tells the extension about prints, which is a separate permission. The **Status** card at the top of the page says which of the two is the problem; it refreshes every few seconds.

- **"Not receiving print events: ... takes observe ..."** The extension was installed without `-approve`, so Connect refuses it the events. Install it again with approval and restart Prusa Connect (a running server reads installs only when it starts; on Windows stop it first, because a running extension holds its binary open):

  ```sh
  prusa-connect module add github.com/<your-github-name>/ntfy-notifications@0.1.4 \
    -from ntfy-notifications-<platform>.tar.gz -approve
  ```

  `prusa-connect module list` shows what is installed. If settings were lost by the reinstall, enter the topic again.
- **The line at the bottom of the card, "Extension version … running since …".** Check it first. If the version is not the one you installed, the server is still running the old build: it reads an install only when it starts, so restart Prusa Connect. If the time keeps moving to just now, the extension keeps restarting, and the log says why.
- **"Receiving print events", and "No print event has arrived yet".** That is normal until a print starts, finishes or fails. Start a print, or let a simulated one run in the demo. A printer that Prusa Connect does not know yet sends nothing either.
- **A line about the last print event.** Once one arrives, the card says what the extension decided about it and why. *A notification was made* means it is on its way, and the line after it says how that ended. *Ignored because that printer is muted*, *no notification because that type of message is switched off* (cancelled is off by default), *no topic is set*, and *already told about* are decisions you can change or expect. *Too many waiting*, *title and text came out empty* and *could not be read* are faults. The same decisions are in the server log as `print event handled`.
- **"The last notification was not sent: ..."** The reason is ntfy's: a token that is not accepted, a topic the account may not write, an address that cannot be reached. Fix the setting it names. A message that fails for a reason that may pass (ntfy busy, no network) is tried again a few times first.
- **A message type is off.** *Cancelled* is off by default, and a printer in **Muted printers** is never reported.

The extension also writes to the server's log, in lines that begin `ntfy-notifications` (for example `notification sent`, `notification not sent`, and `the event stream ended, trying again` with the error).

## Publishing to the marketplace

The extension publishes through Prusa's builder with **trusted publishing**: a GitHub release starts `.github/workflows/release.yml`, which builds the extension from that commit, signs it with your key and uploads it for review. There is no marketplace password to store. These are the Connect-extension steps from [Publishing an extension from GitHub Actions](https://plugin-marketplace.prusa3d.com/docs/connect/github-actions); the PrusaSlicer plugin instructions (`manifest.json`, `PRUSA_SLICER_PLUGIN_MARKETPLACE_SIGNING_KEY`) are for a different kind of plugin and do not apply here.

**Who owns the id.** The id comes from the module path in `go.mod`: `github.com/<owner>/ntfy-notifications` becomes `com.github.aux.<owner>.ntfy-notifications`. It is permanent, so settle it before the first release. The marketplace only lets a repository of the *same GitHub account* publish under `com.github.aux.<owner>.…`, ties a trusted publisher to one repository, workflow and environment, and remembers the repository's numeric GitHub id at the first release, so a deleted and re-created repository cannot take it over. Writing someone else's name into `go.mod` therefore gets you nothing, and the `guard` job in `release.yml` stops such a release (and one that still has the placeholder `antonionardella`) before the key is used.

1. **Set the owner and check the tree.** Use your GitHub user, or the organization if the repository will be under one, in lowercase:

   ```sh
   sh scripts/set-owner.sh <github-owner>
   sh scripts/setup.sh && sh scripts/ui-build.sh   # regenerates the typed client under the new id
   go test ./...
   ```

2. **Put it on GitHub, as a public repository** named `ntfy-notifications` (the builder records a build attestation, and GitHub records those only for public repositories; a test holds the repository name to the module's):

   ```sh
   git init -b main && git add -A && git status    # no .core, node_modules, dist or .ui-stamp: .gitignore keeps them out
   git commit -m "ntfy-notifications 0.1.4"
   gh repo create <github-owner>/ntfy-notifications --public --source=. --push
   ```

   The CI workflow runs on the push. Wait for it to pass before releasing.

3. **A signing key.** Create a pair, and register the **public** key in the [author console](https://plugin-marketplace.prusa3d.com) under *Signing keys* (see [Signing keys](https://plugin-marketplace.prusa3d.com/docs/signing); skip this if you already have one):

   ```sh
   openssl genpkey -algorithm RSA -out private_key.pem -pkeyopt rsa_keygen_bits:2048
   openssl rsa -pubout -in private_key.pem -out public_key.pem
   ```

   Whoever has `private_key.pem` can sign releases as you. Never commit it, and keep a backup in a password manager: neither the marketplace nor GitHub can give it back.

4. **A protected `release` environment.** In the repository's *Settings, Environments*, create `release`, add yourself under *Required reviewers*, and under *Deployment branches and tags* choose *Selected branches and tags* with a **tag** rule `v*`. Then store the key in it:

   ```sh
   gh secret set PRUSA_CONNECT_EXTENSION_SIGNING_KEY --env release < private_key.pem
   ```

   Only `v*` tags can then read the key, and every publish waits for your approval. Delete `private_key.pem` from the working directory afterwards, or move it to the password manager.

5. **A trusted publisher.** In the author console under *Trusted publishing*, add: the extension id `com.github.aux.<owner>.ntfy-notifications`, the repository `<owner>/ntfy-notifications`, the workflow file `release.yml`, and the environment `release`.

6. **Release.** `version` in `module.yaml` and in `main.go` is `0.1.4`, and `CHANGELOG.md` has its section. Commit and push those, then:

   ```sh
   sh scripts/release.sh --dry-run   # checks everything and prints what it would do
   sh scripts/release.sh             # creates the release v0.1.4 on that exact commit
   ```

   The script refuses unless the version is the same in `module.yaml` and `main.go`, the changelog has its section, the working tree is clean, the commit is pushed and the tag is free, and it passes the commit to `gh release create --target`, with the changelog section as the notes. Approve the run when GitHub asks. A pre-release (a version such as `0.2.0-beta.1`) goes to the beta channel. The run's summary links to the extension in the author console, where every release still waits for review.

   **A version is used once.** The marketplace remembers every version it has seen, a rejected one too, so a fixed release needs a new version: raise it in `module.yaml` and `main.go`, add its section to `CHANGELOG.md`, commit and push, and run the script.

   **If the marketplace still shows the old version**, the release was made from a commit that does not have the new one. The marketplace reads the version from `module.yaml` in the commit the tag points at, not from your working copy. Check, in this order:

   ```sh
   git show v0.1.4:module.yaml | grep '^version'   # what the tag really contains
   git log --oneline -1 v0.1.4                      # which commit the tag is on
   git log origin/main --oneline -3                 # is the bump among the pushed commits?
   ```

   The usual cause is `gh release create` run before the bump was committed and pushed: GitHub then tags the last pushed commit. The `guard` job in `release.yml` stops such a run with the message *"This release is tagged 'v…', but module.yaml in the tagged commit says version …"*, so look at the failed run under Actions. A tag that is on the wrong commit is not moved: delete the release and the tag (`gh release delete v0.1.4 --cleanup-tag`), push the bump, and run the script.

For the next release, raise `version` in `module.yaml`, add it to `CHANGELOG.md`, commit, and publish a release tagged `v<version>`. Anyone can check where an archive came from with `gh attestation verify <archive> --repo <owner>/ntfy-notifications`.

If a run fails, [the table of causes](https://plugin-marketplace.prusa3d.com/docs/connect/github-actions#when-it-fails) names each message and its fix. The common ones: a private repository, a key secret that is empty (pass it by name, which the workflow does), or a trusted publisher whose repository, workflow or environment differs from the real one.

## Testing against a real server

`go test ./...` needs no server: it tests against fakes. `ntfy_integration_test.go` also tests against real ntfy servers and is skipped until you name them. This is the setup it was written and run against (ntfy 2.38), with the `ntfy` binary from the [releases](https://github.com/binwiederhier/ntfy/releases); each file is one server's `server.yml`.

```yaml
# open.yml: an open server with attachments on          (NTFY_IT_OPEN)
base-url: "http://127.0.0.1:2586"
listen-http: "127.0.0.1:2586"
cache-file: "/tmp/ntfy/open-cache.db"
attachment-cache-dir: "/tmp/ntfy/attachments"

# auth.yml: everything denied unless signed in         (NTFY_IT_AUTH)
base-url: "http://127.0.0.1:2587"
listen-http: "127.0.0.1:2587"
cache-file: "/tmp/ntfy/auth-cache.db"
auth-file: "/tmp/ntfy/auth-user.db"
auth-default-access: "deny-all"
attachment-cache-dir: "/tmp/ntfy/attachments-auth"

# noatt.yml: attachments off, as a fresh server is     (NTFY_IT_NOATT)
base-url: "http://127.0.0.1:2588"
listen-http: "127.0.0.1:2588"
cache-file: "/tmp/ntfy/noatt-cache.db"
```

Start each with `ntfy serve --config <file>`. For the auth server, stop it once the auth file exists, then create the account and start it again:

```sh
NTFY_PASSWORD='any password' ntfy user --config auth.yml add --role=user phil   # an account to mint the token for
ntfy access --config auth.yml phil printalerts rw
ntfy token --config auth.yml add phil          # prints tk_...
```

```sh
NTFY_IT_OPEN=http://127.0.0.1:2586 NTFY_IT_AUTH=http://127.0.0.1:2587 NTFY_IT_NOATT=http://127.0.0.1:2588 \
NTFY_IT_TOKEN=tk_... \
go test -run RealServer -v .
```

It checks that titles with accents and emoji arrive as written, that a picture arrives as an attachment byte for byte, that a server with attachments off still gets the text, and what each sign-in failure says (no token, a wrong token, a topic the account may not write).

## License

MIT, see `LICENSE`.
