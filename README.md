# linklite

A minimal URL shortener in Go. In-memory store, JSON-file persistence, three endpoints.

```
go run .
curl -X POST localhost:8080/shorten -d '{"url":"https://example.com"}'
curl -i localhost:8080/<code>     # 302 redirect
curl localhost:8080/stats
```

Configuration: `LINKLITE_ADDR` (default `:8080`), `LINKLITE_DATA` (default `links.json`).
