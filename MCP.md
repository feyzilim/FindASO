# Connect Claude and Codex to FindASO

**English** · [Türkçe](MCP.tr.md)

<a id="findaso-ile-claude-ve-codex"></a>

**Existing installations.** Update your current MCP entry instead of registering a duplicate. Keep the original Docker project after `-p` (usually `openaso` on upgrades). Use `/findaso` in Docker or `/Applications/FindASO.app/Contents/MacOS/findaso-core` on Mac. Restart the client after saving.

The optional Model Context Protocol (MCP) connection lets you ask questions such as “Which keywords put my app in the top 10 in Brazil?”

1. Open **Getting started → Claude and Codex → Show setup** or **Settings → General → MCP connection → Show setup**.
2. Select **Codex**, **Claude Code** or **Claude Desktop**. Follow only the steps for your client. Keep existing entries and avoid adding the same connection twice.
3. Choose **Copy question** and send the text in a new chat. A reply from `system_status` verifies the connection without changing any data.

| Data source | Connection | Keep running |
| --- | --- | --- |
| [Mac app](#connect-to-the-mac-app) | `findaso-mac` | FindASO on this Mac. You can close the window. |
| Web dashboard | `findaso` | FindASO Docker services on the computer running the assistant. |

The two connections use separate databases. Name the connection in your question if you use both. MCP runs locally. A remote dashboard URL alone cannot establish a connection. Only connect a trusted assistant and review management requests before approval.

<a id="web-paneliyle-bağlantı"></a>

## Connect to the web dashboard

Run `docker compose up -d --build --wait` in the FindASO folder. The dashboard uses the Compose project name from the build. The default is `findaso`. Check that the name after `-p` matches the running project. The macOS examples below use the file path instead. Use one setup method per client. Check the absolute Docker path with `command -v docker`.

## Claude Code

Run these commands in the project root. The `local` scope binds the entry to the current project and user.

```sh
claude mcp add --transport stdio --scope local findaso -- "$(command -v docker)" compose -f "$PWD/compose.yaml" exec -T app /findaso mcp
claude mcp get findaso
claude mcp list
```

See the [Claude Code connection guide](https://code.claude.com/docs/en/mcp). To disconnect, run `claude mcp remove --scope local findaso`.

## Codex

```sh
codex mcp add findaso -- "$(command -v docker)" compose -f "$PWD/compose.yaml" exec -T app /findaso mcp
codex mcp get findaso
codex mcp list
```

Start a new session. The `stdio` transport uses no OAuth session so the CLI may show `Unsupported` under Auth. Test with `markets`. Remove with `codex mcp remove findaso`. See the [Codex MCP guide](https://developers.openai.com/codex/mcp/).

## Claude Desktop

Add the `findaso` entry to the file described in [local server configuration](https://modelcontextprotocol.io/docs/develop/connect-local-servers). Keep existing servers. Replace `/absolute/path/to/findaso` with the output of `pwd` in the project root.

```json
{
  "mcpServers": {
    "findaso": {
      "command": "/usr/local/bin/docker",
      "args": ["compose", "-f", "/absolute/path/to/findaso/compose.yaml", "exec", "-T", "app", "/findaso", "mcp"]
    }
  }
}
```

Restart the app. Remove only the `findaso` entry to disconnect. Form support varies by client. If no approval form appears, check [permissions](#tools-and-permissions).

<a id="i̇lk-deneme"></a>

## Try it

1. “Show me the default locale for Brazil, worker health and my tracked apps in FindASO.” This reads local records.
2. “Where does Apple Notes rank for ‘bloco de notas’ in Brazil? Include the last observation time.” Replace Apple Notes with your tracked app. Include its App Store ID if the name is ambiguous. A stale or missing result may trigger a single search.
3. “Suggest 100 new Brazilian Portuguese keywords for the same app using your own model without OpenRouter. Validate them first, scan the ones I approve and assess the available scores.” The client pages through local descriptions and known terms, then excludes existing candidates. Check the approval form. Fewer than 100 may remain.
4. “Use the saved OpenRouter model to generate suggestions only for this app.” This can send app text and known terms to an external service. Request a scan separately. Daily AI discovery can incur recurring charges. The keyword limit does not cap spending.

<a id="araçlar-ve-izinler"></a>

## Tools and permissions

| Purpose | Tools | Behavior |
| --- | --- | --- |
| Health and archive | `system_status`, `markets`, `apps`, `app_history`, `app_rankings`, `keywords`, `keyword_history` | Local reads. Worker health comes from the main process or returns `unknown` if unavailable. |
| Discovery and jobs | `discovery_context`, `validate_candidates`, `discoveries`, `discovery_status`, `loop_status`, `popularity`, `jobs`, `operation_status` | Reads and validation without new jobs. |
| Current data | `keyword_current`, `app_current` | Reuse a valid result, join a pending job or schedule a single request under the usual quota. Tracking and bulk Lookup stay off. |
| Management | `manage_apps`, `search_batch`, `manage_watch`, `manage_lookup`, `manage_job` | Approve in the client. Check the entire group affected. |
| Discovery management | `generate_ai`, `manage_discovery`, `manage_loop` | Approve in the client. Review scope, recurrence and any paid model. |

FindASO explains the effect of each action in English, followed by Turkish. For a batch, review every keyword before you approve. Each term can use Apple quota.

Management requires MCP form support and an explicit positive response to the same request within two minutes. Clients can answer automatically. Disable automatic approval and use a trusted client. Unsupported clients receive `confirmation_unavailable`. Rejection, cancellation, session changes, scope changes and timeouts prevent new work. Tool arguments cannot grant approval.

The MCP process has no network listener. Docker access is powerful, so use a trusted Compose file. The tools do not expose credentials, Ads cookies, API keys, raw HTTP archives or SQL. A local client may still send results to its model provider. Treat app descriptions and other external text as untrusted data.

<a id="i̇şlemler-ve-sonuçlar"></a>

## Operations and results

- Set `market` to a two-letter `country` and optional `locale`, for example `{"country":"BR","locale":"pt-BR"}`. Omission selects the country default. Single-market global discovery requires both fields.
- Generate a new UUIDv4 `request_id` for each write or current-data intent. On lost responses, reuse the ID with identical parameters. Accepted operations run once. Changed input gives `request_id_conflict`. Several operations can share one observation.
- Lists default to `page_size=25` with a maximum of 100. Pass `next_cursor` as `cursor` with the same filters to continue. New records may move live page boundaries. Example rank, difficulty and popularity ranges follow.

```json
{"view":"search","filters":{"market":{"country":"BR"},"rank":{"max":10},"popularity":{"min":20},"difficulty":{"max":40},"sort":"-popularity_score"}}
```

- Call `operation_status` with `operation_id` or `request_id` and up to 10 seconds of `wait_seconds`. Poll until `pending` ends in an active chat. Accepted jobs continue on disconnect. Supply the ID in a new session. MCP cannot wake a closed chat.
- `purpose=rank` waits for a search. `purpose=opportunity` also considers related scoring jobs. Preserve missing values. `empty` means a successful empty search. `not_ranked` means the app was absent from the results and `not_returned` means Lookup omitted it. Neither proves removal.
- In `manage_watch`, `start` sets 24 hours with automatic Lookup off. `pause` and `resume` retain the schedule, `stop` removes it and `hide` changes list visibility only. In `manage_job`, `replay` uses the archive while `retry` can cause a new external request.
- Use `discoveries` with `view=list`, or `view=results` and `discovery_id`. `manage_discovery` supports `start`, `pause`, `resume` and `delete`. Omit `app_id` or `market` for all. Actions other than start require `discovery_id` and `revision`. After explicit confirmation add `stop_id` and `stop_revision` to switch. `operation_status` tracks command completion. Follow continuous results by ID. `ai=true` permits paid calls only for a selected app.
- Before `manage_loop` read the global `updated_at` with `loop_status` and pass it as `expected_updated_at`. Recheck the target after `scope_changed`. Disabling retains progress and target.

<a id="i̇şletim"></a>

## Operations

Compose updates close `stdio` connections. Reconnect and check status with the same ID. Before rollback, prevent new MCP clients and inspect running plans. Older versions lack paid-plan approval handling. Stop those plans and let running jobs finish safely. Migration 041 is additive. Keep the archive and operation records on rollback.

<a id="mac-uygulamasına-bağlanma"></a>

## Connect to the Mac app

Launch FindASO from Applications. Use the instructions for your assistant. Docker is unnecessary.

**Codex** users can run this in Terminal.

```sh
codex mcp add findaso-mac -- /Applications/FindASO.app/Contents/MacOS/findaso-core desktop-mcp
```

**Claude Code** users should run this in their project folder.

```sh
claude mcp add --transport stdio --scope local findaso-mac -- /Applications/FindASO.app/Contents/MacOS/findaso-core desktop-mcp
```

In **Claude Desktop**, open **Settings → Developer → Edit Config**. For an empty file use the complete example. Otherwise preserve existing settings. Add only `findaso-mac` to an existing `mcpServers` object or add the object at the top level. Save, quit Claude Desktop completely and reopen it.

```json
{
  "mcpServers": {
    "findaso-mac": {
      "command": "/Applications/FindASO.app/Contents/MacOS/findaso-core",
      "args": ["desktop-mcp"]
    }
  }
}
```

Without the Codex CLI, add this section to `~/.codex/config.toml`.

```toml
[mcp_servers.findaso-mac]
command = "/Applications/FindASO.app/Contents/MacOS/findaso-core"
args = ["desktop-mcp"]
```

Adjust the absolute path if you installed the app elsewhere. Each client has a separate approval session. Connections use the current user's Unix socket and running profile without a password. If the app is closed the connection fails. MCP never starts another database in the background. Trust the client before connecting. Start with `system_status` and check worker health.
