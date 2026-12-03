package kvstore

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

func openTestStore(t *testing.T, dir string, syncWrites bool) *Store {
	t.Helper()
	s, err := Open(Options{
		WALPath:    filepath.Join(dir, "wal.log"),
		SyncWrites: syncWrites,
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	return s
}

func TestStorePutGetDelete(t *testing.T) {
	s := openTestStore(t, t.TempDir(), true)
	defer s.Close()

	if err := s.Put([]byte("name"), []byte("kvstore")); err != nil {
		t.Fatalf("put: %v", err)
	}

	got, err := s.Get([]byte("name"))
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if string(got) != "kvstore" {
		t.Fatalf("got %q, want %q", got, "kvstore")
	}

	// 覆盖写
	if err := s.Put([]byte("name"), []byte("v2")); err != nil {
		t.Fatalf("put overwrite: %v", err)
	}
	got, err = s.Get([]byte("name"))
	if err != nil {
		t.Fatalf("get after overwrite: %v", err)
	}
	if string(got) != "v2" {
		t.Fatalf("got %q, want %q", got, "v2")
	}

	if err := s.Delete([]byte("name")); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := s.Get([]byte("name")); err != ErrNotFound {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}

func TestStoreGetReturnsCopy(t *testing.T) {
	s := openTestStore(t, t.TempDir(), false)
	defer s.Close()

	if err := s.Put([]byte("k"), []byte("original")); err != nil {
		t.Fatalf("put: %v", err)
	}

	got, err := s.Get([]byte("k"))
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	got[0] = 'X' // 修改返回的切片不应影响引擎内部状态

	again, err := s.Get([]byte("k"))
	if err != nil {
		t.Fatalf("get again: %v", err)
	}
	if string(again) != "original" {
		t.Fatalf("internal buffer was mutated: %q", again)
	}
}

func TestStoreRecoversAfterReopen(t *testing.T) {
	dir := t.TempDir()

	s := openTestStore(t, dir, false)
	for i := 0; i < 200; i++ {
		key := fmt.Sprintf("k-%03d", i)
		if err := s.Put([]byte(key), []byte("v-"+key)); err != nil {
			t.Fatalf("put %s: %v", key, err)
		}
	}
	for i := 0; i < 100; i++ {
		key := fmt.Sprintf("k-%03d", i)
		if err := s.Delete([]byte(key)); err != nil {
			t.Fatalf("delete %s: %v", key, err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	s2 := openTestStore(t, dir, false)
	defer s2.Close()

	for i := 0; i < 100; i++ {
		key := fmt.Sprintf("k-%03d", i)
		if _, err := s2.Get([]byte(key)); err != ErrNotFound {
			t.Fatalf("%s should be deleted, got %v", key, err)
		}
	}
	for i := 100; i < 200; i++ {
		key := fmt.Sprintf("k-%03d", i)
		got, err := s2.Get([]byte(key))
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if string(got) != "v-"+key {
			t.Fatalf("%s = %q, want %q", key, got, "v-"+key)
		}
	}
}

func TestStoreConcurrentWrites(t *testing.T) {
	s := openTestStore(t, t.TempDir(), false)
	defer s.Close()

	const workers, perWorker = 8, 100
	var wg sync.WaitGroup
	errCh := make(chan error, workers)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				key := fmt.Sprintf("w-%02d-%03d", w, i)
				if err := s.Put([]byte(key), []byte("x")); err != nil {
					errCh <- err
					return
				}
			}
		}(w)
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent put: %v", err)
	}

	for w := 0; w < workers; w++ {
		for i := 0; i < perWorker; i++ {
			key := fmt.Sprintf("w-%02d-%03d", w, i)
			if _, err := s.Get([]byte(key)); err != nil {
				t.Fatalf("%s: %v", key, err)
			}
		}
	}
}

func TestStoreRejectsEmptyKey(t *testing.T) {
	s := openTestStore(t, t.TempDir(), false)
	defer s.Close()

	if err := s.Put(nil, []byte("v")); err != ErrEmptyKey {
		t.Fatalf("got %v, want ErrEmptyKey", err)
	}
	if _, err := s.Get(nil); err != ErrEmptyKey {
		t.Fatalf("got %v, want ErrEmptyKey", err)
	}
	if err := s.Delete(nil); err != ErrEmptyKey {
		t.Fatalf("got %v, want ErrEmptyKey", err)
	}
}
