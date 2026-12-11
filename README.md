# linklite

A minimal URL shortener in Go with JSON-file persistence. Public redirects remain unauthenticated, while management APIs are scoped to the bearer token that created the links.

## Configuration

- `LINKLITE_ADDR` controls the listen address (default `:8080`).
- `LINKLITE_DATA` controls the JSON persistence file (default `links.json`).
- `LINKLITE_LEGACY_TOKEN` is required only when the data file already contains ownerless pre-upgrade records. Set it to a stable, high-entropy token of at least 32 characters before starting against legacy data. That token maps to the reserved legacy namespace so those records can be listed or deleted deliberately.

Bearer tokens are owner capabilities: anyone with a token controls that token's namespace. LinkLite derives owner identifiers from the token and never stores or returns the raw token.

## Run

```sh
go run .
```

Use environment variables for tokens so secrets are not embedded directly in shell history:

```sh
export LINKLITE_TOKEN='replace-with-at-least-32-random-characters'
```

## Create a link

```sh
curl -sS -X POST localhost:8080/shorten \
  -H "Authorization: Bearer ${LINKLITE_TOKEN}" \
  -H 'Content-Type: application/json' \
  -d '{"url":"https://example.com"}'
```

Successful response (`201 Created`):

```json
{"code":"abc234","short_url":"/abc234"}
```

Invalid or missing credentials return `401`; malformed JSON returns `400`; non-absolute or non-HTTP(S) URLs return `422`.

## Redirect

```sh
curl -i localhost:8080/abc234
```

Redirects are public and code-based. A known code returns `302 Found` and increments its aggregate click count; an unknown or deleted code returns `404`.

## Owner-scoped stats

```sh
curl -sS localhost:8080/stats \
  -H "Authorization: Bearer ${LINKLITE_TOKEN}"
```

Successful response (`200 OK`) contains only links owned by that token and omits owner metadata:

```json
[
  {"code":"abc234","url":"https://example.com","clicks":3}
]
```

## Delete all links for one token

Deletion is irreversible for the authenticated namespace. Clients should first fetch `/stats`, show the user the owner-visible count, and then submit the exact confirmation phrase plus that copied count:

```sh
curl -sS -X DELETE localhost:8080/links \
  -H "Authorization: Bearer ${LINKLITE_TOKEN}" \
  -H 'Content-Type: application/json' \
  -d '{"confirmation":"DELETE ALL","expected_count":1}'
```

Successful response (`200 OK`):

```json
{"deleted":1}
```

Deleting an empty namespace with `expected_count: 0` is an idempotent success. Incorrect confirmation, invalid JSON, or a negative `expected_count` returns `400`; a stale `expected_count` returns `409` and deletes nothing; persistence failures return `500` and restore the in-memory records.

Deleting a link removes its stored aggregate click count with that record. Links owned by other bearer tokens are not listed or deleted, and surviving short URLs continue to redirect publicly.
