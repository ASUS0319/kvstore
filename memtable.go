package kvstore

// MemTable 保存最近写入的内存数据。
//
// 它刻意不做并发保护：由 Store 统一持锁，这样"WAL 追加 + 内存更新"
// 能作为一个整体串行化，避免并发写导致日志顺序与内存顺序不一致。
type MemTable struct {
	data map[string]entry
	size int64
}

type entry struct {
	value     []byte
	tombstone bool
}

func NewMemTable() *MemTable {
	return &MemTable{data: make(map[string]entry)}
}

// Put 写入一个键值对，内部会拷贝一份 value，调用方可以复用缓冲区。
func (m *MemTable) Put(key, value []byte) {
	if old, ok := m.data[string(key)]; ok {
		m.size -= int64(len(old.value))
	}
	v := make([]byte, len(value))
	copy(v, value)
	m.data[string(key)] = entry{value: v}
	m.size += int64(len(key) + len(value))
}

// Delete 写入一条墓碑，真正的空间回收要等 Compaction。
func (m *MemTable) Delete(key []byte) {
	if old, ok := m.data[string(key)]; ok {
		m.size -= int64(len(old.value))
	}
	m.data[string(key)] = entry{tombstone: true}
	m.size += int64(len(key))
}

// Get 返回 value、是否为墓碑、以及 key 是否存在。
// 存在但 tombstone 为 true 时，调用方应视为"已删除"。
func (m *MemTable) Get(key []byte) (value []byte, tombstone bool, ok bool) {
	e, ok := m.data[string(key)]
	if !ok {
		return nil, false, false
	}
	return e.value, e.tombstone, true
}

// Size 是内存占用的近似值（key + value 字节数）。
func (m *MemTable) Size() int64 { return m.size }

// Len 是当前条目数（含墓碑）。
func (m *MemTable) Len() int { return len(m.data) }
