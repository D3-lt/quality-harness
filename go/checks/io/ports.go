package checksio

// The two ports for what other packages own. Tests replay Python's own answers through them.

// TestLookup is the test-name and test-body lookup of the Go, Python, JavaScript, PHP, Rust and Swift
// readers (adr-lint 5071-5195, record.py 3549-3700). TODO testlookup
type TestLookup interface {
	// Lookup answers one question about one test file. Kinds:
	//   "title"   js_title_exists: found, missing or unproven
	//   "body"    js_test_body for a JavaScript-family file, else test_body is None -> missing
	//   "enforce" resolve_enforcement's reading of `path::name`: found, missing or unproven
	//   "view"    names_its_own_file's code view of the file (View)
	Lookup(in LookupIn) LookupOut
	// Snapshot is snapshot_lock(root, tests, hasher): the digests of the locked test bodies as they stand now.
	Snapshot(in SnapshotIn) SnapshotOut
	// LegacyDigest is _legacy_digest(root, rel, name, **legacy): what an earlier JavaScript extraction hashed.
	LegacyDigest(in LegacyIn) LegacyOut
}

type LookupIn struct {
	Kind   string
	Path   string // repository-relative path of the file read
	Name   string
	Source string
}
type LookupOut struct {
	Status string
	View   string
}

type SnapshotIn struct {
	Tests  []TestRef
	Hasher int // 0 = take the reading new locks take
}

type SnapshotOut struct {
	HasCheck   bool // Python None is false
	Check      string
	Bodies     map[[2]string]string
	Unproven   map[[2]string]bool
	Hasher     int
	Unreadable map[string]bool
}

type LegacyIn struct {
	Rel, Name string
	// Option is "options_as_body" or "before_regex_masking".
	Option string
}
type LegacyOut struct {
	Digest string
	OK     bool
}

// Records is the record definition (recognised_as_record, record_files, archived_record_numbers). TODO record
type Records interface {
	RecordFiles(in RecordFilesIn) RecordFilesOut
	ArchivedNumbers(in RecordFilesIn) ArchivedOut
}

type RecordFilesIn struct{ CorpusDir string } // repository-relative, no trailing slash
type RecordFile struct {
	Name   string `json:"name"`
	Number int    `json:"number"`
}

// RecordFilesOut: OK false is "could not look", never an empty corpus.
type RecordFilesOut struct {
	Files []RecordFile
	OK    bool
}
type ArchivedOut struct{ Numbers []int }
