package task

// RestsOn returns the same mechanism declarations used by CheckTask, so a
// --covers assertion can never name something the reader would not see.
func RestsOn(text string) (RestsState, []string) { return restsOn(text) }
