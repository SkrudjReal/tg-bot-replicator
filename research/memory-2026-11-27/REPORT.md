# Telegram bot template memory comparison

Date: November 27, 2026, Europe/Warsaw.

## Conclusion

The claimed 2–10 MiB footprint for the Python bot was not confirmed. On the inspected server, low values resulted from measuring the launcher instead of its Python child and from memory being swapped out. MySQL is a separate process whose memory is not included in the bot's PM2 row.

With matching shared dependencies, NotBupyc used about 140.5 MiB RSS and SkrudjReal 157.9 MiB: a difference of 17.4 MiB, or about 12.4%. These measurements cover initialized applications with test PostgreSQL and a mocked Telegram API, before processing messages.

## Pinned sources

- [NotBupyc/aiogram-bot-template](https://github.com/NotBupyc/aiogram-bot-template/tree/408107839ea693b5382168d5c467d4a91a1b4317), commit `408107839ea693b5382168d5c467d4a91a1b4317`.
- [SkrudjReal/bot-template](https://github.com/SkrudjReal/bot-template/tree/bd47a9e9b050ca71006ceb2d12441b519fded6d8), commit `bd47a9e9b050ca71006ceb2d12441b519fded6d8`.

The second repository returned 404 publicly but was successfully obtained using authenticated `gh repo clone`.

## Server inspection

Read-only SSH, without restarts, configuration changes or swap clearing.

| Process | RSS, MiB | VmSwap, MiB | Observation |
| --- | ---: | ---: | --- |
| Bot A launcher: PID 1971, uv | 2.6 | 8.0 | This is the PID tracked by PM2 |
| Its Python child: PID 2343 | 158.9 | 6.4 | The actual bot process |
| Bot B: Python | 23.7 | 106.5 | Most anonymous memory was swapped out |
| Bot C: Python | 22.4 | 96.5 | Similar situation |
| Derived bot: Python | 89.1 | 28.2 | Derived project using the first template's pyproject and engine |
| Shared mysqld | 221.9 | 447.7 | Database memory is separate from Python |

These are live process snapshots, not a stable benchmark; the latest values are saved in `server-snapshot.json`. At the first inspection, the server had 3910 MiB RAM and approximately 1959 of 2047 MiB swap in use.

Bot A's PM2 configuration specifies bash as the launcher, but live PID 1971 was already `uv`, with Python running as its child. `/proc`, PID/PPID relationships and installed PM2 source were inspected: `lib/God/ActionMethods.js` passes managed PIDs to `pidusage`, while `pidusage/lib/procfile.js` computes memory as RSS × page size. The Python child is not summed into that particular row.

Bot A is a different project, and the feedback bots are not unmodified NotBupyc templates either. Their values explain PM2 readings but are not used for the direct template comparison.

RSS measures memory resident in RAM. VmSwap counts swapped private anonymous pages. PSS apportions shared pages among processes. RSS + VmSwap helps identify swapping but is not the exact size of an application's unique memory. Definitions: [Linux /proc documentation](https://docs.kernel.org/filesystems/proc.html).

## Local methodology

- WSL/Linux, CPython 3.13.8, separate virtualenvs.
- The primary comparison used matching shared library versions from SkrudjReal's `uv.lock`: aiogram 3.26.0, SQLAlchemy 2.0.48, Pydantic 2.12.5, aiohttp 3.13.3 and the other packages in `common.txt`.
- This controls dependencies to compare architecture; it does not install NotBupyc strictly within its declared constraints. In particular, Redis/cachetools were newer than its pyproject specifies. A separate experiment used its own lock.
- Local PostgreSQL 16 in an isolated temporary cluster on port 55439, accessible only through localhost. `PGCLIENTENCODING=UTF8` was set for psycopg: the initial SQL_ASCII cluster returned version as bytes and caused an error. All included runs succeeded after this setting was applied.
- Redis, Sentry, Loki and Prometheus were disabled; the admin UI and infrastructure containers were not started.
- `PYTHONHASHSEED=0`; five separate sequential processes per template.
- Real `_main()`, database configuration, middleware, routes and startup hooks. SkrudjReal also ran `raito.setup()`, module loading and watchdog startup.
- Telegram sessions were replaced with a local BaseSession returning a synthetic user. Dispatcher.start_polling was replaced with startup hooks and a short wait. No real tokens or Telegram requests were used.
- Measurements came from `/proc/self/smaps_rollup` after `gc.collect()`. Measured process swap was 0.

| Stage, median RSS | NotBupyc, MiB | SkrudjReal, MiB |
| --- | ---: | ---: |
| Python and measurement code | 20.1 | 20.1 |
| Import aiogram + SQLAlchemy | 120.4 | 120.4 |
| Import config | 127.2 | 148.2 |
| Import entry point | 139.5 | 153.7 |
| After initialization and startup | 140.5 | 157.9 |
| Final-value range across 5 runs | 140.41–140.63 | 157.83–157.94 |

NotBupyc was also checked with its own `poetry.lock` versions: aiogram 3.20.0.post0, SQLAlchemy 2.0.40, Pydantic 2.11.4 and aiohttp 3.11.18. With the same Python 3.13.8, the five-run median was **127.5 MiB**, range 127.39–135.83 MiB. asyncpg/asyncmy drivers were added separately because the template asks users to install a driver manually; they are not pinned in the original lock. The difference from the primary experiment cannot be attributed entirely to architecture.

## Architecture and sources of the difference

| Area | NotBupyc | SkrudjReal |
| --- | --- | --- |
| Framework | Aiogram with static router registration | Aiogram + Raito, modules and dynamic loading |
| Permissions | Simple IsAdmin and admins list | RoleManager, PostgreSQL provider and roles |
| Database | SQLAlchemy, repositories, asyncpg or asyncmy | SQLAlchemy, model methods, psycopg and separate Raito storage |
| Application connections | NullPool | NullPool in database.session; Raito storage settings are separate |
| Handler sessions | repo/user/chat middleware; user enabled by default | Sessions and user/chat enabled by handler flags |
| FSM | MemoryStorage or RedisStorage | MemoryStorage or RedisStorage |
| Logs and services | Console, files, optional Telegram | Raito logging, optional Loki, Sentry and Prometheus |
| Additional processes | External database; optional Redis | External database, Redis, FastAPI/sqladmin; compose also includes monitoring services |

Python, aiogram/Pydantic, SQLAlchemy and their imports already account for substantial baseline memory. Few handlers and no user data limit further growth, but do not reduce this baseline to 2–10 MiB.

Most of SkrudjReal's extra memory appears during config import, which creates Raito, RoleManager and the PostgreSQL provider and imports psycopg. This is a combined contribution; each library's individual cost was not measured. Later stages add middleware, modules and watchdog. Disabled Sentry/Loki should not be counted as active services merely because packages are installed. The entry point imports `prometheus_client` even when the HTTP exporter is disabled.

NullPool avoids keeping a connection pool open between operations, but both templates use it, so it does not explain an order-of-magnitude difference. MySQL/PostgreSQL run outside Python and must still be included in the total deployment budget.

For the future tg-bot-replicator, the first template provides a smaller starting point. Choose Raito for roles, modules and management rather than memory savings. This historical study does not finalize the project implementation or framework choice.

## Limitations and reproduction

This compares initialization memory, not load: sustained polling, real Telegram HTTP/TLS connections, growing FSM state, message processing, broadcasts and total production-stack memory were not measured. PostgreSQL was used locally because both templates support it; MySQL was not tested locally.

`probe.py` is the diagnostic harness; `repeat.py` runs both templates five times; `results.json` and `locked-results.json` contain raw measurements. `common.txt` lists the controlled environment versions, while `old-constraints.txt` contains constraints from the first lock. The editable/source path in `common.txt` refers to a temporary checkout. When moving the experiment, replace it or remove the telegram-bot-template line and use PYTHONPATH.

Temporary research directory: `/tmp/bot-template-memory.CeZJXS`. Reproduction requires both checkouts in its subdirectories, virtualenvs and a local test database configured as in `probe.py`; then run `python3 repeat.py`. Template source code was not changed. Test PostgreSQL was stopped after measurement. Remote processes and configuration were unchanged.

## Published research artifacts

This repository includes the report and aggregate summary when available. Raw captures, server snapshots, diagnostic scripts, temporary environments and local logs remain outside Git. Paths and commands above describe the historical experiment; those local artifacts are not a standalone runnable benchmark distribution. Test account identities are anonymized.
