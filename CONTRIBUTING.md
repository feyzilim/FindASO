# Contributing to FindASO

**English** · [Türkçe](CONTRIBUTING.tr.md)

Start with the [setup guide](README.md) and the [development rules](AGENTS.md). Contributions follow the [license](LICENSE), including section 3, and the [code of conduct](CODE_OF_CONDUCT.md). You can write in English or Turkish.

## Choose a change

Search existing issues first. For a bug, describe the smallest example that reproduces it. For a larger feature, explain the workflow and expected result before building it. Report sensitive issues through the [security policy](SECURITY.md).

Fork the repository, create a branch and keep the pull request focused. Include a regression test for a bug fix. When changing instructions or UI text, update English and Turkish together.

## Run the checks

Use Docker with Compose v2. Run the Go checks from the project root.

```sh
docker compose -f compose.test.yaml run --rm test
```

For the full suite, install Node.js 24 and keep local port 8098 free. The following commands include the Go checks, Chromium dashboard tests, backup verification and a database benchmark.

```sh
npm --prefix web ci --ignore-scripts
(cd web && ./node_modules/.bin/playwright install chromium)
sh deploy/test-release.sh local
docker compose -f compose.test.yaml down
```

On Linux, run `(cd web && ./node_modules/.bin/playwright install --with-deps chromium)` from the project root if browser libraries are missing. For native changes, follow the [Mac test guide](MACOS.md). CI runs the Go, browser and backup checks on Linux. Run benchmarks and native checks separately.

## Before opening a pull request

- Use local HTTP fixtures and disposable PostgreSQL. Keep real accounts, stored responses and production data out of tests.
- Preserve original responses and history. Explain schema compatibility with queued jobs and the previous binary if it changes.
- Review the diff for cookies, tokens, private IDs and accidental backups. Include only synthetic examples in screenshots.
- Describe the user-visible effect, checks run and any remaining gaps. Leave publication and signing to the maintainer.
