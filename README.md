# dockify-backend

REST API in Go for Dockify, a health-tracking app. It stores health metrics and
locations, summarises uploaded medical documents, answers questions about them in a
chat, and turns metrics into recommendations with a separate machine learning service.

This is a study project. See [Known limitations](#known-limitations) before using it
with real data.

## What it does

- **Metrics:** save and read health metrics such as heart rate and sleep duration.
- **Recommendations:** maps stored metrics to two model requests (sleep and lifestyle)
  and joins the results. If the ML service is down, it returns a default tip.
- **Documents:** upload up to 10 MB, extract the text (PDF, DOCX, plain text) and
  save a short summary written by DeepSeek. An upload still succeeds if the summary fails.
- **Chat:** answers with the document summary and recent history as context, as one
  JSON reply or as a stream of server-sent events.
- **Nearby users:** finds users within a radius, using the haversine formula in SQL.

## Stack

Go 1.24, Gin, PostgreSQL through pgx (plain SQL, no ORM), Swagger, logrus.
The schema also targets openGauss, which is why migration 3 defines its own UUID function.

## Structure

Requests go one way: handler, then service, then repository or gateway.

```
main.go               wiring and startup
config/               JSON configuration
db/migrations/        SQL migrations, applied in order
docs/                 generated Swagger files
internal/
  router/             routes and middleware
  handlers/           request parsing and responses
  services/           business logic
  repository/         SQL queries
  gateway/            DeepSeek and ML service clients
  scheduler/          periodic document cleanup
pkg/                  database client, HTTP helper, logger, text extraction
```

Every layer is reached through an interface, so each one can be tested with a fake
in place of the layer below.

## Run it

You need Go 1.24 or later and PostgreSQL.

1. Create a database and apply the migrations:

   ```bash
   createdb dockify
   for f in db/migrations/*.up.sql; do psql -d dockify -v ON_ERROR_STOP=1 -f "$f"; done
   ```

2. Copy the configuration and fill in your own values. `config.local.json` is ignored by Git:

   ```bash
   cp config/config.json config/config.local.json
   ```

   | Field | Meaning |
   |---|---|
   | `port` | port the API listens on |
   | `db_host`, `db_port`, `db_name`, `db_username`, `db_password`, `db_sslmode` | PostgreSQL connection |
   | `mindspore_model_url` | base URL of the ML service (optional) |
   | `deepseek_base_url`, `deepseek_api_key` | DeepSeek API, for summaries and chat |

3. Start the server:

   ```bash
   config=config/config.local.json go run .
   ```

`GET /health` shows that it is up, and Swagger UI is at `/swagger/index.html`.

## API

All routes except `/health` and `/swagger` start with `/api/v1`.

| Method | Path | Purpose |
|---|---|---|
| POST | `/register`, `/login` | create an account, check credentials |
| POST, GET | `/metrics` | save or list health metrics |
| GET | `/recommendation` | recommendation from stored metrics |
| POST | `/location/nearest` | users within a radius in metres |
| POST | `/hospitals/nearest` | placeholder, returns fixed coordinates |
| POST | `/documents/upload` | upload a document and summarise it |
| GET | `/documents` | list a user's documents |
| GET | `/documents/:id/download` | download a document |
| DELETE | `/documents/:id` | delete a document |
| POST | `/chat`, `/chat/stream` | ask a question, whole reply or stream |
| GET, DELETE | `/chat` | read or clear the chat history |

## Tests

```bash
go test -race ./...
```

The tests need no database or network. They cover the services, the DeepSeek and ML
clients (against a local test server), text extraction from plain text, configuration,
and the HTTP routes with fake services. The SQL queries, PDF and DOCX extraction, and
the cleanup job have no tests yet.

## Known limitations

- **No sessions or tokens.** `/login` checks the password, but the other endpoints trust
  the `user_id` they are given, and a document can be downloaded by anyone with its ID.
- **Uploads are temporary.** A background job deletes all documents every 3 hours.
- **Hospital search is a placeholder** that returns fixed coordinates.
- **Migrations only go up**; there are no down scripts.
