package task

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"sort"
	"strconv"
	"sync"
)

var (
	ErrInvalidShard          = errors.New("invalid shard")
	ErrShardExists           = errors.New("shard already exists")
	ErrUnknownShard          = errors.New("unknown shard")
	ErrInvalidEntry          = errors.New("invalid audit entry")
	ErrInvalidRange          = errors.New("invalid range")
	ErrSegmentOverlap        = errors.New("segment overlaps a sealed segment")
	ErrSegmentNotSealed      = errors.New("segment is not sealed")
	ErrSegmentDigestMismatch = errors.New("segment digest mismatch")
	ErrDuplicateSegment      = errors.New("duplicate segment reference")
	ErrMergeTooLarge         = errors.New("merge exceeds its limit")
	ErrResultNotFound        = errors.New("merge result not found")
)

// AuditEntry is one chained audit record inside a shard.
type AuditEntry struct {
	ShardID   string
	Seq       int
	IngestSeq int
	Subject   string
	Payload   string
	Timestamp int64
	Digest    string
}

// Segment is one sealed, contiguous range of a shard chain.
type Segment struct {
	ShardID    string
	FromSeq    int
	ToSeq      int
	Count      int
	HeadDigest string
	TailDigest string
	SegmentID  string
	Sealed     bool
}

// SegmentRef is a merge request reference to a sealed segment.
type SegmentRef struct {
	ShardID    string
	FromSeq    int
	ToSeq      int
	HeadDigest string
	TailDigest string
}

// Gap is one uncovered region of a merge result.
type Gap struct {
	Kind       string
	ShardID    string
	FromIngest int
	ToIngest   int
}

// MergeRequest declares the target ingest range and the provided segments.
type MergeRequest struct {
	FromIngest int
	ToIngest   int
	Segments   []SegmentRef
}

// MergeResult is one read-only merge result.
type MergeResult struct {
	ResultID   string
	Complete   bool
	Entries    []AuditEntry
	Gaps       []Gap
	Segments   []string
	FromIngest int
	ToIngest   int
}

// ShardInfo is a read-only shard summary.
type ShardInfo struct {
	ShardID  string
	Entries  int
	Segments int
	FirstSeq int
	LastSeq  int
}

// SeqRange is a sealed sequence interval of one shard.
type SeqRange struct {
	FromSeq int
	ToSeq   int
}

// OrderReport explains how a merge result was ordered.
type OrderReport struct {
	Strategy    string
	EntryCount  int
	FirstIngest int
	LastIngest  int
	CrossShard  bool
}

// MergePolicy bounds one merge request. A non-positive limit means unlimited.
type MergePolicy struct {
	MaxSegmentsPerMerge int
	MaxEntriesPerMerge  int
}

// Gap kinds reported by a merge.
const (
	GapMissingShard   = "missing_shard"
	GapMissingSegment = "missing_segment"
)

// OrderStrategyIngestSequence is the only ordering strategy: global ingest
// sequence decides order, never shard id or timestamp.
const OrderStrategyIngestSequence = "ingest_sequence"

type shardState struct {
	entries  []AuditEntry
	segments map[[2]int]Segment
}

// AuditShardMerger owns shard chains, sealed segments and merge results.
//
// All state is guarded by mu. Every returned slice is an independent copy so
// callers can never mutate stored results through the values they receive.
type AuditShardMerger struct {
	mu         sync.Mutex
	policy     MergePolicy
	shards     map[string]*shardState
	chain      []AuditEntry
	nextIngest int
	results    map[string]MergeResult
}

// NewAuditShardMerger builds an empty merger with the given policy.
func NewAuditShardMerger(policy MergePolicy) *AuditShardMerger {
	return &AuditShardMerger{
		policy:  policy,
		shards:  make(map[string]*shardState),
		results: make(map[string]MergeResult),
	}
}

// RegisterShard registers one audit shard.
func (m *AuditShardMerger) RegisterShard(shardID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if shardID == "" {
		return ErrInvalidShard
	}
	if _, exists := m.shards[shardID]; exists {
		return ErrShardExists
	}
	m.shards[shardID] = &shardState{segments: make(map[[2]int]Segment)}
	return nil
}

// AppendEntry appends one audit entry to a shard chain. The shard-local Seq
// grows within the shard while IngestSeq is the monotonic global chain
// position shared by every shard. The digest is a deterministic content hash.
func (m *AuditShardMerger) AppendEntry(shardID, subject, payload string, timestamp int64) (AuditEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	shard, ok := m.shards[shardID]
	if !ok {
		return AuditEntry{}, ErrUnknownShard
	}
	if subject == "" {
		return AuditEntry{}, ErrInvalidEntry
	}

	m.nextIngest++
	entry := AuditEntry{
		ShardID:   shardID,
		Seq:       len(shard.entries) + 1,
		IngestSeq: m.nextIngest,
		Subject:   subject,
		Payload:   payload,
		Timestamp: timestamp,
	}
	entry.Digest = digestOfEntry(entry)

	shard.entries = append(shard.entries, entry)
	m.chain = append(m.chain, entry)
	return entry, nil
}

// SealSegment seals a contiguous range of one shard chain. Sealing the same
// interval again returns the original segment; any other overlap is rejected.
func (m *AuditShardMerger) SealSegment(shardID string, fromSeq, toSeq int) (Segment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	shard, ok := m.shards[shardID]
	if !ok {
		return Segment{}, ErrUnknownShard
	}
	if fromSeq < 1 || toSeq < fromSeq || toSeq > len(shard.entries) {
		return Segment{}, ErrInvalidRange
	}

	key := [2]int{fromSeq, toSeq}
	if existing, ok := shard.segments[key]; ok {
		return existing, nil
	}
	for _, sealed := range shard.segments {
		if fromSeq <= sealed.ToSeq && toSeq >= sealed.FromSeq {
			return Segment{}, ErrSegmentOverlap
		}
	}

	segment := Segment{
		ShardID:    shardID,
		FromSeq:    fromSeq,
		ToSeq:      toSeq,
		Count:      toSeq - fromSeq + 1,
		HeadDigest: shard.entries[fromSeq-1].Digest,
		TailDigest: shard.entries[toSeq-1].Digest,
		Sealed:     true,
	}
	segment.SegmentID = segmentIDOf(segment)
	shard.segments[key] = segment
	return segment, nil
}

// ListShards lists shard summaries ordered by shard id.
func (m *AuditShardMerger) ListShards() []ShardInfo {
	m.mu.Lock()
	defer m.mu.Unlock()

	ids := make([]string, 0, len(m.shards))
	for shardID := range m.shards {
		ids = append(ids, shardID)
	}
	sort.Strings(ids)

	infos := make([]ShardInfo, 0, len(ids))
	for _, shardID := range ids {
		shard := m.shards[shardID]
		info := ShardInfo{
			ShardID:  shardID,
			Entries:  len(shard.entries),
			Segments: len(shard.segments),
		}
		if len(shard.entries) > 0 {
			info.FirstSeq = 1
			info.LastSeq = len(shard.entries)
		}
		infos = append(infos, info)
	}
	return infos
}

// GetCoverage returns the sealed sequence ranges of one shard. Adjacent
// sealed ranges are merged into one interval; ranges with a break stay split.
func (m *AuditShardMerger) GetCoverage(shardID string) ([]SeqRange, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	shard, ok := m.shards[shardID]
	if !ok {
		return nil, ErrUnknownShard
	}

	ranges := make([]SeqRange, 0, len(shard.segments))
	for _, segment := range shard.segments {
		ranges = append(ranges, SeqRange{FromSeq: segment.FromSeq, ToSeq: segment.ToSeq})
	}
	sort.Slice(ranges, func(i, j int) bool {
		return ranges[i].FromSeq < ranges[j].FromSeq
	})

	merged := make([]SeqRange, 0, len(ranges))
	for _, current := range ranges {
		if len(merged) == 0 || current.FromSeq > merged[len(merged)-1].ToSeq+1 {
			merged = append(merged, current)
			continue
		}
		if current.ToSeq > merged[len(merged)-1].ToSeq {
			merged[len(merged)-1].ToSeq = current.ToSeq
		}
	}
	return merged, nil
}

// Merge validates every referenced sealed segment, merges the covered entries
// in global ingest order and explicitly lists every gap inside the declared
// target range. The merge is atomic: any validation or limit error returns
// before any result is stored. The same segment set always yields the same
// content-addressed result id, independent of request segment order.
func (m *AuditShardMerger) Merge(req MergeRequest) (MergeResult, error) {
	return m.merge(req)
}

// ReplayMerge replays a merge request. It is idempotent with Merge: the same
// target interval and segment set return the stored result, so gap lists can
// never drift between replays.
func (m *AuditShardMerger) ReplayMerge(req MergeRequest) (MergeResult, error) {
	return m.merge(req)
}

type resolvedRef struct {
	ref     SegmentRef
	segment Segment
}

func (m *AuditShardMerger) merge(req MergeRequest) (MergeResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if req.FromIngest < 1 || req.ToIngest < req.FromIngest {
		return MergeResult{}, ErrInvalidRange
	}

	resolved := make([]resolvedRef, 0, len(req.Segments))
	seenKeys := make(map[string]bool, len(req.Segments))
	for _, ref := range req.Segments {
		key := ref.ShardID + "\x00" + strconv.Itoa(ref.FromSeq) + "\x00" + strconv.Itoa(ref.ToSeq)
		if seenKeys[key] {
			return MergeResult{}, ErrDuplicateSegment
		}
		seenKeys[key] = true

		shard, ok := m.shards[ref.ShardID]
		if !ok {
			return MergeResult{}, ErrUnknownShard
		}
		segment, ok := shard.segments[[2]int{ref.FromSeq, ref.ToSeq}]
		if !ok {
			return MergeResult{}, ErrSegmentNotSealed
		}
		if ref.HeadDigest != segment.HeadDigest || ref.TailDigest != segment.TailDigest {
			return MergeResult{}, ErrSegmentDigestMismatch
		}
		resolved = append(resolved, resolvedRef{ref: ref, segment: segment})
	}

	if m.policy.MaxSegmentsPerMerge > 0 && len(req.Segments) > m.policy.MaxSegmentsPerMerge {
		return MergeResult{}, ErrMergeTooLarge
	}
	entryTotal := 0
	for _, item := range resolved {
		entryTotal += item.segment.Count
	}
	if m.policy.MaxEntriesPerMerge > 0 && entryTotal > m.policy.MaxEntriesPerMerge {
		return MergeResult{}, ErrMergeTooLarge
	}

	fingerprints := make([]string, 0, len(resolved))
	for _, item := range resolved {
		fingerprints = append(fingerprints, refFingerprint(item.ref))
	}
	sort.Strings(fingerprints)
	idMaterial := append(
		[]string{"merge-result", strconv.Itoa(req.FromIngest), strconv.Itoa(req.ToIngest)},
		fingerprints...,
	)
	resultID := "res-" + hashParts(idMaterial...)[:32]

	if existing, ok := m.results[resultID]; ok {
		return cloneResult(existing), nil
	}

	coveredIngest := make(map[int]bool)
	entries := make([]AuditEntry, 0, entryTotal)
	segmentIDs := make([]string, 0, len(resolved))
	referencedShards := make(map[string]bool)
	for _, item := range resolved {
		segmentIDs = append(segmentIDs, item.segment.SegmentID)
		referencedShards[item.ref.ShardID] = true

		shard := m.shards[item.segment.ShardID]
		for seq := item.segment.FromSeq; seq <= item.segment.ToSeq; seq++ {
			entry := shard.entries[seq-1]
			if coveredIngest[entry.IngestSeq] {
				continue
			}
			coveredIngest[entry.IngestSeq] = true
			entries = append(entries, entry)
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].IngestSeq < entries[j].IngestSeq
	})

	gaps := m.buildGaps(req, coveredIngest, referencedShards)

	result := MergeResult{
		ResultID:   resultID,
		Complete:   len(gaps) == 0,
		Entries:    entries,
		Gaps:       gaps,
		Segments:   segmentIDs,
		FromIngest: req.FromIngest,
		ToIngest:   req.ToIngest,
	}
	m.results[resultID] = cloneResult(result)
	return cloneResult(result), nil
}

// buildGaps walks the declared target in global ingest coordinates and groups
// consecutive uncovered positions into runs. A run whose owning shard has no
// referenced segment at all is a missing_shard; any other hole is a
// missing_segment inside a shard that did contribute segments.
func (m *AuditShardMerger) buildGaps(req MergeRequest, coveredIngest map[int]bool, referencedShards map[string]bool) []Gap {
	gaps := make([]Gap, 0)

	runStart := 0
	runEnd := 0
	runKind := ""
	runShard := ""

	flush := func() {
		if runStart == 0 {
			return
		}
		gaps = append(gaps, Gap{
			Kind:       runKind,
			ShardID:    runShard,
			FromIngest: runStart,
			ToIngest:   runEnd,
		})
		runStart = 0
	}

	for ingest := req.FromIngest; ingest <= req.ToIngest; ingest++ {
		if coveredIngest[ingest] {
			flush()
			continue
		}

		kind := GapMissingSegment
		shardID := ""
		if ingest >= 1 && ingest <= len(m.chain) {
			owner := m.chain[ingest-1]
			shardID = owner.ShardID
			if !referencedShards[shardID] {
				kind = GapMissingShard
			}
		}

		if runStart == 0 {
			runStart = ingest
			runEnd = ingest
			runKind = kind
			runShard = shardID
			continue
		}
		if kind == runKind && shardID == runShard && ingest == runEnd+1 {
			runEnd = ingest
			continue
		}
		flush()
		runStart = ingest
		runEnd = ingest
		runKind = kind
		runShard = shardID
	}
	flush()
	return gaps
}

// ListGaps lists the gaps stored in one merge result as an independent copy.
func (m *AuditShardMerger) ListGaps(resultID string) ([]Gap, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	result, ok := m.results[resultID]
	if !ok {
		return nil, ErrResultNotFound
	}
	return cloneGaps(result.Gaps), nil
}

// Result returns one stored merge result as an independent copy.
func (m *AuditShardMerger) Result(resultID string) (MergeResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	result, ok := m.results[resultID]
	if !ok {
		return MergeResult{}, ErrResultNotFound
	}
	return cloneResult(result), nil
}

// ResultEntries returns the entries of one stored merge result as an
// independent copy; mutating it never touches the stored result.
func (m *AuditShardMerger) ResultEntries(resultID string) ([]AuditEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	result, ok := m.results[resultID]
	if !ok {
		return nil, ErrResultNotFound
	}
	return cloneEntries(result.Entries), nil
}

// ExplainOrder explains how a stored merge result was ordered.
func (m *AuditShardMerger) ExplainOrder(resultID string) (OrderReport, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	result, ok := m.results[resultID]
	if !ok {
		return OrderReport{}, ErrResultNotFound
	}

	report := OrderReport{
		Strategy:   OrderStrategyIngestSequence,
		EntryCount: len(result.Entries),
	}
	if len(result.Entries) == 0 {
		return report, nil
	}

	firstIngest := result.Entries[0].IngestSeq
	lastIngest := firstIngest
	shards := make(map[string]bool)
	for _, entry := range result.Entries {
		if entry.IngestSeq < firstIngest {
			firstIngest = entry.IngestSeq
		}
		if entry.IngestSeq > lastIngest {
			lastIngest = entry.IngestSeq
		}
		shards[entry.ShardID] = true
	}
	report.FirstIngest = firstIngest
	report.LastIngest = lastIngest
	report.CrossShard = len(shards) > 1
	return report, nil
}

// digestOfEntry derives a deterministic content digest. The length-prefixed
// encoding keeps fields unambiguous; the digest is 64 lowercase hex chars.
func digestOfEntry(entry AuditEntry) string {
	return hashParts(
		"audit-entry",
		entry.ShardID,
		strconv.Itoa(entry.Seq),
		strconv.Itoa(entry.IngestSeq),
		entry.Subject,
		entry.Payload,
		strconv.FormatInt(entry.Timestamp, 10),
	)
}

func segmentIDOf(segment Segment) string {
	return "seg-" + hashParts(
		"segment",
		segment.ShardID,
		strconv.Itoa(segment.FromSeq),
		strconv.Itoa(segment.ToSeq),
		segment.HeadDigest,
		segment.TailDigest,
	)[:24]
}

func refFingerprint(ref SegmentRef) string {
	return hashParts(
		"segment-ref",
		ref.ShardID,
		strconv.Itoa(ref.FromSeq),
		strconv.Itoa(ref.ToSeq),
		ref.HeadDigest,
		ref.TailDigest,
	)
}

// hashParts hashes length-prefixed fields with SHA-256 and returns hex.
func hashParts(parts ...string) string {
	hasher := sha256.New()
	var lengthBytes [8]byte
	for _, part := range parts {
		binary.BigEndian.PutUint64(lengthBytes[:], uint64(len(part)))
		_, _ = hasher.Write(lengthBytes[:])
		_, _ = hasher.Write([]byte(part))
	}
	return hex.EncodeToString(hasher.Sum(nil))
}

func cloneEntries(in []AuditEntry) []AuditEntry {
	out := make([]AuditEntry, len(in))
	copy(out, in)
	return out
}

func cloneGaps(in []Gap) []Gap {
	out := make([]Gap, len(in))
	copy(out, in)
	return out
}

func cloneStrings(in []string) []string {
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func cloneResult(in MergeResult) MergeResult {
	return MergeResult{
		ResultID:   in.ResultID,
		Complete:   in.Complete,
		Entries:    cloneEntries(in.Entries),
		Gaps:       cloneGaps(in.Gaps),
		Segments:   cloneStrings(in.Segments),
		FromIngest: in.FromIngest,
		ToIngest:   in.ToIngest,
	}
}
