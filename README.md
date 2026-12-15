# helpbot

Helpbot manages a Discord help queue for courses in QuickFeed. Students request
help or lab approval, and teaching assistants take the next request in the queue.
Members register with their GitHub username, which is looked up in the course's QuickFeed enrollments before a nickname and role are assigned.

- [Setup](#setup)
- [Configuration](#configuration)
- [Running](#running)
- [Commands](#commands)
- [Current limitations](#current-limitations)
- [Project layout](#project-layout)
- [Logging](#logging)

## Setup

### Requirements

- Go 1.25 or newer and a C compiler for the SQLite driver, or Docker with Compose.
- A Discord application with a bot token and application ID.
- A QuickFeed authorization token accepted by the QuickFeed server, with access to
  the courses and enrollments the bot needs.
- A writable location for the SQLite database.

The QuickFeed client currently connects to `https://uis.itest.run`, as defined in
[quickfeed.go](bot/quickfeed.go). The endpoint is not configurable. Helpbot accesses
QuickFeed over HTTPS; it does not need to run on the same machine as QuickFeed.

### Discord setup

1. Create a Discord application and bot in the Discord Developer Portal. Copy the
   bot token and application ID into the configuration described below.
2. Invite the application to your server with bot and application-command access.
   Give it permission to view and send messages in the channels where it is used,
   manage roles, and manage nicknames.
3. Place the bot's role above the `Student` and `Teaching Assistant` roles so it can
   manage those roles and the nicknames of their members.
4. Start Helpbot. It fetches courses from QuickFeed and stores them in SQLite.
5. For an unconfigured server, the bot offers `/configure` with a course choice.
   This command requires Manage Server permission. If more than 25 courses are
   available, enter the numeric QuickFeed course ID instead of selecting a choice.
   Running it again for the same course repairs incomplete role or command setup.

Once a server is associated with a course, Helpbot creates or reuses the `Student`
and `Teaching Assistant` roles and registers its course commands. Role IDs and
server IDs are not supplied in the configuration file. Each course can be linked
to one server.

Commands must be used in a server. Most replies are ephemeral; direct messages
are used for notifications when a student is assigned to an assistant.

## Configuration

Copy the example and replace its placeholders:

```sh
cp config.example.json config.json
```

```json
{
  "token": "<discord bot token>",
  "database": "helpbot.db",
  "app_id": "<discord application ID>",
  "auth_token": "<QuickFeed authorization token>"
}
```

| Field | Purpose |
| --- | --- |
| `token` | Discord bot token. |
| `database` | SQLite database path, relative to the process working directory unless absolute. Use a persistent file to retain registrations, course mappings, and queues. |
| `app_id` | Discord application ID, as a string. |
| `auth_token` | Token sent in the Authorization header of QuickFeed requests. Obtain it from the QuickFeed administrator. |

The executable reads JSON only. It defaults to `config.json`; use `-config` to
select another path. The old `.helpbotrc` TOML format, `[[instances]]`, command
prefixes, GitHub organization settings, and course/year configuration fields are
no longer supported. One process runs one Discord bot, which can serve multiple
servers through its database course mappings.

The `quickfeed` boolean still exists in the Go configuration struct but is not
used to enable or disable integration: startup always connects to QuickFeed.
It can be omitted. `auth_token` is read from JSON, not from the
`QUICKFEED_AUTH_TOKEN` environment variable. The previous GitHub `read:org` token instructions
do not describe the current authentication flow.

Keep real tokens in your local `config.json`, which is ignored by Git.

## Running

From the repository root:

```sh
go run ./cmd/helpbot -config config.json
```

Or build and run a binary:

```sh
go build -o helpbot ./cmd/helpbot
./helpbot -config config.json
```

With Docker Compose:

```sh
docker compose up --build -d
docker compose logs -f bot
```

Compose mounts the repository at `/code` and reads `/code/config.json`. With the
example configuration, the database is persisted as `helpbot.db` in the mounted
repository. Stop the service with `docker compose down`.

To run the Go checks:

```sh
go test ./...
go vet ./...
```

## Commands

Use slash commands in the course's Discord server. Select named options in
Discord's command interface.

| Command | Role | Behavior |
| --- | --- | --- |
| `/help` | Everyone | Show help for your role. |
| `/register username:<GitHub username> course:<course>` | Everyone | Register using your QuickFeed enrollment. |
| `/gethelp` | Student | Join the help queue. |
| `/approve` | Student | Join the queue for lab approval. |
| `/status` | Student | Show your queue position. |
| `/cancel` | Student | Cancel your pending request. |
| `/next` | Teaching Assistant | Take the next request, or wait for a new request if the queue is empty. |
| `/length` | Teaching Assistant | Show the number of waiting requests. |
| `/cancel-waiting` | Teaching Assistant | Clear your waiting status. |
| `/list [number:<count>]` | Teaching Assistant | List waiting requests; the handler defaults to 10. |
| `/clear confirm:true` | Teaching Assistant | Clear the queue. |

## Current limitations

Some workflows remain incomplete:

- `/unregister` is registered with student permissions but its handler requires the
  Teaching Assistant role. It acts on the caller, not a mentioned student, and
  its role-removal implementation is incomplete.
- `/next` persists assistant waiting status when the queue is empty, but new
  requests do not yet automatically notify or match waiting assistants.
- Cancellation, assignment delivery, and other queue workflows still need the
  correctness improvements identified in the code review.

## Project layout

```text
bot/           Discord commands, events, roles, and QuickFeed integration
cmd/helpbot/   Executable and configuration loading
database/      Persistence and database tests
models/        Shared data types
```

The bot package is imported from `github.com/Raytar/helpbot/bot` and retains the
Go package name `helpbot`. Code that previously imported the module root should
update its import path; calls such as `helpbot.New` remain the same.

## Logging

Application logs use Go's `log/slog` with text output on stderr. Entries carry
`service=helpbot` and structured labels such as `error`, `guild_id`, `user_id`,
`command`, and `channel_id` where relevant. Database application logs also carry
`component=database`. SQL tracing uses the same logger with `logger=gorm` and structured `sql`, `rows`,
`elapsed`, and (on failure) `error` labels. `LOGDB` controls SQL logging: unset or
invalid disables it, `1` is silent, `2` logs errors, `3` also logs slow queries
(over 100 ms), and `4` logs all queries at info level. The supplied slog handler
can further filter these levels.

`helpbot.New` and `database.OpenDatabase` accept a `*slog.Logger`; passing `nil`
uses `slog.Default()`. To use JSON output or add deployment labels, pass a logger
such as:

```go
logger := slog.New(slog.NewJSONHandler(os.Stderr, nil)).With("service", "helpbot", "environment", "production")
slog.SetDefault(logger) // Also configures logs from standalone helpers.
bot, err := helpbot.New(config, logger, quickFeed)
```
