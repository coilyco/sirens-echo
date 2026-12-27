# Chat against the model backend

`AGENT_PROXY_URL` names the chat endpoint. `AGENT_PROXY_API_KEY` picks how it is
spoken to (COI-4982).

* **Unset.** No auth header, and `/readyz` asks the backend's
  `/readyz/{namespace}/{alias}`, a route LiteLLM does not serve.
* **Set.** The key goes as a bearer token, and `/readyz` looks for
  `AGENT_PROXY_MODEL` in the key's `/v1/models` list. The key needs that model
  and the `/v1/chat/completions` and `/v1/models` routes.

## Failures after the 200

LiteLLM reports a failure mid-stream as an `error` frame. The turn drops whatever
text came first. A 429 or 5xx code is kept, and anything else reads as 502,
because LiteLLM labels a backend that died mid-stream 400.

A backend that closes the stream early without an error still looks like a short
reply. Nothing on the client can tell the two apart.

## See also

- [The model call](sirens-echo-model-call.md)
- [FEATURES.md](FEATURES.md)
