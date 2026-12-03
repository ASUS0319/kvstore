# kvstore — 带 WAL 的单机 KV 存储引擎

第 5 周的项目：**MemTable + WAL**。做完这一步，你就有了一个"掉电不丢数据"的存储引擎雏形，
也是 LSM-Tree 写路径的完整实现。

```
Put(k, v) ──► WAL.Append(k, v)  ──► fsync ──► MemTable.Put(k, v)
                   │
                   └── 崩溃后启动：ReplayWAL ──► 重建 MemTable
```

## 目录结构

```
kvstore/
├── go.mod
├── record.go          # 记录类型定义
├── memtable.go        # 内存表
├── wal.go             # 预写日志：追加、重放、损坏尾部截断
├── store.go           # 对外的 Put/Get/Delete，编排 WAL 与 MemTable
├── wal_test.go        # WAL 单测：回放、半条记录、CRC 损坏
├── store_test.go      # Store 单测：读写删、重开恢复、并发写
├── cmd/kv/main.go     # CLI：write / verify / bench / info
├── crash_test.ps1     # 自动崩溃恢复测试（Windows）
├── crash_test.sh      # 自动崩溃恢复测试（Linux / macOS）
├── Makefile           # make build / test / bench / crash
├── .gitattributes     # 强制 LF，防止 shell 脚本被 CRLF 污染
└── README.md
```

## 快速开始

需要 Go 1.20+。

```powershell
cd kvstore

# 编译
go build -o kv.exe ./cmd/kv

# 写 1000 条（每条 fsync，打印 OK i）
.\kv.exe write -dir data -n 1000

# 重开并校验（Open 时会重放 WAL）
.\kv.exe verify -dir data -upto 1000

# 微基准
.\kv.exe bench -n 20000 -sync=false

# 查看 WAL 完整性
.\kv.exe info -dir data

# 单元测试
go test ./... -v
```

预期输出：

```
PASS: 1000 keys verified
```

## 在 Linux 上运行

项目只依赖 Go 标准库，没有 CGO、没有第三方包，Linux 上开箱即用。

### 1. 安装 Go（≥ 1.20）

```bash
# Debian / Ubuntu：简单，但版本可能偏旧（≥1.20 就够用）
sudo apt update && sudo apt install -y golang-go

# 或者用官方包（推荐，版本新）
# 先到 https://go.dev/dl/ 查最新版本号，替换下面的 1.22.5
wget https://go.dev/dl/go1.22.5.linux-amd64.tar.gz
sudo rm -rf /usr/local/go
sudo tar -C /usr/local -xzf go1.22.5.linux-amd64.tar.gz
echo 'export PATH=$PATH:/usr/local/go/bin' >> ~/.bashrc
source ~/.bashrc

go version
```

### 2. 编译与测试

```bash
cd kvstore
make build          # 等价于 go build -o kv ./cmd/kv
make test           # go test ./... -v

./kv write -dir data -n 1000
./kv verify -dir data -upto 1000
./kv bench -n 20000 -sync=false
```

### 3. 崩溃恢复测试

```bash
chmod +x crash_test.sh
./crash_test.sh          # 10 轮
./crash_test.sh 30       # 30 轮
```

脚本用 `kill -9`（SIGKILL），进程没有任何机会执行清理逻辑。

### 4. 从 Windows 传到 Linux

```powershell
# A. scp（在 Windows PowerShell 里执行）
scp -r .\kvstore user@your-server:~/

# B. rsync（增量传输，适合反复同步）
rsync -avz --exclude data .\kvstore/ user@your-server:~/kvstore/

# C. 交叉编译，只传二进制（服务器没装 Go 时最省事）
$env:GOOS="linux"; $env:GOARCH="amd64"; go build -o kv-linux ./cmd/kv
scp .\kv-linux user@your-server:~/
```

```bash
# D. git（推荐，顺便当作品集）
git init && git add . && git commit -m "kvstore: memtable + wal"
git remote add origin git@github.com:you/kvstore.git
git push -u origin main
# Linux 上：git clone git@github.com:you/kvstore.git
```

> ARM 服务器（部分云厂商）把 `GOARCH` 改成 `arm64`。

### 5. 用 WSL（没有服务器时最快）

Windows 10/11 自带 WSL，等于本机开一台 Linux：

```powershell
wsl --install -d Ubuntu
```

装好后在 Ubuntu 终端里：

```bash
cp -r /mnt/c/Users/Administrator/Documents/deepseek-harness/default-workspace/kvstore ~/
cd ~/kvstore
make test
chmod +x crash_test.sh && ./crash_test.sh
```

> **不要在 `/mnt/c` 下直接编译运行**：跨文件系统 IO 很慢，`fsync` 性能严重失真，
> 测出来的 benchmark 没有参考价值。复制到 `~` 下再跑。

### 6. 行尾问题

如果从 Windows 复制过去后报 `bash\r: No such file or directory`，说明 `.sh` 被转成了 CRLF：

```bash
sed -i 's/\r$//' crash_test.sh
# 或者
dos2unix crash_test.sh
chmod +x crash_test.sh
```

仓库里的 `.gitattributes` 已经把 `*.sh` 固定为 LF，用 git 传输不会出现这个问题。

## 崩溃恢复测试

这是本周的核心验收项。`write` 每落盘一条就打印 `OK i`，脚本在随机时刻强杀进程，
重启后校验**所有被确认过的写**是否还在。

```powershell
.\crash_test.ps1                  # 10 轮
.\crash_test.ps1 -Iterations 30   # 30 轮
```

脚本用 `Stop-Process -Force`（TerminateProcess），等价于 Linux 的 `kill -9`，
进程没有任何机会执行清理代码。

也可以手动测：

```powershell
# 终端 1
.\kv.exe write -dir data -n 100000

# 终端 2（看到输出跑到一半时）
Stop-Process -Id (Get-Process kv).Id -Force

# 终端 1 记下最后一条 OK 的编号 N，然后：
.\kv.exe verify -dir data -upto N
```

Linux / macOS 用 `kill -9 <pid>`，同理。

## WAL 记录格式

```
| crc32(4) | keyLen(4) | valLen(4) | type(1) | key | value |
```

| 字段 | 长度 | 作用 |
|---|---|---|
| crc32 | 4B | 校验完整性，检测断电造成的半条记录 |
| keyLen | 4B | 解析边界 |
| valLen | 4B | 解析边界 |
| type | 1B | 0=Put，1=Delete（墓碑） |
| key | 变长 | |
| value | 变长 | 删除时为空 |

crc32 覆盖 crc 字段之后的全部内容。恢复时一旦 CRC 不匹配，就把文件截断到
最后一个有效记录的末尾并继续启动——这是工业级实现的标准做法，不会因为尾部
几个字节坏了就拒绝启动。

## 设计取舍（面试要能讲）

**1. 为什么先写 WAL 再改内存？**

内存是易失的。若顺序反过来，进程在两步之间崩溃，内存里的写消失了、日志里也没有，
数据就永久丢失。先写日志保证了"只要返回成功，就一定能恢复"。

**2. 为什么 WAL 是 append-only？**

顺序写远快于随机写，尤其对 HDD；对 SSD 也能减少写放大和 GC 压力。
这是 LSM-Tree 写性能优于 B+ 树的根本原因。

**3. 为什么每条都 fsync？会不会太慢？**

`write` 只把数据交给内核 page cache，掉电仍会丢；`fsync` 才真正落盘。
默认每条 fsync 是为了满足"kill -9 不丢"的验收标准。生产上会用 **group commit**
（攒一批一起 fsync）在持久性和吞吐之间取平衡——本项目留了 `-sync=false` 做对比。

**4. 为什么 MemTable 用 map？**

MVP 阶段只需要点查，`map` 最简单。但它不保序，第 6 周做 SSTable 和范围查询时
要换成跳表或 B 树。

**5. 为什么用一把大锁？**

正确性优先。当前实现让"WAL 追加 + 内存更新"整体串行，避免并发写导致日志顺序
与内存顺序不一致。代价是 fsync 期间所有写都被阻塞——这正是 group commit 要解决的问题。

**6. 删除为什么写墓碑？**

LSM 是不可变结构，不能原地删。写一条 `type=Delete` 的记录，读时遇到墓碑即视为不存在，
真正的空间回收留给 Compaction。

## 已知限制（第 6、7 周要补的）

- [ ] 没有 SSTable，数据全在内存，重启靠全量重放 WAL（数据量大时启动慢）
- [ ] MemTable 没有阈值和 flush
- [ ] 没有 Compaction，墓碑和旧版本永不回收
- [ ] WAL 无限增长，没有 checkpoint / 截断
- [ ] 没有范围查询（`Scan`）
- [ ] 没有 Bloom filter
- [ ] 单机，无副本

## 基准测试（自己跑完填进来）

> 面试时"有数据"比"实现了"值钱十倍。跑完把结果填进下表，写进 README。

| 场景 | 记录数 | 耗时 | 吞吐 |
|---|---|---|---|
| 顺序写 `-sync=true` | 20000 | | |
| 顺序写 `-sync=false` | 20000 | | |
| 随机读（全内存） | 20000 | | |

运行：

```powershell
.\kv.exe bench -n 20000 -sync=true
.\kv.exe bench -n 20000 -sync=false
```

可以观察到：`sync=true` 的吞吐通常比 `false` 低一到两个数量级，这就是 fsync 的代价。

## 面试要点

- 为什么 WAL 要 append-only？顺序写为什么快？
- WAL 和数据库 redo log 的区别？
- fsync 到底做了什么？和 write 的区别？
- 什么是 group commit？怎么实现？
- torn write（半条记录）怎么检测？检测到之后怎么处理？
- 为什么删除要写墓碑？
- 你的实现在数据量到 1TB 时会先崩在哪里？
- 一把大锁的瓶颈在哪？怎么优化？

## 下一步

- 第 6 周：MemTable 满 → flush 成 SSTable，读路径加 Bloom filter
- 第 7 周：Compaction、benchmark、README 补数据

---

*第 5 周版本 · 2026-12*
