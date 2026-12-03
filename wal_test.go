package kvstore

import (
	"os"
	"path/filepath"
	"testing"
)

func tempWALPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "wal.log")
}

func TestWALReplayRoundTrip(t *testing.T) {
	path := tempWALPath(t)

	w, err := OpenWAL(path, true)
	if err != nil {
		t.Fatalf("open wal: %v", err)
	}

	recs := []Record{
		{Key: []byte("a"), Value: []byte("1"), Type: recordPut},
		{Key: []byte("b"), Value: []byte("2"), Type: recordPut},
		{Key: []byte("a"), Value: nil, Type: recordDelete},
	}
	for _, r := range recs {
		if err := w.Append(r.Key, r.Value, r.Type); err != nil {
			t.Fatalf("append: %v", err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	var got []Record
	valid, err := ReplayWAL(path, func(r Record) error {
		got = append(got, Record{
			Key:   append([]byte(nil), r.Key...),
			Value: append([]byte(nil), r.Value...),
			Type:  r.Type,
		})
		return nil
	})
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if valid == 0 {
		t.Fatal("valid bytes should be > 0")
	}
	if len(got) != len(recs) {
		t.Fatalf("got %d records, want %d", len(got), len(recs))
	}
	for i := range recs {
		if string(got[i].Key) != string(recs[i].Key) {
			t.Fatalf("record %d key = %q, want %q", i, got[i].Key, recs[i].Key)
		}
		if string(got[i].Value) != string(recs[i].Value) {
			t.Fatalf("record %d value = %q, want %q", i, got[i].Value, recs[i].Value)
		}
		if got[i].Type != recs[i].Type {
			t.Fatalf("record %d type = %d, want %d", i, got[i].Type, recs[i].Type)
		}
	}
}

func TestWALTruncatesTornTail(t *testing.T) {
	path := tempWALPath(t)

	w, err := OpenWAL(path, true)
	if err != nil {
		t.Fatalf("open wal: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := w.Append([]byte("k"), []byte("v"), recordPut); err != nil {
			t.Fatalf("append: %v", err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// 在尾部追加 5 个字节，模拟断电时只写了半个头部。
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatalf("open append: %v", err)
	}
	if _, err := f.Write([]byte{1, 2, 3, 4, 5}); err != nil {
		t.Fatalf("write garbage: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close append: %v", err)
	}

	count := 0
	valid, err := ReplayWAL(path, func(r Record) error {
		count++
		return nil
	})
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if count != 3 {
		t.Fatalf("got %d records, want 3", count)
	}
	if want := int64(3 * (walHeaderSize + 2)); valid != want {
		t.Fatalf("valid bytes = %d, want %d", valid, want)
	}

	st, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if st.Size() != valid {
		t.Fatalf("file size = %d, want %d (tail should be truncated)", st.Size(), valid)
	}
}

func TestWALDetectsCorruption(t *testing.T) {
	path := tempWALPath(t)

	w, err := OpenWAL(path, true)
	if err != nil {
		t.Fatalf("open wal: %v", err)
	}
	if err := w.Append([]byte("k1"), []byte("v1"), recordPut); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := w.Append([]byte("k2"), []byte("v2"), recordPut); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// 翻转第一条记录 value 里的一个字节，CRC 应当失败。
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	b[walHeaderSize+1] ^= 0xff
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	count := 0
	if _, err := ReplayWAL(path, func(r Record) error {
		count++
		return nil
	}); err != nil {
		t.Fatalf("replay: %v", err)
	}
	if count != 0 {
		t.Fatalf("got %d records, want 0 (first record is corrupted)", count)
	}
}

func TestWALRejectsEmptyKey(t *testing.T) {
	w, err := OpenWAL(tempWALPath(t), false)
	if err != nil {
		t.Fatalf("open wal: %v", err)
	}
	defer w.Close()

	if err := w.Append(nil, []byte("v"), recordPut); err != ErrEmptyKey {
		t.Fatalf("got %v, want ErrEmptyKey", err)
	}
}
