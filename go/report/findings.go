package report

// Findings is the collector. Blocking items make the verdict FAIL; Advice never blocks; Unproven is
// "could not look" and makes the verdict UNPROVEN unless something blocks.
type Findings struct {
	Blocking []string
	Advice   []string
	Unproven []string
	// Demotion is why content findings are advisory (strictFrom); empty when they block.
	Demotion  string
	protected int
}

// Append records a blocking finding; under a demotion and outside Protected it is advice, tagged.
func (f *Findings) Append(message string) { f.append(message, false) }

// AppendEvidence records a blocking finding strictFrom never demotes (a claim of done with nothing behind it).
func (f *Findings) AppendEvidence(message string) { f.append(message, true) }

func (f *Findings) append(message string, evidence bool) {
	if f.Demotion != "" && !evidence && f.protected == 0 {
		f.Advise(message + " [advisory: " + f.Demotion + "]")
		return
	}
	f.Blocking = append(f.Blocking, message)
}

// Advise records a shape finding: said, never blocking.
func (f *Findings) Advise(message string) { f.Advice = append(f.Advice, message) }

// Unprove records a could-not-look; strictFrom demotes it like Append (it has no evidence flag).
func (f *Findings) Unprove(message string) {
	if f.Demotion != "" && f.protected == 0 {
		f.Advise("unproven: " + message + " [advisory: " + f.Demotion + "]")
		return
	}
	f.Unproven = append(f.Unproven, message)
}

// Protected runs fn with demotion off: findings raised in it are never demoted, whatever strictFrom says.
func (f *Findings) Protected(fn func()) {
	f.protected++
	defer func() { f.protected-- }()
	fn()
}

// Fork is an empty collector with the same demotion and protected depth, for one worker.
func (f *Findings) Fork() *Findings {
	return &Findings{Demotion: f.Demotion, protected: f.protected}
}

// Merge appends a worker's findings after this collector's own; call it in task order.
func (f *Findings) Merge(other *Findings) {
	f.Blocking = append(f.Blocking, other.Blocking...)
	f.Advice = append(f.Advice, other.Advice...)
	f.Unproven = append(f.Unproven, other.Unproven...)
}
