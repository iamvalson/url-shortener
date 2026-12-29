# URL Shortener

A URL shortener written in Go, backed by Postgres and cached with Redis. I built it to practise system design and reliability engineering.

**Status:** runs locally. Not deployed yet.

## Features

- Create short links and redirect them
- URL validation (`http` and `https` only)
- Redis cache for redirects, with a fallback to Postgres if Redis is down
- Health check that reports whether the database is reachable
- Structured JSON request logs
- Server timeouts and graceful shutdown

## How it works

```
                 POST /links                    GET /{code}
                      |                              |
                      v                              v
               +-------------------------------------------+
               |                 Go service                |
               +-------------------------------------------+
                      |                              |
                      |                       1. look in Redis
                      |                       2. on a miss, ask Postgres
                      v                       3. save the answer in Redis
                  Postgres  <------------------------+
```

```
cmd/server/          startup, routes and shutdown
internal/handler/    HTTP: reading requests, validation, status codes
internal/store/      data: Postgres, Redis and short code generation
internal/middleware/ request logging
migrations/          database schema
infra/               Docker Compose for Postgres and Redis
```

## Running it locally

You need Go, Docker and a Bash shell.

**1. Start Postgres and Redis**

```bash
docker compose -f infra/docker-compose.yml up -d --wait
```

**2. Create the table and the counter** (first time only)

```bash
for f in migrations/*.sql; do
  docker compose -f infra/docker-compose.yml exec -T postgres \
    psql -U shortener -d shortener -v ON_ERROR_STOP=1 < "$f"
done
```

**3. Create a `.env` file** in the project root

```
PORT=4000
DATABASE_URL=postgres://shortener:localdev@localhost:5432/shortener?sslmode=disable
REDIS_URL=redis://localhost:6379/0
SQIDS_ALPHABET=your_shuffled_alphabet
```

This command prints a shuffled alphabet:

```bash
printf '%s\n' {a..z} {A..Z} {0..9} | shuf | tr -d '\n'; echo
```

**4. Run the server**

```bash
go run ./cmd/server
```

## API

| Method | Path      | Result                                                     |
| ------ | --------- | ---------------------------------------------------------- |
| `POST` | `/links`  | `201` with a short code, or `400` for bad input            |
| `GET`  | `/{code}` | `302` redirect, or `404` if the link is missing or expired |
| `GET`  | `/health` | `200`, or `503` if Postgres is unreachable                 |

```bash
curl -i -X POST http://localhost:4000/links \
  -H 'Content-Type: application/json' \
  -d '{"url":"https://go.dev"}'
```

```json
{ "short_code": "..." }
```

## Tests

```bash
go test ./...
```

The tests cover URL validation and the rejection of bad input. The database and cache code does not have automated tests yet.

## Design decisions

**Short codes come from a counter.** A Postgres sequence gives each link a unique number, and [Sqids](https://sqids.org) turns it into a code. Random codes can collide and need retries. A counter cannot collide, and a shuffled alphabet makes the order harder to guess. This is obfuscation, not security.

**Redirects use `302`, not `301`.** Browsers may remember a `301` and skip the server next time. With `302`, every visit reaches the service, so expiry is enforced.

**Postgres is required, Redis is optional.** The service will not start without the database. Without Redis it logs a warning and keeps working.

**Cache entries never outlive their link.** A link is cached for 10 minutes, or until it expires if that is sooner.

## What I learned

**A working fallback can still be slow.** When I stopped Redis, redirects still succeeded, but took about 420 ms. A cache hit took 1 ms and a miss 32 ms. The Redis client was trying to connect five times, waiting between attempts. I set it to try once and not retry commands. With Redis still stopped, redirects then took 7 to 20 ms.

**Silent fallbacks hide problems.** Falling back to Postgres without logging would keep the service up while nobody knew the cache was broken. Every cache failure is now logged.

**Missing settings give misleading errors.** With an empty `DATABASE_URL`, the database library fell back to my system username and reported a failed password. The service now checks its settings at startup and names the missing one.

**A health check should check something.** My first `/health` returned `200` even with the database stopped. It now pings Postgres.

**Shutting down needs care.** `ListenAndServe` blocks, so it runs in a goroutine while `main` waits for a stop signal. `Shutdown` then lets requests in progress finish.

**Shadowing is easy to miss.** Naming a variable `store` hid the `store` package, and the compiler error pointed somewhere that looked correct.

## Next

- Deploy to a subdomain
- Run tests automatically with CI
- Rate limiting
- Metrics and service level objectives
- Load testing and failure drills
- A circuit breaker for Redis
