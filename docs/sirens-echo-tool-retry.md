---
doc_goal: State when Echo repeats a failed tool call and how a failed lookup reaches a member.
---
# Tool retry

COI-2689: on 12-24 one `get_server_status` error took 21 ms and Echo told players the Eco server was unreachable, while the server was up and the same call 40 s later worked.

- **Repeat** - a tool with `readOnlyHint` that fails, by error result or transport error, is called once more after half a second. Only the repeat counts toward the failure breaker in [tools](sirens-echo-tools.md). A tool without the hint is never repeated, since it may have acted.
- **Wording** - a result that still fails reaches the model followed by a notice that one failed lookup does not show a service is down. The model says the lookup failed and offers to try again.
- **Logs** - `mcp.tool.retried` carries the first failure's text and whether the repeat recovered. `mcp.tool.result` carries `error_text` when a call failed. Both are cut to 300 characters on one line.
