# Security policy

**English** · [Türkçe](SECURITY.tr.md)

## Report a vulnerability privately

In the upstream GitHub repository, open **Security → Advisories → Report a vulnerability**. If the button is missing, use the **Question** issue form to ask the maintainer to enable [private reporting](https://docs.github.com/en/code-security/how-tos/report-and-fix-vulnerabilities/configure-vulnerability-reporting/configure-for-a-repository). Keep the request generic. Wait for a private channel before sharing details.

In the private report, include the affected build, Docker or Mac installation, operating system, expected behavior, observed impact and minimal steps with fictional data. Identify the affected component, such as the dashboard, MCP or the archive. If you found this on an older build, include its version even if you cannot retest.

Never attach an Apple Ads cookie, OpenRouter key, database dump, private key, browser network export or unfiltered log. If a credential has already been shared, invalidate it with its provider and replace it locally.

## Protect your installation

- Keep the dashboard and API on loopback. The Docker dashboard has no login. Avoid exposing port 8080 or PostgreSQL to a network.
- Connect only trusted local MCP clients. Review the selected app, market, external calls and cost before approving actions.
- Treat backups and raw responses as private. Keep them out of Git and shared folders.

Use [support](SUPPORT.md) for ordinary setup and usage questions.
