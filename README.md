# http-server

A tiny, dependency-free HTTP server for browsing local project folders.

## Build

```
go build -o http-server .
```

This produces a single static-ish binary (templates are embedded via `go:embed`,
so there's nothing else to ship alongside it).

## Usage

```
./http-server              # serves ./ on port 8080
./http-server -p 3000      # custom port
./http-server -d ~/proj    # custom directory
./http-server -p 3000 -d ~/proj
```

## Behavior

- If a directory contains `index.html` or `index.htm`, it's served automatically.
- Otherwise, a simple embedded file-browser page lists the directory contents.
- Any path or directory entry starting with a dot (`.git`, `.env`, `.anything`)
  is never served or listed — it 404s as if it doesn't exist.
- Path traversal (`../..`) is blocked.
- Unknown paths return a small embedded 404 page.
