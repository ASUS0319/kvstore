package kvstore

// WAL 记录类型。删除不是"删掉旧记录"，而是追加一条墓碑记录，
// 这样恢复时才能区分"从没写过"和"写过又删了"。
const (
	recordPut    byte = 0
	recordDelete byte = 1
)

// Record 是从 WAL 中重放出来的一条逻辑操作。
type Record struct {
	Key   []byte
	Value []byte
	Type  byte
}
