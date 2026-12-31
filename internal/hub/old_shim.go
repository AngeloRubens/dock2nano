package hub

import "strings"

// the accessors as they were before step 10

func SingleProcessFor(program string) (SingleProcess, bool) {
	sp, ok := loadedTables().SingleProcess[strings.ToLower(program)]
	if !ok || len(sp.Settings) == 0 {
		return SingleProcess{}, false
	}
	return sp, true
}

func StartModeFor(program string) (StartMode, bool) {
	name := strings.ToLower(program)
	sp, ok := loadedTables().SingleProcess[name]
	if !ok || len(sp.StartArgs) == 0 && sp.StartCommand == "" {
		return StartMode{}, false
	}
	return StartMode{Program: name, Args: sp.StartArgs, When: sp.StartWhen, Evidence: sp.StartEvidence, SuggestOnly: sp.StartSuggestOnly, Command: sp.StartCommand, Rewrite: sp.StartRewrite, Entrypoints: sp.StartEntrypoints, EntrypointsStay: sp.StartEntrypointsStay}, true
}
