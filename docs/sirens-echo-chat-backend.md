# Chat against the model backend

`CHAT_URL` names the chat endpoint. `CHAT_API_KEY` picks how it is
spoken to (COI-4982).

* **Unset.** No auth header, and `/readyz` asks the backend's
  `/readyz/{namespace}/{alias}`, a route LiteLLM does not serve.
* **Set.** The key goes as a bearer token, and `/readyz` looks for
  `CHAT_MODEL` in the key's `/v1/models` list. The key needs that model
  and the `/v1/chat/completions` and `/v1/models` routes.

## Failures after the 200

LiteLLM reports a failure mid-stream as an `error` frame. The turn drops whatever
text came first. A 429 or 5xx code is kept, and anything else reads as 502,
because LiteLLM labels a backend that died mid-stream 400.

A backend that closes the stream early after some text still looks like a short
reply. A stream with no content, no tool call and no finish reason at all is
empty.

## The fallback route

`CHAT_MODEL_FALLBACK` names one other route (COI-6417). A stream that errored
after its 200 or came back empty is retried once there, not on the route that
just produced it, and the second result stands. Unset keeps the same-route
retries. The key needs the fallback route in its `/v1/models` list.

## See also

- [The model call](sirens-echo-model-call.md)
- [FEATURES.md](FEATURES.md)
