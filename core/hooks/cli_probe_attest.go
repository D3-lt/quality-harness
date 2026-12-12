package hooks

import (
	"reflect"
	"slices"
)

func probeLooked(report probeMap) bool { return report["look"] == "ok" || report["look"] == "PARTIAL" }
func probeComparable(before, after probeMap) bool {
	return probeLooked(before) && probeLooked(after) && slices.Equal(probeStrings(before["corpora"], ""), probeStrings(after["corpora"], ""))
}

// Index by file so repeated observations count once, in first-seen order.
func probeIndex(v any, key string) ([]string, map[string]probeMap) {
	keys := []string{}
	rows := map[string]probeMap{}
	for _, entry := range probeArray(v) {
		row := probeObject(entry)
		name, ok := row[key].(string)
		if !ok {
			continue
		}
		if rows[name] == nil {
			keys = append(keys, name)
		}
		rows[name] = row
	}
	return keys, rows
}

func probeHasVerdict(row probeMap) bool { return row["verdict"] != nil && row["verdict"] != "unread" }

func probeChanges(before, after probeMap) (any, any) {
	if !probeComparable(before, after) || probeArray(before["adrLint"]) == nil || probeArray(after["adrLint"]) == nil {
		return nil, nil
	}
	identity := func(report probeMap) []any {
		p := probeObject(report["probe"])
		n := probeObject(p["native"])
		return []any{probeObject(p["readers"])["sha256"], n["sources"], n["sha256"]}
	}
	if old := identity(before); probeString(old[0]) != "" && reflect.DeepEqual(old, identity(after)) {
		return nil, nil
	}
	_, was := probeIndex(before["adrLint"], "file")
	_, now := probeIndex(after["adrLint"], "file")
	compared, fromPass, toPass, total := 0, 0, 0, len(was)
	for file, a := range now {
		b := was[file]
		if b == nil {
			total++
			continue
		}
		if !probeHasVerdict(a) && !probeHasVerdict(b) {
			continue
		}
		compared++
		if !reflect.DeepEqual(a["verdict"], b["verdict"]) {
			if b["verdict"] == "PASS" {
				fromPass++
			}
			if a["verdict"] == "PASS" {
				toPass++
			}
		}
	}
	return probeMap{"compared": compared, "passToFail": fromPass, "failToPass": toPass}, total - compared
}

func probeCounts(report probeMap) probeMap {
	w := probeObject(report["workNext"])
	counts := probeMap{"records": w["records"], "tasks": w["tasks"], "taskDirectories": nil}
	if n := probeCount(report["undecided"]); n != nil {
		counts["undecided"] = n
	}
	if n, ok := probeCount(report["adrNext"]).(int); ok {
		counts["taskDirectories"] = n + len(probeArray(report["frozenTaskDirs"]))
	}
	if w["records"] == nil {
		counts["tasks"] = nil
		records, tasks := 0., 0.
		for _, v := range probeArray(report["corpusReport"]) {
			row := probeObject(v)
			totals := probeObject(row["totals"])
			n, ok := row["records"].(float64)
			if !ok || totals == nil {
				continue
			}
			t, _ := totals["tasks"].(float64)
			records += n
			tasks += t
			counts["records"], counts["tasks"], counts["countsFrom"] = records, tasks, "corpusReport"
		}
	}
	return counts
}

func probeLook(report probeMap) any {
	work := probeObject(report["workNext"])
	for _, look := range []string{"UNPROVEN", "PARTIAL", "ok"} {
		if report["look"] == look || work["look"] == look {
			return look
		}
	}
	return nil
}

// Keep the evidence fields in the established attestation order. Never copy
// corpus filenames, task IDs, or findings into the public attestation.
type probeAttestation struct {
	Date              any      `json:"date"`
	At                any      `json:"at"`
	AtReason          string   `json:"atReason,omitempty"`
	Plugin            any      `json:"plugin"`
	Kind              string   `json:"kind"`
	ProbeSHA          any      `json:"probeSha256"`
	Readers           any      `json:"readers"`
	Native            probeMap `json:"native,omitempty"`
	Platform          any      `json:"platform"`
	Node              any      `json:"node"`
	Python            any      `json:"python"`
	Go                any      `json:"go,omitempty"`
	Corpus            probeMap `json:"corpus"`
	CouldNotRun       any      `json:"couldNotRun"`
	Disagreements     any      `json:"disagreements"`
	ReadinessUnproven any      `json:"readinessUnproven"`
	Look              any      `json:"look"`
	NotCompared       any      `json:"notCompared"`
	VerdictChanges    any      `json:"verdictChanges"`
	Runner            string   `json:"runner"`
	Found             string   `json:"found"`
}

func probeAttest(report probeMap, label string, since probeMap) probeAttestation {
	p := probeObject(report["probe"])
	readers, native := probeObject(p["readers"]), probeObject(p["native"])
	changes, notCompared := probeChanges(since, report)
	att := probeAttestation{Date: p["date"], Plugin: p["version"], Kind: "probe", ProbeSHA: p["sha256"], Readers: readers["sha256"],
		Platform: p["platform"], Node: p["node"], Python: p["python"], Go: p["go"], Corpus: probeCounts(report),
		CouldNotRun: probeCount(report["couldNotRun"]), Disagreements: probeCount(report["disagreements"]), ReadinessUnproven: probeCount(probeObject(report["workNext"])["readinessUnproven"]),
		Look: probeLook(report), NotCompared: notCompared, VerdictChanges: changes, Runner: label}
	// Older reports may contain an empty array even when work-next did not run.
	if !probeObservedWork(probeObject(report["workNext"])) {
		att.Disagreements = nil
	}
	if native["look"] == "ok" {
		att.Native = native
	}
	exit := probeObject(report["sessionStart"])["exit"]
	sessionOK := exit == float64(0) || exit == 0
	// A packaged Go probe and all its readers are one binary. Its source
	// revision comes from the manifest, while checkout metadata stays null.
	commit := probeString(readers["git"])
	goProbe := p["go"] != nil
	digest := probeString(native["sha256"])
	standalone := goProbe && commit == "" && readers["bundled"] == true && readers["gitReason"] == nil
	matched := probeString(native["at"]) != "" && (standalone || native["at"] == commit)
	if goProbe {
		matched = matched && digest != "" && digest == probeString(p["sha256"]) && digest == probeString(readers["sha256"])
	}
	nativeKnown := !goProbe && p["native"] == nil || native["look"] == "ok" && matched && sessionOK
	switch {
	case att.Look == "UNPROVEN":
		att.AtReason = "the probe could not look at the corpus (look UNPROVEN), so its readers ran over nothing"
	case p["native"] != nil && !sessionOK:
		att.AtReason = "native SessionStart did not produce a successful observation"
	case commit == "" && probeString(readers["gitReason"]) != "":
		att.AtReason = probeString(readers["gitReason"]) + ", so the readers' commit is unknown"
	case !nativeKnown:
		att.AtReason = "the executed native reader has no matching committed CI identity: " + probeShow(native["reason"], "source revision differs")
	case readers["moved"] == true:
		att.AtReason = "the readers changed while the probe ran"
	case readers["dirty"] == true:
		att.AtReason = "reader files modified at HEAD"
	case standalone:
		att.At = native["at"]
	case commit == "":
		att.AtReason = "the plugin is not a git checkout"
	case readers["dirty"] != false:
		att.AtReason = "whether the reader files match HEAD could not be checked"
	default:
		att.At = readers["git"]
	}
	if !nativeKnown {
		att.Look = "UNPROVEN"
	}
	return att
}
