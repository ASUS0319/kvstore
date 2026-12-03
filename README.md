# kvstore

A single-node, LSM-style key-value storage engine written in Go.

Every write goes to a write-ahead log first, then into an in-memory table.
On startup the WAL is replayed to rebuild state, so acknowledged writes
survive a crash.

## Features

- `Put` / `Get` / `Delete` with tombstone semantics
- Append-only WAL with CRC32 checksums and per-write `fsync`
- Crash recovery that truncates a torn tail instead of refusing to start
- Concurrent-safe reads and writes
- Unit tests plus an automated `kill -9` recovery test

## Quick start

Requires Go 1.20+.

```bash
make build

./kv write  -dir data -n 1000     # prints OK after each durable write
./kv verify -dir data -upto 1000  # reopens the store and replays the WAL
./kv bench  -n 20000 -sync=false
./kv info   -dir data             # inspect WAL integrity

make test
./crash_test.sh                   # 10 rounds of kill -9
```

## WAL record layout

```
| crc32(4) | keyLen(4) | valLen(4) | type(1) | key | value |
```

A record is applied only if its checksum matches. A partial or corrupted
tail is truncated, which is what real LSM engines do after a crash.

## Status

Week 5 of a larger build. Data currently lives in memory, protected by a
complete WAL. Planned: SSTable flush, Bloom filters, compaction, range scans.

## Layout

```
wal.go        append-only log, replay, tail truncation
memtable.go   in-memory table with tombstones
store.go      Put/Get/Delete, WAL-first write path
cmd/kv        CLI: write / verify / bench / info
```
