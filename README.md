# batch56-go-app-filevault-09 / filevault_name_normalizer

模块路径：`gsb/batch56-go-app-filevault-09`
包名：`task`
实现文件：`filevault_name_normalizer.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-filevault-09` 导入实现）

## 题面

共享盘巡检时发现三个看起来完全一样的文件夹，名字只差大小写和全角半角：财务上传的 Report、运营上传的 report、供应商上传的 Ｒｅｐｏｒｔ，点进去却是三套不同内容，目录里还并排躺着带随机后缀的副本；再往前翻，改名之后的历史引用全部断掉，谁也说不清哪个才是原件。问题落在模块 gsb/batch56-go-app-filevault-09 的 filevault_name_normalizer.go，包名 task，核心类型 FilevaultNameNormalizer，负责按命名空间策略求文件名规范形、分配身份键、消解同名冲突与只改显示名的改名。

需要落实的公开入口：
NewFilevaultNameNormalizer(policies map[string]NamePolicy) (*FilevaultNameNormalizer, error)
Normalize(namespace, name string) (string, error)
ReserveName(namespace, name string, uploadSeq int64) (FileObject, error)
ResolveConflict(namespace, identityKey string) (ConflictReport, error)
Rename(objectID, display string) error
ListByKey(namespace, identityKey string) []FileObject
GetPolicy(namespace string) (NamePolicy, bool)
ExplainConflict(namespace, name string) (ConflictReport, bool)
ReleaseName(objectID string) error
IdentityKey(objectID string) (string, bool)
UpdatePolicy(namespace string, policy NamePolicy) error
Objects(namespace string) []FileObject

行为要求：
1. Normalize 按命名空间策略处理原始名：可配置去首尾空格、全角转半角与转小写，策略未开启的变换不得擅自执行；空名返回 ErrEmptyName，未知命名空间返回 ErrUnknownNamespace。
2. 身份键由命名空间与规范形共同决定，同一命名空间内规范形相同的名字得到同一个身份键，规范形不同则键不同；键必须稳定可复现，不得含随机量。
3. ReserveName 登记一次上传，序号必须为正；登记结果为占用状态，显示名取规范形，同一身份键在命名空间内只能有一个占用者。
4. 同键再次上传视为同名冲突：按上传序号决定保留者，序号最小者保持占用与原显示名，其余对象的显示名加上由身份键与序号生成的后缀，后缀对同一组输入必须确定。
5. ResolveConflict 对指定身份键重新核对保留者并返回报告，报告列出保留者、被改名对象与冲突原因；该键下只有一个对象时不算冲突。
6. Rename 只改显示名，不改身份键、不改上传序号；对不存在的对象改名返回 ErrObjectNotFound。
7. ListByKey 按身份键列出对象并按上传序号升序排列，改名后的对象仍挂在原身份键下。
8. 不同命名空间互不干扰，同名对象各自持有独立身份键，列表与冲突报告都只在本命名空间内计算。
9. ReleaseName 释放对象并交还名称，释放后同一身份键可由新的上传重新占用；重复释放返回 ErrObjectNotFound，被释放对象不再出现在任何列表里。
10. 规范形策略变更只影响之后的比较与登记，既有对象的身份键不重算、不回溯。
11. 单命名空间条目数受策略上限约束，达到上限后新登记返回 ErrDirFull，已在册对象不受影响。
12. 同键重复上传同样的内容时，生成的后缀与占用结果保持稳定，不因重复登记而漂移或产生第二条占用记录。

硬约束：同一命名空间的登记、冲突消解与释放必须串行，六个协程用不同序号登记同一个名字后只能有一个占用者，其余全部带确定性后缀且显示名互不重复；身份键与显示名分离，改名不得重建身份键，也不得断开按键的历史查询；条目上限是硬边界，超出即拒绝而不是覆盖旧对象。

同时交一份规范形、身份键与显示名三列的对照样张，以及一次同键并发登记后的冲突报告。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
