package task

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	impl "gsb/batch56-go-app-geo-03"
)

var reviewBaseAt = time.Date(2026, 12, 3, 10, 0, 0, 0, time.FixedZone("CST", 8*3600)).UnixMilli()

func reviewChenPoint(seq int64, region string) impl.OfflinePoint {
	trip := int((seq - 1) / 9)
	leg := int((seq - 1) % 9)
	return impl.OfflinePoint{
		Seq:    seq,
		Lat:    30.02 + float64(trip)*0.006 + math.Abs(float64(leg-4))*0.0015,
		Lng:    120.10 + float64(seq)*0.0012 + float64(trip)*0.002,
		At:     reviewBaseAt + (seq-1)*200_000,
		Region: region,
	}
}

func reviewRegion(seq int64) string {
	regions := map[int64]string{
		3: "城南南门围栏", 4: "城南南门围栏", 5: "城南南门围栏",
		8: "城南商圈围栏", 9: "城南商圈围栏",
		12: "城南南门围栏", 13: "城南南门围栏", 14: "城南南门围栏",
		17: "城南商圈围栏", 18: "城南商圈围栏", 19: "城南商圈围栏", 20: "城南商圈围栏",
		23: "城南南门围栏", 24: "城南南门围栏",
		27: "城南商圈围栏", 28: "城南商圈围栏",
		31: "城南南门围栏", 32: "城南南门围栏",
		35: "城南商圈围栏", 36: "城南商圈围栏",
	}
	return regions[seq]
}

func formatReviewAt(at int64) string {
	return time.UnixMilli(at).In(time.FixedZone("CST", 8*3600)).Format("15:04:05")
}

func TestZZReviewOldChenReplayTable(t *testing.T) {
	arrivalSequences := []int64{
		36, 35, 34, 33, 32, 31, 30, 29, 28, 27, 26, 25, 24, 23, 22, 21,
		17, 16, 15, 14, 13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1,
	}
	batch := make([]impl.OfflinePoint, 0, len(arrivalSequences)+1)
	for _, seq := range arrivalSequences {
		batch = append(batch, reviewChenPoint(seq, reviewRegion(seq)))
	}
	duplicate := reviewChenPoint(7, "错误围栏")
	duplicate.Lat = 999
	duplicate.At = reviewBaseAt + 999_999
	batch = append(batch, duplicate)

	r := impl.NewGeoOfflineTrackReorderer(3)
	bufferResult, err := r.BufferOffline("老陈", batch)
	if err != nil {
		t.Fatalf("initial BufferOffline failed: %v", err)
	}
	if bufferResult.Buffered != 33 || bufferResult.Duplicates != 1 || bufferResult.Rejected != 0 {
		t.Fatalf("initial buffer result = %+v, want 33 buffered, 1 duplicate", bufferResult)
	}

	firstFlush, err := r.FlushBuffer("老陈")
	if err != nil {
		t.Fatalf("first FlushBuffer failed: %v", err)
	}
	if firstFlush.Processed != 17 || firstFlush.Held != 16 || firstFlush.Inferred != 0 {
		t.Fatalf("first flush = %+v, want 17 processed and 16 held", firstFlush)
	}
	gap, err := r.DetectGap("老陈")
	if err != nil {
		t.Fatalf("DetectGap failed: %v", err)
	}
	if gap.FromSeq != 18 || gap.ToSeq != 20 || gap.Missing != 3 || gap.State != impl.GapWaiting {
		t.Fatalf("gap = %+v, want 18..20 missing 3 waiting", gap)
	}

	fillBatch := []impl.OfflinePoint{
		reviewChenPoint(20, reviewRegion(20)),
		reviewChenPoint(18, reviewRegion(18)),
		reviewChenPoint(19, reviewRegion(19)),
	}
	fillResult, err := r.BufferOffline("老陈", fillBatch)
	if err != nil {
		t.Fatalf("fill BufferOffline failed: %v", err)
	}
	if fillResult.Buffered != 3 {
		t.Fatalf("fill result = %+v, want 3 buffered", fillResult)
	}
	secondFlush, err := r.FlushBuffer("老陈")
	if err != nil {
		t.Fatalf("second FlushBuffer failed: %v", err)
	}
	if secondFlush.Processed != 19 || secondFlush.Held != 0 || secondFlush.Inferred != 0 {
		t.Fatalf("second flush = %+v, want 19 processed and no inference", secondFlush)
	}
	explained, err := r.ExplainGap("老陈")
	if err != nil || explained.State != impl.GapFilled {
		t.Fatalf("explain = %+v err=%v, want filled", explained, err)
	}

	track, err := r.GetTrack("老陈")
	if err != nil {
		t.Fatalf("GetTrack failed: %v", err)
	}
	if len(track.Points) != 36 {
		t.Fatalf("track points = %d, want 36", len(track.Points))
	}
	for index, point := range track.Points {
		if point.Seq != int64(index+1) || point.Inferred {
			t.Fatalf("track[%d] = %+v, want measured seq %d", index, point, index+1)
		}
	}
	events := r.Events("老陈")
	if len(events) != 15 {
		t.Fatalf("event count = %d, want 15: %+v", len(events), events)
	}
	if got := r.StaySeconds("老陈"); got != 7000 {
		t.Fatalf("StaySeconds = %d, want 7000", got)
	}

	pointsBySeq := make(map[int64]impl.OfflinePoint, len(track.Points))
	for _, point := range track.Points {
		pointsBySeq[point.Seq] = point
	}

	var report strings.Builder
	report.WriteString("\n================ 老陈离线补传复盘表（按设备序号重排） ================\n")
	fmt.Fprintf(&report, "首批到达 %d 点（含 1 条 seq=7 重复上传）；缓冲结果 Buffered=%d Duplicates=%d Rejected=%d\n",
		len(batch), bufferResult.Buffered, bufferResult.Duplicates, bufferResult.Rejected)
	fmt.Fprintf(&report, "首次落盘：Processed=%d Inferred=%d Held=%d；缺口判定：%s seq=%d..%d Missing=%d\n",
		firstFlush.Processed, firstFlush.Inferred, firstFlush.Held, gap.State, gap.FromSeq, gap.ToSeq, gap.Missing)
	fmt.Fprintf(&report, "补传 18/19/20（到达顺序 20→18→19）后二次落盘：Processed=%d Inferred=%d Held=%d；ExplainGap=%s\n",
		secondFlush.Processed, secondFlush.Inferred, secondFlush.Held, explained.State)
	fmt.Fprintf(&report, "停留秒数：%d 秒（首末点时间差 %dms / 1000）\n", r.StaySeconds("老陈"), track.Points[len(track.Points)-1].At-track.Points[0].At)

	report.WriteString("\n-- 分段表（老陈主链路：缺口在窗口内补齐，全部为实测点） --\n")
	report.WriteString("段号 | 类型 | 起始序号 | 结束序号 | 点数\n")
	for index, segment := range track.Segments {
		fmt.Fprintf(&report, "%d | %s | %d | %d | %d\n", index+1, segment.Kind, segment.FromSeq, segment.ToSeq, segment.Points)
	}

	report.WriteString("\n-- 每次围栏进出依据（Events 仅使用实测点；同序号可同时有 Leave 与 Enter） --\n")
	report.WriteString("行 | 序号 | 事件 | 围栏 | 依据点位(纬度,经度,时间) | 判定依据\n")
	previousRegion := ""
	eventRow := 0
	for _, point := range track.Points {
		if point.Region == previousRegion {
			continue
		}
		if previousRegion != "" {
			eventRow++
			fmt.Fprintf(&report, "%d | %d | %s | %s | (%.6f, %.6f, %s) | 当前实测点 seq=%d 的区域为 %q，相对上一围栏 %q 发生离开\n",
				eventRow, point.Seq, impl.EventLeave, previousRegion, point.Lat, point.Lng, formatReviewAt(point.At), point.Seq, point.Region, previousRegion)
		}
		if point.Region != "" {
			eventRow++
			fmt.Fprintf(&report, "%d | %d | %s | %s | (%.6f, %.6f, %s) | 当前实测点 seq=%d 位于围栏 %q，相对上一区域 %q 发生进入\n",
				eventRow, point.Seq, impl.EventEnter, point.Region, point.Lat, point.Lng, formatReviewAt(point.At), point.Seq, point.Region, previousRegion)
		}
		previousRegion = point.Region
	}
	if eventRow != len(events) {
		t.Fatalf("printed event rows=%d but Events=%d", eventRow, len(events))
	}

	inferR := impl.NewGeoOfflineTrackReorderer(2)
	inferStart := impl.OfflinePoint{Seq: 1, Lat: 0, Lng: 1, At: reviewBaseAt, Region: "城南南门围栏"}
	inferEnd := impl.OfflinePoint{Seq: 6, Lat: 10, Lng: 6, At: reviewBaseAt + 10_000, Region: "城南商圈围栏"}
	if _, err := inferR.BufferOffline("老陈-超窗插值样例", []impl.OfflinePoint{inferStart, inferEnd}); err != nil {
		t.Fatal(err)
	}
	inferFlush, err := inferR.FlushBuffer("老陈-超窗插值样例")
	if err != nil {
		t.Fatal(err)
	}
	inferTrack, err := inferR.GetTrack("老陈-超窗插值样例")
	if err != nil {
		t.Fatal(err)
	}
	inferExplain, err := inferR.ExplainGap("老陈-超窗插值样例")
	if err != nil {
		t.Fatal(err)
	}
	if inferFlush.Processed != 2 || inferFlush.Inferred != 4 {
		t.Fatalf("inference flush=%+v", inferFlush)
	}

	report.WriteString("\n-- 推断段覆盖区间（缺失数超过窗口 2，线性插值 seq=2..5） --\n")
	report.WriteString("设备 | 段号 | 类型 | 起始序号 | 结束序号 | 点数\n")
	for index, segment := range inferTrack.Segments {
		fmt.Fprintf(&report, "%s | %d | %s | %d | %d | %d\n", inferTrack.DeviceID, index+1, segment.Kind, segment.FromSeq, segment.ToSeq, segment.Points)
	}
	report.WriteString("\n推断点明细（只补序列与停留时间，不生成围栏事件）：\n")
	report.WriteString("序号 | 纬度 | 经度 | 时间 | 标记\n")
	for _, point := range inferTrack.Points {
		if point.Inferred {
			fmt.Fprintf(&report, "%d | %.6f | %.6f | %s | inferred\n", point.Seq, point.Lat, point.Lng, formatReviewAt(point.At))
		}
	}
	report.WriteString(fmt.Sprintf("ExplainGap: state=%s Missing=%d Detail=%s\n", inferExplain.State, inferExplain.Missing, inferExplain.Detail))
	report.WriteString(fmt.Sprintf("Events=%+v\n", inferR.Events("老陈-超窗插值样例")))

	switchR := impl.NewGeoOfflineTrackReorderer(5)
	if _, err := switchR.BufferOffline("老陈-换机", []impl.OfflinePoint{
		reviewChenPoint(1, "旧设备围栏"), reviewChenPoint(2, "旧设备围栏"), reviewChenPoint(3, "旧设备围栏"), reviewChenPoint(4, "旧设备围栏"),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := switchR.FlushBuffer("老陈-换机"); err != nil {
		t.Fatal(err)
	}
	if _, err := switchR.BeginDeviceGeneration("老陈-换机"); err != nil {
		t.Fatal(err)
	}
	if _, err := switchR.BufferOffline("老陈-换机", []impl.OfflinePoint{
		reviewChenPoint(1, "新设备围栏"), reviewChenPoint(2, "新设备围栏"), reviewChenPoint(3, "新设备围栏"),
	}); err != nil {
		t.Fatal(err)
	}
	switchFlush, err := switchR.FlushBuffer("老陈-换机")
	if err != nil || switchFlush.Processed != 3 {
		t.Fatalf("switch flush=%+v err=%v", switchFlush, err)
	}
	switchTrack, err := switchR.GetTrack("老陈-换机")
	if err != nil {
		t.Fatal(err)
	}
	report.WriteString("\n-- 换机登记顺序拼接（新旧本地序号都从 1 开始，不判重复/倒序） --\n")
	report.WriteString("拼接位置 | 设备代际段 | 序号 | 区域\n")
	for index, point := range switchTrack.Points {
		generation := "旧设备段"
		if index >= 4 {
			generation = "新设备段"
		}
		fmt.Fprintf(&report, "%d | %s | %d | %s\n", index+1, generation, point.Seq, point.Region)
	}

	t.Log(report.String())
}
