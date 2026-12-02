// Command filevaultreport replays the filevault name-normalizer incident
// through the public API and prints the two deliverables requested by the
// task:
//
//  1. a three-column specimen of canonical form / identity key / display
//     name for the three look-alike folder names (Report / report /
//     Ｒｅｐｏｒｔ) under one finance namespace policy;
//  2. the ConflictReport produced after six goroutines reserve the same key
//     with upload sequences 1..6 concurrently.
//
// It only uses the Go standard library plus the task module itself. The hash
// values are deterministic; object IDs depend on lock acquisition order.
package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"

	fv "gsb/batch56-go-app-filevault-09"
)

const concurrentWorkers = 6

func financePolicy() fv.NamePolicy {
	return fv.NamePolicy{TrimSpaces: true, FoldWidth: true, Lowercase: true, MaxObjects: 100}
}

func mustNormalizer() *fv.FilevaultNameNormalizer {
	normalizer, err := fv.NewFilevaultNameNormalizer(map[string]fv.NamePolicy{
		"finance": financePolicy(),
	})
	if err != nil {
		panic(err)
	}
	return normalizer
}

func main() {
	var out strings.Builder

	out.WriteString("# FilevaultNameNormalizer 对照样张与并发冲突报告\n\n")
	out.WriteString("本报告由 `go run ./cmd/filevaultreport` 调用模块公开 API 实际生成。\n\n")
	out.WriteString("策略：命名空间 `finance`，`TrimSpaces=true`、`FoldWidth=true`、`Lowercase=true`、`MaxObjects=100`。\n\n")

	key := renderSpecimen(&out)
	renderConcurrentConflict(&out, key)

	out.WriteString("## 复现方式\n\n")
	out.WriteString("```bash\n")
	out.WriteString("cd <module-root>\n")
	out.WriteString("go run ./cmd/filevaultreport\n")
	out.WriteString("go test ./... -count=1\n")
	out.WriteString("go test ./... -race -count=1\n")
	out.WriteString("```\n\n")
	out.WriteString("身份键为 `key-` + SHA-256(`namespace + NUL + 规范形`) 的十六进制；")
	out.WriteString("冲突后缀为规范显示名中的 `~<SHA-256(身份键 + NUL + 序号) 前 12 位>~<序号>`，")
	out.WriteString("同一组输入永远得到相同的键与后缀；对象 ID 仅随锁获取顺序变化。\n")

	if _, err := fmt.Fprint(os.Stdout, out.String()); err != nil {
		panic(err)
	}
}

// renderSpecimen builds the sequential three-name comparison and returns the
// shared identity key.
func renderSpecimen(out *strings.Builder) string {
	normalizer := mustNormalizer()
	rawNames := []string{"Report", "report", "Ｒｅｐｏｒｔ"}
	seqs := []int64{1, 2, 3}

	reserved := make([]fv.FileObject, 0, len(rawNames))
	for index, raw := range rawNames {
		object, err := normalizer.ReserveName("finance", raw, seqs[index])
		if err != nil {
			panic(err)
		}
		reserved = append(reserved, object)
	}
	key := reserved[0].IdentityKey

	out.WriteString("## 一、规范形、身份键与显示名对照样张\n\n")
	out.WriteString("财务上传的 `Report`、运营上传的 `report`、供应商上传的 `Ｒｅｐｏｒｔ` " +
		"在该策略下规范形完全相同，因此落到同一个稳定身份键；序号最小的上传保持占用与规范显示名，" +
		"其余上传获得由身份键与序号确定的后缀显示名。\n\n")
	out.WriteString("| 原始名 | 规范形 | 身份键 | 显示名 |\n")
	out.WriteString("| --- | --- | --- | --- |\n")
	for index, raw := range rawNames {
		object := reserved[index]
		fmt.Fprintf(out, "| `%s` | `%s` | `%s` | `%s` |\n",
			raw, object.BaseName, object.IdentityKey, object.DisplayName)
	}
	out.WriteString("\n")

	return key
}

// renderConcurrentConflict runs six goroutines against one key with sequences
// 1..6 and prints the ResolveConflict report plus the per-sequence table.
func renderConcurrentConflict(out *strings.Builder, _ string) {
	normalizer := mustNormalizer()

	start := make(chan struct{})
	var wg sync.WaitGroup
	for seq := int64(1); seq <= concurrentWorkers; seq++ {
		wg.Add(1)
		go func(uploadSeq int64) {
			defer wg.Done()
			<-start
			if _, err := normalizer.ReserveName("finance", "Ｒｅｐｏｒｔ", uploadSeq); err != nil {
				panic(err)
			}
		}(seq)
	}
	close(start)
	wg.Wait()

	objects := normalizer.Objects("finance")
	sort.Slice(objects, func(i, j int) bool {
		return objects[i].UploadSeq < objects[j].UploadSeq
	})
	if len(objects) != concurrentWorkers {
		panic(fmt.Sprintf("concurrent object count = %d, want %d", len(objects), concurrentWorkers))
	}
	key := objects[0].IdentityKey
	for _, object := range objects {
		if object.IdentityKey != key {
			panic("concurrent reservations produced different identity keys")
		}
	}

	report, err := normalizer.ResolveConflict("finance", key)
	if err != nil {
		panic(err)
	}

	occupied := 0
	displayNames := make(map[string]struct{}, len(objects))
	for _, object := range objects {
		displayNames[object.DisplayName] = struct{}{}
		if object.State == fv.NameStateOccupied {
			occupied++
		}
	}
	if occupied != 1 || len(displayNames) != concurrentWorkers {
		panic(fmt.Sprintf("concurrent resolution invalid: occupied=%d distinctDisplay=%d", occupied, len(displayNames)))
	}

	out.WriteString("## 二、六协程同键并发登记后的冲突报告\n\n")
	out.WriteString("六个协程通过启动栅栏同时以序号 `1..6` 登记 `Ｒｅｐｏｒｔ`，" +
		"全部调用成功；串行化临界区保证只有序号 `1` 的对象成为占用者，其余五个对象带确定性后缀且显示名互不重复。\n\n")
	out.WriteString("```text\n")
	fmt.Fprintf(out, "Namespace: %s\n", report.Namespace)
	fmt.Fprintf(out, "IdentityKey: %s\n", report.IdentityKey)
	fmt.Fprintf(out, "KeeperID: %s\n", report.KeeperID)
	renamed := make([]string, 0, len(report.RenamedIDs))
	for _, id := range report.RenamedIDs {
		renamed = append(renamed, id)
	}
	fmt.Fprintf(out, "RenamedIDs: [%s]\n", strings.Join(renamed, " "))
	fmt.Fprintf(out, "Reason: %s\n", report.Reason)
	out.WriteString("```\n\n")

	out.WriteString("| 上传序号 | 对象 ID | 规范形 | 显示名 | 状态 |\n")
	out.WriteString("| --- | --- | --- | --- | --- |\n")
	for _, object := range objects {
		fmt.Fprintf(out, "| %d | `%s` | `%s` | `%s` | `%s` |\n",
			object.UploadSeq, object.ID, object.BaseName, object.DisplayName, object.State)
	}
	out.WriteString("\n")
	out.WriteString("对象 ID 随协程实际获得锁的顺序变化；身份键、保留序号为 `1` 的对象以及每个冲突后缀不受调度顺序影响。" +
		"重复登记同一 `(命名空间, 身份键, 序号)` 会返回同一条记录，后缀与占用结果不漂移。\n\n")
}
