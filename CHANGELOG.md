# Changelog

**English** · [Türkçe](CHANGELOG.tr.md)

## v1.0.2

- Fixed keyword submissions and other dashboard writes that WebKit could block on Mac. The local server still rejects requests from other origins.
- Mac packaging now submits a keyword through the bundled dashboard and verifies the queued search in a disposable database without contacting Apple.

## v1.0.1

- Candidate expansion uses shared metadata and corroboration from independent publishers across categories.
- Examples use synthetic inputs. The read-only difficulty comparison accepts any supported country and locale.

## v1.0.0

First stable release for Apple Silicon and Docker Compose.

### Name change

- OpenASO is now FindASO. See [upgrade instructions](README.md#upgrading-from-openaso) before starting an existing installation. The license terms are unchanged.

### Features

- Search and track App Store keywords by storefront and language. Compare rankings, popularity and difficulty.
- Run continuous discovery for an app or all apps. Pause, resume and review results in the dashboard.
- Use the English or Turkish setup guide with Docker Compose or the standalone Apple Silicon app. Connect Claude or Codex through local MCP.

### Security and maintenance

- Updated Go dependencies, including `golang.org/x/net` to `v0.64.0`.
- Added contribution and security guides, GitHub issue forms, a pull request template, CI checks and Dependabot configuration.
