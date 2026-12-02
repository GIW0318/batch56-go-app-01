# batch56-go-app-filevault-08 / filevault_block_sweeper

模块路径：`gsb/batch56-go-app-filevault-08`
包名：`task`
实现文件：`filevault_block_sweeper.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-filevault-08` 导入实现）

## 题面

磁盘告警连续三天飘红，运维按文件元数据清出一批没人认领的块，删完第二天客服就炸了：三位用户昨夜传到一半的大文件打不开，一份刚恢复的版本引用指向已经释放的空间；同一块被文件和版本各引用一次，清理脚本却把它标记了两遍、提前放进了待删清单。更麻烦的是，清扫期间有用户重新上传同一块，提交被静默写进刚释放的空间，第二天读出来是空的；值班员把三天的告警并排看，才发现清理从未把进行中的上传算进保留范围。范围是模块 gsb/batch56-go-app-filevault-08 的 filevault_block_sweeper.go，包名 task，类型 FilevaultBlockSweeper，负责块登记、三类根标记、清扫代际与清扫期间的提交。

公开入口：
NewFilevaultBlockSweeper(policy SweepPolicy) *FilevaultBlockSweeper
RegisterBlock(blockID string, size int64) (Block, error)
PutFile(fileID string, blockIDs []string) error
MapVersion(versionID string, blockIDs []string) error
StartSession(sessionID string, blockIDs []string) error
MarkRoots() (MarkReport, error)
BeginSweep() (int, error)
Sweep(limit int) (SweepReport, error)
SubmitDuringSweep(blockID string, epoch int) (bool, error)
ExplainBlock(blockID string) (BlockExplanation, error)

要落地的行为：
1. 块标识非空、大小不为负，重复登记返回 ErrBlockExists，非法返回 ErrInvalidBlock；未被引用的块可以登记，但不能因为登记就被当成根。
2. 标记从文件元数据、版本映射、进行中上传会话三类根出发；会话未结束前其块一律算根，会话结束后其块若仍被文件或版本引用则照旧保留。
3. 同一块被多个对象引用只标记一次，标记报告给唯一块数与字节数，不按引用次数累加；ExplainBlock 给出保留原因与所属根。
4. 只有未被标记的块进入清扫；清扫开始记录并递增代际，按标识升序分批释放，ListOrphans 只列存活且未标记的块。
5. 单轮释放块数受策略硬顶，非正数或超过上限返回 ErrInvalidLimit；一轮没清完的块留到下一轮，清扫开始后新登记的块不在本轮候选里。
6. 同一代际重复清扫不重复释放，已释放块只计一次空间；清扫报告给出本轮释放量、剩余数与是否已清空。
7. 清扫期间提交的块若已在本代际被清扫，返回 ErrBlockSwept 并要求重传；重传成功后同一代际的提交被接受，不得静默写进已释放空间。
8. 中止清扫只结束当前轮次，之后清扫返回 ErrSweepNotActive，不释放本轮已判定但尚未处理的块；重新开始必须重新标记并进入新代际。
9. 引用校验列出文件引用了但已不存在或已清扫的块；代际只增不减，旧代际的提交不能复活已释放的块，已清扫的块也不能被新的版本映射直接引用。
10. 同一块被多个对象引用时只标记一次、只释放一次；清扫结果按代际幂等，重复清扫同一代际不产生第二份释放记录。

硬约束：清扫按代际幂等，同代际不重复释放；清扫期间的提交按代际裁决，已被清扫的块必须重传，不得写进已释放空间；单轮块数受硬顶；标记必须纳入进行中会话，不能只按文件元数据。

把误删的块逐块列成三列：来源根、标记次数、清扫代际；再取同一代际跑第二遍清扫，把两次释放量并排贴出来，重传成功的记录附在后面。go test ./... 的输出放在最后，实现只用标准库。

## 运行方式

```bash
go test ./...
```

也可在包目录执行 `go build ./...`、`go vet ./...`、`gofmt -l .` 做静态核对。
