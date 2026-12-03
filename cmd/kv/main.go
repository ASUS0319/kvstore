package main

import (
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"time"

	"kvstore"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "write":
		cmdWrite(os.Args[2:])
	case "verify":
		cmdVerify(os.Args[2:])
	case "bench":
		cmdBench(os.Args[2:])
	case "info":
		cmdInfo(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage: kv <command> [flags]

commands:
  write    write N records, print "OK i" after each durable write
  verify   verify keys 1..N exist with expected values
  bench    micro benchmark for writes and reads
  info     inspect WAL, print valid byte count (repairs torn tail)`)
}

func die(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

func keyOf(i int) []byte {
	return []byte(fmt.Sprintf("key-%08d", i))
}

func valueOf(i int) []byte {
	return []byte(fmt.Sprintf("value-%08d", i))
}

// cmdWrite 写 N 条记录，每条成功落盘后打印 OK i。
// 崩溃测试脚本靠这些 OK 行判断"哪些写是被确认过的"。
func cmdWrite(args []string) {
	fs := flag.NewFlagSet("write", flag.ExitOnError)
	dir := fs.String("dir", "data", "data directory")
	n := fs.Int("n", 10000, "number of records")
	syncWrites := fs.Bool("sync", true, "fsync every write")
	_ = fs.Parse(args)

	if err := os.MkdirAll(*dir, 0o755); err != nil {
		die(err)
	}

	st, err := kvstore.Open(kvstore.Options{
		WALPath:    filepath.Join(*dir, "wal.log"),
		SyncWrites: *syncWrites,
	})
	if err != nil {
		die(err)
	}
	defer st.Close()

	start := time.Now()
	for i := 1; i <= *n; i++ {
		if err := st.Put(keyOf(i), valueOf(i)); err != nil {
			die(err)
		}
		fmt.Printf("OK %d\n", i)
	}
	elapsed := time.Since(start)

	fmt.Fprintf(os.Stderr, "wrote %d records in %s (%.0f ops/s)\n",
		*n, elapsed.Round(time.Millisecond), float64(*n)/elapsed.Seconds())
}

// cmdVerify 打开存储（触发 WAL 重放），校验 key 1..N 的值是否正确。
func cmdVerify(args []string) {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	dir := fs.String("dir", "data", "data directory")
	upto := fs.Int("upto", 0, "verify keys 1..upto")
	_ = fs.Parse(args)

	if *upto <= 0 {
		die(fmt.Errorf("need -upto N"))
	}

	st, err := kvstore.Open(kvstore.Options{
		WALPath: filepath.Join(*dir, "wal.log"),
	})
	if err != nil {
		die(err)
	}
	defer st.Close()

	bad := 0
	for i := 1; i <= *upto; i++ {
		got, err := st.Get(keyOf(i))
		if err != nil {
			bad++
			if bad <= 5 {
				fmt.Fprintf(os.Stderr, "MISS %d: %v\n", i, err)
			}
			continue
		}
		if string(got) != string(valueOf(i)) {
			bad++
			if bad <= 5 {
				fmt.Fprintf(os.Stderr, "BAD %d: got %q want %q\n", i, got, valueOf(i))
			}
		}
	}

	if bad > 0 {
		fmt.Printf("FAIL: %d/%d keys missing or wrong\n", bad, *upto)
		os.Exit(1)
	}
	fmt.Printf("PASS: %d keys verified\n", *upto)
}

// cmdBench 顺序写 + 随机读的微基准。
func cmdBench(args []string) {
	fs := flag.NewFlagSet("bench", flag.ExitOnError)
	dir := fs.String("dir", "", "data directory (default: temp dir)")
	n := fs.Int("n", 20000, "number of records")
	syncWrites := fs.Bool("sync", false, "fsync every write")
	_ = fs.Parse(args)

	base := *dir
	if base == "" {
		d, err := os.MkdirTemp("", "kvbench-")
		if err != nil {
			die(err)
		}
		defer os.RemoveAll(d)
		base = d
	} else if err := os.MkdirAll(base, 0o755); err != nil {
		die(err)
	}

	st, err := kvstore.Open(kvstore.Options{
		WALPath:    filepath.Join(base, "wal.log"),
		SyncWrites: *syncWrites,
	})
	if err != nil {
		die(err)
	}
	defer st.Close()

	start := time.Now()
	for i := 1; i <= *n; i++ {
		if err := st.Put(keyOf(i), valueOf(i)); err != nil {
			die(err)
		}
	}
	writeDur := time.Since(start)

	perm := rand.Perm(*n)
	start = time.Now()
	for _, p := range perm {
		if _, err := st.Get(keyOf(p + 1)); err != nil {
			die(err)
		}
	}
	readDur := time.Since(start)

	fmt.Printf("writes: %6d  %-12s %8.0f ops/s\n", *n, writeDur.Round(time.Millisecond), float64(*n)/writeDur.Seconds())
	fmt.Printf("reads:  %6d  %-12s %8.0f ops/s\n", *n, readDur.Round(time.Millisecond), float64(*n)/readDur.Seconds())

	keys, memBytes, walBytes := st.Stats()
	fmt.Printf("state:  keys=%d mem=%dB wal=%dB\n", keys, memBytes, walBytes)
}

// cmdInfo 检查 WAL 完整性并打印有效字节数（会修复损坏尾部）。
func cmdInfo(args []string) {
	fs := flag.NewFlagSet("info", flag.ExitOnError)
	dir := fs.String("dir", "data", "data directory")
	_ = fs.Parse(args)

	path := filepath.Join(*dir, "wal.log")
	var records int
	valid, err := kvstore.ReplayWAL(path, func(r kvstore.Record) error {
		records++
		return nil
	})
	if err != nil {
		die(err)
	}
	fmt.Printf("wal: %s\nrecords: %d\nvalid_bytes: %d\n", path, records, valid)
}
