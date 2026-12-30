# URL Shortener

A URL shortener written in Go, backed by Postgres and cached with Redis. I built it to practise system design and reliability engineering.

**Live:** https://s.earthtovalentine.space (free hosting, so the first request after a quiet period may take about a minute)

## Features

- Create short links and redirect them
- URL validation (`http` and `https` only)
- Redis cache for redirects, with a fallback to Postgres if Redis is down
- Rate limiting on link creation (token bucket in Redis)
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
internal/middleware/ request logging and the rate limit check
internal/ratelimit/  token bucket (Redis Lua script)
migrations/          database schema
infra/               Docker Compose for Postgres and Redis
```

## Deployment

```
visitor -> Cloudflare -> Render (Docker container) -> Supabase (Postgres)
                                                   -> Upstash (Redis)
```

- The [Dockerfile](Dockerfile) builds in two stages, so the final image holds only the program and a minimal base.
- Render redeploys on every push to `main`. Cloudflare sits in front as part of Render.
- `s.earthtovalentine.space` is a `CNAME` record pointing at the Render service.
- Settings are environment variables in Render. No secrets are in the repository or the image.
- Migrations are run by hand with `psql`. Row Level Security is enabled on the `links` table, which blocks access to it through Supabase's web API.

## Monitoring

The service exposes Prometheus metrics at `/metrics`, and Grafana Cloud collects them every minute. There are two objectives for redirects, over 30 days:

| Objective    | Target                                 |
| ------------ | -------------------------------------- |
| Availability | 99.9% of redirects do not return `5xx` |
| Latency      | 95% of redirects finish within 100 ms  |

![Grafana dashboard showing the latency and availability SLIs, both at 100%](docs/slo-dashboard.png)

This screenshot covers a short period of light, mostly test traffic, so it shows that the measurement works rather than how reliable the service is. Requests are labelled by route pattern (`/{code}`) and not by path, to keep the number of time series small.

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
METRICS_TOKEN=some_long_random_value
```

This command prints a shuffled alphabet:

```bash
printf '%s\n' {a..z} {A..Z} {0..9} | shuf | tr -d '\n'; echo
```

**4. Run the server**

```bash
go run ./cmd/server
```

## Load testing

I used [k6](https://k6.io) to follow one short link repeatedly for 30 seconds, with a growing number of virtual users. Everything ran on one laptop (fifth generation Core i7, 4 logical processors): the service, Postgres, Redis and k6 itself.

| Virtual users | Requests per second | p95 latency | Within 100 ms? |
| ------------- | ------------------- | ----------- | -------------- |
| 10            | 476                 | 43 ms       | Yes            |
| 25            | 623                 | 79 ms       | Yes            |
| 35            | 889                 | 73 ms       | Yes            |
| 45            | 866                 | 98 ms       | Only just      |
| 50            | 717                 | 150 ms      | No             |
| 200           | 1,181               | 289 ms      | No             |

No requests failed in the runs where I noted the failure rate.

**What this shows.** The latency target held up to about 35 to 45 virtual users. Beyond that, requests spent longer waiting.

**What it does not show.** These are not the limits of the service:

- The CPU reached 100% during a 50 user run, and k6 alone used about one of the four processors.
- Results varied a lot between runs. For example, 35 users did better than 25, so single runs are only rough figures.
- Only one link was requested, so nearly every redirect came from the cache.
- It says nothing about the live service, which runs on a small free instance with databases across a network.

**Cache timeouts under load.** In one 50 user run, 200 of about 21,700 redirects (under 1%) timed out reading from Redis after 200 ms and fell back to Postgres. They still succeeded. There were too few to explain the slow p95.

To repeat it, start the services and the server, set `vus` in [the script](loadtest/redirect.js), and run:

```bash
docker run --rm -i grafana/k6 run - < loadtest/redirect.js
```

## Failure drills

I broke the dependencies on purpose, on my laptop, to see how the service behaves.

| Drill | What happened |
| ----- | ------------- |
| Redis stopped | Redirects fell back to Postgres and took about 10 to 20 ms |
| Link creation with Redis stopped | All 15 quick requests were allowed. With Redis back, only 10 were |
| Postgres stopped | A cached link still redirected, an uncached one failed, and `/health` reported an error |
| Restart with Postgres stopped | The service did not start |
| Restart with Redis stopped | The service started anyway, as Redis is optional |
| Redis frozen (`docker pause`) | Requests still worked, but took about 300 ms |
| Postgres frozen | Requests that needed Postgres never returned. **Fixed**, see below |
| Stopped during a load test | New requests got "connection refused" |

**The fix.** The link queries had no time limit, so a frozen database left requests waiting for as long as it stayed frozen. Each request now waits at most 2 seconds for Postgres and then gets `503`. The health check uses the same limit.

**Frozen is worse than stopped.** A stopped service refuses connections straight away. A frozen one accepts them and says nothing, so the caller needs its own time limit. With Redis frozen, the 200 ms read timeout kept requests moving, but every request paid for it. A circuit breaker would avoid that.

**Graceful shutdown does not mean no errors.** The server stops accepting new requests at once and only finishes the ones already in progress. The load test kept sending new ones, which were refused.

## API

| Method | Path       | Result                                                                        |
| ------ | ---------- | ----------------------------------------------------------------------------- |
| `POST` | `/links`   | `201` with a short code, `400` for bad input, `429` if rate limited, `503` on a database timeout |
| `GET`  | `/{code}`  | `302` redirect, `404` if missing or expired, `503` on a database timeout      |
| `GET`  | `/health`  | `200`, or `503` if Postgres is unreachable                                    |
| `GET`  | `/metrics` | Prometheus metrics; needs `Authorization: Bearer <METRICS_TOKEN>`, else `401` |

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

The tests cover URL validation, the rejection of bad input and the rate limiter. The rate limiter tests need Redis on `localhost:6379`, so start the Compose services first. The database and cache code does not have automated tests yet.

## Design decisions

**Short codes come from a counter.** A Postgres sequence gives each link a unique number, and [Sqids](https://sqids.org) turns it into a code. Random codes can collide and need retries. A counter cannot collide, and a shuffled alphabet makes the order harder to guess. This is obfuscation, not security.

**Redirects use `302`, not `301`.** Browsers may remember a `301` and skip the server next time. With `302`, every visit reaches the service, so expiry is enforced.

**Postgres is required, Redis is optional.** The service will not start without the database. Without Redis it logs a warning and keeps working.

**Cache entries never outlive their link.** A link is cached for 10 minutes, or until it expires if that is sooner.

**Link creation is rate limited with a token bucket.** Each IP address can burst 10 requests, then gets one more every 6 seconds. A fixed window would be simpler, but allows double the limit around the window boundary. The count lives in Redis so that all instances would share it, and a Lua script makes the read, calculation and write one atomic step.

**The rate limiter fails open.** If Redis is down, requests are let through. The service stays usable, but has no protection until Redis is back.

## What I learned

**A working fallback can still be slow.** When I stopped Redis, redirects still succeeded, but took about 420 ms. A cache hit took 1 ms and a miss 32 ms. The Redis client was trying to connect five times, waiting between attempts. I set it to try once and not retry commands. With Redis still stopped, redirects then took 7 to 20 ms.

**Silent fallbacks hide problems.** Falling back to Postgres without logging would keep the service up while nobody knew the cache was broken. Every cache failure is now logged.

**Failing open can hide a broken feature.** A typo in the Lua script (`token` for `tokens`) and a missing value in `HSET` meant the limiter could not limit anything. The code compiled and the tests passed, because to Go the script is only a string. At runtime the script fails, and the only sign is a warning in the log. A test now runs the script against Redis, locally and in CI.

**Behind a proxy, the connection address is not the visitor.** On Render, `RemoteAddr` was `[::1]`, so every visitor shared one bucket. I found this by logging the request headers on the live service, then removed that log.

**Only trust headers that your proxy controls.** I sent fake headers to see what arrived. A fake `X-Forwarded-For` value was kept, so trusting it would let anyone dodge the limit. Cloudflare rejected a request carrying a fake `CF-Connecting-IP`, so the limiter uses that header. This would need to change on a host without Cloudflare.

**Missing settings give misleading errors.** With an empty `DATABASE_URL`, the database library fell back to my system username and reported a failed password. The service now checks its settings at startup and names the missing one.

**A health check should check something.** My first `/health` returned `200` even with the database stopped. It now pings Postgres.

**Shutting down needs care.** `ListenAndServe` blocks, so it runs in a goroutine while `main` waits for a stop signal. `Shutdown` then lets requests in progress finish.

**Shadowing is easy to miss.** Naming a variable `store` hid the `store` package, and the compiler error pointed somewhere that looked correct.

## Next

- Tests for the database code
- Abuse protection for `POST /links`, such as an API key
- An alert when an objective is at risk
- Load testing from a separate machine
- A circuit breaker for Redis
