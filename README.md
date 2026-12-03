# kvstore

一个用 Go 写的单机 LSM 风格键值存储引擎。

每次写入先追加到预写日志（WAL），再更新内存表；启动时重放 WAL 重建状态。
因此只要写入返回成功，即使进程被 `kill -9`，数据也不会丢。

## 特性

- `Put` / `Get` / `Delete`，删除使用墓碑标记
- 只追加的 WAL，带 CRC32 校验，每次写入 `fsync`
- 崩溃恢复：尾部残缺记录会被截断，而不是拒绝启动
- 读写并发安全
- 单元测试 + 自动化 `kill -9` 恢复测试

## 快速开始

需要 Go 1.20 及以上。

```bash
make build

./kv write  -dir data -n 1000     # 每条落盘后打印 OK
./kv verify -dir data -upto 1000  # 重新打开并重放 WAL
./kv bench  -n 20000 -sync=false
./kv info   -dir data             # 检查 WAL 完整性

make test
./crash_test.sh                   # 10 轮 kill -9
```

## WAL 记录格式

```
| crc32(4) | keyLen(4) | valLen(4) | type(1) | key | value |
```

只有校验和匹配的记录才会被应用。断电造成的残缺尾部会被截断——
这也是工业级 LSM 引擎崩溃恢复的标准做法。

## 当前状态

项目第 5 周。数据目前全在内存，由完整的 WAL 保证持久性。
计划中：SSTable 落盘、Bloom filter、Compaction、范围查询。

## 目录结构

```
wal.go        只追加日志、重放、尾部截断
memtable.go   内存表，支持墓碑
store.go      Put/Get/Delete，WAL 优先的写路径
cmd/kv        命令行：write / verify / bench / info
```
