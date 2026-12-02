package task

import "errors"

var (
	errNotImplemented = errors.New("audit shard merger: not implemented")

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

// MergePolicy bounds one merge request.
type MergePolicy struct {
	MaxSegmentsPerMerge int
	MaxEntriesPerMerge  int
}

type shardState struct {
	entries  []AuditEntry
	segments map[[2]int]Segment
}

// AuditShardMerger owns shard chains, sealed segments and merge results.
type AuditShardMerger struct {
	policy     MergePolicy
	shards     map[string]*shardState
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
	return errNotImplemented
}

// AppendEntry appends one audit entry to a shard chain.
func (m *AuditShardMerger) AppendEntry(shardID, subject, payload string, timestamp int64) (AuditEntry, error) {
	return AuditEntry{}, errNotImplemented
}

// SealSegment seals a contiguous range of one shard chain.
func (m *AuditShardMerger) SealSegment(shardID string, fromSeq, toSeq int) (Segment, error) {
	return Segment{}, errNotImplemented
}

// ListShards lists shard summaries ordered by shard id.
func (m *AuditShardMerger) ListShards() []ShardInfo {
	return nil
}

// GetCoverage returns the sealed sequence ranges of one shard.
func (m *AuditShardMerger) GetCoverage(shardID string) ([]SeqRange, error) {
	return nil, errNotImplemented
}

// Merge merges the declared target range from sealed segments.
func (m *AuditShardMerger) Merge(req MergeRequest) (MergeResult, error) {
	return MergeResult{}, errNotImplemented
}

// ReplayMerge replays a merge with the same segment set.
func (m *AuditShardMerger) ReplayMerge(req MergeRequest) (MergeResult, error) {
	return MergeResult{}, errNotImplemented
}

// ListGaps lists the gaps stored in one merge result.
func (m *AuditShardMerger) ListGaps(resultID string) ([]Gap, error) {
	return nil, errNotImplemented
}

// Result returns one stored merge result.
func (m *AuditShardMerger) Result(resultID string) (MergeResult, error) {
	return MergeResult{}, errNotImplemented
}

// ResultEntries returns the entries of one stored merge result.
func (m *AuditShardMerger) ResultEntries(resultID string) ([]AuditEntry, error) {
	return nil, errNotImplemented
}

// ExplainOrder explains how a stored merge result is ordered.
func (m *AuditShardMerger) ExplainOrder(resultID string) (OrderReport, error) {
	return OrderReport{}, errNotImplemented
}
