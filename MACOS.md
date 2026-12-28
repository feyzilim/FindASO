# FindASO for Mac

**English** · [Türkçe](MACOS.tr.md)

<a id="findaso-mac"></a>

## Upgrading from OpenASO

Quit the old app with ⌘Q. Install FindASO in Applications and open it. Keep your Application Support directory and Keychain entry in place. FindASO reuses an existing OpenASO profile of the same type, local or official. The bundle identifier stays stable for Keychain and login settings. macOS may ask for Keychain access again.

If both directories exist for the same profile type, startup stops to protect both copies. Back up both before resolving the conflict. Update any Mac MCP clients to the [new executable path](MCP.md).

<a id="kurulum"></a>

## Installation

Use an Apple Silicon Mac with macOS 14 Sonoma or later. The app includes PostgreSQL 16, ICU, the Go server and the React dashboard. You can run it without installing Docker, Homebrew, Go, Node or a separate PostgreSQL server. Fetching new data from Apple and other providers requires internet access.

1. Open the DMG and drag FindASO into Applications. If you are upgrading, quit the running copy with ⌘Q first. Eject the disk image.
2. Open FindASO from Applications. On first launch the app creates an empty database, backs it up and tests the restore in a separate cluster. Your Docker data and sessions stay separate. [Getting started](README.md#getting-started) covers the language and market, adding an app, connecting Apple Ads, OpenRouter, Claude and Codex, and your first search. You can skip optional connections. Finish on the last step and reopen the guide from **Settings → General** at any time.
3. After the first verified launch from Applications, FindASO registers a login item. Use the chart icon in the menu bar if macOS requests approval or you want to disable startup. Updates preserve this choice. Running a build from a development or test folder skips registration.
4. The red window button or ⌘W hides the window. Workers and the scheduler keep running. Choose **Open Panel** to return. The scheduler lets the Mac sleep, which may delay observations.
5. ⌘Q stops new work and waits for workers, MCP connections and PostgreSQL to shut down. Wait for the app to quit before replacing files.

The app starts in English unless you have a saved preference. Choose Turkish in the first step or later under **Settings → General → Panel language**. This changes only the interface language.

Use the local build only for tests on the build machine. A GitHub release requires Developer ID signing and Apple notarization. Keep Gatekeeper enabled and keep the local DMG private.

<a id="claude-veya-codex-ile-kullanma"></a>

## Using Claude or Codex

Launch FindASO from Applications. Choose **Settings → General → MCP connection → Show setup**. Check for **Mac app · findaso-mac**, select your assistant and follow the steps. You can close the window. Quitting the app closes the connection. See [commands and permissions](MCP.md#connect-to-the-mac-app).

<a id="profiller-ve-gizlilik"></a>

## Profiles and privacy

| Target | Location |
| --- | --- |
| Local development | `~/Library/Application Support/FindASO Local/` |
| Official release | `~/Library/Application Support/FindASO/` |
| Docker | Existing Docker volumes |
| Automated tests | Disposable profile with random credentials |

Local and official builds use separate profiles. There is no automatic migration. Each profile counts requests independently. Consider the combined traffic when running several on the same network.

PostgreSQL listens on a private Unix socket and uses SCRAM. The administrator and restricted app accounts have different random passwords. The app password also protects the encrypted Apple Ads and OpenRouter settings. Keep the Keychain entry. A new local signature may trigger another access prompt.

The dashboard binds to `127.0.0.1` on an OS-assigned port. A private pipe delivers a startup secret to the parent process. WebKit uses it only for the verified local destination. Copying the address into a browser does not authenticate you. The optional [Mac MCP connection](MCP.md#connect-to-the-mac-app) leaves your Docker client settings intact.

<a id="güncelleme-ve-kurtarma"></a>

## Updates and recovery

If the app has a repository configured, choose **GitHub Releases** from the menu. Download the same distribution type, quit with ⌘Q and replace the app in Applications. Data lives outside the bundle. Updates are manual.

- `data` holds the PostgreSQL cluster. `Backups` holds verified `.dump` files. `restore-verified-at` records the last successful restore check in UTC.
- On first install and before a migration, FindASO takes a dump and row counts from one snapshot. It checks counts, role permissions, gzip bodies and SHA-256 hashes in a temporary cluster. Failure blocks the migration. Verification requires three times the database size plus 2 GiB free. Routine launches avoid recopying the full archive.
- Disk checks run every 15 seconds and on wake. Less than 1 GiB free or a report older than one minute pauses collection. Observations remain intact.
- Local backups share the same disk. Regularly quit with ⌘Q and copy the entire profile to another secure disk. Plan Keychain recovery separately. Dumps contain database content only. Replacement passwords cannot decrypt old settings.
- After an unexpected exit, wait for PostgreSQL to finish shutting down before reopening. Leave `postmaster.pid` alone. If checks for versions, space or keys fail, keep the profile. Copy it while stopped and restore the last compatible application if needed.
- Startup stops on a newer schema, unknown job types, modified migrations, incompatible ICU or another PostgreSQL major version. Plan major upgrades separately. Preserve live data during rollback.

<a id="geliştirici-akışı"></a>

## Developer workflow

Use Apple Silicon, Xcode tools with the license accepted, Python 3.9+, Node.js and npm. The local build used Xcode 27.1, Node 26.7.0 and npm 11.19.0. The first build needs internet access and several GiB of free space. From the project root run

```sh
./deploy/macos local
```

The script verifies the Go 1.26.12, PostgreSQL 16.16 and ICU 77.1 downloads against pinned digests. Tools stay in `.macos-cache`. Changes to the build script, SDK or tools can trigger a PostgreSQL and ICU rebuild. See `.macos-cache/database.log` for errors. The script leaves unrelated system packages alone.

The panel builds in a clean directory with `npm ci`. A shared source digest goes into `dist/macos/source.sha256` and `Info.plist`. Runtime tests use isolated profiles and fixtures. After verification and upgrade checks the output includes `dist/macos/FindASO.app`, `FindASO-local-macOS-arm64.dmg` and its `.sha256`. The cache retains the previous local package. See [smoke tests](macos/smoke.py).

Change the UI in `web/src` or business rules in the owning Go package and run the same command again. Revisit packaging and compatibility for new system dependencies, PostgreSQL major versions, job types, native permissions or external connection types.

<a id="ek-kontroller"></a>

### Additional checks

```sh
sh deploy/test-release.sh mac-test
bash macos/workload.sh
python3 macos/measure.py dist/macos/FindASO.app
```

The first command runs Docker tests with temporary PostgreSQL, Go build and race checks, browser tests, backup tests and benchmarks. Install the web dependencies and Playwright Chromium first. The second uses a fresh Mac profile for a mock search and a 500-job queue. The third measures an idle panel in two profiles for about 15 minutes. It compares an offscreen transparent window with hidden WebKit views. Summed RSS can count shared memory twice and omit separate WebKit processes. Treat it as an estimate.

<a id="resmî-sürüm"></a>

## Official releases

```sh
./deploy/macos release v1.2.3
```

This command contacts external services. Start with a clean working tree and a tag pointing to the same commit in the correct GitHub repository. Keep credentials outside the bundle.

| Variable | Value |
| --- | --- |
| `FINDASO_REPO` | GitHub `owner/repository` |
| `FINDASO_SIGN_ID` | Full Developer ID Application identity in Keychain |
| `FINDASO_NOTARY_PROFILE` | Saved Keychain profile for `notarytool` |
| `FINDASO_REVIEWED_COMMIT` | Full commit ID reviewed independently |
| `FINDASO_SONOMA_TESTED_COMMIT` | Same commit tested on a clean Sonoma machine |
| `FINDASO_RIGHTS_REVIEWED_COMMIT` | Same commit reviewed for licensing and distribution rights |

Install Git, GitHub CLI, Gitleaks and Docker. The script checks the tag archive, history and package. It signs nested components, then the app, then the DMG. Notarization submissions and resume files live in `dist/macos/<version>`. Repeat the command after interruption to resume with the same file. After acceptance, ticket and Gatekeeper checks, it creates a GitHub draft and preserves existing files. Review and publish the draft separately. See [code signing](https://developer.apple.com/documentation/xcode/creating-distribution-signed-code-for-the-mac), [notarization](https://developer.apple.com/documentation/security/customizing-the-notarization-workflow) and [GitHub drafts](https://cli.github.com/manual/gh_release_create).

<a id="lisans-ve-veri-kaynakları"></a>

## License and data sources

The [license](LICENSE) permits personal and internal projects. It restricts redistribution and providing services to others, including free services. These restrictions fall outside the [Open Source Definition](https://opensource.org/osd). [GitHub fork permissions](https://docs.github.com/en/site-policy/github-terms/github-terms-of-service#d-user-generated-content) and third-party licenses still apply.

`Contents/Resources/ThirdParty.txt` contains notices for PostgreSQL, ICU, Go, the MCP SDK, River, fonts, icons and other dependencies. Version-specific links to River source are provided under [MPL 2.0](https://www.mozilla.org/en-US/MPL/2.0/).

Before publishing, review the custom license, redistribution rights for `internal/apple/locales/snapshot.go` derived from Apple's localization list, and the terms applicable to session-based Apple Ads features. See [Apple's terms of use](https://www.apple.com/legal/internet-services/terms/site.html).
