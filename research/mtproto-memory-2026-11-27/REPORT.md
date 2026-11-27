# MTProto bot memory: Go, Rust, Python and C

Date: November 27, 2026, Europe/Warsaw.

## Results

Each client was actually authorized with Telegram as the same bot and connected to receive updates. Memory snapshots were taken 10, 20 and 30 seconds after readiness. The table shows the median of those three snapshots from **one process**, not three independent runs. No new test messages were sent; there was no load or business logic.

| Stack | RSS, MiB | PSS, MiB | USS, MiB |
| --- | ---: | ---: | ---: |
| Rust / grammers 0.8.1 | 5.38 | 3.28 | 3.23 |
| Go / gotd 0.166.1 | 15.65 | 14.20 | 14.18 |
| C / TDLib 1.8.71 C API | 30.54 | 27.62 | 27.53 |
| Python / Telethon 1.46.0, existing .pyc cache | 65.64 | 57.02 | 52.45 |
| Python / Kurigram 2.2.26, existing .pyc cache | 69.17 | 62.33 | 57.80 |

Swap was **0** in all final snapshots. None of the measured clients had child processes. Measurements cover the Go/Rust/C/Python processes themselves, not shells or launch managers.

Rust with grammers used the least memory in this minimal scenario. This is a result for specific libraries and configurations, not a universal property of applications written in those languages.

## What C means in this test

The program c_client.c is written in C and compiled with GCC using -O2 -Wall -Wextra -Werror. It loads libtdjson and calls td_create_client_id, td_send, td_receive and td_execute directly through the C ABI. Python is not loaded into the process: executable and process mappings were checked; libpython was absent and libtdjson was present.

However, **TDLib's core is written in C++**. This tests a C program using TDLib's official C interface, not an independent pure-C MTProto implementation. TDLib is a more complete client core than the minimal wrappers in other variants; its footprint cannot be attributed to C itself. [Official TDLib repository](https://github.com/tdlib/td).

To avoid a lengthy C++ core build, the native libtdjson from the Linux tdjson 1.8.71 wheel was used. The wheel's Python wrapper was not part of the C process. The shared library version and SHA256 are recorded in metadata.json. [tdjson package](https://pypi.org/project/tdjson/).

TDLib settings use_message_database, use_chat_info_database, use_file_database and use_secret_chats were disabled. Authorization was temporarily stored in a separate private test directory, which was removed after the client stopped. Message, chat and file databases were not used.

## Why Telethon initially showed 170 MiB

In the first authorized Telethon run, RSS remained at **170.40 MiB** and VmHWM reached **183.34 MiB**. An offline check showed that repeated import and client creation without networking used about 65 MiB.

Cache dependence was checked without Telegram or new authorizations: the same Python import probe ran twice with one fresh PYTHONPYCACHEPREFIX. The first run, compiling Python modules into .pyc files, used **171.29 MiB RSS**; the second, with the cache populated, used **65.05 MiB**. An empty prefix also affects standard-library and other Python modules; the experiment does not isolate compilation cost for Telethon alone.

Both Python clients were then checked again after real authorization, without tracemalloc or forced GC. With existing .pyc files, Telethon stayed at 65.64 MiB at 10/20/30 seconds; Kurigram was about 69.17 MiB.

Thus 170 MiB is not a persistent minimum Telethon footprint for this configuration. The initial post-install startup cost and peak without .pyc still matter and remain in the data.

A separate short tracemalloc run found an empty update queue and one entity in the entity cache; additional Python heap after authorization was small. Instrumented measurements and forced gc.collect() are **excluded** from the final comparison. Saved evidence includes initial_python_runs in results.json, telethon-cold-import.jsonl, telethon-warm-import.jsonl and telethon-diagnostic.json.

## Methodology

- WSL2 Linux 6.18.33.2, AMD Ryzen 5 5500H; one host, sequential runs, no parallel builds during the primary measurement.
- Same bot token as the preceding live test; credentials were read at runtime and not passed as command-line arguments.
- Go 1.25.0, gotd/td 0.166.1: standard updates.Manager and update hook, no-op new-message handler. Bot identity was checked after auth.importBotAuthorization. Default Go GC and GOMAXPROCS settings; no explicit forced GC.
- Rust 1.100.0, grammers-client/mtsender 0.8.1 and grammers-session 0.8.0: release build, MemorySession, Tokio current-thread and active stream_updates consumption.
- Python 3.13.8 in a separate venv: Telethon 1.46.0 with cryptg 0.6.1; Kurigram 2.2.26 with TgCrypto 1.2.5. Both native crypto backends were verified. Both used in-memory sessions and no-op handlers; Kurigram used one worker. get_me confirmed authorized bot identity.
- C/GCC, TDLib C API 1.8.71: waited for updateAuthorizationState, obtained getMe with userTypeBot and continuously called td_receive; content databases were disabled.
- After readiness, RSS/PSS/USS/Swap were read from /proc/PID/smaps_rollup; VmHWM and thread count from /proc/PID/status. Absence of child PIDs was checked.
- RSS includes resident shared pages. PSS apportions shared pages among processes; USS sums private clean/dirty pages. PSS/USS may therefore be lower than RSS. PSS also depends on other host processes.
- Snapshots were taken 10/20/30 seconds after readiness. The median smooths small changes but does not replace independent repeated runs. All original values, including peak RSS, are saved in results.json.

## Checks and restoration

All five final variants authorized successfully, completed a 30-second wait and exited with code 0. All 15 final snapshots were checked: Swap=0 and no child processes.

In the first C probe, td_create_client_id alone did not start authorization: TDLib needed an initial request. getOption(version) was added to the harness. Only then did the C client reach confirmed authorization and get measured. Initial unauthorized values are excluded from the table.

Geminka was temporarily stopped while measuring the same authorized bot and restored in finally. The service was restored after the main test, C rerun and Python rerun. Other services and application sources were unchanged. The harness sent no messages and did not acknowledge the Bot API queue; existing updates were not deleted.

A separate Rust toolchain and Python venv were installed in the temporary test directory. Shell profiles and project environments were unchanged. Tokens, API hashes, sessions and TDLib's authorization directory are excluded from artifacts.

## Limitations

The measurement covers waiting for updates, not a complete product. History, media, large entity sets, long conversations, databases and application features can increase memory. Long-term stability and leaks were not tested.

SDKs differ in features, caches and threads; TDLib in particular includes a complete C++ core. These results do not prove that porting an arbitrary bot to Rust automatically yields exactly 5 MiB.

## Artifacts and reproduction

results.json contains final snapshots and initial Python runs; summary.json contains medians; metadata.json records versions and environment. go/, rust/, python_client.py and c_client.c contain diagnostic clients. measure.py controls live authorization, Geminka stop/restore and /proc inspection. python_import_probe.py and trace_telethon.py provide additional probes.

Scripts retain the absolute temporary path /tmp/tg-mt-memory-2026-11-27 and existing configuration-file paths. To reproduce elsewhere, adjust paths, create the venv, build Go/Rust/C and provide credentials outside the repository. These are diagnostic sources, not a standalone public package. The C authorization directory was removed after testing; TDLib will create a new one next time.

## Published research artifacts

This repository includes the report and aggregate summary when available. Raw captures, server snapshots, diagnostic scripts, temporary environments and local logs remain outside Git. Paths and commands above describe the historical experiment; those local artifacts are not a standalone runnable benchmark distribution. Test account identities are anonymized.
