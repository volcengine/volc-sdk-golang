// Package pbscratch owns the single tiering rule for reusable PutLogs
// marshaling scratch buffers shared by the tls pool and producer budget.
package pbscratch

import "math/bits"

const (
	minShift = 6
	maxShift = 20
	quarters = 4

	// MinCapacity/MaxCapacity bracket the pooled tiers (64 B .. 1 MiB).
	MinCapacity = 1 << minShift
	MaxCapacity = 1 << maxShift

	// BucketCount is four quarter steps per doubling interval plus the
	// MaxCapacity endpoint.
	BucketCount = (maxShift-minShift)*quarters + 1
)

// Bucket returns the unique index and real capacity holding size bytes,
// rounding up to the nearest quarter step in [MinCapacity, MaxCapacity].
// Non-positive sizes yield (-1, 0); sizes outside the range yield
// (-1, size) for an exact-length, unpooled allocation.
func Bucket(size int) (index, capacity int) {
	if size <= 0 {
		return -1, 0
	}
	if size < MinCapacity || size > MaxCapacity {
		return -1, size
	}
	shift := bits.Len(uint(size)) - 1
	base := 1 << shift
	quarter := base / quarters
	step := (size - base + quarter - 1) / quarter // ceil((size-base)/quarter)
	return (shift-minShift)*quarters + step, base + step*quarter
}

// Capacity returns the real capacity a buffer for size borrows.
func Capacity(size int) int {
	_, capacity := Bucket(size)
	return capacity
}
