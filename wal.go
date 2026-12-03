package kvstore

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"sync"
)

const (
	// WAL 记录头：crc32(4) + keyLen(4) + valLen(4) + type(1)
	walHeaderSize = 13

	// 合理性上限，防止损坏的长度字段导致巨大内存分配。
	maxKeyLen = 1 << 20 // 1 MiB
	maxValLen = 1 << 26 // 64 MiB
)

var (
	crcTable = crc32.MakeTable(crc32.Castagnoli)

	ErrEmptyKey    = errors.New("kvstore: empty key")
	ErrKeyTooLarge = errors.New("kvstore: key too large")
	ErrValTooLarge = errors.New("kvstore: value too large")
)

// WAL 是只追加的预写日志。
//
// 磁盘布局（小端）：
//
//	| crc32(4) | keyLen(4) | valLen(4) | type(1) | key | value |
//
// crc32 覆盖 crc 字段之后的全部内容，用于检测断电造成的半条记录。
type WAL struct {
	mu       sync.Mutex
	f        *os.File
	path     string
	syncMode bool
	size     int64
}

// OpenWAL 打开（或创建）日志文件，写句柄以 O_APPEND 方式打开。
func OpenWAL(path string, syncWrites bool) (*WAL, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open wal %q: %w", path, err)
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("stat wal %q: %w", path, err)
	}
	return &WAL{f: f, path: path, syncMode: syncWrites, size: st.Size()}, nil
}

func (w *WAL) Path() string { return w.path }

// Size 是当前日志文件大小。
func (w *WAL) Size() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.size
}

// Append 写入一条记录。
//
// 当 syncMode 为 true 时会 fsync；此时返回 nil 意味着这条记录已经
// 真正落盘，进程被 kill -9 也不会丢。
func (w *WAL) Append(key, value []byte, typ byte) error {
	if len(key) == 0 {
		return ErrEmptyKey
	}
	if len(key) > maxKeyLen {
		return ErrKeyTooLarge
	}
	if len(value) > maxValLen {
		return ErrValTooLarge
	}

	rec := make([]byte, walHeaderSize+len(key)+len(value))
	binary.LittleEndian.PutUint32(rec[4:8], uint32(len(key)))
	binary.LittleEndian.PutUint32(rec[8:12], uint32(len(value)))
	rec[12] = typ
	copy(rec[walHeaderSize:], key)
	copy(rec[walHeaderSize+len(key):], value)
	binary.LittleEndian.PutUint32(rec[0:4], crc32.Checksum(rec[4:], crcTable))

	w.mu.Lock()
	defer w.mu.Unlock()

	if _, err := w.f.Write(rec); err != nil {
		return fmt.Errorf("wal append: %w", err)
	}
	if w.syncMode {
		if err := w.f.Sync(); err != nil {
			return fmt.Errorf("wal fsync: %w", err)
		}
	}
	w.size += int64(len(rec))
	return nil
}

func (w *WAL) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}

// ReplayWAL 按顺序读出所有完整记录，对每条调用 fn。
//
// 遇到半条记录或 CRC 不匹配时，会把损坏的尾部截掉并正常返回，
// 这是工业级实现在崩溃恢复时的标准做法：能救多少救多少，
// 而不是因为最后几个字节坏了就拒绝启动。
//
// 返回值为有效字节数。
func ReplayWAL(path string, fn func(Record) error) (int64, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0o644)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, fmt.Errorf("open wal %q: %w", path, err)
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	fileSize := st.Size()

	var offset int64
	header := make([]byte, walHeaderSize)

	for offset < fileSize {
		if _, err := io.ReadFull(f, header); err != nil {
			return truncateTail(f, offset)
		}

		crc := binary.LittleEndian.Uint32(header[0:4])
		keyLen := binary.LittleEndian.Uint32(header[4:8])
		valLen := binary.LittleEndian.Uint32(header[8:12])
		typ := header[12]

		if keyLen == 0 || keyLen > maxKeyLen || valLen > maxValLen {
			return truncateTail(f, offset)
		}

		body := make([]byte, int(keyLen)+int(valLen))
		if _, err := io.ReadFull(f, body); err != nil {
			return truncateTail(f, offset)
		}

		h := crc32.New(crcTable)
		_, _ = h.Write(header[4:])
		_, _ = h.Write(body)
		if h.Sum32() != crc {
			return truncateTail(f, offset)
		}

		rec := Record{
			Key:   body[:keyLen],
			Value: body[keyLen:],
			Type:  typ,
		}
		if err := fn(rec); err != nil {
			return offset, err
		}

		offset += int64(walHeaderSize) + int64(len(body))
	}

	return offset, nil
}

// truncateTail 把文件截断到最后一个有效记录的末尾并落盘。
func truncateTail(f *os.File, offset int64) (int64, error) {
	if err := f.Truncate(offset); err != nil {
		return offset, fmt.Errorf("truncate wal: %w", err)
	}
	if err := f.Sync(); err != nil {
		return offset, fmt.Errorf("sync truncated wal: %w", err)
	}
	return offset, nil
}
