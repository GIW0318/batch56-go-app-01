# FilevaultNameNormalizer 对照样张与并发冲突报告

本报告由 `go run ./cmd/filevaultreport` 调用模块公开 API 实际生成。

策略：命名空间 `finance`，`TrimSpaces=true`、`FoldWidth=true`、`Lowercase=true`、`MaxObjects=100`。

## 一、规范形、身份键与显示名对照样张

财务上传的 `Report`、运营上传的 `report`、供应商上传的 `Ｒｅｐｏｒｔ` 在该策略下规范形完全相同，因此落到同一个稳定身份键；序号最小的上传保持占用与规范显示名，其余上传获得由身份键与序号确定的后缀显示名。

| 原始名 | 规范形 | 身份键 | 显示名 |
| --- | --- | --- | --- |
| `Report` | `report` | `key-ff153e03d117b3be8d5c9b973d3875ed57b41e3850e306a4cb45114cdd86ac29` | `report` |
| `report` | `report` | `key-ff153e03d117b3be8d5c9b973d3875ed57b41e3850e306a4cb45114cdd86ac29` | `report~c574d9cb9c96~2` |
| `Ｒｅｐｏｒｔ` | `report` | `key-ff153e03d117b3be8d5c9b973d3875ed57b41e3850e306a4cb45114cdd86ac29` | `report~6195472cc0e4~3` |

## 二、六协程同键并发登记后的冲突报告

六个协程通过启动栅栏同时以序号 `1..6` 登记 `Ｒｅｐｏｒｔ`，全部调用成功；串行化临界区保证只有序号 `1` 的对象成为占用者，其余五个对象带确定性后缀且显示名互不重复。

```text
Namespace: finance
IdentityKey: key-ff153e03d117b3be8d5c9b973d3875ed57b41e3850e306a4cb45114cdd86ac29
KeeperID: obj-2
RenamedIDs: [obj-3 obj-4 obj-5 obj-6 obj-1]
Reason: multiple uploads share one identity key; the lowest upload sequence keeps the name and all other uploads receive deterministic display-name suffixes
```

| 上传序号 | 对象 ID | 规范形 | 显示名 | 状态 |
| --- | --- | --- | --- | --- |
| 1 | `obj-2` | `report` | `report` | `occupied` |
| 2 | `obj-3` | `report` | `report~c574d9cb9c96~2` | `renamed` |
| 3 | `obj-4` | `report` | `report~6195472cc0e4~3` | `renamed` |
| 4 | `obj-5` | `report` | `report~bdb4b0ede56a~4` | `renamed` |
| 5 | `obj-6` | `report` | `report~fef2e1eacb39~5` | `renamed` |
| 6 | `obj-1` | `report` | `report~eb37ff4e76c7~6` | `renamed` |

对象 ID 随协程实际获得锁的顺序变化；身份键、保留序号为 `1` 的对象以及每个冲突后缀不受调度顺序影响。重复登记同一 `(命名空间, 身份键, 序号)` 会返回同一条记录，后缀与占用结果不漂移。

## 复现方式

```bash
cd <module-root>
go run ./cmd/filevaultreport
go test ./... -count=1
go test ./... -race -count=1
```

身份键为 `key-` + SHA-256(`namespace + NUL + 规范形`) 的十六进制；冲突后缀为规范显示名中的 `~<SHA-256(身份键 + NUL + 序号) 前 12 位>~<序号>`，同一组输入永远得到相同的键与后缀；对象 ID 仅随锁获取顺序变化。
