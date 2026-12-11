# linklite

A minimal URL shortener in Go. In-memory store, JSON-file persistence, HTTP API only; there is no browser UI.

```
go run .
curl -X POST localhost:8080/shorten -d '{"url":"https://example.com"}'
curl -i localhost:8080/<code>     # 302 redirect
curl localhost:8080/stats
```

Configuration:

- `LINKLITE_ADDR` sets the listen address (default `:8080`).
- `LINKLITE_DATA` sets the JSON data file (default `links.json`).
- `LINKLITE_ADMIN_TOKEN` enables operator deletion when set to a strong random secret.

## Deleting links

LinkLite has no users, accounts, or per-link ownership model. The operator is assumed to own all links, and deletion is authorized only by `LINKLITE_ADMIN_TOKEN`:

```
curl -i -X DELETE localhost:8080/links/<code> \
  -H "Authorization: Bearer $LINKLITE_ADMIN_TOKEN"
```

A valid deletion request returns `204 No Content`. Repeating the same authorized request also returns `204 No Content`, even if the code is already gone, so retries are safe and callers cannot use delete responses to enumerate active codes. Missing, malformed, or wrong bearer tokens return `401 Unauthorized`; if `LINKLITE_ADMIN_TOKEN` is unset, deletion fails closed with `503 Service Unavailable` while shortening, redirects, and stats continue to work.

Deletion is hard deletion: the link and its aggregate click count are permanently removed from the JSON store and from `/stats`. The sample CSV under `attachments/` is not runtime storage or an audit archive.
