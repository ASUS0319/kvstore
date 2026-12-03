package kvstore

import (
	"errors"
	"fmt"
	"sync"
)

var (
	ErrNotFound = errors.New("kvstore: key not found")
	ErrClosed   = errors.New("kvstore: store closed")
)

// Options 是打开 Store 的配置。
type Options struct {
	// WALPath 是日志文件路径，为空时使用 "wal.log"。
	WALPath string
	// SyncWrites 为 true 时，每次写都 fsync，保证已确认的写不丢。
	SyncWrites bool
	// MemTableMax 预留给第 6 周的 flush 阈值，当前版本暂未使用。
	MemTableMax int64
}

// Store 是单机 KV 存储引擎。
//
// 写路径：WAL 追加（落盘）→ MemTable 更新。
// 读路径：MemTable（第 6 周之后还要查 SSTable）。
// 恢复：启动时重放 WAL，重建 MemTable。
type Store struct {
	mu     sync.RWMutex
	wal    *WAL
	mem    *MemTable
	opts   Options
	closed bool
}

// Open 打开存储。若 WAL 中存在记录，会先重放恢复。
func Open(opts Options) (*Store, error) {
	if opts.WALPath == "" {
		opts.WALPath = "wal.log"
	}
	if opts.MemTableMax <= 0 {
		opts.MemTableMax = 64 << 20
	}

	s := &Store{
		mem:  NewMemTable(),
		opts: opts,
	}

	// 先重放（可能会截断损坏的尾部），再打开写句柄，
	// 避免同一文件同时存在两个句柄。
	if err := s.recover(); err != nil {
		return nil, err
	}

	wal, err := OpenWAL(opts.WALPath, opts.SyncWrites)
	if err != nil {
		return nil, err
	}
	s.wal = wal
	return s, nil
}

func (s *Store) recover() error {
	_, err := ReplayWAL(s.opts.WALPath, func(r Record) error {
		switch r.Type {
		case recordPut:
			s.mem.Put(r.Key, r.Value)
		case recordDelete:
			s.mem.Delete(r.Key)
		default:
			return fmt.Errorf("kvstore: unknown record type %d", r.Type)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("replay wal: %w", err)
	}
	return nil
}

// Put 写入键值对。返回 nil 时数据已经按配置持久化。
func (s *Store) Put(key, value []byte) error {
	if len(key) == 0 {
		return ErrEmptyKey
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return ErrClosed
	}

	// 顺序不能反：先落日志，再改内存。
	// 崩溃发生在两者之间时，恢复会重放出这条写。
	if err := s.wal.Append(key, value, recordPut); err != nil {
		return err
	}
	s.mem.Put(key, value)
	return nil
}

// Delete 删除键。内部写入一条墓碑记录，空间回收交给后续 Compaction。
func (s *Store) Delete(key []byte) error {
	if len(key) == 0 {
		return ErrEmptyKey
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return ErrClosed
	}

	if err := s.wal.Append(key, nil, recordDelete); err != nil {
		return err
	}
	s.mem.Delete(key)
	return nil
}

// Get 读取键。返回的切片是拷贝，调用方可以随意修改。
func (s *Store) Get(key []byte) ([]byte, error) {
	if len(key) == 0 {
		return nil, ErrEmptyKey
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.closed {
		return nil, ErrClosed
	}

	v, tombstone, ok := s.mem.Get(key)
	if !ok || tombstone {
		return nil, ErrNotFound
	}

	out := make([]byte, len(v))
	copy(out, v)
	return out, nil
}

// Stats 返回条目数、内存占用、WAL 大小。
func (s *Store) Stats() (keys int, memBytes int64, walBytes int64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.mem.Len(), s.mem.Size(), s.wal.Size()
}

// Close 关闭存储，释放文件句柄。
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil
	}
	s.closed = true
	return s.wal.Close()
}
