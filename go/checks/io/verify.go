package checksio

import "slices"

// LockHistoryIn holds the Verification Log lines in document order.
type LockHistoryIn struct{ VLog []string }

// LockHistoryOut distinguishes a first red, a recovered lock and no lock.
type LockHistoryOut struct{ HasRed, HasLock bool }

// LockHistory applies the same machine-row, fence and SHA rules as adr-lint
// without opening any lock file on the ordinary verification path.
func (w World) LockHistory(in LockHistoryIn) LockHistoryOut {
	var out LockHistoryOut
	for _, row := range vlogMachineRows(in.VLog, w.objectFormat()) {
		_, _, _, ok := rowLock(row.line)
		out.HasLock = out.HasLock || ok
		out.HasRed = out.HasRed || row.exit != "0"
	}
	return out
}

// CompareRelockIn supplies a new snapshot and its declared Tests rows.
type CompareRelockIn struct {
	VLog    []string
	Tests   []TestRef
	Current SnapshotOut
}

// CompareRelockOut reports whether an existing lock would lose a body hash.
type CompareRelockOut struct {
	Unreadable, UnknownHasher bool
	Hasher                    int
	Moved                     []TestRef
}

// CompareRelock uses the reader's verified payload and the recorded hasher.
// An absent or unreadable body must never become an automatic hash update.
func (w World) CompareRelock(in CompareRelockIn) CompareRelockOut {
	_, recorded := w.recordedLockOf(in.VLog, w.objectFormat())
	if recorded == nil {
		return CompareRelockOut{}
	}
	if recorded.Map == nil {
		return CompareRelockOut{Unreadable: true}
	}
	out := CompareRelockOut{Hasher: recorded.Map.Hasher}
	if !slices.Contains(lockHashers, out.Hasher) {
		out.UnknownHasher = true
		return out
	}
	current := in.Current
	if current.Hasher != out.Hasher {
		current = (GoTestLookup{World: w}).Snapshot(SnapshotIn{Tests: in.Tests, Hasher: out.Hasher})
	}
	for _, before := range recorded.Map.Bodies {
		now, ok := current.Bodies[before.key]
		rel, name := before.key[0], before.key[1]
		if !ok {
			for key, digest := range current.Bodies {
				if key[1] == name && w.sameFile(key[0], rel) {
					now, ok = digest, true
					break
				}
			}
		}
		if !ok || now != before.digest {
			out.Moved = append(out.Moved, TestRef{Name: name, Rel: rel})
		}
	}
	return out
}
